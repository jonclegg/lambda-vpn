package session

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProfileCredentials(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "test aws")
	const stub = `#!/bin/sh
set -eu
test "$(id -u)" != 0
test "$#" = 4
test "$*" = "configure export-credentials --profile test.user+1@example.com"
test -z "${AWS_SECRET_ACCESS_KEY:-}"
echo '{"AccessKeyId":"stub","SecretAccessKey":"stub","SessionToken":"stub"}'
`
	if err := os.WriteFile(executable, []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_SECRET_ACCESS_KEY", "do-not-inherit")
	config := Config{AWSCLI: executable, AWSProfile: "test.user+1@example.com"}
	if _, err := config.credentials(t.Context()); err == nil {
		t.Fatal("accepted root user")
	}
	if os.Geteuid() == 0 {
		t.Skip("requires non-root test user")
	}
	config.UID = os.Getuid()
	key, err := config.credentials(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if key.SessionToken != "stub" {
		t.Fatal("session token lost")
	}
}
