package gui

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func TestGUISettingsPathAndLoadMissingOrMalformed(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	path, err := guiSettingsPath()
	if err != nil {
		t.Fatalf("guiSettingsPath: %v", err)
	}
	if want := filepath.Join(cfg, "wire", "gui.json"); path != want {
		t.Fatalf("settings path = %q, want %q", path, want)
	}
	if _, ok := loadSettings(path); ok {
		t.Errorf("missing settings file should not report ok")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadSettings(path); ok {
		t.Errorf("malformed settings file should be ignored")
	}

	// Sanitisation keeps only known groups, valid flow, clamped spacing.
	raw := guiSettings{
		Groups: map[string]bool{
			model.GroupStorage: false, model.GroupAudio: true, "bogus": true,
		},
		Flow: "nonsense", Spacing: 99, FlipModuleChain: true,
		WindowWidth: 100, WindowHeight: 900,
	}
	b, _ := json.Marshal(raw)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	got, ok := loadSettings(path)
	if !ok {
		t.Fatal("valid JSON with unknown fields should load")
	}
	if _, exists := got.Groups["bogus"]; exists {
		t.Errorf("unknown group survived sanitisation: %v", got.Groups)
	}
	if got.Groups[model.GroupStorage] || !got.Groups[model.GroupAudio] {
		t.Errorf("known group values lost: %v", got.Groups)
	}
	if got.Flow != "" {
		t.Errorf("invalid flow = %q, want empty", got.Flow)
	}
	if math.Abs(got.Spacing-spacingMax) > 1e-9 {
		t.Errorf("spacing not clamped: %v", got.Spacing)
	}
	if !got.FlipModuleChain {
		t.Errorf("flip flag lost")
	}
	if got.WindowWidth != 0 || got.WindowHeight != 900 {
		t.Errorf("window size sanitise = %dx%d, want 0x900", got.WindowWidth, got.WindowHeight)
	}
}

func TestGUISettingsAppliedAndSavedOnClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wire", "gui.json")
	groups := map[string]bool{
		model.GroupHardware: false, model.GroupBoot: false, model.GroupStorage: true,
		model.GroupNetwork: false, model.GroupTTY: false, model.GroupFilesystem: true,
		model.GroupAudio: true, model.GroupModules: true, model.GroupNaming: true,
	}
	g := isolateTestGraph()
	layout.AssignRanks(g)
	u, err := NewUI(g, Options{
		Width: 1300, Height: 850,
		InitialGroups: groups, InitialFlow: model.FlowData, InitialSpacing: 2.1,
		FlipModuleChain: true, settingsPath: path, saveSettings: true,
	})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	for grp, want := range groups {
		if u.groups[grp] != want {
			t.Errorf("initial group %s = %v, want %v", grp, u.groups[grp], want)
		}
	}
	if u.flow != model.FlowData || math.Abs(u.spacing-2.1) > 1e-9 || !u.flipModules {
		t.Fatalf("initial prefs not applied: flow=%q spacing=%v flip=%v", u.flow, u.spacing, u.flipModules)
	}

	// Change preferences, close, and verify the file round-trips.
	u.groups[model.GroupStorage] = false
	u.groups[model.GroupAudio] = true
	u.flow = model.FlowInfo
	u.spacing = 0.85
	u.flipModules = false
	u.Close()
	if !u.closed {
		t.Fatal("Close should mark UI closed")
	}
	saved, ok := loadSettings(path)
	if !ok {
		t.Fatal("Close did not write a loadable settings file")
	}
	if saved.Groups[model.GroupStorage] || !saved.Groups[model.GroupAudio] || !saved.Groups[model.GroupNaming] {
		t.Errorf("saved groups = %v", saved.Groups)
	}
	if saved.Flow != model.FlowInfo || math.Abs(saved.Spacing-0.85) > 1e-9 || saved.FlipModuleChain {
		t.Errorf("saved prefs = %+v", saved)
	}
	if saved.WindowWidth != 1300 || saved.WindowHeight != 850 {
		t.Errorf("saved window size = %dx%d, want 1300x850", saved.WindowWidth, saved.WindowHeight)
	}
}

