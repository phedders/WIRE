package gui

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"time"

	"wire/internal/diff"
	"wire/internal/gitstore"
	"wire/internal/model"
	"wire/internal/render"
)

func guiDiffSnapshotMeta(l *gitstore.Loaded) diff.Snapshot {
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

// openDiff loads two commits and opens the scrollable snapshot diff overlay.
func (u *UI) openDiff(base, target string) {
	if u.gitRepo == "" {
		u.status = "No Git history loaded — start WIRE with --git DIR to compare commits."
		return
	}
	fromLoaded, err := gitstore.Load(u.gitRepo, base)
	if err != nil {
		u.status = "Diff: " + err.Error()
		return
	}
	toLoaded, err := gitstore.Load(u.gitRepo, target)
	if err != nil {
		u.status = "Diff: " + err.Error()
		return
	}
	u.openDiffLoaded(fromLoaded, toLoaded)
}

func (u *UI) openDiffLoaded(fromLoaded, toLoaded *gitstore.Loaded) {
	rep := diff.Compare(guiDiffSnapshotMeta(fromLoaded), guiDiffSnapshotMeta(toLoaded), fromLoaded.Graph, toLoaded.Graph)
	u.diffReport = &rep
	u.diffOpen = true
	u.diffScroll = 0
	u.diffMaxScroll = 0
	u.diffVisible = 0
	u.diffLines = nil
	u.diffWidth = 0
	u.compareOpen = false
	u.historyOpen = false
	u.historyDiffPick = false
	u.extrasOpen = false
	u.helpOpen = false
	u.sysMenuOpen = false
	u.chooser = nil
	u.contextNode = ""
	u.contextBox = rect{}
	u.searchFocused = false
	u.status = fmt.Sprintf("Diff %s → %s: nodes +%d -%d ~%d · edges +%d -%d ~%d.",
		fromLoaded.Commit.Short, toLoaded.Commit.Short,
		rep.Summary.NodesAdded, rep.Summary.NodesRemoved, rep.Summary.NodesChanged,
		rep.Summary.EdgesAdded, rep.Summary.EdgesRemoved, rep.Summary.EdgesChanged)
}

func (u *UI) closeDiff() {
	u.diffOpen = false
	u.diffReport = nil
	u.diffLines = nil
	u.diffScroll = 0
	u.diffMaxScroll = 0
	u.status = "Diff closed."
}

func (u *UI) scrollDiff(delta int) {
	u.diffScroll += delta
	if u.diffScroll < 0 {
		u.diffScroll = 0
	}
	if u.diffScroll > u.diffMaxScroll {
		u.diffScroll = u.diffMaxScroll
	}
}

func (u *UI) handleDiffKey(ev Event) {
	key := ev.Key
	switch key {
	case "ctrl+c":
		u.Close()
	case "escape", "esc", "q", "D", "shift+d":
		u.closeDiff()
	case "h":
		u.closeDiff()
		u.openHistory()
	case "up", "k":
		u.scrollDiff(-1)
	case "down", "j":
		u.scrollDiff(1)
	case "pageup", "pgup", "prior":
		step := u.diffVisible - 1
		if step < 1 {
			step = 10
		}
		u.scrollDiff(-step)
	case "pagedown", "pgdown", "next":
		step := u.diffVisible - 1
		if step < 1 {
			step = 10
		}
		u.scrollDiff(step)
	case "home":
		u.diffScroll = 0
	case "end":
		u.diffScroll = u.diffMaxScroll
	}
}

func (u *UI) buildGUIDiffLines(rep diff.Report, width int) []extraLine {
	if width < 120 {
		width = 120
	}
	green := hex("#34d399")
	red := hex("#f87171")
	amber := hex("#fbbf24")
	muted := pal.TextMuted
	dim := pal.TextDim
	textCol := pal.Text
	white := pal.White

	var lines []extraLine
	blank := func() {
		lines = append(lines, extraLine{lineH: 8})
	}
	addRaw := func(text string, font fontKind, size int, col color.NRGBA, lineH float64) {
		lines = append(lines, extraLine{text: text, font: font, size: size, color: col, lineH: lineH})
	}
	addWrapped := func(text string, indent int, font fontKind, size int, col color.NRGBA, lineH float64) {
		text = strings.TrimSpace(text)
		if text == "" {
			blank()
			return
		}
		prefix := strings.Repeat(" ", indent)
		prefixW := u.fonts.measure(font, size, prefix)
		wrapped := u.fonts.wrap(font, size, text, width-prefixW)
		for _, w := range wrapped {
			lines = append(lines, extraLine{text: prefix + w, font: font, size: size, color: col, lineH: lineH})
		}
	}

	addRaw("Snapshot diff", fontBold, 19, white, 26)
	from := guiShortOr(rep.From.Short, rep.From.Commit)
	to := guiShortOr(rep.To.Short, rep.To.Commit)
	addWrapped("from  "+from+"  "+rep.From.Subject, 0, fontRegular, 11, muted, 16)
	addWrapped("to    "+to+"  "+rep.To.Subject, 0, fontRegular, 11, muted, 16)
	blank()

	s := rep.Summary
	addRaw(fmt.Sprintf("nodes  +%d  -%d  ~%d          edges  +%d  -%d  ~%d",
		s.NodesAdded, s.NodesRemoved, s.NodesChanged,
		s.EdgesAdded, s.EdgesRemoved, s.EdgesChanged), fontBold, 12, textCol, 19)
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
		addWrapped("groups: "+strings.Join(parts, "  "), 0, fontRegular, 10, muted, 15)
	}
	if rep.Empty() {
		blank()
		addRaw("No differences between the two snapshots.", fontBold, 12, green, 18)
		return lines
	}

	section := func(title string, col color.NRGBA, n int) {
		if n == 0 {
			return
		}
		blank()
		addRaw(fmt.Sprintf("━━ %s (%d) ━━", title, n), fontBold, 12, col, 19)
	}
	styleForGroup := func(group string) string { return "" }
	_ = styleForGroup
	nodeLine := func(marker string, n *model.Node) string {
		grp := n.Group
		if grp == "" {
			grp = "other"
		}
		title := guiJoinNonEmpty(" · ", n.Title, n.Subtitle)
		text := fmt.Sprintf("%s %s %s  [%s/%s] %s", marker, render.KindGlyph(n.Kind), n.Label, grp, n.Kind, n.ID)
		if title != "" {
			text += "  " + title
		}
		return text
	}
	edgeLine := func(marker string, e *model.Edge) string {
		via := guiJoinNonEmpty(" | ", e.Label, e.Class, e.Kind)
		return fmt.Sprintf("%s %s --[%s]--> %s", marker, e.From, via, e.To)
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
				addWrapped(ch.Field+":", 2, fontBold, 11, amber, 16)
				addWrapped("from:", 4, fontBold, 10, dim, 14)
				for _, ln := range strings.Split(ch.From, "\n") {
					addWrapped(ln, 6, fontMono, 11, textCol, 16)
				}
				addWrapped("to:", 4, fontBold, 10, dim, 14)
				for _, ln := range strings.Split(ch.To, "\n") {
					addWrapped(ln, 6, fontMono, 11, textCol, 16)
				}
				continue
			}
			addWrapped(fmt.Sprintf("%s: %s → %s", ch.Field, changeValue(ch.From), changeValue(ch.To)), 2, fontRegular, 11, textCol, 16)
		}
	}

	section("NODES ADDED", green, len(rep.Nodes.Added))
	for _, n := range rep.Nodes.Added {
		addWrapped(nodeLine("+", n), 0, fontRegular, 11, green, 16)
	}
	section("NODES REMOVED", red, len(rep.Nodes.Removed))
	for _, n := range rep.Nodes.Removed {
		addWrapped(nodeLine("-", n), 0, fontRegular, 11, red, 16)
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
		addWrapped(nodeLine("~", n), 0, fontRegular, 11, amber, 16)
		writeChanges(c.Changes)
	}
	section("EDGES ADDED", green, len(rep.Edges.Added))
	for _, e := range rep.Edges.Added {
		if e != nil {
			addWrapped(edgeLine("+", e), 0, fontRegular, 11, green, 16)
		}
	}
	section("EDGES REMOVED", red, len(rep.Edges.Removed))
	for _, e := range rep.Edges.Removed {
		if e != nil {
			addWrapped(edgeLine("-", e), 0, fontRegular, 11, red, 16)
		}
	}
	section("EDGES CHANGED", amber, len(rep.Edges.Changed))
	for _, c := range rep.Edges.Changed {
		e := c.After
		if e == nil {
			e = c.Before
		}
		if e != nil {
			addWrapped(edgeLine("~", e), 0, fontRegular, 11, amber, 16)
		}
		writeChanges(c.Changes)
	}
	return lines
}

