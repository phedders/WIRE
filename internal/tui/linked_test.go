package tui

import (
	"testing"

	"wire/internal/model"
)

func TestTUILinkedSelectorIgnoresViewFilters(t *testing.T) {
	g := model.New()
	add := func(id, kind, group, label string) {
		g.AddNode(&model.Node{ID: id, Kind: kind, Group: group, Label: label})
	}
	add("p", "usb", model.GroupHardware, "port-p")
	add("lv", "lv", model.GroupStorage, "lv-sel")
	add("fs", "fs", model.GroupFilesystem, "fs-1")
	add("mnt", "mount", model.GroupFilesystem, "mnt-1")
	add("a1", "alias", model.GroupNaming, "alias-1")
	add("z", "module", model.GroupModules, "mod-z")
	add("x", "disk", model.GroupStorage, "disk-x")
	g.AddEdge("p", "lv", "hardware", model.ClassData, "hardware")
	g.AddEdge("lv", "fs", "filesystem", model.ClassData, "filesystem")
	g.AddEdge("fs", "mnt", "mounted at", model.ClassData, "mount")
	g.AddEdge("a1", "lv", "alias of", model.ClassInfo, "alias")
	g.AddEdge("z", "lv", "drives", model.ClassData, "module-provides")
	g.Finalize()

	// View selector = Storage only, aliases hidden.
	m := &tuiModel{g: g, flow: model.FlowAll, selected: "lv", tabIndex: 1, showAliases: false}
	m.linked = true
	m.rebuildList()

	// The TUI Linked selector is a focused list: only the selected object and
	// its relevant closure are listed (unrelated storage x is omitted).
	want := map[string]bool{"p": true, "lv": true, "fs": true, "mnt": true, "a1": true, "z": true}
	if len(m.visible) != len(want) {
		t.Fatalf("linked TUI list has %d objects, want %d: %v", len(m.visible), len(want), visibleIDs(m))
	}
	for _, n := range m.visible {
		if !want[n.ID] {
			t.Errorf("unexpected object %s in linked list", n.ID)
		}
	}
	if got := m.relevantCount(); got != 5 {
		t.Errorf("relevantCount = %d, want 5", got)
	}

	// Data lens removes the info-only alias ancestor.
	m.flow = model.FlowData
	m.rebuildList()
	for _, n := range m.visible {
		if n.ID == "a1" {
			t.Errorf("alias a1 should not be listed in linked data-flow mode")
		}
	}
	if len(m.visible) != 5 {
		t.Errorf("linked data-flow list has %d objects, want 5: %v", len(m.visible), visibleIDs(m))
	}

	// Switching Linked off restores the Storage view selector: only storage
	// objects remain.
	m.flow = model.FlowAll
	m.linked = false
	m.rebuildList()
	if len(m.visible) != 2 {
		t.Fatalf("after Linked off, list has %d objects, want 2 (lv and x): %v", len(m.visible), visibleIDs(m))
	}
	if m.selected != "lv" {
		t.Errorf("selected object = %q, want lv to stay selected", m.selected)
	}
}

func visibleIDs(m *tuiModel) []string {
	out := make([]string, len(m.visible))
	for i, n := range m.visible {
		out[i] = n.ID
	}
	return out
}

func TestTUICombinedLinkedAndIsolate(t *testing.T) {
	g := model.New()
	add := func(id, kind, group, label string) {
		g.AddNode(&model.Node{ID: id, Kind: kind, Group: group, Label: label})
	}
	add("p", "usb", model.GroupHardware, "port-p")
	add("lv", "lv", model.GroupStorage, "lv-sel")
	add("fs", "fs", model.GroupFilesystem, "fs-1")
	add("mnt", "mount", model.GroupFilesystem, "mnt-1")
	add("a1", "alias", model.GroupNaming, "alias-1")
	add("z", "module", model.GroupModules, "mod-z")
	add("x", "disk", model.GroupStorage, "disk-x")
	g.AddEdge("p", "lv", "hardware", model.ClassData, "hardware")
	g.AddEdge("lv", "fs", "filesystem", model.ClassData, "filesystem")
	g.AddEdge("fs", "mnt", "mounted at", model.ClassData, "mount")
	g.AddEdge("a1", "lv", "alias of", model.ClassInfo, "alias")
	g.AddEdge("z", "lv", "drives", model.ClassData, "module-provides")
	g.Finalize()

	m := &tuiModel{g: g, flow: model.FlowAll, selected: "lv", tabIndex: 1, showAliases: false}
	m.linked = true
	m.isolation = tuiIsoDirect
	m.rebuildList()
	if len(m.visible) != 6 { // full closure, unrelated storage x excluded by Isolate
		t.Fatalf("Isolate+Linked list has %d objects, want 6: %v", len(m.visible), visibleIDs(m))
	}
	for _, n := range m.visible {
		if n.ID == "x" {
			t.Errorf("Isolate+Linked list should not contain unrelated x")
		}
	}
	if m.relevantCount() != 5 {
		t.Errorf("relevantCount with both on = %d, want 5", m.relevantCount())
	}

	// Turning Linked off keeps Isolate active and narrows the list to direct
	// links in the current view (mnt is transitive and disappears).
	m.toggleLinked()
	if m.linked || !m.isolated() {
		t.Fatalf("toggleLinked off should keep isolate on (linked=%v isolation=%q)", m.linked, tuiIsoName(m.isolation))
	}
	if len(m.visible) != 5 {
		t.Fatalf("Isolate-only list has %d objects, want 5: %v", len(m.visible), visibleIDs(m))
	}
	for _, n := range m.visible {
		if n.ID == "mnt" {
			t.Errorf("Isolate-only list should not contain transitive mount mnt")
		}
	}

	// Turning Linked back on while Isolate is on expands back to the closure.
	m.toggleLinked()
	if !m.linked || !m.isolated() {
		t.Fatalf("toggleLinked on should keep isolate on (linked=%v isolation=%q)", m.linked, tuiIsoName(m.isolation))
	}
	if len(m.visible) != 6 {
		t.Errorf("Isolate+Linked list after Linked on has %d objects, want 6: %v", len(m.visible), visibleIDs(m))
	}

	// Turning Isolate off keeps Linked on (focused closure list without x).
	m.toggleIsolate()
	if m.isolated() || !m.linked {
		t.Fatalf("toggleIsolate off should keep linked on (linked=%v isolation=%q)", m.linked, tuiIsoName(m.isolation))
	}
	if len(m.visible) != 6 {
		t.Errorf("Linked-only list has %d objects, want 6: %v", len(m.visible), visibleIDs(m))
	}

	// Turning Linked off restores the Storage view selector (lv and x).
	m.toggleLinked()
	if len(m.visible) != 2 {
		t.Errorf("after both off, list has %d objects, want 2: %v", len(m.visible), visibleIDs(m))
	}
}
