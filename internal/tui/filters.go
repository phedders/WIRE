package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"wire/internal/filter"
	"wire/internal/model"
)

func tuiFilterDisplay(f filter.Filter) string {
	d := f.Display
	if d == "" {
		d = f.Field
	}
	return d
}

func (m *tuiModel) filterAllows(n *model.Node) bool {
	return filter.Allowed(m.filters, n)
}

func (m *tuiModel) addFilter(f filter.Filter) {
	before := len(m.filters)
	m.filters = filter.Add(m.filters, f)
	if len(m.filters) == before {
		m.status = "Filter already active: " + f.Describe() + "."
		return
	}
	m.status = "Filter added: " + f.Describe() + "."
	m.rebuildList()
	m.ensureListVisible()
	m.detailOffset = 0
}

func (m *tuiModel) removeFilter(idx int) {
	if idx < 0 || idx >= len(m.filters) {
		return
	}
	removed := m.filters[idx]
	m.filters = filter.Remove(m.filters, idx)
	if m.filterEditorSel >= len(m.filters) && m.filterEditorSel > 0 {
		m.filterEditorSel = len(m.filters) - 1
	}
	m.status = "Removed filter: " + removed.Describe() + "."
	m.rebuildList()
	m.ensureListVisible()
	m.detailOffset = 0
}

func (m *tuiModel) toggleFilterMode(idx int) {
	if idx < 0 || idx >= len(m.filters) {
		return
	}
	m.filters = filter.ToggleMode(m.filters, idx)
	m.status = "Filter updated: " + m.filters[idx].Describe() + "."
	m.rebuildList()
	m.ensureListVisible()
	m.detailOffset = 0
}

func (m *tuiModel) clearFilters() {
	if len(m.filters) == 0 {
		m.status = "No active filters."
		return
	}
	n := len(m.filters)
	m.filters = nil
	m.filterEditorSel = 0
	m.filterEditorOffset = 0
	m.status = fmt.Sprintf("Cleared %d filter(s).", n)
	m.rebuildList()
	m.ensureListVisible()
	m.detailOffset = 0
}

func (m *tuiModel) openFilterActionMenu(f filter.Filter) {
	display := tuiFilterDisplay(f)
	filtered := filter.FromField(f.Field, display, f.Value, true)
	m.filterMenuTitle = "Filter " + display + " = " + f.Value
	m.filterMenuNote = "Whitelist shows only matching objects; blacklist hides matching objects."
	m.filterMenuItems = []filterMenuItem{
		{label: "Whitelist  " + display + " = " + f.Value, kind: "whitelist", filter: filtered},
		{label: "Blacklist  " + display + " = " + f.Value, kind: "blacklist", filter: filtered},
		{label: "Filter editor…", kind: "editor"},
		{label: fmt.Sprintf("Clear all filters (%d)", len(m.filters)), kind: "clear"},
	}
	m.filterMenuSel = 0
	m.filterMenuOffset = 0
	m.mode = "filter"
}

func (m *tuiModel) openListFilterFieldMenu(n *model.Node) {
	if n == nil {
		return
	}
	title := n.Label
	if title == "" {
		title = n.ID
	}
	var items []filterMenuItem
	addField := func(field, display, value string) {
		if strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\n\r") {
			return
		}
		items = append(items, filterMenuItem{
			label:  display + " = " + value,
			kind:   "field",
			filter: filter.FromField(field, display, value, true),
		})
	}
	addField("kind", "Kind", n.Kind)
	addField("group", "Group", n.Group)
	addField("status", "Status", n.Status)
	addField("label", "Label", n.Label)
	addField("id", "ID", n.ID)
	for _, k := range n.SortedAttrKeys() {
		v := n.Attrs[k]
		if v == "" || strings.ContainsAny(v, "\n\r") {
			continue
		}
		items = append(items, filterMenuItem{
			label:  model.AttrDisplayName(k) + " = " + v,
			kind:   "field",
			filter: filter.FromAttr(k, v, true),
		})
	}
	if len(items) == 0 {
		m.status = "No filterable fields on " + title + "."
		return
	}
	m.filterMenuTitle = "Filter a field of " + title
	m.filterMenuNote = "Choose a field, then whitelist or blacklist its value."
	m.filterMenuItems = items
	m.filterMenuSel = 0
	m.filterMenuOffset = 0
	m.mode = "filter"
}

