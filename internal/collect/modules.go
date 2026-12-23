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

func (c *collector) addModuleEdge(module, nodeID, label string) {
	if module == "" || !c.modules[module] {
		return
	}
	if c.g.Node(nodeID) == nil {
		return
	}
	c.g.AddEdge("mod:"+module, nodeID, label, model.ClassData, "module-provides")
}

// linkModules connects kernel modules to the devices and filesystems they
// provide drivers/services for. It runs after all device collectors.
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

	for _, n := range c.g.Nodes {
		if n.Kind == "module" {
			continue
		}
		mods := map[string]string{} // module -> label
		add := func(m, label string) {
			if m != "" && c.modules[m] {
				mods[m] = label
			}
		}
		if m := n.Attrs["module"]; m != "" {
			add(m, "drives")
		}
		switch n.Kind {
		case "pci":
			addr := strings.TrimPrefix(n.ID, "pci:")
			drv := c.driverFromPath("sys/bus/pci/devices/" + addr)
			add(c.moduleForDriver(drv), "drives")
		case "usb":
			name := strings.TrimPrefix(n.ID, "usb:")
			for _, m := range c.usbDeviceModules(name) {
				add(m, "drives")
			}
		case "platform":
			name := strings.TrimPrefix(n.ID, "platform:")
			drv := c.driverFromPath("sys/bus/platform/devices/" + name)
			add(c.moduleForDriver(drv), "drives")
		case "disk", "part":
			name := n.Attrs["kernel"]
			if name == "" {
				name = strings.TrimPrefix(n.ID, "blk:")
			}
			drv := c.driverFromPath("sys/block/" + name + "/device")
			add(c.moduleForDriver(drv), "drives")
			switch {
			case strings.HasPrefix(name, "nvme"):
				add("nvme", "drives")
			case strings.HasPrefix(name, "mmcblk"):
				add("mmc_block", "drives")
			case strings.HasPrefix(name, "virtio"):
				add("virtio_blk", "drives")
			case strings.HasPrefix(name, "xvd"):
				add("xen-blkfront", "drives")
			case strings.HasPrefix(name, "vd"):
				add("virtio_blk", "drives")
			}
		case "dm", "lv":
			add("dm_mod", "drives")
			if n.Attrs["dm_type"] == "crypt" {
				add("dm_crypt", "drives")
			}
			if strings.HasPrefix(n.Attrs["dm_uuid"], "LVM-") {
				add("dm_mod", "drives")
			}
		case "lvm-pv", "lvm-vg":
			add("dm_mod", "drives")
		case "md":
			add("md_mod", "drives")
		case "loop":
			add("loop", "drives")
		case "zram":
			add("zram", "drives")
		case "netdev":
			if n.Attrs["module"] != "" {
				add(n.Attrs["module"], "drives")
			}
			if drv := n.Attrs["driver"]; drv != "" {
				add(c.moduleForDriver(drv), "drives")
			}
			if kind := n.Attrs["kind"]; kind != "" {
				if m, ok := virtualNetModules[kind]; ok {
					add(m, "implements")
				}
			}
		case "tty":
			if n.Attrs["module"] != "" {
				add(n.Attrs["module"], "drives")
			}
			if drv := n.Attrs["driver"]; drv != "" {
				add(c.moduleForDriver(drv), "drives")
			}
			switch n.Attrs["tty_class"] {
			case "serial":
				if strings.HasPrefix(n.Label, "ttyS") {
					add("serial8250", "drives")
				}
				if strings.HasPrefix(n.Label, "ttyUSB") {
					add("usbserial", "drives")
				}
				if strings.HasPrefix(n.Label, "ttyACM") {
					add("cdc_acm", "drives")
				}
			case "pty":
				add("pty", "implements")
			case "vt":
				add("vt", "implements")
			}
		case "fs":
			ft := n.Attrs["fstype"]
			add(moduleForFSType(ft), "implements")
		case "alsa":
			if drv := n.Attrs["driver"]; drv != "" {
				add(c.moduleForDriver(drv), "drives")
			}
		case "alsa-pcm":
			if m := n.Attrs["module"]; m != "" {
				add(m, "drives")
			}
		case "chardev", "drm", "input", "hidraw", "video4linux", "i2c", "gpio", "leds", "hwmon", "power", "bluetooth", "rfkill", "watchdog", "rtc", "tpm", "accel", "mei", "bsg", "scsi-generic", "dma-heap", "ptp", "pps":
			if m := n.Attrs["module"]; m != "" {
				add(m, "drives")
			}
			if drv := n.Attrs["driver"]; drv != "" {
				add(c.moduleForDriver(drv), "drives")
			}
		}
		modNames := make([]string, 0, len(mods))
		for m := range mods {
			modNames = append(modNames, m)
		}
		sort.Strings(modNames)
		for _, m := range modNames {
			c.addModuleEdge(m, n.ID, mods[m])
		}
	}
}
