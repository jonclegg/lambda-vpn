package session

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hashicorp/yamux"
	"golang.org/x/net/websocket"
)

func TestGoogleCredentialCommand(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("requires a non-root user")
	}
	executable := filepath.Join(t.TempDir(), "gcloud")
	if err := os.WriteFile(executable, []byte(`#!/bin/sh
set -eu
test "$*" = "auth print-identity-token --quiet"
test -z "${CLOUDSDK_AUTH_ACCESS_TOKEN:-}"
test "$CLOUDSDK_CORE_DISABLE_FILE_LOGGING" = true
test "$(id -u)" != 0
echo fake-token
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLOUDSDK_AUTH_ACCESS_TOKEN", "sensitive")
	config := Config{UID: os.Getuid(), GoogleCLI: executable}
	output, err := config.userCommand(t.Context(), executable, "auth", "print-identity-token", "--quiet")
	if err != nil || string(output) != "fake-token\n" {
		t.Fatal("credential command failed", err)
	}
}

func TestGoogleClient(t *testing.T) {
	server := httptest.NewTLSServer(websocket.Handler(func(socket *websocket.Conn) {
		socket.PayloadType = websocket.BinaryFrame
		if socket.Request().URL.Path != "/vpn" || socket.Request().Header.Get("X-VPN-Key") != "test-key" {
			return
		}
		streams, err := yamux.Server(socket, nil)
		if err != nil {
			return
		}
		defer streams.Close()
		stream, err := streams.Accept()
		if err != nil {
			return
		}
		defer stream.Close()
		var header [7]byte
		if _, err = io.ReadFull(stream, header[:]); err != nil || header != [7]byte{6, 1, 1, 1, 1, 0, 80} {
			return
		}
		stream.Write([]byte{0})
		io.Copy(stream, stream)
	}))
	defer server.Close()
	config, err := websocket.NewConfig("wss://"+strings.TrimPrefix(server.URL, "https://")+"/vpn", server.URL)
	if err != nil {
		t.Fatal(err)
	}
	config.Header.Set("X-VPN-Key", "test-key")
	config.TlsConfig = server.Client().Transport.(*http.Transport).TLSClientConfig
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	transport, err := connectGoogle(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer transport.close()
	connection, err := transport.dial(ctx, "tcp", "1.1.1.1:80", func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	connection.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := connection.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	var reply [5]byte
	if _, err := io.ReadFull(connection, reply[:]); err != nil || string(reply[:]) != "hello" {
		t.Fatal("echo failed", err)
	}
	if err := connection.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-transport.done:
	case <-ctx.Done():
		t.Fatal("lost socket was not detected")
	}
}

func TestGoogleUsesPhysicalIPv4(t *testing.T) {
	called := false
	config := Config{Control: func(network, address string, socket syscall.RawConn) error { called = true; return nil }}
	if config.googleControl("tcp6", "[::1]:443", nil) == nil || called {
		t.Fatal("unprotected IPv6 socket allowed")
	}
	if config.googleControl("tcp4", "1.1.1.1:443", nil) != nil || !called {
		t.Fatal("IPv4 socket not protected")
	}
}
