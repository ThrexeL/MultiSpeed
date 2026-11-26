// Package deploy holds the service definitions shipped with MultiSpeed.
package deploy

import (
	_ "embed"
	"strconv"
	"strings"
)

// relayUnit is the canonical systemd unit for a relay host.
//
//go:embed multispeed-relay.service
var relayUnit string

const (
	// DefaultTUN is the TUN interface the shipped unit names.
	DefaultTUN = "ms0"
	// DefaultPort is the UDP port the shipped unit names.
	DefaultPort = 7443
)

// RelayService renders the relay's systemd unit for the given TUN interface
// and UDP port. The embedded file uses the defaults (ms0, 7443); anything else
// is substituted on the ExecStartPre and ExecStart lines only, so the shipped
// unit stays readable on its own and comments are never rewritten.
//
// A TUN name that cannot be written to a unit file safely (whitespace, a
// newline, or a leading '-') leaves that directive at its default instead of
// producing a broken unit.
func RelayService(tun string, port int) []byte {
	if tun == "" {
		tun = DefaultTUN
	}
	if port <= 0 {
		port = DefaultPort
	}
	lines := strings.Split(relayUnit, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "ExecStartPre=") || strings.HasPrefix(line, "ExecStart=") {
			lines[i] = rewriteExecLine(line, tun, port)
		}
	}
	return []byte(strings.Join(lines, "\n"))
}

// rewriteExecLine substitutes the value that follows --tun/-tun and
// --port/-port while preserving the directive name, every other argument, and
// their order.
func rewriteExecLine(line, tun string, port int) string {
	fields := strings.Split(line, " ")
	for i := 0; i < len(fields)-1; i++ {
		switch fields[i] {
		case "--tun", "-tun":
			if ValidTUNName(tun) {
				fields[i+1] = tun
			}
		case "--port", "-port":
			fields[i+1] = strconv.Itoa(port)
		}
	}
	return strings.Join(fields, " ")
}

// ValidTUNName reports whether name is safe to place in a unit file unquoted.
func ValidTUNName(name string) bool {
	if name == "" || len(name) > 15 || name[0] == '-' || name[0] == '.' {
		return false
	}
	for i := 0; i < len(name); i++ {
		b := name[i]
		switch {
		case b >= 'a' && b <= 'z', b >= 'A' && b <= 'Z', b >= '0' && b <= '9':
		case b == '_', b == '-', b == '.':
		default:
			return false
		}
	}
	return true
}
