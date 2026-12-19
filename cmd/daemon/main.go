//go:build darwin

package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/net/dns/dnsmessage"
	"io"
	"log"
	"net"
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
)

const socketPath = "/var/run/stealthbox-vpn.sock"

type exit struct{ Country, URL string }
type settings struct {
	UID                int
	AWSProfile, AWSCLI string
	IdleMinutes        int
	Exits              map[string]exit
}
type status struct {
	State   string            `json:"state"`
	Region  string            `json:"region"`
	Message string            `json:"message"`
	Regions map[string]string `json:"regions"`
}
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
	if err := session.ValidateAWS(config.AWSProfile, config.AWSCLI); err != nil {
		return nil, err
	}
	regions := map[string]string{}
	for region, e := range config.Exits {
		if !regexp.MustCompile(`^[a-z]{2}-[a-z]+-[0-9]+$`).MatchString(region) || e.Country == "" || !regexp.MustCompile(`^https://[a-z0-9]+\.lambda-url\.`+region+`\.on\.aws/$`).MatchString(e.URL) {
			return nil, fmt.Errorf("invalid exit for %s", region)
		}
		regions[region] = e.Country
	}
	return &controller{settings: config, status: status{State: "off", Regions: regions}}, nil
}
func (c *controller) request(ctx context.Context, action, region string) status {
	c.Lock()
	defer c.Unlock()
	switch action {
	case "connect":
		if _, ok := c.settings.Exits[region]; ok && c.stop == nil && ctx.Err() == nil {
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
				c.status.State = "off"
				c.status.Region = ""
				c.status.Message = ""
				if run.Err() == nil && err != nil {
					c.status.Message = err.Error()
					if !errors.Is(err, session.Idle) {
						c.status.State = "error"
					}
				}
				cancel()
				c.stop = nil
				close(c.done)
			}()
		}
	case "disconnect":
		if c.stop != nil {
			c.stop()
		} else {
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
	s, err := session.Start(ctx, session.Config{
		UID: c.settings.UID, AWSProfile: c.settings.AWSProfile, AWSCLI: c.settings.AWSCLI,
		URL: c.settings.Exits[region].URL, Region: region, Control: mac.Protect,
		Rotate: 13 * time.Minute, Drain: 65 * time.Second, Idle: time.Duration(c.settings.IdleMinutes) * time.Minute,
	})
	if err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- s.Run(ctx, func() { log.Print("new exit ready") }) }()
	device, err := mac.Open()
	if err != nil {
		cancel()
		<-ended
		return err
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
		})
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
		cancel()
		<-ended
	case err = <-ended:
		if ctx.Err() == nil && !errors.Is(err, session.Idle) {
			// Leave the device and its routes in place until the user explicitly disconnects.
			c.Lock()
			c.status.State = "blocked"
			c.status.Message = "Tunnel lost. Disconnect to restore normal routing. " + err.Error()
			c.Unlock()
			select {
			case <-ctx.Done():
			case failure := <-packets:
				return failure
			}
		}
		cancel()
		<-packets
	}
	return err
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
	path := "/etc/stealthbox-vpn.json"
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
