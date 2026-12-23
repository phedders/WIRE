package collect

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"wire/internal/model"
)

// ---- DMI / BIOS / system identity ----

var dmiTypeRE = regexp.MustCompile(`DMI type (\d+),`)

var dmiKeyNames = map[string]string{
	"vendor": "vendor", "version": "version", "release date": "release_date",
	"address": "address", "runtime size": "runtime_size", "rom size": "rom_size",
	"characteristics": "characteristics", "bios revision": "bios_revision",
	"firmware revision": "firmware_revision",
	"manufacturer":      "manufacturer", "product name": "product_name",
	"serial number": "serial", "uuid": "uuid", "wake-up type": "wake_up_type",
	"sku number": "sku", "family": "family", "asset tag": "asset_tag",
	"features": "features", "location in chassis": "location_in_chassis",
	"type": "board_type", "lock": "lock",
	"boot-up state": "bootup_state", "power supply state": "power_supply_state",
	"thermal state": "thermal_state", "security status": "security_status",
	"oem information": "oem_information", "height": "height", "width": "width",
	"depth": "depth", "contained object handles": "contained_object_handles",
	"chassis handle": "chassis_handle",
}

func normalizeDMIKey(k string) string {
	lk := strings.ToLower(strings.TrimSpace(k))
	if v, ok := dmiKeyNames[lk]; ok {
		// "Type" is used both by baseboard and chassis; distinguish below.
		return v
	}
	var b strings.Builder
	prevUnderscore := false
	for _, r := range lk {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevUnderscore = false
		} else if !prevUnderscore {
			b.WriteByte('_')
			prevUnderscore = true
		}
	}
	return strings.Trim(b.String(), "_")
}

// parseDMIDecode parses the SMBIOS sections emitted by dmidecode for types
// 0 (BIOS), 1 (System), 2 (Baseboard) and 3 (Chassis).
func parseDMIDecode(text string) map[int]map[string]string {
	out := map[int]map[string]string{}
	curType := -1
	cur := map[string]string{}
	var listKey string
	var listVals []string
	flushList := func() {
		if listKey != "" && len(listVals) > 0 {
			cur[listKey] = strings.Join(listVals, "; ")
		}
		listKey = ""
		listVals = nil
	}
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(raw, "\r")
		if m := dmiTypeRE.FindStringSubmatch(line); m != nil {
			flushList()
			n, _ := strconv.Atoi(m[1])
			if n >= 0 && n <= 3 {
				curType = n
				if out[n] == nil {
					out[n] = map[string]string{}
				}
				cur = out[n]
			} else {
				curType = -1
				cur = nil
			}
			continue
		}
		if curType < 0 || cur == nil {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			flushList()
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if i := strings.IndexByte(trimmed, ':'); i > 0 {
			key := trimmed[:i]
			val := strings.TrimSpace(trimmed[i+1:])
			if listKey != "" && indent >= 2 && val == "" {
				// A nested list item: not a new key, append to the open list.
				listVals = append(listVals, key)
				continue
			}
			flushList()
			nk := normalizeDMIKey(key)
			if curType == 2 && nk == "board_type" {
				nk = "board_type"
			} else if curType == 3 && strings.EqualFold(key, "Type") {
				nk = "chassis_type"
			} else if curType != 3 && nk == "chassis_type" {
				nk = "version"
			}
			if val == "" {
				listKey = nk
				listVals = nil
			} else {
				cur[nk] = val
			}
			continue
		}
		if listKey != "" && indent >= 2 {
			listVals = append(listVals, trimmed)
		}
	}
	flushList()
	return out
}

func (c *collector) readSysFile(rel string) (string, bool) {
	b, err := os.ReadFile(c.p(rel))
	if err != nil {
		return "", os.IsPermission(err)
	}
	return strings.TrimSpace(string(b)), false
}

// sysfsDMI reads the non-root fallback fields exposed under /sys/class/dmi/id.
func (c *collector) sysfsDMI() (map[int]map[string]string, bool) {
	sec := map[int]map[string]string{0: {}, 1: {}, 2: {}, 3: {}}
	denied := false
	read := func(typ int, file, key string) {
		v, d := c.readSysFile("sys/class/dmi/id/" + file)
		if d {
			denied = true
		}
		if v != "" {
			sec[typ][key] = v
		}
	}
	read(0, "bios_vendor", "vendor")
	read(0, "bios_version", "version")
	read(0, "bios_date", "release_date")
	read(1, "sys_vendor", "manufacturer")
	read(1, "product_name", "product_name")
	read(1, "product_version", "version")
	read(1, "product_serial", "serial")
	read(1, "product_uuid", "uuid")
	read(1, "product_sku", "sku")
	read(1, "product_family", "family")
	read(2, "board_vendor", "manufacturer")
	read(2, "board_name", "product_name")
	read(2, "board_version", "version")
	read(2, "board_serial", "serial")
	read(2, "board_asset_tag", "asset_tag")
	read(3, "chassis_vendor", "manufacturer")
	read(3, "chassis_type", "chassis_type")
	read(3, "chassis_version", "version")
	read(3, "chassis_serial", "serial")
	read(3, "chassis_asset_tag", "asset_tag")
	return sec, denied
}

func firstVal(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(m[k]); v != "" && v != "Not Specified" && v != "Not Present" {
			return v
		}
	}
	return ""
}

