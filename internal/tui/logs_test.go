package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"wire/internal/model"
)

func tuiLogsGraph() *model.Graph {
	g := model.New()
	g.AddNode(&model.Node{ID: "unit:demo.service", Kind: "service", Group: model.GroupServices, Label: "demo.service",
		Attrs: map[string]string{"unit": "demo.service", "exec_start": "/usr/sbin/demod -D"}})
	g.AddNode(&model.Node{ID: "unit:demo.socket", Kind: "socket", Group: model.GroupServices, Label: "demo.socket",
		Attrs: map[string]string{"unit": "demo.socket"}})
	g.AddNode(&model.Node{ID: "blk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda"})
	g.Finalize()
	return g
}

func setupTUILogsEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("echo \"args: $*\"\n")
	for i := 0; i < 60; i++ {
		b.WriteString("echo \"journal line ")
		b.WriteString(strings.Repeat("x", 40))
		b.WriteString("\"\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "journalctl"), []byte(b.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	syslog := filepath.Join(dir, "syslog")
	if err := os.WriteFile(syslog, []byte("May 10 host demod[1]: syslog relevant line\nMay 10 host unrelated: no match\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("WIRE_SYSLOG_PATH", syslog)
	return dir
}

func TestTUILogViewersJournalSyslog(t *testing.T) {
	setupTUILogsEnv(t)
	g := tuiLogsGraph()
	m := newTestTUIModel(g)
	m.width, m.height = 120, 24
	m.selected = "unit:demo.service"
	m.rebuildList()

	m.Update(keyRune('J'))
	if m.mode != "logs" {
		t.Fatalf("J should open log viewer, mode=%q status=%q", m.mode, m.status)
	}
	if !strings.Contains(m.logView.Title, "Journal") || !strings.Contains(m.logView.Content, "--unit demo.service") {
		t.Errorf("journal view = %+v", m.logView)
	}
	view := m.View()
	if !strings.Contains(view, "Journal · demo.service") || !strings.Contains(view, "journal line") {
		t.Errorf("journal TUI view missing content:\n%s", view)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if m.logScroll == 0 {
		t.Errorf("PgDown should scroll journal lines")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyHome})
	if m.logScroll != 0 {
		t.Errorf("Home should reset scroll, got %d", m.logScroll)
	}

	m.Update(keyRune('S'))
	if m.mode != "logs" || !strings.Contains(m.logView.Title, "Syslog") {
		t.Fatalf("S should switch to syslog view: mode=%q title=%q", m.mode, m.logView.Title)
	}
	if !strings.Contains(m.logView.Content, "syslog relevant line") || strings.Contains(m.logView.Content, "no match") {
		t.Errorf("syslog content = %q", m.logView.Content)
	}
	view = m.View()
	if !strings.Contains(view, "Syslog · demo.service") {
		t.Errorf("syslog TUI view missing title")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.mode != "normal" {
		t.Errorf("Esc should close log viewer, mode=%q", m.mode)
	}

	// Non-unit nodes do not open the log viewer.
	m.selected = "blk:sda"
	m.mode = "normal"
	m.Update(keyRune('J'))
	if m.mode != "normal" || !strings.Contains(m.status, "service or socket") {
		t.Errorf("disk J: mode=%q status=%q", m.mode, m.status)
	}
	// Socket units are accepted too.
	m.Update(keyRune('S'))
	if m.mode == "logs" || !strings.Contains(m.status, "Syslog scan") {
		t.Errorf("disk S should be rejected: mode=%q status=%q", m.mode, m.status)
	}
	m.mode = "normal"
	m.selected = "unit:demo.socket"
	m.rebuildList()
	m.mode = "normal"
	m.Update(keyRune('S'))
	if m.mode != "logs" || !strings.Contains(m.logView.Content, "syslog relevant line") {
		t.Errorf("socket syslog should open: mode=%q content=%q", m.mode, m.logView.Content)
	}
}
