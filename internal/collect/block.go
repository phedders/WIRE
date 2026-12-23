package collect

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"wire/internal/model"
)

type blockInfo struct {
	name        string
	id          string
	kind        string
	major       int
	minor       int
	dev         string
	size        uint64
	ro          bool
	removable   bool
	fstype      string
	fsver       string
	label       string
	uuid        string
	subUUID     string
	partuuid    string
	partlabel   string
	partn       string
	diskseq     string
	model       string
	serial      string
	wwid        string
	bus         string
	path        string
	dmName      string
	dmUUID      string
	dmType      string
	vg          string
	lv          string
	parent      string
	slaves      []string
	holders     []string
	mountpoints []string
	udev        map[string]string
	sysfs       string
	hwpath      string
	status      string
	bcachefsDev string // e.g. "dev-2" when registered with bcachefs
	bcachefsFS  string // fs uuid from /sys/fs/bcachefs
}

func (c *collector) loadUdev() {
	if !c.isDir("run/udev/data") {
		return
	}
	for _, name := range c.entries("run/udev/data") {
		if !strings.HasPrefix(name, "b") {
			continue
		}
		dev := strings.TrimPrefix(name, "b")
		props := map[string]string{}
		var syms []string
		for _, line := range c.readLines("run/udev/data/" + name) {
			if strings.HasPrefix(line, "E:") {
				kv := strings.TrimPrefix(line, "E:")
				if i := strings.IndexByte(kv, '='); i > 0 {
					props[kv[:i]] = udevUnescape(kv[i+1:])
				}
			} else if strings.HasPrefix(line, "S:") {
				syms = append(syms, strings.TrimPrefix(line, "S:"))
			}
		}
		c.udev[dev] = props
		c.udevSyms[dev] = syms
	}
}

