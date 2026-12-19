package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/hashicorp/yamux"
	"github.com/jonclegg/lambda-vpn/internal/session"
	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/websocket"
)

func main() {
	if os.Getenv("PORT") != "" {
		log.Fatal(serve())
	}
	if len(os.Args) != 2 {
		log.Fatal("provide a Cloud Run or Lambda URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	if err := run(ctx, os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

type openStream func(byte) (net.Conn, error)

func run(ctx context.Context, endpoint string) error {
	address, err := url.Parse(endpoint)
	if err != nil || address.Scheme != "https" || address.User != nil {
		return fmt.Errorf("invalid service URL")
	}
	var open openStream
	var start time.Time
	switch {
	case strings.HasSuffix(address.Host, ".run.app"):
		token, err := exec.CommandContext(ctx, "gcloud", "auth", "print-identity-token").Output()
		if err != nil {
			return err
		}
		config, err := websocket.NewConfig("wss://"+address.Host+"/", "https://"+address.Host)
		if err != nil {
			return err
		}
		config.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
		start = time.Now()
		socket, err := config.DialContext(ctx)
		if err != nil {
			return err
		}
		socket.PayloadType = websocket.BinaryFrame
		defer socket.Close()
		streams, err := yamux.Client(socket, nil)
		if err != nil {
			return err
		}
		defer streams.Close()
		open = func(index byte) (net.Conn, error) {
			stream, err := streams.Open()
			if err != nil {
				return nil, err
			}
			stream.SetDeadline(time.Now().Add(15 * time.Second))
			if _, err = stream.Write([]byte{index}); err != nil {
				stream.Close()
				return nil, err
			}
			return stream, nil
		}
	case strings.HasSuffix(address.Host, ".lambda-url.eu-north-1.on.aws"):
		cli, err := exec.LookPath("aws")
		if err != nil {
			return err
		}
		start = time.Now()
		vpn, err := session.Start(ctx, session.Config{UID: os.Getuid(), AWSProfile: os.Getenv("AWS_PROFILE"), AWSCLI: cli, Region: "eu-north-1", URL: endpoint, Rotate: 13 * time.Minute, Drain: time.Minute, Idle: time.Minute})
		if err != nil {
			return err
		}
		ctx, stop := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- vpn.Run(ctx, func() {}) }()
		defer func() { stop(); <-done }()
		open = func(index byte) (net.Conn, error) {
			if index == 'd' {
				return vpn.Dial(ctx, "udp", "8.8.8.8:53")
			}
			ip, err := lookup(open, targets[index])
			if err != nil {
				return nil, err
			}
			return vpn.Dial(ctx, "tcp", ip+":443")
		}
	default:
		return fmt.Errorf("unsupported endpoint")
	}
	fmt.Println("setup", time.Since(start))
	success := 0
	for round := 0; round < 2; round++ {
		if round == 1 {
			time.Sleep(15 * time.Second)
		}
		for _, path := range []string{"example.com/", "www.cloudflare.com/cdn-cgi/trace", "example.com/", "speed.cloudflare.com/__down?bytes=1000000", "example.com/"} {
			if err := fetch(ctx, open, path); err != nil {
				fmt.Println("failed", err)
			} else {
				success++
			}
		}
	}
	fmt.Println("HTTPS successes", success, "of 10")
	_, dnsError := lookup(open, "example.com")
	if dnsError != nil {
		fmt.Println("UDP DNS", dnsError)
	} else {
		fmt.Println("UDP DNS verified")
	}
	if strings.HasSuffix(address.Host, ".run.app") {
		ping, err := open('p')
		if err != nil {
			return err
		}
		defer ping.Close()
		output, err := io.ReadAll(ping)
		if err != nil {
			return err
		}
		if string(output) != "verified echo reply\n" {
			return fmt.Errorf("ICMP failed: %q", output)
		}
		fmt.Printf("ICMP %s", output)
	}
	if success != 10 || dnsError != nil {
		return fmt.Errorf("incomplete trial")
	}
	return nil
}

func fetch(ctx context.Context, open openStream, path string) error {
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(_ context.Context, _, address string) (net.Conn, error) {
		for index, host := range targets {
			if address == host+":443" {
				return open(byte(index))
			}
		}
		return nil, fmt.Errorf("unlisted destination")
	}}
	client := http.Client{Transport: transport, Timeout: 15 * time.Second}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://"+path, nil)
	if err != nil {
		return err
	}
	start := time.Now()
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1000001))
	if err != nil {
		return err
	}
	fmt.Println(path, res.StatusCode, len(body), time.Since(start))
	if res.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	if strings.Contains(path, "/trace") {
		for _, line := range strings.Split(string(body), "\n") {
			if strings.HasPrefix(line, "loc=") {
				fmt.Println(line)
				if line != "loc=SE" {
					return fmt.Errorf("expected Sweden")
				}
				return nil
			}
		}
		return fmt.Errorf("missing location")
	}
	if strings.HasPrefix(path, "speed.") && len(body) != 1000000 {
		return fmt.Errorf("unexpected length")
	}
	return nil
}

func question(host string) []byte {
	message := dnsmessage.Message{Header: dnsmessage.Header{ID: 3947, RecursionDesired: true}, Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName(host + "."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}}}
	data, err := message.Pack()
	if err != nil {
		panic(err)
	}
	return data
}

func queryDNS(stream net.Conn) {
	data, err := io.ReadAll(io.LimitReader(stream, int64(len(question("example.com")))))
	if err != nil || !bytes.Equal(data, question("example.com")) {
		return
	}
	conn, err := net.DialTimeout("udp4", "8.8.8.8:53", time.Second)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(4 * time.Second))
	if _, err = conn.Write(data); err != nil {
		return
	}
	buffer := make([]byte, 4096)
	if n, err := conn.Read(buffer); err == nil {
		stream.Write(buffer[:n])
	}
}

func lookup(open openStream, host string) (string, error) {
	conn, err := open('d')
	if err != nil {
		return "", err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(6 * time.Second))
	if _, err = conn.Write(question(host)); err != nil {
		return "", err
	}
	data := make([]byte, 4096)
	n, err := conn.Read(data)
	if err != nil {
		return "", err
	}
	var result dnsmessage.Message
	if err = result.Unpack(data[:n]); err != nil {
		return "", err
	}
	if result.ID != 3947 || !result.Response {
		return "", fmt.Errorf("unexpected DNS response")
	}
	for _, answer := range result.Answers {
		if a, ok := answer.Body.(*dnsmessage.AResource); ok {
			return net.IP(a.A[:]).String(), nil
		}
	}
	return "", fmt.Errorf("no address")
}
