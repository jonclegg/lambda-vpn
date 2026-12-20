package session

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/hashicorp/yamux"
	"github.com/jonclegg/lambda-vpn/internal/flow"
	"golang.org/x/net/websocket"
)

var googleRegion = regexp.MustCompile(`^[a-z]+-[a-z]+[0-9]+$`)
var googleKey = regexp.MustCompile(`^[A-Za-z0-9_+=/-]{32,256}$`)

func (c Config) isGoogle() bool { return c.GoogleToken != nil || c.GoogleCLI != "" }

func (c Config) ValidateGoogle() error {
	if err := validateCLI(c.GoogleCLI); c.GoogleToken == nil && err != nil {
		return err
	}
	if !googleRegion.MatchString(c.Region) || !regexp.MustCompile(`^https://[a-z][a-z0-9-]*-[0-9]+\.`+c.Region+`\.run\.app$`).MatchString(c.URL) {
		return errors.New("expected the regional Cloud Run service URL")
	}
	if !googleKey.MatchString(c.GoogleKey) {
		return errors.New("invalid Google exit key")
	}
	return nil
}

func (c Config) openGoogle(ctx context.Context) (*link, error) {
	if err := c.ValidateGoogle(); err != nil {
		return nil, err
	}
	var token string
	if c.GoogleToken != nil {
		var err error
		token, err = c.GoogleToken(ctx)
		if err != nil || token == "" {
			return nil, errors.New("Could not obtain Google Cloud VPN access")
		}
	} else {
		output, err := c.userCommand(ctx, c.GoogleCLI, "auth", "print-identity-token", "--quiet")
		if ctx.Err() != nil {
			return nil, fmt.Errorf("Google sign-in: %w", ctx.Err())
		}
		token = strings.TrimSpace(string(output))
		if err != nil || token == "" || strings.ContainsAny(token, " \t\r\n") {
			return nil, errors.New("Google sign-in failed. Run gcloud auth login and try again.")
		}
	}
	config, err := websocket.NewConfig("wss://"+strings.TrimPrefix(c.URL, "https://")+"/vpn", c.URL)
	if err != nil {
		return nil, err
	}
	config.Header.Set("Authorization", "Bearer "+token)
	config.Header.Set("X-VPN-Key", c.GoogleKey)
	// Use macOS DNS at startup and the active tunnel DNS on renewal.
	// The daemon's Lambda resolver requires direct UDP to a public DNS server.
	config.Dialer = &net.Dialer{Control: c.googleControl, Timeout: 12 * time.Second, Resolver: &net.Resolver{}}
	return connectGoogle(ctx, config)
}

func connectGoogle(ctx context.Context, config *websocket.Config) (*link, error) {
	socket, err := config.DialContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("Google Cloud connection failed. Check the service URL, access and exit key. %w", err)
	}
	socket.PayloadType = websocket.BinaryFrame
	settings := yamux.DefaultConfig()
	settings.StreamOpenTimeout = 12 * time.Second
	settings.StreamCloseTimeout = 30 * time.Second
	settings.KeepAliveInterval = 10 * time.Second
	streams, err := yamux.Client(socket, settings)
	if err != nil {
		socket.Close()
		return nil, err
	}
	return &link{
		done: streams.CloseChan(),
		ping: func(ctx context.Context, address netip.Addr, payload []byte) error {
			return flow.PingGoogle(ctx, streams, address, payload)
		},
		dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			return flow.DialGoogle(ctx, streams, network, address)
		},
		close: func() { socket.SetWriteDeadline(time.Now().Add(time.Second)); streams.Close() },
	}, nil
}

// The Mac installs physical-interface bypass routes for IPv4 only. Decline
// IPv6 before the handshake so the tunnel cannot route its own socket into utun.
func (c Config) googleControl(network, address string, socket syscall.RawConn) error {
	if network != "tcp4" {
		return syscall.EAFNOSUPPORT
	}
	if c.Control == nil {
		return nil
	}
	return c.Control(network, address, socket)
}
