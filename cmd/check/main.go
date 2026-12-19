package main

import (
	"context"
	"fmt"
	"github.com/jonclegg/lambda-vpn/internal/session"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

type packet struct{ net.Conn }

func (p packet) ReadFrom(b []byte) (int, net.Addr, error) {
	n, e := p.Read(b)
	return n, p.RemoteAddr(), e
}
func (p packet) WriteTo(b []byte, _ net.Addr) (int, error) { return p.Write(b) }
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	if len(os.Args) != 2 {
		return fmt.Errorf("usage: check FUNCTION_URL")
	}
	executable, err := exec.LookPath("aws")
	if err != nil {
		return err
	}
	profile := os.Getenv("AWS_PROFILE")
	if profile == "" {
		return fmt.Errorf("set AWS_PROFILE to your client profile")
	}
	match := regexp.MustCompile(`^https://[a-z0-9]+\.lambda-url\.([a-z]{2}-[a-z]+-[0-9]+)\.on\.aws/$`).FindStringSubmatch(os.Args[1])
	if match == nil {
		return fmt.Errorf("expected an HTTPS Lambda function URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	start := time.Now()
	s, err := session.Start(ctx, session.Config{
		UID: os.Getuid(), AWSProfile: profile, AWSCLI: executable,
		URL: os.Args[1], Region: match[1],
		Rotate: 25 * time.Second, Drain: 12 * time.Second, Idle: 12 * time.Second,
	})
	if err != nil {
		return err
	}
	fmt.Println("connected", time.Since(start))
	rolled := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() { defer close(done); done <- s.Run(ctx, func() { rolled <- struct{}{} }) }()
	defer func() { cancel(); <-done }()
	resolver := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		c, err := s.Dial(ctx, network, "1.1.1.1:53")
		if err == nil && network == "udp" {
			return packet{c}, nil
		}
		return c, err
	}}
	client := http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := resolver.LookupNetIP(ctx, "ip4", host)
		if err != nil {
			return nil, err
		}
		return s.Dial(ctx, "tcp", net.JoinHostPort(ips[0].String(), port))
	}}}
	persistent := http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DialContext: client.Transport.(*http.Transport).DialContext}}
	defer persistent.CloseIdleConnections()
	var previous net.Conn
	checkExisting := func() error {
		var current net.Conn
		trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) { current = info.Conn }}
		request, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), "GET", "https://example.com/", nil)
		if err != nil {
			return err
		}
		response, err := persistent.Do(request)
		if err != nil {
			return err
		}
		defer response.Body.Close()
		if _, err := io.Copy(io.Discard, response.Body); err != nil {
			return err
		}
		if response.StatusCode != 200 || current == nil || previous != nil && current != previous {
			return fmt.Errorf("existing HTTPS connection lost")
		}
		previous = current
		return nil
	}
	get := func(url string) error {
		start := time.Now()
		response, err := client.Get(url)
		if err != nil {
			return err
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		fmt.Println(url, response.Status, len(body), time.Since(start))
		if strings.HasSuffix(url, "/trace") {
			for _, line := range strings.Split(string(body), "\n") {
				if strings.HasPrefix(line, "loc=") {
					fmt.Println("exit", line)
				}
			}
		}
		if response.StatusCode != 200 {
			return fmt.Errorf("HTTP %s", response.Status)
		}
		return err
	}
	for _, url := range []string{"https://checkip.amazonaws.com/", "https://example.com/", "https://www.cloudflare.com/cdn-cgi/trace"} {
		if err := get(url); err != nil {
			return err
		}
	}
	for {
		select {
		case <-rolled:
			fmt.Println("rotated", time.Since(start))
			if previous == nil {
				return fmt.Errorf("no existing connection")
			}
			if err := checkExisting(); err != nil {
				return err
			}
			fmt.Println("existing HTTPS connection survived handover")
			if err := get("https://example.com/"); err != nil {
				return err
			}
			err := <-done

			if err != session.Idle {
				return err
			}
			fmt.Println("idle disconnect", time.Since(start))
			return nil
		case err := <-done:

			return err
		case <-time.After(4 * time.Second):
			if err := checkExisting(); err != nil {
				return err
			}
			if err := get("https://example.com/"); err != nil {
				return err
			}
		}
	}
}
