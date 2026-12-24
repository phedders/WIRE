package render

import (
	"strings"
	"testing"

	"wire/internal/model"
)

func TestTextMountsShowsDiskAndInodeUsage(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "mnt:1", Kind: "mount", Group: model.GroupFilesystem, Label: "/data",
		Attrs: map[string]string{
			"fstype": "ext4", "source": "/dev/sda1", "options": "rw,relatime",
			"disk_size": "100G", "disk_used": "42G", "disk_available": "58G", "disk_use_percent": "42.0%",
			"inode_total": "1000", "inode_used": "50", "inode_free": "950", "inode_use_percent": "5.0%",
		}})
	g.Finalize()
	out := Text(g, TextOptions{Width: 160, Sections: []string{"filesystems"}})
	for _, want := range []string{"/data", "ext4", "disk 42.0% (42G/100G)", "inode 5.0% (50/1000)"} {
		if !strings.Contains(out, want) {
			t.Errorf("mounts usage missing %q:\n%s", want, out)
		}
	}
}
