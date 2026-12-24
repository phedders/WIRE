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

func isDerivedNode(n *model.Node) bool {
	if n == nil {
		return true
	}
	return n.Kind == "fd" || n.Kind == "alias"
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

func uniqueNodeKind(g *model.Graph, self *model.Node, kind string, match func(*model.Node) bool) *model.Node {
	return uniqueNode(g, self, func(n *model.Node) bool {
		return n.Kind == kind && match(n)
	})
}

func edgeTarget(g *model.Graph, n *model.Node, edgeKind string) *model.Node {
	var found *model.Node
	for _, e := range g.Edges {
		if e == nil || e.Kind != edgeKind {
			continue
		}
		var other string
		switch {
		case e.From == n.ID:
			other = e.To
		case e.To == n.ID:
			other = e.From
		default:
			continue
		}
		t := g.Node(other)
		if t == nil || t.ID == n.ID {
			continue
		}
		if found != nil && found.ID != t.ID {
			return nil
		}
		found = t
	}
	return found
}

func attrMatch(n *model.Node, keys []string, raw string) bool {
	if n == nil || n.Attrs == nil {
		return false
	}
	for _, k := range keys {
		if v := n.Attrs[k]; v != "" && v == raw {
			return true
		}
	}
	return false
}

func labelOrID(n *model.Node, raw string) bool {
	return n != nil && (n.ID == raw || n.Label == raw)
}

func unitRef(g *model.Graph, self *model.Node, raw string) *model.Node {
	if !singleToken(raw) {
		return nil
	}
	if t := g.Node("unit:" + raw); t != nil && t.ID != self.ID {
		return t
	}
	return nil
}

func moduleRef(g *model.Graph, self *model.Node, raw string) *model.Node {
	if !singleToken(raw) {
		return nil
	}
	return uniqueNode(g, self, func(n *model.Node) bool {
		return n.Kind == "module" && (n.Label == raw || n.Attrs["module"] == raw)
	})
}

func devicePathRef(g *model.Graph, self *model.Node, raw string) *model.Node {
	if strings.HasPrefix(raw, "/") {
		return uniqueNode(g, self, func(n *model.Node) bool {
			if isDerivedNode(n) {
				return false
			}
			switch n.Group {
			case model.GroupStorage, model.GroupHardware, model.GroupTTY, model.GroupVirtualization, model.GroupAudio:
			default:
				return false
			}
			return (n.Attrs != nil && n.Attrs["dev"] == raw) || n.Label == raw
		})
	}
	return nil
}

func mountRef(g *model.Graph, self *model.Node, raw string) *model.Node {
	if strings.Contains(raw, ",") {
		return nil
	}
	return uniqueNodeKind(g, self, "mount", func(n *model.Node) bool {
		return (n.Attrs != nil && n.Attrs["mountpoint"] == raw) || n.Label == raw
	})
}

func listeningUnitRef(g *model.Graph, self *model.Node, raw string) *model.Node {
	return uniqueNode(g, self, func(n *model.Node) bool {
		return n.Group == model.GroupServices && n.Kind == "socket" &&
			attrMatch(n, []string{"listen", "listen_stream", "listen_datagram", "listen_fifo", "listen_netlink", "listen_special"}, raw)
	})
}

func socketPathRef(g *model.Graph, self *model.Node, raw string) *model.Node {
	return uniqueNodeKind(g, self, "netsocket", func(n *model.Node) bool {
		return n.Attrs != nil && n.Attrs["path"] == raw
	})
}

func storageNameRef(g *model.Graph, self *model.Node, raw string) *model.Node {
	return uniqueNode(g, self, func(n *model.Node) bool {
		if isDerivedNode(n) || n.Group != model.GroupStorage {
			return false
		}
		if n.Label == raw || n.Attrs["kernel"] == raw || n.Attrs["dev_name"] == raw {
			return true
		}
		if dev := n.Attrs["dev"]; dev != "" && strings.TrimPrefix(dev, "/dev/") == raw {
			return true
		}
		return false
	})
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

	// Open-file descriptors carry denormalized mount/filesystem/device values.
	// Their owning graph edges are authoritative and avoid ambiguity with other
	// descriptors sharing the same mountpoint or backing device.
	if n.Kind == "fd" {
		switch key {
		case "mountpoint":
			if t := edgeTarget(g, n, "fd-mount"); t != nil {
				return t
			}
		case "filesystem":
			if t := edgeTarget(g, n, "fd-fs"); t != nil {
				return t
			}
		case "device":
			if t := edgeTarget(g, n, "fd-device"); t != nil {
				return t
			}
		}
	}

	switch key {
	case "ppid", "parent_pid", "pid", "owner_pid", "main_pid", "netlink_pid":
		if isDigits(raw) {
			if t := g.Node("proc:" + raw); t != nil && t.ID != n.ID {
				return t
			}
		}
		return nil
	case "systemd_unit", "unit_name", "activates", "triggered_by", "triggers",
		"service", "unit", "after", "before", "wants", "requires", "wanted_by",
		"required_by", "binds_to", "conflicts", "also", "part_of", "on_failure", "on_success":
		return unitRef(g, n, raw)
	case "target":
		if t := g.Node(raw); t != nil && t.ID != n.ID {
			return t
		}
		return unitRef(g, n, raw)
	case "vg":
		if t := g.Node("vg:" + raw); t != nil && t.ID != n.ID {
			return t
		}
		return uniqueNodeKind(g, n, "lvm-vg", func(x *model.Node) bool {
			return x.Label == raw || (x.Attrs != nil && x.Attrs["vg"] == raw)
		})
	case "module", "driver", "depends", "modules", "used_by":
		return moduleRef(g, n, raw)
	case "peer":
		return uniqueNode(g, n, func(x *model.Node) bool {
			return x.Group == model.GroupNetwork && (x.Label == raw || (x.Attrs != nil && x.Attrs["peer"] == raw))
		})
	case "master":
		return uniqueNodeKind(g, n, "netdev", func(x *model.Node) bool {
			return x.Label == raw || x.ID == "net:"+raw
		})
	case "netns":
		return uniqueNode(g, n, func(x *model.Node) bool {
			return x.Kind == "netns" && (x.Label == raw || (x.Attrs != nil && x.Attrs["dev"] == raw))
		})
	case "device", "dev":
		if t := devicePathRef(g, n, raw); t != nil {
			return t
		}
		if key == "dev" && strings.Contains(raw, ":") {
			return uniqueNode(g, n, func(x *model.Node) bool {
				if isDerivedNode(x) {
					return false
				}
				return x.Group == model.GroupFilesystem && x.Kind == "fs" && x.Attrs != nil && x.Attrs["dev"] == raw
			})
		}
		return nil
	case "device_node":
		return uniqueNodeKind(g, n, "chardev", func(x *model.Node) bool {
			return x.Attrs != nil && x.Attrs["major_minor"] == raw
		})
	case "filesystem":
		return uniqueNodeKind(g, n, "fs", func(x *model.Node) bool {
			return x.Label == raw || (x.Attrs != nil && x.Attrs["fstype"] == raw)
		})
	case "mountpoint", "mountpoints", "where", "automount_where":
		return mountRef(g, n, raw)
	case "listen":
		if t := socketPathRef(g, n, raw); t != nil {
			return t
		}
		return listeningUnitRef(g, n, raw)
	case "path":
		if t := listeningUnitRef(g, n, raw); t != nil {
			return t
		}
		if t := socketPathRef(g, n, raw); t != nil {
			return t
		}
	case "source", "filename", "what", "root":
		if strings.HasPrefix(raw, "/") {
			if t := mountRef(g, n, raw); t != nil {
				return t
			}
			if t := devicePathRef(g, n, raw); t != nil {
				return t
			}
		}
		return nil
	case "slaves", "pvs", "holders", "lvs", "members", "devices":
		return storageNameRef(g, n, raw)
	}

	// Generic exact reference matching across canonical identity/path attrs.
	// Skip derived nodes (FD rows and alias entries) because they repeat
	// denormalized values such as mountpoint/device and would make almost every
	// shared reference look ambiguous.
	if !singleToken(raw) && !strings.HasPrefix(raw, "/") {
		return nil
	}
	if isDigits(raw) {
		return nil
	}
	identityAttrs := []string{
		"dev", "device", "path", "sysfs", "mountpoint", "where", "what",
		"unit", "fragment_path", "backing_file", "uuid", "partuuid", "wwid",
		"kernel", "dev_name", "dm_name", "dm_uuid", "usb_name", "platform_name",
		"major_minor", "address", "listen", "listen_stream", "listen_datagram",
		"listen_fifo", "listen_netlink", "listen_special", "target", "module", "alias",
	}
	return uniqueNode(g, n, func(x *model.Node) bool {
		if isDerivedNode(x) {
			return false
		}
		if strings.HasPrefix(raw, "/") {
			return labelOrID(x, raw) || attrMatch(x, []string{"path", "mountpoint", "where", "what", "source", "listen", "listen_stream", "listen_datagram", "listen_fifo", "listen_special", "fragment_path", "backing_file", "dev"}, raw)
		}
		return labelOrID(x, raw) || attrMatch(x, identityAttrs, raw)
	})
}
