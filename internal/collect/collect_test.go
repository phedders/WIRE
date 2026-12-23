package collect

import (
	"testing"
	"time"

	"wire/internal/layout"
)

func TestCollectLive(t *testing.T) {
	start := time.Now()
	g := Collect(Options{})
	layout.AssignRanks(g)
	t.Logf("collected in %s: %d nodes, %d edges (%d data, %d info), %d warnings", time.Since(start), len(g.Nodes), len(g.Edges), g.Summary.DataEdges, g.Summary.InfoEdges, len(g.Warnings))
	for _, grp := range []string{"hardware", "boot", "storage", "network", "tty", "filesystem", "audio", "modules", "naming"} {
		t.Logf("  %-11s %d", grp, g.Summary.ByGroup[grp])
	}
	for _, k := range []string{"pci", "usb", "disk", "part", "lv", "lvm-vg", "fs", "mount", "swap", "netdev", "address", "route", "tty", "alsa", "alsa-pcm", "pw-device", "pw-node", "jack-port", "pulse-node", "module", "alias", "chardev", "drm", "input", "hidraw", "bluetooth", "bios", "boot", "kernel", "bootloader", "boot-entry"} {
		t.Logf("  kind %-10s %d", k, g.Summary.ByKind[k])
	}
	for _, w := range g.Warnings {
		t.Logf("warning: %s", w)
	}
	if len(g.Nodes) < 50 {
		t.Fatalf("too few nodes: %d", len(g.Nodes))
	}
	// Spot checks for key mappings.
	find := func(substr string) bool {
		for _, n := range g.Nodes {
			if n.Match(substr) {
				return true
			}
		}
		return false
	}
	for _, want := range []string{"bcachefs", "by-id", "by-path", "by-uuid", "ttyS0", "pcmC0D0p", "pw-node", "overlay", "mount"} {
		if !find(want) {
			t.Errorf("expected to find nodes matching %q", want)
		}
	}
}
