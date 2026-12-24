// Package fds finds the open file-descriptor nodes relevant to a graph node.
package fds

import (
	"sort"
	"strconv"
	"strings"

	"wire/internal/model"
)

// ForNode returns open file-descriptor nodes directly owned by a process, or
// by the processes belonging to a systemd service/scope or container. Results
// are sorted by fd number, path and process id and de-duplicated.
func ForNode(g *model.Graph, n *model.Node) []*model.Node {
	if g == nil || n == nil {
		return nil
	}
	seen := map[string]bool{}
	seenProc := map[string]bool{}
	var out []*model.Node
	addFD := func(id string) {
		if seen[id] {
			return
		}
		fd := g.Node(id)
		if fd == nil || fd.Kind != "fd" {
			return
		}
		seen[id] = true
		out = append(out, fd)
	}
	var visitProc func(id string)
	visitProc = func(id string) {
		if id == "" || seenProc[id] {
			return
		}
		seenProc[id] = true
		for _, e := range g.OutEdges(id) {
			if e.Kind == "process-fd" {
				addFD(e.To)
			}
		}
		for _, e := range g.OutEdges(id) {
			if e.Kind == "process-tree" {
				visitProc(e.To)
			}
		}
	}
	switch n.Kind {
	case "process":
		visitProc(n.ID)
	case "service", "scope", "container":
		for _, e := range g.OutEdges(n.ID) {
			if e.Kind == "process-service" || e.Kind == "container-process" {
				visitProc(e.To)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		ai, _ := strconv.Atoi(a.Attrs["fd"])
		bi, _ := strconv.Atoi(b.Attrs["fd"])
		if a.Attrs["pid"] != b.Attrs["pid"] {
			pa, _ := strconv.Atoi(a.Attrs["pid"])
			pb, _ := strconv.Atoi(b.Attrs["pid"])
			if pa != pb {
				return pa < pb
			}
		}
		if a.Attrs["path"] != b.Attrs["path"] {
			return strings.ToLower(a.Attrs["path"]) < strings.ToLower(b.Attrs["path"])
		}
		if ai != bi {
			return ai < bi
		}
		return a.ID < b.ID
	})
	return out
}

// Summary returns the compact type · size · mountpoint · filesystem · device
// annotation used by the TUI/GUI inspector rows.
func Summary(n *model.Node) string {
	if n == nil || n.Attrs == nil {
		return ""
	}
	var parts []string
	for _, k := range []string{"type", "size", "mountpoint", "filesystem", "device"} {
		if v := strings.TrimSpace(n.Attrs[k]); v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, " · ")
}