func (c *collector) collectDMI() {
	c.g.Source("/sys/class/dmi/id")
	sys, sysDenied := c.sysfsDMI()
	sections := map[int]map[string]string{}
	full := false
	notice := ""
	provider := ""
	if c.haveCmd("dmidecode") {
		out, err := c.runCmdCombined("dmidecode")
		text := string(out)
		parsed := parseDMIDecode(text)
		if err == nil && len(parsed[0]) > 0 {
			sections = parsed
			full = true
			provider = "dmidecode"
			c.g.Source("dmidecode (SMBIOS)")
		} else {
			lower := strings.ToLower(text + " " + errString(err))
			if strings.Contains(lower, "permission denied") || strings.Contains(lower, "can't read memory") || strings.Contains(lower, "could not open") {
				notice = "BIOS/DMI details are limited: dmidecode requires sudo/root access to read SMBIOS tables. Run WIRE with sudo (or as root) for full BIOS, system, baseboard and chassis details."
			} else {
				notice = "BIOS/DMI details are limited: dmidecode could not read the SMBIOS tables. Run with sudo/root for full details (using /sys/class/dmi/id fallback)."
			}
			provider = "/sys/class/dmi/id"
		}
	} else {
		if c.opts.DisableCommands || c.root != "/" {
			notice = "dmidecode was not run (optional helper commands disabled or alternate root); BIOS/DMI details are limited to /sys/class/dmi/id. Re-run without --no-commands and with sudo/root for full SMBIOS details."
		} else {
			notice = "dmidecode not found; BIOS/DMI details are limited to /sys/class/dmi/id. Install dmidecode and run with sudo/root for full SMBIOS details."
		}
		provider = "/sys/class/dmi/id"
	}
	if !full {
		for typ, fields := range sys {
			if sections[typ] == nil {
				sections[typ] = map[string]string{}
			}
			for k, v := range fields {
				if sections[typ][k] == "" {
					sections[typ][k] = v
				}
			}
		}
		if notice == "" {
			if sysDenied {
				notice = "Some BIOS/DMI fields are restricted: run WIRE with sudo/root for serial numbers, UUID and full SMBIOS details."
			} else {
				notice = "BIOS/DMI details are limited; install dmidecode and run with sudo/root for full SMBIOS details."
			}
		}
		c.g.Warn("%s", notice)
	}
	// If sysfs fields were denied and dmidecode already produced a permission
	// warning, the notice above already explains the sudo/root requirement.
	access := "full"
	status := "active"
	if !full {
		access = "limited — run with sudo/root for full SMBIOS details"
		status = "limited"
	}

	add := func(id, kind, label, titlePrefix string, sec map[string]string, titleKeys ...string) {
		if len(sec) == 0 {
			return
		}
		attrs := map[string]string{
			"access": access, "dmi_source": provider,
		}
		if notice != "" {
			attrs["notice"] = notice
		}
		for k, v := range sec {
			if v != "" {
				attrs[k] = v
			}
		}
		titleVal := firstVal(sec, titleKeys...)
		if titleVal == "" {
			titleVal = label
		}
		sub := joinNonEmpty(" · ", firstVal(sec, "vendor", "manufacturer"), firstVal(sec, "version"), firstVal(sec, "release_date"))
		if sub == "" {
			sub = label
		}
		if !full {
			sub += " · limited"
		}
		title := titlePrefix
		if titleVal != "" {
			title += " · " + titleVal
		}
		title += " · needs sudo/root for full detail"
		if full {
			title = titlePrefix + " · " + titleVal
		}
		c.g.AddNode(&model.Node{
			ID: id, Kind: kind, Group: model.GroupBoot, Label: label,
			Title: title, Subtitle: sub, Status: status, Attrs: attrs,
		})
	}

	biosLabel := "BIOS"
	add("bios:0", "bios", biosLabel, "BIOS", sections[0], "vendor", "version")

	sysLabel := firstVal(sections[1], "product_name", "version")
	if sysLabel == "" {
		sysLabel = "System"
	}
	add("system:1", "system", sysLabel, "System", sections[1], "manufacturer", "product_name")

	boardLabel := firstVal(sections[2], "product_name", "board_type")
	if boardLabel == "" {
		boardLabel = "Baseboard"
	}
	add("baseboard:2", "baseboard", boardLabel, "Baseboard", sections[2], "manufacturer", "product_name")

	chassisLabel := chassisTypeName(firstVal(sections[3], "chassis_type"))
	if chassisLabel == "" {
		chassisLabel = "Chassis"
	}
	add("chassis:3", "chassis", chassisLabel, "Chassis", sections[3], "manufacturer", "chassis_type")
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func chassisTypeName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if i := strings.IndexByte(s, ' '); i > 0 {
		if n, err := strconv.Atoi(s[:i]); err == nil {
			s = strconv.Itoa(n)
		}
	}
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return s
	}
	names := map[int]string{
		1: "Other", 2: "Unknown", 3: "Desktop", 4: "Low Profile Desktop", 5: "Pizza Box",
		6: "Mini Tower", 7: "Tower", 8: "Portable", 9: "Laptop", 10: "Notebook",
		11: "Hand Held", 12: "Docking Station", 13: "All in One", 14: "Sub Notebook",
		15: "Space-saving", 16: "Lunch Box", 17: "Main Server Chassis", 18: "Expansion Chassis",
		19: "Sub Chassis", 20: "Bus Expansion Chassis", 21: "Peripheral Chassis", 22: "RAID Chassis",
		23: "Rack Mount Chassis", 24: "Sealed-case PC", 25: "Multi-system Chassis", 26: "CompactPCI",
		27: "AdvancedTCA", 28: "Blade", 29: "Blade Enclosure", 30: "Tablet", 31: "Convertible",
		32: "Detachable", 33: "IoT Gateway", 34: "Embedded PC", 35: "Mini PC", 36: "Stick PC",
	}
	if name, ok := names[n]; ok {
		return name
	}
	return "Chassis " + s
}

// ---- boot mode, EFI entries, loaders and running kernel ----

