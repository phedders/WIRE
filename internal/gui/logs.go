package gui

import (
	"fmt"
	"math"
	"strconv"

	"wire/internal/logs"
)

func (u *UI) openLog(kind string) {
	if u.g == nil || u.selected == "" {
		u.status = "No object selected — choose a systemd service or socket first."
		return
	}
	n := u.g.Node(u.selected)
	if !logs.IsTarget(n) {
		if kind == "syslog" {
			u.status = "Syslog scan is available for systemd service or socket units only."
		} else {
			u.status = "Journal is available for systemd service or socket units only."
		}
		return
	}
	if kind == "syslog" {
		u.logView = logs.Syslog(n)
	} else {
		u.logView = logs.Journal(n)
	}
	u.logKind = kind
	u.logOpen = true
	u.logScroll = 0
	u.logLayoutKey = ""
	u.logLines = nil
	u.logVisible = 1
	u.helpOpen = false
	u.sysMenuOpen = false
	u.chooser = nil
	u.contextNode = ""
	u.contextBox = rect{}
	u.searchFocused = false
	u.historyOpen = false
	u.extrasOpen = false
	u.diffOpen = false
	u.status = u.logView.Title + " — ↑↓/PgUp/PgDn/Home/End scroll · J journal · S syslog · Esc closes."
}

func (u *UI) closeLog() {
	u.logOpen = false
	u.status = "Log pager closed."
}

func (u *UI) scrollLog(delta int) {
	u.logScroll += delta
	if u.logScroll < 0 {
		u.logScroll = 0
	}
	if len(u.logLines) == 0 {
		return
	}
	maxScroll := maxExtraScroll(u.logLines, u.logViewH)
	if maxScroll < 0 {
		maxScroll = 0
	}
	if u.logScroll > maxScroll {
		u.logScroll = maxScroll
	}
}

func (u *UI) handleLogKey(ev Event) {
	switch ev.Key {
	case "ctrl+c", "ctrl+q":
		u.Close()
	case "escape", "esc", "q":
		u.closeLog()
	case "J", "shift+j":
		u.openLog("journal")
	case "S", "shift+s":
		u.openLog("syslog")
	case "up", "k":
		u.scrollLog(-1)
	case "down", "j":
		u.scrollLog(1)
	case "pageup", "pgup", "prior":
		step := u.logVisible - 1
		if step < 1 {
			step = 8
		}
		u.scrollLog(-step)
	case "pagedown", "pgdown", "next":
		step := u.logVisible - 1
		if step < 1 {
			step = 8
		}
		u.scrollLog(step)
	case "home":
		u.logScroll = 0
	case "end":
		u.logScroll = 1 << 30
		u.scrollLog(0)
	}
}

func (u *UI) drawLog(c *canvas) {
	W, H := float64(u.width), float64(u.height)
	c.fillRect(0, 0, W, H, hex("#030712"), 0.66)
	u.addHit(rect{0, 0, W, H}, actLogClose, "", 0)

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
	c.text(fontBold, 19, u.logView.Title, x+20, y+48, pal.Text, 1)
	c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, u.logView.Subtitle, int(cardW-40)), x+20, y+67, pal.TextMuted, 1)

	contentRect := rect{x + 18, y + 86, cardW - 36, cardH - 130}
	if contentRect.H < 60 {
		contentRect.H = 60
	}
	c.roundRect(contentRect.X, contentRect.Y, contentRect.W, contentRect.H, 9, hex("#080f1d"), 1)
	c.roundRectStroke(contentRect.X, contentRect.Y, contentRect.W, contentRect.H, 9, 1.0, pal.Border, 1)

	textW := int(contentRect.W - 28)
	key := u.logKind + "|" + u.logView.Title + "|" + strconv.Itoa(textW) + "|" + strconv.Itoa(len(u.logView.Content))
	if key != u.logLayoutKey || u.logLines == nil {
		u.logLines = u.extraMonoLines(u.logView.Content, textW, nil)
		u.logLayoutKey = key
	}
	viewH := contentRect.H - 12
	u.logViewH = viewH
	maxScroll := maxExtraScroll(u.logLines, viewH)
	if u.logScroll > maxScroll {
		u.logScroll = maxScroll
	}
	if u.logScroll < 0 {
		u.logScroll = 0
	}
	clip := clipFromRect(contentRect.inset(2, 2))
	yLine := contentRect.Y + 6
	visible := 0
	for i := u.logScroll; i < len(u.logLines); i++ {
		ln := u.logLines[i]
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
	u.logVisible = visible
	if maxScroll > 0 {
		trackX := contentRect.X + contentRect.W - 8
		trackY := contentRect.Y + 8
		trackH := contentRect.H - 16
		c.roundRect(trackX, trackY, 3, trackH, 1.5, hex("#1c2740"), 1)
		thumbH := math.Max(20, trackH*float64(visible)/float64(len(u.logLines)))
		if thumbH > trackH {
			thumbH = trackH
		}
		thumbY := trackY + (trackH-thumbH)*(float64(u.logScroll)/float64(maxScroll))
		c.roundRect(trackX, thumbY, 3, thumbH, 1.5, pal.BorderStrong, 1)
	}

	foot := fmt.Sprintf("↑↓/j/k scroll · PgUp/PgDn page · Home/End · J journal · S syslog · Esc closes")
	c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, foot, int(cardW-40)), x+20, y+cardH-22, pal.TextMuted, 1)
}
