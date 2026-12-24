package gui

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wire/internal/gitstore"
)

func makeGUICompareRepo(t *testing.T) (string, string, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available")
	}
	repo := filepath.Join(t.TempDir(), "history")
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	rMain, err := gitstore.WriteSnapshot(repo, guiDiffGraph("old", base), gitstore.WriteOptions{Message: "main snapshot", Branch: "main"})
	if err != nil {
		t.Fatal(err)
	}
	rHost, err := gitstore.WriteSnapshot(repo, guiDiffGraph("new", base.Add(24*time.Hour)), gitstore.WriteOptions{Message: "host snapshot", Branch: "host-b.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	return repo, rMain.Commit, rHost.Commit
}

func TestGUIBranchComparePickerAndDiff(t *testing.T) {
	repo, mainCommit, hostCommit := makeGUICompareRepo(t)
	commits, err := gitstore.ListCommits(repo)
	if err != nil {
		t.Fatal(err)
	}
	u := guiDiffUI(t, repo, hostCommit, commits)
	// C opens branch compare picker.
	u.HandleEvent(Event{Type: EvKey, Key: "C"})
	if !u.compareOpen {
		t.Fatalf("C did not open branch compare: status=%q", u.status)
	}
	if len(u.compareFiltered()) != 2 {
		t.Fatalf("compare branches = %+v", u.compareFiltered())
	}
	_ = u.Render()
	// Filter to host branch, Enter sets base.
	for _, r := range "host-" {
		u.HandleEvent(Event{Type: EvKey, Key: string(r), Runes: string(r)})
	}
	got := u.compareFiltered()
	if len(got) != 1 || got[0].Name != "host-b.example.com" {
		t.Fatalf("filtered branches = %+v", got)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "return"})
	if !u.compareOpen || u.compareBase != "host-b.example.com" {
		t.Fatalf("base select: open=%v base=%q status=%q", u.compareOpen, u.compareBase, u.status)
	}
	// Clear filter, select main branch, Enter compares the two branch heads.
	u.HandleEvent(Event{Type: EvKey, Key: "ctrl+u"})
	for i, b := range u.compareFiltered() {
		if b.Name == "main" {
			u.compareSel = i
		}
	}
	u.HandleEvent(Event{Type: EvKey, Key: "return"})
	if !u.diffOpen || u.compareOpen || u.diffReport == nil {
		t.Fatalf("branch diff state: diff=%v compare=%v report=%v status=%q", u.diffOpen, u.compareOpen, u.diffReport, u.status)
	}
	if u.diffReport.From.Commit != hostCommit || u.diffReport.To.Commit != mainCommit {
		t.Errorf("branch diff commits = %s -> %s, want %s -> %s", u.diffReport.From.Commit, u.diffReport.To.Commit, hostCommit, mainCommit)
	}
	if !strings.Contains(u.status, "Branch diff") || !strings.Contains(u.status, "host-b.example.com") || !strings.Contains(u.status, "main") {
		t.Errorf("branch diff status = %q", u.status)
	}
	if !strings.Contains(u.diffReport.From.Subject, "branch host-b.example.com") || !strings.Contains(u.diffReport.To.Subject, "branch main") {
		t.Errorf("branch diff subjects = %q -> %q", u.diffReport.From.Subject, u.diffReport.To.Subject)
	}
	// Diff lines show highlighted additions/removals.
	lines := u.buildGUIDiffLines(*u.diffReport, 800)
	var all strings.Builder
	for _, ln := range lines {
		all.WriteString(ln.text)
		all.WriteByte('\n')
	}
	for _, want := range []string{"NODES ADDED", "NODES REMOVED", "eth0", "oldfs"} {
		if !strings.Contains(all.String(), want) {
			t.Errorf("branch diff lines missing %q", want)
		}
	}
}

func TestGUIBranchCompareSetBaseAndClose(t *testing.T) {
	repo, _, hostCommit := makeGUICompareRepo(t)
	commits, err := gitstore.ListCommits(repo)
	if err != nil {
		t.Fatal(err)
	}
	u := guiDiffUI(t, repo, hostCommit, commits)
	u.HandleEvent(Event{Type: EvKey, Key: "C"})
	u.HandleEvent(Event{Type: EvKey, Key: "b"})
	if u.compareBase == "" || !u.compareOpen {
		t.Fatalf("b should set base: base=%q open=%v", u.compareBase, u.compareOpen)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "C"})
	if u.compareOpen || !strings.Contains(u.status, "closed") {
		t.Fatalf("C should close compare: open=%v status=%q", u.compareOpen, u.status)
	}
}
