package mac

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const routeSocket = "/var/run/lambda-vpn-routes.sock"

// The stack closes its copy on cancellation, errors and panic. A separate
// session keeps the original interface, scoped routes and DNS registration
// through a daemon crash, outside launchd's cleanup of the job's process group.
func startRouteOwner(file *os.File, region string) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	command := exec.Command(executable, "-hold-routes", file.Name(), strconv.Itoa(int(physicalIndex.Load())), region)
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	command.ExtraFiles = []*os.File{file}
	command.Stderr = os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	defer reader.Close()
	command.Stdout = writer
	err = command.Start()
	writer.Close()
	if err != nil {
		return err
	}
	go func() {
		if err := command.Wait(); err != nil {
			fmt.Fprintln(os.Stderr, "route owner:", err)
		}
	}()
	line, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil {
		return fmt.Errorf("starting route owner: %w", err)
	}
	if line != "ready\n" {
		return errors.New(strings.TrimSpace(line))
	}
	return nil
}

// HoldRoutes runs in the child. Never drop the routes just because a client
// closes its socket. Only an explicit release from the root daemon can do so.
func HoldRoutes(name, index, region string) error {
	if os.Geteuid() != 0 {
		return errors.New("route owner must run as root")
	}
	physical, err := strconv.ParseInt(index, 10, 32)
	if err != nil {
		return err
	}
	physicalIndex.Store(int32(physical))
	syscall.Umask(0077)
	listener, err := net.Listen("unix", routeSocket)
	if err != nil {
		return err
	}
	defer listener.Close()
	if os.Getppid() == 1 {
		return errors.New("daemon exited before setup")
	}
	file := os.NewFile(3, name)
	syscall.CloseOnExec(3)
	device := &tunnel{file: file}
	if err := device.configure(name); err != nil {
		return errors.Join(err, device.Close())
	}
	if _, err := fmt.Fprintln(os.Stdout, "ready"); err != nil {
		return errors.Join(err, device.Close())
	}
	os.Stdout.Close()
	return serveRoutes(listener, region, device)
}

func serveRoutes(listener net.Listener, region string, device io.Closer) error {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return errors.Join(err, device.Close())
		}
		conn.SetDeadline(time.Now().Add(15 * time.Second))
		var request [1]byte
		if _, err := io.ReadFull(conn, request[:]); err == nil {
			switch request[0] {
			case '?':
				fmt.Fprintln(conn, region)
			case '-':
				listener.Close()
				err := device.Close()
				if err == nil {
					fmt.Fprintln(conn, "released")
				} else {
					fmt.Fprintln(conn, "cleanup failed:", err)
				}
				conn.Close()
				return err
			}
		}
		conn.Close()
	}
}

// RecoverRoutes finds a surviving owner on launchd restart. A stale Unix
// socket can outlive a forced shutdown, but a slow live owner must be left alone.
func RecoverRoutes() (string, error) {
	region, err := routeRequest(routeSocket, '?')
	if errors.Is(err, syscall.ENOENT) {
		return "", nil
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return "", os.Remove(routeSocket)
	}
	return region, err
}

func ReleaseRoutes() error {
	result, err := routeRequest(routeSocket, '-')
	if errors.Is(err, syscall.ECONNREFUSED) {
		if err := os.Remove(routeSocket); err != nil {
			return err
		}
		return systemFilter().remove()
	}
	if errors.Is(err, syscall.ENOENT) {
		return systemFilter().remove()
	}
	if err != nil {
		return err
	}
	if result != "released" {
		return fmt.Errorf("route owner: %s", result)
	}
	return nil
}

func routeRequest(path string, request byte) (string, error) {
	conn, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err := conn.Write([]byte{request}); err != nil {
		return "", err
	}
	result, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(result), nil
}
