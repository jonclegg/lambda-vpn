package mac

import (
	"bytes"
	"errors"
	"os"
	"syscall"
	"testing"
)

func TestPacketHeader(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	device := &tunnel{file: writer}
	defer device.Close()
	for version, family := range map[byte]byte{4: syscall.AF_INET, 6: syscall.AF_INET6} {
		data := []byte{version << 4, 1, 2, 3}
		if count, err := device.Write(data); count != len(data) || err != nil {
			t.Fatalf("write: %d %v", count, err)
		}
		var frame [8]byte
		if count, err := reader.Read(frame[:]); count != 8 || err != nil {
			t.Fatalf("read: %d %v", count, err)
		}
		if !bytes.Equal(frame[:], append([]byte{0, 0, 0, family}, data...)) {
			t.Fatalf("unexpected frame: %x", frame)
		}
		if _, err := writer.Write(frame[:]); err != nil {
			t.Fatal(err)
		}
		var packet [4]byte
		receiving := &tunnel{file: reader}
		if count, err := receiving.Read(packet[:]); err != nil || count != 4 || !bytes.Equal(packet[:], data) {
			t.Fatalf("unpack: %x %v", packet, err)
		}
	}
	if _, err := device.Write([]byte{0x50}); !errors.Is(err, syscall.EAFNOSUPPORT) {
		t.Fatal(err)
	}
	if _, err := device.Write(make([]byte, 1281)); !errors.Is(err, syscall.EMSGSIZE) {
		t.Fatal(err)
	}
}

func TestResolverPrecedence(t *testing.T) {
	tunnelResolver := "resolver #1\n  nameserver[0] : 1.1.1.1\n order : 1\n"
	localResolver := "resolver #2\n  nameserver[0] : 192.168.0.1\n"
	if !usingTunnelResolver(tunnelResolver+localResolver) || !usingTunnelResolver(localResolver+tunnelResolver) || usingTunnelResolver(localResolver) || usingTunnelResolver("") {
		t.Fatal("require priority 1 on the VPN resolver")
	}
}

func TestScopedRouteRollback(t *testing.T) {
	gateway, err := parseGateway("  gateway: 192.168.1.1\n  interface: en0\n")
	if err != nil || gateway != "192.168.1.1" {
		t.Fatal(gateway, err)
	}
	if _, err = parseGateway(" gateway: link#1"); err == nil {
		t.Fatal("accepted link gateway")
	}
	var calls []string
	routes := scopedRoutes{physical: "en0", gateway: gateway, command: func(_ string, args ...string) (string, error) {
		if args[3] != "-ifscope" || args[4] != "en0" || args[6] != gateway {
			t.Fatal(args)
		}
		calls = append(calls, args[1]+" "+args[5])
		if args[1] == "add" && args[5] == "128.0.0.0/1" {
			return "", syscall.EEXIST
		}
		return "", nil
	}}
	if routes.add() == nil {
		t.Fatal("missed existing route")
	}
	if err := routes.remove(); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 3 || calls[2] != "delete 0.0.0.0/1" {
		t.Fatal(calls)
	}
}