func udevUnescape(s string) string {
	if !strings.Contains(s, `\x`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && s[i+1] == 'x' {
			if v, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// parseLVMName splits a device-mapper name into VG and LV. LVM escapes
// hyphens inside names by doubling them.
func parseLVMName(dm string) (vg, lv string) {
	for i := 0; i < len(dm); i++ {
		if dm[i] != '-' {
			continue
		}
		prevDash := i > 0 && dm[i-1] == '-'
		nextDash := i+1 < len(dm) && dm[i+1] == '-'
		if prevDash || nextDash {
			continue
		}
		vg = dm[:i]
		lv = strings.ReplaceAll(dm[i+1:], "--", "-")
		return vg, lv
	}
	return "", dm
}

func (c *collector) collectBlock() {
	c.g.Source("/sys/class/block")
	c.loadUdev()
	names := c.entries("sys/class/block")
	// First pass: read all attributes.
	for _, name := range names {
		bi := c.readBlock(name)
		if bi == nil {
			continue
		}
		c.blockByDev[bi.dev] = bi
		c.blockBySys[bi.name] = bi
	}
	// Second pass: create nodes and structural edges.
	for _, name := range names {
		bi := c.blockBySys[name]
		if bi == nil {
			continue
		}
		c.createBlockNode(bi)
	}
	for _, name := range names {
		bi := c.blockBySys[name]
		if bi == nil {
			continue
		}
		if bi.parent != "" {
			if p := c.blockBySys[bi.parent]; p != nil {
				c.g.AddEdge(p.id, bi.id, "partition", model.ClassData, "partition")
			}
		}
	}
	c.collectLVM()
	c.collectMD()
}

func (c *collector) readBlock(name string) *blockInfo {
	base := "sys/class/block/" + name
	dev := c.read(base + "/dev")
	maj, min, ok := splitDev(dev)
	if !ok {
		return nil
	}
	bi := &blockInfo{name: name, id: "blk:" + name, major: maj, minor: min, dev: dev, udev: c.udev[dev]}
	bi.sysfs = "/sys/class/block/" + name
	bi.size = uint64(c.readInt(base+"/size")) * 512
	bi.ro = c.read(base+"/ro") == "1"
	bi.removable = c.read(base+"/removable") == "1"
	bi.diskseq = c.read(base + "/diskseq")
	bi.partn = c.read(base + "/partition")
	bi.fstype = bi.udev["ID_FS_TYPE"]
	bi.fsver = bi.udev["ID_FS_VERSION"]
	bi.label = bi.udev["ID_FS_LABEL"]
	bi.uuid = bi.udev["ID_FS_UUID"]
	bi.subUUID = bi.udev["ID_FS_UUID_SUB"]
	bi.partuuid = bi.udev["ID_PART_ENTRY_UUID"]
	bi.partlabel = bi.udev["ID_PART_ENTRY_NAME"]
	bi.model = firstNonEmpty(bi.udev["ID_MODEL"], c.read(base+"/device/model"))
	bi.serial = firstNonEmpty(bi.udev["ID_SERIAL_SHORT"], bi.udev["ID_SERIAL"], c.read(base+"/device/serial"))
	bi.wwid = firstNonEmpty(bi.udev["ID_WWN"], c.read(base+"/device/wwid"))
	bi.bus = bi.udev["ID_BUS"]
	bi.path = bi.udev["ID_PATH"]
	bi.dmName = c.read(base + "/dm/name")
	bi.dmUUID = c.read(base + "/dm/uuid")
	if bi.dmName != "" {
		bi.kind = "dm"
		bi.dmType = "dm"
		switch {
		case strings.HasPrefix(bi.dmUUID, "LVM-"):
			bi.kind = "lv"
			bi.dmType = "lvm"
			bi.vg, bi.lv = parseLVMName(bi.dmName)
		case strings.HasPrefix(bi.dmUUID, "CRYPT-"):
			bi.dmType = "crypt"
		case strings.HasPrefix(bi.dmUUID, "MPATH-"):
			bi.dmType = "multipath"
		case strings.HasPrefix(bi.dmUUID, "PARTUUID-"):
			bi.dmType = "partuuid"
		default:
			if strings.HasPrefix(bi.dmName, "crypt") {
				bi.dmType = "crypt"
			}
		}
	} else if strings.HasPrefix(name, "md") {
		bi.kind = "md"
	} else if strings.HasPrefix(name, "loop") {
		bi.kind = "loop"
	} else if strings.HasPrefix(name, "zram") {
		bi.kind = "zram"
	} else if bi.partn != "" || c.exists(base+"/partition") {
		bi.kind = "part"
	} else {
		bi.kind = "disk"
	}
	// Parent block device (partition -> disk).
	real := c.sysReal("class/block/" + name)
	if real != "" {
		dir := filepath.Dir(real)
		parent := filepath.Base(dir)
		if parent != "block" && parent != name && c.blockBySys[parent] != nil {
			bi.parent = parent
		} else if parent != "block" && parent != name {
			// The parent may not have been read yet; remember its name.
			bi.parent = parent
		}
	}
	for _, s := range c.entries(base + "/slaves") {
		bi.slaves = append(bi.slaves, s)
	}
	for _, h := range c.entries(base + "/holders") {
		bi.holders = append(bi.holders, h)
	}
	if r := c.real(base + "/bcachefs"); r != "" {
		// /sys/fs/bcachefs/<fs-uuid>/dev-N
		parts := strings.Split(strings.Trim(r, "/"), "/")
		if len(parts) >= 2 {
			bi.bcachefsDev = parts[len(parts)-1]
			bi.bcachefsFS = parts[len(parts)-2]
		}
	}
	if devRel := c.readlink(base + "/device"); devRel != "" {
		bi.hwpath = c.hardwarePath(base + "/device")
	}
	return bi
}

func (c *collector) createBlockNode(bi *blockInfo) {
	kind := bi.kind
	group := model.GroupStorage
	label := bi.name
	title := "/dev/" + bi.name
	subtitle := ""
	status := "active"
	attrs := map[string]string{
		"kernel": bi.name, "dev": "/dev/" + bi.name, "major": strconv.Itoa(bi.major),
		"minor": strconv.Itoa(bi.minor), "size": humanSize(bi.size),
		"size_bytes": strconv.FormatUint(bi.size, 10), "ro": strconv.FormatBool(bi.ro),
		"removable": strconv.FormatBool(bi.removable), "sysfs": bi.sysfs,
	}
	set := func(k, v string) {
		if v != "" {
			attrs[k] = v
		}
	}
	set("fstype", bi.fstype)
	set("fsver", bi.fsver)
	set("label", bi.label)
	set("uuid", bi.uuid)
	set("partuuid", bi.partuuid)
	set("partlabel", bi.partlabel)
	set("partn", bi.partn)
	set("diskseq", bi.diskseq)
	set("model", bi.model)
	set("serial", bi.serial)
	set("wwid", bi.wwid)
	set("bus", bi.bus)
	set("path", bi.path)
	set("hwpath", bi.hwpath)
	set("dm_name", bi.dmName)
	set("dm_uuid", bi.dmUUID)
	set("dm_type", bi.dmType)
	set("vg", bi.vg)
	set("lv", bi.lv)
	if bi.subUUID != "" {
		set("member_uuid", bi.subUUID)
	}
	if bi.bcachefsDev != "" {
		set("bcachefs_dev", bi.bcachefsDev)
		set("bcachefs_fs", bi.bcachefsFS)
	}
	if len(bi.slaves) > 0 {
		set("slaves", strings.Join(bi.slaves, ", "))
	}
	if len(bi.holders) > 0 {
		set("holders", strings.Join(bi.holders, ", "))
	}
	if bi.kind == "md" {
		base := "sys/class/block/" + bi.name + "/md"
		set("md_level", c.read(base+"/level"))
		set("md_raid_disks", c.read(base+"/raid_disks"))
		set("md_array_state", c.read(base+"/array_state"))
		set("md_uuid", c.read(base+"/uuid"))
		set("md_metadata_version", c.read(base+"/metadata_version"))
		set("md_degraded", c.read(base+"/degraded"))
		set("md_sync_action", c.read(base+"/sync_action"))
		set("md_component_size", c.read(base+"/component_size"))
		set("md_chunk_size", c.read(base+"/chunk_size"))
		if attrs["md_degraded"] != "" && attrs["md_degraded"] != "0" {
			status = "degraded"
		}
		subtitle = joinNonEmpty(" · ", "RAID "+attrs["md_level"], attrs["md_array_state"], humanSize(bi.size))
	}
	if bi.kind == "loop" {
		base := "sys/class/block/" + bi.name + "/loop"
		set("backing_file", c.read(base+"/backing_file"))
		set("loop_offset", c.read(base+"/offset"))
		subtitle = joinNonEmpty(" · ", "loop", humanSize(bi.size), attrs["backing_file"])
	}
	if bi.kind == "zram" {
		base := "sys/class/block/" + bi.name + "/zram"
		set("disksize", c.read(base+"/disksize"))
		set("comp_algorithm", c.read(base+"/comp_algorithm"))
		subtitle = joinNonEmpty(" · ", "zram", humanSize(bi.size), attrs["comp_algorithm"])
	}
	if bi.kind == "lv" {
		label = bi.dmName
		title = "/dev/mapper/" + bi.dmName + " (" + bi.name + ")"
		subtitle = joinNonEmpty(" · ", humanSize(bi.size), bi.fstype, bi.label)
		if attrs["dm_suspended"] == "1" {
			status = "inactive"
		}
	} else if bi.kind == "dm" {
		if bi.dmName != "" {
			label = bi.dmName
			title = "/dev/mapper/" + bi.dmName + " (" + bi.name + ")"
		}
		subtitle = joinNonEmpty(" · ", humanSize(bi.size), bi.dmType, bi.fstype)
		if c.read("sys/class/block/"+bi.name+"/dm/suspended") == "1" {
			status = "inactive"
		}
	} else if bi.kind == "part" {
		title = "/dev/" + bi.name + " · partition " + bi.partn
		subtitle = joinNonEmpty(" · ", humanSize(bi.size), bi.fstype, bi.label)
	} else if bi.kind == "disk" {
		title = "/dev/" + bi.name
		if bi.model != "" {
			title += " · " + bi.model
		}
		subtitle = joinNonEmpty(" · ", humanSize(bi.size), bi.bus, bi.model)
	}
	if subtitle == "" {
		subtitle = humanSize(bi.size)
	}
	if bi.ro {
		attrs["read_only"] = "yes"
	}
	n := c.g.AddNode(&model.Node{
		ID: bi.id, Kind: kind, Group: group, Label: label, Title: title,
		Subtitle: subtitle, Status: status, Attrs: attrs,
	})
	_ = n
	// Attach to physical hardware for whole disks (partitions inherit through
	// their parent disk).
	if bi.kind == "disk" || bi.kind == "loop" || bi.kind == "zram" {
		devRel := "sys/class/block/" + bi.name + "/device"
		if c.exists(devRel) {
			label := "hardware"
			switch {
			case strings.HasPrefix(bi.name, "nvme"):
				label = "NVMe"
			case strings.HasPrefix(bi.name, "mmc"):
				label = "MMC"
			case strings.HasPrefix(bi.name, "vd"), strings.HasPrefix(bi.name, "xvd"):
				label = "virtio"
			case bi.bus == "usb":
				label = "USB mass storage"
			case bi.bus == "ata" || bi.bus == "sata":
				label = "ATA"
			case bi.bus == "scsi":
				label = "SCSI"
			}
			c.attachHardware(bi.id, devRel, label)
		}
	}
}

func (c *collector) collectLVM() {
	// Iterate in a stable order so labels and edge lists are deterministic.
	allNames := make([]string, 0, len(c.blockBySys))
	for n := range c.blockBySys {
		allNames = append(allNames, n)
	}
	sort.Strings(allNames)
	// Group LVM LVs by VG and derive PVs from their slaves.
	vgPVs := map[string]map[string]bool{}
	vgLVs := map[string][]*blockInfo{}
	for _, n := range allNames {
		bi := c.blockBySys[n]
		if bi.kind != "lv" || bi.vg == "" {
			continue
		}
		vgLVs[bi.vg] = append(vgLVs[bi.vg], bi)
		if vgPVs[bi.vg] == nil {
			vgPVs[bi.vg] = map[string]bool{}
		}
		for _, s := range bi.slaves {
			vgPVs[bi.vg][s] = true
		}
	}
	// Also create PV nodes for LVM2_member devices that have no active LV.
	for _, n := range allNames {
		bi := c.blockBySys[n]
		if bi.fstype == "LVM2_member" {
			found := false
			for _, pvs := range vgPVs {
				if pvs[bi.name] {
					found = true
					break
				}
			}
			if !found {
				c.ensurePV(bi, "")
			}
		}
	}
	vgs := make([]string, 0, len(vgLVs))
	for vg := range vgLVs {
		vgs = append(vgs, vg)
	}
	sort.Strings(vgs)
	for _, vg := range vgs {
		vgID := "vg:" + vg
		lvs := vgLVs[vg]
		sort.Slice(lvs, func(i, j int) bool { return lvs[i].name < lvs[j].name })
		pvNames := make([]string, 0, len(vgPVs[vg]))
		for s := range vgPVs[vg] {
			pvNames = append(pvNames, s)
		}
		sort.Strings(pvNames)
		var lvNames []string
		var total uint64
		for _, lv := range lvs {
			lvNames = append(lvNames, lv.lv)
			total += lv.size
		}
		// Create the VG node before adding edges to it.
		c.g.AddNode(&model.Node{
			ID: vgID, Kind: "lvm-vg", Group: model.GroupStorage, Label: vg,
			Title: "LVM volume group " + vg, Subtitle: fmt.Sprintf("%d LVs · %d PVs", len(lvs), len(pvNames)),
			Status: "active",
			Attrs: map[string]string{
				"vg": vg, "pvs": strings.Join(pvNames, ", "), "lvs": strings.Join(lvNames, ", "),
				"lv_count": strconv.Itoa(len(lvs)), "pv_count": strconv.Itoa(len(pvNames)),
				"allocated": humanSize(total),
			},
		})
		for _, s := range pvNames {
			bi := c.blockBySys[s]
			if bi == nil {
				continue
			}
			pvID := c.ensurePV(bi, vg)
			if pvID != "" {
				c.g.AddEdge(pvID, vgID, "belongs to", model.ClassData, "lvm-vg")
			}
		}
		for _, lv := range lvs {
			c.g.AddEdge(vgID, lv.id, "allocates", model.ClassData, "lvm-lv")
		}
	}
	// Non-LVM device-mapper mappings: slaves -> dm.
	for _, n := range allNames {
		bi := c.blockBySys[n]
		if bi.kind != "dm" {
			continue
		}
		for _, s := range bi.slaves {
			if sb := c.blockBySys[s]; sb != nil {
				c.g.AddEdge(sb.id, bi.id, "maps", model.ClassData, "dm-slave")
			}
		}
	}
}

func (c *collector) ensurePV(bi *blockInfo, vg string) string {
	if bi == nil {
		return ""
	}
	pvUUID := ""
	if bi.fstype == "LVM2_member" {
		pvUUID = bi.uuid
	}
	key := pvUUID
	if key == "" {
		key = bi.name
	}
	id := "pv:" + key
	if c.g.Node(id) == nil {
		label := shortUUID(pvUUID)
		if label == "" {
			label = "PV " + bi.name
		}
		c.g.AddNode(&model.Node{
			ID: id, Kind: "lvm-pv", Group: model.GroupStorage, Label: label,
			Title:    "LVM physical volume on /dev/" + bi.name,
			Subtitle: joinNonEmpty(" · ", "/dev/"+bi.name, humanSize(bi.size), vg),
			Status:   "active",
			Attrs: map[string]string{
				"pv_uuid": pvUUID, "device": "/dev/" + bi.name, "size": humanSize(bi.size),
				"vg": vg, "sysfs": bi.sysfs,
			},
		})
		c.g.AddEdge(bi.id, id, "LVM PV", model.ClassData, "lvm-pv")
	} else if vg != "" {
		c.g.SetAttr(id, "vg", vg)
	}
	return id
}

func (c *collector) collectMD() {
	names := make([]string, 0, len(c.blockBySys))
	for n := range c.blockBySys {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		bi := c.blockBySys[n]
		if bi.kind != "md" {
			continue
		}
		for _, s := range bi.slaves {
			if sb := c.blockBySys[s]; sb != nil {
				c.g.AddEdge(sb.id, bi.id, "RAID member", model.ClassData, "md-member")
			}
		}
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
