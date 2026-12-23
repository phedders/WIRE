package layout

import (
	"testing"

	"wire/internal/model"
)

func TestComputeFiltered(t *testing.T) {
	g := model.New()
	for _, id := range []string{"a", "b", "c", "d"} {
		g.AddNode(&model.Node{ID: id, Kind: "disk", Label: id})
	}
	g.AddEdge("a", "b", "link", model.ClassData, "")
	g.AddEdge("b", "c", "link", model.ClassData, "")
	AssignRanks(g)

	all := Compute(g, nil, true)
	if len(all.Pos) != 4 {
		t.Fatalf("unfiltered layout has %d nodes, want 4", len(all.Pos))
	}

	only := ComputeFiltered(g, nil, true, map[string]bool{"a": true, "b": true})
	if len(only.Pos) != 2 {
		t.Fatalf("filtered layout has %d nodes, want 2", len(only.Pos))
	}
	if _, ok := only.Pos["c"]; ok {
		t.Fatalf("filtered layout unexpectedly contains c")
	}
}

func TestComputeFilteredSpacing(t *testing.T) {
	g := model.New()
	for _, id := range []string{"a", "b", "c"} {
		g.AddNode(&model.Node{ID: id, Kind: "disk", Label: id})
	}
	g.AddEdge("a", "b", "link", model.ClassData, "")
	g.AddEdge("b", "c", "link", model.ClassData, "")
	AssignRanks(g)

	normal := ComputeFilteredSpacing(g, nil, true, nil, 1.0)
	wide := ComputeFilteredSpacing(g, nil, true, nil, 2.0)
	tight := ComputeFilteredSpacing(g, nil, true, nil, 0.5)
	if !(wide.W > normal.W && normal.W > tight.W) {
		t.Fatalf("widths should grow with spacing: tight=%.1f normal=%.1f wide=%.1f", tight.W, normal.W, wide.W)
	}
	// Node positions differ only in the gaps, never in node size.
	xgapNormal := normal.Pos["b"].X - normal.Pos["a"].X
	xgapWide := wide.Pos["b"].X - wide.Pos["a"].X
	if got, want := xgapWide-xgapNormal, (GapX * 1.0); got < want-1 || got > want+1 {
		t.Errorf("horizontal gap delta = %.1f, want ~%.1f", got, want)
	}
	if normal.Pos["a"].X != tight.Pos["a"].X {
		t.Errorf("first column should not move with spacing")
	}
	// Non-positive spacing falls back to default.
	fallback := ComputeFilteredSpacing(g, nil, true, nil, 0)
	if fallback.W != normal.W {
		t.Errorf("zero spacing should fall back to default: got W=%.1f want %.1f", fallback.W, normal.W)
	}
}
