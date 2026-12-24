// Package model contains the graph data model shared by every WIRE front-end.
package model

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	FormatVersion = 1
)

// Version is the binary/report generator version. It defaults to the current
// release version and can be overridden at build time with
// -ldflags "-X wire/internal/model.Version=<version>".
var Version = "1.7.0"

// Node groups. A group is the primary visual/filter category of a node.
const (
	GroupHardware       = "hardware"
	GroupBoot           = "boot"
	GroupServices       = "services"
	GroupProcesses      = "processes"
	GroupOpenFiles      = "openfiles"
	GroupVirtualization = "virtualization"
	GroupStorage        = "storage"
	GroupNetwork        = "network"
	GroupSockets        = "sockets"
	GroupTTY            = "tty"
	GroupFilesystem     = "filesystem"
	GroupAudio          = "audio"
	GroupModules        = "modules"
	GroupPackages       = "packages"
	GroupNaming         = "naming"
)

// Edge classes.
const (
	ClassData = "data" // logical / physical data or capability flow
	ClassInfo = "info" // naming / alias / reference flow
)

// Flow lenses used by the interactive front-ends.
const (
	FlowAll  = "all"
	FlowData = "data"
	FlowInfo = "info"
)

// GroupOrder is the canonical order of groups in reports and toolbars.
var GroupOrder = []string{
	GroupHardware, GroupBoot, GroupServices, GroupProcesses, GroupOpenFiles, GroupVirtualization, GroupStorage, GroupNetwork, GroupSockets, GroupTTY,
	GroupFilesystem, GroupAudio, GroupModules, GroupPackages, GroupNaming,
}

// ViewOrder is the canonical order of single-view selectors/menus (All plus
// each group). It matches the TUI view tab order.
var ViewOrder = []string{
	GroupStorage, GroupNetwork, GroupTTY, GroupFilesystem, GroupAudio,
	GroupHardware, GroupModules, GroupNaming, GroupBoot, GroupServices,
	GroupProcesses, GroupVirtualization, GroupSockets, GroupOpenFiles, GroupPackages,
}

// GroupTitles maps group ids to human readable titles.
var GroupTitles = map[string]string{
	GroupHardware:       "Hardware",
	GroupBoot:           "Boot & BIOS",
	GroupServices:       "Services",
	GroupProcesses:      "Processes",
	GroupOpenFiles:      "Open Files",
	GroupVirtualization: "VMs & Containers",
	GroupStorage:        "Storage",
	GroupNetwork:        "Network",
	GroupSockets:        "Sockets",
	GroupTTY:            "TTY & Serial",
	GroupFilesystem:     "Filesystems",
	GroupAudio:          "Audio",
	GroupModules:        "Modules",
	GroupPackages:       "Packages",
	GroupNaming:         "Aliases",
}

// GroupForKind returns the default group for a node kind.
func GroupForKind(kind string) string {
	switch kind {
	case "pci", "usb", "platform", "chardev", "drm", "input", "hidraw", "video4linux", "i2c", "gpio", "leds", "hwmon", "power", "bluetooth", "rfkill", "watchdog", "rtc", "tpm", "accel", "mei", "bsg", "scsi-generic", "dma-heap", "ptp", "pps", "netdev-subsys":
		return GroupHardware
	case "bios", "system", "baseboard", "chassis", "boot", "kernel", "efi-entry", "bootloader", "boot-entry":
		return GroupBoot
	case "service", "socket", "timer", "mount-unit", "automount", "swap-unit", "target", "path-unit", "slice", "scope", "device-unit", "unit":
		return GroupServices
	case "process":
		return GroupProcesses
	case "fd":
		return GroupOpenFiles
	case "vm", "container":
		return GroupVirtualization
	case "disk", "part", "dm", "lv", "lvm-pv", "lvm-vg", "md", "loop", "zram", "bcache":
		return GroupStorage
	case "netdev", "address", "route", "veth-peer", "netns":
		return GroupNetwork
	case "netsocket":
		return GroupSockets
	case "tty":
		return GroupTTY
	case "fs", "mount", "swap":
		return GroupFilesystem
	case "alsa", "alsa-pcm", "pw-device", "pw-node", "pulse-node", "jack-port", "btdev":
		return GroupAudio
	case "module":
		return GroupModules
	case "package":
		return GroupPackages
	case "alias":
		return GroupNaming
	}
	return GroupHardware
}

