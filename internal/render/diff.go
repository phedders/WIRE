package render

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"wire/internal/diff"
	"wire/internal/model"
)

const (
	diffAddedRGB   = "52;211;153"
	diffRemovedRGB = "248;113;113"
	diffChangedRGB = "251;191;36"
)

func diffValue(v string) string {
	if v == "" {
		return "(none)"
	}
	return v
}

func diffMetaLine(label string, m diff.Snapshot, p textPainter) string {
	commit := m.Short
	if commit == "" {
		commit = m.Commit
	}
	if commit == "" {
		commit = "-"
	}
	line := label + commit
	if m.Date != "" {
		line += "  " + m.Date
	}
	if m.Subject != "" {
		line += "  " + m.Subject
	}
	snap := joinNonEmpty(" · ", m.Hostname, m.GeneratedAt, fmt.Sprintf("%d objects / %d edges", m.Nodes, m.Edges))
	if snap != "" {
		line += "  (" + snap + ")"
	}
	return line
}

func diffNodeLine(marker, color string, n *model.Node, p textPainter) string {
	if n == nil {
		return ""
	}
	grp := n.Group
	if grp == "" {
		grp = model.GroupForKind(n.Kind)
	}
	title := joinNonEmpty(" · ", n.Title, n.Subtitle)
	line := p.fg(color, marker) + " " + p.fg(rgbString(grp), KindGlyph(n.Kind)) + " " + p.bold(n.Label) +
		"  " + p.dim("["+grp+"/"+n.Kind+"] "+n.ID)
	if title != "" {
		line += "  " + title
	}
	return line
}

func writeDiffChange(w func(string, ...any), p textPainter, ch diff.Change) {
	if strings.Contains(ch.From, "\n") || strings.Contains(ch.To, "\n") {
		w("    %s:\n", p.bold(ch.Field))
		write := func(label, val string) {
			w("      %s:\n", label)
			if val == "" {
				w("        (none)\n")
				return
			}
			for _, line := range strings.Split(val, "\n") {
				w("        %s\n", line)
			}
		}
		write("from", ch.From)
		write("to", ch.To)
		return
	}
	w("    %s: %s → %s\n", p.bold(ch.Field), diffValue(ch.From), diffValue(ch.To))
}

func diffEdgeLine(marker, color string, e *model.Edge, p textPainter) string {
	if e == nil {
		return ""
	}
	via := joinNonEmpty(" | ", e.Label, e.Class, e.Kind)
	return p.fg(color, marker) + " " + e.From + " " + p.dim("--["+via+"]-->") + " " + e.To
}

