package collect

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"wire/internal/model"
)

var serialPrefixes = []string{
	"ttyS", "ttyUSB", "ttyACM", "ttyAMA", "ttyXRUSB", "ttyAP", "ttyGS", "ttyTHS",
	"ttySC", "ttyMI", "ttyLP", "ttyRPMSG", "ttyMSM", "ttySTM", "ttyPS", "ttyUL",
	"ttymxc", "ttyAML", "ttyMAX", "ttyF", "ttyGEN", "ttySI", "ttyCH", "ttyMXC",
	"ttySC", "ttyV", "tty0", // tty0 is excluded specially below
}

var uartTypeNames = map[int64]string{
	0: "unknown / no UART", 1: "8250", 2: "16450", 3: "16550", 4: "16550A",
	5: "16550A (FSL)", 6: "16650", 7: "16650V2", 8: "16654", 9: "16750",
	10: "16850", 11: "16950", 12: "16954", 13: "16C950/954", 14: "16C950/954",
	15: "16C950/954", 16: "16C950/954", 17: "16C950/954", 18: "16C950/954",
	19: "16C950/954", 20: "16C950/954", 21: "16C950/954", 22: "16C950/954",
}

func isSerialTTY(name string) bool {
	if name == "tty0" {
		return false
	}
	for _, p := range serialPrefixes {
		if p == "tty0" {
			continue
		}
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func ttyClass(name, driver string) string {
	switch {
	case isSerialTTY(name):
		return "serial"
	case name == "ptmx":
		return "pty-master"
	case name == "console" || name == "tty" || name == "ttyprintk":
		return "console"
	case strings.HasPrefix(name, "tty") && isAllDigits(strings.TrimPrefix(name, "tty")):
		return "vt"
	case driver == "serial8250" || driver == "serial" || strings.Contains(driver, "serial"):
		return "serial"
	case strings.HasPrefix(name, "hvc") || strings.HasPrefix(name, "hvsi") || strings.HasPrefix(name, "xvc"):
		return "hypervisor-console"
	case strings.HasPrefix(name, "rfcomm"):
		return "bluetooth-serial"
	default:
		return "tty"
	}
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (c *collector) collectTTY() {
	c.g.Source("/sys/class/tty")
	c.g.Source("/dev/pts")
	activeVT := c.read("sys/class/tty/tty0/active")
	if activeVT == "" {
		activeVT = c.read("sys/class/tty/tty0/active")
	}
	drivers := parseTTYDrivers(c.readLines("proc/tty/drivers"))

	type ttyEntry struct {
		name   string
		nodeID string
		class  string
	}
	var entries []ttyEntry
	for _, dir := range c.dirs("sys/class/tty") {
		name := filepath.Base(dir)
		dev := c.read(dir + "/dev")
		driver := c.driverFromPath(dir + "/device")
		if driver == "" || driver == "port" {
			if strings.Contains(c.sysReal("class/tty/"+name+"/device"), "serial8250") {
				driver = "serial8250"
			}
		}
		if driver == "" {
			driver = driverFromTTYDrivers(drivers, name)
		}
		cls := ttyClass(name, driver)
		id := "tty:" + name
		status := "active"
		attrs := map[string]string{
			"dev": c.devPathForDev(dev, name), "tty_class": cls,
			"driver": driver, "module": c.moduleForDriver(driver),
			"sysfs": "/sys/class/tty/" + name, "major_minor": dev,
			"type": ttyClassTitle(cls),
		}
		subtitle := ""
		title := "tty " + name
		switch cls {
		case "serial":
			port := c.read(dir + "/port")
			irq := c.read(dir + "/irq")
			uartclk := c.read(dir + "/uartclk")
			typ := c.read(dir + "/type")
			line := c.read(dir + "/line")
			iomem := c.read(dir + "/iomem_base")
			flags := c.read(dir + "/flags")
			ti, _ := strconv.ParseInt(typ, 10, 64)
			tn := uartTypeNames[ti]
			if tn == "" && typ != "" {
				tn = "type " + typ
			}
			setAttr(attrs, "uart_type", typ)
			setAttr(attrs, "tty_type", tn)
			setAttr(attrs, "port", port)
			setAttr(attrs, "irq", irq)
			setAttr(attrs, "uartclk", uartclk)
			setAttr(attrs, "line", line)
			setAttr(attrs, "iomem_base", iomem)
			setAttr(attrs, "flags", flags)
			title = "serial port /dev/" + name
			if typ == "0" || typ == "" {
				if strings.HasPrefix(name, "ttyS") {
					status = "inactive"
				}
			}
			subtitle = joinNonEmpty(" · ", driver, "port "+port, "irq "+irq, tn)
			if strings.HasPrefix(name, "ttyS") && typ == "0" {
				subtitle = joinNonEmpty(" · ", driver, "port "+port, "irq "+irq, "no UART detected")
			}
		case "vt":
			subtitle = "virtual console"
			title = "virtual console /dev/" + name
			if name == "tty0" {
				subtitle = "current VT alias"
				if activeVT != "" {
					attrs["active"] = activeVT
					subtitle += " (" + activeVT + ")"
				}
				status = "active"
			} else if name == activeVT {
				subtitle += " · active"
				attrs["active"] = "yes"
				status = "up"
			} else {
				status = "inactive"
			}
		case "pty-master":
			title = "pseudo-terminal multiplexer /dev/ptmx"
			subtitle = "pty master"
		case "console":
			title = "console device /dev/" + name
			subtitle = "system console"
			if name == "tty" {
				title = "controlling terminal /dev/tty"
				subtitle = "current process controlling terminal"
			}
		default:
			title = "tty device /dev/" + name
			subtitle = joinNonEmpty(" · ", cls, driver)
		}
		if cls == "serial" || cls == "hypervisor-console" || cls == "bluetooth-serial" {
			if c.exists(dir + "/device") {
				attrs["hwpath"] = c.hardwarePath(dir + "/device")
			}
		}
		c.g.AddNode(&model.Node{
			ID: id, Kind: "tty", Group: model.GroupTTY, Label: name,
			Title: title, Subtitle: subtitle, Status: status, Attrs: attrs,
		})
		if cls == "serial" {
			c.attachHardware(id, "sys/class/tty/"+name+"/device", "UART")
		}
		entries = append(entries, ttyEntry{name: name, nodeID: id, class: cls})
		c.ttyByDev[dev] = id
	}
	// Virtual console tree: console -> tty0 -> tty1..N.
	if c.g.Node("tty:tty0") != nil {
		if c.g.Node("tty:console") != nil {
			c.g.AddEdge("tty:console", "tty:tty0", "VT master", model.ClassData, "vt")
		}
		for _, e := range entries {
			if e.class == "vt" && e.name != "tty0" {
				c.g.AddEdge("tty:tty0", e.nodeID, "virtual console", model.ClassData, "vt")
			}
		}
	}
	c.collectPTYs()
}

func setAttr(m map[string]string, k, v string) {
	if v != "" {
		m[k] = v
	}
}

func ttyClassTitle(cls string) string {
	switch cls {
	case "serial":
		return "serial port"
	case "vt":
		return "virtual terminal"
	case "pty-master":
		return "pty master"
	case "pty":
		return "pseudo-terminal"
	case "console":
		return "console"
	case "hypervisor-console":
		return "hypervisor console"
	}
	return "tty"
}

func (c *collector) devPathForDev(dev, name string) string {
	if dev == "" {
		return ""
	}
	// /dev/ttyS0, /dev/tty1, /dev/ptmx, ...
	switch {
	case strings.HasPrefix(name, "tty") && !strings.HasPrefix(name, "ttyprintk"):
		return "/dev/" + name
	case name == "ptmx" || name == "console":
		return "/dev/" + name
	}
	return "/dev/" + name
}

type ttyDriverEntry struct {
	name    string
	devPref string
	major   int
	minorLo int
	minorHi int
	kind    string
}

func parseTTYDrivers(lines []string) []ttyDriverEntry {
	var out []ttyDriverEntry
	for _, line := range lines {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		e := ttyDriverEntry{devPref: f[0], name: f[1], kind: f[len(f)-1]}
		e.major = atoiSafe(f[2])
		a, b, ok := strings.Cut(f[3], "-")
		if ok {
			e.minorLo = atoiSafe(a)
			e.minorHi = atoiSafe(b)
		} else {
			n := atoiSafe(f[3])
			e.minorLo, e.minorHi = n, n
		}
		out = append(out, e)
	}
	return out
}

func driverFromTTYDrivers(drivers []ttyDriverEntry, name string) string {
	for _, d := range drivers {
		if d.devPref == "" {
			continue
		}
		if strings.HasPrefix("/dev/"+name, d.devPref) && !strings.HasPrefix(d.devPref, "/dev/pts") && !strings.HasPrefix(d.devPref, "/dev/ptm") {
			return d.name
		}
	}
	return ""
}

func (c *collector) collectPTYs() {
	// Find processes using each pty (best effort; other users' processes may
	// not be inspectable).
	users := map[string][]string{}
	if entries, err := os.ReadDir(c.p("proc")); err == nil {
		for _, e := range entries {
			if !e.IsDir() || !isAllDigits(e.Name()) {
				continue
			}
			pid := e.Name()
			comm := strings.TrimSpace(c.read("proc/" + pid + "/comm"))
			for _, fd := range []string{"0", "1", "2"} {
				if t, err := os.Readlink(c.p("proc/" + pid + "/fd/" + fd)); err == nil {
					if strings.HasPrefix(t, "/dev/pts/") {
						label := pid
						if comm != "" {
							label += ":" + comm
						}
						users[t] = appendUnique(users[t], label)
					}
				}
			}
		}
	}
	ptys := c.entries("dev/pts")
	hasPTMX := c.g.Node("tty:ptmx") != nil
	for _, name := range ptys {
		if !isAllDigits(name) {
			continue
		}
		dev := "136:" + name
		id := "tty:pts/" + name
		path := "/dev/pts/" + name
		u := users[path]
		sort.Strings(u)
		attrs := map[string]string{
			"dev": path, "tty_class": "pty", "type": "pseudo-terminal",
			"major_minor": dev, "sysfs": "/dev/pts/" + name,
		}
		sub := "pseudo-terminal"
		if len(u) > 0 {
			attrs["users"] = strings.Join(u, ", ")
			sub += fmt.Sprintf(" · %d user(s)", len(u))
		}
		c.g.AddNode(&model.Node{
			ID: id, Kind: "tty", Group: model.GroupTTY, Label: "pts/" + name,
			Title: "pseudo-terminal " + path, Subtitle: sub, Status: "active", Attrs: attrs,
		})
		c.ttyByDev[dev] = id
		if hasPTMX {
			c.g.AddEdge("tty:ptmx", id, "pty pair", model.ClassData, "pty")
		}
	}
}

func appendUnique(in []string, s string) []string {
	for _, x := range in {
		if x == s {
			return in
		}
	}
	return append(in, s)
}