func (c *collector) readEfiVarRaw(prefix string) ([]byte, bool) {
	matches := c.glob("sys/firmware/efi/efivars/" + prefix + "-*")
	if len(matches) == 0 {
		return nil, false
	}
	b, err := os.ReadFile(c.p(matches[0]))
	if err != nil {
		return nil, false
	}
	if len(b) < 4 {
		return nil, false
	}
	return b[4:], true
}

func (c *collector) readEfiVarString(prefix string) (string, bool) {
	b, ok := c.readEfiVarRaw(prefix)
	if !ok {
		return "", false
	}
	return strings.TrimRight(string(b), "\x00\n"), true
}

func (c *collector) readEfiVarBool(prefix string) (bool, bool) {
	b, ok := c.readEfiVarRaw(prefix)
	if !ok || len(b) == 0 {
		return false, false
	}
	return b[len(b)-1] == 1, true
}

type efiEntry struct {
	num      string
	desc     string
	active   bool
	current  bool
	device   string
	loader   string
	partUUID string
	source   string
}

type efiBootInfo struct {
	current string
	order   string
	timeout string
	entries []efiEntry
}

var efiBootLineRE = regexp.MustCompile(`^Boot([0-9A-Fa-f]{4})(\*?)\s+(.*)$`)
var efiHDGUIDRE = regexp.MustCompile(`(?i)HD\([^,]+,[^,]+,([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})`)

func splitEFILabelPath(rest string) (string, string) {
	rest = strings.TrimSpace(rest)
	if i := strings.IndexByte(rest, '\t'); i >= 0 {
		return strings.TrimSpace(rest[:i]), strings.TrimSpace(rest[i+1:])
	}
	// efibootmgr prints a tab normally; if it was flattened, find the start of
	// the device path at a known EDK2 node name followed by '('.
	for i := 0; i < len(rest); i++ {
		if rest[i] != '(' {
			continue
		}
		// walk back over an identifier token
		j := i
		for j > 0 && (rest[j-1] == '_' || rest[j-1] == '-' || (rest[j-1] >= 'A' && rest[j-1] <= 'Z') || (rest[j-1] >= 'a' && rest[j-1] <= 'z')) {
			j--
		}
		if j < i && j > 0 && (rest[j-1] == ' ' || rest[j-1] == '\t') {
			tok := rest[j:i]
			switch tok {
			case "PciRoot", "Pci", "USB", "HD", "File", "FvFile", "VenHw", "Acpi", "AcpiEx", "MAC", "IPv4", "IPv6", "Uri", "UsbClass", "UsbWwid", "SD", "eMMC", "Unit", "Fv":
				return strings.TrimSpace(rest[:j]), strings.TrimSpace(rest[j:])
			}
		}
	}
	return rest, ""
}

func parseEFIBootmgr(text string) efiBootInfo {
	info := efiBootInfo{}
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(raw, "\r ")
		switch {
		case strings.HasPrefix(line, "BootCurrent:"):
			info.current = strings.ToUpper(strings.TrimSpace(strings.TrimPrefix(line, "BootCurrent:")))
			continue
		case strings.HasPrefix(line, "BootOrder:"):
			info.order = strings.TrimSpace(strings.TrimPrefix(line, "BootOrder:"))
			continue
		case strings.HasPrefix(line, "Timeout:"):
			info.timeout = strings.TrimSpace(strings.TrimPrefix(line, "Timeout:"))
			continue
		}
		m := efiBootLineRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		desc, path := splitEFILabelPath(m[3])
		if desc == "" {
			desc = "Boot" + strings.ToUpper(m[1])
		}
		ent := efiEntry{
			num: strings.ToUpper(m[1]), desc: desc, active: m[2] == "*",
			device: path, source: "efibootmgr",
		}
		if g := efiHDGUIDRE.FindStringSubmatch(path); g != nil {
			ent.partUUID = strings.ToLower(g[1])
		}
		if i := strings.Index(path, ")/"); i >= 0 {
			rest := path[i+2:]
			if strings.Contains(strings.ToLower(rest), ".efi") || strings.HasPrefix(rest, "\\") {
				ent.loader = rest
			}
		}
		if ent.num == info.current {
			ent.current = true
		}
		info.entries = append(info.entries, ent)
	}
	// BootCurrent may appear before or after entries; mark again.
	for i := range info.entries {
		info.entries[i].current = info.entries[i].num == info.current
	}
	return info
}

func guidFromBytes(b []byte) string {
	if len(b) < 16 {
		return ""
	}
	d1 := binary.LittleEndian.Uint32(b[0:4])
	d2 := binary.LittleEndian.Uint16(b[4:6])
	d3 := binary.LittleEndian.Uint16(b[6:8])
	return fmt.Sprintf("%08x-%04x-%04x-%x-%x", d1, d2, d3, b[8:10], b[10:16])
}

func utf16Z(b []byte) string {
	var u []uint16
	for i := 0; i+1 < len(b); i += 2 {
		v := binary.LittleEndian.Uint16(b[i : i+2])
		if v == 0 {
			break
		}
		u = append(u, v)
	}
	return string(utf16.Decode(u))
}

