// A short, authenticated WebSocket experiment. No arbitrary forwarding.
package main

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/hashicorp/yamux"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/websocket"
)

var targets = []string{"example.com", "www.cloudflare.com", "speed.cloudflare.com"}

func serve() error {
	handler := websocket.Handler(func(socket *websocket.Conn) {
		socket.PayloadType = websocket.BinaryFrame
		socket.SetDeadline(time.Now().Add(150 * time.Second))
		streams, err := yamux.Server(socket, nil)
		if err != nil {
			return
		}
		defer streams.Close()
		for {
			stream, err := streams.Accept()
			if err != nil {
				return
			}
			go forward(stream)
		}
	})
	server := http.Server{Addr: ":" + os.Getenv("PORT"), Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	return server.ListenAndServe()
}

func forward(stream net.Conn) {
	defer stream.Close()
	stream.SetDeadline(time.Now().Add(20 * time.Second))
	var command [1]byte
	if _, err := io.ReadFull(stream, command[:]); err != nil {
		return
	}
	switch command[0] {
	case 'd':
		queryDNS(stream)
	case 'p':
		fmt.Fprintln(stream, echo())
	default:
		if int(command[0]) >= len(targets) {
			return
		}
		upstream, err := net.DialTimeout("tcp4", targets[command[0]]+":443", 6*time.Second)
		if err != nil {
			return
		}
		defer upstream.Close()
		upstream.SetDeadline(time.Now().Add(20 * time.Second))
		go func() { io.Copy(upstream, stream); upstream.Close() }()
		io.Copy(stream, upstream)
	}
}

func echo() string {
	socket, err := icmp.ListenPacket("udp4", "0.0.0.0")
	if err != nil {
		return err.Error()
	}
	defer socket.Close()
	socket.SetDeadline(time.Now().Add(3 * time.Second))
	payload := []byte("cloud-run-trial")
	request := icmp.Message{Type: ipv4.ICMPTypeEcho, Body: &icmp.Echo{Seq: 1, Data: payload}}
	data, err := request.Marshal(nil)
	if err != nil {
		return err.Error()
	}
	if _, err = socket.WriteTo(data, &net.UDPAddr{IP: net.ParseIP("8.8.8.8")}); err != nil {
		return err.Error()
	}
	response := make([]byte, 1500)
	n, source, err := socket.ReadFrom(response)
	if err != nil {
		return err.Error()
	}
	reply, err := icmp.ParseMessage(1, response[:n])
	if err != nil {
		return err.Error()
	}
	body, ok := reply.Body.(*icmp.Echo)
	if !ok || reply.Type != ipv4.ICMPTypeEchoReply || !bytes.Equal(payload, body.Data) || body.Seq != 1 || !source.(*net.UDPAddr).IP.Equal(net.ParseIP("8.8.8.8")) {
		return "unexpected echo"
	}
	return "verified echo reply"
}
