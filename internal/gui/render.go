package gui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"wire/internal/fds"
	"wire/internal/filter"
	"wire/internal/layout"
	"wire/internal/logs"
	"wire/internal/model"
	"wire/internal/packages"
	"wire/internal/refs"
	"wire/internal/viewlimit"
)

// Render rasterizes the complete UI into an RGBA image at the current window
// size and device scale. It also rebuilds the hit map used by the backends.
func (u *UI) Render() *image.RGBA {
	W, H := u.width*u.scale, u.height*u.scale
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	c := newCanvas(img, u.fonts, float64(u.scale))
	u.hits = u.hits[:0]
	u.trailRects = u.trailRects[:0]
	u.drawCanvas(c)
	u.drawLimitBanner(c)
	u.drawInspector(c)
	u.drawToolbar(c)
	u.drawHeader(c)
	u.drawFooter(c)
	u.searchDropRect = rect{}
	if u.searchDropdownVisible() {
		u.drawSearchDropdown(c)
	}
	if u.contextNode != "" {
		u.drawContextMenu(c)
	}
	if u.filterMenuOpen {
		u.drawFilterMenu(c)
	}
	if u.helpOpen {
		u.drawHelp(c)
	}
	if u.sysMenuOpen {
		u.drawSysMenu(c)
	}
	if u.viewMenuOpen {
		u.drawViewMenu(c)
	}
	if u.filterEditorOpen {
		u.drawFilterEditor(c)
	}
	if u.compareOpen {
		u.drawCompare(c)
	}
	if u.historyOpen {
		u.drawHistory(c)
	}
	if u.extrasOpen {
		u.drawExtras(c)
	}
	if u.logOpen {
		u.drawLog(c)
	}
	if u.diffOpen {
		u.drawDiff(c)
	}
	u.drawTooltip(c)
	return img
}

func (u *UI) addHit(r rect, a action, arg string, idx int, tips ...tooltip) {
	h := hitRegion{r: r, action: a, arg: arg, idx: idx}
	if len(tips) > 0 {
		h.tip = tips[0]
	}
	u.hits = append(u.hits, h)
}

func (u *UI) hoveredHit(a action, arg string, idx int) bool {
	return u.hoverKey == fmt.Sprintf("%d|%s|%d", a, arg, idx)
}

// ---- canvas ----

// edgeCache caches the static canvas layer (background grid + all normal
// edges + neutral node cards) so hover, tooltip and selection-only redraws
// skip the expensive anti-aliased curve rasterisation and text shaping. Any
// view change (pan/zoom/resize/layout/flow lens/isolation) changes the key and
// rebuilds the layer. Highlighted edges and selected/neighbour/hover/search
// nodes are overlaid afterwards.
type edgeCacheKey struct {
	g         *model.Graph
	lay       *layout.Result
	width     int
	height    int
	scale     int
	view      viewState
	flow      string
	isolation int
}

type edgeCache struct {
	key edgeCacheKey
	img *image.RGBA
}

type edgeGeom struct {
	e              *model.Edge
	p0, p1, p2, p3 pt
	hot            bool
	hover          bool
}

func (u *UI) visibleEdgeGeoms(cr rect, sel *model.Node) []edgeGeom {
	visibleHit := func(id string) (rect, bool) {
		p, ok := u.lay.Pos[id]
		if !ok {
			return rect{}, false
		}
		x, y := u.toScreen(p)
		return rect{x, y, layout.NodeW * u.view.scale, layout.NodeH * u.view.scale}, true
	}
	var out []edgeGeom
	for _, e := range u.displayEdges() {
		if !u.edgeMatches(e) {
			continue
		}
		if _, ok := u.lay.Pos[e.From]; !ok {
			continue
		}
		sr, ok1 := visibleHit(e.From)
		tr, ok2 := visibleHit(e.To)
		if !ok1 || !ok2 {
			continue
		}
		p0 := pt{sr.X + sr.W, sr.Y + sr.H/2}
		p3 := pt{tr.X, tr.Y + tr.H/2}
		dx := math.Max(34*u.view.scale, math.Abs(p3.x-p0.x)*0.42)
		if p3.x < p0.x {
			dx = math.Max(50*u.view.scale, math.Abs(p3.x-p0.x)*0.30)
		}
		p1 := pt{p0.x + dx, p0.y}
		p2 := pt{p3.x - dx, p3.y}
		// Quick bounding-box cull against the canvas.
		minX := math.Min(math.Min(p0.x, p3.x), math.Min(p1.x, p2.x)) - 4
		maxX := math.Max(math.Max(p0.x, p3.x), math.Max(p1.x, p2.x)) + 4
		minY := math.Min(p0.y, p3.y) - 6
		maxY := math.Max(p0.y, p3.y) + 6
		cull := rect{minX, minY, maxX - minX, maxY - minY}
		if _, ok := cull.intersect(cr); !ok {
			continue
		}
		ed := edgeGeom{e: e, p0: p0, p1: p1, p2: p2, p3: p3}
		ed.hot = sel != nil && (e.From == sel.ID || e.To == sel.ID)
		ed.hover = u.hovered != "" && (e.From == u.hovered || e.To == u.hovered)
		out = append(out, ed)
	}
	return out
}

func (u *UI) drawCanvasBackground(c *canvas, cr rect) {
	c.fillRect(cr.X, cr.Y, cr.W, cr.H, pal.Bg, 1)
	// Subtle dot grid that moves with panning.
	const grid = 28.0
	offX := math.Mod(u.view.tx, grid)
	if offX < 0 {
		offX += grid
	}
	offY := math.Mod(u.view.ty, grid)
	if offY < 0 {
		offY += grid
	}
	for y := cr.Y + offY - grid; y < cr.Y+cr.H; y += grid {
		if y < cr.Y+1 {
			continue
		}
		for x := cr.X + offX - grid; x < cr.X+cr.W; x += grid {
			if x < cr.X+1 {
				continue
			}
			c.fillRect(x-0.8, y-0.8, 1.6, 1.6, pal.BgCanvasGrid, 0.75)
		}
	}
}

func (u *UI) drawCanvas(c *canvas) {
	cr := u.canvasRect()
	if u.lay == nil || u.lay.Visible == 0 || len(u.lay.Pos) == 0 {
		u.drawCanvasBackground(c, cr)
		u.drawCanvasEmpty(c, cr)
		return
	}
	sel := u.g.Node(u.selected)
	key := edgeCacheKey{
		g: u.g, lay: u.lay, width: u.width, height: u.height, scale: u.scale,
		view: u.view, flow: u.flow, isolation: u.isolation,
	}
	if len(u.edgeGeoms) == 0 || u.edgeGeomKey != key {
		u.edgeGeoms = u.visibleEdgeGeoms(cr, sel)
		u.edgeGeomKey = key
	} else {
		for i := range u.edgeGeoms {
			ed := &u.edgeGeoms[i]
			ed.hot = sel != nil && (ed.e.From == sel.ID || ed.e.To == sel.ID)
			ed.hover = u.hovered != "" && (ed.e.From == u.hovered || ed.e.To == u.hovered)
		}
	}
	edges := u.edgeGeoms
	selectedNeighbors := map[string]bool{}
	if sel != nil {
		for _, ed := range edges {
			e := ed.e
			if !u.edgeMatches(e) {
				continue
			}
			if e.From == sel.ID {
				selectedNeighbors[e.To] = true
			}
			if e.To == sel.ID {
				selectedNeighbors[e.From] = true
			}
		}
	}
	if u.edgeCache == nil || u.edgeCache.key != key || u.edgeCache.img == nil ||
		u.edgeCache.img.Rect.Dx() != c.img.Rect.Dx() || u.edgeCache.img.Rect.Dy() != c.img.Rect.Dy() {
		base := image.NewRGBA(c.img.Rect)
		bc := newCanvas(base, u.fonts, c.scale)
		u.drawCanvasBackground(bc, cr)
		for _, ed := range edges {
			u.drawEdge(bc, ed.e, ed.p0, ed.p1, ed.p2, ed.p3, false, false, false)
		}
		// Neutral node layer: temporarily clear dynamic highlight/search state
		// so the cache is valid across hover/selection-only redraws.
		savedHover, savedSearch := u.hovered, u.search
		u.hovered, u.search = "", ""
		for _, n := range u.g.Nodes {
			if _, ok := u.lay.Pos[n.ID]; !ok {
				continue
			}
			u.drawNodeBody(bc, n, cr, nil, nil)
		}
		u.hovered, u.search = savedHover, savedSearch
		u.edgeCache = &edgeCache{key: key, img: base}
	}
	copy(c.img.Pix, u.edgeCache.img.Pix)

	// Register hit regions for every visible node on cached frames too.
	for _, n := range u.g.Nodes {
		if _, ok := u.lay.Pos[n.ID]; !ok {
			continue
		}
		if r, ok := u.nodeRect(n); ok {
			if hr, ok := r.inset(-1.5, -1.5).intersect(cr); ok {
				u.addHit(hr, actSelect, n.ID, 0)
			}
		}
	}

	// Draw highlighted/hovered edges on top of the cached static layer.
	hotCount := 0
	for _, ed := range edges {
		if ed.hot || (ed.hover && sel == nil) {
			hotCount++
		}
	}
	for _, ed := range edges {
		if !ed.hot && !ed.hover {
			continue
		}
		// When many edges are highlighted at once (for example all aliases of a
		// selected device), repeated informational labels become visual noise;
		// the dashed pink curves already identify alias edges.
		showLabel := !(hotCount > 5 && ed.e.Class == model.ClassInfo)
		u.drawEdge(c, ed.e, ed.p0, ed.p1, ed.p2, ed.p3, ed.hot, ed.hover, showLabel)
	}
	// Overlay only nodes whose styling differs from the neutral cached layer:
	// search matches, selected neighbours, the selected node and hovered last.
	searchHit := map[string]bool{}
	if u.search != "" {
		for _, n := range u.g.Nodes {
			if _, ok := u.lay.Pos[n.ID]; !ok {
				continue
			}
			if n.Match(u.search) {
				searchHit[n.ID] = true
			}
		}
	}
	for layer := 1; layer <= 3; layer++ {
		for _, n := range u.g.Nodes {
			if _, ok := u.lay.Pos[n.ID]; !ok {
				continue
			}
			if n.ID == u.hovered {
				continue
			}
			if !searchHit[n.ID] && !selectedNeighbors[n.ID] && (sel == nil || n.ID != sel.ID) {
				continue
			}
			if nodeLayer(n, sel, selectedNeighbors, u.hovered) != layer {
				continue
			}
			u.drawNodeBody(c, n, cr, sel, selectedNeighbors)
		}
	}
	if hn := u.g.Node(u.hovered); hn != nil && u.isVisible(hn) {
		u.drawNodeBody(c, hn, cr, sel, selectedNeighbors)
	}
	u.drawTrail(c, cr)
	u.drawLegend(c, cr)
	if u.chooser != nil {
		u.drawChooser(c, cr)
	}
}

func nodeLayer(n, sel *model.Node, neighbors map[string]bool, hovered string) int {
	switch {
	case sel != nil && n.ID == sel.ID:
		return 3
	case n.ID == hovered:
		return 4
	case neighbors[n.ID]:
		return 2
	}
	return 1
}

func (u *UI) drawCanvasEmpty(c *canvas, cr rect) {
	msg := "No groups are enabled."
	sub := "Click a group chip above (or All) to show objects."
	if len(u.g.Nodes) == 0 {
		msg = "No devices were discovered."
		sub = "Try running as root or check the collection warnings in the CLI report."
	} else if u.linked && u.selected == "" {
		msg = "Linked selector is on."
		sub = "Select an object to show it and every object relevant to it, even if its group chip is off."
	}
	tw := u.fonts.measure(fontBold, 17, msg)
	c.text(fontBold, 17, msg, cr.X+(cr.W-float64(tw))/2, cr.Y+cr.H/2-8, pal.Text, 1)
	sw := u.fonts.measure(fontRegular, 12, sub)
	c.text(fontRegular, 12, sub, cr.X+(cr.W-float64(sw))/2, cr.Y+cr.H/2+16, pal.TextMuted, 1)
}

func (u *UI) drawEdge(c *canvas, e *model.Edge, p0, p1, p2, p3 pt, hot, hover, showLabel bool) {
	isInfo := e.Class == model.ClassInfo
	col := pal.DataEdge
	alpha := 0.66
	width := 1.35
	if isInfo {
		col = pal.InfoEdgeSoft
		alpha = 0.72
		width = 1.25
	}
	if hot {
		if isInfo {
			col = hex("#f0abfc")
		} else {
			col = pal.Selected
		}
		alpha = 1.0
		width = 2.3
	} else if hover {
		if isInfo {
			col = hex("#e879f9")
		} else {
			col = hex("#a5b4fc")
		}
		alpha = 0.95
		width = 1.9
	}
	// Draw slightly shortened curve so the arrowhead tip lands on the card edge.
	tip := p3
	pts := c.bezier(p0, p1, p2, p3, width, col, alpha, isInfo)
	if len(pts) < 2 {
		return
	}
	// Direction from the previous point to the tip.
	prev := pts[len(pts)-2]
	dx, dy := tip.x-prev.x, tip.y-prev.y
	if dx == 0 && dy == 0 {
		dx, dy = tip.x-p2.x, tip.y-p2.y
	}
	as := 8.0 * u.view.scale
	if as < 4.5 {
		as = 4.5
	}
	if as > 12 {
		as = 12
	}
	c.arrow(tip, dx, dy, as, col, alpha)
	if hot && showLabel && u.view.scale > 0.58 && e.Label != "" {
		// Label pill at the curve midpoint.
		mid := bezierPoint(p0, p1, p2, p3, 0.52)
		px := 9
		label := u.fonts.fit(fontBold, px, e.Label, int(160*u.view.scale))
		tw := float64(u.fonts.measure(fontBold, px, label))
		lw := tw + 12
		lh := 17.0
		lr := rect{mid.x - lw/2, mid.y - lh/2, lw, lh}
		c.roundRect(lr.X, lr.Y, lr.W, lr.H, 5, pal.Bg, 0.92)
		c.roundRectStroke(lr.X, lr.Y, lr.W, lr.H, 5, 1, mix(pal.Bg, col, 0.6), 0.9)
		c.text(fontBold, px, label, lr.X+6, lr.Y+12.5, col, 1)
	}
}

func bezierPoint(p0, p1, p2, p3 pt, t float64) pt {
	u := 1 - t
	return pt{
		x: u*u*u*p0.x + 3*u*u*t*p1.x + 3*u*t*t*p2.x + t*t*t*p3.x,
		y: u*u*u*p0.y + 3*u*u*t*p1.y + 3*u*t*t*p2.y + t*t*t*p3.y,
	}
}

