package tui

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"wire/internal/gitstore"
)

func makeTUICompareRepo(t *testing.T) (string, string, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available")
	}
	repo := filepath.Join(t.TempDir(), "history")
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	rMain, err := gitstore.WriteSnapshot(repo, tuiDiffGraph("old", base), gitstore.WriteOptions{Message: "main snapshot", Branch: "main"})
	if err != nil {
		t.Fatal(err)
	}
	rHost, err := gitstore.WriteSnapshot(repo, tuiDiffGraph("new", base.Add(24*time.Hour)), gitstore.WriteOptions{Message: "host snapshot", Branch: "host-b.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	return repo, rMain.Commit, rHost.Commit
}

func TestTUIBranchComparePickerAndDiff(t *testing.T) {
	repo, mainCommit, hostCommit := makeTUICompareRepo(t)
	m := modelFromGit(t, repo, hostCommit)
	m.width, m.height = 140, 34
	m.Update(keyRune('C'))
	if m.mode != "compare" {
		t.Fatalf("C did not open branch compare: mode=%q status=%q", m.mode, m.status)
	}
	if len(m.compareFiltered()) != 2 {
		t.Fatalf("compare branches = %+v", m.compareFiltered())
	}
	view := m.View()
	if !strings.Contains(view, "Branch compare") || !strings.Contains(view, "host-b.example.com") {
		t.Errorf("compare view missing branches:\n%s", view)
	}
	for _, r := range "host-" {
		m.Update(keyRune(r))
	}
	filtered := m.compareFiltered()
	if len(filtered) != 1 || filtered[0].Name != "host-b.example.com" {
		t.Fatalf("filtered branches = %+v", filtered)
	}
	m.Update(teaKeyEnter())
	if m.compareBase != "host-b.example.com" {
		t.Fatalf("base = %q status=%q", m.compareBase, m.status)
	}
	// Clear filter with Ctrl+U via model Update message.
	m.Update(teaKeyCtrlU())
	if len(m.compareFiltered()) != 2 {
		t.Fatalf("ctrl+u cleared filter = %+v", m.compareFiltered())
	}
	for i, b := range m.compareFiltered() {
		if b.Name == "main" {
			m.compareSel = i
		}
	}
	m.Update(teaKeyEnter())
	if m.mode != "diff" || m.diffReport == nil {
		t.Fatalf("branch compare should open diff: mode=%q report=%v status=%q", m.mode, m.diffReport, m.status)
	}
	if m.diffReport.From.Commit != hostCommit || m.diffReport.To.Commit != mainCommit {
		t.Errorf("diff commits = %s -> %s, want %s -> %s", m.diffReport.From.Commit, m.diffReport.To.Commit, hostCommit, mainCommit)
	}
	if !strings.Contains(m.status, "Branch diff") || !strings.Contains(m.diffReport.From.Subject, "branch host-b.example.com") || !strings.Contains(m.diffReport.To.Subject, "branch main") {
		t.Errorf("branch diff metadata: status=%q from=%q to=%q", m.status, m.diffReport.From.Subject, m.diffReport.To.Subject)
	}
	m.ensureDiffLines(110)
	all := strings.Join(m.diffLines, "\n")
	for _, want := range []string{"NODES ADDED", "NODES REMOVED", "eth0", "oldfs"} {
		if !strings.Contains(all, want) {
			t.Errorf("diff missing %q", want)
		}
	}
}

func teaKeyEnter() tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyEnter} }
func teaKeyCtrlU() tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyCtrlU} }
