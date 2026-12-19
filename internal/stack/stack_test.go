package stack

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv6"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
)

// Use a second stack as the Mac. A net.Pipe write delivers exactly one packet
// because readPackets provides enough room for a full IP packet.
func TestRawPacketRoundTrip(t *testing.T) {
	for _, network := range []string{"tcp", "udp"} {
		for _, target := range []string{"192.0.2.20:443", "[2001:db8::20]:443"} {
			t.Run(network+"/"+target, func(t *testing.T) {
				roundTrip(t, network, netip.MustParseAddrPort(target))
			})
		}
	}
}

func roundTrip(t *testing.T, network string, target netip.AddrPort) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	host := stack.New(stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol, ipv6.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol},
	})
	link := channel.New(128, mtu, "")
	defer link.Close()
	defer host.Destroy()
	if err := host.CreateNIC(1, link); err != nil {
		t.Fatal(err)
	}
	protocol := ipv4.ProtocolNumber
	address := netip.MustParseAddr("192.0.2.1")
	subnet := header.IPv4EmptySubnet
	if target.Addr().Is6() {
		protocol = ipv6.ProtocolNumber
		address = netip.MustParseAddr("2001:db8::1")
		subnet = header.IPv6EmptySubnet
	}
	if err := host.AddProtocolAddress(1, tcpip.ProtocolAddress{Protocol: protocol, AddressWithPrefix: netip.PrefixFrom(address, address.BitLen())}, stack.AddressProperties{}); err != nil {
		t.Fatal(err)
	}
	host.SetRouteTable([]tcpip.Route{{Destination: subnet, NIC: 1}})

	device, peer := net.Pipe()
	defer peer.Close()
	stopped := make(chan error, 1)
	go func() {
		stopped <- Run(ctx, device, func(_ context.Context, kind, endpoint string) (net.Conn, error) {
			if kind != network || endpoint != target.String() {
				return nil, errors.New("unexpected destination")
			}
			connection, server := net.Pipe()
			go func() { defer server.Close(); io.Copy(server, server) }()
			return connection, nil
		}, nil)
	}()
	readDone, writeDone := make(chan error, 1), make(chan error, 1)
	go func() { readDone <- readPackets(ctx, peer, link, nil) }()
	go func() { writeDone <- writePackets(ctx, peer, link) }()
	defer func() {
		cancel()
		peer.Close()
		<-readDone
		<-writeDone
		<-stopped
	}()
	destination := tcpip.FullAddress{NIC: 1, Addr: target.Addr(), Port: target.Port()}
	var connection net.Conn
	var err error
	if network == "tcp" {
		connection, err = gonet.DialContextTCP(ctx, host, destination, protocol)
	} else {
		connection, err = gonet.DialUDP(host, nil, &destination, protocol)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	deadline, _ := ctx.Deadline()
	connection.SetDeadline(deadline)
	for _, size := range []int{32, 4096, 64} {
		data := bytes.Repeat([]byte("a"), size)
		if _, err := connection.Write(data); err != nil {
			t.Fatal(err)
		}
		result := make([]byte, size)
		if network == "udp" {
			if count, err := connection.Read(result); err != nil || count != size {
				t.Fatalf("received %d bytes: %v", count, err)
			}
		} else if _, err := io.ReadFull(connection, result); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(result, data) {
			t.Fatal("payload changed")
		}
	}
}

func TestCancellationInterruptsRead(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	device, peer := net.Pipe()
	defer peer.Close()
	done := make(chan error, 1)
	go func() { done <- Run(ctx, device, nil, nil) }()
	if _, err := peer.Write([]byte{0}); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("blocked on device read")
	}
}
