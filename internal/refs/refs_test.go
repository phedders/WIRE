package refs

import (
	"testing"

	"wire/internal/model"
)

func TestResolveAttrReferences(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "proc:1", Kind: "process", Group: model.GroupProcesses, Label: "systemd"})
	g.AddNode(&model.Node{ID: "unit:libvirtd.service", Kind: "service", Group: model.GroupServices, Label: "libvirtd.service"})
	g.AddNode(&model.Node{ID: "blk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda", Attrs: map[string]string{"dev": "/dev/sda"}})
	g.AddNode(&model.Node{ID: "mnt:root", Kind: "mount", Group: model.GroupFilesystem, Label: "/", Attrs: map[string]string{"mountpoint": "/"}})
	g.AddNode(&model.Node{ID: "mod:1", Kind: "module", Group: model.GroupModules, Label: "snd_hda_intel"})
	p := &model.Node{ID: "proc:100", Kind: "process", Group: model.GroupProcesses, Label: "worker",
		Attrs: map[string]string{"ppid": "1", "systemd_unit": "libvirtd.service", "state_code": "S", "pid": "100"}}
	g.AddNode(p)
	g.Finalize()

	cases := []struct {
		key, val string
		want     string
	}{
		{"ppid", "1", "proc:1"},
		{"parent_pid", "1", "proc:1"},
		{"systemd_unit", "libvirtd.service", "unit:libvirtd.service"},
		{"main_pid", "1", "proc:1"},
		{"device", "/dev/sda", "blk:sda"},
		{"dev", "/dev/sda", "blk:sda"},
		{"mountpoint", "/", "mnt:root"},
		{"module", "snd_hda_intel", "mod:1"},
		{"target", "blk:sda", "blk:sda"},
		{"pid", "100", ""},
		{"state_code", "S", ""},
		{"ppid", "999", ""},
	}
	for _, tc := range cases {
		got := ResolveAttr(g, p, tc.key, tc.val)
		gotID := ""
		if got != nil {
			gotID = got.ID
		}
		if gotID != tc.want {
			t.Errorf("ResolveAttr(%s=%q) = %q, want %q", tc.key, tc.val, gotID, tc.want)
		}
	}
}

func TestResolveAttrDeviceMountAndFDReferences(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "proc:100", Kind: "process", Group: model.GroupProcesses, Label: "worker",
		Attrs: map[string]string{"pid": "100", "ppid": "1"}})
	g.AddNode(&model.Node{ID: "proc:1", Kind: "process", Group: model.GroupProcesses, Label: "systemd"})
	g.AddNode(&model.Node{ID: "blk:dm-3", Kind: "lv", Group: model.GroupStorage, Label: "root", Attrs: map[string]string{"dev": "/dev/dm-3"}})
	g.AddNode(&model.Node{ID: "mnt:root", Kind: "mount", Group: model.GroupFilesystem, Label: "/",
		Attrs: map[string]string{"mountpoint": "/", "source": "/dev/dm-3"}})
	fsNode := g.AddNode(&model.Node{ID: "fs:bcachefs:test", Kind: "fs", Group: model.GroupFilesystem, Label: "bcachefs",
		Attrs: map[string]string{"fstype": "bcachefs", "mountpoints": "/"}})
	fdA := g.AddNode(&model.Node{ID: "fd:100:5", Kind: "fd", Group: model.GroupOpenFiles, Label: "fd 5 /dev/null",
		Attrs: map[string]string{"fd": "5", "pid": "100", "path": "/dev/null", "mountpoint": "/", "device": "/dev/dm-3", "filesystem": "bcachefs"}})
	g.AddNode(&model.Node{ID: "fd:100:6", Kind: "fd", Group: model.GroupOpenFiles, Label: "fd 6 /dev/zero",
		Attrs: map[string]string{"fd": "6", "pid": "100", "path": "/dev/zero", "mountpoint": "/", "device": "/dev/dm-3", "filesystem": "bcachefs"}})
	g.AddNode(&model.Node{ID: "unit:x.socket", Kind: "socket", Group: model.GroupServices, Label: "x.socket",
		Attrs: map[string]string{"unit": "x.socket", "listen": "/run/x.sock"}})
	g.AddNode(&model.Node{ID: "sock:unix:1", Kind: "netsocket", Group: model.GroupSockets, Label: "/run/x.sock",
		Attrs: map[string]string{"path": "/run/x.sock"}})
	g.AddNode(&model.Node{ID: "char:null", Kind: "chardev", Group: model.GroupHardware, Label: "null",
		Attrs: map[string]string{"major_minor": "1:3"}})
	g.AddEdge("proc:100", fdA.ID, "holds open", model.ClassData, "process-fd")
	g.AddEdge("mnt:root", fdA.ID, "hosts open file", model.ClassData, "fd-mount")
	g.AddEdge(fsNode.ID, fdA.ID, "filesystem", model.ClassData, "fd-fs")
	g.AddEdge("blk:dm-3", fdA.ID, "device", model.ClassData, "fd-device")
	g.Finalize()

	cases := []struct {
		nodeID, key, val, want string
	}{
		{"fd:100:5", "mountpoint", "/", "mnt:root"},
		{"fd:100:5", "device", "/dev/dm-3", "blk:dm-3"},
		{"fd:100:5", "filesystem", "bcachefs", "fs:bcachefs:test"},
		{"fd:100:5", "pid", "100", "proc:100"},
		{"fd:100:6", "mountpoint", "/", "mnt:root"},
		{"fd:100:6", "device", "/dev/dm-3", "blk:dm-3"},
		// The mount's source device is clickable, while its own mountpoint is not.
		{"mnt:root", "source", "/dev/dm-3", "blk:dm-3"},
		{"mnt:root", "mountpoint", "/", ""},
		// A canonical /dev path on its own device node must not fall through to a mount source.
		{"blk:dm-3", "dev", "/dev/dm-3", ""},
		{"fs:bcachefs:test", "mountpoints", "/", "mnt:root"},
		{"unit:x.socket", "listen", "/run/x.sock", "sock:unix:1"},
		{"sock:unix:1", "path", "/run/x.sock", "unit:x.socket"},
		{"fd:100:5", "device_node", "1:3", "char:null"},
	}
	for _, tc := range cases {
		n := g.Node(tc.nodeID)
		if n == nil {
			t.Fatalf("missing node %s", tc.nodeID)
		}
		got := ResolveAttr(g, n, tc.key, tc.val)
		gotID := ""
		if got != nil {
			gotID = got.ID
		}
		if gotID != tc.want {
			t.Errorf("ResolveAttr(%s %s=%q) = %q, want %q", tc.nodeID, tc.key, tc.val, gotID, tc.want)
		}
	}
}
