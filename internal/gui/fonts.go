package gui

import (
	"embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

//go:embed assets/fonts/DejaVuSans.ttf assets/fonts/DejaVuSans-Bold.ttf assets/fonts/DejaVuSansMono.ttf
var fontFS embed.FS

type fontKind int

const (
	fontRegular fontKind = iota
	fontBold
	fontMono
)

type fontKey struct {
	kind fontKind
	px   int
}

type typefaces struct {
	regular *opentype.Font
	bold    *opentype.Font
	mono    *opentype.Font
	mu      sync.Mutex
	cache   map[fontKey]font.Face
	widths  map[widthKey]int
}

type widthKey struct {
	kind fontKind
	px   int
	s    string
}

var (
	fontsOnce sync.Once
	fontsInst *typefaces
	fontsErr  error
)

func getFonts() (*typefaces, error) {
	fontsOnce.Do(func() {
		load := func(name string) (*opentype.Font, error) {
			b, err := fontFS.ReadFile("assets/fonts/" + name)
			if err != nil {
				return nil, err
			}
			return opentype.Parse(b)
		}
		reg, err := load("DejaVuSans.ttf")
		if err != nil {
			fontsErr = err
			return
		}
		bold, err := load("DejaVuSans-Bold.ttf")
		if err != nil {
			fontsErr = err
			return
		}
		mono, err := load("DejaVuSansMono.ttf")
		if err != nil {
			fontsErr = err
			return
		}
		fontsInst = &typefaces{
			regular: reg, bold: bold, mono: mono,
			cache:  map[fontKey]font.Face{},
			widths: map[widthKey]int{},
		}
	})
	return fontsInst, fontsErr
}

func (t *typefaces) src(kind fontKind) *opentype.Font {
	switch kind {
	case fontBold:
		return t.bold
	case fontMono:
		return t.mono
	}
	return t.regular
}

func (t *typefaces) face(kind fontKind, px int) font.Face {
	if px < 6 {
		px = 6
	}
	k := fontKey{kind, px}
	t.mu.Lock()
	defer t.mu.Unlock()
	if f, ok := t.cache[k]; ok {
		return f
	}
	// Size is in points at 72 DPI, so 1pt == 1px.
	f, err := opentype.NewFace(t.src(kind), &opentype.FaceOptions{
		Size: float64(px), DPI: 72, Hinting: font.HintingFull,
	})
	if err != nil {
		// Fall back to a tiny face rather than failing rendering.
		f, _ = opentype.NewFace(t.src(fontRegular), &opentype.FaceOptions{Size: 10, DPI: 72})
	}
	t.cache[k] = f
	return f
}

// measure returns the advance width in pixels (unscaled logical pixels).
func (t *typefaces) measure(kind fontKind, px int, s string) int {
	if s == "" {
		return 0
	}
	k := widthKey{kind, px, s}
	t.mu.Lock()
	if w, ok := t.widths[k]; ok {
		t.mu.Unlock()
		return w
	}
	t.mu.Unlock()
	f := t.face(kind, px)
	w := font.MeasureString(f, s).Ceil()
	t.mu.Lock()
	if len(t.widths) > 20000 {
		t.widths = map[widthKey]int{}
	}
	t.widths[k] = w
	t.mu.Unlock()
	return w
}

// fit truncates s with an ellipsis so it fits within maxW logical pixels.
func (t *typefaces) fit(kind fontKind, px int, s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	if t.measure(kind, px, s) <= maxW {
		return s
	}
	r := []rune(s)
	ell := "…"
	if maxW < t.measure(kind, px, ell) {
		return ""
	}
	lo, hi := 0, len(r)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if t.measure(kind, px, string(r[:mid])+ell) <= maxW {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return string(r[:lo]) + ell
}

// wrap breaks plain text into lines no wider than maxW logical pixels.
func (t *typefaces) wrap(kind fontKind, px int, s string, maxW int) []string {
	if maxW < 10 {
		maxW = 10
	}
	var out []string
	for _, para := range splitLines(s) {
		if para == "" {
			out = append(out, "")
			continue
		}
		words := splitWords(para)
		cur := ""
		for _, w := range words {
			try := w
			if cur != "" {
				try = cur + " " + w
			}
			if t.measure(kind, px, try) <= maxW {
				cur = try
				continue
			}
			if cur != "" {
				out = append(out, cur)
				cur = ""
			}
			// Hard-break long tokens.
			for t.measure(kind, px, w) > maxW {
				lo, hi := 1, len([]rune(w))
				best := 1
				r := []rune(w)
				for lo <= hi {
					mid := (lo + hi) / 2
					if mid <= len(r) && t.measure(kind, px, string(r[:mid])) <= maxW {
						best = mid
						lo = mid + 1
					} else {
						hi = mid - 1
					}
				}
				rr := []rune(w)
				if best >= len(rr) {
					break
				}
				out = append(out, string(rr[:best]))
				w = string(rr[best:])
			}
			cur = w
		}
		if cur != "" {
			out = append(out, cur)
		}
	}
	if len(out) == 0 {
		out = []string{""}
	}
	return out
}

func splitLines(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == '\n' {
			out = append(out, cur)
			cur = ""
			continue
		}
		if r == '\r' {
			continue
		}
		cur += string(r)
	}
	out = append(out, cur)
	return out
}

func splitWords(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == ' ' || r == '\t' {
			if cur != "" {
				out = append(out, cur)
				cur = ""
			}
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

// Keep sfnt imported for potential future features (font metrics validation).
var _ = sfnt.NameID(0)

// ---- software 2D drawing on *image.RGBA ----

type canvas struct {
	img  *image.RGBA
	font *typefaces
	// scale maps logical pixels to device pixels.
	scale float64
}

func newCanvas(img *image.RGBA, f *typefaces, scale float64) *canvas {
	return &canvas{img: img, font: f, scale: scale}
}

func (c *canvas) px(v float64) int { return int(math.Round(v * c.scale)) }

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func (c *canvas) blend(x, y int, col color.NRGBA, alpha float64) {
	if alpha <= 0 {
		return
	}
	a := alpha * float64(col.A) / 255.0
	c.blendAlpha(x, y, col, a)
}

// blendAlpha blends col using an already-normalised alpha (coverage ×
// alpha × col.A/255). Bounds are checked against the image rectangle directly
// to keep anti-aliased line fills cheap.
func (c *canvas) blendAlpha(x, y int, col color.NRGBA, a float64) {
	if a <= 0 {
		return
	}
	b := c.img.Rect
	if x < b.Min.X || y < b.Min.Y || x >= b.Max.X || y >= b.Max.Y {
		return
	}
	if a > 1 {
		a = 1
	}
	i := (y-b.Min.Y)*c.img.Stride + (x-b.Min.X)*4
	p := c.img.Pix
	inv := 1 - a
	p[i+0] = uint8(float64(col.R)*a + float64(p[i+0])*inv + 0.5)
	p[i+1] = uint8(float64(col.G)*a + float64(p[i+1])*inv + 0.5)
	p[i+2] = uint8(float64(col.B)*a + float64(p[i+2])*inv + 0.5)
	p[i+3] = 255
}

func (c *canvas) fillRect(x, y, w, h float64, col color.NRGBA, alpha float64) {
	x0, y0 := c.px(x), c.px(y)
	x1, y1 := c.px(x+w), c.px(y+h)
	b := c.img.Bounds()
	if x0 < b.Min.X {
		x0 = b.Min.X
	}
	if y0 < b.Min.Y {
		y0 = b.Min.Y
	}
	if x1 > b.Max.X {
		x1 = b.Max.X
	}
	if y1 > b.Max.Y {
		y1 = b.Max.Y
	}
	for yy := y0; yy < y1; yy++ {
		for xx := x0; xx < x1; xx++ {
			c.blend(xx, yy, col, alpha)
		}
	}
}

// roundRect draws an anti-aliased filled rounded rectangle.
func (c *canvas) roundRect(x, y, w, h, r float64, col color.NRGBA, alpha float64) {
	if w <= 0 || h <= 0 {
		return
	}
	x *= c.scale
	y *= c.scale
	w *= c.scale
	h *= c.scale
	r *= c.scale
	if r > w/2 {
		r = w / 2
	}
	if r > h/2 {
		r = h / 2
	}
	cx, cy := x+w/2, y+h/2
	hx, hy := w/2-r, h/2-r
	x0, y0 := int(math.Floor(x-1)), int(math.Floor(y-1))
	x1, y1 := int(math.Ceil(x+w+1)), int(math.Ceil(y+h+1))
	for yy := y0; yy <= y1; yy++ {
		py := float64(yy) + 0.5 - cy
		for xx := x0; xx <= x1; xx++ {
			px := float64(xx) + 0.5 - cx
			qx := math.Abs(px) - hx
			qy := math.Abs(py) - hy
			ox, oy := math.Max(qx, 0), math.Max(qy, 0)
			d := math.Hypot(ox, oy) + math.Min(math.Max(qx, qy), 0) - r
			if d < 1 {
				c.blend(xx, yy, col, alpha*clamp01(0.5-d))
			}
		}
	}
}

// roundRectStroke draws a rounded outline of the given width.
func (c *canvas) roundRectStroke(x, y, w, h, r, sw float64, col color.NRGBA, alpha float64) {
	if w <= 0 || h <= 0 {
		return
	}
	x *= c.scale
	y *= c.scale
	w *= c.scale
	h *= c.scale
	r *= c.scale
	sw *= c.scale
	if r > w/2 {
		r = w / 2
	}
	if r > h/2 {
		r = h / 2
	}
	cx, cy := x+w/2, y+h/2
	hx, hy := w/2-r, h/2-r
	x0, y0 := int(math.Floor(x-sw-1)), int(math.Floor(y-sw-1))
	x1, y1 := int(math.Ceil(x+w+sw+1)), int(math.Ceil(y+h+sw+1))
	for yy := y0; yy <= y1; yy++ {
		py := float64(yy) + 0.5 - cy
		for xx := x0; xx <= x1; xx++ {
			px := float64(xx) + 0.5 - cx
			qx := math.Abs(px) - hx
			qy := math.Abs(py) - hy
			ox, oy := math.Max(qx, 0), math.Max(qy, 0)
			d := math.Hypot(ox, oy) + math.Min(math.Max(qx, qy), 0) - r
			// Inside the outer edge (d<0) and within sw of the boundary.
			cov := clamp01(0.5-d) * clamp01(0.5+d+sw)
			if cov > 0 {
				c.blend(xx, yy, col, alpha*cov)
			}
		}
	}
}

func (c *canvas) circle(cx, cy, r float64, col color.NRGBA, alpha float64) {
	cx *= c.scale
	cy *= c.scale
	r *= c.scale
	x0, y0 := int(math.Floor(cx-r-1)), int(math.Floor(cy-r-1))
	x1, y1 := int(math.Ceil(cx+r+1)), int(math.Ceil(cy+r+1))
	for yy := y0; yy <= y1; yy++ {
		for xx := x0; xx <= x1; xx++ {
			d := math.Hypot(float64(xx)+0.5-cx, float64(yy)+0.5-cy) - r
			if d < 1 {
				c.blend(xx, yy, col, alpha*clamp01(0.5-d))
			}
		}
	}
}

func distSeg(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return math.Hypot(px-ax, py-ay)
	}
	t := ((px-ax)*dx + (py-ay)*dy) / l2
	t = clamp01(t)
	return math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
}

// line draws an anti-aliased thick line. lineSeg walks only the narrow band
// around the segment, so no fixed-length subdivision is needed.
func (c *canvas) line(x0, y0, x1, y1, width float64, col color.NRGBA, alpha float64) {
	// Logical -> device.
	x0 *= c.scale
	y0 *= c.scale
	x1 *= c.scale
	y1 *= c.scale
	w := width * c.scale
	c.lineSeg(x0, y0, x1, y1, w, col, alpha)
}

// lineSeg rasterises a short anti-aliased thick segment. It walks only the
// thin band around the segment (rather than the full bounding rectangle) and
// uses the perpendicular-distance formula along the major axis, avoiding a
// sqrt/projection per pixel. This is the hottest path when drawing hundreds of
// graph edges and makes interaction substantially more responsive.
func (c *canvas) lineSeg(ax, ay, bx, by, w float64, col color.NRGBA, alpha float64) {
	coverR := w/2 + 0.5
	if coverR <= 0 || alpha <= 0 {
		return
	}
	baseA := alpha * float64(col.A) / 255.0
	if baseA <= 0 {
		return
	}
	dx, dy := bx-ax, by-ay
	absDX, absDY := math.Abs(dx), math.Abs(dy)
	length := math.Hypot(dx, dy)

	// Point/very short segment: square cap around (ax, ay).
	if length < 1e-9 {
		x0 := int(math.Floor(ax - coverR))
		x1 := int(math.Ceil(ax + coverR))
		y0 := int(math.Floor(ay - coverR))
		y1 := int(math.Ceil(ay + coverR))
		for yy := y0; yy <= y1; yy++ {
			py := float64(yy) + 0.5 - ay
			for xx := x0; xx <= x1; xx++ {
				px := float64(xx) + 0.5 - ax
				d := math.Sqrt(px*px + py*py)
				if d < coverR {
					c.blendAlpha(xx, yy, col, baseA*(coverR-d))
				}
			}
		}
		return
	}

	if absDX >= absDY {
		// X-major: for each pixel column, y is within coverR*len/|dx| of
		// the segment's line (exact perpendicular distance * |dx|/len).
		scaleY := absDX / length // d = |py-yc| * scaleY
		lim := coverR / scaleY
		minX, maxX := ax, bx
		if minX > maxX {
			minX, maxX = maxX, minX
		}
		leftX, leftY, rightX, rightY := ax, ay, bx, by
		if ax > bx {
			leftX, leftY, rightX, rightY = bx, by, ax, ay
		}
		x0 := int(math.Floor(minX - coverR))
		x1 := int(math.Ceil(maxX + coverR))
		for xx := x0; xx <= x1; xx++ {
			px := float64(xx) + 0.5
			if px < minX {
				// Left endpoint cap.
				ey0 := int(math.Floor(leftY - coverR))
				ey1 := int(math.Ceil(leftY + coverR))
				ox := px - leftX
				for yy := ey0; yy <= ey1; yy++ {
					oy := float64(yy) + 0.5 - leftY
					d := math.Sqrt(ox*ox + oy*oy)
					if d < coverR {
						c.blendAlpha(xx, yy, col, baseA*(coverR-d))
					}
				}
				continue
			}
			if px > maxX {
				// Right endpoint cap.
				ey0 := int(math.Floor(rightY - coverR))
				ey1 := int(math.Ceil(rightY + coverR))
				ox := px - rightX
				for yy := ey0; yy <= ey1; yy++ {
					oy := float64(yy) + 0.5 - rightY
					d := math.Sqrt(ox*ox + oy*oy)
					if d < coverR {
						c.blendAlpha(xx, yy, col, baseA*(coverR-d))
					}
				}
				continue
			}
			yc := ay + (px-ax)*dy/dx
			y0 := int(math.Floor(yc - lim))
			y1 := int(math.Ceil(yc + lim))
			for yy := y0; yy <= y1; yy++ {
				d := math.Abs(float64(yy)+0.5-yc) * scaleY
				if d < coverR {
					c.blendAlpha(xx, yy, col, baseA*(coverR-d))
				}
			}
		}
		return
	}

	// Y-major: symmetric walk over pixel rows.
	scaleX := absDY / length
	lim := coverR / scaleX
	minY, maxY := ay, by
	if minY > maxY {
		minY, maxY = maxY, minY
	}
	topX, topY, botX, botY := ax, ay, bx, by
	if ay > by {
		topX, topY, botX, botY = bx, by, ax, ay
	}
	y0 := int(math.Floor(minY - coverR))
	y1 := int(math.Ceil(maxY + coverR))
	for yy := y0; yy <= y1; yy++ {
		py := float64(yy) + 0.5
		if py < minY {
			ex0 := int(math.Floor(topX - coverR))
			ex1 := int(math.Ceil(topX + coverR))
			oy := py - topY
			for xx := ex0; xx <= ex1; xx++ {
				ox := float64(xx) + 0.5 - topX
				d := math.Sqrt(ox*ox + oy*oy)
				if d < coverR {
					c.blendAlpha(xx, yy, col, baseA*(coverR-d))
				}
			}
			continue
		}
		if py > maxY {
			ex0 := int(math.Floor(botX - coverR))
			ex1 := int(math.Ceil(botX + coverR))
			oy := py - botY
			for xx := ex0; xx <= ex1; xx++ {
				ox := float64(xx) + 0.5 - botX
				d := math.Sqrt(ox*ox + oy*oy)
				if d < coverR {
					c.blendAlpha(xx, yy, col, baseA*(coverR-d))
				}
			}
			continue
		}
		xc := ax + (py-ay)*dx/dy
		x0 := int(math.Floor(xc - lim))
		x1 := int(math.Ceil(xc + lim))
		for xx := x0; xx <= x1; xx++ {
			d := math.Abs(float64(xx)+0.5-xc) * scaleX
			if d < coverR {
				c.blendAlpha(xx, yy, col, baseA*(coverR-d))
			}
		}
	}
}

// dashedLine draws a dashed straight line in logical coordinates.
func (c *canvas) dashedLine(x0, y0, x1, y1, width, dash, gap float64, col color.NRGBA, alpha float64) {
	length := math.Hypot(x1-x0, y1-y0)
	if length == 0 {
		return
	}
	ux, uy := (x1-x0)/length, (y1-y0)/length
	for pos := 0.0; pos < length; pos += dash + gap {
		a := pos
		b := math.Min(pos+dash, length)
		c.line(x0+ux*a, y0+uy*a, x0+ux*b, y0+uy*b, width, col, alpha)
	}
}

type pt struct{ x, y float64 }

// bezier draws a cubic Bezier curve, optionally dashed, and returns its
// sampled polyline.
func (c *canvas) bezier(p0, p1, p2, p3 pt, width float64, col color.NRGBA, alpha float64, dashed bool) []pt {
	approx := math.Hypot(p3.x-p0.x, p3.y-p0.y) + math.Abs(p1.x-p0.x) + math.Abs(p2.x-p3.x)
	n := int(approx / 14)
	if n < 8 {
		n = 8
	}
	if n > 80 {
		n = 80
	}
	pts := make([]pt, n+1)
	for i := 0; i <= n; i++ {
		t := float64(i) / float64(n)
		u := 1 - t
		pts[i] = pt{
			x: u*u*u*p0.x + 3*u*u*t*p1.x + 3*u*t*t*p2.x + t*t*t*p3.x,
			y: u*u*u*p0.y + 3*u*u*t*p1.y + 3*u*t*t*p2.y + t*t*t*p3.y,
		}
	}
	if !dashed {
		for i := 0; i < n; i++ {
			c.line(pts[i].x, pts[i].y, pts[i+1].x, pts[i+1].y, width, col, alpha)
		}
		return pts
	}
	// Dashed: walk along arc length.
	const dash, gap = 8.0, 6.0
	drawing := true
	remain := dash
	cur := pts[0]
	for i := 1; i <= n; i++ {
		target := pts[i]
		for {
			segLen := math.Hypot(target.x-cur.x, target.y-cur.y)
			if segLen == 0 {
				break
			}
			if segLen <= remain {
				if drawing {
					c.line(cur.x, cur.y, target.x, target.y, width, col, alpha)
				}
				cur = target
				remain -= segLen
				break
			}
			t := remain / segLen
			next := pt{cur.x + (target.x-cur.x)*t, cur.y + (target.y-cur.y)*t}
			if drawing {
				c.line(cur.x, cur.y, next.x, next.y, width, col, alpha)
			}
			cur = next
			drawing = !drawing
			if drawing {
				remain = dash
			} else {
				remain = gap
			}
		}
	}
	return pts
}

func (c *canvas) fillPolygon(points []pt, col color.NRGBA, alpha float64) {
	if len(points) < 3 {
		return
	}
	minY, maxY := points[0].y, points[0].y
	for _, p := range points {
		if p.y < minY {
			minY = p.y
		}
		if p.y > maxY {
			maxY = p.y
		}
	}
	y0, y1 := c.px(minY), c.px(maxY)
	for yy := y0; yy <= y1; yy++ {
		fy := (float64(yy) + 0.5) / c.scale
		var xs []float64
		for i := 0; i < len(points); i++ {
			a := points[i]
			b := points[(i+1)%len(points)]
			if (a.y <= fy && b.y > fy) || (b.y <= fy && a.y > fy) {
				t := (fy - a.y) / (b.y - a.y)
				xs = append(xs, a.x+(b.x-a.x)*t)
			}
		}
		if len(xs) < 2 {
			continue
		}
		// Sort intersections (small slice).
		for i := 1; i < len(xs); i++ {
			for j := i; j > 0 && xs[j] < xs[j-1]; j-- {
				xs[j], xs[j-1] = xs[j-1], xs[j]
			}
		}
		for i := 0; i+1 < len(xs); i += 2 {
			x0, x1 := c.px(xs[i]), c.px(xs[i+1])
			for xx := x0; xx < x1; xx++ {
				c.blend(xx, yy, col, alpha)
			}
		}
	}
}

// arrow draws a filled triangular arrowhead at tip, pointing along (dx,dy).
func (c *canvas) arrow(tip pt, dx, dy, size float64, col color.NRGBA, alpha float64) {
	l := math.Hypot(dx, dy)
	if l == 0 {
		return
	}
	ux, uy := dx/l, dy/l
	// Base center is behind the tip.
	bx, by := tip.x-ux*size, tip.y-uy*size
	px, py := -uy, ux
	w := size * 0.48
	c.fillPolygon([]pt{
		{tip.x, tip.y},
		{bx + px*w, by + py*w},
		{bx - px*0.25, by - py*0.25},
		{bx - px*w, by - py*w},
	}, col, alpha)
}

func (c *canvas) text(kind fontKind, px int, s string, x, baseline float64, col color.NRGBA, alpha float64) {
	if s == "" || alpha <= 0 {
		return
	}
	f := c.font.face(kind, c.px(float64(px)))
	cc := col
	if alpha < 1 {
		cc.A = uint8(float64(col.A) * alpha)
	}
	d := font.Drawer{
		Dst:  c.img,
		Src:  image.NewUniform(cc),
		Face: f,
		Dot:  fixed.Point26_6{X: fixed.Int26_6(math.Round(x * c.scale * 64)), Y: fixed.Int26_6(math.Round(baseline * c.scale * 64))},
	}
	d.DrawString(s)
}

// textClip draws text clipped to a rectangle (logical coordinates).
func (c *canvas) textClip(kind fontKind, px int, s string, x, baseline float64, col color.NRGBA, alpha float64, clip image.Rectangle) {
	if s == "" || alpha <= 0 {
		return
	}
	f := c.font.face(kind, c.px(float64(px)))
	cc := col
	if alpha < 1 {
		cc.A = uint8(float64(col.A) * alpha)
	}
	// Convert logical clip to device pixels.
	r := image.Rect(c.px(float64(clip.Min.X)), c.px(float64(clip.Min.Y)), c.px(float64(clip.Max.X)), c.px(float64(clip.Max.Y)))
	if r.Empty() {
		return
	}
	sub := c.img.SubImage(r).(*image.RGBA)
	d := font.Drawer{
		Dst:  sub,
		Src:  image.NewUniform(cc),
		Face: f,
		Dot:  fixed.Point26_6{X: fixed.Int26_6(math.Round(x * c.scale * 64)), Y: fixed.Int26_6(math.Round(baseline * c.scale * 64))},
	}
	d.DrawString(s)
}

// drawImageOver copies src (scaled) onto dst at (dx,dy) using draw.Over.
func drawImageAt(dst *image.RGBA, src image.Image, dx, dy int) {
	draw.Draw(dst, image.Rect(dx, dy, dx+src.Bounds().Dx(), dy+src.Bounds().Dy()), src, src.Bounds().Min, draw.Over)
}

var _ = fmt.Sprintf
