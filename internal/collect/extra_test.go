package collect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

// TestLiveMappings checks the cross-subsystem links on the running system and
// skips assertions for subsystems that are absent on the test machine.
func TestLiveMappings(t *testing.T) {
	g := Collect(Options{})
	layout.AssignRanks(g)

	// Every alias must point at a real target via an informational edge.
	for _, n := range g.Nodes {
		if n.Kind != "alias" {
			continue
		}
		target := n.Attrs["target"]
		if target == "" || g.Node(target) == nil {
			t.Errorf("alias %s has missing target %q", n.ID, target)
			continue
		}
		found := false
		for _, e := range g.OutEdges(n.ID) {
			if e.To == target && e.Class == model.ClassInfo {
				found = true
			}
		}
		if !found {
			t.Errorf("alias %s has no info edge to %s", n.ID, target)
		}
	}

	// Hardware links: if there are physical devices and disks, at least one
	// hardware -> disk edge should exist. Same for NICs and sound cards.
	countKind := func(kind string) int { return g.Summary.ByKind[kind] }
	edgesTo := func(kinds ...string) int {
		n := 0
		for _, e := range g.Edges {
			if e.Kind != "hardware" {
				continue
			}
			from := g.Node(e.From)
			if from == nil {
				continue
			}
			for _, k := range kinds {
				if from.Kind == k {
					n++
				}
			}
		}
		return n
	}
	if countKind("disk")+countKind("md") > 0 && (countKind("pci")+countKind("usb")+countKind("platform")) > 0 {
		if edgesTo("pci", "usb", "platform") == 0 {
			t.Errorf("expected hardware -> device edges, found none")
		}
	}
	if countKind("netdev") > 0 && countKind("pci") > 0 && countKind("usb") > 0 {
		// A NIC is either attached directly to hardware (no loaded module) or
		// through a driver module: hardware -> module -> netdev.
		nic := false
		for _, e := range g.Edges {
			if e.Kind == "hardware" && strings.HasPrefix(e.To, "net:") {
				nic = true
			}
		}
		for _, n := range g.Nodes {
			if n.Kind != "netdev" {
				continue
			}
			for _, in := range g.InEdges(n.ID) {
				if in.Kind != "module-provides" || !strings.HasPrefix(in.From, "mod:") {
					continue
				}
				for _, hw := range g.InEdges(in.From) {
					if hw.Kind == "module-provides" {
						if from := g.Node(hw.From); from != nil && from.Kind != "module" && from.Group == model.GroupHardware {
							nic = true
						}
					}
				}
			}
		}
		if !nic {
			t.Errorf("expected at least one hardware -> (module ->) netdev path")
		}
	}

	// bcachefs / btrfs multi-device grouping: devices sharing a UUID must feed
	// the same filesystem node, and that node must list all members.
	foundMulti := false
	for _, n := range g.Nodes {
		if n.Kind != "fs" {
			continue
		}
		ft := n.Attrs["fstype"]
		if ft != "bcachefs" && ft != "btrfs" {
			continue
		}
		var members int
		for _, e := range g.InEdges(n.ID) {
			if e.Kind == "filesystem" {
				members++
			}
		}
		if members > 1 {
			foundMulti = true
			if n.Attrs["member_count"] != "" && n.Attrs["member_count"] != itoa(members) {
				t.Errorf("%s member_count=%s, edges=%d", n.ID, n.Attrs["member_count"], members)
			}
		}
	}
	if !foundMulti && (countKind("fs") > 0) {
		// Not an error on machines without multi-device filesystems; just log.
		t.Log("no multi-device bcachefs/btrfs filesystem found on this machine")
	}

	// Kernel modules: dependency edges and device-provides edges should exist
	// when /proc/modules is populated.
	if countKind("module") > 0 {
		dep, prov := 0, 0
		for _, e := range g.Edges {
			switch e.Kind {
			case "module-dep":
				dep++
			case "module-provides":
				prov++
			}
		}
		if dep == 0 {
			t.Errorf("expected module dependency edges")
		}
		if prov == 0 {
			t.Errorf("expected module-provides edges")
		}
	}

	// Filesystem + mount coverage: every block filesystem mount in mountinfo
	// should be represented by at least one mount node, and virtual filesystems
	// (proc/tmpfs/overlay) should appear in the fs group.
	if countKind("mount") == 0 {
		t.Errorf("no mounts discovered")
	}
	virtual := 0
	for _, n := range g.Nodes {
		if n.Kind == "fs" && n.Attrs["type"] == "virtual filesystem" {
			virtual++
		}
	}
	if virtual == 0 && len(g.Sources) > 0 {
		t.Log("no virtual filesystems found (unusual on a live Linux system)")
	}
}

