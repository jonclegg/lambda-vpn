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
	"net/netip"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/jonclegg/lambda-vpn/internal/flow"
	"github.com/jonclegg/lambda-vpn/internal/tunnel"
)

type Config struct {
	UID                  int
	AWSProfile, AWSCLI   string
	GoogleCLI, GoogleKey string
	Region, URL          string
	Control              func(string, string, syscall.RawConn) error
	Rotate, Drain, Idle  time.Duration
}
type link struct {
	replaced chan struct{}
	ping     func(context.Context, netip.Addr, []byte) error
	dial     func(context.Context, string, string, func()) (net.Conn, error)
	done     <-chan struct{}
	close    func()
}

var profileName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.@+=,:-]*$`)

func ValidateAWS(profile, executable string) error {
	if !profileName.MatchString(profile) {
		return errors.New("invalid AWSProfile")
	}
	return validateCLI(executable)
}

func validateCLI(executable string) error {
	if !filepath.IsAbs(executable) || filepath.Clean(executable) != executable || executable == "/" || strings.ContainsAny(executable, "\x00\r\n") {
		return errors.New("CLI must be an absolute executable path")
	}
	return nil
}

// Always run credential tools as the logged-in user, including during renewal.
func (c Config) userCommand(ctx context.Context, args ...string) ([]byte, error) {
	if c.UID <= 0 {
		return nil, errors.New("credentials require a non-root user")
	}
	if err := validateCLI(args[0]); err != nil {
		return nil, err
	}
	account, err := user.LookupId(strconv.Itoa(c.UID))
	if err != nil {
		return nil, err
	}
	if args[0] == c.GoogleCLI {
		args = append([]string{"/usr/bin/env", "CLOUDSDK_CORE_DISABLE_FILE_LOGGING=true", "CLOUDSDK_CORE_DISABLE_USAGE_REPORTING=true"}, args...)
	}
	if os.Geteuid() == 0 {
		// aws-vault must run in the logged-in user's keychain session.
		args = append([]string{"/bin/launchctl", "asuser", account.Uid, "/usr/bin/sudo", "-n", "-H", "-u", "#" + account.Uid, "--"}, args...)
	}
	command := exec.CommandContext(ctx, args[0], args[1:]...)
	command.WaitDelay = time.Second
	command.Dir = account.HomeDir
	command.Env = []string{"HOME=" + account.HomeDir, "PATH=/usr/bin:/bin:/opt/homebrew/bin:/usr/local/bin"}
	return command.Output()
}

func (c Config) credentials(ctx context.Context) (aws.Credentials, error) {
	if err := ValidateAWS(c.AWSProfile, c.AWSCLI); err != nil {
		return aws.Credentials{}, err
	}
	output, err := c.userCommand(ctx, c.AWSCLI, "configure", "export-credentials", "--profile", c.AWSProfile)

	if err != nil {
		return aws.Credentials{}, fmt.Errorf("could not load AWS profile %q: %w", c.AWSProfile, err)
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
	if c.GoogleCLI != "" {
		return c.openGoogle(setup)
	}
	key, err := c.credentials(setup)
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
	return &link{
		done: connection.Context().Done(),
		dial: func(ctx context.Context, network, address string, activity func()) (net.Conn, error) {
			return flow.Dial(ctx, connection, network, address, activity)
		},
		close: func() { connection.CloseWithError(0, "disconnected"); endpoint.Close(); response.Body.Close() },
	}, nil
}

type Session struct {
	config  Config
	refresh chan *link
	active  atomic.Pointer[link]
	last    atomic.Int64
}

func (s *Session) touch() { s.last.Store(time.Now().UnixNano()) }
func (s *Session) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	current := s.active.Load()
	if current == nil {
		return nil, net.ErrClosed
	}
	connection, err := current.dial(ctx, network, address, s.touch)
	if err == nil || ctx.Err() != nil || s.config.GoogleCLI != "" {
		return connection, err
	}
	// Retry only setup, before any user bytes have been sent. The exit answers
	// ordinary destination failures explicitly. A missing reply can mean a stale path.
	select {
	case <-current.done:
	default:
		var timeout net.Error
		if !errors.As(err, &timeout) || !timeout.Timeout() {
			return nil, err
		}
	}
	select {
	case s.refresh <- current:
	default:
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-current.replaced:
		next := s.active.Load()
		if next == nil {
			return nil, err
		}
		return next.dial(ctx, network, address, s.touch)
	case <-time.After(8 * time.Second):
		return nil, err
	}
}
func Start(ctx context.Context, c Config) (*Session, error) {
	first, err := c.open(ctx)
	if err != nil {
		return nil, err
	}
	first.replaced = make(chan struct{})
	s := &Session{config: c, refresh: make(chan *link, 1)}
	s.active.Store(first)
	s.touch()
	return s, nil
}

var Idle = errors.New("disconnected after inactivity")

func (s *Session) Run(ctx context.Context, rolled func()) error {
	return s.run(ctx, rolled, s.config.open)
}

func (s *Session) run(ctx context.Context, rolled func(), open func(context.Context) (*link, error)) error {
	current := s.active.Load()
	defer func() { s.active.Store(nil); close(current.replaced); current.close() }()
	var lastRecovery time.Time
	disconnected := current.done
	failures := 0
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
		case <-disconnected:
			if s.config.GoogleCLI != "" || time.Since(lastRecovery) < 30*time.Second {
				return errors.New("exit connection closed")
			}
			disconnected = nil
			lastRecovery = time.Now()
		case failed := <-s.refresh:
			if disconnected == nil || failed != current || time.Since(lastRecovery) < 30*time.Second {
				continue
			}
			lastRecovery = time.Now()
		case <-check.C:
			if time.Since(time.Unix(0, s.last.Load())) >= s.config.Idle {
				return Idle
			}
			continue
		case <-deadline:
			draining.close()
			draining = nil
			deadline = nil
			continue
		case <-rotation.C:
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		next, err := open(ctx)
		if err != nil {
			select {
			case <-current.done:
				disconnected = nil
			default:
			}
			if disconnected == nil {
				failures++
				if failures >= 3 {
					return fmt.Errorf("exit recovery failed: %w", err)
				}
			}
			log.Printf("exit replacement failed, retrying in %s: %v", retry, err)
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
		next.replaced = make(chan struct{})
		current = next
		disconnected = next.done
		failures = 0
		s.active.Store(next)
		close(draining.replaced)
		deadline = time.After(s.config.Drain)
		rolled()
	}
}

func (s *Session) Ping(ctx context.Context, address netip.Addr, payload []byte) error {
	current := s.active.Load()
	if current == nil || current.ping == nil {
		return net.ErrClosed
	}
	if err := current.ping(ctx, address, payload); err != nil {
		return err
	}
	s.touch()
	return nil
}
