package collect

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"wire/internal/model"
)

var (
	pciNameRE = regexp.MustCompile(`^[0-9a-fA-F]{4}:[0-9a-fA-F]{2}:[0-9a-fA-F]{2}\.[0-7]$`)
	usbNameRE = regexp.MustCompile(`^(usb\d+|\d+-[\d.]+)$`)
)

var pciClassNames = map[string]string{
	"0100": "SCSI storage controller", "0101": "IDE interface", "0104": "RAID bus controller",
	"0105": "SATA controller", "0106": "SATA controller", "0107": "SATA controller",
	"0108": "NVMe controller", "0180": "Mass storage controller",
	"0200": "Ethernet controller", "0280": "Network controller", "0207": "InfiniBand controller",
	"0300": "VGA compatible controller", "0302": "3D controller", "0380": "Display controller",
	"0400": "Video device", "0401": "Multimedia audio controller", "0403": "Audio device",
	"0480": "Multimedia controller", "0500": "RAM memory", "0580": "Memory controller",
	"0600": "Host bridge", "0601": "ISA bridge", "0604": "PCI bridge", "0608": "PCI bridge",
	"0680": "Bridge", "0700": "Serial controller", "0701": "Parallel controller",
	"0702": "Multiport serial controller", "0780": "Communication controller",
	"0800": "PIC", "0801": "DMA controller", "0802": "Timer", "0803": "RTC",
	"0805": "SD host controller", "0806": "IOMMU", "0807": "IOMMU",
	"0880": "System peripheral", "0900": "Keyboard controller", "0901": "Pen controller",
	"0902": "Mouse controller", "0903": "Scanner controller", "0980": "Input device controller",
	"0a00": "Docking station", "0b40": "Co-processor", "0c00": "FireWire controller",
	"0c03": "USB controller", "0c04": "Fibre Channel", "0c05": "SMBus controller",
	"0c06": "InfiniBand controller", "0c07": "IPMI interface", "0c80": "Serial bus controller",
	"0d00": "Network controller", "0d11": "Bluetooth controller", "0d80": "Wireless controller",
	"0e00": "I2O controller", "0f00": "Satellite controller", "1000": "Encryption controller",
	"1080": "Encryption controller", "1100": "Signal processing controller",
	"1180": "Signal processing controller", "1200": "Processing accelerator",
	"1300": "Non-essential instrumentation", "4000": "Coprocessor",
}

func pciClassName(class string) string {
	class = strings.ToLower(strings.TrimPrefix(class, "0x"))
	if len(class) < 4 {
		return "PCI device"
	}
	base := class[:4]
	if n, ok := pciClassNames[base]; ok {
		return n
	}
	if n, ok := pciClassNames[base[:2]+"00"]; ok {
		return n
	}
	return "PCI device (class 0x" + base + ")"
}

func (c *collector) collectHardware() {
	c.g.Source("/sys/bus/pci/devices")
	c.g.Source("/sys/bus/usb/devices")
	for _, d := range c.glob("sys/bus/pci/devices/*") {
		c.ensurePCI(filepath.Base(d))
	}
	for _, d := range c.glob("sys/bus/usb/devices/*") {
		name := filepath.Base(d)
		if strings.Contains(name, ":") {
			continue
		}
		if usbNameRE.MatchString(name) {
			c.ensureUSB(name)
		}
	}
}

