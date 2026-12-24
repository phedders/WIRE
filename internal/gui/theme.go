package gui

import (
	"fmt"
	"image/color"

	"wire/internal/render"
)

func hex(s string) color.NRGBA {
	if len(s) > 0 && s[0] == '#' {
		s = s[1:]
	}
	var r, g, b uint8
	if len(s) == 6 {
		fmt.Sscanf(s, "%02x%02x%02x", &r, &g, &b)
	} else if len(s) == 8 {
		var a uint8
		fmt.Sscanf(s, "%02x%02x%02x%02x", &r, &g, &b, &a)
	}
	return color.NRGBA{R: r, G: g, B: b, A: 255}
}

func withAlpha(c color.NRGBA, a uint8) color.NRGBA {
	c.A = a
	return c
}

func mix(a, b color.NRGBA, t float64) color.NRGBA {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	return color.NRGBA{
		R: uint8(float64(a.R)*(1-t) + float64(b.R)*t + 0.5),
		G: uint8(float64(a.G)*(1-t) + float64(b.G)*t + 0.5),
		B: uint8(float64(a.B)*(1-t) + float64(b.B)*t + 0.5),
		A: 255,
	}
}

type palette struct {
	Bg           color.NRGBA
	BgCanvasGrid color.NRGBA
	BgPanel      color.NRGBA
	BgBar        color.NRGBA
	Card         color.NRGBA
	CardHover    color.NRGBA
	CardSel      color.NRGBA
	Border       color.NRGBA
	BorderStrong color.NRGBA
	Text         color.NRGBA
	TextMuted    color.NRGBA
	TextDim      color.NRGBA
	Accent       color.NRGBA
	AccentSoft   color.NRGBA
	Selected     color.NRGBA
	DataEdge     color.NRGBA
	InfoEdge     color.NRGBA
	InfoEdgeSoft color.NRGBA
	Success      color.NRGBA
	Warning      color.NRGBA
	Danger       color.NRGBA
	White        color.NRGBA
	Dark         color.NRGBA
	Black        color.NRGBA
}

var pal = palette{
	Bg:           hex("#0b1020"),
	BgCanvasGrid: hex("#1c2740"),
	BgPanel:      hex("#0e1526"),
	BgBar:        hex("#0d1424"),
	Card:         hex("#141c31"),
	CardHover:    hex("#1b2642"),
	CardSel:      hex("#17304c"),
	Border:       hex("#26324f"),
	BorderStrong: hex("#42557c"),
	Text:         hex("#e6edf7"),
	TextMuted:    hex("#9fb0c9"),
	TextDim:      hex("#697b98"),
	Accent:       hex("#38bdf8"),
	AccentSoft:   hex("#0ea5e9"),
	Selected:     hex("#7dd3fc"),
	DataEdge:     hex("#61728f"),
	InfoEdge:     hex("#e879f9"),
	InfoEdgeSoft: hex("#b25ad0"),
	Success:      hex("#34d399"),
	Warning:      hex("#fbbf24"),
	Danger:       hex("#f87171"),
	White:        hex("#ffffff"),
	Dark:         hex("#08101f"),
	Black:        hex("#000000"),
}

func groupColor(group string) color.NRGBA {
	r, g, b := render.GroupColor(group)
	return color.NRGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255}
}

func groupColorHex(group string) string {
	r, g, b := render.GroupColor(group)
	return fmt.Sprintf("#%02x%02x%02x", r, g, b)
}

func statusColor(status string) color.NRGBA {
	switch status {
	case "up", "active", "loaded", "running", "listen", "established", "connected", "open", "installed":
		return pal.Success
	case "down", "inactive", "unbound", "error", "zombie", "dead":
		return pal.Danger
	case "degraded", "unknown", "suspended", "limited", "stopped", "tracing stop", "disk sleep", "parked":
		return pal.Warning
	case "sleeping", "idle", "paging":
		return pal.TextMuted
	case "current", "default":
		return pal.Success
	case "available":
		return pal.TextMuted
	}
	return pal.TextDim
}