func (m *tuiModel) openFilterEditor() {
	m.mode = "filters"
	if m.filterEditorSel < 0 || m.filterEditorSel >= len(m.filters) {
		m.filterEditorSel = 0
	}
	m.filterEditorOffset = 0
	m.status = fmt.Sprintf("Filter editor — %d active filter(s).", len(m.filters))
}

func (m *tuiModel) activateFilterMenuItem(idx int) {
	if idx < 0 || idx >= len(m.filterMenuItems) {
		return
	}
	it := m.filterMenuItems[idx]
	switch it.kind {
	case "whitelist":
		f := it.filter
		f.Whitelist = true
		m.mode = "normal"
		m.addFilter(f)
	case "blacklist":
		f := it.filter
		f.Whitelist = false
		m.mode = "normal"
		m.addFilter(f)
	case "field":
		m.openFilterActionMenu(it.filter)
	case "editor":
		m.openFilterEditor()
	case "clear":
		m.mode = "normal"
		m.clearFilters()
	}
}

func (m *tuiModel) updateFilterMenu(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.mode = "normal"
		m.status = "Filter menu closed."
	case "up", "k":
		if m.filterMenuSel > 0 {
			m.filterMenuSel--
		}
	case "down", "j":
		if m.filterMenuSel < len(m.filterMenuItems)-1 {
			m.filterMenuSel++
		}
	case "home":
		m.filterMenuSel = 0
	case "end":
		if len(m.filterMenuItems) > 0 {
			m.filterMenuSel = len(m.filterMenuItems) - 1
		}
	case "enter", "return", " ":
		m.activateFilterMenuItem(m.filterMenuSel)
	case "w":
		if m.filterMenuSel < len(m.filterMenuItems) {
			it := m.filterMenuItems[m.filterMenuSel]
			if it.kind == "field" || it.kind == "whitelist" || it.kind == "blacklist" {
				f := it.filter
				f.Whitelist = true
				m.mode = "normal"
				m.addFilter(f)
			}
		}
	case "b":
		if m.filterMenuSel < len(m.filterMenuItems) {
			it := m.filterMenuItems[m.filterMenuSel]
			if it.kind == "field" || it.kind == "whitelist" || it.kind == "blacklist" {
				f := it.filter
				f.Whitelist = false
				m.mode = "normal"
				m.addFilter(f)
			}
		}
	}
	return m, nil
}

func (m *tuiModel) updateFilterEditor(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if isPageDownKey(msg) {
		m.filterEditorSel = minInt(maxInt(0, len(m.filters)-1), m.filterEditorSel+5)
		return m, nil
	}
	if isPageUpKey(msg) {
		m.filterEditorSel = maxInt(0, m.filterEditorSel-5)
		return m, nil
	}
	switch msg.String() {
	case "esc", "q", "F", "shift+f":
		m.mode = "normal"
		m.status = "Filter editor closed."
	case "up", "k":
		if m.filterEditorSel > 0 {
			m.filterEditorSel--
		}
	case "down", "j":
		if m.filterEditorSel < len(m.filters)-1 {
			m.filterEditorSel++
		}
	case "home":
		m.filterEditorSel = 0
	case "end":
		if len(m.filters) > 0 {
			m.filterEditorSel = len(m.filters) - 1
		}
	case "w", " ":
		if len(m.filters) > 0 {
			m.toggleFilterMode(m.filterEditorSel)
		}
	case "d", "delete", "backspace", "x":
		if len(m.filters) > 0 {
			m.removeFilter(m.filterEditorSel)
		}
	case "c":
		m.clearFilters()
	}
	return m, nil
}

