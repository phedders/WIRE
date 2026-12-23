package gui

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func TestSpacingChangesLayoutAndKeepsSelectionAnchored(t *testing.T) {
	g := isolateTestGraph()
	layout.AssignRanks(g)
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	if math.Abs(u.spacing-1.6) > 1e-9 {
		t.Fatalf("default spacing = %v, want 1.6", u.spacing)
	}
	if !u.selectNode("a", false, true) {
		t.Fatal("select a")
	}
	oldW := u.lay.W
	oldR, ok := u.nodeRect(u.g.Node("a"))
	if !ok {
		t.Fatal("no node rect before spacing change")
	}
	oldCX, oldCY := oldR.X+oldR.W/2, oldR.Y+oldR.H/2

	u.setSpacing(2.2)
	if math.Abs(u.spacing-2.2) > 1e-9 {
		t.Fatalf("spacing = %v, want 2.2", u.spacing)
	}
	if u.lay.W <= oldW {
		t.Errorf("layout width did not grow with spacing: %.1f -> %.1f", oldW, u.lay.W)
	}
	newR, ok := u.nodeRect(u.g.Node("a"))
	if !ok {
		t.Fatal("no node rect after spacing change")
	}
	newCX, newCY := newR.X+newR.W/2, newR.Y+newR.H/2
	if math.Abs(newCX-oldCX) > 0.5 || math.Abs(newCY-oldCY) > 0.5 {
		t.Errorf("selected node moved on screen while dragging spacing: (%.1f,%.1f) -> (%.1f,%.1f)", oldCX, oldCY, newCX, newCY)
	}

	// Clamping.
	u.setSpacing(99)
	if math.Abs(u.spacing-spacingMax) > 1e-9 {
		t.Errorf("spacing not clamped to max: %v", u.spacing)
	}
	u.setSpacing(0.001)
	if math.Abs(u.spacing-spacingMin) > 1e-9 {
		t.Errorf("spacing not clamped to min: %v", u.spacing)
	}

	// Mapping a pointer x on the footer track to a spacing value.
	fg := u.footerGeometry(float64(u.width))
	u.setSpacingFromX(fg.trackX)
	if math.Abs(u.spacing-spacingMin) > 0.051 {
		t.Errorf("left end of track gave spacing %v, want ~%.2f", u.spacing, spacingMin)
	}
	u.setSpacingFromX(fg.trackX + fg.trackW)
	if math.Abs(u.spacing-spacingMax) > 0.051 {
		t.Errorf("right end of track gave spacing %v, want ~%.2f", u.spacing, spacingMax)
	}
	mid := fg.trackX + fg.trackW/2
	u.setSpacingFromX(mid)
	wantMid := spacingMin + (spacingMax-spacingMin)/2
	if math.Abs(u.spacing-wantMid) > 0.051 {
		t.Errorf("middle of track gave spacing %v, want ~%.2f", u.spacing, wantMid)
	}
	// Hit region for the slider exists after rendering.
	_ = u.Render()
	h, ok := u.hitAt(mid, fg.y+footerH/2)
	if !ok || h.action != actSpacing {
		t.Errorf("slider hit region not found at track midpoint (got %+v, ok=%v)", h, ok)
	}

	// Spacing also applies in isolate and linked modes without panicking and
	// causes a layout key change.
	u.setSpacing(1.0)
	u.toggleIsolate()
	u.setSpacing(1.4)
	if math.Abs(u.spacing-1.4) > 1e-9 || u.isolation == isolationOff {
		t.Errorf("isolate spacing change failed: spacing=%v isolation=%q", u.spacing, isolationLevelName(u.isolation))
	}
	u.toggleLinked()
	u.setSpacing(0.7)
	if !u.linked || math.Abs(u.spacing-0.7) > 1e-9 {
		t.Errorf("linked spacing change failed: spacing=%v linked=%v", u.spacing, u.linked)
	}
}

func TestSpacingTooltipAndStatusReportAdaptiveDensity(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "src", Kind: "disk", Group: model.GroupStorage, Label: "src"})
	for i := 0; i < 20; i++ {
		id := fmt.Sprintf("leaf%02d", i)
		g.AddNode(&model.Node{ID: id, Kind: "disk", Group: model.GroupStorage, Label: id})
		g.AddEdge("src", id, "link", model.ClassData, "")
	}
	g.AddNode(&model.Node{ID: "dst", Kind: "disk", Group: model.GroupStorage, Label: "dst"})
	for i := 0; i < 20; i++ {
		g.AddEdge(fmt.Sprintf("leaf%02d", i), "dst", "link", model.ClassData, "")
	}
	layout.AssignRanks(g)
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	if u.lay == nil || u.lay.AdaptiveScale <= 1.001 || u.lay.AdaptiveTiers != 1 {
		t.Fatalf("dense tier should trigger adaptive layout: %+v", u.lay)
	}
	tip := u.defaultTooltip(hitRegion{action: actSpacing})
	if !strings.Contains(tip.title, "Spacing:") || !strings.Contains(tip.body, "automatically") {
		t.Errorf("spacing tooltip should explain adaptive spacing: %+v", tip)
	}
	if !strings.Contains(tip.body, "Dense tiers") || !strings.Contains(tip.body, "auto-expanded") {
		t.Errorf("spacing tooltip should report current adaptive state: %+v", tip)
	}
	u.setSpacing(1.8)
	if !strings.Contains(u.status, "Dense tiers auto-expanded") {
		t.Errorf("spacing status should mention adaptive expansion: %q", u.status)
	}
}
