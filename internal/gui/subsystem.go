package gui

import (
	"fmt"
	"math"

	"wire/internal/model"
	"wire/internal/subsystem"
)

// The subsystem tree model lives in internal/subsystem so the TUI can offer
// the same /sys-modeled selector. These aliases keep the GUI methods concise.
type subsystemNode = subsystem.Node
type sysRow = subsystem.Row

func buildSubsystemTree(g *model.Graph) *subsystemNode { return subsystem.Build(g) }
func findSubsystem(t *subsystemNode, id string) *subsystemNode {
	return subsystem.Find(t, id)
}
func findSubsystemByPath(t *subsystemNode, spec string) *subsystemNode {
	return subsystem.FindByPath(t, spec)
}
func findSubsystemParent(t *subsystemNode, id string) *subsystemNode {
	return subsystem.FindParent(t, id)
}
func visibleSubsystemRows(root *subsystemNode, expanded map[string]bool) []sysRow {
	return subsystem.VisibleRows(root, expanded)
}
func subsystemParentChain(root *subsystemNode, id string) []string {
	return subsystem.ParentChain(root, id)
}

// when no subsystem zoom is applied.
func (u *UI) subsystemSet() map[string]bool {
	if u.subsystem == "" || u.g == nil {
		return nil
	}
	tree := buildSubsystemTree(u.g)
	node := findSubsystem(tree, u.subsystem)
	if node == nil || node.Match == nil {
		return nil
	}
	set := map[string]bool{}
	for _, n := range u.g.Nodes {
		if node.Match(n) {
			set[n.ID] = true
		}
	}
	return set
}

func (u *UI) subsystemNode() *subsystemNode {
	if u.g == nil || u.subsystem == "" {
		return nil
	}
	return findSubsystem(buildSubsystemTree(u.g), u.subsystem)
}

func (u *UI) subsystemPath() string {
	if n := u.subsystemNode(); n != nil {
		return n.Path
	}
	return ""
}

func (u *UI) subsystemObjectCount() int {
	if u.subsystem == "" || u.lay == nil {
		return 0
	}
	return len(u.lay.Pos)
}

func intersectSets(a, b map[string]bool) map[string]bool {
	out := map[string]bool{}
	if a == nil || b == nil {
		// Never return nil here: nil means "no restriction" to the layout
		// engine, whereas intersecting with an empty scope must stay empty.
		return out
	}
	for id := range a {
		if b[id] {
			out[id] = true
		}
	}
	return out
}

// openSysMenu shows the subsystem tree with the current zoom (or All systems)
// selected.
func (u *UI) openSysMenu() {
	if u.g == nil {
		return
	}
	if u.sysExpanded == nil {
		u.sysExpanded = map[string]bool{}
		// Default to fully expanded so the /sys-style tree structure is visible.
		var expandAll func(*subsystemNode)
		expandAll = func(n *subsystemNode) {
			if len(n.Children) > 0 {
				u.sysExpanded[n.ID] = true
			}
			for _, c := range n.Children {
				expandAll(c)
			}
		}
		expandAll(buildSubsystemTree(u.g))
	}
	if u.subsystem != "" {
		u.sysCursor = u.subsystem
	} else {
		u.sysCursor = "all"
	}
	u.sysMenuOpen = true
	u.sysOffset = 0
	u.helpOpen = false
	u.chooser = nil
	u.searchFocused = false
	u.historyOpen = false
	u.extrasOpen = false
	u.diffOpen = false
	u.status = "Subsystem zoom: choose a /sys-modeled subsystem (↑↓ move, ←/→ expand/collapse, Enter zoom, Esc close)."
}

func (u *UI) toggleSysExpanded(id string) {
	if u.sysExpanded == nil {
		u.sysExpanded = map[string]bool{}
	}
	u.sysExpanded[id] = !u.sysExpanded[id]
	// If the cursor was inside a collapsed branch, move it to the branch.
	rows := visibleSubsystemRows(buildSubsystemTree(u.g), u.sysExpanded)
	found := false
	for _, r := range rows {
		if r.Node.ID == u.sysCursor {
			found = true
			break
		}
	}
	if !found {
		u.sysCursor = id
	}
}

