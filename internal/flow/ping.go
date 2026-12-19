package flow

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"time"

	"github.com/hashicorp/yamux"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

// The tunnel MTU minus the IPv4 header and first six ICMP bytes.
// The payload starts with the sequence number. Linux chooses the socket ID.
const maxEcho = 1280 - 20 - 6

func PingGoogle(ctx context.Context, streams *yamux.Session, address netip.Addr, payload []byte) error {
	if !Public(address) || len(payload) < 2 || len(payload) > maxEcho {
		return errors.New("invalid echo request")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	stream, err := openGoogle(ctx, streams)
	if err != nil {
		return err
	}
	defer stream.Close()
	deadline, _ := ctx.Deadline()
	stream.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { stream.SetDeadline(time.Now()) })
	defer stop()
	request := append([]byte{1}, address.AsSlice()...)
	request = binary.BigEndian.AppendUint16(request, uint16(len(payload)))
	if _, err = stream.Write(append(request, payload...)); err != nil {
		return err
	}
	var status [1]byte
	if _, err = io.ReadFull(stream, status[:]); err != nil {
		return err
	}
	if status[0] != 0 {
		return errors.New("no echo reply")
	}
	return nil
}

func forwardEcho(ctx context.Context, stream net.Conn, address netip.Addr, size int, probe func(context.Context, netip.Addr, []byte) error) {
	if size < 2 || size > maxEcho {
		return
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(stream, data); err != nil {
		return
	}
	if err := probe(ctx, address, data); err != nil {
		stream.Write([]byte{1})
		return
	}
	stream.Write([]byte{0})
}

func echo(ctx context.Context, address netip.Addr, payload []byte) error {
	socket, err := icmp.ListenPacket("udp4", "0.0.0.0")
	if err != nil {
		return err
	}
	defer socket.Close()
	stop := context.AfterFunc(ctx, func() { socket.Close() })
	defer stop()
	socket.SetDeadline(time.Now().Add(3 * time.Second))
	sequence := int(binary.BigEndian.Uint16(payload))
	request := icmp.Message{Type: ipv4.ICMPTypeEcho, Body: &icmp.Echo{Seq: sequence, Data: payload[2:]}}
	data, err := request.Marshal(nil)
	if err != nil {
		return err
	}
	destination := &net.UDPAddr{IP: net.IP(address.AsSlice())}
	if _, err = socket.WriteTo(data, destination); err != nil {
		return err
	}
	response := make([]byte, 1280)
	n, source, err := socket.ReadFrom(response)
	if err != nil {
		return err
	}
	reply, err := icmp.ParseMessage(1, response[:n])
	if err != nil {
		return err
	}
	body, ok := reply.Body.(*icmp.Echo)
	sender, udp := source.(*net.UDPAddr)
	if !ok || !udp || reply.Type != ipv4.ICMPTypeEchoReply || reply.Code != 0 || !sender.IP.Equal(destination.IP) || body.Seq != sequence || !bytes.Equal(body.Data, payload[2:]) {
		return errors.New("unexpected echo reply")
	}
	return nil
}
