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
