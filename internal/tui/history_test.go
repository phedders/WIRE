package tui

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"wire/internal/gitstore"
	"wire/internal/layout"
	"wire/internal/model"
)

func historyTestGraph(label string, ts time.Time) *model.Graph {
	g := model.New()
	g.Generator = "wire test"
	g.GeneratedAt = ts
	g.Hostname = "history-test"
	g.Kernel = "6.0-test"
	g.AddNode(&model.Node{ID: "mnt:1", Kind: "mount", Group: model.GroupFilesystem, Label: "/", Subtitle: label})
	g.AddNode(&model.Node{ID: "disk:" + label, Kind: "disk", Group: model.GroupStorage, Label: label})
	g.AddEdge("disk:"+label, "mnt:1", "mounted at", model.ClassData, "mount")
	g.Finalize()
	return g
}

func makeHistoryRepo(t *testing.T) (repo, older, newer string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available")
	}
	repo = filepath.Join(t.TempDir(), "history")
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	r1, err := gitstore.WriteSnapshot(repo, historyTestGraph("olddisk", base), gitstore.WriteOptions{Message: "older snapshot"})
	if err != nil {
		t.Fatal(err)
	}
	r2, err := gitstore.WriteSnapshot(repo, historyTestGraph("newdisk", base.Add(24*time.Hour)), gitstore.WriteOptions{Message: "newer snapshot"})
	if err != nil {
		t.Fatal(err)
	}
	return repo, r1.Commit, r2.Commit
}

func TestLoadTUIInputFromGit(t *testing.T) {
	repo, older, newer := makeHistoryRepo(t)
	g, commits, current, _, picker, err := loadTUIInput(Options{GitRepo: repo})
	if err != nil {
		t.Fatalf("loadTUIInput: %v", err)
	}
	if !picker || current != newer || len(commits) != 2 || g.Node("disk:newdisk") == nil {
		t.Fatalf("latest input: picker=%v current=%s commits=%d nodes=%d", picker, current, len(commits), len(g.Nodes))
	}
	g2, _, current2, _, picker2, err := loadTUIInput(Options{GitRepo: repo, GitCommit: older})
	if err != nil {
		t.Fatalf("load older: %v", err)
	}
	if picker2 || current2 != older || g2.Node("disk:olddisk") == nil || g2.Node("disk:newdisk") != nil {
		t.Fatalf("older input: picker=%v current=%s nodes=%d", picker2, current2, len(g2.Nodes))
	}
	if _, _, _, _, _, err := loadTUIInput(Options{GitRepo: repo, GitCommit: "nope"}); err == nil {
		t.Error("unknown commit should error")
	}
	if _, _, _, _, _, err := loadTUIInput(Options{GitRepo: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Error("missing repo should error")
	}
}

func TestTUIHistoryPickerFilterAndLoad(t *testing.T) {
	repo, older, newer := makeHistoryRepo(t)
	g, commits, current, _, _, err := loadTUIInput(Options{GitRepo: repo})
	if err != nil {
		t.Fatal(err)
	}
	layout.AssignRanks(g)
	m := newTUIModel(g, Options{}, 0)
	m.gitRepo = repo
	m.gitCommit = current
	m.historyCommits = commits
	m.openHistory()
	if m.mode != "history" {
		t.Fatalf("mode = %q, want history", m.mode)
	}
	if got := m.historyFiltered(); len(got) != 2 || got[0].Hash != newer || got[1].Hash != older {
		t.Fatalf("filtered = %+v", got)
	}
	// Typing filters the commit list; Enter loads the highlighted snapshot.
	for _, r := range "older" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	if got := m.historyFiltered(); len(got) != 1 || got[0].Hash != older {
		t.Fatalf("filter 'older' = %+v", got)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.mode != "normal" || m.gitCommit != older || m.g.Node("disk:olddisk") == nil || m.g.Node("disk:newdisk") != nil {
		t.Fatalf("after load: mode=%q commit=%s nodes=%d", m.mode, m.gitCommit, len(m.g.Nodes))
	}
	if !strings.Contains(m.status, "older snapshot") {
		t.Errorf("status = %q", m.status)
	}
	// h reopens the picker with the current commit highlighted; Esc closes.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	if m.mode != "history" {
		t.Fatalf("h did not open history: mode=%q", m.mode)
	}
	if got := m.historyFiltered(); len(got) != 2 || m.historySel != 1 {
		t.Errorf("reopened history sel=%d filtered=%d", m.historySel, len(got))
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.mode != "normal" {
		t.Errorf("Esc did not close history: mode=%q", m.mode)
	}
	// Ctrl+U/Backspace edit the filter.
	m.openHistory()
	for _, r := range "xyz" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	if len(m.historyFiltered()) != 0 || strings.Contains(strings.Join(m.historyLines(80, 20), "\n"), "xyz") == false {
		t.Errorf("filter query not applied")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	if m.historyQuery != "xy" {
		t.Errorf("backspace query = %q", m.historyQuery)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	if m.historyQuery != "" {
		t.Errorf("ctrl+u query = %q", m.historyQuery)
	}
}
