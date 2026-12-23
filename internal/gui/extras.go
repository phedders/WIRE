package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"

	"wire/internal/extras"
)

type extraLine struct {
	text      string
	font      fontKind
	size      int
	color     color.NRGBA
	lineH     float64
	padBefore float64
}

var extraFormatOptions = []struct {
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

func extraFormatName(format string) string {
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

func extraFormatShort(format string) string {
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

func extraFormatColor(format string) color.NRGBA {
	switch extras.NormalizeFormat(format) {
	case "markdown":
		return pal.InfoEdge
	case "json":
		return pal.Success
	case "yaml":
		return pal.Warning
	case "toml":
		return pal.Accent
	}
	return pal.TextMuted
}

func extraDisplayContent(it extras.Data) string {
	if strings.TrimSpace(it.Content) == "" && it.Stderr != "" {
		return it.Stderr
	}
	return it.Content
}

func (u *UI) extraLayoutWidth(width int) int {
	if width < 120 {
		return 120
	}
	return width
}

func (u *UI) effectiveExtraFormat(it extras.Data) string {
	if f := extras.NormalizeFormat(u.extrasFormat); f != "" {
		return f
	}
	if f := extras.NormalizeFormat(it.Format); f != "" {
		return f
	}
	return extras.DetectFormat([]byte(extraDisplayContent(it)))
}

func (u *UI) openExtras() {
	if len(u.extras) == 0 {
		u.status = "No extra command data in this snapshot (create some with --extra-commands)."
		return
	}
	if u.extrasSel < 0 || u.extrasSel >= len(u.extras) {
		u.extrasSel = 0
	}
	u.extrasOpen = true
	u.extrasFormat = ""
	u.extrasScroll = 0
	u.extrasListOffset = 0
	u.extrasLayoutKey = ""
	u.helpOpen = false
	u.sysMenuOpen = false
	u.chooser = nil
	u.contextNode = ""
	u.contextBox = rect{}
	u.searchFocused = false
	u.historyOpen = false
	u.diffOpen = false
	u.status = "Extra command data: ↑↓ choose output, t cycles format, PgUp/PgDn/wheel scrolls, Esc closes."
}

func (u *UI) selectExtra(idx int) {
	if idx < 0 || idx >= len(u.extras) || idx == u.extrasSel {
		return
	}
	u.extrasSel = idx
	u.extrasFormat = ""
	u.extrasScroll = 0
	u.extrasLayoutKey = ""
	it := u.extras[idx]
	u.status = fmt.Sprintf("Extra data %d/%d: %s (%s).", idx+1, len(u.extras), it.ID, extraFormatName(u.effectiveExtraFormat(it)))
}

func (u *UI) setExtrasFormat(format string) {
	f := extras.NormalizeFormat(format)
	if f == "" && strings.TrimSpace(format) != "" {
		return
	}
	u.extrasFormat = f
	u.extrasScroll = 0
	u.extrasLayoutKey = ""
	if len(u.extras) > 0 {
		it := u.extras[u.extrasSel]
		u.status = "Extra data view format: " + extraFormatName(u.effectiveExtraFormat(it)) + "."
	}
}

func (u *UI) cycleExtrasFormat() {
	cur := extras.NormalizeFormat(u.extrasFormat)
	idx := 0
	for i, o := range extraFormatOptions {
		if o.Value == cur {
			idx = i
			break
		}
	}
	next := extraFormatOptions[(idx+1)%len(extraFormatOptions)]
	u.setExtrasFormat(next.Value)
}

func (u *UI) scrollExtras(delta int) {
	u.extrasScroll += delta
	if u.extrasScroll < 0 {
		u.extrasScroll = 0
	}
	if len(u.extrasLines) == 0 {
		return
	}
	maxScroll := len(u.extrasLines) - u.extrasVisible
	if maxScroll < 0 {
		maxScroll = 0
	}
	if u.extrasScroll > maxScroll {
		u.extrasScroll = maxScroll
	}
}

func (u *UI) handleExtrasKey(ev Event) {
	switch ev.Key {
	case "ctrl+c":
		u.Close()
	case "escape", "esc", "x":
		u.extrasOpen = false
		u.status = "Extra data viewer closed."
	case "up":
		u.selectExtra(u.extrasSel - 1)
	case "down":
		u.selectExtra(u.extrasSel + 1)
	case "t":
		u.cycleExtrasFormat()
	case "pageup", "pgup", "prior":
		step := u.extrasVisible - 1
		if step < 1 {
			step = 8
		}
		u.scrollExtras(-step)
	case "pagedown", "pgdown", "next":
		step := u.extrasVisible - 1
		if step < 1 {
			step = 8
		}
		u.scrollExtras(step)
	case "home":
		u.extrasScroll = 0
	case "end":
		u.extrasScroll = 1 << 30
		if len(u.extrasLines) > 0 {
			maxScroll := len(u.extrasLines) - u.extrasVisible
			if maxScroll < 0 {
				maxScroll = 0
			}
			u.extrasScroll = maxScroll
		}
	}
}

func (u *UI) wrapMonoPreserve(s string, maxW int) []string {
	if maxW < 20 {
		maxW = 20
	}
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\t", "    ")
	if s == "" {
		return []string{""}
	}
	var out []string
	var cur []rune
	for _, r := range s {
		trial := string(cur) + string(r)
		if len(cur) > 0 && u.fonts.measure(fontMono, 11, trial) > maxW {
			out = append(out, string(cur))
			cur = cur[:0]
			cur = append(cur, r)
		} else {
			cur = append(cur, r)
		}
	}
	out = append(out, string(cur))
	return out
}

func (u *UI) extraMonoLines(content string, width int, colorFn func(string) color.NRGBA) []extraLine {
	var lines []extraLine
	for _, raw := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		col := pal.Text
		if colorFn != nil {
			col = colorFn(raw)
		}
		for _, w := range u.wrapMonoPreserve(raw, width) {
			lines = append(lines, extraLine{text: w, font: fontMono, size: 11, color: col, lineH: 16})
		}
	}
	if len(lines) == 0 {
		lines = append(lines, extraLine{font: fontMono, size: 11, color: pal.TextDim, lineH: 16})
	}
	return lines
}

func (u *UI) buildJSONExtraLines(content string, width int) []extraLine {
	trimmed := strings.TrimSpace(content)
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(trimmed), "", "  "); err != nil {
		lines := []extraLine{{text: "JSON parse error: " + err.Error(), font: fontBold, size: 11, color: pal.Danger, lineH: 16}}
		lines = append(lines, extraLine{lineH: 6})
		lines = append(lines, u.extraMonoLines(content, width, nil)...)
		return lines
	}
	var lines []extraLine
	for _, raw := range strings.Split(buf.String(), "\n") {
		col := pal.Text
		trim := strings.TrimSpace(raw)
		if strings.HasSuffix(trim, "{") || strings.HasSuffix(trim, "[") || strings.HasSuffix(trim, "}") || strings.HasSuffix(trim, "]") {
			col = pal.TextMuted
		}
		for _, w := range u.wrapMonoPreserve(raw, width) {
			lines = append(lines, extraLine{text: w, font: fontMono, size: 11, color: col, lineH: 16})
		}
	}
	return lines
}

func cleanInlineMarkdown(s string) string {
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

func orderedListPrefix(line string) (string, string, bool) {
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	if i == 0 || i+1 >= len(line) || line[i] != '.' || (line[i+1] != ' ' && line[i+1] != '\t') {
		return "", "", false
	}
	prefix := line[:i+1] + " "
	rest := strings.TrimSpace(line[i+1:])
	return prefix, rest, true
}

func (u *UI) buildMarkdownExtraLines(content string, width int) []extraLine {
	var lines []extraLine
	blank := func(h float64) {
		if len(lines) > 0 && lines[len(lines)-1].text == "" {
			return
		}
		lines = append(lines, extraLine{lineH: h})
	}
	addWrapped := func(text string, kind fontKind, size int, col color.NRGBA, lineH float64) {
		for _, w := range u.fonts.wrap(kind, size, text, width) {
			lines = append(lines, extraLine{text: w, font: kind, size: size, color: col, lineH: lineH})
		}
	}
	inFence := false
	for _, raw := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		line := strings.TrimRight(raw, " \t")
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") {
			inFence = !inFence
			blank(6)
			continue
		}
		if inFence {
			for _, w := range u.wrapMonoPreserve(line, width) {
				lines = append(lines, extraLine{text: w, font: fontMono, size: 11, color: hex("#b9c8de"), lineH: 16})
			}
			continue
		}
		if trim == "" {
			blank(8)
			continue
		}
		switch {
		case strings.HasPrefix(trim, "### "):
			blank(6)
			addWrapped(strings.TrimSpace(strings.TrimPrefix(trim, "### ")), fontBold, 13, pal.Text, 20)
		case strings.HasPrefix(trim, "## "):
			blank(6)
			addWrapped(strings.TrimSpace(strings.TrimPrefix(trim, "## ")), fontBold, 15, pal.Text, 22)
		case strings.HasPrefix(trim, "# "):
			blank(4)
			addWrapped(strings.TrimSpace(strings.TrimPrefix(trim, "# ")), fontBold, 19, pal.White, 26)
		case trim == "---" || trim == "***" || trim == "___":
			lines = append(lines, extraLine{text: "────────────────────────────────────────", font: fontRegular, size: 11, color: pal.BorderStrong, lineH: 16, padBefore: 4})
		case strings.HasPrefix(trim, "> "):
			addWrapped("│ "+cleanInlineMarkdown(strings.TrimSpace(strings.TrimPrefix(trim, "> "))), fontRegular, 12, pal.TextMuted, 17)
		case strings.HasPrefix(trim, "- ") || strings.HasPrefix(trim, "* ") || strings.HasPrefix(trim, "+ "):
			addWrapped("• "+cleanInlineMarkdown(strings.TrimSpace(trim[2:])), fontRegular, 12, pal.Text, 17)
		default:
			if prefix, rest, ok := orderedListPrefix(trim); ok {
				addWrapped(prefix+cleanInlineMarkdown(rest), fontRegular, 12, pal.Text, 17)
			} else {
				addWrapped(cleanInlineMarkdown(trim), fontRegular, 12, pal.Text, 17)
			}
		}
	}
	if len(lines) == 0 {
		lines = append(lines, extraLine{font: fontMono, size: 11, color: pal.TextDim, lineH: 16})
	}
	return lines
}

