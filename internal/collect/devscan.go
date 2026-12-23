package collect

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"wire/internal/model"
)

// classKind maps sysfs class names to WIRE node kinds.
var classKind = map[string]string{
	"drm": "drm", "graphics": "graphics", "input": "input", "hidraw": "hidraw",
	"video4linux": "video4linux", "leds": "leds", "hwmon": "hwmon", "power_supply": "power",
	"bluetooth": "bluetooth", "rfkill": "rfkill", "watchdog": "watchdog", "rtc": "rtc",
	"i2c-dev": "i2c", "scsi_generic": "scsi-generic", "bsg": "bsg",
	"tpm": "tpm", "tpmrm": "tpm", "accel": "accel", "mei": "mei", "dma_heap": "dma-heap",
	"ptp": "ptp", "pps": "pps", "lirc": "lirc", "rc": "rc", "backlight": "backlight",
	"thermal": "thermal", "spidev": "spi", "spi_master": "spi", "typec": "typec",
	"usbmisc": "usbmisc", "uio": "uio", "wwan": "wwan", "nd": "nd", "ppdev": "ppdev",
	"printer": "printer", "nvme-generic": "nvme-generic",
}

// collectDevAndSysfs scans additional /sys classes and all of /dev.
func (c *collector) collectDevAndSysfs() {
	c.collectSysfsClasses()
	c.collectDev()
}

func (c *collector) collectSysfsClasses() {
	c.g.Source("/sys/class/*")
	// Register sound/ALSAA char devices for /dev resolution.
	for _, n := range c.g.Nodes {
		if mm := n.Attrs["major_minor"]; mm != "" {
			if _, ok := c.charNodes[mm]; !ok {
				c.charNodes[mm] = n.ID
			}
		}
	}
	classes := make([]string, 0, len(classKind))
	for cls := range classKind {
		classes = append(classes, cls)
	}
	sort.Strings(classes)
	for _, cls := range classes {
		kind := classKind[cls]
		entries := c.glob("sys/class/" + cls + "/*")
		if len(entries) == 0 {
			continue
		}
		switch cls {
		case "drm":
			c.collectDRM(entries)
		case "input":
			c.collectInput(entries)
		case "bluetooth":
			for _, e := range entries {
				name := filepath.Base(e)
				if strings.HasPrefix(name, "hci") && isAllDigits(strings.TrimPrefix(name, "hci")) {
					c.createGenericClassNode(cls, kind, e, name)
				}
			}
		default:
			for _, e := range entries {
				c.createGenericClassNode(cls, kind, e, filepath.Base(e))
			}
		}
	}
	// The legacy /sys/class/gpio directory only contains control files and
	// chip aliases; real gpiochip devices live on the gpio bus.
	c.collectGPIOChips()
}

// collectGPIOChips creates nodes for /sys/bus/gpio/devices/gpiochipN. They are
// character devices (/dev/gpiochipN) but are not listed under /sys/class/gpio,
// so they need their own small collector.
func (c *collector) collectGPIOChips() {
	for _, e := range c.glob("sys/bus/gpio/devices/*") {
		name := filepath.Base(e)
		if !strings.HasPrefix(name, "gpiochip") {
			continue
		}
		id := "gpio:" + name
		ue := c.readKV(e + "/uevent")
		dev := ""
		if maj, min, ok := splitDev(ue["MAJOR"] + ":" + ue["MINOR"]); ok {
			dev = devString(maj, min)
		}
		devName := ue["DEVNAME"]
		devPath := ""
		if devName != "" {
			devPath = "/dev/" + devName
		} else {
			devPath = "/dev/" + name
		}
		drv := c.driverFromPath(e + "/device")
		mod := c.moduleForDriver(drv)
		label := c.read(e + "/label")
		ngpio := c.read(e + "/ngpio")
		base := c.read(e + "/base")
		attrs := map[string]string{
			"dev": devPath, "major_minor": dev, "subsystem": "gpio",
			"type": "GPIO controller", "label": label, "ngpio": ngpio, "base": base,
			"driver": drv, "module": mod, "sysfs": "/sys/bus/gpio/devices/" + name,
		}
		hwRel := e + "/device"
		if c.exists(hwRel) {
			attrs["hwpath"] = c.hardwarePath(hwRel)
		} else {
			hwRel = e
			attrs["hwpath"] = c.hardwarePath(e)
		}
		lines := ""
		if ngpio != "" {
			lines = ngpio + " lines"
		}
		c.g.AddNode(&model.Node{
			ID: id, Kind: "gpio", Group: model.GroupHardware, Label: name,
			Title:    "GPIO controller " + name,
			Subtitle: joinNonEmpty(" · ", "GPIO", label, lines, devPath),
			Status:   "active", Attrs: attrs,
		})
		if dev != "" {
			c.charNodes[dev] = id
		}
		c.attachHardware(id, hwRel, "GPIO")
	}
}