func (m *tuiModel) filterMenuLines(w, h int) []string {
	accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#38bdf8"))
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8"))
	lines := []string{
		accent.Render(ansi.Truncate(" "+m.filterMenuTitle, w, "…")),
		muted.Render(ansi.Truncate(" "+m.filterMenuNote, w, "…")),
		"",
	}
	if len(m.filterMenuItems) == 0 {
		return lines
	}
	if m.filterMenuSel < 0 {
		m.filterMenuSel = 0
	}
	if m.filterMenuSel >= len(m.filterMenuItems) {
		m.filterMenuSel = len(m.filterMenuItems) - 1
	}
	avail := h - len(lines)
	if avail < 1 {
		avail = 1
	}
	footer := len(m.filterMenuItems) > avail
	if footer && avail > 1 {
		avail--
	}
	if m.filterMenuSel < m.filterMenuOffset {
		m.filterMenuOffset = m.filterMenuSel
	}
	if m.filterMenuSel >= m.filterMenuOffset+avail {
		m.filterMenuOffset = m.filterMenuSel - avail + 1
	}
	maxOff := len(m.filterMenuItems) - avail
	if maxOff < 0 {
		maxOff = 0
	}
	if m.filterMenuOffset > maxOff {
		m.filterMenuOffset = maxOff
	}
	if m.filterMenuOffset < 0 {
		m.filterMenuOffset = 0
	}
	for i := m.filterMenuOffset; i < len(m.filterMenuItems) && i < m.filterMenuOffset+avail; i++ {
		it := m.filterMenuItems[i]
		prefix := "  "
		if i == m.filterMenuSel {
			prefix = "▸ "
		}
		label := it.label
		if it.kind == "whitelist" {
			label = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#34d399")).Render(label)
		} else if it.kind == "blacklist" {
			label = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#f87171")).Render(label)
		}
		line := prefix + label
		if i == m.filterMenuSel {
			lines = append(lines, lipgloss.NewStyle().Background(lipgloss.Color("#17324d")).Bold(true).Width(w).Render(ansi.Truncate(line, w, "…")))
		} else {
			lines = append(lines, ansi.Truncate(line, w, "…"))
		}
	}
	if footer && len(lines) < h {
		foot := fmt.Sprintf("  %d–%d of %d · ↑↓/j/k · Enter choose · Esc close", m.filterMenuOffset+1, minInt(len(m.filterMenuItems), m.filterMenuOffset+avail), len(m.filterMenuItems))
		lines = append(lines, muted.Render(ansi.Truncate(foot, w, "…")))
	}
	return lines
}

func (m *tuiModel) filterEditorLines(w, h int) []string {
	accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#38bdf8"))
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8"))
	lines := []string{
		accent.Render(ansi.Truncate(fmt.Sprintf(" FILTER EDITOR · %d active", len(m.filters)), w, "…")),
		muted.Render(ansi.Truncate(" Whitelist = only matches; blacklist = hide matches. Right-click detail fields to add.", w, "…")),
		"",
	}
	if len(m.filters) == 0 {
		lines = append(lines, muted.Render(ansi.Truncate(" No active filters.", w, "…")))
		return lines
	}
	if m.filterEditorSel < 0 {
		m.filterEditorSel = 0
	}
	if m.filterEditorSel >= len(m.filters) {
		m.filterEditorSel = len(m.filters) - 1
	}
	avail := h - len(lines) - 1
	if avail < 1 {
		avail = 1
	}
	if m.filterEditorSel < m.filterEditorOffset {
		m.filterEditorOffset = m.filterEditorSel
	}
	if m.filterEditorSel >= m.filterEditorOffset+avail {
		m.filterEditorOffset = m.filterEditorSel - avail + 1
	}
	maxOff := len(m.filters) - avail
	if maxOff < 0 {
		maxOff = 0
	}
	if m.filterEditorOffset > maxOff {
		m.filterEditorOffset = maxOff
	}
	if m.filterEditorOffset < 0 {
		m.filterEditorOffset = 0
	}
	for i := m.filterEditorOffset; i < len(m.filters) && i < m.filterEditorOffset+avail && len(lines) < h-1; i++ {
		f := m.filters[i]
		badge := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#34d399")).Render("[W]")
		if !f.Whitelist {
			badge = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#f87171")).Render("[B]")
		}
		label := fmt.Sprintf(" %s %s = %s", badge, tuiFilterDisplay(f), f.Value)
		if i == m.filterEditorSel {
			lines = append(lines, lipgloss.NewStyle().Background(lipgloss.Color("#17324d")).Bold(true).Width(w).Render("▸"+ansi.Truncate(label, w-1, "…")))
		} else {
			lines = append(lines, " "+ansi.Truncate(label, w-1, "…"))
		}
	}
	if len(lines) < h {
		foot := fmt.Sprintf(" %d–%d / %d · ↑↓ select · w/space toggle · d/Del remove · c clear all · Esc close",
			m.filterEditorOffset+1, minInt(len(m.filters), m.filterEditorOffset+avail), len(m.filters))
		lines = append(lines, muted.Render(ansi.Truncate(foot, w, "…")))
	}
	return lines
}
