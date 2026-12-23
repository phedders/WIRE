package gitstore

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wire/internal/model"
)

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available")
	}
}

func testGraph(version string, generated time.Time) *model.Graph {
	g := model.New()
	g.Generator = "wire " + version
	g.GeneratedAt = generated
	g.Hostname = "testhost"
	g.Kernel = "6.0-test"
	g.OS = "Test Linux"
	g.UID = 1000
	g.IsRoot = false
	g.AddNode(&model.Node{ID: "pci:00:1f.2", Kind: "pci", Group: model.GroupHardware, Label: "00:1f.2",
		Title: "SATA controller", Subtitle: "Intel", Status: "active", Attrs: map[string]string{"driver": "ahci"}})
	g.AddNode(&model.Node{ID: "blk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda",
		Title: "/dev/sda", Subtitle: "1T", Status: "active", Attrs: map[string]string{"size": version}})
	g.AddNode(&model.Node{ID: "unit:demo.service", Kind: "service", Group: model.GroupServices, Label: "demo.service",
		Attrs: map[string]string{"active_state": "active"}})
	g.AddNode(&model.Node{ID: "proc:100", Kind: "process", Group: model.GroupProcesses, Label: "demo",
		Attrs: map[string]string{"pid": "100", "command": "/usr/bin/demo"}})
	g.AddNode(&model.Node{ID: "alias:by-id", Kind: "alias", Group: model.GroupNaming, Label: "by-id",
		Attrs: map[string]string{"target": "blk:sda"}})
	g.AddEdge("pci:00:1f.2", "blk:sda", "drives", model.ClassData, "hardware")
	g.AddEdge("unit:demo.service", "proc:100", "runs", model.ClassData, "process-service")
	g.AddEdge("alias:by-id", "blk:sda", "alias of", model.ClassInfo, "alias")
	g.Warnings = []string{"test warning"}
	g.Sources = []string{"/sys", "/proc"}
	g.Finalize()
	return g
}

func TestEncodeAndRoundTrip(t *testing.T) {
	requireGit(t)
	ts := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	g := testGraph("1.2.0", ts)
	manifest, files, err := Encode(g)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if manifest.Hostname != "testhost" || manifest.Summary.Nodes != 5 || manifest.Summary.Edges != 3 || manifest.Summary.DataEdges != 2 || manifest.Summary.InfoEdges != 1 {
		t.Errorf("manifest summary = %+v", manifest)
	}
	if len(manifest.Subsystems) != 5 {
		t.Errorf("subsystems = %+v", manifest.Subsystems)
	}
	for _, want := range []string{"snapshot.json", "subsystems/hardware.json", "subsystems/storage.json", "subsystems/services.json", "subsystems/processes.json", "subsystems/naming.json"} {
		if _, ok := files[want]; !ok {
			t.Errorf("encoded files missing %s", want)
		}
	}
	// Cross-group edge hardware -> storage belongs to the upstream group file.
	if !strings.Contains(string(files["subsystems/hardware.json"]), `"to": "blk:sda"`) {
		t.Errorf("hardware subsystem missing outgoing cross-group edge:\n%s", files["subsystems/hardware.json"])
	}
	if strings.Contains(string(files["subsystems/storage.json"]), `"from": "pci:00:1f.2"`) {
		t.Errorf("cross-group edge should not be duplicated in storage subsystem")
	}

	repo := filepath.Join(t.TempDir(), "history")
	res, err := WriteSnapshot(repo, g, WriteOptions{})
	if err != nil {
		t.Fatalf("WriteSnapshot: %v", err)
	}
	if res.Branch != "main" || len(res.Commit) < 40 || res.Files != 6 {
		t.Errorf("WriteResult = %+v", res)
	}
	if st, err := os.Stat(filepath.Join(repo, "snapshot.json")); err != nil || st.IsDir() {
		t.Errorf("worktree snapshot.json missing: %v", err)
	}
	if out, err := exec.Command("git", "-C", repo, "status", "--porcelain").CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "" {
		t.Errorf("worktree not clean: %v %q", err, out)
	}
	if subject, err := gitTrim(repo, "log", "-1", "--format=%s"); err != nil || !strings.Contains(subject, "wire snapshot: testhost 2026-12-23T12:00:00Z") {
		t.Errorf("commit subject = %q, err %v", subject, err)
	}

	loaded, err := Load(repo, "HEAD")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	lg := loaded.Graph
	if lg.Hostname != g.Hostname || lg.Kernel != g.Kernel || lg.Generator != g.Generator || !lg.GeneratedAt.Equal(ts) || lg.UID != 1000 {
		t.Errorf("loaded metadata = %+v", lg)
	}
	if len(lg.Nodes) != len(g.Nodes) || len(lg.Edges) != len(g.Edges) {
		t.Fatalf("roundtrip counts nodes=%d/%d edges=%d/%d", len(lg.Nodes), len(g.Nodes), len(lg.Edges), len(g.Edges))
	}
	if len(lg.Warnings) != 1 || lg.Warnings[0] != "test warning" || len(lg.Sources) != 2 {
		t.Errorf("loaded warnings/sources = %v / %v", lg.Warnings, lg.Sources)
	}
	if n := lg.Node("blk:sda"); n == nil || n.Attrs["size"] != "1.2.0" || n.Title != "/dev/sda" {
		t.Errorf("loaded node = %+v", n)
	}
	if len(lg.OutEdges("pci:00:1f.2")) != 1 || lg.OutEdges("pci:00:1f.2")[0].To != "blk:sda" {
		t.Errorf("loaded edges from pci = %+v", lg.OutEdges("pci:00:1f.2"))
	}
	if len(lg.OutEdges("alias:by-id")) != 1 || lg.OutEdges("alias:by-id")[0].Class != model.ClassInfo {
		t.Errorf("loaded alias edge = %+v", lg.OutEdges("alias:by-id"))
	}
	if loaded.Commit.Hash != res.Commit || loaded.Commit.Short == "" {
		t.Errorf("loaded commit = %+v, want %s", loaded.Commit, res.Commit)
	}
	if loaded.Manifest.Summary.Nodes != 5 || loaded.Manifest.Summary.Edges != 3 {
		t.Errorf("loaded manifest summary = %+v", loaded.Manifest.Summary)
	}
}

