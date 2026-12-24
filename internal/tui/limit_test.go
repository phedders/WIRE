package tui

import (
	"fmt"
	"testing"

	"wire/internal/model"
	"wire/internal/viewlimit"
)

func manyTUINodes(n int) *model.Graph {
	g := model.New()
	for i := 0; i < n; i++ {
		g.AddNode(&model.Node{
			ID: fmt.Sprintf("disk:%03d", i), Kind: "disk", Group: model.GroupStorage,
			Label: fmt.Sprintf("disk%03d", i),
		})
	}
	g.Finalize()
	return g
}

func TestTUINodeLimitExpander(t *testing.T) {
	g := manyTUINodes(300)
	m := newTestTUIModel(g)
	if m.limitTotal != 300 || m.limitShown != viewlimit.DefaultLimit || m.limitHidden != 180 {
		t.Fatalf("initial limit stats: total=%d shown=%d hidden=%d", m.limitTotal, m.limitShown, m.limitHidden)
	}
	if len(m.visible) != viewlimit.DefaultLimit {
		t.Fatalf("visible = %d, want %d", len(m.visible), viewlimit.DefaultLimit)
	}
	m.Update(keyRune('n'))
	if m.limitShown != 240 || m.limitHidden != 60 || len(m.visible) != 240 {
		t.Fatalf("n expand: shown=%d hidden=%d visible=%d", m.limitShown, m.limitHidden, len(m.visible))
	}
	m.Update(keyRune('N'))
	if m.nodeLimit != -1 || m.limitHidden != 0 || len(m.visible) != 300 {
		t.Fatalf("N show all: nodeLimit=%d hidden=%d visible=%d", m.nodeLimit, m.limitHidden, len(m.visible))
	}
	m.Update(keyRune('N'))
	if m.nodeLimit != 0 || m.limitHidden != 180 || len(m.visible) != 120 {
		t.Fatalf("N auto: nodeLimit=%d hidden=%d visible=%d", m.nodeLimit, m.limitHidden, len(m.visible))
	}
	// Jumping to a hidden object must pull it into the visible list without
	// disabling the limit.
	target := "disk:250"
	m.jumpTo(target)
	if m.selected != target {
		t.Fatalf("selected = %q, want %q", m.selected, target)
	}
	if m.indexOfSelected() < 0 {
		t.Fatalf("jumped target missing from visible list")
	}
	if m.limitShown != viewlimit.DefaultLimit {
		t.Fatalf("limit shown = %d after jump, want %d", m.limitShown, viewlimit.DefaultLimit)
	}
	// The rendered list title advertises the limit/expander.
	m.selected = target
	view := m.View()
	if !containsText(view, "limit 120/300") {
		t.Fatalf("view title missing limit hint:\n%s", view)
	}
}

func containsText(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