// DiffText renders a human-readable snapshot comparison.
func DiffText(rep diff.Report, opt TextOptions) string {
	p := textPainter{color: opt.Color}
	var sb strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&sb, format, args...) }
	title := "WIRE " + model.Version + " — snapshot diff"
	w("%s %s\n", p.fg(rgbString(model.GroupNetwork), "⬡"), p.bold(title))
	w("%s\n", p.dim(diffMetaLine("from: ", rep.From, p)))
	w("%s\n", p.dim(diffMetaLine("to:   ", rep.To, p)))

	s := rep.Summary
	groupBits := []string{}
	for _, gc := range rep.GroupCounts() {
		parts := []string{}
		if gc.Added > 0 {
			parts = append(parts, fmt.Sprintf("+%d", gc.Added))
		}
		if gc.Removed > 0 {
			parts = append(parts, fmt.Sprintf("-%d", gc.Removed))
		}
		if gc.Changed > 0 {
			parts = append(parts, fmt.Sprintf("~%d", gc.Changed))
		}
		groupBits = append(groupBits, gc.Group+" "+strings.Join(parts, " "))
	}
	summary := fmt.Sprintf("nodes +%d -%d ~%d  ·  edges +%d -%d ~%d",
		s.NodesAdded, s.NodesRemoved, s.NodesChanged,
		s.EdgesAdded, s.EdgesRemoved, s.EdgesChanged)
	if len(groupBits) > 0 {
		summary += "  ·  " + strings.Join(groupBits, " · ")
	}
	w("%s %s\n", p.bold("summary:"), summary)
	if rep.Empty() {
		w("\n%s\n", p.fg(diffAddedRGB, "No differences between the two snapshots."))
		return sb.String()
	}

	section := func(title, color string, count int) {
		if count == 0 {
			return
		}
		w("\n%s\n", p.bold(p.fg(color, fmt.Sprintf("━━ %s (%d) %s", title, count, strings.Repeat("━", 46)))))
	}

	section("NODES ADDED", diffAddedRGB, len(rep.Nodes.Added))
	for _, n := range rep.Nodes.Added {
		w("%s\n", diffNodeLine("+", diffAddedRGB, n, p))
	}
	section("NODES REMOVED", diffRemovedRGB, len(rep.Nodes.Removed))
	for _, n := range rep.Nodes.Removed {
		w("%s\n", diffNodeLine("-", diffRemovedRGB, n, p))
	}
	section("NODES CHANGED", diffChangedRGB, len(rep.Nodes.Changed))
	for _, c := range rep.Nodes.Changed {
		n := c.After
		if n == nil {
			n = c.Before
		}
		w("%s\n", diffNodeLine("~", diffChangedRGB, n, p))
		for _, ch := range c.Changes {
			writeDiffChange(w, p, ch)
		}
	}

	section("EDGES ADDED", diffAddedRGB, len(rep.Edges.Added))
	for _, e := range rep.Edges.Added {
		w("%s\n", diffEdgeLine("+", diffAddedRGB, e, p))
	}
	section("EDGES REMOVED", diffRemovedRGB, len(rep.Edges.Removed))
	for _, e := range rep.Edges.Removed {
		w("%s\n", diffEdgeLine("-", diffRemovedRGB, e, p))
	}
	section("EDGES CHANGED", diffChangedRGB, len(rep.Edges.Changed))
	for _, c := range rep.Edges.Changed {
		e := c.After
		if e == nil {
			e = c.Before
		}
		w("%s\n", diffEdgeLine("~", diffChangedRGB, e, p))
		for _, ch := range c.Changes {
			writeDiffChange(w, p, ch)
		}
	}
	return sb.String()
}

