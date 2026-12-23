package gui

import (
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func subsystemTestGraph() *model.Graph {
	g := model.New()
	add := func(id, kind, group, label, sysfs string) {
		attrs := map[string]string{}
		if sysfs != "" {
			attrs["sysfs"] = sysfs
		}
		g.AddNode(&model.Node{ID: id, Kind: kind, Group: group, Label: label, Attrs: attrs})
	}
	add("pci0", "pci", model.GroupHardware, "pci0", "/sys/bus/pci/devices/0000:00:1f.3")
	add("usb0", "usb", model.GroupHardware, "usb0", "/sys/bus/usb/devices/usb1")
	add("card0", "alsa", model.GroupAudio, "card0", "/sys/class/sound/card0")
	add("pcm0", "alsa-pcm", model.GroupAudio, "pcm0", "/sys/class/sound/card0/pcmC0D0p")
	add("disk0", "disk", model.GroupStorage, "sda", "/sys/class/block/sda")
	add("part0", "part", model.GroupStorage, "sda1", "/sys/class/block/sda1")
	add("fs0", "fs", model.GroupFilesystem, "ext4", "")
	add("mnt0", "mount", model.GroupFilesystem, "/", "")
	add("mod0", "module", model.GroupModules, "snd_hda_intel", "/sys/module/snd_hda_intel")
	add("bios0", "bios", model.GroupBoot, "BIOS", "")
	add("alias0", "alias", model.GroupNaming, "by-id/x", "")
	add("char0", "chardev", model.GroupHardware, "misc", "")
	g.AddEdge("pci0", "card0", "HDA audio", model.ClassData, "hardware")
	g.AddEdge("card0", "pcm0", "PCM playback", model.ClassData, "alsa")
	g.AddEdge("disk0", "part0", "partition", model.ClassData, "partition")
	g.AddEdge("part0", "fs0", "filesystem", model.ClassData, "filesystem")
	g.AddEdge("fs0", "mnt0", "mounted at", model.ClassData, "mount")
	g.Finalize()
	layout.AssignRanks(g)
	return g
}

func TestSubsystemTreeStructureAndCounts(t *testing.T) {
	g := subsystemTestGraph()
	root := buildSubsystemTree(g)
	if root.Count != 12 {
		t.Errorf("root count = %d, want 12", root.Count)
	}
	cases := map[string]int{
		"sys/bus/pci":          1,
		"sys/bus/usb":          1,
		"sys/class/sound":      2,
		"sys/class/other":      0, // chardev is covered by /dev/char; pci/usb are bus kinds
		"sys/block/disks":      1,
		"sys/block/partitions": 1,
		"sys/fs/filesystems":   1,
		"sys/fs/mounts":        1,
		"sys/firmware/dmi":     1,
		"sys/module":           1,
		"dev/aliases":          1,
		"dev/char":             1,
	}
	for id, want := range cases {
		n := findSubsystem(root, id)
		if n == nil {
			t.Errorf("missing subsystem %s", id)
			continue
		}
		if n.Count != want {
			t.Errorf("%s count = %d, want %d", id, n.Count, want)
		}
	}
	if got := findSubsystemByPath(root, "/sys/class/sound"); got == nil || got.ID != "sys/class/sound" {
		t.Errorf("path lookup /sys/class/sound = %v", got)
	}
	if got := findSubsystemByPath(root, "sys/class/sound"); got == nil || got.ID != "sys/class/sound" {
		t.Errorf("ID lookup sys/class/sound = %v", got)
	}
	// Every node must be reachable from the root via its two top branches (/sys and /dev).
	seen := map[string]bool{}
	for _, id := range []string{"sys", "dev"} {
		branch := findSubsystem(root, id)
		for _, n := range g.Nodes {
			if branch.Match(n) {
				seen[n.ID] = true
			}
		}
	}
	for _, n := range g.Nodes {
		if !seen[n.ID] {
			t.Errorf("node %s (%s/%s) is not covered by /sys or /dev branches", n.ID, n.Group, n.Kind)
		}
	}
}

func TestSubsystemZoomFiltersAndIntersectsIsolation(t *testing.T) {
	g := subsystemTestGraph()
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	// Audio chip off to verify group chips are suspended while zoomed.
	u.groups[model.GroupAudio] = false
	if !u.zoomToSubsystemPath("/sys/class/sound") {
		t.Fatal("zoomToSubsystemPath(/sys/class/sound) failed")
	}
	if u.subsystem != "sys/class/sound" {
		t.Fatalf("subsystem = %q", u.subsystem)
	}
	checkVisible(t, u, "card0", "pcm0")
	if u.selected != "card0" && u.selected != "pcm0" {
		t.Errorf("selected = %q, want an audio node", u.selected)
	}
	if u.groups[model.GroupAudio] {
		t.Errorf("subsystem zoom should not enable the Audio group chip")
	}
	if !u.isVisible(g.Node("card0")) {
		t.Errorf("audio node should be visible in subsystem zoom despite Audio chip off")
	}

	// Isolate + subsystem intersects: Direct around card0 would include PCI and
	// PCM, but the subsystem intersection keeps only audio nodes.
	u.selectNode("card0", false, true)
	u.setIsolation(isolationDirect)
	checkVisible(t, u, "card0", "pcm0")
	u.setIsolation(isolationOff)

	// Render and find the subsystem pill hit region; clicking it clears zoom.
	_ = u.Render()
	var pill *hitRegion
	for i := range u.hits {
		if u.hits[i].action == actSubsystemPill {
			pill = &u.hits[i]
			break
		}
	}
	if pill == nil {
		t.Fatal("subsystem pill hit region not found")
	}
	u.HandleEvent(Event{Type: EvDown, X: pill.r.X + 5, Y: pill.r.Y + 5})
	u.HandleEvent(Event{Type: EvUp, X: pill.r.X + 5, Y: pill.r.Y + 5})
	if u.subsystem != "" {
		t.Fatalf("pill click should clear subsystem zoom, got %q", u.subsystem)
	}
	// Clearing zoom suspends nothing; other groups remain visible, and the
	// selected audio object's group chip was kept visible by zoom clearing.
	if !u.groups[model.GroupAudio] {
		t.Errorf("clearing subsystem zoom should keep the selected object's group visible")
	}
	if _, ok := u.lay.Pos["card0"]; !ok {
		t.Errorf("card0 should remain visible after clearing subsystem zoom")
	}
}

func TestSubsystemMenuNavigationAndSYSButton(t *testing.T) {
	g := subsystemTestGraph()
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	_ = u.Render()
	var sysBtn *hitRegion
	for i := range u.hits {
		if u.hits[i].action == actSysOpen {
			sysBtn = &u.hits[i]
			break
		}
	}
	if sysBtn == nil {
		t.Fatal("SYS toolbar button hit region not found")
	}
	u.HandleEvent(Event{Type: EvDown, X: sysBtn.r.X + 5, Y: sysBtn.r.Y + 5})
	u.HandleEvent(Event{Type: EvUp, X: sysBtn.r.X + 5, Y: sysBtn.r.Y + 5})
	if !u.sysMenuOpen {
		t.Fatal("clicking SYS should open the subsystem menu")
	}
	if got := u.activeTooltip(); got.title == "" {
		t.Errorf("expected a tooltip under the pointer or none; menu open ok")
	}
	_ = u.Render()
	// Collapse and expand using Left/Right and keyboard cursor movement.
	u.sysCursor = "sys/class"
	u.handleKey(Event{Type: EvKey, Key: "left"})
	if u.sysExpanded["sys/class"] {
		t.Errorf("Left should collapse expanded sys/class")
	}
	u.handleKey(Event{Type: EvKey, Key: "right"})
	if !u.sysExpanded["sys/class"] {
		t.Errorf("Right should expand collapsed sys/class")
	}
	u.sysCursor = "all"
	for i := 0; i < 8; i++ {
		u.handleKey(Event{Type: EvKey, Key: "down"})
	}
	// Cursor is inside the expanded tree; force it to a known leaf and zoom.
	u.sysCursor = "sys/class/sound"
	u.handleKey(Event{Type: EvKey, Key: "return"})
	if u.sysMenuOpen {
		t.Errorf("Enter on a subsystem leaf should close the menu")
	}
	if u.subsystem != "sys/class/sound" {
		t.Fatalf("Enter should zoom into /sys/class/sound, got %q", u.subsystem)
	}
	// s opens the menu, Esc closes it; with a zoom active Esc clears the zoom.
	u.handleKey(Event{Type: EvKey, Key: "s"})
	if !u.sysMenuOpen {
		t.Fatal("s should open the subsystem menu")
	}
	u.handleKey(Event{Type: EvKey, Key: "escape"})
	if u.sysMenuOpen {
		t.Fatal("Esc should close the subsystem menu")
	}
	if u.subsystem != "sys/class/sound" {
		t.Errorf("closing menu should keep active zoom, got %q", u.subsystem)
	}
	u.handleKey(Event{Type: EvKey, Key: "escape"})
	if u.subsystem != "" {
		t.Errorf("Esc after menu close should clear subsystem zoom, got %q", u.subsystem)
	}
}
