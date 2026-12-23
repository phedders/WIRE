package diff

import (
	"strings"
	"testing"

	"wire/internal/model"
)

func baseGraph() *model.Graph {
	g := model.New()
	g.AddNode(&model.Node{ID: "pci:1", Kind: "pci", Group: model.GroupHardware, Label: "0000:00:1f.2",
		Title: "SATA controller", Subtitle: "Intel", Status: "active", Rank: 1,
		Attrs: map[string]string{"driver": "ahci", "module": "ahci"}})
	g.AddNode(&model.Node{ID: "blk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda",
		Title: "/dev/sda", Subtitle: "1T", Status: "active", Rank: 2,
		Attrs: map[string]string{"size": "1T", "dev": "/dev/sda"}})
	g.AddNode(&model.Node{ID: "fs:old", Kind: "fs", Group: model.GroupFilesystem, Label: "oldfs",
		Title: "old filesystem", Subtitle: "ext4", Status: "active", Attrs: map[string]string{"fstype": "ext4"}})
	g.AddEdge("pci:1", "blk:sda", "drives", model.ClassData, "hardware")
	g.AddEdge("blk:sda", "fs:old", "filesystem", model.ClassData, "filesystem")
	g.AddEdge("alias:by-id", "blk:sda", "alias of", model.ClassInfo, "alias") // dangling endpoint intentionally ignored by diff
	g.Finalize()
	return g
}

func changedGraph() *model.Graph {
	g := model.New()
	g.AddNode(&model.Node{ID: "pci:1", Kind: "pci", Group: model.GroupHardware, Label: "0000:00:1f.2",
		Title: "SATA controller", Subtitle: "Intel", Status: "active", Rank: 7, // rank must be ignored
		Attrs: map[string]string{"driver": "ahci", "module": "ahci"}})
	g.AddNode(&model.Node{ID: "blk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda",
		Title: "/dev/sda", Subtitle: "2T", Status: "active", Rank: 3,
		Attrs: map[string]string{"size": "2T", "dev": "/dev/sda", "rotational": "0"}})
	g.AddNode(&model.Node{ID: "blk:sdb", Kind: "disk", Group: model.GroupStorage, Label: "sdb",
		Title: "/dev/sdb", Subtitle: "4T", Status: "available", Attrs: map[string]string{"size": "4T"}})
	g.AddNode(&model.Node{ID: "net:eth0", Kind: "netdev", Group: model.GroupNetwork, Label: "eth0",
		Title: "eth0", Subtitle: "up", Status: "up", Attrs: map[string]string{"mtu": "1500", "multiline": "one\ntwo"}})
	g.AddNode(&model.Node{ID: "proc:1", Kind: "process", Group: model.GroupProcesses, Label: "systemd",
		Attrs: map[string]string{"pid": "1"}})
	g.AddEdge("pci:1", "blk:sda", "drives", model.ClassData, "pci-drives") // kind changed
	g.AddEdge("blk:sda", "blk:sdb", "sibling", model.ClassData, "disk-link")
	g.AddEdge("net:eth0", "blk:sda", "uses", model.ClassData, "net-storage")
	g.Finalize()
	return g
}

