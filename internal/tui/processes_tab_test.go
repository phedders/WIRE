package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"wire/internal/model"
)

func TestTUIProcessesTab(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "proc:1", Kind: "process", Group: model.GroupProcesses, Label: "systemd",
		Attrs: map[string]string{"pid": "1"}})
	g.AddNode(&model.Node{ID: "proc:2", Kind: "process", Group: model.GroupProcesses, Label: "worker",
		Attrs: map[string]string{"pid": "2"}})
	g.AddEdge("proc:1", "proc:2", "child", model.ClassData, "process-tree")
	g.Finalize()
	m := newTUIModel(g, Options{}, 0)
	// 0 (Boot) -> Tab -> Services -> Tab -> Processes.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'0'}})
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.tabGroup() != model.GroupProcesses {
		t.Fatalf("Tab x2 from All = %q, want processes", m.tabGroup())
	}
	if len(m.visible) != 2 || m.visible[0].ID != "proc:1" {
		t.Fatalf("process tab visible = %+v", m.visible)
	}
	// Digit keys must not jump to Processes (no digit assigned).
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'0'}})
	if m.tabGroup() != model.GroupBoot {
		t.Errorf("digit 0 = %q, want boot", m.tabGroup())
	}
}