func classTitle(kind, cls string) string {
	switch kind {
	case "drm":
		return "DRM"
	case "graphics":
		return "framebuffer"
	case "input":
		return "input"
	case "hidraw":
		return "HID raw"
	case "video4linux":
		return "video4linux"
	case "leds":
		return "LED"
	case "hwmon":
		return "hardware monitor"
	case "power":
		return "power supply"
	case "bluetooth":
		return "Bluetooth adapter"
	case "rfkill":
		return "rfkill switch"
	case "watchdog":
		return "watchdog"
	case "rtc":
		return "real-time clock"
	case "gpio":
		return "GPIO controller"
	case "i2c":
		return "I2C adapter"
	case "scsi-generic":
		return "SCSI generic"
	case "bsg":
		return "block SCSI generic"
	case "tpm":
		return "TPM"
	case "accel":
		return "compute accelerator"
	case "mei":
		return "Intel MEI"
	case "dma-heap":
		return "DMA heap"
	case "ptp":
		return "PTP clock"
	case "pps":
		return "PPS source"
	case "backlight":
		return "backlight"
	case "thermal":
		return "thermal zone"
	case "spi":
		return "SPI"
	case "typec":
		return "USB Type-C"
	case "nvme-generic":
		return "NVMe generic"
	}
	return cls
}

