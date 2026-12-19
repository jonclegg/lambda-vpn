package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckProfile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("requires non-root test user")
	}
	directory := t.TempDir()
	executable := filepath.Join(directory, "aws")
	// Stop before the test can open any network connections.
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nexit 42\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", directory)
	original := os.Args
	defer func() { os.Args = original }()
	os.Args = []string{"check", "https://example.invalid/"}
	t.Setenv("AWS_PROFILE", "vpn-user")
	if err := run(); err == nil || !strings.Contains(err.Error(), "function URL") {
		t.Fatal(err)
	}
	os.Args[1] = "https://test.lambda-url.eu-north-1.on.aws/"
	t.Setenv("AWS_PROFILE", "")
	if err := run(); err == nil || !strings.Contains(err.Error(), "AWS_PROFILE") {
		t.Fatal(err)
	}
	t.Setenv("AWS_PROFILE", "vpn-user")
	if err := run(); err == nil || !strings.Contains(err.Error(), `AWS profile "vpn-user": exit status 42`) {
		t.Fatal(err)
	}
}
