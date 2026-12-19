package flow

import (
	"net/netip"
	"testing"
)

// Exercise the unprivileged ICMP socket locally without sending traffic
// outside the test host. Network-facing handlers reject loopback targets.
func TestEchoLoopback(t *testing.T) {
	for _, payload := range [][]byte{{0, 1}, {0, 2, 3, 4, 5}} {
		if err := echo(t.Context(), netip.MustParseAddr("127.0.0.1"), payload); err != nil {
			t.Fatal(err)
		}
	}
}
