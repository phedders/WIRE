package gui

import (
	"strings"
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func modulePriorityGraph() *model.Graph {
	g := model.New()
	add := func(id, kind, group, label string) {
		g.AddNode(&model.Node{ID: id, Kind: kind, Group: group, Label: label})
	}
	add("pci", "pci", model.GroupHardware, "0000:00:1f.3")
	add("mod", "module", model.GroupModules, "snd_hda_intel")
	add("alsa", "alsa", model.GroupAudio, "card1")
	add("unrelated", "disk", model.GroupStorage, "sdz")
	g.AddEdge("pci", "mod", "driver", model.ClassData, "module-provides")
	g.AddEdge("mod", "alsa", "provides", model.ClassData, "module-provides")
	g.Finalize()
	layout.AssignRanks(g)
	return g
}

func hasEdge(g *model.Graph, from, to string) bool {
	for _, e := range g.Edges {
		if e.From == from && e.To == to {
			return true
		}
	}
	return false
}

func TestModulePriorityButtonFlipAndRestore(t *testing.T) {
	g := modulePriorityGraph()
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	if u.flipModules {
		t.Fatal("default flipModules should be false")
	}
	_ = u.Render()
	var hit *hitRegion
	for i := range u.hits {
		if u.hits[i].action == actModulePriority {
			hit = &u.hits[i]
			break
		}
	}
	if hit == nil {
		t.Fatal("module priority toggle button hit region not found")
	}
	if !hasEdge(g, "pci", "mod") || !hasEdge(g, "mod", "alsa") {
		t.Fatal("expected default hardware -> driver -> logical edges")
	}
	// Click the button: edges reverse and the UI state flips.
	u.HandleEvent(Event{Type: EvDown, X: hit.r.X + 5, Y: hit.r.Y + 5})
	u.HandleEvent(Event{Type: EvUp, X: hit.r.X + 5, Y: hit.r.Y + 5})
	if !u.flipModules || !u.opts.FlipModuleChain {
		t.Fatal("clicking toggle should set flipModules and opts.FlipModuleChain")
	}
	if hasEdge(g, "pci", "mod") || hasEdge(g, "mod", "alsa") {
		t.Errorf("default module edges still present after flip")
	}
	if !hasEdge(g, "alsa", "mod") || !hasEdge(g, "mod", "pci") {
		t.Errorf("flipped chain should be logical -> driver -> hardware")
	}
	if got := u.defaultTooltip(hitRegion{action: actModulePriority}); !strings.Contains(got.title, "logical → module → hardware") {
		t.Errorf("flipped tooltip title = %q", got.title)
	}
	if !strings.Contains(u.status, "logical → module → hardware") {
		t.Errorf("flip status = %q", u.status)
	}
	// The selected object stays selected and the layout is rebuilt.
	if u.selected == "" {
		t.Errorf("selection should be preserved across driver-priority flip")
	}
	// Toggle via keyboard m reverses back.
	u.handleKey(Event{Type: EvKey, Key: "m"})
	if u.flipModules || u.opts.FlipModuleChain {
		t.Fatal("m key should restore default driver priority")
	}
	if !hasEdge(g, "pci", "mod") || !hasEdge(g, "mod", "alsa") {
		t.Errorf("toggling back did not restore default module chain")
	}
	if hasEdge(g, "alsa", "mod") {
		t.Errorf("reversed edge still present after toggling back")
	}
}

func TestModulePriorityInitialFlipFromOptions(t *testing.T) {
	g := modulePriorityGraph()
	g.ReverseEdges("module-provides")
	layout.AssignRanks(g)
	u, err := NewUI(g, Options{Width: 1440, Height: 900, FlipModuleChain: true})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	if !u.flipModules {
		t.Fatal("NewUI should honour Options.FlipModuleChain")
	}
	tip := u.defaultTooltip(hitRegion{action: actModulePriority})
	if !strings.Contains(tip.title, "logical → module → hardware") {
		t.Errorf("initial flipped tooltip = %q", tip.title)
	}
}

// flippedDependencyGraph models a realistic storage + USB chain:
// mount <- fs <- part <- disk <- sd_mod <- usb_storage <- usb <- xhci_pci <- pci
// (arrows are the default HW->MOD->logical data direction).
func flippedDependencyGraph() *model.Graph {
	g := model.New()
	add := func(id, kind, group, label string) {
		g.AddNode(&model.Node{ID: id, Kind: kind, Group: group, Label: label})
	}
	add("mnt", "mount", model.GroupFilesystem, "/boot")
	add("fs", "fs", model.GroupFilesystem, "ext2")
	add("part", "part", model.GroupStorage, "sda1")
	add("disk", "disk", model.GroupStorage, "sda")
	add("sd_mod", "module", model.GroupModules, "sd_mod")
	add("usb_storage", "module", model.GroupModules, "usb_storage")
	add("usb", "usb", model.GroupHardware, "2-2")
	add("xhci_pci", "module", model.GroupModules, "xhci_pci")
	add("pci", "pci", model.GroupHardware, "0000:00:0d.0")
	add("unrelated", "disk", model.GroupStorage, "sdz")
	add("alias", "alias", model.GroupNaming, "by-id/sda")
	g.AddEdge("fs", "mnt", "mounted at", model.ClassData, "mount")
	g.AddEdge("part", "fs", "filesystem", model.ClassData, "filesystem")
	g.AddEdge("disk", "part", "partition", model.ClassData, "partition")
	g.AddEdge("sd_mod", "disk", "provides", model.ClassData, "module-provides")
	g.AddEdge("usb_storage", "sd_mod", "provides", model.ClassData, "module-provides")
	g.AddEdge("usb", "usb_storage", "driver", model.ClassData, "module-provides")
	g.AddEdge("xhci_pci", "usb", "provides", model.ClassData, "module-provides")
	g.AddEdge("pci", "xhci_pci", "driver", model.ClassData, "module-provides")
	g.AddEdge("alias", "part", "alias of", model.ClassInfo, "alias")
	g.Finalize()
	layout.AssignRanks(g)
	return g
}

func TestDependenciesIsolationKeepsModulesInFlippedMode(t *testing.T) {
	want := []string{"mnt", "fs", "part", "disk", "sd_mod", "usb_storage", "usb", "xhci_pci", "pci"}
	checkDeps := func(t *testing.T, u *UI) {
		t.Helper()
		u.setIsolation(isolationDeps)
		checkVisible(t, u, want...)
		for _, hidden := range []string{"unrelated", "alias"} {
			if _, ok := u.lay.Pos[hidden]; ok {
				t.Errorf("Dependencies should not show %s", hidden)
			}
		}
		if got := u.isolationScopeCount(); got != len(want)-1 {
			t.Errorf("Dependencies count = %d, want %d", got, len(want)-1)
		}
	}

	// Live flip while Dependencies isolation is active: the driver modules and
	// hardware must remain in the dependency chain in MOD→HW mode.
	g := flippedDependencyGraph()
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	u.selectNode("mnt", false, false)
	u.setIsolation(isolationDeps)
	checkVisible(t, u, want...)
	u.toggleModulePriority()
	if !u.flipModules {
		t.Fatal("expected MOD→HW mode")
	}
	// Edges are now logical -> module -> hardware.
	if !hasEdge(g, "disk", "sd_mod") || !hasEdge(g, "sd_mod", "usb_storage") || !hasEdge(g, "xhci_pci", "pci") {
		t.Fatalf("module chain was not reversed")
	}
	if hasEdge(g, "pci", "xhci_pci") || hasEdge(g, "sd_mod", "disk") {
		t.Fatalf("default-direction module edges still present after flip")
	}
	checkVisible(t, u, want...)
	if got := u.isolationScopeCount(); got != len(want)-1 {
		t.Errorf("flipped live Dependencies count = %d, want %d", got, len(want)-1)
	}
	// Selection stays on the mount and flipping back also keeps the chain.
	if u.selected != "mnt" {
		t.Errorf("selected = %q, want mnt", u.selected)
	}
	u.toggleModulePriority()
	checkVisible(t, u, want...)

	// Startup --flip-module-chain (graph reversed before NewUI) behaves the
	// same as the live flip.
	fg := flippedDependencyGraph()
	fg.ReverseEdges("module-provides")
	fg.Finalize()
	layout.AssignRanks(fg)
	fu, err := NewUI(fg, Options{Width: 1440, Height: 900, FlipModuleChain: true})
	if err != nil {
		t.Fatalf("NewUI flipped: %v", err)
	}
	fu.selectNode("mnt", false, false)
	checkDeps(t, fu)
	// Toggling back to default orientation also works.
	fu.toggleModulePriority()
	checkDeps(t, fu)
}
