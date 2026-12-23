package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"wire/internal/model"
)

func TestTUIServicesTabAndDigitMapping(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "svc:demo", Kind: "service", Group: model.GroupServices, Label: "demo.service", Attrs: map[string]string{"active_state": "active"}})
	g.AddNode(&model.Node{ID: "blk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda"})
	g.Finalize()
	m := newTestTUIModel(g)
	m.width, m.height = 120, 30
	// Digit 0 must still select Boot (index 9), not the appended Services tab.
	m.Update(keyRune('0'))
	if m.tabIndex != 9 || m.tabGroup() != model.GroupBoot {
		t.Fatalf("digit 0 -> tab %d group %q, want Boot index 9", m.tabIndex, m.tabGroup())
	}
	// Services is index 10 and reachable via Tab cycling / click; it has no key.
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.tabIndex != 10 || m.tabGroup() != model.GroupServices {
		t.Fatalf("Tab from Boot -> tab %d group %q, want Services index 10", m.tabIndex, m.tabGroup())
	}
	m.rebuildList()
	checkTUIVisible(t, m, "svc:demo")
	// Tab bar click finds the Services tab by its label without a key prefix.
	x := -1
	for i := 0; i < m.width; i++ {
		if m.tabAtX(i) == 10 {
			x = i
			break
		}
	}
	if x < 0 {
		t.Fatal("Services tab x range not found")
	}
	m.tabIndex = 0
	m.rebuildList()
	mouseClick(m, x, 1)
	if m.tabIndex != 10 || m.tabGroup() != model.GroupServices {
		t.Errorf("Services tab click -> tab %d group %q", m.tabIndex, m.tabGroup())
	}
}