func TestGUIApplySettingsWindowSizeAndOverrides(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	path := filepath.Join(cfg, "wire", "gui.json")
	saved := guiSettings{
		Groups: map[string]bool{model.GroupStorage: true}, Flow: model.FlowInfo,
		Spacing: 1.3, FlipModuleChain: true, WindowWidth: 1660, WindowHeight: 980,
	}
	if err := writeSettingsFile(path, saved); err != nil {
		t.Fatal(err)
	}
	opts := applyGUISettings(Options{Width: 1440, Height: 900})
	if !opts.saveSettings || opts.settingsPath != path {
		t.Fatalf("applyGUISettings save config: %+v", opts)
	}
	if opts.Width != 1660 || opts.Height != 980 {
		t.Errorf("saved window size not applied: %dx%d", opts.Width, opts.Height)
	}
	if opts.InitialFlow != model.FlowInfo || !opts.FlipModuleChain || math.Abs(opts.InitialSpacing-1.3) > 1e-9 {
		t.Errorf("saved prefs not applied: %+v", opts)
	}
	// Explicit CLI dimensions override the saved window size.
	explicit := applyGUISettings(Options{Width: 1280, Height: 720, WidthSet: true, HeightSet: true})
	if explicit.Width != 1280 || explicit.Height != 720 {
		t.Errorf("explicit size should win: %dx%d", explicit.Width, explicit.Height)
	}
	// --no-settings and snapshots ignore saved preferences entirely.
	for _, o := range []Options{
		{NoSettings: true, Width: 1440, Height: 900},
		{SnapshotPath: "/tmp/x.png", Width: 1440, Height: 900},
	} {
		got := applyGUISettings(o)
		if got.saveSettings || got.Width != 1440 || got.Height != 900 || got.FlipModuleChain || got.InitialFlow != "" {
			t.Errorf("settings should be ignored for %+v -> %+v", o, got)
		}
	}
}

func TestGUISettingsIgnoredInSnapshotAndNoSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wire", "gui.json")
	g := isolateTestGraph()
	layout.AssignRanks(g)
	// Snapshot mode never saves, even if saveSettings was requested.
	u, err := NewUI(g, Options{Width: 1300, Height: 850, SnapshotPath: "/tmp/x.png", settingsPath: path, saveSettings: true})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	u.flow = model.FlowInfo
	u.Close()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("snapshot mode should not write settings (stat err=%v)", err)
	}
	// Without saveSettings, Close does not create a file.
	u2, err := NewUI(g, Options{Width: 1300, Height: 850, settingsPath: path})
	if err != nil {
		t.Fatalf("NewUI2: %v", err)
	}
	u2.Close()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("saveSettings=false should not write settings (stat err=%v)", err)
	}
}

func TestGUISettingsReset(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	path := filepath.Join(cfg, "wire", "gui.json")
	saved := guiSettings{Groups: map[string]bool{model.GroupStorage: true}, Flow: model.FlowInfo, Spacing: 2.0, FlipModuleChain: true, WindowWidth: 1660, WindowHeight: 980}
	if err := writeSettingsFile(path, saved); err != nil {
		t.Fatal(err)
	}
	opts := applyGUISettings(Options{ResetSettings: true, Width: 1440, Height: 900})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("reset should delete the settings file: %v", err)
	}
	if opts.InitialFlow != "" || opts.InitialGroups != nil || opts.FlipModuleChain || opts.Width != 1440 || opts.Height != 900 {
		t.Errorf("reset should start from defaults: %+v", opts)
	}
	if opts.restoredSettings {
		t.Errorf("reset should not mark preferences restored")
	}
	if !opts.saveSettings || opts.settingsPath != path {
		t.Errorf("reset should allow saving fresh preferences on exit: %+v", opts)
	}
	// Reset combined with --no-settings deletes the file but does not save.
	if err := writeSettingsFile(path, saved); err != nil {
		t.Fatal(err)
	}
	ns := applyGUISettings(Options{ResetSettings: true, NoSettings: true})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("reset+no-settings should still delete the file: %v", err)
	}
	if ns.saveSettings {
		t.Errorf("reset+no-settings should not save settings")
	}
}
