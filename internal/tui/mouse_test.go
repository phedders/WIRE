package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"wire/internal/model"
)

func mouseClick(m *tuiModel, x, y int) {
	m.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
}

func mouseWheel(m *tuiModel, x, y int, up bool) {
	btn := tea.MouseButtonWheelDown
	typ := tea.MouseWheelDown
	if up {
		btn = tea.MouseButtonWheelUp
		typ = tea.MouseWheelUp
	}
	m.Update(tea.MouseMsg{X: x, Y: y, Button: btn, Type: typ, Action: tea.MouseActionPress})
}

func TestTUIMouseListAndTabs(t *testing.T) {
	m := pageTestModel()
	m.width, m.height = 120, 20
	m.rebuildList()
	_, _, contentH, bodyTop := m.paneGeometry()
	if contentH != 13 || bodyTop != 4 {
		t.Fatalf("geometry contentH=%d bodyTop=%d", contentH, bodyTop)
	}
	// Click the third visible object row.
	mouseClick(m, 5, bodyTop+1+2)
	if m.selected != m.visible[2].ID {
		t.Fatalf("click row 3 selected %q, want %q", m.selected, m.visible[2].ID)
	}
	if m.status != "Selected "+m.visible[2].Label+"." {
		t.Errorf("click status = %q", m.status)
	}
	// Wheel down moves three rows, wheel up reverses.
	mouseWheel(m, 5, bodyTop+3, false)
	if m.indexOfSelected() != 5 {
		t.Errorf("wheel down selected index = %d, want 5", m.indexOfSelected())
	}
	mouseWheel(m, 5, bodyTop+3, true)
	if m.indexOfSelected() != 2 {
		t.Errorf("wheel up selected index = %d, want 2", m.indexOfSelected())
	}
	// Clicking a tab switches view; row 1 is the tab bar.
	m2 := newTestTUIModel(tuiSubsystemGraph())
	m2.width, m2.height = 150, 45
	tabX := 0
	// Find the x range for the second tab (Storage) by checking tabAtX.
	for x := 0; x < 80; x++ {
		if m2.tabAtX(x) == 1 {
			tabX = x + 1
			break
		}
	}
	if tabX == 0 {
		t.Fatal("could not find Storage tab x range")
	}
	mouseClick(m2, tabX, 1)
	if m2.tabIndex != 1 || m2.tabGroup() != model.GroupStorage {
		t.Fatalf("tab click index=%d group=%q", m2.tabIndex, m2.tabGroup())
	}
	if m2.status != "View: Storage" {
		t.Errorf("tab click status = %q", m2.status)
	}
	// While Linked is on, tab clicks are blocked with a hint.
	m2.linked = true
	mouseClick(m2, tabX, 1)
	if m2.tabIndex != 1 {
		t.Errorf("tab click while linked should be blocked, tab=%d", m2.tabIndex)
	}
	if m2.status == "" {
		t.Errorf("blocked tab click should set a status hint")
	}
}

func TestTUIMouseDetailWheelAndHelp(t *testing.T) {
	m := pageTestModel()
	m.width, m.height = 120, 20
	m.detailMax = 40
	m.detailOffset = 0
	leftW, _, _, bodyTop := m.paneGeometry()
	rightX := leftW + 6
	mouseWheel(m, rightX, bodyTop+4, false)
	if m.detailOffset != 3 {
		t.Fatalf("detail wheel down offset = %d, want 3", m.detailOffset)
	}
	if m.status == "" {
		t.Errorf("detail wheel should report the visible range")
	}
	mouseWheel(m, rightX, bodyTop+4, true)
	if m.detailOffset != 0 {
		t.Errorf("detail wheel up offset = %d, want 0", m.detailOffset)
	}

	// Any left click closes the help overlay.
	m.mode = "help"
	mouseClick(m, 10, 10)
	if m.mode != "normal" {
		t.Errorf("click should close help, mode=%q", m.mode)
	}
}

func TestTUIMouseChooser(t *testing.T) {
	g := model.New()
	add := func(id string) {
		g.AddNode(&model.Node{ID: id, Kind: "disk", Group: model.GroupStorage, Label: "node-" + id})
	}
	add("a")
	add("b")
	add("c")
	add("sel")
	g.AddEdge("a", "sel", "link", model.ClassData, "")
	g.AddEdge("b", "sel", "link", model.ClassData, "")
	g.AddEdge("c", "sel", "link", model.ClassData, "")
	g.Finalize()
	m := newTestTUIModel(g)
	m.width, m.height = 130, 30
	m.selected = "sel"
	m.rebuildList()
	m.openChoose("up")
	if m.mode != "choose" || len(m.chooseItems) != 3 {
		t.Fatalf("chooser setup failed: mode=%q items=%d", m.mode, len(m.chooseItems))
	}
	_ = m.View()
	leftW, _, _, bodyTop := m.paneGeometry()
	// Wheel moves the chooser highlight.
	mouseWheel(m, leftW+6, bodyTop+5, false)
	if m.chooseIndex != 1 {
		t.Errorf("chooser wheel down index = %d, want 1", m.chooseIndex)
	}
	// Click the third chooser row (content line 3+2 = 5).
	want := m.chooseItems[2].Node
	mouseClick(m, leftW+6, bodyTop+3+2)
	if m.mode != "normal" {
		t.Errorf("chooser click should close chooser, mode=%q", m.mode)
	}
	if m.selected != want.ID {
		t.Errorf("chooser click selected %q, want %q", m.selected, want.ID)
	}
}

func TestTUIMouseSubsystemTree(t *testing.T) {
	m := newTestTUIModel(tuiSubsystemGraph())
	m.width, m.height = 150, 45
	m.Update(keyRune('s'))
	if m.mode != "sys" {
		t.Fatalf("sys mode not opened: %q", m.mode)
	}
	_ = m.View()
	leftW, _, _, bodyTop := m.paneGeometry()
	rows := m.sysRows()
	idx := -1
	for i, r := range rows {
		if r.Node.ID == "sys/class/sound" {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("sys/class/sound row not found")
	}
	// Click the label area of the row -> zoom into that subsystem.
	relX := 2 + rows[idx].Depth*2 + 5
	mouseClick(m, leftW+3+relX, bodyTop+3+idx)
	if m.mode != "normal" || m.subsystemID != "sys/class/sound" {
		t.Fatalf("sys row click: mode=%q subsystem=%q", m.mode, m.subsystemID)
	}

	// Open again and click the twisty on sys/class to collapse it.
	m.Update(keyRune('s'))
	_ = m.View()
	rows = m.sysRows()
	classIdx := -1
	for i, r := range rows {
		if r.Node.ID == "sys/class" {
			classIdx = i
			break
		}
	}
	if classIdx < 0 {
		t.Fatal("sys/class row not found")
	}
	mouseClick(m, leftW+3+2+rows[classIdx].Depth*2, bodyTop+3+classIdx)
	if m.sysExpanded["sys/class"] {
		t.Errorf("clicking twisty should collapse sys/class")
	}
	// Wheel moves the sys tree cursor by 3 rows.
	m.sysCursor = "all"
	mouseWheel(m, leftW+6, bodyTop+5, false)
	rows = m.sysRows()
	if m.sysCursor != rows[3].Node.ID {
		t.Errorf("sys wheel cursor = %q, want %q", m.sysCursor, rows[3].Node.ID)
	}
}
