package collect

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"wire/internal/model"
)

type fsInfo struct {
	id         string
	key        string
	fstype     string
	uuid       string
	label      string
	fsver      string
	source     string
	dev        string
	blockIDs   []string
	blockNames []string
	virtual    bool
	network    bool
	mounts     []*mountInfo
	bcachefs   bool
	multi      bool
}

type mountInfo struct {
	id          string
	parentID    string
	dev         string
	root        string
	mountpoint  string
	options     string
	fstype      string
	source      string
	superOpts   string
	shared      string
	master      string
	propagation string
	nodeID      string
	fsID        string
}

func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func (c *collector) collectFilesystems() {
	c.g.Source("/proc/self/mountinfo")
	c.g.Source("/proc/swaps")
	c.g.Source("/sys/fs/bcachefs")
	// 1. Filesystems detected on block devices (mounted or not), in a stable
	// order so multi-device labels/versions do not depend on map iteration.
	blockNames := make([]string, 0, len(c.blockBySys))
	for n := range c.blockBySys {
		blockNames = append(blockNames, n)
	}
	sort.Strings(blockNames)
	for _, n := range blockNames {
		c.fsFromBlock(c.blockBySys[n])
	}
	// 2. bcachefs kernel registry (also catches members udev did not label).
	c.collectBcachefsSysfs()
	// 3. Mounts (all filesystems, including virtual, pseudo, network and FUSE).
	c.collectMounts()
	// 4. Swap areas.
	c.collectSwaps()
	// 5. fstab annotations and not-mounted entries.
	c.collectFstab()
	// 6. Final subtitle/attribute refresh.
	c.refreshFilesystemNodes()
}

func (c *collector) fsFromBlock(bi *blockInfo) *fsInfo {
	ft := bi.fstype
	if ft == "" || ft == "LVM2_member" || ft == "linux_raid_member" || ft == "swap" {
		return nil
	}
	if bi.kind == "lv" || bi.kind == "dm" || bi.kind == "disk" || bi.kind == "part" || bi.kind == "md" || bi.kind == "loop" || bi.kind == "zram" {
		// handled below
	} else {
		return nil
	}
	uuid := bi.uuid
	if ft == "bcachefs" && bi.bcachefsFS != "" {
		uuid = bi.bcachefsFS
	}
	key := ""
	multi := false
	switch ft {
	case "bcachefs":
		multi = true
		if uuid != "" {
			key = "bcachefs:" + uuid
		} else {
			key = "bcachefs:dev:" + bi.name
		}
	case "btrfs":
		multi = true
		if uuid != "" {
			key = "btrfs:" + uuid
		} else {
			key = "btrfs:dev:" + bi.name
		}
	case "crypto_LUKS":
		if uuid != "" {
			key = "luks:" + uuid
		} else {
			key = "luks:dev:" + bi.name
		}
	default:
		if uuid != "" {
			key = ft + ":" + uuid
		} else {
			key = ft + ":dev:" + bi.name
		}
	}
	if fi, ok := c.fsNodes[key]; ok {
		fi.addBlock(bi)
		c.blockFS[bi.id] = fi.id
		// Subsequent devices of a multi-device filesystem still need their
		// member edge (the first device created the filesystem node).
		c.g.AddEdge(bi.id, fi.id, fsEdgeLabel(ft), model.ClassData, "filesystem")
		// Keep the newest filesystem version for the shared node.
		if versionGreater(bi.fsver, fi.fsver) {
			fi.fsver = bi.fsver
			c.g.SetAttr(fi.id, "fsver", bi.fsver)
		}
		if fi.label == "" && bi.label != "" {
			fi.label = bi.label
			c.g.SetAttr(fi.id, "label", bi.label)
		}
		return fi
	}
	fi := &fsInfo{
		id: "fs:" + key, key: key, fstype: ft, uuid: uuid, label: bi.label,
		fsver: bi.fsver, source: "/dev/" + bi.name, multi: multi,
		bcachefs: ft == "bcachefs",
	}
	fi.addBlock(bi)
	c.fsNodes[key] = fi
	c.blockFS[bi.id] = fi.id
	label := fsLabel(fi)
	title := fsTitle(fi)
	attrs := map[string]string{
		"fstype": ft, "uuid": uuid, "label": bi.label, "fsver": bi.fsver,
		"state": "unmounted", "members": "/dev/" + bi.name,
	}
	if ft == "crypto_LUKS" {
		attrs["type"] = "LUKS encrypted container"
	}
	c.g.AddNode(&model.Node{
		ID: fi.id, Kind: "fs", Group: model.GroupFilesystem, Label: label,
		Title: title, Subtitle: joinNonEmpty(" · ", ft, bi.fsver, bi.label, "unmounted"),
		Status: "inactive", Attrs: attrs,
	})
	c.g.AddEdge(bi.id, fi.id, fsEdgeLabel(ft), model.ClassData, "filesystem")
	// LUKS container -> dm-crypt mapping.
	if ft == "crypto_LUKS" {
		for _, dm := range c.blockBySys {
			if dm.kind != "dm" || dm.dmType != "crypt" {
				continue
			}
			for _, s := range dm.slaves {
				if s == bi.name {
					c.g.AddEdge(fi.id, dm.id, "unlocked by", model.ClassData, "luks")
				}
			}
		}
	}
	return fi
}

