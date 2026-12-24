package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"wire/internal/logs"
)

func (m *tuiModel) openLog(kind string) {
	if m.g == nil || m.selected == "" {
		m.status = "No object selected — choose a systemd service or socket first."
		return
	}
	n := m.g.Node(m.selected)
	if !logs.IsTarget(n) {
		if kind == "syslog" {
			m.status = "Syslog scan is available for systemd service or socket units only."
		} else {
			m.status = "Journal is available for systemd service or socket units only."
		}
		return
	}
	if kind == "syslog" {
		m.logView = logs.Syslog(n)
	} else {
		m.logView = logs.Journal(n)
	}
	m.logLines = nil
	m.logWidth = 0
	m.logScroll = 0
	m.logVisible = 1
	m.mode = "logs"
	m.status = ""
}

func (m *tuiModel) scrollLog(delta int) {
	m.logScroll += delta
	if m.logScroll < 0 {
		m.logScroll = 0
	}
	maxScroll := len(m.logLines) - m.logVisible
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.logScroll > maxScroll {
		m.logScroll = maxScroll
	}
}

func (m *tuiModel) updateLogs(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	step := m.logVisible - 1
	if step < 1 {
		step = 8
	}
	if isPageDownKey(msg) {
		m.scrollLog(step)
		return m, nil
	}
	if isPageUpKey(msg) {
		m.scrollLog(-step)
		return m, nil
	}
	switch msg.String() {
	case "esc", "q":
		m.mode = "normal"
		m.status = "Log viewer closed."
	case "up", "k":
		m.scrollLog(-1)
	case "down", "j":
		m.scrollLog(1)
	case "home":
		m.logScroll = 0
	case "end":
		m.logScroll = 1 << 30
		m.scrollLog(0)
	case "J", "shift+j":
		m.openLog("journal")
	case "S", "shift+s":
		m.openLog("syslog")
	}
	return m, nil
}

func (m *tuiModel) logContentLines(width int) []string {
	if m.logWidth == width && m.logLines != nil {
		return m.logLines
	}
	contentW := width - 2
	if contentW < 10 {
		contentW = 10
	}
	textStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#e2e8f0"))
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8"))
	var lines []string
	for _, raw := range strings.Split(strings.ReplaceAll(m.logView.Content, "\r\n", "\n"), "\n") {
		trim := strings.TrimSpace(raw)
		style := textStyle
		if strings.HasPrefix(trim, "==") || strings.HasPrefix(trim, "syslog scan") || strings.HasPrefix(trim, "terms:") || strings.HasPrefix(trim, "journalctl ") || strings.HasPrefix(trim, "(showing") {
			style = muted
		}
		for _, w := range tuiWrapPreserve(raw, contentW) {
			if w == "" {
				lines = append(lines, "")
			} else {
				lines = append(lines, style.Render(w))
			}
		}
	}
	if len(lines) == 0 {
		lines = append(lines, "")
	}
	m.logLines = lines
	m.logWidth = width
	return lines
}

func (m *tuiModel) logsDetailLines(w, h int) []string {
	accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#38bdf8"))
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8"))
	header := []string{
		accent.Render(ansi.Truncate(" "+m.logView.Title, w, "…")),
		muted.Render(ansi.Truncate(" "+m.logView.Subtitle, w, "…")),
		"",
	}
	lines := m.logContentLines(w)
	avail := h - len(header)
	if avail < 1 {
		avail = 1
	}
	contentRows := avail
	footer := false
	if len(lines) > avail && avail > 1 {
		contentRows = avail - 1
		footer = true
	}
	m.logVisible = contentRows
	maxScroll := len(lines) - contentRows
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.logScroll > maxScroll {
		m.logScroll = maxScroll
	}
	if m.logScroll < 0 {
		m.logScroll = 0
	}
	start := m.logScroll
	end := minInt(len(lines), start+contentRows)
	out := append([]string(nil), header...)
	for _, ln := range lines[start:end] {
		if ansi.StringWidth(ln) > w {
			out = append(out, ansi.Truncate(ln, w, "…"))
		} else {
			out = append(out, " "+ln)
		}
	}
	if footer && len(out) < h {
		foot := fmt.Sprintf("── %d–%d / %d ── ↑↓ PgUp/PgDn scroll · Esc close", start+1, end, len(lines))
		out = append(out, muted.Render(ansi.Truncate(foot, w, "…")))
	}
	return out
}
