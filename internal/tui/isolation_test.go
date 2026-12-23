package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"wire/internal/layout"
	"wire/internal/model"
)

func tuiIsolationGraph() *model.Graph {
	g := model.New()
	add := func(id, kind, group, label string) {
		g.AddNode(&model.Node{ID: id, Kind: kind, Group: group, Label: label})
	}
	add("p", "usb", model.GroupHardware, "port-p")
	add("d", "usb", model.GroupHardware, "port-d")
	add("lv", "lv", model.GroupStorage, "lv-sel")
	add("fs", "fs", model.GroupFilesystem, "fs-1")
	add("mnt", "mount", model.GroupFilesystem, "mnt-1")
	add("a1", "alias", model.GroupNaming, "alias-1")
	add("z", "module", model.GroupModules, "mod-z")
	add("x", "disk", model.GroupStorage, "disk-x")
	add("y", "usb", model.GroupHardware, "port-y")
	g.AddEdge("p", "lv", "hardware", model.ClassData, "hardware")
	g.AddEdge("lv", "fs", "filesystem", model.ClassData, "filesystem")
	g.AddEdge("fs", "mnt", "mounted at", model.ClassData, "mount")
	g.AddEdge("a1", "lv", "alias of", model.ClassInfo, "alias")
	g.AddEdge("z", "lv", "drives", model.ClassData, "module-provides")
	g.AddEdge("d", "x", "partition", model.ClassData, "partition")
	g.AddEdge("d", "y", "port", model.ClassData, "hardware")
	g.Finalize()
	layout.AssignRanks(g)
	return g
}

func sortedVisible(m *tuiModel) map[string]bool {
	out := map[string]bool{}
	for _, n := range m.visible {
		out[n.ID] = true
	}
	return out
}

func checkTUIVisible(t *testing.T, m *tuiModel, want ...string) {
	t.Helper()
	got := sortedVisible(m)
	if len(got) != len(want) {
		t.Fatalf("visible = %v, want %v", visibleIDs(m), want)
	}
	for _, id := range want {
		if !got[id] {
			t.Errorf("visible list missing %s: %v", id, visibleIDs(m))
		}
	}
}

func TestTUIAllIsolationStops(t *testing.T) {
	g := tuiIsolationGraph()
	m := newTestTUIModel(g)
	m.tabIndex = 1 // Storage
	m.showAliases = false
	m.selected = "lv"
	m.rebuildList()

	// i enters isolation at the last/default stop (Direct): selected + direct
	// upstream/downstream neighbours in the active lens, aliases/modules
	// included and view filters bypassed.
	m.Update(keyRune('i'))
	if m.isolation != tuiIsoDirect {
		t.Fatalf("i from off = %q, want Direct", tuiIsoName(m.isolation))
	}
	checkTUIVisible(t, m, "p", "lv", "fs", "a1", "z")
	if view := m.View(); !strings.Contains(view, "isolate: Direct") {
		t.Errorf("context line should show isolate: Direct")
	}
	if !strings.Contains(m.status, "Isolated (Direct)") || !strings.Contains(m.status, "direct links") {
		t.Errorf("Direct status = %q", m.status)
	}

	// I cycles to Dependencies: backing data-only chain (p + module z, selected
	// lv); info alias a1 and downstream fs/mnt are excluded.
	m.Update(keyRune('I'))
	if m.isolation != tuiIsoDependencies {
		t.Fatalf("I from Direct = %q, want Dependencies", tuiIsoName(m.isolation))
	}
	checkTUIVisible(t, m, "lv", "p", "z")
	if !strings.Contains(m.status, "Isolated (Dependencies)") || !strings.Contains(m.status, "module links follow logical → driver → hardware") {
		t.Errorf("Dependencies status = %q", m.status)
	}

	// Dependencies ignore the active flow lens (even Info still uses data).
	m.flow = model.FlowInfo
	m.rebuildList()
	checkTUIVisible(t, m, "lv", "p", "z")
	m.flow = model.FlowAll
	m.rebuildList()

	// I cycles to Only selected: only lv remains.
	m.Update(keyRune('I'))
	if m.isolation != tuiIsoOnly {
		t.Fatalf("I from Dependencies = %q, want Only", tuiIsoName(m.isolation))
	}
	checkTUIVisible(t, m, "lv")
	if !strings.Contains(m.status, "Only selected") {
		t.Errorf("Only status = %q", m.status)
	}

	// I cycles to Related: full closure in the active lens.
	m.Update(keyRune('I'))
	if m.isolation != tuiIsoRelated {
		t.Fatalf("I from Only = %q, want Related", tuiIsoName(m.isolation))
	}
	checkTUIVisible(t, m, "p", "lv", "fs", "mnt", "a1", "z")
	if !strings.Contains(m.status, "Isolated (Related)") || !strings.Contains(m.status, "full relevant closure") {
		t.Errorf("Related status = %q", m.status)
	}

	// I cycles back to Direct.
	m.Update(keyRune('I'))
	if m.isolation != tuiIsoDirect {
		t.Fatalf("I from Related = %q, want Direct", tuiIsoName(m.isolation))
	}
	// i toggles isolation off and restores the Storage view filters.
	m.Update(keyRune('i'))
	if m.isolated() {
		t.Fatalf("i should turn isolation off, got %q", tuiIsoName(m.isolation))
	}
	checkTUIVisible(t, m, "lv", "x")
	if !strings.Contains(m.status, "Isolation off") {
		t.Errorf("off status = %q", m.status)
	}
}

