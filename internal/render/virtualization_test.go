package render

import (
	"strings"
	"testing"

	"wire/internal/model"
)

func TestTextVirtualizationSection(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "vm:libvirt:win10", Kind: "vm", Group: model.GroupVirtualization, Label: "win10",
		Attrs: map[string]string{"runtime": "libvirt", "state": "running", "memory": "8.00G", "vcpus": "4"}})
	g.AddNode(&model.Node{ID: "container:docker:web", Kind: "container", Group: model.GroupVirtualization, Label: "web",
		Attrs: map[string]string{"runtime": "docker", "state": "running", "image": "nginx:latest", "ports": "8080->80/tcp"}})
	g.Finalize()

	all := Text(g, TextOptions{Width: 140})
	if !strings.Contains(all, "VIRTUAL MACHINES & CONTAINERS") || !strings.Contains(all, "win10") || !strings.Contains(all, "nginx:latest") {
		t.Errorf("full text missing virtualization section:\n%s", all)
	}
	only := Text(g, TextOptions{Width: 140, Sections: []string{"virt"}})
	if !strings.Contains(only, "VIRTUAL MACHINES & CONTAINERS") || !strings.Contains(only, "docker") {
		t.Errorf("alias section virt should render virtualization:\n%s", only)
	}
	nope := Text(g, TextOptions{Width: 140, Sections: []string{"storage"}})
	if strings.Contains(nope, "VIRTUAL MACHINES & CONTAINERS") {
		t.Errorf("section filter leaked virtualization:\n%s", nope)
	}
}
