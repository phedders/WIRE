package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"wire/internal/layout"
	"wire/internal/model"
)

func TestTUISettingsPathLoadAndSanitise(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	path, err := tuiSettingsPath()
	if err != nil {
		t.Fatalf("tuiSettingsPath: %v", err)
	}
	if want := filepath.Join(cfg, "wire", "tui.json"); path != want {
		t.Fatalf("TUI settings path = %q, want %q", path, want)
	}
	if _, ok := loadTUISettings(path); ok {
		t.Error("missing file should not load")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadTUISettings(path); ok {
		t.Error("malformed file should be ignored")
	}
	raw := tuiSettings{TabIndex: 999, Flow: "bogus", NoAliases: true, FlipModuleChain: true}
	b, _ := json.Marshal(raw)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	got, ok := loadTUISettings(path)
	if !ok {
		t.Fatal("valid JSON should load")
	}
	if got.TabIndex != 0 || got.Flow != "" {
		t.Errorf("sanitise tab=%d flow=%q, want 0/empty", got.TabIndex, got.Flow)
	}
	if !got.NoAliases || !got.FlipModuleChain {
		t.Errorf("saved booleans lost: %+v", got)
	}
}

func TestTUIApplySettingsAndPersistRoundTrip(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	path := filepath.Join(cfg, "wire", "tui.json")
	// Write a saved preference set: Storage tab, aliases hidden, Data lens,
	// flipped module priority.
	saved := tuiSettings{TabIndex: 1, NoAliases: true, Flow: model.FlowData, FlipModuleChain: true}
	if err := writeTUISettingsFile(path, saved); err != nil {
		t.Fatal(err)
	}
	opts := applyTUISettings(Options{})
	if !opts.saveSettings || opts.settingsPath != path {
		t.Fatalf("applyTUISettings did not configure save path: %+v", opts)
	}
	if !opts.hasInitialTab || opts.InitialTab != 1 || !opts.InitialNoAliases || opts.InitialFlow != model.FlowData || !opts.FlipModuleChain {
		t.Fatalf("applyTUISettings options = %+v", opts)
	}
	// --no-settings ignores the file entirely.
	if ns := applyTUISettings(Options{NoSettings: true}); ns.saveSettings || ns.hasInitialTab || ns.FlipModuleChain || ns.InitialNoAliases {
		t.Errorf("NoSettings should ignore saved preferences: %+v", ns)
	}

	// A model built with these options reflects them.
	g := tuiSubsystemGraph()
	layout.AssignRanks(g)
	m := newTUIModel(g, opts, time.Millisecond)
	if m.tabIndex != 1 || m.showAliases || m.flow != model.FlowData || !m.flipModules {
		t.Fatalf("newTUIModel preferences: tab=%d aliases=%v flow=%q flip=%v",
			m.tabIndex, m.showAliases, m.flow, m.flipModules)
	}
	if !m.saveSettings || m.settingsPath != path {
		t.Errorf("model save settings not configured")
	}
	// Change preferences and persist them directly (run persists after exit).
	m.tabIndex = 5 // Audio
	m.showAliases = true
	m.flow = model.FlowInfo
	m.flipModules = false
	m.persistSettings()
	got, ok := loadTUISettings(path)
	if !ok {
		t.Fatal("persistSettings did not write loadable settings")
	}
	if got.TabIndex != 5 || got.NoAliases || got.Flow != model.FlowInfo || got.FlipModuleChain {
		t.Errorf("saved TUI settings = %+v", got)
	}
	// Without saveSettings, persisting is a no-op.
	path2 := filepath.Join(cfg, "wire", "no-save.json")
	m.settingsPath, m.saveSettings = path2, false
	m.persistSettings()
	if _, err := os.Stat(path2); !os.IsNotExist(err) {
		t.Errorf("persistSettings wrote despite saveSettings=false: %v", err)
	}
}

func TestTUINewModelInitialFlowAndTab(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "a", Kind: "disk", Group: model.GroupStorage, Label: "a"})
	g.AddNode(&model.Node{ID: "b", Kind: "alsa", Group: model.GroupAudio, Label: "b"})
	g.Finalize()
	m := newTUIModel(g, Options{InitialTab: 5, hasInitialTab: true, InitialFlow: model.FlowInfo}, 0)
	if m.tabIndex != 5 || m.tabGroup() != model.GroupAudio || m.flow != model.FlowInfo {
		t.Errorf("initial tab/flow = %d/%q/%q", m.tabIndex, m.tabGroup(), m.flow)
	}
	// Invalid tab/flow options are ignored safely.
	m2 := newTUIModel(g, Options{InitialTab: 99, hasInitialTab: true, InitialFlow: "bogus"}, 0)
	if m2.tabIndex != 0 || m2.flow != model.FlowAll {
		t.Errorf("invalid options should keep defaults: tab=%d flow=%q", m2.tabIndex, m2.flow)
	}
}

func TestTUISettingsReset(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	path := filepath.Join(cfg, "wire", "tui.json")
	saved := tuiSettings{TabIndex: 5, NoAliases: true, Flow: model.FlowInfo, FlipModuleChain: true}
	if err := writeTUISettingsFile(path, saved); err != nil {
		t.Fatal(err)
	}
	opts := applyTUISettings(Options{ResetSettings: true})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("reset should delete the TUI settings file: %v", err)
	}
	if opts.hasInitialTab || opts.InitialFlow != "" || opts.FlipModuleChain || opts.InitialNoAliases {
		t.Errorf("reset should start from defaults: %+v", opts)
	}
	if !opts.saveSettings || opts.settingsPath != path {
		t.Errorf("reset should save fresh preferences after exit: %+v", opts)
	}
	if err := writeTUISettingsFile(path, saved); err != nil {
		t.Fatal(err)
	}
	ns := applyTUISettings(Options{ResetSettings: true, NoSettings: true})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("reset+no-settings should still delete the TUI file: %v", err)
	}
	if ns.saveSettings {
		t.Errorf("reset+no-settings should not save")
	}
}