func (fi *fsInfo) addBlock(bi *blockInfo) {
	for _, id := range fi.blockIDs {
		if id == bi.id {
			return
		}
	}
	fi.blockIDs = append(fi.blockIDs, bi.id)
	fi.blockNames = append(fi.blockNames, bi.name)
}

func fsEdgeLabel(ft string) string {
	switch ft {
	case "bcachefs", "btrfs":
		return "member of"
	case "crypto_LUKS":
		return "LUKS container"
	}
	return "filesystem"
}

func fsLabel(fi *fsInfo) string {
	switch fi.fstype {
	case "bcachefs":
		if fi.uuid != "" {
			return "bcachefs " + shortUUID(fi.uuid)
		}
		return "bcachefs " + fi.blockNames[0]
	case "btrfs":
		if fi.uuid != "" {
			return "btrfs " + shortUUID(fi.uuid)
		}
		return "btrfs " + fi.blockNames[0]
	case "crypto_LUKS":
		if fi.uuid != "" {
			return "LUKS " + shortUUID(fi.uuid)
		}
		return "LUKS " + fi.blockNames[0]
	}
	if fi.label != "" {
		return fi.fstype + " " + fi.label
	}
	if fi.uuid != "" {
		return fi.fstype + " " + shortUUID(fi.uuid)
	}
	return fi.fstype
}

func fsTitle(fi *fsInfo) string {
	t := fi.fstype + " filesystem"
	if fi.uuid != "" {
		t += " " + fi.uuid
	}
	if fi.label != "" {
		t += " (" + fi.label + ")"
	}
	return t
}

