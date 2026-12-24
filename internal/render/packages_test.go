package render

import (
	"strings"
	"testing"

	"wire/internal/model"
)

func TestTextPackagesSection(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{
		ID: "pkg:dpkg:bash@5.2:amd64", Kind: "package", Group: model.GroupPackages,
		Label: "bash", Title: "bash 5.2", Subtitle: "dpkg · amd64 · 100K", Status: "installed",
		Attrs: map[string]string{"manager": "dpkg", "package": "bash", "version": "5.2", "arch": "amd64", "size": "100K", "description": "GNU shell"},
	})
	g.AddNode(&model.Node{ID: "disk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda"})
	g.Finalize()
	out := Text(g, TextOptions{Width: 140, Sections: []string{"packages"}, ShowAliases: false})
	if !strings.Contains(out, "OS PACKAGES") || !strings.Contains(out, "bash") || !strings.Contains(out, "dpkg") || !strings.Contains(out, "5.2") || !strings.Contains(out, "GNU shell") {
		t.Errorf("packages section missing content:\n%s", out)
	}
	if strings.Contains(out, "STORAGE FLOW") || strings.Contains(out, "sda") {
		t.Errorf("packages section should not include storage:\n%s", out)
	}
	only := Text(g, TextOptions{Width: 140, Sections: []string{"storage"}, ShowAliases: false})
	if strings.Contains(only, "OS PACKAGES") || strings.Contains(only, "bash") {
		t.Errorf("storage section should not include packages:\n%s", only)
	}
	if text := Text(g, TextOptions{Width: 140, Sections: []string{"pkg"}, ShowAliases: false}); !strings.Contains(text, "OS PACKAGES") {
		t.Errorf("pkg section alias did not select packages")
	}
}
