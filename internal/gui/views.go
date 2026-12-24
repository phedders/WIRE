package gui

import (
	"fmt"
	"math"

	"wire/internal/model"
)

type viewChoice struct {
	id, title string
	count     int
}

func (u *UI) viewChoices() []viewChoice {
	counts := map[string]int{}
	for _, n := range u.g.Nodes {
		counts[n.Group]++
	}
	out := make([]viewChoice, 0, 1+len(model.ViewOrder))
	out = append(out, viewChoice{id: "*", title: "All", count: len(u.g.Nodes)})
	for _, grp := range model.ViewOrder {
		out = append(out, viewChoice{id: grp, title: model.GroupTitles[grp], count: counts[grp]})
	}
	return out
}

func (u *UI) activeViewID() string {
	enabled := 0
	only := ""
	for _, grp := range model.GroupOrder {
		if u.groups[grp] {
			enabled++
			only = grp
		}
	}
	switch enabled {
	case 0:
		return ""
	case len(model.GroupOrder):
		return "*"
	case 1:
		return only
	}
	return ""
}

func (u *UI) openViewMenu() {
	u.viewMenuOpen = true
	u.viewMenuOffset = 0
	active := u.activeViewID()
	u.viewMenuSel = 0
	for i, ch := range u.viewChoices() {
		if ch.id == active {
			u.viewMenuSel = i
			break
		}
	}
	u.helpOpen = false
	u.sysMenuOpen = false
	u.chooser = nil
	u.historyOpen = false
	u.extrasOpen = false
	u.logOpen = false
	u.diffOpen = false
	u.contextNode = ""
	u.contextBox = rect{}
	u.searchFocused = false
	u.status = "View selector — choose a group view to jump to (↑↓/j/k, Enter, Esc/v closes)."
}

func (u *UI) closeViewMenu() {
	u.viewMenuOpen = false
	u.status = "View selector closed."
}

func (u *UI) moveViewSel(delta int) {
	choices := u.viewChoices()
	if len(choices) == 0 {
		return
	}
	u.viewMenuSel += delta
	if u.viewMenuSel < 0 {
		u.viewMenuSel = 0
	}
	if u.viewMenuSel >= len(choices) {
		u.viewMenuSel = len(choices) - 1
	}
}

func (u *UI) selectView(id string) {
	u.viewMenuOpen = false
	if id == "*" {
		for _, grp := range model.GroupOrder {
			u.groups[grp] = true
		}
		u.afterGroupsChanged("View: All.")
		u.status = "View: All (every group shown)."
		return
	}
	if _, ok := u.groups[id]; !ok {
		return
	}
	for _, grp := range model.GroupOrder {
		u.groups[grp] = grp == id
	}
	u.afterGroupsChanged("View: " + model.GroupTitles[id] + ".")
	u.status = "View: " + model.GroupTitles[id] + "."
}

func (u *UI) handleViewMenuKey(ev Event) {
	switch ev.Key {
	case "ctrl+c", "ctrl+q":
		u.Close()
	case "escape", "esc", "q", "v":
		u.closeViewMenu()
	case "up", "k":
		u.moveViewSel(-1)
	case "down", "j":
		u.moveViewSel(1)
	case "pageup", "pgup", "prior":
		u.moveViewSel(-5)
	case "pagedown", "pgdown", "next":
		u.moveViewSel(5)
	case "home":
		u.viewMenuSel = 0
	case "end":
		u.viewMenuSel = len(u.viewChoices()) - 1
	case "return", "enter", " ":
		choices := u.viewChoices()
		if u.viewMenuSel >= 0 && u.viewMenuSel < len(choices) {
			u.selectView(choices[u.viewMenuSel].id)
		}
	}
}

