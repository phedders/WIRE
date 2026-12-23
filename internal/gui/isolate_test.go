package gui

import (
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func isolateTestGraph() *model.Graph {
	g := model.New()
	add := func(id, kind, group, label string) {
		g.AddNode(&model.Node{ID: id, Kind: kind, Group: group, Label: label})
	}
	add("a", "lv", model.GroupStorage, "lv-a")
	add("b", "part", model.GroupStorage, "part-b")
	add("c", "fs", model.GroupFilesystem, "fs-c")
	add("d", "alias", model.GroupNaming, "alias-d")
	add("e", "module", model.GroupModules, "mod-e")
	add("f", "disk", model.GroupStorage, "disk-f")
	g.AddEdge("b", "a", "allocates", model.ClassData, "lvm-lv")
	g.AddEdge("a", "c", "filesystem", model.ClassData, "filesystem")
	g.AddEdge("d", "a", "alias of", model.ClassInfo, "alias")
	g.AddEdge("e", "a", "drives", model.ClassData, "module-provides")
	g.Finalize()
	layout.AssignRanks(g)
	return g
}

// isolationTestStack builds the chain used to test every slider stop:
//
//	p (hardware) -> lv -> fs -> mnt (downstream)
//	z (module)   -> lv
//	a1 (alias)   -> lv
//
// plus unrelated storage x and unrelated hardware y/d.
func isolationTestStack() *model.Graph {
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
	g.Finalize()
	layout.AssignRanks(g)
	return g
}

func visibleSet(u *UI) map[string]bool {
	out := map[string]bool{}
	for id := range u.lay.Pos {
		out[id] = true
	}
	return out
}

func checkVisible(t *testing.T, u *UI, want ...string) {
	t.Helper()
	got := visibleSet(u)
	if len(got) != len(want) {
		t.Fatalf("layout has %d nodes, want %d (%v), got %v", len(got), len(want), want, got)
	}
	for _, id := range want {
		if !got[id] {
			t.Errorf("layout missing node %s (got %v)", id, got)
		}
	}
}

func TestIsolationDirectStopShowsDirectLinks(t *testing.T) {
	g := isolateTestGraph()
	u, err := NewUI(g, Options{Width: 1300, Height: 850})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	if !u.selectNode("a", false, false) {
		t.Fatal("could not select node a")
	}
	// Even though aliases and modules are off by default, Direct counts every
	// directly linked object in the active flow lens (all flows here):
	// b (up), c (down), d (alias info), e (module provides) = 4.
	if got := u.directNeighbourCount(); got != 4 {
		t.Fatalf("directNeighbourCount (all flow) = %d, want 4", got)
	}
	u.toggleIsolate()
	if u.isolation != isolationDirect {
		t.Fatalf("i key should default to Direct, got %q", isolationLevelName(u.isolation))
	}
	checkVisible(t, u, "a", "b", "c", "d", "e")
	if _, ok := u.lay.Pos["f"]; ok {
		t.Errorf("isolated layout contains unlinked node f")
	}

	// Flow lens changes recompute Direct.
	u.setFlow(model.FlowData)
	checkVisible(t, u, "a", "b", "c", "e") // info-only alias d is excluded
	if got := u.directNeighbourCount(); got != 3 {
		t.Errorf("directNeighbourCount (data flow) = %d, want 3", got)
	}
	u.setFlow(model.FlowInfo)
	checkVisible(t, u, "a", "d")

	// Turning isolation off restores the normal group-filtered layout: aliases
	// and modules are hidden again.
	u.setFlow(model.FlowAll)
	u.toggleIsolate()
	if u.isolation != isolationOff {
		t.Fatal("isolation should be off")
	}
	if _, ok := u.lay.Pos["d"]; ok {
		t.Errorf("alias d visible after isolation off even though Aliases chip is off")
	}
	if _, ok := u.lay.Pos["e"]; ok {
		t.Errorf("module e visible after isolation off even though Mods chip is off")
	}
	if _, ok := u.lay.Pos["f"]; !ok {
		t.Errorf("unlinked but same-group node f should be visible after isolation off")
	}
}

func TestIsolationSliderStops(t *testing.T) {
	g := isolationTestStack()
	u, err := NewUI(g, Options{Width: 1300, Height: 850})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	if !u.selectNode("lv", false, false) {
		t.Fatal("select lv")
	}

	// Direct: selected + immediate neighbours in both directions (alias and
	// module included by the All lens).
	u.setIsolation(isolationDirect)
	checkVisible(t, u, "lv", "p", "fs", "a1", "z")
	if got := u.isolationScopeCount(); got != 4 {
		t.Errorf("Direct count = %d, want 4", got)
	}

	// Related: full relevant closure (adds the transitive downstream mount).
	u.setIsolation(isolationRelated)
	checkVisible(t, u, "lv", "p", "fs", "mnt", "a1", "z")
	if got := u.isolationScopeCount(); got != 5 {
		t.Errorf("Related count = %d, want 5", got)
	}

	// Dependencies: upstream data-only chain. Downstream fs/mnt and info alias
	// a1 are excluded; hardware port p and module z remain.
	u.setIsolation(isolationDeps)
	checkVisible(t, u, "lv", "p", "z")
	if got := u.isolationScopeCount(); got != 2 {
		t.Errorf("Deps count = %d, want 2", got)
	}

	// Only selected.
	u.setIsolation(isolationOnly)
	checkVisible(t, u, "lv")
	if got := u.isolationScopeCount(); got != 0 {
		t.Errorf("Only count = %d, want 0", got)
	}

	// The i key turns isolation off and restores the last non-off stop.
	u.toggleIsolate()
	if u.isolation != isolationOff {
		t.Fatalf("i should turn isolation off, got %q", isolationLevelName(u.isolation))
	}
	checkVisible(t, u, "p", "d", "lv", "fs", "mnt", "x", "y") // normal groups: mods/aliases off
	u.toggleIsolate()
	if u.isolation != isolationOnly {
		t.Fatalf("i should restore last stop Only, got %q", isolationLevelName(u.isolation))
	}
	u.toggleIsolate()
	u.setIsolation(isolationDeps)
	if u.isolation != isolationDeps {
		t.Fatalf("setIsolation(Deps) = %q", isolationLevelName(u.isolation))
	}
}

// TestIsolationDependenciesMountExample verifies the motivating example: a
// /boot mount at Dependencies shows its backing filesystem, storage devices,
// USB/PCI ports and driver modules, but not the parent / mount (or its NVMe
// stack), the /boot/efi submount, or naming aliases.
func TestIsolationDependenciesMountExample(t *testing.T) {
	g := model.New()
	add := func(id, kind, group, label string) {
		g.AddNode(&model.Node{ID: id, Kind: kind, Group: group, Label: label})
	}
	add("root-fs", "fs", model.GroupFilesystem, "root bcachefs")
	add("root-mnt", "mount", model.GroupFilesystem, "/")
	add("nvme", "disk", model.GroupStorage, "nvme0n1")
	add("boot-mnt", "mount", model.GroupFilesystem, "/boot")
	add("boot-fs", "fs", model.GroupFilesystem, "ext2 boot")
	add("efi-mnt", "mount", model.GroupFilesystem, "/boot/efi")
	add("efi-fs", "fs", model.GroupFilesystem, "vfat efi")
	add("sda", "disk", model.GroupStorage, "sda")
	add("sda2", "part", model.GroupStorage, "sda2")
	add("usb", "usb", model.GroupHardware, "2-2")
	add("pci", "pci", model.GroupHardware, "0000:00:0d.0")
	add("mod-usb", "module", model.GroupModules, "usb_storage")
	add("mod-xhci", "module", model.GroupModules, "xhci_pci")
	add("alias", "alias", model.GroupNaming, "disk/by-id/usb-sda")
	add("unrelated", "disk", model.GroupStorage, "sdz")

	g.AddEdge("nvme", "root-fs", "filesystem", model.ClassData, "filesystem")
	g.AddEdge("root-fs", "root-mnt", "mounted at", model.ClassData, "mount")
	g.AddEdge("root-mnt", "boot-mnt", "submount", model.ClassData, "mount-parent")
	g.AddEdge("boot-mnt", "efi-mnt", "submount", model.ClassData, "mount-parent")
	g.AddEdge("boot-fs", "boot-mnt", "mounted at", model.ClassData, "mount")
	g.AddEdge("efi-fs", "efi-mnt", "mounted at", model.ClassData, "mount")
	g.AddEdge("sda2", "boot-fs", "filesystem", model.ClassData, "filesystem")
	g.AddEdge("sda", "sda2", "partition", model.ClassData, "partition")
	g.AddEdge("usb", "sda", "hardware", model.ClassData, "hardware")
	g.AddEdge("pci", "usb", "USB controller", model.ClassData, "usb-controller")
	g.AddEdge("mod-usb", "sda", "drives", model.ClassData, "module-provides")
	g.AddEdge("mod-xhci", "pci", "drives", model.ClassData, "module-provides")
	g.AddEdge("alias", "sda2", "alias of", model.ClassInfo, "alias")
	g.Finalize()
	layout.AssignRanks(g)

	u, err := NewUI(g, Options{Width: 1300, Height: 850})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	if !u.selectNode("boot-mnt", false, false) {
		t.Fatal("select /boot")
	}

	// Direct includes the parent mount and the child submount — exactly what
	// the user does not want for the dependency view.
	u.setIsolation(isolationDirect)
	checkVisible(t, u, "boot-mnt", "boot-fs", "root-mnt", "efi-mnt")

	u.setIsolation(isolationDeps)
	want := []string{"boot-mnt", "boot-fs", "sda2", "sda", "usb", "pci", "mod-usb", "mod-xhci"}
	checkVisible(t, u, want...)
	for _, hidden := range []string{"root-mnt", "root-fs", "nvme", "efi-mnt", "efi-fs", "alias", "unrelated"} {
		if _, ok := u.lay.Pos[hidden]; ok {
			t.Errorf("Dependencies isolation should hide %s", hidden)
		}
	}
	if got := u.isolationScopeCount(); got != len(want)-1 {
		t.Errorf("Dependencies count = %d, want %d", got, len(want)-1)
	}

	// Even in Info lens the dependency chain stays connected and visible.
	u.setFlow(model.FlowInfo)
	checkVisible(t, u, want...)

	// Only shows the selected mount by itself.
	u.setFlow(model.FlowAll)
	u.setIsolation(isolationOnly)
	checkVisible(t, u, "boot-mnt")
}

func TestLinkedSelectorShowsRelevantObjectsRegardlessOfChips(t *testing.T) {
	g := isolationTestStack()
	u, err := NewUI(g, Options{Width: 1300, Height: 850})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	// Deselect the Hardware, Filesystem, Modules and Aliases selectors. Only
	// Storage remains enabled.
	for _, grp := range []string{model.GroupHardware, model.GroupFilesystem, model.GroupModules, model.GroupNaming} {
		u.groups[grp] = false
	}
	if !u.selectNode("lv", false, false) {
		t.Fatal("select lv")
	}
	u.rebuildLayout(false)
	checkVisible(t, u, "lv", "x") // lv (selected) + x (unrelated storage)
	if u.relevantCount() != 0 {
		t.Fatalf("relevantCount before Linked = %d, want 0", u.relevantCount())
	}

	u.toggleLinked()
	if !u.linked {
		t.Fatal("linked should be on")
	}
	// Full closure: p (hardware ancestor), fs + mnt (downstream), a1 (info
	// ancestor), z (module ancestor) = 5 objects, plus unrelated storage x.
	checkVisible(t, u, "p", "lv", "fs", "mnt", "a1", "z", "x")
	if _, ok := u.lay.Pos["y"]; ok {
		t.Errorf("unrelated hardware y should stay hidden while Hardware selector is off")
	}
	if got := u.relevantCount(); got != 5 {
		t.Errorf("relevantCount (all flow) = %d, want 5", got)
	}

	// Data lens drops the informational alias ancestor.
	u.setFlow(model.FlowData)
	if _, ok := u.lay.Pos["a1"]; ok {
		t.Errorf("data lens linked layout should not contain alias a1")
	}
	if got := u.relevantCount(); got != 4 {
		t.Errorf("relevantCount (data flow) = %d, want 4", got)
	}
	// Info lens keeps only alias links to the selected object.
	u.setFlow(model.FlowInfo)
	if got := u.relevantCount(); got != 1 {
		t.Errorf("relevantCount (info flow) = %d, want 1", got)
	}
	if _, ok := u.lay.Pos["a1"]; !ok {
		t.Errorf("info lens linked layout missing alias a1")
	}
	if _, ok := u.lay.Pos["fs"]; ok {
		t.Errorf("info lens linked layout should not contain data-only fs")
	}
	// Unrelated storage x remains because its selector is still on.
	if _, ok := u.lay.Pos["x"]; !ok {
		t.Errorf("unrelated storage x should remain visible while Storage selector is on")
	}

	u.setFlow(model.FlowAll)
	// Linked is additive to isolation: Direct + Linked unions the full closure,
	// excluding unrelated storage x.
	u.toggleIsolate()
	if u.isolation != isolationDirect || !u.linked {
		t.Fatalf("turning isolation on should keep Linked on and select Direct (isolation=%q linked=%v)", isolationLevelName(u.isolation), u.linked)
	}
	checkVisible(t, u, "p", "lv", "fs", "mnt", "a1", "z")
	if got := u.isolationScopeCount(); got != 5 {
		t.Errorf("isolationScopeCount with Linked = %d, want 5", got)
	}

	// Turning Linked off while isolation stays on narrows the scope to the
	// Direct stop (p, fs, a1, z plus selected); mnt is transitive.
	u.toggleLinked()
	if u.linked || u.isolation != isolationDirect {
		t.Fatalf("turning Linked off should keep Direct isolation on (isolation=%q linked=%v)", isolationLevelName(u.isolation), u.linked)
	}
	checkVisible(t, u, "lv", "p", "fs", "a1", "z")
	if _, ok := u.lay.Pos["mnt"]; ok {
		t.Errorf("Direct isolation should omit transitive mount mnt")
	}
	if got := u.isolationScopeCount(); got != 4 {
		t.Errorf("Direct count without Linked = %d, want 4", got)
	}

	// Re-enabling Linked while still isolated expands back to the closure.
	u.toggleLinked()
	if !u.linked || u.isolation != isolationDirect {
		t.Fatalf("re-enabling Linked should keep Direct isolation on (isolation=%q linked=%v)", isolationLevelName(u.isolation), u.linked)
	}
	checkVisible(t, u, "p", "lv", "fs", "mnt", "a1", "z")

	// Turning isolation off while Linked remains gives the additive Linked map:
	// enabled storage objects (lv, x) plus the full closure.
	u.toggleIsolate()
	if u.isolation != isolationOff || !u.linked {
		t.Fatalf("turning isolation off should keep Linked on (isolation=%q linked=%v)", isolationLevelName(u.isolation), u.linked)
	}
	checkVisible(t, u, "p", "lv", "fs", "mnt", "a1", "z", "x")
	if _, ok := u.lay.Pos["x"]; !ok {
		t.Errorf("Linked-only layout should include unrelated enabled storage x")
	}

	// Turning Linked off restores plain selector filtering and keeps the
	// selected object visible.
	u.toggleLinked()
	if u.linked {
		t.Fatal("linked should be off")
	}
	checkVisible(t, u, "lv", "x")
}

func TestIsolationSliderHitAndDrag(t *testing.T) {
	g := isolationTestStack()
	u, err := NewUI(g, Options{Width: 1300, Height: 850})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	u.selectNode("lv", false, false)
	_ = u.Render()
	r := u.isolationRect
	if r.W <= 0 || r.H <= 0 {
		t.Fatal("isolation slider rect was not recorded during render")
	}
	const pad = 10.0
	x0, x1 := r.X+pad, r.X+r.W-pad
	y := r.Y + r.H/2
	// Clicking near 75% should snap to Dependencies (stop 3 of 4).
	xDeps := x0 + (x1-x0)*0.75
	if hit, ok := u.hitAt(xDeps, y); !ok || hit.action != actIsolation {
		t.Fatalf("slider hit at %.1f,%.1f = %+v ok=%v, want actIsolation", xDeps, y, hit, ok)
	}
	u.HandleEvent(Event{Type: EvDown, X: xDeps, Y: y})
	if u.isolation != isolationDeps {
		t.Fatalf("slider click at 75%% yielded %q, want Dependencies", isolationLevelName(u.isolation))
	}
	if !u.draggingIsolation {
		t.Fatal("draggingIsolation should be true while held")
	}
	// Drag to the far left → Off.
	u.HandleEvent(Event{Type: EvMotion, X: x0 - 20, Y: y})
	if u.isolation != isolationOff {
		t.Fatalf("dragging to left end yielded %q, want Off", isolationLevelName(u.isolation))
	}
	// Drag to the far right while still held → Only selected.
	u.HandleEvent(Event{Type: EvMotion, X: x1 + 20, Y: y})
	if u.isolation != isolationOnly {
		t.Fatalf("dragging to right end yielded %q, want Only selected", isolationLevelName(u.isolation))
	}
	u.HandleEvent(Event{Type: EvUp, X: x1 + 20, Y: y})
	if u.draggingIsolation {
		t.Fatal("draggingIsolation should clear on mouse up")
	}
	// The i key turns isolation off and restores the dragged-to stop.
	u.toggleIsolate()
	if u.isolation != isolationOff {
		t.Fatalf("i should turn isolation off, got %q", isolationLevelName(u.isolation))
	}
	u.toggleIsolate()
	if u.isolation != isolationOnly {
		t.Fatalf("i should restore Only, got %q", isolationLevelName(u.isolation))
	}
	// The canvas pill exits isolation.
	_ = u.Render()
	var pill hitRegion
	for _, h := range u.hits {
		if h.action == actIsolationPill {
			pill = h
			break
		}
	}
	if pill.r.W <= 0 {
		t.Fatal("isolation pill hit region not found")
	}
	u.HandleEvent(Event{Type: EvDown, X: pill.r.X + 5, Y: pill.r.Y + 5})
	u.HandleEvent(Event{Type: EvUp, X: pill.r.X + 5, Y: pill.r.Y + 5})
	if u.isolation != isolationOff {
		t.Fatalf("pill click should exit isolation, got %q", isolationLevelName(u.isolation))
	}
}
