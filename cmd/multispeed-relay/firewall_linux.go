//go:build linux

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// commandRunner abstracts the host utilities the bootstrap calls so the
// firewall logic can be tested without root or a real iptables.
type commandRunner interface {
	LookPath(name string) (string, error)
	Run(name string, args ...string) error
	CombinedOutput(name string, args ...string) ([]byte, error)
}

// execRunner runs real commands on the host.
type execRunner struct{}

func (execRunner) LookPath(name string) (string, error) { return exec.LookPath(name) }

func (execRunner) Run(name string, args ...string) error { return exec.Command(name, args...).Run() }

func (execRunner) CombinedOutput(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).CombinedOutput()
}

// firewallLog receives the human-readable outcome of openFirewall. It is a
// function rather than direct printing so bootstrap output and tests share one
// code path.
type firewallLog struct {
	Stdout func(string)
	Stderr func(string)
}

func (l firewallLog) info(format string, a ...any) {
	if l.Stdout != nil {
		l.Stdout(fmt.Sprintf(format, a...))
	}
}

func (l firewallLog) warn(format string, a ...any) {
	if l.Stderr != nil {
		l.Stderr(fmt.Sprintf(format, a...))
	}
}

// openFirewall opens the relay's UDP port in the host firewall. It is safe to
// call repeatedly: ufw treats a duplicate allow as a no-op, and the iptables
// rule is only inserted when -C does not already match it. The returned error
// is informational; a firewall that cannot be changed is warned about rather
// than failing the bootstrap, because the relay may still be reachable.
func openFirewall(run commandRunner, out firewallLog, port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("port %d is out of range", port)
	}
	var problems []string

	if _, err := run.LookPath("ufw"); err == nil {
		status, err := run.CombinedOutput("ufw", "status")
		if err != nil {
			out.warn("warning: ufw status failed: %v\n", err)
		} else if strings.Contains(string(status), "Status: active") {
			if msg, err := run.CombinedOutput("ufw", "allow", fmt.Sprintf("%d/udp", port)); err != nil {
				problems = append(problems, fmt.Sprintf("ufw allow: %v: %s", err, strings.TrimSpace(string(msg))))
				out.warn("warning: ufw allow failed: %v: %s\n", err, strings.TrimSpace(string(msg)))
			} else {
				out.info("Opened UDP %d in ufw\n", port)
			}
		}
	}

	if _, err := run.LookPath("iptables"); err != nil {
		return joinProblems(problems)
	}
	rule := []string{"INPUT", "-p", "udp", "--dport", strconv.Itoa(port), "-j", "ACCEPT"}
	check := append([]string{"-C"}, rule...)
	if run.Run("iptables", check...) == nil {
		// Already present: leave the chain untouched and do not re-save.
		return joinProblems(problems)
	}
	insert := append([]string{"-I", "INPUT", "1"}, rule[1:]...)
	if msg, err := run.CombinedOutput("iptables", insert...); err != nil {
		problems = append(problems, fmt.Sprintf("iptables: %v: %s", err, strings.TrimSpace(string(msg))))
		out.warn("warning: could not open UDP %d in iptables: %v: %s\n", port, err, strings.TrimSpace(string(msg)))
		return joinProblems(problems)
	}
	out.info("Opened UDP %d in iptables\n", port)

	if _, err := run.LookPath("netfilter-persistent"); err == nil {
		if err := run.Run("netfilter-persistent", "save"); err != nil {
			problems = append(problems, fmt.Sprintf("persist rule: %v", err))
			out.warn("warning: could not persist the firewall rule: %v\n", err)
		}
	} else {
		out.warn("note: install iptables-persistent to keep this rule across reboots\n")
	}
	return joinProblems(problems)
}

func joinProblems(problems []string) error {
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(problems, "; "))
}

// openHostFirewall applies openFirewall with the real host as the target.
func openHostFirewall(port int) {
	_ = openFirewall(execRunner{}, firewallLog{
		Stdout: func(s string) { fmt.Print("==> " + s) },
		Stderr: func(s string) { fmt.Fprint(os.Stderr, s) },
	}, port)
}