func (c *collector) collectBcachefsSysfs() {
	for _, dir := range c.dirs("sys/fs/bcachefs") {
		uuid := filepath.Base(dir)
		fsID := "fs:bcachefs:" + uuid
		fsNode := c.g.Node(fsID)
		fsDir := "sys/fs/bcachefs/" + uuid
		for _, devDir := range c.dirs(fsDir) {
			devName := filepath.Base(devDir)
			if !strings.HasPrefix(devName, "dev-") {
				continue
			}
			blk := c.readlink(devDir + "/block")
			if blk == "" {
				continue
			}
			blkName := filepath.Base(blk)
			bi := c.blockBySys[blkName]
			if bi == nil {
				continue
			}
			if fsNode == nil {
				// Create a filesystem node from the kernel registry.
				fi := &fsInfo{id: fsID, key: "bcachefs:" + uuid, fstype: "bcachefs", uuid: uuid, bcachefs: true, multi: true}
				fi.addBlock(bi)
				c.fsNodes[fi.key] = fi
				c.blockFS[bi.id] = fi.id
				fsNode = c.g.AddNode(&model.Node{
					ID: fsID, Kind: "fs", Group: model.GroupFilesystem, Label: "bcachefs " + shortUUID(uuid),
					Title: "bcachefs filesystem " + uuid, Subtitle: "bcachefs", Status: "active",
					Attrs: map[string]string{"fstype": "bcachefs", "uuid": uuid, "state": "unmounted"},
				})
				c.g.AddEdge(bi.id, fsID, "member of", model.ClassData, "filesystem")
			}
			if c.blockFS[bi.id] == "" {
				c.blockFS[bi.id] = fsID
				c.g.AddEdge(bi.id, fsID, "member of", model.ClassData, "filesystem")
			}
			// Member details.
			idx := strings.TrimPrefix(devName, "dev-")
			attrs := map[string]string{
				"member_index":   idx,
				"member_uuid":    c.read(devDir + "/uuid"),
				"bcachefs_label": c.read(devDir + "/label"),
				"bcachefs_state": c.read(devDir + "/state"),
				"durability":     c.read(devDir + "/durability"),
				"data_allowed":   c.read(devDir + "/data_allowed"),
				"bucket_size":    c.read(devDir + "/bucket_size"),
				"nbuckets":       c.read(devDir + "/nbuckets"),
				"first_bucket":   c.read(devDir + "/first_bucket"),
				"has_data":       c.read(devDir + "/has_data"),
				"io_errors":      c.read(devDir + "/io_errors"),
				"rotational":     c.read(devDir + "/rotational"),
				"failure_domain": c.read(devDir + "/failure_domain"),
				"discard":        c.read(devDir + "/discard"),
				"congested":      c.read(devDir + "/congested"),
			}
			for k, v := range attrs {
				if v != "" {
					c.g.SetAttr(bi.id, k, v)
				}
			}
			c.g.SetAttr(bi.id, "bcachefs_dev", devName)
			c.g.SetAttr(bi.id, "bcachefs_fs", uuid)
			c.g.SetAttr(fsID, "bcachefs_minor", c.read(fsDir+"/minor"))
			c.g.SetAttr(fsID, "bcachefs_recovery", firstLine(c.read(fsDir+"/recovery_status")))
			c.g.SetAttr(fsID, "bcachefs_reconcile", firstLine(c.read(fsDir+"/reconcile_status")))
			c.g.SetAttr(fsID, "bcachefs_errors", firstLine(c.read(fsDir+"/errors")))
			c.g.SetAttr(fsID, "bcachefs_btree_cache", c.read(fsDir+"/btree_cache_size"))
		}
	}
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 160 {
		s = s[:159] + "…"
	}
	return s
}

// addMountUsage fills disk block and inode usage attributes for a mounted
// filesystem using statfs on the rooted mountpoint. Returns a compact summary.
func (c *collector) addMountUsage(attrs map[string]string, mountpoint string) string {
	var st syscall.Statfs_t
	if err := syscall.Statfs(c.p(mountpoint), &st); err != nil {
		return ""
	}
	bsize := uint64(st.Bsize)
	if bsize == 0 {
		bsize = 1
	}
	total := st.Blocks * bsize
	free := st.Bfree * bsize
	avail := st.Bavail * bsize
	if free > total {
		free = total
	}
	used := total - free
	if avail > total {
		avail = total
	}
	diskPct := 0.0
	if total > 0 {
		// Match df: used / (used + available for unprivileged users).
		denom := used + avail
		if denom > 0 {
			diskPct = 100 * float64(used) / float64(denom)
		}
	}
	attrs["disk_size"] = humanSize(total)
	attrs["disk_used"] = humanSize(used)
	attrs["disk_available"] = humanSize(avail)
	attrs["disk_use_percent"] = fmt.Sprintf("%.1f%%", diskPct)

	inodeTotal := uint64(st.Files)
	inodeFree := uint64(st.Ffree)
	if inodeFree > inodeTotal {
		inodeFree = inodeTotal
	}
	if inodeTotal > 0 {
		inodeUsed := inodeTotal - inodeFree
		inodePct := 100 * float64(inodeUsed) / float64(inodeTotal)
		attrs["inode_total"] = strconv.FormatUint(inodeTotal, 10)
		attrs["inode_used"] = strconv.FormatUint(inodeUsed, 10)
		attrs["inode_free"] = strconv.FormatUint(inodeFree, 10)
		attrs["inode_use_percent"] = fmt.Sprintf("%.1f%%", inodePct)
		return joinNonEmpty(" · ", attrs["disk_use_percent"]+" disk used", attrs["inode_use_percent"]+" inodes used")
	}
	return attrs["disk_use_percent"] + " disk used"
}