// parseEFIVars reads BootOrder/BootCurrent/Timeout and BootXXXX load options
// directly from efivarfs; this works without efibootmgr when the variables
// are readable.
func (c *collector) parseEFIVars() efiBootInfo {
	info := efiBootInfo{}
	if b, ok := c.readEfiVarRaw("BootCurrent"); ok && len(b) >= 2 {
		info.current = fmt.Sprintf("%04X", binary.LittleEndian.Uint16(b[:2]))
	}
	if b, ok := c.readEfiVarRaw("BootOrder"); ok {
		var parts []string
		for i := 0; i+1 < len(b); i += 2 {
			parts = append(parts, fmt.Sprintf("%04X", binary.LittleEndian.Uint16(b[i:i+2])))
		}
		info.order = strings.Join(parts, ",")
	}
	if b, ok := c.readEfiVarRaw("Timeout"); ok && len(b) >= 2 {
		info.timeout = fmt.Sprintf("%d seconds", binary.LittleEndian.Uint16(b[:2]))
	}
	matches := c.glob("sys/firmware/efi/efivars/Boot[0-9A-Fa-f][0-9A-Fa-f][0-9A-Fa-f][0-9A-Fa-f]-*")
	sort.Strings(matches)
	for _, rel := range matches {
		base := filepath.Base(rel)
		num := strings.ToUpper(strings.TrimPrefix(base[:8], "Boot"))
		b, err := os.ReadFile(c.p(rel))
		if err != nil || len(b) < 4+6 {
			continue
		}
		opt := b[4:]
		attrs := binary.LittleEndian.Uint32(opt[0:4])
		fpLen := int(binary.LittleEndian.Uint16(opt[4:6]))
		rest := opt[6:]
		// Description: UTF-16LE, NUL terminated.
		descEnd := len(rest)
		for i := 0; i+1 < len(rest); i += 2 {
			if rest[i] == 0 && rest[i+1] == 0 {
				descEnd = i
				break
			}
		}
		desc := strings.TrimSpace(utf16Z(rest[:descEnd]))
		if desc == "" {
			desc = "Boot" + num
		}
		deviceStart := descEnd + 2
		if deviceStart > len(rest) {
			deviceStart = len(rest)
		}
		dp := rest[deviceStart:]
		if fpLen >= 0 && fpLen < len(dp) {
			dp = dp[:fpLen]
		}
		// Parse EFI device path nodes for a Hard Drive node (type 4, subtype 1)
		// and extract the partition signature GUID.
		partUUID := ""
		for off := 0; off+4 <= len(dp); {
			typ, sub := dp[off], dp[off+1]
			nodeLen := int(binary.LittleEndian.Uint16(dp[off+2 : off+4]))
			if nodeLen < 4 || off+nodeLen > len(dp) {
				break
			}
			if typ == 0x7f && sub == 0xff {
				break
			}
			if typ == 4 && sub == 1 && nodeLen >= 42 {
				partUUID = guidFromBytes(dp[off+24 : off+40])
			}
			off += nodeLen
		}
		ent := efiEntry{
			num: num, desc: desc, active: attrs&1 != 0,
			current: num == info.current, partUUID: partUUID, source: "efivarfs",
		}
		info.entries = append(info.entries, ent)
	}
	return info
}