// kindCode returns a compact 1–3 character code shown in a node's icon tile.
func kindCode(kind string) string {
	switch kind {
	case "bios":
		return "BIOS"
	case "system":
		return "SYS"
	case "baseboard":
		return "BRD"
	case "chassis":
		return "CHS"
	case "boot":
		return "BOOT"
	case "kernel":
		return "KRN"
	case "efi-entry":
		return "EFI"
	case "bootloader":
		return "LDR"
	case "boot-entry":
		return "ENT"
	case "pci":
		return "PCI"
	case "usb":
		return "USB"
	case "platform":
		return "PLT"
	case "disk":
		return "DSK"
	case "part":
		return "PRT"
	case "dm":
		return "DM"
	case "lv":
		return "LV"
	case "lvm-pv":
		return "PV"
	case "lvm-vg":
		return "VG"
	case "md":
		return "RAID"
	case "loop":
		return "LOOP"
	case "zram":
		return "ZRAM"
	case "fs":
		return "FS"
	case "mount":
		return "MNT"
	case "swap":
		return "SWP"
	case "netns":
		return "NS"
	case "netdev":
		return "NET"
	case "address":
		return "IP"
	case "route":
		return "RT"
	case "veth-peer":
		return "VETH"
	case "tty":
		return "TTY"
	case "alsa", "alsa-pcm":
		return "ALSA"
	case "pw-device", "pw-node":
		return "PW"
	case "pulse-node":
		return "PA"
	case "jack-port":
		return "JACK"
	case "btdev":
		return "BT"
	case "module":
		return "MOD"
	case "package":
		return "PKG"
	case "service":
		return "SVC"
	case "process":
		return "PRC"
	case "netsocket":
		return "NSOC"
	case "fd":
		return "FD"
	case "socket":
		return "SOCK"
	case "timer":
		return "TMR"
	case "target":
		return "TGT"
	case "mount-unit":
		return "MNT"
	case "automount":
		return "AUTO"
	case "swap-unit":
		return "SWP"
	case "path-unit":
		return "PATH"
	case "slice":
		return "SLICE"
	case "scope":
		return "SCOPE"
	case "device-unit":
		return "DEVU"
	case "unit":
		return "UNIT"
	case "alias":
		return "ID"
	case "chardev":
		return "CHR"
	case "drm":
		return "DRM"
	case "input":
		return "IN"
	case "hidraw":
		return "HID"
	case "bluetooth":
		return "BT"
	}
	return "DEV"
}

func kindTitle(kind string) string {
	switch kind {
	case "bios":
		return "BIOS / firmware"
	case "system":
		return "system"
	case "baseboard":
		return "baseboard"
	case "chassis":
		return "chassis"
	case "boot":
		return "boot mode"
	case "kernel":
		return "kernel"
	case "efi-entry":
		return "UEFI boot entry"
	case "bootloader":
		return "bootloader"
	case "boot-entry":
		return "boot menu entry"
	case "pci":
		return "PCI device"
	case "usb":
		return "USB device"
	case "platform":
		return "platform device"
	case "disk":
		return "block disk"
	case "part":
		return "partition"
	case "dm":
		return "device-mapper device"
	case "lv":
		return "LVM logical volume"
	case "lvm-pv":
		return "LVM physical volume"
	case "lvm-vg":
		return "LVM volume group"
	case "md":
		return "MD RAID array"
	case "loop":
		return "loop device"
	case "zram":
		return "zram device"
	case "fs":
		return "filesystem"
	case "mount":
		return "mount"
	case "swap":
		return "swap area"
	case "netns":
		return "network namespace"
	case "netdev":
		return "network interface"
	case "address":
		return "IP address"
	case "route":
		return "route"
	case "veth-peer":
		return "veth peer endpoint"
	case "tty":
		return "tty / serial"
	case "alsa":
		return "ALSA device"
	case "alsa-pcm":
		return "ALSA PCM"
	case "pw-device":
		return "PipeWire device"
	case "pw-node":
		return "PipeWire node"
	case "pulse-node":
		return "PulseAudio object"
	case "jack-port":
		return "JACK port"
	case "btdev":
		return "Bluetooth device"
	case "module":
		return "kernel module"
	case "package":
		return "OS package"
	case "service":
		return "systemd service"
	case "process":
		return "process"
	case "netsocket":
		return "network socket"
	case "fd":
		return "open file descriptor"
	case "socket":
		return "systemd socket"
	case "timer":
		return "systemd timer"
	case "target":
		return "systemd target"
	case "mount-unit":
		return "systemd mount unit"
	case "automount":
		return "systemd automount"
	case "swap-unit":
		return "systemd swap unit"
	case "path-unit":
		return "systemd path unit"
	case "slice":
		return "systemd slice"
	case "scope":
		return "systemd scope"
	case "device-unit":
		return "systemd device unit"
	case "unit":
		return "systemd unit"
	case "alias":
		return "alias / name"
	case "chardev":
		return "character device"
	case "drm":
		return "DRM / display"
	case "input":
		return "input device"
	case "hidraw":
		return "HID raw device"
	case "bluetooth":
		return "Bluetooth adapter"
	}
	return kind
}