func TestTUIIsolationLinkedAdditiveAndEsc(t *testing.T) {
	g := tuiIsolationGraph()
	m := newTestTUIModel(g)
	m.tabIndex = 1
	m.showAliases = false
	m.selected = "lv"
	m.rebuildList()

	// Start at Only, then turn Linked on: Linked unions the full closure into
	// any stop, so all six closure objects appear while isolation stays Only.
	m.setIsolation(tuiIsoOnly)
	checkTUIVisible(t, m, "lv")
	m.Update(keyRune('l'))
	if !m.linked || m.isolation != tuiIsoOnly {
		t.Fatalf("linked=%v isolation=%q, want linked at Only", m.linked, tuiIsoName(m.isolation))
	}
	checkTUIVisible(t, m, "p", "lv", "fs", "mnt", "a1", "z")
	if !strings.Contains(m.status, "Isolation (Only selected)") {
		t.Errorf("linked+Only status = %q", m.status)
	}
	if view := m.View(); !strings.Contains(view, "isolate+linked: Only") {
		t.Errorf("context line should show isolate+linked: Only")
	}
	// Turning Linked off keeps the selected Only stop.
	m.Update(keyRune('l'))
	if m.linked || m.isolation != tuiIsoOnly {
		t.Fatalf("after linked off: linked=%v isolation=%q", m.linked, tuiIsoName(m.isolation))
	}
	checkTUIVisible(t, m, "lv")

	// Esc turns isolation off first (keeping Linked on), then Linked off.
	m.Update(keyRune('l'))
	m.Update(keyRune('i')) // Off
	if m.isolated() || !m.linked {
		t.Fatalf("i off with Linked on: isolated=%v linked=%v", m.isolated(), m.linked)
	}
	checkTUIVisible(t, m, "p", "lv", "fs", "mnt", "a1", "z")
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.linked {
		t.Errorf("Esc with Linked on and isolation off should turn Linked off")
	}
	checkTUIVisible(t, m, "lv", "x")

	// Esc with isolation active and Linked off turns isolation off.
	m.setIsolation(tuiIsoRelated)
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.isolated() {
		t.Errorf("Esc should turn isolation off, got %q", tuiIsoName(m.isolation))
	}
	checkTUIVisible(t, m, "lv", "x")
}