func (c *collector) collectBoot() {
	c.g.Source("/proc/cmdline")
	c.g.Source("/sys/firmware/efi")

	uefi := c.exists("sys/firmware/efi")
	platform := c.read("sys/firmware/efi/fw_platform_size")
	if platform == "64" {
		platform = "64-bit"
	} else if platform == "32" {
		platform = "32-bit"
	}
	fwVendor := c.read("sys/firmware/efi/fw_vendor")
	secure, secureOK := c.readEfiVarBool("SecureBoot")
	setup, setupOK := c.readEfiVarBool("SetupMode")
	secText := "unknown"
	if secureOK {
		if secure {
			secText = "enabled"
		} else {
			secText = "disabled"
		}
	}
	setupText := "unknown"
	if setupOK {
		if setup {
			setupText = "enabled"
		} else {
			setupText = "disabled"
		}
	}
	modeLabel := "Legacy BIOS"
	modeTitle := "Boot firmware: Legacy BIOS"
	if uefi {
		modeLabel = "UEFI"
		modeTitle = "Boot firmware: UEFI"
	}
	modeAttrs := map[string]string{
		"firmware": "BIOS", "boot_mode": "Legacy BIOS", "secure_boot": "not applicable",
		"setup_mode": "not applicable",
	}
	if uefi {
		modeAttrs["firmware"] = "UEFI"
		modeAttrs["boot_mode"] = "UEFI"
		modeAttrs["platform_size"] = platform
		modeAttrs["secure_boot"] = secText
		modeAttrs["setup_mode"] = setupText
		modeAttrs["fw_vendor"] = fwVendor
		modeAttrs["efivars"] = "/sys/firmware/efi/efivars"
	}
	modeSub := joinNonEmpty(" · ", modeLabel, platform, "Secure Boot "+secText)
	c.g.AddNode(&model.Node{
		ID: "boot:mode", Kind: "boot", Group: model.GroupBoot, Label: modeLabel,
		Title: modeTitle, Subtitle: modeSub, Status: "active", Attrs: modeAttrs,
	})
	if c.g.Node("bios:0") != nil {
		c.g.AddEdge("bios:0", "boot:mode", "firmware", model.ClassData, "firmware")
	}

	// Running kernel and command line.
	cmdline := c.read("proc/cmdline")
	release := c.read("proc/sys/kernel/osrelease")
	if release == "" {
		release = c.g.Kernel
	}
	params := parseKernelCmdline(cmdline)
	bootImage := params["BOOT_IMAGE"]
	if bootImage == "" {
		for _, cand := range []string{"boot/vmlinuz-" + release, "boot/vmlinuz", "boot/Image-" + release, "boot/Image"} {
			if c.exists(cand) {
				bootImage = "/" + cand
				break
			}
		}
	}
	var initrds []string
	for _, cand := range []string{
		"boot/initrd.img-" + release, "boot/initrd-" + release + ".img",
		"boot/initramfs-" + release + ".img", "boot/initramfs-linux.img",
	} {
		if c.exists(cand) {
			initrds = append(initrds, "/"+cand)
		}
	}
	rootSpec := firstNonEmpty(params["root"])
	kernelAttrs := map[string]string{
		"kernel": release, "current": "yes", "cmdline": cmdline,
		"boot_image": bootImage, "kernel_image": bootImage,
		"root_spec": rootSpec, "rootfstype": params["rootfstype"],
		"resume": params["resume"], "initrd": strings.Join(initrds, ", "),
		"boot_mode": modeLabel,
	}
	kernelTitle := "Running kernel " + release
	kernelSub := joinNonEmpty(" · ", release, bootImage, rootSpec)
	c.g.AddNode(&model.Node{
		ID: "boot:kernel", Kind: "kernel", Group: model.GroupBoot, Label: "Linux " + release,
		Title: kernelTitle, Subtitle: kernelSub, Status: "active", Attrs: kernelAttrs,
	})
	c.addBootKernelEdge("boot:mode", "boots", "boot-kernel")
	c.addRootInfoEdge("boot:kernel", rootSpec)

	// EFI boot entries.
	var efiInfo efiBootInfo
	efiSource := ""
	if uefi {
		efiCmdOK := false
		if c.haveCmd("efibootmgr") {
			out, err := c.runCmdCombined("efibootmgr", "-v")
			if err == nil {
				parsed := parseEFIBootmgr(string(out))
				if len(parsed.entries) > 0 || parsed.current != "" || parsed.order != "" {
					efiInfo = parsed
					efiCmdOK = true
					efiSource = "efibootmgr"
					c.g.Source("efibootmgr (EFI boot manager)")
				}
			}
		}
		if !efiCmdOK {
			efiInfo = c.parseEFIVars()
			if len(efiInfo.entries) > 0 || efiInfo.current != "" {
				efiSource = "efivarfs"
				c.g.Source("/sys/firmware/efi/efivars")
			}
		}
		if efiInfo.current == "" && efiInfo.order == "" && len(efiInfo.entries) == 0 {
			c.g.Warn("UEFI boot entries are unavailable: efibootmgr and efivarfs need root or readable EFI variables. Run with sudo/root for UEFI boot entry details.")
		}
	}
	for i := range efiInfo.entries {
		efiInfo.entries[i].source = firstNonEmpty(efiSource, efiInfo.entries[i].source)
	}
	orderIdx := map[string]int{}
	if efiInfo.order != "" {
		modeAttrs["boot_order"] = efiInfo.order
		for i, x := range strings.Split(efiInfo.order, ",") {
			orderIdx[strings.ToUpper(strings.TrimSpace(x))] = i
		}
	}
	if efiInfo.current != "" {
		modeAttrs["boot_current"] = efiInfo.current
	}
	if efiInfo.timeout != "" {
		modeAttrs["boot_timeout"] = efiInfo.timeout
	}
	c.g.SetAttr("boot:mode", "boot_order", modeAttrs["boot_order"])
	c.g.SetAttr("boot:mode", "boot_current", modeAttrs["boot_current"])
	c.g.SetAttr("boot:mode", "boot_timeout", modeAttrs["boot_timeout"])

	efiNodes := map[string]string{}
	for _, ent := range efiInfo.entries {
		id := "boot:efi:" + ent.num
		efiNodes[ent.num] = id
		status := "available"
		if ent.active {
			status = "active"
		}
		if !ent.active {
			status = "inactive"
		}
		attrs := map[string]string{
			"boot_number": ent.num, "device_path": ent.device,
			"active": strconv.FormatBool(ent.active), "current": strconv.FormatBool(ent.current),
			"source": ent.source,
		}
		if ent.loader != "" {
			attrs["loader"] = ent.loader
		}
		if ent.partUUID != "" {
			attrs["partition_uuid"] = ent.partUUID
		}
		if idx, ok := orderIdx[ent.num]; ok {
			attrs["order"] = strconv.Itoa(idx + 1)
		}
		sub := joinNonEmpty(" · ", "Boot"+ent.num, firstBool(ent.current, "current", ""), firstBool(ent.active, "active", "inactive"))
		c.g.AddNode(&model.Node{
			ID: id, Kind: "efi-entry", Group: model.GroupBoot, Label: ent.desc,
			Title:    "UEFI boot entry Boot" + ent.num + " · " + ent.desc,
			Subtitle: sub, Status: status, Attrs: attrs,
		})
		c.g.AddEdge("boot:mode", id, "boot option", model.ClassData, "efi-boot-option")
		if ent.partUUID != "" {
			if target := c.targetForPartUUID(ent.partUUID); target != "" {
				c.g.AddEdge(target, id, "boot entry", model.ClassData, "boot-entry")
			}
		}
	}
	currentEntry := ""
	if id := efiNodes[efiInfo.current]; id != "" {
		currentEntry = id
	}

	// Bootloaders and their menu entries.
	loaders := c.collectBootloaders(currentEntry, release, rootSpec)
	if len(loaders) == 0 {
		// Without a discovered bootloader/menu, the firmware boots the kernel
		// directly.
		c.addBootKernelEdge("boot:mode", "boots kernel", "boot-kernel")
	}
}

func firstBool(v bool, yes, no string) string {
	if v {
		return yes
	}
	return no
}

func parseKernelCmdline(cmd string) map[string]string {
	out := map[string]string{}
	for _, f := range strings.Fields(cmd) {
		if k, v, ok := strings.Cut(f, "="); ok {
			out[k] = v
		} else {
			out[f] = "1"
		}
	}
	return out
}

func (c *collector) addBootKernelEdge(from, label, kind string) {
	if c.g.Node(from) != nil && c.g.Node("boot:kernel") != nil {
		c.g.AddEdge(from, "boot:kernel", label, model.ClassData, kind)
	}
}

