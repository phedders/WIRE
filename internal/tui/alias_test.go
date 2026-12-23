package tui

import (
	"testing"

	"wire/internal/model"
)

func tuiAliasGraph() *model.Graph {
	g := model.New()
	add := func(id, kind, group, label, target string) {
		n := &model.Node{ID: id, Kind: kind, Group: group, Label: label}
		if target != "" {
			n.Attrs = map[string]string{"target": target}
		}
		g.AddNode(n)
	}
	add("disk", "disk", model.GroupStorage, "nvme0n1", "")
	add("pci", "pci", model.GroupHardware, "0000:01:00.0", "")
	add("al-block", "alias", model.GroupNaming, "block/259:0", "disk")
	add("al-char", "alias", model.GroupNaming, "char/244:0", "pci")
	g.AddEdge("al-block", "disk", "alias of", model.ClassInfo, "alias")
	g.AddEdge("al-char", "pci", "alias of", model.ClassInfo, "alias")
	g.Finalize()
	return g
}

func TestTUIAliasesRequireVisibleTargets(t *testing.T) {
	g := tuiAliasGraph()
	m := newTestTUIModel(g)
	m.showAliases = true

	// Storage tab + aliases: the block alias target is visible, the hardware
	// alias target is not, so the char alias is pruned.
	m.tabIndex = 1 // Storage
	m.rebuildList()
	checkTUIVisible(t, m, "disk", "al-block")

	// Aliases tab is a standalone naming index: all aliases appear, no targets.
	m.tabIndex = 8 // Aliases
	m.rebuildList()
	checkTUIVisible(t, m, "al-block", "al-char")

	// Hardware tab shows only the hardware alias, not the storage one.
	m.tabIndex = 6 // HW
	m.rebuildList()
	checkTUIVisible(t, m, "pci", "al-char")

	// All tab shows both targets and both aliases.
	m.tabIndex = 0
	m.rebuildList()
	checkTUIVisible(t, m, "disk", "pci", "al-block", "al-char")

	// Hiding aliases still hides them everywhere.
	m.showAliases = false
	m.rebuildList()
	checkTUIVisible(t, m, "disk", "pci")
}