func (u *UI) sysRows() []sysRow {
	return visibleSubsystemRows(buildSubsystemTree(u.g), u.sysExpanded)
}

func (u *UI) sysRowIndex(rows []sysRow, id string) int {
	for i, r := range rows {
		if r.Node.ID == id {
			return i
		}
	}
	return -1
}

func (u *UI) handleSysMenuKey(key string) {
	rows := u.sysRows()
	if len(rows) == 0 {
		u.sysMenuOpen = false
		return
	}
	idx := u.sysRowIndex(rows, u.sysCursor)
	if idx < 0 {
		idx = 0
		u.sysCursor = rows[0].Node.ID
	}
	switch key {
	case "escape", "s":
		u.sysMenuOpen = false
		u.status = "Subsystem zoom menu closed."
	case "up", "k":
		if idx > 0 {
			u.sysCursor = rows[idx-1].Node.ID
		}
	case "down", "j":
		if idx < len(rows)-1 {
			u.sysCursor = rows[idx+1].Node.ID
		}
	case "home":
		u.sysCursor = rows[0].Node.ID
	case "end":
		u.sysCursor = rows[len(rows)-1].Node.ID
	case "right", "l":
		row := rows[idx]
		if len(row.Node.Children) > 0 {
			if !row.Expanded {
				u.sysExpanded[row.Node.ID] = true
			} else {
				u.sysCursor = row.Node.Children[0].ID
			}
		}
	case "left", "h":
		row := rows[idx]
		if len(row.Node.Children) > 0 && row.Expanded {
			u.sysExpanded[row.Node.ID] = false
		} else if row.Parent != nil {
			u.sysCursor = row.Parent.ID
		}
	case "return", "enter":
		u.zoomToSubsystem(u.sysCursor)
	}
}

// firstMatchingNode returns the first node matching a subsystem predicate in
// the preferred initial-selection order.
func (u *UI) firstMatchingNode(match func(*model.Node) bool) string {
	if match == nil || u.g == nil {
		return ""
	}
	order := []string{model.GroupStorage, model.GroupFilesystem, model.GroupNetwork, model.GroupSockets, model.GroupTTY, model.GroupAudio, model.GroupHardware, model.GroupBoot, model.GroupVirtualization, model.GroupOpenFiles, model.GroupModules, model.GroupNaming}
	for _, grp := range order {
		for _, n := range u.g.Nodes {
			if n.Group == grp && match(n) {
				return n.ID
			}
		}
	}
	for _, n := range u.g.Nodes {
		if match(n) {
			return n.ID
		}
	}
	return ""
}

// zoomToSubsystem applies a subsystem zoom filter. "all" (or "all" path "/")
// clears the zoom. Group chips are suspended while a subsystem zoom is active;
// isolation/Linked intersect with the subsystem scope.
func (u *UI) zoomToSubsystem(id string) {
	if u.g == nil {
		return
	}
	tree := buildSubsystemTree(u.g)
	node := findSubsystem(tree, id)
	if node == nil {
		return
	}
	u.sysMenuOpen = false
	if node.ID == "all" || node.Path == "/" {
		cleared := u.subsystem != ""
		u.subsystem = ""
		if cleared && u.isolation == isolationOff && !u.linked {
			if n := u.g.Node(u.selected); n != nil && !u.groups[n.Group] {
				u.groups[n.Group] = true
			}
		}
		u.lay = nil
		u.layKey = ""
		u.rebuildLayout(false)
		if u.selected == "" && !u.noSelection {
			u.selectFirstVisible()
		}
		if u.isolation > isolationOff {
			u.fitView()
		} else if u.selected != "" {
			u.centerOnNode(u.selected, 0.86)
		} else {
			u.fitView()
		}
		if cleared {
			u.status = "Subsystem zoom off — showing the whole map (group chips / isolation / Linked apply as active)."
		}
		return
	}
	u.subsystem = node.ID
	if n := u.g.Node(u.selected); n == nil || node.Match == nil || !node.Match(n) {
		// Select a node inside the new subsystem before rebuilding so that
		// isolation/Linked closures are computed around a valid object. If the
		// user explicitly deselected, keep the empty selection.
		if u.noSelection {
			u.selected = ""
		} else {
			u.selected = u.firstMatchingNode(node.Match)
		}
	}
	u.lay = nil
	u.layKey = ""
	u.rebuildLayout(false)
	if u.selected == "" && !u.noSelection {
		u.selectFirstVisible()
	}
	u.fitView()
	u.inspScroll = 0
	u.chooser = nil
	u.helpOpen = false
	cnt := u.subsystemObjectCount()
	u.status = fmt.Sprintf("Subsystem zoom: %s · %d object%s. Press s to change, Esc or click the pill to exit.", node.Path, cnt, plural(cnt))
}

