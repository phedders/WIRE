// Package subsystem models WIRE's subsystem zoom selector as a tree shaped
// like /sys plus /dev. Both the GUI and TUI build the same tree, counts and
// predicates; each front-end owns its own cursor/expansion state.
package subsystem

import (
	"sort"
	"strings"

	"wire/internal/model"
)

type Node struct {
	ID       string
	Name     string
	Path     string
	Match    func(*model.Node) bool
	Children []*Node
	Count    int
}

func matchKinds(kinds ...string) func(*model.Node) bool {
	set := map[string]bool{}
	for _, k := range kinds {
		set[k] = true
	}
	return func(n *model.Node) bool { return n != nil && set[n.Kind] }
}

func matchGroups(groups ...string) func(*model.Node) bool {
	set := map[string]bool{}
	for _, g := range groups {
		set[g] = true
	}
	return func(n *model.Node) bool { return n != nil && set[n.Group] }
}

func matchAny(children []*Node) func(*model.Node) bool {
	return func(n *model.Node) bool {
		for _, c := range children {
			if c.Match != nil && c.Match(n) {
				return true
			}
		}
		return false
	}
}

func leaf(id, name, path string, match func(*model.Node) bool) *Node {
	return &Node{ID: id, Name: name, Path: path, Match: match}
}

func parent(id, name, path string, children ...*Node) *Node {
	return &Node{
		ID: id, Name: name, Path: path,
		Match:    matchAny(children),
		Children: children,
	}
}

