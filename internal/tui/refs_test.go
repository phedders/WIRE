package tui

import (
	"strings"
	"testing"

	"wire/internal/model"
)

func TestTUIDetailAttributeReferencesClickable(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "proc:1", Kind: "process", Group: model.GroupProcesses, Label: "systemd"})
	g.AddNode(&model.Node{ID: "unit:libvirtd.service", Kind: "service", Group: model.GroupServices, Label: "libvirtd.service"})
	g.AddNode(&model.Node{ID: "proc:100", Kind: "process", Group: model.GroupProcesses, Label: "worker",
		Attrs: map[string]string{"pid": "100", "ppid": "1", "systemd_unit": "libvirtd.service", "state_code": "S"}})
	g.Finalize()
	m := newTestTUIModel(g)
	m.width, m.height = 130, 34
	m.selected = "proc:100"
	m.rebuildList()
	view := m.View()
	if !strings.Contains(view, "Parent PID") || !strings.Contains(view, "Systemd unit") {
		t.Fatalf("attribute labels missing:\n%s", view)
	}
	findHit := func(id string) detailLink {
		for _, h := range m.detailLinks {
			if h.id == id {
				return h
			}
		}
		t.Fatalf("no detail link to %s in %+v", id, m.detailLinks)
		return detailLink{}
	}
	unitHit := findHit("unit:libvirtd.service")
	parentHit := findHit("proc:1")
	leftW, _, _, bodyTop := m.paneGeometry()
	clickHit := func(h detailLink) {
		line := h.start - m.detailOffset
		mouseClick(m, leftW+5, bodyTop+line)
	}
	clickHit(unitHit)
	if m.selected != "unit:libvirtd.service" {
		t.Fatalf("clicking systemd unit attr selected %q", m.selected)
	}
	// Go back to process and click parent PID.
	m.selected = "proc:100"
	m.rebuildList()
	_ = m.View()
	parentHit = findHit("proc:1")
	clickHit(parentHit)
	if m.selected != "proc:1" {
		t.Fatalf("clicking parent pid attr selected %q", m.selected)
	}
}

func TestTUIDetailFDReferencesClickable(t *testing.T) {
	g := model.New()
	proc := g.AddNode(&model.Node{ID: "proc:100", Kind: "process", Group: model.GroupProcesses, Label: "worker", Attrs: map[string]string{"pid": "100"}})
	blk := g.AddNode(&model.Node{ID: "blk:dm-3", Kind: "lv", Group: model.GroupStorage, Label: "root", Attrs: map[string]string{"dev": "/dev/dm-3"}})
	mnt := g.AddNode(&model.Node{ID: "mnt:root", Kind: "mount", Group: model.GroupFilesystem, Label: "/", Attrs: map[string]string{"mountpoint": "/", "source": "/dev/dm-3"}})
	fsNode := g.AddNode(&model.Node{ID: "fs:bcachefs:test", Kind: "fs", Group: model.GroupFilesystem, Label: "bcachefs", Attrs: map[string]string{"fstype": "bcachefs", "mountpoints": "/"}})
	fd := g.AddNode(&model.Node{ID: "fd:100:5", Kind: "fd", Group: model.GroupOpenFiles, Label: "fd 5 /dev/null",
		Attrs: map[string]string{"fd": "5", "pid": "100", "path": "/dev/null", "mountpoint": "/", "device": "/dev/dm-3", "filesystem": "bcachefs"}})
	g.AddEdge(proc.ID, fd.ID, "holds open", model.ClassData, "process-fd")
	g.AddEdge(mnt.ID, fd.ID, "hosts open file", model.ClassData, "fd-mount")
	g.AddEdge(fsNode.ID, fd.ID, "filesystem", model.ClassData, "fd-fs")
	g.AddEdge(blk.ID, fd.ID, "device", model.ClassData, "fd-device")
	g.Finalize()
	m := newTestTUIModel(g)
	m.width, m.height = 130, 34
	leftW, _, _, bodyTop := m.paneGeometry()
	for _, want := range []string{mnt.ID, blk.ID, fsNode.ID, proc.ID} {
		m.selected = fd.ID
		m.rebuildList()
		_ = m.View()
		var hit detailLink
		found := false
		for _, h := range m.detailLinks {
			if h.id == want {
				hit, found = h, true
				break
			}
		}
		if !found {
			t.Fatalf("no detail link to %s in %+v", want, m.detailLinks)
		}
		line := hit.start - m.detailOffset
		mouseClick(m, leftW+5, bodyTop+line)
		if m.selected != want {
			t.Fatalf("clicking fd reference selected %q, want %q", m.selected, want)
		}
	}
}
