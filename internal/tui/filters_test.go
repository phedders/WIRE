package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"wire/internal/filter"
	"wire/internal/model"
)

func filterTestGraph() *model.Graph {
	g := model.New()
	g.AddNode(&model.Node{ID: "sock:1", Kind: "netsocket", Group: model.GroupSockets, Label: "tcp 127.0.0.1:80",
		Status: "listen", Attrs: map[string]string{"protocol": "tcp", "state": "LISTEN"}})
	g.AddNode(&model.Node{ID: "sock:2", Kind: "netsocket", Group: model.GroupSockets, Label: "tcp 127.0.0.1:80 → x",
		Status: "established", Attrs: map[string]string{"protocol": "tcp", "state": "ESTABLISHED"}})
	g.AddNode(&model.Node{ID: "blk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda"})
	g.Finalize()
	return g
}

func visibleFilterIDs(m *tuiModel) string {
	var ids []string
	for _, n := range m.visible {
		ids = append(ids, n.ID)
	}
	return strings.Join(ids, ",")
}

func TestTUIFilterWhitelistBlacklistEditorClear(t *testing.T) {
	g := filterTestGraph()
	m := newTestTUIModel(g)
	m.width, m.height = 130, 34
	m.selected = "sock:1"
	m.rebuildList()
	_ = m.View()
	var stateLink detailLink
	for _, h := range m.detailLinks {
		if h.filtered && h.filter.Field == filter.AttrField("state") && h.filter.Value == "LISTEN" {
			stateLink = h
			break
		}
	}
	if stateLink.filter.Field == "" {
		t.Fatalf("state attr filter hit missing: %+v", m.detailLinks)
	}
	leftW, _, _, bodyTop := m.paneGeometry()
	y := bodyTop + stateLink.start - m.detailOffset
	m.Update(tea.MouseMsg{X: leftW + 5, Y: y, Button: tea.MouseButtonRight, Action: tea.MouseActionPress})
	if m.mode != "filter" {
		t.Fatalf("right click attr should open filter menu, mode=%q", m.mode)
	}
	if !strings.Contains(m.filterMenuTitle, "State = LISTEN") {
		t.Errorf("filter menu title = %q", m.filterMenuTitle)
	}
	m.Update(keyRune('w'))
	if len(m.filters) != 1 || !m.filters[0].Whitelist || m.filters[0].Field != "attr:state" {
		t.Fatalf("whitelist filter = %+v", m.filters)
	}
	if m.mode != "normal" {
		t.Errorf("adding filter should close menu, mode=%q", m.mode)
	}
	if got := visibleFilterIDs(m); got != "sock:1" {
		t.Errorf("whitelist state=LISTEN visible = %q, want sock:1", got)
	}
	// Filter editor: toggle to blacklist => hide sock:1 and include other nodes.
	m.Update(keyRune('F'))
	if m.mode != "filters" {
		t.Fatalf("F should open filter editor, mode=%q", m.mode)
	}
	if view := m.View(); !strings.Contains(view, "FILTER EDITOR") || !strings.Contains(view, "State = LISTEN") {
		t.Errorf("filter editor view missing content:\n%s", view)
	}
	m.Update(keyRune('w'))
	if m.filters[0].Whitelist {
		t.Errorf("w should toggle to blacklist")
	}
	if got := visibleFilterIDs(m); got != "blk:sda,sock:2" && got != "sock:2,blk:sda" {
		t.Errorf("blacklist state=LISTEN visible = %q", got)
	}
	// Remove selected filter.
	m.Update(keyRune('d'))
	if len(m.filters) != 0 {
		t.Errorf("d should remove selected filter, filters=%+v", m.filters)
	}
	if got := visibleFilterIDs(m); len(m.visible) != 3 {
		t.Errorf("after remove visible = %q", got)
	}
	// Add two filters then clear all.
	m.openFilterActionMenu(filter.FromAttr("state", "LISTEN", true))
	m.Update(keyRune('w'))
	m.openFilterActionMenu(filter.FromAttr("protocol", "tcp", true))
	m.Update(keyRune('w'))
	if len(m.filters) != 2 {
		t.Fatalf("filters = %+v", m.filters)
	}
	m.Update(keyRune('F'))
	m.Update(keyRune('c'))
	if len(m.filters) != 0 || len(m.visible) != 3 {
		t.Errorf("c clear all: filters=%+v visible=%d", m.filters, len(m.visible))
	}
}

func TestTUIListRightClickFieldMenu(t *testing.T) {
	g := filterTestGraph()
	m := newTestTUIModel(g)
	m.width, m.height = 130, 34
	m.rebuildList()
	_, _, _, bodyTop := m.paneGeometry()
	// Right-click the first visible list row.
	m.Update(tea.MouseMsg{X: 5, Y: bodyTop + 1, Button: tea.MouseButtonRight, Action: tea.MouseActionPress})
	if m.mode != "filter" || len(m.filterMenuItems) == 0 {
		t.Fatalf("list right-click field menu mode=%q items=%d", m.mode, len(m.filterMenuItems))
	}
	// Find a field item and enter action menu; blacklist Kind = disk/...
	found := false
	for i, it := range m.filterMenuItems {
		if it.kind == "field" && it.filter.Field == "kind" {
			m.filterMenuSel = i
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("kind field missing from list filter menu: %+v", m.filterMenuItems[:minInt(5, len(m.filterMenuItems))])
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.mode != "filter" || len(m.filterMenuItems) != 4 {
		t.Fatalf("field selection should open whitelist/blacklist menu: mode=%q items=%d", m.mode, len(m.filterMenuItems))
	}
	m.Update(keyRune('b'))
	if len(m.filters) != 1 || m.filters[0].Whitelist || m.filters[0].Field != "kind" {
		t.Errorf("list blacklist filter = %+v", m.filters)
	}
}
