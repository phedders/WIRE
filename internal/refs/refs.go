// Package refs resolves attribute values to referenced graph nodes so
// inspectors can turn references into clickable links.
package refs

import (
	"strings"

	"wire/internal/model"
)

func cleanValue(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "-" || strings.EqualFold(raw, "none") || strings.EqualFold(raw, "n/a") {
		return ""
	}
	if strings.ContainsAny(raw, "\n\r") {
		return ""
	}
	return raw
}

func singleToken(raw string) bool {
	return len(strings.Fields(raw)) == 1 && !strings.Contains(raw, ",")
}

func uniqueNode(g *model.Graph, self *model.Node, match func(*model.Node) bool) *model.Node {
	var found *model.Node
	for _, n := range g.Nodes {
		if n == nil || n.ID == self.ID || !match(n) {
			continue
		}
		if found != nil && found.ID != n.ID {
			return nil
		}
		found = n
	}
	return found
}

// ResolveAttr returns the graph node referenced by attr key/value on n, or nil
// when the value is not a single unambiguous reference.
func ResolveAttr(g *model.Graph, n *model.Node, key, value string) *model.Node {
	if g == nil || n == nil {
		return nil
	}
	raw := cleanValue(value)
	if raw == "" {
		return nil
	}
	key = strings.ToLower(strings.TrimSpace(key))
	if t := g.Node(raw); t != nil && t.ID != n.ID {
		return t
	}
	switch key {
	case "ppid", "parent_pid", "pid", "owner_pid", "main_pid":
		if isDigits(raw) {
			if t := g.Node("proc:" + raw); t != nil && t.ID != n.ID {
				return t
			}
		}
	case "systemd_unit", "unit_name", "activates", "triggered_by", "triggers":
		if singleToken(raw) {
			if t := g.Node("unit:" + strings.TrimSuffix(raw, ", ")); t != nil && t.ID != n.ID {
				return t
			}
		}
	case "service":
		if strings.HasSuffix(raw, ".service") {
			if t := g.Node("unit:" + raw); t != nil && t.ID != n.ID {
				return t
			}
		}
	case "unit":
		if strings.HasSuffix(raw, ".service") || strings.HasSuffix(raw, ".socket") ||
			strings.HasSuffix(raw, ".timer") || strings.HasSuffix(raw, ".target") ||
			strings.HasSuffix(raw, ".mount") || strings.HasSuffix(raw, ".path") ||
			strings.HasSuffix(raw, ".slice") || strings.HasSuffix(raw, ".scope") ||
			strings.HasSuffix(raw, ".swap") || strings.HasSuffix(raw, ".automount") ||
			strings.HasSuffix(raw, ".device") {
			if t := g.Node("unit:" + raw); t != nil && t.ID != n.ID {
				return t
			}
		}
	case "target":
		if t := g.Node(raw); t != nil && t.ID != n.ID {
			return t
		}
	case "vg":
		if t := g.Node("vg:" + raw); t != nil && t.ID != n.ID {
			return t
		}
	case "module", "driver":
		if t := uniqueNode(g, n, func(x *model.Node) bool {
			return x.Kind == "module" && (x.Label == raw || x.Attrs["module"] == raw)
		}); t != nil {
			return t
		}
	case "peer":
		if t := uniqueNode(g, n, func(x *model.Node) bool {
			return x.Group == model.GroupNetwork && (x.Label == raw || x.ID == raw || x.Attrs["peer"] == raw)
		}); t != nil {
			return t
		}
	case "netns":
		if t := uniqueNode(g, n, func(x *model.Node) bool {
			return x.Kind == "netns" && (x.Label == raw || x.Attrs["dev"] == raw)
		}); t != nil {
			return t
		}
	case "dev", "device", "path", "mountpoint", "where", "what",
		"location", "fragment_path", "backing_file", "source", "root", "exe", "sysfs":
		// Exact match against common node path/device attributes below.
	}
	// Generic exact reference matching across common identity/path attrs.
	if !singleToken(raw) && !strings.HasPrefix(raw, "/") {
		return nil
	}
	if t := uniqueNode(g, n, func(x *model.Node) bool {
		if x.ID == raw || x.Label == raw {
			return true
		}
		for _, k := range []string{"dev", "device", "path", "sysfs", "mountpoint", "where", "what", "unit", "fragment_path", "backing_file", "uuid", "partuuid", "wwid"} {
			if v := x.Attrs[k]; v != "" && v == raw {
				return true
			}
		}
		return false
	}); t != nil {
		return t
	}
	return nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
