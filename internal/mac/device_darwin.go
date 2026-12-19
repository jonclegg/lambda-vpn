// Package mac owns the system routes for one active utun.
package mac

/*
#cgo LDFLAGS: -framework CoreFoundation -framework SystemConfiguration
#include <SystemConfiguration/SystemConfiguration.h>
#include <stdlib.h>
#include <net/if.h>
#include <netinet/in.h>
#include <sys/sys_domain.h>
int connectTunnel(int descriptor, char *name);
SCDynamicStoreRef addResolver(const char *name);
static void removeResolver(SCDynamicStoreRef store) { CFRelease(store); }
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var physicalIndex atomic.Int32

func run(program string, arguments ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, program, arguments...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s %v: %w: %s", program, arguments, err, output)
	}
	return string(output), nil
}

func routeInterface(destination string) (string, error) {
	family := "-inet"
	if strings.Contains(destination, ":") {
		family = "-inet6"
	}
	result, err := run("/sbin/route", "-n", "get", family, destination)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(result, "\n") {
		if name, found := strings.CutPrefix(strings.TrimSpace(line), "interface:"); found {
			return strings.TrimSpace(name), nil
		}
	}
	return "", errors.New("missing interface for " + destination)
}

// Prepare must run before creating any transport sockets.
func Prepare() error {
	name, err := routeInterface("default")
	if err != nil {
		return err
	}
	if strings.HasPrefix(name, "utun") {
		return errors.New("another VPN owns the default route")
	}
	device, err := net.InterfaceByName(name)
	if err != nil {
		return err
	}
	physicalIndex.Store(int32(device.Index))
	return nil
}

func Protect(network, address string, connection syscall.RawConn) error {
	index := int(physicalIndex.Load())
	if index == 0 {
		return errors.New("missing physical interface")
	}
	level, option := syscall.IPPROTO_IP, int(C.IP_BOUND_IF)
	if strings.HasSuffix(network, "6") {
		level, option = syscall.IPPROTO_IPV6, int(C.IPV6_BOUND_IF)
	}
	var bindError error
	err := connection.Control(func(descriptor uintptr) {
		bindError = syscall.SetsockoptInt(int(descriptor), level, option, index)
	})
	return errors.Join(err, bindError)
}

type tunnel struct {
	file       *os.File
	resolver   C.SCDynamicStoreRef
	closeOnce  sync.Once
	closeError error
	routes     scopedRoutes
	filtering  bool
}

func Open(region string) (io.ReadWriteCloser, error) {
	descriptor, err := syscall.Socket(C.AF_SYSTEM, syscall.SOCK_DGRAM, C.SYSPROTO_CONTROL)
	if err != nil {
		return nil, err
	}
	syscall.CloseOnExec(descriptor)
	var buffer [C.IFNAMSIZ]C.char
	if result, err := C.connectTunnel(C.int(descriptor), &buffer[0]); result < 0 {
		syscall.Close(descriptor)
		return nil, fmt.Errorf("connect utun: %w", err)
	}
	if err := syscall.SetNonblock(descriptor, true); err != nil {
		syscall.Close(descriptor)
		return nil, err
	}
	name := C.GoString(&buffer[0])
	device := &tunnel{file: os.NewFile(uintptr(descriptor), name)}
	if err := startRouteOwner(device.file, region); err != nil {
		return nil, errors.Join(err, device.Close())
	}
	return device, nil
}

func (device *tunnel) configure(name string) error {
	// On Darwin IP_BOUND_IF alone loses the physical default when an
	// unscoped /1 is added. Install scoped peers first, before QUIC can stall.
	physical, err := net.InterfaceByIndex(int(physicalIndex.Load()))
	if err != nil {
		return err
	}
	settings, err := run("/sbin/route", "-n", "get", "-ifscope", physical.Name, "default")
	if err != nil {
		return err
	}
	gateway, err := parseGateway(settings)
	if err != nil {
		return err
	}
	if err := systemFilter().install(name); err != nil {
		return err
	}
	device.filtering = true
	device.routes = scopedRoutes{physical: physical.Name, gateway: gateway, command: run}
	if err = device.routes.add(); err != nil {
		return err
	}
	// Interface routes disappear with the utun descriptor. Leave the original
	// default routes intact for sockets scoped to the physical interface.
	for _, args := range [][]string{
		{"/sbin/ifconfig", name, "inet", "198.18.0.1", "198.18.0.2", "mtu", "1280", "up"},
		{"/sbin/ifconfig", name, "inet6", "fdc1:57ea:17::1", "prefixlen", "128", "alias"},
		{"/sbin/route", "-n", "add", "-inet", "0.0.0.0/1", "-interface", name},
		{"/sbin/route", "-n", "add", "-inet", "128.0.0.0/1", "-interface", name},
		{"/sbin/route", "-n", "add", "-inet6", "::/1", "-interface", name},
		{"/sbin/route", "-n", "add", "-inet6", "8000::/1", "-interface", name},
	} {
		if _, err := run(args[0], args[1:]...); err != nil {
			return err
		}
	}
	for _, destination := range []string{"1.1.1.1", "208.67.222.222", "2606:4700:4700::1111"} {
		current, err := routeInterface(destination)
		if err != nil {
			return err
		}
		if current != name {
			return fmt.Errorf("%s still routes through %s", destination, current)
		}
	}
	for _, ip := range []string{"1.1.1.1", "208.67.222.222"} {
		route, err := run("/sbin/route", "-n", "get", "-ifscope", physical.Name, ip)
		if err != nil {
			return err
		}
		if path, err := parseGateway(route); err != nil || path != gateway {
			return errors.New("physical gateway changed during VPN setup")
		}
	}
	interfaceName := C.CString(name)
	defer C.free(unsafe.Pointer(interfaceName))
	device.resolver = C.addResolver(interfaceName)
	if device.resolver == 0 {
		return errors.New("cannot add temporary DNS resolver")
	}
	// Wait for configd to publish the resolver before reporting success.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		settings, err := run("/usr/sbin/scutil", "--dns")
		if err != nil {
			return err
		}
		if usingTunnelResolver(settings) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("macOS did not select the tunnel DNS resolver")
}

func usingTunnelResolver(settings string) bool {
	// scutil lists Network Extension resolvers before some lower-order services.
	for _, block := range strings.Split(strings.Split(settings, "DNS configuration (for scoped queries)")[0], "resolver #") {
		matches, first := false, false
		for _, line := range strings.Split(block, "\n") {
			key, value, found := strings.Cut(line, ":")
			if !found {
				continue
			}
			switch strings.TrimSpace(key) {
			case "nameserver[0]":
				matches = strings.TrimSpace(value) == "1.1.1.1"
			case "order":
				first = strings.TrimSpace(value) == "1"
			}
		}
		if matches && first {
			return true
		}
	}
	return false
}

func (device *tunnel) Close() error {
	device.closeOnce.Do(func() {
		if device.resolver != 0 {
			C.removeResolver(device.resolver)
		}
		device.closeError = errors.Join(device.file.Close(), device.routes.remove())
		if device.filtering {
			device.closeError = errors.Join(device.closeError, systemFilter().remove())
		}
	})
	return device.closeError
}

func (device *tunnel) Read(packet []byte) (int, error) {
	var frame [1284]byte
	count, err := device.file.Read(frame[:])
	if err != nil {
		return 0, err
	}
	if count < 5 {
		return 0, io.ErrUnexpectedEOF
	}
	if count-4 > len(packet) {
		return 0, io.ErrShortBuffer
	}
	return copy(packet, frame[4:count]), nil
}

func (device *tunnel) Write(packet []byte) (int, error) {
	if len(packet) == 0 || len(packet) > 1280 {
		return 0, syscall.EMSGSIZE
	}
	var frame [1284]byte
	switch packet[0] >> 4 {
	case 4:
		frame[3] = syscall.AF_INET
	case 6:
		frame[3] = syscall.AF_INET6
	default:
		return 0, syscall.EAFNOSUPPORT
	}
	copy(frame[4:], packet)
	count, err := device.file.Write(frame[:len(packet)+4])
	return max(0, count-4), err
}

func parseGateway(output string) (string, error) {
	for _, line := range strings.Split(output, "\n") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), "gateway:"); ok {
			ip, err := netip.ParseAddr(strings.TrimSpace(value))
			if err == nil && ip.Is4() {
				return ip.String(), nil
			}
		}
	}
	return "", errors.New("VPN requires an IPv4 gateway")
}

type scopedRoutes struct {
	physical, gateway string
	installed         []string
	command           func(string, ...string) (string, error)
}

func (r *scopedRoutes) change(action, network string) error {
	_, err := r.command("/sbin/route", "-n", action, "-net", "-ifscope", r.physical, network, r.gateway)
	return err
}
func (r *scopedRoutes) add() error {
	for _, network := range []string{"0.0.0.0/1", "128.0.0.0/1"} {
		if err := r.change("add", network); err != nil {
			return err
		}
		r.installed = append(r.installed, network)
	}
	return nil
}
func (r *scopedRoutes) remove() error {
	var err error
	for _, network := range r.installed {
		err = errors.Join(err, r.change("delete", network))
	}
	r.installed = nil
	return err
}
