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

func TestGoogleCheckSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	directory := filepath.Join(home, "Library/Application Support/Lambda VPN")
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}
	settings := `{"GoogleCLI":"/bin/gcloud","Exits":{"europe-north2":{"Provider":"Google Cloud","URL":"https://test-123.europe-north2.run.app","GoogleKey":"12345678901234567890123456789012"}}}`
	if err := os.WriteFile(filepath.Join(directory, "config.json"), []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	original := os.Args
	defer func() { os.Args = original }()
	os.Args = []string{"check", "--google", "europe-north2"}
	config, err := checkConfig()
	if err != nil || config.GoogleCLI != "/bin/gcloud" || config.AWSCLI != "" {
		t.Fatal("Google check configuration", err)
	}
	os.Args[2] = "eu-north-1"
	if _, err := checkConfig(); err == nil {
		t.Fatal("accepted an unknown Google region")
	}
}
