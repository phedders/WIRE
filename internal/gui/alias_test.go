package gui

import (
	"strings"
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func guiAliasTestGraph() *model.Graph {
	g := model.New()
	add := func(id, kind, group, label, target string) {
		n := &model.Node{ID: id, Kind: kind, Group: group, Label: label}
		if target != "" {
			n.Attrs = map[string]string{"target": target}
		}
		g.AddNode(n)
	}
	add("disk", "disk", model.GroupStorage, "nvme0n1", "")
	add("pci", "pci", model.GroupHardware, "0000:01:00.0", "")
	add("al-block", "alias", model.GroupNaming, "block/259:0", "disk")
	add("al-char", "alias", model.GroupNaming, "char/244:0", "pci")
	g.AddEdge("al-block", "disk", "alias of", model.ClassInfo, "alias")
	g.AddEdge("al-char", "pci", "alias of", model.ClassInfo, "alias")
	g.Finalize()
	layout.AssignRanks(g)
	return g
}

func TestGUIAliasesFollowVisibleTargetsAndClickSelectsCorrectly(t *testing.T) {
	g := guiAliasTestGraph()
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	// Enable the Aliases chip; Hardware is on by default too.
	u.groups[model.GroupNaming] = true
	u.lay = nil
	u.layKey = ""
	u.rebuildLayout(false)
	u.selectNode("disk", false, false)

	// Disable Hardware: the char alias targets a hidden PCI node and must be
	// pruned; the block alias targets the visible disk and stays.
	u.groups[model.GroupHardware] = false
	u.lay = nil
	u.layKey = ""
	u.rebuildLayout(false)
	_ = u.Render()
	if _, ok := u.lay.Pos["al-block"]; !ok {
		t.Fatalf("storage alias should be visible with its target: %v", u.lay.Pos["al-block"])
	}
	if _, ok := u.lay.Pos["al-char"]; ok {
		t.Errorf("hardware alias should be hidden while Hardware is off")
	}
	for _, h := range u.hits {
		if h.action == actSelect && h.arg == "al-char" {
			t.Errorf("hidden hardware alias still has a hit region")
		}
	}

	// Re-enable Hardware: both aliases appear, and clicking the char alias
	// selects that alias (never the block alias).
	u.groups[model.GroupHardware] = true
	u.lay = nil
	u.layKey = ""
	u.rebuildLayout(false)
	_ = u.Render()
	for _, id := range []string{"al-block", "al-char"} {
		if _, ok := u.lay.Pos[id]; !ok {
			t.Fatalf("alias %s should be visible when both target groups are on", id)
		}
	}
	var charHit *hitRegion
	for i := range u.hits {
		if u.hits[i].action == actSelect && u.hits[i].arg == "al-char" {
			charHit = &u.hits[i]
		}
	}
	if charHit == nil {
		t.Fatal("no hit region for visible char alias")
	}
	cx, cy := charHit.r.X+charHit.r.W/2, charHit.r.Y+charHit.r.H/2
	u.HandleEvent(Event{Type: EvMotion, X: cx, Y: cy})
	tip := u.activeTooltip()
	if tip.title != "char/244:0" {
		t.Errorf("hover tooltip title = %q, want char/244:0", tip.title)
	}
	if !strings.Contains(tip.body, "Alias of 0000:01:00.0") {
		t.Errorf("alias tooltip should name its target, got %+v", tip)
	}
	u.HandleEvent(Event{Type: EvDown, X: cx, Y: cy})
	u.HandleEvent(Event{Type: EvUp, X: cx, Y: cy})
	if u.selected != "al-char" {
		t.Fatalf("clicking char alias selected %q, want al-char", u.selected)
	}
	_ = u.Render()
	// Clicking the block alias selects it in turn.
	var blockHit *hitRegion
	for i := range u.hits {
		if u.hits[i].action == actSelect && u.hits[i].arg == "al-block" {
			blockHit = &u.hits[i]
		}
	}
	if blockHit == nil {
		t.Fatal("no hit region for visible block alias")
	}
	clickRect(u, blockHit.r)
	if u.selected != "al-block" {
		t.Fatalf("clicking block alias selected %q, want al-block", u.selected)
	}
}
