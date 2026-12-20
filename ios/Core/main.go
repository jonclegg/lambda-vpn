package main

/*
#include <stdlib.h>
#include <stdint.h>
extern void tunnelReady(uintptr_t);
extern int tunnelWrite(uintptr_t, void*, int);
extern void tunnelEnded(uintptr_t, const char*);
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"
	"sync"
	"time"
	"unsafe"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/jonclegg/lambda-vpn/internal/session"
	"github.com/jonclegg/lambda-vpn/internal/stack"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/jwt"
)

func main() {}

// The JWT library uses PostForm without propagating the setup context.
type tokenTransport struct{ setup context.Context }

func (transport tokenTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return http.DefaultTransport.RoundTrip(request.WithContext(transport.setup))
}

type exit struct {
	Provider, URL, GoogleKey, ServiceAccount, PrivateKey, AccessKeyID, SecretAccessKey string
}
type device struct {
	identifier C.uintptr_t
	packets    chan []byte
	ctx        context.Context
	cancel     context.CancelFunc
}

var devices sync.Map

func (d *device) Read(buffer []byte) (int, error) {
	select {
	case packet := <-d.packets:
		return copy(buffer, packet), nil
	case <-d.ctx.Done():
		return 0, d.ctx.Err()
	}
}
func (d *device) Write(packet []byte) (int, error) {
	if C.tunnelWrite(d.identifier, unsafe.Pointer(&packet[0]), C.int(len(packet))) == 0 {
		return 0, net.ErrClosed
	}
	return len(packet), nil
}
func (d *device) Close() error { d.cancel(); return nil }

func (d *device) run(data []byte, region string) error {
	var location exit
	if err := json.Unmarshal(data, &location); err != nil {
		return err
	}

	configuration := session.Config{Region: region, URL: location.URL, Drain: 65 * time.Second}
	switch location.Provider {
	case "Google Cloud":
		identity := jwt.Config{Email: location.ServiceAccount, PrivateKey: []byte(location.PrivateKey),
			TokenURL: "https://oauth2.googleapis.com/token", PrivateClaims: map[string]any{"target_audience": location.URL}, UseIDToken: true}
		configuration.GoogleToken = func(ctx context.Context) (string, error) {
			client := &http.Client{Transport: tokenTransport{ctx}, Timeout: 20 * time.Second}
			token, err := identity.TokenSource(context.WithValue(ctx, oauth2.HTTPClient, client)).Token()
			if err != nil {
				return "", err
			}
			return token.AccessToken, nil
		}
		configuration.GoogleKey = location.GoogleKey
		configuration.Rotate = 55 * time.Minute
	case "AWS":
		configuration.AWSKey = aws.Credentials{AccessKeyID: location.AccessKeyID, SecretAccessKey: location.SecretAccessKey}
		if !configuration.AWSKey.HasKeys() {
			return errors.New("Missing AWS credentials")
		}
		configuration.Rotate = 13 * time.Minute
	default:
		return errors.New("Unknown provider")
	}
	ctx, cancel := context.WithCancel(d.ctx)
	defer cancel()
	connection, err := session.Start(ctx, configuration)
	if err != nil {
		return err
	}
	var ping func(context.Context, netip.Addr, []byte) error
	if location.Provider == "Google Cloud" {
		ping = connection.Ping
	}
	C.tunnelReady(d.identifier)
	ended := make(chan error, 2)
	go func() { ended <- connection.Run(ctx, func() {}) }()
	go func() { ended <- stack.Run(ctx, d, connection.Dial, ping) }()
	err = <-ended
	cancel()
	<-ended
	return err
}

//export tunnelStart
func tunnelStart(identifier C.uintptr_t, profile unsafe.Pointer, length C.int, region *C.char) {
	debug.SetMemoryLimit(24 << 20)
	ctx, cancel := context.WithCancel(context.Background())
	d := &device{identifier, make(chan []byte, 128), ctx, cancel}
	devices.Store(identifier, d)
	data, name := C.GoBytes(profile, length), C.GoString(region)
	go func() {
		err := d.run(data, name)
		cancel()
		devices.Delete(identifier)
		message := "VPN session ended. Check your network and VPN access."
		if err != nil && !errors.Is(err, context.Canceled) {
			message = err.Error()
		}
		description := C.CString(message)
		defer C.free(unsafe.Pointer(description))
		C.tunnelEnded(identifier, description)
	}()
}

//export tunnelRead
func tunnelRead(identifier C.uintptr_t, packet unsafe.Pointer, length C.int) {
	if value, ok := devices.Load(identifier); ok && length > 0 && length <= 1280 {
		d := value.(*device)
		select {
		case d.packets <- C.GoBytes(packet, length):
		case <-d.ctx.Done():
		}
	}
}

//export tunnelStop
func tunnelStop(identifier C.uintptr_t) {
	if value, ok := devices.Load(identifier); ok {
		value.(*device).cancel()
	}
}
