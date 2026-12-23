package collect

import (
	"os"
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
	for _, want := range []string{"by-id", "by-path", "by-uuid", "mount"} {
		if !find(want) {
			t.Errorf("expected to find nodes matching %q", want)
		}
	}
	// Hardware- and host-specific nodes can only be expected when the kernel
	// exposes the corresponding source on this machine (CI runners often have
	// no audio hardware, PipeWire daemon or bcachefs filesystem).
	if entries, err := os.ReadDir("/sys/fs/bcachefs"); err == nil && len(entries) > 0 && !find("bcachefs") {
		t.Errorf("bcachefs is registered in /sys/fs/bcachefs but no node matches %q", "bcachefs")
	}
	if _, err := os.Stat("/sys/class/sound/pcmC0D0p"); err == nil && !find("pcmC0D0p") {
		t.Errorf("/sys/class/sound/pcmC0D0p exists but no node matches it")
	}
	if _, err := os.Stat("/sys/class/tty/ttyS0"); err == nil && !find("ttyS0") {
		t.Errorf("/sys/class/tty/ttyS0 exists but no node matches it")
	}
}
