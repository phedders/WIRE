package render

import (
	"encoding/json"
	"strings"
	"testing"

	"wire/internal/model"
)

func sampleGraph() *model.Graph {
	g := model.New()
	g.Hostname = "testhost"
	g.Kernel = "6.0-test"
	g.UID = 1000
	g.AddNode(&model.Node{
		ID: "blk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda",
		Title: "/dev/sda", Subtitle: "1T · usb", Status: "active",
		Attrs: map[string]string{"dev": "/dev/sda", "size": "1T", "model": "TestDisk"},
	})
	g.AddNode(&model.Node{
		ID: "blk:sda1", Kind: "part", Group: model.GroupStorage, Label: "sda1",
		Title: "/dev/sda1", Subtitle: "1T · ext4", Attrs: map[string]string{"fstype": "ext4"},
	})
	g.AddNode(&model.Node{
		ID: "fs:ext4:abc", Kind: "fs", Group: model.GroupFilesystem, Label: "ext4 root",
		Title: "ext4 filesystem", Subtitle: "ext4 · mounted at /", Status: "active",
		Attrs: map[string]string{"fstype": "ext4", "uuid": "abc", "mountpoints": "/", "label": "root"},
	})
	g.AddNode(&model.Node{
		ID: "mnt:1", Kind: "mount", Group: model.GroupFilesystem, Label: "/",
		Title: "mount /", Subtitle: "ext4 · /dev/sda1 · rw", Attrs: map[string]string{"mountpoint": "/", "fstype": "ext4"},
	})
	g.AddNode(&model.Node{
		ID: "mod:ext4", Kind: "module", Group: model.GroupModules, Label: "ext4",
		Subtitle: "1M · refs 1", Attrs: map[string]string{"module_size": "1M", "refcount": "1"},
	})
	g.Alias("alias:dev/disk/by-uuid/abc", "disk/by-uuid/abc", "/dev/disk/by-uuid/abc", "disk/by-uuid", "blk:sda1", "")
	g.AddEdge("blk:sda", "blk:sda1", "partition", model.ClassData, "partition")
	g.AddEdge("blk:sda1", "fs:ext4:abc", "filesystem", model.ClassData, "filesystem")
	g.AddEdge("fs:ext4:abc", "mnt:1", "mounted at", model.ClassData, "mount")
	g.AddEdge("mod:ext4", "fs:ext4:abc", "implements", model.ClassData, "module-provides")
	g.Warn("test warning")
	g.Finalize()
	return g
}

func TestTextOutput(t *testing.T) {
	g := sampleGraph()
	out := Text(g, TextOptions{Width: 100, ShowAliases: true})
	for _, want := range []string{"WIRE", "STORAGE FLOW", "sda", "sda1", "ext4 root", "FILESYSTEMS", "MOUNTS", "KERNEL MODULES", "ALIAS & NAME INDEX", "test warning", "alias"} {
		if !strings.Contains(out, want) {
			t.Errorf("text output missing %q", want)
		}
	}
	// No ANSI escapes when color is off.
	if strings.Contains(out, "\x1b[") {
		t.Errorf("plain text output contains ANSI escapes")
	}
	outNoAliases := Text(g, TextOptions{Width: 100, ShowAliases: false})
	if strings.Contains(outNoAliases, "ALIAS & NAME INDEX") {
		t.Errorf("--no-aliases output still contains alias index")
	}
}

func TestDOTOutput(t *testing.T) {
	g := sampleGraph()
	out := DOT(g)
	for _, want := range []string{"digraph wire {", `"blk:sda" -> "blk:sda1"`, "style=dashed", `class="info"`, `class="data"`, "fontname="} {
		if !strings.Contains(out, want) {
			t.Errorf("DOT output missing %q", want)
		}
	}
	if strings.Count(out, "{") != strings.Count(out, "}") {
		t.Errorf("DOT braces unbalanced")
	}
}

func TestMermaidOutput(t *testing.T) {
	g := sampleGraph()
	out := Mermaid(g)
	for _, want := range []string{"flowchart LR", "%%{init:", "classDef storage", "classDef naming", "-.->", "-->|", "%% node"} {
		if !strings.Contains(out, want) {
			t.Errorf("Mermaid output missing %q", want)
		}
	}
	if !strings.Contains(out, "}}}%%\n") {
		t.Errorf("Mermaid init directive is not terminated with %%%%")
	}
}

func TestJSONOutput(t *testing.T) {
	g := sampleGraph()
	b, err := JSON(g)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		FormatVersion int           `json:"format_version"`
		Nodes         []*model.Node `json:"nodes"`
		Edges         []*model.Edge `json:"edges"`
		Summary       struct {
			Nodes int `json:"nodes"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if doc.FormatVersion != model.FormatVersion || len(doc.Nodes) != 6 || len(doc.Edges) != 5 || doc.Summary.Nodes != 6 {
		t.Fatalf("unexpected JSON summary: version=%d nodes=%d edges=%d summary.nodes=%d", doc.FormatVersion, len(doc.Nodes), len(doc.Edges), doc.Summary.Nodes)
	}
}

func TestDetailAndFlow(t *testing.T) {
	g := sampleGraph()
	// Upstream of the mount is the filesystem; downstream of the alias is sda1.
	up := g.Upstream("mnt:1", model.FlowAll)
	if len(up) != 1 || up[0].Node.ID != "fs:ext4:abc" {
		t.Fatalf("unexpected upstream of mount: %+v", up)
	}
	down := g.Downstream("alias:dev/disk/by-uuid/abc", model.FlowInfo)
	if len(down) != 1 || down[0].Node.ID != "blk:sda1" {
		t.Fatalf("unexpected info downstream of alias: %+v", down)
	}
	// Data lens excludes the alias edge.
	if got := len(g.Upstream("blk:sda1", model.FlowData)); got != 1 {
		t.Fatalf("data upstream of sda1 = %d, want 1", got)
	}
	detail := Detail(g, g.Node("blk:sda"), false)
	if !strings.Contains(detail, "TestDisk") || !strings.Contains(detail, "DOWNSTREAM") {
		t.Errorf("detail output incomplete")
	}
}
