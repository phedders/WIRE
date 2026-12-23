package collect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func TestParseDMIDecode(t *testing.T) {
	text := `# dmidecode 3.7
SMBIOS 3.6.0 present.

Handle 0x0000, DMI type 0, 26 bytes
BIOS Information
	Vendor: American Megatrends International, LLC.
	Version: 1.23
	Release Date: 04/12/2024
	Address: 0xF0000
	Runtime Size: 64 kB
	ROM Size: 16 MB
	Characteristics:
		PCI is supported
		BIOS is upgradeable
	BIOS Revision: 5.12
	Firmware Revision: 0.0

Handle 0x0001, DMI type 1, 27 bytes
System Information
	Manufacturer: Example Corp
	Product Name: ExampleBox
	Version: 1.0
	Serial Number: SN123
	UUID: 12345678-1234-5678-9abc-def012345678
	Wake-up Type: Power Switch
	SKU Number: SKU1
	Family: Example

Handle 0x0002, DMI type 2, 15 bytes
Base Board Information
	Manufacturer: Example Corp
	Product Name: BoardX
	Version: A1
	Serial Number: BS123
	Asset Tag: AT1
	Type: Motherboard

Handle 0x0003, DMI type 3, 22 bytes
Chassis Information
	Manufacturer: Example Corp
	Type: Mini PC
	Lock: Not Present
	Version: 2.0
	Serial Number: CS123
	Asset Tag: CAT1
	Boot-up State: Safe
`
	sec := parseDMIDecode(text)
	if sec[0]["vendor"] != "American Megatrends International, LLC." || sec[0]["version"] != "1.23" || sec[0]["release_date"] != "04/12/2024" {
		t.Fatalf("BIOS fields parsed wrong: %#v", sec[0])
	}
	if !strings.Contains(sec[0]["characteristics"], "PCI is supported") || !strings.Contains(sec[0]["characteristics"], "BIOS is upgradeable") {
		t.Errorf("characteristics list not joined: %q", sec[0]["characteristics"])
	}
	if sec[1]["manufacturer"] != "Example Corp" || sec[1]["product_name"] != "ExampleBox" || sec[1]["serial"] != "SN123" || sec[1]["uuid"] == "" {
		t.Errorf("system fields parsed wrong: %#v", sec[1])
	}
	if sec[2]["product_name"] != "BoardX" || sec[2]["board_type"] != "Motherboard" {
		t.Errorf("baseboard fields parsed wrong: %#v", sec[2])
	}
	if sec[3]["chassis_type"] != "Mini PC" || sec[3]["bootup_state"] != "Safe" {
		t.Errorf("chassis fields parsed wrong: %#v", sec[3])
	}
}

