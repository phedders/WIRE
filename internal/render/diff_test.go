package render

import (
	"encoding/json"
	"strings"
	"testing"

	"wire/internal/diff"
	"wire/internal/model"
)

func diffTestReport() diff.Report {
	from := model.New()
	from.AddNode(&model.Node{ID: "a", Kind: "pci", Group: model.GroupHardware, Label: "a-pci", Attrs: map[string]string{"driver": "old", "stats": "x: 1\ny: 2"}})
	from.AddNode(&model.Node{ID: "b", Kind: "disk", Group: model.GroupStorage, Label: "sda", Subtitle: "1T", Attrs: map[string]string{"size": "1T"}})
	from.AddNode(&model.Node{ID: "gone", Kind: "fs", Group: model.GroupFilesystem, Label: "oldfs"})
	from.AddEdge("a", "b", "drives", model.ClassData, "hw")
	from.AddEdge("b", "gone", "filesystem", model.ClassData, "fs")
	from.Finalize()

	to := model.New()
	to.AddNode(&model.Node{ID: "a", Kind: "pci", Group: model.GroupHardware, Label: "a-pci", Attrs: map[string]string{"driver": "new", "stats": "x: 3\ny: 4"}})
	to.AddNode(&model.Node{ID: "b", Kind: "disk", Group: model.GroupStorage, Label: "sda", Subtitle: "2T", Attrs: map[string]string{"size": "2T"}})
	to.AddNode(&model.Node{ID: "new", Kind: "netdev", Group: model.GroupNetwork, Label: "eth0"})
	to.AddEdge("a", "b", "drives", model.ClassData, "pci-drives")
	to.AddEdge("b", "new", "feeds", model.ClassData, "link")
	to.Finalize()

	rep := diff.Compare(
		diff.Snapshot{Commit: "1111111111111111111111111111111111111111", Short: "1111111", Subject: "older snapshot", Date: "2026-12-20T10:00:00Z", Hostname: "host1", Nodes: len(from.Nodes), Edges: len(from.Edges)},
		diff.Snapshot{Commit: "2222222222222222222222222222222222222222", Short: "2222222", Subject: "newer snapshot", Date: "2026-12-21T10:00:00Z", Hostname: "host2", Nodes: len(to.Nodes), Edges: len(to.Edges)},
		from, to,
	)
	return rep
}

func TestDiffTextOutput(t *testing.T) {
	rep := diffTestReport()
	out := DiffText(rep, TextOptions{})
	for _, want := range []string{
		"snapshot diff", "from: 1111111", "to:   2222222", "older snapshot", "newer snapshot",
		"nodes +1 -1 ~2", "edges +1 -1 ~1",
		"NODES ADDED", "eth0", "NODES REMOVED", "oldfs", "NODES CHANGED", "attr.driver: old → new",
		"attr.stats:", "from:", "x: 1", "to:", "x: 3",
		"EDGES ADDED", "b --[feeds | data | link]--> new",
		"EDGES REMOVED", "b --[filesystem | data | fs]--> gone",
		"EDGES CHANGED", "kind: hw → pci-drives",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("diff text missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b[") {
		t.Errorf("plain diff text contains ANSI escapes")
	}
	col := DiffText(rep, TextOptions{Color: true})
	if !strings.Contains(col, "\x1b[") {
		t.Errorf("colored diff text missing ANSI escapes")
	}
	empty := DiffText(diff.Compare(diff.Snapshot{}, diff.Snapshot{}, model.New(), model.New()), TextOptions{})
	if !strings.Contains(empty, "No differences") {
		t.Errorf("empty diff text = %q", empty)
	}
}

func TestDiffJSONOutput(t *testing.T) {
	rep := diffTestReport()
	b, err := DiffJSON(rep)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		From    diff.Snapshot `json:"from"`
		To      diff.Snapshot `json:"to"`
		Summary diff.Summary  `json:"summary"`
		Nodes   struct {
			Added   []model.Node `json:"added"`
			Removed []model.Node `json:"removed"`
			Changed []struct {
				ID      string        `json:"id"`
				Changes []diff.Change `json:"changes"`
			} `json:"changed"`
		} `json:"nodes"`
		Edges struct {
			Added   []model.Edge `json:"added"`
			Removed []model.Edge `json:"removed"`
			Changed []struct {
				Changes []diff.Change `json:"changes"`
			} `json:"changed"`
		} `json:"edges"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("unmarshal diff JSON: %v", err)
	}
	if doc.From.Short != "1111111" || doc.To.Short != "2222222" || doc.Summary.NodesAdded != 1 || doc.Summary.NodesRemoved != 1 || doc.Summary.NodesChanged != 2 || doc.Summary.EdgesAdded != 1 || doc.Summary.EdgesRemoved != 1 || doc.Summary.EdgesChanged != 1 {
		t.Errorf("diff JSON header/summary = %+v / %+v / %+v", doc.From, doc.To, doc.Summary)
	}
	if len(doc.Nodes.Added) != 1 || len(doc.Nodes.Removed) != 1 || len(doc.Nodes.Changed) != 2 || len(doc.Edges.Added) != 1 || len(doc.Edges.Removed) != 1 || len(doc.Edges.Changed) != 1 {
		t.Errorf("diff JSON lists: nodes %d/%d/%d edges %d/%d/%d",
			len(doc.Nodes.Added), len(doc.Nodes.Removed), len(doc.Nodes.Changed),
			len(doc.Edges.Added), len(doc.Edges.Removed), len(doc.Edges.Changed))
	}
	if strings.Contains(string(b), "fromNodes") || strings.Contains(string(b), "toNodes") {
		t.Errorf("unexported context maps leaked into JSON")
	}
}

func TestDiffDOTAndMermaidOutput(t *testing.T) {
	rep := diffTestReport()
	dot := DiffDOT(rep)
	for _, want := range []string{"digraph wire_diff", "class=\"diff-added\"", "class=\"diff-removed\"", "class=\"diff-changed\"", "diff-edge-added", "diff-edge-removed", "diff-edge-changed", "eth0", "oldfs"} {
		if !strings.Contains(dot, want) {
			t.Errorf("diff DOT missing %q:\n%s", want, dot)
		}
	}
	if strings.Count(dot, "{") != strings.Count(dot, "}") {
		t.Errorf("diff DOT braces unbalanced")
	}
	mmd := DiffMermaid(rep)
	for _, want := range []string{"flowchart LR", "classDef diff_added", "classDef diff_removed", "classDef diff_changed", "linkStyle", "-->", "-.->", "eth0", "oldfs"} {
		if !strings.Contains(mmd, want) {
			t.Errorf("diff Mermaid missing %q:\n%s", want, mmd)
		}
	}
}