func (u *UI) drawNodeBody(c *canvas, n *model.Node, cr rect, sel *model.Node, neighbors map[string]bool) {
	r, ok := u.nodeRect(n)
	if !ok {
		return
	}
	if _, ok := r.intersect(cr); !ok {
		return
	}
	sc := u.view.scale
	selected := sel != nil && sel.ID == n.ID
	hovered := n.ID == u.hovered
	neighbor := neighbors[n.ID]
	searchHit := u.search != "" && n.Match(u.search)
	gcol := groupColor(n.Group)

	// Shadow for hovered / selected cards.
	if selected || hovered {
		c.roundRect(r.X-3*sc, r.Y-2*sc+2*sc, r.W+6*sc, r.H+5*sc, 11*sc, pal.Black, 0.28)
	}
	if selected {
		c.roundRect(r.X-3*sc, r.Y-3*sc, r.W+6*sc, r.H+6*sc, 11*sc, selectedGlow(gcol), 0.34)
	}
	radius := math.Max(4.0, 8*sc)
	if radius > 12 {
		radius = 12
	}
	// Outer border + inner fill.
	borderCol := pal.Border
	borderA := 1.0
	if neighbor {
		borderCol = mix(pal.Border, gcol, 0.55)
		borderA = 0.95
	}
	if hovered {
		borderCol = gcol
		borderA = 1
	}
	if searchHit {
		borderCol = pal.Warning
		borderA = 1
	}
	if selected {
		borderCol = pal.Selected
		borderA = 1
	}
	fill := pal.Card
	if hovered {
		fill = pal.CardHover
	}
	if selected {
		fill = pal.CardSel
	}
	if n.Kind == "alias" {
		fill = mix(fill, gcol, 0.10)
	}
	strokeW := 1.2
	if selected || hovered || searchHit {
		strokeW = 2.0
	}
	c.roundRect(r.X, r.Y, r.W, r.H, radius, borderCol, borderA)
	inset := math.Max(1.0, strokeW*0.85)
	c.roundRect(r.X+inset, r.Y+inset, r.W-2*inset, r.H-2*inset, math.Max(2, radius-inset), fill, 1)

	showText := r.W >= 60 && r.H >= 14
	// Icon tile.
	tile := math.Min(27*sc, r.H-12*sc)
	tile = math.Max(0, tile)
	tx := r.X + 9*sc
	ty := r.Y + (r.H-tile)/2
	iconPx := int(math.Round(8.2 * sc))
	if iconPx < 6 {
		iconPx = 6
	}
	if tile >= 12 {
		code := kindCode(n.Kind)
		switch len(code) {
		case 2:
			iconPx = int(math.Round(8.8 * sc))
		case 3:
			iconPx = int(math.Round(7.6 * sc))
		default:
			iconPx = int(math.Round(6.6 * sc))
		}
		if iconPx < 6 {
			iconPx = 6
		}
		if iconPx > 12 {
			iconPx = 12
		}
		tileR := math.Max(3, 6*sc)
		c.roundRect(tx, ty, tile, tile, tileR, mix(fill, gcol, 0.24), 1)
		c.roundRectStroke(tx, ty, tile, tile, tileR, 1.0, mix(fill, gcol, 0.80), 0.95)
		cw := u.fonts.measure(fontBold, iconPx, code)
		c.text(fontBold, iconPx, code, tx+(tile-float64(cw))/2, ty+tile/2+float64(iconPx)*0.36, mix(gcol, pal.White, 0.35), 1)
	} else {
		// Very small zoom: just a coloured edge strip.
		c.fillRect(r.X+2*sc, r.Y+3*sc, math.Max(2, 3*sc), r.H-6*sc, gcol, 1)
	}
	if showText {
		textX := tx + tile + 8*sc
		textMax := int(r.X + r.W - textX - 10*sc)
		titlePx := int(math.Round(12.6 * sc))
		if titlePx < 8 {
			titlePx = 8
		}
		if titlePx > 22 {
			titlePx = 22
		}
		subPx := int(math.Round(9.4 * sc))
		if subPx < 7 {
			subPx = 7
		}
		if subPx > 16 {
			subPx = 16
		}
		title := u.fonts.fit(fontBold, titlePx, n.Label, textMax)
		titleCol := pal.Text
		if selected {
			titleCol = pal.White
		}
		hasSub := n.Subtitle != "" && r.H >= 28
		titleBase := r.Y + r.H*0.44
		if !hasSub {
			titleBase = r.Y + r.H*0.5 + float64(titlePx)*0.35
		}
		c.textClip(fontBold, titlePx, title, textX, titleBase, titleCol, 1, clipFromRect(r))
		if hasSub {
			sub := u.fonts.fit(fontRegular, subPx, n.Subtitle, textMax-6)
			subCol := pal.TextMuted
			if selected || hovered {
				subCol = hex("#b9c8de")
			}
			c.textClip(fontRegular, subPx, sub, textX, r.Y+r.H*0.77, subCol, 1, clipFromRect(r))
		}
	}
	// Status dot.
	if n.Status != "" && r.W >= 34 {
		dr := math.Max(2.2, 3.0*sc)
		dx := r.X + r.W - 11*sc
		dy := r.Y + 11*sc
		scol := statusColor(n.Status)
		c.circle(dx, dy, dr+1.2, fill, 1)
		c.circle(dx, dy, dr, scol, 1)
		if n.Status == "degraded" {
			c.circle(dx, dy, dr*0.45, pal.Bg, 1)
		}
	}
	// Search match marker.
	if searchHit {
		c.circle(r.X+r.W-11*sc, r.Y+r.H-11*sc, math.Max(2.0, 2.6*sc), pal.Warning, 1)
	}
}

func clipFromRect(r rect) image.Rectangle {
	return image.Rect(int(math.Floor(r.X)), int(math.Floor(r.Y)), int(math.Ceil(r.X+r.W)), int(math.Ceil(r.Y+r.H)))
}

func selectedGlow(g color.NRGBA) color.NRGBA {
	return mix(pal.Selected, g, 0.35)
}

// ---- canvas overlays ----

func (u *UI) computeTrail(id string) []*model.Node {
	n := u.g.Node(id)
	if n == nil {
		return nil
	}
	var path []*model.Node
	if n.Kind == "alias" {
		path = append(path, n)
		if t := u.g.Node(n.Attrs["target"]); t != nil {
			path = append(path, u.bestDataPath(t.ID, map[string]bool{})...)
		}
		return path
	}
	return u.bestDataPath(id, map[string]bool{})
}

func (u *UI) bestDataPath(id string, seen map[string]bool) []*model.Node {
	n := u.g.Node(id)
	if n == nil || seen[id] {
		return nil
	}
	seen[id] = true
	defer delete(seen, id)
	var best []*model.Node
	for _, e := range u.g.InEdges(id) {
		if e.Class != model.ClassData {
			continue
		}
		src := u.g.Node(e.From)
		if src == nil || src.Kind == "module" || src.Kind == "netns" {
			continue
		}
		cand := u.bestDataPath(src.ID, seen)
		if len(cand) > len(best) {
			best = cand
		}
	}
	return append(best, n)
}

func (u *UI) drawTrail(c *canvas, cr rect) {
	if u.selected == "" {
		return
	}
	if u.isolation > isolationOff {
		// While isolated the breadcrumb would point at hidden objects; show a
		// clear isolated-view badge instead (clicking it exits isolation).
		n := u.g.Node(u.selected)
		if n == nil {
			return
		}
		const px = 10
		title := "Isolated (" + isolationLevelShort(u.isolation) + ") · "
		if u.linked {
			title = "Isolated (" + isolationLevelShort(u.isolation) + ") + Linked · "
		}
		label := u.fonts.fit(fontBold, px, title+n.Label, int(cr.W-300))
		cnt := u.isolationScopeCount()
		sub := fmt.Sprintf("%d object%s · click to exit", cnt, plural(cnt))
		sw := u.fonts.measure(fontRegular, 9, sub)
		lw := u.fonts.measure(fontBold, px, label)
		w := float64(lw+sw) + 58
		if w > cr.W-28 {
			w = cr.W - 28
			label = u.fonts.fit(fontBold, px, label, int(w-float64(sw)-40))
		}
		x, y, h := cr.X+14, cr.Y+12, 30.0
		c.roundRect(x+1, y+2, w, h, 10, pal.Black, 0.25)
		c.roundRect(x, y, w, h, 10, pal.BgBar, 0.93)
		c.roundRectStroke(x, y, w, h, 10, 1.2, pal.Accent, 0.95)
		c.circle(x+14, y+h/2, 4.0, pal.Accent, 1)
		c.text(fontBold, px, label, x+24, y+19.5, pal.Text, 1)
		lx := x + 24 + float64(u.fonts.measure(fontBold, px, label)) + 10
		if lx+float64(sw) < x+w-8 {
			c.text(fontRegular, 9, sub, lx, y+19, pal.TextMuted, 1)
		}
		u.addHit(rect{x, y, w, h}, actIsolationPill, "", 0)
		return
	}
	if u.subsystem != "" {
		// Show the active subsystem zoom; while isolated, the inspector note
		// mentions the subsystem and the isolation pill keeps precedence.
		path := u.subsystemPath()
		if path == "" {
			path = u.subsystem
		}
		const px = 10
		title := "Subsystem zoom · "
		label := u.fonts.fit(fontBold, px, title+path, int(cr.W-360))
		cnt := u.subsystemObjectCount()
		sub := fmt.Sprintf("%d object%s · s change · click to exit", cnt, plural(cnt))
		sw := u.fonts.measure(fontRegular, 9, sub)
		lw := u.fonts.measure(fontBold, px, label)
		w := float64(lw+sw) + 58
		if w > cr.W-28 {
			w = cr.W - 28
			label = u.fonts.fit(fontBold, px, label, int(w-float64(sw)-40))
		}
		x, y, h := cr.X+14, cr.Y+12, 30.0
		c.roundRect(x+1, y+2, w, h, 10, pal.Black, 0.25)
		c.roundRect(x, y, w, h, 10, pal.BgBar, 0.93)
		c.roundRectStroke(x, y, w, h, 10, 1.2, pal.Accent, 0.95)
		c.circle(x+14, y+h/2, 4.0, pal.Accent, 1)
		c.text(fontBold, px, label, x+24, y+19.5, pal.Text, 1)
		lx := x + 24 + float64(u.fonts.measure(fontBold, px, label)) + 10
		if lx+float64(sw) < x+w-8 {
			c.text(fontRegular, 9, sub, lx, y+19, pal.TextMuted, 1)
		}
		u.addHit(rect{x, y, w, h}, actSubsystemPill, "", 0)
		return
	}
	u.trail = u.computeTrail(u.selected)
	if len(u.trail) == 0 {
		return
	}
	const px = 10
	padX := 10.0
	sepW := 14.0
	labelMax := 22
	maxW := cr.W - 32
	if maxW < 140 {
		return
	}
	type seg struct {
		n     *model.Node
		label string
		text  string
		w     float64
	}
	// Build from the end (selected) backwards, keeping what fits.
	var segs []seg
	used := padX * 2
	for i := len(u.trail) - 1; i >= 0; i-- {
		n := u.trail[i]
		lbl := n.Label
		if len([]rune(lbl)) > labelMax {
			lbl = string([]rune(lbl)[:labelMax-1]) + "…"
		}
		tw := float64(u.fonts.measure(fontBold, px, lbl))
		extra := tw
		if len(segs) > 0 {
			extra += sepW
		}
		if used+extra > maxW {
			if len(segs) == 0 {
				// Even the selected label is too wide: truncate it hard.
				lbl = u.fonts.fit(fontBold, px, lbl, int(maxW-2*padX-sepW))
				tw = float64(u.fonts.measure(fontBold, px, lbl))
			}
			if len(segs) > 0 && used+sepW+10 <= maxW {
				segs = append(segs, seg{n: nil, label: "…", w: 10})
			}
			break
		}
		segs = append([]seg{{n: n, label: lbl, w: tw}}, segs...)
		used += extra
	}
	h := 30.0
	x := cr.X + 14
	y := cr.Y + 12
	w := used
	c.roundRect(x+1, y+2, w, h, 10, pal.Black, 0.25)
	c.roundRect(x, y, w, h, 10, pal.HexBgBarWithAlpha(), 0.93)
	c.roundRectStroke(x, y, w, h, 10, 1, pal.Border, 0.95)
	cx := x + padX
	for i, s := range segs {
		if i > 0 {
			c.text(fontBold, px, "›", cx+3, y+19.5, pal.TextDim, 1)
			cx += sepW
		}
		if s.n == nil {
			c.text(fontBold, px, "…", cx, y+19.5, pal.TextMuted, 1)
			cx += s.w
			continue
		}
		active := s.n.ID == u.selected
		col := pal.TextMuted
		if active {
			col = pal.Text
		}
		gc := groupColor(s.n.Group)
		// Coloured dot before each segment.
		c.circle(cx+3.5, y+h/2, 3.0, gc, 1)
		hover := u.hovered == s.n.ID
		if hover {
			col = pal.White
			c.roundRect(cx-3, y+4, s.w+12, h-8, 6, mix(pal.BgBar, gc, 0.22), 1)
			c.circle(cx+3.5, y+h/2, 3.0, gc, 1)
		}
		c.text(fontBold, px, s.label, cx+11, y+19.5, col, 1)
		r := rect{cx - 3, y + 3, s.w + 14, h - 6}
		u.addHit(r, actJump, s.n.ID, 0)
		cx += s.w + 11
	}
}

func (u *UI) drawLegend(c *canvas, cr rect) {
	if cr.W < 520 || cr.H < 120 {
		return
	}
	const px = 9
	items := []struct {
		col   color.NRGBA
		dash  bool
		label string
	}{
		{pal.DataEdge, false, "data / logical flow"},
		{pal.InfoEdgeSoft, true, "info / alias flow (alias → target)"},
	}
	h := 28.0
	w := 0.0
	for _, it := range items {
		w += 26 + float64(u.fonts.measure(fontRegular, px+1, it.label)) + 18
	}
	w -= 8
	x := cr.X + 14
	y := cr.Y + cr.H - h - 12
	c.roundRect(x, y, w+16, h, 9, pal.BgBar, 0.88)
	c.roundRectStroke(x, y, w+16, h, 9, 1, pal.Border, 0.95)
	cx := x + 10
	for _, it := range items {
		ly := y + h/2
		if it.dash {
			c.dashedLine(cx, ly, cx+20, ly, 1.8, 4, 3, it.col, 0.95)
		} else {
			c.line(cx, ly, cx+20, ly, 2.0, it.col, 0.95)
			c.arrow(pt{cx + 23, ly}, 1, 0, 6, it.col, 0.95)
		}
		c.text(fontRegular, px+1, it.label, cx+29, y+18, pal.TextMuted, 1)
		cx += 29 + float64(u.fonts.measure(fontRegular, px+1, it.label)) + 18
	}
}

