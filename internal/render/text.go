// Package render implements WIRE's text, DOT, Mermaid and JSON outputs.
package render

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"wire/internal/model"
)

// TextOptions controls the UTF-8 report.
type TextOptions struct {
	Color       bool
	Width       int
	ShowAliases bool
	// Sections optionally limits output to a subset: boot, storage, network,
	// tty, audio, filesystems, dm, aliases, modules, packages, services,
	// processes, virtualization (aliases virt/vms/containers), sockets,
	// openfiles. Empty means all sections.
	Sections []string
	// HeaderOnly suppresses sections (used by tests and summaries).
	HeaderOnly bool
}

type textPainter struct {
	color bool
}

func (p textPainter) code(code, s string) string {
	if !p.color || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}
func (p textPainter) bold(s string) string   { return p.code("1", s) }
func (p textPainter) dim(s string) string    { return p.code("2", s) }
func (p textPainter) italic(s string) string { return p.code("3", s) }
func (p textPainter) fg(rgb, s string) string {
	if !p.color || s == "" {
		return s
	}
	return "\x1b[38;2;" + rgb + "m" + s + "\x1b[0m"
}

// GroupColor returns the canonical RGB triple for a node group.
func GroupColor(group string) (int, int, int) {
	switch group {
	case model.GroupHardware:
		return 148, 163, 184
	case model.GroupBoot:
		return 249, 115, 22
	case model.GroupServices:
		return 14, 165, 233
	case model.GroupProcesses:
		return 163, 230, 53
	case model.GroupOpenFiles:
		return 234, 179, 8
	case model.GroupVirtualization:
		return 34, 211, 238
	case model.GroupStorage:
		return 96, 165, 250
	case model.GroupNetwork:
		return 52, 211, 153
	case model.GroupSockets:
		return 45, 212, 191
	case model.GroupTTY:
		return 251, 191, 36
	case model.GroupFilesystem:
		return 192, 132, 252
	case model.GroupAudio:
		return 251, 113, 133
	case model.GroupModules:
		return 129, 140, 248
	case model.GroupPackages:
		return 244, 63, 94
	case model.GroupNaming:
		return 232, 121, 249
	}
	return 203, 213, 225
}

func rgbString(group string) string {
	r, g, b := GroupColor(group)
	return fmt.Sprintf("%d;%d;%d", r, g, b)
}

// KindGlyph returns a compact Unicode glyph for a node kind.
func KindGlyph(kind string) string {
	switch kind {
	case "bios":
		return "⚙"
	case "system":
		return "▣"
	case "baseboard":
		return "▦"
	case "chassis":
		return "▥"
	case "boot":
		return "⏻"
	case "kernel":
		return "✦"
	case "efi-entry":
		return "▷"
	case "bootloader":
		return "▤"
	case "boot-entry":
		return "▸"
	case "pci":
		return "▣"
	case "usb":
		return "▤"
	case "platform":
		return "▥"
	case "disk":
		return "●"
	case "part":
		return "◐"
	case "dm", "lv":
		return "◆"
	case "lvm-pv":
		return "◇"
	case "lvm-vg":
		return "▣"
	case "md":
		return "▦"
	case "loop":
		return "↻"
	case "zram":
		return "▩"
	case "fs":
		return "▤"
	case "mount":
		return "⌂"
	case "swap":
		return "⇄"
	case "netdev":
		return "⬡"
	case "address":
		return "◎"
	case "route":
		return "↷"
	case "veth-peer":
		return "⇆"
	case "netns":
		return "⬢"
	case "tty":
		return "▯"
	case "alsa", "alsa-pcm":
		return "♪"
	case "pw-device", "pw-node", "pulse-node":
		return "♫"
	case "jack-port":
		return "♩"
	case "btdev":
		return "◈"
	case "module":
		return "⬢"
	case "package":
		return "▤"
	case "service":
		return "⚙"
	case "process":
		return "❯"
	case "fd":
		return "❐"
	case "vm":
		return "▣"
	case "container":
		return "◫"
	case "netsocket":
		return "◍"
	case "socket":
		return "◉"
	case "timer":
		return "⏱"
	case "target":
		return "◎"
	case "mount-unit":
		return "▤"
	case "automount":
		return "↻"
	case "swap-unit":
		return "⇄"
	case "path-unit":
		return "⌁"
	case "slice", "scope":
		return "▦"
	case "device-unit":
		return "◈"
	case "unit":
		return "⚙"
	case "alias":
		return "⌁"
	case "chardev":
		return "◌"
	case "drm":
		return "▣"
	case "input", "hidraw":
		return "⌨"
	case "bluetooth":
		return "◈"
	}
	return "•"
}

