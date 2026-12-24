package gitstore

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func gitCurrentBranch(t *testing.T, repo string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", repo, "symbolic-ref", "--quiet", "--short", "HEAD").CombinedOutput()
	if err != nil {
		t.Fatalf("current branch: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

func gitWorktreeClean(t *testing.T, repo string) {
	t.Helper()
	out, err := exec.Command("git", "-C", repo, "status", "--porcelain").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "" {
		t.Fatalf("worktree not clean: %v %q", err, out)
	}
}

func TestWriteSnapshotBranchAndHostname(t *testing.T) {
	requireGit(t)
	base := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	repo := filepath.Join(t.TempDir(), "history")
	g := testGraph("1.0.0", base)
	r1, err := WriteSnapshot(repo, g, WriteOptions{Branch: "releases/host-a"})
	if err != nil {
		t.Fatalf("WriteSnapshot branch: %v", err)
	}
	if r1.Branch != "releases/host-a" {
		t.Errorf("result branch = %q", r1.Branch)
	}
	if got := gitCurrentBranch(t, repo); got != "releases/host-a" {
		t.Errorf("current branch = %q, want releases/host-a", got)
	}
	gitWorktreeClean(t, repo)
	if _, err := Load(repo, "HEAD"); err != nil {
		t.Errorf("Load HEAD on selected branch: %v", err)
	}
	if _, err := Load(repo, "releases/host-a"); err != nil {
		t.Errorf("Load selected branch: %v", err)
	}

	// A second snapshot with the same branch chains on that branch.
	g2 := testGraph("1.0.1", base.Add(time.Hour))
	r2, err := WriteSnapshot(repo, g2, WriteOptions{Branch: "releases/host-a"})
	if err != nil {
		t.Fatal(err)
	}
	if r2.Commit == r1.Commit {
		t.Error("second snapshot reused first commit")
	}
	out, err := exec.Command("git", "-C", repo, "rev-list", "--count", "releases/host-a").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "2" {
		t.Errorf("branch history count = %q err=%v, want 2", out, err)
	}

	// HOSTNAME special value uses the graph hostname/FQDN when fully qualified.
	gHost := testGraph("1.0.2", base.Add(2*time.Hour))
	gHost.Hostname = "node-42.example.org."
	repoHost := filepath.Join(t.TempDir(), "history-host")
	rHost, err := WriteSnapshot(repoHost, gHost, WriteOptions{Branch: "HOSTNAME"})
	if err != nil {
		t.Fatalf("WriteSnapshot HOSTNAME: %v", err)
	}
	if rHost.Branch != "node-42.example.org" {
		t.Errorf("HOSTNAME branch = %q, want node-42.example.org", rHost.Branch)
	}
	if got := gitCurrentBranch(t, repoHost); got != "node-42.example.org" {
		t.Errorf("HOSTNAME current branch = %q", got)
	}

	// Invalid branch names are rejected before creating a commit.
	repoBad := filepath.Join(t.TempDir(), "history-bad")
	if _, err := WriteSnapshot(repoBad, g, WriteOptions{Branch: "bad..branch"}); err == nil || !strings.Contains(err.Error(), "invalid git branch") {
		t.Errorf("invalid branch error = %v", err)
	}
}

func TestWriteSnapshotBranchForkAndSwitchExisting(t *testing.T) {
	requireGit(t)
	base := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	repo := filepath.Join(t.TempDir(), "history")
	// Start with a main snapshot.
	main1, err := WriteSnapshot(repo, testGraph("1.0.0", base), WriteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// A new explicit branch forks from current HEAD and switches to it.
	feature, err := WriteSnapshot(repo, testGraph("1.1.0", base.Add(time.Hour)), WriteOptions{Branch: "feature"})
	if err != nil {
		t.Fatalf("feature snapshot: %v", err)
	}
	if feature.Branch != "feature" || gitCurrentBranch(t, repo) != "feature" {
		t.Fatalf("feature branch state: result=%q current=%q", feature.Branch, gitCurrentBranch(t, repo))
	}
	out, err := exec.Command("git", "-C", repo, "rev-list", "--count", "feature").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "2" {
		t.Errorf("feature history count = %q err=%v, want 2", out, err)
	}
	gitWorktreeClean(t, repo)
	if _, err := os.Stat(filepath.Join(repo, "snapshot.json")); err != nil {
		t.Errorf("feature worktree snapshot missing: %v", err)
	}

	// Switching back to the existing main branch commits on main and keeps
	// both branches independent.
	main2, err := WriteSnapshot(repo, testGraph("1.2.0", base.Add(2*time.Hour)), WriteOptions{Branch: "main"})
	if err != nil {
		t.Fatalf("switch back to main: %v", err)
	}
	if main2.Branch != "main" || gitCurrentBranch(t, repo) != "main" {
		t.Fatalf("main branch state: result=%q current=%q", main2.Branch, gitCurrentBranch(t, repo))
	}
	gitWorktreeClean(t, repo)
	if _, err := Load(repo, main1.Commit); err != nil {
		t.Errorf("main first commit lost: %v", err)
	}
	loadedMain, err := Load(repo, "main")
	if err != nil || loadedMain.Graph.Node("blk:sda").Attrs["size"] != "1.2.0" {
		t.Errorf("main tip = %+v err=%v", loadedMain, err)
	}
	loadedFeature, err := Load(repo, "feature")
	if err != nil || loadedFeature.Graph.Node("blk:sda").Attrs["size"] != "1.1.0" {
		t.Errorf("feature tip = %+v err=%v", loadedFeature, err)
	}
}

func TestHostFQDNTrimsAndKeepsQualified(t *testing.T) {
	if got := hostFQDN("node.example.com."); got != "node.example.com" {
		t.Errorf("hostFQDN qualified = %q", got)
	}
	// Unqualified names must always return a non-empty branch-safe value.
	if got := hostFQDN("localhost"); got == "" || !strings.Contains(got, "localhost") && !strings.Contains(got, ".") {
		t.Errorf("hostFQDN unqualified = %q", got)
	}
}

func TestWriteSnapshotBranchBareRepository(t *testing.T) {
	requireGit(t)
	bare := filepath.Join(t.TempDir(), "history.git")
	if out, err := exec.Command("git", "init", "--bare", "-q", "-b", "main", bare).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v\n%s", err, out)
	}
	res, err := WriteSnapshot(bare, testGraph("1.0.0", time.Now()), WriteOptions{Branch: "host-bare"})
	if err != nil {
		t.Fatalf("bare branch write: %v", err)
	}
	if res.Branch != "host-bare" {
		t.Errorf("bare branch result = %q", res.Branch)
	}
	if _, err := Load(bare, "host-bare"); err != nil {
		t.Errorf("Load bare branch: %v", err)
	}
}

func TestListBranches(t *testing.T) {
	requireGit(t)
	base := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	repo := filepath.Join(t.TempDir(), "history")
	if _, err := WriteSnapshot(repo, testGraph("1.0.0", base), WriteOptions{Branch: "main"}); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteSnapshot(repo, testGraph("1.1.0", base.Add(time.Hour)), WriteOptions{Branch: "host-a.example.com"}); err != nil {
		t.Fatal(err)
	}
	branches, err := ListBranches(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(branches) != 2 {
		t.Fatalf("branches = %+v", branches)
	}
	// Newest commit first: host-a then main.
	if branches[0].Name != "host-a.example.com" || branches[1].Name != "main" {
		t.Errorf("branch order = %q, %q", branches[0].Name, branches[1].Name)
	}
	if branches[0].Commit.Hash == "" || branches[0].Commit.Short == "" || branches[0].Commit.Subject == "" {
		t.Errorf("branch commit metadata = %+v", branches[0].Commit)
	}
}
