package gui

import (
	"strings"
	"testing"
)

func TestTooltipHoverAndCoverage(t *testing.T) {
	g := isolateTestGraph()
	u, err := NewUI(g, Options{Width: 1300, Height: 850})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	u.selectNode("a", false, false)
	_ = u.Render()

	// Every hit region must expose a tooltip (the modal chooser backdrop and
	// generic actNone regions without custom tips are intentionally exempt).
	for _, h := range u.hits {
		if h.action == actChooserClose {
			continue
		}
		tip := u.defaultTooltip(h)
		if tip.title == "" && tip.body == "" {
			t.Errorf("hit action %d arg %q has no tooltip", h.action, h.arg)
		}
		if h.action == actNone && tip.title == "" {
			t.Errorf("informational hit at %+v has no tooltip title", h.r)
		}
	}

	// Hovering a selected node card shows its title, id and click-again-to-deselect hint.
	var nodeHit, otherHit *hitRegion
	for i := range u.hits {
		if u.hits[i].action == actSelect && u.hits[i].arg == "a" {
			nodeHit = &u.hits[i]
		}
		if u.hits[i].action == actSelect && u.hits[i].arg == "b" {
			otherHit = &u.hits[i]
		}
	}
	if nodeHit == nil || otherHit == nil {
		t.Fatal("missing hit region for node a/b")
	}
	u.HandleEvent(Event{Type: EvMotion, X: nodeHit.r.X + nodeHit.r.W/2, Y: nodeHit.r.Y + nodeHit.r.H/2})
	tip := u.activeTooltip()
	if tip.title != "lv-a" || !strings.Contains(tip.body, "id a") || !strings.Contains(tip.body, "Click again to deselect") {
		t.Errorf("selected node tooltip = %+v, want lv-a/id/deselect hint", tip)
	}
	// An unselected node advertises click-to-select.
	u.HandleEvent(Event{Type: EvMotion, X: otherHit.r.X + otherHit.r.W/2, Y: otherHit.r.Y + otherHit.r.H/2})
	if got := u.activeTooltip(); !strings.Contains(got.body, "Click to select") {
		t.Errorf("unselected node tooltip = %+v, want click-to-select hint", got)
	}
	_ = u.Render()

	// Header buttons carry action-specific tips.
	var exportHit *hitRegion
	for i := range u.hits {
		if u.hits[i].action == actExport {
			exportHit = &u.hits[i]
			break
		}
	}
	if exportHit == nil {
		t.Fatal("no Export hit region")
	}
	u.HandleEvent(Event{Type: EvMotion, X: exportHit.r.X + 5, Y: exportHit.r.Y + 5})
	if got := u.activeTooltip().title; got != "Export" {
		t.Errorf("Export tooltip title = %q, want Export", got)
	}

	// A slider drag suppresses tooltips until mouse up.
	_ = u.Render()
	iso := u.isolationRect
	u.HandleEvent(Event{Type: EvDown, X: iso.X + iso.W/2, Y: iso.Y + iso.H/2})
	if got := u.activeTooltip(); got.title != "" || got.body != "" {
		t.Errorf("tooltip should be suppressed while dragging, got %+v", got)
	}
	u.HandleEvent(Event{Type: EvUp, X: iso.X + iso.W/2, Y: iso.Y + iso.H/2})
	_ = u.Render()
	if got := u.activeTooltip(); got.title == "" {
		t.Errorf("expected an isolation tooltip after mouse up over the slider")
	}

	// Leaving the window hides the tooltip.
	u.HandleEvent(Event{Type: EvLeave})
	if got := u.activeTooltip(); got.title != "" || got.body != "" {
		t.Errorf("tooltip should be hidden after leave, got %+v", got)
	}

	// The help overlay suppresses tooltips entirely.
	u.helpOpen = true
	u.hoverKey = "x"
	u.HandleEvent(Event{Type: EvMotion, X: exportHit.r.X + 5, Y: exportHit.r.Y + 5})
	if got := u.activeTooltip(); got.title != "" || got.body != "" {
		t.Errorf("tooltip should be hidden while help is open, got %+v", got)
	}
}

func TestTooltipContentForControls(t *testing.T) {
	g := isolateTestGraph()
	u, err := NewUI(g, Options{Width: 1300, Height: 850})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	u.selectNode("a", false, false)

	checks := []struct {
		hit  hitRegion
		want string
	}{
		{hitRegion{action: actLinked}, "Linked selector"},
		{hitRegion{action: actIsolation}, "Isolation:"},
		{hitRegion{action: actGroup, arg: "storage"}, "Storage"},
		{hitRegion{action: actAllGroups}, "All groups"},
		{hitRegion{action: actFlow, arg: "data"}, "Flow lens: Data"},
		{hitRegion{action: actSearchFocus}, "Search"},
		{hitRegion{action: actSearchClear}, "Clear search"},
		{hitRegion{action: actZoomIn}, "Zoom in"},
		{hitRegion{action: actZoomOut}, "Zoom out"},
		{hitRegion{action: actFit}, "Fit map"},
		{hitRegion{action: actBack}, "Back"},
		{hitRegion{action: actReload}, "Reload"},
		{hitRegion{action: actExport}, "Export"},
		{hitRegion{action: actHelp}, "Help"},
		{hitRegion{action: actClose}, "Quit WIRE"},
		{hitRegion{action: actSpacing}, "Spacing:"},
		{hitRegion{action: actUp}, "Walk upstream"},
		{hitRegion{action: actDown}, "Walk downstream"},
	}
	for _, c := range checks {
		tip := u.defaultTooltip(c.hit)
		if !strings.Contains(tip.title, c.want) {
			t.Errorf("tooltip for action %d arg %q = %+v, want title containing %q", c.hit.action, c.hit.arg, tip, c.want)
		}
	}

	// Isolation-off tooltip advertises the full scale.
	u.setIsolation(isolationDeps)
	tip := u.defaultTooltip(hitRegion{action: actIsolation})
	if !strings.Contains(tip.title, "Dependencies") {
		t.Errorf("isolation slider tooltip title = %q, want Dependencies", tip.title)
	}
	if !strings.Contains(tip.body, "Off → Related") || !strings.Contains(tip.body, "Dependencies") {
		t.Errorf("isolation slider tooltip missing scale explanation: %+v", tip)
	}
}
