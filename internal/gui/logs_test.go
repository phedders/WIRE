package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func guiLogsGraph() *model.Graph {
	g := model.New()
	g.Hostname = "logs-test"
	g.AddNode(&model.Node{ID: "unit:demo.service", Kind: "service", Group: model.GroupServices, Label: "demo.service",
		Attrs: map[string]string{"unit": "demo.service", "exec_start": "/usr/sbin/demod -D"}})
	g.AddNode(&model.Node{ID: "unit:demo.socket", Kind: "socket", Group: model.GroupServices, Label: "demo.socket",
		Attrs: map[string]string{"unit": "demo.socket"}})
	g.AddNode(&model.Node{ID: "blk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda"})
	g.Finalize()
	layout.AssignRanks(g)
	return g
}

func setupGUILogsEnv(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("echo \"args: $*\"\n")
	for i := 0; i < 80; i++ {
		b.WriteString("echo \"journal line ")
		b.WriteString(strings.Repeat("x", 32))
		b.WriteString("\"\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "journalctl"), []byte(b.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	syslog := filepath.Join(dir, "syslog")
	if err := os.WriteFile(syslog, []byte("May 10 host demod[1]: gui syslog line\nMay 10 host other: no match\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("WIRE_SYSLOG_PATH", syslog)
}

func TestGUILogPagerJournalSyslog(t *testing.T) {
	setupGUILogsEnv(t)
	g := guiLogsGraph()
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	if !u.selectNode("unit:demo.service", false, false) {
		t.Fatal("select service failed")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "J"})
	if !u.logOpen || !strings.Contains(u.logView.Title, "Journal") {
		t.Fatalf("J did not open journal: open=%v title=%q status=%q", u.logOpen, u.logView.Title, u.status)
	}
	if !strings.Contains(u.logView.Content, "--unit demo.service") {
		t.Errorf("journal content = %q", u.logView.Content)
	}
	_ = u.Render()
	if len(u.logLines) == 0 || u.logVisible <= 0 {
		t.Errorf("log lines not rendered: lines=%d visible=%d", len(u.logLines), u.logVisible)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "pagedown"})
	if u.logScroll == 0 {
		t.Errorf("pagedown did not scroll log pager")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "home"})
	if u.logScroll != 0 {
		t.Errorf("Home did not reset scroll")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "S"})
	if !u.logOpen || !strings.Contains(u.logView.Title, "Syslog") {
		t.Fatalf("S did not switch to syslog: title=%q", u.logView.Title)
	}
	if !strings.Contains(u.logView.Content, "gui syslog line") || strings.Contains(u.logView.Content, "no match") {
		t.Errorf("syslog content = %q", u.logView.Content)
	}
	_ = u.Render()
	foundClose := false
	for _, h := range u.hits {
		if h.action == actLogClose {
			foundClose = true
		}
	}
	if !foundClose {
		t.Errorf("log modal close hit region missing")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "escape"})
	if u.logOpen {
		t.Errorf("Esc should close log pager")
	}

	// Non-service/socket nodes are rejected; socket units work.
	u.selectNode("blk:sda", false, false)
	u.HandleEvent(Event{Type: EvKey, Key: "J"})
	if u.logOpen || !strings.Contains(u.status, "service or socket") {
		t.Errorf("disk J: open=%v status=%q", u.logOpen, u.status)
	}
	u.selectNode("unit:demo.socket", false, false)
	u.HandleEvent(Event{Type: EvKey, Key: "S"})
	if !u.logOpen || !strings.Contains(u.logView.Content, "gui syslog line") {
		t.Errorf("socket S: open=%v content=%q", u.logOpen, u.logView.Content)
	}
}

func TestGUILogHeaderButtonsAndShiftKeys(t *testing.T) {
	setupGUILogsEnv(t)
	g := guiLogsGraph()
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	u.selectNode("unit:demo.service", false, false)

	journalHit := contextHit(t, u, actLogOpen, "journal")
	if tip := u.defaultTooltip(journalHit); tip.title == "" || !strings.Contains(tip.body, "J") {
		t.Errorf("journal button tooltip = %+v", tip)
	}
	clickRect(u, journalHit.r)
	if !u.logOpen || !strings.Contains(u.logView.Title, "Journal") || !strings.Contains(u.logView.Content, "--unit demo.service") {
		t.Fatalf("Journal header button: open=%v title=%q status=%q", u.logOpen, u.logView.Title, u.status)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "escape"})

	syslogHit := contextHit(t, u, actLogOpen, "syslog")
	clickRect(u, syslogHit.r)
	if !u.logOpen || !strings.Contains(u.logView.Title, "Syslog") || !strings.Contains(u.logView.Content, "gui syslog line") {
		t.Fatalf("Syslog header button: open=%v title=%q content=%q", u.logOpen, u.logView.Title, u.logView.Content)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "escape"})

	// Shifted letter events from Wayland/X11 (lowercase Key + uppercase Runes).
	u.HandleEvent(Event{Type: EvKey, Key: "j", Runes: "J"})
	if !u.logOpen || !strings.Contains(u.logView.Title, "Journal") {
		t.Fatalf("Shift+J did not open journal: open=%v title=%q", u.logOpen, u.logView.Title)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "s", Runes: "S"})
	if !u.logOpen || !strings.Contains(u.logView.Title, "Syslog") {
		t.Fatalf("Shift+S did not switch to syslog: open=%v title=%q", u.logOpen, u.logView.Title)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "escape"})

	// Non-target selection: buttons remain present and explain why logs are unavailable.
	u.selectNode("blk:sda", false, false)
	_ = u.Render()
	hit := contextHit(t, u, actLogOpen, "journal")
	if tip := u.defaultTooltip(hit); !strings.Contains(tip.body, "service or socket") {
		t.Errorf("non-target journal tooltip = %+v", tip)
	}
	clickRect(u, hit.r)
	if u.logOpen || !strings.Contains(u.status, "service or socket") {
		t.Errorf("non-target Journal click: open=%v status=%q", u.logOpen, u.status)
	}
}
