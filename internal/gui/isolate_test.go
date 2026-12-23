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

func TestIsolateShowsOnlyLinkedObjects(t *testing.T) {
	g := isolateTestGraph()
	u, err := NewUI(g, Options{Width: 1300, Height: 850})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	if !u.selectNode("a", false, false) {
		t.Fatal("could not select node a")
	}
	// Even though aliases and modules are off by default, isolate counts every
	// directly linked object in the active flow lens (all flows here):
	// b (up), c (down), d (alias info), e (module provides) = 4.
	if got := u.isolateLinkedCount(); got != 4 {
		t.Fatalf("isolateLinkedCount (all flow) = %d, want 4", got)
	}
	u.toggleIsolate()
	if !u.isolate {
		t.Fatal("isolate should be on")
	}
	wantVisible := map[string]bool{"a": true, "b": true, "c": true, "d": true, "e": true}
	if len(u.lay.Pos) != len(wantVisible) {
		t.Fatalf("isolated layout has %d nodes, want %d (%v)", len(u.lay.Pos), len(wantVisible), u.lay.Pos)
	}
	for id := range wantVisible {
		if _, ok := u.lay.Pos[id]; !ok {
			t.Errorf("isolated layout missing linked node %s", id)
		}
	}
	if _, ok := u.lay.Pos["f"]; ok {
		t.Errorf("isolated layout contains unlinked node f")
	}

	// Switching the flow lens while isolated must re-layout the isolated set.
	u.setFlow(model.FlowData)
	if len(u.lay.Pos) != 4 { // a, b, c, e; info-only alias d is excluded
		t.Fatalf("isolated data-flow layout has %d nodes, want 4: %v", len(u.lay.Pos), u.lay.Pos)
	}
	if _, ok := u.lay.Pos["d"]; ok {
		t.Errorf("data-flow isolate unexpectedly contains info alias d")
	}
	if got := u.isolateLinkedCount(); got != 3 {
		t.Errorf("isolateLinkedCount (data flow) = %d, want 3", got)
	}

	u.setFlow(model.FlowInfo)
	if len(u.lay.Pos) != 2 { // d -> a only
		t.Fatalf("isolated info-flow layout has %d nodes, want 2: %v", len(u.lay.Pos), u.lay.Pos)
	}
	if _, ok := u.lay.Pos["d"]; !ok {
		t.Errorf("info-flow isolate missing alias d")
	}
	if _, ok := u.lay.Pos["a"]; !ok {
		t.Errorf("info-flow isolate missing selected node a")
	}

	// Turning isolate off restores the normal group-filtered layout: aliases
	// and modules are hidden again.
	u.setFlow(model.FlowAll)
	u.toggleIsolate()
	if u.isolate {
		t.Fatal("isolate should be off")
	}
	if _, ok := u.lay.Pos["d"]; ok {
		t.Errorf("alias d visible after isolate off even though Aliases chip is off")
	}
	if _, ok := u.lay.Pos["e"]; ok {
		t.Errorf("module e visible after isolate off even though Mods chip is off")
	}
	if _, ok := u.lay.Pos["f"]; !ok {
		t.Errorf("unlinked but same-group node f should be visible after isolate off")
	}
}