func (u *UI) drawDiff(c *canvas) {
	W, H := float64(u.width), float64(u.height)
	c.fillRect(0, 0, W, H, hex("#030712"), 0.66)
	u.addHit(rect{0, 0, W, H}, actDiffClose, "", 0)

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
	c.text(fontBold, 19, "Snapshot diff", x+20, y+48, pal.Text, 1)
	if u.diffReport == nil {
		c.text(fontRegular, 11, "No diff loaded.", x+24, y+96, pal.TextMuted, 1)
		return
	}
	rep := *u.diffReport
	from := guiShortOr(rep.From.Short, rep.From.Commit)
	to := guiShortOr(rep.To.Short, rep.To.Commit)
	subtitle := fmt.Sprintf("%s → %s · nodes +%d -%d ~%d · edges +%d -%d ~%d",
		from, to, rep.Summary.NodesAdded, rep.Summary.NodesRemoved, rep.Summary.NodesChanged,
		rep.Summary.EdgesAdded, rep.Summary.EdgesRemoved, rep.Summary.EdgesChanged)
	c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, subtitle, int(cardW-40)), x+20, y+67, pal.TextMuted, 1)

	pad := 18.0
	top := y + 86
	bottom := y + cardH - 42
	leftW := cardW * 0.27
	if leftW < 230 {
		leftW = 230
	}
	if leftW > 310 {
		leftW = 310
	}
	if leftW > cardW-320 {
		leftW = math.Max(190, cardW-320)
	}
	leftRect := rect{x + pad, top, leftW, bottom - top}
	c.roundRect(leftRect.X, leftRect.Y, leftRect.W, leftRect.H, 9, hex("#0b1324"), 1)
	c.roundRectStroke(leftRect.X, leftRect.Y, leftRect.W, leftRect.H, 9, 1.0, pal.Border, 1)
	c.text(fontBold, 11, "DIFF OVERVIEW", leftRect.X+12, leftRect.Y+21, pal.TextMuted, 1)
	ly := leftRect.Y + 42
	lx := leftRect.X + 12
	lw := leftRect.W - 24
	drawWrappedLeft := func(text string, kind fontKind, size int, col color.NRGBA, lineH float64) {
		for _, w := range u.fonts.wrap(kind, size, strings.TrimSpace(text), int(lw)) {
			if ly > leftRect.Y+leftRect.H-12 {
				return
			}
			c.text(kind, size, w, lx, ly, col, 1)
			ly += lineH
		}
	}
	drawWrappedLeft(from+" → "+to, fontBold, 12, pal.Text, 19)
	if rep.From.Subject != "" {
		drawWrappedLeft("from: "+rep.From.Subject, fontRegular, 10, pal.TextMuted, 15)
	}
	if rep.To.Subject != "" {
		drawWrappedLeft("to:   "+rep.To.Subject, fontRegular, 10, pal.TextMuted, 15)
	}
	ly += 8
	// Coloured summary counts segments.
	drawSummary := func(items ...struct {
		text string
		col  color.NRGBA
	}) {
		if ly > leftRect.Y+leftRect.H-12 {
			return
		}
		xx := lx
		for _, it := range items {
			c.text(fontBold, 12, it.text, xx, ly, it.col, 1)
			xx += float64(u.fonts.measure(fontBold, 12, it.text)) + 8
		}
		ly += 19
	}
	drawSummary(
		struct {
			text string
			col  color.NRGBA
		}{fmt.Sprintf("+%d", rep.Summary.NodesAdded), hex("#34d399")},
		struct {
			text string
			col  color.NRGBA
		}{fmt.Sprintf("-%d", rep.Summary.NodesRemoved), hex("#f87171")},
		struct {
			text string
			col  color.NRGBA
		}{fmt.Sprintf("~%d", rep.Summary.NodesChanged), hex("#fbbf24")},
		struct {
			text string
			col  color.NRGBA
		}{"nodes", pal.TextMuted},
	)
	drawSummary(
		struct {
			text string
			col  color.NRGBA
		}{fmt.Sprintf("+%d", rep.Summary.EdgesAdded), hex("#34d399")},
		struct {
			text string
			col  color.NRGBA
		}{fmt.Sprintf("-%d", rep.Summary.EdgesRemoved), hex("#f87171")},
		struct {
			text string
			col  color.NRGBA
		}{fmt.Sprintf("~%d", rep.Summary.EdgesChanged), hex("#fbbf24")},
		struct {
			text string
			col  color.NRGBA
		}{"edges", pal.TextMuted},
	)
	if rep.Empty() {
		ly += 6
		drawWrappedLeft("No differences between the two snapshots.", fontBold, 11, hex("#34d399"), 17)
	} else if groups := rep.GroupCounts(); len(groups) > 0 {
		ly += 8
		drawWrappedLeft("Groups", fontBold, 10, pal.TextMuted, 16)
		for _, gc := range groups {
			bit := gc.Group
			if gc.Added > 0 {
				bit += fmt.Sprintf("  +%d", gc.Added)
			}
			if gc.Removed > 0 {
				bit += fmt.Sprintf("  -%d", gc.Removed)
			}
			if gc.Changed > 0 {
				bit += fmt.Sprintf("  ~%d", gc.Changed)
			}
			drawWrappedLeft(bit, fontRegular, 11, pal.Text, 17)
		}
	}
	ly += 10
	drawWrappedLeft("+ added · − removed · ~ changed", fontRegular, 10, pal.TextDim, 15)
	drawWrappedLeft("↑↓ / PgUp / PgDn / wheel scroll", fontRegular, 10, pal.TextDim, 15)
	drawWrappedLeft("Home / End top / bottom", fontRegular, 10, pal.TextDim, 15)
	drawWrappedLeft("h history · Esc or D close", fontRegular, 10, pal.TextDim, 15)

	// Right content pane.
	rx := leftRect.X + leftRect.W + 14
	rightW := x + cardW - pad - rx
	rightRect := rect{rx, top, rightW, bottom - top}
	c.roundRect(rightRect.X, rightRect.Y, rightRect.W, rightRect.H, 9, hex("#0b1324"), 1)
	c.roundRectStroke(rightRect.X, rightRect.Y, rightRect.W, rightRect.H, 9, 1.0, pal.Border, 1)
	innerX := rightRect.X + 14
	innerW := int(rightRect.W - 28)
	if innerW != u.diffWidth || u.diffLines == nil {
		u.diffLines = u.buildGUIDiffLines(rep, innerW)
		u.diffWidth = innerW
	}
	contentRect := rect{float64(innerX), rightRect.Y + 10, float64(innerW), rightRect.H - 20}
	viewH := contentRect.H
	u.diffMaxScroll = maxExtraScroll(u.diffLines, viewH)
	if u.diffScroll > u.diffMaxScroll {
		u.diffScroll = u.diffMaxScroll
	}
	if u.diffScroll < 0 {
		u.diffScroll = 0
	}
	clip := clipFromRect(contentRect.inset(2, 2))
	yLine := contentRect.Y
	visible := 0
	for i := u.diffScroll; i < len(u.diffLines); i++ {
		ln := u.diffLines[i]
		yLine += ln.padBefore
		if yLine+ln.lineH > contentRect.Y+contentRect.H && visible > 0 {
			break
		}
		if ln.text != "" {
			baseline := yLine + float64(ln.size) + 2
			c.textClip(ln.font, ln.size, ln.text, contentRect.X, baseline, ln.color, 1, clip)
		}
		yLine += ln.lineH
		visible++
		if yLine > contentRect.Y+contentRect.H {
			break
		}
	}
	if visible < 1 {
		visible = 1
	}
	u.diffVisible = visible
	if u.diffMaxScroll > 0 {
		trackX := rightRect.X + rightRect.W - 9
		trackY := rightRect.Y + 10
		trackH := rightRect.H - 20
		c.roundRect(trackX, trackY, 3, trackH, 1.5, hex("#1c2740"), 1)
		thumbH := math.Max(20, trackH*float64(visible)/float64(len(u.diffLines)))
		if thumbH > trackH {
			thumbH = trackH
		}
		thumbY := trackY + (trackH-thumbH)*(float64(u.diffScroll)/float64(u.diffMaxScroll))
		c.roundRect(trackX, thumbY, 3, thumbH, 1.5, pal.BorderStrong, 1)
	}

	foot := "↑↓ / PgUp / PgDn / Home / End / wheel scroll · h history · Esc or D close"
	c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, foot, int(cardW-40)), x+20, y+cardH-22, pal.TextMuted, 1)
}

func guiShortOr(short, full string) string {
	if short != "" {
		return short
	}
	if len(full) > 8 {
		return full[:8]
	}
	if full == "" {
		return "-"
	}
	return full
}

func guiJoinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}
