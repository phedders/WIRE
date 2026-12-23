package gui

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"wire/internal/extras"
	"wire/internal/gitstore"
	"wire/internal/layout"
	"wire/internal/model"
)

func extrasTestData() []extras.Data {
	long := strings.Builder{}
	for i := 0; i < 80; i++ {
		long.WriteString("line ")
		long.WriteString(strings.Repeat("x", 20))
		long.WriteString("\n")
	}
	return []extras.Data{
		{Entry: extras.Entry{ID: "cmd-json", Command: `printf '{"ok":true}'`, Source: "checks.txt", Line: 1, ExitCode: 0, Format: "json", DurationMS: 5, Bytes: 11}, Content: `{"ok":true,"ports":[80,443]}`},
		{Entry: extras.Entry{ID: "cmd-md", Command: `printf '# Demo report'`, Source: "checks.txt", Line: 2, ExitCode: 0, Format: "markdown", Bytes: 40}, Content: "# Demo report\n\nThis is **markdown** with `code` and [link](https://example.com).\n\n- item one\n- item two\n\n```sh\necho hi\n```"},
		{Entry: extras.Entry{ID: "cmd-yaml", Command: "printf yaml", Source: "checks.txt", Line: 3, ExitCode: 0, Format: "yaml"}, Content: "name: demo\nitems:\n  - one\n  - two\n"},
		{Entry: extras.Entry{ID: "cmd-toml", Command: "printf toml", Source: "checks.txt", Line: 4, ExitCode: 0, Format: "toml"}, Content: "[service]\nname = \"demo\"\nenabled = true\n"},
		{Entry: extras.Entry{ID: "cmd-text", Command: "printf text", Source: "checks.txt", Line: 5, ExitCode: 0, Format: "text"}, Content: long.String()},
		{Entry: extras.Entry{ID: "cmd-fail", Command: "false", Source: "checks.txt", Line: 6, ExitCode: 2, Error: "exit status 2", Stderr: "something failed\n", Format: "text"}, Content: ""},
	}
}

func extrasTestGraph() *model.Graph {
	g := model.New()
	g.Hostname = "extras-test"
	g.AddNode(&model.Node{ID: "mnt:1", Kind: "mount", Group: model.GroupFilesystem, Label: "/"})
	g.Finalize()
	return g
}

