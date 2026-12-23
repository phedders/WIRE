package subsystem

import (
	"testing"

	"wire/internal/model"
)

func testGraph() *model.Graph {
	g := model.New()
	add := func(id, kind, group, label string) {
		g.AddNode(&model.Node{ID: id, Kind: kind, Group: group, Label: label})
	}
	add("pci0", "pci", model.GroupHardware, "pci0")
	add("card0", "alsa", model.GroupAudio, "card0")
	add("pcm0", "alsa-pcm", model.GroupAudio, "pcm0")
	add("disk0", "disk", model.GroupStorage, "sda")
	add("part0", "part", model.GroupStorage, "sda1")
	add("alias0", "alias", model.GroupNaming, "by-id/x")
	add("mod0", "module", model.GroupModules, "snd_hda_intel")
	add("bios0", "bios", model.GroupBoot, "BIOS")
	g.Finalize()
	return g
}

func TestTreeLookupCountsAndRows(t *testing.T) {
	g := testGraph()
	root := Build(g)
	if root.Count != 8 {
		t.Fatalf("root count = %d, want 8", root.Count)
	}
	if n := Find(root, "sys/class/sound"); n == nil || n.Count != 2 || n.Path != "/sys/class/sound" {
		t.Fatalf("sys/class/sound = %+v", n)
	}
	if n := FindByPath(root, "/sys/bus/pci"); n == nil || n.ID != "sys/bus/pci" || n.Count != 1 {
		t.Fatalf("FindByPath(/sys/bus/pci) = %+v", n)
	}
	if n := Find(root, "dev/aliases"); n == nil || n.Count != 1 {
		t.Fatalf("dev/aliases = %+v", n)
	}
	if p := FindParent(root, "sys/class/sound"); p == nil || p.ID != "sys/class" {
		t.Fatalf("parent of sys/class/sound = %+v", p)
	}
	// ExpandAll opens every branch; collapsing sys/class hides all its leaves.
	exp := ExpandAll(root)
	rows := VisibleRows(root, exp)
	seenSound := false
	for _, r := range rows {
		if r.Node.ID == "sys/class/sound" {
			seenSound = true
		}
	}
	if !seenSound {
		t.Fatal("expanded rows should include sys/class/sound")
	}
	exp["sys/class"] = false
	for _, r := range VisibleRows(root, exp) {
		if r.Node.ID == "sys/class/sound" {
			t.Fatal("collapsed sys/class should hide its leaves")
		}
	}
	// SetFor and FirstMatching share the same predicates with the GUI.
	if set := SetFor(g, Find(root, "sys/class/sound")); len(set) != 2 || !set["card0"] || !set["pcm0"] {
		t.Fatalf("SetFor(sound) = %v", set)
	}
	if got := FirstMatching(g, Find(root, "sys/class/sound").Match); got != "card0" && got != "pcm0" {
		t.Fatalf("FirstMatching(sound) = %q", got)
	}
	if got := ParentChain(root, "sys/class/sound"); len(got) == 0 {
		t.Fatal("ParentChain empty")
	}
}
