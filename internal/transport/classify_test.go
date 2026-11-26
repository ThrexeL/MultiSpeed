package transport

import (
	"testing"

	"github.com/ThrexeL/MultiSpeed/internal/protocol"
)

// TestInferKindClassifiesRealAdapterNames pins the heuristic against the names
// that actually show up in the field. LinkUnknown is not a neutral default: it
// selects a different scheduler weight, so a regression here silently changes
// how traffic is split across links.
func TestInferKindClassifiesRealAdapterNames(t *testing.T) {
	tests := []struct {
		text string
		want protocol.LinkKind
	}{
		// Linux names.
		{"eth0", protocol.LinkEthernet},
		{"eth0 10/100", protocol.LinkEthernet},
		{"enp3s0", protocol.LinkEthernet},
		{"eno1", protocol.LinkEthernet},
		{"enx001122334455", protocol.LinkEthernet},
		{"wlan0", protocol.LinkWiFi},
		{"wlp2s0", protocol.LinkWiFi},
		{"wwan0", protocol.LinkCellular},
		{"ppp0", protocol.LinkUnknown},
		{"usb0 lte", protocol.LinkCellular},

		// Windows adapter names, as net.Interface.Name reports them.
		{"Ethernet", protocol.LinkEthernet},
		{"Ethernet 2", protocol.LinkEthernet},
		{"Local Area Connection", protocol.LinkUnknown},
		{"Wi-Fi", protocol.LinkWiFi},
		{"Wi-Fi 2", protocol.LinkWiFi},
		{"Cellular", protocol.LinkCellular},
		{"Mobile Broadband", protocol.LinkUnknown},

		// Name plus the OS description, which is how Discover calls InferKind.
		{"Ethernet 4 Remote NDIS Compatible Device", protocol.LinkCellular},
		{"Ethernet 5 USB Ethernet/RNDIS Gadget", protocol.LinkCellular},
		{"Ethernet 6 Android Internet Sharing", protocol.LinkCellular},
		{"Ethernet Realtek PCIe GbE Family Controller", protocol.LinkEthernet},
		{"Ethernet Intel(R) Wi-Fi 6 AX201 160MHz", protocol.LinkWiFi},
		{"Wi-Fi Qualcomm Atheros QCA9377 Wireless Network Adapter", protocol.LinkWiFi},
		{"Cellular Sierra Wireless EM7455 LTE-A", protocol.LinkCellular},
		{"Ethernet Starlink Router", protocol.LinkStarlink},
		{"Ethernet Inmarsat Satellite Terminal", protocol.LinkSatellite},

		// macOS.
		{"en0 Wi-Fi", protocol.LinkWiFi},
		{"iPhone USB", protocol.LinkCellular},

		// Names that must stay unknown rather than guess wrong.
		{"mystery-adapter", protocol.LinkUnknown},
		{"", protocol.LinkUnknown},
	}
	for _, tc := range tests {
		if got := InferKind(tc.text); got != tc.want {
			t.Errorf("InferKind(%q) = %q, want %q", tc.text, got, tc.want)
		}
	}
}

// Short markers must match whole words only, so vendor and model names do not
// get misread as cellular links.
func TestInferKindShortMarkersNeedWordBoundaries(t *testing.T) {
	for _, text := range []string{
		"Ethernet Realtek PCIe GbE Family Controller",
		"Ethernet Realtek Gaming 2.5GbE",
		"eth0",
	} {
		if got := InferKind(text); got == protocol.LinkCellular {
			t.Errorf("InferKind(%q) = cellular, but the only cellular marker is inside another word", text)
		}
	}
	// The markers do match on their own.
	for _, text := range []string{"usb0 lte", "wwan 5g", "eth0 LTE", "modem 5G"} {
		if got := InferKind(text); got != protocol.LinkCellular {
			t.Errorf("InferKind(%q) = %q, want cellular", text, got)
		}
	}
}

// Every classification must map to a usable weight, and unknown adapters must
// still be schedulable.
func TestDefaultWeightCoversEveryKind(t *testing.T) {
	kinds := []protocol.LinkKind{
		protocol.LinkEthernet,
		protocol.LinkWiFi,
		protocol.LinkStarlink,
		protocol.LinkCellular,
		protocol.LinkSatellite,
		protocol.LinkUnknown,
	}
	seen := make(map[int]protocol.LinkKind, len(kinds))
	for _, kind := range kinds {
		weight := DefaultWeight(kind)
		if weight <= 0 {
			t.Fatalf("DefaultWeight(%q) = %d, want a positive weight", kind, weight)
		}
		if prev, dup := seen[weight]; dup {
			t.Fatalf("%q and %q both default to weight %d, so the scheduler cannot tell them apart", prev, kind, weight)
		}
		seen[weight] = kind
	}
	if DefaultWeight(protocol.LinkEthernet) <= DefaultWeight(protocol.LinkCellular) {
		t.Fatal("ethernet should outweigh cellular")
	}
}