// TestOVSShowParser verifies the ovs-vsctl show parser using a fake command.
func TestOVSShowParser(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "ovs-vsctl")
	body := `#!/bin/sh
cat <<'EOF'
Bridge br-int
    fail_mode: secure
    Port br-int
        Interface br-int
            type: internal
    Port vnet0
        Interface vnet0
Bridge br-ex
    Port eth0
        Interface eth0
EOF
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	c := newCollector(Options{})
	for _, id := range []string{"net:br-int", "net:vnet0", "net:eth0"} {
		c.g.AddNode(&model.Node{ID: id, Kind: "netdev", Label: strings.TrimPrefix(id, "net:")})
	}
	c.collectOVS()
	for _, br := range []string{"ovsbr:br-int", "ovsbr:br-ex"} {
		if c.g.Node(br) == nil {
			t.Fatalf("missing OVS bridge node %s", br)
		}
	}
	checkEdge := func(from, to string) {
		t.Helper()
		for _, e := range c.g.OutEdges(from) {
			if e.To == to && e.Kind == "ovs-port" {
				return
			}
		}
		t.Errorf("missing OVS edge %s -> %s", from, to)
	}
	checkEdge("net:br-int", "ovsbr:br-int")
	checkEdge("net:vnet0", "ovsbr:br-int")
	checkEdge("net:eth0", "ovsbr:br-ex")
}

func TestDevIndexAliasCategories(t *testing.T) {
	c := newCollector(Options{Root: t.TempDir(), DisableCommands: true})
	c.g.AddNode(&model.Node{ID: "char:test", Kind: "chardev", Group: model.GroupHardware, Label: "nvme0"})
	c.g.AddNode(&model.Node{ID: "blk:test", Kind: "disk", Group: model.GroupStorage, Label: "nvme0n1"})
	c.g.AddNode(&model.Node{ID: "blk:test2", Kind: "disk", Group: model.GroupStorage, Label: "vda"})

	charAl := c.addDevAlias("/dev/char/244:0", "char:test", "symlink to /dev/nvme0")
	if charAl == nil {
		t.Fatal("char index alias not created")
	}
	if charAl.Subtitle != "char index symlink" || charAl.Attrs["detail"] != "symlink to /dev/nvme0" {
		t.Errorf("char index alias = subtitle %q detail %q", charAl.Subtitle, charAl.Attrs["detail"])
	}
	if charAl.Title != "/dev/char/244:0" || charAl.Label != "char/244:0" {
		t.Errorf("char index alias label/title = %q / %q", charAl.Label, charAl.Title)
	}
	blockAl := c.addDevAlias("/dev/block/259:0", "blk:test", "symlink to /dev/nvme0n1")
	if blockAl == nil || blockAl.Subtitle != "block index symlink" {
		t.Fatalf("block index alias = %+v", blockAl)
	}
	// Descriptive aliases keep their path-derived category.
	byID := c.addDevAlias("/dev/disk/by-id/virtio-vda", "blk:test2", "symlink to /dev/vda")
	if byID == nil || byID.Subtitle != "disk/by-id" {
		t.Errorf("by-id alias subtitle = %v, want disk/by-id", byID)
	}
}

func TestNVMeControllerNamespaceLinks(t *testing.T) {
	root := t.TempDir()
	ctrlRel := "sys/devices/pci0000:00/0000:00:01.0/0000:01:00.0/nvme/nvme0"
	if err := os.MkdirAll(filepath.Join(root, ctrlRel), 0o755); err != nil {
		t.Fatal(err)
	}
	// sys/class/block/nvme0n1/device -> ../../../devices/.../nvme/nvme0
	blockDir := filepath.Join(root, "sys/class/block/nvme0n1")
	if err := os.MkdirAll(blockDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../../devices/pci0000:00/0000:00:01.0/0000:01:00.0/nvme/nvme0", filepath.Join(blockDir, "device")); err != nil {
		t.Fatal(err)
	}
	// sys/class/nvme-generic/ng0n1/device -> same controller.
	genDir := filepath.Join(root, "sys/class/nvme-generic/ng0n1")
	if err := os.MkdirAll(genDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../../devices/pci0000:00/0000:00:01.0/0000:01:00.0/nvme/nvme0", filepath.Join(genDir, "device")); err != nil {
		t.Fatal(err)
	}

	c := newCollector(Options{Root: root, DisableCommands: true})
	ctrlSys := "devices/pci0000:00/0000:00:01.0/0000:01:00.0/nvme/nvme0"
	c.g.AddNode(&model.Node{
		ID: "char:nvme:nvme0", Kind: "chardev", Group: model.GroupHardware, Label: "nvme0",
		Attrs: map[string]string{"dev": "/dev/nvme0", "subsystem": "nvme", "sysfs": ctrlSys},
	})
	c.g.AddNode(&model.Node{ID: "blk:nvme0n1", Kind: "disk", Group: model.GroupStorage, Label: "nvme0n1", Attrs: map[string]string{}})
	c.g.AddNode(&model.Node{ID: "nvme-generic:ng0n1", Kind: "nvme-generic", Group: model.GroupHardware, Label: "ng0n1",
		Attrs: map[string]string{"sysfs": "/sys/class/nvme-generic/ng0n1"}})
	c.blockBySys["nvme0n1"] = &blockInfo{name: "nvme0n1", id: "blk:nvme0n1", kind: "disk"}

	c.linkNVMeNamespaces()

	hasEdge := func(from, to, label string) bool {
		for _, e := range c.g.OutEdges(from) {
			if e.To == to && e.Label == label && e.Class == model.ClassData && e.Kind == "nvme-namespace" {
				return true
			}
		}
		return false
	}
	if !hasEdge("char:nvme:nvme0", "blk:nvme0n1", "namespace disk") {
		t.Errorf("missing NVMe controller -> namespace disk edge")
	}
	if !hasEdge("char:nvme:nvme0", "nvme-generic:ng0n1", "generic namespace") {
		t.Errorf("missing NVMe controller -> generic namespace edge")
	}
	if got := c.g.Node("blk:nvme0n1").Attrs["controller"]; got != "nvme0" {
		t.Errorf("namespace disk controller attr = %q, want nvme0", got)
	}
	if got := c.g.Node("nvme-generic:ng0n1").Attrs["controller"]; got != "nvme0" {
		t.Errorf("generic namespace controller attr = %q, want nvme0", got)
	}
}
