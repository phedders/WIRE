package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"wire/internal/gitstore"
)

func compareBranchMatches(b gitstore.Branch, q string) bool {
	if q == "" {
		return true
	}
	c := b.Commit
	hay := strings.ToLower(strings.Join([]string{
		b.Name, c.Hash, c.Short, c.Author, c.Email,
		c.Date.Format(time.RFC3339), c.Date.Local().Format("2006-01-02 15:04"), c.Subject,
	}, " "))
	return strings.Contains(hay, q)
}

func (m *tuiModel) compareFiltered() []gitstore.Branch {
	q := strings.ToLower(strings.TrimSpace(m.compareQuery))
	if q == "" {
		return m.compareBranches
	}
	out := make([]gitstore.Branch, 0, len(m.compareBranches))
	for _, b := range m.compareBranches {
		if compareBranchMatches(b, q) {
			out = append(out, b)
		}
	}
	return out
}

func (m *tuiModel) clampCompareSel(n int) {
	if n <= 0 {
		m.compareSel, m.compareOffset = 0, 0
		return
	}
	if m.compareSel < 0 {
		m.compareSel = 0
	}
	if m.compareSel >= n {
		m.compareSel = n - 1
	}
}

func (m *tuiModel) openCompare() {
	if m.gitRepo == "" {
		m.status = "No Git history loaded — start WIRE with --git DIR to compare branches."
		return
	}
	branches, err := gitstore.ListBranches(m.gitRepo)
	if err != nil {
		m.status = "Branch compare: " + err.Error()
		return
	}
	if len(branches) == 0 {
		m.status = "Branch compare: repository has no branches."
		return
	}
	m.compareBranches = branches
	m.mode = "compare"
	m.compareQuery = ""
	m.compareOffset = 0
	m.compareSel = 0
	m.compareBase = ""
	m.historyDiffPick = false
	for i, b := range m.compareFiltered() {
		if b.Commit.Hash == m.gitCommit {
			m.compareSel = i
			break
		}
	}
	m.status = "Branch compare: type to filter, ↑↓ move, Enter selects base then compares, b sets base, Esc/C closes."
}

func (m *tuiModel) closeCompare() {
	m.mode = "normal"
	m.compareBase = ""
	m.status = "Branch compare closed."
}

func (m *tuiModel) compareSelectedBranch() string {
	filtered := m.compareFiltered()
	m.clampCompareSel(len(filtered))
	if len(filtered) == 0 {
		return ""
	}
	return filtered[m.compareSel].Name
}

func (m *tuiModel) moveCompareSel(delta int) {
	m.compareSel += delta
	m.clampCompareSel(len(m.compareFiltered()))
}

func (m *tuiModel) markCompareBase() {
	name := m.compareSelectedBranch()
	if name == "" {
		m.status = "No highlighted branch to set as compare base."
		return
	}
	m.compareBase = name
	m.status = "Compare base set to " + name + " — choose the second branch and press Enter."
}

func (m *tuiModel) chooseCompareBranch(name string) {
	if name == "" {
		return
	}
	if m.compareBase == "" {
		m.compareBase = name
		m.status = "Base branch selected: " + name + " — choose a second branch to compare (Enter); b changes base."
		return
	}
	if name == m.compareBase {
		m.status = "Base and target branch are the same; choose a different branch."
		return
	}
	base := m.compareBase
	m.compareBase = ""
	m.openBranchDiff(base, name)
}

func (m *tuiModel) openBranchDiff(base, target string) {
	if m.gitRepo == "" {
		m.status = "No Git history loaded — start WIRE with --git DIR to compare branches."
		return
	}
	m.openDiff("refs/heads/"+base, "refs/heads/"+target)
	if m.mode != "diff" || m.diffReport == nil {
		return
	}
	if !strings.HasPrefix(m.diffReport.From.Subject, "branch ") {
		m.diffReport.From.Subject = "branch " + base + " · " + m.diffReport.From.Subject
	}
	if !strings.HasPrefix(m.diffReport.To.Subject, "branch ") {
		m.diffReport.To.Subject = "branch " + target + " · " + m.diffReport.To.Subject
	}
	m.diffLines = nil
	m.diffWidth = 0
	rep := m.diffReport
	m.status = fmt.Sprintf("Branch diff %s → %s: nodes +%d -%d ~%d · edges +%d -%d ~%d.",
		base, target, rep.Summary.NodesAdded, rep.Summary.NodesRemoved, rep.Summary.NodesChanged,
		rep.Summary.EdgesAdded, rep.Summary.EdgesRemoved, rep.Summary.EdgesChanged)
}