// Build builds the subsystem zoom tree modeled on /sys plus /dev.
// Counts are computed against g. IDs are stable path-like keys; Path is the
// display path shown in the zoom pill and status.
func Build(g *model.Graph) *Node {
	// /sys/bus
	bus := parent("sys/bus", "bus", "/sys/bus",
		leaf("sys/bus/pci", "pci", "/sys/bus/pci", matchKinds("pci")),
		leaf("sys/bus/usb", "usb", "/sys/bus/usb", matchKinds("usb")),
		leaf("sys/bus/platform", "platform", "/sys/bus/platform", matchKinds("platform")),
	)

	// /sys/class — one leaf per common class, plus an "other" bucket for
	// remaining hardware-class devices.
	handledClassKinds := map[string]bool{
		"pci": true, "usb": true, "platform": true, "chardev": true,
		"drm": true, "input": true, "hidraw": true, "leds": true, "hwmon": true,
		"power": true, "thermal": true, "rtc": true, "tpm": true, "watchdog": true,
		"bluetooth": true, "rfkill": true, "gpio": true, "i2c": true, "typec": true,
	}
	otherClass := func(n *model.Node) bool {
		return n != nil && n.Group == model.GroupHardware && !handledClassKinds[n.Kind]
	}
	class := parent("sys/class", "class", "/sys/class",
		leaf("sys/class/net", "net", "/sys/class/net", matchGroups(model.GroupNetwork)),
		leaf("sys/class/tty", "tty", "/sys/class/tty", matchGroups(model.GroupTTY)),
		leaf("sys/class/sound", "sound", "/sys/class/sound", matchGroups(model.GroupAudio)),
		leaf("sys/class/drm", "drm", "/sys/class/drm", matchKinds("drm")),
		leaf("sys/class/input", "input", "/sys/class/input", matchKinds("input")),
		leaf("sys/class/hidraw", "hidraw", "/sys/class/hidraw", matchKinds("hidraw")),
		leaf("sys/class/leds", "leds", "/sys/class/leds", matchKinds("leds")),
		leaf("sys/class/hwmon", "hwmon", "/sys/class/hwmon", matchKinds("hwmon")),
		leaf("sys/class/power_supply", "power_supply", "/sys/class/power_supply", matchKinds("power")),
		leaf("sys/class/thermal", "thermal", "/sys/class/thermal", matchKinds("thermal")),
		leaf("sys/class/rtc", "rtc", "/sys/class/rtc", matchKinds("rtc")),
		leaf("sys/class/tpm", "tpm", "/sys/class/tpm", matchKinds("tpm")),
		leaf("sys/class/watchdog", "watchdog", "/sys/class/watchdog", matchKinds("watchdog")),
		leaf("sys/class/bluetooth", "bluetooth", "/sys/class/bluetooth", matchKinds("bluetooth")),
		leaf("sys/class/rfkill", "rfkill", "/sys/class/rfkill", matchKinds("rfkill")),
		leaf("sys/class/gpio", "gpio", "/sys/class/gpio", matchKinds("gpio")),
		leaf("sys/class/i2c-dev", "i2c-dev", "/sys/class/i2c-dev", matchKinds("i2c")),
		leaf("sys/class/typec", "typec", "/sys/class/typec", matchKinds("typec")),
		leaf("sys/class/other", "other", "/sys/class/other", otherClass),
	)

	// /sys/block — storage stack leaves.
	block := parent("sys/block", "block", "/sys/block",
		leaf("sys/block/disks", "disks", "/sys/block/disks", matchKinds("disk")),
		leaf("sys/block/partitions", "partitions", "/sys/block/partitions", matchKinds("part")),
		leaf("sys/block/device-mapper", "device-mapper", "/sys/block/device-mapper", matchKinds("dm", "lv")),
		leaf("sys/block/lvm", "LVM", "/sys/block/lvm", matchKinds("lvm-pv", "lvm-vg")),
		leaf("sys/block/md", "MD RAID", "/sys/block/md", matchKinds("md")),
		leaf("sys/block/loop-zram", "loop / zram", "/sys/block/loop-zram", matchKinds("loop", "zram")),
	)

	// /sys/fs — WIRE's filesystem/mount/swap view.
	fs := parent("sys/fs", "fs", "/sys/fs",
		leaf("sys/fs/filesystems", "filesystems", "/sys/fs/filesystems", matchKinds("fs")),
		leaf("sys/fs/mounts", "mounts", "/sys/fs/mounts", matchKinds("mount")),
		leaf("sys/fs/swaps", "swaps", "/sys/fs/swaps", matchKinds("swap")),
	)

	// /sys/firmware — DMI/BIOS, EFI and boot chain.
	firmware := parent("sys/firmware", "firmware", "/sys/firmware",
		leaf("sys/firmware/dmi", "dmi", "/sys/firmware/dmi", matchKinds("bios", "system", "baseboard", "chassis")),
		leaf("sys/firmware/efi", "efi", "/sys/firmware/efi", matchKinds("boot", "efi-entry")),
		leaf("sys/firmware/boot", "boot", "/sys/firmware/boot", matchKinds("bootloader", "boot-entry", "kernel")),
	)

	module := leaf("sys/module", "module", "/sys/module", matchKinds("module"))

	sys := parent("sys", "/sys", "/sys", bus, class, block, fs, firmware, module)

	// /dev — character device nodes and naming aliases.
	dev := parent("dev", "/dev", "/dev",
		leaf("dev/char", "char", "/dev/char", matchKinds("chardev")),
		leaf("dev/aliases", "aliases", "/dev/aliases", matchKinds("alias")),
	)

	// virt — virtual machines and containers from libvirt / container engines.
	virt := parent("virt", "virt", "/virt",
		leaf("virt/vms", "vms", "/virt/vms", matchKinds("vm")),
		leaf("virt/containers", "containers", "/virt/containers", matchKinds("container")),
	)

	root := parent("all", "All systems", "/", sys, dev, virt)
	root.Match = func(*model.Node) bool { return true }
	if g != nil {
		root.computeCounts(g)
	}
	return root
}

func (t *Node) computeCounts(g *model.Graph) {
	t.Count = 0
	if t.Match != nil {
		for _, n := range g.Nodes {
			if t.Match(n) {
				t.Count++
			}
		}
	}
	for _, c := range t.Children {
		c.computeCounts(g)
	}
}