func (u *UI) drawChooser(c *canvas, cr rect) {
	ch := u.chooser
	if ch == nil {
		return
	}
	// Clicking outside the chooser closes it.
	u.addHit(cr, actChooserClose, "", 0)
	cardW := math.Min(600, cr.W-44)
	if cardW < 300 {
		cardW = cr.W - 20
	}
	rowH := 40.0
	maxRows := 9
	if len(ch.items) < maxRows {
		maxRows = len(ch.items)
	}
	if maxRows < 1 {
		maxRows = 1
	}
	cardH := 70 + float64(maxRows)*rowH + 34
	if cardH > cr.H-40 {
		cardH = cr.H - 40
	}
	cardX := cr.X + (cr.W-cardW)/2
	cardY := cr.Y + (cr.H-cardH)/2
	// Backdrop shadow.
	c.roundRect(cardX+4, cardY+6, cardW, cardH, 16, pal.Black, 0.40)
	c.roundRect(cardX, cardY, cardW, cardH, 16, hex("#101a30"), 0.99)
	c.roundRectStroke(cardX, cardY, cardW, cardH, 16, 1.4, pal.BorderStrong, 1)
	// Accent line at top.
	c.roundRect(cardX+16, cardY+12, 34, 3, 1.5, pal.Accent, 1)
	title := u.fonts.fit(fontBold, 15, ch.title, int(cardW-80))
	c.text(fontBold, 15, title, cardX+16, cardY+42, pal.Text, 1)
	sub := "Click a neighbour, or use ↑ / ↓ and Enter.  Esc or click outside cancels."
	c.text(fontRegular, 10, sub, cardX+16, cardY+60, pal.TextMuted, 1)
	// Visible rows.
	rowsTop := cardY + 74
	rowsAvail := int((cardY + cardH - 36 - rowsTop) / rowH)
	if rowsAvail < 1 {
		rowsAvail = 1
	}
	start := 0
	if ch.index >= rowsAvail {
		start = ch.index - rowsAvail + 1
	}
	if start+rowsAvail > len(ch.items) {
		start = len(ch.items) - rowsAvail
	}
	if start < 0 {
		start = 0
	}
	for vis := 0; vis < rowsAvail && start+vis < len(ch.items); vis++ {
		idx := start + vis
		it := ch.items[idx]
		ry := rowsTop + float64(vis)*rowH
		rr := rect{cardX + 12, ry, cardW - 24, rowH - 4}
		sel := idx == ch.index
		hov := u.hoveredHit(actChoose, "", idx)
		bg := pal.Card
		if sel {
			bg = pal.CardSel
		}
		if hov {
			bg = pal.CardHover
		}
		c.roundRect(rr.X, rr.Y, rr.W, rr.H, 8, bg, 1)
		if sel {
			c.roundRectStroke(rr.X, rr.Y, rr.W, rr.H, 8, 1.3, pal.Selected, 1)
		} else if hov {
			c.roundRectStroke(rr.X, rr.Y, rr.W, rr.H, 8, 1.0, pal.BorderStrong, 1)
		}
		// Icon tile.
		gc := groupColor(it.Node.Group)
		tile := 24.0
		tx, ty := rr.X+8, ry+(rowH-4-tile)/2
		code := kindCode(it.Node.Kind)
		ipx := 7
		if len(code) >= 3 {
			ipx = 6
		}
		c.roundRect(tx, ty, tile, tile, 6, mix(bg, gc, 0.24), 1)
		c.roundRectStroke(tx, ty, tile, tile, 6, 1, mix(bg, gc, 0.8), 1)
		cw := u.fonts.measure(fontBold, ipx, code)
		c.text(fontBold, ipx, code, tx+(tile-float64(cw))/2, ty+tile/2+2.8, mix(gc, pal.White, 0.35), 1)
		// Edge class chip.
		cls := it.Edge.Class
		clsCol := pal.Success
		if cls == model.ClassInfo {
			clsCol = pal.InfoEdge
		}
		labelX := tx + tile + 10
		rightW := 0.0
		// Right-aligned edge annotation.
		via := it.Edge.Label
		if via == "" {
			via = it.Edge.Kind
		}
		ann := fmt.Sprintf("[%s] %s", cls, via)
		ann = u.fonts.fit(fontRegular, 9, ann, int(rr.W*0.38))
		annW := float64(u.fonts.measure(fontRegular, 9, ann))
		rightW = annW + 14
		c.text(fontRegular, 9, ann, rr.X+rr.W-10-annW, ry+rowH/2+3.8, clsCol, 0.95)
		label := u.fonts.fit(fontBold, 12, it.Node.Label, int(rr.X+rr.W-12-rightW-labelX))
		c.text(fontBold, 12, label, labelX, ry+rowH/2+4.5, pal.Text, 1)
		u.addHit(rr, actChoose, "", idx)
	}
	if len(ch.items) > rowsAvail {
		foot := fmt.Sprintf("%d–%d of %d   ·   scroll or ↑↓ to see more", start+1, start+rowsAvail, len(ch.items))
		c.text(fontRegular, 10, foot, cardX+16, cardY+cardH-14, pal.TextDim, 1)
	}
}

func (p palette) HexBgBarWithAlpha() color.NRGBA { return p.BgBar }

// ---- header / toolbar / footer ----

func (u *UI) drawHeader(c *canvas) {
	W := float64(u.width)
	c.fillRect(0, 0, W, headerH, pal.BgBar, 1)
	c.fillRect(0, headerH-1, W, 1, pal.Border, 1)
	// Logo tile with a small flow-graph glyph.
	x, y := 16.0, 12.0
	c.roundRect(x, y, 34, 34, 9, mix(pal.BgBar, pal.Accent, 0.20), 1)
	c.roundRectStroke(x, y, 34, 34, 9, 1.3, pal.Accent, 1)
	n1 := pt{x + 9, y + 23}
	n2 := pt{x + 17, y + 11}
	n3 := pt{x + 25, y + 22}
	c.line(n1.x, n1.y, n2.x, n2.y, 1.5, pal.Accent, 0.95)
	c.line(n2.x, n2.y, n3.x, n3.y, 1.5, pal.Accent, 0.95)
	c.line(n2.x, n2.y, n1.x+8, n1.y, 1.3, pal.InfoEdge, 0.75)
	c.circle(n1.x, n1.y, 3.0, pal.Accent, 1)
	c.circle(n2.x, n2.y, 3.2, pal.White, 1)
	c.circle(n3.x, n3.y, 3.0, pal.InfoEdge, 1)
	// Title and bacronym.
	c.text(fontBold, 22, "WIRE", 60, 31, pal.Text, 1)
	c.text(fontRegular, 9, "Whole-system Inventory & Relationship Explorer", 60, 46, pal.TextMuted, 1)

	// Right-side buttons first so the info text knows its limit.
	type btn struct {
		label string
		act   action
		arg   string
		w     float64
		en    bool
	}
	filterLabel := "Filters"
	filterW := 66.0
	if len(u.filters) > 0 {
		filterLabel = fmt.Sprintf("Filters (%d)", len(u.filters))
		filterW = 86
	}
	btns := []btn{
		{label: "×", act: actClose, w: 32, en: true},
		{label: "?", act: actHelp, w: 32, en: true},
		{label: "Export view", act: actExportView, w: 86, en: true},
		{label: "Export", act: actExport, w: 64, en: true},
		{label: "Views", act: actViewOpen, w: 64, en: true},
		{label: filterLabel, act: actFilterOpen, w: filterW, en: true},
		{label: "Journal", act: actLogOpen, arg: "journal", w: 62, en: true},
		{label: "Syslog", act: actLogOpen, arg: "syslog", w: 56, en: true},
		{label: "Reload", act: actReload, w: 64, en: true},
		{label: "‹ Back", act: actBack, w: 62, en: len(u.history) > 0},
	}
	if u.gitRepo != "" {
		btns = append(btns, btn{label: "History", act: actHistoryOpen, w: 76, en: true})
	}
	if len(u.extras) > 0 {
		btns = append(btns, btn{label: "Data", act: actExtrasOpen, w: 58, en: true})
	}
	rx := W - 14
	visX := []float64{}
	for i := len(btns) - 1; i >= 0; i-- {
		b := btns[i]
		rx -= b.w
		visX = append(visX, rx)
		_ = i
		rx -= 8
	}
	// visX was computed right-to-left; assign in original order.
	for i := range btns {
		b := btns[i]
		bx := visX[len(btns)-1-i]
		by := 14.0
		hov := u.hoveredHit(b.act, "", 0) && b.en
		bg := hex("#121c32")
		bd := pal.Border
		tc := pal.TextMuted
		if b.en {
			tc = pal.Text
		}
		if hov {
			bg = pal.CardHover
			bd = pal.Accent
			tc = pal.White
		}
		c.roundRect(bx, by, b.w, 30, 8, bg, 1)
		c.roundRectStroke(bx, by, b.w, 30, 8, 1.1, bd, 1)
		fs := 11
		fk := fontBold
		if b.label == "×" {
			fs = 16
		}
		if b.label == "?" {
			fs = 14
		}
		tw := u.fonts.measure(fk, fs, b.label)
		c.text(fk, fs, b.label, bx+(b.w-float64(tw))/2, by+20, tc, 1)
		if b.en {
			u.addHit(rect{bx, by, b.w, 30}, b.act, b.arg, 0)
		} else if b.act == actBack {
			u.addHit(rect{bx, by, b.w, 30}, actNone, "", 0, tooltip{
				title: "Back (disabled)",
				body:  "No earlier object in history yet. Selecting objects builds up to 30 steps of history.",
			})
		}
	}
	// Left info block.
	infoX := 308.0
	// visX was appended right-to-left, so the last entry is the leftmost button.
	infoMax := visX[len(btns)-1] - 16 - infoX
	if infoMax > 80 {
		scope := "non-root"
		if u.g.IsRoot {
			scope = "root"
		}
		line1 := fmt.Sprintf("%s  ·  %s  ·  %s  ·  %s", u.g.Hostname, u.g.OS, "kernel "+u.g.Kernel, scope)
		line1 = u.fonts.fit(fontRegular, 11, line1, int(infoMax))
		c.text(fontRegular, 11, line1, infoX, 25, pal.TextMuted, 1)
		line2 := fmt.Sprintf("%d objects  ·  %d flows (%d data, %d info)  ·  collected in %s", len(u.g.Nodes), len(u.g.Edges), u.g.Summary.DataEdges, u.g.Summary.InfoEdges, u.g.GeneratedAt.Format("15:04:05"))
		if u.lastRefresh > 0 {
			line2 = fmt.Sprintf("%d objects  ·  %d flows  ·  rescanned in %s", len(u.g.Nodes), len(u.g.Edges), u.lastRefresh.Round(1e6))
		}
		line2 = u.fonts.fit(fontRegular, 10, line2, int(infoMax))
		c.text(fontRegular, 10, line2, infoX, 42, pal.TextDim, 1)
		warn := ""
		if len(u.g.Warnings) > 0 {
			warn = fmt.Sprintf("\n%d warning%s — inspect the boot/notes data or see the CLI report.", len(u.g.Warnings), plural(len(u.g.Warnings)))
		}
		u.addHit(rect{infoX, 10, infoMax, 38}, actNone, "", 0, tooltip{
			title: "System snapshot",
			body: fmt.Sprintf("%s · %s\nkernel %s · uid %d (%s)\n%d objects · %d flows (%d data, %d info)\ncollected %s%s",
				u.g.Hostname, u.g.OS, u.g.Kernel, u.g.UID, func() string {
					if u.g.IsRoot {
						return "root"
					}
					return "non-root"
				}(), len(u.g.Nodes), len(u.g.Edges), u.g.Summary.DataEdges, u.g.Summary.InfoEdges,
				u.g.GeneratedAt.Format("2006-01-02 15:04:05"), warn),
		})
	}
}