func TestLinkedSelectorShowsRelevantObjectsRegardlessOfChips(t *testing.T) {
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
	// Extra unrelated nodes to verify unrelated disabled groups stay hidden.
	g.AddEdge("d", "x", "partition", model.ClassData, "partition")
	g.Finalize()
	layout.AssignRanks(g)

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
	if len(u.lay.Pos) != 2 { // lv (selected) + x (unrelated storage)
		t.Fatalf("baseline layout = %v, want lv and x only", u.lay.Pos)
	}
	if u.relevantCount() != 0 {
		t.Fatalf("relevantCount before Linked = %d, want 0", u.relevantCount())
	}

	u.toggleLinked()
	if !u.linked {
		t.Fatal("linked should be on")
	}
	// Full closure: p (hardware ancestor), fs + mnt (downstream), a1 (info
	// ancestor), z (module ancestor) = 5 objects, plus unrelated storage x.
	want := []string{"p", "lv", "fs", "mnt", "a1", "z", "x"}
	if len(u.lay.Pos) != len(want) {
		t.Fatalf("linked layout has %d nodes, want %d: %v", len(u.lay.Pos), len(want), u.lay.Pos)
	}
	for _, id := range want {
		if _, ok := u.lay.Pos[id]; !ok {
			t.Errorf("linked layout missing %s", id)
		}
	}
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
	// Linked and Isolate combine. Isolate + Linked shows only the full
	// relevant closure (transitive), not unrelated storage x.
	u.toggleIsolate()
	if !u.isolate || !u.linked {
		t.Fatalf("turning Isolate on should keep Linked on (isolate=%v linked=%v)", u.isolate, u.linked)
	}
	closure := []string{"p", "lv", "fs", "mnt", "a1", "z"}
	if len(u.lay.Pos) != len(closure) {
		t.Fatalf("Isolate+Linked layout has %d nodes, want %d: %v", len(u.lay.Pos), len(closure), u.lay.Pos)
	}
	for _, id := range closure {
		if _, ok := u.lay.Pos[id]; !ok {
			t.Errorf("Isolate+Linked layout missing closure node %s", id)
		}
	}
	if _, ok := u.lay.Pos["x"]; ok {
		t.Errorf("Isolate+Linked should hide unrelated storage x")
	}
	if got, want := u.isolatedScopeCount(), 5; got != want {
		t.Errorf("isolatedScopeCount with Linked = %d, want %d", got, want)
	}
	if u.isolatedScopeLabel() != "relevant" {
		t.Errorf("isolatedScopeLabel with Linked = %q, want relevant", u.isolatedScopeLabel())
	}

	// Turning Linked off while Isolate stays on narrows the scope to direct
	// links only (p, fs, a1, z) plus the selected object; mnt is transitive.
	u.toggleLinked()
	if u.linked || !u.isolate {
		t.Fatalf("turning Linked off should keep Isolate on (isolate=%v linked=%v)", u.isolate, u.linked)
	}
	if len(u.lay.Pos) != 5 {
		t.Fatalf("Isolate-only layout has %d nodes, want 5: %v", len(u.lay.Pos), u.lay.Pos)
	}
	if _, ok := u.lay.Pos["mnt"]; ok {
		t.Errorf("Isolate-only should omit transitive mount mnt")
	}
	if got, want := u.isolatedScopeCount(), 4; got != want {
		t.Errorf("isolatedScopeCount without Linked = %d, want %d", got, want)
	}

	// Re-enabling Linked while Isolate is still on expands back to the closure.
	u.toggleLinked()
	if !u.linked || !u.isolate {
		t.Fatalf("re-enabling Linked should keep Isolate on (isolate=%v linked=%v)", u.isolate, u.linked)
	}
	if len(u.lay.Pos) != 6 {
		t.Errorf("Isolate+Linked layout after re-enable has %d nodes, want 6: %v", len(u.lay.Pos), u.lay.Pos)
	}

	// Turning Isolate off while Linked remains gives the additive Linked map:
	// enabled storage objects (lv, x) plus the full closure.
	u.toggleIsolate()
	if u.isolate || !u.linked {
		t.Fatalf("turning Isolate off should keep Linked on (isolate=%v linked=%v)", u.isolate, u.linked)
	}
	if len(u.lay.Pos) != 7 {
		t.Errorf("Linked-only layout has %d nodes, want 7: %v", len(u.lay.Pos), u.lay.Pos)
	}
	if _, ok := u.lay.Pos["x"]; !ok {
		t.Errorf("Linked-only layout should include unrelated enabled storage x")
	}

	// Turning Linked off restores plain selector filtering and keeps the
	// selected object visible.
	u.toggleLinked()
	if u.linked {
		t.Fatal("linked should be off")
	}
	if len(u.lay.Pos) != 2 {
		t.Errorf("after Linked off, layout has %d nodes, want 2 (lv and x): %v", len(u.lay.Pos), u.lay.Pos)
	}
	if _, ok := u.lay.Pos["lv"]; !ok {
		t.Errorf("selected lv should stay visible after Linked is switched off")
	}
}