func (c *collector) createGenericClassNode(cls, kind, dir, name string) *model.Node {
	id := kind + ":" + name
	ue := c.readKV(dir + "/uevent")
	dev := c.read(dir + "/dev")
	drv := c.driverFromPath(dir + "/device")
	mod := c.moduleForDriver(drv)
	devName := ue["DEVNAME"]
	devPath := ""
	if devName != "" {
		devPath = "/dev/" + strings.TrimPrefix(devName, "/")
	} else if dev != "" {
		switch kind {
		case "i2c", "gpio", "watchdog", "rtc", "hidraw", "graphics":
			devPath = "/dev/" + name
		case "tpm":
			devPath = "/dev/" + name
		}
	}
	label := name
	title := classTitle(kind, cls) + " " + name
	subtitle := joinNonEmpty(" · ", classTitle(kind, cls), drv, devPath)
	status := "active"
	attrs := map[string]string{
		"subsystem": cls, "sysfs": "/sys/class/" + cls + "/" + name,
		"driver": drv, "module": mod, "type": classTitle(kind, cls),
	}
	set := func(k, v string) {
		if v != "" {
			attrs[k] = v
		}
	}
	set("dev", devPath)
	set("dev_name", devName)
	set("major_minor", dev)
	// Keep a few useful uevent properties.
	for _, k := range []string{"HID_NAME", "HID_ID", "HID_PHYS", "HID_UNIQ", "MODALIAS", "DRIVER"} {
		if v := ue[k]; v != "" {
			attrs[strings.ToLower(k)] = v
		}
	}
	// Per-class enrichment.
	switch kind {
	case "hidraw":
		label = name
		title = "HID raw device " + devPath
		subtitle = joinNonEmpty(" · ", "HID raw", ue["HID_NAME"], devPath)
	case "i2c":
		aname := c.read("sys/bus/i2c/devices/" + name + "/name")
		set("name", aname)
		subtitle = joinNonEmpty(" · ", "I2C adapter", aname, devPath)
	case "gpio":
		set("label", c.read(dir+"/label"))
		set("base", c.read(dir+"/base"))
		set("ngpio", c.read(dir+"/ngpio"))
		subtitle = joinNonEmpty(" · ", "GPIO controller", attrs["label"], attrs["ngpio"]+" lines", devPath)
	case "leds":
		set("max_brightness", c.read(dir+"/max_brightness"))
		set("brightness", c.read(dir+"/brightness"))
		set("trigger", c.read(dir+"/trigger"))
		subtitle = joinNonEmpty(" · ", "LED", "brightness "+attrs["brightness"]+"/"+attrs["max_brightness"], attrs["trigger"])
	case "hwmon":
		hn := c.read(dir + "/name")
		set("name", hn)
		subtitle = joinNonEmpty(" · ", "hwmon", hn, drv)
	case "power":
		pt := c.read(dir + "/type")
		ps := c.read(dir + "/status")
		cap := c.read(dir + "/capacity")
		set("power_type", pt)
		set("status", ps)
		set("capacity", cap)
		subtitle = joinNonEmpty(" · ", pt, ps, cap+"%")
		if ps == "Discharging" {
			status = "down"
		}
	case "bluetooth":
		set("address", c.read(dir+"/address"))
		set("name", c.read(dir+"/name"))
		set("bluetooth_type", c.read(dir+"/type"))
		subtitle = joinNonEmpty(" · ", "Bluetooth", attrs["address"], attrs["name"])
		title = "Bluetooth adapter " + name
	case "rfkill":
		soft, hard := c.read(dir+"/soft"), c.read(dir+"/hard")
		typ, nm := c.read(dir+"/type"), c.read(dir+"/name")
		set("rfkill_type", typ)
		set("name", nm)
		set("soft", soft)
		set("hard", hard)
		subtitle = joinNonEmpty(" · ", "rfkill", typ, nm, "soft "+soft, "hard "+hard)
		if soft == "1" || hard == "1" {
			status = "down"
		}
	case "watchdog":
		set("identity", c.read(dir+"/identity"))
		set("timeout", c.read(dir+"/timeout"))
		set("state", c.read(dir+"/state"))
		set("nowayout", c.read(dir+"/nowayout"))
		subtitle = joinNonEmpty(" · ", "watchdog", attrs["identity"], "timeout "+attrs["timeout"]+"s", devPath)
	case "rtc":
		set("name", c.read(dir+"/name"))
		set("since_epoch", c.read(dir+"/since_epoch"))
		subtitle = joinNonEmpty(" · ", "RTC", attrs["name"], devPath)
	case "backlight":
		set("brightness", c.read(dir+"/brightness"))
		set("max_brightness", c.read(dir+"/max_brightness"))
		subtitle = joinNonEmpty(" · ", "backlight", attrs["brightness"]+"/"+attrs["max_brightness"])
	case "thermal":
		t := c.read(dir + "/temp")
		set("temp", t)
		set("thermal_type", c.read(dir+"/type"))
		deg := ""
		if n, err := strconv.Atoi(t); err == nil {
			deg = fmt.Sprintf("%.1f°C", float64(n)/1000)
		}
		subtitle = joinNonEmpty(" · ", "thermal zone", attrs["thermal_type"], deg)
	case "tpm":
		set("name", c.read(dir+"/name"))
		subtitle = joinNonEmpty(" · ", "TPM", attrs["name"], devPath)
	case "nvme-generic":
		subtitle = joinNonEmpty(" · ", "NVMe generic", name, devPath)
	case "bsg":
		title = "block SCSI generic " + name
		subtitle = joinNonEmpty(" · ", "block SCSI generic", name, devPath)
	}
	if subtitle == "" {
		subtitle = joinNonEmpty(" · ", classTitle(kind, cls), name)
	}
	n := c.g.AddNode(&model.Node{
		ID: id, Kind: kind, Group: model.GroupForKind(kind), Label: label,
		Title: title, Subtitle: subtitle, Status: status, Attrs: attrs,
	})
	if dev != "" {
		c.charNodes[dev] = id
	}
	// Hardware attachment, when the class device sits below a known bus.
	if c.exists(dir + "/device") {
		if kind == "input" || kind == "scsi-generic" || kind == "bsg" {
			// handled by their collectors or attached below
		}
		c.attachHardware(id, dir+"/device", classTitle(kind, cls))
	}
	return n
}

