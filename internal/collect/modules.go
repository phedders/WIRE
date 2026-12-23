package collect

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"wire/internal/model"
)

type modInfo struct {
	name     string
	size     uint64
	refcount int
	deps     []string
	state    string
}

func (c *collector) collectModules() {
	c.g.Source("/proc/modules")
	lines := c.readLines("proc/modules")
	if len(lines) == 0 {
		c.g.Warn("/proc/modules is not readable; kernel module information is unavailable.")
		return
	}
	infos := map[string]*modInfo{}
	for _, line := range lines {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		size, _ := strconv.ParseUint(f[1], 10, 64)
		refs, _ := strconv.Atoi(f[2])
		var deps []string
		if f[3] != "-" && f[3] != "" {
			for _, d := range strings.Split(f[3], ",") {
				if d != "" {
					deps = append(deps, d)
				}
			}
		}
		state := f[4]
		infos[f[0]] = &modInfo{name: f[0], size: size, refcount: refs, deps: deps, state: state}
	}
	c.modInfos = infos
	names := make([]string, 0, len(infos))
	for n := range infos {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		mi := infos[name]
		c.modules[name] = true
		sub := joinNonEmpty(" · ", humanSize(mi.size), "refs "+strconv.Itoa(mi.refcount))
		if len(mi.deps) > 0 {
			sub += " · deps " + strconv.Itoa(len(mi.deps))
		}
		n := c.g.AddNode(&model.Node{
			ID:       "mod:" + name,
			Kind:     "module",
			Group:    model.GroupModules,
			Label:    name,
			Title:    "kernel module " + name,
			Subtitle: sub,
			Status:   "loaded",
			Attrs: map[string]string{
				"module":      name,
				"module_size": humanSize(mi.size) + " (" + strconv.FormatUint(mi.size, 10) + " bytes)",
				"refcount":    strconv.Itoa(mi.refcount),
				"state":       mi.state,
				"depends":     strings.Join(mi.deps, ", "),
				"sysfs":       "/sys/module/" + name,
			},
		})
		if len(mi.deps) > 0 {
			n.Attrs["requires"] = strings.Join(mi.deps, ", ")
		}
	}
	// Dependency edges: a dependency provides functionality to the module.
	for _, name := range names {
		mi := infos[name]
		for _, dep := range mi.deps {
			if c.modules[dep] {
				c.g.AddEdge("mod:"+dep, "mod:"+name, "provides", model.ClassData, "module-dep")
			}
		}
	}
}

// driverModule maps a driver name to the kernel module that implements it.
func (c *collector) driverModule(driver string) string {
	if driver == "" {
		return ""
	}
	driver = strings.TrimSpace(driver)
	// Drivers are registered under a bus; the driver directory has a module
	// symlink pointing at the real module name.
	for _, pat := range []string{
		"sys/bus/*/drivers/" + driver + "/module",
		"sys/class/*/" + driver + "/module",
	} {
		for _, m := range c.glob(pat) {
			if r := c.real(m); r != "" {
				return filepath.Base(r)
			}
		}
	}
	if c.modules[driver] {
		return driver
	}
	alt := strings.ReplaceAll(driver, "-", "_")
	if c.modules[alt] {
		return alt
	}
	return ""
}

// driverFromPath returns the driver name for a sysfs device directory.
func (c *collector) driverFromPath(rel string) string {
	if rel == "" {
		return ""
	}
	l := c.readlink(rel + "/driver")
	if l == "" {
		return ""
	}
	return filepath.Base(l)
}

// moduleForDriver returns a loaded module name for a driver, or "".
func (c *collector) moduleForDriver(driver string) string {
	m := c.driverModule(driver)
	if m != "" && c.modules[m] {
		return m
	}
	return ""
}

