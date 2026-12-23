package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"wire/internal/extras"
)

var tuiExtraFormatOptions = []struct {
	Label string
	Value string
}{
	{"Auto", ""},
	{"Text", "text"},
	{"Markdown", "markdown"},
	{"JSON", "json"},
	{"YAML", "yaml"},
	{"TOML", "toml"},
}

func tuiExtraFormatName(format string) string {
	switch extras.NormalizeFormat(format) {
	case "":
		return "Auto"
	case "text":
		return "Text"
	case "markdown":
		return "Markdown"
	case "json":
		return "JSON"
	case "yaml":
		return "YAML"
	case "toml":
		return "TOML"
	}
	return format
}

func tuiExtraFormatShort(format string) string {
	switch extras.NormalizeFormat(format) {
	case "markdown":
		return "MD"
	case "json":
		return "JSON"
	case "yaml":
		return "YAML"
	case "toml":
		return "TOML"
	}
	return "TXT"
}

func tuiExtraFormatColor(format string) lipgloss.Color {
	switch extras.NormalizeFormat(format) {
	case "markdown":
		return lipgloss.Color("#e879f9")
	case "json":
		return lipgloss.Color("#34d399")
	case "yaml":
		return lipgloss.Color("#fbbf24")
	case "toml":
		return lipgloss.Color("#38bdf8")
	}
	return lipgloss.Color("#94a3b8")
}

func extraDisplayContent(it extras.Data) string {
	if strings.TrimSpace(it.Content) == "" && it.Stderr != "" {
		return it.Stderr
	}
	return it.Content
}

// effectiveExtraFormat returns the view override if set, otherwise the format
// recorded at capture time, otherwise a fresh detection from the content.
func (m *tuiModel) effectiveExtraFormat(it extras.Data) string {
	if f := extras.NormalizeFormat(m.extrasFormat); f != "" {
		return f
	}
	if f := extras.NormalizeFormat(it.Format); f != "" {
		return f
	}
	return extras.DetectFormat([]byte(extraDisplayContent(it)))
}

func (m *tuiModel) openExtras() {
	if len(m.extras) == 0 {
		m.status = "No extra command data in this snapshot (create some with --extra-commands)."
		return
	}
	if m.extrasSel < 0 || m.extrasSel >= len(m.extras) {
		m.extrasSel = 0
	}
	m.mode = "extras"
	m.extrasFormat = ""
	m.extrasScroll = 0
	m.extrasListOffset = 0
	m.extrasLayoutKey = ""
	m.diffReport = nil
	m.status = "Extra command data: ↑↓ choose output, t cycles format, PgUp/PgDn/wheel scrolls, Esc closes."
}

func (m *tuiModel) selectExtra(idx int) {
	if idx < 0 || idx >= len(m.extras) || idx == m.extrasSel {
		return
	}
	m.extrasSel = idx
	m.extrasFormat = ""
	m.extrasScroll = 0
	m.extrasLayoutKey = ""
	it := m.extras[idx]
	m.status = fmt.Sprintf("Extra data %d/%d: %s (%s).", idx+1, len(m.extras), it.ID, tuiExtraFormatName(m.effectiveExtraFormat(it)))
}

func (m *tuiModel) moveExtraSel(delta int) {
	if len(m.extras) == 0 {
		return
	}
	idx := m.extrasSel + delta
	if idx < 0 {
		idx = 0
	}
	if idx >= len(m.extras) {
		idx = len(m.extras) - 1
	}
	m.selectExtra(idx)
}

func (m *tuiModel) setExtraFormat(format string) {
	f := extras.NormalizeFormat(format)
	if f == "" && strings.TrimSpace(format) != "" {
		return
	}
	m.extrasFormat = f
	m.extrasScroll = 0
	m.extrasLayoutKey = ""
	if len(m.extras) > 0 {
		it := m.extras[m.extrasSel]
		m.status = "Extra data view format: " + tuiExtraFormatName(m.effectiveExtraFormat(it)) + "."
	}
}

