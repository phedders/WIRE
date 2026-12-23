package collect

import (
	"os"
	"path/filepath"
	"testing"

	"wire/internal/model"
)

func writeCollectFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSystemdUnitCollectionAndEdges(t *testing.T) {
	root := t.TempDir()
	writeCollectFile(t, root, "usr/lib/systemd/system/network.target", "[Unit]\nDescription=Network\n")
	writeCollectFile(t, root, "usr/lib/systemd/system/storage.target", "[Unit]\nDescription=Storage\n")
	writeCollectFile(t, root, "usr/lib/systemd/system/multi-user.target", "[Unit]\nDescription=Multi-User System\n")
	writeCollectFile(t, root, "usr/lib/systemd/system/demo.timer", "[Unit]\nDescription=Demo Timer\n[Timer]\nOnCalendar=daily\n")
	writeCollectFile(t, root, "etc/systemd/system/demo.service", `[Unit]
Description=Demo Service
Requires=network.target
Wants=storage.target
BindsTo=multi-user.target
After=network.target storage.target
[Install]
WantedBy=multi-user.target
[Service]
ExecStart=/usr/bin/demo --serve
`)
	writeCollectFile(t, root, "etc/systemd/system/boot.mount", `[Unit]
Description=Boot partition
[Mount]
What=/dev/sda2
Where=/boot
Type=ext2
`)
	// A .wants directory symlink/entry should create a dependency edge.
	wantsDir := filepath.Join(root, "etc/systemd/system/multi-user.target.wants")
	if err := os.MkdirAll(wantsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wantsDir, "demo.timer"), []byte("[Unit]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	c := newCollector(Options{Root: root, DisableCommands: true})
	c.g.AddNode(&model.Node{ID: "mnt:1", Kind: "mount", Group: model.GroupFilesystem, Label: "/boot",
		Attrs: map[string]string{"mountpoint": "/boot"}})
	c.collectSystemd()

	node := func(name string) *model.Node { return c.g.Node("unit:" + name) }
	demo := node("demo.service")
	if demo == nil {
		t.Fatal("demo.service unit node missing")
	}
	if demo.Kind != "service" || demo.Group != model.GroupServices {
		t.Errorf("demo.service kind/group = %q/%q", demo.Kind, demo.Group)
	}
	if demo.Attrs["description"] != "Demo Service" || demo.Attrs["exec_start"] != "/usr/bin/demo --serve" {
		t.Errorf("demo.service attrs = %+v", demo.Attrs)
	}
	if demo.Attrs["fragment_path"] != "/etc/systemd/system/demo.service" {
		t.Errorf("fragment_path = %q", demo.Attrs["fragment_path"])
	}
	if demo.Subtitle == "" || demo.Title == "" {
		t.Errorf("demo.service missing title/subtitle: %q / %q", demo.Title, demo.Subtitle)
	}
	if m := node("boot.mount"); m == nil || m.Kind != "mount-unit" || m.Attrs["mountpoint"] != "/boot" || m.Attrs["what"] != "/dev/sda2" {
		t.Errorf("boot.mount = %+v", m)
	}
	if n := node("demo.timer"); n == nil || n.Kind != "timer" {
		t.Errorf("demo.timer = %+v", n)
	}

	hasEdge := func(from, to, label string) bool {
		for _, e := range c.g.OutEdges("unit:" + from) {
			if e.To == "unit:"+to && e.Label == label && e.Kind == "systemd-dep" && e.Class == model.ClassData {
				return true
			}
		}
		return false
	}
	if !hasEdge("network.target", "demo.service", "requires") {
		t.Errorf("missing network.target requires demo.service edge")
	}
	if !hasEdge("storage.target", "demo.service", "wants") {
		t.Errorf("missing storage.target wants demo.service edge")
	}
	if !hasEdge("multi-user.target", "demo.service", "binds to") {
		t.Errorf("missing multi-user.target binds to demo.service edge")
	}
	if !hasEdge("multi-user.target", "demo.service", "wants") {
		t.Errorf("missing WantedBy multi-user.target -> demo.service edge")
	}
	if !hasEdge("multi-user.target", "demo.timer", "wants") {
		t.Errorf("missing multi-user.target.wants/demo.timer edge")
	}
	// Mount unit -> WIRE mount node.
	foundMount := false
	for _, e := range c.g.OutEdges("unit:boot.mount") {
		if e.To == "mnt:1" && e.Label == "mounts" && e.Kind == "systemd-mount" {
			foundMount = true
		}
	}
	if !foundMount {
		t.Errorf("missing boot.mount -> mnt:1 mounts edge")
	}
}

func TestSystemdHelpers(t *testing.T) {
	if got := parseSystemdMountPath("-.mount"); got != "/" {
		t.Errorf("root mount path = %q", got)
	}
	if got := parseSystemdMountPath("boot.mount"); got != "/boot" {
		t.Errorf("boot.mount path = %q", got)
	}
	if got := parseSystemdMountPath(`var-lib-my\x2dapp.mount`); got != "/var/lib/my-app" {
		t.Errorf("escaped mount path = %q", got)
	}
	units := parseSystemctlUnits("sshd.service loaded active running OpenSSH server\nnot-a-unit x y z\nfoo.timer loaded inactive dead Foo\n")
	if len(units) != 2 || units["sshd.service"].active != "active" || units["sshd.service"].sub != "running" || units["sshd.service"].desc != "OpenSSH server" {
		t.Errorf("parseSystemctlUnits = %+v", units)
	}
	files := parseSystemctlUnitFiles("sshd.service enabled enabled\ndemo.service disabled enabled\nbogus x y\n")
	if len(files) != 2 || files["sshd.service"] != "enabled" || files["demo.service"] != "disabled" {
		t.Errorf("parseSystemctlUnitFiles = %+v", files)
	}
}
