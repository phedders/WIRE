package tui

import (
	"testing"

	"wire/internal/model"
)

func TestTUIVirtualizationTab(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "vm:libvirt:win10", Kind: "vm", Group: model.GroupVirtualization, Label: "win10"})
	g.AddNode(&model.Node{ID: "container:docker:web", Kind: "container", Group: model.GroupVirtualization, Label: "web"})
	g.Finalize()
	m := newTUIModel(g, Options{}, 0)
	for i, tab := range tabs {
		if tab.group == model.GroupVirtualization {
			m.tabIndex = i
			break
		}
	}
	m.rebuildList()
	if len(m.visible) != 2 {
		t.Fatalf("Virt view visible = %d, want 2", len(m.visible))
	}
	if m.tabGroup() != model.GroupVirtualization {
		t.Errorf("Virt tab group = %q", m.tabGroup())
	}
}
