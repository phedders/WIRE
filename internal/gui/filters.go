package gui

import (
	"fmt"
	"math"
	"strings"

	"wire/internal/filter"
)

func (u *UI) openFilterMenu(field, display, value string, x, y float64) {
	value = strings.TrimSpace(value)
	if field == "" || value == "" {
		return
	}
	u.filterMenuOpen = true
	u.filterMenuField = field
	u.filterMenuDisplay = display
	u.filterMenuValue = value
	u.filterMenuX, u.filterMenuY = x, y
	u.filterMenuSel = 0
	u.contextNode = ""
	u.helpOpen = false
	u.viewMenuOpen = false
	u.sysMenuOpen = false
	u.historyOpen = false
	u.extrasOpen = false
	u.logOpen = false
	u.diffOpen = false
	u.filterEditorOpen = false
	u.searchFocused = false
	u.status = "Filter " + display + " = " + value + " — choose whitelist, blacklist, editor or clear."
}

func (u *UI) closeFilterMenu() {
	u.filterMenuOpen = false
	u.filterMenuBox = rect{}
}

func (u *UI) filterMenuItems() []contextItem {
	d := u.filterMenuDisplay
	if d == "" {
		d = u.filterMenuField
	}
	items := []contextItem{
		{label: "Whitelist  " + d + " = " + u.filterMenuValue, arg: "whitelist", tip: tooltip{title: "Whitelist filter", body: "Show only objects whose " + d + " equals " + u.filterMenuValue + "."}},
		{label: "Blacklist  " + d + " = " + u.filterMenuValue, arg: "blacklist", tip: tooltip{title: "Blacklist filter", body: "Hide objects whose " + d + " equals " + u.filterMenuValue + "."}},
		{label: "Filter editor…", arg: "editor", tip: tooltip{title: "Filter editor", body: "Open the filter editor to view, toggle, remove or clear filters."}},
		{label: fmt.Sprintf("Clear all filters (%d)", len(u.filters)), arg: "clear", tip: tooltip{title: "Clear filters", body: "Remove every active whitelist and blacklist filter."}},
	}
	return items
}

func (u *UI) runFilterMenuAction(arg string) {
	field, display, value := u.filterMenuField, u.filterMenuDisplay, u.filterMenuValue
	u.closeFilterMenu()
	switch arg {
	case "whitelist":
		u.addFilter(filter.FromField(field, display, value, true))
	case "blacklist":
		u.addFilter(filter.FromField(field, display, value, false))
	case "editor":
		u.openFilterEditor()
	case "clear":
		u.clearFilters()
	}
}

func (u *UI) handleFilterMenuKey(ev Event) {
	items := u.filterMenuItems()
	switch ev.Key {
	case "ctrl+c", "ctrl+q":
		u.Close()
	case "escape", "esc", "q":
		u.closeFilterMenu()
		u.status = "Filter menu closed."
	case "up", "k":
		if u.filterMenuSel > 0 {
			u.filterMenuSel--
		}
	case "down", "j":
		if u.filterMenuSel < len(items)-1 {
			u.filterMenuSel++
		}
	case "home":
		u.filterMenuSel = 0
	case "end":
		u.filterMenuSel = len(items) - 1
	case "return", "enter", " ":
		if u.filterMenuSel >= 0 && u.filterMenuSel < len(items) {
			u.runFilterMenuAction(items[u.filterMenuSel].arg)
		}
	case "w":
		u.runFilterMenuAction("whitelist")
	case "b":
		u.runFilterMenuAction("blacklist")
	case "e":
		u.runFilterMenuAction("editor")
	case "c":
		u.runFilterMenuAction("clear")
	}
}

func (u *UI) addFilter(f filter.Filter) {
	before := len(u.filters)
	u.filters = filter.Add(u.filters, f)
	if len(u.filters) == before {
		u.status = "Filter already active: " + f.Describe() + "."
		return
	}
	u.afterFilterChange("Filter added: " + f.Describe() + ".")
}