func TestGUIExtrasViewerFormatsAndNavigation(t *testing.T) {
	g := extrasTestGraph()
	layout.AssignRanks(g)
	data := extrasTestData()
	u, err := NewUI(g, Options{Width: 1440, Height: 900, extrasData: data})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	// Line builders for every format.
	jsonLines := u.buildExtraLines(data[0], "json", 700)
	if got := joinExtraLines(jsonLines); !strings.Contains(got, `"ok": true`) || !strings.Contains(got, `"ports": [`) {
		t.Errorf("JSON viewer lines =\n%s", got)
	}
	mdLines := u.buildExtraLines(data[1], "markdown", 700)
	mdText := joinExtraLines(mdLines)
	for _, want := range []string{"Demo report", "markdown", "link (https://example.com)", "• item one", "echo hi"} {
		if !strings.Contains(mdText, want) {
			t.Errorf("Markdown viewer missing %q:\n%s", want, mdText)
		}
	}
	if strings.Contains(mdText, "**") || strings.Contains(mdText, "```") {
		t.Errorf("Markdown viewer left raw markers:\n%s", mdText)
	}
	if got := joinExtraLines(u.buildExtraLines(data[2], "yaml", 700)); !strings.Contains(got, "name: demo") || !strings.Contains(got, "- one") {
		t.Errorf("YAML viewer lines =\n%s", got)
	}
	if got := joinExtraLines(u.buildExtraLines(data[3], "toml", 700)); !strings.Contains(got, "[service]") || !strings.Contains(got, `name = "demo"`) {
		t.Errorf("TOML viewer lines =\n%s", got)
	}
	if got := joinExtraLines(u.buildExtraLines(data[0], "text", 700)); !strings.Contains(got, `{"ok":true,"ports":[80,443]}`) {
		t.Errorf("Text viewer lines =\n%s", got)
	}
	if got := joinExtraLines(u.buildExtraLines(data[5], "text", 700)); !strings.Contains(got, "something failed") {
		t.Errorf("error command viewer should show stderr, got:\n%s", got)
	}

	_ = u.Render()
	headerData := false
	for _, h := range u.hits {
		if h.action == actExtrasOpen {
			headerData = true
		}
	}
	if !headerData {
		t.Fatal("Data header button missing when extras are present")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "x"})
	if !u.extrasOpen {
		t.Fatal("x did not open extras viewer")
	}
	_ = u.Render()
	items, fmts := 0, 0
	for _, h := range u.hits {
		switch h.action {
		case actExtrasItem:
			items++
		case actExtrasFormat:
			fmts++
		}
	}
	if items != len(data) || fmts != len(extraFormatOptions) {
		t.Errorf("viewer hit regions: items=%d formats=%d", items, fmts)
	}
	if len(u.extrasLines) == 0 {
		t.Errorf("viewer did not build content lines")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "down"})
	if u.extrasSel != 1 || u.extrasFormat != "" {
		t.Errorf("Down: sel=%d format=%q", u.extrasSel, u.extrasFormat)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "t"})
	if u.extrasFormat != "text" {
		t.Errorf("t from Auto -> %q, want text", u.extrasFormat)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "t"})
	if u.extrasFormat != "markdown" {
		t.Errorf("t -> %q, want markdown", u.extrasFormat)
	}
	// Scroll the long text item; End jumps to the last visible section.
	u.HandleEvent(Event{Type: EvKey, Key: "down"})
	u.HandleEvent(Event{Type: EvKey, Key: "down"})
	u.HandleEvent(Event{Type: EvKey, Key: "down"})
	if u.extrasSel != 4 {
		t.Fatalf("expected long text item selected, got %d", u.extrasSel)
	}
	_ = u.Render()
	before := u.extrasScroll
	u.HandleEvent(Event{Type: EvKey, Key: "pagedown"})
	_ = u.Render()
	if u.extrasScroll <= before {
		t.Errorf("pagedown did not scroll: before=%d after=%d", before, u.extrasScroll)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "end"})
	_ = u.Render()
	if u.extrasScroll == 0 {
		t.Errorf("End did not scroll to bottom")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "home"})
	if u.extrasScroll != 0 {
		t.Errorf("Home did not scroll to top")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "escape"})
	if u.extrasOpen || !strings.Contains(u.status, "closed") {
		t.Errorf("Esc did not close extras viewer: open=%v status=%q", u.extrasOpen, u.status)
	}
}

func joinExtraLines(lines []extraLine) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.text)
		b.WriteByte('\n')
	}
	return b.String()
}

func TestGUIExtrasLoadedFromGitHistory(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available")
	}
	repo := filepath.Join(t.TempDir(), "history")
	r1, err := gitstore.WriteSnapshot(repo, extrasTestGraph(), gitstore.WriteOptions{
		Message: "with extras",
		Extras:  []extras.Data{{Entry: extras.Entry{ID: "checks-1", Command: "echo hello", ExitCode: 0, Format: "text"}, Content: "hello\n"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	r2, err := gitstore.WriteSnapshot(repo, extrasTestGraph(), gitstore.WriteOptions{Message: "without extras"})
	if err != nil {
		t.Fatal(err)
	}
	commits, err := gitstore.ListCommits(repo)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := gitstore.Load(repo, r2.Commit)
	if err != nil {
		t.Fatal(err)
	}
	layout.AssignRanks(loaded.Graph)
	u, err := NewUI(loaded.Graph, Options{
		Width: 1440, Height: 900, GitRepo: repo, GitCommit: r2.Commit,
		gitCommits: commits, gitCurrentCommit: r2.Commit, extrasData: loaded.Extras,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(u.extras) != 0 {
		t.Fatalf("latest commit should have no extras, got %d", len(u.extras))
	}
	u.loadHistoryCommit(r1.Commit)
	if len(u.extras) != 1 || u.extras[0].Content != "hello\n" {
		t.Fatalf("loading older commit extras = %+v", u.extras)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "x"})
	if !u.extrasOpen {
		t.Fatal("extras viewer did not open after loading commit with extras")
	}
	u.loadHistoryCommit(r2.Commit)
	if len(u.extras) != 0 || u.extrasOpen {
		t.Errorf("loading commit without extras should clear/close viewer: extras=%d open=%v", len(u.extras), u.extrasOpen)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "x"})
	if u.extrasOpen || !strings.Contains(u.status, "No extra command data") {
		t.Errorf("x with no extras: open=%v status=%q", u.extrasOpen, u.status)
	}
}
