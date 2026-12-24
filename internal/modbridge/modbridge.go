// Package modbridge projects paths through hidden module nodes into direct
// synthetic edges between visible hardware/logical endpoints.
package modbridge

import (
	"sort"
	"strings"

	"wire/internal/model"
)

// Bridge is a path from one non-module node to another through one or more
// module nodes.
type Bridge struct {
	From    string
	To      string
	Modules []string
	Edge    *model.Edge
}

// Build finds non-module → module(s) → non-module paths along module-provides
// edges in the current edge orientation.
func Build(g *model.Graph) []Bridge {
	if g == nil {
		return nil
	}
	out := map[string][]*model.Edge{}
	for _, e := range g.Edges {
		if e.Kind == "module-provides" && e.Class == model.ClassData {
			out[e.From] = append(out[e.From], e)
		}
	}
	seen := map[string]bool{}
	var bridges []Bridge
	for _, start := range g.Nodes {
		if start.Kind == "module" {
			continue
		}
		var walk func(cur string, mods []string, pathSeen map[string]bool)
		walk = func(cur string, mods []string, pathSeen map[string]bool) {
			for _, e := range out[cur] {
				nxt := g.Node(e.To)
				if nxt == nil || pathSeen[nxt.ID] {
					continue
				}
				if nxt.Kind == "module" {
					pathSeen[nxt.ID] = true
					walk(nxt.ID, append(mods, nxt.ID), pathSeen)
					delete(pathSeen, nxt.ID)
					continue
				}
				if len(mods) == 0 || nxt.ID == start.ID {
					continue
				}
				key := start.ID + "\x00" + nxt.ID
				if seen[key] {
					continue
				}
				seen[key] = true
				names := make([]string, 0, len(mods))
				for _, id := range mods {
					if n := g.Node(id); n != nil {
						names = append(names, n.Label)
					}
				}
				label := "via " + strings.Join(names, " → ")
				edge := &model.Edge{
					From: start.ID, To: nxt.ID, Label: label,
					Class: model.ClassData, Kind: "module-bridge",
				}
				bridges = append(bridges, Bridge{
					From: start.ID, To: nxt.ID,
					Modules: append([]string(nil), mods...),
					Edge:    edge,
				})
			}
		}
		walk(start.ID, nil, map[string]bool{start.ID: true})
	}
	sort.SliceStable(bridges, func(i, j int) bool {
		a, b := bridges[i], bridges[j]
		if a.From != b.From {
			return a.From < b.From
		}
		if a.To != b.To {
			return a.To < b.To
		}
		return strings.Join(a.Modules, ",") < strings.Join(b.Modules, ",")
	})
	return bridges
}

// Active returns synthetic edges whose endpoints are visible and whose
// intermediate module nodes are all hidden.
func Active(g *model.Graph, visible func(id string) bool) []*model.Edge {
	if g == nil || visible == nil {
		return nil
	}
	var out []*model.Edge
	for _, b := range Build(g) {
		if !visible(b.From) || !visible(b.To) {
			continue
		}
		hidden := true
		for _, m := range b.Modules {
			if visible(m) {
				hidden = false
				break
			}
		}
		if hidden {
			out = append(out, b.Edge)
		}
	}
	return out
}
