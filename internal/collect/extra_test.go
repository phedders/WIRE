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
		nic := false
		for _, e := range g.Edges {
			if e.Kind == "hardware" && strings.HasPrefix(e.To, "net:") {
				nic = true
			}
		}
		if !nic {
			t.Errorf("expected at least one hardware -> netdev edge")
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
			t.Errorf("expected module -> device edges")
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
