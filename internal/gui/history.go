package gui

import (
	"fmt"
	"math"
	"strings"
	"time"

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

func (u *UI) currentHistoryCommit() *gitstore.Commit {
	for i := range u.historyCommits {
		if u.historyCommits[i].Hash == u.gitCommit {
			return &u.historyCommits[i]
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

func (u *UI) historyFiltered() []gitstore.Commit {
	q := strings.ToLower(strings.TrimSpace(u.historyQuery))
	if q == "" {
		return u.historyCommits
	}
	out := make([]gitstore.Commit, 0, len(u.historyCommits))
	for _, c := range u.historyCommits {
		if historyCommitMatches(c, q) {
			out = append(out, c)
		}
	}
	return out
}

func (u *UI) resetHistoryFilter() {
	u.historySel = 0
	u.historyOffset = 0
}

func (u *UI) clampHistorySel(n int) {
	if n <= 0 {
		u.historySel, u.historyOffset = 0, 0
		return
	}
	if u.historySel < 0 {
		u.historySel = 0
	}
	if u.historySel >= n {
		u.historySel = n - 1
	}
}

// openHistory shows the searchable git commit picker.
func (u *UI) openHistory() {
	if u.gitRepo == "" {
		u.status = "No Git history loaded — start WIRE with --git DIR to explore snapshots."
		return
	}
	if len(u.historyCommits) == 0 {
		if commits, err := gitstore.ListCommits(u.gitRepo); err == nil {
			u.historyCommits = commits
		} else {
			u.status = "Snapshot history: " + err.Error()
			return
		}
	}
	u.historyOpen = true
	u.historyQuery = ""
	u.historyOffset = 0
	u.historySel = 0
	u.historyBase = u.gitCommit
	u.historyDiffPick = false
	u.helpOpen = false
	u.sysMenuOpen = false
	u.chooser = nil
	u.contextNode = ""
	u.contextBox = rect{}
	u.searchFocused = false
	u.extrasOpen = false
	u.diffOpen = false
	for i, c := range u.historyFiltered() {
		if c.Hash == u.gitCommit {
			u.historySel = i
			break
		}
	}
	u.status = "Snapshot history: type to filter commits, ↑↓/PgUp/PgDn move, Enter load snapshot, Esc close."
}

// openHistoryForDiff (D key) opens the picker to choose a commit to compare
// with the currently displayed snapshot.
func (u *UI) openHistoryForDiff() {
	if u.gitRepo == "" {
		u.status = "No Git history loaded — start WIRE with --git DIR to compare commits."
		return
	}
	u.openHistory()
	if !u.historyOpen {
		return
	}
	u.historyBase = u.gitCommit
	u.historyDiffPick = true
	u.status = fmt.Sprintf("Choose a commit to diff with %s (Enter show diff, Ctrl+B change base, Esc cancel).", shortCommit(u.gitCommit))
}

func (u *UI) historySelectedHash() string {
	filtered := u.historyFiltered()
	u.clampHistorySel(len(filtered))
	if len(filtered) == 0 {
		return ""
	}
	return filtered[u.historySel].Hash
}

func (u *UI) markHistoryBase() {
	hash := u.historySelectedHash()
	if hash == "" {
		u.status = "No highlighted commit to set as diff base."
		return
	}
	u.historyBase = hash
	u.status = "Diff base set to " + shortCommit(hash) + "."
}

func (u *UI) diffHistorySelection() {
	target := u.historySelectedHash()
	if target == "" {
		u.status = "No highlighted commit to diff."
		return
	}
	base := u.historyBase
	if base == "" {
		base = u.gitCommit
	}
	if base == target {
		u.status = "Diff base and highlighted commit are the same; choose another commit (Ctrl+B sets base)."
		return
	}
	u.openDiff(base, target)
}

func (u *UI) moveHistorySel(delta int) {
	filtered := u.historyFiltered()
	u.historySel += delta
	u.clampHistorySel(len(filtered))
}

func (u *UI) handleHistoryKey(ev Event) {
	filtered := u.historyFiltered()
	key := ev.Key
	switch key {
	case "ctrl+c":
		u.Close()
		return
	case "escape", "esc":
		u.historyOpen = false
		u.status = "Snapshot history closed."
		return
	case "up":
		u.moveHistorySel(-1)
		return
	case "down":
		u.moveHistorySel(1)
		return
	case "home":
		u.historySel = 0
		u.clampHistorySel(len(filtered))
		return
	case "end":
		u.historySel = len(filtered) - 1
		u.clampHistorySel(len(filtered))
		return
	case "pageup", "pgup", "prior":
		u.moveHistorySel(-8)
		return
	case "pagedown", "pgdown", "next":
		u.moveHistorySel(8)
		return
	case "ctrl+b":
		u.markHistoryBase()
		return
	case "ctrl+d":
		u.diffHistorySelection()
		return
	case "return", "enter":
		u.clampHistorySel(len(filtered))
		if len(filtered) == 0 {
			u.status = "No commits match the history filter."
			return
		}
		if u.historyDiffPick {
			base := u.historyBase
			if base == "" {
				base = u.gitCommit
			}
			target := filtered[u.historySel].Hash
			if base == target {
				u.status = "Diff base and highlighted commit are the same; choose another commit (Ctrl+B sets base)."
				return
			}
			u.openDiff(base, target)
			return
		}
		u.loadHistoryCommit(filtered[u.historySel].Hash)
		return
	case "backspace":
		r := []rune(u.historyQuery)
		if len(r) > 0 {
			u.historyQuery = string(r[:len(r)-1])
			u.resetHistoryFilter()
		}
		return
	case "ctrl+u":
		u.historyQuery = ""
		u.resetHistoryFilter()
		return
	}
	if ev.Runes != "" {
		u.historyQuery += ev.Runes
		u.resetHistoryFilter()
	}
}

// loadHistoryCommit switches the canvas to another snapshot commit.
func (u *UI) loadHistoryCommit(hash string) {
	loaded, err := gitstore.Load(u.gitRepo, hash)
	if err != nil {
		u.status = "History: " + err.Error()
		return
	}
	if commits, err := gitstore.ListCommits(u.gitRepo); err == nil && len(commits) > 0 {
		u.historyCommits = commits
	}
	u.g = loaded.Graph
	layout.AssignRanks(u.g)
	u.gitCommit = loaded.Commit.Hash
	u.historyBase = loaded.Commit.Hash
	u.historyDiffPick = false
	u.diffOpen = false
	u.diffReport = nil
	u.diffLines = nil
	u.extras = append([]extras.Data(nil), loaded.Extras...)
	u.extrasOpen = false
	u.extrasSel = 0
	u.extrasFormat = ""
	u.extrasScroll = 0
	u.extrasListOffset = 0
	u.extrasLayoutKey = ""
	u.extrasLines = nil
	u.historyOpen = false
	u.helpOpen = false
	u.sysMenuOpen = false
	u.chooser = nil
	u.contextNode = ""
	u.contextBox = rect{}
	u.searchFocused = false
	u.search = ""
	u.searchMatches = nil
	u.searchSel = 0
	u.searchDropOffset = 0
	u.selected = ""
	u.noSelection = false
	u.hovered = ""
	u.hoverKey = ""
	u.history = nil
	u.subsystem = ""
	u.linked = false
	u.isolation = isolationOff
	u.inspScroll = 0
	u.flipModules = false
	u.opts.FlipModuleChain = false
	u.edgeCache = nil
	u.lay = nil
	u.layKey = ""
	u.viewReady = false
	// Prefer the root mount when visible, following NewUI's startup rule.
	for _, n := range u.g.Nodes {
		if n.Kind == "mount" && n.Label == "/" && u.groups[n.Group] {
			u.selected = n.ID
			break
		}
	}
	u.rebuildLayout(true)
	if u.selected == "" {
		u.selectFirstVisible()
	}
	u.rebuildLayout(false)
	if u.selected != "" {
		u.centerOnNode(u.selected, 0.92)
	} else {
		u.fitView()
	}
	u.status = fmt.Sprintf("Loaded snapshot %s — %s (%d objects, %d flows). Press h for history.",
		loaded.Commit.Short, loaded.Commit.Subject, len(u.g.Nodes), len(u.g.Edges))
}

func (u *UI) drawHistory(c *canvas) {
	filtered := u.historyFiltered()
	u.clampHistorySel(len(filtered))
	W, H := float64(u.width), float64(u.height)
	c.fillRect(0, 0, W, H, hex("#030712"), 0.62)
	u.addHit(rect{0, 0, W, H}, actHistoryClose, "", 0)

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
	c.text(fontBold, 19, "Snapshot history", x+20, y+48, pal.Text, 1)
	subtitle := fmt.Sprintf("%s · %d commit%s · current %s · base %s", u.gitRepo, len(u.historyCommits), plural(len(u.historyCommits)), shortCommit(u.gitCommit), shortCommit(u.historyBase))
	c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, subtitle, int(cardW-40)), x+20, y+67, pal.TextMuted, 1)

	// Searchable filter field plus diff controls.
	const baseW, diffW, btnGap = 84.0, 62.0, 8.0
	fr := rect{x + 20, y + 80, cardW - 40 - baseW - diffW - 2*btnGap, 34}
	c.roundRect(fr.X, fr.Y, fr.W, fr.H, 7, hex("#0b1324"), 1)
	c.roundRectStroke(fr.X, fr.Y, fr.W, fr.H, 7, 1.2, pal.Accent, 1)
	gx, gy := fr.X+15, fr.Y+16
	c.circle(gx, gy, 4.2, pal.TextDim, 0.95)
	c.circle(gx, gy, 2.5, hex("#0b1324"), 1)
	c.line(gx+3.2, gy+3.2, gx+6.5, gy+6.5, 1.6, pal.TextDim, 0.95)
	countText := fmt.Sprintf("%d match%s", len(filtered), plural(len(filtered)))
	cw := float64(u.fonts.measure(fontRegular, 9, countText))
	c.text(fontRegular, 9, countText, fr.X+fr.W-12-cw, fr.Y+20, pal.TextDim, 1)
	filterText := u.historyQuery
	if filterText == "" {
		filterText = "Type to filter by hash, date, author or subject…"
	}
	filterCol := pal.Text
	if u.historyQuery == "" {
		filterCol = pal.TextDim
	}
	filterText = u.fonts.fit(fontRegular, 12, filterText, int(fr.W-70))
	c.text(fontRegular, 12, filterText, fr.X+28, fr.Y+21, filterCol, 1)
	if u.historyQuery != "" {
		tw := float64(u.fonts.measure(fontRegular, 12, filterText))
		c.fillRect(fr.X+28+tw+1, fr.Y+8, 1.5, 18, pal.Accent, 0.9)
	}
	u.addHit(fr, actNone, "", 0, tooltip{title: "Filter commits", body: "Type to search commits by hash, date, author, email or subject. Backspace deletes; Ctrl+U clears; ↑↓/PgUp/PgDn move; Enter loads; Esc closes."})
	type histBtn struct {
		label string
		act   action
		w     float64
	}
	hbtns := []histBtn{
		{"Set base", actHistoryBase, baseW},
		{"Diff", actHistoryDiff, diffW},
	}
	bx := fr.X + fr.W + btnGap
	for _, hb := range hbtns {
		br := rect{bx, fr.Y, hb.w, fr.H}
		hov := u.hoveredHit(hb.act, "", 0)
		bg := hex("#10192d")
		bd := pal.Border
		tc := pal.TextMuted
		enabled := true
		if hb.act == actHistoryDiff && len(filtered) == 0 {
			enabled = false
		}
		if enabled {
			tc = pal.Text
		}
		if hov && enabled {
			bg = pal.CardHover
			bd = pal.Accent
			tc = pal.White
		}
		c.roundRect(br.X, br.Y, br.W, br.H, 7, bg, 1)
		c.roundRectStroke(br.X, br.Y, br.W, br.H, 7, 1.1, bd, 1)
		tw := float64(u.fonts.measure(fontBold, 11, hb.label))
		c.text(fontBold, 11, hb.label, br.X+(br.W-tw)/2, br.Y+21, tc, 1)
		if enabled {
			u.addHit(br, hb.act, "", 0)
		} else {
			u.addHit(br, actNone, "", 0)
		}
		bx += hb.w + btnGap
	}

	top := y + 128
	bottom := y + cardH - 44
	const rowH = 34.0
	avail := int((bottom - top) / rowH)
	if avail < 1 {
		avail = 1
	}
	if len(filtered) == 0 {
		c.text(fontRegular, 11, "No commits match the filter.", x+24, top+20, pal.TextMuted, 1)
	} else {
		if u.historySel < u.historyOffset {
			u.historyOffset = u.historySel
		}
		if u.historySel >= u.historyOffset+avail {
			u.historyOffset = u.historySel - avail + 1
		}
		maxOff := len(filtered) - avail
		if maxOff < 0 {
			maxOff = 0
		}
		if u.historyOffset > maxOff {
			u.historyOffset = maxOff
		}
		if u.historyOffset < 0 {
			u.historyOffset = 0
		}
		for i := u.historyOffset; i < len(filtered) && i < u.historyOffset+avail; i++ {
			co := filtered[i]
			ry := top + float64(i-u.historyOffset)*rowH
			rr := rect{x + 14, ry, cardW - 28, rowH - 4}
			isSel := i == u.historySel
			isCurrent := co.Hash == u.gitCommit
			isBase := co.Hash == u.historyBase
			hov := u.hoveredHit(actHistoryCommit, co.Hash, 0)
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
			date := co.Date.Local().Format("2006-01-02 15:04")
			c.text(fontMono, 10, co.Short, rr.X+12, cy+3.5, pal.Accent, 1)
			c.text(fontMono, 10, date, rr.X+79, cy+3.5, pal.TextMuted, 0.95)
			subjX := rr.X + 184
			rightReserve := 26.0
			if isBase {
				rightReserve += 38.0
			}
			subjMax := int(rr.X + rr.W - rightReserve - subjX)
			if subjMax < 30 {
				subjMax = 30
			}
			subjCol := tc
			if !isSel {
				subjCol = pal.Text
			}
			c.text(fontBold, 11, u.fonts.fit(fontBold, 11, co.Subject, subjMax), subjX, cy+4, subjCol, 1)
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
			body := fmt.Sprintf("%s\n%s · %s\n%s", co.Subject, co.Author, co.Date.Local().Format("2006-01-02 15:04:05"), co.Hash)
			if isCurrent {
				body += " · current snapshot"
			}
			if isBase {
				body += " · diff base"
			}
			body += "\nClick or press Enter to load this snapshot."
			u.addHit(rr, actHistoryCommit, co.Hash, 0, tooltip{title: "Snapshot " + co.Short, body: body})
		}
	}

	// Scrollbar.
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
		thumbY := trackY + (float64(trackH)-thumbH)*(float64(u.historyOffset)/maxScroll)
		c.roundRect(trackX, thumbY, 3, thumbH, 1.5, pal.BorderStrong, 1)
	}

	foot := "Type to filter · ↑↓/PgUp/PgDn move · Enter load · Ctrl+D diff · Ctrl+B base · Esc close"
	if u.historyDiffPick {
		foot = "Type to filter · ↑↓/PgUp/PgDn move · Enter diff vs base · Ctrl+B base · Esc cancel"
	}
	if len(filtered) > 0 {
		foot = fmt.Sprintf("%d–%d of %d commits · %s",
			u.historyOffset+1, minInt(len(filtered), u.historyOffset+avail), len(filtered), foot)
	}
	c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, foot, int(cardW-40)), x+20, y+cardH-22, pal.TextMuted, 1)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
