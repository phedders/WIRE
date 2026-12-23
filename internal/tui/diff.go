package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"wire/internal/diff"
	"wire/internal/gitstore"
	"wire/internal/model"
	"wire/internal/render"
)

func tuiDiffSnapshotMeta(l *gitstore.Loaded) diff.Snapshot {
	s := diff.Snapshot{
		Commit:    l.Commit.Hash,
		Short:     l.Commit.Short,
		Subject:   l.Commit.Subject,
		Author:    l.Commit.Author,
		Hostname:  l.Graph.Hostname,
		Kernel:    l.Graph.Kernel,
		OS:        l.Graph.OS,
		Generator: l.Graph.Generator,
		Nodes:     len(l.Graph.Nodes),
		Edges:     len(l.Graph.Edges),
	}
	if !l.Commit.Date.IsZero() {
		s.Date = l.Commit.Date.Format(time.RFC3339)
	}
	if !l.Graph.GeneratedAt.IsZero() {
		s.GeneratedAt = l.Graph.GeneratedAt.Format(time.RFC3339)
	}
	return s
}

// openDiff loads two commits and enters the scrollable snapshot diff viewer.
func (m *tuiModel) openDiff(base, target string) {
	if m.gitRepo == "" {
		m.status = "No Git history loaded — start WIRE with --git DIR to compare commits."
		return
	}
	fromLoaded, err := gitstore.Load(m.gitRepo, base)
	if err != nil {
		m.status = "Diff: " + err.Error()
		return
	}
	toLoaded, err := gitstore.Load(m.gitRepo, target)
	if err != nil {
		m.status = "Diff: " + err.Error()
		return
	}
	rep := diff.Compare(tuiDiffSnapshotMeta(fromLoaded), tuiDiffSnapshotMeta(toLoaded), fromLoaded.Graph, toLoaded.Graph)
	m.diffReport = &rep
	m.diffScroll = 0
	m.diffLines = nil
	m.diffWidth = 0
	m.mode = "diff"
	m.historyDiffPick = false
	m.status = fmt.Sprintf("Diff %s → %s: nodes +%d -%d ~%d · edges +%d -%d ~%d.",
		fromLoaded.Commit.Short, toLoaded.Commit.Short,
		rep.Summary.NodesAdded, rep.Summary.NodesRemoved, rep.Summary.NodesChanged,
		rep.Summary.EdgesAdded, rep.Summary.EdgesRemoved, rep.Summary.EdgesChanged)
}

func (m *tuiModel) scrollDiff(delta int) {
	m.diffScroll += delta
	if m.diffScroll < 0 {
		m.diffScroll = 0
	}
	maxScroll := len(m.diffLines) - m.diffVisible
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.diffScroll > maxScroll {
		m.diffScroll = maxScroll
	}
}

func (m *tuiModel) updateDiff(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	page := m.diffVisible - 1
	if page < 1 {
		page = 10
	}
	if isPageDownKey(msg) {
		m.scrollDiff(page)
		return m, nil
	}
	if isPageUpKey(msg) {
		m.scrollDiff(-page)
		return m, nil
	}
	switch msg.String() {
	case "esc", "q", "D", "shift+d":
		m.mode = "normal"
		m.diffReport = nil
		m.diffLines = nil
		m.status = "Diff closed."
	case "h":
		m.mode = "normal"
		m.diffReport = nil
		m.diffLines = nil
		m.openHistory()
	case "up", "k":
		m.scrollDiff(-1)
	case "down", "j":
		m.scrollDiff(1)
	case "home":
		m.diffScroll = 0
	case "end":
		maxScroll := len(m.diffLines) - m.diffVisible
		if maxScroll < 0 {
			maxScroll = 0
		}
		m.diffScroll = maxScroll
	}
	return m, nil
}