// targetForPartUUID finds the filesystem (preferred) or block device for a
// partition UUID so boot entries can be explored back to their storage chain.
func (c *collector) targetForPartUUID(uuid string) string {
	uuid = strings.ToLower(strings.TrimSpace(uuid))
	if uuid == "" {
		return ""
	}
	names := make([]string, 0, len(c.blockBySys))
	for n := range c.blockBySys {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		bi := c.blockBySys[n]
		if bi == nil || strings.ToLower(bi.partuuid) != uuid {
			continue
		}
		if fsID := c.blockFS[bi.id]; fsID != "" && c.g.Node(fsID) != nil {
			return fsID
		}
		if c.g.Node(bi.id) != nil {
			return bi.id
		}
	}
	return ""
}

// fsForPath returns the filesystem backing the most specific mount that
// contains path.
func (c *collector) fsForPath(path string) string {
	best := ""
	bestFS := ""
	for _, mi := range c.mountsByID {
		if mi.nodeID == "" || mi.fsID == "" || mi.mountpoint == "" {
			continue
		}
		mp := mi.mountpoint
		if mp == "/" || path == mp || strings.HasPrefix(path, strings.TrimRight(mp, "/")+"/") {
			if len(mp) > len(best) {
				best = mp
				bestFS = mi.fsID
			}
		}
	}
	if bestFS != "" && c.g.Node(bestFS) != nil {
		return bestFS
	}
	return ""
}

// addRootInfoEdge adds an informational edge from a boot kernel to the
// filesystem/mount named by root=... on its command line. Info edges do not
// participate in rank assignment, avoiding a boot/mount cycle in the layout.
func (c *collector) addRootInfoEdge(kernelID, rootSpec string) {
	if rootSpec == "" || c.g.Node(kernelID) == nil {
		return
	}
	target := c.resolveRoot(rootSpec)
	if target == "" || target == kernelID {
		return
	}
	c.g.AddEdge(kernelID, target, "boots root", model.ClassInfo, "boot-root")
}

func (c *collector) resolveRoot(spec string) string {
	if spec == "" {
		return ""
	}
	// Prefer the root mount if one is mounted at "/".
	for _, mi := range c.mountsByID {
		if mi.mountpoint == "/" && mi.fsID != "" && c.g.Node(mi.fsID) != nil {
			if strings.HasPrefix(spec, "UUID=") || strings.HasPrefix(spec, "PARTUUID=") || strings.HasPrefix(spec, "LABEL=") || strings.HasPrefix(spec, "/dev/") {
				// Verify the spec points at this root where possible; the running
				// root is authoritative for the current kernel.
				if c.specMatchesRoot(spec, mi.fsID, mi.source, mi.dev) {
					return mi.fsID
				}
			}
		}
	}
	// Generic resolution for other kernels/entries.
	val := spec
	switch {
	case strings.HasPrefix(val, "UUID="):
		val = strings.TrimPrefix(val, "UUID=")
		for _, n := range c.g.Nodes {
			if n.Kind == "fs" && strings.EqualFold(n.Attrs["uuid"], val) {
				return n.ID
			}
		}
		for _, n := range c.g.Nodes {
			if n.Attrs != nil && strings.EqualFold(n.Attrs["uuid"], val) {
				if fsID := c.blockFS[n.ID]; fsID != "" && c.g.Node(fsID) != nil {
					return fsID
				}
			}
		}
	case strings.HasPrefix(val, "PARTUUID="):
		return c.targetForPartUUID(strings.TrimPrefix(val, "PARTUUID="))
	case strings.HasPrefix(val, "LABEL="):
		val = strings.TrimPrefix(val, "LABEL=")
		for _, n := range c.g.Nodes {
			if n.Kind == "fs" && strings.EqualFold(n.Attrs["label"], val) {
				return n.ID
			}
		}
	case strings.HasPrefix(val, "/dev/mapper/"):
		name := strings.TrimPrefix(val, "/dev/mapper/")
		for _, n := range c.g.Nodes {
			if n.Attrs != nil && strings.EqualFold(n.Attrs["dm_name"], name) {
				if fsID := c.blockFS[n.ID]; fsID != "" && c.g.Node(fsID) != nil {
					return fsID
				}
				return n.ID
			}
		}
	case strings.HasPrefix(val, "/dev/"):
		name := strings.TrimPrefix(val, "/dev/")
		if strings.Contains(name, "/") {
			parts := strings.Split(name, "/")
			name = parts[len(parts)-1]
		}
		if bi := c.blockBySys[name]; bi != nil {
			if fsID := c.blockFS[bi.id]; fsID != "" && c.g.Node(fsID) != nil {
				return fsID
			}
			if c.g.Node(bi.id) != nil {
				return bi.id
			}
		}
	}
	return ""
}

func (c *collector) specMatchesRoot(spec, fsID, source, dev string) bool {
	val := spec
	switch {
	case strings.HasPrefix(val, "UUID="):
		u := strings.TrimPrefix(val, "UUID=")
		for _, n := range c.g.Nodes {
			if n.ID == fsID && (strings.EqualFold(n.Attrs["uuid"], u) || strings.EqualFold(n.Attrs["fs_uuid"], u)) {
				return true
			}
		}
		return false
	case strings.HasPrefix(val, "PARTUUID="):
		u := strings.ToLower(strings.TrimPrefix(val, "PARTUUID="))
		for _, n := range c.g.Nodes {
			if n.ID == fsID && strings.ToLower(n.Attrs["partuuid"]) == u {
				return true
			}
		}
		return false
	case strings.HasPrefix(val, "LABEL="):
		l := strings.TrimPrefix(val, "LABEL=")
		for _, n := range c.g.Nodes {
			if n.ID == fsID && strings.EqualFold(n.Attrs["label"], l) {
				return true
			}
		}
		return false
	case strings.HasPrefix(val, "/dev/"):
		return val == source || strings.HasSuffix(source, "/"+filepath.Base(val))
	}
	return false
}

// ---- bootloaders ----

type bootMenuEntry struct {
	title    string
	kernel   string
	initrd   string
	cmdline  string
	rootSpec string
	recovery bool
	defaultE bool
	current  bool
	source   string
	index    int
}

