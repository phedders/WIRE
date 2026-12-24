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

func TestCmdGitDirFromConfig(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available")
	}
	root := t.TempDir()
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	cfgRoot := filepath.Join(root, "config")
	t.Setenv("XDG_CONFIG_HOME", cfgRoot)
	cfgPath := filepath.Join(cfgRoot, "wire", "git.json")
	writeGitConfig(t, cfgPath, `{"git_dir":"~/history"}`)

	// Default report --format git uses git_dir from global config (with ~ expansion).
	defaultRepo := filepath.Join(home, "history")
	if code := run([]string{"--no-commands", "--format", "git"}); code != 0 {
		t.Fatalf("git format with configured git_dir exit = %d", code)
	}
	if loaded, err := gitstore.Load(defaultRepo, "HEAD"); err != nil || len(loaded.Graph.Nodes) == 0 {
		t.Fatalf("configured default repo not written: %v", err)
	}

	// Explicit --git-dir and --output override configured git_dir.
	cliRepo := filepath.Join(root, "cli-repo")
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", cliRepo}); code != 0 {
		t.Fatalf("--git-dir override exit = %d", code)
	}
	if _, err := gitstore.Load(cliRepo, "HEAD"); err != nil {
		t.Errorf("--git-dir override not written: %v", err)
	}
	outRepo := filepath.Join(root, "out-repo")
	if code := run([]string{"--no-commands", "--format", "git", "--output", outRepo}); code != 0 {
		t.Fatalf("--output override exit = %d", code)
	}
	if _, err := gitstore.Load(outRepo, "HEAD"); err != nil {
		t.Errorf("--output override not written: %v", err)
	}

	// wire export --formats git uses configured git_dir unless --dir/positional given.
	exportCfgRepo := filepath.Join(root, "export-default")
	writeGitConfig(t, cfgPath, `{"git_dir":`+strconvQuote(exportCfgRepo)+`}`)
	if code := run([]string{"export", "--no-commands", "--formats", "git"}); code != 0 {
		t.Fatalf("export git with configured git_dir exit = %d", code)
	}
	if _, err := gitstore.Load(exportCfgRepo, "HEAD"); err != nil {
		t.Errorf("export configured git_dir not written: %v", err)
	}
	exportExplicit := filepath.Join(root, "export-explicit")
	if code := run([]string{"export", "--no-commands", "--formats", "git", "--dir", exportExplicit}); code != 0 {
		t.Fatalf("export explicit dir exit = %d", code)
	}
	if _, err := gitstore.Load(exportExplicit, "HEAD"); err != nil {
		t.Errorf("export explicit dir not written: %v", err)
	}
	if got := expandConfigPath("~/x"); got != filepath.Join(home, "x") {
		t.Errorf("expandConfigPath ~/x = %q", got)
	}
}

func strconvQuote(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

func TestCmdGitBranchOptionAndConfig(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available")
	}
	root := t.TempDir()
	cfgRoot := filepath.Join(root, "config")
	t.Setenv("XDG_CONFIG_HOME", cfgRoot)

	// CLI --git-branch selects and checks out the branch for commits.
	repo := filepath.Join(root, "branch-cli")
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", repo, "--git-branch", "release/host-a"}); code != 0 {
		t.Fatalf("git branch CLI exit = %d", code)
	}
	if out, err := exec.Command("git", "-C", repo, "symbolic-ref", "--quiet", "--short", "HEAD").CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "release/host-a" {
		t.Errorf("CLI branch current = %q err=%v", out, err)
	}
	if _, err := gitstore.Load(repo, "release/host-a"); err != nil {
		t.Errorf("Load CLI branch: %v", err)
	}

	// Export supports --git-branch too.
	repoExport := filepath.Join(root, "branch-export")
	if code := run([]string{"export", "--no-commands", "--formats", "git", "--dir", repoExport, "--git-branch", "export-branch"}); code != 0 {
		t.Fatalf("export git branch exit = %d", code)
	}
	if out, err := exec.Command("git", "-C", repoExport, "symbolic-ref", "--quiet", "--short", "HEAD").CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "export-branch" {
		t.Errorf("export branch current = %q err=%v", out, err)
	}

	// Configured git_branch is the default; CLI overrides it.
	cfgPath := filepath.Join(cfgRoot, "wire", "git.json")
	writeGitConfig(t, cfgPath, `{"git_branch":"from-config"}`)
	repoCfg := filepath.Join(root, "branch-config")
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", repoCfg}); code != 0 {
		t.Fatalf("configured branch exit = %d", code)
	}
	if out, err := exec.Command("git", "-C", repoCfg, "symbolic-ref", "--quiet", "--short", "HEAD").CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "from-config" {
		t.Errorf("configured branch current = %q err=%v", out, err)
	}
	repoOverride := filepath.Join(root, "branch-override")
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", repoOverride, "--git-branch", "override-branch"}); code != 0 {
		t.Fatalf("override branch exit = %d", code)
	}
	if out, err := exec.Command("git", "-C", repoOverride, "symbolic-ref", "--quiet", "--short", "HEAD").CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "override-branch" {
		t.Errorf("override branch current = %q err=%v", out, err)
	}

	// HOSTNAME special value resolves to a concrete branch.
	repoHost := filepath.Join(root, "branch-host")
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", repoHost, "--git-branch", "HOSTNAME"}); code != 0 {
		t.Fatalf("HOSTNAME branch exit = %d", code)
	}
	out, err := exec.Command("git", "-C", repoHost, "symbolic-ref", "--quiet", "--short", "HEAD").CombinedOutput()
	if err != nil {
		t.Fatalf("HOSTNAME branch current: %v", err)
	}
	hostBranch := strings.TrimSpace(string(out))
	if hostBranch == "" || strings.EqualFold(hostBranch, "HOSTNAME") {
		t.Errorf("HOSTNAME branch = %q", hostBranch)
	}
	if _, err := gitstore.Load(repoHost, hostBranch); err != nil {
		t.Errorf("Load HOSTNAME branch %q: %v", hostBranch, err)
	}

	// Invalid branch and non-git usage are errors.
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", filepath.Join(root, "badbranch"), "--git-branch", "bad..name"}); code != 2 {
		t.Errorf("invalid --git-branch exit = %d, want 2", code)
	}
	if code := run([]string{"--no-commands", "--format", "json", "--git-branch", "feature"}); code != 2 {
		t.Errorf("--git-branch with non-git format exit = %d, want 2", code)
	}
	if code := run([]string{"export", "--no-commands", "--formats", "json", "--dir", filepath.Join(root, "out"), "--git-branch", "feature"}); code != 2 {
		t.Errorf("export --git-branch with non-git format exit = %d, want 2", code)
	}
}

