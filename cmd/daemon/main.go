//go:build darwin

package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jonclegg/lambda-vpn/internal/mac"
	"github.com/jonclegg/lambda-vpn/internal/session"
	"github.com/jonclegg/lambda-vpn/internal/stack"
	"golang.org/x/net/dns/dnsmessage"
)

const socketPath = "/var/run/lambda-vpn.sock"

type exit struct{ Country, URL, Provider, GoogleKey string }
type settings struct {
	UID                           int
	AWSProfile, AWSCLI, GoogleCLI string
	IdleMinutes                   int
	Exits                         map[string]exit
}
type status struct {
	State     string            `json:"state"`
	Region    string            `json:"region"`
	Message   string            `json:"message"`
	Providers map[string]string `json:"providers"`
	Regions   map[string]string `json:"regions"`
	Hosts     map[string]string `json:"hosts"`
}

var releaseFailed = errors.New("could not release VPN routes")

type controller struct {
	sync.Mutex
	settings settings
	status   status
	stop     context.CancelFunc
	done     chan struct{}
}

func load(data []byte) (*controller, error) {
	var config settings
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, err
	}
	if config.UID < 1 || config.IdleMinutes < 1 || config.IdleMinutes > 1440 || len(config.Exits) == 0 {
		return nil, errors.New("provide a user UID, 1–1440 idle minutes and at least one exit")
	}
	regions := map[string]string{}
	providers := map[string]string{}
	hosts := map[string]string{}
	for region, e := range config.Exits {
		if strings.TrimSpace(e.Country) == "" {
			return nil, fmt.Errorf("missing country for %s", region)
		}
		switch e.Provider {
		case "Google Cloud":
			if err := config.sessionConfig(region).ValidateGoogle(); err != nil {
				return nil, fmt.Errorf("invalid Google exit for %s: %w", region, err)
			}
			providers[region] = "Google Cloud"
		case "", "AWS":
			if err := session.ValidateAWS(config.AWSProfile, config.AWSCLI); err != nil {
				return nil, err
			}
			if e.GoogleKey != "" || !regexp.MustCompile(`^[a-z]{2}-[a-z]+-[0-9]+$`).MatchString(region) || !regexp.MustCompile(`^https://[a-z0-9]+\.lambda-url\.`+region+`\.on\.aws/$`).MatchString(e.URL) {
				return nil, fmt.Errorf("invalid exit for %s", region)
			}
			providers[region] = "AWS"
		default:
			return nil, fmt.Errorf("unknown provider for %s", region)
		}
		regions[region] = e.Country
		hosts[region] = strings.TrimSuffix(strings.TrimPrefix(e.URL, "https://"), "/")
	}
	return &controller{settings: config, status: status{State: "off", Regions: regions, Providers: providers, Hosts: hosts}}, nil
}

func (s settings) sessionConfig(region string) session.Config {
	exit := s.Exits[region]
	config := session.Config{UID: s.UID, URL: exit.URL, Region: region, Control: mac.Protect,
		Drain: 65 * time.Second, Idle: time.Duration(s.IdleMinutes) * time.Minute}
	if exit.Provider == "Google Cloud" {
		config.GoogleCLI = s.GoogleCLI
		config.GoogleKey = exit.GoogleKey
		config.Rotate = 55 * time.Minute
	} else {
		config.AWSProfile = s.AWSProfile
		config.AWSCLI = s.AWSCLI
		config.Rotate = 13 * time.Minute
	}
	return config
}

func (c *controller) finish(region string, canceled bool, err error) {
	c.status.State = "off"
	c.status.Region = ""
	c.status.Message = ""
	if errors.Is(err, releaseFailed) {
		c.status.State = "blocked"
		c.status.Region = region
		c.status.Message = "Could not release VPN routes. Disconnect again to retry."
	} else if !canceled && err != nil {
		c.status.Message = err.Error()
		if !errors.Is(err, session.Idle) {
			c.status.State = "error"
		}
	}
}