// Text renders the full UTF-8 flow-map report.
func Text(g *model.Graph, opt TextOptions) string {
	if opt.Width <= 0 {
		opt.Width = 110
	}
	p := textPainter{color: opt.Color}
	var sb strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&sb, format, args...) }
	section := func(names ...string) bool {
		if len(opt.Sections) == 0 {
			return true
		}
		for _, s := range opt.Sections {
			for _, name := range names {
				if strings.EqualFold(strings.TrimSpace(s), name) {
					return true
				}
			}
		}
		return false
	}

	// ---- Header ----
	title := "WIRE " + model.Version
	w("%s %s\n", p.fg(rgbString(model.GroupNetwork), "⬡"), p.bold(title+" — device, alias & mapping flow map"))
	scope := "non-root"
	if g.IsRoot {
		scope = "root"
	}
	meta := joinNonEmpty(" · ", g.Hostname, g.OS, "kernel "+g.Kernel, "uid "+strconv.Itoa(g.UID)+" ("+scope+")")
	w("%s\n", p.dim(meta))
	if !g.GeneratedAt.IsZero() {
		w("%s\n", p.dim("collected "+g.GeneratedAt.Format(time.RFC3339)+" · "+g.Generator))
	}
	// Legend.
	var legend []string
	for _, grp := range model.GroupOrder {
		if grp == model.GroupNaming && !opt.ShowAliases {
			continue
		}
		legend = append(legend, p.fg(rgbString(grp), KindGlyph(groupSampleKind(grp))+" "+model.GroupTitles[grp]))
	}
	w("legend: %s\n", strings.Join(legend, p.dim(" · ")))
	w("%s\n", p.dim("flows:  ━ data / logical (upstream → downstream)    ┄ info / alias (alias → target)    ↑ upstream = backing/naming    ↓ downstream = consumers"))
	w("\n")
	w("%s %d  %s %d (%d data, %d info)  %s ", p.bold("objects"), len(g.Nodes), p.bold("flows"), len(g.Edges), g.Summary.DataEdges, g.Summary.InfoEdges, p.bold("groups"))
	var gs []string
	for _, grp := range model.GroupOrder {
		if n := g.Summary.ByGroup[grp]; n > 0 {
			gs = append(gs, p.fg(rgbString(grp), model.GroupTitles[grp]+" "+strconv.Itoa(n)))
		}
	}
	w("%s\n", strings.Join(gs, p.dim(" · ")))
	if opt.HeaderOnly {
		return sb.String()
	}

	tt := &textTree{
		g: g, p: p, width: opt.Width, visited: map[string]bool{},
		showAliases: opt.ShowAliases,
	}
	if section("boot") {
		w("\n%s\n", p.bold(p.fg(rgbString(model.GroupBoot), "━━ BOOT & FIRMWARE ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")))
		textBoot(&sb, g, p)
	}
	if se := section("storage"); se {
		w("\n%s\n", p.bold(p.fg(rgbString(model.GroupStorage), "━━ STORAGE FLOW ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")))
		tt.visited = map[string]bool{}
		tt.storageFlow()
		sb.WriteString(tt.sb.String())
		tt.sb.Reset()
	}
	if section("network") {
		w("\n%s\n", p.bold(p.fg(rgbString(model.GroupNetwork), "━━ NETWORK FLOW ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")))
		tt.visited = map[string]bool{}
		tt.networkFlow()
		sb.WriteString(tt.sb.String())
		tt.sb.Reset()
	}
	if section("sockets", "socket", "sock", "netsockets") {
		w("\n%s\n", p.bold(p.fg(rgbString(model.GroupSockets), "━━ NETWORK SOCKETS (TCP/UDP/RAW/UNIX/NETLINK/PACKET) ━━━━━━━━━━━━━━━━━━━━")))
		textSockets(&sb, g, p)
	}
	if section("tty") {
		w("\n%s\n", p.bold(p.fg(rgbString(model.GroupTTY), "━━ TTY & SERIAL FLOW ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")))
		tt.visited = map[string]bool{}
		tt.ttyFlow()
		sb.WriteString(tt.sb.String())
		tt.sb.Reset()
	}
	if section("audio") {
		w("\n%s\n", p.bold(p.fg(rgbString(model.GroupAudio), "━━ AUDIO FLOW (ALSA → PipeWire / PulseAudio / JACK) ━━━━━━━━━━━━━━━━━━━━")))
		tt.visited = map[string]bool{}
		tt.audioFlow()
		sb.WriteString(tt.sb.String())
		tt.sb.Reset()
	}
	if section("filesystems") {
		w("\n%s\n", p.bold(p.fg(rgbString(model.GroupFilesystem), "━━ FILESYSTEMS (all discovered instances) ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")))
		textFilesystems(&sb, g, p)
		w("\n%s\n", p.bold(p.fg(rgbString(model.GroupFilesystem), "━━ MOUNTS (all mount namespace entries) ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")))
		textMounts(&sb, g, p)
	}
	if section("dm") {
		w("\n%s\n", p.bold(p.fg(rgbString(model.GroupStorage), "━━ DEVICE-MAPPER MAPPINGS ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")))
		textDM(&sb, g, p)
	}
	if section("modules") {
		w("\n%s\n", p.bold(p.fg(rgbString(model.GroupModules), "━━ KERNEL MODULES: PROVIDES / REQUIRES ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")))
		textModules(&sb, g, p)
	}
	if section("packages", "package", "pkg", "pkgs", "dpkg", "rpm", "apk", "pacman") {
		w("\n%s\n", p.bold(p.fg(rgbString(model.GroupPackages), "━━ OS PACKAGES (dpkg / rpm / apk / pacman) ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")))
		textPackages(&sb, g, p)
	}
	if section("services") {
		w("\n%s\n", p.bold(p.fg(rgbString(model.GroupServices), "━━ SYSTEMD SERVICES & UNITS ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")))
		textServices(&sb, g, p)
	}
	if section("processes") {
		w("\n%s\n", p.bold(p.fg(rgbString(model.GroupProcesses), "━━ PROCESS TREE (PID 1 → children) ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")))
		textProcesses(&sb, g, p)
	}
	if section("openfiles", "openfiles", "openfile", "fd", "fds") {
		w("\n%s\n", p.bold(p.fg(rgbString(model.GroupOpenFiles), "━━ OPEN FILE DESCRIPTORS (process files → mount/filesystem/device) ━━━━━━━━━")))
		textOpenFiles(&sb, g, p)
	}
	if section("virtualization", "virt", "vms", "containers") {
		w("\n%s\n", p.bold(p.fg(rgbString(model.GroupVirtualization), "━━ VIRTUAL MACHINES & CONTAINERS ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")))
		textVirtualization(&sb, g, p)
	}
	if section("aliases") && opt.ShowAliases {
		w("\n%s\n", p.bold(p.fg(rgbString(model.GroupNaming), "━━ ALIAS & NAME INDEX (alias → target) ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")))
		textAliases(&sb, g, p)
	}
	if len(g.Warnings) > 0 {
		w("\n%s\n", p.bold(p.fg("251;191;36", "━━ NOTES & WARNINGS ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")))
		for _, x := range g.Warnings {
			w("%s %s\n", p.fg("251;191;36", "!"), x)
		}
	}
	if len(g.Sources) > 0 {
		w("\n%s\n", p.dim("sources: "+strings.Join(g.Sources, " · ")))
	}
	return sb.String()
}

func groupSampleKind(group string) string {
	switch group {
	case model.GroupHardware:
		return "pci"
	case model.GroupBoot:
		return "bios"
	case model.GroupServices:
		return "service"
	case model.GroupProcesses:
		return "process"
	case model.GroupOpenFiles:
		return "fd"
	case model.GroupVirtualization:
		return "vm"
	case model.GroupStorage:
		return "lv"
	case model.GroupNetwork:
		return "netdev"
	case model.GroupSockets:
		return "netsocket"
	case model.GroupTTY:
		return "tty"
	case model.GroupFilesystem:
		return "fs"
	case model.GroupAudio:
		return "alsa"
	case model.GroupModules:
		return "module"
	case model.GroupPackages:
		return "package"
	case model.GroupNaming:
		return "alias"
	}
	return "disk"
}

type textTree struct {
	g           *model.Graph
	sb          strings.Builder
	p           textPainter
	width       int
	visited     map[string]bool
	showAliases bool
}

type treeEntry struct {
	raw  string
	node *model.Node
	via  string
}

func (t *textTree) nodeLine(n *model.Node) string {
	glyph := KindGlyph(n.Kind)
	if n.Kind == "alias" {
		glyph = "⌁"
	}
	col := rgbString(n.Group)
	s := t.p.fg(col, glyph) + " " + t.p.bold(n.Label)
	if n.Subtitle != "" {
		s += "  " + t.p.dim(n.Subtitle)
	}
	if n.Status != "" && n.Status != "active" && n.Status != "up" && n.Status != "loaded" {
		st := n.Status
		if st == "inactive" || st == "down" || st == "unbound" {
			st = t.p.fg("148;163;184", st)
		} else if st == "degraded" {
			st = t.p.fg("251;191;36", st)
		}
		s += "  " + st
	}
	return s
}

func (t *textTree) refLine(n *model.Node) string {
	return t.p.dim("↗ " + n.Label + " (see above)")
}

func (t *textTree) aliasSummary(n *model.Node) string {
	if !t.showAliases || n.Kind == "alias" {
		return ""
	}
	var labels []string
	for _, e := range t.g.InEdges(n.ID) {
		if e.Class != model.ClassInfo || e.Kind != "alias" {
			continue
		}
		a := t.g.Node(e.From)
		if a == nil {
			continue
		}
		labels = append(labels, a.Label)
	}
	if len(labels) == 0 {
		return ""
	}
	sort.Strings(labels)
	more := 0
	if len(labels) > 3 {
		more = len(labels) - 3
		labels = labels[:3]
	}
	s := t.p.fg(rgbString(model.GroupNaming), "⌁") + " " + t.p.dim("aliases: "+strings.Join(labels, ", "))
	if more > 0 {
		s += t.p.dim(fmt.Sprintf(" (+%d more)", more))
	}
	return s
}

func (t *textTree) drawRoots(roots []*model.Node, childFn func(*model.Node) []treeEntry) {
	for i, r := range roots {
		if t.visited[r.ID] {
			continue
		}
		t.visited[r.ID] = true
		t.sb.WriteString(t.nodeLine(r) + "\n")
		entries := t.entriesFor(r, childFn)
		t.drawEntries("", entries, childFn)
		if i < len(roots)-1 {
			// blank line between roots only when the root has children
			if len(entries) > 0 {
				t.sb.WriteString("\n")
			}
		}
	}
}

