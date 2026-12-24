package gui

import (
	"strings"
	"testing"

	"wire/internal/filter"
	"wire/internal/layout"
	"wire/internal/model"
)

func guiFilterGraph() *model.Graph {
	g := model.New()
	g.Hostname = "filter-test"
	g.AddNode(&model.Node{ID: "sock:1", Kind: "netsocket", Group: model.GroupSockets, Label: "tcp :80",
		Status: "listen", Attrs: map[string]string{"protocol": "tcp", "state": "LISTEN"}})
	g.AddNode(&model.Node{ID: "sock:2", Kind: "netsocket", Group: model.GroupSockets, Label: "tcp :80 -> x",
		Status: "established", Attrs: map[string]string{"protocol": "tcp", "state": "ESTABLISHED"}})
	g.AddNode(&model.Node{ID: "blk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda"})
	g.Finalize()
	layout.AssignRanks(g)
	return g
}

func findAttrFilterHit(t *testing.T, u *UI, field, value string) hitRegion {
	t.Helper()
	_ = u.Render()
	for i := len(u.hits) - 1; i >= 0; i-- {
		h := u.hits[i]
		if h.filterField == field && h.filterValue == value {
			return h
		}
	}
	t.Fatalf("no filterable attr hit %s=%s", field, value)
	return hitRegion{}
}

func TestGUIFilterRightClickEditorClear(t *testing.T) {
	g := guiFilterGraph()
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	if !u.selectNode("sock:1", false, false) {
		t.Fatal("select socket failed")
	}
	hit := findAttrFilterHit(t, u, filter.AttrField("state"), "LISTEN")
	u.HandleEvent(Event{Type: EvDown, X: hit.r.X + 5, Y: hit.r.Y + 5, Right: true})
	if !u.filterMenuOpen {
		t.Fatal("right-click attr did not open filter menu")
	}
	_ = u.Render()
	white := contextHit(t, u, actFilterMenuSelect, "whitelist")
	clickRect(u, white.r)
	if len(u.filters) != 1 || !u.filters[0].Whitelist || u.filters[0].Field != "attr:state" {
		t.Fatalf("whitelist filter = %+v", u.filters)
	}
	if u.filterMenuOpen {
		t.Errorf("selecting filter action should close filter menu")
	}
	if _, ok := u.lay.Pos["sock:1"]; !ok {
		t.Errorf("whitelist state=LISTEN should keep sock:1 visible")
	}
	if _, ok := u.lay.Pos["sock:2"]; ok {
		t.Errorf("whitelist state=LISTEN should hide sock:2")
	}
	if _, ok := u.lay.Pos["blk:sda"]; ok {
		t.Errorf("whitelist state=LISTEN should hide disk without state")
	}

	// Filter editor F: toggle to blacklist, clear all.
	u.HandleEvent(Event{Type: EvKey, Key: "F"})
	if !u.filterEditorOpen {
		t.Fatal("F did not open filter editor")
	}
	_ = u.Render()
	if len(u.hits) == 0 {
		t.Fatalf("filter editor produced no hits")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "w"})
	if u.filters[0].Whitelist {
		t.Errorf("w did not toggle to blacklist")
	}
	if _, ok := u.lay.Pos["sock:1"]; ok {
		t.Errorf("blacklist state=LISTEN should hide sock:1")
	}
	if _, ok := u.lay.Pos["blk:sda"]; !ok {
		t.Errorf("blacklist state=LISTEN should keep disk visible")
	}
	// Click Clear all button in editor.
	_ = u.Render()
	clearHit := contextHit(t, u, actFilterClear, "")
	clickRect(u, clearHit.r)
	if len(u.filters) != 0 {
		t.Errorf("Clear all left filters: %+v", u.filters)
	}
	if _, ok := u.lay.Pos["sock:1"]; !ok {
		t.Errorf("clearing filters should restore sock:1")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "escape"})
	if u.filterEditorOpen {
		t.Errorf("Esc did not close filter editor")
	}

	// Keyboard path: select ESTABLISHED socket, right-click menu then b adds blacklist; remove via editor remove button.
	u.selectNode("sock:2", false, false)
	hit = findAttrFilterHit(t, u, filter.AttrField("state"), "ESTABLISHED")
	u.HandleEvent(Event{Type: EvDown, X: hit.r.X + 5, Y: hit.r.Y + 5, Right: true})
	u.HandleEvent(Event{Type: EvKey, Key: "b"})
	if len(u.filters) != 1 || u.filters[0].Whitelist {
		t.Fatalf("b shortcut filter = %+v", u.filters)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "F"})
	_ = u.Render()
	foundRemove := false
	for _, h := range u.hits {
		if h.action == actFilterRemove && h.idx == 0 {
			foundRemove = true
			clickRect(u, h.r)
			break
		}
	}
	if !foundRemove {
		t.Fatalf("filter editor remove button hit missing")
	}
	if len(u.filters) != 0 {
		t.Errorf("remove button left filters: %+v", u.filters)
	}
}

func TestGUIFilterEditorEmptyAndHeaderButton(t *testing.T) {
	g := guiFilterGraph()
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatal(err)
	}
	_ = u.Render()
	btn := contextHit(t, u, actFilterOpen, "")
	if tip := u.defaultTooltip(btn); !strings.Contains(tip.body, "filter") {
		t.Errorf("Filters header tooltip = %+v", tip)
	}
	clickRect(u, btn.r)
	if !u.filterEditorOpen {
		t.Errorf("Filters header button did not open editor")
	}
	_ = u.Render()
	if !strings.Contains(u.status, "Filter editor") {
		t.Errorf("status = %q", u.status)
	}
	// Empty editor has close button; c/clear is a safe no-op.
	u.HandleEvent(Event{Type: EvKey, Key: "c"})
	if len(u.filters) != 0 || !strings.Contains(u.status, "No active filters") {
		t.Errorf("empty clear status = %q", u.status)
	}
	var closeHit hitRegion
	for i := len(u.hits) - 1; i >= 0; i-- {
		if u.hits[i].action == actFilterEditorClose && u.hits[i].r.W < float64(u.width) {
			closeHit = u.hits[i]
			break
		}
	}
	if closeHit.r.W == 0 {
		t.Fatal("filter editor Close button hit missing")
	}
	clickRect(u, closeHit.r)
	if u.filterEditorOpen {
		t.Errorf("Close button did not close filter editor")
	}
}

func TestGUIShiftFRunesOpensFilterEditor(t *testing.T) {
	g := guiFilterGraph()
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	// Wayland/X11 backends report shifted letters as lowercase Key + uppercase Runes.
	u.HandleEvent(Event{Type: EvKey, Key: "f", Runes: "F"})
	if !u.filterEditorOpen {
		t.Fatal("Shift+F (Key=f, Runes=F) did not open filter editor")
	}
	// Shift+F closes the editor again (same as F/Esc).
	u.HandleEvent(Event{Type: EvKey, Key: "f", Runes: "F"})
	if u.filterEditorOpen {
		t.Fatal("Shift+F inside filter editor did not close it")
	}
	// Plain f still cycles the flow lens rather than opening the editor.
	before := u.flow
	u.HandleEvent(Event{Type: EvKey, Key: "f", Runes: "f"})
	if u.filterEditorOpen {
		t.Fatal("plain f should not open filter editor")
	}
	if u.flow == before {
		t.Fatal("plain f should still cycle flow lens")
	}
}
