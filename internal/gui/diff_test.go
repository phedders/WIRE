package gui

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wire/internal/diff"
	"wire/internal/gitstore"
	"wire/internal/layout"
	"wire/internal/model"
)

func guiDiffGraph(version string, ts time.Time) *model.Graph {
	g := model.New()
	g.Hostname = "gui-diff-test"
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

func makeGUIDiffRepo(t *testing.T) (repo, older, newer string, commits []gitstore.Commit) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available")
	}
	repo = filepath.Join(t.TempDir(), "history")
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	r1, err := gitstore.WriteSnapshot(repo, guiDiffGraph("old", base), gitstore.WriteOptions{Message: "older snapshot"})
	if err != nil {
		t.Fatal(err)
	}
	r2, err := gitstore.WriteSnapshot(repo, guiDiffGraph("new", base.Add(24*time.Hour)), gitstore.WriteOptions{Message: "newer snapshot"})
	if err != nil {
		t.Fatal(err)
	}
	commits, err = gitstore.ListCommits(repo)
	if err != nil {
		t.Fatal(err)
	}
	return repo, r1.Commit, r2.Commit, commits
}

func guiDiffUI(t *testing.T, repo, commit string, commits []gitstore.Commit) *UI {
	t.Helper()
	loaded, err := gitstore.Load(repo, commit)
	if err != nil {
		t.Fatal(err)
	}
	layout.AssignRanks(loaded.Graph)
	u, err := NewUI(loaded.Graph, Options{
		Width: 1440, Height: 900, GitRepo: repo, GitCommit: commit,
		gitCommits: commits, gitCurrentCommit: commit, extrasData: loaded.Extras,
	})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestGUIDiffPickerKeysAndOverlay(t *testing.T) {
	repo, older, newer, commits := makeGUIDiffRepo(t)
	u := guiDiffUI(t, repo, newer, commits)
	// D opens the picker in diff-pick mode with the current snapshot as base.
	u.HandleEvent(Event{Type: EvKey, Key: "D"})
	if !u.historyOpen || !u.historyDiffPick || u.historyBase != newer {
		t.Fatalf("D: history=%v pick=%v base=%s", u.historyOpen, u.historyDiffPick, u.historyBase)
	}
	// Filter to the older commit, set it as base with Ctrl+B, then clear filter.
	for _, r := range older[:7] {
		u.HandleEvent(Event{Type: EvKey, Key: string(r), Runes: string(r)})
	}
	if got := u.historyFiltered(); len(got) != 1 || got[0].Hash != older {
		t.Fatalf("filtered old = %+v", got)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "ctrl+b"})
	if u.historyBase != older || !strings.Contains(u.status, "Diff base set") {
		t.Fatalf("ctrl+b base=%q status=%q", u.historyBase, u.status)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "ctrl+u"})
	if got := u.historyFiltered(); len(got) != 2 || got[0].Hash != newer {
		t.Fatalf("cleared filter = %+v", got)
	}
	// Enter in diff-pick mode opens the diff from base (older) to selected (newer).
	u.HandleEvent(Event{Type: EvKey, Key: "return"})
	if !u.diffOpen || u.historyOpen || u.diffReport == nil {
		t.Fatalf("Enter diff-pick: open=%v history=%v report=%v", u.diffOpen, u.historyOpen, u.diffReport)
	}
	if u.diffReport.From.Commit != older || u.diffReport.To.Commit != newer {
		t.Errorf("diff commits = %s -> %s", u.diffReport.From.Commit, u.diffReport.To.Commit)
	}
	s := u.diffReport.Summary
	if s.NodesAdded != 1 || s.NodesRemoved != 1 || s.NodesChanged != 2 || s.EdgesAdded != 1 || s.EdgesRemoved != 1 || s.EdgesChanged != 1 {
		t.Errorf("diff summary = %+v", s)
	}
	// Content builder contains all sections and changes.
	lines := u.buildGUIDiffLines(*u.diffReport, 800)
	var all strings.Builder
	for _, ln := range lines {
		all.WriteString(ln.text)
		all.WriteByte('\n')
	}
	for _, want := range []string{"Snapshot diff", "NODES ADDED", "NODES REMOVED", "NODES CHANGED", "EDGES ADDED", "EDGES REMOVED", "EDGES CHANGED", "eth0", "oldfs", "attr.driver", "kind: hardware → pci-drives"} {
		if !strings.Contains(all.String(), want) {
			t.Errorf("GUI diff lines missing %q:\n%s", want, all.String())
		}
	}
	// Render at a shorter height so the diff overflows and scroll; backdrop hit closes.
	u.height = 420
	_ = u.Render()
	foundClose := false
	for _, h := range u.hits {
		if h.action == actDiffClose {
			foundClose = true
		}
	}
	if !foundClose {
		t.Errorf("diff backdrop close hit missing")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "pagedown"})
	if u.diffScroll == 0 {
		t.Errorf("PgDn did not scroll diff")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "end"})
	if u.diffScroll == 0 {
		t.Errorf("End did not scroll diff")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "home"})
	if u.diffScroll != 0 {
		t.Errorf("Home did not scroll diff to top")
	}
	u.HandleEvent(Event{Type: EvWheel, X: 1000, Y: 400, Delta: -1})
	if u.diffScroll == 0 {
		t.Errorf("wheel did not scroll diff")
	}
	// h from diff opens history.
	u.HandleEvent(Event{Type: EvKey, Key: "h"})
	if u.diffOpen || !u.historyOpen || u.historyDiffPick {
		t.Fatalf("h from diff: diff=%v history=%v pick=%v", u.diffOpen, u.historyOpen, u.historyDiffPick)
	}
}

