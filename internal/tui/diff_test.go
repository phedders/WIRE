package tui

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"wire/internal/gitstore"
	"wire/internal/model"
)

func tuiDiffGraph(version string, ts time.Time) *model.Graph {
	g := model.New()
	g.Hostname = "tui-diff-test"
	g.GeneratedAt = ts
	g.AddNode(&model.Node{ID: "pci:1", Kind: "pci", Group: model.GroupHardware, Label: "pci1", Attrs: map[string]string{"driver": version}})
	g.AddNode(&model.Node{ID: "blk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda", Attrs: map[string]string{"size": version}})
	if version == "old" {
		g.AddNode(&model.Node{ID: "fs:old", Kind: "fs", Group: model.GroupFilesystem, Label: "oldfs"})
		g.AddEdge("pci:1", "blk:sda", "drives", model.ClassData, "hardware")
		g.AddEdge("blk:sda", "fs:old", "filesystem", model.ClassData, "fs")
	} else {
		g.AddNode(&model.Node{ID: "net:eth0", Kind: "netdev", Group: model.GroupNetwork, Label: "eth0"})
		g.AddEdge("pci:1", "blk:sda", "drives", model.ClassData, "pci-drives")
		g.AddEdge("blk:sda", "net:eth0", "feeds", model.ClassData, "link")
	}
	g.Finalize()
	return g
}

func makeTUIDiffRepo(t *testing.T) (repo, older, newer string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available")
	}
	repo = filepath.Join(t.TempDir(), "history")
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	r1, err := gitstore.WriteSnapshot(repo, tuiDiffGraph("old", base), gitstore.WriteOptions{Message: "older snapshot"})
	if err != nil {
		t.Fatal(err)
	}
	r2, err := gitstore.WriteSnapshot(repo, tuiDiffGraph("new", base.Add(24*time.Hour)), gitstore.WriteOptions{Message: "newer snapshot"})
	if err != nil {
		t.Fatal(err)
	}
	return repo, r1.Commit, r2.Commit
}

func TestTUIDiffViewerScrollAndClose(t *testing.T) {
	repo, older, newer := makeTUIDiffRepo(t)
	m := modelFromGit(t, repo, newer)
	m.openDiff(older, newer)
	if m.mode != "diff" || m.diffReport == nil {
		t.Fatalf("openDiff mode=%q report=%v", m.mode, m.diffReport)
	}
	s := m.diffReport.Summary
	if s.NodesAdded != 1 || s.NodesRemoved != 1 || s.NodesChanged != 2 || s.EdgesAdded != 1 || s.EdgesRemoved != 1 || s.EdgesChanged != 1 {
		t.Errorf("diff summary = %+v", s)
	}
	m.width, m.height = 120, 18
	view := m.View()
	for _, want := range []string{"Snapshot diff", "nodes", "edges"} {
		if !strings.Contains(view, want) {
			t.Errorf("diff view missing %q:\n%s", want, view)
		}
	}
	if len(m.diffLines) == 0 {
		t.Fatal("diff lines not built")
	}
	all := strings.Join(m.diffLines, "\n")
	for _, want := range []string{"NODES ADDED", "NODES REMOVED", "NODES CHANGED", "EDGES ADDED", "EDGES REMOVED", "EDGES CHANGED", "eth0", "oldfs", "attr.driver", "kind: hardware → pci-drives"} {
		if !strings.Contains(all, want) {
			t.Errorf("diff content missing %q:\n%s", want, all)
		}
	}
	// PgDn scrolls within the right pane, End goes to the last page, Home top.
	m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if m.diffScroll == 0 {
		t.Errorf("PgDown did not scroll diff")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	last := m.diffScroll
	if last == 0 {
		t.Errorf("End did not scroll diff to end")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyHome})
	if m.diffScroll != 0 {
		t.Errorf("Home did not scroll diff to top")
	}
	// Mouse wheel scrolls in diff mode too.
	m.handleMouse(tea.MouseMsg{X: 90, Y: 12, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	if m.diffScroll == 0 {
		t.Errorf("mouse wheel did not scroll diff")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.mode != "normal" || m.diffReport != nil {
		t.Errorf("Esc did not close diff: mode=%q report=%v", m.mode, m.diffReport)
	}
}

func TestTUIHistoryDiffPickAndCtrlKeys(t *testing.T) {
	repo, older, newer := makeTUIDiffRepo(t)
	m := modelFromGit(t, repo, newer)
	// D opens the picker in diff-pick mode with the current commit as base.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'D'}})
	if m.mode != "history" || !m.historyDiffPick || m.historyBase != newer {
		t.Fatalf("D: mode=%q pick=%v base=%s", m.mode, m.historyDiffPick, m.historyBase)
	}
	// Filter to the older commit, mark it as base with Ctrl+B, clear filter.
	shortOld := older[:7]
	for _, r := range shortOld {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	if got := m.historyFiltered(); len(got) != 1 || got[0].Hash != older {
		t.Fatalf("filtered by old hash = %+v", got)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlB})
	if m.historyBase != older {
		t.Fatalf("Ctrl+B base = %q, want %q", m.historyBase, older)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	if m.historyQuery != "" {
		t.Fatalf("Ctrl+U query = %q", m.historyQuery)
	}
	if got := m.historyFiltered(); len(got) != 2 || got[0].Hash != newer {
		t.Fatalf("cleared filter = %+v", got)
	}
	// Enter in diff-pick mode opens the diff from base (older) to selected (newer).
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.mode != "diff" || m.diffReport == nil {
		t.Fatalf("Enter in diff-pick: mode=%q report=%v", m.mode, m.diffReport)
	}
	if m.diffReport.From.Commit != older || m.diffReport.To.Commit != newer {
		t.Errorf("diff commits = %s -> %s, want %s -> %s", m.diffReport.From.Commit, m.diffReport.To.Commit, older, newer)
	}
	// h opens normal history; Ctrl+D compares base (current) with highlighted commit.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	if m.mode != "history" || m.historyDiffPick {
		t.Fatalf("h: mode=%q pick=%v", m.mode, m.historyDiffPick)
	}
	// Move selection to older commit (second row) and press Ctrl+D.
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.historySel != 1 {
		t.Fatalf("historySel = %d", m.historySel)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if m.mode != "diff" || m.diffReport == nil || m.diffReport.From.Commit != newer || m.diffReport.To.Commit != older {
		t.Fatalf("Ctrl+D diff = mode %q report %+v", m.mode, m.diffReport)
	}
	// Ctrl+D when highlighted commit equals the base reports a hint and stays in history.
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if m.mode != "history" || !strings.Contains(m.status, "same") {
		t.Errorf("same-commit diff: mode=%q status=%q", m.mode, m.status)
	}
}
