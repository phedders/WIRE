package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"wire/internal/extras"
	"wire/internal/gitstore"
	"wire/internal/layout"
)

func shortCommit(hash string) string {
	if len(hash) > 8 {
		return hash[:8]
	}
	return hash
}

func (m *tuiModel) currentHistoryCommit() *gitstore.Commit {
	for i := range m.historyCommits {
		if m.historyCommits[i].Hash == m.gitCommit {
			return &m.historyCommits[i]
		}
	}
	return nil
}

func historyCommitMatches(c gitstore.Commit, q string) bool {
	if q == "" {
		return true
	}
	hay := strings.ToLower(strings.Join([]string{
		c.Hash, c.Short, c.Author, c.Email, c.Date.Format(time.RFC3339),
		c.Date.Local().Format("2006-01-02 15:04"), c.Subject,
	}, " "))
	return strings.Contains(hay, q)
}

func (m *tuiModel) historyFiltered() []gitstore.Commit {
	q := strings.ToLower(strings.TrimSpace(m.historyQuery))
	if q == "" {
		return m.historyCommits
	}
	out := make([]gitstore.Commit, 0, len(m.historyCommits))
	for _, c := range m.historyCommits {
		if historyCommitMatches(c, q) {
			out = append(out, c)
		}
	}
	return out
}

func (m *tuiModel) resetHistoryFilter() {
	m.historySel = 0
	m.historyOffset = 0
}

func (m *tuiModel) clampHistorySel(n int) {
	if n <= 0 {
		m.historySel, m.historyOffset = 0, 0
		return
	}
	if m.historySel < 0 {
		m.historySel = 0
	}
	if m.historySel >= n {
		m.historySel = n - 1
	}
}

// openHistory shows the searchable commit picker. It is opened on startup when
// --git is given without --commit, and with the h key at any time.
func (m *tuiModel) openHistory() {
	if m.gitRepo == "" {
		m.status = "No Git history loaded — start WIRE with --git DIR to explore snapshots."
		return
	}
	m.mode = "history"
	m.historyQuery = ""
	m.historyOffset = 0
	m.historySel = 0
	m.historyBase = m.gitCommit
	m.historyDiffPick = false
	if len(m.historyCommits) == 0 {
		m.status = "Snapshot history: repository has no commits."
		return
	}
	for i, c := range m.historyFiltered() {
		if c.Hash == m.gitCommit {
			m.historySel = i
			break
		}
	}
	m.status = "Snapshot history: type to filter commits, ↑↓ move, Enter load, Ctrl+D diff, Ctrl+B base, Esc close."
}

// openHistoryForDiff opens the commit picker to choose a commit to compare
// with the currently displayed snapshot (D key).
func (m *tuiModel) openHistoryForDiff() {
	if m.gitRepo == "" {
		m.status = "No Git history loaded — start WIRE with --git DIR to compare commits."
		return
	}
	m.openHistory()
	if m.mode != "history" {
		return
	}
	m.historyBase = m.gitCommit
	m.historyDiffPick = true
	m.status = fmt.Sprintf("Choose a commit to diff with %s (Enter show diff, Ctrl+B change base, Esc cancel).", shortCommit(m.gitCommit))
}

// loadHistoryCommitHash loads a snapshot commit into the TUI, keeping the
// current view tab/lens/alias preferences but clearing selection, search,
// isolation, Linked, module flip and subsystem zoom state tied to the old graph.
func (m *tuiModel) loadHistoryCommitHash(hash string) {
	loaded, err := gitstore.Load(m.gitRepo, hash)
	if err != nil {
		m.status = "History: " + err.Error()
		return
	}
	if commits, err := gitstore.ListCommits(m.gitRepo); err == nil && len(commits) > 0 {
		m.historyCommits = commits
	}
	m.g = loaded.Graph
	m.extras = append([]extras.Data(nil), loaded.Extras...)
	m.extrasSel = 0
	m.extrasFormat = ""
	m.extrasScroll = 0
	m.extrasListOffset = 0
	m.extrasLayoutKey = ""
	m.extrasLines = nil
	m.diffReport = nil
	m.diffLines = nil
	layout.AssignRanks(m.g)
	m.gitCommit = loaded.Commit.Hash
	m.mode = "normal"
	m.selected = ""
	m.query = ""
	m.linked = false
	m.isolation = tuiIsoOff
	m.subsystemID = ""
	m.history = nil
	m.detailOffset = 0
	m.helpOffset = 0
	m.flipModules = false
	m.opts.FlipModuleChain = false
	m.rebuildList()
	for _, n := range m.visible {
		if n.Kind == "mount" && n.Label == "/" {
			m.selected = n.ID
			break
		}
	}
	if m.selected == "" && len(m.visible) > 0 {
		m.selected = m.visible[0].ID
	}
	m.listOffset = 0
	m.ensureListVisible()
	m.status = fmt.Sprintf("Loaded snapshot %s — %s (%d objects, %d flows).", loaded.Commit.Short, loaded.Commit.Subject, len(m.g.Nodes), len(m.g.Edges))
}