func TestGUIDiffHistoryButtonsAndClose(t *testing.T) {
	repo, older, newer, commits := makeGUIDiffRepo(t)
	u := guiDiffUI(t, repo, newer, commits)
	u.HandleEvent(Event{Type: EvKey, Key: "h"})
	if !u.historyOpen || u.historyDiffPick {
		t.Fatalf("h did not open history: open=%v pick=%v", u.historyOpen, u.historyDiffPick)
	}
	// Move highlight to older commit, click "Set base" button.
	u.HandleEvent(Event{Type: EvKey, Key: "down"})
	if u.historySel != 1 || u.historySelectedHash() != older {
		t.Fatalf("history select older: sel=%d hash=%s", u.historySel, u.historySelectedHash())
	}
	_ = u.Render()
	var baseBtn, diffBtn *hitRegion
	for i := range u.hits {
		switch u.hits[i].action {
		case actHistoryBase:
			baseBtn = &u.hits[i]
		case actHistoryDiff:
			diffBtn = &u.hits[i]
		}
	}
	if baseBtn == nil || diffBtn == nil {
		t.Fatalf("history diff buttons missing: base=%v diff=%v", baseBtn, diffBtn)
	}
	clickRect(u, baseBtn.r)
	if u.historyBase != older {
		t.Fatalf("Set base click base=%q, want %q", u.historyBase, older)
	}
	// Same base and highlighted commit: Diff button reports same-commit hint.
	clickRect(u, diffBtn.r)
	if u.diffOpen || !strings.Contains(u.status, "same") {
		t.Fatalf("same-commit diff: open=%v status=%q", u.diffOpen, u.status)
	}
	// Select newer, click Diff -> opens diff from older to newer.
	u.HandleEvent(Event{Type: EvKey, Key: "up"})
	_ = u.Render()
	for i := range u.hits {
		if u.hits[i].action == actHistoryDiff {
			diffBtn = &u.hits[i]
			break
		}
	}
	clickRect(u, diffBtn.r)
	if !u.diffOpen || u.diffReport == nil || u.diffReport.From.Commit != older || u.diffReport.To.Commit != newer {
		t.Fatalf("Diff button: open=%v report=%+v", u.diffOpen, u.diffReport)
	}
	// Esc closes and leaves snapshot at newer.
	u.HandleEvent(Event{Type: EvKey, Key: "escape"})
	if u.diffOpen || u.gitCommit != newer || !strings.Contains(u.status, "Diff closed") {
		t.Errorf("Esc close: open=%v commit=%s status=%q", u.diffOpen, u.gitCommit, u.status)
	}
	_ = diff.Report{}
}
