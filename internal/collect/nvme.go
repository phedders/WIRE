package collect

import (
	"path/filepath"
	"sort"
	"strings"

	"wire/internal/model"
)

// linkNVMeNamespaces connects an NVMe controller character device (for example
// char:nvme:nvme0 from /dev/nvme0) to the namespace devices exposed by that
// controller: block disks such as blk:nvme0n1 and NVMe generic char devices
// such as nvme-generic:ng0n1. The relationship comes from the kernel sysfs
// links (/sys/block/nvme0n1/device -> .../nvme/nvme0 and
// /sys/class/nvme-generic/ng0n1/device -> .../nvme/nvme0).
//
// It runs after devscan (so controller character nodes exist) and before
// linkModules (so driver module chains are built around the resulting graph).
func (c *collector) linkNVMeNamespaces() {
	// Index controller character devices by resolved sysfs path and basename.
	ctrlBySys := map[string]string{}
	ctrlByBase := map[string]string{}
	for _, n := range c.g.Nodes {
		if n.Kind != "chardev" || n.Attrs == nil {
			continue
		}
		sys := strings.TrimPrefix(n.Attrs["sysfs"], "/")
		if sys == "" {
			continue
		}
		ctrlBySys[sys] = n.ID
		ctrlByBase[filepath.Base(sys)] = n.ID
	}
	findController := func(real string) string {
		real = strings.TrimPrefix(real, "/")
		if real == "" {
			return ""
		}
		if id := ctrlBySys[real]; id != "" {
			return id
		}
		return ctrlByBase[filepath.Base(real)]
	}

	// Namespace block disks (whole NVMe disks, not partitions).
	var diskNames []string
	for name, bi := range c.blockBySys {
		if bi != nil && bi.kind == "disk" && strings.HasPrefix(name, "nvme") {
			diskNames = append(diskNames, name)
		}
	}
	sort.Strings(diskNames)
	for _, name := range diskNames {
		bi := c.blockBySys[name]
		real := c.sysReal("class/block/" + name + "/device")
		ctrlID := findController(real)
		if ctrlID == "" || ctrlID == bi.id {
			continue
		}
		ctrlName := filepath.Base(strings.TrimPrefix(real, "/"))
		c.g.AddEdge(ctrlID, bi.id, "namespace disk", model.ClassData, "nvme-namespace")
		c.g.SetAttr(bi.id, "controller", ctrlName)
	}

	// NVMe generic character devices (for example /dev/ng0n1) sit below the
	// same controller in sysfs.
	var genericIDs []string
	for _, n := range c.g.Nodes {
		if n.Kind == "nvme-generic" {
			genericIDs = append(genericIDs, n.ID)
		}
	}
	sort.Strings(genericIDs)
	for _, id := range genericIDs {
		n := c.g.Node(id)
		if n == nil || n.Attrs == nil {
			continue
		}
		sysfs := strings.TrimPrefix(n.Attrs["sysfs"], "/")
		sysfs = strings.TrimPrefix(sysfs, "sys/")
		if sysfs == "" {
			continue
		}
		real := c.sysReal(sysfs + "/device")
		ctrlID := findController(real)
		if ctrlID == "" || ctrlID == id {
			continue
		}
		ctrlName := filepath.Base(strings.TrimPrefix(real, "/"))
		c.g.AddEdge(ctrlID, id, "generic namespace", model.ClassData, "nvme-namespace")
		c.g.SetAttr(id, "controller", ctrlName)
	}
}
