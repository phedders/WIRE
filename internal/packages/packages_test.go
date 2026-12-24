package packages

import (
	"testing"

	"wire/internal/model"
)

func TestContentsDependenciesAndMountResolution(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "mnt:root", Kind: "mount", Group: model.GroupFilesystem, Label: "/", Attrs: map[string]string{"mountpoint": "/"}})
	g.AddNode(&model.Node{ID: "mnt:usr", Kind: "mount", Group: model.GroupFilesystem, Label: "/usr", Attrs: map[string]string{"mountpoint": "/usr"}})
	app := &model.Node{ID: "pkg:dpkg:app@1:amd64", Kind: "package", Group: model.GroupPackages, Label: "app",
		Attrs: map[string]string{
			"manager":            "dpkg",
			"contents":           "/usr/bin/app\n/usr/share/doc/app/README\n/etc/app.conf",
			"contents_count":     "150",
			"contents_truncated": "yes",
			"depends":            "libc6, libfoo",
		}}
	libc := &model.Node{ID: "pkg:dpkg:libc6@2:amd64", Kind: "package", Group: model.GroupPackages, Label: "libc6", Attrs: map[string]string{"manager": "dpkg"}}
	libfoo := &model.Node{ID: "pkg:dpkg:libfoo@3:amd64", Kind: "package", Group: model.GroupPackages, Label: "libfoo", Attrs: map[string]string{"manager": "dpkg"}}
	for _, n := range []*model.Node{app, libc, libfoo} {
		g.AddNode(n)
	}
	// Dependency edges should be authoritative; add only one and fall back to attr for the other.
	g.AddEdge(libc.ID, app.ID, "requires", model.ClassData, "package-dep")
	g.Finalize()

	if ContentsCount(app) != 150 || !ContentsTruncated(app) {
		t.Errorf("contents metadata = count %d truncated %v", ContentsCount(app), ContentsTruncated(app))
	}
	deps := Dependencies(g, app)
	if len(deps) != 1 || deps[0].ID != libc.ID {
		// Fallback only runs when there are no edges at all; with an edge we
		// intentionally trust edges as the authoritative installed set.
		t.Errorf("dependencies = %+v", deps)
	}
	contents := ContentsForNode(g, app)
	if len(contents) != 3 {
		t.Fatalf("contents len = %d", len(contents))
	}
	wantTargets := map[string]string{
		"/usr/bin/app":              "mnt:usr",
		"/usr/share/doc/app/README": "mnt:usr",
		"/etc/app.conf":             "mnt:root",
	}
	for _, c := range contents {
		got := ""
		if c.Target != nil {
			got = c.Target.ID
		}
		if got != wantTargets[c.Path] {
			t.Errorf("content %q target = %q, want %q", c.Path, got, wantTargets[c.Path])
		}
	}

	// With no edges at all, depends attr fallback resolves package nodes.
	g2 := model.New()
	g2.AddNode(&model.Node{ID: "a", Kind: "package", Group: model.GroupPackages, Label: "app", Attrs: map[string]string{"manager": "dpkg", "depends": "libc6"}})
	g2.AddNode(&model.Node{ID: "b", Kind: "package", Group: model.GroupPackages, Label: "libc6", Attrs: map[string]string{"manager": "dpkg"}})
	g2.Finalize()
	if got := Dependencies(g2, g2.Node("a")); len(got) != 1 || got[0].ID != "b" {
		t.Errorf("attr fallback dependencies = %+v", got)
	}
}
