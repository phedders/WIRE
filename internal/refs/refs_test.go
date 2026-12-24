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