// collectDRM creates GPU cards, render nodes and display connectors.
func (c *collector) collectDRM(entries []string) {
	var cards, others []string
	for _, e := range entries {
		name := filepath.Base(e)
		if name == "version" {
			continue
		}
		if strings.HasPrefix(name, "card") && !strings.Contains(name, "-") {
			cards = append(cards, e)
		} else {
			others = append(others, e)
		}
	}
	for _, e := range cards {
		name := filepath.Base(e)
		dir := "sys/class/drm/" + name
		dev := c.read(dir + "/dev")
		drv := c.driverFromPath(e)
		mod := c.moduleForDriver(drv)
		attrs := map[string]string{
			"dev": "/dev/dri/" + name, "major_minor": dev, "driver": drv, "module": mod,
			"sysfs": "/sys/class/drm/" + name, "type": "DRM card", "subsystem": "drm",
		}
		title := "DRM card /dev/dri/" + name
		subtitle := joinNonEmpty(" · ", "DRM card", drv, "/dev/dri/"+name)
		if c.exists(e + "/device") {
			attrs["hwpath"] = c.hardwarePath(e + "/device")
		}
		n := c.g.AddNode(&model.Node{
			ID: "drm:" + name, Kind: "drm", Group: model.GroupHardware, Label: name,
			Title: title, Subtitle: subtitle, Status: "active", Attrs: attrs,
		})
		if dev != "" {
			c.charNodes[dev] = n.ID
		}
		c.attachHardware(n.ID, e+"/device", "GPU")
	}
	for _, e := range others {
		name := filepath.Base(e)
		dir := "sys/class/drm/" + name
		dev := c.read(dir + "/dev")
		drv := c.driverFromPath(e)
		if strings.HasPrefix(name, "renderD") {
			attrs := map[string]string{
				"dev": "/dev/dri/" + name, "major_minor": dev, "driver": drv,
				"module": c.moduleForDriver(drv), "sysfs": "/sys/class/drm/" + name,
				"type": "DRM render node", "subsystem": "drm",
			}
			n := c.g.AddNode(&model.Node{
				ID: "drm:" + name, Kind: "drm", Group: model.GroupHardware, Label: name,
				Title:    "DRM render node /dev/dri/" + name,
				Subtitle: joinNonEmpty(" · ", "render node", drv, "/dev/dri/"+name),
				Status:   "active", Attrs: attrs,
			})
			if dev != "" {
				c.charNodes[dev] = n.ID
			}
			if c.exists(e + "/device") {
				c.attachHardware(n.ID, e+"/device", "GPU")
			}
			continue
		}
		// Display connector, e.g. card0-DP-1.
		cardName := ""
		if i := strings.IndexByte(name, '-'); i > 0 {
			cardName = name[:i]
		}
		status := c.read(dir + "/status")
		enabled := c.read(dir + "/enabled")
		sub := joinNonEmpty(" · ", "connector", status, enabled)
		attrs := map[string]string{
			"subsystem": "drm", "sysfs": "/sys/class/drm/" + name, "type": "DRM display connector",
			"status": status, "enabled": enabled, "dpms": c.read(dir + "/dpms"),
		}
		if modes := c.readLines(dir + "/modes"); len(modes) > 0 {
			attrs["modes"] = strconv.Itoa(len(modes))
			sub = joinNonEmpty(" · ", sub, fmt.Sprintf("%d modes", len(modes)))
		}
		if edid := c.read(dir + "/edid"); edid != "" {
			attrs["edid"] = fmt.Sprintf("%d bytes", len(edid))
		}
		st := "up"
		if status == "disconnected" || status == "unknown" {
			st = "inactive"
		}
		n := c.g.AddNode(&model.Node{
			ID: "drm:" + name, Kind: "drm", Group: model.GroupHardware, Label: name,
			Title: "DRM display connector " + name, Subtitle: sub, Status: st, Attrs: attrs,
		})
		if parent := c.g.Node("drm:" + cardName); parent != nil {
			c.g.AddEdge(parent.ID, n.ID, "connector", model.ClassData, "drm-connector")
		}
	}
}

