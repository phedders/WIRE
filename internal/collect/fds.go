package collect

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"wire/internal/model"
)

const maxOpenFDsPerProcess = 64

// procFDInfo is one /proc/<pid>/fd entry cached for reuse across collectors.
type procFDInfo struct {
	name   string
	target string
}

// readProcFDs returns the cached fd symlink targets for pid. Each process fd
// directory is scanned at most once per collection run.
func (c *collector) readProcFDs(pid string) []procFDInfo {
	if c.procFDs == nil {
		c.procFDs = map[string][]procFDInfo{}
	}
	if v, ok := c.procFDs[pid]; ok {
		return v
	}
	fdRel := "proc/" + pid + "/fd"
	entries, err := os.ReadDir(c.p(fdRel))
	if err != nil {
		c.procFDs[pid] = nil
		return nil
	}
	out := make([]procFDInfo, 0, len(entries))
	for _, de := range entries {
		if !isAllDigits(de.Name()) {
			continue
		}
		out = append(out, procFDInfo{name: de.Name(), target: c.readlink(fdRel + "/" + de.Name())})
	}
	c.procFDs[pid] = out
	return out
}

func isPseudoFD(target string) bool {
	for _, p := range []string{
		"pipe:[", "socket:[", "anon_inode:", "anon_inodefs:", "memfd:",
		"eventfd:", "signalfd:", "timerfd:", "pidfd:", "inotify",
	} {
		if strings.HasPrefix(target, p) {
			return true
		}
	}
	return false
}

func findMountForPath(path string, mounts []*model.Node) (*model.Node, string) {
	var best *model.Node
	bestMP := ""
	for _, m := range mounts {
		mp := firstNonEmpty(m.Attrs["mountpoint"], m.Label)
		if mp == "" {
			continue
		}
		match := false
		if mp == "/" {
			match = strings.HasPrefix(path, "/")
		} else {
			match = path == mp || strings.HasPrefix(path, mp+"/")
		}
		if match && len(mp) > len(bestMP) {
			best, bestMP = m, mp
		}
	}
	return best, bestMP
}

func (c *collector) backingForMount(m *model.Node) (fs, dev *model.Node) {
	if m == nil {
		return nil, nil
	}
	var roots []*model.Node
	for _, e := range c.g.InEdges(m.ID) {
		if e.Class != model.ClassData {
			continue
		}
		from := c.g.Node(e.From)
		if from == nil {
			continue
		}
		if from.Group == model.GroupStorage {
			if dev == nil {
				dev = from
			}
			continue
		}
		if fs == nil && from.Kind == "fs" {
			fs = from
		}
		roots = append(roots, from)
	}
	if fs != nil {
		roots = append([]*model.Node{fs}, roots...)
	}
	seen := map[string]bool{}
	queue := roots
	for len(queue) > 0 && dev == nil {
		cur := queue[0]
		queue = queue[1:]
		if cur == nil || seen[cur.ID] {
			continue
		}
		seen[cur.ID] = true
		for _, e := range c.g.InEdges(cur.ID) {
			if e.Class != model.ClassData {
				continue
			}
			from := c.g.Node(e.From)
			if from == nil || seen[from.ID] {
				continue
			}
			if from.Group == model.GroupStorage {
				dev = from
				break
			}
			if from.Kind == "fs" || from.Kind == "mount" || from.Kind == "dm" || from.Kind == "lv" || from.Kind == "part" || from.Kind == "disk" || from.Kind == "md" || from.Kind == "lvm-pv" || from.Kind == "lvm-vg" {
				queue = append(queue, from)
			}
		}
	}
	return fs, dev
}

func (c *collector) deviceNodeForPath(path string) *model.Node {
	if !strings.HasPrefix(path, "/dev/") {
		return nil
	}
	base := strings.TrimPrefix(path, "/dev/")
	if n := c.g.Node("blk:" + base); n != nil {
		return n
	}
	for _, n := range c.g.Nodes {
		if n.Attrs == nil {
			continue
		}
		if n.Attrs["dev"] == path && (n.Group == model.GroupStorage || n.Group == model.GroupHardware || n.Group == model.GroupTTY) {
			return n
		}
		if n.Group == model.GroupStorage && n.Label == base {
			return n
		}
	}
	return nil
}