func (m *tuiModel) cycleExtraFormat() {
	cur := extras.NormalizeFormat(m.extrasFormat)
	idx := 0
	for i, o := range tuiExtraFormatOptions {
		if o.Value == cur {
			idx = i
			break
		}
	}
	next := tuiExtraFormatOptions[(idx+1)%len(tuiExtraFormatOptions)]
	m.setExtraFormat(next.Value)
}

func (m *tuiModel) scrollExtras(delta int) {
	m.extrasScroll += delta
	if m.extrasScroll < 0 {
		m.extrasScroll = 0
	}
	maxScroll := len(m.extrasLines) - m.extrasVisible
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.extrasScroll > maxScroll {
		m.extrasScroll = maxScroll
	}
}

func (m *tuiModel) updateExtras(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	step := m.extrasVisible - 1
	if step < 1 {
		step = 8
	}
	if isPageDownKey(msg) {
		m.scrollExtras(step)
		return m, nil
	}
	if isPageUpKey(msg) {
		m.scrollExtras(-step)
		return m, nil
	}
	switch msg.String() {
	case "up":
		m.moveExtraSel(-1)
	case "down":
		m.moveExtraSel(1)
	case "home":
		m.extrasScroll = 0
	case "end":
		maxScroll := len(m.extrasLines) - m.extrasVisible
		if maxScroll < 0 {
			maxScroll = 0
		}
		m.extrasScroll = maxScroll
	case "t":
		m.cycleExtraFormat()
	case "esc", "q", "x":
		m.mode = "normal"
		m.status = "Extra data viewer closed."
	}
	return m, nil
}

func (m *tuiModel) clickExtraRow(row int) {
	idx := m.extrasListOffset + row
	if idx < 0 || idx >= len(m.extras) {
		return
	}
	m.extrasSel = idx
	m.extrasFormat = ""
	m.extrasScroll = 0
	m.extrasLayoutKey = ""
	it := m.extras[idx]
	m.status = fmt.Sprintf("Extra data %d/%d: %s (%s).", idx+1, len(m.extras), it.ID, tuiExtraFormatName(m.effectiveExtraFormat(it)))
}

func (m *tuiModel) extrasListLines(w, h int) []string {
	accent := lipgloss.Color("#38bdf8")
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8"))
	bgSel := lipgloss.Color("#17324d")
	textCol := lipgloss.Color("#e2e8f0")
	lines := []string{
		lipgloss.NewStyle().Bold(true).Foreground(accent).Render(ansi.Truncate(fmt.Sprintf(" Extra command data · %d output%s ", len(m.extras), pluralTUI(len(m.extras))), w, "…")),
		muted.Render(ansi.Truncate(" Choose output · t cycles format · Esc closes", w, "…")),
	}
	if len(m.extras) == 0 {
		return append(lines, muted.Render("  (no extra command data)"))
	}
	if m.extrasSel < 0 {
		m.extrasSel = 0
	}
	if m.extrasSel >= len(m.extras) {
		m.extrasSel = len(m.extras) - 1
	}
	avail := h - len(lines)
	if avail < 1 {
		avail = 1
	}
	if m.extrasSel < m.extrasListOffset {
		m.extrasListOffset = m.extrasSel
	}
	if m.extrasSel >= m.extrasListOffset+avail {
		m.extrasListOffset = m.extrasSel - avail + 1
	}
	maxOff := len(m.extras) - avail
	if maxOff < 0 {
		maxOff = 0
	}
	if m.extrasListOffset > maxOff {
		m.extrasListOffset = maxOff
	}
	if m.extrasListOffset < 0 {
		m.extrasListOffset = 0
	}
	for i := m.extrasListOffset; i < len(m.extras) && i < m.extrasListOffset+avail && len(lines) < h; i++ {
		it := m.extras[i]
		fmtName := m.effectiveExtraFormat(it)
		badge := fmt.Sprintf("[%-4s]", tuiExtraFormatShort(fmtName))
		badgeStyled := lipgloss.NewStyle().Bold(true).Foreground(tuiExtraFormatColor(fmtName)).Render(badge)
		flag := " "
		if it.ExitCode != 0 || it.Error != "" {
			flag = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#f87171")).Render("!")
		}
		cmd := it.Command
		if cmd == "" {
			cmd = it.ID
		}
		plain := badgeStyled + " " + flag + " " + it.ID + "  " + cmd
		if i == m.extrasSel {
			lines = append(lines, lipgloss.NewStyle().Background(bgSel).Foreground(textCol).Bold(true).Width(w).Render("▸ "+ansi.Truncate(plain, w-2, "…")))
		} else {
			lines = append(lines, "  "+ansi.Truncate(plain, w-2, "…"))
		}
	}
	return lines
}