// Node is one object in the flow map.
type Node struct {
	ID       string            `json:"id"`
	Kind     string            `json:"kind"`
	Group    string            `json:"group"`
	Label    string            `json:"label"`
	Title    string            `json:"title,omitempty"`
	Subtitle string            `json:"subtitle,omitempty"`
	Status   string            `json:"status,omitempty"`
	Rank     int               `json:"rank"`
	Attrs    map[string]string `json:"attrs,omitempty"`
}

// Edge is a directed flow between two nodes. Direction is upstream -> downstream.
type Edge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Label string `json:"label,omitempty"`
	Class string `json:"class"`
	Kind  string `json:"kind,omitempty"`
}

// Summary holds aggregate counts.
type Summary struct {
	Nodes       int            `json:"nodes"`
	Edges       int            `json:"edges"`
	DataEdges   int            `json:"data_edges"`
	InfoEdges   int            `json:"info_edges"`
	ByGroup     map[string]int `json:"by_group"`
	ByKind      map[string]int `json:"by_kind"`
	Warnings    int            `json:"warnings"`
	Root        bool           `json:"root"`
	CollectedIn string         `json:"collected_in,omitempty"`
}

// Graph is the complete snapshot produced by the collectors.
type Graph struct {
	FormatVersion int       `json:"format_version"`
	Generator     string    `json:"generator"`
	GeneratedAt   time.Time `json:"generated_at"`
	Hostname      string    `json:"hostname"`
	Kernel        string    `json:"kernel"`
	OS            string    `json:"os,omitempty"`
	UID           int       `json:"uid"`
	IsRoot        bool      `json:"is_root"`
	Nodes         []*Node   `json:"nodes"`
	Edges         []*Edge   `json:"edges"`
	Warnings      []string  `json:"warnings,omitempty"`
	Sources       []string  `json:"sources,omitempty"`
	Summary       Summary   `json:"summary"`

	nodeByID map[string]*Node
	outEdges map[string][]*Edge
	inEdges  map[string][]*Edge
	edgeSeen map[string]bool
}

// New creates an empty graph.
func New() *Graph {
	return &Graph{
		FormatVersion: FormatVersion,
		Generator:     "wire " + Version,
		GeneratedAt:   time.Now(),
		Nodes:         []*Node{},
		Edges:         []*Edge{},
		nodeByID:      map[string]*Node{},
		outEdges:      map[string][]*Edge{},
		inEdges:       map[string][]*Edge{},
		edgeSeen:      map[string]bool{},
	}
}

// Warn records a non-fatal collection warning.
func (g *Graph) Warn(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	for _, w := range g.Warnings {
		if w == msg {
			return
		}
	}
	g.Warnings = append(g.Warnings, msg)
}

// Source records a data source that was consulted.
func (g *Graph) Source(s string) {
	for _, x := range g.Sources {
		if x == s {
			return
		}
	}
	g.Sources = append(g.Sources, s)
}

// Node returns the node with the given id, or nil.
func (g *Graph) Node(id string) *Node {
	if g.nodeByID == nil {
		g.reindex()
	}
	return g.nodeByID[id]
}

