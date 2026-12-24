package gui

import (
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func packageUITestGraph() *model.Graph {
	g := model.New()
	g.Hostname = "pkg-test"
	g.AddNode(&model.Node{ID: "mnt:root", Kind: "mount", Group: model.GroupFilesystem, Label: "/", Attrs: map[string]string{"mountpoint": "/"}})
	g.AddNode(&model.Node{ID: "pkg:dpkg:app@1:amd64", Kind: "package", Group: model.GroupPackages, Label: "app", Subtitle: "dpkg · amd64",
		Attrs: map[string]string{"manager": "dpkg", "contents": "/usr/bin/app\n/etc/app.conf", "contents_count": "2", "depends": "libc6"}})
	g.AddNode(&model.Node{ID: "pkg:dpkg:libc6@2:amd64", Kind: "package", Group: model.GroupPackages, Label: "libc6", Subtitle: "dpkg · amd64",
		Attrs: map[string]string{"manager": "dpkg"}})
	g.AddEdge("pkg:dpkg:libc6@2:amd64", "pkg:dpkg:app@1:amd64", "requires", model.ClassData, "package-dep")
	g.Finalize()
	layout.AssignRanks(g)
	return g
}

func TestGUIPackageContentsAndDependenciesClickable(t *testing.T) {
	g := packageUITestGraph()
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatal(err)
	}
	appID := "pkg:dpkg:app@1:amd64"
	if !u.selectNode(appID, false, false) {
		t.Fatal("select package failed")
	}
	u.Render()
	sawDep, sawContent := false, false
	for _, it := range u.buildInspectorItems(g.Node(appID), 360) {
		switch it.typ {
		case inspPkgDep:
			sawDep = it.nodeID == "pkg:dpkg:libc6@2:amd64"
		case inspPkgContent:
			sawContent = it.nodeID == "mnt:root"
		}
	}
	if !sawDep || !sawContent {
		t.Fatalf("package inspector items missing: dep=%v content=%v", sawDep, sawContent)
	}
	// Clicking the dependency jumps to the dependency package node.
	depHit := contextHit(t, u, actJump, "pkg:dpkg:libc6@2:amd64")
	clickRect(u, depHit.r)
	if u.selected != "pkg:dpkg:libc6@2:amd64" {
		t.Fatalf("dependency click selected %q", u.selected)
	}
	// Clicking a content row jumps to its hosting mount.
	u.selectNode(appID, false, false)
	u.Render()
	contentHit := contextHit(t, u, actJump, "mnt:root")
	clickRect(u, contentHit.r)
	if u.selected != "mnt:root" {
		t.Fatalf("package content click selected %q", u.selected)
	}
}