func (u *UI) drawToolbar(c *canvas) {
	W := float64(u.width)
	u.searchBox = rect{}
	ty := headerH
	c.fillRect(0, ty, W, toolbarH, pal.BgBar, 1)
	c.fillRect(0, ty+toolbarH-1, W, 1, pal.Border, 1)

	x := 14.0
	y := ty + 10
	h := 26.0
	compact := u.width < 1480
	chipPad := 14.0
	chipGap := 4.0
	chipInset := 8.0
	if compact {
		chipPad = 8.0
		chipGap = 2.0
		chipInset = 6.0
	}
	// Group chips: All + compact group labels.
	chipDefs := []struct {
		label string
		group string
	}{
		{"All", "*"},
		{"Linked", "@linked"},
		{"HW", model.GroupHardware},
		{"Boot", model.GroupBoot},
		{"Svc", model.GroupServices},
		{"Procs", model.GroupProcesses},
		{"Virt", model.GroupVirtualization},
		{"Storage", model.GroupStorage},
		{"Net", model.GroupNetwork},
		{"Sock", model.GroupSockets},
		{"FDs", model.GroupOpenFiles},
		{"TTY", model.GroupTTY},
		{"FS", model.GroupFilesystem},
		{"Audio", model.GroupAudio},
		{"Mods", model.GroupModules},
		{"Pkgs", model.GroupPackages},
		{"Aliases", model.GroupNaming},
	}
	const chipPx = 11
	for _, cd := range chipDefs {
		tw := float64(u.fonts.measure(fontBold, chipPx, cd.label))
		// Extra room for the coloured dot / link glyph on selector chips.
		dot := 0.0
		if cd.group != "*" {
			dot = 10
		}
		if cd.group == "@linked" {
			dot = 12
		}
		cw := tw + chipPad + dot
		active := false
		switch cd.group {
		case "*":
			active = true
			for _, grp := range model.GroupOrder {
				if !u.groups[grp] {
					active = false
				}
			}
		case "@linked":
			active = u.linked
		default:
			active = u.groups[cd.group]
		}
		hov := u.hoveredHit(actAllGroups, "", 0)
		act := actAllGroups
		arg := ""
		switch cd.group {
		case "*":
		case "@linked":
			hov = u.hoveredHit(actLinked, "", 0)
			act = actLinked
		default:
			hov = u.hoveredHit(actGroup, cd.group, 0)
			act = actGroup
			arg = cd.group
		}
		bg := hex("#10192d")
		bd := pal.Border
		tc := pal.TextMuted
		if active {
			gc := pal.Accent
			if cd.group != "*" && cd.group != "@linked" {
				gc = groupColor(cd.group)
			}
			bg = mix(pal.BgBar, gc, 0.22)
			bd = mix(pal.BgBar, gc, 0.80)
			tc = pal.Text
		}
		if hov {
			bd = pal.Accent
			if active {
				tc = pal.White
			} else {
				tc = pal.Text
				bg = hex("#16223c")
			}
		}
		c.roundRect(x, y, cw, h, 7, bg, 1)
		c.roundRectStroke(x, y, cw, h, 7, 1.1, bd, 1)
		ix := x + chipInset
		switch cd.group {
		case "*":
		case "@linked":
			// Small link glyph: two linked nodes joined by a line.
			lc := pal.Accent
			if active {
				lc = pal.White
			}
			c.line(ix+2, y+h/2+2.5, ix+8, y+h/2-2.5, 1.4, lc, 0.95)
			c.circle(ix+2, y+h/2+2.5, 2.4, lc, 1)
			c.circle(ix+8, y+h/2-2.5, 2.4, lc, 1)
			ix += 12
		default:
			c.circle(ix+3, y+h/2, 3.0, groupColor(cd.group), 1)
			ix += 10
		}
		c.text(fontBold, chipPx, cd.label, ix, y+17.3, tc, 1)
		u.addHit(rect{x, y, cw, h}, act, arg, 0)
		x += cw + chipGap
	}
	// Separator.
	x += 2
	c.fillRect(x, y+4, 1, h-8, pal.BorderStrong, 0.8)
	x += 11
	// Driver priority toggle: default HW→MOD, flipped MOD→HW.
	{
		label := "HW→MOD"
		tint := pal.Accent
		if u.flipModules {
			label = "MOD→HW"
			tint = pal.Warning
		}
		tw := float64(u.fonts.measure(fontBold, chipPx, label))
		iconOff := 29.0
		cw := tw + 42
		if compact {
			iconOff = 25.0
			cw = tw + 34
		}
		hov := u.hoveredHit(actModulePriority, "", 0)
		bg := hex("#10192d")
		bd := pal.Border
		tc := pal.TextMuted
		if u.flipModules {
			bg = mix(pal.BgBar, tint, 0.20)
			bd = mix(pal.BgBar, tint, 0.80)
			tc = pal.Text
		}
		if hov {
			bd = pal.Accent
			tc = pal.White
			if !u.flipModules {
				bg = hex("#16223c")
			}
		}
		c.roundRect(x, y, cw, h, 7, bg, 1)
		c.roundRectStroke(x, y, cw, h, 7, 1.1, bd, 1)
		ix, cy := x+9, y+h/2
		if compact {
			ix = x + 8
		}
		c.line(ix, cy-3, ix+10, cy-3, 1.4, tc, 0.95)
		c.arrow(pt{ix + 12, cy - 3}, 1, 0, 5, tc, 0.95)
		c.line(ix+12, cy+3, ix+2, cy+3, 1.4, tc, 0.95)
		c.arrow(pt{ix, cy + 3}, -1, 0, 5, tc, 0.95)
		c.text(fontBold, chipPx, label, x+iconOff, y+17.3, tc, 1)
		u.addHit(rect{x, y, cw, h}, actModulePriority, "", 0)
		x += cw + 8
	}
	// Subsystem zoom menu button (opens the /sys-modeled tree, shortcut s).
	{
		const label = "SYS"
		tw := float64(u.fonts.measure(fontBold, chipPx, label))
		textOff := 21.0
		cw := tw + 30
		if compact {
			textOff = 20.0
			cw = tw + 27
		}
		hov := u.hoveredHit(actSysOpen, "", 0)
		active := u.subsystem != ""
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
			if !active {
				bg = hex("#16223c")
			}
		}
		c.roundRect(x, y, cw, h, 7, bg, 1)
		c.roundRectStroke(x, y, cw, h, 7, 1.1, bd, 1)
		// Small hierarchical tree icon.
		ix, cy := x+8, y+h/2
		c.line(ix, cy-5, ix, cy+5, 1.3, tc, 0.95)
		c.circle(ix, cy-5, 1.7, tc, 0.95)
		c.line(ix, cy, ix+5, cy, 1.2, tc, 0.85)
		c.circle(ix+6, cy, 1.7, tc, 0.95)
		c.line(ix, cy+5, ix+5, cy+5, 1.2, tc, 0.85)
		c.circle(ix+6, cy+5, 1.7, tc, 0.95)
		c.text(fontBold, chipPx, label, x+textOff, y+17.3, tc, 1)
		// Dropdown chevron.
		cx, cy2 := x+cw-13, y+h/2-1.5
		c.fillPolygon([]pt{{cx - 3, cy2 - 1.8}, {cx + 3, cy2 - 1.8}, {cx, cy2 + 2.0}}, tc, 0.9)
		u.addHit(rect{x, y, cw, h}, actSysOpen, "", 0)
		x += cw + 10
	}
	// Flow lens segmented control.
	const flowPx = 11
	segs := []struct {
		label string
		val   string
		col   color.NRGBA
	}{
		{"All", model.FlowAll, pal.Warning},
		{"Data", model.FlowData, pal.Success},
		{"Info", model.FlowInfo, pal.InfoEdge},
	}
	total := 0.0
	ws := make([]float64, len(segs))
	for i, s := range segs {
		pad := 20.0
		if compact {
			pad = 14.0
		}
		ws[i] = float64(u.fonts.measure(fontBold, flowPx, s.label)) + pad
		total += ws[i]
	}
	c.roundRect(x, y, total, h, 7, hex("#10192d"), 1)
	c.roundRectStroke(x, y, total, h, 7, 1.1, pal.Border, 1)
	sx := x
	for i, s := range segs {
		active := u.flow == s.val
		hov := u.hoveredHit(actFlow, s.val, 0)
		if active {
			c.roundRect(sx+2, y+2, ws[i]-4, h-4, 5, s.col, 0.92)
		} else if hov {
			c.roundRect(sx+2, y+2, ws[i]-4, h-4, 5, pal.CardHover, 1)
		}
		tc := pal.TextMuted
		if active {
			tc = pal.Dark
		} else if hov {
			tc = pal.Text
		}
		tw := u.fonts.measure(fontBold, flowPx, s.label)
		c.text(fontBold, flowPx, s.label, sx+(ws[i]-float64(tw))/2, y+17.3, tc, 1)
		u.addHit(rect{sx, y, ws[i], h}, actFlow, s.val, 0)
		sx += ws[i]
	}
	x += total + 10
	// Right-side zoom controls (fixed widths).
	zTotal := 28.0 + 28.0 + 34.0 + 46.0 + 3.0*4.0
	zRight := W - 14
	zStart := zRight - zTotal
	// Percent readout sits between minus and plus.
	// Draw at the end.
	// Search field fills remaining space.
	searchX := x
	searchW := zStart - 10 - searchX
	if searchW > 264 {
		searchW = 264
	}
	if searchW >= 86 {
		sh := 26.0
		bd := pal.Border
		if u.searchFocused {
			bd = pal.Accent
		} else if u.hoveredHit(actSearchFocus, "", 0) {
			bd = pal.BorderStrong
		}
		c.roundRect(searchX, y, searchW, sh, 7, hex("#0b1324"), 1)
		c.roundRectStroke(searchX, y, searchW, sh, 7, 1.2, bd, 1)
		// Magnifier glyph.
		gx, gy := searchX+13, y+11.5
		c.circle(gx, gy, 4.2, pal.TextDim, 0.95)
		c.circle(gx, gy, 2.5, hex("#0b1324"), 1)
		c.line(gx+3.2, gy+3.2, gx+6.5, gy+6.5, 1.6, pal.TextDim, 0.95)
		textX := searchX + 25
		countW := 0.0
		if u.search != "" {
			// Match count.
			cnt := fmt.Sprintf("%d", len(u.searchMatches))
			if len(u.searchMatches) > 0 {
				if u.searchFocused {
					cnt = fmt.Sprintf("%d match%s", len(u.searchMatches), plural(len(u.searchMatches)))
				} else {
					cur := u.searchSel + 1
					if cur > len(u.searchMatches) {
						cur = len(u.searchMatches)
					}
					cnt = fmt.Sprintf("%d/%d", cur, len(u.searchMatches))
				}
			} else {
				cnt = "0"
			}
			cnt = u.fonts.fit(fontRegular, 9, cnt, 72)
			cw := float64(u.fonts.measure(fontRegular, 9, cnt))
			c.text(fontRegular, 9, cnt, searchX+searchW-28-cw, y+17, pal.TextDim, 1)
			countW = cw + 12
			// Clear button.
			clr := rect{searchX + searchW - 25, y + 3, 22, 20}
			chov := u.hoveredHit(actSearchClear, "", 0)
			if chov {
				c.roundRect(clr.X, clr.Y, clr.W, clr.H, 5, pal.CardHover, 1)
			}
			c.text(fontBold, 11, "×", clr.X+7, clr.Y+14.2, pal.TextMuted, 1)
			u.addHit(clr, actSearchClear, "", 0)
		}
		maxText := int(searchW - (textX - searchX) - 10 - countW)
		if maxText < 10 {
			maxText = 10
		}
		if u.search == "" {
			ph := "Search id, name, UUID, IP, mountpoint…"
			c.text(fontRegular, 11, u.fonts.fit(fontRegular, 11, ph, maxText), textX, y+17.3, pal.TextDim, 1)
		} else {
			shown := u.fonts.fit(fontRegular, 11, u.search, maxText-6)
			c.text(fontRegular, 11, shown, textX, y+17.3, pal.Text, 1)
			if u.searchFocused {
				sw := float64(u.fonts.measure(fontRegular, 11, shown))
				if float64(u.fonts.measure(fontRegular, 11, shown)) > float64(maxText-6) {
					sw = float64(maxText - 6)
				}
				c.fillRect(textX+sw+1, y+6, 1.6, 14, pal.Accent, 1)
			}
		}
		u.searchBox = rect{searchX, y, searchW, sh}
		u.addHit(u.searchBox, actSearchFocus, "", 0)
	}
	// Zoom control cluster.
	zx := zStart
	percentText := fmt.Sprintf("%.0f%%", u.view.scale*100)
	items := []struct {
		label string
		act   action
		arg   string
		w     float64
		text  bool
	}{
		{"−", actZoomOut, "", 28, false},
		{percentText, actNone, "", 46, true},
		{"+", actZoomIn, "", 28, false},
		{"Fit", actFit, "", 34, false},
	}
	for _, it := range items {
		byt := y
		bh := 26.0
		hov := false
		if it.act != actNone {
			hov = u.hoveredHit(it.act, "", 0)
		}
		bg := hex("#10192d")
		bd := pal.Border
		tc := pal.TextMuted
		if hov {
			bg = pal.CardHover
			bd = pal.Accent
			tc = pal.White
		}
		c.roundRect(zx, byt, it.w, bh, 7, bg, 1)
		c.roundRectStroke(zx, byt, it.w, bh, 7, 1.1, bd, 1)
		fs := 11
		fk := fontBold
		if it.text {
			fs = 10
			fk = fontRegular
			tc = pal.TextMuted
		}
		tw := u.fonts.measure(fk, fs, it.label)
		c.text(fk, fs, it.label, zx+(it.w-float64(tw))/2, byt+17.3, tc, 1)
		if it.act != actNone {
			u.addHit(rect{zx, byt, it.w, bh}, it.act, "", 0)
		}
		zx += it.w + 4
	}
}

// drawLimitBanner shows the current soft object budget over the canvas and
// provides clickable expander controls. It is only drawn when the active view
// has enough objects to be limited (or an explicit/all setting is active).
func (u *UI) drawLimitBanner(c *canvas) {
	if u.limitTotal == 0 {
		return
	}
	if u.nodeLimit == 0 && u.limitHidden == 0 && u.limitTotal <= viewlimit.DefaultLimit {
		return
	}
	cr := u.canvasRect()
	if cr.W < 340 || cr.H < 130 {
		return
	}
	type btn struct {
		label string
		act   action
	}
	var label string
	var btns []btn
	switch {
	case u.limitHidden > 0:
		label = fmt.Sprintf("Limited · %d of %d objects", u.limitShown, u.limitTotal)
		btns = append(btns, btn{fmt.Sprintf("+%d", viewlimit.Step), actLimitMore}, btn{"All", actLimitAll})
		if u.nodeLimit != 0 {
			btns = append(btns, btn{"Auto", actLimitAuto})
		}
	case u.nodeLimit < 0:
		label = fmt.Sprintf("Showing all %d objects · limit off", u.limitTotal)
		btns = append(btns, btn{"Auto limit", actLimitAuto})
	default:
		label = fmt.Sprintf("Node limit %d · %d of %d shown", u.limitEffective, u.limitShown, u.limitTotal)
		btns = append(btns, btn{"All", actLimitAll}, btn{"Auto", actLimitAuto})
	}
	const pad = 12.0
	const gap = 8.0
	const bh = 24.0
	labelW := float64(u.fonts.measure(fontRegular, 10, label))
	btnWidths := make([]float64, len(btns))
	totalBtn := 0.0
	for i, b := range btns {
		btnWidths[i] = float64(u.fonts.measure(fontBold, 10, b.label)) + 20
		totalBtn += btnWidths[i]
		if i > 0 {
			totalBtn += 4
		}
	}
	maxLabel := cr.W - 2*pad - 34 - gap - totalBtn - 16
	if maxLabel < 80 {
		maxLabel = 80
	}
	label = u.fonts.fit(fontRegular, 10, label, int(maxLabel))
	labelW = float64(u.fonts.measure(fontRegular, 10, label))
	w := pad + 10 + labelW + gap + totalBtn + pad
	if w > cr.W-16 {
		w = cr.W - 16
	}
	h := 36.0
	x := cr.X + 14
	y := cr.Y + cr.H - h - 14
	hov := u.hoveredHit(actLimitMore, "", 0) || u.hoveredHit(actLimitAll, "", 0) || u.hoveredHit(actLimitAuto, "", 0)
	bg := hex("#0d1830")
	bd := pal.BorderStrong
	if hov {
		bd = pal.Accent
	}
	c.roundRect(x+3, y+4, w, h, 10, pal.Black, 0.35)
	c.roundRect(x, y, w, h, 10, bg, 0.96)
	c.roundRectStroke(x, y, w, h, 10, 1.1, bd, 0.95)
	c.circle(x+pad+3, y+h/2, 3.2, pal.Accent, 1)
	c.text(fontRegular, 10, label, x+pad+13, y+h/2+3.5, pal.Text, 1)
	bx := x + w - pad - totalBtn
	for i, b := range btns {
		bw := btnWidths[i]
		by := y + (h-bh)/2
		bhov := u.hoveredHit(b.act, "", 0)
		bbg := hex("#152342")
		bbd := pal.Border
		tc := pal.Text
		if bhov {
			bbg = pal.CardHover
			bbd = pal.Accent
			tc = pal.White
		}
		c.roundRect(bx, by, bw, bh, 7, bbg, 1)
		c.roundRectStroke(bx, by, bw, bh, 7, 1.0, bbd, 1)
		tw := u.fonts.measure(fontBold, 10, b.label)
		c.text(fontBold, 10, b.label, bx+(bw-float64(tw))/2, by+16, tc, 1)
		u.addHit(rect{bx, by, bw, bh}, b.act, "", 0)
		bx += bw + 4
	}
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "es"
}