func (t *textTree) entriesFor(n *model.Node, childFn func(*model.Node) []treeEntry) []treeEntry {
	var entries []treeEntry
	if a := t.aliasSummary(n); a != "" {
		entries = append(entries, treeEntry{raw: a})
	}
	if raw, ok := t.compactEntries(n); ok {
		entries = append(entries, treeEntry{raw: raw})
		return entries
	}
	entries = append(entries, childFn(n)...)
	return entries
}

func (t *textTree) drawEntries(prefix string, entries []treeEntry, childFn func(*model.Node) []treeEntry) {
	// Drop leading/trailing empties defensively.
	for len(entries) > 0 && entries[len(entries)-1].raw == "" && entries[len(entries)-1].node == nil {
		entries = entries[:len(entries)-1]
	}
	for i, e := range entries {
		last := i == len(entries)-1
		conn, next := "├─ ", prefix+"│  "
		if last {
			conn, next = "└─ ", prefix+"   "
		}
		if e.node == nil {
			t.sb.WriteString(prefix + conn + e.raw + "\n")
			continue
		}
		n := e.node
		if t.visited[n.ID] {
			t.sb.WriteString(prefix + conn + t.refLine(n) + "\n")
			continue
		}
		t.visited[n.ID] = true
		via := ""
		if e.via != "" {
			via = t.p.dim("[" + e.via + "] ")
		}
		t.sb.WriteString(prefix + conn + via + t.nodeLine(n) + "\n")
		sub := t.entriesFor(n, childFn)
		if len(sub) > 0 {
			t.drawEntries(next, sub, childFn)
		}
	}
}

// compactEntries handles large homogeneous families (virtual consoles).
func (t *textTree) compactEntries(n *model.Node) (string, bool) {
	if n.ID != "tty:tty0" {
		return "", false
	}
	var names []string
	for _, e := range t.g.OutEdges(n.ID) {
		if e.Kind != "vt" {
			continue
		}
		c := t.g.Node(e.To)
		if c == nil || c.Kind != "tty" {
			continue
		}
		t.visited[c.ID] = true
		label := c.Label
		if c.Status == "up" || c.Attrs["active"] == "yes" {
			label += "*"
		}
		names = append(names, label)
	}
	if len(names) == 0 {
		return "", false
	}
	sort.SliceStable(names, func(i, j int) bool { return naturalLess(names[i], names[j]) })
	head := t.p.fg(rgbString(model.GroupTTY), "▯") + " " + t.p.dim("virtual consoles ("+strconv.Itoa(len(names))+"): ")
	lines := wrapList(names, t.width-6)
	if len(lines) == 1 {
		return head + t.p.dim(lines[0]) + t.p.dim("   (* = active)"), true
	}
	var b strings.Builder
	b.WriteString(head + t.p.dim("(* = active)"))
	for _, ln := range lines {
		b.WriteString("\n" + t.p.dim("  "+ln))
	}
	return b.String(), true
}

