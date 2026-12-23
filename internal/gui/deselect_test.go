package gui

import (
	"strings"
	"testing"

	"wire/internal/layout"
)

func hitForNode(t *testing.T, u *UI, id string) hitRegion {
	t.Helper()
	_ = u.Render()
	for _, h := range u.hits {
		if h.action == actSelect && h.arg == id {
			return h
		}
	}
	t.Fatalf("no actSelect hit region for node %s", id)
	return hitRegion{}
}

func clickRect(u *UI, r rect) {
	u.HandleEvent(Event{Type: EvDown, X: r.X + r.W/2, Y: r.Y + r.H/2})
	u.HandleEvent(Event{Type: EvUp, X: r.X + r.W/2, Y: r.Y + r.H/2})
}

func TestClickSelectedObjectDeselectsAndSelectsAgain(t *testing.T) {
	g := isolateTestGraph()
	layout.AssignRanks(g)
	u, err := NewUI(g, Options{Width: 1300, Height: 850})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	u.selectNode("a", false, true)
	clickRect(u, hitForNode(t, u, "a").r)
	if u.selected != "" {
		t.Fatalf("clicking selected object should deselect, selected=%q", u.selected)
	}
	if !u.noSelection {
		t.Errorf("noSelection should be true after explicit deselect")
	}
	if !strings.Contains(u.status, "Deselected") {
		t.Errorf("status = %q, want Deselected notice", u.status)
	}
	if u.lay == nil || len(u.lay.Pos) == 0 {
		t.Errorf("deselect should keep/restore a visible map")
	}
	// Inspector renders the no-selection state without panicking.
	_ = u.Render()

	// Clicking the object again selects it again.
	clickRect(u, hitForNode(t, u, "a").r)
	if u.selected != "a" || u.noSelection {
		t.Fatalf("second click should select again: selected=%q noSelection=%v", u.selected, u.noSelection)
	}
	// Clicking a different object moves selection as usual.
	clickRect(u, hitForNode(t, u, "b").r)
	if u.selected != "b" {
		t.Fatalf("clicking b should select b, got %q", u.selected)
	}
	// Breadcrumb/neighbour jump to the already selected object also toggles off.
	u.runAction(hitRegion{action: actJump, arg: "b"})
	if u.selected != "" {
		t.Errorf("actJump to selected object should deselect, got %q", u.selected)
	}
}

func TestDeselectDuringIsolationTurnsIsolationOff(t *testing.T) {
	g := isolateTestGraph()
	layout.AssignRanks(g)
	u, err := NewUI(g, Options{Width: 1300, Height: 850})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	u.selectNode("a", false, true)
	u.setIsolation(isolationDirect)
	if u.isolation != isolationDirect {
		t.Fatalf("isolation not active")
	}
	clickRect(u, hitForNode(t, u, "a").r)
	if u.selected != "" {
		t.Errorf("selected = %q, want empty", u.selected)
	}
	if u.isolation != isolationOff {
		t.Errorf("deselecting in isolation should turn isolation off, got %q", isolationLevelName(u.isolation))
	}
	if !strings.Contains(u.status, "isolation turned off") {
		t.Errorf("status = %q", u.status)
	}
	// Normal group view is restored (f is visible, module/alias chips remain off).
	if _, ok := u.lay.Pos["f"]; !ok {
		t.Errorf("normal group-filtered layout should return after deselect in isolation")
	}
}

func TestDeselectKeepsLinkedAndSubsystemZoom(t *testing.T) {
	// Linked stays on; closure is removed while enabled groups remain visible.
	g := isolateTestGraph()
	layout.AssignRanks(g)
	u, err := NewUI(g, Options{Width: 1300, Height: 850})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	u.selectNode("a", false, true)
	u.toggleLinked()
	clickRect(u, hitForNode(t, u, "a").r)
	if u.selected != "" {
		t.Fatalf("selected = %q, want empty", u.selected)
	}
	if !u.linked {
		t.Errorf("Linked should remain on after deselect")
	}
	if !u.noSelection {
		t.Errorf("noSelection should be true")
	}
	// Enabled storage nodes remain visible after relayout with no selection.
	if _, ok := u.lay.Pos["f"]; !ok {
		t.Errorf("enabled storage node f should remain visible with Linked on and no selection")
	}

	// Subsystem zoom persists while the canvas has no selected object.
	sg := subsystemTestGraph()
	layout.AssignRanks(sg)
	su, err := NewUI(sg, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI subsystem: %v", err)
	}
	if !su.zoomToSubsystemPath("/sys/class/sound") {
		t.Fatal("zoom to sound failed")
	}
	clickRect(su, hitForNode(t, su, su.selected).r)
	if su.selected != "" {
		t.Fatalf("selected = %q, want empty", su.selected)
	}
	if su.subsystem != "sys/class/sound" {
		t.Errorf("subsystem zoom should remain active after deselect, got %q", su.subsystem)
	}
	if len(su.lay.Pos) != 2 {
		t.Errorf("subsystem nodes should remain visible with no selection, got %v", su.lay.Pos)
	}
	// Clicking a subsystem card selects it again.
	clickRect(su, hitForNode(t, su, "card0").r)
	if su.selected != "card0" || su.noSelection {
		t.Errorf("clicking card0 after deselect should select it, got selected=%q noSelection=%v", su.selected, su.noSelection)
	}
}
