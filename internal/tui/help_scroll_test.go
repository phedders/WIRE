package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"wire/internal/model"
)

func TestTUIHelpScrolling(t *testing.T) {
	m := pageTestModel()
	m.width, m.height = 120, 20
	m.rebuildList()
	m.Update(keyRune('?'))
	if m.mode != "help" || m.helpOffset != 0 {
		t.Fatalf("help open: mode=%q offset=%d", m.mode, m.helpOffset)
	}
	view := m.View()
	if !strings.Contains(view, "Help 1–13 of") {
		t.Errorf("help footer range missing: %q", view)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.helpOffset != 1 {
		t.Fatalf("Down helpOffset = %d, want 1", m.helpOffset)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if m.helpOffset <= 1 {
		t.Errorf("PgDown did not scroll help: offset=%d", m.helpOffset)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	_, _, ch, _ := m.paneGeometry()
	_, rw, _, _ := m.paneGeometry()
	maxOff := len(m.helpLines(rw)) - ch
	if m.helpOffset != maxOff {
		t.Errorf("End helpOffset = %d, want %d", m.helpOffset, maxOff)
	}
	view = m.View()
	if strings.Contains(view, "Help 1–13") {
		t.Errorf("scrolled help should show a later range")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyHome})
	if m.helpOffset != 0 {
		t.Errorf("Home helpOffset = %d, want 0", m.helpOffset)
	}
	// Any non-scroll key closes help.
	m.Update(keyRune('x'))
	if m.mode != "normal" || m.helpOffset != 0 {
		t.Errorf("non-scroll key should close help: mode=%q offset=%d", m.mode, m.helpOffset)
	}
	// Reopening resets the offset.
	m.Update(keyRune('?'))
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m.Update(keyRune('?'))
	m.Update(keyRune('?'))
	if m.mode != "help" || m.helpOffset != 0 {
		t.Errorf("reopening help should reset offset: mode=%q offset=%d", m.mode, m.helpOffset)
	}
}

func TestTUISearchArrowsChooseHighlightedMatch(t *testing.T) {
	g := model.New()
	for i := 0; i < 6; i++ {
		g.AddNode(&model.Node{
			ID: fmt.Sprintf("m%d", i), Kind: "disk", Group: model.GroupStorage,
			Label: fmt.Sprintf("match-%d", i),
		})
	}
	g.AddNode(&model.Node{ID: "other", Kind: "netdev", Group: model.GroupNetwork, Label: "eth0"})
	g.Finalize()
	m := newTestTUIModel(g)
	m.width, m.height = 120, 24
	m.rebuildList()
	m.Update(keyRune('/'))
	for _, r := range "match" {
		m.Update(keyRune(r))
	}
	if m.mode != "search" || len(m.visible) != 6 {
		t.Fatalf("search setup: mode=%q matches=%d", m.mode, len(m.visible))
	}
	first := m.selected
	if first != m.visible[0].ID {
		t.Fatalf("initial selected = %q, want first match %q", first, m.visible[0].ID)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	want := m.visible[2].ID
	if m.selected != want {
		t.Fatalf("after Down x2 selected = %q, want %q", m.selected, want)
	}
	if m.mode != "search" || m.query != "match" {
		t.Errorf("arrows should keep search mode/query: mode=%q query=%q", m.mode, m.query)
	}
	// Enter accepts the highlighted object, not always the first match.
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.mode != "normal" || m.selected != want {
		t.Fatalf("Enter selected %q (mode=%q), want highlighted %q", m.selected, m.mode, want)
	}
	if m.query != "match" || !strings.Contains(m.status, "filter stays active") {
		t.Errorf("Enter should keep filter active: query=%q status=%q", m.query, m.status)
	}
	// Esc clears the filter.
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.query != "" || len(m.visible) != 7 {
		t.Errorf("Esc did not clear search filter: query=%q visible=%d", m.query, len(m.visible))
	}
}
