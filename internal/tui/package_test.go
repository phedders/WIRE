package tui

import (
	"testing"

	"wire/internal/model"
)

func TestTUIPackageContentsAndDependenciesClickable(t *testing.T) {
	g := packageUITestGraph()
	m := newTestTUIModel(g)
	m.width, m.height = 140, 34
	appID := "pkg:dpkg:app@1:amd64"
	m.selected = appID
	m.rebuildList()
	_ = m.View()
	findHit := func(id string) detailLink {
		for _, h := range m.detailLinks {
			if h.id == id {
				return h
			}
		}
		t.Fatalf("no detail link to %s in %+v", id, m.detailLinks)
		return detailLink{}
	}
	depHit := findHit("pkg:dpkg:libc6@2:amd64")
	contentHit := findHit("mnt:root")
	leftW, _, _, bodyTop := m.paneGeometry()
	clickHit := func(h detailLink) {
		line := h.start - m.detailOffset
		mouseClick(m, leftW+5, bodyTop+line)
	}
	clickHit(depHit)
	if m.selected != "pkg:dpkg:libc6@2:amd64" {
		t.Fatalf("dependency click selected %q", m.selected)
	}
	m.selected = appID
	m.rebuildList()
	_ = m.View()
	contentHit = findHit("mnt:root")
	clickHit(contentHit)
	if m.selected != "mnt:root" {
		t.Fatalf("content click selected %q", m.selected)
	}
}

func packageUITestGraph() *model.Graph {
	g := model.New()
	g.AddNode(&model.Node{ID: "mnt:root", Kind: "mount", Group: model.GroupFilesystem, Label: "/", Attrs: map[string]string{"mountpoint": "/"}})
	g.AddNode(&model.Node{ID: "pkg:dpkg:app@1:amd64", Kind: "package", Group: model.GroupPackages, Label: "app", Subtitle: "dpkg · amd64",
		Attrs: map[string]string{"manager": "dpkg", "contents": "/usr/bin/app\n/etc/app.conf", "contents_count": "2", "depends": "libc6"}})
	g.AddNode(&model.Node{ID: "pkg:dpkg:libc6@2:amd64", Kind: "package", Group: model.GroupPackages, Label: "libc6", Subtitle: "dpkg · amd64",
		Attrs: map[string]string{"manager": "dpkg"}})
	g.AddEdge("pkg:dpkg:libc6@2:amd64", "pkg:dpkg:app@1:amd64", "requires", model.ClassData, "package-dep")
	g.Finalize()
	return g
}
