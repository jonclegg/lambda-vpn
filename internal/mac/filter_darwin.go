package mac

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Use the wildcard anchor in the stock macOS ruleset. Never reload pf.conf,
// flush other rules or states, or disable PF globally.
const filterAnchor = "com.apple/000.lambda-vpn"
const filterReference = "/var/run/lambda-vpn.pf"

type packetFilter struct {
	reference string
	command   func(string, ...string) (string, error)
}

func systemFilter() packetFilter {
	return packetFilter{filterReference, func(input string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		command := exec.CommandContext(ctx, "/sbin/pfctl", args...)
		command.Stdin = strings.NewReader(input)
		output, err := command.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("packet filter: %w: %s", err, output)
		}
		return string(output), nil
	}}
}

func filterRules(name string) (string, error) {
	if !regexp.MustCompile(`^utun[0-9]+$`).MatchString(name) {
		return "", errors.New("invalid tunnel interface")
	}
	// Root owns the physical IPv4 control and transport sockets. Match
	// unowned traffic explicitly, including forwarded TCP and UDP packets.
	return fmt.Sprintf(`block drop out quick on ! %[1]s inet proto { tcp, udp } from any to ! 127.0.0.0/8 user { != root, unknown }
block drop out quick on ! %[1]s inet6 proto { tcp, udp } from any to ! ::1
block drop out quick on ! %[1]s inet proto icmp from any to ! 127.0.0.0/8 icmp-type echoreq
block drop out quick on ! %[1]s inet6 proto ipv6-icmp from any to ! ::1 icmp6-type echoreq
`, name), nil
}

func (filter packetFilter) install(name string) error {
	rules, err := filterRules(name)
	if err != nil {
		return err
	}
	active, err := filter.command("", "-sr")
	if err != nil {
		return err
	}
	if !regexp.MustCompile(`(?m)^anchor "com\.apple/\*" all\s*$`).MatchString(active) {
		return errors.New("missing macOS packet filter anchor")
	}
	file, err := os.CreateTemp(filepath.Dir(filter.reference), ".lambda-vpn-pf-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	output, err := filter.command("", "-E")
	if err != nil {
		return errors.Join(err, file.Close())
	}
	match := regexp.MustCompile(`(?m)^Token\s*:\s*([0-9]+)\s*$`).FindStringSubmatch(output)
	if match == nil {
		return errors.Join(errors.New("missing PF reference token"), file.Close())
	}
	token := match[1]
	_, writeError := file.WriteString(token)
	if err = errors.Join(writeError, file.Close()); err == nil {
		// Publish a complete reference without replacing a previous owner's token.
		err = os.Link(file.Name(), filter.reference)
	}
	if err != nil {
		_, releaseError := filter.command("", "-X", token)
		return errors.Join(err, releaseError)
	}
	if _, err = filter.command(rules, "-a", filterAnchor, "-f", "-"); err != nil {
		return errors.Join(err, filter.remove())
	}
	return nil
}

// Persist the enable reference so an explicit disconnect can retry cleanup
// even if the route owner was killed. Only release our own PF reference.
func (filter packetFilter) remove() error {
	token, err := os.ReadFile(filter.reference)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !regexp.MustCompile(`^[0-9]+$`).Match(token) {
		return errors.New("invalid packet filter reference")
	}
	if _, err = filter.command("", "-a", filterAnchor, "-F", "rules"); err != nil {
		return err
	}
	if _, err = filter.command("", "-X", string(token)); err != nil {
		return err
	}
	return os.Remove(filter.reference)
}

func FilterPending() bool {
	_, err := os.Stat(filterReference)
	return !errors.Is(err, os.ErrNotExist)
}
