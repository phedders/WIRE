package gitstore

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestResolveExclusionsDefaultsAndConfig(t *testing.T) {
	got, err := ResolveExclusions(Config{}, Config{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"processes", "openfiles", "sockets"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("default exclusions = %v, want %v", got, want)
	}

	// Exclude augments defaults when no include whitelist is configured.
	global := Config{Exclude: []string{"services"}, excludeSet: true}
	got, err = ResolveExclusions(global, Config{})
	if err != nil {
		t.Fatal(err)
	}
	want = []string{"services", "processes", "openfiles", "sockets"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("exclude config = %v, want %v", got, want)
	}

	// Explicit include whitelist supersedes default exclusions.
	repo := Config{Include: []string{"storage", "processes", "network"}, includeSet: true}
	got, err = ResolveExclusions(global, repo)
	if err != nil {
		t.Fatal(err)
	}
	// services is not in the include list anyway; exclude always wins.
	for _, present := range []string{"storage", "processes", "network"} {
		for _, ex := range got {
			if ex == present {
				t.Errorf("include group %s unexpectedly excluded in %v", present, got)
			}
		}
	}
	if len(got) != len(modelGroupOrder())-3 {
		t.Errorf("include exclusion count = %d (%v)", len(got), got)
	}

	// Exclude wins over include.
	cfg := Config{Include: []string{"storage", "audio"}, Exclude: []string{"audio"}, includeSet: true, excludeSet: true}
	got, err = ResolveExclusions(Config{}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	hasAudio, hasStorage := false, false
	for _, grp := range got {
		if grp == "audio" {
			hasAudio = true
		}
		if grp == "storage" {
			hasStorage = true
		}
	}
	if !hasAudio || hasStorage {
		t.Errorf("exclude should win over include: %v", got)
	}

	// defaults:false keeps volatile groups unless excluded/included otherwise.
	no := false
	cfg = Config{Defaults: &no, Exclude: []string{"services"}, excludeSet: true}
	got, err = ResolveExclusions(Config{}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"services"}) {
		t.Errorf("defaults:false exclusions = %v, want [services]", got)
	}

	// Repository config overrides matching global fields via merge.
	global = Config{Exclude: []string{"services"}, excludeSet: true}
	repo = Config{Exclude: []string{"audio"}, excludeSet: true}
	got, err = ResolveExclusions(global, repo)
	if err != nil {
		t.Fatal(err)
	}
	want = []string{"processes", "openfiles", "sockets", "audio"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("merged exclusions = %v, want %v", got, want)
	}

	if _, err := ResolveExclusions(Config{Include: []string{"bogus"}}, Config{}); err == nil {
		t.Error("unknown include group should error")
	}
	if _, err := ResolveExclusions(Config{Exclude: []string{"bogus"}}, Config{}); err == nil {
		t.Error("unknown exclude group should error")
	}
}

func modelGroupOrder() []string {
	// Keep this test local without importing model just for the count.
	return []string{
		"hardware", "boot", "services", "processes", "openfiles", "virtualization",
		"storage", "network", "sockets", "tty", "filesystem", "audio", "modules", "packages", "naming",
	}
}

func TestConfigLoadGlobalAndRepoAndFallback(t *testing.T) {
	cfgRoot := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgRoot)
	path := GlobalConfigPath()
	if path == "" {
		t.Fatal("GlobalConfigPath empty")
	}
	wantPath := filepath.Join(cfgRoot, "wire", "git.json")
	if path != wantPath {
		t.Fatalf("GlobalConfigPath = %q, want %q", path, wantPath)
	}
	if _, found, err := LoadGlobalConfig(); err != nil || found {
		t.Fatalf("missing global config found=%v err=%v", found, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"exclude":["services"],"defaults":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, found, err := LoadGlobalConfig()
	if err != nil || !found || len(cfg.Exclude) != 1 || cfg.Exclude[0] != "services" {
		t.Fatalf("LoadGlobalConfig = %+v found=%v err=%v", cfg, found, err)
	}
	// Explicit empty array clears inherited list and unknown fields error.
	if err := os.WriteFile(path, []byte(`{"exclude":[],"unknown":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadGlobalConfig(); err == nil {
		t.Error("unknown config field should error")
	}
	if err := os.WriteFile(path, []byte(`{"exclude":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _, err = LoadGlobalConfig()
	if err != nil || !cfg.excludeSet || len(cfg.Exclude) != 0 {
		t.Fatalf("empty exclude parse = %+v err=%v", cfg, err)
	}
	merged := MergeConfig(Config{Exclude: []string{"audio"}, excludeSet: true}, cfg)
	if len(merged.Exclude) != 0 {
		t.Errorf("repo empty exclude should clear global exclude: %+v", merged)
	}

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available")
	}
	repo := filepath.Join(t.TempDir(), "history")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if out, err := exec.Command("git", "init", "-q", "-b", "main", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	repoCfg := Config{Include: []string{"storage", "network"}, includeSet: true}
	raw, _ := json.Marshal(map[string]any{"include": []string{"storage", "network"}})
	if err := os.WriteFile(filepath.Join(repo, ConfigFile), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, found, err := LoadRepoConfig(repo)
	if err != nil || !found || !reflect.DeepEqual(loaded.Include, repoCfg.Include) {
		t.Fatalf("repo worktree config = %+v found=%v err=%v", loaded, found, err)
	}
	run("add", ConfigFile)
	run("commit", "-q", "-m", "config")
	// Remove the working-tree copy: still loaded from HEAD (also covers bare repos).
	if err := os.Remove(filepath.Join(repo, ConfigFile)); err != nil {
		t.Fatal(err)
	}
	loaded, found, err = LoadRepoConfig(repo)
	if err != nil || !found || !reflect.DeepEqual(loaded.Include, repoCfg.Include) {
		t.Fatalf("repo HEAD config = %+v found=%v err=%v", loaded, found, err)
	}
}

func TestConfigGitDirField(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "git.json")
	if err := os.WriteFile(path, []byte(`{"git_dir":"~/wire-history","exclude":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, found, err := LoadConfigFile(path)
	if err != nil || !found {
		t.Fatalf("LoadConfigFile found=%v err=%v", found, err)
	}
	if cfg.GitDir != "~/wire-history" || !cfg.gitDirSet {
		t.Fatalf("git_dir = %q set=%v", cfg.GitDir, cfg.gitDirSet)
	}
	merged := MergeConfig(cfg, Config{GitDir: "/srv/history", gitDirSet: true})
	if merged.GitDir != "/srv/history" {
		t.Errorf("merged git_dir = %q", merged.GitDir)
	}
	// A config without git_dir leaves it empty.
	other := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(other, []byte(`{"exclude":["services"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg2, _, err := LoadConfigFile(other)
	if err != nil || cfg2.GitDir != "" || cfg2.gitDirSet {
		t.Errorf("config without git_dir = %+v err=%v", cfg2, err)
	}
}

func TestConfigGitBranchField(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "git.json")
	if err := os.WriteFile(path, []byte(`{"git_branch":"HOSTNAME"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, found, err := LoadConfigFile(path)
	if err != nil || !found || cfg.GitBranch != "HOSTNAME" || !cfg.gitBranchSet {
		t.Fatalf("git_branch parse = %+v found=%v err=%v", cfg, found, err)
	}
	merged := MergeConfig(cfg, Config{GitBranch: "release", gitBranchSet: true})
	if merged.GitBranch != "release" {
		t.Errorf("merged git_branch = %q", merged.GitBranch)
	}
}

func TestConfigExtraCommandsField(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "git.json")
	if err := os.WriteFile(path, []byte(`{"extra_commands":["uname -a","df -h"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, found, err := LoadConfigFile(path)
	if err != nil || !found || !cfg.extraCommandsSet || len(cfg.ExtraCommands) != 2 || cfg.ExtraCommands[0] != "uname -a" || cfg.ExtraCommands[1] != "df -h" {
		t.Fatalf("extra_commands parse = %+v found=%v err=%v", cfg, found, err)
	}
	merged := MergeConfig(cfg, Config{ExtraCommands: []string{"echo repo"}, extraCommandsSet: true})
	if len(merged.ExtraCommands) != 1 || merged.ExtraCommands[0] != "echo repo" {
		t.Errorf("merged extra_commands = %+v", merged.ExtraCommands)
	}
	// Explicit empty array clears inherited global commands.
	clearPath := filepath.Join(dir, "clear.json")
	if err := os.WriteFile(clearPath, []byte(`{"extra_commands":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	clearCfg, _, err := LoadConfigFile(clearPath)
	if err != nil || !clearCfg.extraCommandsSet || len(clearCfg.ExtraCommands) != 0 {
		t.Fatalf("empty extra_commands parse = %+v err=%v", clearCfg, err)
	}
	merged = MergeConfig(cfg, clearCfg)
	if len(merged.ExtraCommands) != 0 {
		t.Errorf("repo empty extra_commands should clear global: %+v", merged.ExtraCommands)
	}
}
