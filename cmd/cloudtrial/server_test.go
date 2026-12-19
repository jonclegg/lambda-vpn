package main

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func TestRejectUnknownCommandsAndUnapprovedDNS(t *testing.T) {
	for _, input := range [][]byte{{byte(len(targets))}, {255}, append([]byte{'d'}, question("invalid.com")...)} {
		client, server := net.Pipe()
		client.SetDeadline(time.Now().Add(time.Second))
		go forward(server)
		if _, err := client.Write(input); err != nil {
			t.Fatal(err)
		}
		if _, err := client.Read(make([]byte, 1)); err != io.EOF {
			t.Fatalf("expected rejection, got %v", err)
		}
		client.Close()
	}
}

func TestSplitDNSResponse(t *testing.T) {
	client, server := net.Pipe()
	go func() {
		defer server.Close()
		data := question("example.com")
		if _, err := io.ReadFull(server, data); err != nil {
			return
		}
		data[2] |= 0x80
		data[7] = 1
		server.Write(data)
		server.Write([]byte{0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 30, 0, 4, 192, 0, 2, 1})
	}()
	address, err := lookup(t.Context(), func(context.Context, byte) (net.Conn, error) { return client, nil }, "example.com", true)
	if err != nil || address != "192.0.2.1" {
		t.Fatalf("result %q, %v", address, err)
	}
}