// AddNode inserts a node. If a node with the same id already exists, missing
// fields are filled in and attributes are merged. It returns the stored node.
func (g *Graph) AddNode(n *Node) *Node {
	if n == nil || n.ID == "" {
		return nil
	}
	if g.nodeByID == nil {
		g.reindex()
	}
	if n.Group == "" {
		n.Group = GroupForKind(n.Kind)
	}
	if n.Attrs == nil {
		n.Attrs = map[string]string{}
	}
	if old, ok := g.nodeByID[n.ID]; ok {
		if old.Kind == "" {
			old.Kind = n.Kind
		}
		if old.Group == "" {
			old.Group = n.Group
		}
		if n.Label != "" {
			old.Label = n.Label
		}
		if n.Title != "" {
			old.Title = n.Title
		}
		if n.Subtitle != "" {
			old.Subtitle = n.Subtitle
		}
		if n.Status != "" {
			old.Status = n.Status
		}
		for k, v := range n.Attrs {
			if v != "" {
				old.Attrs[k] = v
			}
		}
		return old
	}
	g.nodeByID[n.ID] = n
	g.Nodes = append(g.Nodes, n)
	return n
}

// SetAttr sets an attribute on an existing node.
func (g *Graph) SetAttr(id, key, value string) {
	if n := g.Node(id); n != nil && value != "" {
		if n.Attrs == nil {
			n.Attrs = map[string]string{}
		}
		n.Attrs[key] = value
	}
}

// AddEdge inserts a directed edge if both endpoints exist and it is not a
// duplicate. Self loops are ignored.
func (g *Graph) AddEdge(from, to, label, class, kind string) bool {
	if from == "" || to == "" || from == to {
		return false
	}
	if g.nodeByID == nil {
		g.reindex()
	}
	if g.nodeByID[from] == nil || g.nodeByID[to] == nil {
		return false
	}
	if class == "" {
		class = ClassData
	}
	key := from + "\x00" + to + "\x00" + class + "\x00" + label
	if g.edgeSeen == nil {
		g.edgeSeen = map[string]bool{}
	}
	if g.edgeSeen[key] {
		return false
	}
	g.edgeSeen[key] = true
	e := &Edge{From: from, To: to, Label: label, Class: class, Kind: kind}
	g.Edges = append(g.Edges, e)
	g.outEdges[from] = append(g.outEdges[from], e)
	g.inEdges[to] = append(g.inEdges[to], e)
	return true
}

// Alias adds an informational alias node pointing at target.
// category is a short alias family such as "by-id", "by-path", "altname".
// ReverseEdges flips the direction of every edge of the given kind and
// rebuilds the adjacency indexes. It returns the number of reversed edges.
func (g *Graph) ReverseEdges(kind string) int {
	if kind == "" {
		return 0
	}
	n := 0
	for _, e := range g.Edges {
		if e.Kind == kind {
			e.From, e.To = e.To, e.From
			n++
		}
	}
	if n > 0 {
		g.reindex()
	}
	return n
}

// RemoveEdge removes matching edges (from -> to, optionally limited by kind)
// and rebuilds the adjacency indexes. It returns the number of removed edges.
func (g *Graph) RemoveEdge(from, to, kind string) int {
	if from == "" || to == "" {
		return 0
	}
	kept := make([]*Edge, 0, len(g.Edges))
	removed := 0
	for _, e := range g.Edges {
		if e.From == from && e.To == to && (kind == "" || e.Kind == kind) {
			removed++
			continue
		}
		kept = append(kept, e)
	}
	if removed > 0 {
		g.Edges = kept
		g.reindex()
	}
	return removed
}

func (g *Graph) Alias(id, label, title, category, target, detail string) *Node {
	n := g.AddNode(&Node{
		ID:       id,
		Kind:     "alias",
		Group:    GroupNaming,
		Label:    label,
		Title:    title,
		Subtitle: category,
		Attrs: map[string]string{
			"alias":    title,
			"category": category,
		},
	})
	if detail != "" {
		n.Attrs["detail"] = detail
	}
	g.AddEdge(id, target, "alias of", ClassInfo, "alias")
	return n
}