func (u *UI) buildStructuredExtraLines(content, format string, width int) []extraLine {
	return u.extraMonoLines(content, width, func(raw string) color.NRGBA {
		trim := strings.TrimSpace(raw)
		if trim == "" {
			return pal.Text
		}
		if strings.HasPrefix(trim, "#") {
			return pal.TextDim
		}
		if extraFormatName(format) == "TOML" && strings.HasPrefix(trim, "[") && strings.HasSuffix(trim, "]") {
			return pal.Accent
		}
		if extraFormatName(format) == "YAML" && (strings.HasPrefix(trim, "- ") || trim == "-") {
			return pal.Text
		}
		return pal.Text
	})
}

func (u *UI) buildExtraLines(it extras.Data, format string, width int) []extraLine {
	content := extraDisplayContent(it)
	if strings.TrimSpace(content) == "" {
		if it.Error != "" {
			return []extraLine{{text: "Command error: " + it.Error, font: fontBold, size: 11, color: pal.Danger, lineH: 16}}
		}
		return []extraLine{{text: "(no output)", font: fontMono, size: 11, color: pal.TextDim, lineH: 16}}
	}
	switch extras.NormalizeFormat(format) {
	case "markdown":
		return u.buildMarkdownExtraLines(content, width)
	case "json":
		return u.buildJSONExtraLines(content, width)
	case "yaml":
		return u.buildStructuredExtraLines(content, "yaml", width)
	case "toml":
		return u.buildStructuredExtraLines(content, "toml", width)
	}
	return u.extraMonoLines(content, width, nil)
}

