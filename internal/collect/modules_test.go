package collect

import (
	"testing"

	"wire/internal/model"
)

func TestLinkModulesHardwareToDriverToLogical(t *testing.T) {
	c := newCollector(Options{Root: t.TempDir(), DisableCommands: true})
	for _, m := range []string{"snd_hda_intel", "usb_storage", "sd_mod", "ext4"} {
		c.modules[m] = true
	}
	g := c.g
	add := func(id, kind, group, label string, attrs map[string]string) {
		g.AddNode(&model.Node{ID: id, Kind: kind, Group: group, Label: label, Attrs: attrs})
	}
	for _, m := range []string{"snd_hda_intel", "usb_storage", "sd_mod", "ext4"} {
		add("mod:"+m, "module", model.GroupModules, m, nil)
	}
	add("pci:0000:00:1f.3", "pci", model.GroupHardware, "audio pci", map[string]string{"module": "snd_hda_intel"})
	add("alsa:card1", "alsa", model.GroupAudio, "card1", nil)
	add("usb:2-2", "usb", model.GroupHardware, "2-2", map[string]string{"module": "usb_storage"})
	add("blk:sda", "disk", model.GroupStorage, "sda", map[string]string{"module": "sd_mod"})
	add("fs:ext4:x", "fs", model.GroupFilesystem, "ext4 x", map[string]string{"fstype": "ext4", "module": "ext4"})

	// Direct hardware attachments as created by the collectors.
	g.AddEdge("pci:0000:00:1f.3", "alsa:card1", "HDA audio", model.ClassData, "hardware")
	g.AddEdge("usb:2-2", "blk:sda", "USB mass storage", model.ClassData, "hardware")

	c.linkModules()
	g.Finalize()

	has := func(from, to, label string) bool {
		for _, e := range g.Edges {
			if e.From == from && e.To == to {
				if label != "" && e.Label != label {
					t.Errorf("edge %s -> %s label = %q, want %q", from, to, e.Label, label)
				}
				return true
			}
		}
		return false
	}
	// PCI -> driver -> ALSA, with the direct PCI -> ALSA edge replaced.
	for _, want := range [][3]string{
		{"pci:0000:00:1f.3", "mod:snd_hda_intel", "driver"},
		{"mod:snd_hda_intel", "alsa:card1", "provides"},
		{"usb:2-2", "mod:usb_storage", "driver"},
		{"mod:usb_storage", "mod:sd_mod", "provides"},
		{"mod:sd_mod", "blk:sda", "provides"},
	} {
		if !has(want[0], want[1], want[2]) {
			t.Errorf("missing module chain edge %s -> %s [%s]", want[0], want[1], want[2])
		}
	}
	if has("pci:0000:00:1f.3", "alsa:card1", "") {
		t.Errorf("direct PCI -> ALSA edge should be replaced by the module chain")
	}
	if has("usb:2-2", "blk:sda", "") {
		t.Errorf("direct USB -> disk edge should be replaced by the module chain")
	}
	// A logical filesystem with no hardware attachment keeps module -> fs.
	if !has("mod:ext4", "fs:ext4:x", "provides") {
		t.Errorf("missing logical provider edge mod:ext4 -> fs")
	}
	// No driver module may point back at physical PCI hardware.
	for _, e := range g.Edges {
		if e.Kind == "module-provides" && e.From[:4] == "mod:" {
			if to := g.Node(e.To); to != nil && to.Kind == "pci" {
				t.Errorf("module %s should not point at physical hardware %s", e.From, e.To)
			}
		}
	}
}

func TestRemoveEdge(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "a", Kind: "pci", Group: model.GroupHardware})
	g.AddNode(&model.Node{ID: "b", Kind: "alsa", Group: model.GroupAudio})
	g.AddEdge("a", "b", "x", model.ClassData, "hardware")
	g.AddEdge("a", "b", "y", model.ClassData, "other")
	if n := g.RemoveEdge("a", "b", "hardware"); n != 1 {
		t.Fatalf("RemoveEdge removed %d, want 1", n)
	}
	if len(g.InEdges("b")) != 1 || len(g.OutEdges("a")) != 1 {
		t.Errorf("indexes not rebuilt after RemoveEdge")
	}
	if n := g.RemoveEdge("a", "b", ""); n != 1 || len(g.Edges) != 0 {
		t.Errorf("RemoveEdge(empty kind) removed %d, left %d edges", n, len(g.Edges))
	}
}

func TestFlipModuleChain(t *testing.T) {
	c := newCollector(Options{Root: t.TempDir(), DisableCommands: true, FlipModuleChain: true})
	for _, m := range []string{"snd_hda_intel", "usb_storage", "sd_mod"} {
		c.modules[m] = true
	}
	g := c.g
	add := func(id, kind, group, label string, attrs map[string]string) {
		g.AddNode(&model.Node{ID: id, Kind: kind, Group: group, Label: label, Attrs: attrs})
	}
	for _, m := range []string{"snd_hda_intel", "usb_storage", "sd_mod"} {
		add("mod:"+m, "module", model.GroupModules, m, nil)
	}
	add("pci:0000:00:1f.3", "pci", model.GroupHardware, "audio pci", map[string]string{"module": "snd_hda_intel"})
	add("alsa:card1", "alsa", model.GroupAudio, "card1", nil)
	add("usb:2-2", "usb", model.GroupHardware, "2-2", map[string]string{"module": "usb_storage"})
	add("blk:sda", "disk", model.GroupStorage, "sda", map[string]string{"module": "sd_mod"})
	g.AddEdge("pci:0000:00:1f.3", "alsa:card1", "HDA audio", model.ClassData, "hardware")
	g.AddEdge("usb:2-2", "blk:sda", "USB mass storage", model.ClassData, "hardware")

	c.linkModules()
	g.Finalize()

	has := func(from, to string) bool {
		for _, e := range g.Edges {
			if e.From == from && e.To == to {
				return true
			}
		}
		return false
	}
	// Flipped: logical -> driver -> physical.
	for _, want := range [][2]string{
		{"alsa:card1", "mod:snd_hda_intel"},
		{"mod:snd_hda_intel", "pci:0000:00:1f.3"},
		{"blk:sda", "mod:sd_mod"},
		{"mod:sd_mod", "mod:usb_storage"},
		{"mod:usb_storage", "usb:2-2"},
	} {
		if !has(want[0], want[1]) {
			t.Errorf("flipped module chain missing %s -> %s", want[0], want[1])
		}
	}
	if has("pci:0000:00:1f.3", "mod:snd_hda_intel") || has("alsa:card1", "pci:0000:00:1f.3") {
		t.Errorf("flipped chain still contains an unflipped module/hardware edge")
	}
	if has("pci:0000:00:1f.3", "alsa:card1") || has("usb:2-2", "blk:sda") {
		t.Errorf("direct hardware shortcut should remain replaced in flipped mode")
	}
}