func (c *collector) collectMounts() {
	lines := c.readLines("proc/self/mountinfo")
	if len(lines) == 0 {
		c.g.Warn("/proc/self/mountinfo is not readable; mount information is unavailable.")
		return
	}
	var mounts []*mountInfo
	for _, line := range lines {
		f := strings.Fields(line)
		if len(f) < 10 {
			continue
		}
		sep := -1
		for i, x := range f {
			if x == "-" {
				sep = i
				break
			}
		}
		if sep < 0 || sep+3 >= len(f) {
			continue
		}
		mi := &mountInfo{
			id: f[0], parentID: f[1], dev: f[2], root: unescapeMount(f[3]),
			mountpoint: unescapeMount(f[4]), options: f[5],
			fstype: f[sep+1], source: unescapeMount(f[sep+2]), superOpts: f[sep+3],
		}
		for _, opt := range f[6:sep] {
			switch {
			case strings.HasPrefix(opt, "shared:"):
				mi.shared = strings.TrimPrefix(opt, "shared:")
			case strings.HasPrefix(opt, "master:"):
				mi.master = strings.TrimPrefix(opt, "master:")
			case strings.HasPrefix(opt, "propagate_from:"):
				mi.propagation = opt
			}
		}
		mounts = append(mounts, mi)
	}
	// Create/find filesystem nodes for every mount.
	for _, mi := range mounts {
		fi := c.fsForMount(mi)
		if fi == nil {
			continue
		}
		mi.fsID = fi.id
		fi.mounts = append(fi.mounts, mi)
	}
	// Create mount nodes and edges.
	for _, mi := range mounts {
		if mi.fsID == "" {
			continue
		}
		mi.nodeID = "mnt:" + mi.id
		attrs := map[string]string{
			"mount_id": mi.id, "parent_id": mi.parentID, "mountpoint": mi.mountpoint,
			"root": mi.root, "options": mi.options, "fstype": mi.fstype,
			"source": mi.source, "super_options": mi.superOpts, "dev": mi.dev,
			"fs_id": mi.fsID, "state": "mounted",
		}
		usageSummary := c.addMountUsage(attrs, mi.mountpoint)
		sub := joinNonEmpty(" · ", mi.fstype, mi.source, firstOpt(mi.options), usageSummary)
		if mi.shared != "" {
			attrs["shared"] = mi.shared
		}
		if mi.master != "" {
			attrs["master"] = mi.master
		}
		if mi.propagation != "" {
			attrs["propagation"] = mi.propagation
		}
		// Overlayfs options are useful to expose directly.
		if mi.fstype == "overlay" {
			for _, kv := range strings.Split(mi.superOpts, ",") {
				if k, v, ok := strings.Cut(kv, "="); ok && (k == "lowerdir" || k == "upperdir" || k == "workdir") {
					attrs[k] = v
				}
			}
		}
		c.g.AddNode(&model.Node{
			ID: mi.nodeID, Kind: "mount", Group: model.GroupFilesystem, Label: mi.mountpoint,
			Title: "mount " + mi.mountpoint, Subtitle: sub, Status: "active", Attrs: attrs,
		})
		c.g.AddEdge(mi.fsID, mi.nodeID, "mounted at", model.ClassData, "mount")
		c.mountsByID[mi.id] = mi
	}
	for _, mi := range mounts {
		if mi.nodeID == "" {
			continue
		}
		if p := c.mountsByID[mi.parentID]; p != nil && p.nodeID != "" {
			c.g.AddEdge(p.nodeID, mi.nodeID, "submount", model.ClassData, "mount-parent")
		}
	}
}

func firstOpt(opts string) string {
	if i := strings.IndexByte(opts, ','); i >= 0 {
		return opts[:i]
	}
	return opts
}

