package tunnel

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func loopback(t *testing.T) *Endpoint {
	t.Helper()
	socket, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	endpoint, err := newEndpoint(socket, socket.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { endpoint.Close() })
	return endpoint
}

func TestConnect(t *testing.T) {
	for _, name := range []string{"trusted", "wrong client", "wrong server"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, server := loopback(t), loopback(t)
			clientInfo, serverInfo := client.Info, server.Info
			switch name {
			case "wrong client":
				clientInfo.Certificate = loopback(t).Info.Certificate
			case "wrong server":
				serverInfo.Certificate = loopback(t).Info.Certificate
			}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			accepted := make(chan error, 1)
			go func() {
				connection, err := server.Connect(ctx, clientInfo, true)
				if err == nil {
					stream, openErr := connection.OpenStreamSync(ctx)
					err = openErr
					if err == nil {
						_, err = stream.Write([]byte("exit"))
						stream.Close()
					}
				}
				accepted <- err
			}()
			connection, err := client.Connect(ctx, serverInfo, false)
			var message []byte
			if err == nil {
				stream, readErr := connection.AcceptStream(ctx)
				err = readErr
				if err == nil {
					deadline, _ := ctx.Deadline()
					stream.SetReadDeadline(deadline)
					message, err = io.ReadAll(stream)
				}
			}
			if name == "trusted" {
				if err != nil {
					t.Fatal(err)
				}
				if err := <-accepted; err != nil {
					t.Fatal(err)
				}
				if string(message) != "exit" {
					t.Fatalf("got %q", message)
				}
			} else {
				cancel()
				if err == nil || <-accepted == nil {
					t.Fatal("untrusted peer accepted")
				}
			}
		})
	}
}