func (g *Graph) reindex() {
	g.nodeByID = make(map[string]*Node, len(g.Nodes))
	g.outEdges = make(map[string][]*Edge, len(g.Nodes))
	g.inEdges = make(map[string][]*Edge, len(g.Nodes))
	g.edgeSeen = make(map[string]bool, len(g.Edges))
	for _, n := range g.Nodes {
		g.nodeByID[n.ID] = n
	}
	for _, e := range g.Edges {
		g.outEdges[e.From] = append(g.outEdges[e.From], e)
		g.inEdges[e.To] = append(g.inEdges[e.To], e)
		g.edgeSeen[e.From+"\x00"+e.To+"\x00"+e.Class+"\x00"+e.Label] = true
	}
}

// Subgraph returns a new finalized graph containing only the allowed nodes
// and the edges whose endpoints are both allowed. It is used by export-visible
// view actions; node/edge records are copied so sorting the subset never
// mutates the live graph.
func (g *Graph) Subgraph(allow map[string]bool) *Graph {
	out := &Graph{
		FormatVersion: g.FormatVersion,
		Generator:     g.Generator,
		GeneratedAt:   g.GeneratedAt,
		Hostname:      g.Hostname,
		Kernel:        g.Kernel,
		OS:            g.OS,
		UID:           g.UID,
		IsRoot:        g.IsRoot,
		Summary:       g.Summary,
	}
	out.Warnings = append([]string(nil), g.Warnings...)
	out.Sources = append([]string(nil), g.Sources...)
	for _, n := range g.Nodes {
		if allow != nil && !allow[n.ID] {
			continue
		}
		cp := *n
		if n.Attrs != nil {
			cp.Attrs = make(map[string]string, len(n.Attrs))
			for k, v := range n.Attrs {
				cp.Attrs[k] = v
			}
		}
		out.Nodes = append(out.Nodes, &cp)
	}
	for _, e := range g.Edges {
		if allow != nil && (!allow[e.From] || !allow[e.To]) {
			continue
		}
		cp := *e
		out.Edges = append(out.Edges, &cp)
	}
	out.Finalize()
	return out
}