// DiffJSON renders the comparison as machine-readable JSON.
func DiffJSON(rep diff.Report) ([]byte, error) {
	b, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

type diffNodeKind int

const (
	diffCtx diffNodeKind = iota
	diffAdd
	diffDel
	diffMod
)

type diffNode struct {
	node *model.Node
	kind diffNodeKind
}

func diffNodes(rep diff.Report) map[string]*diffNode {
	nodes := map[string]*diffNode{}
	add := func(n *model.Node, kind diffNodeKind) {
		if n == nil || n.ID == "" {
			return
		}
		if old := nodes[n.ID]; old != nil {
			// A changed node wins over context; added/removed nodes are unique.
			if old.kind == diffCtx {
				old.kind = kind
				old.node = n
			}
			return
		}
		nodes[n.ID] = &diffNode{node: n, kind: kind}
	}
	for _, n := range rep.Nodes.Added {
		add(n, diffAdd)
	}
	for _, n := range rep.Nodes.Removed {
		add(n, diffDel)
	}
	for _, c := range rep.Nodes.Changed {
		n := c.After
		if n == nil {
			n = c.Before
		}
		add(n, diffMod)
	}
	for _, e := range rep.Edges.Added {
		add(rep.NodeFor(e.From, false), diffCtx)
		add(rep.NodeFor(e.To, false), diffCtx)
	}
	for _, e := range rep.Edges.Removed {
		add(rep.NodeFor(e.From, true), diffCtx)
		add(rep.NodeFor(e.To, true), diffCtx)
	}
	for _, c := range rep.Edges.Changed {
		add(rep.NodeFor(c.From, false), diffCtx)
		add(rep.NodeFor(c.To, false), diffCtx)
	}
	return nodes
}

func diffKindName(k diffNodeKind) string {
	switch k {
	case diffAdd:
		return "added"
	case diffDel:
		return "removed"
	case diffMod:
		return "changed"
	}
	return "context"
}

func diffKindColor(k diffNodeKind) (string, string) {
	switch k {
	case diffAdd:
		return "#34d399", "#10291f"
	case diffDel:
		return "#f87171", "#2b1518"
	case diffMod:
		return "#fbbf24", "#2b2412"
	}
	return "#64748b", "#151b2e"
}

// DiffDOT renders the changed nodes and edges as a Graphviz digraph.
func DiffDOT(rep diff.Report) string {
	var sb strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&sb, format, args...) }
	w("// WIRE %s — snapshot diff DOT output\n", model.Version)
	w("// Added = green, removed = red, changed = amber, context endpoints = grey.\n")
	w("digraph wire_diff {\n")
	w("  graph [rankdir=LR, bgcolor=\"#0b1020\", pad=0.35, nodesep=0.25, ranksep=0.85, splines=spline, overlap=false,\n")
	label := fmt.Sprintf("WIRE diff · %s → %s\n+%d nodes -%d nodes ~%d nodes · +%d edges -%d edges ~%d edges",
		shortOr(rep.From.Short, rep.From.Commit), shortOr(rep.To.Short, rep.To.Commit),
		rep.Summary.NodesAdded, rep.Summary.NodesRemoved, rep.Summary.NodesChanged,
		rep.Summary.EdgesAdded, rep.Summary.EdgesRemoved, rep.Summary.EdgesChanged)
	w("    fontname=\"DejaVu Sans\", fontsize=12, fontcolor=\"#cbd5e1\", labelloc=t, labeljust=l, label=%s];\n", strconv.Quote(label))
	w("  node [shape=box, style=\"rounded,filled\", fillcolor=\"#151b2e\", fontname=\"DejaVu Sans\", fontsize=10, fontcolor=\"#e2f0ff\", margin=\"0.10,0.07\", penwidth=1.6];\n")
	w("  edge [fontname=\"DejaVu Sans\", fontsize=8, arrowsize=0.65, penwidth=1.3];\n")
	nodes := diffNodes(rep)
	ids := make([]string, 0, len(nodes))
	for id := range nodes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		dn := nodes[id]
		n := dn.node
		edgeCol, fill := diffKindColor(dn.kind)
		sub := runeTruncate(n.Subtitle, 64)
		nlabel := n.Label
		if sub != "" {
			nlabel += "\n" + sub
		}
		tip := joinNonEmpty(" · ", n.Title, n.Kind, n.ID, "diff="+diffKindName(dn.kind))
		style := "rounded,filled"
		if dn.kind == diffCtx {
			style = "rounded,filled,dotted"
		}
		w("  %s [label=%s, tooltip=%s, class=%s, color=%s, fillcolor=%s, style=%s];\n",
			strconv.Quote(n.ID), strconv.Quote(nlabel), strconv.Quote(runeTruncate(tip, 240)),
			strconv.Quote("diff-"+diffKindName(dn.kind)), strconv.Quote(edgeCol), strconv.Quote(fill), strconv.Quote(style))
	}
	writeEdge := func(marker, col, style string, e *model.Edge, edgeClass string) {
		if e == nil {
			return
		}
		label := joinNonEmpty(" | ", e.Label, e.Class, e.Kind)
		if label != "" {
			label = marker + " " + label
		} else {
			label = marker
		}
		w("  %s -> %s [label=%s, class=%s, style=%s, color=%s, fontcolor=%s];\n",
			strconv.Quote(e.From), strconv.Quote(e.To), strconv.Quote(label),
			strconv.Quote(edgeClass), strconv.Quote(style), strconv.Quote(col), strconv.Quote(col))
	}
	for _, e := range rep.Edges.Added {
		writeEdge("+", "#34d399", "solid", e, "diff-edge-added")
	}
	for _, e := range rep.Edges.Removed {
		writeEdge("-", "#f87171", "dashed", e, "diff-edge-removed")
	}
	for _, c := range rep.Edges.Changed {
		writeEdge("~", "#fbbf24", "dashed", c.After, "diff-edge-changed")
	}
	w("}\n")
	return sb.String()
}

