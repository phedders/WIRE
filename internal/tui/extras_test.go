package tui

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"wire/internal/extras"
	"wire/internal/gitstore"
)

func tuiExtrasData() []extras.Data {
	long := strings.Builder{}
	for i := 0; i < 60; i++ {
		long.WriteString("line ")
		long.WriteString(strings.Repeat("y", 30))
		long.WriteString("\n")
	}
	return []extras.Data{
		{Entry: extras.Entry{ID: "json-1", Command: "cat data.json", Source: "checks.txt", Line: 1, Format: "json", ExitCode: 0, DurationMS: 4, Bytes: 30}, Content: `{"ok":true,"ports":[80,443]}`},
		{Entry: extras.Entry{ID: "md-1", Command: "cat report.md", Source: "checks.txt", Line: 2, Format: "markdown"}, Content: "# Demo report\n\nThis is **markdown** with `code` and [link](https://example.com).\n\n- item one\n- item two\n\n```sh\necho hi\n```"},
		{Entry: extras.Entry{ID: "yaml-1", Command: "printf yaml", Format: "yaml"}, Content: "name: demo\nitems:\n  - one\n"},
		{Entry: extras.Entry{ID: "toml-1", Command: "printf toml", Format: "toml"}, Content: "[service]\nname = \"demo\"\n"},
		{Entry: extras.Entry{ID: "txt-1", Command: "long output", Format: "text"}, Content: long.String()},
		{Entry: extras.Entry{ID: "fail-1", Command: "false", ExitCode: 2, Error: "exit status 2", Stderr: "something failed\n", Format: "text"}, Content: ""},
	}
}

func makeTUIExtrasRepo(t *testing.T) (repo, withExtras, withoutExtras string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available")
	}
	repo = filepath.Join(t.TempDir(), "history")
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	r1, err := gitstore.WriteSnapshot(repo, historyTestGraph("olddisk", base), gitstore.WriteOptions{
		Message: "with extras", Extras: tuiExtrasData(),
	})
	if err != nil {
		t.Fatal(err)
	}
	r2, err := gitstore.WriteSnapshot(repo, historyTestGraph("newdisk", base.Add(24*time.Hour)), gitstore.WriteOptions{Message: "without extras"})
	if err != nil {
		t.Fatal(err)
	}
	return repo, r1.Commit, r2.Commit
}

func modelFromGit(t *testing.T, repo, commit string) *tuiModel {
	t.Helper()
	g, commits, current, data, _, err := loadTUIInput(Options{GitRepo: repo, GitCommit: commit})
	if err != nil {
		t.Fatal(err)
	}
	m := newTUIModel(g, Options{}, 0)
	m.gitRepo = repo
	m.gitCommit = current
	m.historyCommits = commits
	m.extras = data
	return m
}

func TestTUIExtrasLoadingAndViewer(t *testing.T) {
	repo, withExtras, withoutExtras := makeTUIExtrasRepo(t)
	m := modelFromGit(t, repo, withExtras)
	if len(m.extras) != len(tuiExtrasData()) {
		t.Fatalf("loaded extras = %d", len(m.extras))
	}
	// Format renderers.
	data := tuiExtrasData()
	if got := strings.Join(m.buildExtraContentLines(data[0], "json", 70), "\n"); !strings.Contains(got, `"ok": true`) || !strings.Contains(got, `"ports"`) {
		t.Errorf("JSON TUI lines:\n%s", got)
	}
	md := strings.Join(m.buildExtraContentLines(data[1], "markdown", 70), "\n")
	for _, want := range []string{"Demo report", "markdown", "link (https://example.com)", "• item one", "echo hi"} {
		if !strings.Contains(md, want) {
			t.Errorf("Markdown TUI lines missing %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "**") || strings.Contains(md, "```") {
		t.Errorf("Markdown TUI left raw markers:\n%s", md)
	}
	if got := strings.Join(m.buildExtraContentLines(data[2], "yaml", 70), "\n"); !strings.Contains(got, "name: demo") {
		t.Errorf("YAML TUI lines:\n%s", got)
	}
	if got := strings.Join(m.buildExtraContentLines(data[3], "toml", 70), "\n"); !strings.Contains(got, "[service]") {
		t.Errorf("TOML TUI lines:\n%s", got)
	}
	if got := strings.Join(m.buildExtraContentLines(data[5], "text", 70), "\n"); !strings.Contains(got, "something failed") {
		t.Errorf("error output viewer should show stderr:\n%s", got)
	}

	// x opens the viewer; down chooses the Markdown item; t cycles formats.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	if m.mode != "extras" {
		t.Fatalf("x did not open extras viewer: mode=%q", m.mode)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.extrasSel != 1 || m.extrasFormat != "" {
		t.Errorf("down: sel=%d format=%q", m.extrasSel, m.extrasFormat)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	if m.extrasFormat != "text" {
		t.Errorf("t from Auto -> %q", m.extrasFormat)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	if m.extrasFormat != "markdown" {
		t.Errorf("t -> %q", m.extrasFormat)
	}
	m.width, m.height = 160, 45
	view := m.View()
	if !strings.Contains(view, "Extra command data") || !strings.Contains(view, "Demo report") {
		t.Errorf("extras View missing content:\n%s", view[:minInt(len(view), 1200)])
	}
	// Select long text item and scroll.
	m.moveExtraSel(3)
	if m.extrasSel != 4 {
		t.Fatalf("long text item sel=%d", m.extrasSel)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if m.extrasScroll == 0 {
		// The first View may not have computed lines/visible yet; render then page.
		_ = m.View()
		m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	}
	if m.extrasScroll == 0 {
		t.Errorf("PgDown did not scroll extra content")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	if m.extrasScroll == 0 {
		t.Errorf("End did not jump to bottom")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyHome})
	if m.extrasScroll != 0 {
		t.Errorf("Home did not scroll to top")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.mode != "normal" || !strings.Contains(m.status, "closed") {
		t.Errorf("Esc did not close extras: mode=%q status=%q", m.mode, m.status)
	}

	// Loading a commit without extras clears the data; x explains.
	m.loadHistoryCommitHash(withoutExtras)
	if len(m.extras) != 0 || m.mode != "normal" {
		t.Errorf("after loading commit without extras: extras=%d mode=%q", len(m.extras), m.mode)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	if m.mode != "normal" || !strings.Contains(m.status, "No extra command data") {
		t.Errorf("x without extras: mode=%q status=%q", m.mode, m.status)
	}
	// Going back to the commit with extras restores them.
	m.loadHistoryCommitHash(withExtras)
	if len(m.extras) != len(tuiExtrasData()) {
		t.Errorf("reloaded extras = %d", len(m.extras))
	}
}