func (u *UI) removeFilter(idx int) {
	if idx < 0 || idx >= len(u.filters) {
		return
	}
	removed := u.filters[idx]
	u.filters = filter.Remove(u.filters, idx)
	if u.filterEditorSel >= len(u.filters) && u.filterEditorSel > 0 {
		u.filterEditorSel = len(u.filters) - 1
	}
	u.afterFilterChange("Removed filter: " + removed.Describe() + ".")
}

func (u *UI) toggleFilterMode(idx int) {
	if idx < 0 || idx >= len(u.filters) {
		return
	}
	u.filters = filter.ToggleMode(u.filters, idx)
	u.afterFilterChange("Filter updated: " + u.filters[idx].Describe() + ".")
}

func (u *UI) clearFilters() {
	if len(u.filters) == 0 {
		u.status = "No active filters."
		return
	}
	n := len(u.filters)
	u.filters = nil
	u.filterEditorSel = 0
	u.filterEditorOffset = 0
	u.afterFilterChange(fmt.Sprintf("Cleared %d filter(s).", n))
}

func (u *UI) afterFilterChange(msg string) {
	u.layKey = ""
	u.afterGroupsChanged(msg)
	u.status = msg
}

func (u *UI) openFilterEditor() {
	u.filterEditorOpen = true
	u.filterMenuOpen = false
	u.contextNode = ""
	u.helpOpen = false
	u.viewMenuOpen = false
	u.sysMenuOpen = false
	u.historyOpen = false
	u.extrasOpen = false
	u.logOpen = false
	u.diffOpen = false
	u.searchFocused = false
	if u.filterEditorSel < 0 || u.filterEditorSel >= len(u.filters) {
		u.filterEditorSel = 0
	}
	u.filterEditorOffset = 0
	u.status = fmt.Sprintf("Filter editor — %d active filter(s).", len(u.filters))
}

func (u *UI) closeFilterEditor() {
	u.filterEditorOpen = false
	u.status = "Filter editor closed."
}

func (u *UI) handleFilterEditorKey(ev Event) {
	switch ev.Key {
	case "ctrl+c", "ctrl+q":
		u.Close()
	case "escape", "esc", "q", "F", "shift+f":
		u.closeFilterEditor()
	case "up", "k":
		if u.filterEditorSel > 0 {
			u.filterEditorSel--
		}
	case "down", "j":
		if u.filterEditorSel < len(u.filters)-1 {
			u.filterEditorSel++
		}
	case "home":
		u.filterEditorSel = 0
	case "end":
		if len(u.filters) > 0 {
			u.filterEditorSel = len(u.filters) - 1
		}
	case "pageup", "pgup", "prior":
		u.filterEditorSel = maxInt(0, u.filterEditorSel-5)
	case "pagedown", "pgdown", "next":
		u.filterEditorSel = minInt(maxInt(0, len(u.filters)-1), u.filterEditorSel+5)
	case "w", " ":
		if len(u.filters) > 0 {
			u.toggleFilterMode(u.filterEditorSel)
		}
	case "d", "delete", "backspace", "x":
		if len(u.filters) > 0 {
			u.removeFilter(u.filterEditorSel)
		}
	case "c":
		u.clearFilters()
	}
}

