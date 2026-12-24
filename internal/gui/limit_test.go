package gui

import (
	"fmt"
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
	"wire/internal/viewlimit"
)

func manyStorageGraph(n int) *model.Graph {
	g := model.New()
	g.Hostname = "limit-test"
	for i := 0; i < n; i++ {
		g.AddNode(&model.Node{
			ID: fmt.Sprintf("disk:%03d", i), Kind: "disk", Group: model.GroupStorage,
			Label: fmt.Sprintf("disk%03d", i),
		})
	}
	g.Finalize()
	layout.AssignRanks(g)
	return g
}

func TestGUINodeLimitExpander(t *testing.T) {
	g := manyStorageGraph(300)
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatal(err)
	}
	if u.limitTotal != 300 || u.limitShown != viewlimit.DefaultLimit || u.limitHidden != 300-viewlimit.DefaultLimit {
		t.Fatalf("initial limit stats: total=%d shown=%d hidden=%d", u.limitTotal, u.limitShown, u.limitHidden)
	}
	if len(u.lay.Pos) != viewlimit.DefaultLimit {
		t.Fatalf("layout positions = %d, want %d", len(u.lay.Pos), viewlimit.DefaultLimit)
	}
	if u.selected == "" {
		t.Fatal("expected an initial selection")
	}
	if _, ok := u.lay.Pos[u.selected]; !ok {
		t.Fatalf("selected %q is not in limited layout", u.selected)
	}
	// Banner has clickable expander controls.
	more := contextHit(t, u, actLimitMore, "")
	clickRect(u, more.r)
	if u.limitShown != viewlimit.DefaultLimit+viewlimit.Step || u.limitHidden != 60 {
		t.Fatalf("after +120: shown=%d hidden=%d", u.limitShown, u.limitHidden)
	}
	all := contextHit(t, u, actLimitAll, "")
	clickRect(u, all.r)
	if u.limitHidden != 0 || len(u.lay.Pos) != 300 || u.nodeLimit != -1 {
		t.Fatalf("after All: hidden=%d pos=%d nodeLimit=%d", u.limitHidden, len(u.lay.Pos), u.nodeLimit)
	}
	auto := contextHit(t, u, actLimitAuto, "")
	clickRect(u, auto.r)
	if u.limitHidden != 180 || u.nodeLimit != 0 || u.limitEffective != viewlimit.DefaultLimit {
		t.Fatalf("after Auto: hidden=%d nodeLimit=%d effective=%d", u.limitHidden, u.nodeLimit, u.limitEffective)
	}
	// Keyboard expander/preset share the same settings.
	u.HandleEvent(Event{Type: EvKey, Key: "n"})
	if u.limitShown != 240 {
		t.Fatalf("n should expand to 240, got %d", u.limitShown)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "N"})
	if u.nodeLimit != -1 || u.limitHidden != 0 {
		t.Fatalf("N should show all, got limit=%d hidden=%d", u.nodeLimit, u.limitHidden)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "N"})
	if u.nodeLimit != 0 || u.limitHidden != 180 {
		t.Fatalf("N should restore auto, got limit=%d hidden=%d", u.nodeLimit, u.limitHidden)
	}
	// Jumping to an object outside the current slice pulls it into the layout.
	target := "disk:250"
	if !u.selectNode(target, false, true) {
		t.Fatal("select hidden target failed")
	}
	if _, ok := u.lay.Pos[target]; !ok {
		t.Fatalf("jumped target %q missing from limited layout", target)
	}
	if u.selected != target {
		t.Fatalf("selected = %q, want %q", u.selected, target)
	}
}
