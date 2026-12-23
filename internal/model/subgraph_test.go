package model

import "testing"

func TestSubgraphCopiesSelectionAndEdges(t *testing.T) {
	g := New()
	for _, id := range []string{"a", "b", "c"} {
		g.AddNode(&Node{ID: id, Kind: "disk", Group: GroupStorage, Label: id, Attrs: map[string]string{"k": id}})
	}
	g.AddEdge("a", "b", "ab", ClassData, "")
	g.AddEdge("b", "c", "bc", ClassData, "")
	g.AddEdge("a", "c", "ac", ClassData, "")
	g.Finalize()

	sub := g.Subgraph(map[string]bool{"a": true, "b": true})
	if len(sub.Nodes) != 2 || len(sub.Edges) != 1 || sub.Edges[0].Label != "ab" {
		t.Fatalf("subgraph nodes=%d edges=%d: %+v", len(sub.Nodes), len(sub.Edges), sub.Edges)
	}
	if sub.Node("a") == nil || sub.Node("c") != nil {
		t.Errorf("unexpected subgraph node membership")
	}
	// Copies are independent: editing subset attrs must not alter the source.
	sub.Node("a").Attrs["k"] = "changed"
	if g.Node("a").Attrs["k"] != "a" {
		t.Errorf("subgraph mutated original node attrs")
	}
	// Full allow-map keeps everything; nil allow also means all.
	if len(g.Subgraph(nil).Nodes) != 3 || len(g.Subgraph(nil).Edges) != 3 {
		t.Errorf("nil allow should copy all nodes/edges")
	}
}
