// Package packages provides helper queries over OS package nodes: dependency
// package lists and clickable file-content paths resolved to their hosting
// mount nodes.
package packages

import (
	"sort"
	"strconv"
	"strings"

	"wire/internal/model"
)

// Content is one package file path plus the graph mount node that hosts it
// (nil when no mount matches).
type Content struct {
	Path   string
	Target *model.Node
}

// Contents returns the package file paths stored on node n.
func Contents(n *model.Node) []string {
	if n == nil || n.Attrs == nil {
		return nil
	}
	raw := strings.TrimSpace(n.Attrs["contents"])
	if raw == "" {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		out = append(out, line)
	}
	return out
}

// ContentsCount returns the total number of package contents recorded (before
// any display/storage cap), falling back to the stored list length.
func ContentsCount(n *model.Node) int {
	if n != nil && n.Attrs != nil {
		if v := strings.TrimSpace(n.Attrs["contents_count"]); v != "" {
			if x, err := strconv.Atoi(v); err == nil && x >= 0 {
				return x
			}
		}
	}
	return len(Contents(n))
}

// ContentsTruncated reports whether the stored contents list was capped.
func ContentsTruncated(n *model.Node) bool {
	return n != nil && n.Attrs != nil && n.Attrs["contents_truncated"] == "yes"
}

type mountPoint struct {
	mp   string
	node *model.Node
}

func mountPoints(g *model.Graph) []mountPoint {
	if g == nil {
		return nil
	}
	var out []mountPoint
	for _, n := range g.Nodes {
		if n == nil || n.Group != model.GroupFilesystem || n.Kind != "mount" {
			continue
		}
		mp := strings.TrimSpace(n.Attrs["mountpoint"])
		if mp == "" {
			mp = strings.TrimSpace(n.Label)
		}
		if mp == "" {
			continue
		}
		if mp != "/" {
			mp = strings.TrimRight(mp, "/")
		}
		out = append(out, mountPoint{mp: mp, node: n})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if len(out[i].mp) != len(out[j].mp) {
			return len(out[i].mp) > len(out[j].mp)
		}
		return out[i].node.ID < out[j].node.ID
	})
	return out
}

func mountForPath(path string, mounts []mountPoint) *model.Node {
	for _, m := range mounts {
		if m.mp == "/" {
			if strings.HasPrefix(path, "/") {
				return m.node
			}
			continue
		}
		if path == m.mp || strings.HasPrefix(path, m.mp+"/") {
			return m.node
		}
	}
	return nil
}

// ContentsForNode returns stored contents with each path resolved to the
// deepest matching mount node.
func ContentsForNode(g *model.Graph, n *model.Node) []Content {
	paths := Contents(n)
	if len(paths) == 0 {
		return nil
	}
	mounts := mountPoints(g)
	out := make([]Content, 0, len(paths))
	for _, p := range paths {
		out = append(out, Content{Path: p, Target: mountForPath(p, mounts)})
	}
	return out
}

// Dependencies returns the installed package nodes that node n depends on
// (incoming package-dep edges), sorted by label and id.
func Dependencies(g *model.Graph, n *model.Node) []*model.Node {
	if g == nil || n == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []*model.Node
	for _, e := range g.InEdges(n.ID) {
		if e == nil || e.Kind != "package-dep" {
			continue
		}
		dep := g.Node(e.From)
		if dep == nil || dep.ID == n.ID || seen[dep.ID] {
			continue
		}
		seen[dep.ID] = true
		out = append(out, dep)
	}
	if len(out) == 0 && n.Attrs != nil {
		// Fallback for hand-built snapshots that only carry the depends attr.
		for _, name := range strings.Split(n.Attrs["depends"], ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			var found *model.Node
			for _, cand := range g.Nodes {
				if cand == nil || cand.ID == n.ID || cand.Kind != "package" || cand.Label != name {
					continue
				}
				if n.Attrs["manager"] != "" && cand.Attrs["manager"] != n.Attrs["manager"] {
					continue
				}
				if found != nil && found.ID != cand.ID {
					found = nil
					break
				}
				found = cand
			}
			if found != nil && !seen[found.ID] {
				seen[found.ID] = true
				out = append(out, found)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if strings.ToLower(a.Label) != strings.ToLower(b.Label) {
			return strings.ToLower(a.Label) < strings.ToLower(b.Label)
		}
		return a.ID < b.ID
	})
	return out
}
