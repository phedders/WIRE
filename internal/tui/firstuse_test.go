package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestTUIFirstUseHelpOnMissingSettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	opts := applyTUISettings(Options{})
	if !opts.firstUse {
		t.Fatalf("missing TUI settings should set firstUse: %+v", opts)
	}
	// Existing valid settings suppress first-use.
	if err := os.MkdirAll(filepath.Join(dir, "wire"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeTUISettingsFile(filepath.Join(dir, "wire", "tui.json"), tuiSettings{}); err != nil {
		t.Fatal(err)
	}
	if opts2 := applyTUISettings(Options{}); opts2.firstUse {
		t.Errorf("existing TUI settings should not set firstUse")
	}
	// Reset removes the file and re-enters first use.
	if opts3 := applyTUISettings(Options{ResetSettings: true}); !opts3.firstUse {
		t.Errorf("reset settings should set firstUse")
	}
}

func TestTUIFirstUseHelpOverlay(t *testing.T) {
	g := filterTestGraph()
	m := newTestTUIModel(g)
	m.width, m.height = 130, 34
	m.mode = "help"
	m.firstUseHelp = true
	view := m.View()
	for _, want := range []string{"FIRST USE", "View selector", "Filters", "jump to any view", "whitelist", "J journal", "S syslog"} {
		if !strings.Contains(view, want) {
			t.Errorf("first-use TUI help missing %q:\n%s", want, view)
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.mode != "normal" || m.firstUseHelp {
		t.Errorf("closing first-use help: mode=%q firstUseHelp=%v", m.mode, m.firstUseHelp)
	}
	// Reopening with ? shows regular help, not first-use.
	m.Update(keyRune('?'))
	if m.mode != "help" || m.firstUseHelp || strings.Contains(m.View(), "FIRST USE — quick tour") {
		t.Errorf("reopened help should be regular help: mode=%q firstUse=%v", m.mode, m.firstUseHelp)
	}
}
