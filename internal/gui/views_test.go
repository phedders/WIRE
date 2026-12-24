package gui

import (
	"strings"
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func TestGUIViewSelectorJumpToView(t *testing.T) {
	g := model.New()
	g.Hostname = "views-test"
	g.AddNode(&model.Node{ID: "disk:a", Kind: "disk", Group: model.GroupStorage, Label: "sda"})
	g.AddNode(&model.Node{ID: "net:eth0", Kind: "netdev", Group: model.GroupNetwork, Label: "eth0"})
	g.AddNode(&model.Node{ID: "sock:tcp:1", Kind: "netsocket", Group: model.GroupSockets, Label: "tcp :80"})
	g.AddNode(&model.Node{ID: "unit:demo.service", Kind: "service", Group: model.GroupServices, Label: "demo.service"})
	g.Finalize()
	layout.AssignRanks(g)

	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	// Header Views button exists and opens the selector.
	_ = u.Render()
	btn := contextHit(t, u, actViewOpen, "")
	clickRect(u, btn.r)
	if !u.viewMenuOpen {
		t.Fatal("Views header button did not open the view selector")
	}
	_ = u.Render()
	// All row is selectable; choosing Storage leaves only Storage enabled.
	st := contextHit(t, u, actViewSelect, model.GroupStorage)
	if st.tip.title != "View: Storage" {
		t.Errorf("Storage row tooltip = %+v", st.tip)
	}
	clickRect(u, st.r)
	if u.viewMenuOpen {
		t.Errorf("selecting a view should close the selector")
	}
	if !u.groups[model.GroupStorage] || u.groups[model.GroupNetwork] || u.groups[model.GroupSockets] {
		t.Errorf("Storage view groups = %+v", u.groups)
	}
	if u.status != "View: Storage." {
		t.Errorf("status = %q", u.status)
	}

	// Keyboard: v opens on active view, arrows move, Enter selects, Esc closes.
	u.HandleEvent(Event{Type: EvKey, Key: "v"})
	if !u.viewMenuOpen {
		t.Fatal("v did not open the view selector")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "down"})
	u.HandleEvent(Event{Type: EvKey, Key: "return"})
	if u.viewMenuOpen {
		t.Errorf("Enter should close the selector")
	}
	if !u.groups[model.GroupNetwork] || u.groups[model.GroupStorage] {
		t.Errorf("keyboard view selection groups = %+v", u.groups)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "v"})
	u.HandleEvent(Event{Type: EvKey, Key: "escape"})
	if u.viewMenuOpen {
		t.Errorf("Esc should close the selector")
	}

	// Selecting All enables every group.
	u.HandleEvent(Event{Type: EvKey, Key: "v"})
	_ = u.Render()
	allHit := contextHit(t, u, actViewSelect, "*")
	clickRect(u, allHit.r)
	for _, grp := range model.GroupOrder {
		if !u.groups[grp] {
			t.Errorf("All view left %s disabled", grp)
		}
	}
	// Backdrop click closes without changing groups.
	u.groups[model.GroupStorage] = true
	for _, grp := range model.GroupOrder {
		if grp != model.GroupStorage {
			u.groups[grp] = false
		}
	}
	u.HandleEvent(Event{Type: EvKey, Key: "v"})
	_ = u.Render()
	// Click the top-left backdrop corner, outside the centered selector card.
	clickRect(u, rect{0, 0, 4, 4})
	if u.viewMenuOpen {
		t.Errorf("backdrop click should close the view selector")
	}
	if !u.groups[model.GroupStorage] || u.groups[model.GroupNetwork] {
		t.Errorf("closing selector changed groups: %+v", u.groups)
	}
}

func TestGUIAllChipTogglesAllSystems(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "disk:a", Kind: "disk", Group: model.GroupStorage, Label: "sda"})
	g.AddNode(&model.Node{ID: "net:eth0", Kind: "netdev", Group: model.GroupNetwork, Label: "eth0"})
	g.AddNode(&model.Node{ID: "unit:demo.service", Kind: "service", Group: model.GroupServices, Label: "demo.service"})
	g.Finalize()
	layout.AssignRanks(g)
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	clickAll := func() {
		_ = u.Render()
		h := contextHit(t, u, actAllGroups, "")
		clickRect(u, h.r)
	}
	// First click from defaults: enable every system/group.
	clickAll()
	for _, grp := range model.GroupOrder {
		if !u.groups[grp] {
			t.Fatalf("first All click did not enable %s: %+v", grp, u.groups)
		}
	}
	if !strings.Contains(u.status, "All systems enabled") {
		t.Errorf("enable-all status = %q", u.status)
	}
	// Second click with every group already on: disable all, not restore defaults.
	clickAll()
	for _, grp := range model.GroupOrder {
		if u.groups[grp] {
			t.Errorf("second All click left %s enabled: %+v", grp, u.groups)
		}
	}
	if !strings.Contains(u.status, "All systems disabled") {
		t.Errorf("disable-all status = %q", u.status)
	}
	// Third click re-enables all.
	clickAll()
	for _, grp := range model.GroupOrder {
		if !u.groups[grp] {
			t.Errorf("third All click did not re-enable %s", grp)
		}
	}
}
