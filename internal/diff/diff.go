// Package diff compares two WIRE graph snapshots and reports added, removed and
// changed nodes and edges. It is used by `wire diff` to compare Git history
// commits.
package diff

import (
	"sort"
	"strings"

	"wire/internal/model"
)

// Snapshot describes one side of a comparison for reports and JSON output.
type Snapshot struct {
	Commit      string `json:"commit,omitempty"`
	Short       string `json:"short,omitempty"`
	Subject     string `json:"subject,omitempty"`
	Author      string `json:"author,omitempty"`
	Date        string `json:"date,omitempty"`
	GeneratedAt string `json:"generated_at,omitempty"`
	Hostname    string `json:"hostname,omitempty"`
	Kernel      string `json:"kernel,omitempty"`
	OS          string `json:"os,omitempty"`
	Generator   string `json:"generator,omitempty"`
	Nodes       int    `json:"nodes"`
	Edges       int    `json:"edges"`
}

// Change is one field-level difference on a node or edge.
type Change struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// NodeChange is a node present in both snapshots whose fields changed.
type NodeChange struct {
	ID      string      `json:"id"`
	Kind    string      `json:"kind"`
	Label   string      `json:"label"`
	Before  *model.Node `json:"before"`
	After   *model.Node `json:"after"`
	Changes []Change    `json:"changes"`
}

// EdgeChange is an edge present in both snapshots whose kind changed.
type EdgeChange struct {
	From    string      `json:"from"`
	To      string      `json:"to"`
	Label   string      `json:"label"`
	Class   string      `json:"class"`
	Kind    string      `json:"kind,omitempty"`
	Before  *model.Edge `json:"before"`
	After   *model.Edge `json:"after"`
	Changes []Change    `json:"changes"`
}

// NodeDiff groups node changes.
type NodeDiff struct {
	Added   []*model.Node `json:"added"`
	Removed []*model.Node `json:"removed"`
	Changed []NodeChange  `json:"changed"`
}

// EdgeDiff groups edge changes.
type EdgeDiff struct {
	Added   []*model.Edge `json:"added"`
	Removed []*model.Edge `json:"removed"`
	Changed []EdgeChange  `json:"changed"`
}

// Summary holds count totals for a comparison.
type Summary struct {
	NodesAdded   int `json:"nodes_added"`
	NodesRemoved int `json:"nodes_removed"`
	NodesChanged int `json:"nodes_changed"`
	EdgesAdded   int `json:"edges_added"`
	EdgesRemoved int `json:"edges_removed"`
	EdgesChanged int `json:"edges_changed"`
}

// Report is the complete machine-readable diff between two snapshots.
type Report struct {
	From    Snapshot `json:"from"`
	To      Snapshot `json:"to"`
	Summary Summary  `json:"summary"`
	Nodes   NodeDiff `json:"nodes"`
	Edges   EdgeDiff `json:"edges"`

	// Context graph lookups used by DOT/Mermaid renderers to draw unchanged
	// endpoints of changed edges. Unexported so JSON stays compact.
	fromNodes map[string]*model.Node
	toNodes   map[string]*model.Node
}

// NodeFor returns the node named by id from the side of the comparison the
// edge belongs to: added/changed edges use the newer snapshot, removed edges
// use the older snapshot, and unchanged context falls back to either side.
func (r Report) NodeFor(id string, fromSide bool) *model.Node {
	if fromSide {
		if n := r.fromNodes[id]; n != nil {
			return n
		}
		return r.toNodes[id]
	}
	if n := r.toNodes[id]; n != nil {
		return n
	}
	return r.fromNodes[id]
}

// Empty reports whether the snapshots have no differences.
func (r Report) Empty() bool {
	return len(r.Nodes.Added) == 0 && len(r.Nodes.Removed) == 0 && len(r.Nodes.Changed) == 0 &&
		len(r.Edges.Added) == 0 && len(r.Edges.Removed) == 0 && len(r.Edges.Changed) == 0
}

