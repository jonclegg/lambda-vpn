package flow

import (
	"net/netip"
	"testing"
)

func TestPublic(t *testing.T) {
	for _, ip := range []string{"0.0.0.0", "0.1.2.3", "10.0.0.1", "127.0.0.1", "100.64.0.1", "169.254.169.254", "172.16.0.1", "192.168.0.1", "224.0.0.1", "240.0.0.1", "::1", "::ffff:127.0.0.1"} {
		if Public(netip.MustParseAddr(ip)) {
			t.Error("accepted", ip)
		}
	}
	if !Public(netip.MustParseAddr("1.1.1.1")) {
		t.Error("public resolver rejected")
	}
}
