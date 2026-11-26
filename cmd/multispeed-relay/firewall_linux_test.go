//go:build linux

package main

import (
	"errors"
	"strings"
	"testing"
)

// fakeRunner records the commands openFirewall issues and lets a test say which
// ones should fail, without touching the real host.
type fakeRunner struct {
	available map[string]bool
	fail      map[string]error
	calls     []string
}

func newFakeRunner(tools ...string) *fakeRunner {
	f := &fakeRunner{available: map[string]bool{}, fail: map[string]error{}}
	for _, tool := range tools {
		f.available[tool] = true
	}
	return f
}

func (f *fakeRunner) key(name string, args []string) string {
	return strings.TrimSpace(name + " " + strings.Join(args, " "))
}

func (f *fakeRunner) LookPath(name string) (string, error) {
	if f.available[name] {
		return "/usr/bin/" + name, nil
	}
	return "", errors.New("not found")
}

func (f *fakeRunner) Run(name string, args ...string) error {
	key := f.key(name, args)
	f.calls = append(f.calls, key)
	return f.fail[key]
}

func (f *fakeRunner) CombinedOutput(name string, args ...string) ([]byte, error) {
	key := f.key(name, args)
	f.calls = append(f.calls, key)
	if name == "ufw" && len(args) == 1 && args[0] == "status" {
		return []byte("Status: active\n"), f.fail[key]
	}
	return nil, f.fail[key]
}

func (f *fakeRunner) count(prefix string) int {
	n := 0
	for _, call := range f.calls {
		if strings.HasPrefix(call, prefix) {
			n++
		}
	}
	return n
}

func quietLog() firewallLog {
	return firewallLog{Stdout: func(string) {}, Stderr: func(string) {}}
}

// The rule is inserted once; a second run sees -C succeed and changes nothing,
// so repeated bootstraps do not stack duplicate ACCEPT rules.
func TestOpenFirewallIsIdempotent(t *testing.T) {
	run := newFakeRunner("iptables")
	log := quietLog()

	if err := openFirewall(run, log, 7443); err != nil {
		t.Fatalf("first run: %v", err)
	}
	if got := run.count("iptables -I"); got != 1 {
		t.Fatalf("first run inserted the rule %d times: %v", got, run.calls)
	}

	// Simulate the rule now existing: -C succeeds.
	run.fail = map[string]error{
		"iptables -C INPUT -p udp --dport 7443 -j ACCEPT": nil,
	}
	before := run.count("iptables -I")
	if err := openFirewall(run, log, 7443); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if after := run.count("iptables -I"); after != before {
		t.Fatalf("second run inserted the rule again: %v", run.calls)
	}
}

func TestOpenFirewallChecksBeforeInserting(t *testing.T) {
	run := newFakeRunner("iptables")
	if err := openFirewall(run, quietLog(), 7443); err != nil {
		t.Fatal(err)
	}
	if len(run.calls) < 2 {
		t.Fatalf("expected a -C check before -I, got %v", run.calls)
	}
	if !strings.HasPrefix(run.calls[0], "iptables -C ") {
		t.Fatalf("first command was %q, want an iptables -C check", run.calls[0])
	}
	if !strings.HasPrefix(run.calls[1], "iptables -I INPUT 1 ") {
		t.Fatalf("second command was %q, want an insert into INPUT", run.calls[1])
	}
	if !strings.Contains(run.calls[1], "--dport 7443") {
		t.Fatalf("insert did not name the port: %q", run.calls[1])
	}
}

func TestOpenFirewallPersistsOnlyWhenRuleWasAdded(t *testing.T) {
	run := newFakeRunner("iptables", "netfilter-persistent")
	if err := openFirewall(run, quietLog(), 7443); err != nil {
		t.Fatal(err)
	}
	if got := run.count("netfilter-persistent save"); got != 1 {
		t.Fatalf("persisted %d times, want 1: %v", got, run.calls)
	}

	// Rule already present: no insert, so no save either.
	again := newFakeRunner("iptables", "netfilter-persistent")
	again.fail = map[string]error{"iptables -C INPUT -p udp --dport 7443 -j ACCEPT": nil}
	if err := openFirewall(again, quietLog(), 7443); err != nil {
		t.Fatal(err)
	}
	if got := again.count("netfilter-persistent save"); got != 0 {
		t.Fatalf("saved the ruleset %d times when nothing changed: %v", got, again.calls)
	}
}

func TestOpenFirewallUsesUFWWhenActive(t *testing.T) {
	run := newFakeRunner("ufw")
	if err := openFirewall(run, quietLog(), 7443); err != nil {
		t.Fatal(err)
	}
	if got := run.count("ufw allow 7443/udp"); got != 1 {
		t.Fatalf("ufw allow issued %d times: %v", got, run.calls)
	}
	if run.count("iptables") != 0 {
		t.Fatalf("touched iptables without it being installed: %v", run.calls)
	}
}

func TestOpenFirewallSkipsInactiveUFW(t *testing.T) {
	run := struct{ *fakeRunner }{newFakeRunner("ufw")}
	run.fail = map[string]error{"ufw status": errors.New("inactive")}
	if err := openFirewall(run, quietLog(), 7443); err != nil {
		t.Fatal(err)
	}
	if got := run.count("ufw allow"); got != 0 {
		t.Fatalf("allowed a port in an inactive ufw: %v", run.calls)
	}
}

// A firewall that refuses the change must not abort the bootstrap: the relay
// may still be reachable, so the caller gets a warning-shaped error only.
func TestOpenFirewallReportsFailureWithoutPanicking(t *testing.T) {
	run := newFakeRunner("iptables")
	run.fail = map[string]error{
		"iptables -I INPUT 1 -p udp --dport 7443 -j ACCEPT": errors.New("permission denied"),
	}
	var stderr strings.Builder
	err := openFirewall(run, firewallLog{Stdout: func(string) {}, Stderr: func(s string) { stderr.WriteString(s) }}, 7443)
	if err == nil {
		t.Fatal("reported success when iptables refused the rule")
	}
	if !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("error does not carry the cause: %v", err)
	}
	if !strings.Contains(stderr.String(), "warning") {
		t.Fatalf("no warning was printed: %q", stderr.String())
	}
	if run.count("netfilter-persistent") != 0 {
		t.Fatalf("saved the ruleset after a failed insert: %v", run.calls)
	}
}

func TestOpenFirewallRejectsBadPort(t *testing.T) {
	run := newFakeRunner("iptables")
	for _, port := range []int{0, -1, 65536} {
		if err := openFirewall(run, quietLog(), port); err == nil {
			t.Fatalf("accepted port %d", port)
		}
	}
	if len(run.calls) != 0 {
		t.Fatalf("ran commands for an invalid port: %v", run.calls)
	}
}
