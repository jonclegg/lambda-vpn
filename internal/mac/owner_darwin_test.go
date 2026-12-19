package mac

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestRouteOwner(t *testing.T) {
	// Use a pipe in place of utun and a temporary socket. The child holds the
	// only remaining writer after the simulated packet daemon goes away.
	if path := os.Getenv("LAMBDA_VPN_TEST_OWNER"); path != "" {
		listener, err := net.Listen("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		if err := serveRoutes(listener, "eu-north-1", os.NewFile(3, "test-utun")); err != nil {
			t.Fatal(err)
		}
		return
	}
	directory, err := os.MkdirTemp("/tmp", "vpn-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(directory)
	path := filepath.Join(directory, "owner")
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	child := exec.Command(os.Args[0], "-test.run=^TestRouteOwner$")
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	child.ExtraFiles = []*os.File{writer}
	child.Env = append(os.Environ(), "LAMBDA_VPN_TEST_OWNER="+path)
	child.Stderr = os.Stderr
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer child.Process.Kill()
	writer.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, err := net.Dial("unix", path)
		if err == nil {
			conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := routeRequest(path, '!'); err == nil {
		t.Fatal("unknown command accepted")
	}
	if region, err := routeRequest(path, '?'); err != nil || region != "eu-north-1" {
		t.Fatal(region, err)
	}
	reader.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
	if _, err := reader.Read(make([]byte, 1)); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("owner did not retain device", err)
	}
	if reply, err := routeRequest(path, '-'); err != nil || reply != "released" {
		t.Fatal(reply, err)
	}
	if err := child.Wait(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("owner socket remained", err)
	}
}