func TestTUIIsolationLastStopAndFlowLens(t *testing.T) {
	g := tuiIsolationGraph()
	m := newTestTUIModel(g)
	m.tabIndex = 1
	m.showAliases = false
	m.selected = "lv"
	m.rebuildList()

	// Select Dependencies via I cycle (last stop = Dependencies), turn off with
	// i, then i again restores Dependencies rather than Direct.
	m.Update(keyRune('i')) // Direct
	m.Update(keyRune('I')) // Dependencies
	m.Update(keyRune('i')) // Off
	if m.isolated() || m.isolationLast != tuiIsoDependencies {
		t.Fatalf("after off: isolation=%q last=%q", tuiIsoName(m.isolation), tuiIsoName(m.isolationLast))
	}
	m.Update(keyRune('i'))
	if m.isolation != tuiIsoDependencies {
		t.Fatalf("i should restore last stop Dependencies, got %q", tuiIsoName(m.isolation))
	}

	// Direct and Related follow the active flow lens; Dependencies does not.
	m.setIsolation(tuiIsoDirect)
	m.setFlowForTest(model.FlowInfo)
	m.rebuildList()
	// In the info-only lens lv's only directly connected object is alias a1.
	checkTUIVisible(t, m, "lv", "a1")
	m.setIsolation(tuiIsoRelated)
	checkTUIVisible(t, m, "lv", "a1")
	m.setIsolation(tuiIsoDependencies)
	checkTUIVisible(t, m, "lv", "p", "z") // data-only backing chain ignores Info lens
}

// setFlowForTest is a small helper to set the lens and refresh the status
// without cycling through keys in tests.
func (m *tuiModel) setFlowForTest(flow string) {
	m.flow = flow
	m.rebuildList()
}

func TestTUIDependenciesStopInFlippedModeKeepsModules(t *testing.T) {
	want := map[string]bool{"mnt": true, "fs": true, "part": true, "disk": true, "sd_mod": true, "usb_storage": true, "usb": true, "xhci_pci": true, "pci": true}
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
	g.AddEdge("fs", "mnt", "mounted at", model.ClassData, "mount")
	g.AddEdge("part", "fs", "filesystem", model.ClassData, "filesystem")
	g.AddEdge("disk", "part", "partition", model.ClassData, "partition")
	g.AddEdge("sd_mod", "disk", "provides", model.ClassData, "module-provides")
	g.AddEdge("usb_storage", "sd_mod", "provides", model.ClassData, "module-provides")
	g.AddEdge("usb", "usb_storage", "driver", model.ClassData, "module-provides")
	g.AddEdge("xhci_pci", "usb", "provides", model.ClassData, "module-provides")
	g.AddEdge("pci", "xhci_pci", "driver", model.ClassData, "module-provides")
	g.Finalize()
	layout.AssignRanks(g)

	m := newTestTUIModel(g)
	m.selected = "mnt"
	m.rebuildList()
	m.setIsolation(tuiIsoDependencies)
	checkSet := func(tag string) {
		t.Helper()
		got := sortedVisible(m)
		if len(got) != len(want) {
			t.Fatalf("%s: visible = %v, want %d objects", tag, visibleIDs(m), len(want))
		}
		for id := range want {
			if !got[id] {
				t.Errorf("%s: missing %s (visible %v)", tag, id, visibleIDs(m))
			}
		}
	}
	checkSet("default")
	m.Update(keyRune('m'))
	if !m.flipModules {
		t.Fatal("m should enter MOD→HW mode")
	}
	checkSet("flipped")
	if m.isolation != tuiIsoDependencies || m.selected != "mnt" {
		t.Errorf("flip should preserve isolation stop/selection: stop=%q selected=%q", tuiIsoName(m.isolation), m.selected)
	}
	m.Update(keyRune('m'))
	checkSet("default again")
}