// Compare computes the differences between the graph in from and the graph in
// to. Both graphs may be nil (treated as empty). The output is sorted by ID and
// edge key for deterministic text/JSON rendering.
func Compare(fromMeta, toMeta Snapshot, from, to *model.Graph) Report {
	rep := Report{From: fromMeta, To: toMeta}
	if from != nil {
		rep.fromNodes = make(map[string]*model.Node, len(from.Nodes))
		for _, n := range from.Nodes {
			if n != nil {
				rep.fromNodes[n.ID] = n
			}
		}
	} else {
		rep.fromNodes = map[string]*model.Node{}
	}
	if to != nil {
		rep.toNodes = make(map[string]*model.Node, len(to.Nodes))
		for _, n := range to.Nodes {
			if n != nil {
				rep.toNodes[n.ID] = n
			}
		}
	} else {
		rep.toNodes = map[string]*model.Node{}
	}

	for id, n := range rep.toNodes {
		if _, ok := rep.fromNodes[id]; !ok {
			rep.Nodes.Added = append(rep.Nodes.Added, n)
		}
	}
	for id, n := range rep.fromNodes {
		if _, ok := rep.toNodes[id]; !ok {
			rep.Nodes.Removed = append(rep.Nodes.Removed, n)
		}
	}
	for id, a := range rep.fromNodes {
		b, ok := rep.toNodes[id]
		if !ok {
			continue
		}
		changes := compareNodes(a, b)
		if len(changes) > 0 {
			kind, label := b.Kind, b.Label
			if kind == "" {
				kind = a.Kind
			}
			if label == "" {
				label = a.Label
			}
			rep.Nodes.Changed = append(rep.Nodes.Changed, NodeChange{
				ID: id, Kind: kind, Label: label, Before: a, After: b, Changes: changes,
			})
		}
	}
	sort.Slice(rep.Nodes.Added, func(i, j int) bool { return rep.Nodes.Added[i].ID < rep.Nodes.Added[j].ID })
	sort.Slice(rep.Nodes.Removed, func(i, j int) bool { return rep.Nodes.Removed[i].ID < rep.Nodes.Removed[j].ID })
	sort.Slice(rep.Nodes.Changed, func(i, j int) bool { return rep.Nodes.Changed[i].ID < rep.Nodes.Changed[j].ID })

	fromEdges := edgeMap(from)
	toEdges := edgeMap(to)
	for key, e := range toEdges {
		if _, ok := fromEdges[key]; !ok {
			rep.Edges.Added = append(rep.Edges.Added, e)
		}
	}
	for key, e := range fromEdges {
		if _, ok := toEdges[key]; !ok {
			rep.Edges.Removed = append(rep.Edges.Removed, e)
		}
	}
	for key, a := range fromEdges {
		b, ok := toEdges[key]
		if !ok {
			continue
		}
		if a.Kind != b.Kind {
			rep.Edges.Changed = append(rep.Edges.Changed, EdgeChange{
				From: b.From, To: b.To, Label: b.Label, Class: b.Class, Kind: b.Kind,
				Before: a, After: b,
				Changes: []Change{{Field: "kind", From: a.Kind, To: b.Kind}},
			})
		}
	}
	sort.Slice(rep.Edges.Added, func(i, j int) bool { return edgeSortKey(rep.Edges.Added[i]) < edgeSortKey(rep.Edges.Added[j]) })
	sort.Slice(rep.Edges.Removed, func(i, j int) bool { return edgeSortKey(rep.Edges.Removed[i]) < edgeSortKey(rep.Edges.Removed[j]) })
	sort.Slice(rep.Edges.Changed, func(i, j int) bool {
		return edgeIdentity(rep.Edges.Changed[i].From, rep.Edges.Changed[i].To, rep.Edges.Changed[i].Class, rep.Edges.Changed[i].Label) <
			edgeIdentity(rep.Edges.Changed[j].From, rep.Edges.Changed[j].To, rep.Edges.Changed[j].Class, rep.Edges.Changed[j].Label)
	})
	rep.Summary = Summary{
		NodesAdded: len(rep.Nodes.Added), NodesRemoved: len(rep.Nodes.Removed), NodesChanged: len(rep.Nodes.Changed),
		EdgesAdded: len(rep.Edges.Added), EdgesRemoved: len(rep.Edges.Removed), EdgesChanged: len(rep.Edges.Changed),
	}
	// Capture graph counts in metadata even if the caller did not populate them.
	if rep.From.Nodes == 0 && len(rep.fromNodes) > 0 {
		rep.From.Nodes = len(rep.fromNodes)
	}
	if rep.To.Nodes == 0 && len(rep.toNodes) > 0 {
		rep.To.Nodes = len(rep.toNodes)
	}
	return rep
}

