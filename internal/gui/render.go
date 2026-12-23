package gui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sort"
	"strings"

	"wire/internal/layout"
	"wire/internal/model"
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
	u.drawInspector(c)
	u.drawToolbar(c)
	u.drawHeader(c)
	u.drawFooter(c)
	if u.helpOpen {
		u.drawHelp(c)
	}
	return img
}

func (u *UI) addHit(r rect, a action, arg string, idx int) {
	u.hits = append(u.hits, hitRegion{r: r, action: a, arg: arg, idx: idx})
}

func (u *UI) hoveredHit(a action, arg string, idx int) bool {
	return u.hoverKey == fmt.Sprintf("%d|%s|%d", a, arg, idx)
}

// ---- canvas ----

func (u *UI) drawCanvas(c *canvas) {
	cr := u.canvasRect()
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
	if u.lay == nil || u.lay.Visible == 0 || len(u.lay.Pos) == 0 {
		u.drawCanvasEmpty(c, cr)
		return
	}
	sel := u.g.Node(u.selected)
	selectedNeighbors := map[string]bool{}
	if sel != nil {
		for _, nb := range u.g.Upstream(sel.ID, u.flow) {
			selectedNeighbors[nb.Node.ID] = true
		}
		for _, nb := range u.g.Downstream(sel.ID, u.flow) {
			selectedNeighbors[nb.Node.ID] = true
		}
	}
	// Edges: normal first, highlighted on top.
	type edgeDraw struct {
		e              *model.Edge
		p0, p1, p2, p3 pt
		hot            bool
		hover          bool
	}
	var normal, hot []edgeDraw
	visibleHit := func(id string) (rect, bool) {
		p, ok := u.lay.Pos[id]
		if !ok {
			return rect{}, false
		}
		x, y := u.toScreen(p)
		return rect{x, y, layout.NodeW * u.view.scale, layout.NodeH * u.view.scale}, true
	}
	for _, e := range u.g.Edges {
		if !model.FlowMatch(e, u.flow) {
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
		ed := edgeDraw{e: e, p0: p0, p1: p1, p2: p2, p3: p3}
		ed.hot = sel != nil && (e.From == sel.ID || e.To == sel.ID)
		ed.hover = u.hovered != "" && (e.From == u.hovered || e.To == u.hovered)
		if ed.hot || (ed.hover && sel == nil) {
			hot = append(hot, ed)
		} else {
			normal = append(normal, ed)
		}
	}
	for _, ed := range normal {
		u.drawEdge(c, ed.e, ed.p0, ed.p1, ed.p2, ed.p3, false, ed.hover, false)
	}
	for _, ed := range hot {
		// When many edges are highlighted at once (for example all aliases of a
		// selected device), repeated informational labels become visual noise;
		// the dashed pink curves already identify alias edges.
		showLabel := !(len(hot) > 5 && ed.e.Class == model.ClassInfo)
		u.drawEdge(c, ed.e, ed.p0, ed.p1, ed.p2, ed.p3, ed.hot, ed.hover, showLabel)
	}
	// Nodes: non-neighbours, neighbours, selected, hovered last.
	var order []*model.Node
	for _, n := range u.g.Nodes {
		if _, ok := u.lay.Pos[n.ID]; !ok {
			continue
		}
		order = append(order, n)
	}
	sort.SliceStable(order, func(i, j int) bool {
		pi := nodeLayer(order[i], sel, selectedNeighbors, u.hovered)
		pj := nodeLayer(order[j], sel, selectedNeighbors, u.hovered)
		if pi != pj {
			return pi < pj
		}
		return order[i].Rank < order[j].Rank
	})
	for _, n := range order {
		if n.ID == u.hovered {
			continue
		}
		u.drawNode(c, n, cr, sel, selectedNeighbors)
	}
	if hn := u.g.Node(u.hovered); hn != nil && u.isVisible(hn) {
		u.drawNode(c, hn, cr, sel, selectedNeighbors)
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

func (u *UI) drawNode(c *canvas, n *model.Node, cr rect, sel *model.Node, neighbors map[string]bool) {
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

	showText := r.W >= 78 && r.H >= 22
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
	if hr, ok := r.inset(-1.5, -1.5).intersect(cr); ok {
		u.addHit(hr, actSelect, n.ID, 0)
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
	if u.isolate {
		// In isolate mode the breadcrumb would point at hidden objects; show a
		// clear isolated-view badge instead (clicking it toggles isolation off).
		n := u.g.Node(u.selected)
		if n == nil {
			return
		}
		const px = 10
		title := "Isolated view · "
		if u.linked {
			title = "Isolated + Linked · "
		}
		label := u.fonts.fit(fontBold, px, title+n.Label, int(cr.W-300))
		cnt := u.isolatedScopeCount()
		sub := fmt.Sprintf("%d %s object%s · %s flow · click to exit", cnt, u.isolatedScopeLabel(), plural(cnt), u.flow)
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
		u.addHit(rect{x, y, w, h}, actIsolate, "", 0)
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
		w     float64
		en    bool
	}
	btns := []btn{
		{"×", actClose, 32, true},
		{"?", actHelp, 32, true},
		{"Export", actExport, 64, true},
		{"Reload", actReload, 64, true},
		{"‹ Back", actBack, 62, len(u.history) > 0},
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
			u.addHit(rect{bx, by, b.w, 30}, b.act, "", 0)
		}
	}
	// Left info block.
	infoX := 308.0
	infoMax := visX[0] - 16 - infoX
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
	}
}

func (u *UI) drawToolbar(c *canvas) {
	W := float64(u.width)
	ty := headerH
	c.fillRect(0, ty, W, toolbarH, pal.BgBar, 1)
	c.fillRect(0, ty+toolbarH-1, W, 1, pal.Border, 1)

	x := 14.0
	y := ty + 10
	h := 26.0
	// Group chips: All + compact group labels.
	chipDefs := []struct {
		label string
		group string
	}{
		{"All", "*"},
		{"Linked", "@linked"},
		{"Isolate", "@isolate"},
		{"HW", model.GroupHardware},
		{"Storage", model.GroupStorage},
		{"Net", model.GroupNetwork},
		{"TTY", model.GroupTTY},
		{"FS", model.GroupFilesystem},
		{"Audio", model.GroupAudio},
		{"Mods", model.GroupModules},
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
		if cd.group == "@isolate" {
			dot = 13
		}
		cw := tw + 20 + dot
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
		case "@isolate":
			active = u.isolate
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
		case "@isolate":
			hov = u.hoveredHit(actIsolate, "", 0)
			act = actIsolate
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
			if cd.group != "*" && cd.group != "@linked" && cd.group != "@isolate" {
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
		ix := x + 10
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
		case "@isolate":
			// Small target glyph: outer ring, cut-out, centre dot.
			lc := pal.Accent
			if active {
				lc = pal.White
			}
			c.circle(ix+6, y+h/2, 4.2, lc, 0.95)
			c.circle(ix+6, y+h/2, 2.7, bg, 1)
			c.circle(ix+6, y+h/2, 1.4, lc, 1)
			ix += 13
		default:
			c.circle(ix+3, y+h/2, 3.0, groupColor(cd.group), 1)
			ix += 10
		}
		c.text(fontBold, chipPx, cd.label, ix, y+17.3, tc, 1)
		u.addHit(rect{x, y, cw, h}, act, arg, 0)
		x += cw + 6
	}
	// Separator.
	x += 2
	c.fillRect(x, y+4, 1, h-8, pal.BorderStrong, 0.8)
	x += 11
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
		ws[i] = float64(u.fonts.measure(fontBold, flowPx, s.label)) + 20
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
				cur := u.searchIdx
				if cur > len(u.searchMatches) {
					cur = len(u.searchMatches)
				}
				if cur > 0 && !u.searchFocused {
					cnt = fmt.Sprintf("%d/%d", cur, len(u.searchMatches))
				} else {
					cnt = fmt.Sprintf("%d match%s", len(u.searchMatches), plural(len(u.searchMatches)))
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
		u.addHit(rect{searchX, y, searchW, sh}, actSearchFocus, "", 0)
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
		hints:    "click object · u/d walk · i isolate · l linked · scroll zoom · drag pan · ? help",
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
	status = u.fonts.fit(fontRegular, 11, status, maxW-14)
	c.text(fontRegular, 11, status, 26, fg.baseline, col, 1)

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
	inspNote
	inspDivider
)

type inspItem struct {
	typ    inspKind
	key    string
	value  string
	lines  []string
	note   string
	nodeID string
	node   *model.Node
	edge   *model.Edge
	down   bool
	height float64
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
	upN := len(u.g.Upstream(n.ID, u.flow))
	downN := len(u.g.Downstream(n.ID, u.flow))
	btnGap := 8.0
	btnW := (w - btnGap) / 2
	btnH := 34.0
	btnY := curY
	u.flowButton(c, rect{x0, btnY, btnW, btnH}, "▲ Upstream", upN, actUp, true)
	u.flowButton(c, rect{x0 + btnW + btnGap, btnY, btnW, btnH}, "▼ Downstream", downN, actDown, false)
	isoY := btnY + btnH + 8
	isoH := 30.0
	u.isolateButton(c, rect{x0, isoY, w, isoH})
	curY = isoY + isoH + 8
	// Flow note.
	note := "flow lens: " + u.flow + "  ·  click a flow row or use u / d to walk"
	if u.isolate && u.linked {
		cnt := u.isolatedScopeCount()
		note = fmt.Sprintf("flow lens: %s  ·  isolate + linked: only %d relevant object%s (chips paused)", u.flow, cnt, plural(cnt))
	} else if u.isolate {
		note = "flow lens: " + u.flow + "  ·  isolated to direct links (group chips paused)"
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
			ky := top + 12
			c.text(fontBold, 10, strings.ToUpper(it.key), x0, ky, hex("#7dd3fc"), 0.95)
			vy := top + 28
			for _, ln := range it.lines {
				if vy < scrollTop+viewH+2 {
					c.text(fontRegular, 11, ln, x0, vy, pal.Text, 1)
				}
				vy += 15.5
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
			u.addHit(hr, actJump, it.nodeID, 0)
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

func (u *UI) isolateButton(c *canvas, r rect) {
	hov := u.hoveredHit(actIsolate, "", 0)
	active := u.isolate
	cnt := u.isolateLinkedCount()
	unit := "linked"
	if u.linked {
		// With Linked enabled, Isolate expands from direct links to the full
		// relevant closure.
		cnt = u.relevantCount()
		unit = "relevant"
	}
	bg := hex("#12203a")
	bd := hex("#2b4166")
	tc := pal.Text
	if active {
		bg = mix(pal.BgPanel, pal.Accent, 0.30)
		bd = pal.Accent
		tc = pal.White
	}
	if hov {
		if active {
			bg = mix(pal.BgPanel, pal.Accent, 0.44)
		} else {
			bg = pal.CardHover
		}
		bd = pal.Accent
		tc = pal.White
	}
	c.roundRect(r.X, r.Y, r.W, r.H, 8, bg, 1)
	c.roundRectStroke(r.X, r.Y, r.W, r.H, 8, 1.2, bd, 1)
	label := "◎  Isolate"
	if active {
		label = "◉  Isolate"
	}
	badge := fmt.Sprintf("%d %s", cnt, unit)
	if active {
		badge = "ON · " + badge
	}
	bw := math.Max(34, float64(u.fonts.measure(fontBold, 9, badge))+14)
	br := rect{r.X + r.W - bw - 6, r.Y + 5, bw, 20}
	badgeBg := hex("#0c162a")
	badgeCol := pal.TextMuted
	if active {
		badgeCol = pal.Accent
	}
	c.roundRect(br.X, br.Y, br.W, br.H, 6, badgeBg, 1)
	btw := u.fonts.measure(fontBold, 9, badge)
	c.text(fontBold, 9, badge, br.X+(br.W-float64(btw))/2, br.Y+13.6, badgeCol, 1)
	lw := int(r.W - bw - 26)
	c.text(fontBold, 12, u.fonts.fit(fontBold, 12, label, lw), r.X+11, r.Y+r.H/2+4, tc, 1)
	u.addHit(r, actIsolate, "", 0)
}

func (u *UI) buildInspectorItems(n *model.Node, w int) []inspItem {
	var items []inspItem
	// Attributes.
	for _, k := range n.SortedAttrKeys() {
		v := n.Attrs[k]
		if v == "" {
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
		items = append(items, inspItem{typ: inspAttr, key: model.AttrDisplayName(k), lines: lines, height: h})
	}
	// Upstream.
	up := u.g.Upstream(n.ID, u.flow)
	items = append(items, inspItem{typ: inspDivider, height: 10})
	items = append(items, inspItem{typ: inspHeading, key: fmt.Sprintf("▲ UPSTREAM (%d)", len(up)), note: "backing · parents · names", height: 32})
	if len(up) == 0 {
		items = append(items, inspItem{typ: inspNote, key: "No upstream neighbours in " + u.flow + " flow.", height: 26})
	}
	for _, nb := range up {
		items = append(items, inspItem{typ: inspNeighbor, node: nb.Node, nodeID: nb.Node.ID, edge: nb.Edge, down: false, height: 40})
	}
	// Downstream.
	down := u.g.Downstream(n.ID, u.flow)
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

// ---- help overlay ----

func (u *UI) drawHelp(c *canvas) {
	W, H := float64(u.width), float64(u.height)
	c.fillRect(0, 0, W, H, hex("#030712"), 0.62)
	cardW := math.Min(800, W-80)
	cardH := math.Min(620, H-70)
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
	c.text(fontBold, 19, "Help & the WIRE flow model", x+20, y+48, pal.Text, 1)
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
			"Click any object, neighbour row, breadcrumb segment or toolbar chip — every object is clickable.",
			"u / d   walk upstream / downstream. One neighbour jumps directly; several open a chooser (↑↓ + Enter).",
			"Backspace / ‹ Back   history.   /   search: type to highlight, Enter jumps to the next match.",
			"Drag the canvas to pan. Scroll to zoom at the pointer. + / − zoom, 0 or Fit = whole-map overview.",
			"Drag the footer Spacing slider to tighten or spread the map (0.40×–2.50×, default 1.60×); [ / ] step it, backslash resets to 1.60×.",
			"f cycle flow lens (All → Data → Info)   ·   i Isolate (only linked; +l = full relevant closure)   ·   l Linked selector   ·   a aliases   ·   r rescan   ·   e export   ·   ? help   ·   q quit.",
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
			"HW = PCI/USB/DRM/input/chardevs · Storage = disks, partitions, LVM, DM, MD · Net = interfaces, IPs, routes.",
			"TTY = serial ports, consoles, PTYs · FS = all filesystems, mounts, swaps · Audio = ALSA, PipeWire, PulseAudio, JACK.",
			"Mods = kernel modules plus the devices they provide to · Aliases = every name mapping to an object.",
		}},
		{"TIPS", pal.Warning, []string{
			"i, the Isolate toolbar chip or the inspector 'Isolate' button shows ONLY the selected object and its linked objects. l or the 'Linked' chip keeps the selected object and ALL objects relevant to it (its full upstream + downstream closure) visible even when their group chips are off — unrelated disabled groups stay hidden. They combine: Isolate + Linked shows ONLY the full relevant closure, ignoring group chips. i, l and Esc toggle these modes.",
			"Select / (root mount) and press d to follow storage downstream, or u to climb back to the physical port.",
			"Click an alias (ID tile) and press d to resolve it; press u on a disk to see every name that refers to it.",
			"Export writes text, JSON (Graphviz/Mermaid) DOT and Mermaid files into ./wire-export.",
		}},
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