type footerLayout struct {
	y, baseline float64
	hints       string
	hintsW      float64
	hintsX      float64
	hintsShown  bool
	sliderLeft  float64
	labelX      float64
	labelW      float64
	trackX      float64
	trackW      float64
	valueX      float64
	valueW      float64
	sliderW     float64
}

// footerGeometry returns the footer layout shared by rendering and slider drag
// hit-testing. The spacing slider sits between the status text and the key
// hints; the hints collapse first if the window is unusually narrow.
func (u *UI) footerGeometry(W float64) footerLayout {
	fl := footerLayout{
		y:        float64(u.height) - footerH,
		hints:    "click object · u/d walk · i isolate · l linked · m driver · s systems · n/N limit · J/S logs · scroll zoom · ? help",
		trackW:   112.0,
		valueW:   44.0,
		baseline: float64(u.height) - footerH + 21.5,
	}
	fl.hintsW = float64(u.fonts.measure(fontRegular, 10, fl.hints))
	fl.labelW = float64(u.fonts.measure(fontRegular, 10, "Spacing"))
	const gap = 8.0
	fl.sliderW = fl.labelW + gap + fl.trackW + gap + fl.valueW
	right := W - 14
	fl.hintsShown = W-14-fl.hintsW-16-fl.sliderW-160 >= 0
	if fl.hintsShown {
		fl.hintsX = right - fl.hintsW
		right = fl.hintsX - 18
	}
	fl.sliderLeft = right - fl.sliderW
	fl.labelX = fl.sliderLeft
	fl.trackX = fl.labelX + fl.labelW + gap
	fl.valueX = fl.trackX + fl.trackW + gap
	return fl
}

func (u *UI) drawFooter(c *canvas) {
	W, H := float64(u.width), float64(u.height)
	fg := u.footerGeometry(W)
	y := H - footerH
	c.fillRect(0, y, W, footerH, pal.BgBar, 1)
	c.fillRect(0, y, W, 1, pal.Border, 1)

	// Right-side key hints (collapse when space is tight).
	if fg.hintsShown {
		c.text(fontRegular, 10, fg.hints, fg.hintsX, fg.baseline, pal.TextDim, 1)
	}

	// Left status text, fitted before the spacing slider.
	status := u.status
	col := pal.Text
	if status == "" {
		status = "Ready"
		col = pal.TextMuted
	}
	maxW := int(fg.sliderLeft - 26 - 12)
	if maxW < 80 {
		maxW = 80
	}
	c.circle(17, y+footerH/2, 3.0, pal.Accent, 1)
	fullStatus := status
	status = u.fonts.fit(fontRegular, 11, status, maxW-14)
	c.text(fontRegular, 11, status, 26, fg.baseline, col, 1)
	if fullStatus != "" {
		u.addHit(rect{8, y + 3, math.Max(80, fg.sliderLeft-18), footerH - 6}, actNone, "", 0,
			tooltip{title: "Status", body: fullStatus})
	}

	// Spacing slider: label, track, knob and current value.
	hover := u.hoveredHit(actSpacing, "", 0) || u.draggingSlider
	cy := y + footerH/2
	labelCol := pal.TextMuted
	if hover {
		labelCol = pal.Text
	}
	c.text(fontRegular, 10, "Spacing", fg.labelX, fg.baseline, labelCol, 1)
	c.roundRect(fg.trackX, cy-2, fg.trackW, 4, 2, hex("#1e293b"), 1)
	t := (u.spacing - spacingMin) / (spacingMax - spacingMin)
	t = clamp01(t)
	knobX := fg.trackX + t*fg.trackW
	if knobX-fg.trackX > 2 {
		c.roundRect(fg.trackX, cy-2, knobX-fg.trackX, 4, 2, pal.Accent, 0.95)
	}
	// Small notch marking the 1.60× default position.
	defX := fg.trackX + (spacingDefault-spacingMin)/(spacingMax-spacingMin)*fg.trackW
	c.fillRect(defX-0.75, cy+3.5, 1.5, 2.5, pal.BorderStrong, 0.9)
	ring := pal.Accent
	if hover {
		ring = pal.White
	}
	c.circle(knobX, cy, 6.4, ring, 1)
	c.circle(knobX, cy, 4.4, pal.BgBar, 1)
	c.circle(knobX, cy, 2.6, ring, 1)
	val := fmt.Sprintf("%.2f×", u.spacing)
	valCol := pal.Text
	if hover {
		valCol = pal.White
	}
	vw := u.fonts.measure(fontMono, 10, val)
	c.text(fontMono, 10, val, fg.valueX+fg.valueW-float64(vw), fg.baseline, valCol, 1)
	u.addHit(rect{fg.sliderLeft - 4, y + 3, fg.sliderW + 8, footerH - 6}, actSpacing, "", 0)
}

// ---- inspector ----

type inspKind int

const (
	inspAttr inspKind = iota
	inspHeading
	inspNeighbor
	inspOpenFD
	inspPkgDep
	inspPkgContent
	inspNote
	inspDivider
)

type inspItem struct {
	typ           inspKind
	key           string
	value         string
	lines         []string
	note          string
	nodeID        string
	linkID        string
	filterField   string
	filterDisplay string
	filterValue   string
	node          *model.Node
	edge          *model.Edge
	down          bool
	height        float64
}