// usbDeviceModules returns modules bound to interfaces of a USB device.
func (c *collector) usbDeviceModules(usbName string) []string {
	seen := map[string]bool{}
	var out []string
	for _, d := range c.glob("sys/bus/usb/devices/" + usbName + ":*") {
		drv := c.driverFromPath(d)
		if m := c.moduleForDriver(drv); m != "" && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	sort.Strings(out)
	return out
}

var fsModuleAliases = map[string]string{
	"vfat": "vfat", "msdos": "fat", "exfat": "exfat", "ext2": "ext4", "ext3": "ext4",
	"ext4": "ext4", "btrfs": "btrfs", "bcachefs": "bcachefs", "xfs": "xfs",
	"f2fs": "f2fs", "ntfs": "ntfs", "ntfs3": "ntfs3", "isofs": "isofs", "udf": "udf",
	"squashfs": "squashfs", "erofs": "erofs", "jfs": "jfs", "reiserfs": "reiserfs",
	"nilfs2": "nilfs2", "ocfs2": "ocfs2", "gfs2": "gfs2", "zonefs": "zonefs",
	"overlay": "overlay", "fuse": "fuse", "fuseblk": "fuse", "nfs": "nfs",
	"nfs4": "nfs", "cifs": "cifs", "smb3": "cifs", "9p": "9p", "ceph": "ceph",
	"afs": "kafs", "ncpfs": "ncpfs", "coda": "coda", "orangefs": "orangefs",
	"efivarfs": "efivarfs", "exfat2": "exfat", "hfs": "hfs", "hfsplus": "hfsplus",
	"ufs": "ufs", "minix": "minix", "omfs": "omfs", "qnx4": "qnx4", "qnx6": "qnx6",
	"sysv": "sysv", "vxfs": "freevxfs", "romfs": "romfs", "cramfs": "cramfs",
	"pstore": "pstore", "configfs": "configfs", "bpf": "bpf", "autofs": "autofs4",
	"binfmt_misc": "binfmt_misc", "fuse.portal": "fuse", "fuse.lxcfs": "fuse",
	"fuse.gvfsd-fuse": "fuse", "fuse.sshfs": "fuse", "fuse.rclone": "fuse",
	"fuse.encfs": "fuse", "fuse.snapfuse": "fuse", "fuse.mergerfs": "fuse",
}

func moduleForFSType(fstype string) string {
	if m, ok := fsModuleAliases[fstype]; ok {
		return m
	}
	if strings.HasPrefix(fstype, "fuse.") {
		return "fuse"
	}
	return fstype
}

var virtualNetModules = map[string]string{
	"bridge": "bridge", "vlan": "8021q", "bond": "bonding", "veth": "veth",
	"wireguard": "wireguard", "tun": "tun", "tap": "tun", "openvswitch": "openvswitch",
	"dummy": "dummy", "macvlan": "macvlan", "ipvlan": "ipvlan", "vxlan": "vxlan",
	"geneve": "geneve", "team": "team", "nlmon": "nlmon", "ifb": "ifb",
	"vcan": "vcan", "can": "can", "vxcan": "vxcan", "wireguard-link": "wireguard",
	"bareudp": "bareudp", "gtp": "gtp", "vrf": "vrf", "rmnet": "rmnet",
	"wwan": "wwan", "hsr": "hsr", "batadv": "batman_adv", "6lowpan": "6lowpan",
	"lowpan": "6lowpan", "ip6tnl": "ip6_tunnel", "ipip": "ipip", "sit": "sit",
	"gre": "gre", "gretap": "gre", "erspan": "erspan", "ip6gre": "ip6_gre",
	"vti": "ip_vti", "vti6": "ip6_vti", "xfrm": "xfrm_interface",
	"macsec": "macsec", "ppp": "ppp_generic", "pppoe": "pppoe", "l2tp": "l2tp_eth",
	"nlmon-link": "nlmon", "netdevsim": "netdevsim", "virt_wifi": "virt_wifi",
}

// nodeModules returns the loaded modules that drive/implement a node.
// Physical bus nodes (PCI/USB/platform) bind to driver modules; logical
// device nodes are provided by their driver/class/filesystem modules.
func (c *collector) nodeModules(n *model.Node) []string {
	mods := map[string]bool{}
	add := func(m string) {
		if m != "" && c.modules[m] {
			mods[m] = true
		}
	}
	if m := n.Attrs["module"]; m != "" {
		add(m)
	}
	switch n.Kind {
	case "pci":
		addr := strings.TrimPrefix(n.ID, "pci:")
		drv := c.driverFromPath("sys/bus/pci/devices/" + addr)
		add(c.moduleForDriver(drv))
	case "usb":
		name := strings.TrimPrefix(n.ID, "usb:")
		for _, m := range c.usbDeviceModules(name) {
			add(m)
		}
	case "platform":
		name := strings.TrimPrefix(n.ID, "platform:")
		drv := c.driverFromPath("sys/bus/platform/devices/" + name)
		add(c.moduleForDriver(drv))
	case "disk", "part":
		name := n.Attrs["kernel"]
		if name == "" {
			name = strings.TrimPrefix(n.ID, "blk:")
		}
		drv := c.driverFromPath("sys/block/" + name + "/device")
		add(c.moduleForDriver(drv))
		switch {
		case strings.HasPrefix(name, "nvme"):
			add("nvme")
		case strings.HasPrefix(name, "mmcblk"):
			add("mmc_block")
		case strings.HasPrefix(name, "virtio"):
			add("virtio_blk")
		case strings.HasPrefix(name, "xvd"):
			add("xen-blkfront")
		case strings.HasPrefix(name, "vd"):
			add("virtio_blk")
		}
	case "dm", "lv":
		add("dm_mod")
		if n.Attrs["dm_type"] == "crypt" {
			add("dm_crypt")
		}
		if strings.HasPrefix(n.Attrs["dm_uuid"], "LVM-") {
			add("dm_mod")
		}
	case "lvm-pv", "lvm-vg":
		add("dm_mod")
	case "md":
		add("md_mod")
	case "loop":
		add("loop")
	case "zram":
		add("zram")
	case "netdev":
		add(n.Attrs["module"])
		if drv := n.Attrs["driver"]; drv != "" {
			add(c.moduleForDriver(drv))
		}
		if kind := n.Attrs["kind"]; kind != "" {
			if m, ok := virtualNetModules[kind]; ok {
				add(m)
			}
		}
	case "tty":
		add(n.Attrs["module"])
		if drv := n.Attrs["driver"]; drv != "" {
			add(c.moduleForDriver(drv))
		}
		switch n.Attrs["tty_class"] {
		case "serial":
			if strings.HasPrefix(n.Label, "ttyS") {
				add("serial8250")
			}
			if strings.HasPrefix(n.Label, "ttyUSB") {
				add("usbserial")
			}
			if strings.HasPrefix(n.Label, "ttyACM") {
				add("cdc_acm")
			}
		case "pty":
			add("pty")
		case "vt":
			add("vt")
		}
	case "fs":
		ft := n.Attrs["fstype"]
		add(moduleForFSType(ft))
	case "alsa":
		if drv := n.Attrs["driver"]; drv != "" {
			add(c.moduleForDriver(drv))
		}
		// ALSA's legacy driver names (HDA-Intel, USB-Audio, ...) rarely match
		// the kernel module; if the card is attached to physical hardware, use
		// the hardware's driver module instead (e.g. snd_hda_intel).
		if len(mods) == 0 {
			for _, e := range c.g.InEdges(n.ID) {
				if e.Kind == "hardware" {
					for _, m := range c.nodeModules(c.g.Node(e.From)) {
						add(m)
					}
				}
			}
		}
	case "alsa-pcm":
		add(n.Attrs["module"])
	case "chardev", "drm", "input", "hidraw", "video4linux", "i2c", "gpio", "leds", "hwmon", "power", "bluetooth", "rfkill", "watchdog", "rtc", "tpm", "accel", "mei", "bsg", "scsi-generic", "dma-heap", "ptp", "pps":
		add(n.Attrs["module"])
		if drv := n.Attrs["driver"]; drv != "" {
			add(c.moduleForDriver(drv))
		}
	}
	out := make([]string, 0, len(mods))
	for m := range mods {
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

// physicalBusKind reports whether a node kind is a physical bus/device node
// that sits upstream of its driver module.
func physicalBusKind(kind string) bool {
	switch kind {
	case "pci", "usb", "platform":
		return true
	}
	return false
}

// linkModules connects kernel modules to the hardware and logical nodes they
// drive/provide. It runs after all device collectors.
//
// Flow direction is always:
//
//	physical hardware -> driver module -> logical device node
//
// so for example PCI -> snd_hda_intel -> ALSA card, or
// USB -> usb_storage -> sd_mod -> disk. Direct hardware attachment edges are
// replaced by the module chain when one or more modules are involved; nodes
// with no loaded module keep their direct hardware edge.
func (c *collector) linkModules() {
	// Build reverse dependency lists for module details.
	usedBy := map[string][]string{}
	for name, mi := range c.modInfos {
		for _, dep := range mi.deps {
			usedBy[dep] = append(usedBy[dep], name)
		}
	}
	for name, users := range usedBy {
		sort.Strings(users)
		if n := c.g.Node("mod:" + name); n != nil {
			n.Attrs["used_by"] = strings.Join(users, ", ")
		}
	}

	// Collect the loaded modules associated with every non-module node.
	nodeMods := map[string][]string{}
	for _, n := range c.g.Nodes {
		if n.Kind == "module" {
			continue
		}
		if mods := c.nodeModules(n); len(mods) > 0 {
			nodeMods[n.ID] = mods
		}
	}

	// 1. Physical hardware -> driver modules; logical nodes are provided by
	// their modules (module -> logical node).
	for _, n := range c.g.Nodes {
		if n.Kind == "module" {
			continue
		}
		for _, m := range nodeMods[n.ID] {
			if physicalBusKind(n.Kind) {
				c.g.AddEdge(n.ID, "mod:"+m, "driver", model.ClassData, "module-provides")
			} else {
				c.g.AddEdge("mod:"+m, n.ID, "provides", model.ClassData, "module-provides")
			}
		}
	}

	// 2. Insert the module chain between physical hardware and the logical
	// device nodes it provides by replacing direct hardware attachment edges
	// (and PCI -> USB root hub controller edges) when modules exist on either
	// side. Snapshot the edge slice because RemoveEdge rebuilds g.Edges.
	edges := append([]*model.Edge(nil), c.g.Edges...)
	for _, e := range edges {
		if e.Kind != "hardware" && e.Kind != "usb-controller" {
			continue
		}
		hm := nodeMods[e.From]
		nm := nodeMods[e.To]
		if len(hm) == 0 && len(nm) == 0 {
			continue
		}
		// Link hardware driver modules to logical provider modules when both
		// sides have modules (e.g. usb_storage -> sd_mod -> disk). If both
		// sides share the same module (nvme), no extra edge is needed.
		if len(hm) > 0 && len(nm) > 0 {
			for _, a := range hm {
				for _, b := range nm {
					if a != b {
						c.g.AddEdge("mod:"+a, "mod:"+b, "provides", model.ClassData, "module-provides")
					}
				}
			}
		}
		switch {
		case len(hm) > 0 && len(nm) == 0:
			// Hardware already points to hm; hm provides the logical node.
			c.g.AddEdge("mod:"+hm[len(hm)-1], e.To, "provides", model.ClassData, "module-provides")
		case len(hm) == 0 && len(nm) > 0:
			// No hardware driver module: attach hardware to the logical
			// node's provider module (which already points at the node).
			c.g.AddEdge(e.From, "mod:"+nm[0], "driver", model.ClassData, "module-provides")
		}
		c.g.RemoveEdge(e.From, e.To, e.Kind)
	}
	if c.opts.FlipModuleChain {
		c.g.ReverseEdges("module-provides")
	}
}