// Finalize sorts the graph, rebuilds indexes and computes the summary.
func (g *Graph) Finalize() {
	sort.SliceStable(g.Nodes, func(i, j int) bool {
		a, b := g.Nodes[i], g.Nodes[j]
		if a.Group != b.Group {
			return groupIndex(a.Group) < groupIndex(b.Group)
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.ID < b.ID
	})
	sort.SliceStable(g.Edges, func(i, j int) bool {
		a, b := g.Edges[i], g.Edges[j]
		if a.From != b.From {
			return a.From < b.From
		}
		if a.To != b.To {
			return a.To < b.To
		}
		if a.Class != b.Class {
			return a.Class < b.Class
		}
		return a.Label < b.Label
	})
	g.reindex()
	s := Summary{
		Nodes:    len(g.Nodes),
		Edges:    len(g.Edges),
		ByGroup:  map[string]int{},
		ByKind:   map[string]int{},
		Warnings: len(g.Warnings),
		Root:     g.IsRoot,
	}
	for _, n := range g.Nodes {
		s.ByGroup[n.Group]++
		s.ByKind[n.Kind]++
	}
	for _, e := range g.Edges {
		if e.Class == ClassInfo {
			s.InfoEdges++
		} else {
			s.DataEdges++
		}
	}
	g.Summary = s
}

func groupIndex(g string) int {
	for i, x := range GroupOrder {
		if x == g {
			return i
		}
	}
	return len(GroupOrder)
}

// GroupIndex exposes the canonical group order.
func GroupIndex(g string) int { return groupIndex(g) }

// OutEdges returns outgoing edges of a node.
func (g *Graph) OutEdges(id string) []*Edge {
	if g.outEdges == nil {
		g.reindex()
	}
	return g.outEdges[id]
}

// InEdges returns incoming edges of a node.
func (g *Graph) InEdges(id string) []*Edge {
	if g.inEdges == nil {
		g.reindex()
	}
	return g.inEdges[id]
}

// Neighbor is a node reached by following one edge in a flow direction.
type Neighbor struct {
	Node *Node
	Edge *Edge
}

// FlowMatch reports whether an edge belongs to the selected flow lens.
func FlowMatch(e *Edge, flow string) bool {
	switch flow {
	case FlowData:
		return e.Class == ClassData
	case FlowInfo:
		return e.Class == ClassInfo
	default:
		return true
	}
}

// Upstream returns the nodes that feed into id (incoming edges).
func (g *Graph) Upstream(id, flow string) []Neighbor {
	var out []Neighbor
	for _, e := range g.InEdges(id) {
		if !FlowMatch(e, flow) {
			continue
		}
		if n := g.Node(e.From); n != nil {
			out = append(out, Neighbor{Node: n, Edge: e})
		}
	}
	sortNeighbors(out)
	return out
}

// Downstream returns the nodes fed by id (outgoing edges).
func (g *Graph) Downstream(id, flow string) []Neighbor {
	var out []Neighbor
	for _, e := range g.OutEdges(id) {
		if !FlowMatch(e, flow) {
			continue
		}
		if n := g.Node(e.To); n != nil {
			out = append(out, Neighbor{Node: n, Edge: e})
		}
	}
	sortNeighbors(out)
	return out
}

func sortNeighbors(ns []Neighbor) {
	sort.SliceStable(ns, func(i, j int) bool {
		a, b := ns[i].Node, ns[j].Node
		if a.Group != b.Group {
			return groupIndex(a.Group) < groupIndex(b.Group)
		}
		if a.Label != b.Label {
			return strings.ToLower(a.Label) < strings.ToLower(b.Label)
		}
		return a.ID < b.ID
	})
}

// NeighborCounts returns the number of upstream and downstream neighbours in a
// flow lens.
func (g *Graph) NeighborCounts(id, flow string) (up, down int) {
	for _, e := range g.InEdges(id) {
		if FlowMatch(e, flow) {
			up++
		}
	}
	for _, e := range g.OutEdges(id) {
		if FlowMatch(e, flow) {
			down++
		}
	}
	return
}

// Match reports whether a node matches a free-form query. Matching is
// case-insensitive and checks ids, labels, titles, kinds, groups and attrs.
func (n *Node) Match(q string) bool {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return true
	}
	hay := []string{n.ID, n.Kind, n.Group, n.Label, n.Title, n.Subtitle, n.Status}
	for k, v := range n.Attrs {
		hay = append(hay, k, v)
	}
	for _, h := range hay {
		if strings.Contains(strings.ToLower(h), q) {
			return true
		}
	}
	return false
}

// Search returns nodes matching q, best matches first.
func (g *Graph) Search(q string) []*Node {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return nil
	}
	type scored struct {
		n *Node
		s int
	}
	var hits []scored
	for _, n := range g.Nodes {
		if !n.Match(q) {
			continue
		}
		score := 1
		l := strings.ToLower(n.Label)
		switch {
		case l == q || strings.ToLower(n.ID) == q:
			score = 100
		case strings.HasPrefix(l, q):
			score = 60
		case strings.Contains(l, q):
			score = 40
		case strings.Contains(strings.ToLower(n.Title), q):
			score = 25
		}
		hits = append(hits, scored{n, score})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].s != hits[j].s {
			return hits[i].s > hits[j].s
		}
		return hits[i].n.ID < hits[j].n.ID
	})
	out := make([]*Node, len(hits))
	for i, h := range hits {
		out[i] = h.n
	}
	return out
}