func (m *tuiModel) updateCompare(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	filtered := m.compareFiltered()
	page := maxInt(1, m.listRows())
	if isPageDownKey(msg) {
		m.moveCompareSel(page)
		return m, nil
	}
	if isPageUpKey(msg) {
		m.moveCompareSel(-page)
		return m, nil
	}
	switch msg.String() {
	case "up", "k":
		m.moveCompareSel(-1)
		return m, nil
	case "down", "j":
		m.moveCompareSel(1)
		return m, nil
	case "home":
		m.compareSel = 0
		m.clampCompareSel(len(filtered))
		return m, nil
	case "end":
		m.compareSel = len(filtered) - 1
		m.clampCompareSel(len(filtered))
		return m, nil
	case "b", "ctrl+b":
		m.markCompareBase()
		return m, nil
	case "d", "ctrl+d":
		if m.compareBase != "" {
			m.chooseCompareBranch(m.compareSelectedBranch())
		}
		return m, nil
	case "esc", "q", "C", "shift+c":
		m.closeCompare()
		return m, nil
	}
	switch msg.Type {
	case tea.KeyEnter:
		m.chooseCompareBranch(m.compareSelectedBranch())
	case tea.KeyBackspace:
		r := []rune(m.compareQuery)
		if len(r) > 0 {
			m.compareQuery = string(r[:len(r)-1])
			m.compareSel = 0
			m.compareOffset = 0
		}
	case tea.KeyCtrlU:
		m.compareQuery = ""
		m.compareSel = 0
		m.compareOffset = 0
	default:
		if len(msg.Runes) > 0 {
			m.compareQuery += string(msg.Runes)
			m.compareSel = 0
			m.compareOffset = 0
		}
	}
	return m, nil
}

func (m *tuiModel) compareLines(w, h int) []string {
	bold := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24"))
	accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#38bdf8"))
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8"))
	selected := lipgloss.NewStyle().Background(lipgloss.Color("#17324d")).Bold(true).Foreground(lipgloss.Color("#f8fafc"))
	filtered := m.compareFiltered()
	m.clampCompareSel(len(filtered))
	baseLabel := m.compareBase
	if baseLabel == "" {
		baseLabel = "(choose first)"
	}
	lines := []string{
		bold.Render(ansi.Truncate(" Branch compare — select two branches to diff", w, "…")),
		muted.Render(ansi.Truncate(fmt.Sprintf(" %s · %d/%d branches · base %s", m.gitRepo, len(filtered), len(m.compareBranches), baseLabel), w, "…")),
		accent.Render(ansi.Truncate(" Filter: "+m.compareQuery+"█", w, "…")),
	}
	if len(filtered) == 0 {
		return append(lines, muted.Render("  (no branches match this filter)"))
	}
	avail := h - len(lines)
	if avail < 1 {
		avail = 1
	}
	footer := len(filtered) > avail
	if footer && avail > 1 {
		avail--
	}
	if m.compareSel < m.compareOffset {
		m.compareOffset = m.compareSel
	}
	if m.compareSel >= m.compareOffset+avail {
		m.compareOffset = m.compareSel - avail + 1
	}
	maxOff := len(filtered) - avail
	if maxOff < 0 {
		maxOff = 0
	}
	if m.compareOffset > maxOff {
		m.compareOffset = maxOff
	}
	if m.compareOffset < 0 {
		m.compareOffset = 0
	}
	for i := m.compareOffset; i < len(filtered) && i < m.compareOffset+avail && len(lines) < h; i++ {
		b := filtered[i]
		mark := "  "
		if b.Name == m.compareBase {
			mark = "◆ "
		} else if b.Commit.Hash == m.gitCommit {
			mark = "● "
		}
		date := b.Commit.Date.Local().Format("2006-01-02 15:04")
		name := ansi.Truncate(b.Name, 30, "…")
		plain := fmt.Sprintf("%s%-30s %-8s %s  %s", mark, name, b.Commit.Short, date, b.Commit.Subject)
		if i == m.compareSel {
			lines = append(lines, selected.Width(w).Render("▸ "+ansi.Truncate(plain, w-2, "…")))
		} else {
			lines = append(lines, "  "+ansi.Truncate(plain, w-2, "…"))
		}
	}
	if footer && len(lines) < h {
		foot := fmt.Sprintf("  %d–%d of %d · type to filter · ↑↓/PgUp/PgDn · Enter select/compare · b base · Esc close",
			m.compareOffset+1, minInt(len(filtered), m.compareOffset+avail), len(filtered))
		lines = append(lines, muted.Render(ansi.Truncate(foot, w, "…")))
	}
	return lines
}

func (m *tuiModel) clickCompareRow(row int) {
	filtered := m.compareFiltered()
	idx := m.compareOffset + row
	if idx < 0 || idx >= len(filtered) {
		return
	}
	m.compareSel = idx
	m.chooseCompareBranch(filtered[idx].Name)
}