func (c *collector) fsForMount(mi *mountInfo) *fsInfo {
	// Multi-device filesystems (bcachefs, btrfs) are mounted through an
	// anonymous pseudo device (for example 0:32), so first resolve the mount
	// source path (e.g. /dev/dm-3) back to its block device.
	var bi *blockInfo
	if strings.HasPrefix(mi.source, "/dev/") {
		base := filepath.Base(mi.source)
		bi = c.blockBySys[base]
		if bi == nil {
			if r := c.real(strings.TrimPrefix(mi.source, "/")); r != "" {
				bi = c.blockBySys[filepath.Base(r)]
			}
		}
	}
	if bi == nil {
		bi = c.blockByDev[mi.dev]
	}
	// Block-backed mount: the mountinfo major:minor or source identifies the
	// block device.
	if bi != nil {
		if id := c.blockFS[bi.id]; id != "" {
			if fi := c.fsNodes[strings.TrimPrefix(id, "fs:")]; fi != nil {
				return fi
			}
		}
		// The block device was not labelled by udev (or has no probed fs).
		// Create a filesystem node from mountinfo and attach it to the block.
		key := mi.fstype + ":" + mi.dev
		if bi.uuid != "" {
			key = mi.fstype + ":" + bi.uuid
		}
		if fi, ok := c.fsNodes[key]; ok {
			fi.addBlock(bi)
			c.blockFS[bi.id] = fi.id
			c.g.AddEdge(bi.id, fi.id, fsEdgeLabel(mi.fstype), model.ClassData, "filesystem")
			return fi
		}
		fi := &fsInfo{id: "fs:" + key, key: key, fstype: mi.fstype, uuid: bi.uuid, label: bi.label, fsver: bi.fsver, source: "/dev/" + bi.name}
		fi.addBlock(bi)
		c.fsNodes[key] = fi
		c.blockFS[bi.id] = fi.id
		c.g.AddNode(&model.Node{
			ID: fi.id, Kind: "fs", Group: model.GroupFilesystem, Label: fsLabel(fi),
			Title: fsTitle(fi), Subtitle: joinNonEmpty(" · ", mi.fstype, bi.label, "mounted"),
			Status: "active",
			Attrs: map[string]string{
				"fstype": mi.fstype, "uuid": bi.uuid, "label": bi.label, "fsver": bi.fsver,
				"state": "mounted", "members": "/dev/" + bi.name,
			},
		})
		c.g.AddEdge(bi.id, fi.id, fsEdgeLabel(mi.fstype), model.ClassData, "filesystem")
		return fi
	}
	// Virtual / pseudo / network / FUSE filesystem: identify by superblock
	// (major:minor), type and source.
	key := "vfs:" + mi.fstype + ":" + mi.dev + ":" + mi.source
	if fi, ok := c.fsNodes[key]; ok {
		return fi
	}
	fi := &fsInfo{id: "fs:" + key, key: key, fstype: mi.fstype, source: mi.source, dev: mi.dev, virtual: true}
	fi.network = isNetworkFS(mi.fstype)
	c.fsNodes[key] = fi
	label := mi.fstype
	if fi.network {
		label = mi.fstype + " " + mi.source
	} else if mi.fstype == "overlay" {
		label = "overlay"
	} else if mi.source != "" && mi.source != mi.fstype && mi.source != "none" {
		label = mi.fstype + " " + mi.source
	}
	title := mi.fstype + " filesystem"
	if mi.source != "" && mi.source != "none" {
		title += " (" + mi.source + ")"
	}
	attrs := map[string]string{
		"fstype": mi.fstype, "source": mi.source, "dev": mi.dev, "state": "mounted",
	}
	if fi.network {
		attrs["type"] = "network filesystem"
	} else if strings.HasPrefix(mi.fstype, "fuse") {
		attrs["type"] = "FUSE filesystem"
	} else {
		attrs["type"] = "virtual filesystem"
	}
	c.g.AddNode(&model.Node{
		ID: fi.id, Kind: "fs", Group: model.GroupFilesystem, Label: label,
		Title: title, Subtitle: joinNonEmpty(" · ", mi.fstype, mi.source, "mounted"),
		Status: "active", Attrs: attrs,
	})
	return fi
}