func (c *collector) ensurePCI(addr string) string {
	if !pciNameRE.MatchString(addr) {
		return ""
	}
	id := "pci:" + addr
	if c.pciNodes[addr] && c.g.Node(id) != nil {
		return id
	}
	c.pciNodes[addr] = true
	base := "sys/bus/pci/devices/" + addr
	ue := c.readKV(base + "/uevent")
	vendor := c.read(base + "/vendor")
	device := c.read(base + "/device")
	class := c.read(base + "/class")
	drv := c.driverFromPath(base)
	mod := c.moduleForDriver(drv)
	subsysVendor := c.read(base + "/subsystem_vendor")
	subsysDevice := c.read(base + "/subsystem_device")
	irq := c.read(base + "/irq")
	numa := c.read(base + "/numa_node")
	classDesc := pciClassName(class)
	title := "PCI " + addr + " · " + classDesc
	if vendor != "" || device != "" {
		title += fmt.Sprintf(" · %s:%s", strings.TrimPrefix(vendor, "0x"), strings.TrimPrefix(device, "0x"))
	}
	subtitle := joinNonEmpty(" · ", classDesc, drv)
	if drv == "" {
		subtitle = joinNonEmpty(" · ", classDesc, "unbound")
	}
	status := "active"
	if drv == "" {
		status = "unbound"
	}
	attrs := map[string]string{
		"address": addr, "vendor": vendor, "device": device, "class": class,
		"class_name": classDesc, "driver": drv, "module": mod, "irq": irq,
		"numa_node": numa, "subsystem_vendor": subsysVendor, "subsystem_device": subsysDevice,
		"sysfs": "/sys/bus/pci/devices/" + addr, "modalias": ue["MODALIAS"],
	}
	if drv == "" {
		attrs["driver"] = ""
	}
	n := c.g.AddNode(&model.Node{
		ID: id, Kind: "pci", Group: model.GroupHardware, Label: addr,
		Title: title, Subtitle: subtitle, Status: status, Attrs: attrs,
	})
	if n.Attrs["driver"] == "" {
		delete(n.Attrs, "driver")
	}
	// Parent PCI device (nearest PCI ancestor in the sysfs path).
	real := c.sysReal("bus/pci/devices/" + addr)
	parts := strings.Split(real, "/")
	for i := len(parts) - 2; i >= 0; i-- {
		if pciNameRE.MatchString(parts[i]) {
			parent := parts[i]
			if parent != addr {
				pid := c.ensurePCI(parent)
				c.g.AddEdge(pid, id, "PCI bridge", model.ClassData, "pci-parent")
			}
			break
		}
	}
	return id
}

func (c *collector) ensureUSB(name string) string {
	if !usbNameRE.MatchString(name) {
		return ""
	}
	id := "usb:" + name
	if c.usbNodes[name] && c.g.Node(id) != nil {
		return id
	}
	c.usbNodes[name] = true
	base := "sys/bus/usb/devices/" + name
	vid := c.read(base + "/idVendor")
	pid := c.read(base + "/idProduct")
	product := c.read(base + "/product")
	manufacturer := c.read(base + "/manufacturer")
	serial := c.read(base + "/serial")
	drv := c.read(base + "/driver")
	if drv == "" {
		drv = filepath.Base(c.readlink(base + "/driver"))
	}
	mods := c.usbDeviceModules(name)
	var drvNames []string
	for _, d := range c.glob(base + ":*") {
		if x := c.driverFromPath(d); x != "" {
			drvNames = append(drvNames, x)
		}
	}
	sort.Strings(drvNames)
	drvNames = uniqueStrings(drvNames)
	label := name
	title := "USB device " + name
	if product != "" {
		title = product
	} else if strings.HasPrefix(name, "usb") {
		title = "USB root hub " + name
	}
	subtitle := joinNonEmpty(" · ", manufacturer, product)
	if vid != "" || pid != "" {
		subtitle = joinNonEmpty(" · ", subtitle, vid+":"+pid)
	}
	if len(drvNames) > 0 {
		subtitle = joinNonEmpty(" · ", subtitle, strings.Join(drvNames, ","))
	}
	attrs := map[string]string{
		"usb_name": name, "vendor_id": vid, "product_id": pid, "manufacturer": manufacturer,
		"product": product, "serial": serial, "driver": strings.Join(drvNames, ", "),
		"module": strings.Join(mods, ", "), "speed": c.read(base + "/speed"),
		"version": c.read(base + "/version"), "busnum": c.read(base + "/busnum"),
		"devnum": c.read(base + "/devnum"), "devpath": c.read(base + "/devpath"),
		"bDeviceClass":   c.read(base + "/bDeviceClass"),
		"bNumInterfaces": c.read(base + "/bNumInterfaces"),
		"maxchild":       c.read(base + "/maxchild"),
		"power_control":  c.read(base + "/power/control"),
		"sysfs":          "/sys/bus/usb/devices/" + name,
	}
	if len(mods) > 0 {
		attrs["modules"] = strings.Join(mods, ", ")
	}
	status := "active"
	if len(drvNames) == 0 && !strings.HasPrefix(name, "usb") {
		status = "unbound"
	}
	c.g.AddNode(&model.Node{
		ID: id, Kind: "usb", Group: model.GroupHardware, Label: label,
		Title: title, Subtitle: subtitle, Status: status, Attrs: attrs,
	})
	// Parent: either a PCI controller (root hub) or the parent USB device.
	real := c.sysReal("bus/usb/devices/" + name)
	parts := strings.Split(real, "/")
	if strings.HasPrefix(name, "usb") {
		for i := len(parts) - 2; i >= 0; i-- {
			if pciNameRE.MatchString(parts[i]) {
				pid := c.ensurePCI(parts[i])
				c.g.AddEdge(pid, id, "USB controller", model.ClassData, "usb-controller")
				break
			}
		}
	} else {
		parent := ""
		if i := strings.LastIndex(name, "."); i > 0 {
			parent = name[:i]
		} else if i := strings.Index(name, "-"); i > 0 {
			parent = "usb" + name[:i]
		}
		if parent != "" && usbNameRE.MatchString(parent) {
			pid := c.ensureUSB(parent)
			c.g.AddEdge(pid, id, "USB port", model.ClassData, "usb-parent")
		}
	}
	return id
}