func (u *UI) drawFilterMenu(c *canvas) {
	items := u.filterMenuItems()
	W, H := float64(u.width), float64(u.height)
	u.addHit(rect{0, 0, W, H}, actFilterMenuClose, "", 0)
	const rowH = 28.0
	const headerH = 40.0
	width := 310.0
	if width > W-16 {
		width = W - 16
	}
	h := headerH + float64(len(items))*rowH + 8
	x, y := u.filterMenuX, u.filterMenuY
	if x+width > W-8 {
		x = W - 8 - width
	}
	if x < 8 {
		x = 8
	}
	if y+h > H-8 {
		y = H - 8 - h
	}
	if y < 8 {
		y = 8
	}
	card := rect{x, y, width, h}
	u.filterMenuBox = card
	c.roundRect(card.X+4, card.Y+6, card.W, card.H, 12, pal.Black, 0.45)
	c.roundRect(card.X, card.Y, card.W, card.H, 12, hex("#101a30"), 0.995)
	c.roundRectStroke(card.X, card.Y, card.W, card.H, 12, 1.3, pal.BorderStrong, 1)
	u.addHit(card, actNone, "", 0, tooltip{title: "Field filter", body: "Whitelist shows only matching objects; blacklist hides matching objects."})
	disp := u.filterMenuDisplay
	if disp == "" {
		disp = u.filterMenuField
	}
	c.text(fontBold, 11, u.fonts.fit(fontBold, 11, "Filter "+disp+" = "+u.filterMenuValue, int(width-24)), x+12, y+21, pal.Text, 1)
	c.fillRect(x+8, y+headerH-4, width-16, 1, pal.Border, 0.9)
	for i, it := range items {
		ry := y + headerH + float64(i)*rowH
		rr := rect{x + 5, ry, width - 10, rowH - 2}
		hov := u.hoveredHit(actFilterMenuSelect, it.arg, 0) || (u.filterMenuSel == i)
		bg := pal.BgPanel
		bd := pal.Border
		tc := pal.Text
		if hov {
			bg = pal.CardHover
			bd = pal.BorderStrong
			tc = pal.White
		}
		c.roundRect(rr.X, rr.Y, rr.W, rr.H, 6, bg, 0.92)
		if hov {
			c.roundRectStroke(rr.X, rr.Y, rr.W, rr.H, 6, 1.1, bd, 1)
		}
		col := tc
		if strings.HasPrefix(it.arg, "whitelist") {
			col = pal.Success
		} else if strings.HasPrefix(it.arg, "blacklist") {
			col = pal.Danger
		}
		c.text(fontRegular, 11, u.fonts.fit(fontRegular, 11, it.label, int(rr.W-18)), rr.X+9, rr.Y+17, col, 1)
		u.addHit(rr, actFilterMenuSelect, it.arg, 0, it.tip)
	}
}

