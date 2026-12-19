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
	tunnelResolver := "resolver #1\n  nameserver[0] : 1.1.1.1\n"
	localResolver := "resolver #2\n  nameserver[0] : 192.168.0.1\n"
	if !usingTunnelResolver(tunnelResolver+localResolver) || usingTunnelResolver(localResolver+tunnelResolver) || usingTunnelResolver("") {
		t.Fatal("only the first resolver should count")
	}
}
