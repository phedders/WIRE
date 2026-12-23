package gitstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wire/internal/model"
)

func TestParseExcludeGroups(t *testing.T) {
	got, err := ParseExcludeGroups("processes, svc, hw, fs, aliases, PROC,process")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"hardware", "services", "processes", "filesystem", "naming"}
	if len(got) != len(want) {
		t.Fatalf("ParseExcludeGroups = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("group[%d] = %q, want %q (all=%v)", i, got[i], want[i], got)
		}
	}
	if got, err := ParseExcludeGroups("  "); err != nil || got != nil {
		t.Errorf("empty exclude = %v, %v", got, err)
	}
	if _, err := ParseExcludeGroups("processes,bogus"); err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Errorf("unknown exclude error = %v", err)
	}
	if _, _, err := EncodeWithOptions(testGraph("1.0", time.Now()), EncodeOptions{ExcludeGroups: []string{"nope"}}); err == nil {
		t.Error("EncodeWithOptions accepted unknown group")
	}
}

func TestEncodeWithOptionsExcludesGroupsAndEdges(t *testing.T) {
	g := testGraph("1.2.0", time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC))
	// Add an edge from storage to services (will be dropped) and a processes
	// edge; existing testGraph has pci->disk, service->proc, alias->disk.
	g.AddNode(modelNodeAlias())
	manifest, files, err := EncodeWithOptions(g, EncodeOptions{ExcludeGroups: []string{"services", "processes"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, banned := range []string{"subsystems/services.json", "subsystems/processes.json"} {
		if _, ok := files[banned]; ok {
			t.Errorf("excluded file %s present", banned)
		}
	}
	for _, keep := range []string{"snapshot.json", "subsystems/hardware.json", "subsystems/storage.json", "subsystems/naming.json"} {
		if _, ok := files[keep]; !ok {
			t.Errorf("expected file %s missing", keep)
		}
	}
	if len(manifest.Excluded) != 2 || manifest.Excluded[0] != "services" || manifest.Excluded[1] != "processes" {
		t.Errorf("manifest.Excluded = %v", manifest.Excluded)
	}
	if manifest.Summary.Nodes != 3 || manifest.Summary.Edges != 2 || manifest.Summary.ByGroup["processes"] != 0 || manifest.Summary.ByGroup["services"] != 0 {
		t.Errorf("manifest summary = %+v", manifest.Summary)
	}
	raw := string(files["subsystems/hardware.json"]) + string(files["subsystems/storage.json"]) + string(files["subsystems/naming.json"])
	if strings.Contains(raw, "proc:100") || strings.Contains(raw, "unit:demo.service") || strings.Contains(raw, `"process-service"`) {
		t.Errorf("excluded endpoints/edges leaked into subsystem files:\n%s", raw)
	}
	if !strings.Contains(string(files["subsystems/hardware.json"]), `"to": "blk:sda"`) || !strings.Contains(string(files["subsystems/naming.json"]), `"alias of"`) {
		t.Errorf("included edges missing:\n%s", raw)
	}
}

func modelNodeAlias() *model.Node {
	return &model.Node{ID: "proc:101", Kind: "process", Group: model.GroupProcesses, Label: "child", Attrs: map[string]string{"pid": "101"}}
}

func TestWriteSnapshotExcludeAndReinclude(t *testing.T) {
	requireGit(t)
	repo := filepath.Join(t.TempDir(), "history")
	g := testGraph("1.2.0", time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC))
	r1, err := WriteSnapshot(repo, g, WriteOptions{Message: "full"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "subsystems", "processes.json")); err != nil {
		t.Fatalf("full snapshot missing processes file: %v", err)
	}
	r2, err := WriteSnapshot(repo, g, WriteOptions{Message: "exclude", ExcludeGroups: []string{"procs", "svc"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r2.Excluded) != 2 || r2.Excluded[0] != "services" || r2.Excluded[1] != "processes" {
		t.Errorf("WriteResult.Excluded = %v", r2.Excluded)
	}
	for _, rel := range []string{"subsystems/processes.json", "subsystems/services.json"} {
		if _, err := os.Stat(filepath.Join(repo, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Errorf("worktree still has excluded %s: %v", rel, err)
		}
	}
	if out, _ := execGit(repo, "ls-tree", "-r", "--name-only", "HEAD"); strings.Contains(out, "processes.json") || strings.Contains(out, "services.json") {
		t.Errorf("commit tree still contains excluded subsystems:\n%s", out)
	}
	loaded, err := Load(repo, r2.Commit)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Graph.Node("proc:100") != nil || loaded.Graph.Node("unit:demo.service") != nil {
		t.Errorf("loaded excluded nodes present")
	}
	if loaded.Graph.Node("blk:sda") == nil || len(loaded.Graph.OutEdges("pci:00:1f.2")) != 1 {
		t.Errorf("included graph data missing")
	}
	for _, e := range loaded.Graph.Edges {
		if loaded.Graph.Node(e.From) == nil || loaded.Graph.Node(e.To) == nil {
			t.Errorf("dangling edge after load: %+v", e)
		}
	}
	if len(loaded.Manifest.Excluded) != 2 || loaded.Manifest.Summary.Nodes != 3 || loaded.Manifest.Summary.Edges != 2 {
		t.Errorf("loaded manifest excluded=%v summary=%+v", loaded.Manifest.Excluded, loaded.Manifest.Summary)
	}
	if len(loaded.Manifest.Subsystems) != 3 {
		t.Errorf("loaded manifest subsystems = %+v", loaded.Manifest.Subsystems)
	}
	// Earlier commit still has the excluded subsystems.
	old, err := Load(repo, r1.Commit)
	if err != nil {
		t.Fatal(err)
	}
	if old.Graph.Node("proc:100") == nil || old.Graph.Node("unit:demo.service") == nil || len(old.Manifest.Excluded) != 0 {
		t.Errorf("old commit lost full data")
	}
	// Re-including works and clears excluded_subsystems.
	r3, err := WriteSnapshot(repo, g, WriteOptions{Message: "full again"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r3.Excluded) != 0 {
		t.Errorf("re-include excluded = %v", r3.Excluded)
	}
	again, err := Load(repo, r3.Commit)
	if err != nil {
		t.Fatal(err)
	}
	if again.Graph.Node("proc:100") == nil || len(again.Manifest.Excluded) != 0 || len(again.Manifest.Subsystems) != 5 {
		t.Errorf("re-included snapshot incomplete: nodes=%d excluded=%v subsystems=%d", len(again.Graph.Nodes), again.Manifest.Excluded, len(again.Manifest.Subsystems))
	}
	if out, err := execGit(repo, "status", "--porcelain"); err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("worktree not clean: %v %q", err, out)
	}
}
