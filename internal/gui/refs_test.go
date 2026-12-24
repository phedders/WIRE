package gui

import (
	"strings"
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func TestGUIClickableAttributeReferences(t *testing.T) {
	g := model.New()
	g.Hostname = "refs-test"
	g.AddNode(&model.Node{ID: "proc:1", Kind: "process", Group: model.GroupProcesses, Label: "systemd"})
	g.AddNode(&model.Node{ID: "unit:libvirtd.service", Kind: "service", Group: model.GroupServices, Label: "libvirtd.service"})
	g.AddNode(&model.Node{ID: "proc:100", Kind: "process", Group: model.GroupProcesses, Label: "worker",
		Attrs: map[string]string{"pid": "100", "ppid": "1", "systemd_unit": "libvirtd.service", "state_code": "S"}})
	g.Finalize()
	layout.AssignRanks(g)
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	if !u.selectNode("proc:100", false, false) {
		t.Fatal("select process failed")
	}
	_ = u.Render()
	unitHit := contextHit(t, u, actJump, "unit:libvirtd.service")
	if !strings.Contains(unitHit.tip.body, "Click to explore libvirtd.service") {
		t.Errorf("unit attr tooltip = %+v", unitHit.tip)
	}
	clickRect(u, unitHit.r)
	if u.selected != "unit:libvirtd.service" {
		t.Fatalf("clicking systemd_unit selected %q", u.selected)
	}
	// Parent PID resolves to proc:1.
	u.selectNode("proc:100", false, false)
	_ = u.Render()
	parentHit := contextHit(t, u, actJump, "proc:1")
	clickRect(u, parentHit.r)
	if u.selected != "proc:1" {
		t.Fatalf("clicking ppid selected %q", u.selected)
	}
	// state_code is not a node reference and must not become clickable.
	if _, ok := u.hitAt(1, 1); ok {
		// unrelated; simply verify build items have no link for state code
	}
	for _, it := range u.buildInspectorItems(g.Node("proc:100"), 360) {
		if it.typ == inspAttr && it.key == "State code" && it.linkID != "" {
			t.Errorf("state_code unexpectedly linked to %q", it.linkID)
		}
		if it.typ == inspAttr && (it.key == "Parent PID" || it.key == "Systemd unit") && it.linkID == "" {
			t.Errorf("attribute %q missing linkID", it.key)
		}
	}
}
