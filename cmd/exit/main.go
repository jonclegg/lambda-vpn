package main

import (
	"context"
	"encoding/json"
	"github.com/aws/aws-lambda-go/lambdaurl"
	"github.com/jonclegg/lambda-vpn/internal/flow"
	"github.com/jonclegg/lambda-vpn/internal/tunnel"
	"net/http"
	"net/netip"
	"time"
)

func main() { lambdaurl.Start(http.HandlerFunc(handle)) }
func handle(w http.ResponseWriter, r *http.Request) {
	event, ok := lambdaurl.RequestFromContext(r.Context())
	var peer tunnel.Info
	if !ok || r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&peer) != nil {
		http.Error(w, "invalid request", 400)
		return
	}
	addr, err := netip.ParseAddrPort(peer.Address)
	if err != nil || !flow.Public(addr.Addr()) || addr.Port() < 1024 || addr.Addr().String() != event.RequestContext.HTTP.SourceIP {
		http.Error(w, "UDP and HTTPS source addresses must match", 403)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 890*time.Second)
	defer cancel()
	setup, finish := context.WithTimeout(ctx, 17*time.Second)
	defer finish()
	endpoint, err := tunnel.New(setup, nil)
	if err != nil {
		http.Error(w, "STUN failed", 502)
		return
	}
	defer endpoint.Close()
	w.Header().Set("Content-Type", "application/x-ndjson")
	if json.NewEncoder(w).Encode(endpoint.Info) != nil {
		return
	}
	connection, err := endpoint.Connect(setup, peer, true)
	if err != nil {
		return
	}
	defer connection.CloseWithError(0, "exit stopped")
	flow.Serve(ctx, connection)
}