func (u *UI) drawInspector(c *canvas) {
	pr := u.panelRect()
	// Opaque panel.
	c.fillRect(pr.X, pr.Y, pr.W, pr.H, pal.BgPanel, 1)
	c.fillRect(pr.X, pr.Y, 1, pr.H, pal.Border, 1)
	x0 := pr.X + 18
	x1 := pr.X + pr.W - 18
	w := x1 - x0
	bottom := pr.Y + pr.H - 8
	n := u.g.Node(u.selected)
	if n == nil {
		c.text(fontBold, 15, "No object selected", x0, pr.Y+44, pal.Text, 1)
		c.text(fontRegular, 11, "Click an object on the canvas, or search (/) to jump to one.", x0, pr.Y+68, pal.TextMuted, 1)
		u.inspMax = 0
		return
	}
	gc := groupColor(n.Group)
	c.fillRect(pr.X+1, pr.Y, pr.W-1, 3, gc, 0.95)
	// Kind tile + type + status.
	tile := 34.0
	ty := pr.Y + 18
	c.roundRect(x0, ty, tile, tile, 8, mix(pal.BgPanel, gc, 0.24), 1)
	c.roundRectStroke(x0, ty, tile, tile, 8, 1.2, mix(pal.BgPanel, gc, 0.8), 1)
	code := kindCode(n.Kind)
	ipx := 9
	if len(code) >= 3 {
		ipx = 7
	}
	cw := u.fonts.measure(fontBold, ipx, code)
	c.text(fontBold, ipx, code, x0+(tile-float64(cw))/2, ty+tile/2+3.4, mix(gc, pal.White, 0.35), 1)
	// Kind caption.
	c.text(fontBold, 10, strings.ToUpper(kindTitle(n.Kind))+"  ·  "+strings.ToUpper(model.GroupTitles[n.Group]), x0+tile+10, ty+15, gc, 1)
	// Status pill (right aligned).
	if n.Status != "" {
		scol := statusColor(n.Status)
		label := n.Status
		sw := float64(u.fonts.measure(fontBold, 9, label))
		pw := sw + 24
		px := x1 - pw
		py := ty + 20
		c.roundRect(px, py, pw, 20, 10, mix(pal.BgPanel, scol, 0.16), 1)
		c.roundRectStroke(px, py, pw, 20, 10, 1.0, mix(pal.BgPanel, scol, 0.65), 1)
		c.circle(px+9, py+10, 3.0, scol, 1)
		c.text(fontBold, 9, label, px+16, py+13.6, scol, 1)
	}
	curY := ty + tile + 16

	// Title (up to 2 lines, bold).
	titleLines := u.fonts.wrap(fontBold, 17, n.Label, int(w))
	if len(titleLines) > 2 {
		titleLines = titleLines[:2]
		titleLines[1] = u.fonts.fit(fontBold, 17, titleLines[1]+"…", int(w))
	}
	for _, ln := range titleLines {
		curY += 21
		c.text(fontBold, 17, ln, x0, curY, pal.Text, 1)
	}
	// Subtitle (up to 2 lines).
	if n.Subtitle != "" {
		subLines := u.fonts.wrap(fontRegular, 11, n.Subtitle, int(w))
		if len(subLines) > 2 {
			subLines = subLines[:2]
			subLines[1] = u.fonts.fit(fontRegular, 11, subLines[1]+"…", int(w))
		}
		curY += 6
		for _, ln := range subLines {
			curY += 15
			c.text(fontRegular, 11, ln, x0, curY, pal.TextMuted, 1)
		}
	}
	// ID in monospace.
	curY += 5
	idLine := u.fonts.fit(fontMono, 10, n.ID, int(w))
	c.text(fontMono, 10, idLine, x0, curY+11, pal.TextDim, 1)
	curY += 22

	// Upstream / Downstream buttons.
	upN := len(u.displayFlowNeighbors(n, true))
	downN := len(u.displayFlowNeighbors(n, false))
	btnGap := 8.0
	btnW := (w - btnGap) / 2
	btnH := 34.0
	btnY := curY
	u.flowButton(c, rect{x0, btnY, btnW, btnH}, "▲ Upstream", upN, actUp, true)
	u.flowButton(c, rect{x0 + btnW + btnGap, btnY, btnW, btnH}, "▼ Downstream", downN, actDown, false)
	isoY := btnY + btnH + 8
	if logs.IsTarget(n) {
		logH := 30.0
		u.logButton(c, rect{x0, isoY, btnW, logH}, "Journal (J)", "journal")
		u.logButton(c, rect{x0 + btnW + btnGap, isoY, btnW, logH}, "Syslog (S)", "syslog")
		isoY += logH + 8
	}
	isoH := 54.0
	u.isolationSlider(c, rect{x0, isoY, w, isoH})
	curY = isoY + isoH + 8
	// Flow note.
	note := "flow lens: " + u.flow + "  ·  click a flow row or use u / d to walk"
	if u.isolation > isolationOff {
		mode := isolationLevelShort(u.isolation)
		if u.linked {
			mode += " + Linked"
		}
		cnt := u.isolationScopeCount()
		note = fmt.Sprintf("flow lens: %s  ·  isolation: %s  ·  %d object%s (chips paused)", u.flow, mode, cnt, plural(cnt))
		if u.subsystem != "" {
			path := u.subsystemPath()
			if path == "" {
				path = u.subsystem
			}
			note += " · sub " + path
		}
	} else if u.subsystem != "" {
		path := u.subsystemPath()
		if path == "" {
			path = u.subsystem
		}
		note = fmt.Sprintf("flow lens: %s  ·  subsystem: %s  ·  %d object%s (chips paused)", u.flow, path, u.subsystemObjectCount(), plural(u.subsystemObjectCount()))
	} else if u.linked {
		note = fmt.Sprintf("flow lens: %s  ·  linked selector: %d relevant object%s", u.flow, u.relevantCount(), plural(u.relevantCount()))
	}
	c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, note, int(w)), x0, curY+11, pal.TextDim, 1)
	curY += 20

	// Scrollable area.
	divY := curY
	c.fillRect(x0, divY, w, 1, pal.Border, 1)
	scrollTop := divY + 8
	viewH := bottom - scrollTop
	if viewH < 40 {
		viewH = 40
	}

	// Build items.
	items := u.buildInspectorItems(n, int(w))
	total := 0.0
	for _, it := range items {
		total += it.height
	}
	u.inspMax = math.Max(0, total-viewH)
	if u.inspScroll > u.inspMax {
		u.inspScroll = u.inspMax
	}
	if u.inspScroll < 0 {
		u.inspScroll = 0
	}
	// Viewport clip: we draw only items intersecting [scrollTop, scrollTop+viewH].
	y := scrollTop - u.inspScroll
	drawCount := 0
	for i := range items {
		it := &items[i]
		top := y
		bot := y + it.height
		y = bot
		if bot < scrollTop || top > scrollTop+viewH {
			continue
		}
		drawCount++
		switch it.typ {
		case inspAttr:
			rowTop := math.Max(top, scrollTop)
			rowBot := math.Min(top+it.height, scrollTop+viewH)
			var linkTarget *model.Node
			if it.linkID != "" {
				linkTarget = u.g.Node(it.linkID)
			}
			if linkTarget != nil && rowBot-rowTop >= 8 && (u.hoveredHit(actJump, it.linkID, 0) || u.hovered == it.linkID) {
				c.roundRect(x0-4, rowTop, w+8, rowBot-rowTop, 6, pal.Card, 1)
			}
			ky := top + 12
			c.text(fontBold, 10, strings.ToUpper(it.key), x0, ky, hex("#7dd3fc"), 0.95)
			vy := top + 28
			valCol := pal.Text
			if linkTarget != nil {
				valCol = hex("#7dd3fc")
			}
			for _, ln := range it.lines {
				if vy < scrollTop+viewH+2 {
					c.text(fontRegular, 11, ln, x0, vy, valCol, 1)
				}
				vy += 15.5
			}
			if rowBot-rowTop >= 8 {
				action := actNone
				arg := ""
				tip := tooltip{title: it.key, body: it.value}
				if linkTarget != nil {
					action = actJump
					arg = it.linkID
					tip.body += fmt.Sprintf("\nClick to explore %s (%s · %s).", linkTarget.Label, linkTarget.Kind, linkTarget.ID)
				}
				u.addHit(rect{x0 - 4, rowTop, w + 8, rowBot - rowTop}, action, arg, 0, tip)
				if n := len(u.hits); n > 0 {
					u.hits[n-1].filterField = it.filterField
					u.hits[n-1].filterDisplay = it.filterDisplay
					u.hits[n-1].filterValue = it.filterValue
				}
			}
		case inspHeading:
			hy := top + 18
			c.text(fontBold, 11, it.key, x0, hy, pal.Accent, 1)
			if it.note != "" {
				c.text(fontRegular, 9, it.note, x0+float64(u.fonts.measure(fontBold, 11, it.key))+8, hy, pal.TextDim, 1)
			}
		case inspNote:
			c.text(fontRegular, 11, it.key, x0+4, top+14, pal.TextDim, 1)
		case inspDivider:
			c.fillRect(x0, top+it.height/2, w, 1, pal.Border, 0.7)
		case inspNeighbor:
			rowTop := math.Max(top, scrollTop)
			rowBot := math.Min(top+it.height, scrollTop+viewH)
			if rowBot-rowTop < 8 {
				continue
			}
			rr := rect{x0 - 4, top + 1, w + 8, it.height - 3}
			hov := u.hoveredHit(actJump, it.nodeID, 0) || u.hovered == it.nodeID
			if hov {
				c.roundRect(rr.X, rr.Y, rr.W, rr.H, 7, pal.Card, 1)
				c.roundRectStroke(rr.X, rr.Y, rr.W, rr.H, 7, 1.0, groupColor(it.edgeNodeGroup()), 0.8)
			}
			ng := groupColor(it.edgeNodeGroup())
			// Neighbour icon tile.
			ts := 22.0
			tx, tyy := x0, top+6
			c.roundRect(tx, tyy, ts, ts, 5, mix(pal.BgPanel, ng, 0.22), 1)
			c.roundRectStroke(tx, tyy, ts, ts, 5, 1.0, mix(pal.BgPanel, ng, 0.8), 0.95)
			cd := kindCode(it.edgeNodeKind())
			cp := 7
			if len(cd) >= 3 {
				cp = 6
			}
			ccw := u.fonts.measure(fontBold, cp, cd)
			c.text(fontBold, cp, cd, tx+(ts-float64(ccw))/2, tyy+ts/2+2.6, mix(ng, pal.White, 0.35), 1)
			// Label.
			labelX := x0 + ts + 9
			tail := ""
			if it.edge != nil {
				via := it.edge.Label
				if via == "" {
					via = it.edge.Kind
				}
				tail = fmt.Sprintf("  ·  %s", via)
			}
			maxLabel := int(x1 - labelX - float64(u.fonts.measure(fontRegular, 9, tail)) - 4)
			c.text(fontBold, 12, u.fonts.fit(fontBold, 12, it.edgeNodeLabel(), maxLabel), labelX, top+19, pal.Text, 1)
			// Annotation under the label.
			clsCol := pal.Success
			cs := "[data]"
			ann := tail
			if it.edge != nil && it.edge.Class == model.ClassInfo {
				clsCol = pal.InfoEdge
				cs = "[info]"
				ann = fmt.Sprintf("  %s%s", cs, tail)
			} else {
				ann = fmt.Sprintf("  %s%s", cs, tail)
			}
			c.text(fontRegular, 9, u.fonts.fit(fontRegular, 9, ann, int(x1-labelX)), labelX, top+32, clsCol, 0.85)
			// Arrow indicator on the right.
			ax := x1 - 8
			ay := top + it.height/2 - 1
			if it.down {
				c.arrow(pt{ax, ay}, 1, 0, 6, pal.TextDim, 0.9)
			} else {
				c.arrow(pt{ax, ay}, 1, 0, 6, pal.TextDim, 0.0)
			}
			// Hit region clipped to the scroll viewport.
			hr := rect{rr.X, rowTop, rr.W, rowBot - rowTop}
			tip := u.nodeTooltip(it.node)
			if it.edge != nil {
				via := it.edge.Label
				if via == "" {
					via = it.edge.Kind
				}
				if tip.body != "" {
					tip.body += "\n"
				}
				tip.body += fmt.Sprintf("Via %s [%s] · click to jump.", via, it.edge.Class)
			}
			u.addHit(hr, actJump, it.nodeID, 0, tip)
		case inspOpenFD:
			rowTop := math.Max(top, scrollTop)
			rowBot := math.Min(top+it.height, scrollTop+viewH)
			if rowBot-rowTop < 8 {
				continue
			}
			fd := it.node
			if fd == nil {
				continue
			}
			rr := rect{x0 - 4, top + 1, w + 8, it.height - 3}
			hov := u.hoveredHit(actJump, it.nodeID, 0) || u.hovered == it.nodeID
			gcFD := groupColor(fd.Group)
			if hov {
				c.roundRect(rr.X, rr.Y, rr.W, rr.H, 7, pal.Card, 1)
				c.roundRectStroke(rr.X, rr.Y, rr.W, rr.H, 7, 1.0, gcFD, 0.8)
			}
			ts := 22.0
			tx, tyy := x0, top+6
			c.roundRect(tx, tyy, ts, ts, 5, mix(pal.BgPanel, gcFD, 0.22), 1)
			c.roundRectStroke(tx, tyy, ts, ts, 5, 1.0, mix(pal.BgPanel, gcFD, 0.8), 0.95)
			cd := kindCode("fd")
			ccw := u.fonts.measure(fontBold, 7, cd)
			c.text(fontBold, 7, cd, tx+(ts-float64(ccw))/2, tyy+ts/2+2.6, mix(gcFD, pal.White, 0.35), 1)
			labelX := x0 + ts + 9
			fdLabel := "fd " + fd.Attrs["fd"] + "  " + fd.Attrs["path"]
			if fd.Attrs["deleted"] == "yes" {
				fdLabel += " (deleted)"
			}
			c.text(fontBold, 12, u.fonts.fit(fontBold, 12, fdLabel, int(x1-labelX-18)), labelX, top+19, pal.Text, 1)
			meta := fds.Summary(fd)
			c.text(fontRegular, 9, u.fonts.fit(fontRegular, 9, meta, int(x1-labelX-18)), labelX, top+32, pal.TextMuted, 0.95)
			c.arrow(pt{x1 - 8, top + it.height/2 - 1}, 1, 0, 6, pal.TextDim, 0.9)
			hr := rect{rr.X, rowTop, rr.W, rowBot - rowTop}
			tip := u.nodeTooltip(fd)
			if tip.body != "" {
				tip.body += "\n"
			}
			tip.body += "Click to explore size, location and filesystem/device dependencies."
			u.addHit(hr, actJump, it.nodeID, 0, tip)
		case inspPkgDep:
			rowTop := math.Max(top, scrollTop)
			rowBot := math.Min(top+it.height, scrollTop+viewH)
			if rowBot-rowTop < 8 || it.node == nil {
				continue
			}
			dep := it.node
			rr := rect{x0 - 4, top + 1, w + 8, it.height - 3}
			hov := u.hoveredHit(actJump, it.nodeID, 0) || u.hovered == it.nodeID
			gcDep := groupColor(dep.Group)
			if hov {
				c.roundRect(rr.X, rr.Y, rr.W, rr.H, 7, pal.Card, 1)
				c.roundRectStroke(rr.X, rr.Y, rr.W, rr.H, 7, 1.0, gcDep, 0.8)
			}
			ts := 22.0
			tx, tyy := x0, top+8
			c.roundRect(tx, tyy, ts, ts, 5, mix(pal.BgPanel, gcDep, 0.22), 1)
			c.roundRectStroke(tx, tyy, ts, ts, 5, 1.0, mix(pal.BgPanel, gcDep, 0.8), 0.95)
			cd := kindCode(dep.Kind)
			cp := 7
			if len(cd) >= 3 {
				cp = 6
			}
			ccw := u.fonts.measure(fontBold, cp, cd)
			c.text(fontBold, cp, cd, tx+(ts-float64(ccw))/2, tyy+ts/2+2.6, mix(gcDep, pal.White, 0.35), 1)
			labelX := x0 + ts + 9
			c.text(fontBold, 12, u.fonts.fit(fontBold, 12, dep.Label, int(x1-labelX-18)), labelX, top+19, pal.Text, 1)
			c.text(fontRegular, 9, u.fonts.fit(fontRegular, 9, dep.Subtitle, int(x1-labelX-18)), labelX, top+32, pal.TextMuted, 0.95)
			c.arrow(pt{x1 - 8, top + it.height/2 - 1}, 1, 0, 6, pal.TextDim, 0.9)
			hr := rect{rr.X, rowTop, rr.W, rowBot - rowTop}
			tip := u.nodeTooltip(dep)
			if tip.body != "" {
				tip.body += "\n"
			}
			tip.body += "Click to jump to dependency package."
			u.addHit(hr, actJump, it.nodeID, 0, tip)
		case inspPkgContent:
			rowTop := math.Max(top, scrollTop)
			rowBot := math.Min(top+it.height, scrollTop+viewH)
			if rowBot-rowTop < 8 {
				continue
			}
			rr := rect{x0 - 4, top, w + 8, it.height - 1}
			hov := it.nodeID != "" && (u.hoveredHit(actJump, it.nodeID, 0) || u.hovered == it.nodeID)
			if hov {
				c.roundRect(rr.X, rr.Y, rr.W, rr.H, 6, pal.Card, 1)
				c.roundRectStroke(rr.X, rr.Y, rr.W, rr.H, 6, 1.0, groupColor(model.GroupPackages), 0.8)
			}
			suffix := ""
			tipBody := fmt.Sprintf("Package content path: %s", it.key)
			if it.node != nil {
				suffix = "  →  " + it.node.Label
				tipBody += fmt.Sprintf("\nHosted on mount %s (%s) · click to inspect.", it.node.Label, it.node.ID)
			}
			pathCol := pal.TextMuted
			if it.nodeID != "" {
				pathCol = hex("#7dd3fc")
			}
			avail := int(x1 - x0 - 10 - float64(u.fonts.measure(fontRegular, 9, suffix)))
			if avail < 20 {
				avail = 20
			}
			c.text(fontRegular, 10, u.fonts.fit(fontRegular, 10, it.key, avail), x0+4, top+19, pathCol, 1)
			if suffix != "" {
				cw := u.fonts.measure(fontRegular, 9, suffix)
				c.text(fontRegular, 9, suffix, x1-float64(cw), top+19, pal.TextDim, 1)
			}
			hr := rect{rr.X, rowTop, rr.W, rowBot - rowTop}
			if it.nodeID != "" {
				u.addHit(hr, actJump, it.nodeID, 0, tooltip{title: "Package content", body: tipBody})
			} else {
				u.addHit(hr, actNone, "", 0, tooltip{title: "Package content", body: tipBody})
			}
		}
	}
	// Scrollbar.
	if u.inspMax > 0 {
		trackX := pr.X + pr.W - 6
		track := rect{trackX, scrollTop, 3, viewH}
		c.roundRect(track.X, track.Y, track.W, track.H, 1.5, hex("#1c2740"), 1)
		thumbH := math.Max(28, viewH*viewH/total)
		thumbY := scrollTop + (viewH-thumbH)*(u.inspScroll/u.inspMax)
		c.roundRect(track.X, thumbY, 3, thumbH, 1.5, pal.BorderStrong, 1)
	}
	_ = drawCount
}

func (it *inspItem) edgeNode() *model.Node { return it.node }
func (it *inspItem) edgeNodeGroup() string {
	if it.node != nil {
		return it.node.Group
	}
	return model.GroupHardware
}
func (it *inspItem) edgeNodeKind() string {
	if it.node != nil {
		return it.node.Kind
	}
	return "disk"
}
func (it *inspItem) edgeNodeLabel() string {
	if it.node != nil {
		return it.node.Label
	}
	return it.nodeID
}

// node is stored on the item for neighbour rows.
// (kept as a field via embedding-like addition below)

func (u *UI) logButton(c *canvas, r rect, label, kind string) {
	hov := u.hoveredHit(actLogOpen, kind, 0)
	bg := hex("#12203a")
	bd := hex("#2b4166")
	tc := pal.Text
	if hov {
		bg = pal.CardHover
		bd = pal.Accent
		tc = pal.White
	}
	c.roundRect(r.X, r.Y, r.W, r.H, 8, bg, 1)
	c.roundRectStroke(r.X, r.Y, r.W, r.H, 8, 1.2, bd, 1)
	// Tiny document glyph on the left.
	gx, gy := r.X+12, r.Y+r.H/2
	c.roundRect(gx-4, gy-5, 8, 10, 2, mix(bg, pal.Accent, 0.18), 1)
	c.roundRectStroke(gx-4, gy-5, 8, 10, 2, 1.0, pal.Accent, 0.85)
	c.line(gx-2, gy-2, gx+2, gy-2, 1.0, pal.Accent, 0.9)
	c.line(gx-2, gy+1, gx+1, gy+1, 1.0, pal.Accent, 0.9)
	tw := u.fonts.measure(fontBold, 10, label)
	c.text(fontBold, 10, label, gx+8+(r.W-float64(tw)-22)/2, r.Y+r.H/2+3.5, tc, 1)
	u.addHit(r, actLogOpen, kind, 0)
}

func (u *UI) flowButton(c *canvas, r rect, label string, count int, act action, up bool) {
	hov := u.hoveredHit(act, "", 0)
	bg := hex("#12203a")
	bd := hex("#2b4166")
	tc := pal.Text
	if count == 0 {
		tc = pal.TextDim
		bd = pal.Border
	}
	if hov {
		bg = pal.CardHover
		bd = pal.Accent
		tc = pal.White
	}
	c.roundRect(r.X, r.Y, r.W, r.H, 8, bg, 1)
	c.roundRectStroke(r.X, r.Y, r.W, r.H, 8, 1.2, bd, 1)
	// Count badge on the right.
	badge := fmt.Sprintf("%d", count)
	bw := math.Max(24, float64(u.fonts.measure(fontBold, 10, badge))+14)
	br := rect{r.X + r.W - bw - 6, r.Y + 7, bw, 20}
	badgeBg := hex("#0c162a")
	badgeCol := pal.TextMuted
	if count > 0 {
		if act == actUp {
			badgeCol = pal.Accent
		} else {
			badgeCol = pal.Success
		}
	}
	c.roundRect(br.X, br.Y, br.W, br.H, 6, badgeBg, 1)
	btw := u.fonts.measure(fontBold, 10, badge)
	c.text(fontBold, 10, badge, br.X+(br.W-float64(btw))/2, br.Y+14, badgeCol, 1)
	// Label.
	lx := r.X + 10
	lw := int(r.W - bw - 20)
	c.text(fontBold, 12, u.fonts.fit(fontBold, 12, label, lw), lx, r.Y+r.H/2+4, tc, 1)
	u.addHit(r, act, "", 0)
}