func (c *controller) request(ctx context.Context, action, region string) status {
	c.Lock()
	defer c.Unlock()
	switch action {
	case "connect":
		if _, ok := c.settings.Exits[region]; ok && c.stop == nil && c.status.State != "blocked" && ctx.Err() == nil {
			run, cancel := context.WithCancel(ctx)
			c.stop = cancel
			c.done = make(chan struct{})
			c.status.State = "connecting"
			c.status.Region = region
			c.status.Message = ""
			go func() {
				err := c.run(run, region)
				c.Lock()
				defer c.Unlock()
				c.finish(region, run.Err() != nil, err)
				cancel()
				c.stop = nil
				close(c.done)
			}()
		}
	case "disconnect":
		if c.stop != nil {
			c.status.State = "disconnecting"
			c.stop()
		} else {
			if c.status.State == "blocked" {
				if err := mac.ReleaseRoutes(); err != nil {
					c.status.Message = "Could not release the previous VPN. " + err.Error()
					return c.status
				}
			}
			c.status.Region = ""
			c.status.State = "off"
			c.status.Message = ""
		}
	}
	return c.status
}
func (c *controller) run(ctx context.Context, region string) error {
	if err := mac.Prepare(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s, err := session.Start(ctx, c.settings.sessionConfig(region))
	if err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- s.Run(ctx, func() { log.Print("new exit ready") }) }()
	device, err := mac.Open(region)
	if err != nil {
		cancel()
		<-ended
		if mac.FilterPending() {
			return errors.Join(releaseFailed, err)
		}
		return err
	}
	err = c.forward(ctx, cancel, s, device, ended, region)
	if releaseError := mac.ReleaseRoutes(); releaseError != nil {
		return errors.Join(releaseFailed, err, releaseError)
	}
	return err
}
func (c *controller) forward(ctx context.Context, cancel context.CancelFunc, s *session.Session, device io.ReadWriteCloser, ended <-chan error, region string) error {
	var err error
	var ping func(context.Context, netip.Addr, []byte) error
	if c.settings.Exits[region].Provider == "Google Cloud" {
		ping = s.Ping
	}
	packets := make(chan error, 1)
	// Exercise the native system resolver with a unique name. Only accept a
	// connection after seeing that exact query enter the tunnel.
	probe := fmt.Sprintf("%x.example.com.", rand.Text()[:12])
	seen := make(chan struct{})
	failures := make(chan error, 1)
	signal := sync.OnceFunc(func() { close(seen) })
	go func() {
		packets <- stack.Run(ctx, device, func(ctx context.Context, network, address string) (net.Conn, error) {
			remote, err := s.Dial(ctx, network, address)
			if err != nil && address == "1.1.1.1:53" {
				select {
				case failures <- err:
				default:
				}
			}
			if err == nil && network == "udp" && address == "1.1.1.1:53" {
				return &dnsProbe{remote, probe, signal}, nil
			}
			return remote, err
		}, ping)
	}()
	check, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	go exec.CommandContext(check, "/usr/bin/dscacheutil", "-q", "host", "-a", "name", probe).Run()
	select {
	case <-seen:
		stop()
	case <-check.Done():
		cancel()
		packetError := <-packets
		sessionError := <-ended
		if sessionError != nil && !errors.Is(sessionError, context.Canceled) {
			return sessionError
		}
		if packetError != nil && !errors.Is(packetError, context.Canceled) {
			return packetError
		}
		select {
		case failure := <-failures:
			return fmt.Errorf("DNS flow: %w", failure)
		default:
		}
		return errors.New("system DNS query did not enter VPN")
	}
	c.Lock()
	c.status.State = "on"
	c.Unlock()
	select {
	case err = <-packets:
		if ctx.Err() == nil {
			c.block("Packet processing stopped. Disconnect to restore normal routing.")
			<-ctx.Done()
		}
		cancel()
		<-ended
	case err = <-ended:
		if ctx.Err() == nil && !errors.Is(err, session.Idle) {
			c.block("Tunnel lost. Disconnect to restore normal routing.")
			<-ctx.Done()
		}
		cancel()
		<-packets
	}
	return err
}

func (c *controller) block(message string) {
	c.Lock()
	defer c.Unlock()
	c.status.State = "blocked"
	c.status.Message = message
}

func (c *controller) serve(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	var request struct{ Action, Region string }
	if json.NewDecoder(io.LimitReader(conn, 1024)).Decode(&request) == nil {
		json.NewEncoder(conn).Encode(c.request(ctx, request.Action, request.Region))
	}
}
func main() {
	if len(os.Args) == 5 && os.Args[1] == "-hold-routes" {
		if err := mac.HoldRoutes(os.Args[2], os.Args[3], os.Args[4]); err != nil {
			fmt.Fprintln(os.Stdout, err)
			os.Exit(1)
		}
		return
	}
	path := "/etc/lambda-vpn.json"
	validate := len(os.Args) == 3 && os.Args[1] == "-validate"
	if validate {
		path = os.Args[2]
	}
	data, err := os.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	c, err := load(data)
	if err != nil {
		log.Fatal(err)
	}
	if validate {
		if c.settings.UID != os.Getuid() {
			log.Fatal("config UID must match installer user")
		}
		return
	}
	region, err := mac.RecoverRoutes()
	if err != nil {
		log.Fatal(err)
	}
	if region != "" || mac.FilterPending() {
		c.status.Region = region
		c.block("VPN service restarted. Disconnect to restore normal routing.")
	}
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{Control: mac.Protect}).DialContext(ctx, network+"4", "1.1.1.1:53")
	}}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	syscall.Umask(0077)
	if err = os.Remove(socketPath); err != nil && !os.IsNotExist(err) {
		log.Fatal(err)
	}
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		log.Fatal(err)
	}
	if err = os.Chmod(socketPath, 0600); err != nil {
		log.Fatal(err)
	}
	if err = os.Chown(socketPath, c.settings.UID, -1); err != nil {
		log.Fatal(err)
	}
	context.AfterFunc(ctx, func() { listener.Close() })
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() == nil {
				log.Fatal(err)
			}
			break
		}
		go c.serve(ctx, conn)
	}
	c.Lock()
	done := c.done
	c.Unlock()
	if done != nil {
		<-done
	}
}

type dnsProbe struct {
	net.Conn
	name   string
	signal func()
}

func (p *dnsProbe) Write(b []byte) (int, error) {
	var parser dnsmessage.Parser
	if _, err := parser.Start(b); err == nil {
		if question, err := parser.Question(); err == nil && strings.EqualFold(question.Name.String(), p.name) {
			p.signal()
		}
	}
	return p.Conn.Write(b)
}
