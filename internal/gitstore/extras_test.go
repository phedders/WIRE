package gitstore

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wire/internal/extras"
)

func TestExtrasRoundTripAndRemoval(t *testing.T) {
	requireGit(t)
	repo := filepath.Join(t.TempDir(), "history")
	g := testGraph("1.2.0", time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC))
	extraData := []extras.Data{
		{Entry: extras.Entry{ID: "checks-1", Source: "checks.txt", Line: 1, Command: `printf '{"ok":true}\n'`, ExitCode: 0, Format: "json"}, Content: "{\"ok\":true}\n"},
		{Entry: extras.Entry{ID: "checks-2", Source: "checks.txt", Line: 2, Command: "echo hi", ExitCode: 0}, Content: "hi\n"},
	}
	res, err := WriteSnapshot(repo, g, WriteOptions{Message: "with extras", Extras: extraData})
	if err != nil {
		t.Fatalf("WriteSnapshot: %v", err)
	}
	if res.Extras != 2 {
		t.Errorf("Extras count = %d, want 2", res.Extras)
	}
	for _, rel := range []string{"extras/manifest.json", "extras/checks-1.json", "extras/checks-2.txt"} {
		if _, err := os.Stat(filepath.Join(repo, filepath.FromSlash(rel))); err != nil {
			t.Errorf("worktree missing %s: %v", rel, err)
		}
	}
	if out, err := execGit(repo, "status", "--porcelain"); err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("worktree not clean after extras write: %v %q", err, out)
	}
	loaded, err := Load(repo, "HEAD")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(loaded.Extras) != 2 || loaded.Extras[0].ID != "checks-1" || loaded.Extras[0].Format != "json" ||
		loaded.Extras[0].Content != "{\"ok\":true}\n" || loaded.Extras[0].Command != `printf '{"ok":true}\n'` {
		t.Errorf("loaded extras = %+v", loaded.Extras)
	}
	if loaded.Extras[1].ID != "checks-2" || loaded.Extras[1].Format != "text" || loaded.Extras[1].Content != "hi\n" {
		t.Errorf("loaded text extra = %+v", loaded.Extras[1])
	}
	if loaded.ExtrasManifest.FormatVersion != extras.FormatVersion || len(loaded.ExtrasManifest.Commands) != 2 {
		t.Errorf("extras manifest = %+v", loaded.ExtrasManifest)
	}
	// A later snapshot without extras removes stale extras files from the tree
	// and worktree.
	res2, err := WriteSnapshot(repo, testGraph("1.2.1", time.Now()), WriteOptions{Message: "no extras"})
	if err != nil {
		t.Fatalf("second WriteSnapshot: %v", err)
	}
	if res2.Extras != 0 {
		t.Errorf("second Extras count = %d", res2.Extras)
	}
	if _, err := os.Stat(filepath.Join(repo, "extras", "manifest.json")); !os.IsNotExist(err) {
		t.Errorf("stale extras manifest still exists: %v", err)
	}
	if out, _ := execGit(repo, "ls-tree", "-r", "--name-only", "HEAD"); strings.Contains(out, "extras/") {
		t.Errorf("new commit tree still contains extras:\n%s", out)
	}
	loaded2, err := Load(repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded2.Extras) != 0 {
		t.Errorf("second snapshot extras = %+v", loaded2.Extras)
	}
	// The earlier commit still exposes its extras.
	old, err := Load(repo, res.Commit)
	if err != nil || len(old.Extras) != 2 {
		t.Errorf("old commit extras = %d err=%v", len(old.Extras), err)
	}
	if out, err := execGit(repo, "status", "--porcelain"); err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("worktree not clean after extras removal: %v %q", err, out)
	}
}

func execGit(repo string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}
