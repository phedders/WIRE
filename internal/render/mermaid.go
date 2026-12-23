package render

import (
	"fmt"
	"strings"

	"wire/internal/model"
)

func mermaidEscape(s string) string {
	// Escape HTML-significant characters, then turn newlines into <br/>.
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "<br/>")
	// Pipes terminate Mermaid edge labels.
	s = strings.ReplaceAll(s, "|", "&#124;")
	return s
}

// Mermaid renders the graph as a Mermaid flowchart (LR).
func Mermaid(g *model.Graph) string {
	var sb strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&sb, format, args...) }
	w("%%%% WIRE %s — Mermaid flowchart output\n", model.Version)
	w("%%%% Direction: upstream -> downstream. Solid = data/logical flow; dotted = alias/info flow.\n")
	w("%%%%{init: {\"theme\": \"dark\", \"flowchart\": {\"curve\": \"basis\", \"nodeSpacing\": 28, \"rankSpacing\": 64, \"htmlLabels\": true, \"padding\": 8}}}}%%%%\n")
	w("flowchart LR\n")
	ids := make(map[string]string, len(g.Nodes))
	for i, n := range g.Nodes {
		ids[n.ID] = fmt.Sprintf("n%d", i)
	}
	// Node declarations, grouped by class.
	for _, n := range g.Nodes {
		id := ids[n.ID]
		sub := runeTruncate(n.Subtitle, 58)
		label := "<b>" + mermaidEscape(runeTruncate(n.Label, 52)) + "</b>"
		if sub != "" {
			label += "<br/><small>" + mermaidEscape(sub) + "</small>"
		}
		w("  %s[\"%s\"]\n", id, label)
		w("  %%%% node %s = %s\n", id, n.ID)
	}
	// Edges.
	for _, e := range g.Edges {
		from, to := ids[e.From], ids[e.To]
		if from == "" || to == "" {
			continue
		}
		label := ""
		if e.Label != "" {
			label = "|" + mermaidEscape(runeTruncate(e.Label, 36)) + "|"
		}
		arrow := "-->"
		if e.Class == model.ClassInfo {
			arrow = "-.->"
		}
		w("  %s %s%s %s\n", from, arrow, label, to)
	}
	// Class definitions and assignments.
	for _, grp := range model.GroupOrder {
		w("  classDef %s fill:#151b2e,stroke:%s,stroke-width:1.5px,color:#e2e8f0;\n", grp, dotHex(grp))
	}
	for _, grp := range model.GroupOrder {
		var members []string
		for _, n := range g.Nodes {
			if n.Group == grp {
				members = append(members, ids[n.ID])
			}
		}
		if len(members) > 0 {
			w("  class %s %s;\n", strings.Join(members, ","), grp)
		}
	}
	return sb.String()
}