func isNetworkFS(ft string) bool {
	switch ft {
	case "nfs", "nfs4", "cifs", "smb3", "ceph", "9p", "afs", "kafs", "orangefs", "glusterfs", "lustre", "davfs", "fuse.sshfs", "fuse.rclone", "fuse.smbnetfs", "fuse.s3fs", "fuse.glusterfs", "ncpfs":
		return true
	}
	return false
}

func (c *collector) collectSwaps() {
	lines := c.readLines("proc/swaps")
	if len(lines) == 0 {
		return
	}
	for _, line := range lines[1:] {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		filename := unescapeMount(f[0])
		swapType := f[1]
		sizeKB, _ := strconv.ParseUint(f[2], 10, 64)
		usedKB, _ := strconv.ParseUint(f[3], 10, 64)
		prio := ""
		if len(f) > 4 {
			prio = f[4]
		}
		target := ""
		// Resolve the swap file/device to a block node.
		if strings.HasPrefix(filename, "/dev/") {
			base := filepath.Base(filename)
			if bi := c.blockBySys[base]; bi != nil {
				target = bi.id
			} else if r := c.real(strings.TrimPrefix(filename, "/")); r != "" {
				base = filepath.Base(r)
				if bi := c.blockBySys[base]; bi != nil {
					target = bi.id
				}
			}
		}
		key := strings.TrimPrefix(filename, "/")
		id := "swap:" + key
		attrs := map[string]string{
			"swap_type": swapType, "size": humanSize(sizeKB * 1024), "used": humanSize(usedKB * 1024),
			"priority": prio, "filename": filename, "state": "active",
		}
		c.g.AddNode(&model.Node{
			ID: id, Kind: "swap", Group: model.GroupFilesystem, Label: "swap " + filename,
			Title: "swap area " + filename, Subtitle: joinNonEmpty(" · ", swapType, humanSize(sizeKB*1024), "used "+humanSize(usedKB*1024)),
			Status: "active", Attrs: attrs,
		})
		if target != "" {
			c.g.AddEdge(target, id, "swap area", model.ClassData, "swap")
			c.g.SetAttr(target, "swap", "yes")
		}
	}
}

func (c *collector) collectFstab() {
	lines := c.readLines("etc/fstab")
	if len(lines) == 0 {
		return
	}
	c.g.Source("/etc/fstab")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		spec, mp, ft := f[0], unescapeMount(f[1]), f[2]
		opts := ""
		if len(f) > 3 {
			opts = f[3]
		}
		// Find a matching filesystem node.
		var match *model.Node
		for _, n := range c.g.Nodes {
			if n.Kind != "fs" {
				continue
			}
			switch {
			case strings.HasPrefix(spec, "UUID="):
				if n.Attrs["uuid"] == strings.TrimPrefix(spec, "UUID=") {
					match = n
				}
			case strings.HasPrefix(spec, "LABEL="):
				if n.Attrs["label"] == strings.TrimPrefix(spec, "LABEL=") {
					match = n
				}
			case strings.HasPrefix(spec, "PARTUUID="):
				pu := strings.TrimPrefix(spec, "PARTUUID=")
				for _, bi := range c.blockBySys {
					if bi.partuuid == pu {
						if id := c.blockFS[bi.id]; id != "" {
							match = c.g.Node(id)
						}
					}
				}
			case strings.HasPrefix(spec, "/dev/"):
				base := filepath.Base(spec)
				if bi := c.blockBySys[base]; bi != nil {
					if id := c.blockFS[bi.id]; id != "" {
						match = c.g.Node(id)
					}
				}
				// /dev/mapper/<name> and /dev/<vg>/<lv> resolve via dm name.
				if match == nil {
					want := ""
					parts := strings.Split(strings.TrimPrefix(spec, "/dev/"), "/")
					if len(parts) == 2 {
						if parts[0] == "mapper" {
							want = parts[1]
						} else {
							want = parts[0] + "-" + strings.ReplaceAll(parts[1], "-", "--")
						}
					}
					if want != "" {
						for _, bi := range c.blockBySys {
							if (bi.kind == "lv" || bi.kind == "dm") && bi.dmName == want {
								if id := c.blockFS[bi.id]; id != "" {
									match = c.g.Node(id)
								}
							}
						}
					}
				}
			}
			if match != nil {
				break
			}
		}
		if match != nil {
			c.g.SetAttr(match.ID, "fstab", spec+" "+mp+" "+ft)
			c.g.SetAttr(match.ID, "fstab_options", opts)
			// Annotate the matching mount node as well.
			for _, n := range c.g.Nodes {
				if n.Kind == "mount" && n.Attrs["mountpoint"] == mp && n.Attrs["fs_id"] == match.ID {
					c.g.SetAttr(n.ID, "fstab", spec+" "+mp+" "+ft)
					c.g.SetAttr(n.ID, "fstab_options", opts)
				}
			}
			continue
		}
		// Not mounted and not discoverable as a block filesystem: keep it as
		// an fstab entry so the map still shows the configured filesystem.
		if ft == "swap" || ft == "none" || strings.HasPrefix(ft, "nfs") || ft == "cifs" || ft == "smb3" {
			// Still useful: create a pending fstab node.
		}
		id := "fstab:" + sanitizeID(spec) + ":" + sanitizeID(mp)
		c.g.AddNode(&model.Node{
			ID: id, Kind: "fstab", Group: model.GroupFilesystem, Label: mp,
			Title: "fstab entry " + spec + " → " + mp, Subtitle: joinNonEmpty(" · ", ft, spec, "not mounted"),
			Status: "inactive",
			Attrs: map[string]string{
				"spec": spec, "mountpoint": mp, "fstype": ft, "options": opts, "state": "not mounted",
			},
		})
	}
}

