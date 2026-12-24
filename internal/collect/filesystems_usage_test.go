package collect

import (
	"regexp"
	"strings"
	"testing"

	"wire/internal/model"
)

func TestMountUsageAttributes(t *testing.T) {
	c := newCollector(Options{DisableCommands: true})
	attrs := map[string]string{}
	summary := c.addMountUsage(attrs, t.TempDir())
	if summary == "" {
		t.Fatal("addMountUsage returned empty summary")
	}
	for _, k := range []string{"disk_size", "disk_used", "disk_available", "disk_use_percent"} {
		if attrs[k] == "" {
			t.Errorf("missing mount usage attr %s: %+v", k, attrs)
		}
	}
	pctRE := regexp.MustCompile(`^\d+\.\d%$`)
	if !pctRE.MatchString(attrs["disk_use_percent"]) {
		t.Errorf("disk_use_percent = %q", attrs["disk_use_percent"])
	}
	if !strings.Contains(summary, "disk used") {
		t.Errorf("summary = %q", summary)
	}
	if attrs["inode_total"] != "" {
		for _, k := range []string{"inode_used", "inode_free", "inode_use_percent"} {
			if attrs[k] == "" {
				t.Errorf("missing inode usage attr %s: %+v", k, attrs)
			}
		}
		if !pctRE.MatchString(attrs["inode_use_percent"]) {
			t.Errorf("inode_use_percent = %q", attrs["inode_use_percent"])
		}
		if !strings.Contains(summary, "inodes used") {
			t.Errorf("summary missing inode usage: %q", summary)
		}
	}
}

func TestCollectMountsAddsUsage(t *testing.T) {
	root := t.TempDir()
	writeCollectFile(t, root, "proc/self/mountinfo", "1 0 0:1 / / rw,relatime - tmpfs tmpfs rw\n")
	c := newCollector(Options{Root: root, DisableCommands: true})
	c.collectMounts()
	n := c.g.Node("mnt:1")
	if n == nil {
		t.Fatal("mount node mnt:1 missing")
	}
	if n.Attrs["disk_size"] == "" || n.Attrs["disk_use_percent"] == "" || !strings.Contains(n.Subtitle, "disk used") {
		t.Errorf("mounted fs usage attrs missing: subtitle=%q attrs=%+v", n.Subtitle, n.Attrs)
	}
	// Attributes should also be visible through the graph node lookup.
	if c.g.Node("mnt:1").Kind != "mount" || c.g.Node("mnt:1").Group != model.GroupFilesystem {
		t.Errorf("mount node kind/group = %q/%q", c.g.Node("mnt:1").Kind, c.g.Node("mnt:1").Group)
	}
}