func (u *UI) drawViewMenu(c *canvas) {
	W, H := float64(u.width), float64(u.height)
	c.fillRect(0, 0, W, H, hex("#030712"), 0.66)
	u.addHit(rect{0, 0, W, H}, actViewClose, "", 0)

	cardW := math.Min(600, W-70)
	cardH := math.Min(650, H-70)
	if cardW < 360 {
		cardW = W - 24
	}
	if cardH < 320 {
		cardH = H - 24
	}
	x := (W - cardW) / 2
	y := (H - cardH) / 2
	c.roundRect(x+5, y+8, cardW, cardH, 16, pal.Black, 0.45)
	c.roundRect(x, y, cardW, cardH, 16, hex("#101a30"), 0.995)
	c.roundRectStroke(x, y, cardW, cardH, 16, 1.4, pal.BorderStrong, 1)
	u.addHit(rect{x, y, cardW, cardH}, actNone, "", 0)

	c.roundRect(x+20, y+16, 36, 3, 1.5, pal.Accent, 1)
	c.text(fontBold, 19, "View selector", x+20, y+48, pal.Text, 1)
	sub := "Jump to one group view or All · group chips can still customize afterward"
	c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, sub, int(cardW-40)), x+20, y+67, pal.TextMuted, 1)

	choices := u.viewChoices()
	if len(choices) == 0 {
		return
	}
	if u.viewMenuSel < 0 {
		u.viewMenuSel = 0
	}
	if u.viewMenuSel >= len(choices) {
		u.viewMenuSel = len(choices) - 1
	}
	activeID := u.activeViewID()
	listTop := y + 88
	listBottom := y + cardH - 44
	const rowH = 32.0
	avail := int((listBottom - listTop) / rowH)
	if avail < 1 {
		avail = 1
	}
	if u.viewMenuSel < u.viewMenuOffset {
		u.viewMenuOffset = u.viewMenuSel
	}
	if u.viewMenuSel >= u.viewMenuOffset+avail {
		u.viewMenuOffset = u.viewMenuSel - avail + 1
	}
	maxOff := len(choices) - avail
	if maxOff < 0 {
		maxOff = 0
	}
	if u.viewMenuOffset > maxOff {
		u.viewMenuOffset = maxOff
	}
	if u.viewMenuOffset < 0 {
		u.viewMenuOffset = 0
	}
	rowX := x + 18
	rowW := cardW - 36
	for i := u.viewMenuOffset; i < len(choices) && i < u.viewMenuOffset+avail; i++ {
		ch := choices[i]
		ry := listTop + float64(i-u.viewMenuOffset)*rowH
		rr := rect{rowX, ry + 2, rowW, rowH - 4}
		isSel := i == u.viewMenuSel
		isActive := ch.id == activeID
		hov := u.hoveredHit(actViewSelect, ch.id, 0)
		col := pal.Accent
		if ch.id != "*" {
			col = groupColor(ch.id)
		}
		bg := hex("#0f182c")
		bd := pal.Border
		if hov {
			bg = pal.CardHover
			bd = pal.BorderStrong
		}
		if isSel {
			bg = pal.CardSel
			bd = col
		}
		c.roundRect(rr.X, rr.Y, rr.W, rr.H, 8, bg, 1)
		if isSel || hov || isActive {
			c.roundRectStroke(rr.X, rr.Y, rr.W, rr.H, 8, 1.1, bd, 0.95)
		}
		c.circle(rr.X+16, rr.Y+rr.H/2, 4.2, col, 1)
		title := ch.title
		c.text(fontBold, 12, u.fonts.fit(fontBold, 12, title, int(rr.W-150)), rr.X+30, rr.Y+20, pal.Text, 1)
		if isActive {
			c.text(fontBold, 9, "● current", rr.X+rr.W-118, rr.Y+19, col, 1)
		}
		cnt := fmt.Sprintf("%d object%s", ch.count, plural(ch.count))
		cw := float64(u.fonts.measure(fontRegular, 10, cnt))
		c.text(fontRegular, 10, cnt, rr.X+rr.W-12-cw, rr.Y+20, pal.TextMuted, 1)
		u.addHit(rr, actViewSelect, ch.id, 0, tooltip{
			title: "View: " + ch.title,
			body:  fmt.Sprintf("%d object%s · click or press Enter to show only this view (All shows every group).", ch.count, plural(ch.count)),
		})
	}
	if maxOff > 0 && len(choices) > avail {
		foot := fmt.Sprintf("%d–%d of %d", u.viewMenuOffset+1, u.viewMenuOffset+avail, len(choices))
		c.text(fontRegular, 9, foot, rowX, listBottom+14, pal.TextDim, 1)
	}
	foot := "↑↓/j/k move · PgUp/PgDn · Home/End · Enter switch · Esc/v close"
	c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, foot, int(cardW-40)), x+20, y+cardH-18, pal.TextMuted, 1)
}
