package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestTUIExportVisibleViewWritesSubset(t *testing.T) {
	g := tuiSubsystemGraph()
	m := newTestTUIModel(g)
	m.tabIndex = 1 // Storage: disk0 + part0
	m.rebuildList()
	dir := t.TempDir()
	m.exportMode(dir, true)
	for _, name := range []string{"wire-view.txt", "wire-view.json", "wire-view.dot", "wire-view.mmd"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}
	var js struct {
		Nodes []struct{ ID string }       `json:"nodes"`
		Edges []struct{ From, To string } `json:"edges"`
	}
	b, err := os.ReadFile(filepath.Join(dir, "wire-view.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &js); err != nil {
		t.Fatal(err)
	}
	if len(js.Nodes) != len(m.visible) || len(js.Nodes) == 0 {
		t.Errorf("visible export nodes = %d, want %d", len(js.Nodes), len(m.visible))
	}
	// Every exported edge has both endpoints in the visible subset.
	allowed := map[string]bool{}
	for _, n := range js.Nodes {
		allowed[n.ID] = true
	}
	for _, e := range js.Edges {
		if !allowed[e.From] || !allowed[e.To] {
			t.Errorf("edge %s->%s leaked outside visible subset", e.From, e.To)
		}
	}
	if m.status == "" {
		t.Errorf("export visible should set status")
	}
	// Full export still uses wire.* names and includes everything.
	m.exportMode(dir, false)
	fullB, err := os.ReadFile(filepath.Join(dir, "wire.json"))
	if err != nil {
		t.Fatal(err)
	}
	var full struct {
		Nodes []struct{ ID string } `json:"nodes"`
	}
	if err := json.Unmarshal(fullB, &full); err != nil {
		t.Fatal(err)
	}
	if len(full.Nodes) != len(g.Nodes) {
		t.Errorf("full TUI export has %d nodes, want %d", len(full.Nodes), len(g.Nodes))
	}
}
