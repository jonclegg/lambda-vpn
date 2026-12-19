package flow

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/hashicorp/yamux"
)

func TestPingGoogle(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	left, right := net.Pipe()
	client, err := yamux.Client(left, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	server, err := yamux.Server(right, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	address := netip.MustParseAddr("8.8.8.8")
	payload := []byte{0, 5, 1, 2, 3}
	if PingGoogle(ctx, client, netip.MustParseAddr("169.254.169.254"), payload) == nil {
		t.Fatal("metadata accepted")
	}
	for _, success := range []bool{true, false} {
		result := make(chan error, 1)
		go func() { result <- PingGoogle(ctx, client, address, payload) }()
		stream, err := server.AcceptStreamWithContext(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var header [7]byte
		if _, err := io.ReadFull(stream, header[:]); err != nil || header != [7]byte{1, 8, 8, 8, 8, 0, 5} {
			t.Fatal("unexpected header", header, err)
		}
		forwardEcho(ctx, stream, address, int(binary.BigEndian.Uint16(header[5:])), func(_ context.Context, destination netip.Addr, data []byte) error {
			if destination != address || !bytes.Equal(data, payload) {
				t.Fatal("wrong probe")
			}
			if !success {
				return errors.New("timeout")
			}
			return nil
		})
		stream.Close()
		if err := <-result; (err == nil) != success {
			t.Fatal("wrong echo result", err)
		}
	}
}