func (u *UI) drawFilterEditor(c *canvas) {
	W, H := float64(u.width), float64(u.height)
	c.fillRect(0, 0, W, H, hex("#030712"), 0.66)
	u.addHit(rect{0, 0, W, H}, actFilterEditorClose, "", 0)

	cardW := math.Min(760, W-70)
	cardH := math.Min(640, H-70)
	if cardW < 420 {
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
	c.text(fontBold, 19, "Filter editor", x+20, y+48, pal.Text, 1)
	sub := fmt.Sprintf("%d active filter%s · whitelist shows only matches; blacklist hides matches", len(u.filters), plural(len(u.filters)))
	c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, sub, int(cardW-40)), x+20, y+67, pal.TextMuted, 1)
	// Top-right close chip.
	closeR := rect{x + cardW - 76, y + 22, 58, 28}
	chov := u.hoveredHit(actFilterEditorClose, "", 0)
	cbg := hex("#12203a")
	if chov {
		cbg = pal.CardHover
	}
	c.roundRect(closeR.X, closeR.Y, closeR.W, closeR.H, 7, cbg, 1)
	c.roundRectStroke(closeR.X, closeR.Y, closeR.W, closeR.H, 7, 1.1, pal.Border, 1)
	c.text(fontBold, 11, "Close", closeR.X+12, closeR.Y+18, pal.Text, 1)
	u.addHit(closeR, actFilterEditorClose, "", 0)

	listTop := y + 92
	listBottom := y + cardH - 68
	rowH := 42.0
	avail := int((listBottom - listTop) / rowH)
	if avail < 1 {
		avail = 1
	}
	if len(u.filters) == 0 {
		c.text(fontRegular, 12, "No active filters. Right-click an attribute or detail field and choose Whitelist or Blacklist.", x+24, listTop+26, pal.TextMuted, 1)
	} else {
		if u.filterEditorSel < 0 {
			u.filterEditorSel = 0
		}
		if u.filterEditorSel >= len(u.filters) {
			u.filterEditorSel = len(u.filters) - 1
		}
		if u.filterEditorSel < u.filterEditorOffset {
			u.filterEditorOffset = u.filterEditorSel
		}
		if u.filterEditorSel >= u.filterEditorOffset+avail {
			u.filterEditorOffset = u.filterEditorSel - avail + 1
		}
		maxOff := len(u.filters) - avail
		if maxOff < 0 {
			maxOff = 0
		}
		if u.filterEditorOffset > maxOff {
			u.filterEditorOffset = maxOff
		}
		if u.filterEditorOffset < 0 {
			u.filterEditorOffset = 0
		}
		for i := u.filterEditorOffset; i < len(u.filters) && i < u.filterEditorOffset+avail; i++ {
			f := u.filters[i]
			ry := listTop + float64(i-u.filterEditorOffset)*rowH
			rr := rect{x + 20, ry, cardW - 40, rowH - 4}
			isSel := i == u.filterEditorSel
			hov := u.hoveredHit(actFilterRemove, "", i) || u.hoveredHit(actFilterToggle, "", i)
			bg := hex("#0f182c")
			bd := pal.Border
			if hov {
				bg = pal.CardHover
			}
			if isSel {
				bg = pal.CardSel
				bd = pal.Accent
			}
			c.roundRect(rr.X, rr.Y, rr.W, rr.H, 8, bg, 1)
			c.roundRectStroke(rr.X, rr.Y, rr.W, rr.H, 8, 1.0, bd, 0.95)
			badge := "[W]"
			col := pal.Success
			if !f.Whitelist {
				badge = "[B]"
				col = pal.Danger
			}
			c.text(fontBold, 11, badge, rr.X+10, rr.Y+22, col, 1)
			disp := f.Display
			if disp == "" {
				disp = f.Field
			}
			val := "whitelist  " + disp + " = " + f.Value
			if !f.Whitelist {
				val = "blacklist  " + disp + " = " + f.Value
			}
			c.text(fontBold, 12, u.fonts.fit(fontBold, 12, val, int(rr.W-100)), rr.X+42, rr.Y+22, pal.Text, 1)
			// Remove button.
			rmR := rect{rr.X + rr.W - 32, rr.Y + 6, 24, rr.H - 12}
			rhov := u.hoveredHit(actFilterRemove, "", i)
			rbg := hex("#1a2540")
			if rhov {
				rbg = mix(pal.Danger, pal.BgPanel, 0.35)
			}
			c.roundRect(rmR.X, rmR.Y, rmR.W, rmR.H, 5, rbg, 1)
			c.roundRectStroke(rmR.X, rmR.Y, rmR.W, rmR.H, 5, 1.0, pal.Border, 1)
			c.text(fontBold, 12, "×", rmR.X+7, rmR.Y+rmR.H/2+4, pal.Text, 1)
			u.addHit(rr, actFilterToggle, "", i, tooltip{title: "Toggle filter mode", body: "Click to switch between whitelist and blacklist."})
			u.addHit(rmR, actFilterRemove, "", i, tooltip{title: "Remove filter", body: "Remove " + f.Describe() + "."})
		}
	}
	// Footer buttons: Clear all + hint.
	clearR := rect{x + cardW - 160, y + cardH - 48, 132, 30}
	clearEnabled := len(u.filters) > 0
	if clearEnabled {
		ch := u.hoveredHit(actFilterClear, "", 0)
		bg := mix(pal.BgPanel, pal.Danger, 0.25)
		bd := mix(pal.BgPanel, pal.Danger, 0.75)
		if ch {
			bg = mix(pal.BgPanel, pal.Danger, 0.45)
			bd = pal.Danger
		}
		c.roundRect(clearR.X, clearR.Y, clearR.W, clearR.H, 7, bg, 1)
		c.roundRectStroke(clearR.X, clearR.Y, clearR.W, clearR.H, 7, 1.1, bd, 1)
		c.text(fontBold, 11, "Clear all filters", clearR.X+16, clearR.Y+19, pal.Text, 1)
		u.addHit(clearR, actFilterClear, "", 0, tooltip{title: "Clear all filters", body: "Remove every active filter."})
	}
	foot := "↑↓/j/k select · w/space toggles whitelist/blacklist · d/Del removes · c clears all · Esc closes"
	c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, foot, int(cardW-220)), x+20, y+cardH-27, pal.TextMuted, 1)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
