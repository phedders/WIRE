package render

import (
	"fmt"
	"strconv"
	"strings"

	"wire/internal/model"
)

func dotHex(group string) string {
	r, g, b := GroupColor(group)
	return fmt.Sprintf("#%02x%02x%02x", r, g, b)
}

func runeTruncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:n])
	}
	return string(r[:n-1]) + "…"
}

// DOT renders the graph as a Graphviz DOT digraph.
func DOT(g *model.Graph) string {
	var sb strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&sb, format, args...) }
	w("// WIRE %s — Graphviz DOT output\n", model.Version)
	w("// Direction: upstream -> downstream. Solid = data/logical flow; dashed = alias/info flow.\n")
	w("digraph wire {\n")
	w("  graph [rankdir=LR, bgcolor=\"#0b1020\", pad=0.35, nodesep=0.22, ranksep=0.85, splines=spline, overlap=false, newrank=true,\n")
	w("    fontname=\"DejaVu Sans\", fontsize=12, fontcolor=\"#cbd5e1\", labelloc=t, labeljust=l,\n")
	w("    label=%s];\n", strconv.Quote(fmt.Sprintf("WIRE · %s · %s · %d objects / %d flows\nSolid = data/logical flow (upstream → downstream)   Dashed pink = alias/info flow (alias → target)", g.Hostname, g.Kernel, len(g.Nodes), len(g.Edges))))
	w("  node [shape=box, style=\"rounded,filled\", fillcolor=\"#151b2e\", fontname=\"DejaVu Sans\", fontsize=10, fontcolor=\"#e2e8f0\", margin=\"0.10,0.07\", penwidth=1.5];\n")
	w("  edge [color=\"#64748b\", fontcolor=\"#94a3b8\", fontname=\"DejaVu Sans\", fontsize=8, arrowsize=0.65, penwidth=1.1];\n")
	for _, n := range g.Nodes {
		sub := runeTruncate(n.Subtitle, 64)
		label := n.Label
		if sub != "" {
			label += "\n" + sub
		}
		tooltip := n.Title
		if tooltip == "" {
			tooltip = n.Label
		}
		tooltip += " · " + n.Kind + " · id=" + n.ID
		if n.Status != "" {
			tooltip += " · status=" + n.Status
		}
		w("  %s [label=%s, tooltip=%s, class=%s, color=%s, penwidth=%.1f",
			strconv.Quote(n.ID), strconv.Quote(label), strconv.Quote(runeTruncate(tooltip, 240)), strconv.Quote(n.Group), strconv.Quote(dotHex(n.Group)), dotPenwidth(n))
		if n.Kind == "alias" {
			w(", style=\"rounded,dashed,filled\", fillcolor=\"#1c1630\"")
		} else if n.Status == "inactive" || n.Status == "down" || n.Status == "unbound" {
			w(", style=\"rounded,filled,dotted\"")
		}
		w("];\n")
	}
	for _, e := range g.Edges {
		attrs := []string{fmt.Sprintf("class=%s", strconv.Quote(e.Class))}
		label := e.Label
		if e.Class == model.ClassInfo {
			attrs = append(attrs, `style=dashed`, `color="#e879f9"`, `fontcolor="#f0abfc"`)
		} else {
			attrs = append(attrs, `style=solid`)
		}
		if label != "" {
			attrs = append(attrs, "label="+strconv.Quote(label))
		}
		if e.Kind != "" {
			attrs = append(attrs, "id="+strconv.Quote(e.From+"->"+e.To+":"+e.Kind))
		}
		w("  %s -> %s [%s];\n", strconv.Quote(e.From), strconv.Quote(e.To), strings.Join(attrs, ", "))
	}
	w("}\n")
	return sb.String()
}

func dotPenwidth(n *model.Node) float64 {
	if n.Kind == "alias" {
		return 1.0
	}
	return 1.6
}
