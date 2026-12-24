package tui

import (
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"wire/internal/model"
)

func TestTUIViewMenuJump(t *testing.T) {
	g := tuiSubsystemGraph()
	m := newTestTUIModel(g)
	m.width, m.height = 150, 45
	m.tabIndex = 1 // Storage
	m.rebuildList()

	m.Update(keyRune('v'))
	if m.mode != "views" {
		t.Fatalf("v should open the view menu, mode=%q", m.mode)
	}
	if m.viewCursor != 1 {
		t.Errorf("view menu cursor = %d, want active tab 1", m.viewCursor)
	}
	view := m.View()
	if !strings.Contains(view, "View menu") || !strings.Contains(view, "Services") || !strings.Contains(view, "Procs") {
		t.Errorf("view menu should list all views:\n%s", view)
	}

	m.Update(keyRune('j'))
	if m.viewCursor != 2 {
		t.Errorf("j should move cursor down, got %d", m.viewCursor)
	}
	m.Update(keyRune('k'))
	if m.viewCursor != 1 {
		t.Errorf("k should move cursor up, got %d", m.viewCursor)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	if m.viewCursor != len(tabs)-1 {
		t.Errorf("End should move to last view, got %d", m.viewCursor)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyHome})
	if m.viewCursor != 0 {
		t.Errorf("Home should move to first view, got %d", m.viewCursor)
	}

	// Enter on Aliases switches the view, closes the menu and turns aliases on.
	m.viewCursor = 8
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.mode != "normal" {
		t.Errorf("Enter should close the view menu, mode=%q", m.mode)
	}
	if m.tabIndex != 8 || m.tabGroup() != model.GroupNaming {
		t.Errorf("Enter should switch to Aliases, tab=%d group=%q", m.tabIndex, m.tabGroup())
	}
	if !m.showAliases {
		t.Errorf("switching to Aliases from the view menu should enable aliases")
	}

	// Esc closes without changing the active view.
	m.Update(keyRune('v'))
	m.viewCursor = 2
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.mode != "normal" {
		t.Errorf("Esc should close the view menu, mode=%q", m.mode)
	}
	if m.tabIndex != 8 {
		t.Errorf("Esc should keep the active view, tab=%d", m.tabIndex)
	}

	// v toggles the menu closed too.
	m.Update(keyRune('v'))
	m.Update(keyRune('v'))
	if m.mode != "normal" {
		t.Errorf("second v should close the view menu, mode=%q", m.mode)
	}

	// Digits jump directly from inside the menu and close it.
	m.Update(keyRune('v'))
	m.Update(keyRune('2'))
	if m.mode != "normal" || m.tabIndex != 1 {
		t.Errorf("digit in view menu should jump to Storage and close, mode=%q tab=%d", m.mode, m.tabIndex)
	}
}

func TestTUIViewMenuGuardsAndSmallHeight(t *testing.T) {
	g := tuiSubsystemGraph()
	m := newTestTUIModel(g)
	m.width, m.height = 100, 16
	m.rebuildList()

	for _, tc := range []struct {
		name  string
		setup func()
		reset func()
	}{
		{"linked", func() { m.linked = true }, func() { m.linked = false }},
		{"isolated", func() { m.isolation = tuiIsoDirect }, func() { m.isolation = tuiIsoOff }},
		{"subsystem", func() { m.subsystemID = "sys/class/sound" }, func() { m.subsystemID = "" }},
	} {
		tc.setup()
		m.Update(keyRune('v'))
		if m.mode == "views" {
			t.Errorf("%s should block opening the view menu", tc.name)
		}
		if m.status == "" {
			t.Errorf("%s guard should set a status hint", tc.name)
		}
		tc.reset()
	}

	// The menu scrolls when the terminal cannot show all twelve views.
	m.Update(keyRune('v'))
	m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	view := m.View()
	if !strings.Contains(view, "Virt") || !strings.Contains(view, "of "+strconv.Itoa(len(tabs))) {
		t.Errorf("small view menu should scroll to the last view with footer:\n%s", view)
	}

	// Clicking a row switches to that view.
	m.viewOffset = 0
	m.viewCursor = 0
	m.Update(tea.KeyMsg{Type: tea.KeyHome})
	_ = m.View()
	_, _, _, bodyTop := m.paneGeometry()
	leftW, _, _, _ := m.paneGeometry()
	mouseClick(m, leftW+6, bodyTop+3+2)
	if m.mode != "normal" || m.tabIndex != 2 {
		t.Errorf("view menu row click should select Net, mode=%q tab=%d", m.mode, m.tabIndex)
	}
}