func tuiWrapPreserve(s string, width int) []string {
	if width < 8 {
		width = 8
	}
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\t", "    ")
	if s == "" {
		return []string{""}
	}
	var out []string
	var cur []rune
	for _, r := range s {
		if len(cur) > 0 && len(cur) >= width {
			out = append(out, string(cur))
			cur = cur[:0]
		}
		cur = append(cur, r)
	}
	out = append(out, string(cur))
	return out
}

func (m *tuiModel) extraRawLines(content string, width int, colorFn func(string) lipgloss.Color) []string {
	textStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#e2e8f0"))
	var lines []string
	for _, raw := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		col := lipgloss.Color("#e2e8f0")
		if colorFn != nil {
			col = colorFn(raw)
		}
		style := lipgloss.NewStyle().Foreground(col)
		for _, w := range tuiWrapPreserve(raw, width) {
			if w == "" {
				lines = append(lines, "")
			} else {
				lines = append(lines, style.Render(w))
			}
		}
	}
	_ = textStyle
	if len(lines) == 0 {
		lines = append(lines, "")
	}
	return lines
}

func (m *tuiModel) buildExtraJSONLines(content string, width int) []string {
	trimmed := strings.TrimSpace(content)
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(trimmed), "", "  "); err != nil {
		lines := []string{lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#f87171")).Render("JSON parse error: " + err.Error()), ""}
		lines = append(lines, m.extraRawLines(content, width, nil)...)
		return lines
	}
	textStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#e2e8f0"))
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8"))
	var lines []string
	for _, raw := range strings.Split(buf.String(), "\n") {
		trim := strings.TrimSpace(raw)
		style := textStyle
		if strings.HasSuffix(trim, "{") || strings.HasSuffix(trim, "[") || strings.HasSuffix(trim, "}") || strings.HasSuffix(trim, "]") {
			style = muted
		}
		for _, w := range tuiWrapPreserve(raw, width) {
			if w == "" {
				lines = append(lines, "")
			} else {
				lines = append(lines, style.Render(w))
			}
		}
	}
	return lines
}