func kernelReleaseFromPath(path string) string {
	if path == "" {
		return ""
	}
	base := filepath.Base(strings.ReplaceAll(path, "\\", "/"))
	for _, pre := range []string{"vmlinuz-", "vmlinuz", "linux-", "linux", "kernel-", "Image-", "Image"} {
		if strings.HasPrefix(base, pre) {
			r := strings.TrimPrefix(base, pre)
			r = strings.TrimPrefix(r, "-")
			if r != "" && r != base && r != "vmlinuz" && r != "Image" {
				return r
			}
		}
	}
	return base
}

func parseRootSpec(cmdline string) string {
	for _, f := range strings.Fields(cmdline) {
		if strings.HasPrefix(f, "root=") {
			return strings.TrimPrefix(f, "root=")
		}
	}
	return ""
}

func parseGRUBCfg(text string) ([]bootMenuEntry, string) {
	var entries []bootMenuEntry
	defaultVal := ""
	inEntry := false
	var cur bootMenuEntry
	closeEntry := func() {
		if !inEntry {
			return
		}
		cur.index = len(entries)
		cur.source = "GRUB"
		entries = append(entries, cur)
		inEntry = false
		cur = bootMenuEntry{}
	}
	menuRE := regexp.MustCompile(`^\s*menuentry\s+(?:'([^']*)'|"([^"]*)")`)
	defRE := regexp.MustCompile(`^\s*set\s+default=['"]?([^'"\s]+)`)
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(raw, "\r")
		trim := strings.TrimSpace(line)
		if m := defRE.FindStringSubmatch(line); m != nil {
			defaultVal = m[1]
		}
		if m := menuRE.FindStringSubmatch(line); m != nil {
			closeEntry()
			title := m[1]
			if title == "" {
				title = m[2]
			}
			cur = bootMenuEntry{title: title}
			inEntry = true
			continue
		}
		if !inEntry {
			continue
		}
		if trim == "}" || strings.HasPrefix(trim, "}") {
			closeEntry()
			continue
		}
		fields := strings.Fields(trim)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "linux", "linux16", "linuxefi":
			if len(fields) >= 2 {
				cur.kernel = fields[1]
				cur.cmdline = strings.Join(fields[2:], " ")
				cur.rootSpec = parseRootSpec(cur.cmdline)
			}
		case "initrd", "initrd16", "initrdefi":
			if len(fields) >= 2 {
				cur.initrd = strings.Join(fields[1:], " ")
			}
		}
	}
	closeEntry()
	if strings.Contains(strings.ToLower(defaultVal), "recovery") {
		// Named default; leave index matching below.
	}
	if defaultVal == "0" && len(entries) > 0 {
		entries[0].defaultE = true
	} else if n, err := strconv.Atoi(defaultVal); err == nil && n >= 0 {
		// Top-level entry index: approximate by matching non-submenu numbering
		// is not available from a flat parse; mark only the clear 0 case above.
		_ = n
	}
	for i := range entries {
		entries[i].recovery = entries[i].recovery || strings.Contains(strings.ToLower(entries[i].title), "recovery") || strings.Contains(" "+entries[i].cmdline+" ", " single ")
	}
	return entries, defaultVal
}

func (c *collector) bootEntryNode(id string, ent bootMenuEntry, runningRelease string) string {
	kernelRel := kernelReleaseFromPath(ent.kernel)
	cur := kernelRel != "" && kernelRel == runningRelease && !ent.recovery
	ent.current = cur
	current := "no"
	if cur {
		current = "yes"
	}
	status := "available"
	if cur {
		status = "active"
	}
	label := ent.title
	if label == "" {
		if kernelRel != "" {
			label = "Linux " + kernelRel
		} else {
			label = id
		}
	}
	sub := joinNonEmpty(" · ", kernelRel, ent.rootSpec, ent.initrd)
	attrs := map[string]string{
		"source": ent.source, "title": ent.title, "kernel_image": ent.kernel,
		"kernel": kernelRel, "cmdline": ent.cmdline, "root_spec": ent.rootSpec,
		"initrd": ent.initrd, "recovery": strconv.FormatBool(ent.recovery),
		"default": strconv.FormatBool(ent.defaultE), "current": current,
		"entry_index": strconv.Itoa(ent.index + 1),
	}
	c.g.AddNode(&model.Node{
		ID: id, Kind: "boot-entry", Group: model.GroupBoot, Label: label,
		Title: "Boot entry: " + label, Subtitle: sub, Status: status, Attrs: attrs,
	})
	return kernelRel
}

func (c *collector) ensureKernelNode(kernelRel, kernelImage, rootSpec, cmdline, initrd string, current bool) string {
	if kernelRel == "" {
		kernelRel = "unknown"
	}
	// Entries for the running kernel (including its recovery variant) share
	// the current running-kernel node.
	if (current || kernelRel == c.g.Kernel) && c.g.Node("boot:kernel") != nil {
		return "boot:kernel"
	}
	id := "boot:kernel:" + sanitizeID(kernelRel)
	if c.g.Node(id) != nil {
		return id
	}
	attrs := map[string]string{
		"kernel": kernelRel, "current": "no", "kernel_image": kernelImage,
		"boot_image": kernelImage, "cmdline": cmdline, "root_spec": rootSpec,
		"initrd": initrd, "boot_mode": firstNonEmpty(c.g.Node("boot:mode").Attrs["boot_mode"], ""),
	}
	sub := joinNonEmpty(" · ", kernelRel, kernelImage, rootSpec)
	c.g.AddNode(&model.Node{
		ID: id, Kind: "kernel", Group: model.GroupBoot, Label: "Linux " + kernelRel,
		Title: "Installed kernel " + kernelRel, Subtitle: sub, Status: "available", Attrs: attrs,
	})
	if rootSpec != "" {
		c.addRootInfoEdge(id, rootSpec)
	}
	return id
}

