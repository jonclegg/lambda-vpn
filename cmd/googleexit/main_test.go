package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/yamux"
	"golang.org/x/net/websocket"
)

func TestWebSocketExit(t *testing.T) {
	key := strings.Repeat("a", 32)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	server := httptest.NewUnstartedServer(handler(key))
	server.Config.BaseContext = func(net.Listener) context.Context { return ctx }
	server.Start()
	defer server.Close()
	host := server.Listener.Addr().String()
	origin := "https://" + host
	dial := func(path, origin, key string) (*websocket.Conn, error) {
		config, err := websocket.NewConfig("ws://"+host+path, origin)
		if err != nil {
			t.Fatal(err)
		}
		config.Header.Set("X-VPN-Key", key)
		return config.DialContext(ctx)
	}
	for _, invalid := range [][3]string{{"/vpn", origin, ""}, {"/vpn", origin, strings.Repeat("b", 32)}, {"/vpn", "https://another.invalid", key}, {"/", origin, key}} {
		if socket, err := dial(invalid[0], invalid[1], invalid[2]); err == nil {
			socket.Close()
			t.Fatal("accepted invalid request")
		}
	}
	socket, err := dial("/vpn", origin, key)
	if err != nil {
		t.Fatal(err)
	}
	socket.PayloadType = websocket.BinaryFrame
	socket.SetDeadline(time.Now().Add(5 * time.Second))
	streams, err := yamux.Client(socket, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer streams.Close()
	if _, err := streams.Ping(); err != nil {
		t.Fatal(err)
	}
	stream, err := streams.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	// Exercise server-side validation without relying on the client's checks.
	if _, err := stream.Write([]byte{6, 169, 254, 169, 254, 0, 80}); err != nil {
		t.Fatal(err)
	}
	if _, err := stream.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("expected rejected metadata request, got %v", err)
	}
	cancel()
	select {
	case <-streams.CloseChan():
	case <-time.After(time.Second):
		t.Fatal("session did not close")
	}
}

func TestRejectNonUpgrade(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "https://example.com/vpn", nil)
	response := httptest.NewRecorder()
	handler(strings.Repeat("a", 32)).ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatal(response.Code)
	}
}
