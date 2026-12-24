package gui

import (
	"strings"
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func TestGUIOpenFileDescriptorsClickable(t *testing.T) {
	g := model.New()
	g.Hostname = "fds-test"
	g.AddNode(&model.Node{ID: "unit:demo.service", Kind: "service", Group: model.GroupServices, Label: "demo.service"})
	g.AddNode(&model.Node{ID: "proc:100", Kind: "process", Group: model.GroupProcesses, Label: "demo",
		Attrs: map[string]string{"pid": "100"}})
	g.AddNode(&model.Node{ID: "blk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda"})
	g.AddNode(&model.Node{ID: "fs:root", Kind: "fs", Group: model.GroupFilesystem, Label: "ext4", Attrs: map[string]string{"fstype": "ext4"}})
	g.AddNode(&model.Node{ID: "mnt:root", Kind: "mount", Group: model.GroupFilesystem, Label: "/", Attrs: map[string]string{"mountpoint": "/"}})
	g.AddNode(&model.Node{ID: "fd:100:3", Kind: "fd", Group: model.GroupOpenFiles, Label: "fd 3 /var/log/demo.log",
		Attrs: map[string]string{"fd": "3", "pid": "100", "path": "/var/log/demo.log", "type": "regular file",
			"size": "1.2K", "mountpoint": "/", "filesystem": "ext4", "device": "/dev/sda"}})
	g.AddEdge("unit:demo.service", "proc:100", "runs", model.ClassData, "process-service")
	g.AddEdge("proc:100", "fd:100:3", "holds open", model.ClassData, "process-fd")
	g.AddEdge("blk:sda", "fs:root", "filesystem", model.ClassData, "filesystem")
	g.AddEdge("fs:root", "mnt:root", "mounted at", model.ClassData, "mount")
	g.AddEdge("mnt:root", "fd:100:3", "hosts open file", model.ClassData, "fd-mount")
	g.AddEdge("fs:root", "fd:100:3", "filesystem", model.ClassData, "fd-fs")
	g.AddEdge("blk:sda", "fd:100:3", "device", model.ClassData, "fd-device")
	g.Finalize()
	layout.AssignRanks(g)

	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	if !u.selectNode("unit:demo.service", false, false) {
		t.Fatal("select service failed")
	}
	_ = u.Render()
	foundList := false
	for _, it := range u.buildInspectorItems(g.Node("unit:demo.service"), 360) {
		if it.typ == inspOpenFD && it.nodeID == "fd:100:3" {
			foundList = true
		}
	}
	if !foundList {
		t.Errorf("service inspector did not include open FD row")
	}
	hit := contextHit(t, u, actJump, "fd:100:3")
	if !strings.Contains(hit.tip.body, "filesystem/device") {
		t.Errorf("FD row tooltip = %+v", hit.tip)
	}
	_ = hit
	// Scroll to the FD row if needed; click its hit rect.
	clickRect(u, hit.r)
	if u.selected != "fd:100:3" {
		t.Fatalf("clicking FD row selected %q, want fd:100:3", u.selected)
	}
	_ = u.Render()
	texts := 0
	for _, it := range u.buildInspectorItems(g.Node("fd:100:3"), 360) {
		if it.typ == inspAttr {
			texts++
		}
	}
	if texts == 0 {
		t.Errorf("FD inspector has no attributes")
	}
}
