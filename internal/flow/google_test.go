package flow

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/hashicorp/yamux"
)

func TestGoogleForward(t *testing.T) {
	for _, network := range []string{"tcp", "udp"} {
		t.Run(network, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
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
			var destination string
			if network == "tcp" {
				listener, err := net.Listen("tcp4", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				defer listener.Close()
				destination = listener.Addr().String()
				go func() {
					conn, err := listener.Accept()
					if err != nil {
						return
					}
					defer conn.Close()
					io.Copy(conn, conn)
				}()
			} else {
				listener, err := net.ListenPacket("udp4", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				defer listener.Close()
				destination = listener.LocalAddr().String()
				go func() {
					data := make([]byte, 65535)
					for {
						n, addr, err := listener.ReadFrom(data)
						if err != nil {
							return
						}
						if _, err = listener.WriteTo(data[:n], addr); err != nil {
							return
						}
					}
				}()
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				stream, err := server.AcceptStreamWithContext(ctx)
				if err != nil {
					return
				}
				forward(ctx, stream, func(ctx context.Context, protocol, address string) (net.Conn, error) {
					if protocol != network+"4" || address != "1.1.1.1:53" {
						return nil, errors.New("wrong destination")
					}
					return (&net.Dialer{}).DialContext(ctx, protocol, destination)
				})
			}()
			conn, err := DialGoogle(ctx, client, network, "1.1.1.1:53", func() {})
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			deadline, _ := ctx.Deadline()
			conn.SetDeadline(deadline)
			messages := [][]byte{[]byte("first"), {}, bytes.Repeat([]byte{0, 1, 2, 3}, 350), []byte("last")}
			for _, data := range messages {
				if _, err := conn.Write(data); err != nil {
					t.Fatal(err)
				}
			}
			for _, want := range messages {
				buffer := make([]byte, 2048)
				var n int
				if network == "udp" {
					n, err = conn.Read(buffer)
				} else {
					n, err = io.ReadFull(conn, buffer[:len(want)])
				}
				if err != nil || !bytes.Equal(buffer[:n], want) {
					t.Fatalf("echo returned %d bytes, expected %d, error %v", n, len(want), err)
				}
			}
			cancel()
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("forward did not stop")
			}
		})
	}
}

func TestGoogleRejectsBeforeStreamOpen(t *testing.T) {
	for _, address := range []string{"127.0.0.1:443", "169.254.169.254:80", "10.0.0.1:53", "1.1.1.1:0", "metadata.google.internal:80"} {
		if _, err := DialGoogle(t.Context(), nil, "tcp", address, func() {}); err == nil {
			t.Fatal("accepted", address)
		}
	}
}