func wrapList(items []string, width int) []string {
	if width < 30 {
		width = 30
	}
	var lines []string
	cur := ""
	for _, it := range items {
		if cur == "" {
			cur = it
			continue
		}
		if len(cur)+2+len(it) > width {
			lines = append(lines, cur)
			cur = it
		} else {
			cur += "  " + it
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// ---- storage ----

func (t *textTree) storageFlow() {
	var roots []*model.Node
	for _, n := range t.g.Nodes {
		if n.Group != model.GroupStorage {
			continue
		}
		hasParent := false
		for _, e := range t.g.InEdges(n.ID) {
			if e.Class != model.ClassData {
				continue
			}
			src := t.g.Node(e.From)
			if src != nil && (src.Group == model.GroupStorage || src.Group == model.GroupFilesystem) {
				hasParent = true
				break
			}
		}
		if !hasParent {
			roots = append(roots, n)
		}
	}
	sort.SliceStable(roots, func(i, j int) bool {
		a, b := roots[i], roots[j]
		oa, ob := storageRootOrder(a), storageRootOrder(b)
		if oa != ob {
			return oa < ob
		}
		return naturalLess(a.Label, b.Label)
	})
	childFn := func(n *model.Node) []treeEntry {
		type pair struct {
			to    *model.Node
			label string
		}
		// Mounts are leaves in the storage view; the full mount hierarchy and
		// virtual filesystems are listed in the Filesystems & Mounts sections.
		if n.Kind == "mount" || n.Kind == "swap" {
			return nil
		}
		var pairs []pair
		for _, e := range t.g.OutEdges(n.ID) {
			if e.Class != model.ClassData {
				continue
			}
			c := t.g.Node(e.To)
			if c == nil {
				continue
			}
			if c.Group != model.GroupStorage && c.Group != model.GroupFilesystem {
				continue
			}
			if c.Kind == "alias" || c.Kind == "module" || c.Kind == "fstab" {
				continue
			}
			if c.Kind == "fs" {
				switch c.Attrs["type"] {
				case "virtual filesystem", "network filesystem", "FUSE filesystem":
					continue
				}
			}
			pairs = append(pairs, pair{c, e.Label})
		}
		sort.SliceStable(pairs, func(i, j int) bool {
			oi, oj := storageChildOrder(pairs[i].to), storageChildOrder(pairs[j].to)
			if oi != oj {
				return oi < oj
			}
			return naturalLess(pairs[i].to.Label, pairs[j].to.Label)
		})
		out := make([]treeEntry, 0, len(pairs))
		for _, p := range pairs {
			via := p.label
			if via == "partition" || via == "filesystem" || via == "member of" {
				via = ""
			}
			out = append(out, treeEntry{node: p.to, via: via})
		}
		return out
	}
	t.drawRoots(roots, childFn)
	if len(roots) == 0 {
		t.sb.WriteString(t.p.dim("  (no storage devices found)") + "\n")
	}
}

func storageRootOrder(n *model.Node) int {
	switch n.Kind {
	case "disk":
		return 0
	case "md":
		return 1
	case "zram":
		return 3
	case "loop":
		return 4
	case "dm", "lv":
		return 2
	}
	return 5
}

func storageChildOrder(n *model.Node) int {
	switch n.Kind {
	case "part":
		return 0
	case "lvm-pv":
		return 1
	case "lvm-vg":
		return 2
	case "lv", "dm":
		return 3
	case "md":
		return 4
	case "fs":
		return 5
	case "mount":
		return 6
	case "swap":
		return 7
	}
	return 8
}

// ---- network ----

func (t *textTree) networkFlow() {
	var roots []*model.Node
	for _, n := range t.g.Nodes {
		if n.Group != model.GroupNetwork || n.Kind != "netdev" {
			continue
		}
		hasParent := false
		for _, e := range t.g.InEdges(n.ID) {
			if e.Class != model.ClassData {
				continue
			}
			src := t.g.Node(e.From)
			if src != nil && src.Kind == "netdev" {
				hasParent = true
				break
			}
		}
		if !hasParent {
			roots = append(roots, n)
		}
	}
	sort.SliceStable(roots, func(i, j int) bool {
		a, b := roots[i], roots[j]
		ah := a.Attrs["hwpath"] != ""
		bh := b.Attrs["hwpath"] != ""
		if ah != bh {
			return ah
		}
		return naturalLess(a.Label, b.Label)
	})
	childFn := func(n *model.Node) []treeEntry {
		type pair struct {
			to    *model.Node
			label string
		}
		var pairs []pair
		for _, e := range t.g.OutEdges(n.ID) {
			if e.Class != model.ClassData {
				continue
			}
			c := t.g.Node(e.To)
			if c == nil || c.Group != model.GroupNetwork {
				continue
			}
			pairs = append(pairs, pair{c, e.Label})
		}
		sort.SliceStable(pairs, func(i, j int) bool {
			oi, oj := networkChildOrder(pairs[i].to), networkChildOrder(pairs[j].to)
			if oi != oj {
				return oi < oj
			}
			return naturalLess(pairs[i].to.Label, pairs[j].to.Label)
		})
		out := make([]treeEntry, 0, len(pairs))
		for _, p := range pairs {
			via := p.label
			if p.to.Kind == "address" {
				via = ""
			}
			out = append(out, treeEntry{node: p.to, via: via})
		}
		return out
	}
	t.drawRoots(roots, childFn)
	if len(roots) == 0 {
		t.sb.WriteString(t.p.dim("  (no network interfaces found)") + "\n")
	}
}

func networkChildOrder(n *model.Node) int {
	switch n.Kind {
	case "netdev":
		return 0
	case "veth-peer":
		return 1
	case "address":
		return 2
	case "route":
		return 3
	}
	return 4
}

// ---- tty ----

func (t *textTree) ttyFlow() {
	var roots []*model.Node
	for _, n := range t.g.Nodes {
		if n.Kind != "tty" {
			continue
		}
		hasParent := false
		for _, e := range t.g.InEdges(n.ID) {
			if e.Class != model.ClassData {
				continue
			}
			src := t.g.Node(e.From)
			if src != nil && src.Group == model.GroupTTY {
				hasParent = true
				break
			}
		}
		if !hasParent {
			roots = append(roots, n)
		}
	}
	// Show serial and console roots before the VT tree.
	ttyOrder := func(n *model.Node) int {
		cls := n.Attrs["tty_class"]
		switch {
		case cls == "serial":
			return 0
		case n.ID == "tty:console":
			return 1
		case n.ID == "tty:ptmx":
			return 2
		case n.ID == "tty:tty":
			return 4
		case n.ID == "tty:tty0":
			return 5
		}
		return 3
	}
	sort.SliceStable(roots, func(i, j int) bool {
		oi, oj := ttyOrder(roots[i]), ttyOrder(roots[j])
		if oi != oj {
			return oi < oj
		}
		return naturalLess(roots[i].Label, roots[j].Label)
	})
	childFn := func(n *model.Node) []treeEntry {
		type pair struct {
			to    *model.Node
			label string
		}
		var pairs []pair
		for _, e := range t.g.OutEdges(n.ID) {
			if e.Class != model.ClassData {
				continue
			}
			c := t.g.Node(e.To)
			if c == nil || c.Group != model.GroupTTY {
				continue
			}
			pairs = append(pairs, pair{c, e.Label})
		}
		sort.SliceStable(pairs, func(i, j int) bool { return naturalLess(pairs[i].to.Label, pairs[j].to.Label) })
		out := make([]treeEntry, 0, len(pairs))
		for _, p := range pairs {
			out = append(out, treeEntry{node: p.to, via: p.label})
		}
		return out
	}
	t.drawRoots(roots, childFn)
	if len(roots) == 0 {
		t.sb.WriteString(t.p.dim("  (no tty devices found)") + "\n")
	}
}

// ---- audio ----

func (t *textTree) audioFlow() {
	var roots []*model.Node
	for _, n := range t.g.Nodes {
		if n.Group != model.GroupAudio {
			continue
		}
		hasParent := false
		for _, e := range t.g.InEdges(n.ID) {
			if e.Class != model.ClassData {
				continue
			}
			src := t.g.Node(e.From)
			if src != nil && src.Group == model.GroupAudio {
				hasParent = true
				break
			}
		}
		if !hasParent {
			roots = append(roots, n)
		}
	}
	sort.SliceStable(roots, func(i, j int) bool {
		oi, oj := audioRootOrder(roots[i]), audioRootOrder(roots[j])
		if oi != oj {
			return oi < oj
		}
		return naturalLess(roots[i].Label, roots[j].Label)
	})
	childFn := func(n *model.Node) []treeEntry {
		type pair struct {
			to    *model.Node
			label string
		}
		var pairs []pair
		for _, e := range t.g.OutEdges(n.ID) {
			if e.Class != model.ClassData {
				continue
			}
			c := t.g.Node(e.To)
			if c == nil || c.Group != model.GroupAudio {
				continue
			}
			// Hide ALSA OSS compatibility noise from the main audio tree;
			// it stays available in JSON/DOT/Mermaid and interactive views.
			if n.Kind == "alsa" && c.Kind == "alsa-pcm" && c.Attrs["card"] != "" && c.Attrs["stream"] == "" && !strings.HasPrefix(c.Attrs["dev_name"], "pcm") {
				continue
			}
			pairs = append(pairs, pair{c, e.Label})
		}
		sort.SliceStable(pairs, func(i, j int) bool {
			oi, oj := audioChildOrder(pairs[i].to), audioChildOrder(pairs[j].to)
			if oi != oj {
				return oi < oj
			}
			return naturalLess(pairs[i].to.Label, pairs[j].to.Label)
		})
		out := make([]treeEntry, 0, len(pairs))
		for _, p := range pairs {
			out = append(out, treeEntry{node: p.to, via: p.label})
		}
		return out
	}
	t.drawRoots(roots, childFn)
	if len(roots) == 0 {
		t.sb.WriteString(t.p.dim("  (no audio devices or servers detected)") + "\n")
	}
}

func audioRootOrder(n *model.Node) int {
	switch n.Kind {
	case "alsa":
		if n.ID == "alsa:dev:seq" || n.ID == "alsa:dev:timer" {
			return 5
		}
		return 0
	case "btdev":
		return 1
	case "pulse-node":
		return 2
	case "pw-device":
		return 3
	case "pw-node":
		return 4
	}
	return 6
}

func audioChildOrder(n *model.Node) int {
	switch n.Kind {
	case "alsa-pcm":
		return 0
	case "pw-device":
		return 1
	case "pw-node":
		return 2
	case "jack-port":
		return 3
	case "pulse-node":
		return 4
	case "alsa":
		return 5
	}
	return 6
}

// ---- tables ----

func textBoot(sb *strings.Builder, g *model.Graph, p textPainter) {
	byID := func(id string) *model.Node { return g.Node(id) }
	// A single clear notice when DMI/BIOS details are limited by permissions.
	for _, id := range []string{"bios:0", "system:1", "baseboard:2", "chassis:3"} {
		if n := byID(id); n != nil && n.Attrs["notice"] != "" {
			sb.WriteString("  " + p.fg("251;191;36", "!") + " " + n.Attrs["notice"] + "\n")
			break
		}
	}
	if m := byID("boot:mode"); m != nil {
		parts := []string{m.Label}
		if v := m.Attrs["platform_size"]; v != "" {
			parts = append(parts, v)
		}
		if v := m.Attrs["secure_boot"]; v != "" && v != "not applicable" {
			parts = append(parts, "Secure Boot "+v)
		}
		if v := m.Attrs["setup_mode"]; v != "" && v != "not applicable" {
			parts = append(parts, "Setup mode "+v)
		}
		if v := m.Attrs["fw_vendor"]; v != "" {
			parts = append(parts, "vendor "+v)
		}
		sb.WriteString("  " + p.bold("firmware:") + " " + strings.Join(parts, " · ") + "\n")
		var extra []string
		if v := m.Attrs["boot_current"]; v != "" {
			extra = append(extra, "current "+v)
		}
		if v := m.Attrs["boot_order"]; v != "" {
			extra = append(extra, "order "+v)
		}
		if v := m.Attrs["boot_timeout"]; v != "" {
			extra = append(extra, "timeout "+v)
		}
		if len(extra) > 0 {
			sb.WriteString("            " + p.dim(strings.Join(extra, " · ")) + "\n")
		}
	}
	// EFI boot entries.
	var efi []*model.Node
	for _, n := range g.Nodes {
		if n.Kind == "efi-entry" {
			efi = append(efi, n)
		}
	}
	sort.SliceStable(efi, func(i, j int) bool {
		oi, _ := strconv.Atoi(efi[i].Attrs["order"])
		oj, _ := strconv.Atoi(efi[j].Attrs["order"])
		if oi != 0 && oj != 0 && oi != oj {
			return oi < oj
		}
		if oi == 0 && oj != 0 {
			return false
		}
		if oi != 0 && oj == 0 {
			return true
		}
		return efi[i].ID < efi[j].ID
	})
	if len(efi) > 0 {
		sb.WriteString("  " + p.bold("EFI boot entries:") + "\n")
		for _, n := range efi {
			mark := " "
			if n.Attrs["current"] == "true" {
				mark = "*"
			} else if n.Attrs["active"] != "true" {
				mark = "x"
			}
			flags := joinNonEmpty(", ", map[bool]string{true: "current", false: ""}[n.Attrs["current"] == "true"],
				map[bool]string{true: "", false: "inactive"}[n.Attrs["active"] == "true"])
			note := n.Label
			if n.Attrs["loader"] != "" {
				note += " → " + n.Attrs["loader"]
			} else if n.Attrs["device_path"] != "" {
				note += " · " + n.Attrs["device_path"]
			}
			if flags != "" {
				note += " [" + flags + "]"
			}
			sb.WriteString(fmt.Sprintf("    %s Boot%s %s\n", p.fg(rgbString(model.GroupBoot), mark), n.Attrs["boot_number"], note))
		}
	}
	// Bootloaders and their menu entries.
	var loaders []*model.Node
	for _, n := range g.Nodes {
		if n.Kind == "bootloader" {
			loaders = append(loaders, n)
		}
	}
	sort.SliceStable(loaders, func(i, j int) bool { return loaders[i].Label < loaders[j].Label })
	for _, l := range loaders {
		info := joinNonEmpty(" · ", l.Attrs["config"], l.Attrs["entries"]+" entries", func() string {
			if l.Attrs["default"] != "" {
				return "default " + l.Attrs["default"]
			}
			return ""
		}())
		sb.WriteString("  " + p.bold("bootloader:") + " " + l.Label)
		if info != "" {
			sb.WriteString("  " + p.dim(info))
		}
		sb.WriteString("\n")
		var entries []*model.Node
		for _, e := range g.Edges {
			if e.From != l.ID {
				continue
			}
			if n := g.Node(e.To); n != nil && n.Kind == "boot-entry" {
				entries = append(entries, n)
			}
		}
		sort.SliceStable(entries, func(i, j int) bool {
			ii, _ := strconv.Atoi(entries[i].Attrs["entry_index"])
			ij, _ := strconv.Atoi(entries[j].Attrs["entry_index"])
			return ii < ij
		})
		for _, n := range entries {
			var tags []string
			if n.Attrs["current"] == "true" {
				tags = append(tags, "current")
			}
			if n.Attrs["default"] == "true" {
				tags = append(tags, "default")
			}
			if n.Attrs["recovery"] == "true" {
				tags = append(tags, "recovery")
			}
			line := "      " + p.fg(rgbString(model.GroupBoot), "▸") + " " + n.Label
			if len(tags) > 0 {
				line += " " + p.dim("["+strings.Join(tags, ", ")+"]")
			}
			if n.Attrs["kernel"] != "" {
				line += "  → Linux " + n.Attrs["kernel"]
			}
			if n.Attrs["kernel_image"] != "" {
				line += "  " + p.dim(n.Attrs["kernel_image"])
			}
			sb.WriteString(line + "\n")
		}
	}
	// Kernels.
	var kernels []*model.Node
	for _, n := range g.Nodes {
		if n.Kind == "kernel" {
			kernels = append(kernels, n)
		}
	}
	sort.SliceStable(kernels, func(i, j int) bool {
		ci, cj := kernels[i].Attrs["current"] == "yes", kernels[j].Attrs["current"] == "yes"
		if ci != cj {
			return ci
		}
		return kernels[i].Label < kernels[j].Label
	})
	for _, k := range kernels {
		line := "  " + p.bold("kernel:") + " " + k.Label
		if k.Attrs["current"] == "yes" {
			line += " " + p.dim("[running]")
		}
		if k.Attrs["boot_image"] != "" {
			line += " · " + k.Attrs["boot_image"]
		}
		if k.Attrs["root_spec"] != "" {
			line += " · root=" + k.Attrs["root_spec"]
		}
		if k.Attrs["initrd"] != "" {
			line += " · initrd " + k.Attrs["initrd"]
		}
		sb.WriteString(line + "\n")
		if k.Attrs["current"] == "yes" && k.Attrs["cmdline"] != "" {
			sb.WriteString("            " + p.dim("cmdline: "+k.Attrs["cmdline"]) + "\n")
		}
	}
	// DMI identity.
	for _, id := range []string{"bios:0", "system:1", "baseboard:2", "chassis:3"} {
		n := byID(id)
		if n == nil {
			continue
		}
		role := dmiRole(n.Kind)
		line := "  " + p.bold(role+":")
		sameLabel := strings.EqualFold(n.Label, role)
		if !sameLabel {
			line += " " + n.Label
		}
		if n.Subtitle != "" {
			if sameLabel {
				line += " " + n.Subtitle
			} else {
				line += " · " + n.Subtitle
			}
		}
		sb.WriteString(line + "\n")
	}
}

func dmiRole(kind string) string {
	switch kind {
	case "bios":
		return "BIOS"
	case "system":
		return "System"
	case "baseboard":
		return "Baseboard"
	case "chassis":
		return "Chassis"
	}
	return kind
}

func textFilesystems(sb *strings.Builder, g *model.Graph, p textPainter) {
	var fsNodes []*model.Node
	for _, n := range g.Nodes {
		if n.Kind == "fs" || n.Kind == "fstab" {
			fsNodes = append(fsNodes, n)
		}
	}
	sort.SliceStable(fsNodes, func(i, j int) bool {
		a, b := fsNodes[i], fsNodes[j]
		if a.Attrs["fstype"] != b.Attrs["fstype"] {
			return a.Attrs["fstype"] < b.Attrs["fstype"]
		}
		ma := a.Attrs["mountpoints"] != ""
		mb := b.Attrs["mountpoints"] != ""
		if ma != mb {
			return ma
		}
		return naturalLess(a.Label, b.Label)
	})
	for _, n := range fsNodes {
		ft := firstNonEmpty(n.Attrs["fstype"], "?")
		ver := n.Attrs["fsver"]
		id := firstNonEmpty(n.Attrs["uuid"], n.Attrs["source"], n.Attrs["spec"])
		where := n.Attrs["members"]
		if where == "" {
			where = n.Attrs["source"]
		}
		mounts := firstNonEmpty(n.Attrs["mountpoints"], n.Attrs["mountpoint"])
		state := ""
		if mounts == "" {
			state = p.fg("148;163;184", "unmounted")
		}
		line := fmt.Sprintf("%s %-10s %-13s %-22s %-30s", p.fg(rgbString(model.GroupFilesystem), KindGlyph(n.Kind)), p.bold(ft), ver, id, truncate(where, 30))
		if mounts != "" {
			line += " → " + p.fg("134;239;172", mounts)
		} else if state != "" {
			line += " " + state
		}
		if n.Kind == "fstab" {
			line += " " + p.dim("(fstab: not mounted)")
		}
		if lbl := n.Attrs["label"]; lbl != "" {
			line += " " + p.dim("("+lbl+")")
		}
		sb.WriteString(line + "\n")
	}
	if len(fsNodes) == 0 {
		sb.WriteString(p.dim("  (no filesystems discovered)") + "\n")
	}
}

func textMounts(sb *strings.Builder, g *model.Graph, p textPainter) {
	var mounts []*model.Node
	for _, n := range g.Nodes {
		if n.Kind == "mount" {
			mounts = append(mounts, n)
		}
	}
	sort.SliceStable(mounts, func(i, j int) bool { return mounts[i].Label < mounts[j].Label })
	for _, n := range mounts {
		opts := n.Attrs["options"]
		if i := strings.IndexByte(opts, ','); i >= 0 {
			opts = opts[:i]
		}
		line := fmt.Sprintf("%s %-38s %-9s %-24s %-10s", p.fg(rgbString(model.GroupFilesystem), "⌂"), p.bold(truncate(n.Label, 38)), truncate(n.Attrs["fstype"], 9), truncate(n.Attrs["source"], 24), p.dim(opts))
		if dp := n.Attrs["disk_use_percent"]; dp != "" {
			line += "  disk " + dp + " (" + n.Attrs["disk_used"] + "/" + n.Attrs["disk_size"] + ")"
		}
		if ip := n.Attrs["inode_use_percent"]; ip != "" {
			line += "  inode " + ip + " (" + n.Attrs["inode_used"] + "/" + n.Attrs["inode_total"] + ")"
		}
		sb.WriteString(line + "\n")
	}
	if len(mounts) == 0 {
		sb.WriteString(p.dim("  (no mounts)") + "\n")
	}
}

func textOpenFiles(sb *strings.Builder, g *model.Graph, p textPainter) {
	var nodes []*model.Node
	for _, n := range g.Nodes {
		if n.Group == model.GroupOpenFiles {
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		fmt.Fprintf(sb, "  %s\n", p.dim("(no open file descriptors discovered)"))
		return
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		a, b := nodes[i], nodes[j]
		if a.Attrs["path"] != b.Attrs["path"] {
			return strings.ToLower(a.Attrs["path"]) < strings.ToLower(b.Attrs["path"])
		}
		ai, _ := strconv.Atoi(a.Attrs["fd"])
		bi, _ := strconv.Atoi(b.Attrs["fd"])
		if ai != bi {
			return ai < bi
		}
		return a.ID < b.ID
	})
	for _, n := range nodes {
		path := n.Attrs["path"]
		fd := n.Attrs["fd"]
		size := n.Attrs["size"]
		typ := n.Attrs["type"]
		dep := joinNonEmpty(" · ", n.Attrs["mountpoint"], n.Attrs["filesystem"], n.Attrs["device"])
		if size == "" {
			size = "-"
		}
		fmt.Fprintf(sb, "  %s %-6s %-44s %-14s %-8s %s\n",
			p.fg(rgbString(model.GroupOpenFiles), KindGlyph(n.Kind)),
			"fd "+fd, p.bold(truncate(path, 44)), typ, size, dep)
	}
}

func textVirtualization(sb *strings.Builder, g *model.Graph, p textPainter) {
	var nodes []*model.Node
	for _, n := range g.Nodes {
		if n.Group == model.GroupVirtualization {
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		fmt.Fprintf(sb, "  %s\n", p.dim("(no virtual machines or containers discovered)"))
		return
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		a, b := nodes[i], nodes[j]
		if a.Kind != b.Kind {
			return a.Kind == "vm"
		}
		ra, rb := a.Attrs["runtime"], b.Attrs["runtime"]
		if ra != rb {
			return ra < rb
		}
		if a.Label != b.Label {
			return strings.ToLower(a.Label) < strings.ToLower(b.Label)
		}
		return a.ID < b.ID
	})
	for _, n := range nodes {
		runtime := n.Attrs["runtime"]
		state := firstNonEmpty(n.Attrs["state"], n.Status, "unknown")
		detail := ""
		if n.Kind == "vm" {
			vcpus := ""
			if n.Attrs["vcpus"] != "" {
				vcpus = n.Attrs["vcpus"] + " vCPU"
			}
			detail = joinNonEmpty(" · ", state, n.Attrs["domain_type"], n.Attrs["memory"], vcpus, n.Attrs["os"])
		} else {
			detail = joinNonEmpty(" · ", state, n.Attrs["image"], n.Attrs["ports"])
		}
		if detail != "" {
			detail = "  " + detail
		}
		fmt.Fprintf(sb, "  %s %-30s %-9s%s\n",
			p.fg(rgbString(model.GroupVirtualization), KindGlyph(n.Kind)),
			p.bold(truncate(n.Label, 30)), runtime, detail)
	}
}

func textDM(sb *strings.Builder, g *model.Graph, p textPainter) {
	var dms []*model.Node
	for _, n := range g.Nodes {
		if n.Kind == "dm" || n.Kind == "lv" {
			dms = append(dms, n)
		}
	}
	sort.SliceStable(dms, func(i, j int) bool { return dmNumber(dms[i].Label) < dmNumber(dms[j].Label) })
	for _, n := range dms {
		name := firstNonEmpty(n.Attrs["dm_name"], n.Attrs["kernel"])
		typ := firstNonEmpty(n.Attrs["dm_type"], "dm")
		slaves := n.Attrs["slaves"]
		fs := n.Attrs["fstype"]
		if fs == "" {
			fs = "—"
		}
		var targets []string
		for _, e := range g.OutEdges(n.ID) {
			if e.Class == model.ClassData {
				if t := g.Node(e.To); t != nil && (t.Kind == "fs" || t.Kind == "mount" || t.Kind == "swap") {
					targets = append(targets, t.Label)
				}
			}
		}
		line := fmt.Sprintf("%s %-8s %-34s %-9s %-8s %-12s %-14s → %s", p.fg(rgbString(model.GroupStorage), KindGlyph(n.Kind)), n.Attrs["kernel"], truncate(name, 34), typ, n.Attrs["size"], slaves, fs, strings.Join(targets, ", "))
		sb.WriteString(line + "\n")
	}
	if len(dms) == 0 {
		sb.WriteString(p.dim("  (no device-mapper devices)") + "\n")
	}
}

func dmNumber(s string) int {
	i := strings.LastIndex(s, "-")
	if i < 0 {
		return 0
	}
	n, _ := strconv.Atoi(s[i+1:])
	return n
}

func textPackages(sb *strings.Builder, g *model.Graph, p textPainter) {
	var nodes []*model.Node
	for _, n := range g.Nodes {
		if n.Group == model.GroupPackages {
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		fmt.Fprintf(sb, "  %s\n", p.dim("(no OS packages discovered)"))
		return
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		a, b := nodes[i], nodes[j]
		ma, mb := a.Attrs["manager"], b.Attrs["manager"]
		if ma != mb {
			return ma < mb
		}
		la, lb := strings.ToLower(a.Label), strings.ToLower(b.Label)
		if la != lb {
			return la < lb
		}
		if a.Attrs["version"] != b.Attrs["version"] {
			return a.Attrs["version"] < b.Attrs["version"]
		}
		return a.ID < b.ID
	})
	for _, n := range nodes {
		version := n.Attrs["version"]
		arch := n.Attrs["arch"]
		manager := n.Attrs["manager"]
		size := n.Attrs["size"]
		desc := truncate(n.Attrs["description"], 80)
		detail := joinNonEmpty(" · ", size, desc)
		if detail != "" {
			detail = "  " + detail
		}
		fmt.Fprintf(sb, "  %s %-28s %-24s %-8s %-6s%s\n",
			p.fg(rgbString(model.GroupPackages), KindGlyph(n.Kind)),
			p.bold(truncate(n.Label, 28)), truncate(version, 24), truncate(manager, 8), truncate(arch, 6), detail)
	}
}

func textServices(sb *strings.Builder, g *model.Graph, p textPainter) {
	var units []*model.Node
	for _, n := range g.Nodes {
		if n.Group == model.GroupServices {
			units = append(units, n)
		}
	}
	if len(units) == 0 {
		fmt.Fprintf(sb, "  %s\n", p.dim("(no systemd units discovered)"))
		return
	}
	sort.SliceStable(units, func(i, j int) bool { return units[i].Label < units[j].Label })
	for _, n := range units {
		active := n.Attrs["active_state"]
		if active == "" {
			active = "file"
		}
		enabled := n.Attrs["unit_file_state"]
		if enabled == "" {
			enabled = "-"
		}
		glyph := KindGlyph(n.Kind)
		desc := n.Attrs["description"]
		var parts []string
		if mount := n.Attrs["mountpoint"]; mount != "" {
			parts = append(parts, "→  mount "+mount)
		}
		if listen := firstNonEmpty(n.Attrs["listen"], n.Attrs["listen_stream"]); listen != "" {
			parts = append(parts, "listens "+listen)
		}
		if cal := n.Attrs["on_calendar"]; cal != "" {
			parts = append(parts, "calendar "+cal)
		} else if boot := n.Attrs["on_boot_sec"]; boot != "" {
			parts = append(parts, "on boot "+boot)
		} else if active := n.Attrs["on_unit_active_sec"]; active != "" {
			parts = append(parts, "on unit active "+active)
		}
		if pc := n.Attrs["path_conditions"]; pc != "" {
			parts = append(parts, "path "+pc)
		}
		if trig := n.Attrs["activates"]; trig != "" {
			parts = append(parts, "→ activates "+trig)
		}
		if by := n.Attrs["triggered_by"]; by != "" {
			parts = append(parts, "triggered by "+by)
		}
		if what := n.Attrs["what"]; what != "" && (n.Kind == "mount-unit" || n.Kind == "swap-unit") {
			where := n.Attrs["where"]
			if where != "" && where != what {
				parts = append(parts, "what "+what+" at "+where)
			} else {
				parts = append(parts, "what "+what)
			}
		}
		if next := n.Attrs["next_elapse"]; next != "" {
			parts = append(parts, "next "+next)
		}
		if result := n.Attrs["result"]; result != "" && result != "success" {
			parts = append(parts, "result "+result)
		}
		if deps := n.Attrs["requires"]; deps != "" && len(parts) == 0 {
			parts = append(parts, "requires "+deps)
		}
		if pc := n.Attrs["process_count"]; pc != "" {
			parts = append(parts, pc+" process(es)")
		}
		extra := ""
		if len(parts) > 0 {
			extra = "  ·  " + strings.Join(parts, " · ")
		}
		fmt.Fprintf(sb, "  %s %-38s %-9s %-9s %s%s\n",
			p.fg(rgbString(model.GroupServices), glyph), p.bold(n.Label), active, enabled, desc, extra)
	}
}

func textSockets(sb *strings.Builder, g *model.Graph, p textPainter) {
	var nodes []*model.Node
	for _, n := range g.Nodes {
		if n.Group == model.GroupSockets {
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		fmt.Fprintf(sb, "  %s\n", p.dim("(no sockets discovered)"))
		return
	}
	protoRank := map[string]int{"tcp": 0, "udp": 1, "raw": 2, "unix": 3, "netlink": 4, "packet": 5}
	sort.SliceStable(nodes, func(i, j int) bool {
		a, b := nodes[i], nodes[j]
		ra, rb := protoRank[a.Attrs["protocol"]], protoRank[b.Attrs["protocol"]]
		if ra != rb {
			return ra < rb
		}
		if a.Attrs["local_port"] != b.Attrs["local_port"] {
			return a.Attrs["local_port"] < b.Attrs["local_port"]
		}
		if a.Label != b.Label {
			return strings.ToLower(a.Label) < strings.ToLower(b.Label)
		}
		return a.ID < b.ID
	})
	for _, n := range nodes {
		state := firstNonEmpty(n.Attrs["state"], n.Status, "?")
		var details []string
		if user := n.Attrs["user"]; user != "" {
			details = append(details, "user "+user)
		} else if uid := n.Attrs["uid"]; uid != "" {
			details = append(details, "uid "+uid)
		}
		if owners := firstNonEmpty(n.Attrs["owner_processes"], n.Attrs["owner_pids"]); owners != "" {
			details = append(details, "owner "+owners)
		}
		if n.Attrs["socket_type"] != "" && n.Attrs["protocol"] == "unix" {
			// already shown in label/subtitle; keep detail short
		}
		detail := strings.Join(details, " · ")
		fmt.Fprintf(sb, "  %s %-46s %-14s %s\n",
			p.fg(rgbString(model.GroupSockets), KindGlyph(n.Kind)),
			p.bold(truncate(n.Label, 46)), state, detail)
	}
}

func textProcesses(sb *strings.Builder, g *model.Graph, p textPainter) {
	var nodes []*model.Node
	for _, n := range g.Nodes {
		if n.Group == model.GroupProcesses {
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		fmt.Fprintf(sb, "  %s\n", p.dim("(no processes discovered)"))
		return
	}
	pidNum := func(n *model.Node) int {
		v, _ := strconv.Atoi(n.Attrs["pid"])
		return v
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		if pi, pj := pidNum(nodes[i]), pidNum(nodes[j]); pi != pj {
			return pi < pj
		}
		return nodes[i].ID < nodes[j].ID
	})
	children := map[string][]*model.Node{}
	isChild := map[string]bool{}
	for _, e := range g.Edges {
		if e.Kind != "process-tree" {
			continue
		}
		from, to := g.Node(e.From), g.Node(e.To)
		if from == nil || to == nil || from.Group != model.GroupProcesses || to.Group != model.GroupProcesses {
			continue
		}
		children[from.ID] = append(children[from.ID], to)
		isChild[to.ID] = true
	}
	for id := range children {
		sort.SliceStable(children[id], func(i, j int) bool {
			return pidNum(children[id][i]) < pidNum(children[id][j])
		})
	}
	var roots []*model.Node
	for _, n := range nodes {
		if !isChild[n.ID] {
			roots = append(roots, n)
		}
	}
	if len(roots) == 0 {
		roots = nodes
	}
	visited := map[string]bool{}
	var draw func(n *model.Node, depth int)
	draw = func(n *model.Node, depth int) {
		if visited[n.ID] {
			return
		}
		visited[n.ID] = true
		if depth > 12 {
			depth = 12
		}
		cmd := n.Attrs["command"]
		if cmd == "" {
			cmd = n.Attrs["exe"]
		}
		if cmd == "" {
			cmd = "[" + n.Label + "]"
		}
		detail := joinNonEmpty(" · ", "PID "+n.Attrs["pid"], n.Attrs["user"], n.Attrs["state"], runeTruncate(cmd, 72))
		if unit := n.Attrs["systemd_unit"]; unit != "" {
			detail = joinNonEmpty(" · ", detail, "unit "+unit)
		}
		fmt.Fprintf(sb, "  %s%s %s  %s\n", strings.Repeat("  ", depth),
			p.fg(rgbString(model.GroupProcesses), KindGlyph(n.Kind)), p.bold(n.Label), p.dim(detail))
		for _, ch := range children[n.ID] {
			draw(ch, depth+1)
		}
	}
	for _, r := range roots {
		draw(r, 0)
	}
	// Defensive: draw anything left unvisited (cycles in malformed /proc data).
	for _, n := range nodes {
		if !visited[n.ID] {
			draw(n, 0)
		}
	}
	// Standalone process nodes can still have service links; keep the section
	// self-contained by noting units on the lines above.
}

func textModules(sb *strings.Builder, g *model.Graph, p textPainter) {
	type modRow struct {
		n       *model.Node
		devices []string
	}
	// Build module → devices list from module-provides edges.
	provided := map[string][]string{}
	for _, e := range g.Edges {
		if e.Kind != "module-provides" {
			continue
		}
		if to := g.Node(e.To); to != nil {
			provided[e.From] = append(provided[e.From], to.Label)
		}
	}
	var rows []modRow
	for _, n := range g.Nodes {
		if n.Kind == "module" {
			devs := provided[n.ID]
			sort.Strings(devs)
			rows = append(rows, modRow{n, devs})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].n.Label < rows[j].n.Label })
	for _, r := range rows {
		deps := r.n.Attrs["depends"]
		devs := ""
		if len(r.devices) > 0 {
			shown := r.devices
			more := 0
			if len(shown) > 5 {
				more = len(shown) - 5
				shown = shown[:5]
			}
			devs = "provides " + strings.Join(shown, ", ")
			if more > 0 {
				devs += fmt.Sprintf(" (+%d more)", more)
			}
		} else {
			devs = p.dim("provides —")
		}
		req := ""
		if deps != "" {
			req = "  requires " + deps
		}
		line := fmt.Sprintf("%s %-22s %-7s refs %-3s %s%s", p.fg(rgbString(model.GroupModules), "⬢"), p.bold(r.n.Label), r.n.Attrs["module_size"], r.n.Attrs["refcount"], devs, req)
		sb.WriteString(line + "\n")
	}
	if len(rows) == 0 {
		sb.WriteString(p.dim("  (no loadable modules reported)") + "\n")
	}
}

func textAliases(sb *strings.Builder, g *model.Graph, p textPainter) {
	type row struct {
		cat, label, target string
	}
	rows := []row{}
	for _, n := range g.Nodes {
		if n.Kind != "alias" {
			continue
		}
		target := n.Attrs["target"]
		tl := target
		if tn := g.Node(target); tn != nil {
			tl = tn.Label
		}
		rows = append(rows, row{n.Attrs["category"], n.Title, tl})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		ci, cj := aliasCatOrder(rows[i].cat), aliasCatOrder(rows[j].cat)
		if ci != cj {
			return ci < cj
		}
		if rows[i].cat != rows[j].cat {
			return rows[i].cat < rows[j].cat
		}
		return rows[i].label < rows[j].label
	})
	lastCat := ""
	for _, r := range rows {
		if r.cat != lastCat {
			lastCat = r.cat
			sb.WriteString(p.bold(p.fg(rgbString(model.GroupNaming), "["+r.cat+"]")) + "\n")
		}
		sb.WriteString(fmt.Sprintf("  %s %-62s %s %s\n", p.fg(rgbString(model.GroupNaming), "⌁"), r.label, p.dim("→"), r.target))
	}
	if len(rows) == 0 {
		sb.WriteString(p.dim("  (no aliases)") + "\n")
	}
}

func aliasCatOrder(cat string) int {
	switch {
	case strings.HasPrefix(cat, "disk/by-path"):
		return 0
	case strings.HasPrefix(cat, "disk/by-id"):
		return 1
	case strings.HasPrefix(cat, "disk/by-uuid"):
		return 2
	case strings.HasPrefix(cat, "disk/by-label"):
		return 3
	case strings.HasPrefix(cat, "disk/by-part"):
		return 4
	case strings.HasPrefix(cat, "disk/by-diskseq"):
		return 5
	case cat == "mapper":
		return 6
	case strings.HasPrefix(cat, "net/"):
		return 7
	case strings.HasPrefix(cat, "input/"):
		return 8
	case strings.HasPrefix(cat, "snd/"), strings.HasPrefix(cat, "serial/"):
		return 9
	case strings.HasPrefix(cat, "dri/"):
		return 10
	case cat == "block" || cat == "char" || cat == "rtc":
		return 11
	}
	return 12
}

// ---- small helpers ----

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:n])
	}
	return string(r[:n-1]) + "…"
}