func (c *collector) ensurePlatform(name string) string {
	if name == "" {
		return ""
	}
	id := "platform:" + name
	if c.g.Node(id) != nil {
		return id
	}
	base := "sys/bus/platform/devices/" + name
	drv := c.driverFromPath(base)
	mod := c.moduleForDriver(drv)
	title := "platform device " + name
	subtitle := joinNonEmpty(" · ", "platform", drv)
	attrs := map[string]string{
		"platform_name": name, "driver": drv, "module": mod,
		"sysfs": "/sys/bus/platform/devices/" + name,
	}
	c.g.AddNode(&model.Node{
		ID: id, Kind: "platform", Group: model.GroupHardware, Label: name,
		Title: title, Subtitle: subtitle, Status: "active", Attrs: attrs,
	})
	// Attach to a parent PCI or platform device if the sysfs path has one.
	real := c.sysReal("bus/platform/devices/" + name)
	parts := strings.Split(real, "/")
	for i := len(parts) - 2; i >= 0; i-- {
		if pciNameRE.MatchString(parts[i]) {
			pid := c.ensurePCI(parts[i])
			c.g.AddEdge(pid, id, "platform", model.ClassData, "platform-parent")
			return id
		}
	}
	// Parent platform device: look for a sibling prefix in the real path.
	for i := len(parts) - 2; i >= 0; i-- {
		p := parts[i]
		if p == "platform" || p == "" {
			break
		}
		if p != name && c.exists("sys/bus/platform/devices/"+p) {
			pid := c.ensurePlatform(p)
			if pid != "" && pid != id {
				c.g.AddEdge(pid, id, "platform", model.ClassData, "platform-parent")
			}
			break
		}
	}
	return id
}

// hardwarePath returns the physical port path for a device symlink, e.g.
// "pci-0000:00:14.0/usb3/3-6" or "pci-0000:01:00.0".
func (c *collector) normalizeSysRel(rel string) string {
	rel = strings.TrimPrefix(rel, "/")
	rel = strings.TrimPrefix(rel, "sys/")
	return rel
}

func (c *collector) hardwarePath(deviceRel string) string {
	real := c.sysReal(c.normalizeSysRel(deviceRel))
	if real == "" {
		return ""
	}
	parts := strings.Split(real, "/")
	var out []string
	for _, p := range parts {
		switch {
		case pciNameRE.MatchString(p):
			out = append(out, "pci-"+p)
		case usbNameRE.MatchString(p):
			out = append(out, p)
		}
	}
	return strings.Join(out, "/")
}

// hardwareLeaf returns the deepest hardware node (USB device or PCI function)
// for a device symlink, creating hardware nodes as needed.
func (c *collector) hardwareLeaf(deviceRel string) string {
	real := c.sysReal(c.normalizeSysRel(deviceRel))
	if real == "" {
		return ""
	}
	parts := strings.Split(real, "/")
	usb := ""
	pci := ""
	platform := ""
	for i, p := range parts {
		if usbNameRE.MatchString(p) {
			usb = p
		}
		if pciNameRE.MatchString(p) {
			pci = p
		}
		if p == "platform" && i+1 < len(parts) {
			platform = parts[i+1]
		}
	}
	if usb != "" {
		return c.ensureUSB(usb)
	}
	if pci != "" {
		return c.ensurePCI(pci)
	}
	if platform != "" {
		return c.ensurePlatform(platform)
	}
	return ""
}

// attachHardware connects a functional node to the physical hardware that
// backs it. It returns the hardware node id (or "").
func (c *collector) attachHardware(nodeID, deviceRel, label string) string {
	hw := c.hardwareLeaf(deviceRel)
	if hw == "" || hw == nodeID {
		return ""
	}
	if label == "" {
		label = "hardware"
	}
	c.g.AddEdge(hw, nodeID, label, model.ClassData, "hardware")
	return hw
}

func uniqueStrings(in []string) []string {
	if len(in) == 0 {
		return in
	}
	out := in[:1]
	for _, s := range in[1:] {
		if s != out[len(out)-1] {
			out = append(out, s)
		}
	}
	return out
}

func atoiSafe(s string) int {
	v, _ := strconv.Atoi(strings.TrimSpace(s))
	return v
}