func compareNodes(a, b *model.Node) []Change {
	var changes []Change
	add := func(field, oldV, newV string) {
		if oldV != newV {
			changes = append(changes, Change{Field: field, From: oldV, To: newV})
		}
	}
	// Rank is derived from layout and intentionally excluded.
	add("kind", a.Kind, b.Kind)
	add("group", a.Group, b.Group)
	add("label", a.Label, b.Label)
	add("title", a.Title, b.Title)
	add("subtitle", a.Subtitle, b.Subtitle)
	add("status", a.Status, b.Status)
	keys := map[string]bool{}
	for k := range a.Attrs {
		keys[k] = true
	}
	for k := range b.Attrs {
		keys[k] = true
	}
	var sorted []string
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	for _, k := range sorted {
		add("attr."+k, a.Attrs[k], b.Attrs[k])
	}
	return changes
}

func edgeIdentity(from, to, class, label string) string {
	return from + "\x00" + to + "\x00" + class + "\x00" + label
}

func edgeSortKey(e *model.Edge) string {
	if e == nil {
		return ""
	}
	return edgeIdentity(e.From, e.To, e.Class, e.Label) + "\x00" + e.Kind
}

func edgeMap(g *model.Graph) map[string]*model.Edge {
	out := map[string]*model.Edge{}
	if g == nil {
		return out
	}
	for _, e := range g.Edges {
		if e == nil {
			continue
		}
		out[edgeIdentity(e.From, e.To, e.Class, e.Label)] = e
	}
	return out
}

// GroupCount summarises node changes for one subsystem group.
type GroupCount struct {
	Group   string
	Added   int
	Removed int
	Changed int
}

// GroupCounts returns per-group delta counts sorted by canonical group order,
// then group name. Only groups with changes are included.
func (r Report) GroupCounts() []GroupCount {
	by := map[string]*GroupCount{}
	get := func(group string) *GroupCount {
		if group == "" {
			group = "other"
		}
		if by[group] == nil {
			by[group] = &GroupCount{Group: group}
		}
		return by[group]
	}
	for _, n := range r.Nodes.Added {
		get(n.Group).Added++
	}
	for _, n := range r.Nodes.Removed {
		get(n.Group).Removed++
	}
	for _, c := range r.Nodes.Changed {
		get(nodeChangeGroup(c)).Changed++
	}
	out := make([]GroupCount, 0, len(by))
	for _, gc := range by {
		if gc.Added != 0 || gc.Removed != 0 || gc.Changed != 0 {
			out = append(out, *gc)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		gi, gj := groupIndex(out[i].Group), groupIndex(out[j].Group)
		if gi != gj {
			return gi < gj
		}
		return out[i].Group < out[j].Group
	})
	return out
}

func nodeChangeGroup(c NodeChange) string {
	if c.After != nil && c.After.Group != "" {
		return c.After.Group
	}
	if c.Before != nil && c.Before.Group != "" {
		return c.Before.Group
	}
	return "other"
}

func groupIndex(group string) int {
	for i, g := range model.GroupOrder {
		if g == group {
			return i
		}
	}
	return len(model.GroupOrder)
}

// EdgeKey returns the identity key used to match edges across snapshots.
func EdgeKey(e *model.Edge) string {
	if e == nil {
		return ""
	}
	return edgeIdentity(e.From, e.To, e.Class, e.Label)
}

// EdgeLabel returns a compact human readable edge description.
func EdgeLabel(e *model.Edge) string {
	if e == nil {
		return ""
	}
	parts := make([]string, 0, 3)
	parts = append(parts, e.Label)
	if e.Class != "" {
		parts = append(parts, e.Class)
	}
	if e.Kind != "" {
		parts = append(parts, e.Kind)
	}
	return strings.Join(parts, " | ")
}
