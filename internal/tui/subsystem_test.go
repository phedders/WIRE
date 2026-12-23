package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"wire/internal/layout"
	"wire/internal/model"
)

func keyRune(r rune) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
}

func tuiSubsystemGraph() *model.Graph {
	g := model.New()
	add := func(id, kind, group, label string) {
		g.AddNode(&model.Node{ID: id, Kind: kind, Group: group, Label: label})
	}
	add("pci0", "pci", model.GroupHardware, "pci0")
	add("mod0", "module", model.GroupModules, "snd_hda_intel")
	add("card0", "alsa", model.GroupAudio, "card0")
	add("pcm0", "alsa-pcm", model.GroupAudio, "pcm0")
	add("disk0", "disk", model.GroupStorage, "sda")
	add("part0", "part", model.GroupStorage, "sda1")
	add("fs0", "fs", model.GroupFilesystem, "ext4")
	add("mnt0", "mount", model.GroupFilesystem, "/")
	add("alias0", "alias", model.GroupNaming, "by-id/x")
	add("bios0", "bios", model.GroupBoot, "BIOS")
	g.AddEdge("pci0", "mod0", "driver", model.ClassData, "module-provides")
	g.AddEdge("mod0", "card0", "provides", model.ClassData, "module-provides")
	g.AddEdge("card0", "pcm0", "PCM", model.ClassData, "alsa")
	g.AddEdge("disk0", "part0", "partition", model.ClassData, "partition")
	g.AddEdge("part0", "fs0", "filesystem", model.ClassData, "filesystem")
	g.AddEdge("fs0", "mnt0", "mounted at", model.ClassData, "mount")
	g.Finalize()
	layout.AssignRanks(g)
	return g
}

func newTestTUIModel(g *model.Graph) *tuiModel {
	m := &tuiModel{g: g, flow: model.FlowAll, width: 150, height: 45, showAliases: false, mode: "normal"}
	m.rebuildList()
	if m.selected == "" && len(m.visible) > 0 {
		m.selected = m.visible[0].ID
	}
	m.ensureListVisible()
	return m
}

func edgePresent(g *model.Graph, from, to string) bool {
	for _, e := range g.Edges {
		if e.From == from && e.To == to {
			return true
		}
	}
	return false
}

func TestTUIDriverPriorityToggle(t *testing.T) {
	g := tuiSubsystemGraph()
	m := newTestTUIModel(g)
	m.selected = "card0"
	m.rebuildList()
	if m.flipModules {
		t.Fatal("flipModules should default to false")
	}
	m.Update(keyRune('m'))
	if !m.flipModules || !m.opts.FlipModuleChain {
		t.Fatalf("m should flip driver priority: flip=%v opts=%v", m.flipModules, m.opts.FlipModuleChain)
	}
	if edgePresent(g, "pci0", "mod0") || edgePresent(g, "mod0", "card0") {
		t.Errorf("default module edges still present after flip")
	}
	if !edgePresent(g, "card0", "mod0") || !edgePresent(g, "mod0", "pci0") {
		t.Errorf("flipped chain should be card0 -> mod0 -> pci0")
	}
	if !strings.Contains(m.status, "logical → module → hardware") {
		t.Errorf("flip status = %q", m.status)
	}
	if view := m.View(); !strings.Contains(view, "MOD→HW") {
		t.Errorf("view should show MOD→HW priority chip after flip")
	}
	if m.selected != "card0" {
		t.Errorf("selection should be preserved across flip, got %q", m.selected)
	}
	m.Update(keyRune('m'))
	if m.flipModules || m.opts.FlipModuleChain {
		t.Fatal("m should restore default driver priority")
	}
	if !edgePresent(g, "pci0", "mod0") || !edgePresent(g, "mod0", "card0") {
		t.Errorf("toggling back did not restore default module chain")
	}
	if edgePresent(g, "card0", "mod0") {
		t.Errorf("reversed edge still present after toggling back")
	}
	if view := m.View(); !strings.Contains(view, "HW→MOD") || strings.Contains(view, "MOD→HW") {
		t.Errorf("view should show HW→MOD after restoring default")
	}
}

