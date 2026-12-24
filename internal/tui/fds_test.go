package tui

import (
	"strings"
	"testing"

	"wire/internal/model"
)

func TestTUIDetailOpenFileDescriptorsClickable(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "proc:100", Kind: "process", Group: model.GroupProcesses, Label: "demo",
		Attrs: map[string]string{"pid": "100", "command": "/usr/bin/demo"}})
	g.AddNode(&model.Node{ID: "blk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda"})
	g.AddNode(&model.Node{ID: "fs:root", Kind: "fs", Group: model.GroupFilesystem, Label: "ext4", Attrs: map[string]string{"fstype": "ext4"}})
	g.AddNode(&model.Node{ID: "mnt:root", Kind: "mount", Group: model.GroupFilesystem, Label: "/", Attrs: map[string]string{"mountpoint": "/"}})
	g.AddNode(&model.Node{ID: "fd:100:3", Kind: "fd", Group: model.GroupOpenFiles, Label: "fd 3 /var/log/demo.log",
		Attrs: map[string]string{"fd": "3", "pid": "100", "path": "/var/log/demo.log", "type": "regular file",
			"size": "1.2K", "mountpoint": "/", "filesystem": "ext4", "device": "/dev/sda"}})
	g.AddEdge("proc:100", "fd:100:3", "holds open", model.ClassData, "process-fd")
	g.AddEdge("blk:sda", "fs:root", "filesystem", model.ClassData, "filesystem")
	g.AddEdge("fs:root", "mnt:root", "mounted at", model.ClassData, "mount")
	g.AddEdge("mnt:root", "fd:100:3", "hosts open file", model.ClassData, "fd-mount")
	g.AddEdge("fs:root", "fd:100:3", "filesystem", model.ClassData, "fd-fs")
	g.AddEdge("blk:sda", "fd:100:3", "device", model.ClassData, "fd-device")
	g.Finalize()

	m := newTestTUIModel(g)
	m.width, m.height = 130, 34
	m.selected = "proc:100"
	m.rebuildList()
	view := m.View()
	if !strings.Contains(view, "OPEN FILE DESCRIPTORS") || !strings.Contains(view, "/var/log/demo.log") || !strings.Contains(view, "1.2K") {
		t.Fatalf("process detail missing open FD section:\n%s", view)
	}
	fdHit := detailLink{}
	for _, h := range m.detailLinks {
		if h.id == "fd:100:3" && !h.filtered {
			fdHit = h
			break
		}
	}
	if fdHit.id == "" {
		t.Fatalf("detail FD hits = %+v", m.detailLinks)
	}
	leftW, _, _, bodyTop := m.paneGeometry()
	contentLine := fdHit.start - m.detailOffset
	mouseClick(m, leftW+5, bodyTop+contentLine)
	if m.selected != "fd:100:3" {
		t.Fatalf("clicking FD row selected %q, want fd:100:3", m.selected)
	}
	fdView := m.View()
	for _, want := range []string{"/var/log/demo.log", "1.2K", "ext4", "/dev/sda", "sda"} {
		if !strings.Contains(fdView, want) {
			t.Errorf("FD detail missing %q:\n%s", want, fdView)
		}
	}
}