// collectInput creates input devices first, then their event/mouse/js handlers.
func (c *collector) collectInput(entries []string) {
	type inputEnt struct {
		path string
		name string
	}
	var devs, handlers []inputEnt
	for _, e := range entries {
		name := filepath.Base(e)
		if strings.HasPrefix(name, "input") && isAllDigits(strings.TrimPrefix(name, "input")) {
			devs = append(devs, inputEnt{e, name})
		} else {
			handlers = append(handlers, inputEnt{e, name})
		}
	}
	// Pass 1: logical input devices.
	for _, d := range devs {
		dir := "sys/class/input/" + d.name
		iname := c.read(dir + "/name")
		phys := c.read(dir + "/phys")
		uniq := c.read(dir + "/uniq")
		drv := c.driverFromPath(dir + "/device")
		mod := c.moduleForDriver(drv)
		label := iname
		if label == "" {
			label = d.name
		}
		attrs := map[string]string{
			"id": d.name, "name": iname, "phys": phys, "uniq": uniq,
			"driver": drv, "module": mod, "sysfs": "/sys/class/input/" + d.name,
			"type": "input device", "subsystem": "input",
		}
		set := func(k, v string) {
			if v != "" {
				attrs[k] = v
			}
		}
		for _, f := range []string{"bustype", "vendor", "product", "version"} {
			set("id_"+f, c.read(dir+"/id/"+f))
		}
		set("properties", c.read(dir+"/properties"))
		if c.exists(dir + "/device") {
			set("hwpath", c.hardwarePath(dir+"/device"))
		}
		c.g.AddNode(&model.Node{
			ID: "input:" + d.name, Kind: "input", Group: model.GroupHardware, Label: label,
			Title:    "input device " + d.name + " · " + label,
			Subtitle: joinNonEmpty(" · ", "input", label, phys, drv), Status: "active", Attrs: attrs,
		})
		if c.exists(dir + "/device") {
			c.attachHardware("input:"+d.name, dir+"/device", "input")
		}
	}
	// Pass 2: handlers (eventN, mouseN, jsN, mice).
	for _, h := range handlers {
		dir := "sys/class/input/" + h.name
		dev := c.read(dir + "/dev")
		parentID := ""
		if r := c.sysReal("class/input/" + h.name + "/device"); r != "" {
			base := filepath.Base(r)
			if c.g.Node("input:"+base) != nil {
				parentID = "input:" + base
			}
		}
		attrs := map[string]string{
			"major_minor": dev, "sysfs": "/sys/class/input/" + h.name,
			"subsystem": "input", "type": "input handler",
		}
		label := h.name
		title := "input handler /dev/input/" + h.name
		subtitle := "input event interface"
		edgeLabel := "event interface"
		switch {
		case strings.HasPrefix(h.name, "event"):
			attrs["dev"] = "/dev/input/" + h.name
			title = "input event device /dev/input/" + h.name
			edgeLabel = "event interface"
		case strings.HasPrefix(h.name, "mouse"):
			attrs["dev"] = "/dev/input/" + h.name
			title = "input mouse device /dev/input/" + h.name
			edgeLabel = "mouse interface"
			subtitle = "mouse interface"
		case strings.HasPrefix(h.name, "js"):
			attrs["dev"] = "/dev/input/" + h.name
			title = "input joystick device /dev/input/" + h.name
			edgeLabel = "joystick interface"
			subtitle = "joystick interface"
		case h.name == "mice":
			attrs["dev"] = "/dev/input/mice"
			title = "merged mouse input /dev/input/mice"
			edgeLabel = "merged mice"
			subtitle = "merged mouse events"
		}
		if parentID != "" {
			if pn := c.g.Node(parentID); pn != nil {
				subtitle = joinNonEmpty(" · ", subtitle, pn.Label)
			}
		}
		if strings.HasPrefix(h.name, "event") || strings.HasPrefix(h.name, "mouse") || strings.HasPrefix(h.name, "js") {
			// dev path is /dev/input/<name>.
			attrs["dev"] = "/dev/input/" + h.name
		}
		n := c.g.AddNode(&model.Node{
			ID: "input:" + h.name, Kind: "input", Group: model.GroupHardware, Label: label,
			Title: title, Subtitle: subtitle, Status: "active", Attrs: attrs,
		})
		if dev != "" {
			c.charNodes[dev] = n.ID
		}
		if parentID != "" {
			c.g.AddEdge(parentID, n.ID, edgeLabel, model.ClassData, "input-handler")
		} else if c.exists(dir + "/device") {
			c.attachHardware(n.ID, dir+"/device", "input")
		}
	}
}