func (c *collector) refreshFilesystemNodes() {
	for _, fi := range c.fsNodes {
		n := c.g.Node(fi.id)
		if n == nil {
			continue
		}
		var mps []string
		for _, mi := range fi.mounts {
			mps = append(mps, mi.mountpoint)
		}
		sort.Strings(mps)
		if len(mps) > 0 {
			n.Attrs["mountpoints"] = strings.Join(mps, ", ")
			n.Attrs["state"] = "mounted"
			n.Status = "active"
		}
		if len(fi.blockNames) > 0 {
			n.Attrs["members"] = strings.Join(fi.blockNames, ", ")
			n.Attrs["member_count"] = strconv.Itoa(len(fi.blockNames))
		}
		if fi.bcachefs {
			n.Attrs["bcachefs_fs_uuid"] = fi.uuid
		}
		// Subtitle.
		var parts []string
		parts = append(parts, fi.fstype)
		if fi.fsver != "" {
			parts = append(parts, fi.fsver)
		}
		if fi.label != "" {
			parts = append(parts, fi.label)
		}
		if len(fi.blockNames) > 1 {
			parts = append(parts, fmt.Sprintf("%d devices", len(fi.blockNames)))
		}
		if len(mps) > 0 {
			if len(mps) == 1 {
				parts = append(parts, "mounted at "+mps[0])
			} else {
				parts = append(parts, fmt.Sprintf("mounted at %d paths", len(mps)))
			}
		} else {
			parts = append(parts, "unmounted")
		}
		n.Subtitle = joinNonEmpty(" · ", parts...)
		// Update member block subtitles with mountpoints where useful.
		for _, bid := range fi.blockIDs {
			bn := c.g.Node(bid)
			if bn == nil {
				continue
			}
			if len(mps) > 0 {
				bn.Attrs["mountpoints"] = strings.Join(mps, ", ")
			}
			if fi.bcachefs {
				// Keep the member's own subtitle but mention its bcachefs role.
				if bn.Attrs["member_index"] != "" {
					bn.Attrs["bcachefs_member"] = "member " + bn.Attrs["member_index"] + " of " + shortUUID(fi.uuid)
				}
			}
		}
	}
}

func versionGreater(a, b string) bool {
	if a == "" {
		return false
	}
	if b == "" {
		return true
	}
	fa, ea := strconv.ParseFloat(a, 64)
	fb, eb := strconv.ParseFloat(b, 64)
	if ea == nil && eb == nil {
		return fa > fb
	}
	return a > b
}