func cleanInlineMarkdownTUI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '[' {
			if j := strings.Index(s[i+1:], "]("); j >= 0 {
				j += i + 1
				if k := strings.Index(s[j+2:], ")"); k >= 0 {
					k += j + 2
					label := s[i+1 : j]
					url := s[j+2 : k]
					b.WriteString(label)
					if url != "" && url != label {
						b.WriteString(" (" + url + ")")
					}
					i = k + 1
					continue
				}
			}
		}
		if strings.HasPrefix(s[i:], "**") || strings.HasPrefix(s[i:], "__") {
			i += 2
			continue
		}
		if s[i] == '`' {
			i++
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func orderedListPrefixTUI(line string) (string, string, bool) {
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	if i == 0 || i+1 >= len(line) || line[i] != '.' || (line[i+1] != ' ' && line[i+1] != '\t') {
		return "", "", false
	}
	return line[:i+1] + " ", strings.TrimSpace(line[i+1:]), true
}

func (m *tuiModel) buildExtraMarkdownLines(content string, width int) []string {
	accent := lipgloss.Color("#38bdf8")
	muted := lipgloss.Color("#94a3b8")
	textCol := lipgloss.Color("#e2e8f0")
	white := lipgloss.Color("#f8fafc")
	var lines []string
	addBlank := func() {
		if len(lines) == 0 || lines[len(lines)-1] != "" {
			lines = append(lines, "")
		}
	}
	addWrapped := func(text string, style lipgloss.Style, prefix string) {
		for _, w := range wrapPlain(text, width, "") {
			if w == "" {
				lines = append(lines, "")
				continue
			}
			lines = append(lines, style.Render(prefix+w))
		}
	}
	inFence := false
	for _, raw := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		line := strings.TrimRight(raw, " \t")
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") {
			inFence = !inFence
			addBlank()
			continue
		}
		if inFence {
			style := lipgloss.NewStyle().Foreground(lipgloss.Color("#b9c8de"))
			for _, w := range tuiWrapPreserve(line, width) {
				if w == "" {
					lines = append(lines, "")
				} else {
					lines = append(lines, style.Render(w))
				}
			}
			continue
		}
		if trim == "" {
			addBlank()
			continue
		}
		switch {
		case strings.HasPrefix(trim, "### "):
			addBlank()
			addWrapped(strings.TrimSpace(strings.TrimPrefix(trim, "### ")), lipgloss.NewStyle().Bold(true).Foreground(textCol), "")
		case strings.HasPrefix(trim, "## "):
			addBlank()
			addWrapped(strings.TrimSpace(strings.TrimPrefix(trim, "## ")), lipgloss.NewStyle().Bold(true).Foreground(accent), "")
		case strings.HasPrefix(trim, "# "):
			addBlank()
			addWrapped(strings.TrimSpace(strings.TrimPrefix(trim, "# ")), lipgloss.NewStyle().Bold(true).Foreground(white), "")
		case trim == "---" || trim == "***" || trim == "___":
			lines = append(lines, lipgloss.NewStyle().Foreground(muted).Render(strings.Repeat("─", maxInt(10, minInt(width, 40)))))
		case strings.HasPrefix(trim, "> "):
			addWrapped(cleanInlineMarkdownTUI(strings.TrimSpace(strings.TrimPrefix(trim, "> "))), lipgloss.NewStyle().Foreground(muted), "│ ")
		case strings.HasPrefix(trim, "- ") || strings.HasPrefix(trim, "* ") || strings.HasPrefix(trim, "+ "):
			addWrapped(cleanInlineMarkdownTUI(strings.TrimSpace(trim[2:])), lipgloss.NewStyle().Foreground(textCol), "• ")
		default:
			if prefix, rest, ok := orderedListPrefixTUI(trim); ok {
				addWrapped(cleanInlineMarkdownTUI(rest), lipgloss.NewStyle().Foreground(textCol), prefix)
			} else {
				addWrapped(cleanInlineMarkdownTUI(trim), lipgloss.NewStyle().Foreground(textCol), "")
			}
		}
	}
	if len(lines) == 0 {
		lines = append(lines, "")
	}
	return lines
}

func (m *tuiModel) buildStructuredExtraLines(content, format string, width int) []string {
	return m.extraRawLines(content, width, func(raw string) lipgloss.Color {
		trim := strings.TrimSpace(raw)
		if trim == "" {
			return lipgloss.Color("#e2e8f0")
		}
		if strings.HasPrefix(trim, "#") {
			return lipgloss.Color("#94a3b8")
		}
		if strings.EqualFold(format, "toml") && strings.HasPrefix(trim, "[") && strings.HasSuffix(trim, "]") {
			return lipgloss.Color("#38bdf8")
		}
		return lipgloss.Color("#e2e8f0")
	})
}

