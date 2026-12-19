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
	for profile, want := range map[string]string{"": "default", "vpn-user": "vpn-user"} {
		t.Setenv("AWS_PROFILE", profile)
		err := run()
		if err == nil || !strings.Contains(err.Error(), `AWS profile "`+want+`": exit status 42`) {
			t.Errorf("profile %q: %v", profile, err)
		}
	}
}