// ---- /dev scan ----

type devWalkState struct {
	symlinks []string
	groups   map[string][]string // group node id -> /dev paths
}

func (c *collector) collectDev() {
	c.g.Source("/dev (recursive device node and symlink scan)")
	state := &devWalkState{groups: map[string][]string{}}
	skipDirs := map[string]bool{
		"dev/pts": true, "dev/shm": true, "dev/mqueue": true, "dev/hugepages": true,
	}
	skipLinks := map[string]bool{
		"dev/fd": true, "dev/stdin": true, "dev/stdout": true, "dev/stderr": true,
		"dev/core": true, "dev/log": true, "dev/ptmx/pts": true, "dev/console": false,
	}
	_ = filepath.WalkDir(c.p("dev"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel := p
		if c.root != "/" {
			r, e := filepath.Rel(c.root, p)
			if e != nil {
				return nil
			}
			rel = r
		} else {
			rel = strings.TrimPrefix(p, "/")
		}
		rel = filepath.ToSlash(rel)
		if rel == "dev" {
			return nil
		}
		if skipDirs[rel] {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if skipLinks[rel] {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		mode := d.Type()
		if mode&fs.ModeSymlink != 0 {
			// Skip symlinked directories early.
			if st, e := os.Stat(p); e != nil || st.IsDir() {
				return nil
			}
			state.symlinks = append(state.symlinks, rel)
			return nil
		}
		// Device node (char or block).
		st, e := os.Stat(p)
		if e != nil {
			return nil
		}
		if st.Mode()&os.ModeDevice == 0 {
			return nil
		}
		rdev := rdevOf(st)
		maj := int(unix.Major(rdev))
		min := int(unix.Minor(uint64(rdev)))
		dev := devString(maj, min)
		if st.Mode()&os.ModeCharDevice == 0 {
			// Block node.
			if bi := c.blockByDev[dev]; bi != nil {
				path := "/" + rel
				if bi.udev != nil && path != bi.udev["DEVNAME"] && path != "/dev/"+bi.name {
					// Extra hard link or primary path; add as alias if not primary.
					c.attachOrAliasDevNode(path, bi.id)
				}
			}
			return nil
		}
		// Character node.
		path := "/" + rel
		c.charNodeForPath(path, rel, maj, min, dev, state)
		return nil
	})
	// Group nodes get their final summaries.
	for gid, paths := range state.groups {
		if n := c.g.Node(gid); n != nil {
			sort.Strings(paths)
			n.Attrs["devices"] = strings.Join(paths, ", ")
			n.Attrs["device_count"] = strconv.Itoa(len(paths))
			if gid == "char:cpu-msr" {
				n.Subtitle = fmt.Sprintf("MSR access · %d CPU devices", len(paths))
			} else if gid == "char:std-misc" {
				n.Subtitle = "null, zero, full, random, urandom"
			}
		}
	}
	// Symlink aliases are resolved after every device node exists.
	for _, rel := range state.symlinks {
		c.aliasForSymlink(rel)
	}
	// The shared /dev/rfkill character device controls every rfkill switch.
	if ctrl := c.g.Node("char:misc:rfkill"); ctrl != nil {
		for _, n := range c.g.Nodes {
			if n.Kind == "rfkill" {
				c.g.AddEdge(ctrl.ID, n.ID, "controls", model.ClassData, "rfkill-control")
			}
		}
	}
}

func (c *collector) attachOrAliasDevNode(path, targetID string) {
	n := c.g.Node(targetID)
	if n == nil {
		return
	}
	primary := n.Attrs["dev"]
	if primary == "" || primary == path {
		if primary == "" {
			c.g.SetAttr(targetID, "dev", path)
		}
		return
	}
	c.addDevAlias(path, targetID, "device node")
}

// charNodeForPath resolves an existing tty/audio/class node or creates a new
// character device node for an uncovered /dev node.
func (c *collector) charNodeForPath(path, rel string, maj, min int, dev string, state *devWalkState) {
	if id := c.ttyByDev[dev]; id != "" {
		c.attachOrAliasDevNode(path, id)
		c.charNodes[dev] = id
		return
	}
	if id := c.charNodes[dev]; id != "" {
		c.attachOrAliasDevNode(path, id)
		return
	}
	// Grouped pseudo-device families.
	switch {
	case strings.HasPrefix(path, "/dev/vcs"):
		c.addGroupedChar("char:vcs", "vcs / vcsa / vcsu", "Virtual console memory devices",
			"console memory", "character device (console memory)", path, dev, state)
		c.g.SetAttr("char:vcs", "subsystem", "vc")
		if c.g.Node("tty:console") != nil {
			if len(state.groups["char:vcs"]) == 1 {
				c.g.AddEdge("tty:console", "char:vcs", "console memory", model.ClassData, "console-memory")
			}
		}
		return
	case strings.HasPrefix(path, "/dev/cpu/") && strings.HasSuffix(path, "/msr"):
		c.addGroupedChar("char:cpu-msr", "cpu/*/msr", "CPU model-specific registers",
			"MSR access", "character device (x86 MSR)", path, dev, state)
		c.g.SetAttr("char:cpu-msr", "major", strconv.Itoa(maj))
		c.g.SetAttr("char:cpu-msr", "subsystem", "cpu")
		return
	case path == "/dev/null" || path == "/dev/zero" || path == "/dev/full" || path == "/dev/random" || path == "/dev/urandom":
		c.addGroupedChar("char:std-misc", "null, zero, full, random, urandom", "Standard character devices",
			"standard I/O", "character device (mem)", path, dev, state)
		c.g.SetAttr("char:std-misc", "subsystem", "mem")
		return
	}
	// Create a new char device node from sysfs information.
	sysDir := "sys/dev/char/" + dev
	subsystem := ""
	if s := c.readlink(sysDir + "/subsystem"); s != "" {
		subsystem = filepath.Base(s)
	}
	ue := c.readKV(sysDir + "/uevent")
	devName := firstNonEmpty(ue["DEVNAME"], strings.TrimPrefix(path, "/dev/"))
	baseName := filepath.Base(devName)
	dirName := filepath.Base(filepath.Dir(devName))
	if dirName == "." || dirName == "/" || dirName == "" {
		dirName = baseName
	}
	driver := c.driverFromPath(sysDir + "/device")
	if driver == "" {
		real := c.sysReal("dev/char/" + dev)
		if i := strings.Index(real, "/drivers/"); i >= 0 {
			rest := real[i+len("/drivers/"):]
			driver = strings.Split(rest, "/")[0]
		}
	}
	mod := c.moduleForDriver(driver)
	cls := subsystem
	if cls == "" {
		cls = "char"
	}
	id := "char:" + cls + ":" + sanitizeID(baseName)
	if c.g.Node(id) != nil {
		id += ":" + strconv.Itoa(min)
	}
	title := "character device " + path
	subtitle := joinNonEmpty(" · ", "character device", cls, driver, path)
	attrs := map[string]string{
		"dev": path, "major": strconv.Itoa(maj), "minor": strconv.Itoa(min),
		"major_minor": dev, "subsystem": cls, "driver": driver, "module": mod,
		"type": "character device (" + cls + ")", "sysfs": c.sysReal("dev/char/" + dev),
		"dev_name": devName,
	}
	for _, k := range []string{"MODALIAS", "DEVTYE", "DEVTYPE"} {
		if v := ue[k]; v != "" {
			attrs[strings.ToLower(k)] = v
		}
	}
	if c.exists(sysDir + "/device") {
		attrs["hwpath"] = c.hardwarePath(sysDir + "/device")
	}
	n := c.g.AddNode(&model.Node{
		ID: id, Kind: "chardev", Group: model.GroupHardware, Label: baseName,
		Title: title, Subtitle: subtitle, Status: "active", Attrs: attrs,
	})
	c.charNodes[dev] = n.ID
	if c.exists(sysDir + "/device") {
		c.attachHardware(n.ID, sysDir+"/device", "interface")
	}
}

func (c *collector) addGroupedChar(id, label, title, category, typeName, path, dev string, state *devWalkState) {
	if n := c.g.Node(id); n == nil {
		n = c.g.AddNode(&model.Node{
			ID: id, Kind: "chardev", Group: model.GroupHardware, Label: label,
			Title: title, Subtitle: category, Status: "active",
			Attrs: map[string]string{"type": typeName, "subsystem": category},
		})
	}
	c.charNodes[dev] = id
	state.groups[id] = append(state.groups[id], path)
}

func (c *collector) nodeForDevTarget(targetRel string) string {
	targetRel = strings.TrimPrefix(targetRel, "/")
	if !strings.HasPrefix(targetRel, "dev/") {
		return ""
	}
	// Fast path by name for block devices.
	base := filepath.Base(targetRel)
	// Stat resolves the final device node.
	st, err := os.Stat(c.p(targetRel))
	if err != nil {
		return ""
	}
	if st.Mode()&os.ModeDevice == 0 {
		return ""
	}
	rdev := rdevOf(st)
	maj := int(unix.Major(rdev))
	min := int(unix.Minor(rdev))
	dev := devString(maj, min)
	if st.Mode()&os.ModeCharDevice == 0 {
		if bi := c.blockByDev[dev]; bi != nil {
			return bi.id
		}
		if bi := c.blockBySys[base]; bi != nil {
			return bi.id
		}
		return ""
	}
	if id := c.ttyByDev[dev]; id != "" {
		return id
	}
	if id := c.charNodes[dev]; id != "" {
		return id
	}
	return ""
}

func (c *collector) aliasForSymlink(rel string) {
	devPath := "/" + rel
	target := c.real(rel)
	if target == "" {
		return
	}
	targetRel := strings.TrimPrefix(target, "/")
	if !strings.HasPrefix(targetRel, "dev/") {
		return
	}
	id := c.nodeForDevTarget(targetRel)
	if id == "" {
		return
	}
	// The alias itself must not be the primary device node path.
	if n := c.g.Node(id); n != nil && n.Attrs["dev"] == devPath {
		return
	}
	c.addDevAlias(devPath, id, "symlink to /"+targetRel)
}

func rdevOf(st os.FileInfo) uint64 {
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		return uint64(sys.Rdev)
	}
	return 0
}