func shortOr(short, full string) string {
	if short != "" {
		return short
	}
	if len(full) > 8 {
		return full[:8]
	}
	if full == "" {
		return "-"
	}
	return full
}

// DiffMermaid renders the changed nodes and edges as a Mermaid flowchart.
func DiffMermaid(rep diff.Report) string {
	var sb strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&sb, format, args...) }
	w("%%%% WIRE %s — snapshot diff Mermaid output\n", model.Version)
	w("%%%% Added = green (+), removed = red (-), changed = amber (~), context endpoints = grey.\n")
	w("%%%%{init: {\"theme\": \"dark\", \"flowchart\": {\"curve\": \"basis\", \"nodeSpacing\": 28, \"rankSpacing\": 64, \"htmlLabels\": true, \"padding\": 8}}}}%%%%\n")
	w("flowchart LR\n")
	nodes := diffNodes(rep)
	ids := make([]string, 0, len(nodes))
	for id := range nodes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	mID := map[string]string{}
	for i, id := range ids {
		mID[id] = fmt.Sprintf("n%d", i)
		n := nodes[id].node
		label := "<b>" + mermaidEscape(runeTruncate(n.Label, 52)) + "</b>"
		if sub := runeTruncate(n.Subtitle, 58); sub != "" {
			label += "<br/><small>" + mermaidEscape(sub) + "</small>"
		}
		w("  %s[\"%s\"]\n", mID[id], label)
		w("  %%%% node %s = %s\n", mID[id], n.ID)
	}
	linkIdx := 0
	writeEdge := func(marker, col string, e *model.Edge, dotted bool) {
		if e == nil {
			return
		}
		from, to := mID[e.From], mID[e.To]
		if from == "" || to == "" {
			return
		}
		label := marker
		if via := joinNonEmpty(" | ", e.Label, e.Class, e.Kind); via != "" {
			label += " " + via
		}
		arrow := "-->"
		if dotted {
			arrow = "-.->"
		}
		w("  %s %s|%s| %s\n", from, arrow, mermaidEscape(runeTruncate(label, 48)), to)
		w("  linkStyle %d stroke:%s,stroke-width:2px;\n", linkIdx, col)
		linkIdx++
	}
	for _, e := range rep.Edges.Added {
		writeEdge("+", "#34d399", e, false)
	}
	for _, e := range rep.Edges.Removed {
		writeEdge("-", "#f87171", e, true)
	}
	for _, c := range rep.Edges.Changed {
		writeEdge("~", "#fbbf24", c.After, true)
	}
	w("  classDef diff_added fill:#10291f,stroke:#34d399,stroke-width:1.6px,color:#e2f0ff;\n")
	w("  classDef diff_removed fill:#2b1518,stroke:#f87171,stroke-width:1.6px,color:#e2f0ff;\n")
	w("  classDef diff_changed fill:#2b2412,stroke:#fbbf24,stroke-width:1.6px,color:#e2f0ff;\n")
	w("  classDef diff_context fill:#151b2e,stroke:#64748b,stroke-width:1.4px,stroke-dasharray:3 3,color:#cbd5e1;\n")
	for _, k := range []diffNodeKind{diffAdd, diffDel, diffMod, diffCtx} {
		var members []string
		for _, id := range ids {
			if nodes[id].kind == k {
				members = append(members, mID[id])
			}
		}
		if len(members) > 0 {
			w("  class %s diff_%s;\n", strings.Join(members, ","), diffKindName(k))
		}
	}
	return sb.String()
}