func (m *tuiModel) updateHistory(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	filtered := m.historyFiltered()
	page := 8
	switch msg.String() {
	case "up":
		m.historySel--
		m.clampHistorySel(len(filtered))
		return m, nil
	case "down":
		m.historySel++
		m.clampHistorySel(len(filtered))
		return m, nil
	case "home":
		m.historySel = 0
		m.clampHistorySel(len(filtered))
		return m, nil
	case "end":
		m.historySel = len(filtered) - 1
		m.clampHistorySel(len(filtered))
		return m, nil
	case "ctrl+b":
		m.clampHistorySel(len(filtered))
		if len(filtered) > 0 {
			m.historyBase = filtered[m.historySel].Hash
			m.status = "Diff base set to " + shortCommit(m.historyBase) + "."
		}
		return m, nil
	case "ctrl+d":
		m.clampHistorySel(len(filtered))
		if len(filtered) == 0 {
			m.status = "No commits match the history filter."
			return m, nil
		}
		base := m.historyBase
		if base == "" {
			base = m.gitCommit
		}
		target := filtered[m.historySel].Hash
		if base == target {
			m.status = "Diff base and selected commit are the same; choose another commit (Ctrl+B sets base)."
			return m, nil
		}
		m.openDiff(base, target)
		return m, nil
	}
	if isPageDownKey(msg) {
		m.historySel += page
		m.clampHistorySel(len(filtered))
		return m, nil
	}
	if isPageUpKey(msg) {
		m.historySel -= page
		m.clampHistorySel(len(filtered))
		return m, nil
	}
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = "normal"
		m.status = "Snapshot history closed."
	case tea.KeyEnter:
		if len(filtered) == 0 {
			m.status = "No commits match the history filter."
			return m, nil
		}
		m.clampHistorySel(len(filtered))
		if m.historyDiffPick {
			base := m.historyBase
			if base == "" {
				base = m.gitCommit
			}
			target := filtered[m.historySel].Hash
			if base == target {
				m.status = "Diff base and selected commit are the same; choose another commit (Ctrl+B sets base)."
				return m, nil
			}
			m.openDiff(base, target)
			return m, nil
		}
		m.loadHistoryCommitHash(filtered[m.historySel].Hash)
	case tea.KeyBackspace:
		r := []rune(m.historyQuery)
		if len(r) > 0 {
			m.historyQuery = string(r[:len(r)-1])
			m.resetHistoryFilter()
		}
	case tea.KeyCtrlU:
		m.historyQuery = ""
		m.resetHistoryFilter()
	default:
		if len(msg.Runes) > 0 {
			m.historyQuery += string(msg.Runes)
			m.resetHistoryFilter()
		}
	}
	return m, nil
}

func (m *tuiModel) historyLines(w, h int) []string {
	bold := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24"))
	accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#38bdf8"))
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8"))
	filtered := m.historyFiltered()
	m.clampHistorySel(len(filtered))
	lines := []string{
		bold.Render(ansi.Truncate(" Snapshot history — git commit picker", w, "…")),
		muted.Render(ansi.Truncate(fmt.Sprintf(" %s · %d/%d commits · current %s · base %s", m.gitRepo, len(filtered), len(m.historyCommits), shortCommit(m.gitCommit), shortCommit(m.historyBase)), w, "…")),
		accent.Render(ansi.Truncate(" Filter: "+m.historyQuery+"█", w, "…")),
	}
	if len(filtered) == 0 {
		return append(lines, muted.Render("  (no commits match this filter)"))
	}
	avail := h - len(lines)
	if avail < 1 {
		avail = 1
	}
	footer := len(filtered) > avail
	if footer && avail > 1 {
		avail--
	}
	if m.historySel < m.historyOffset {
		m.historyOffset = m.historySel
	}
	if m.historySel >= m.historyOffset+avail {
		m.historyOffset = m.historySel - avail + 1
	}
	maxOff := len(filtered) - avail
	if maxOff < 0 {
		maxOff = 0
	}
	if m.historyOffset > maxOff {
		m.historyOffset = maxOff
	}
	if m.historyOffset < 0 {
		m.historyOffset = 0
	}
	selected := lipgloss.NewStyle().Background(lipgloss.Color("#17324d")).Bold(true).Foreground(lipgloss.Color("#f8fafc"))
	for i := m.historyOffset; i < len(filtered) && i < m.historyOffset+avail && len(lines) < h; i++ {
		c := filtered[i]
		date := c.Date.Local().Format("2006-01-02 15:04")
		mark := "  "
		if c.Hash == m.gitCommit {
			mark = "● "
		} else if c.Hash == m.historyBase {
			mark = "◆ "
		}
		plain := fmt.Sprintf("%s%-8s %s  %s", mark, c.Short, date, c.Subject)
		if i == m.historySel {
			lines = append(lines, selected.Width(w).Render("▸ "+ansi.Truncate(plain, w-2, "…")))
		} else {
			lines = append(lines, "  "+ansi.Truncate(plain, w-2, "…"))
		}
	}
	if footer && len(lines) < h {
		foot := fmt.Sprintf("  %d–%d of %d · type to filter · ↑↓/PgUp/PgDn · Enter load · Esc close",
			m.historyOffset+1, minInt(len(filtered), m.historyOffset+avail), len(filtered))
		lines = append(lines, muted.Render(ansi.Truncate(foot, w, "…")))
	}
	return lines
}

func (m *tuiModel) clickHistoryRow(row int) {
	filtered := m.historyFiltered()
	idx := m.historyOffset + row
	if idx < 0 || idx >= len(filtered) {
		return
	}
	m.historySel = idx
	m.loadHistoryCommitHash(filtered[idx].Hash)
}

func (m *tuiModel) moveHistorySel(delta int) {
	filtered := m.historyFiltered()
	m.historySel += delta
	m.clampHistorySel(len(filtered))
}
