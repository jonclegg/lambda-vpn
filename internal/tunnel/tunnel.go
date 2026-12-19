// Package tunnel connects two endpoints after exchanging Info over authenticated HTTPS.
package tunnel

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"syscall"
	"time"

	"github.com/pion/stun/v3"
	"github.com/quic-go/quic-go"
)

const peerName = "peer.stealthbox.invalid"

type Info struct {
	Address     string
	Certificate []byte
}

type Endpoint struct {
	Info        Info
	certificate tls.Certificate
	transport   *quic.Transport
}

func New(ctx context.Context, control func(string, string, syscall.RawConn) error) (*Endpoint, error) {
	config := net.ListenConfig{Control: control}
	socket, err := config.ListenPacket(ctx, "udp4", "0.0.0.0:0")
	if err != nil {
		return nil, err
	}
	address, err := discover(ctx, socket.(*net.UDPConn))
	if err != nil {
		socket.Close()
		return nil, fmt.Errorf("UDP discovery: %w", err)
	}
	return newEndpoint(socket, address)
}

func discover(ctx context.Context, socket *net.UDPConn) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", "stun.l.google.com")
	if err != nil {
		return "", err
	}
	server := netip.AddrPortFrom(addresses[0].Unmap(), 19302)
	request, err := stun.Build(stun.TransactionID, stun.BindingRequest)
	if err != nil {
		return "", err
	}
	var buffer [1500]byte
	end, _ := ctx.Deadline()
	for attempt := 0; attempt < 3; attempt++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		deadline := time.Now().Add(time.Second)
		if end.Before(deadline) {
			deadline = end
		}
		if err := socket.SetDeadline(deadline); err != nil {
			return "", err
		}
		if _, err := socket.WriteToUDPAddrPort(request.Raw, server); err != nil {
			return "", err
		}
		for {
			count, source, err := socket.ReadFromUDPAddrPort(buffer[:])
			if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
				break
			}
			if err != nil {
				return "", err
			}
			if source != server {
				continue
			}
			var response stun.Message
			if err := stun.Decode(buffer[:count], &response); err != nil {
				return "", err
			}
			if response.TransactionID != request.TransactionID {
				continue
			}
			if response.Type != stun.BindingSuccess {
				return "", fmt.Errorf("unexpected STUN response %v", response.Type)
			}
			var mapping stun.XORMappedAddress
			if err := mapping.GetFrom(&response); err != nil {
				return "", err
			}
			return mapping.String(), socket.SetDeadline(time.Time{})
		}
	}
	return "", errors.New("STUN timed out")
}

func newEndpoint(socket net.PacketConn, address string) (*Endpoint, error) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		socket.Close()
		return nil, err
	}
	now := time.Now()
	template := &x509.Certificate{DNSNames: []string{peerName}, NotBefore: now.Add(-5 * time.Minute), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, template, template, public, private)
	if err != nil {
		socket.Close()
		return nil, err
	}
	return &Endpoint{
		Info:        Info{Address: address, Certificate: der},
		certificate: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: private},
		transport:   &quic.Transport{Conn: socket},
	}, nil
}

func (endpoint *Endpoint) Close() error {
	return errors.Join(endpoint.transport.Close(), endpoint.transport.Conn.Close())
}

func (endpoint *Endpoint) Connect(ctx context.Context, peer Info, server bool) (*quic.Conn, error) {
	address, err := netip.ParseAddrPort(peer.Address)
	if err != nil || !address.Addr().Is4() || address.Port() == 0 {
		return nil, errors.New("invalid UDP endpoint")
	}
	certificate, err := x509.ParseCertificate(peer.Certificate)
	if err != nil {
		return nil, err
	}
	// The other side's short-lived leaf certificate is the only trusted identity.
	roots := x509.NewCertPool()
	roots.AddCert(certificate)
	security := &tls.Config{
		Certificates: []tls.Certificate{endpoint.certificate},
		NextProtos:   []string{"stealthbox/1"},
		MinVersion:   tls.VersionTLS13,
	}
	settings := &quic.Config{KeepAlivePeriod: 5 * time.Second, MaxIdleTimeout: 20 * time.Second, MaxIncomingStreams: 1024, MaxIncomingUniStreams: -1}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	destination := net.UDPAddrFromAddrPort(address)
	if !server {
		security.ServerName = peerName
		security.RootCAs = roots
		// The client's QUIC Initial opens its outbound mapping.
		return endpoint.transport.Dial(ctx, destination, security, settings)
	}
	security.ClientCAs = roots
	security.ClientAuth = tls.RequireAndVerifyClientCert
	listener, err := endpoint.transport.Listen(security, settings)
	if err != nil {
		return nil, err
	}
	defer listener.Close()
	// Open the reverse mapping before the client sends its Initial. The marker has
	// the QUIC fixed bit clear, so it cannot be interpreted as a handshake.
	if _, err := endpoint.transport.WriteTo([]byte{0}, destination); err != nil {
		return nil, err
	}
	return listener.Accept(ctx)
}