// collectOpenFiles creates file-descriptor nodes for processes and links them
// to their owning process, mount/filesystem and backing storage/hardware.
func (c *collector) collectOpenFiles() {
	type mountEntry struct {
		node *model.Node
		mp   string
	}
	var mounts []mountEntry
	for _, n := range c.g.Nodes {
		if n.Group == model.GroupFilesystem && n.Kind == "mount" {
			mp := firstNonEmpty(n.Attrs["mountpoint"], n.Label)
			if mp != "" {
				mounts = append(mounts, mountEntry{node: n, mp: mp})
			}
		}
	}
	// Longest mountpoint first, so the first prefix match is the best match.
	sort.SliceStable(mounts, func(i, j int) bool { return len(mounts[i].mp) > len(mounts[j].mp) })
	findMount := func(path string) (*model.Node, string) {
		for _, me := range mounts {
			if me.mp == "/" {
				if strings.HasPrefix(path, "/") {
					return me.node, me.mp
				}
				continue
			}
			if path == me.mp || strings.HasPrefix(path, me.mp+"/") {
				return me.node, me.mp
			}
		}
		return nil, ""
	}

	// Index device-path nodes once (used for /dev/* FDs and direct device FDs).
	deviceByPath := map[string]*model.Node{}
	for _, n := range c.g.Nodes {
		if n.Attrs == nil {
			continue
		}
		dev := n.Attrs["dev"]
		if dev == "" {
			continue
		}
		if _, exists := deviceByPath[dev]; !exists && (n.Group == model.GroupStorage || n.Group == model.GroupHardware || n.Group == model.GroupTTY) {
			deviceByPath[dev] = n
		}
	}
	for _, n := range c.g.Nodes {
		if n.Group != model.GroupStorage || n.Attrs == nil || n.Attrs["dev"] != "" {
			continue
		}
		p := "/dev/" + n.Label
		if _, exists := deviceByPath[p]; !exists {
			deviceByPath[p] = n
		}
	}
	findDevice := func(path string) *model.Node {
		if !strings.HasPrefix(path, "/dev/") {
			return nil
		}
		base := strings.TrimPrefix(path, "/dev/")
		if n := c.g.Node("blk:" + base); n != nil {
			return n
		}
		return deviceByPath[path]
	}

	type mountBacking struct {
		fs, dev *model.Node
	}
	backingCache := map[string]mountBacking{}
	getBacking := func(m *model.Node) (fs, dev *model.Node) {
		if m == nil {
			return nil, nil
		}
		if b, ok := backingCache[m.ID]; ok {
			return b.fs, b.dev
		}
		f, d := c.backingForMount(m)
		backingCache[m.ID] = mountBacking{f, d}
		return f, d
	}

	var procs []*model.Node
	for _, n := range c.g.Nodes {
		if n.Kind == "process" {
			procs = append(procs, n)
		}
	}
	sort.SliceStable(procs, func(i, j int) bool {
		pi, _ := strconv.Atoi(procs[i].Attrs["pid"])
		pj, _ := strconv.Atoi(procs[j].Attrs["pid"])
		if pi != pj {
			return pi < pj
		}
		return procs[i].ID < procs[j].ID
	})

	// Resolve each distinct fd target (stat, mount/fs/device lookup) once even
	// when many processes share the same file (libraries, devices, logs, ...).
	type targetInfo struct {
		path       string
		deleted    bool
		kindType   string
		size       string
		mode       string
		modified   string
		deviceNode string
		mount      *model.Node
		mountpoint string
		fsNode     *model.Node
		devNode    *model.Node
	}
	targetCache := map[string]*targetInfo{}
	resolveTarget := func(raw string) *targetInfo {
		if info, ok := targetCache[raw]; ok {
			return info
		}
		path := raw
		deleted := false
		if strings.HasSuffix(path, " (deleted)") {
			deleted = true
			path = strings.TrimSuffix(path, " (deleted)")
		}
		info := &targetInfo{path: path, deleted: deleted, kindType: "file"}
		if st, err := os.Stat(c.p(strings.TrimPrefix(path, "/"))); err == nil {
			switch {
			case st.IsDir():
				info.kindType = "directory"
			case st.Mode()&os.ModeNamedPipe != 0:
				info.kindType = "fifo"
			case st.Mode()&os.ModeSocket != 0:
				info.kindType = "socket"
			case st.Mode()&os.ModeCharDevice != 0:
				info.kindType = "char device"
			case st.Mode()&os.ModeDevice != 0:
				info.kindType = "block device"
			default:
				info.kindType = "regular file"
			}
			if st.Mode().IsRegular() || st.IsDir() {
				info.size = humanSize(uint64(maxInt64(0, st.Size())))
			}
			info.mode = st.Mode().String()
			info.modified = st.ModTime().Format(time.RFC3339)
			if st.Mode()&os.ModeDevice != 0 {
				if sys, ok := st.Sys().(*syscall.Stat_t); ok {
					maj := (sys.Rdev >> 8) & 0xfff
					min := (sys.Rdev & 0xff) | ((sys.Rdev >> 12) & 0xfff00)
					info.deviceNode = fmt.Sprintf("%d:%d", maj, min)
				}
			}
		}
		info.mount, info.mountpoint = findMount(path)
		if info.mount != nil {
			info.fsNode, info.devNode = getBacking(info.mount)
			if info.size == "" && info.kindType == "block device" && info.devNode != nil {
				info.size = info.devNode.Attrs["size"]
			}
		}
		if dn := findDevice(path); dn != nil {
			info.devNode = dn
		}
		targetCache[raw] = info
		return info
	}

	foundAny := false
	for _, p := range procs {
		pid := firstNonEmpty(p.Attrs["pid"], strings.TrimPrefix(p.ID, "proc:"))
		if pid == "" || !isAllDigits(pid) {
			continue
		}
		fds := c.readProcFDs(pid)
		if len(fds) == 0 {
			continue
		}
		type fdItem struct {
			num  int
			name string
			raw  string
		}
		items := make([]fdItem, 0, len(fds))
		for _, info := range fds {
			n, err := strconv.Atoi(info.name)
			if err != nil {
				continue
			}
			items = append(items, fdItem{num: n, name: info.name, raw: info.target})
		}
		sort.Slice(items, func(i, j int) bool { return items[i].num < items[j].num })
		added := 0
		for _, it := range items {
			if added >= maxOpenFDsPerProcess {
				break
			}
			raw := it.raw
			if raw == "" || isPseudoFD(raw) || !strings.HasPrefix(raw, "/") {
				continue
			}
			info := resolveTarget(raw)
			attrs := map[string]string{
				"fd":   it.name,
				"pid":  pid,
				"path": info.path,
			}
			if info.deleted {
				attrs["deleted"] = "yes"
			}
			attrs["type"] = info.kindType
			if info.size != "" {
				attrs["size"] = info.size
			}
			if info.mode != "" {
				attrs["mode"] = info.mode
			}
			if info.modified != "" {
				attrs["modified"] = info.modified
			}
			if info.deviceNode != "" {
				attrs["device_node"] = info.deviceNode
			}
			if info.mount != nil {
				attrs["mountpoint"] = info.mountpoint
				if info.fsNode != nil {
					if v := firstNonEmpty(info.fsNode.Attrs["fstype"], info.fsNode.Label); v != "" {
						attrs["filesystem"] = v
					}
				}
				if info.devNode != nil {
					if v := firstNonEmpty(info.devNode.Attrs["dev"], info.devNode.Label); v != "" {
						attrs["device"] = v
					}
				}
			}
			if info.devNode != nil {
				if v := firstNonEmpty(info.devNode.Attrs["dev"], info.devNode.Label); v != "" {
					attrs["device"] = v
				}
			}

			id := "fd:" + pid + ":" + it.name
			label := fmt.Sprintf("fd %s %s", it.name, info.path)
			if info.deleted {
				label += " (deleted)"
			}
			sub := joinNonEmpty(" · ", info.kindType, info.size, attrs["mountpoint"], attrs["filesystem"])
			title := fmt.Sprintf("open file descriptor %s of pid %s: %s", it.name, pid, info.path)
			if info.deleted {
				title += " (deleted)"
			}
			node := c.g.AddNode(&model.Node{
				ID: id, Kind: "fd", Group: model.GroupOpenFiles, Label: label,
				Title: title, Subtitle: sub, Status: "open", Attrs: attrs,
			})
			if node == nil {
				continue
			}
			c.g.AddEdge(p.ID, id, "holds open", model.ClassData, "process-fd")
			if info.mount != nil {
				c.g.AddEdge(info.mount.ID, id, "hosts open file", model.ClassData, "fd-mount")
			}
			if info.fsNode != nil {
				c.g.AddEdge(info.fsNode.ID, id, "filesystem", model.ClassData, "fd-fs")
			}
			if info.devNode != nil {
				c.g.AddEdge(info.devNode.ID, id, "device", model.ClassData, "fd-device")
			}
			added++
			foundAny = true
		}
		if added > 0 {
			c.g.SetAttr(p.ID, "open_fd_count", strconv.Itoa(added))
		}
	}
	if foundAny {
		c.g.Source("/proc/<pid>/fd (open file descriptors)")
	}
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