func (m *tuiModel) buildExtraContentLines(it extras.Data, format string, width int) []string {
	content := extraDisplayContent(it)
	if strings.TrimSpace(content) == "" {
		if it.Error != "" {
			return []string{lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#f87171")).Render("Command error: " + it.Error)}
		}
		return []string{lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8")).Render("(no output)")}
	}
	switch extras.NormalizeFormat(format) {
	case "markdown":
		return m.buildExtraMarkdownLines(content, width)
	case "json":
		return m.buildExtraJSONLines(content, width)
	case "yaml":
		return m.buildStructuredExtraLines(content, "yaml", width)
	case "toml":
		return m.buildStructuredExtraLines(content, "toml", width)
	}
	return m.extraRawLines(content, width, nil)
}

func (m *tuiModel) extrasDetailLines(w, h int) []string {
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8"))
	red := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#f87171"))
	accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#38bdf8"))
	if len(m.extras) == 0 {
		return []string{muted.Render("  (no extra command data)")}
	}
	if m.extrasSel < 0 {
		m.extrasSel = 0
	}
	if m.extrasSel >= len(m.extras) {
		m.extrasSel = len(m.extras) - 1
	}
	it := m.extras[m.extrasSel]
	eff := m.effectiveExtraFormat(it)
	meta := fmt.Sprintf(" id %s", it.ID)
	if it.Source != "" {
		if it.Line > 0 {
			meta += fmt.Sprintf(" · %s:%d", it.Source, it.Line)
		} else {
			meta += " · " + it.Source
		}
	}
	meta += fmt.Sprintf(" · exit %d · %dms · %d bytes", it.ExitCode, it.DurationMS, it.Bytes)
	if uf := extras.NormalizeFormat(m.extrasFormat); uf == "" {
		meta += " · detected " + tuiExtraFormatName(extras.DetectFormat([]byte(extraDisplayContent(it))))
	} else {
		meta += " · view override " + tuiExtraFormatName(uf)
	}
	header := []string{
		lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#f8fafc")).Render(ansi.Truncate(" "+it.Command, w, "…")),
		muted.Render(ansi.Truncate(meta, w, "…")),
	}
	if it.Error != "" {
		header = append(header, red.Render(ansi.Truncate(" Error: "+it.Error, w, "…")))
	}
	if it.Stderr != "" {
		first := it.Stderr
		if i := strings.IndexByte(first, '\n'); i >= 0 {
			first = first[:i]
		}
		header = append(header, red.Render(ansi.Truncate(" stderr: "+first, w, "…")))
	}
	// Format selector.
	var chips []string
	for _, o := range tuiExtraFormatOptions {
		if m.extrasFormat == o.Value {
			chips = append(chips, lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#0b1020")).Background(lipgloss.Color("#38bdf8")).Render(" "+o.Label+" "))
		} else {
			chips = append(chips, lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8")).Render(" "+o.Label+" "))
		}
	}
	header = append(header, ansi.Truncate(" View:", w, "…")+strings.Join(chips, "")+muted.Render("  (t cycles)"))
	header = append(header, "")

	contentW := w - 2
	if contentW < 10 {
		contentW = 10
	}
	layoutKey := fmt.Sprintf("%d|%s|%d|%d", m.extrasSel, eff, contentW, len(m.extras))
	if layoutKey != m.extrasLayoutKey || m.extrasLines == nil {
		m.extrasLines = m.buildExtraContentLines(it, eff, contentW)
		m.extrasLayoutKey = layoutKey
		_ = accent
	}
	avail := h - len(header)
	if avail < 1 {
		avail = 1
	}
	contentRows := avail
	footer := false
	if len(m.extrasLines) > avail && avail > 1 {
		contentRows = avail - 1
		footer = true
	}
	m.extrasVisible = contentRows
	maxScroll := len(m.extrasLines) - contentRows
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.extrasScroll > maxScroll {
		m.extrasScroll = maxScroll
	}
	if m.extrasScroll < 0 {
		m.extrasScroll = 0
	}
	start := m.extrasScroll
	end := minInt(len(m.extrasLines), start+contentRows)
	lines := append([]string(nil), header...)
	for _, ln := range m.extrasLines[start:end] {
		if ansi.StringWidth(ln) > w {
			lines = append(lines, ansi.Truncate(ln, w, "…"))
		} else {
			lines = append(lines, " "+ln)
		}
	}
	if footer && len(lines) < h {
		foot := fmt.Sprintf("── %d–%d / %d ── PgUp/PgDn/wheel scroll", start+1, end, len(m.extrasLines))
		lines = append(lines, muted.Render(ansi.Truncate(foot, w, "…")))
	}
	return lines
}
