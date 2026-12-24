package gui

import (
	"os"
	"path/filepath"
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func TestGUIFirstUseOnMissingSettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	opts := applyGUISettings(Options{Width: 1440, Height: 900})
	if !opts.firstUse {
		t.Fatalf("missing GUI settings should set firstUse: %+v", opts)
	}
	if err := os.MkdirAll(filepath.Join(dir, "wire"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeSettingsFile(filepath.Join(dir, "wire", "gui.json"), guiSettings{}); err != nil {
		t.Fatal(err)
	}
	if opts2 := applyGUISettings(Options{Width: 1440, Height: 900}); opts2.firstUse {
		t.Errorf("existing GUI settings should not set firstUse")
	}
}

func TestGUIFirstUseHelpOverlay(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "disk:a", Kind: "disk", Group: model.GroupStorage, Label: "sda"})
	g.Finalize()
	layout.AssignRanks(g)
	u, err := NewUI(g, Options{Width: 1440, Height: 900, firstUse: true})
	if err != nil {
		t.Fatal(err)
	}
	if !u.helpOpen || !u.helpFirstUse {
		t.Fatalf("firstUse should open help overlay: open=%v first=%v", u.helpOpen, u.helpFirstUse)
	}
	img := u.Render()
	if img == nil {
		t.Fatal("first-use GUI render failed")
	}
	// Escape closes it; ? reopens regular help, not first-use.
	u.HandleEvent(Event{Type: EvKey, Key: "escape"})
	if u.helpOpen || u.helpFirstUse {
		t.Errorf("Esc should close first-use help")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "?"})
	if !u.helpOpen || u.helpFirstUse {
		t.Errorf("? should open regular help: open=%v first=%v", u.helpOpen, u.helpFirstUse)
	}
}
