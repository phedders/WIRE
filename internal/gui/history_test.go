package gui

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wire/internal/gitstore"
	"wire/internal/layout"
	"wire/internal/model"
)

func guiHistoryGraph(label string, ts time.Time) *model.Graph {
	g := model.New()
	g.Generator = "wire test"
	g.GeneratedAt = ts
	g.Hostname = "gui-history-test"
	g.Kernel = "6.0-test"
	g.AddNode(&model.Node{ID: "mnt:1", Kind: "mount", Group: model.GroupFilesystem, Label: "/", Subtitle: label})
	g.AddNode(&model.Node{ID: "disk:" + label, Kind: "disk", Group: model.GroupStorage, Label: label})
	g.AddEdge("disk:"+label, "mnt:1", "mounted at", model.ClassData, "mount")
	g.Finalize()
	return g
}

func makeGUIHistoryRepo(t *testing.T) (repo, older, newer string, commits []gitstore.Commit) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available")
	}
	repo = filepath.Join(t.TempDir(), "history")
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	r1, err := gitstore.WriteSnapshot(repo, guiHistoryGraph("olddisk", base), gitstore.WriteOptions{Message: "older snapshot"})
	if err != nil {
		t.Fatal(err)
	}
	r2, err := gitstore.WriteSnapshot(repo, guiHistoryGraph("newdisk", base.Add(24*time.Hour)), gitstore.WriteOptions{Message: "newer snapshot"})
	if err != nil {
		t.Fatal(err)
	}
	commits, err = gitstore.ListCommits(repo)
	if err != nil {
		t.Fatal(err)
	}
	return repo, r1.Commit, r2.Commit, commits
}

func TestGUIHistoryPickerStartsOpenAndLoadsCommit(t *testing.T) {
	repo, older, newer, commits := makeGUIHistoryRepo(t)
	loaded, err := gitstore.Load(repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	layout.AssignRanks(loaded.Graph)
	u, err := NewUI(loaded.Graph, Options{
		Width: 1440, Height: 900, GitRepo: repo,
		gitCommits: commits, gitCurrentCommit: newer, GitCommit: "",
	})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	if !u.historyOpen {
		t.Fatal("history picker should open on startup when --commit is omitted")
	}
	if got := u.historyFiltered(); len(got) != 2 || got[0].Hash != newer || got[1].Hash != older {
		t.Fatalf("filtered commits = %+v", got)
	}
	if u.historySel != 0 {
		t.Errorf("initial historySel = %d, want 0 (current commit)", u.historySel)
	}
	_ = u.Render()
	rows := 0
	for _, h := range u.hits {
		if h.action == actHistoryCommit {
			rows++
		}
	}
	if rows != 2 {
		t.Errorf("history row hit regions = %d, want 2", rows)
	}

	// Type a filter; only the older snapshot remains; Enter loads it.
	for _, r := range "older" {
		u.HandleEvent(Event{Type: EvKey, Key: string(r), Runes: string(r)})
	}
	if got := u.historyFiltered(); len(got) != 1 || got[0].Hash != older {
		t.Fatalf("filtered 'older' = %+v", got)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "return"})
	if u.historyOpen || u.gitCommit != older {
		t.Fatalf("after Enter: open=%v commit=%s", u.historyOpen, u.gitCommit)
	}
	if u.g.Node("disk:olddisk") == nil || u.g.Node("disk:newdisk") != nil {
		t.Errorf("loaded graph nodes = %d", len(u.g.Nodes))
	}
	if !strings.Contains(u.status, "older snapshot") {
		t.Errorf("status after load = %q", u.status)
	}
	// The History header button is available after loading; clicking it or h
	// reopens the picker, and Esc closes it.
	_ = u.Render()
	var historyBtn *hitRegion
	for i := range u.hits {
		if u.hits[i].action == actHistoryOpen {
			historyBtn = &u.hits[i]
			break
		}
	}
	if historyBtn == nil {
		t.Fatal("History header button missing in git mode")
	}
	u.HandleEvent(Event{Type: EvDown, X: historyBtn.r.X + historyBtn.r.W/2, Y: historyBtn.r.Y + historyBtn.r.H/2})
	u.HandleEvent(Event{Type: EvUp, X: historyBtn.r.X + historyBtn.r.W/2, Y: historyBtn.r.Y + historyBtn.r.H/2})
	if !u.historyOpen {
		t.Fatal("History header button did not open picker")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "escape"})
	if u.historyOpen || !strings.Contains(u.status, "closed") {
		t.Errorf("Esc should close picker: open=%v status=%q", u.historyOpen, u.status)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "h"})
	if !u.historyOpen {
		t.Error("h did not reopen picker")
	}
	// Ctrl+U clears the filter and Backspace deletes one rune.
	for _, r := range "xyz" {
		u.HandleEvent(Event{Type: EvKey, Key: string(r), Runes: string(r)})
	}
	if len(u.historyFiltered()) != 0 {
		t.Error("filter xyz should match no commits")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "backspace"})
	if u.historyQuery != "xy" {
		t.Errorf("after backspace query = %q", u.historyQuery)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "ctrl+u"})
	if u.historyQuery != "" {
		t.Errorf("after ctrl+u query = %q", u.historyQuery)
	}
}

func TestGUIExplicitGitCommitLoadsWithoutPicker(t *testing.T) {
	repo, older, _, commits := makeGUIHistoryRepo(t)
	loaded, err := gitstore.Load(repo, older)
	if err != nil {
		t.Fatal(err)
	}
	layout.AssignRanks(loaded.Graph)
	u, err := NewUI(loaded.Graph, Options{
		Width: 1440, Height: 900, GitRepo: repo, GitCommit: older,
		gitCommits: commits, gitCurrentCommit: older,
	})
	if err != nil {
		t.Fatal(err)
	}
	if u.historyOpen {
		t.Errorf("explicit --commit should not open the picker")
	}
	if !strings.Contains(u.status, "Snapshot") {
		t.Errorf("status = %q", u.status)
	}
}