// zoomToSubsystemPath resolves a path or ID for snapshot/debug use.
func (u *UI) zoomToSubsystemPath(spec string) bool {
	if u.g == nil {
		return false
	}
	node := findSubsystemByPath(buildSubsystemTree(u.g), spec)
	if node == nil {
		return false
	}
	u.zoomToSubsystem(node.ID)
	return true
}

// subsystemParentChain is a small helper used by tests/diagnostics.

func (u *UI) drawSysMenu(c *canvas) {
	root := buildSubsystemTree(u.g)
	rows := visibleSubsystemRows(root, u.sysExpanded)
	if len(rows) == 0 {
		return
	}
	W, H := float64(u.width), float64(u.height)
	c.fillRect(0, 0, W, H, hex("#030712"), 0.62)
	u.addHit(rect{0, 0, W, H}, actSysClose, "", 0)

	cardW := math.Min(680, W-80)
	cardH := math.Min(660, H-80)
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
	c.text(fontBold, 19, "Subsystem zoom", x+20, y+48, pal.Text, 1)
	c.text(fontRegular, 10, "Tree modeled on /sys · choose a subsystem to zoom the canvas", x+20, y+67, pal.TextMuted, 1)

	top := y + 88
	bottom := y + cardH - 46
	const rowH = 24.0
	avail := int((bottom - top) / rowH)
	if avail < 1 {
		avail = 1
	}
	idx := u.sysRowIndex(rows, u.sysCursor)
	if idx < 0 {
		idx = 0
		u.sysCursor = rows[0].Node.ID
	}
	// Keep the cursor row visible (mouse wheel/keyboard share sysOffset).
	if idx < u.sysOffset {
		u.sysOffset = idx
	}
	if idx >= u.sysOffset+avail {
		u.sysOffset = idx - avail + 1
	}
	maxOff := len(rows) - avail
	if maxOff < 0 {
		maxOff = 0
	}
	if u.sysOffset > maxOff {
		u.sysOffset = maxOff
	}
	if u.sysOffset < 0 {
		u.sysOffset = 0
	}

	for i := u.sysOffset; i < len(rows) && i < u.sysOffset+avail; i++ {
		row := rows[i]
		ry := top + float64(i-u.sysOffset)*rowH
		rr := rect{x + 14, ry, cardW - 28, rowH - 3}
		isCursor := row.Node.ID == u.sysCursor
		isActive := row.Node.ID == u.subsystem || (u.subsystem == "" && row.Node.ID == "all")
		rowHover := u.hoveredHit(actSysZoom, row.Node.ID, 0)
		twHover := len(row.Node.Children) > 0 && u.hoveredHit(actSysToggle, row.Node.ID, 0)
		bg := hex("#0f182c")
		bd := pal.Border
		tc := pal.Text
		if isActive {
			bg = mix(pal.BgPanel, pal.Accent, 0.12)
			bd = mix(pal.BgPanel, pal.Accent, 0.55)
		}
		if rowHover || twHover {
			bg = pal.CardHover
			bd = pal.BorderStrong
		}
		if isCursor {
			bg = pal.CardSel
			bd = pal.Selected
		}
		c.roundRect(rr.X, rr.Y, rr.W, rr.H, 7, bg, 1)
		if isCursor || isActive || rowHover || twHover {
			c.roundRectStroke(rr.X, rr.Y, rr.W, rr.H, 7, 1.0, bd, 0.95)
		}
		indent := float64(row.Depth) * 16
		mx := rr.X + 8 + indent
		cy := ry + rr.H/2
		labelX := mx + 15
		if len(row.Node.Children) > 0 {
			marker := "▸"
			if row.Expanded {
				marker = "▾"
			}
			c.text(fontBold, 11, marker, mx, cy+3.5, pal.TextMuted, 1)
			u.addHit(rect{mx - 4, ry, 18, rr.H}, actSysToggle, row.Node.ID, 0)
		} else {
			c.circle(mx+4, cy, 2.0, pal.TextDim, 0.9)
		}
		if row.Node.ID == "all" || row.Node.ID == "sys" || row.Node.ID == "dev" {
			if isCursor {
				tc = pal.White
			} else if isActive {
				tc = pal.Selected
			}
		} else if isCursor {
			tc = pal.White
		} else if isActive {
			tc = pal.Selected
		} else {
			tc = pal.TextMuted
		}
		// Count and active marker on the right.
		cntText := fmt.Sprintf("%d", row.Node.Count)
		cw := float64(u.fonts.measure(fontMono, 10, cntText))
		cx := rr.X + rr.W - 10 - cw
		cntCol := pal.TextDim
		if isActive {
			cntCol = pal.Selected
		}
		if isCursor {
			cntCol = pal.Text
		}
		c.text(fontMono, 10, cntText, cx, cy+3.5, cntCol, 0.95)
		if isActive {
			c.circle(cx-11, cy, 3.0, pal.Accent, 1)
		}
		maxLabel := int(cx - labelX - 18)
		if maxLabel < 20 {
			maxLabel = 20
		}
		label := u.fonts.fit(fontBold, 11, row.Node.Name, maxLabel)
		c.text(fontBold, 11, label, labelX, cy+4, tc, 1)

		path := row.Node.Path
		if path == "" {
			path = row.Node.ID
		}
		tipTitle := path
		if row.Node.ID == "all" {
			tipTitle = "All systems"
		}
		u.addHit(rr, actSysZoom, row.Node.ID, 0, tooltip{
			title: tipTitle,
			body:  fmt.Sprintf("%d object%s · click or press Enter to zoom here.", row.Node.Count, plural(row.Node.Count)),
		})
		if len(row.Node.Children) > 0 {
			action := "Expand"
			if row.Expanded {
				action = "Collapse"
			}
			u.addHit(rect{mx - 4, ry, 18, rr.H}, actSysToggle, row.Node.ID, 0, tooltip{
				title: action + " " + row.Node.Path,
				body:  "Toggle this branch of the /sys-modeled tree.",
			})
		}
	}

	// Scrollbar.
	if len(rows) > avail {
		trackX := x + cardW - 9
		trackY := top
		trackH := bottom - top - 4
		c.roundRect(trackX, trackY, 3, trackH, 1.5, hex("#1c2740"), 1)
		thumbH := math.Max(24, float64(trackH)*float64(avail)/float64(len(rows)))
		maxScroll := float64(len(rows) - avail)
		if maxScroll < 1 {
			maxScroll = 1
		}
		thumbY := trackY + (float64(trackH)-thumbH)*(float64(u.sysOffset)/maxScroll)
		c.roundRect(trackX, thumbY, 3, thumbH, 1.5, pal.BorderStrong, 1)
	}

	// Footer: selected path/count on the left, key hints on the right.
	cur := rows[idx].Node
	curPath := cur.Path
	if curPath == "" || cur.ID == "all" {
		curPath = "All systems"
	}
	foot := fmt.Sprintf("Selected: %s · %d object%s", curPath, cur.Count, plural(cur.Count))
	c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, foot, int(cardW-40)), x+20, y+cardH-22, pal.TextMuted, 1)
}