// isolationSlider draws the inspector's isolation scale: Off, Related,
// Direct, Dependencies and Only selected. Clicking or dragging anywhere on the
// control snaps to the nearest stop.
func (u *UI) isolationSlider(c *canvas, r rect) {
	hov := u.hoveredHit(actIsolation, "", 0) || u.draggingIsolation
	active := u.isolation > isolationOff
	bg := hex("#0c162a")
	bd := hex("#26324f")
	if active {
		bg = mix(pal.BgPanel, pal.Accent, 0.10)
		bd = mix(pal.BgPanel, pal.Accent, 0.62)
	}
	if hov {
		bd = pal.Accent
	}
	c.roundRect(r.X, r.Y, r.W, r.H, 8, bg, 1)
	c.roundRectStroke(r.X, r.Y, r.W, r.H, 8, 1.2, bd, 1)

	labelCol := pal.TextMuted
	if active || hov {
		labelCol = pal.Text
	}
	c.text(fontBold, 9, "ISOLATION", r.X+10, r.Y+16, labelCol, 1)

	val := isolationLevelName(u.isolation)
	if active {
		if u.isolation != isolationOnly || u.linked {
			val = fmt.Sprintf("%s · %d", val, u.isolationScopeCount())
		}
	}
	val = u.fonts.fit(fontBold, 9, val, int(r.W-84))
	valCol := pal.TextMuted
	if active {
		valCol = pal.Accent
	}
	if hov {
		valCol = pal.White
	}
	vw := float64(u.fonts.measure(fontBold, 9, val))
	c.text(fontBold, 9, val, r.X+r.W-10-vw, r.Y+16, valCol, 1)

	x0, x1 := r.X+10, r.X+r.W-10
	cy := r.Y + 29
	c.roundRect(x0, cy-2, x1-x0, 4, 2, hex("#1e293b"), 1)
	t := float64(u.isolation) / float64(isolationOnly)
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	kx := x0 + t*(x1-x0)
	if active && kx > x0+1 {
		c.roundRect(x0, cy-2, kx-x0, 4, 2, pal.Accent, 0.95)
	}
	for i := isolationOff; i <= isolationOnly; i++ {
		tx := x0 + float64(i)/float64(isolationOnly)*(x1-x0)
		dotCol := hex("#3b4a66")
		if active && i <= u.isolation {
			dotCol = pal.AccentSoft
		}
		if hov {
			dotCol = mix(dotCol, pal.White, 0.45)
		}
		c.circle(tx, cy, 2.1, dotCol, 1)
		lbl := isolationLevelShort(i)
		lc := pal.TextDim
		if i == u.isolation {
			if active {
				lc = pal.White
			} else {
				lc = pal.TextMuted
			}
		}
		lw := float64(u.fonts.measure(fontRegular, 8, lbl))
		lx := tx - lw/2
		if lx < r.X+7 {
			lx = r.X + 7
		}
		if lx+lw > r.X+r.W-7 {
			lx = r.X + r.W - 7 - lw
		}
		c.text(fontRegular, 8, lbl, lx, r.Y+46, lc, 1)
	}
	ring := pal.Accent
	if hov {
		ring = pal.White
	}
	c.circle(kx, cy, 6.4, ring, 1)
	c.circle(kx, cy, 4.4, pal.BgPanel, 1)
	c.circle(kx, cy, 2.5, ring, 1)

	u.isolationRect = r
	u.addHit(r, actIsolation, "", 0)
}

func (u *UI) buildInspectorItems(n *model.Node, w int) []inspItem {
	var items []inspItem
	// Attributes.
	for _, k := range n.SortedAttrKeys() {
		v := n.Attrs[k]
		if v == "" {
			continue
		}
		if n.Kind == "package" && (k == "contents" || k == "depends") {
			continue
		}
		var lines []string
		if strings.Contains(v, "\n") {
			for _, part := range strings.Split(v, "\n") {
				lines = append(lines, u.fonts.wrap(fontRegular, 11, part, w)...)
			}
		} else {
			lines = u.fonts.wrap(fontRegular, 11, v, w)
		}
		// Guard against pathological attribute sizes; full data is always in
		// JSON and CLI output.
		const maxLines = 80
		truncated := false
		if len(lines) > maxLines {
			lines = lines[:maxLines]
			lines = append(lines, "…")
			truncated = true
		}
		_ = truncated
		h := 28 + float64(len(lines))*15.5 + 9
		item := inspItem{typ: inspAttr, key: model.AttrDisplayName(k), value: v, lines: lines, height: h,
			filterField: filter.AttrField(k), filterDisplay: model.AttrDisplayName(k), filterValue: v}
		if target := refs.ResolveAttr(u.g, n, k, v); target != nil {
			item.linkID = target.ID
		}
		items = append(items, item)
	}
	if n.Kind == "package" {
		if deps := packages.Dependencies(u.g, n); len(deps) > 0 {
			items = append(items, inspItem{typ: inspDivider, height: 10})
			items = append(items, inspItem{typ: inspHeading, key: fmt.Sprintf("PACKAGE DEPENDENCIES (%d)", len(deps)), note: "click to inspect package", height: 32})
			for _, dep := range deps {
				items = append(items, inspItem{typ: inspPkgDep, node: dep, nodeID: dep.ID, height: 40})
			}
		}
		if contents := packages.ContentsForNode(u.g, n); len(contents) > 0 {
			total := packages.ContentsCount(n)
			if total < len(contents) {
				total = len(contents)
			}
			note := "click to inspect hosting mount"
			if packages.ContentsTruncated(n) {
				note = fmt.Sprintf("showing %d of %d · click to inspect hosting mount", len(contents), total)
			}
			items = append(items, inspItem{typ: inspDivider, height: 10})
			items = append(items, inspItem{typ: inspHeading, key: fmt.Sprintf("PACKAGE CONTENTS (%d)", total), note: note, height: 32})
			for _, c := range contents {
				var target *model.Node
				linkID := ""
				if c.Target != nil {
					target = c.Target
					linkID = c.Target.ID
				}
				items = append(items, inspItem{typ: inspPkgContent, key: c.Path, value: c.Path, node: target, nodeID: linkID, height: 30})
			}
		}
	}
	if openFDs := fds.ForNode(u.g, n); len(openFDs) > 0 {
		items = append(items, inspItem{typ: inspDivider, height: 10})
		items = append(items, inspItem{typ: inspHeading, key: fmt.Sprintf("OPEN FILE DESCRIPTORS (%d)", len(openFDs)), note: "click to inspect size · path · fs/device", height: 32})
		for _, fd := range openFDs {
			items = append(items, inspItem{typ: inspOpenFD, node: fd, nodeID: fd.ID, height: 44})
		}
	}
	// Upstream.
	up := u.displayFlowNeighbors(n, true)
	items = append(items, inspItem{typ: inspDivider, height: 10})
	items = append(items, inspItem{typ: inspHeading, key: fmt.Sprintf("▲ UPSTREAM (%d)", len(up)), note: "backing · parents · names", height: 32})
	if len(up) == 0 {
		items = append(items, inspItem{typ: inspNote, key: "No upstream neighbours in " + u.flow + " flow.", height: 26})
	}
	for _, nb := range up {
		items = append(items, inspItem{typ: inspNeighbor, node: nb.Node, nodeID: nb.Node.ID, edge: nb.Edge, down: false, height: 40})
	}
	// Downstream.
	down := u.displayFlowNeighbors(n, false)
	items = append(items, inspItem{typ: inspDivider, height: 10})
	items = append(items, inspItem{typ: inspHeading, key: fmt.Sprintf("▼ DOWNSTREAM (%d)", len(down)), note: "consumers · alias targets", height: 32})
	if len(down) == 0 {
		items = append(items, inspItem{typ: inspNote, key: "No downstream neighbours in " + u.flow + " flow.", height: 26})
	}
	for _, nb := range down {
		items = append(items, inspItem{typ: inspNeighbor, node: nb.Node, nodeID: nb.Node.ID, edge: nb.Edge, down: true, height: 40})
	}
	items = append(items, inspItem{typ: inspDivider, height: 12})
	return items
}

// ---- tooltips ----

// drawTooltip renders the hover tooltip near the pointer, clamped inside the
// window. Tooltips are drawn last so they sit above the canvas, inspector and
// controls; they are suppressed while dragging or while the help overlay is
// open (see activeTooltip).
// drawSearchDropdown paints the search results menu below the search field
// when several objects match. Rows are clickable and tooltips reuse the object
// tooltip plus a match hint.
func (u *UI) drawSearchDropdown(c *canvas) {
	matches := u.searchMatches
	if len(matches) <= 1 || u.searchBox.W <= 0 {
		return
	}
	u.ensureSearchSelVisible()
	W := float64(u.width)
	const headerH = 30.0
	const rowH = 36.0
	visible := searchDropMaxRows
	if visible > len(matches) {
		visible = len(matches)
	}
	off := u.searchDropOffset
	if off < 0 {
		off = 0
	}
	if off+visible > len(matches) {
		off = len(matches) - visible
	}
	if off < 0 {
		off = 0
	}
	// Keep the selected row in the computed slice.
	if u.searchSel < off {
		off = u.searchSel
	}
	if u.searchSel >= off+visible {
		off = u.searchSel - visible + 1
	}

	width := math.Max(u.searchBox.W, 386)
	if width > 460 {
		width = 460
	}
	if maxW := W - 16; width > maxW {
		width = maxW
	}
	x := u.searchBox.X + u.searchBox.W - width
	if x < 8 {
		x = 8
	}
	if x+width > W-8 {
		x = W - 8 - width
	}
	y := u.searchBox.Y + u.searchBox.H + 6
	cardH := 8 + headerH + float64(visible)*rowH + 8
	card := rect{x, y, width, cardH}
	u.searchDropRect = card

	c.roundRect(card.X+4, card.Y+6, card.W, card.H, 12, pal.Black, 0.42)
	c.roundRect(card.X, card.Y, card.W, card.H, 12, hex("#101a30"), 0.995)
	c.roundRectStroke(card.X, card.Y, card.W, card.H, 12, 1.3, pal.BorderStrong, 1)
	u.addHit(card, actNone, "", 0, tooltip{
		title: "Search results",
		body:  "Choose one of the matching objects with ↑↓/PgUp/PgDn and Enter, click a row, or scroll with the mouse wheel. Esc clears the search.",
	})

	// Header: match count / range and key hints.
	title := fmt.Sprintf("%d match%s", len(matches), plural(len(matches)))
	if len(matches) > visible {
		title = fmt.Sprintf("%d matches · %d–%d", len(matches), off+1, off+visible)
	}
	c.text(fontBold, 11, u.fonts.fit(fontBold, 11, title, int(width-24)), x+12, y+20, pal.Text, 1)
	hint := "↑↓ move · Enter select · Esc clear"
	if len(matches) > visible {
		hint = "↑↓/PgUp PgDn · Enter select"
	}
	hw := u.fonts.measure(fontRegular, 9, hint)
	if float64(hw)+float64(u.fonts.measure(fontBold, 11, title))+32 <= width {
		c.text(fontRegular, 9, hint, x+width-10-float64(hw), y+20, pal.TextDim, 1)
	}
	c.fillRect(x+8, y+headerH-1, width-16, 1, pal.Border, 0.9)

	for i := 0; i < visible; i++ {
		idx := off + i
		if idx >= len(matches) {
			break
		}
		n := matches[idx]
		ry := y + 8 + headerH + float64(i)*rowH
		rr := rect{x + 5, ry, width - 10, rowH - 2}
		sel := idx == u.searchSel
		hov := u.hoveredHit(actSearchResult, "", idx)
		bg := hex("#0f182c")
		bd := pal.Border
		if hov {
			bg = pal.CardHover
			bd = pal.BorderStrong
		}
		if sel {
			bg = pal.CardSel
			bd = pal.Selected
		}
		c.roundRect(rr.X, rr.Y, rr.W, rr.H, 7, bg, 1)
		if sel || hov {
			c.roundRectStroke(rr.X, rr.Y, rr.W, rr.H, 7, 1.1, bd, 1)
		}
		// Kind tile.
		gcol := groupColor(n.Group)
		tile := 22.0
		tx, ty := rr.X+7, rr.Y+(rr.H-tile)/2
		c.roundRect(tx, ty, tile, tile, 5, mix(bg, gcol, 0.26), 1)
		c.roundRectStroke(tx, ty, tile, tile, 5, 1, mix(bg, gcol, 0.82), 0.95)
		code := kindCode(n.Kind)
		fpx := 7
		if len(code) == 2 {
			fpx = 8
		} else if len(code) == 1 {
			fpx = 9
		}
		cw := u.fonts.measure(fontBold, fpx, code)
		c.text(fontBold, fpx, code, tx+(tile-float64(cw))/2, ty+tile/2+float64(fpx)*0.36, mix(gcol, pal.White, 0.4), 1)
		// Label + id/group summary.
		tx2 := tx + tile + 8
		textW := int(rr.X + rr.W - tx2 - 8)
		if textW < 20 {
			textW = 20
		}
		if sel {
			c.text(fontBold, 11, u.fonts.fit(fontBold, 11, n.Label, textW), tx2, rr.Y+15, pal.White, 1)
		} else {
			c.text(fontBold, 11, u.fonts.fit(fontBold, 11, n.Label, textW), tx2, rr.Y+15, pal.Text, 1)
		}
		sub := n.Kind + " · " + model.GroupTitles[n.Group] + " · " + n.ID
		c.text(fontRegular, 9, u.fonts.fit(fontRegular, 9, sub, textW), tx2, rr.Y+27, pal.TextMuted, 1)
		u.addHit(rr, actSearchResult, "", idx)
	}

	// Scrollbar when more matches exist than rows.
	if len(matches) > visible {
		trackX := x + width - 8
		trackY := y + 8 + headerH + 2
		trackH := cardH - headerH - 16
		c.roundRect(trackX, trackY, 3, trackH, 1.5, hex("#1c2740"), 1)
		thumbH := math.Max(22, trackH*float64(visible)/float64(len(matches)))
		maxOff := len(matches) - visible
		thumbY := trackY
		if maxOff > 0 {
			thumbY += (trackH - thumbH) * float64(off) / float64(maxOff)
		}
		c.roundRect(trackX, thumbY, 3, thumbH, 1.5, pal.BorderStrong, 1)
	}
}