// SortedAttrKeys returns attribute keys in a stable, curated order.
func (n *Node) SortedAttrKeys() []string {
	keys := make([]string, 0, len(n.Attrs))
	for k := range n.Attrs {
		keys = append(keys, k)
	}
	priority := map[string]int{
		"type": 1, "state": 2, "status": 3, "size": 4, "model": 5, "vendor": 6,
		"serial": 7, "uuid": 8, "label": 9, "fstype": 10, "fsver": 11,
		"mountpoint": 12, "mountpoints": 12, "device": 13, "dev": 14,
		"driver": 15, "module": 16, "mac": 17, "addresses": 18,
		"master": 19, "slaves": 20, "path": 21, "sysfs": 22,
	}
	rank := func(k string) int {
		if p, ok := priority[k]; ok {
			return p
		}
		return 100
	}
	sort.Slice(keys, func(i, j int) bool {
		ri, rj := rank(keys[i]), rank(keys[j])
		if ri != rj {
			return ri < rj
		}
		return keys[i] < keys[j]
	})
	return keys
}

// AttrDisplayName returns a human friendly label for an attribute key.
func AttrDisplayName(k string) string {
	names := map[string]string{
		"id": "ID", "uuid": "UUID", "fsver": "FS version", "fstype": "Filesystem",
		"mountpoint": "Mountpoint", "mountpoints": "Mountpoints", "dev": "Device node",
		"sysfs": "Sysfs path", "hwpath": "Hardware path", "mac": "MAC address",
		"altnames": "Alternate names", "addresses": "Addresses", "routes": "Routes",
		"default_routes": "Default routes", "master": "Master", "slaves": "Slaves",
		"holders": "Holders", "size": "Size", "model": "Model", "serial": "Serial",
		"vendor": "Vendor", "driver": "Driver", "module": "Module", "wwid": "WWID",
		"partuuid": "Partition UUID", "partlabel": "Partition label", "partn": "Partition #",
		"diskseq": "Disk sequence", "dm_name": "DM name", "dm_uuid": "DM UUID",
		"dm_type": "DM type", "vg": "Volume group", "lv": "Logical volume",
		"pv_uuid": "PV UUID", "members": "Members", "member_index": "Member index",
		"member_uuid": "Member UUID", "data_allowed": "Data allowed", "durability": "Durability",
		"bucket_size": "Bucket size", "nbuckets": "Buckets", "bcachefs_state": "bcachefs state",
		"ifindex": "ifindex", "operstate": "Operstate", "carrier": "Carrier", "mtu": "MTU",
		"kind": "Kind", "ifalias": "Interface alias", "peer": "Peer", "netns": "Net namespace",
		"speed": "Speed", "duplex": "Duplex", "phys_port_name": "Physical port",
		"phys_switch_id": "Switch ID", "parent_bus": "Parent bus", "parent_dev": "Parent device",
		"port": "I/O port", "irq": "IRQ", "uartclk": "UART clock", "line": "Line",
		"tty_type": "UART type", "category": "Category", "alias": "Alias", "target": "Target",
		"detail": "Detail", "users": "Users", "active": "Active", "pulse_index": "PulseAudio index",
		"pulse_state": "PulseAudio state", "pulse_default": "PulseAudio default",
		"pulse_volume": "PulseAudio volume", "pw_id": "PipeWire id", "media_class": "Media class",
		"node_name": "Node name", "description": "Description", "ports": "Ports",
		"links": "Links", "device_id": "PipeWire device id", "client": "Client",
		"api_alsa_card": "ALSA card", "api_alsa_pcm": "ALSA PCM", "bus": "Bus",
		"depends": "Depends on", "refcount": "Refcount", "module_size": "Module size",
		"address": "Address", "filename": "Filename", "holders_of": "Holders of",
		"used_by": "Used by", "provides": "Provides to", "requires": "Requires",
		"major": "Major", "minor": "Minor", "class": "Class", "subsystem": "Subsystem",
		"mount_id": "Mount ID", "parent_id": "Parent mount ID", "root": "Root",
		"options": "Options", "source": "Source", "propagation": "Propagation",
		"bios_vendor": "BIOS vendor", "bios_version": "BIOS version", "bios_date": "BIOS date",
		"board_vendor": "Board vendor", "board_name": "Board name", "product_name": "Product name",
		"sys_vendor": "System vendor", "chassis_type": "Chassis type", "release_date": "Release date",
		"bios_revision": "BIOS revision", "firmware_revision": "Firmware revision", "rom_size": "ROM size",
		"smbios_version": "SMBIOS version", "access": "Access", "dmi_source": "DMI source",
		"provider": "Provider", "boot_mode": "Boot mode", "secure_boot": "Secure Boot", "setup_mode": "Setup mode",
		"platform_size": "Firmware bitness", "fw_vendor": "Firmware vendor", "boot_order": "Boot order",
		"boot_current": "Current boot entry", "boot_timeout": "Boot timeout", "boot_number": "Boot number",
		"current": "Current", "device_path": "Device path", "partition_uuid": "Partition UUID",
		"loader": "Loader", "default": "Default", "recovery": "Recovery", "entry_index": "Entry index",
		"config": "Config", "entries": "Entries", "cmdline": "Kernel command line", "initrd": "Initrd",
		"boot_image": "Boot image", "kernel_image": "Kernel image", "root_spec": "Root specification",
		"rootfstype": "Root filesystem type", "parameters": "Parameters", "firmware": "Firmware",
		"bootloader": "Bootloader", "runtime_size": "Runtime size", "address_range": "Address",
		"shared": "Shared", "fs_id": "Filesystem ID", "swap_type": "Swap type",
		"used": "Used", "priority": "Priority", "fstab": "fstab", "fstab_options": "fstab options",
		"pid": "PID", "ppid": "Parent PID", "comm": "Command name", "command": "Command line",
		"exe": "Executable", "user": "User", "uid": "UID", "gid": "GID", "state": "State",
		"state_code": "State code", "threads": "Threads", "memory": "Memory (RSS)",
		"cgroup": "Cgroup", "systemd_unit": "Systemd unit", "main_pid": "Main PID",
		"control_group": "Control group", "process_count": "Processes",
		"runtime": "Runtime", "container_id": "Container ID", "vm_uuid": "VM UUID",
		"image": "Image", "disks": "Disks", "interfaces": "Interfaces",
		"networks": "Networks", "vcpus": "vCPUs", "arch": "Architecture",
		"os_type": "OS type", "autostart": "Autostart", "persistent": "Persistent",
		"domain_type": "Domain type", "project": "Project", "profiles": "Profiles",
		"ephemeral": "Ephemeral", "ipv4": "IPv4", "ipv6": "IPv6",
		"created": "Created", "created_at": "Created",
		"mounts": "Mounts", "pod": "Pod", "pod_name": "Pod name",
		"memory_usage": "Memory usage", "processes": "Processes",
		"unit": "Systemd unit", "unit_type": "Unit type", "fragment_path": "Fragment path", "load_state": "Load state", "active_state": "Active state", "sub_state": "Sub state", "unit_file_state": "Unit file state", "exec_start": "ExecStart", "exec_start_pre": "ExecStartPre", "exec_start_post": "ExecStartPost", "exec_stop": "ExecStop", "exec_reload": "ExecReload", "service_type": "Service type", "restart": "Restart policy", "working_directory": "Working directory", "remain_after_exit": "Remain after exit", "runtime_max": "Runtime max", "watchdog_sec": "Watchdog", "environment": "Environment", "listen": "Listen", "listen_stream": "ListenStream", "listen_datagram": "ListenDatagram", "listen_sequential": "ListenSequentialPacket", "listen_fifo": "ListenFIFO", "listen_special": "ListenSpecial", "listen_message_queue": "ListenMessageQueue", "listen_netlink": "ListenNetlink", "listen_usb": "ListenUSBFunction", "accept": "Accept", "bind_ipv6_only": "BindIPv6Only", "backlog": "Backlog", "socket_mode": "Socket mode", "directory_mode": "Directory mode", "reuse_port": "ReusePort", "free_bind": "FreeBind", "transparent": "Transparent", "broadcast": "Broadcast", "pass_credentials": "PassCredentials", "pass_security": "PassSecurity", "max_connections": "Max connections", "max_connections_per_source": "Max connections per source", "keep_alive": "KeepAlive", "no_delay": "NoDelay", "defer_accept_sec": "DeferAcceptSec", "receive_buffer": "Receive buffer", "send_buffer": "Send buffer", "ip_tos": "IP TOS", "ip_ttl": "IP TTL", "pipe_size": "Pipe size", "mark": "Mark", "file_descriptor_name": "File descriptor name", "service": "Service", "on_calendar": "OnCalendar", "on_active_sec": "OnActiveSec", "on_boot_sec": "OnBootSec", "on_startup_sec": "OnStartupSec", "on_unit_active_sec": "OnUnitActiveSec", "on_unit_inactive_sec": "OnUnitInactiveSec", "accuracy_sec": "AccuracySec", "randomized_delay_sec": "RandomizedDelaySec", "wake_system": "WakeSystem", "remain_after_elapse": "RemainAfterElapse", "path_conditions": "Path conditions", "make_directory": "MakeDirectory", "timeout_idle_sec": "TimeoutIdleSec", "automount_where": "Automount where", "mount_options": "Mount options", "sloppy_options": "SloppyOptions", "lazy_unmount": "LazyUnmount", "force_unmount": "ForceUnmount", "mount_timeout_sec": "Mount timeout", "swap_priority": "Swap priority", "swap_options": "Swap options", "swap_timeout_sec": "Swap timeout", "upholds": "Upholds", "conflicts": "Conflicts", "on_failure": "OnFailure", "on_success": "OnSuccess", "joins_namespace_of": "Joins namespace of", "requires_mounts_for": "Requires mounts for", "documentation": "Documentation", "also": "Also", "default_instance": "Default instance", "stop_when_unneeded": "Stop when unneeded", "triggers": "Triggers", "triggered_by": "Triggered by", "following": "Following", "activates": "Activates", "result": "Result", "next_elapse": "Next elapse", "last_trigger": "Last trigger", "n_connections": "Connections", "n_accepted": "Accepted", "n_refused": "Refused", "exit_status": "Exit status", "what": "What", "where": "Where",
		"protocol": "Protocol", "transport_type": "Transport", "family": "Address family", "local_address": "Local address", "local_port": "Local port", "remote_address": "Remote address", "remote_port": "Remote port", "inode": "Socket inode", "socket_type": "Socket type", "socket_flags": "Socket flags", "owner_pids": "Owner PIDs", "owner_processes": "Owner processes", "netlink_protocol": "Netlink protocol", "netlink_pid": "Netlink PID", "netlink_groups": "Netlink groups", "packet_proto": "Packet protocol",
		"fd": "File descriptor", "open_fd_count": "Open file descriptors", "deleted": "Deleted", "device_node": "Device node", "filesystem": "Filesystem", "mode": "Mode", "modified": "Modified", "type": "Type", "location": "Location",
		"disk_size": "Disk size", "disk_used": "Disk used", "disk_available": "Disk available", "disk_use_percent": "Disk usage", "inode_total": "Inode total", "inode_used": "Inodes used", "inode_free": "Inodes free", "inode_use_percent": "Inode usage",
	}
	if s, ok := names[k]; ok {
		return s
	}
	// Turn snake_case into Title Case.
	parts := strings.Split(k, "_")
	for i, p := range parts {
		if p == "" {
			continue
		}
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, " ")
}
