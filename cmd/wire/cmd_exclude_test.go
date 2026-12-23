package main

import (
	"os/exec"
	"path/filepath"
	"testing"

	"wire/internal/gitstore"
)

func TestCmdGitExclude(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available")
	}
	dir := t.TempDir()
	repo := filepath.Join(dir, "history")
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", repo, "--git-exclude", "processes,services"}); code != 0 {
		t.Fatalf("git format --git-exclude exit = %d", code)
	}
	loaded, err := gitstore.Load(repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Manifest.Excluded) != 2 || loaded.Manifest.Excluded[0] != "services" || loaded.Manifest.Excluded[1] != "processes" {
		t.Errorf("manifest excluded = %v", loaded.Manifest.Excluded)
	}
	for _, n := range loaded.Graph.Nodes {
		if n.Group == "processes" || n.Group == "services" {
			t.Fatalf("excluded node present: %s (%s)", n.ID, n.Group)
		}
	}
	if loaded.Manifest.Summary.ByGroup["processes"] != 0 || loaded.Manifest.Summary.ByGroup["services"] != 0 {
		t.Errorf("excluded groups still in summary: %+v", loaded.Manifest.Summary.ByGroup)
	}

	repo2 := filepath.Join(dir, "history2")
	if code := run([]string{"export", "--no-commands", "--formats", "git", "--dir", repo2, "--git-exclude", "procs,naming"}); code != 0 {
		t.Fatalf("export git --git-exclude exit = %d", code)
	}
	loaded2, err := gitstore.Load(repo2, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded2.Manifest.Excluded) != 2 || loaded2.Manifest.Excluded[0] != "processes" || loaded2.Manifest.Excluded[1] != "naming" {
		t.Errorf("export excluded = %v", loaded2.Manifest.Excluded)
	}
	if loaded2.Manifest.Summary.ByGroup["processes"] != 0 || loaded2.Manifest.Summary.ByGroup["naming"] != 0 {
		t.Errorf("export summary still has excluded groups: %+v", loaded2.Manifest.Summary.ByGroup)
	}

	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", filepath.Join(dir, "bad"), "--git-exclude", "bogus"}); code != 2 {
		t.Errorf("invalid --git-exclude exit = %d, want 2", code)
	}
	if code := run([]string{"--no-commands", "--format", "json", "--git-exclude", "processes"}); code != 2 {
		t.Errorf("--git-exclude with non-git format exit = %d, want 2", code)
	}
	if code := run([]string{"export", "--no-commands", "--formats", "json", "--dir", filepath.Join(dir, "out"), "--git-exclude", "processes"}); code != 2 {
		t.Errorf("export --git-exclude with non-git format exit = %d, want 2", code)
	}
}
