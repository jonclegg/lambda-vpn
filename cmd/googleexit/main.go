// Cloud Run terminates TLS and verifies IAM before forwarding WebSocket upgrades.
package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hashicorp/yamux"
	"github.com/jonclegg/lambda-vpn/internal/flow"
	"golang.org/x/net/websocket"
)

func main() {
	key := os.Getenv("VPN_KEY")
	if len(key) < 32 {
		log.Fatal("VPN_KEY must contain at least 32 characters")
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	server := &http.Server{
		Addr:              ":" + port,
		Handler:           handler(key),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       30 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	context.AfterFunc(ctx, func() { server.Close() })
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func handler(key string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /vpn", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.ProtoMajor != 1 || r.Header.Get("Origin") != "https://"+r.Host ||
			subtle.ConstantTimeCompare([]byte(r.Header.Get("X-VPN-Key")), []byte(key)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		websocket.Handler(serve).ServeHTTP(w, r)
	})
	return mux
}

func serve(socket *websocket.Conn) {
	socket.PayloadType = websocket.BinaryFrame
	// Cloud Run ends WebSocket requests at one hour.
	ctx, cancel := context.WithTimeout(socket.Request().Context(), 59*time.Minute)
	defer cancel()
	deadline, _ := ctx.Deadline()
	if err := socket.SetDeadline(deadline); err != nil {
		return
	}
	interrupt := context.AfterFunc(ctx, func() { socket.SetDeadline(time.Now()) })
	defer interrupt()
	config := yamux.DefaultConfig()
	config.KeepAliveInterval = 10 * time.Second
	config.StreamOpenTimeout = 12 * time.Second
	config.StreamCloseTimeout = 30 * time.Second
	streams, err := yamux.Server(socket, config)
	if err != nil {
		log.Print(err)
		return
	}
	defer streams.Close()
	flow.ServeGoogle(ctx, streams)
}
