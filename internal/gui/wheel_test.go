package gui

import (
	"math"
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func TestWaylandWheelStepDirections(t *testing.T) {
	// Wayland vertical axis: positive value = wheel down.
	if d, horiz := waylandWheelStep(0, 10); horiz || math.Abs(d-(-1)) > 1e-9 {
		t.Errorf("vertical axis +10 (wheel down) => delta %v horizontal %v, want -1, false", d, horiz)
	}
	if d, horiz := waylandWheelStep(0, -10); horiz || math.Abs(d-1) > 1e-9 {
		t.Errorf("vertical axis -10 (wheel up) => delta %v horizontal %v, want +1, false", d, horiz)
	}
	// Horizontal axis: positive value = scroll right, passed as positive delta
	// with horizontal=true.
	if d, horiz := waylandWheelStep(1, 10); !horiz || math.Abs(d-1) > 1e-9 {
		t.Errorf("horizontal axis +10 (scroll right) => delta %v horizontal %v, want +1, true", d, horiz)
	}
}

func TestWheelScrollsPanesAndZoomsNaturally(t *testing.T) {
	g := isolateTestGraph()
	layout.AssignRanks(g)
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	u.selectNode("a", false, true)

	// Inspector pane: wheel up scrolls toward the top (decreases offset),
	// wheel down scrolls toward the bottom (increases offset).
	pr := u.panelRect()
	px, py := pr.X+40, pr.Y+180
	u.inspMax = 600
	u.inspScroll = 300
	u.handleWheel(px, py, 1, false, false) // wheel up
	if math.Abs(u.inspScroll-246) > 1e-9 {
		t.Errorf("inspector wheel up: inspScroll = %v, want 246", u.inspScroll)
	}
	u.handleWheel(px, py, -1, false, false) // wheel down
	if math.Abs(u.inspScroll-300) > 1e-9 {
		t.Errorf("inspector wheel down: inspScroll = %v, want 300", u.inspScroll)
	}

	// Canvas: plain wheel scrolls/pans vertically; Ctrl+wheel zooms.
	c := u.canvasRect()
	cx, cy := c.X+c.W/2, c.Y+c.H/2
	s0 := u.view.scale
	ty0, tx0 := u.view.ty, u.view.tx
	u.handleWheel(cx, cy, 1, false, false) // wheel up
	if math.Abs(u.view.scale-s0) > 1e-9 {
		t.Errorf("canvas plain wheel should not zoom: %v -> %v", s0, u.view.scale)
	}
	if u.view.ty <= ty0 || math.Abs(u.view.tx-tx0) > 1e-9 {
		t.Errorf("canvas wheel up should scroll vertically: tx %v->%v ty %v->%v", tx0, u.view.tx, ty0, u.view.ty)
	}
	u.handleWheel(cx, cy, -1, false, false) // wheel down restores
	if math.Abs(u.view.ty-ty0) > 1e-9 || math.Abs(u.view.scale-s0) > 1e-9 {
		t.Errorf("canvas wheel down restore: tx=%v ty=%v scale=%v", u.view.tx, u.view.ty, u.view.scale)
	}
	u.handleWheel(cx, cy, 1, false, true) // Ctrl+wheel up zooms in
	s1 := u.view.scale
	if !(s1 > s0) {
		t.Errorf("Ctrl+wheel up should zoom in: %v -> %v", s0, s1)
	}
	u.handleWheel(cx, cy, -1, false, true)
	if math.Abs(u.view.scale-s0) > 1e-6 {
		t.Errorf("Ctrl+wheel down should zoom back out: %v, want %v", u.view.scale, s0)
	}
	// Shift+wheel still pans horizontally.
	tx0 = u.view.tx
	u.handleWheel(cx, cy, 1, true, false)
	if math.Abs(u.view.tx-tx0) < 1e-9 || math.Abs(u.view.ty-ty0) > 1e-9 {
		t.Errorf("Shift+wheel should pan horizontally: tx %v->%v ty %v->%v", tx0, u.view.tx, ty0, u.view.ty)
	}

	// Chooser overlay: wheel up moves the highlight up, wheel down moves it down.
	u.chooser = &chooserState{
		title: "test",
		items: []model.Neighbor{{Node: u.g.Node("b")}, {Node: u.g.Node("c")}},
		index: 1,
	}
	u.handleWheel(cx, cy, 1, false, false)
	if u.chooser.index != 0 {
		t.Errorf("chooser wheel up: index = %d, want 0", u.chooser.index)
	}
	u.handleWheel(cx, cy, -1, false, false)
	if u.chooser.index != 1 {
		t.Errorf("chooser wheel down: index = %d, want 1", u.chooser.index)
	}
}
