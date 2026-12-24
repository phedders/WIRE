package gui

import (
	"fmt"
	"math"
	"strings"
	"time"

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

func (u *UI) compareFiltered() []gitstore.Branch {
	q := strings.ToLower(strings.TrimSpace(u.compareQuery))
	if q == "" {
		return u.compareBranches
	}
	out := make([]gitstore.Branch, 0, len(u.compareBranches))
	for _, b := range u.compareBranches {
		if compareBranchMatches(b, q) {
			out = append(out, b)
		}
	}
	return out
}

func (u *UI) clampCompareSel(n int) {
	if n <= 0 {
		u.compareSel, u.compareOffset = 0, 0
		return
	}
	if u.compareSel < 0 {
		u.compareSel = 0
	}
	if u.compareSel >= n {
		u.compareSel = n - 1
	}
}

// openCompare loads local branches and opens the branch comparison picker.
func (u *UI) openCompare() {
	if u.gitRepo == "" {
		u.status = "No Git history loaded — start WIRE with --git DIR to compare branches."
		return
	}
	branches, err := gitstore.ListBranches(u.gitRepo)
	if err != nil {
		u.status = "Branch compare: " + err.Error()
		return
	}
	if len(branches) == 0 {
		u.status = "Branch compare: repository has no branches."
		return
	}
	u.compareBranches = branches
	u.compareOpen = true
	u.compareQuery = ""
	u.compareOffset = 0
	u.compareSel = 0
	u.compareBase = ""
	u.historyOpen = false
	u.historyDiffPick = false
	u.diffOpen = false
	u.extrasOpen = false
	u.helpOpen = false
	u.helpFirstUse = false
	u.sysMenuOpen = false
	u.chooser = nil
	u.contextNode = ""
	u.contextBox = rect{}
	u.searchFocused = false
	u.filterMenuOpen = false
	u.filterEditorOpen = false
	u.logOpen = false
	u.viewMenuOpen = false
	for i, b := range u.compareFiltered() {
		if b.Commit.Hash == u.gitCommit {
			u.compareSel = i
			break
		}
	}
	u.status = "Branch compare: type to filter, ↑↓ move, Enter selects base then compares, b sets base, Esc/C closes."
}

func (u *UI) closeCompare() {
	u.compareOpen = false
	u.compareBase = ""
	u.status = "Branch compare closed."
}

func (u *UI) compareSelectedBranch() string {
	filtered := u.compareFiltered()
	u.clampCompareSel(len(filtered))
	if len(filtered) == 0 {
		return ""
	}
	return filtered[u.compareSel].Name
}

func (u *UI) moveCompareSel(delta int) {
	u.compareSel += delta
	u.clampCompareSel(len(u.compareFiltered()))
}

func (u *UI) markCompareBase() {
	name := u.compareSelectedBranch()
	if name == "" {
		u.status = "No highlighted branch to set as compare base."
		return
	}
	u.compareBase = name
	u.status = "Compare base set to " + name + " — choose the second branch and press Enter."
}

func (u *UI) chooseCompareBranch(name string) {
	if name == "" {
		return
	}
	if u.compareBase == "" {
		u.compareBase = name
		u.status = "Base branch selected: " + name + " — choose a second branch to compare (Enter/click); b changes base."
		return
	}
	if name == u.compareBase {
		u.status = "Base and target branch are the same; choose a different branch."
		return
	}
	base := u.compareBase
	u.compareOpen = false
	u.compareBase = ""
	u.openBranchDiff(base, name)
}

func (u *UI) openBranchDiff(base, target string) {
	if u.gitRepo == "" {
		u.status = "No Git history loaded — start WIRE with --git DIR to compare branches."
		return
	}
	fromLoaded, err := gitstore.Load(u.gitRepo, "refs/heads/"+base)
	if err != nil {
		u.status = "Branch compare: " + err.Error()
		return
	}
	toLoaded, err := gitstore.Load(u.gitRepo, "refs/heads/"+target)
	if err != nil {
		u.status = "Branch compare: " + err.Error()
		return
	}
	if !strings.HasPrefix(fromLoaded.Commit.Subject, "branch ") {
		fromLoaded.Commit.Subject = "branch " + base + " · " + fromLoaded.Commit.Subject
	}
	if !strings.HasPrefix(toLoaded.Commit.Subject, "branch ") {
		toLoaded.Commit.Subject = "branch " + target + " · " + toLoaded.Commit.Subject
	}
	u.openDiffLoaded(fromLoaded, toLoaded)
	if u.diffOpen && u.diffReport != nil {
		rep := u.diffReport
		u.status = fmt.Sprintf("Branch diff %s → %s: nodes +%d -%d ~%d · edges +%d -%d ~%d.",
			base, target, rep.Summary.NodesAdded, rep.Summary.NodesRemoved, rep.Summary.NodesChanged,
			rep.Summary.EdgesAdded, rep.Summary.EdgesRemoved, rep.Summary.EdgesChanged)
	}
}

func (u *UI) handleCompareKey(ev Event) {
	filtered := u.compareFiltered()
	key := ev.Key
	switch key {
	case "ctrl+c":
		u.Close()
		return
	case "escape", "esc", "q", "C", "shift+c":
		u.closeCompare()
		return
	case "up":
		u.moveCompareSel(-1)
		return
	case "down":
		u.moveCompareSel(1)
		return
	case "home":
		u.compareSel = 0
		u.clampCompareSel(len(filtered))
		return
	case "end":
		u.compareSel = len(filtered) - 1
		u.clampCompareSel(len(filtered))
		return
	case "pageup", "pgup", "prior":
		u.moveCompareSel(-8)
		return
	case "pagedown", "pgdown", "next":
		u.moveCompareSel(8)
		return
	case "b", "ctrl+b":
		u.markCompareBase()
		return
	case "d", "ctrl+d":
		if u.compareBase != "" {
			u.chooseCompareBranch(u.compareSelectedBranch())
		}
		return
	case "return", "enter":
		u.chooseCompareBranch(u.compareSelectedBranch())
		return
	case "backspace":
		r := []rune(u.compareQuery)
		if len(r) > 0 {
			u.compareQuery = string(r[:len(r)-1])
			u.compareSel = 0
			u.compareOffset = 0
		}
		return
	case "ctrl+u":
		u.compareQuery = ""
		u.compareSel = 0
		u.compareOffset = 0
		return
	}
	if ev.Runes != "" {
		u.compareQuery += ev.Runes
		u.compareSel = 0
		u.compareOffset = 0
	}
}

func (u *UI) drawCompare(c *canvas) {
	filtered := u.compareFiltered()
	u.clampCompareSel(len(filtered))
	W, H := float64(u.width), float64(u.height)
	c.fillRect(0, 0, W, H, hex("#030712"), 0.62)
	u.addHit(rect{0, 0, W, H}, actCompareClose, "", 0)

	cardW := math.Min(780, W-80)
	cardH := math.Min(680, H-80)
	if cardW < 380 {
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
	c.text(fontBold, 19, "Branch compare", x+20, y+48, pal.Text, 1)
	baseLabel := u.compareBase
	if baseLabel == "" {
		baseLabel = "(choose first)"
	}
	subtitle := fmt.Sprintf("%s · %d branch%s · base %s", u.gitRepo, len(u.compareBranches), plural(len(u.compareBranches)), baseLabel)
	c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, subtitle, int(cardW-40)), x+20, y+67, pal.TextMuted, 1)

	fr := rect{x + 20, y + 80, cardW - 40, 34}
	c.roundRect(fr.X, fr.Y, fr.W, fr.H, 7, hex("#0b1324"), 1)
	c.roundRectStroke(fr.X, fr.Y, fr.W, fr.H, 7, 1.2, pal.Accent, 1)
	gx, gy := fr.X+15, fr.Y+16
	c.circle(gx, gy, 4.2, pal.TextDim, 0.95)
	c.circle(gx, gy, 2.5, hex("#0b1324"), 1)
	c.line(gx+3.2, gy+3.2, gx+6.5, gy+6.5, 1.6, pal.TextDim, 0.95)
	countText := fmt.Sprintf("%d match%s", len(filtered), plural(len(filtered)))
	cw := float64(u.fonts.measure(fontRegular, 9, countText))
	c.text(fontRegular, 9, countText, fr.X+fr.W-12-cw, fr.Y+20, pal.TextDim, 1)
	filterText := u.compareQuery
	filterCol := pal.Text
	if filterText == "" {
		filterText = "Type to filter branches by name, hash, date or subject…"
		filterCol = pal.TextDim
	}
	filterText = u.fonts.fit(fontRegular, 12, filterText, int(fr.W-70))
	c.text(fontRegular, 12, filterText, fr.X+28, fr.Y+21, filterCol, 1)
	if u.compareQuery != "" {
		tw := float64(u.fonts.measure(fontRegular, 12, filterText))
		c.fillRect(fr.X+28+tw+1, fr.Y+8, 1.5, 18, pal.Accent, 0.9)
	}
	u.addHit(fr, actNone, "", 0, tooltip{title: "Filter branches", body: "Type to filter by branch name, commit hash, date, author or subject. Backspace deletes; Ctrl+U clears; ↑↓/PgUp/PgDn move; Enter selects base then compares; Esc/C closes."})

	top := y + 128
	bottom := y + cardH - 44
	const rowH = 36.0
	avail := int((bottom - top) / rowH)
	if avail < 1 {
		avail = 1
	}
	if len(filtered) == 0 {
		c.text(fontRegular, 11, "No branches match the filter.", x+24, top+20, pal.TextMuted, 1)
	} else {
		if u.compareSel < u.compareOffset {
			u.compareOffset = u.compareSel
		}
		if u.compareSel >= u.compareOffset+avail {
			u.compareOffset = u.compareSel - avail + 1
		}
		maxOff := len(filtered) - avail
		if maxOff < 0 {
			maxOff = 0
		}
		if u.compareOffset > maxOff {
			u.compareOffset = maxOff
		}
		if u.compareOffset < 0 {
			u.compareOffset = 0
		}
		for i := u.compareOffset; i < len(filtered) && i < u.compareOffset+avail; i++ {
			b := filtered[i]
			ry := top + float64(i-u.compareOffset)*rowH
			rr := rect{x + 14, ry, cardW - 28, rowH - 4}
			isSel := i == u.compareSel
			isBase := b.Name == u.compareBase
			isCurrent := b.Commit.Hash == u.gitCommit
			hov := u.hoveredHit(actCompareBranch, b.Name, 0)
			bg := hex("#0f182c")
			bd := pal.Border
			tc := pal.Text
			if isCurrent {
				bg = mix(pal.BgPanel, pal.Accent, 0.10)
				bd = mix(pal.BgPanel, pal.Accent, 0.45)
			}
			if hov {
				bg = pal.CardHover
				bd = pal.BorderStrong
			}
			if isSel {
				bg = pal.CardSel
				bd = pal.Selected
				tc = pal.White
			}
			c.roundRect(rr.X, rr.Y, rr.W, rr.H, 7, bg, 1)
			if isSel || isCurrent || hov {
				c.roundRectStroke(rr.X, rr.Y, rr.W, rr.H, 7, 1.0, bd, 0.95)
			}
			cy := ry + rr.H/2
			nameX := rr.X + 12
			rightReserve := 26.0
			if isBase {
				rightReserve += 44.0
			}
			date := b.Commit.Date.Local().Format("2006-01-02 15:04")
			hashX := rr.X + rr.W*0.42
			dateX := hashX + 76
			subjX := dateX + 116
			subjMax := int(rr.X + rr.W - rightReserve - subjX)
			if subjMax < 40 {
				subjMax = 40
			}
			c.text(fontBold, 12, u.fonts.fit(fontBold, 12, b.Name, int(hashX-nameX-10)), nameX, cy+4, tc, 1)
			c.text(fontMono, 10, b.Commit.Short, hashX, cy+3.5, pal.Accent, 1)
			c.text(fontMono, 10, date, dateX, cy+3.5, pal.TextMuted, 0.95)
			c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, b.Commit.Subject, subjMax), subjX, cy+3.5, pal.TextMuted, 1)
			if isBase {
				bcol := pal.Warning
				if isSel {
					bcol = pal.White
				}
				btw := float64(u.fonts.measure(fontBold, 9, "BASE"))
				c.text(fontBold, 9, "BASE", rr.X+rr.W-24-btw, cy+3, bcol, 0.95)
			}
			if isCurrent {
				c.circle(rr.X+rr.W-13, cy, 3.0, pal.Accent, 1)
			}
			body := fmt.Sprintf("%s\n%s · %s\n%s", b.Name, b.Commit.Subject, b.Commit.Date.Local().Format("2006-01-02 15:04:05"), b.Commit.Hash)
			if isBase {
				body += " · compare base"
			}
			if u.compareBase == "" {
				body += "\nClick or press Enter to select as compare base."
			} else {
				body += "\nClick or press Enter to compare with " + u.compareBase + "."
			}
			u.addHit(rr, actCompareBranch, b.Name, 0, tooltip{title: "Branch " + b.Name, body: body})
		}
	}
	if len(filtered) > avail {
		trackX := x + cardW - 9
		trackY := top
		trackH := bottom - top - 4
		c.roundRect(trackX, trackY, 3, trackH, 1.5, hex("#1c2740"), 1)
		thumbH := math.Max(24, float64(trackH)*float64(avail)/float64(len(filtered)))
		maxScroll := float64(len(filtered) - avail)
		if maxScroll < 1 {
			maxScroll = 1
		}
		thumbY := trackY + (float64(trackH)-thumbH)*(float64(u.compareOffset)/maxScroll)
		c.roundRect(trackX, thumbY, 3, thumbH, 1.5, pal.BorderStrong, 1)
	}
	foot := "Type to filter · ↑↓/PgUp/PgDn move · Enter select/compare · b base · Esc/C close"
	c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, foot, int(cardW-40)), x+20, y+cardH-18, pal.TextMuted, 1)
}
