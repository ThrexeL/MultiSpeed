package deploy

import (
	"strings"
	"testing"
)

// execLines returns the ExecStartPre and ExecStart directives of a unit.
func execLines(t *testing.T, unit string) map[string]string {
	t.Helper()
	out := make(map[string]string, 2)
	for _, line := range strings.Split(unit, "\n") {
		if strings.HasPrefix(line, "ExecStartPre=") || strings.HasPrefix(line, "ExecStart=") {
			name, value, _ := strings.Cut(line, "=")
			if _, dup := out[name]; dup {
				t.Fatalf("unit has more than one %s directive:\n%s", name, unit)
			}
			out[name] = value
		}
	}
	for _, name := range []string{"ExecStartPre", "ExecStart"} {
		if _, ok := out[name]; !ok {
			t.Fatalf("unit has no %s directive:\n%s", name, unit)
		}
	}
	return out
}

func TestRelayServiceKeepsDefaults(t *testing.T) {
	unit := string(RelayService("ms0", 7443))
	want := map[string]string{
		"ExecStartPre": "/usr/local/lib/multispeed/relay-setup.sh --tun ms0 --port 7443",
		"ExecStart":    "/usr/local/bin/multispeed-relay run -config /etc/multispeed/relay.json -tun ms0",
	}
	got := execLines(t, unit)
	for name, value := range want {
		if got[name] != value {
			t.Fatalf("%s =\n  %q\nwant\n  %q", name, got[name], value)
		}
	}
}

func TestRelayServiceZeroValuesUseDefaults(t *testing.T) {
	got := execLines(t, string(RelayService("", 0)))
	def := execLines(t, string(RelayService(DefaultTUN, DefaultPort)))
	for _, name := range []string{"ExecStartPre", "ExecStart"} {
		if got[name] != def[name] {
			t.Fatalf("%s with zero values =\n  %q\nwant\n  %q", name, got[name], def[name])
		}
	}
}

func TestRelayServiceCustomTunAndPort(t *testing.T) {
	unit := string(RelayService("bond0", 9443))
	if strings.Contains(unit, "ms0") {
		t.Fatalf("unit still mentions ms0:\n%s", unit)
	}
	if strings.Contains(unit, "7443") {
		t.Fatalf("unit still mentions 7443:\n%s", unit)
	}
	want := map[string]string{
		"ExecStartPre": "/usr/local/lib/multispeed/relay-setup.sh --tun bond0 --port 9443",
		"ExecStart":    "/usr/local/bin/multispeed-relay run -config /etc/multispeed/relay.json -tun bond0",
	}
	got := execLines(t, unit)
	for name, value := range want {
		if got[name] != value {
			t.Fatalf("%s =\n  %q\nwant\n  %q", name, got[name], value)
		}
	}
}

// A variable-shaped substitution must not touch anything but the ExecStart /
// ExecStartPre values: comments and the documentation URL keep their text.
func TestRelayServiceLeavesOtherLinesAlone(t *testing.T) {
	base := strings.Split(string(RelayService("ms0", 7443)), "\n")
	custom := strings.Split(string(RelayService("wlan9", 5000)), "\n")
	if len(base) != len(custom) {
		t.Fatalf("line count changed: %d -> %d", len(base), len(custom))
	}
	for i := range base {
		if strings.HasPrefix(base[i], "ExecStartPre=") || strings.HasPrefix(base[i], "ExecStart=") {
			continue
		}
		if base[i] != custom[i] {
			t.Fatalf("line %d changed outside the ExecStart block:\n  %q\n  %q", i+1, base[i], custom[i])
		}
	}
}

func TestRelayServiceRejectsUnsafeTUNName(t *testing.T) {
	for _, tun := range []string{"ms 0", "ms0\nExecStart=/bin/sh", "-tun", "", strings.Repeat("a", 16)} {
		got := execLines(t, string(RelayService(tun, 7443)))
		if got["ExecStart"] != "/usr/local/bin/multispeed-relay run -config /etc/multispeed/relay.json -tun ms0" {
			t.Fatalf("TUN %q changed ExecStart to %q", tun, got["ExecStart"])
		}
		if strings.Contains(got["ExecStartPre"], "\n") {
			t.Fatalf("TUN %q injected a newline into ExecStartPre", tun)
		}
	}
	if !ValidTUNName("bond0") || !ValidTUNName("ms0") {
		t.Fatal("rejected a valid TUN name")
	}
}

// The unit must keep working as a systemd file even after substitution.
func TestRelayServiceKeepsUnitStructure(t *testing.T) {
	unit := string(RelayService("bond0", 9443))
	for _, section := range []string{"[Unit]", "[Service]", "[Install]"} {
		if !strings.Contains(unit, section+"\n") {
			t.Fatalf("unit lost section %s:\n%s", section, unit)
		}
	}
	if !strings.HasSuffix(unit, "\n") {
		t.Fatal("unit does not end with a newline")
	}
}
