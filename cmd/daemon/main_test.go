package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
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

func TestProviders(t *testing.T) {
	const key = "12345678901234567890123456789012"
	google := `{"UID":501,"GoogleCLI":"/opt/homebrew/bin/gcloud","IdleMinutes":15,"Exits":{"europe-north2":{"Provider":"Google Cloud","Country":"Sweden","URL":"https://vpn-123.europe-north2.run.app","GoogleKey":"` + key + `"}}}`
	for _, bad := range []string{strings.Replace(google, key, "short", 1), strings.Replace(google, "Google Cloud", "Other", 1), strings.Replace(google, "run.app", "run.app.example", 1), strings.Replace(google, "north2", "north1", 1), strings.Replace(google, "/opt/homebrew/bin/", "", 1)} {
		if _, err := load([]byte(bad)); err == nil {
			t.Fatal("accepted invalid Google settings")
		}
	}
	if _, err := load([]byte(google)); err != nil {
		t.Fatal(err)
	}
	mixed := strings.Replace(google, `"Exits":{`, `"AWSProfile":"test","AWSCLI":"/bin/aws","Exits":{"eu-north-1":{"Country":"Sweden","URL":"https://abc.lambda-url.eu-north-1.on.aws/"},`, 1)
	c, err := load([]byte(mixed))
	if err != nil {
		t.Fatal(err)
	}
	aws := c.settings.sessionConfig("eu-north-1")
	cloud := c.settings.sessionConfig("europe-north2")
	if cloud.GoogleKey != key || cloud.AWSCLI != "" || cloud.Rotate != 55*time.Minute || aws.GoogleCLI != "" || aws.Rotate != 13*time.Minute {
		t.Fatal("wrong provider configuration")
	}
	status := c.request(t.Context(), "status", "")
	if status.Hosts["eu-north-1"] != "abc.lambda-url.eu-north-1.on.aws" || status.Hosts["europe-north2"] != "vpn-123.europe-north2.run.app" {
		t.Fatal("expected only validated host names for latency checks")
	}
	encoded, err := json.Marshal(status)
	if err != nil || strings.Contains(string(encoded), key) || status.Providers["eu-north-1"] != "AWS" || status.Providers["europe-north2"] != "Google Cloud" {
		t.Fatal("invalid provider status")
	}
}

func TestRestartBlocksNewConnection(t *testing.T) {
	c := controller{settings: settings{Exits: map[string]exit{"eu-north-1": {}}}, status: status{State: "blocked", Region: "eu-north-1"}}
	if state := c.request(t.Context(), "connect", "eu-north-1"); state.State != "blocked" || c.stop != nil {
		t.Fatal("new connection replaced crash guard")
	}
}

func TestDisconnectReportsRouteFailure(t *testing.T) {
	c := controller{}
	c.finish("eu-north-1", true, errors.Join(context.Canceled, releaseFailed))
	if c.status.State != "blocked" || c.status.Region != "eu-north-1" || c.status.Message == "" {
		t.Fatal("disconnect hid a route cleanup failure", c.status)
	}
	c.finish("eu-north-1", true, context.Canceled)
	if c.status.State != "off" || c.status.Region != "" || c.status.Message != "" {
		t.Fatal("successful disconnect did not clear the warning", c.status)
	}
}

func TestDisconnectFromBlocked(t *testing.T) {
	run, stop := context.WithCancel(t.Context())
	defer stop()
	c := controller{stop: stop, status: status{State: "blocked"}}
	if result := c.request(t.Context(), "disconnect", ""); result.State != "disconnecting" || run.Err() == nil {
		t.Fatal("disconnect was not acknowledged", result)
	}
	c.finish("eu-north-1", true, releaseFailed)
	if c.status.State != "blocked" {
		t.Fatal("must allow retry after failed cleanup")
	}
}