func maxExtraScroll(lines []extraLine, viewH float64) int {
	if len(lines) == 0 || viewH <= 0 {
		return 0
	}
	used := 0.0
	start := len(lines)
	for i := len(lines) - 1; i >= 0; i-- {
		h := lines[i].lineH + lines[i].padBefore
		if used+h > viewH && start < len(lines) {
			break
		}
		used += h
		start = i
	}
	if start >= len(lines) {
		start = len(lines) - 1
	}
	if start < 0 {
		start = 0
	}
	return start
}

func (u *UI) drawExtras(c *canvas) {
	W, H := float64(u.width), float64(u.height)
	c.fillRect(0, 0, W, H, hex("#030712"), 0.66)
	u.addHit(rect{0, 0, W, H}, actExtrasClose, "", 0)

	cardW := math.Min(1180, W-70)
	cardH := math.Min(800, H-70)
	if cardW < 520 {
		cardW = W - 24
	}
	if cardH < 360 {
		cardH = H - 24
	}
	x := (W - cardW) / 2
	y := (H - cardH) / 2
	c.roundRect(x+5, y+8, cardW, cardH, 16, pal.Black, 0.45)
	c.roundRect(x, y, cardW, cardH, 16, hex("#101a30"), 0.995)
	c.roundRectStroke(x, y, cardW, cardH, 16, 1.4, pal.BorderStrong, 1)
	u.addHit(rect{x, y, cardW, cardH}, actNone, "", 0)

	c.roundRect(x+20, y+16, 36, 3, 1.5, pal.Accent, 1)
	c.text(fontBold, 19, "Extra command data", x+20, y+48, pal.Text, 1)
	subtitle := fmt.Sprintf("%d command output%s saved with this snapshot · text, Markdown, JSON, YAML and TOML views", len(u.extras), plural(len(u.extras)))
	c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, subtitle, int(cardW-40)), x+20, y+67, pal.TextMuted, 1)

	if len(u.extras) == 0 {
		c.text(fontRegular, 12, "No extra command data in this snapshot.", x+24, y+112, pal.TextMuted, 1)
		return
	}
	if u.extrasSel < 0 {
		u.extrasSel = 0
	}
	if u.extrasSel >= len(u.extras) {
		u.extrasSel = len(u.extras) - 1
	}

	pad := 18.0
	top := y + 86
	bottom := y + cardH - 42
	leftW := cardW * 0.30
	if leftW < 230 {
		leftW = 230
	}
	if leftW > 330 {
		leftW = 330
	}
	if leftW > cardW-300 {
		leftW = math.Max(180, cardW-300)
	}
	leftRect := rect{x + pad, top, leftW, bottom - top}
	c.roundRect(leftRect.X, leftRect.Y, leftRect.W, leftRect.H, 9, hex("#0b1324"), 1)
	c.roundRectStroke(leftRect.X, leftRect.Y, leftRect.W, leftRect.H, 9, 1.0, pal.Border, 1)
	c.text(fontBold, 11, "CAPTURED COMMANDS", leftRect.X+12, leftRect.Y+21, pal.TextMuted, 1)

	listTop := leftRect.Y + 32
	const rowH = 44.0
	listBottom := leftRect.Y + leftRect.H - 8
	availRows := int((listBottom - listTop) / rowH)
	if availRows < 1 {
		availRows = 1
	}
	if u.extrasSel < u.extrasListOffset {
		u.extrasListOffset = u.extrasSel
	}
	if u.extrasSel >= u.extrasListOffset+availRows {
		u.extrasListOffset = u.extrasSel - availRows + 1
	}
	maxListOff := len(u.extras) - availRows
	if maxListOff < 0 {
		maxListOff = 0
	}
	if u.extrasListOffset > maxListOff {
		u.extrasListOffset = maxListOff
	}
	if u.extrasListOffset < 0 {
		u.extrasListOffset = 0
	}
	for i := u.extrasListOffset; i < len(u.extras) && i < u.extrasListOffset+availRows; i++ {
		it := u.extras[i]
		ry := listTop + float64(i-u.extrasListOffset)*rowH
		rr := rect{leftRect.X + 6, ry, leftRect.W - 12, rowH - 4}
		isSel := i == u.extrasSel
		hov := u.hoveredHit(actExtrasItem, "", i)
		fmtName := extraFormatName(u.effectiveExtraFormat(it))
		fcol := extraFormatColor(fmtName)
		bg := hex("#0f182c")
		bd := pal.Border
		if hov {
			bg = pal.CardHover
			bd = pal.BorderStrong
		}
		if isSel {
			bg = pal.CardSel
			bd = pal.Selected
		}
		c.roundRect(rr.X, rr.Y, rr.W, rr.H, 7, bg, 1)
		if isSel || hov {
			c.roundRectStroke(rr.X, rr.Y, rr.W, rr.H, 7, 1.0, bd, 0.95)
		}
		// Format badge.
		badge := extraFormatShort(fmtName)
		bcw := float64(u.fonts.measure(fontBold, 8, badge)) + 12
		if bcw < 32 {
			bcw = 32
		}
		badgeR := rect{rr.X + 8, rr.Y + 7, bcw, 16}
		c.roundRect(badgeR.X, badgeR.Y, badgeR.W, badgeR.H, 4, mix(bg, fcol, 0.22), 1)
		c.roundRectStroke(badgeR.X, badgeR.Y, badgeR.W, badgeR.H, 4, 1.0, mix(bg, fcol, 0.75), 1)
		bw := float64(u.fonts.measure(fontBold, 8, badge))
		c.text(fontBold, 8, badge, badgeR.X+(badgeR.W-bw)/2, badgeR.Y+11.5, mix(fcol, pal.White, 0.25), 1)
		if it.ExitCode != 0 || it.Error != "" {
			errCol := pal.Danger
			c.circle(rr.X+rr.W-12, rr.Y+13, 3.0, errCol, 1)
		}
		cmd := it.Command
		if cmd == "" {
			cmd = it.ID
		}
		cmdMax := int(rr.W - 16 - (badgeR.X - rr.X + badgeR.W + 8))
		if cmdMax < 30 {
			cmdMax = 30
		}
		tc := pal.Text
		if isSel {
			tc = pal.White
		}
		c.text(fontBold, 11, u.fonts.fit(fontBold, 11, cmd, cmdMax), badgeR.X+badgeR.W+7, rr.Y+19, tc, 1)
		meta := it.ID
		if it.Source != "" {
			if it.Line > 0 {
				meta = fmt.Sprintf("%s:%d", it.Source, it.Line)
			} else {
				meta = it.Source
			}
		}
		if it.ExitCode != 0 {
			meta += fmt.Sprintf(" · exit %d", it.ExitCode)
		} else if it.DurationMS > 0 {
			meta += fmt.Sprintf(" · %dms", it.DurationMS)
		}
		if it.Error != "" {
			meta += " · error"
		}
		c.text(fontRegular, 9, u.fonts.fit(fontRegular, 9, meta, int(rr.W-16)), rr.X+9, rr.Y+34, pal.TextDim, 1)
		u.addHit(rr, actExtrasItem, strconv.Itoa(i), i, tooltip{
			title: "Command output: " + it.ID,
			body:  fmt.Sprintf("%s\nsource: %s (line %d) · exit %d · %d ms · %d bytes\nformat: %s · click to view", it.Command, it.Source, it.Line, it.ExitCode, it.DurationMS, it.Bytes, fmtName),
		})
	}

	// Right detail pane.
	rx := leftRect.X + leftRect.W + 14
	rightW := x + cardW - pad - rx
	rightRect := rect{rx, top, rightW, bottom - top}
	c.roundRect(rightRect.X, rightRect.Y, rightRect.W, rightRect.H, 9, hex("#0b1324"), 1)
	c.roundRectStroke(rightRect.X, rightRect.Y, rightRect.W, rightRect.H, 9, 1.0, pal.Border, 1)
	it := u.extras[u.extrasSel]
	innerX := rightRect.X + 14
	innerW := rightRect.W - 28
	curY := rightRect.Y + 26
	c.text(fontBold, 13, u.fonts.fit(fontBold, 13, it.Command, int(innerW)), innerX, curY, pal.Text, 1)
	curY += 18
	eff := u.effectiveExtraFormat(it)
	meta := fmt.Sprintf("id %s", it.ID)
	if it.Source != "" {
		if it.Line > 0 {
			meta += fmt.Sprintf(" · source %s:%d", it.Source, it.Line)
		} else {
			meta += " · source " + it.Source
		}
	}
	meta += fmt.Sprintf(" · exit %d · %d ms · %d bytes", it.ExitCode, it.DurationMS, it.Bytes)
	if extras.NormalizeFormat(u.extrasFormat) == "" {
		meta += " · detected " + extraFormatName(extras.DetectFormat([]byte(extraDisplayContent(it))))
	}
	if u.extrasFormat != "" {
		meta += " · view override " + extraFormatName(u.extrasFormat)
	}
	c.text(fontRegular, 9, u.fonts.fit(fontRegular, 9, meta, int(innerW)), innerX, curY, pal.TextMuted, 1)
	curY += 16
	if it.Error != "" {
		c.text(fontBold, 10, u.fonts.fit(fontBold, 10, "Error: "+it.Error, int(innerW)), innerX, curY, pal.Danger, 1)
		curY += 15
	}
	if it.Stderr != "" {
		first := it.Stderr
		if i := strings.IndexByte(first, '\n'); i >= 0 {
			first = first[:i]
		}
		c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, "stderr: "+first, int(innerW)), innerX, curY, pal.Danger, 0.95)
		curY += 15
	}

	// Format selector chips.
	chipsY := curY + 4
	c.text(fontRegular, 9, "View", innerX, chipsY+16, pal.TextDim, 1)
	cx := innerX + 34
	const chipH = 24.0
	for _, opt := range extraFormatOptions {
		label := opt.Label
		tw := float64(u.fonts.measure(fontBold, 10, label))
		cw := tw + 16
		rr := rect{cx, chipsY, cw, chipH}
		active := u.extrasFormat == opt.Value
		hov := u.hoveredHit(actExtrasFormat, opt.Value, 0)
		bg := hex("#10192d")
		bd := pal.Border
		tc := pal.TextMuted
		if active {
			bg = mix(pal.BgBar, pal.Accent, 0.22)
			bd = mix(pal.BgBar, pal.Accent, 0.80)
			tc = pal.Text
		}
		if hov {
			bd = pal.Accent
			tc = pal.White
		}
		c.roundRect(rr.X, rr.Y, rr.W, rr.H, 6, bg, 1)
		c.roundRectStroke(rr.X, rr.Y, rr.W, rr.H, 6, 1.0, bd, 1)
		c.text(fontBold, 10, label, rr.X+(rr.W-tw)/2, rr.Y+16, tc, 1)
		u.addHit(rr, actExtrasFormat, opt.Value, 0)
		cx += cw + 5
	}
	contentTop := chipsY + chipH + 10
	contentRect := rect{innerX, contentTop, innerW, rightRect.Y + rightRect.H - 12 - contentTop}
	if contentRect.H < 40 {
		contentRect.H = 40
	}
	c.roundRect(contentRect.X, contentRect.Y, contentRect.W, contentRect.H, 7, hex("#080f1d"), 1)
	c.roundRectStroke(contentRect.X, contentRect.Y, contentRect.W, contentRect.H, 7, 1.0, pal.Border, 1)
	textW := int(contentRect.W - 28)
	layoutKey := fmt.Sprintf("%d|%s|%d|%d", u.extrasSel, eff, textW, len(u.extras))
	if layoutKey != u.extrasLayoutKey || u.extrasLines == nil {
		u.extrasLines = u.buildExtraLines(it, eff, textW)
		u.extrasLayoutKey = layoutKey
	}
	viewH := contentRect.H - 12
	maxScroll := maxExtraScroll(u.extrasLines, viewH)
	if u.extrasScroll > maxScroll {
		u.extrasScroll = maxScroll
	}
	if u.extrasScroll < 0 {
		u.extrasScroll = 0
	}
	clip := clipFromRect(contentRect.inset(2, 2))
	yLine := contentRect.Y + 6
	firstBaselineOffset := 0.0
	_ = firstBaselineOffset
	visible := 0
	u.extrasVisible = 1
	for i := u.extrasScroll; i < len(u.extrasLines); i++ {
		ln := u.extrasLines[i]
		yLine += ln.padBefore
		if yLine+ln.lineH > contentRect.Y+contentRect.H-2 && visible > 0 {
			break
		}
		if ln.text != "" {
			baseline := yLine + float64(ln.size) + 2
			c.textClip(ln.font, ln.size, ln.text, contentRect.X+12, baseline, ln.color, 1, clip)
		}
		yLine += ln.lineH
		visible++
		if yLine > contentRect.Y+contentRect.H-2 {
			break
		}
	}
	if visible < 1 {
		visible = 1
	}
	u.extrasVisible = visible
	if maxScroll > 0 {
		trackX := contentRect.X + contentRect.W - 8
		trackY := contentRect.Y + 8
		trackH := contentRect.H - 16
		c.roundRect(trackX, trackY, 3, trackH, 1.5, hex("#1c2740"), 1)
		thumbH := math.Max(20, trackH*float64(visible)/float64(len(u.extrasLines)))
		if thumbH > trackH {
			thumbH = trackH
		}
		thumbY := trackY + (trackH-thumbH)*(float64(u.extrasScroll)/float64(maxScroll))
		c.roundRect(trackX, thumbY, 3, thumbH, 1.5, pal.BorderStrong, 1)
	}

	foot := "↑↓ choose output · t cycles format · PgUp/PgDn/wheel scrolls · Esc closes"
	c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, foot, int(cardW-40)), x+20, y+cardH-22, pal.TextMuted, 1)
}
