package main

import (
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
