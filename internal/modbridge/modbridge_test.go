package modbridge

import (
	"testing"

	"wire/internal/model"
)

func TestBuildAndActive(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "usb:3-6", Kind: "usb", Group: model.GroupHardware, Label: "3-6"})
	g.AddNode(&model.Node{ID: "mod:1", Kind: "module", Group: model.GroupModules, Label: "snd_usb_audio"})
	g.AddNode(&model.Node{ID: "alsa:card0", Kind: "alsa", Group: model.GroupAudio, Label: "card0"})
	g.AddEdge("usb:3-6", "mod:1", "driver", model.ClassData, "module-provides")
	g.AddEdge("mod:1", "alsa:card0", "provides", model.ClassData, "module-provides")
	g.Finalize()
	bridges := Build(g)
	if len(bridges) != 1 || bridges[0].From != "usb:3-6" || bridges[0].To != "alsa:card0" || bridges[0].Edge.Label != "via snd_usb_audio" {
		t.Fatalf("bridges = %+v", bridges)
	}
	vis := map[string]bool{"usb:3-6": true, "alsa:card0": true}
	active := Active(g, func(id string) bool { return vis[id] })
	if len(active) != 1 || active[0].Kind != "module-bridge" {
		t.Errorf("active = %+v", active)
	}
	// If the module is visible, no bridge is needed.
	vis["mod:1"] = true
	if got := Active(g, func(id string) bool { return vis[id] }); len(got) != 0 {
		t.Errorf("bridge active despite visible module: %+v", got)
	}
}