func (m *tuiModel) diffOverviewLines(w, h int) []string {
	accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#38bdf8"))
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8"))
	green := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#34d399"))
	red := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#f87171"))
	amber := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24"))
	var lines []string
	lines = append(lines, accent.Render(ansi.Truncate(" Snapshot diff", w, "…")))
	if m.diffReport == nil {
		return append(lines, muted.Render("  (no diff loaded)"))
	}
	rep := *m.diffReport
	from := rep.From.Short
	if from == "" {
		from = rep.From.Commit
	}
	to := rep.To.Short
	if to == "" {
		to = rep.To.Commit
	}
	lines = append(lines, muted.Render(ansi.Truncate(" "+from+" → "+to, w, "…")))
	if rep.From.Subject != "" {
		lines = append(lines, muted.Render(ansi.Truncate(" from: "+rep.From.Subject, w, "…")))
	}
	if rep.To.Subject != "" {
		lines = append(lines, muted.Render(ansi.Truncate(" to:   "+rep.To.Subject, w, "…")))
	}
	lines = append(lines, "")
	s := rep.Summary
	lines = append(lines, " "+green.Render(fmt.Sprintf("+%d", s.NodesAdded))+" "+red.Render(fmt.Sprintf("-%d", s.NodesRemoved))+" "+amber.Render(fmt.Sprintf("~%d", s.NodesChanged))+muted.Render(" nodes"))
	lines = append(lines, " "+green.Render(fmt.Sprintf("+%d", s.EdgesAdded))+" "+red.Render(fmt.Sprintf("-%d", s.EdgesRemoved))+" "+amber.Render(fmt.Sprintf("~%d", s.EdgesChanged))+muted.Render(" edges"))
	if rep.Empty() {
		lines = append(lines, "", " "+green.Render("No differences between the two snapshots."))
	} else {
		lines = append(lines, "")
		if groups := rep.GroupCounts(); len(groups) > 0 {
			lines = append(lines, muted.Render(" Groups"))
			for _, gc := range groups {
				parts := ""
				if gc.Added > 0 {
					parts += " " + green.Render(fmt.Sprintf("+%d", gc.Added))
				}
				if gc.Removed > 0 {
					parts += " " + red.Render(fmt.Sprintf("-%d", gc.Removed))
				}
				if gc.Changed > 0 {
					parts += " " + amber.Render(fmt.Sprintf("~%d", gc.Changed))
				}
				lines = append(lines, "  "+gc.Group+parts)
			}
		}
	}
	lines = append(lines, "", muted.Render(" Legend: + added · − removed · ~ changed"), "", muted.Render(" ↑↓/PgUp/PgDn scroll right pane"), muted.Render(" Home/End top/bottom · mouse wheel"), muted.Render(" Esc or D closes diff"))
	for len(lines) < h {
		lines = append(lines, "")
	}
	if len(lines) > h {
		lines = lines[:h]
	}
	return lines
}

func (m *tuiModel) ensureDiffLines(w int) {
	if m.diffReport == nil {
		m.diffLines = nil
		m.diffWidth = w
		return
	}
	if m.diffLines != nil && m.diffWidth == w {
		return
	}
	m.diffLines = buildDiffTUIlLines(*m.diffReport, w)
	m.diffWidth = w
}

func (m *tuiModel) diffContentLines(w, h int) []string {
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8"))
	if m.diffReport == nil {
		return []string{muted.Render("  (no diff loaded — press D to choose a commit to compare)")}
	}
	m.ensureDiffLines(w)
	contentRows := h
	footer := false
	if len(m.diffLines) > h && h > 1 {
		contentRows = h - 1
		footer = true
	}
	m.diffVisible = contentRows
	maxScroll := len(m.diffLines) - contentRows
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.diffScroll > maxScroll {
		m.diffScroll = maxScroll
	}
	if m.diffScroll < 0 {
		m.diffScroll = 0
	}
	start := m.diffScroll
	end := minInt(len(m.diffLines), start+contentRows)
	lines := make([]string, 0, h)
	for _, ln := range m.diffLines[start:end] {
		if ansi.StringWidth(ln) > w-1 {
			lines = append(lines, " "+ansi.Truncate(ln, w-2, "…"))
		} else {
			lines = append(lines, " "+ln)
		}
	}
	if footer && len(lines) < h {
		foot := fmt.Sprintf("── %d–%d / %d ── ↑↓ PgUp/PgDn wheel scroll · Esc close", start+1, end, len(m.diffLines))
		lines = append(lines, muted.Render(ansi.Truncate(foot, w, "…")))
	}
	return lines
}

