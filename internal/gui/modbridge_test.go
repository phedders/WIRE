package gui

import (
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func TestGUIHiddenModuleBridgeShowsHardware(t *testing.T) {
	g := model.New()
	g.Hostname = "bridge-test"
	g.AddNode(&model.Node{ID: "usb:3-6", Kind: "usb", Group: model.GroupHardware, Label: "3-6"})
	g.AddNode(&model.Node{ID: "mod:1", Kind: "module", Group: model.GroupModules, Label: "snd_usb_audio"})
	g.AddNode(&model.Node{ID: "alsa:card0", Kind: "alsa", Group: model.GroupAudio, Label: "card0 (Gen)"})
	g.AddEdge("usb:3-6", "mod:1", "driver", model.ClassData, "module-provides")
	g.AddEdge("mod:1", "alsa:card0", "provides", model.ClassData, "module-provides")
	g.Finalize()
	layout.AssignRanks(g)

	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatal(err)
	}
	// Modules off by default, Hardware + Audio on: bridge should connect USB to card0.
	if !u.selectNode("alsa:card0", false, false) {
		t.Fatal("select card0 failed")
	}
	bridged := false
	for _, e := range u.displayEdges() {
		if e.From == "usb:3-6" && e.To == "alsa:card0" && e.Kind == "module-bridge" && e.Label == "via snd_usb_audio" {
			bridged = true
		}
	}
	if !bridged {
		t.Errorf("missing hidden-module bridge usb -> card0 in display edges")
	}
	ups := u.displayFlowNeighbors(g.Node("alsa:card0"), true)
	foundUSB := false
	for _, nb := range ups {
		if nb.Node.ID == "usb:3-6" && nb.Edge.Kind == "module-bridge" {
			foundUSB = true
		}
	}
	if !foundUSB {
		t.Errorf("card0 upstream with Modules off = %+v, want USB bridge", ups)
	}
	if _, ok := u.lay.Pos["usb:3-6"]; !ok {
		t.Errorf("USB hardware not laid out with Modules off")
	}
	// Enabling Modules restores the direct module chain and removes the bridge.
	u.groups[model.GroupModules] = true
	u.layKey = ""
	u.rebuildLayout(false)
	bridged = false
	for _, e := range u.displayEdges() {
		if e.Kind == "module-bridge" {
			bridged = true
		}
	}
	if bridged {
		t.Errorf("bridge should be off when Modules group is enabled")
	}
	ups = u.displayFlowNeighbors(g.Node("alsa:card0"), true)
	foundMod := false
	for _, nb := range ups {
		if nb.Node.ID == "mod:1" {
			foundMod = true
		}
	}
	if !foundMod {
		t.Errorf("card0 upstream with Modules on = %+v, want module", ups)
	}
}