// NaturalLess compares strings with embedded numbers in natural order.
func NaturalLess(a, b string) bool { return naturalLess(a, b) }

func naturalLess(a, b string) bool {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		ca, cb := a[i], b[j]
		if isDigit(ca) && isDigit(cb) {
			si, sj := i, j
			for i < len(a) && isDigit(a[i]) {
				i++
			}
			for j < len(b) && isDigit(b[j]) {
				j++
			}
			na, _ := strconv.Atoi(a[si:i])
			nb, _ := strconv.Atoi(b[sj:j])
			if na != nb {
				return na < nb
			}
			continue
		}
		la, lb := lowerByte(ca), lowerByte(cb)
		if la != lb {
			return la < lb
		}
		i++
		j++
	}
	return len(a)-i < len(b)-j
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
func lowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + 32
	}
	return c
}

// Detail renders a single object with all attributes and flow neighbours.
func Detail(g *model.Graph, n *model.Node, color bool) string {
	p := textPainter{color: color}
	var sb strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&sb, format, args...) }
	w("%s %s\n", p.fg(rgbString(n.Group), KindGlyph(n.Kind)), p.bold(n.Label))
	if n.Title != "" && n.Title != n.Label {
		w("  %s\n", n.Title)
	}
	meta := joinNonEmpty(" · ", n.Kind, model.GroupTitles[n.Group], "id "+n.ID)
	if n.Status != "" {
		meta += " · status " + n.Status
	}
	w("  %s\n", p.dim(meta))
	if n.Subtitle != "" {
		w("  %s\n", p.italic(n.Subtitle))
	}
	w("\n%s\n", p.bold("ATTRIBUTES"))
	for _, k := range n.SortedAttrKeys() {
		v := n.Attrs[k]
		if v == "" {
			continue
		}
		label := model.AttrDisplayName(k)
		if strings.Contains(v, "\n") {
			w("  %s:\n", p.bold(label))
			for _, line := range strings.Split(v, "\n") {
				w("    %s\n", line)
			}
		} else {
			w("  %-22s %s\n", p.bold(label)+":", v)
		}
	}
	w("\n%s\n", p.bold("UPSTREAM  (backing, parents, names that refer to this object)"))
	up := g.Upstream(n.ID, model.FlowAll)
	if len(up) == 0 {
		w("  %s\n", p.dim("(none)"))
	}
	for _, nb := range up {
		w("  %s %-9s %-30s %s\n", p.fg(rgbString(nb.Node.Group), KindGlyph(nb.Node.Kind)), p.dim("["+nb.Edge.Class+"]"), nb.Node.Label, edgeNote(nb.Edge, nb.Node))
	}
	w("\n%s\n", p.bold("DOWNSTREAM  (logical consumers, targets of aliases)"))
	down := g.Downstream(n.ID, model.FlowAll)
	if len(down) == 0 {
		w("  %s\n", p.dim("(none)"))
	}
	for _, nb := range down {
		w("  %s %-9s %-30s %s\n", p.fg(rgbString(nb.Node.Group), KindGlyph(nb.Node.Kind)), p.dim("["+nb.Edge.Class+"]"), nb.Node.Label, edgeNote(nb.Edge, nb.Node))
	}
	return sb.String()
}

func edgeNote(e *model.Edge, other *model.Node) string {
	note := e.Label
	if note == "" {
		note = e.Kind
	}
	if note == "" {
		note = other.Subtitle
	}
	return pDim(note)
}

func pDim(s string) string { return s }