func TestHistoryListingAndRevisionSelection(t *testing.T) {
	requireGit(t)
	repo := filepath.Join(t.TempDir(), "history")
	base := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	g1 := testGraph("1.0.0", base)
	r1, err := WriteSnapshot(repo, g1, WriteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	g2 := testGraph("1.0.1", base.Add(time.Hour))
	g2.AddNode(&model.Node{ID: "pci:00:1f.3", Kind: "pci", Group: model.GroupHardware, Label: "00:1f.3"})
	g2.Finalize()
	r2, err := WriteSnapshot(repo, g2, WriteOptions{Message: "second snapshot"})
	if err != nil {
		t.Fatal(err)
	}
	if r1.Commit == r2.Commit {
		t.Fatal("second snapshot reused first commit")
	}
	commits, err := ListCommits(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 2 || commits[0].Hash != r2.Commit || commits[1].Hash != r1.Commit {
		t.Fatalf("commits = %+v", commits)
	}
	if commits[0].Subject != "second snapshot" || commits[0].Author == "" || commits[0].Date.IsZero() {
		t.Errorf("commit metadata = %+v", commits[0])
	}
	head, err := Load(repo, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(head.Graph.Nodes) != 6 {
		t.Errorf("HEAD nodes = %d, want 6", len(head.Graph.Nodes))
	}
	old, err := Load(repo, r1.Commit)
	if err != nil {
		t.Fatal(err)
	}
	if len(old.Graph.Nodes) != 5 || old.Graph.Node("blk:sda").Attrs["size"] != "1.0.0" {
		t.Errorf("old snapshot nodes = %d attrs=%v", len(old.Graph.Nodes), old.Graph.Node("blk:sda").Attrs)
	}
	if _, err := Load(repo, "does-not-exist"); err == nil {
		t.Error("Load accepted unknown revision")
	}
}

func TestWritePreservesUnrelatedFilesAndRejectsStagedChanges(t *testing.T) {
	requireGit(t)
	repo := filepath.Join(t.TempDir(), "existing")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	mustGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	mustGit("init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("history repo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit("add", "README.md")
	mustGit("commit", "-q", "-m", "init")
	res, err := WriteSnapshot(repo, testGraph("1.0.0", time.Now()), WriteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "README.md")); err != nil {
		t.Errorf("unrelated README removed: %v", err)
	}
	if out, _ := exec.Command("git", "-C", repo, "ls-tree", "-r", "--name-only", res.Commit).CombinedOutput(); !strings.Contains(string(out), "README.md") || !strings.Contains(string(out), "snapshot.json") {
		t.Errorf("tree missing preserved/snapshot files:\n%s", out)
	}
	// Staged changes must not be silently discarded or committed.
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("dirty staged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit("add", "README.md")
	before, _ := gitTrim(repo, "rev-parse", "HEAD")
	if _, err := WriteSnapshot(repo, testGraph("1.0.1", time.Now()), WriteOptions{}); err == nil || !strings.Contains(err.Error(), "staged changes") {
		t.Fatalf("expected staged-changes error, got %v", err)
	}
	after, _ := gitTrim(repo, "rev-parse", "HEAD")
	if before != after {
		t.Errorf("HEAD moved despite staged-change failure")
	}
}

func TestBareRepositoryAndNonSnapshotCommit(t *testing.T) {
	requireGit(t)
	bare := filepath.Join(t.TempDir(), "history.git")
	if out, err := exec.Command("git", "init", "--bare", "-q", "-b", "main", bare).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v\n%s", err, out)
	}
	res, err := WriteSnapshot(bare, testGraph("1.0.0", time.Now()), WriteOptions{})
	if err != nil {
		t.Fatalf("bare WriteSnapshot: %v", err)
	}
	if res.Branch != "main" {
		t.Errorf("bare branch = %q", res.Branch)
	}
	if _, err := Load(bare, res.Commit); err != nil {
		t.Errorf("bare Load: %v", err)
	}

	plain := filepath.Join(t.TempDir(), "plain")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	mustRun := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", plain}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	mustRun("init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(plain, "file.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRun("add", "file.txt")
	mustRun("commit", "-q", "-m", "ordinary")
	if _, err := Load(plain, "HEAD"); err == nil || !strings.Contains(err.Error(), "not a WIRE git snapshot") {
		t.Errorf("Load ordinary commit error = %v", err)
	}
	emptyRepo := filepath.Join(t.TempDir(), "empty")
	if err := os.MkdirAll(emptyRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", emptyRepo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	if _, err := ListCommits(emptyRepo); err == nil || !strings.Contains(err.Error(), "no commits") {
		t.Errorf("ListCommits empty repo error = %v", err)
	}
}