func TestChassisTypeName(t *testing.T) {
	cases := map[string]string{"35": "Mini PC", "3": "Desktop", "Mini PC": "Mini PC", "99": "Chassis 99"}
	for in, want := range cases {
		if got := chassisTypeName(in); got != want {
			t.Errorf("chassisTypeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseEFIBootmgr(t *testing.T) {
	text := "BootCurrent: 0008\n" +
		"Timeout: 1 seconds\n" +
		"BootOrder: 0008,0007\n" +
		"Boot0007* UEFI: SanDisk Reader\tPciRoot(0x0)/Pci(0x14,0x0)/USB(12,0)\n" +
		"      dp: 02 01\n" +
		"Boot0008* debian\tHD(1,GPT,8b84c8b7-3eff-4d1a-bfed-020f8be8a7eb,0x800,0x20000)/\\EFI\\debian\\shimx64.efi\n" +
		"Boot0009  Disabled entry\tFvFile(1234)\n"
	info := parseEFIBootmgr(text)
	if info.current != "0008" || info.order != "0008,0007" || info.timeout != "1 seconds" {
		t.Fatalf("header fields wrong: %+v", info)
	}
	if len(info.entries) != 3 {
		t.Fatalf("got %d entries, want 3: %+v", len(info.entries), info.entries)
	}
	var e08, e09 efiEntry
	for _, e := range info.entries {
		if e.num == "0008" {
			e08 = e
		}
		if e.num == "0009" {
			e09 = e
		}
	}
	if e08.desc != "debian" || !e08.active || !e08.current || e08.partUUID != "8b84c8b7-3eff-4d1a-bfed-020f8be8a7eb" || e08.loader != `\EFI\debian\shimx64.efi` {
		t.Errorf("Boot0008 parsed wrong: %+v", e08)
	}
	if e09.active || e09.current || e09.desc != "Disabled entry" {
		t.Errorf("Boot0009 parsed wrong: %+v", e09)
	}
}

func TestParseGRUBCfg(t *testing.T) {
	text := `set default="0"
menuentry 'Debian GNU/Linux' --class debian $menuentry_id_option 'gnulinux-simple-' {
	linux	/vmlinuz-7.4-amd64 root=UUID=abc ro quiet
	initrd	/firmware.cpio.zst /initrd.img-7.4-amd64
}
submenu 'Advanced options' {
	menuentry 'Debian GNU/Linux, with Linux 7.4-amd64 (recovery mode)' {
		linux	/vmlinuz-7.4-amd64 root=UUID=abc ro single
		initrd	/initrd.img-7.4-amd64
	}
	menuentry 'UEFI Firmware Settings' {
		fwsetup
	}
}
`
	entries, def := parseGRUBCfg(text)
	if def != "0" {
		t.Errorf("default = %q, want 0", def)
	}
	if len(entries) != 3 {
		t.Fatalf("got %d entries, want 3: %+v", len(entries), entries)
	}
	if entries[0].title != "Debian GNU/Linux" || entries[0].kernel != "/vmlinuz-7.4-amd64" || entries[0].rootSpec != "UUID=abc" || !entries[0].defaultE || entries[0].recovery {
		t.Errorf("entry 0 wrong: %+v", entries[0])
	}
	if !entries[1].recovery || entries[1].kernel != "/vmlinuz-7.4-amd64" {
		t.Errorf("entry 1 (recovery) wrong: %+v", entries[1])
	}
	if entries[2].kernel != "" || entries[2].title != "UEFI Firmware Settings" {
		t.Errorf("entry 2 (fwsetup) wrong: %+v", entries[2])
	}
}

func TestKernelReleaseFromPath(t *testing.T) {
	cases := map[string]string{
		"/vmlinuz-7.4-amd64":                 "7.4-amd64",
		"/boot/vmlinuz-7.3.9+deb14-rt-amd64": "7.3.9+deb14-rt-amd64",
		"/boot/Image-6.1.0-rpi":              "6.1.0-rpi",
		"vmlinuz":                            "vmlinuz",
	}
	for in, want := range cases {
		if got := kernelReleaseFromPath(in); got != want {
			t.Errorf("kernelReleaseFromPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBootCollectorFallbackWithRoot(t *testing.T) {
	root := t.TempDir()
	write := func(rel, data string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("sys/class/dmi/id/bios_vendor", "Example BIOS Vendor\n")
	write("sys/class/dmi/id/bios_version", "9.9\n")
	write("sys/class/dmi/id/bios_date", "01/02/2026\n")
	write("sys/class/dmi/id/sys_vendor", "Example Systems\n")
	write("sys/class/dmi/id/product_name", "ExampleBox 1\n")
	write("sys/class/dmi/id/board_vendor", "Example Boards\n")
	write("sys/class/dmi/id/board_name", "ExampleBoard\n")
	write("sys/class/dmi/id/chassis_type", "35\n")
	write("sys/firmware/efi/fw_platform_size", "64\n")
	write("proc/cmdline", "BOOT_IMAGE=/vmlinuz-7.4-test root=UUID=deadbeef ro quiet\n")
	write("proc/sys/kernel/osrelease", "7.4-test\n")
	write("boot/grub/grub.cfg", "set default=\"0\"\nmenuentry 'Example Linux' {\n\tlinux /vmlinuz-7.4-test root=UUID=deadbeef ro\n\tinitrd /initrd.img-7.4-test\n}\n")

	g := Collect(Options{Root: root, DisableCommands: true})
	layout.AssignRanks(g)

	for _, id := range []string{"bios:0", "system:1", "baseboard:2", "chassis:3", "boot:mode", "boot:kernel", "boot:loader:grub", "boot:grub:1"} {
		if g.Node(id) == nil {
			t.Errorf("expected boot node %s", id)
		}
	}
	if n := g.Node("bios:0"); n != nil {
		if n.Group != model.GroupBoot || n.Status != "limited" {
			t.Errorf("bios node: group=%s status=%s, want boot/limited", n.Group, n.Status)
		}
		if n.Attrs["vendor"] != "Example BIOS Vendor" || n.Attrs["version"] != "9.9" {
			t.Errorf("bios attrs: %#v", n.Attrs)
		}
		if !strings.Contains(n.Attrs["access"], "sudo") {
			t.Errorf("bios access attr should mention sudo/root: %q", n.Attrs["access"])
		}
	}
	if n := g.Node("chassis:3"); n != nil && n.Label != "Mini PC" {
		t.Errorf("chassis label = %q, want Mini PC", n.Label)
	}
	if n := g.Node("boot:mode"); n != nil && n.Attrs["boot_mode"] != "UEFI" {
		t.Errorf("boot mode = %q, want UEFI", n.Attrs["boot_mode"])
	}
	if n := g.Node("boot:kernel"); n != nil {
		if n.Attrs["kernel"] != "7.4-test" || n.Attrs["boot_image"] != "/vmlinuz-7.4-test" {
			t.Errorf("kernel attrs: %#v", n.Attrs)
		}
	}
	foundNotice := false
	for _, w := range g.Warnings {
		if strings.Contains(w, "sudo/root") && (strings.Contains(w, "DMI") || strings.Contains(w, "dmidecode") || strings.Contains(w, "SMBIOS")) {
			foundNotice = true
		}
	}
	if !foundNotice {
		t.Errorf("expected a root/sudo DMI notice warning; warnings=%v", g.Warnings)
	}
}

func TestParseEFIVarsFallback(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "sys/firmware/efi/efivars")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	guid := "8be4df61-93ca-11d2-aa0d-00e098032b8c"
	writeVar := func(name string, data []byte) {
		// 4-byte efivar attributes header followed by the variable payload.
		buf := append([]byte{0x07, 0, 0, 0}, data...)
		if err := os.WriteFile(filepath.Join(dir, name+"-"+guid), buf, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeVar("BootCurrent", []byte{0x08, 0x00})
	writeVar("BootOrder", []byte{0x08, 0x00, 0x07, 0x00})
	writeVar("Timeout", []byte{0x01, 0x00})

	// EFI_LOAD_OPTION for Boot0008 "debian" with an HD(1,GPT,GUID,...) node.
	opt := []byte{0x01, 0, 0, 0} // attributes: active
	desc := []byte{'d', 0, 'e', 0, 'b', 0, 'i', 0, 'a', 0, 'n', 0, 0, 0}
	dp := make([]byte, 42)
	dp[0], dp[1] = 0x04, 0x01
	dp[2], dp[3] = 42, 0
	// Partition signature GUID 8b84c8b7-3eff-4d1a-bfed-020f8be8a7eb in EFI mixed-endian.
	copy(dp[24:40], []byte{
		0xb7, 0xc8, 0x84, 0x8b, 0xff, 0x3e, 0x1a, 0x4d,
		0xbf, 0xed, 0x02, 0x0f, 0x8b, 0xe8, 0xa7, 0xeb,
	})
	dp = append(dp, 0x7f, 0xff, 0x04, 0x00)
	payload := append([]byte{}, opt...)
	payload = append(payload, byte(len(dp)), byte(len(dp)>>8))
	payload = append(payload, desc...)
	payload = append(payload, dp...)
	writeVar("Boot0008", payload)

	c := newCollector(Options{Root: root, DisableCommands: true})
	info := c.parseEFIVars()
	if info.current != "0008" || info.order != "0008,0007" || info.timeout != "1 seconds" {
		t.Fatalf("efivar headers wrong: %+v", info)
	}
	if len(info.entries) != 1 {
		t.Fatalf("got %d entries, want 1: %+v", len(info.entries), info.entries)
	}
	e := info.entries[0]
	if e.num != "0008" || e.desc != "debian" || !e.active || !e.current {
		t.Errorf("Boot0008 parsed wrong: %+v", e)
	}
	if e.partUUID != "8b84c8b7-3eff-4d1a-bfed-020f8be8a7eb" {
		t.Errorf("Boot0008 partition UUID = %q", e.partUUID)
	}
}