func buildDiffTUIlLines(rep diff.Report, w int) []string {
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8"))
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color("#697b98"))
	textCol := lipgloss.NewStyle().Foreground(lipgloss.Color("#e2e8f0"))
	whiteBold := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#f8fafc"))
	green := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#34d399"))
	red := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#f87171"))
	amber := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24"))
	accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#38bdf8"))
	var lines []string

	appendWrapped := func(prefixStyled, text string, style lipgloss.Style) {
		prefixW := ansi.StringWidth(prefixStyled)
		room := w - prefixW
		if room < 8 {
			room = 8
		}
		parts := wrapPlain(text, room, "")
		for i, part := range parts {
			if i == 0 {
				lines = append(lines, prefixStyled+style.Render(part))
			} else if part == "" {
				lines = append(lines, "")
			} else {
				lines = append(lines, strings.Repeat(" ", prefixW)+style.Render(part))
			}
		}
	}

	from := rep.From.Short
	if from == "" {
		from = rep.From.Commit
	}
	to := rep.To.Short
	if to == "" {
		to = rep.To.Commit
	}
	lines = append(lines, accent.Render(ansi.Truncate("Snapshot diff", w, "…")))
	appendWrapped(muted.Render("from: "), from+"  "+rep.From.Subject, muted)
	appendWrapped(muted.Render("to:   "), to+"  "+rep.To.Subject, muted)
	if rep.From.Hostname != "" || rep.To.Hostname != "" {
		appendWrapped("", fmt.Sprintf("%s → %s", rep.From.Hostname, rep.To.Hostname), muted)
	}
	lines = append(lines, "")

	s := rep.Summary
	summary := green.Render(fmt.Sprintf("+%d", s.NodesAdded)) + " " + red.Render(fmt.Sprintf("-%d", s.NodesRemoved)) + " " + amber.Render(fmt.Sprintf("~%d", s.NodesChanged)) + muted.Render(" nodes · ") +
		green.Render(fmt.Sprintf("+%d", s.EdgesAdded)) + " " + red.Render(fmt.Sprintf("-%d", s.EdgesRemoved)) + " " + amber.Render(fmt.Sprintf("~%d", s.EdgesChanged)) + muted.Render(" edges")
	lines = append(lines, summary)
	if rep.Empty() {
		lines = append(lines, "", green.Render("No differences between the two snapshots."))
		return lines
	}
	if groups := rep.GroupCounts(); len(groups) > 0 {
		var parts []string
		for _, gc := range groups {
			bit := gc.Group
			if gc.Added > 0 {
				bit += fmt.Sprintf(" +%d", gc.Added)
			}
			if gc.Removed > 0 {
				bit += fmt.Sprintf(" -%d", gc.Removed)
			}
			if gc.Changed > 0 {
				bit += fmt.Sprintf(" ~%d", gc.Changed)
			}
			parts = append(parts, bit)
		}
		appendWrapped(muted.Render("groups: "), strings.Join(parts, "  "), muted)
	}

	section := func(title string, style lipgloss.Style, n int) {
		if n == 0 {
			return
		}
		lines = append(lines, "")
		lines = append(lines, style.Render(fmt.Sprintf("━━ %s (%d) ━━", title, n)))
	}
	styleForGroup := func(group string) lipgloss.Color {
		return groupLip(group)
	}
	nodePrefix := func(markerStyled string, n *model.Node) string {
		grp := n.Group
		if grp == "" {
			grp = "other"
		}
		return markerStyled + " " + lipgloss.NewStyle().Foreground(styleForGroup(grp)).Render(render.KindGlyph(n.Kind)) + " " +
			whiteBold.Render(n.Label) + " " + muted.Render(fmt.Sprintf("[%s/%s] %s ", grp, n.Kind, n.ID))
	}
	edgePrefix := func(markerStyled string, e *model.Edge) string {
		via := strings.Join(nonEmptyStrings(e.Label, e.Class, e.Kind), " | ")
		return markerStyled + " " + textCol.Render(e.From+" --["+via+"]--> "+e.To)
	}
	changeValue := func(v string) string {
		if v == "" {
			return "(none)"
		}
		return v
	}
	writeChanges := func(changes []diff.Change) {
		for _, ch := range changes {
			if strings.Contains(ch.From, "\n") || strings.Contains(ch.To, "\n") {
				lines = append(lines, "    "+amber.Render(ch.Field+":"))
				lines = append(lines, "      "+dim.Render("from:"))
				for _, ln := range strings.Split(ch.From, "\n") {
					appendWrapped("        ", ln, textCol)
				}
				lines = append(lines, "      "+dim.Render("to:"))
				for _, ln := range strings.Split(ch.To, "\n") {
					appendWrapped("        ", ln, textCol)
				}
				continue
			}
			appendWrapped("    "+amber.Render(ch.Field+": ")+dim.Render(changeValue(ch.From)+" → "), changeValue(ch.To), textCol)
		}
	}

	section("NODES ADDED", green, len(rep.Nodes.Added))
	for _, n := range rep.Nodes.Added {
		appendWrapped(nodePrefix(green.Render("+"), n), strings.Join(nonEmptyStrings(n.Title, n.Subtitle), " · "), muted)
	}
	section("NODES REMOVED", red, len(rep.Nodes.Removed))
	for _, n := range rep.Nodes.Removed {
		appendWrapped(nodePrefix(red.Render("-"), n), strings.Join(nonEmptyStrings(n.Title, n.Subtitle), " · "), muted)
	}
	section("NODES CHANGED", amber, len(rep.Nodes.Changed))
	for _, c := range rep.Nodes.Changed {
		n := c.After
		if n == nil {
			n = c.Before
		}
		if n == nil {
			n = &model.Node{ID: c.ID, Kind: c.Kind, Label: c.Label}
		}
		lines = append(lines, nodePrefix(amber.Render("~"), n))
		writeChanges(c.Changes)
	}

	section("EDGES ADDED", green, len(rep.Edges.Added))
	for _, e := range rep.Edges.Added {
		if e != nil {
			appendWrapped(edgePrefix(green.Render("+"), e), "", textCol)
		}
	}
	section("EDGES REMOVED", red, len(rep.Edges.Removed))
	for _, e := range rep.Edges.Removed {
		if e != nil {
			appendWrapped(edgePrefix(red.Render("-"), e), "", textCol)
		}
	}
	section("EDGES CHANGED", amber, len(rep.Edges.Changed))
	for _, c := range rep.Edges.Changed {
		e := c.After
		if e == nil {
			e = c.Before
		}
		if e != nil {
			lines = append(lines, edgePrefix(amber.Render("~"), e))
		}
		writeChanges(c.Changes)
	}
	return lines
}

func nonEmptyStrings(parts ...string) []string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