func (c *collector) addBootEntries(loaderID, fsTarget string, entries []bootMenuEntry, runningRelease string) {
	if len(entries) == 0 {
		return
	}
	for i := range entries {
		id := fmt.Sprintf("boot:entry:%s:%d", sanitizeID(c.g.Node(loaderID).Label), i+1)
		// Node id should be stable and unique per loader/entry.
		switch strings.ToLower(c.g.Node(loaderID).Label) {
		case "grub":
			id = fmt.Sprintf("boot:grub:%d", i+1)
		case "systemd-boot":
			id = fmt.Sprintf("boot:sd-boot:%d", i+1)
		}
		ent := entries[i]
		krel := c.bootEntryNode(id, ent, runningRelease)
		c.g.AddEdge(loaderID, id, "menu entry", model.ClassData, "bootloader-entry")
		if krel != "" {
			kernelID := c.ensureKernelNode(krel, ent.kernel, ent.rootSpec, ent.cmdline, ent.initrd, ent.current)
			c.g.AddEdge(id, kernelID, "boots", model.ClassData, "boot-kernel")
		}
	}
}

func (c *collector) collectBootloaders(currentEntry, runningRelease, rootSpec string) []string {
	var loaders []string
	// GRUB.
	grubCandidates := []string{"boot/grub/grub.cfg", "boot/grub2/grub.cfg", "boot/efi/EFI/debian/grub.cfg"}
	grubCandidates = append(grubCandidates, c.glob("boot/efi/EFI/*/grub.cfg")...)
	seenCfg := map[string]bool{}
	for _, rel := range grubCandidates {
		if seenCfg[rel] || !c.exists(rel) {
			continue
		}
		seenCfg[rel] = true
		text := c.readRaw(rel)
		entries, def := parseGRUBCfg(string(text))
		if len(entries) == 0 {
			continue
		}
		// Mark the first non-recovery entry matching the running kernel current.
		for i := range entries {
			if !entries[i].recovery && kernelReleaseFromPath(entries[i].kernel) == runningRelease {
				entries[i].current = true
				break
			}
		}
		cfgPath := "/" + rel
		loaderID := "boot:loader:grub"
		c.g.Source(cfgPath)
		c.g.AddNode(&model.Node{
			ID: loaderID, Kind: "bootloader", Group: model.GroupBoot, Label: "GRUB",
			Title: "GRUB bootloader", Subtitle: joinNonEmpty(" · ", cfgPath, fmt.Sprintf("%d entries", len(entries))),
			Status: "active", Attrs: map[string]string{
				"config": cfgPath, "entries": strconv.Itoa(len(entries)), "default": def,
				"source": "grub.cfg", "fs": c.fsForPath(cfgPath),
			},
		})
		c.attachLoaderTarget(loaderID, currentEntry, cfgPath)
		c.addBootEntries(loaderID, c.fsForPath(cfgPath), entries, runningRelease)
		loaders = append(loaders, loaderID)
		break
	}
	// systemd-boot (or bare loader.conf).
	sdDirs := []string{"boot/loader/entries", "boot/efi/loader/entries", "efi/loader/entries"}
	for _, dir := range sdDirs {
		if !c.isDir(dir) {
			continue
		}
		names := c.entries(dir)
		sort.Strings(names)
		var entries []bootMenuEntry
		for _, name := range names {
			if !strings.HasSuffix(name, ".conf") {
				continue
			}
			kv := c.readKV(dir + "/" + name)
			title := firstNonEmpty(kv["title"], kv["version"], strings.TrimSuffix(name, ".conf"))
			ent := bootMenuEntry{title: title, kernel: kv["linux"], initrd: kv["initrd"], cmdline: kv["options"], source: "systemd-boot"}
			ent.rootSpec = parseRootSpec(ent.cmdline)
			ent.recovery = strings.Contains(strings.ToLower(title), "recovery")
			entries = append(entries, ent)
		}
		if len(entries) == 0 {
			continue
		}
		for i := range entries {
			if !entries[i].recovery && kernelReleaseFromPath(entries[i].kernel) == runningRelease {
				entries[i].current = true
				break
			}
		}
		loaderID := "boot:loader:systemd-boot"
		cfgDir := c.real(dir)
		c.g.Source("/" + dir)
		c.g.AddNode(&model.Node{
			ID: loaderID, Kind: "bootloader", Group: model.GroupBoot, Label: "systemd-boot",
			Title: "systemd-boot bootloader", Subtitle: joinNonEmpty(" · ", "/"+dir, fmt.Sprintf("%d entries", len(entries))),
			Status: "active", Attrs: map[string]string{
				"config": "/" + dir, "entries": strconv.Itoa(len(entries)), "source": "systemd-boot",
				"fs": c.fsForPath(cfgDir),
			},
		})
		c.attachLoaderTarget(loaderID, currentEntry, "/"+dir)
		c.addBootEntries(loaderID, c.fsForPath(cfgDir), entries, runningRelease)
		loaders = append(loaders, loaderID)
		break
	}
	return loaders
}

// attachLoaderTarget links the firmware chain to a bootloader: the current
// EFI boot entry loads the loader when both are known, and the filesystem
// holding the bootloader config is shown as its file source.
func (c *collector) attachLoaderTarget(loaderID, currentEntry, configPath string) {
	if currentEntry != "" {
		c.g.AddEdge(currentEntry, loaderID, "loads", model.ClassData, "bootloader-chain")
	}
	if fsID := c.fsForPath(configPath); fsID != "" {
		c.g.AddEdge(fsID, loaderID, "bootloader files", model.ClassData, "bootloader-files")
	}
}