func TestTUISubsystemTreeNavigationAndZoom(t *testing.T) {
	g := tuiSubsystemGraph()
	m := newTestTUIModel(g)
	// Start on the Storage view with aliases hidden so we can verify that a
	// subsystem zoom suspends the view selectors.
	m.tabIndex = 1 // Storage
	m.selected = "disk0"
	m.rebuildList()

	m.Update(keyRune('s'))
	if m.mode != "sys" {
		t.Fatalf("s should open sys tree, mode=%q", m.mode)
	}
	if m.sysCursor != "all" {
		t.Errorf("initial sys cursor = %q, want all", m.sysCursor)
	}
	if view := m.View(); !strings.Contains(view, "Subsystem zoom") || !strings.Contains(view, "/sys/class/sound") {
		t.Errorf("sys tree view missing title/rows")
	}
	// Collapse and re-expand sys/class with Left/Right.
	m.sysCursor = "sys/class"
	m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if m.sysExpanded["sys/class"] {
		t.Errorf("Left should collapse sys/class")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if !m.sysExpanded["sys/class"] {
		t.Errorf("Right should expand sys/class")
	}
	// Right on an expanded branch moves to its first child; Left moves back up.
	m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if m.sysCursor != "sys/class/net" {
		t.Errorf("Right on expanded sys/class should move to first child, got %q", m.sysCursor)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if m.sysCursor != "sys/class" {
		t.Errorf("Left on child should move to parent, got %q", m.sysCursor)
	}

	// Zoom into /sys/class/sound: only audio objects remain, though the active
	// tab is Storage and aliases are off.
	m.sysCursor = "sys/class/sound"
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.mode != "normal" {
		t.Errorf("Enter should close tree, mode=%q", m.mode)
	}
	if m.subsystemID != "sys/class/sound" {
		t.Fatalf("subsystemID = %q, want sys/class/sound", m.subsystemID)
	}
	if ids := strings.Join(visibleIDs(m), ","); ids != "card0,pcm0" && ids != "pcm0,card0" {
		t.Fatalf("sound zoom visible = %s, want card0,pcm0", ids)
	}
	if m.selected != "card0" && m.selected != "pcm0" {
		t.Errorf("zoom should select an audio object, got %q", m.selected)
	}
	if view := m.View(); !strings.Contains(view, "sys: /sys/class/sound") {
		t.Errorf("view should show active subsystem chip")
	}
	if view := m.View(); !strings.Contains(view, "Subsystem · /sys/class/sound") {
		t.Errorf("list title should show subsystem branch")
	}
	if m.status == "" || !strings.Contains(m.status, "/sys/class/sound") {
		t.Errorf("zoom status = %q", m.status)
	}

	// Linked intersects with the subsystem: closure around card0 includes
	// pci0/mod0, but only audio objects in the branch stay visible.
	m.Update(keyRune('l'))
	if !m.linked {
		t.Fatal("l should toggle Linked on")
	}
	for _, n := range m.visible {
		if n.Group != model.GroupAudio {
			t.Errorf("linked + subsystem should intersect to audio, got %s (%s)", n.ID, n.Group)
		}
	}
	if len(m.visible) != 2 {
		t.Errorf("linked + sound zoom visible = %v, want 2 audio objects", visibleIDs(m))
	}

	// Esc order: subsystem zoom clears before Linked, then Linked clears.
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.subsystemID != "" {
		t.Errorf("Esc with Linked + subsystem should clear subsystem first, got %q", m.subsystemID)
	}
	if !m.linked {
		t.Errorf("Linked should remain active after clearing subsystem with Esc")
	}
	if !strings.Contains(m.status, "Subsystem zoom off") {
		t.Errorf("clear status = %q", m.status)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.linked {
		t.Errorf("second Esc should clear Linked")
	}

	// Zooming into a branch from the Storage tab and clearing it restores a
	// view where the selected audio object is visible (switches to All).
	m.tabIndex = 1
	m.selected = "disk0"
	m.rebuildList()
	m.sysCursor = "sys/class/sound"
	m.zoomToSubsystem("sys/class/sound")
	if m.selected != "card0" && m.selected != "pcm0" {
		t.Fatalf("zoom selected = %q", m.selected)
	}
	m.zoomToSubsystem("all")
	if m.subsystemID != "" {
		t.Errorf("zoom all should clear subsystemID, got %q", m.subsystemID)
	}
	if m.tabGroup() != "" {
		t.Errorf("clearing zoom should switch to All so the selected object stays visible, tab=%q", m.tabGroup())
	}
	if m.indexOfSelected() < 0 {
		t.Errorf("selected object %q should remain visible after clearing zoom", m.selected)
	}
	if m.status != "" && !strings.Contains(m.status, "Subsystem zoom off") {
		t.Errorf("clear-zoom status = %q", m.status)
	}
}

func TestTUISubsystemAliasesAndEscClosing(t *testing.T) {
	g := tuiSubsystemGraph()
	m := newTestTUIModel(g)
	m.showAliases = false
	m.tabIndex = 1
	m.rebuildList()
	// /dev/aliases is empty under Storage, but zooming to it must suspend the
	// group tab and show the naming alias.
	m.zoomToSubsystem("dev/aliases")
	if len(m.visible) != 1 || m.visible[0].ID != "alias0" {
		t.Fatalf("alias subsystem zoom visible = %v, want alias0", visibleIDs(m))
	}
	// s opens the tree with current subsystem selected; s closes without
	// changing the zoom.
	m.Update(keyRune('s'))
	if m.mode != "sys" || m.sysCursor != "dev/aliases" {
		t.Fatalf("s open: mode=%q cursor=%q", m.mode, m.sysCursor)
	}
	m.Update(keyRune('s'))
	if m.mode != "normal" {
		t.Fatalf("s should close sys menu, mode=%q", m.mode)
	}
	if m.subsystemID != "dev/aliases" {
		t.Errorf("closing sys menu should keep zoom, got %q", m.subsystemID)
	}
	// Esc closes the menu when it is open without clearing the zoom.
	m.Update(keyRune('s'))
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.mode != "normal" || m.subsystemID != "dev/aliases" {
		t.Errorf("Esc in sys menu should close menu and keep zoom: mode=%q sub=%q", m.mode, m.subsystemID)
	}
	// Esc on canvas clears the zoom and re-enables the alias toggle state.
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.subsystemID != "" {
		t.Errorf("Esc should clear subsystem zoom, got %q", m.subsystemID)
	}
	if !m.showAliases {
		t.Errorf("clearing alias subsystem zoom should enable aliases so the selected alias stays visible")
	}
	if m.indexOfSelected() < 0 {
		t.Errorf("selected alias should be visible after clearing zoom")
	}
}