// drawContextMenu paints the right-click object actions menu and registers
// its backdrop/row hit regions.
func (u *UI) drawContextMenu(c *canvas) {
	n := u.g.Node(u.contextNode)
	if n == nil {
		u.closeContextMenu()
		return
	}
	items := u.contextItems()
	W, H := float64(u.width), float64(u.height)
	u.addHit(rect{0, 0, W, H}, actContextClose, "", 0)
	const rowH = 28.0
	const headerH = 38.0
	const width = 242.0
	h := headerH + float64(len(items))*rowH + 8
	x, y := u.contextX, u.contextY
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
	u.contextBox = card
	c.roundRect(card.X+4, card.Y+6, card.W, card.H, 12, pal.Black, 0.45)
	c.roundRect(card.X, card.Y, card.W, card.H, 12, hex("#101a30"), 0.995)
	c.roundRectStroke(card.X, card.Y, card.W, card.H, 12, 1.3, pal.BorderStrong, 1)
	u.addHit(card, actNone, "", 0, tooltip{
		title: "Actions for " + n.Label,
		body:  "Right-click an object to open this menu. Choose an action below, click outside or press Esc to close.",
	})
	gcol := groupColor(n.Group)
	c.roundRect(x+12, y+12, 22, 22, 6, mix(pal.BgPanel, gcol, 0.25), 1)
	c.roundRectStroke(x+12, y+12, 22, 22, 6, 1, mix(pal.BgPanel, gcol, 0.85), 1)
	code := kindCode(n.Kind)
	fpx := 7
	if len(code) == 2 {
		fpx = 8
	} else if len(code) == 1 {
		fpx = 9
	}
	cw := u.fonts.measure(fontBold, fpx, code)
	c.text(fontBold, fpx, code, x+12+(22-float64(cw))/2, y+12+11+float64(fpx)*0.36, mix(gcol, pal.White, 0.4), 1)
	c.text(fontBold, 12, u.fonts.fit(fontBold, 12, n.Label, int(width-58)), x+42, y+20, pal.White, 1)
	c.text(fontRegular, 9, u.fonts.fit(fontRegular, 9, n.Kind+" · "+model.GroupTitles[n.Group]+" · id "+n.ID, int(width-58)), x+42, y+32, pal.TextMuted, 1)
	c.fillRect(x+8, y+headerH-2, width-16, 1, pal.Border, 0.9)
	for i, it := range items {
		ry := y + headerH + float64(i)*rowH
		rr := rect{x + 5, ry, width - 10, rowH - 2}
		hov := u.hoveredHit(actContextAction, it.arg, 0)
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
		c.text(fontRegular, 11, u.fonts.fit(fontRegular, 11, it.label, int(rr.W-18)), rr.X+9, rr.Y+17, tc, 1)
		u.addHit(rr, actContextAction, it.arg, 0, it.tip)
	}
}

func (u *UI) drawTooltip(c *canvas) {
	tip := u.activeTooltip()
	if tip.title == "" && tip.body == "" {
		return
	}
	W, H := float64(u.width), float64(u.height)
	maxW := math.Min(340, W-24)
	if maxW < 140 {
		return
	}
	title := tip.title
	if title == "" {
		title = "Info"
	}
	title = u.fonts.fit(fontBold, 11, title, int(maxW-20))
	const lineH = 15.0
	var lines []string
	for _, raw := range strings.Split(tip.body, "\n") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			if len(lines) > 0 && lines[len(lines)-1] != "" {
				lines = append(lines, "")
			}
			continue
		}
		lines = append(lines, u.fonts.wrap(fontRegular, 11, raw, int(maxW-20))...)
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	tw := float64(u.fonts.measure(fontBold, 11, title))
	bodyW := 0.0
	for _, ln := range lines {
		if w := float64(u.fonts.measure(fontRegular, 11, ln)); w > bodyW {
			bodyW = w
		}
	}
	contentW := math.Max(tw, bodyW)
	w := math.Min(maxW, contentW+20)
	if w < 96 {
		w = 96
	}
	titleBlock := 16.0
	if len(lines) == 0 {
		titleBlock = 12
	}
	h := 10 + titleBlock + float64(len(lines))*lineH + 8
	if h > H-16 {
		h = H - 16
	}
	x := u.lastMouseX + 16
	y := u.lastMouseY + 18
	if x+w > W-8 {
		x = u.lastMouseX - w - 12
	}
	if x < 8 {
		x = 8
	}
	if y+h > H-8 {
		y = u.lastMouseY - h - 12
	}
	if y < 8 {
		y = 8
	}
	// Soft shadow, body and accent edge.
	c.roundRect(x+3, y+4, w, h, 10, pal.Black, 0.42)
	c.roundRect(x, y, w, h, 10, hex("#101c34"), 0.995)
	c.roundRectStroke(x, y, w, h, 10, 1.2, pal.BorderStrong, 1)
	c.roundRect(x+10, y+7, 24, 2.4, 1.2, pal.Accent, 1)
	c.text(fontBold, 11, title, x+10, y+24, pal.Text, 1)
	ly := y + 42
	for _, ln := range lines {
		if ln != "" {
			c.text(fontRegular, 11, ln, x+10, ly, pal.TextMuted, 1)
		}
		ly += lineH
	}
}

// ---- help overlay ----

func (u *UI) drawHelp(c *canvas) {
	W, H := float64(u.width), float64(u.height)
	c.fillRect(0, 0, W, H, hex("#030712"), 0.62)
	cardW := math.Min(820, W-80)
	cardH := math.Min(820, H-70)
	if cardW < 420 {
		cardW = W - 24
	}
	if cardH < 300 {
		cardH = H - 24
	}
	x := (W - cardW) / 2
	y := (H - cardH) / 2
	c.roundRect(x+5, y+8, cardW, cardH, 16, pal.Black, 0.45)
	c.roundRect(x, y, cardW, cardH, 16, hex("#101a30"), 0.995)
	c.roundRectStroke(x, y, cardW, cardH, 16, 1.4, pal.BorderStrong, 1)
	c.roundRect(x+20, y+16, 36, 3, 1.5, pal.Accent, 1)
	helpTitle := "Help & the WIRE flow model"
	if u.helpFirstUse {
		helpTitle = "First use — jump into WIRE"
	}
	c.text(fontBold, 19, helpTitle, x+20, y+48, pal.Text, 1)
	// Close chip.
	closeR := rect{x + cardW - 82, y + 22, 62, 28}
	chov := u.hoveredHit(actHelpClose, "", 0)
	bg := hex("#12203a")
	if chov {
		bg = pal.CardHover
	}
	c.roundRect(closeR.X, closeR.Y, closeR.W, closeR.H, 7, bg, 1)
	c.roundRectStroke(closeR.X, closeR.Y, closeR.W, closeR.H, 7, 1.1, pal.Border, 1)
	cw := u.fonts.measure(fontBold, 11, "Close")
	c.text(fontBold, 11, "Close", closeR.X+(closeR.W-float64(cw))/2, closeR.Y+18.5, pal.Text, 1)
	c.fillRect(x+20, y+64, cardW-40, 1, pal.Border, 1)

	type block struct {
		heading string
		col     color.NRGBA
		lines   []string
	}
	blocks := []block{
		{"NAVIGATE & INSPECT", pal.Accent, []string{
			"Click any object, neighbour, breadcrumb or toolbar chip — click again to deselect; right-click an object for actions (center, walk, isolate, Linked, export view).",
			"Hover any card, chip, button, slider, attribute, breadcrumb segment or status line for a tooltip.",
			"u / d   walk upstream / downstream. One neighbour jumps directly; several open a chooser (↑↓ + Enter).",
			"Backspace / ‹ Back   history.   /   search: type to highlight; multiple matches open a dropdown (↑↓/PgUp PgDn, Enter or click selects one; Esc clears).",
			"Drag or wheel-scroll the canvas to pan. Ctrl+wheel zooms at the pointer; + / − zoom, 0 or Fit = whole-map overview.",
			"Drag Spacing to tighten/spread (0.40×–2.50× base, default 1.60×; dense tiers auto-expand); [ / ] step, \\ resets.",
			"f cycle flow lens (All → Data → Info)   ·   i toggle isolation (Off ↔ last stop)   ·   l Linked selector   ·   a aliases   ·   r rescan   ·   e export   ·   h history   ·   ? help   ·   q quit.",
			"s open the subsystem zoom tree (/sys-modeled /sys/bus, /sys/class, /sys/block, /sys/fs, /sys/firmware, /sys/module, /dev). ↑↓ move, ←→ expand/collapse, Enter zooms, Esc/click the pill exits.",
		}},
		{"UPSTREAM  ←  where it comes from", pal.Accent, []string{
			"Hardware and physical ports, backing disks/partitions/members, lower interfaces, module dependencies,",
			"audio devices, parent mounts and the names / aliases that refer to the selected object.",
		}},
		{"DOWNSTREAM  →  what it feeds or resolves to", pal.Success, []string{
			"Filesystems, mounts, swap, upper network devices (VLAN → bridge/bond → addresses/routes), audio streams,",
			"kernel devices a module drives, and the target an alias resolves to.",
		}},
		{"EDGES & GROUPS", pal.InfoEdge, []string{
			"Solid lines = data / logical flows.   Dashed pink lines = informational alias flows (alias → target).",
			"HW = PCI/USB/DRM/input/chardevs · Boot = BIOS/UEFI, system/board/chassis, EFI entries, GRUB/systemd-boot, kernels.",
			"Storage = disks, partitions, LVM, DM, MD · Net = interfaces, IPs, routes · TTY = serial, consoles, PTYs.",
			"FS = filesystems, mounts, swaps · Audio = ALSA, PipeWire, PulseAudio, JACK · Services = systemd units · Procs = running processes (PID tree, service links) · Mods = driver modules (PCI→MOD→ALSA) · Pkgs = installed OS packages (dpkg/rpm/apk/pacman) · Aliases = names (only visible targets, or all in Aliases-only view).",
		}},
		{"TIPS", pal.Warning, []string{
			"Drag the inspector ISOLATION slider: Off → Related (full closure) → Direct (direct links) → Deps (backing data chain: filesystem, devices, buses, modules — module links stay logical→driver→hardware even in MOD→HW; no parent mounts, submounts or aliases) → Only selected. i toggles Off ↔ last stop; Esc turns isolation off. Group chips pause while isolated.",
			"l / 'Linked' keeps the selected object and ALL relevant objects visible even when group chips are off. It is additive to isolation: Direct + Linked shows the full closure, ignoring group chips.",
			"Example: isolate a mount at Deps to see only the devices it depends on, the PCI/USB ports they connect through, and the modules/drivers — not the parent mount or submounts.",
			"Git history: start with --git DIR (omit --commit to open the searchable commit picker). Type to filter commits by hash/date/author/subject; ↑↓/PgUp/PgDn move, Enter or click loads a snapshot, Esc closes; h reopens the picker, History button when a repo is loaded, and Reload re-reads the current commit. Ctrl+B sets a diff base, Ctrl+D (or D in normal mode) opens the scrollable snapshot diff overlay; Esc/D closes it.",
			"Extra data: snapshots created with --extra-commands store command outputs (text, Markdown, JSON, YAML, TOML). Click the Data header button or press x to open the viewer; ↑↓ chooses an output, t or the format chips switches the view format, PgUp/PgDn/wheel scrolls content, Esc closes.",
			"Boot & BIOS: select BIOS/System or the Boot group chip to explore firmware, EFI entries, GRUB/systemd-boot and kernels. dmidecode needs sudo/root for full SMBIOS details; the Boot nodes flag limited access.",
			"Driver modules sit between physical hardware and logical device nodes: PCI → snd_hda_intel → ALSA card, USB → usb_storage → sd_mod → disk. The toolbar HW→MOD button, m key or --flip-module-chain flips this to logical → driver → hardware.",
			"Select / (root mount) and press d to follow storage downstream, or u to climb back to the physical port.",
			"Journal / syslog: select a systemd service or socket and press J (or the Journal header button) to open its journalctl output, or S (Syslog button) to scan syslog for relevant lines in a scrollable pager (↑↓/PgUp/PgDn/Home/End, Esc closes; J/S switch source).",
			"View selector: click the Views header button or press v to jump to a single group view (Storage, Net, HW, Sockets, FDs, Services, Procs, Virt, ...) or All; use ↑↓/j/k, Home/End, PgUp/PgDn, Enter, and Esc/v.",
			"Dynamic node budget: large views automatically show a fair 120-object slice (selected, search matches and direct neighbours first). Press n or click +120 on the canvas banner to expand, N (or All) to show everything, and N/Auto to restore the automatic limit.",
			"OS packages: enable the Packages chip/view or --sections packages to list installed dpkg/opkg, rpm, apk and pacman packages (name, version, arch, manager, installed size, description, maintainer/source).",
			"Open file descriptors: process, service, scope and container inspectors list open file descriptors (regular files, directories, devices); click a row (or use TUI detail click) to explore its size, location, mountpoint, filesystem and backing device and their upstream dependencies.",
			"Clickable attributes: attribute values that reference another object (parent PID, systemd unit, device/path/mountpoint, module, target, unit lists, ...) are highlighted and clickable in the GUI/Web/TUI info panes to jump to that object.",
			"Field filters: right-click an attribute row and choose Whitelist or Blacklist; whitelist shows only objects whose field equals that value, blacklist hides matching objects. The Filters header button or F opens the filter editor (toggle mode, remove, clear all).",
			"Click an alias (ID tile) and press d to resolve it; press u on a disk to see every name that refers to it.",
			"Export (e) writes the full graph and Export view / Shift+E writes only visible objects as wire-view.* into ./wire-export/.",
		}},
	}
	if u.helpFirstUse {
		blocks = append([]block{{
			"FIRST USE — NEW WAYS TO EXPLORE", pal.Warning, []string{
				"Views (button or v): open the view selector and jump straight to one group view/system (Storage, Net, Audio, Sockets, FDs, Packages, Services, Procs, Virt, ...) or All with object counts; ↑↓/j/k, PgUp/PgDn, Home/End, Enter, Esc/v.",
				"Filters (button or F): right-click any inspector attribute row (or TUI list row) → Whitelist field = value (show only matches) or Blacklist field = value (hide matches). Filter editor toggles whitelist/blacklist, removes rows and has Clear all.",
				"Clickable inspector: attributes that reference another object (Parent PID, Systemd unit, device/path/mount/module) jump to it; OPEN FILE DESCRIPTORS rows are clickable too; right-click objects for actions.",
				"More shortcuts: / search · f flow lens · i isolate · l Linked · s subsystem tree · m driver priority · n/N expand or toggle the node limit · J journal · S syslog · x extra data · h history · D diff · r rescan · e/E export · ? this help · q quit.",
				"New views/enrichment: Sockets, FDs and Packages tabs, Virt (libvirt VMs + Docker/Podman/Incus/LXD/LXC), systemd sockets/timers/etc, dpkg/rpm/apk/pacman package inventory, mount disk+inode usage, and hidden-module bridges when Modules is off.",
			},
		}}, blocks...)
	}
	curY := y + 86
	maxY := y + cardH - 18
	for _, b := range blocks {
		if curY+24 > maxY {
			break
		}
		c.text(fontBold, 11, b.heading, x+22, curY, b.col, 1)
		curY += 19
		for _, ln := range b.lines {
			for _, wl := range u.fonts.wrap(fontRegular, 11, ln, int(cardW-48)) {
				if curY+15 > maxY {
					break
				}
				c.text(fontRegular, 11, wl, x+28, curY, pal.Text, 0.94)
				curY += 16
			}
			curY += 2
		}
		curY += 8
	}
	// Any click closes the overlay (close button included).
	u.addHit(rect{0, 0, W, H}, actHelpClose, "", 0)
}