func TestCmdExtraCommandsFromConfig(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available")
	}
	root := t.TempDir()
	cfgRoot := filepath.Join(root, "config")
	t.Setenv("XDG_CONFIG_HOME", cfgRoot)
	cfgPath := filepath.Join(cfgRoot, "wire", "git.json")
	writeGitConfig(t, cfgPath, `{"extra_commands":["printf '{\"ok\":true}\\n'","echo config-hello"]}`)

	repo := filepath.Join(root, "history")
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", repo}); code != 0 {
		t.Fatalf("git format with configured extras exit = %d", code)
	}
	loaded, err := gitstore.Load(repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Extras) != 2 || loaded.Extras[0].Command != `printf '{"ok":true}\n'` || loaded.Extras[0].Format != "json" || loaded.Extras[1].Command != "echo config-hello" || loaded.Extras[1].Content != "config-hello\n" {
		t.Fatalf("configured extras = %+v", loaded.Extras)
	}
	if loaded.Extras[0].Source != "git-config" || loaded.Extras[0].Line != 1 || loaded.Extras[1].Line != 2 {
		t.Errorf("configured extras metadata = %+v / %+v", loaded.Extras[0].Entry, loaded.Extras[1].Entry)
	}

	// Repository config overrides global extra_commands.
	repoLocal := filepath.Join(root, "history-local")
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
	writeGitConfig(t, filepath.Join(repoLocal, gitstore.ConfigFile), `{"extra_commands":["echo repo-command"]}`)
	git("add", gitstore.ConfigFile)
	git("commit", "-q", "-m", "repo extras config")
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", repoLocal}); code != 0 {
		t.Fatalf("repo configured extras exit = %d", code)
	}
	loadedLocal, err := gitstore.Load(repoLocal, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(loadedLocal.Extras) != 1 || loadedLocal.Extras[0].Command != "echo repo-command" || loadedLocal.Extras[0].Content != "repo-command\n" {
		t.Errorf("repo configured extras = %+v", loadedLocal.Extras)
	}

	// CLI --extra-commands file overrides configured extras.
	list := filepath.Join(root, "checks.txt")
	if err := os.WriteFile(list, []byte("echo file-command\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repoCLI := filepath.Join(root, "history-cli")
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", repoCLI, "--extra-commands", list}); code != 0 {
		t.Fatalf("CLI extras override exit = %d", code)
	}
	loadedCLI, err := gitstore.Load(repoCLI, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(loadedCLI.Extras) != 1 || loadedCLI.Extras[0].Command != "echo file-command" || loadedCLI.Extras[0].Content != "file-command\n" {
		t.Errorf("CLI extras override = %+v", loadedCLI.Extras)
	}

	// Explicit empty --extra-commands disables configured extras.
	repoOff := filepath.Join(root, "history-off")
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", repoOff, "--extra-commands", ""}); code != 0 {
		t.Fatalf("empty --extra-commands override exit = %d", code)
	}
	loadedOff, err := gitstore.Load(repoOff, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(loadedOff.Extras) != 0 {
		t.Errorf("empty --extra-commands should disable configured extras: %+v", loadedOff.Extras)
	}
}
