package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"wire/internal/model"
)

func pageTestModel() *tuiModel {
	g := model.New()
	for i := 0; i < 100; i++ {
		g.AddNode(&model.Node{
			ID: fmt.Sprintf("n%03d", i), Kind: "disk", Group: model.GroupStorage,
			Label: fmt.Sprintf("disk-%03d", i),
		})
	}
	g.Finalize()
	m := &tuiModel{g: g, flow: model.FlowAll, width: 120, height: 20, showAliases: true, mode: "normal"}
	m.rebuildList()
	m.selected = m.visible[0].ID
	m.rebuildList()
	return m
}

func TestTUIObjectListPaging(t *testing.T) {
	m := pageTestModel()
	rows := m.listRows()
	if rows != 12 { // height 20 -> header/footer/borders leave 12 list rows
		t.Fatalf("listRows = %d, want 12", rows)
	}
	start := m.indexOfSelected()
	if start != 0 {
		t.Fatalf("initial index = %d, want 0", start)
	}

	// PageDown is handled via KeyType even if String() differs; it pages the
	// object list and scrolls the list offset to the new page.
	m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if got := m.indexOfSelected(); got != start+rows {
		t.Fatalf("PageDown selected index = %d, want %d", got, start+rows)
	}
	if m.listOffset != rows {
		t.Errorf("PageDown listOffset = %d, want %d", m.listOffset, rows)
	}
	if !strings.Contains(m.status, "Objects 13–24 of 100") {
		t.Errorf("PageDown status = %q", m.status)
	}

	// Another PageDown moves a full page again.
	m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if got := m.indexOfSelected(); got != start+2*rows {
		t.Fatalf("second PageDown selected index = %d, want %d", got, start+2*rows)
	}

	// PageUp pages back.
	m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	if got := m.indexOfSelected(); got != start+rows {
		t.Fatalf("PageUp selected index = %d, want %d", got, start+rows)
	}

	// Paging clamps at the first/last object and reports it.
	m.selected = m.visible[0].ID
	m.listOffset = 0
	m.status = ""
	m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	if m.indexOfSelected() != 0 || !strings.Contains(m.status, "first object") {
		t.Errorf("PageUp at first: index=%d status=%q", m.indexOfSelected(), m.status)
	}
	m.selected = m.visible[len(m.visible)-1].ID
	m.listOffset = len(m.visible) - rows
	m.status = ""
	m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if m.indexOfSelected() != len(m.visible)-1 || !strings.Contains(m.status, "last object") {
		t.Errorf("PageDown at last: index=%d status=%q", m.indexOfSelected(), m.status)
	}
	if m.listOffset > len(m.visible)-rows {
		t.Errorf("listOffset = %d exceeds last page start %d", m.listOffset, len(m.visible)-rows)
	}
}

func TestTUIDetailPaneScrolling(t *testing.T) {
	m := pageTestModel()
	m.detailMax = 50
	m.detailOffset = 0
	h := m.detailRows()
	step := maxInt(4, h/2)

	// Shift+Down, Ctrl+Down and Ctrl+PgDown scroll the detail pane down.
	m.Update(tea.KeyMsg{Type: tea.KeyShiftDown})
	if m.detailOffset != step {
		t.Fatalf("Shift+Down detailOffset = %d, want %d", m.detailOffset, step)
	}
	// Shift+Up scrolls back up.
	m.Update(tea.KeyMsg{Type: tea.KeyShiftUp})
	if m.detailOffset != 0 {
		t.Fatalf("Shift+Up detailOffset = %d, want 0", m.detailOffset)
	}
	// At the top, scrolling up reports the boundary instead of silently doing nothing.
	m.status = ""
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlPgUp})
	if m.detailOffset != 0 || !strings.Contains(m.status, "Top of detail pane") {
		t.Errorf("Ctrl+PgUp at top: offset=%d status=%q", m.detailOffset, m.status)
	}
	// Ctrl+PgDown scrolls down.
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlPgDown})
	if m.detailOffset != step {
		t.Errorf("Ctrl+PgDown detailOffset = %d, want %d", m.detailOffset, step)
	}
	// Ctrl+Down scrolls further and clamps at the end with feedback.
	for i := 0; i < 20; i++ {
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlDown})
	}
	if m.detailOffset != m.detailMax {
		t.Errorf("detailOffset = %d, want max %d", m.detailOffset, m.detailMax)
	}
	m.status = ""
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlDown})
	if !strings.Contains(m.status, "End of detail pane") {
		t.Errorf("Ctrl+Down at end status = %q, want end notice", m.status)
	}
	// Plain PageDown must not scroll detail (it pages the object list).
	off := m.detailOffset
	m.selected = m.visible[0].ID
	m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if m.detailOffset != 0 || off == 0 {
		t.Errorf("PageDown should reset detail scroll for new selection (detailOffset=%d, previous=%d)", m.detailOffset, off)
	}

	// If the detail fits one page, scrolling reports that instead of doing nothing.
	m.detailMax = 0
	m.detailOffset = 0
	m.status = ""
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlPgDown})
	if !strings.Contains(m.status, "fits on one page") {
		t.Errorf("fits-on-one-page status = %q", m.status)
	}

	// Detail scrolling also works while in search mode.
	m.mode = "search"
	m.detailMax = 50
	m.detailOffset = 0
	m.Update(tea.KeyMsg{Type: tea.KeyShiftDown})
	if m.detailOffset != step || m.mode != "search" {
		t.Errorf("search-mode detail scroll: offset=%d mode=%q", m.detailOffset, m.mode)
	}
}

func TestTUIChooserPaging(t *testing.T) {
	m := pageTestModel()
	m.mode = "choose"
	for i := 0; i < 10; i++ {
		m.chooseItems = append(m.chooseItems, model.Neighbor{Node: m.visible[i]})
	}
	m.chooseIndex = 0
	m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if m.chooseIndex != 5 {
		t.Errorf("chooser PageDown index = %d, want 5", m.chooseIndex)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	if m.chooseIndex != 0 {
		t.Errorf("chooser PageUp index = %d, want 0", m.chooseIndex)
	}
	// Ctrl+Pg keys scroll the detail pane in normal mode, not the chooser.
}
