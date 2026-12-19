package stack

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip/checksum"
)

func echoPacket() []byte {
	data := []byte{0x45, 0, 0, 31, 0, 3, 0x40, 0, 48, 1, 0, 0, 198, 18, 0, 1, 8, 8, 8, 8, 8, 0, 0, 0, 0x12, 0x34, 0, 5, 1, 2, 3}
	binary.BigEndian.PutUint16(data[10:], ^checksum.Checksum(data[:20], 0))
	binary.BigEndian.PutUint16(data[22:], ^checksum.Checksum(data[20:], 0))
	return data
}

func TestEchoRequiresExitReply(t *testing.T) {
	for _, mode := range []string{"success", "timeout", "unsupported", "corrupt"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			device, peer := net.Pipe()
			defer peer.Close()
			request := echoPacket()
			called := make(chan struct{}, 1)
			var ping pingFunc
			if mode != "unsupported" {
				ping = func(_ context.Context, address netip.Addr, payload []byte) error {
					called <- struct{}{}
					if address.String() != "8.8.8.8" || !bytes.Equal(payload, request[26:]) {
						t.Error("wrong request")
					}
					if mode == "timeout" {
						return errors.New("no echo")
					}
					return nil
				}
			}
			if mode == "corrupt" {
				request[30]++
			}
			done := make(chan error, 1)
			go func() { done <- Run(ctx, device, nil, ping) }()
			defer func() { cancel(); <-done }()
			peer.SetDeadline(time.Now().Add(time.Second))
			if _, err := peer.Write(request); err != nil {
				t.Fatal(err)
			}
			if mode == "success" || mode == "timeout" {
				select {
				case <-called:
				case <-time.After(time.Second):
					t.Fatal("missing probe")
				}
			}
			if mode != "success" {
				peer.SetReadDeadline(time.Now().Add(40 * time.Millisecond))
			}
			packet := make([]byte, mtu)
			n, err := peer.Read(packet)
			if mode != "success" {
				if e, ok := err.(net.Error); !ok || !e.Timeout() || len(called) > 0 {
					t.Fatal("unexpected reply or probe", n, err)
				}
				return
			}
			if err != nil || n != len(request) || !bytes.Equal(packet[12:16], request[16:20]) || !bytes.Equal(packet[16:20], request[12:16]) || packet[20] != 0 || !bytes.Equal(packet[24:n], request[24:]) || checksum.Checksum(packet[:20], 0) != 0xffff || checksum.Checksum(packet[20:n], 0) != 0xffff {
				t.Fatal("bad echo reply", packet[:n], err)
			}
		})
	}
}
