package tui

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"

	"wire/internal/model"
)

func guiDebugf(format string, args ...any) {
	if os.Getenv("WIRE_DEBUG") == "1" {
		log.Printf("[wire tui] "+format, args...)
	}
}

// tuiSettings is the persistent TUI preference file. Temporary focus modes
// (Linked, isolation, subsystem zoom, search) and host-specific selection are
// intentionally not stored.
type tuiSettings struct {
	Version         int    `json:"version"`
	TabIndex        int    `json:"tab_index"`
	NoAliases       bool   `json:"no_aliases"`
	Flow            string `json:"flow"`
	FlipModuleChain bool   `json:"flip_module_chain"`
}

const tuiSettingsVersion = 1

// tuiSettingsPath returns the per-user TUI settings path
// ($XDG_CONFIG_HOME/wire/tui.json on Linux, or the platform equivalent of
// os.UserConfigDir).
func tuiSettingsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "wire", "tui.json"), nil
}

func sanitizeTUISettings(s tuiSettings) tuiSettings {
	s.Version = tuiSettingsVersion
	if s.TabIndex < 0 || s.TabIndex >= len(tabs) {
		s.TabIndex = 0
	}
	switch s.Flow {
	case model.FlowAll, model.FlowData, model.FlowInfo:
	default:
		s.Flow = ""
	}
	return s
}

func loadTUISettings(path string) (tuiSettings, bool) {
	if path == "" {
		var err error
		path, err = tuiSettingsPath()
		if err != nil {
			return tuiSettings{}, false
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return tuiSettings{}, false
	}
	var s tuiSettings
	if err := json.Unmarshal(b, &s); err != nil {
		guiDebugf("ignoring malformed TUI settings %s: %v", path, err)
		return tuiSettings{}, false
	}
	return sanitizeTUISettings(s), true
}

func writeTUISettingsFile(path string, s tuiSettings) error {
	s = sanitizeTUISettings(s)
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tui.json.*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// applyTUISettings loads persistent preferences into startup options before
// collection (driver priority affects edge construction). It is a no-op when
// the user passed --no-settings.
func applyTUISettings(opts Options) Options {
	path, err := tuiSettingsPath()
	if err != nil {
		return opts
	}
	if opts.ResetSettings {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			guiDebugf("could not remove TUI settings %s: %v", path, err)
		}
		if !opts.NoSettings {
			opts.settingsPath = path
			opts.saveSettings = true
			opts.firstUse = true
		}
		return opts
	}
	if opts.NoSettings {
		return opts
	}
	opts.settingsPath = path
	opts.saveSettings = true
	if _, statErr := os.Stat(path); os.IsNotExist(statErr) {
		opts.firstUse = true
	}
	if saved, ok := loadTUISettings(path); ok {
		opts.restoredSettings = true
		opts.InitialTab = saved.TabIndex
		opts.hasInitialTab = true
		if saved.NoAliases {
			opts.InitialNoAliases = true
		}
		if saved.Flow != "" {
			opts.InitialFlow = saved.Flow
		}
		if saved.FlipModuleChain {
			opts.FlipModuleChain = true
		}
	}
	return opts
}

func (m *tuiModel) currentSettings() tuiSettings {
	return tuiSettings{
		Version:         tuiSettingsVersion,
		TabIndex:        m.tabIndex,
		NoAliases:       !m.showAliases,
		Flow:            m.flow,
		FlipModuleChain: m.flipModules,
	}
}

func (m *tuiModel) persistSettings() {
	if !m.saveSettings || m.settingsPath == "" {
		return
	}
	if err := writeTUISettingsFile(m.settingsPath, m.currentSettings()); err != nil {
		guiDebugf("could not save TUI settings %s: %v", m.settingsPath, err)
	}
}
