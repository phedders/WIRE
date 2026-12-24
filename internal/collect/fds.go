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
	var mounts []*model.Node
	for _, n := range c.g.Nodes {
		if n.Group == model.GroupFilesystem && n.Kind == "mount" {
			mounts = append(mounts, n)
		}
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

	foundAny := false
	for _, p := range procs {
		pid := firstNonEmpty(p.Attrs["pid"], strings.TrimPrefix(p.ID, "proc:"))
		if pid == "" || !isAllDigits(pid) {
			continue
		}
		fdDir := "proc/" + pid + "/fd"
		entries, err := os.ReadDir(c.p(fdDir))
		if err != nil {
			continue
		}
		type fdItem struct {
			num  int
			name string
		}
		var items []fdItem
		for _, de := range entries {
			if !isAllDigits(de.Name()) {
				continue
			}
			n, _ := strconv.Atoi(de.Name())
			items = append(items, fdItem{num: n, name: de.Name()})
		}
		sort.Slice(items, func(i, j int) bool { return items[i].num < items[j].num })
		added := 0
		for _, it := range items {
			if added >= maxOpenFDsPerProcess {
				break
			}
			raw := c.readlink(fdDir + "/" + it.name)
			if raw == "" || isPseudoFD(raw) || !strings.HasPrefix(raw, "/") {
				continue
			}
			path := raw
			deleted := false
			if strings.HasSuffix(path, " (deleted)") {
				deleted = true
				path = strings.TrimSuffix(path, " (deleted)")
			}
			attrs := map[string]string{
				"fd":   it.name,
				"pid":  pid,
				"path": path,
			}
			if deleted {
				attrs["deleted"] = "yes"
			}
			kindType := "file"
			size := ""
			if st, err := os.Stat(c.p(strings.TrimPrefix(path, "/"))); err == nil {
				switch {
				case st.IsDir():
					kindType = "directory"
				case st.Mode()&os.ModeNamedPipe != 0:
					kindType = "fifo"
				case st.Mode()&os.ModeSocket != 0:
					kindType = "socket"
				case st.Mode()&os.ModeCharDevice != 0:
					kindType = "char device"
				case st.Mode()&os.ModeDevice != 0:
					kindType = "block device"
				default:
					kindType = "regular file"
				}
				if st.Mode().IsRegular() || st.IsDir() {
					size = humanSize(uint64(maxInt64(0, st.Size())))
				}
				attrs["mode"] = st.Mode().String()
				attrs["modified"] = st.ModTime().Format(time.RFC3339)
				if st.Mode()&os.ModeDevice != 0 {
					if sys, ok := st.Sys().(*syscall.Stat_t); ok {
						maj := (sys.Rdev >> 8) & 0xfff
						min := (sys.Rdev & 0xff) | ((sys.Rdev >> 12) & 0xfff00)
						attrs["device_node"] = fmt.Sprintf("%d:%d", maj, min)
					}
				}
			}
			attrs["type"] = kindType
			setFD := func(k, v string) {
				if v = strings.TrimSpace(v); v != "" {
					attrs[k] = v
				}
			}
			setFD("size", size)

			mount, mp := findMountForPath(path, mounts)
			var fsNode, devNode *model.Node
			if mount != nil {
				setFD("mountpoint", mp)
				fsNode, devNode = c.backingForMount(mount)
				if fsNode != nil {
					setFD("filesystem", firstNonEmpty(fsNode.Attrs["fstype"], fsNode.Label))
				}
				if devNode != nil {
					setFD("device", firstNonEmpty(devNode.Attrs["dev"], devNode.Label))
					if size == "" && kindType == "block device" && devNode.Attrs["size"] != "" {
						setFD("size", devNode.Attrs["size"])
					}
				}
			}
			// Device nodes (/dev/sdX, /dev/dm-N, /dev/tty*, ...) link directly.
			if dn := c.deviceNodeForPath(path); dn != nil {
				devNode = dn
				setFD("device", firstNonEmpty(dn.Attrs["dev"], dn.Label))
			}

			id := "fd:" + pid + ":" + it.name
			label := fmt.Sprintf("fd %s %s", it.name, path)
			if deleted {
				label += " (deleted)"
			}
			sub := joinNonEmpty(" · ", kindType, size, attrs["mountpoint"], attrs["filesystem"])
			title := fmt.Sprintf("open file descriptor %s of pid %s: %s", it.name, pid, path)
			if deleted {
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
			if mount != nil {
				c.g.AddEdge(mount.ID, id, "hosts open file", model.ClassData, "fd-mount")
			}
			if fsNode != nil {
				c.g.AddEdge(fsNode.ID, id, "filesystem", model.ClassData, "fd-fs")
			}
			if devNode != nil {
				c.g.AddEdge(devNode.ID, id, "device", model.ClassData, "fd-device")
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