func TestCompareAddedRemovedChanged(t *testing.T) {
	from := baseGraph()
	to := changedGraph()
	rep := Compare(Snapshot{Short: "aaa", Nodes: len(from.Nodes), Edges: len(from.Edges)}, Snapshot{Short: "bbb", Nodes: len(to.Nodes), Edges: len(to.Edges)}, from, to)
	if rep.Empty() {
		t.Fatal("expected non-empty diff")
	}
	if rep.Summary.NodesAdded != 3 || rep.Summary.NodesRemoved != 1 || rep.Summary.NodesChanged != 1 {
		t.Errorf("node summary = %+v", rep.Summary)
	}
	// Edge counts: model.AddEdge ignores edges with dangling endpoints, so
	// base has 2 edges and changed has 3 edges (2 added, 1 removed, 1 changed).
	if rep.Summary.EdgesAdded != 2 || rep.Summary.EdgesRemoved != 1 || rep.Summary.EdgesChanged != 1 {
		t.Errorf("edge summary = %+v", rep.Summary)
	}
	if len(rep.Nodes.Added) != 3 || rep.Nodes.Added[0].ID != "blk:sdb" || rep.Nodes.Added[1].ID != "net:eth0" || rep.Nodes.Added[2].ID != "proc:1" {
		t.Errorf("added = %+v", rep.Nodes.Added)
	}
	if len(rep.Nodes.Removed) != 1 || rep.Nodes.Removed[0].ID != "fs:old" {
		t.Errorf("removed = %+v", rep.Nodes.Removed)
	}
	if len(rep.Nodes.Changed) != 1 || rep.Nodes.Changed[0].ID != "blk:sda" {
		t.Fatalf("changed = %+v", rep.Nodes.Changed)
	}
	ch := rep.Nodes.Changed[0]
	fields := map[string]Change{}
	for _, c := range ch.Changes {
		fields[c.Field] = c
	}
	if _, ok := fields["kind"]; ok {
		t.Errorf("kind should not change: %+v", fields)
	}
	if _, ok := fields["rank"]; ok {
		t.Errorf("rank must be ignored in diffs")
	}
	if fields["subtitle"].From != "1T" || fields["subtitle"].To != "2T" {
		t.Errorf("subtitle change = %+v", fields["subtitle"])
	}
	if fields["attr.size"].From != "1T" || fields["attr.size"].To != "2T" {
		t.Errorf("attr.size change = %+v", fields["attr.size"])
	}
	if c, ok := fields["attr.rotational"]; !ok || c.From != "" || c.To != "0" {
		t.Errorf("added attr change = %+v (ok=%v)", c, ok)
	}
	// pci:1 kept identical fields (only rank changed) -> not in changed list.
	for _, c := range rep.Nodes.Changed {
		if c.ID == "pci:1" {
			t.Errorf("pci:1 should not be reported as changed when only rank differs")
		}
	}
	if len(rep.Edges.Added) != 2 || len(rep.Edges.Removed) != 1 || len(rep.Edges.Changed) != 1 {
		t.Fatalf("edge changes: +%d -%d ~%d", len(rep.Edges.Added), len(rep.Edges.Removed), len(rep.Edges.Changed))
	}
	ec := rep.Edges.Changed[0]
	if ec.From != "pci:1" || ec.To != "blk:sda" || ec.Changes[0].Field != "kind" || ec.Changes[0].From != "hardware" || ec.Changes[0].To != "pci-drives" {
		t.Errorf("edge changed = %+v", ec)
	}
	groups := rep.GroupCounts()
	got := map[string]GroupCount{}
	for _, gc := range groups {
		got[gc.Group] = gc
	}
	if got[model.GroupStorage] != (GroupCount{Group: model.GroupStorage, Added: 1, Changed: 1}) ||
		got[model.GroupNetwork].Added != 1 || got[model.GroupProcesses].Added != 1 ||
		got[model.GroupFilesystem].Removed != 1 {
		t.Errorf("group counts = %+v", groups)
	}
	// Context lookup works for unchanged endpoint nodes on added/changed edges.
	if n := rep.NodeFor("pci:1", false); n == nil || n.Label != "0000:00:1f.2" {
		t.Errorf("NodeFor(pci:1) = %+v", n)
	}
	if n := rep.NodeFor("fs:old", true); n == nil || n.Kind != "fs" {
		t.Errorf("NodeFor(fs:old, fromSide) = %+v", n)
	}
}

func TestCompareIdenticalAndNil(t *testing.T) {
	g := baseGraph()
	rep := Compare(Snapshot{}, Snapshot{}, g, g)
	if !rep.Empty() || rep.Summary != (Summary{}) || len(rep.GroupCounts()) != 0 {
		t.Errorf("identical compare = %+v", rep)
	}
	rep = Compare(Snapshot{}, Snapshot{}, nil, g)
	if rep.Summary.NodesAdded != len(g.Nodes) || rep.Summary.EdgesAdded != len(g.Edges) || rep.From.Nodes != 0 {
		t.Errorf("nil->graph summary = %+v fromnodes=%d", rep.Summary, rep.From.Nodes)
	}
	rep = Compare(Snapshot{}, Snapshot{}, g, nil)
	if rep.Summary.NodesRemoved != len(g.Nodes) || rep.Summary.EdgesRemoved != len(g.Edges) {
		t.Errorf("graph->nil summary = %+v", rep.Summary)
	}
	if EdgeKey(nil) != "" || EdgeLabel(nil) != "" {
		t.Errorf("nil edge helpers")
	}
	if label := EdgeLabel(&model.Edge{Label: "drives", Class: "data", Kind: "hardware"}); !strings.Contains(label, "drives") {
		t.Errorf("EdgeLabel = %q", label)
	}
}
