package mac

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFilterSyntax(t *testing.T) {
	if _, err := filterRules("utun1\npass all"); err == nil {
		t.Fatal("invalid interface")
	}
	rules, err := filterRules("utun17")
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command("/sbin/pfctl", "-nv", "-a", filterAnchor, "-f", "-")
	command.Stdin = strings.NewReader(rules)
	output, err := command.CombinedOutput()
	if err != nil || strings.Count(string(output), "block drop out quick on ! utun17") != 8 {
		t.Fatal(err, string(output))
	}
}

func TestFilterLifecycle(t *testing.T) {
	for _, failure := range []string{"", "load", "remove", "anchor"} {
		t.Run("failure-"+failure, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "token")
			var held, loaded bool
			filter := packetFilter{path, func(input string, args ...string) (string, error) {
				switch strings.Join(args, " ") {
				case "-sr":
					if failure == "anchor" {
						return "", nil
					}
					return "anchor \"com.apple/*\" all\n", nil
				case "-E":
					if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
						t.Fatal("published an incomplete reference")
					}
					held = true
					return "pf enabled\nToken : 1234\n", nil
				case "-a " + filterAnchor + " -f -":
					if !held || !strings.Contains(input, "! utun1 ") {
						t.Fatal("invalid install")
					}
					if failure == "load" {
						return "", errors.New("load failed")
					}
					loaded = true
				case "-a " + filterAnchor + " -F rules":
					if failure == "remove" {
						return "", errors.New("cleanup failed")
					}
					loaded = false
				case "-X 1234":
					if loaded || !held {
						t.Fatal("invalid reference release")
					}
					held = false
				default:
					t.Fatal(args)
				}
				return "", nil
			}}
			err := filter.install("utun1")
			if failure == "load" || failure == "anchor" {
				if err == nil {
					t.Fatal("accepted failed setup")
				}
			} else {
				if err != nil || !loaded {
					t.Fatal(err)
				}
				if failure == "remove" {
					if filter.remove() == nil || !held || !loaded {
						t.Fatal("lost cleanup reference")
					}
					failure = ""
				}
				if err := filter.remove(); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) || held || loaded {
				t.Fatal("leaked filter")
			}
		})
	}
}
