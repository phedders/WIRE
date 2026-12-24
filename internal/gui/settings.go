package gui

import (
	"encoding/json"
	"os"
	"path/filepath"

	"wire/internal/model"
)

// guiSettings is the persistent GUI preference file. Host-specific state
// (selection, zoom/pan, window size) is intentionally not stored.
type guiSettings struct {
	Version         int             `json:"version"`
	Groups          map[string]bool `json:"groups"`
	Flow            string          `json:"flow"`
	Spacing         float64         `json:"spacing"`
	FlipModuleChain bool            `json:"flip_module_chain"`
	WindowWidth     int             `json:"window_width,omitempty"`
	WindowHeight    int             `json:"window_height,omitempty"`
}

const settingsVersion = 1

// guiSettingsPath returns the per-user settings path
// ($XDG_CONFIG_HOME/wire/gui.json on Linux, or the platform equivalent of
// os.UserConfigDir).
func guiSettingsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "wire", "gui.json"), nil
}

func sanitizeSettings(s guiSettings) guiSettings {
	s.Version = settingsVersion
	if len(s.Groups) > 0 {
		clean := map[string]bool{}
		for _, grp := range model.GroupOrder {
			if v, ok := s.Groups[grp]; ok {
				clean[grp] = v
			}
		}
		if len(clean) > 0 {
			s.Groups = clean
		} else {
			s.Groups = nil
		}
	} else {
		s.Groups = nil
	}
	switch s.Flow {
	case model.FlowAll, model.FlowData, model.FlowInfo:
	default:
		s.Flow = ""
	}
	if s.Spacing > 0 {
		s.Spacing = clampSpacing(s.Spacing)
	}
	if s.WindowWidth < 320 {
		s.WindowWidth = 0
	}
	if s.WindowHeight < 240 {
		s.WindowHeight = 0
	}
	return s
}

// loadSettings reads the settings file. Missing, unreadable or malformed files
// are ignored (ok=false); preferences are never required for the GUI to start.
func loadSettings(path string) (guiSettings, bool) {
	if path == "" {
		var err error
		path, err = guiSettingsPath()
		if err != nil {
			return guiSettings{}, false
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return guiSettings{}, false
	}
	var s guiSettings
	if err := json.Unmarshal(b, &s); err != nil {
		guiDebug("ignoring malformed settings %s: %v", path, err)
		return guiSettings{}, false
	}
	return sanitizeSettings(s), true
}

// writeSettingsFile writes settings atomically (temp file + rename) creating
// the config directory if needed.
func writeSettingsFile(path string, s guiSettings) error {
	s = sanitizeSettings(s)
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".gui.json.*")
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

// applyGUISettings loads persistent preferences into startup options before
// collection (driver priority affects edge construction). Snapshots and
// --no-settings skip it. Explicit --width/--height flags override the saved
// window size.
func applyGUISettings(opts Options) Options {
	if opts.SnapshotPath != "" {
		return opts
	}
	path, err := guiSettingsPath()
	if err != nil {
		return opts
	}
	if opts.ResetSettings {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			guiDebug("could not remove settings %s: %v", path, err)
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
	saved, ok := loadSettings(path)
	if !ok {
		return opts
	}
	opts.restoredSettings = true
	if len(saved.Groups) > 0 {
		opts.InitialGroups = saved.Groups
	}
	if saved.Flow != "" {
		opts.InitialFlow = saved.Flow
	}
	if saved.Spacing > 0 {
		opts.InitialSpacing = saved.Spacing
	}
	if saved.FlipModuleChain {
		opts.FlipModuleChain = true
	}
	if saved.WindowWidth >= 320 && !opts.WidthSet {
		opts.Width = saved.WindowWidth
	}
	if saved.WindowHeight >= 240 && !opts.HeightSet {
		opts.Height = saved.WindowHeight
	}
	return opts
}

func (u *UI) currentSettings() guiSettings {
	groups := make(map[string]bool, len(model.GroupOrder))
	for _, grp := range model.GroupOrder {
		groups[grp] = u.groups[grp]
	}
	return guiSettings{
		Version:         settingsVersion,
		Groups:          groups,
		Flow:            u.flow,
		Spacing:         u.spacing,
		FlipModuleChain: u.flipModules,
		WindowWidth:     u.width,
		WindowHeight:    u.height,
	}
}

func (u *UI) persistSettings() {
	if !u.saveSettings || u.settingsPath == "" {
		return
	}
	if err := writeSettingsFile(u.settingsPath, u.currentSettings()); err != nil {
		guiDebug("could not save settings %s: %v", u.settingsPath, err)
	}
}
