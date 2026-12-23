package gui

import (
	"testing"

	"wire/internal/layout"
)

func TestRenderEdgeCacheReusesAcrossHoverAndSelectionAndInvalidatesOnViewChange(t *testing.T) {
	g := isolateTestGraph()
	layout.AssignRanks(g)
	u, err := NewUI(g, Options{Width: 1300, Height: 850})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	_ = u.Render()
	base := u.edgeCache
	if base == nil {
		t.Fatal("edge cache not created")
	}
	// Hover-only changes must reuse the cached static edge layer.
	u.hovered = "a"
	_ = u.Render()
	if u.edgeCache != base {
		t.Errorf("hover invalidated the edge cache")
	}
	// Selection in the normal view keeps the same layout/view, so reuse cache.
	u.selectNode("b", false, false)
	_ = u.Render()
	if u.edgeCache != base {
		t.Errorf("selection-only redraw invalidated the edge cache")
	}
	// Panning changes the view transform and must rebuild the cached layer.
	u.pan(20, 10)
	_ = u.Render()
	if u.edgeCache == base {
		t.Errorf("pan should invalidate the edge cache")
	}
	// Changing the layout invalidates it too.
	prev := u.edgeCache
	u.setSpacing(2.0)
	_ = u.Render()
	if u.edgeCache == prev {
		t.Errorf("layout rebuild should invalidate the edge cache")
	}
}
