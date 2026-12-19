package main

import (
	"context"
	"strings"
	"testing"
)

func TestConfig(t *testing.T) {
	valid := `{"AWSProfile":"default","AWSCLI":"/usr/local/bin/aws","UID":501,"IdleMinutes":15,"Exits":{"eu-north-1":{"Country":"Sweden","URL":"https://test.lambda-url.eu-north-1.on.aws/"}}}`
	c, err := load([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	if c.settings.AWSProfile != "default" || c.settings.AWSCLI != "/usr/local/bin/aws" {
		t.Fatal("configured profile or CLI ignored")
	}
	if c.request(context.Background(), "connect", "unknown").State != "off" {
		t.Fatal("unknown region accepted")
	}
	for _, bad := range []string{
		strings.Replace(valid, "501", "0", 1),
		strings.Replace(valid, "15", "0", 1),
		strings.Replace(valid, "on.aws", "on.aws.example", 1),
		strings.Replace(valid, "eu-north-1", "us-east-1", 1),
		strings.Replace(valid, `"AWSProfile":"default",`, "", 1),
		strings.Replace(valid, `"AWSCLI":"/usr/local/bin/aws",`, "", 1),
		strings.Replace(valid, "default", "--help", 1),
		strings.Replace(valid, "default", "other user", 1),
		strings.Replace(valid, "/usr/local/bin/aws", "aws", 1),
		strings.Replace(valid, "/usr/local/bin/aws", "/", 1),
		strings.Replace(valid, "/usr/local/bin/aws", "/tmp/../bin/aws", 1),
		strings.Replace(valid, "/usr/local/bin/aws", `/bin/aws\u0000`, 1),
	} {
		if _, err := load([]byte(bad)); err == nil {
			t.Error("accepted invalid config", bad)
		}
	}
}
