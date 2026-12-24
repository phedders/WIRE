package collect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wire/internal/model"
)

func TestOpenFileDescriptorCollection(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "var/log"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "var/log/demo.log"), []byte("hello fd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fdDir := filepath.Join(root, "proc/100/fd")
	if err := os.MkdirAll(fdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ fd, target string }{
		{"3", "/var/log/demo.log"},
		{"4", "pipe:[1234]"},
		{"5", "/var/log/gone.log (deleted)"},
	} {
		if err := os.Symlink(tc.target, filepath.Join(fdDir, tc.fd)); err != nil {
			t.Fatal(err)
		}
	}

	c := newCollector(Options{Root: root, DisableCommands: true})
	c.g.AddNode(&model.Node{ID: "blk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda", Attrs: map[string]string{"dev": "/dev/sda", "size": "1G"}})
	c.g.AddNode(&model.Node{ID: "fs:root", Kind: "fs", Group: model.GroupFilesystem, Label: "ext4", Attrs: map[string]string{"fstype": "ext4"}})
	c.g.AddNode(&model.Node{ID: "mnt:root", Kind: "mount", Group: model.GroupFilesystem, Label: "/", Attrs: map[string]string{"mountpoint": "/"}})
	c.g.AddEdge("blk:sda", "fs:root", "filesystem", model.ClassData, "filesystem")
	c.g.AddEdge("fs:root", "mnt:root", "mounted at", model.ClassData, "mount")
	c.g.AddNode(&model.Node{ID: "proc:100", Kind: "process", Group: model.GroupProcesses, Label: "demo", Attrs: map[string]string{"pid": "100"}})
	c.collectOpenFiles()

	fd := c.g.Node("fd:100:3")
	if fd == nil || fd.Kind != "fd" || fd.Group != model.GroupOpenFiles {
		t.Fatalf("fd node = %+v", fd)
	}
	if fd.Attrs["fd"] != "3" || fd.Attrs["pid"] != "100" || fd.Attrs["path"] != "/var/log/demo.log" {
		t.Errorf("fd identity attrs = %+v", fd.Attrs)
	}
	if fd.Attrs["type"] != "regular file" || fd.Attrs["size"] != "9B" || fd.Attrs["mountpoint"] != "/" || fd.Attrs["filesystem"] != "ext4" || fd.Attrs["device"] != "/dev/sda" {
		t.Errorf("fd file/dependency attrs = %+v", fd.Attrs)
	}
	if fd.Status != "open" || !strings.Contains(fd.Label, "fd 3 /var/log/demo.log") {
		t.Errorf("fd label/status = %q / %q", fd.Label, fd.Status)
	}
	if c.g.Node("fd:100:4") != nil {
		t.Errorf("pipe fd should be skipped")
	}
	deleted := c.g.Node("fd:100:5")
	if deleted == nil || deleted.Attrs["path"] != "/var/log/gone.log" || deleted.Attrs["deleted"] != "yes" || deleted.Attrs["size"] != "" {
		t.Errorf("deleted fd = %+v", deleted)
	}
	if got := c.g.Node("proc:100").Attrs["open_fd_count"]; got != "2" {
		t.Errorf("open_fd_count = %q, want 2", got)
	}
	hasEdge := func(from, to, kind string) bool {
		for _, e := range c.g.OutEdges(from) {
			if e.To == to && e.Kind == kind && e.Class == model.ClassData {
				return true
			}
		}
		return false
	}
	for _, tc := range []struct{ from, kind string }{
		{"proc:100", "process-fd"},
		{"mnt:root", "fd-mount"},
		{"fs:root", "fd-fs"},
		{"blk:sda", "fd-device"},
	} {
		if !hasEdge(tc.from, "fd:100:3", tc.kind) {
			t.Errorf("missing %s edge %s -> fd:100:3", tc.kind, tc.from)
		}
	}
}
