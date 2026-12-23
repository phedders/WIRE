package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wire/internal/diff"
	"wire/internal/gitstore"
	"wire/internal/model"
)

func diffTestGraph(label string, extra bool) *model.Graph {
	g := model.New()
	g.Hostname = "diff-test"
	g.Kernel = "6.0-test"
	g.GeneratedAt = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	g.AddNode(&model.Node{ID: "blk:" + label, Kind: "disk", Group: model.GroupStorage, Label: label,
		Attrs: map[string]string{"size": "1T"}})
	if extra {
		g.AddNode(&model.Node{ID: "net:eth0", Kind: "netdev", Group: model.GroupNetwork, Label: "eth0"})
		g.AddEdge("net:eth0", "blk:"+label, "uses", model.ClassData, "link")
	}
	g.Finalize()
	return g
}

func makeDiffRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git executable not available")
	}
	repo := filepath.Join(t.TempDir(), "history")
	if _, err := gitstore.WriteSnapshot(repo, diffTestGraph("sda", false), gitstore.WriteOptions{Message: "first"}); err != nil {
		t.Fatal(err)
	}
	if _, err := gitstore.WriteSnapshot(repo, diffTestGraph("sdb", true), gitstore.WriteOptions{Message: "second"}); err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestCmdDiffJSONAndText(t *testing.T) {
	repo := makeDiffRepo(t)
	dir := t.TempDir()
	jsonOut := filepath.Join(dir, "diff.json")
	if code := run([]string{"diff", "--git", repo, "--format", "json", "--output", jsonOut, "HEAD~1", "HEAD"}); code != 0 {
		t.Fatalf("diff json exit = %d", code)
	}
	b, err := os.ReadFile(jsonOut)
	if err != nil {
		t.Fatal(err)
	}
	var rep diff.Report
	if err := json.Unmarshal(b, &rep); err != nil {
		t.Fatalf("diff JSON decode: %v", err)
	}
	if rep.From.Short == "" || rep.To.Short == "" || rep.Summary.NodesAdded != 2 || rep.Summary.NodesRemoved != 1 ||
		rep.Summary.EdgesAdded != 1 || rep.Summary.EdgesRemoved != 0 || rep.Summary.NodesChanged != 0 {
		t.Errorf("diff JSON summary = %+v from=%+v to=%+v", rep.Summary, rep.From, rep.To)
	}
	if len(rep.Nodes.Added) != 2 || rep.Nodes.Added[0].ID != "blk:sdb" || rep.Nodes.Added[1].ID != "net:eth0" || len(rep.Nodes.Removed) != 1 || rep.Nodes.Removed[0].ID != "blk:sda" {
		t.Errorf("diff JSON nodes = +%+v -%+v", rep.Nodes.Added, rep.Nodes.Removed)
	}

	textOut := filepath.Join(dir, "diff.txt")
	if code := run([]string{"diff", "--git", repo, "--output", textOut, "--color", "never", "HEAD~1..HEAD"}); code != 0 {
		t.Fatalf("diff text exit = %d", code)
	}
	txt, _ := os.ReadFile(textOut)
	for _, want := range []string{"snapshot diff", "NODES ADDED", "eth0", "NODES REMOVED", "sda", "EDGES ADDED", "net:eth0", "blk:sdb"} {
		if !strings.Contains(string(txt), want) {
			t.Errorf("diff text missing %q:\n%s", want, txt)
		}
	}
	if strings.Contains(string(txt), "\x1b[") {
		t.Error("diff text --color never contains ANSI escapes")
	}

	// DOT and Mermaid formats render.
	for _, format := range []string{"dot", "mermaid"} {
		out := filepath.Join(dir, "diff."+format)
		args := []string{"diff", "--git", repo, "--format", format, "--output", out, "HEAD~1", "HEAD"}
		if code := run(args); code != 0 {
			t.Fatalf("diff %s exit = %d", format, code)
		}
		if b, _ := os.ReadFile(out); len(b) == 0 {
			t.Errorf("diff %s output empty", format)
		}
	}
}

func TestCmdDiffErrors(t *testing.T) {
	repo := makeDiffRepo(t)
	if code := run([]string{"diff", "HEAD~1", "HEAD"}); code != 2 {
		t.Errorf("missing --git exit = %d, want 2", code)
	}
	if code := run([]string{"diff", "--git", repo}); code != 2 {
		t.Errorf("missing revision exit = %d, want 2", code)
	}
	if code := run([]string{"diff", "--git", repo, "HEAD~1", "HEAD", "extra"}); code != 2 {
		t.Errorf("too many args exit = %d, want 2", code)
	}
	if code := run([]string{"diff", "--git", repo, "--format", "bogus", "HEAD~1", "HEAD"}); code != 2 {
		t.Errorf("bad format exit = %d, want 2", code)
	}
	if code := run([]string{"diff", "--git", repo, "HEAD~1.."}); code != 2 {
		t.Errorf("bad range exit = %d, want 2", code)
	}
	if code := run([]string{"diff", "--git", repo, "nope", "HEAD"}); code != 1 {
		t.Errorf("unknown revision exit = %d, want 1", code)
	}
}
