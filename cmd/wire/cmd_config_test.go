package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"wire/internal/gitstore"
)

func writeGitConfig(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCmdGitConfigDefaultsAndPrecedence(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available")
	}
	cfgRoot := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgRoot)
	dir := t.TempDir()

	// No config: volatile runtime subsystems are omitted by default.
	repoDefault := filepath.Join(dir, "default")
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", repoDefault}); code != 0 {
		t.Fatalf("default git snapshot exit = %d", code)
	}
	loaded, err := gitstore.Load(repoDefault, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := loaded.Manifest.Excluded, []string{"processes", "openfiles", "sockets"}; !reflect.DeepEqual(got, want) {
		t.Errorf("default excluded = %v, want %v", got, want)
	}
	if loaded.Manifest.Summary.ByGroup["processes"] != 0 || loaded.Manifest.Summary.ByGroup["openfiles"] != 0 || loaded.Manifest.Summary.ByGroup["sockets"] != 0 {
		t.Errorf("default excluded groups present in summary: %+v", loaded.Manifest.Summary.ByGroup)
	}

	// Global config augments the built-in defaults.
	globalCfg := filepath.Join(cfgRoot, "wire", "git.json")
	writeGitConfig(t, globalCfg, `{"exclude":["services"]}`)
	repoGlobal := filepath.Join(dir, "global")
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", repoGlobal}); code != 0 {
		t.Fatalf("global-config git snapshot exit = %d", code)
	}
	loaded, err = gitstore.Load(repoGlobal, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	wantGlobal := []string{"services", "processes", "openfiles", "sockets"}
	if !reflect.DeepEqual(loaded.Manifest.Excluded, wantGlobal) {
		t.Errorf("global-config excluded = %v, want %v", loaded.Manifest.Excluded, wantGlobal)
	}

	// Repository config is read from the history repo, merged over global
	// config, applied to snapshots, and preserved in later commits.
	repoLocal := filepath.Join(dir, "local")
	if err := os.MkdirAll(repoLocal, 0o755); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repoLocal}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if out, err := exec.Command("git", "init", "-q", "-b", "main", repoLocal).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	writeGitConfig(t, filepath.Join(repoLocal, gitstore.ConfigFile), `{"include":["storage","processes","network"],"exclude":["network"]}`)
	git("add", gitstore.ConfigFile)
	git("commit", "-q", "-m", "repo git config")
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", repoLocal}); code != 0 {
		t.Fatalf("repo-config git snapshot exit = %d", code)
	}
	loaded, err = gitstore.Load(repoLocal, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range loaded.Graph.Nodes {
		if n.Group != "storage" && n.Group != "processes" {
			t.Fatalf("repo include/exclude leaked %s node %s", n.Group, n.ID)
		}
	}
	for _, ex := range loaded.Manifest.Excluded {
		if ex == "storage" || ex == "processes" {
			t.Errorf("include whitelist should keep storage/processes and supersede defaults: %v", loaded.Manifest.Excluded)
		}
		if ex == "network" {
			// network is explicitly excluded by the repo config.
			continue
		}
	}
	if out, err := exec.Command("git", "-C", repoLocal, "ls-tree", "-r", "--name-only", "HEAD").CombinedOutput(); err != nil || !strings.Contains(string(out), gitstore.ConfigFile) {
		t.Errorf("repo config not preserved in snapshot commit: %v\n%s", err, out)
	}
	// A second snapshot still reads and preserves the committed config.
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", repoLocal}); code != 0 {
		t.Fatalf("second repo-config snapshot exit = %d", code)
	}
	if out, err := exec.Command("git", "-C", repoLocal, "ls-tree", "-r", "--name-only", "HEAD").CombinedOutput(); err != nil || !strings.Contains(string(out), gitstore.ConfigFile) {
		t.Errorf("repo config lost from second snapshot commit: %v\n%s", err, out)
	}

	// CLI --git-exclude overrides config (empty value disables exclusions).
	repoCLI := filepath.Join(dir, "cli")
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", repoCLI, "--git-exclude", ""}); code != 0 {
		t.Fatalf("empty --git-exclude override exit = %d", code)
	}
	loaded, err = gitstore.Load(repoCLI, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Manifest.Excluded) != 0 {
		t.Errorf("empty --git-exclude should disable exclusions, got %v", loaded.Manifest.Excluded)
	}

	// Malformed config is a usage/config error.
	writeGitConfig(t, globalCfg, `{"exclude":["not-a-group"]}`)
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", filepath.Join(dir, "badconfig")}); code != 2 {
		t.Errorf("invalid config exit = %d, want 2", code)
	}
}
