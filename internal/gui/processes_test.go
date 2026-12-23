package gui

import (
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func TestGUIProcessesGroupAndChip(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "unit:demo.service", Kind: "service", Group: model.GroupServices, Label: "demo.service"})
	g.AddNode(&model.Node{ID: "proc:1", Kind: "process", Group: model.GroupProcesses, Label: "systemd",
		Attrs: map[string]string{"pid": "1"}})
	g.AddEdge("unit:demo.service", "proc:1", "runs", model.ClassData, "process-service")
	g.Finalize()
	layout.AssignRanks(g)
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	if u.groups[model.GroupProcesses] {
		t.Errorf("processes group should default off")
	}
	u.applyGroupSpec("procs")
	if !u.groups[model.GroupProcesses] {
		t.Errorf("applyGroupSpec(procs) did not enable processes")
	}
	u.applyGroupSpec("processes")
	if _, ok := u.groups[model.GroupProcesses]; !ok {
		t.Errorf("groups map missing processes group")
	}
	_ = u.Render()
	found := false
	for _, h := range u.hits {
		if h.action == actGroup && h.arg == model.GroupProcesses {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("Procs toolbar chip hit region missing")
	}
	// Processes group enabled should make proc:1 visible after re-layout.
	u.groups = map[string]bool{model.GroupProcesses: true}
	u.rebuildLayout(false)
	if _, ok := u.lay.Pos["proc:1"]; !ok {
		t.Errorf("proc:1 not visible with processes group enabled")
	}
}
