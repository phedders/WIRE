package gui

import (
	"testing"

	"wire/internal/layout"
)

func contextHit(t *testing.T, u *UI, action action, arg string) hitRegion {
	t.Helper()
	_ = u.Render()
	for _, h := range u.hits {
		if h.action == action && (arg == "" || h.arg == arg) {
			return h
		}
	}
	t.Fatalf("no hit region for action %d arg %q", action, arg)
	return hitRegion{}
}

func TestRightClickContextMenuActionsAndTooltips(t *testing.T) {
	g := isolateTestGraph()
	layout.AssignRanks(g)
	u, err := NewUI(g, Options{Width: 1300, Height: 850})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	nodeHit := contextHit(t, u, actSelect, "a")
	u.HandleEvent(Event{Type: EvDown, X: nodeHit.r.X + 5, Y: nodeHit.r.Y + 5})
	u.HandleEvent(Event{Type: EvUp, X: nodeHit.r.X + 5, Y: nodeHit.r.Y + 5})
	if u.selected != "a" {
		t.Fatalf("setup click selected %q, want a", u.selected)
	}
	// Right-click opens the object actions menu.
	u.HandleEvent(Event{Type: EvDown, X: nodeHit.r.X + 5, Y: nodeHit.r.Y + 5, Right: true})
	if u.contextNode != "a" {
		t.Fatalf("right click contextNode = %q, want a", u.contextNode)
	}
	_ = u.Render()
	if u.contextBox.W <= 0 || u.contextBox.H <= 0 {
		t.Fatalf("context menu rect not recorded: %+v", u.contextBox)
	}
	// Every menu hit region has a tooltip (backdrop, card and rows).
	var sawClose, sawAction bool
	for _, h := range u.hits {
		if h.action == actContextClose {
			sawClose = true
		}
		if h.action == actContextAction {
			sawAction = true
		}
		tip := u.defaultTooltip(h)
		if tip.title == "" && tip.body == "" {
			t.Errorf("hit action %d arg %q has no tooltip", h.action, h.arg)
		}
	}
	if !sawClose || !sawAction {
		t.Errorf("menu hit regions missing: close=%v action=%v", sawClose, sawAction)
	}
	// First item says Deselect for the selected object.
	items := u.contextItems()
	if len(items) == 0 || items[0].label != "Deselect" {
		t.Errorf("context items for selected node = %+v", items)
	}
	// Clicking Isolate Direct selects the menu action.
	isoHit := contextHit(t, u, actContextAction, "iso:direct")
	clickRect(u, isoHit.r)
	if u.contextNode != "" {
		t.Errorf("menu should close after action")
	}
	if u.isolation != isolationDirect || u.selected != "a" {
		t.Errorf("Isolate Direct action: isolation=%q selected=%q", isolationLevelName(u.isolation), u.selected)
	}
	_ = u.Render()
	// Right-click -> Stop isolation appears; click it.
	u.HandleEvent(Event{Type: EvDown, X: 10, Y: 200, Right: true}) // empty canvas should not open
	if u.contextNode != "" {
		t.Errorf("right click on empty canvas should not open menu")
	}
	nodeHit = contextHit(t, u, actSelect, "a")
	u.HandleEvent(Event{Type: EvDown, X: nodeHit.r.X + 5, Y: nodeHit.r.Y + 5, Right: true})
	_ = u.Render()
	stopHit := contextHit(t, u, actContextAction, "iso:off")
	clickRect(u, stopHit.r)
	if u.isolation != isolationOff {
		t.Errorf("Stop isolation action left isolation=%q", isolationLevelName(u.isolation))
	}
	// Backdrop click closes without running an action.
	nodeHit = contextHit(t, u, actSelect, "a")
	u.HandleEvent(Event{Type: EvDown, X: nodeHit.r.X + 5, Y: nodeHit.r.Y + 5, Right: true})
	_ = u.Render()
	backdrop := contextHit(t, u, actContextClose, "")
	clickRect(u, backdrop.r)
	if u.contextNode != "" {
		t.Errorf("backdrop click should close context menu")
	}
	// Esc also closes.
	u.HandleEvent(Event{Type: EvDown, X: nodeHit.r.X + 5, Y: nodeHit.r.Y + 5, Right: true})
	u.handleKey(Event{Type: EvKey, Key: "escape"})
	if u.contextNode != "" {
		t.Errorf("Esc should close context menu")
	}
	// The Select/Deselect menu action toggles selection.
	_ = u.Render()
	u.HandleEvent(Event{Type: EvDown, X: nodeHit.r.X + 5, Y: nodeHit.r.Y + 5, Right: true})
	_ = u.Render()
	selHit := contextHit(t, u, actContextAction, "select")
	clickRect(u, selHit.r)
	if u.selected != "" || !u.noSelection {
		t.Errorf("Deselect menu action: selected=%q noSelection=%v", u.selected, u.noSelection)
	}
	// Re-select via menu: right-click the (now unselected) object and choose
	// Select.
	nodeHit = contextHit(t, u, actSelect, "a")
	u.HandleEvent(Event{Type: EvDown, X: nodeHit.r.X + 5, Y: nodeHit.r.Y + 5, Right: true})
	_ = u.Render()
	selHit = contextHit(t, u, actContextAction, "select")
	clickRect(u, selHit.r)
	if u.selected != "a" {
		t.Errorf("Select menu action selected %q, want a", u.selected)
	}
}
