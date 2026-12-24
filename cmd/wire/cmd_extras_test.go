package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"wire/internal/gitstore"
)

func TestCmdGitExtraCommands(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available")
	}
	dir := t.TempDir()
	list := filepath.Join(dir, "checks.txt")
	if err := os.WriteFile(list, []byte("# checks\nprintf '{\"ok\":true}\\n'\nprintf '# Title\\n\\nBody\\n'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, "history")
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", repo, "--extra-commands", list}); code != 0 {
		t.Fatalf("git format with extras exit = %d", code)
	}
	loaded, err := gitstore.Load(repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Extras) != 2 || loaded.Extras[0].Format != "json" || !strings.Contains(loaded.Extras[0].Content, `"ok":true`) ||
		loaded.Extras[1].Format != "markdown" || !strings.Contains(loaded.Extras[1].Content, "# Title") {
		t.Fatalf("loaded extras = %+v", loaded.Extras)
	}
	if loaded.Extras[0].Command != `printf '{"ok":true}\n'` || loaded.Extras[0].Source != "checks.txt" || loaded.Extras[0].Line != 2 {
		t.Errorf("extra entry metadata = %+v", loaded.Extras[0].Entry)
	}

	// Directory of command lists through wire export --formats git.
	cmdDir := filepath.Join(dir, "checks.d")
	if err := os.MkdirAll(cmdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cmdDir, "a.txt"), []byte("echo hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo2 := filepath.Join(dir, "history2")
	if code := run([]string{"export", "--no-commands", "--formats", "git", "--dir", repo2, "--extra-commands", cmdDir}); code != 0 {
		t.Fatalf("export git with extras exit = %d", code)
	}
	loaded2, err := gitstore.Load(repo2, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded2.Extras) != 1 || loaded2.Extras[0].ID != "echo_hello" || loaded2.Extras[0].Content != "hello\n" {
		t.Errorf("export extras = %+v", loaded2.Extras)
	}

	if code := run([]string{"--format", "json", "--extra-commands", list}); code != 2 {
		t.Errorf("extra commands with non-git format exit = %d, want 2", code)
	}
	if code := run([]string{"--format", "git", "--git-dir", filepath.Join(dir, "bad"), "--extra-commands", filepath.Join(dir, "missing")}); code != 1 {
		t.Errorf("missing command list exit = %d, want 1", code)
	}
}
