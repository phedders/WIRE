package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func TestGUIExportVisibleViewWritesSubset(t *testing.T) {
	g := isolateTestGraph()
	layout.AssignRanks(g)
	u, err := NewUI(g, Options{Width: 1300, Height: 850})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	u.selectNode("a", false, false)
	u.setIsolation(isolationOnly)
	dir := t.TempDir()
	u.exportFilesMode(dir, true)
	for _, name := range []string{"wire-view.txt", "wire-view.json", "wire-view.dot", "wire-view.mmd"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "wire.json")); !os.IsNotExist(err) {
		t.Errorf("full export file should not be written by visible export")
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
	if len(js.Nodes) != 1 || js.Nodes[0].ID != "a" || len(js.Edges) != 0 {
		t.Errorf("visible export = %d nodes %d edges (%+v), want only node a", len(js.Nodes), len(js.Edges), js.Nodes)
	}
	if u.status == "" {
		t.Errorf("export visible should set a status message")
	}

	// Full export still writes the full graph with wire.* names.
	u.exportFilesMode(dir, false)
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
		t.Errorf("full export has %d nodes, want %d", len(full.Nodes), len(g.Nodes))
	}
	_ = model.GroupStorage
}