func Find(t *Node, id string) *Node {
	if t == nil {
		return nil
	}
	if t.ID == id {
		return t
	}
	for _, c := range t.Children {
		if got := Find(c, id); got != nil {
			return got
		}
	}
	return nil
}

func FindByPath(t *Node, spec string) *Node {
	spec = strings.TrimSpace(spec)
	if spec == "" || t == nil {
		return nil
	}
	if n := Find(t, spec); n != nil {
		return n
	}
	if !strings.HasPrefix(spec, "/") {
		spec = "/" + spec
	}
	var walk func(*Node) *Node
	walk = func(n *Node) *Node {
		if n.Path == spec {
			return n
		}
		for _, c := range n.Children {
			if got := walk(c); got != nil {
				return got
			}
		}
		return nil
	}
	return walk(t)
}

func FindParent(t *Node, id string) *Node {
	if t == nil {
		return nil
	}
	for _, c := range t.Children {
		if c.ID == id {
			return t
		}
		if got := FindParent(c, id); got != nil {
			return got
		}
	}
	return nil
}

// Row is one visible line of the flattened tree.
type Row struct {
	Node     *Node
	Depth    int
	Parent   *Node
	Expanded bool
}

// VisibleRows flattens the expanded parts of the tree.
func VisibleRows(root *Node, expanded map[string]bool) []Row {
	var rows []Row
	var walk func(n *Node, depth int, parent *Node)
	walk = func(n *Node, depth int, parent *Node) {
		open := len(n.Children) > 0 && expanded[n.ID]
		rows = append(rows, Row{Node: n, Depth: depth, Parent: parent, Expanded: open})
		if open {
			for _, c := range n.Children {
				walk(c, depth+1, n)
			}
		}
	}
	walk(root, 0, nil)
	return rows
}

// subsystemSet returns the allow-map for the active subsystem zoom, or nil

func ParentChain(root *Node, id string) []string {
	var chain []string
	for n := Find(root, id); n != nil; {
		chain = append(chain, n.ID)
		p := FindParent(root, n.ID)
		if p == nil {
			break
		}
		n = p
	}
	sort.Strings(chain)
	return chain
}

// drawSysMenu paints the subsystem zoom tree overlay and registers its hit
// regions (backdrop, row zoom, twisty expand/collapse).

// ExpandAll returns an expansion map with every branch open, used as the
// initial state for the tree selector.
func ExpandAll(root *Node) map[string]bool {
	expanded := map[string]bool{}
	var walk func(*Node)
	walk = func(n *Node) {
		if len(n.Children) > 0 {
			expanded[n.ID] = true
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	if root != nil {
		walk(root)
	}
	return expanded
}

// SetFor returns the allow-map of graph nodes matching n, or nil when n has no
// predicate.
func SetFor(g *model.Graph, n *Node) map[string]bool {
	if g == nil || n == nil || n.Match == nil {
		return nil
	}
	set := map[string]bool{}
	for _, node := range g.Nodes {
		if n.Match(node) {
			set[node.ID] = true
		}
	}
	return set
}

// FirstMatching returns the first node matching match in a preferred order
// (storage, filesystem, network, ...) so zooms land on an interesting object.
func FirstMatching(g *model.Graph, match func(*model.Node) bool) string {
	if match == nil || g == nil {
		return ""
	}
	order := []string{model.GroupStorage, model.GroupFilesystem, model.GroupNetwork, model.GroupSockets, model.GroupTTY, model.GroupAudio, model.GroupHardware, model.GroupBoot, model.GroupVirtualization, model.GroupOpenFiles, model.GroupModules, model.GroupNaming}
	for _, grp := range order {
		for _, n := range g.Nodes {
			if n.Group == grp && match(n) {
				return n.ID
			}
		}
	}
	for _, n := range g.Nodes {
		if match(n) {
			return n.ID
		}
	}
	return ""
}
