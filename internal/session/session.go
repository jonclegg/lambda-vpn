package session

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/jonclegg/lambda-vpn/internal/flow"
	"github.com/jonclegg/lambda-vpn/internal/tunnel"
	"github.com/quic-go/quic-go"
)

type Config struct {
	UID                 int
	Region, URL         string
	Control             func(string, string, syscall.RawConn) error
	Rotate, Drain, Idle time.Duration
}
type link struct {
	endpoint   *tunnel.Endpoint
	connection *quic.Conn
	body       io.ReadCloser
}

func (l *link) close() {
	l.connection.CloseWithError(0, "disconnected")
	l.endpoint.Close()
	l.body.Close()
}

// Run the user's AWS CLI without root privileges. Never store credentials in the VPN config.
func credentials(ctx context.Context, uid int) (aws.Credentials, error) {
	account, err := user.LookupId(strconv.Itoa(uid))
	if err != nil {
		return aws.Credentials{}, err
	}
	args := []string{"/opt/homebrew/bin/aws", "configure", "export-credentials", "--profile", "jclegg"}
	if os.Geteuid() == 0 {
		// aws-vault must run in the logged-in user's keychain session.
		args = append([]string{"/bin/launchctl", "asuser", account.Uid, "/usr/bin/sudo", "-n", "-H", "-u", "#" + account.Uid}, args...)
	}
	command := exec.CommandContext(ctx, args[0], args[1:]...)
	command.Dir = account.HomeDir
	command.Env = []string{"HOME=" + account.HomeDir, "PATH=/usr/bin:/bin:/opt/homebrew/bin"}
	output, err := command.Output()
	if err != nil {
		return aws.Credentials{}, fmt.Errorf("could not load the jclegg AWS profile: %w", err)
	}
	var key aws.Credentials
	if err = json.Unmarshal(output, &key); err != nil || !key.HasKeys() {
		return key, errors.New("invalid AWS credentials")
	}
	return key, nil
}

func (c Config) open(ctx context.Context) (*link, error) {
	setup, finish := context.WithTimeout(ctx, 25*time.Second)
	defer finish()
	key, err := credentials(setup, c.UID)
	if err != nil {
		return nil, err
	}
	endpoint, err := tunnel.New(setup, c.Control)
	if err != nil {
		return nil, err
	}
	success := false
	defer func() {
		if !success {
			endpoint.Close()
		}
	}()
	body, err := json.Marshal(endpoint.Info)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, "POST", c.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Amz-Content-Sha256", digest)
	if err = v4.NewSigner().SignHTTP(setup, key, request, digest, "lambda", c.Region, time.Now()); err != nil {
		return nil, err
	}
	dialer := net.Dialer{Control: c.Control, Timeout: 6 * time.Second}
	transport := http.Transport{DisableKeepAlives: true, TLSHandshakeTimeout: 6 * time.Second, ResponseHeaderTimeout: 12 * time.Second, DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
		return dialer.DialContext(ctx, "tcp4", address)
	}}
	response, err := transport.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	defer func() {
		if !success {
			response.Body.Close()
		}
	}()
	if response.StatusCode != 200 {
		return nil, fmt.Errorf("Lambda setup: %s", response.Status)
	}
	var peer tunnel.Info
	stop := context.AfterFunc(setup, func() { response.Body.Close() })
	err = json.NewDecoder(io.LimitReader(response.Body, 8192)).Decode(&peer)
	stop()
	if err != nil {
		return nil, fmt.Errorf("Lambda address exchange: %w", err)
	}
	connection, err := endpoint.Connect(setup, peer, false)
	if err != nil {
		return nil, err
	}
	success = true
	return &link{endpoint, connection, response.Body}, nil
}

type Session struct {
	config Config
	active atomic.Pointer[link]
	last   atomic.Int64
}

func (s *Session) touch() { s.last.Store(time.Now().UnixNano()) }
func (s *Session) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	link := s.active.Load()
	if link == nil {
		return nil, net.ErrClosed
	}
	return flow.Dial(ctx, link.connection, network, address, s.touch)
}
func Start(ctx context.Context, c Config) (*Session, error) {
	first, err := c.open(ctx)
	if err != nil {
		return nil, err
	}
	s := &Session{config: c}
	s.active.Store(first)
	s.touch()
	return s, nil
}

var Idle = errors.New("disconnected after inactivity")

func (s *Session) Run(ctx context.Context, rolled func()) error {
	current := s.active.Load()
	defer func() { s.active.Store(nil); current.close() }()
	rotation := time.NewTimer(s.config.Rotate)
	retry := 2 * time.Second
	defer rotation.Stop()
	check := time.NewTicker(time.Second)
	defer check.Stop()
	var draining *link
	var deadline <-chan time.Time
	defer func() {
		if draining != nil {
			draining.close()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-current.connection.Context().Done():
			return fmt.Errorf("tunnel lost: %w", context.Cause(current.connection.Context()))
		case <-check.C:
			if time.Since(time.Unix(0, s.last.Load())) >= s.config.Idle {
				return Idle
			}
		case <-deadline:
			draining.close()
			draining = nil
			deadline = nil
		case <-rotation.C:
			next, err := s.config.open(ctx)
			if err != nil {
				log.Printf("handover failed, keeping current exit and retrying in %s: %v", retry, err)
				rotation.Reset(retry)
				retry = min(retry*2, 16*time.Second)
				continue
			}
			if draining != nil {
				draining.close()
			}
			rotation.Reset(s.config.Rotate)
			retry = 2 * time.Second
			draining = current
			current = next
			s.active.Store(next)
			deadline = time.After(s.config.Drain)
			rolled()
		}
	}
}
