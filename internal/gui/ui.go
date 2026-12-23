package gui

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"wire/internal/collect"
	"wire/internal/layout"
	"wire/internal/model"
	"wire/internal/render"
)

const (
	headerH    = 58.0
	toolbarH   = 46.0
	footerH    = 34.0
	minUIScale = 0.10
	maxUIScale = 2.6

	spacingMin     = 0.40
	spacingMax     = 2.50
	spacingDefault = 1.60
	spacingStep    = 0.05
)

// EventType enumerates input events delivered by a display backend.
type EventType int

const (
	EvMotion EventType = iota
	EvDown
	EvUp
	EvWheel
	EvKey
	EvResize
	EvClose
	EvEnter
	EvLeave
)

// Event is a backend-neutral input event in logical window coordinates.
type Event struct {
	Type    EventType
	X, Y    float64
	Delta   float64 // wheel steps (+ = up / zoom in)
	Shift   bool
	Key     string
	Runes   string
	Width   int
	Height  int
	Scale   int
	Closing bool
}

type action int

const (
	actNone action = iota
	actSelect
	actJump
	actUp
	actDown
	actIsolate
	actLinked
	actSpacing
	actChoose
	actChooserClose
	actGroup
	actAllGroups
	actFlow
	actZoomIn
	actZoomOut
	actFit
	actSearchFocus
	actSearchClear
	actBack
	actReload
	actExport
	actHelp
	actHelpClose
	actClose
)

type rect struct{ X, Y, W, H float64 }

func (r rect) contains(x, y float64) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
}

func (r rect) inset(dx, dy float64) rect {
	return rect{r.X + dx, r.Y + dy, r.W - 2*dx, r.H - 2*dy}
}

func (r rect) intersect(o rect) (rect, bool) {
	x0, y0 := math.Max(r.X, o.X), math.Max(r.Y, o.Y)
	x1, y1 := math.Min(r.X+r.W, o.X+o.W), math.Min(r.Y+r.H, o.Y+o.H)
	if x1 <= x0 || y1 <= y0 {
		return rect{}, false
	}
	return rect{x0, y0, x1 - x0, y1 - y0}, true
}

type hitRegion struct {
	r      rect
	action action
	arg    string
	idx    int
}

type viewState struct {
	scale  float64
	tx, ty float64
}

type chooserState struct {
	title string
	items []model.Neighbor
	index int
}

// UI is the shared interactive application used by the Wayland and X11
// backends (and by snapshot rendering).
type UI struct {
	g    *model.Graph
	opts Options

	width, height int // logical window size
	scale         int // device pixel ratio (1 or 2)

	groups  map[string]bool
	flow    string
	isolate bool
	linked  bool
	spacing float64

	selected string
	hovered  string
	hoverKey string

	search        string
	searchFocused bool
	searchMatches []*model.Node
	searchIdx     int

	history []string

	lay       *layout.Result
	layKey    string
	view      viewState
	viewReady bool

	hits       []hitRegion
	inspHits   []hitRegion
	inspScroll float64
	inspMax    float64
	inspTop    float64
	inspHeight float64

	chooser  *chooserState
	helpOpen bool
	closed   bool

	dragging       bool
	dragStartX     float64
	dragStartY     float64
	dragTX         float64
	dragTY         float64
	mouseDown      bool
	draggingSlider bool
	lastMouseX     float64
	lastMouseY     float64

	status      string
	lastRefresh time.Duration
	fonts       *typefaces
	snapshot    bool
	debug       bool
	trail       []*model.Node
	trailRects  []struct {
		r  rect
		id string
	}
}

// NewUI builds the UI state for an already collected graph.
func NewUI(g *model.Graph, opts Options) (*UI, error) {
	f, err := getFonts()
	if err != nil {
		return nil, fmt.Errorf("load embedded fonts: %w", err)
	}
	if opts.Width <= 0 {
		opts.Width = 1440
	}
	if opts.Height <= 0 {
		opts.Height = 900
	}
	u := &UI{
		g: g, opts: opts, width: opts.Width, height: opts.Height, scale: 1,
		flow: model.FlowAll, spacing: spacingDefault, fonts: f, snapshot: opts.SnapshotPath != "",
		groups: map[string]bool{
			model.GroupHardware: true, model.GroupStorage: true, model.GroupNetwork: true,
			model.GroupTTY: true, model.GroupFilesystem: true, model.GroupAudio: true,
			model.GroupModules: false, model.GroupNaming: false,
		},
	}
	if opts.InitialNoAliases {
		u.groups[model.GroupNaming] = false
	}
	// Snapshot/debug environment overrides (used for automated visual checks).
	if u.snapshot {
		if v := os.Getenv("WIRE_SNAPSHOT_GROUPS"); v != "" {
			u.applyGroupSpec(v)
		}
		if v := os.Getenv("WIRE_SNAPSHOT_FLOW"); v != "" {
			switch v {
			case model.FlowData, model.FlowInfo, model.FlowAll:
				u.flow = v
			}
		}
		if v := os.Getenv("WIRE_SNAPSHOT_SPACING"); v != "" {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				u.spacing = clampSpacing(f)
			}
		}
		if v := os.Getenv("WIRE_DEBUG"); v == "1" {
			u.debug = true
		}
	} else if os.Getenv("WIRE_DEBUG") == "1" {
		u.debug = true
	}
	// Initial selection: the root mount, otherwise the first visible object.
	if v := os.Getenv("WIRE_SNAPSHOT_SELECT"); u.snapshot && v != "" {
		if n := g.Node(v); n != nil {
			u.selected = n.ID
			if !u.groups[n.Group] {
				u.groups[n.Group] = true
			}
		}
	}
	if u.selected == "" {
		for _, n := range g.Nodes {
			if n.Kind == "mount" && n.Label == "/" && u.groups[n.Group] {
				u.selected = n.ID
				break
			}
		}
	}
	u.rebuildLayout(true)
	if u.selected == "" {
		u.selectFirstVisible()
	}
	u.rebuildLayout(false)
	if u.snapshot {
		// For snapshots, allow deterministic overlays via env.
		switch os.Getenv("WIRE_SNAPSHOT_OVERLAY") {
		case "help":
			u.helpOpen = true
		case "upstream":
			u.openChooser("up")
		case "downstream":
			u.openChooser("down")
		}
		if u.selected != "" {
			u.centerOnNode(u.selected, 0.92)
		}
	} else {
		if u.selected != "" {
			u.centerOnNode(u.selected, 0.92)
		} else {
			u.fitView()
		}
	}
	if u.selected != "" {
		if n := g.Node(u.selected); n != nil {
			u.status = fmt.Sprintf("Showing %s — upstream is where it comes from, downstream is what it feeds.", n.Label)
		}
	}
	return u, nil
}

func (u *UI) applyGroupSpec(spec string) {
	spec = strings.TrimSpace(strings.ToLower(spec))
	if spec == "all" {
		for _, grp := range model.GroupOrder {
			u.groups[grp] = true
		}
		return
	}
	for _, grp := range model.GroupOrder {
		u.groups[grp] = false
	}
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		switch part {
		case "hw", "hardware":
			u.groups[model.GroupHardware] = true
		case "storage":
			u.groups[model.GroupStorage] = true
		case "net", "network":
			u.groups[model.GroupNetwork] = true
		case "tty":
			u.groups[model.GroupTTY] = true
		case "fs", "filesystem", "filesystems":
			u.groups[model.GroupFilesystem] = true
		case "audio":
			u.groups[model.GroupAudio] = true
		case "modules", "mods":
			u.groups[model.GroupModules] = true
		case "aliases", "alias", "naming":
			u.groups[model.GroupNaming] = true
		}
	}
}

// Close asks the backend event loop to exit.
func (u *UI) Close() { u.closed = true }

// Closed reports whether the UI requested exit.
func (u *UI) Closed() bool { return u.closed }

// Title returns the window title.
func (u *UI) Title() string {
	return "WIRE — Whole-system Inventory & Relationship Explorer"
}

// RebuildForBackend recomputes the layout and centers the selected object. It is
// used once after a backend knows the real window size.
func (u *UI) RebuildForBackend() {
	u.rebuildLayout(false)
	if u.selected != "" {
		u.centerOnNode(u.selected, 0.92)
	} else {
		u.fitView()
	}
}

// Resize updates the logical window size and device pixel ratio.
func (u *UI) Resize(w, h, scale int) {
	if w < 320 {
		w = 320
	}
	if h < 240 {
		h = 240
	}
	if scale < 1 {
		scale = 1
	}
	oldCanvas := u.canvasRect()
	oldCenterX, oldCenterY := oldCanvas.X+oldCanvas.W/2, oldCanvas.Y+oldCanvas.H/2
	u.width, u.height, u.scale = w, h, scale
	if !u.viewReady {
		return
	}
	newCanvas := u.canvasRect()
	// Keep the logical point at the old canvas center at the new canvas center.
	u.view.tx += (newCanvas.X + newCanvas.W/2) - oldCenterX
	u.view.ty += (newCanvas.Y + newCanvas.H/2) - oldCenterY
	// If the window was resized drastically (initial configure), refit when
	// the view was never explicitly positioned.
}

func (u *UI) canvasRect() rect {
	pw := u.panelWidth()
	return rect{0, headerH + toolbarH, float64(u.width) - pw, float64(u.height) - headerH - toolbarH - footerH}
}

func (u *UI) panelWidth() float64 {
	pw := float64(u.width) * 0.295
	if pw < 332 {
		pw = 332
	}
	if pw > 438 {
		pw = 438
	}
	if u.width < 1050 {
		pw = 322
	}
	if pw > float64(u.width)*0.42 {
		pw = float64(u.width) * 0.42
	}
	return pw
}

func (u *UI) panelRect() rect {
	c := u.canvasRect()
	return rect{c.W, headerH + toolbarH, float64(u.width) - c.W, float64(u.height) - footerH - headerH - toolbarH}
}

// ---- layout / view ----

func (u *UI) groupKey() string {
	keys := make([]string, 0, len(u.groups))
	for g, on := range u.groups {
		if on {
			keys = append(keys, g)
		}
	}
	sort.Strings(keys)
	return strings.Join(keys, ",")
}

// isolateSet returns the nodes that should remain visible in isolate mode:
// the selected object plus every object directly linked to it by an edge in
// the active flow lens. It returns nil when isolation is off.
func (u *UI) isolateSet() map[string]bool {
	if !u.isolate || u.selected == "" || u.g == nil {
		return nil
	}
	set := map[string]bool{u.selected: true}
	for _, nb := range u.g.Upstream(u.selected, u.flow) {
		set[nb.Node.ID] = true
	}
	for _, nb := range u.g.Downstream(u.selected, u.flow) {
		set[nb.Node.ID] = true
	}
	return set
}

// isolateLinkedCount returns the number of objects that would be shown next
// to the selected object in isolate mode: every unique direct neighbour in the
// active flow lens. Group chips are suspended in isolate mode, so links to
// aliases, modules or devices in otherwise hidden groups are still included.
// It is valid both before and while isolation is active, so the button can
// preview the count.
func (u *UI) isolateLinkedCount() int {
	if u.selected == "" || u.g == nil {
		return 0
	}
	seen := map[string]bool{u.selected: true}
	count := 0
	add := func(nb model.Neighbor) {
		if nb.Node == nil || seen[nb.Node.ID] {
			return
		}
		seen[nb.Node.ID] = true
		count++
	}
	for _, nb := range u.g.Upstream(u.selected, u.flow) {
		add(nb)
	}
	for _, nb := range u.g.Downstream(u.selected, u.flow) {
		add(nb)
	}
	return count
}

// isolatedScopeCount returns the number of objects shown next to the selected
// one while Isolate is active. With Linked also enabled the isolated scope is
// the full relevant closure; otherwise it is direct links only.
func (u *UI) isolatedScopeCount() int {
	if u.linked {
		return u.relevantCount()
	}
	return u.isolateLinkedCount()
}

func (u *UI) isolatedScopeLabel() string {
	if u.linked {
		return "relevant"
	}
	return "linked"
}

// relevantSet returns every object relevant to the selected object under the
// active flow lens: the selected object plus all objects reachable by following
// upstream and downstream edges recursively. It returns nil when the Linked
// selector is off or nothing is selected.
func (u *UI) relevantSet() map[string]bool {
	if !u.linked || u.selected == "" || u.g == nil {
		return nil
	}
	set := map[string]bool{u.selected: true}
	// Downstream closure.
	stack := []string{u.selected}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, e := range u.g.OutEdges(id) {
			if !model.FlowMatch(e, u.flow) || set[e.To] || u.g.Node(e.To) == nil {
				continue
			}
			set[e.To] = true
			stack = append(stack, e.To)
		}
	}
	// Upstream closure.
	stack = append(stack[:0], u.selected)
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, e := range u.g.InEdges(id) {
			if !model.FlowMatch(e, u.flow) || set[e.From] || u.g.Node(e.From) == nil {
				continue
			}
			set[e.From] = true
			stack = append(stack, e.From)
		}
	}
	return set
}

// relevantCount is the number of objects relevant to the selection, excluding
// the selected object itself.
func (u *UI) relevantCount() int {
	set := u.relevantSet()
	if len(set) == 0 {
		return 0
	}
	return len(set) - 1
}

func (u *UI) layoutKey() string {
	key := fmt.Sprintf("%s|spacing:%.3f", u.groupKey(), u.spacing)
	if u.isolate {
		// The isolated scope depends on the selected object, on whether Linked
		// expands it to the full relevant closure, and on the active flow lens.
		key += "|isolate:" + u.selected
		if u.linked {
			key += ":linked"
		}
		key += "|flow:" + u.flow
	} else if u.linked {
		// The relevant-object closure follows the selection and flow lens.
		key += "|linked:" + u.selected + "|flow:" + u.flow
	}
	return key
}

func (u *UI) rebuildLayout(resetView bool) {
	key := u.layoutKey()
	if u.lay == nil || key != u.layKey {
		groups := map[string]bool{}
		for g, on := range u.groups {
			if g == model.GroupNaming {
				continue
			}
			groups[g] = on
		}
		includeAliases := u.groups[model.GroupNaming]
		if u.isolate {
			// Isolate shows only the selected object and its linked objects in
			// the active flow lens, regardless of which group chips are on.
			// With Linked also enabled the scope expands from direct links to
			// the full relevant closure (and selectors stay suspended).
			groups = nil
			includeAliases = true
			allow := u.isolateSet()
			if u.linked {
				allow = u.relevantSet()
			}
			u.lay = layout.ComputeFilteredSpacing(u.g, groups, includeAliases, allow, u.spacing)
		} else if u.linked {
			// Linked selector: keep everything allowed by the group chips and
			// add the selected object's full relevant closure, even when those
			// objects belong to groups whose chips are currently off.
			allow := map[string]bool{}
			for _, n := range u.g.Nodes {
				if n.Group == model.GroupNaming {
					if includeAliases {
						allow[n.ID] = true
					}
				} else if groups[n.Group] {
					allow[n.ID] = true
				}
			}
			for id := range u.relevantSet() {
				allow[id] = true
			}
			u.lay = layout.ComputeFilteredSpacing(u.g, nil, true, allow, u.spacing)
		} else {
			u.lay = layout.ComputeFilteredSpacing(u.g, groups, includeAliases, nil, u.spacing)
		}
		u.layKey = key
	}
	if u.selected != "" {
		if n := u.g.Node(u.selected); n == nil || (!u.isolate && !u.linked && !u.groups[n.Group]) {
			u.selected = ""
		}
	}
	if u.selected == "" {
		u.selectFirstVisibleNoRender()
		if u.linked && !u.isolate && u.selected != "" && u.layKey != u.layoutKey() {
			// The first selected object brings its relevant closure into the
			// Linked layout (and changes the layout key).
			u.rebuildLayout(false)
		}
		if resetView && u.selected != "" {
			u.centerOnNode(u.selected, 0.92)
			u.viewReady = true
			return
		}
	}
	if resetView {
		if u.selected != "" {
			u.centerOnNode(u.selected, 0.92)
		} else {
			u.fitView()
		}
		u.viewReady = true
	}
}

func (u *UI) selectFirstVisibleNoRender() {
	order := []string{model.GroupStorage, model.GroupFilesystem, model.GroupNetwork, model.GroupTTY, model.GroupAudio, model.GroupHardware, model.GroupModules, model.GroupNaming}
	for _, grp := range order {
		if !u.groups[grp] {
			continue
		}
		for _, n := range u.g.Nodes {
			if n.Group == grp && u.isVisible(n) {
				u.selected = n.ID
				return
			}
		}
	}
}

func (u *UI) selectFirstVisible() {
	u.selectFirstVisibleNoRender()
}

func (u *UI) isVisible(n *model.Node) bool {
	if n == nil || u.lay == nil {
		return false
	}
	_, ok := u.lay.Pos[n.ID]
	if !ok {
		return false
	}
	if u.isolate || u.linked {
		// In isolate and linked modes the layout position is authoritative:
		// objects may be visible despite their group selector being off.
		return true
	}
	return u.groups[n.Group]
}

func (u *UI) fitView() {
	c := u.canvasRect()
	if u.lay == nil || u.lay.W <= 0 || u.lay.H <= 0 {
		u.view = viewState{scale: 1, tx: c.X, ty: c.Y}
		u.viewReady = true
		return
	}
	sc := math.Min(c.W/(u.lay.W+20), c.H/(u.lay.H+20))
	sc = math.Max(minUIScale, math.Min(1.0, sc))
	u.view.scale = sc
	u.view.tx = c.X + (c.W-u.lay.W*sc)/2
	u.view.ty = c.Y + (c.H-u.lay.H*sc)/2
	u.viewReady = true
}

// focusSelection frames the selected object: in isolate mode the whole linked
// star is fitted so no linked object is clipped; otherwise the view centres on
// the selection at no less than minScale.
func (u *UI) focusSelection(minScale float64) {
	if u.selected == "" {
		u.fitView()
		return
	}
	if u.isolate {
		u.fitView()
		return
	}
	u.centerOnNode(u.selected, minScale)
}

func (u *UI) centerOnNode(id string, minScale float64) {
	if u.lay == nil {
		return
	}
	p, ok := u.lay.Pos[id]
	if !ok {
		return
	}
	c := u.canvasRect()
	if minScale > 0 && u.view.scale < minScale {
		u.view.scale = minScale
	}
	nx := p.X + layout.NodeW/2
	ny := p.Y + layout.NodeH/2
	u.view.tx = c.X + c.W/2 - nx*u.view.scale
	u.view.ty = c.Y + c.H/2 - ny*u.view.scale
	u.viewReady = true
}

func (u *UI) zoomAt(x, y float64, factor float64) {
	c := u.canvasRect()
	if !c.contains(x, y) {
		x, y = c.X+c.W/2, c.Y+c.H/2
	}
	old := u.view.scale
	ns := old * factor
	if ns < minUIScale {
		ns = minUIScale
	}
	if ns > maxUIScale {
		ns = maxUIScale
	}
	if ns == old {
		return
	}
	f := ns / old
	u.view.tx = x - (x-u.view.tx)*f
	u.view.ty = y - (y-u.view.ty)*f
	u.view.scale = ns
}

func (u *UI) zoomCenter(factor float64) {
	c := u.canvasRect()
	u.zoomAt(c.X+c.W/2, c.Y+c.H/2, factor)
}

func (u *UI) toScreen(p layout.Point) (float64, float64) {
	return u.view.tx + p.X*u.view.scale, u.view.ty + p.Y*u.view.scale
}

// nodeRect returns the screen-space rectangle of a node.
func (u *UI) nodeRect(n *model.Node) (rect, bool) {
	if u.lay == nil || n == nil {
		return rect{}, false
	}
	p, ok := u.lay.Pos[n.ID]
	if !ok {
		return rect{}, false
	}
	x, y := u.toScreen(p)
	return rect{x, y, layout.NodeW * u.view.scale, layout.NodeH * u.view.scale}, true
}

// ---- events ----

// HandleEvent applies one backend-neutral event.
func (u *UI) HandleEvent(ev Event) {
	switch ev.Type {
	case EvResize:
		u.Resize(ev.Width, ev.Height, ev.Scale)
	case EvClose:
		u.closed = true
	case EvKey:
		u.handleKey(ev)
	case EvDown:
		u.handleDown(ev.X, ev.Y)
	case EvUp:
		u.mouseDown = false
		u.dragging = false
		u.draggingSlider = false
		u.updateHover(ev.X, ev.Y)
	case EvMotion:
		u.handleMotion(ev.X, ev.Y)
	case EvWheel:
		u.handleWheel(ev.X, ev.Y, ev.Delta, ev.Shift)
	case EvEnter:
		u.handleMotion(ev.X, ev.Y)
	case EvLeave:
		u.hovered = ""
		u.hoverKey = ""
	}
}

func (u *UI) handleKey(ev Event) {
	key := ev.Key
	if u.helpOpen {
		if key == "escape" || key == "return" || key == "?" || key == "q" {
			u.helpOpen = false
		}
		return
	}
	if u.chooser != nil {
		switch key {
		case "escape":
			u.chooser = nil
		case "up", "k":
			if u.chooser.index > 0 {
				u.chooser.index--
			}
		case "down", "j":
			if u.chooser.index < len(u.chooser.items)-1 {
				u.chooser.index++
			}
		case "home":
			u.chooser.index = 0
		case "end":
			u.chooser.index = len(u.chooser.items) - 1
		case "return":
			u.chooseCurrent()
		}
		return
	}
	if u.searchFocused {
		switch key {
		case "escape":
			u.searchFocused = false
			if u.search != "" {
				u.search = ""
				u.searchMatches = nil
				u.searchIdx = 0
				u.status = "Search cleared."
			}
		case "return":
			u.searchFocused = false
			u.searchNext()
		case "backspace":
			r := []rune(u.search)
			if len(r) > 0 {
				u.search = string(r[:len(r)-1])
				u.updateSearchMatches()
			}
		case "ctrl+u":
			u.search = ""
			u.updateSearchMatches()
		default:
			if ev.Runes != "" {
				u.search += ev.Runes
				u.updateSearchMatches()
			}
		}
		return
	}
	switch key {
	case "q", "ctrl+q", "ctrl+c":
		u.closed = true
	case "?":
		u.helpOpen = true
	case "/":
		u.searchFocused = true
	case "escape":
		if u.search != "" {
			u.search = ""
			u.searchMatches = nil
			u.searchIdx = 0
			u.status = "Search cleared."
		} else if u.isolate {
			u.toggleIsolate()
		} else if u.linked {
			u.toggleLinked()
		}
	case "backspace":
		u.goBack()
	case "u":
		u.openChooser("up")
	case "d":
		u.openChooser("down")
	case "f":
		next := model.FlowAll
		switch u.flow {
		case model.FlowAll:
			next = model.FlowData
		case model.FlowData:
			next = model.FlowInfo
		}
		u.setFlow(next)
		if u.isolate {
			cnt := u.isolatedScopeCount()
			u.status = fmt.Sprintf("Flow lens: %s — isolated view now shows %d %s object%s%s.", flowTitle(u.flow), cnt, u.isolatedScopeLabel(), plural(cnt), map[bool]string{true: " (Linked scope: full closure).", false: "."}[u.linked])
		} else if u.linked {
			cnt := u.relevantCount()
			u.status = fmt.Sprintf("Flow lens: %s — linked selector now keeps %d relevant object%s visible.", flowTitle(u.flow), cnt, plural(cnt))
		} else {
			u.status = "Flow lens: " + flowTitle(u.flow) + " — Upstream/Downstream follow " + u.flow + " edges."
		}
	case "i":
		u.toggleIsolate()
	case "l":
		u.toggleLinked()
	case "a":
		u.toggleGroup(model.GroupNaming)
	case "[":
		u.adjustSpacing(-0.10)
	case "]":
		u.adjustSpacing(0.10)
	case "\\":
		u.setSpacing(spacingDefault)
	case "0":
		u.fitView()
		u.status = "Fit: whole visible map. Use + / − or scroll to zoom in."
	case "+", "=", "plus":
		u.zoomCenter(1.22)
	case "-", "minus":
		u.zoomCenter(1 / 1.22)
	case "r":
		u.reload()
	case "e":
		u.exportFiles()
	case "return":
		if u.search != "" {
			u.searchNext()
		}
	case "up":
		u.pan(0, 64)
	case "down":
		u.pan(0, -64)
	case "left":
		u.pan(64, 0)
	case "right":
		u.pan(-64, 0)
	case "home":
		u.fitView()
	}
}

func flowTitle(f string) string {
	switch f {
	case model.FlowData:
		return "Data / logical only"
	case model.FlowInfo:
		return "Info / aliases only"
	}
	return "All flows"
}

func (u *UI) pan(dx, dy float64) {
	u.view.tx += dx
	u.view.ty += dy
}

func (u *UI) hitAt(x, y float64) (hitRegion, bool) {
	for i := len(u.hits) - 1; i >= 0; i-- {
		if u.hits[i].r.contains(x, y) {
			return u.hits[i], true
		}
	}
	return hitRegion{}, false
}

func (u *UI) handleMotion(x, y float64) {
	u.lastMouseX, u.lastMouseY = x, y
	if u.draggingSlider && u.mouseDown {
		u.setSpacingFromX(x)
		return
	}
	if u.dragging && u.mouseDown {
		u.view.tx = u.dragTX + (x - u.dragStartX)
		u.view.ty = u.dragTY + (y - u.dragStartY)
		return
	}
	u.updateHover(x, y)
}

func (u *UI) updateHover(x, y float64) {
	u.lastMouseX, u.lastMouseY = x, y
	u.hovered = ""
	u.hoverKey = ""
	if h, ok := u.hitAt(x, y); ok {
		if h.action == actSelect || h.action == actJump {
			u.hovered = h.arg
		}
		u.hoverKey = fmt.Sprintf("%d|%s|%d", h.action, h.arg, h.idx)
	}
}

func (u *UI) handleDown(x, y float64) {
	u.mouseDown = true
	u.lastMouseX, u.lastMouseY = x, y
	if h, ok := u.hitAt(x, y); ok {
		u.runAction(h)
		return
	}
	// Clicking empty space: unfocus search, close overlays, otherwise start pan.
	if u.searchFocused {
		u.searchFocused = false
	}
	if u.helpOpen || u.chooser != nil {
		return
	}
	c := u.canvasRect()
	if c.contains(x, y) {
		u.dragging = true
		u.dragStartX, u.dragStartY = x, y
		u.dragTX, u.dragTY = u.view.tx, u.view.ty
	}
}

func (u *UI) handleWheel(x, y, delta float64, shift bool) {
	if delta == 0 {
		return
	}
	if u.helpOpen {
		return
	}
	if u.chooser != nil {
		step := 1
		if delta > 0 {
			step = -1
		}
		idx := u.chooser.index + step
		if idx < 0 {
			idx = 0
		}
		if idx > len(u.chooser.items)-1 {
			idx = len(u.chooser.items) - 1
		}
		u.chooser.index = idx
		return
	}
	// Mouse over the inspector scrolls its details/flows.
	pr := u.panelRect()
	if x >= pr.X {
		u.inspScroll -= delta * 54
		if u.inspScroll < 0 {
			u.inspScroll = 0
		}
		if u.inspScroll > u.inspMax {
			u.inspScroll = u.inspMax
		}
		return
	}
	c := u.canvasRect()
	if !c.contains(x, y) {
		return
	}
	if shift {
		u.pan(-delta*54, 0)
		return
	}
	u.zoomAt(x, y, math.Pow(1.13, delta))
}

func (u *UI) runAction(h hitRegion) {
	u.status = ""
	switch h.action {
	case actSelect:
		u.selectNode(h.arg, true, false)
	case actJump:
		u.selectNode(h.arg, true, true)
	case actChoose:
		if u.chooser != nil && h.idx >= 0 && h.idx < len(u.chooser.items) {
			it := u.chooser.items[h.idx]
			u.chooser = nil
			u.selectNode(it.Node.ID, true, true)
			u.status = "Moved to " + it.Node.Label + "."
		}
	case actUp:
		u.openChooser("up")
	case actDown:
		u.openChooser("down")
	case actIsolate:
		u.toggleIsolate()
	case actLinked:
		u.toggleLinked()
	case actSpacing:
		u.draggingSlider = true
		u.dragging = false
		u.setSpacingFromX(u.lastMouseX)
	case actChooserClose:
		u.chooser = nil
	case actGroup:
		u.toggleGroup(h.arg)
	case actAllGroups:
		u.toggleAllGroups()
	case actFlow:
		switch h.arg {
		case model.FlowAll, model.FlowData, model.FlowInfo:
			u.setFlow(h.arg)
			u.status = "Flow lens: " + flowTitle(u.flow) + "."
			if u.isolate {
				cnt := u.isolatedScopeCount()
				u.status += fmt.Sprintf(" Isolated to %d %s object%s%s.", cnt, u.isolatedScopeLabel(), plural(cnt), map[bool]string{true: " (Linked scope: full closure).", false: "."}[u.linked])
			} else if u.linked {
				cnt := u.relevantCount()
				u.status += fmt.Sprintf(" Linked selector: %d relevant object%s.", cnt, plural(cnt))
			}
		}
	case actZoomIn:
		u.zoomCenter(1.22)
	case actZoomOut:
		u.zoomCenter(1 / 1.22)
	case actFit:
		u.fitView()
		u.status = "Fit: whole visible map."
	case actSearchFocus:
		u.searchFocused = true
		u.chooser = nil
		u.helpOpen = false
	case actSearchClear:
		u.search = ""
		u.searchMatches = nil
		u.searchIdx = 0
		u.searchFocused = true
	case actBack:
		u.goBack()
	case actReload:
		u.reload()
	case actExport:
		u.exportFiles()
	case actHelp:
		u.helpOpen = true
	case actHelpClose:
		u.helpOpen = false
	case actClose:
		u.closed = true
	}
}

func (u *UI) selectNode(id string, pushHistory, center bool) bool {
	n := u.g.Node(id)
	if n == nil {
		return false
	}
	if pushHistory && u.selected != "" && u.selected != id {
		u.history = append(u.history, u.selected)
		if len(u.history) > 30 {
			u.history = u.history[len(u.history)-30:]
		}
	}
	needLayout := false
	if !u.isolate && !u.linked && !u.groups[n.Group] {
		u.groups[n.Group] = true
		needLayout = true
	}
	u.selected = id
	u.chooser = nil
	u.helpOpen = false
	u.inspScroll = 0
	u.searchFocused = false
	if needLayout || u.isolate || u.linked {
		u.rebuildLayout(false)
	}
	if u.isolate {
		// Clicking a neighbour re-centres the isolated star around it; always
		// frame the whole new neighbourhood.
		u.fitView()
	} else if u.linked {
		// The relevant closure changed around the new selection. Keep the
		// selected object in view at the current zoom for canvas clicks, or
		// zoom in a little when navigating to it.
		if center {
			u.centerOnNode(id, 0.86)
		} else {
			u.centerOnNode(id, 0)
		}
	} else if center {
		u.focusSelection(0.86)
	}
	u.updateHover(u.lastMouseX, u.lastMouseY)
	return true
}

func (u *UI) goBack() {
	if len(u.history) == 0 {
		u.status = "No earlier object in history."
		return
	}
	id := u.history[len(u.history)-1]
	u.history = u.history[:len(u.history)-1]
	n := u.g.Node(id)
	if n == nil {
		return
	}
	needLayout := false
	if !u.isolate && !u.linked && !u.groups[n.Group] {
		u.groups[n.Group] = true
		needLayout = true
	}
	u.selected = id
	u.chooser = nil
	u.inspScroll = 0
	if needLayout || u.isolate || u.linked {
		u.rebuildLayout(false)
	}
	u.focusSelection(0.86)
	u.status = "Back to " + n.Label + "."
	if u.isolate {
		cnt := u.isolatedScopeCount()
		u.status += fmt.Sprintf(" Isolated to %d %s object%s.", cnt, u.isolatedScopeLabel(), plural(cnt))
	} else if u.linked {
		u.status += fmt.Sprintf(" Linked selector: %d relevant object%s shown.", u.relevantCount(), plural(u.relevantCount()))
	}
}

func (u *UI) openChooser(dir string) {
	if u.selected == "" {
		return
	}
	n := u.g.Node(u.selected)
	if n == nil {
		return
	}
	var items []model.Neighbor
	title := ""
	if dir == "up" {
		items = u.g.Upstream(u.selected, u.flow)
		title = fmt.Sprintf("▲  Upstream from %s  ·  %s flow", n.Label, u.flow)
	} else {
		items = u.g.Downstream(u.selected, u.flow)
		title = fmt.Sprintf("▼  Downstream from %s  ·  %s flow", n.Label, u.flow)
	}
	if len(items) == 0 {
		u.status = fmt.Sprintf("No %s neighbours in %s flow. Try another flow lens (f).", dir, u.flow)
		return
	}
	if len(items) == 1 {
		u.selectNode(items[0].Node.ID, true, true)
		u.status = fmt.Sprintf("Moved %s to %s (only %s neighbour).", dir, items[0].Node.Label, dir)
		return
	}
	u.chooser = &chooserState{title: title, items: items}
	u.helpOpen = false
	u.searchFocused = false
}

func (u *UI) chooseCurrent() {
	if u.chooser == nil || len(u.chooser.items) == 0 {
		return
	}
	idx := u.chooser.index
	if idx < 0 || idx >= len(u.chooser.items) {
		return
	}
	it := u.chooser.items[idx]
	u.chooser = nil
	u.selectNode(it.Node.ID, true, true)
	u.status = "Moved to " + it.Node.Label + "."
}

// setFlow changes the active flow lens and refreshes an isolated layout when
// the set of linked objects changes with the lens.
func (u *UI) setFlow(flow string) {
	if u.flow == flow {
		return
	}
	u.flow = flow
	if u.isolate {
		u.rebuildLayout(false)
		u.fitView()
	} else if u.linked && u.selected != "" {
		// Recompute the relevant-object closure for the new lens, keeping the
		// selected object in view.
		u.rebuildLayout(false)
		u.centerOnNode(u.selected, 0)
	}
}

// toggleIsolate turns isolation on or off. While on, the canvas shows only the
// selected object and its linked objects in the active flow lens. Isolate
// combines with the Linked selector: with Linked off the scope is direct links
// only; with Linked on the scope expands to the full relevant closure.
func (u *UI) toggleIsolate() {
	if u.selected == "" {
		u.status = "Select an object first, then turn on Isolate."
		return
	}
	n := u.g.Node(u.selected)
	label := u.selected
	if n != nil {
		label = n.Label
	}
	u.isolate = !u.isolate
	u.rebuildLayout(false)
	if u.isolate {
		u.fitView()
	} else if u.selected != "" {
		u.centerOnNode(u.selected, 0.86)
	} else {
		u.fitView()
	}
	if u.isolate {
		cnt := u.isolatedScopeCount()
		if u.linked {
			u.status = fmt.Sprintf("Isolated + Linked: showing only %s and %d relevant object%s (%s flow; group chips paused). Press i or Esc to show all.", label, cnt, plural(cnt), u.flow)
		} else {
			u.status = fmt.Sprintf("Isolated %s: showing only %d linked object%s (%s flow). Press i or Esc to show all.", label, cnt, plural(cnt), u.flow)
		}
	} else if u.linked {
		cnt := u.relevantCount()
		u.status = fmt.Sprintf("Isolation off — Linked selector keeps %s and %d relevant object%s visible (%s flow); group chips filter the rest.", label, cnt, plural(cnt), u.flow)
	} else {
		u.status = fmt.Sprintf("Isolation off — showing the full map around %s.", label)
	}
}

// toggleLinked switches the Linked selector. When on, the selected object and
// every object relevant to it (all upstream and downstream reachable objects in
// the active flow lens) stay visible even when their group selector is off;
// unrelated objects in disabled groups are still hidden. It combines with
// Isolate: Linked + Isolate expands the isolated scope from direct links to the
// full relevant closure.
func (u *UI) toggleLinked() {
	if u.linked {
		u.linked = false
		if !u.isolate {
			// Preserve the selection when returning to plain group filtering.
			if n := u.g.Node(u.selected); n != nil && !u.groups[n.Group] {
				u.groups[n.Group] = true
			}
		}
		u.chooser = nil
		u.inspScroll = 0
		u.rebuildLayout(false)
		if n := u.g.Node(u.selected); n != nil {
			if u.isolate {
				u.fitView()
				cnt := u.isolateLinkedCount()
				u.status = fmt.Sprintf("Linked selector off — Isolate still shows only %s and %d direct link%s (%s flow; group chips paused).", n.Label, cnt, plural(cnt), u.flow)
			} else {
				u.centerOnNode(u.selected, 0.86)
				u.status = fmt.Sprintf("Linked selector off — group chips filter the map again; kept %s visible.", n.Label)
			}
		} else {
			u.fitView()
			u.status = "Linked selector off — group chips filter the map again."
		}
		return
	}
	u.linked = true
	u.chooser = nil
	u.searchFocused = false
	u.inspScroll = 0
	u.rebuildLayout(false)
	if u.selected == "" {
		u.fitView()
		u.status = "Linked selector on. Select an object to show it and every object relevant to it, regardless of group chips."
		return
	}
	n := u.g.Node(u.selected)
	label := u.selected
	if n != nil {
		label = n.Label
	}
	cnt := u.relevantCount()
	if u.isolate {
		u.fitView()
		u.status = fmt.Sprintf("Linked selector on + Isolate: showing only %s and %d relevant object%s (%s flow; group chips paused). Press l again to return to direct links.", label, cnt, plural(cnt), u.flow)
		return
	}
	u.centerOnNode(u.selected, 0.86)
	u.status = fmt.Sprintf("Linked selector on: %s and %d relevant object%s stay visible regardless of group chips (%s flow).", label, cnt, plural(cnt), u.flow)
}

// clampSpacing limits a spacing factor to the supported range.
func clampSpacing(v float64) float64 {
	if v < spacingMin {
		return spacingMin
	}
	if v > spacingMax {
		return spacingMax
	}
	return v
}

func roundSpacing(v float64) float64 {
	v = clampSpacing(v)
	return math.Round(v*100) / 100
}

// setSpacing applies a new layout spacing factor, keeping the selected object
// at the same screen position (or fitting the isolated star) so the map does
// not jump away while the slider is dragged.
func (u *UI) setSpacing(v float64) {
	v = roundSpacing(v)
	if math.Abs(v-u.spacing) < 0.001 {
		return
	}
	// Remember where the selected object sits on screen before re-layout.
	anchorX, anchorY, haveAnchor := 0.0, 0.0, false
	if r, ok := u.nodeRect(u.g.Node(u.selected)); ok && u.selected != "" {
		anchorX = r.X + r.W/2
		anchorY = r.Y + r.H/2
		haveAnchor = true
	}
	u.spacing = v
	u.rebuildLayout(false)
	if u.isolate {
		u.fitView()
	} else if haveAnchor {
		if r, ok := u.nodeRect(u.g.Node(u.selected)); ok {
			u.view.tx += anchorX - (r.X + r.W/2)
			u.view.ty += anchorY - (r.Y + r.H/2)
		}
	} else {
		u.fitView()
	}
	u.status = fmt.Sprintf("Spacing %.2f× — drag the footer slider or use [ and ] (backslash resets to %.2f×).", v, spacingDefault)
}

// adjustSpacing changes spacing by delta for keyboard shortcuts.
func (u *UI) adjustSpacing(delta float64) {
	u.setSpacing(math.Round((u.spacing+delta)*100) / 100)
}

// setSpacingFromX maps a pointer x position to a spacing value using the footer
// slider track.
func (u *UI) setSpacingFromX(x float64) {
	fg := u.footerGeometry(float64(u.width))
	t := (x - fg.trackX) / fg.trackW
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	raw := spacingMin + t*(spacingMax-spacingMin)
	// Snap to 0.05× steps while dragging for predictable values.
	v := math.Round(raw/spacingStep) * spacingStep
	u.setSpacing(v)
}

func (u *UI) toggleGroup(group string) {
	if _, ok := u.groups[group]; !ok {
		return
	}
	u.groups[group] = !u.groups[group]
	u.afterGroupsChanged("Toggled " + model.GroupTitles[group] + ".")
}

func (u *UI) toggleAllGroups() {
	all := true
	for _, grp := range model.GroupOrder {
		if !u.groups[grp] {
			all = false
		}
	}
	if all {
		// Back to the clean default view.
		for _, grp := range model.GroupOrder {
			u.groups[grp] = false
		}
		for _, grp := range []string{model.GroupHardware, model.GroupStorage, model.GroupNetwork, model.GroupTTY, model.GroupFilesystem, model.GroupAudio} {
			u.groups[grp] = true
		}
		u.afterGroupsChanged("Default groups restored (modules and aliases hidden).")
		return
	}
	for _, grp := range model.GroupOrder {
		u.groups[grp] = true
	}
	u.afterGroupsChanged("All groups shown, including modules and aliases.")
}

func (u *UI) afterGroupsChanged(msg string) {
	u.rebuildLayout(false)
	if u.selected == "" && len(u.lay.Pos) > 0 {
		u.selectFirstVisible()
		if u.isolate {
			u.rebuildLayout(false)
		}
	}
	u.chooser = nil
	u.searchFocused = false
	u.inspScroll = 0
	u.focusSelection(0.80)
	if u.isolate {
		u.status = msg + " Group filters are suspended while Isolate is on."
	} else if u.linked {
		u.status = msg + fmt.Sprintf(" Linked selector keeps %d relevant object%s visible regardless of chips.", u.relevantCount(), plural(u.relevantCount()))
	} else {
		u.status = msg
	}
}

func (u *UI) updateSearchMatches() {
	u.searchIdx = 0
	if strings.TrimSpace(u.search) == "" {
		u.searchMatches = nil
		return
	}
	u.searchMatches = u.g.Search(u.search)
	if len(u.searchMatches) == 0 {
		u.status = fmt.Sprintf("No objects match %q.", u.search)
	} else {
		u.status = fmt.Sprintf("%d match(es) — Enter to jump to next.", len(u.searchMatches))
	}
}

func (u *UI) searchNext() {
	if strings.TrimSpace(u.search) == "" {
		return
	}
	if len(u.searchMatches) == 0 {
		u.updateSearchMatches()
	}
	if len(u.searchMatches) == 0 {
		return
	}
	if u.searchIdx >= len(u.searchMatches) {
		u.searchIdx = 0
	}
	n := u.searchMatches[u.searchIdx]
	u.searchIdx = (u.searchIdx + 1) % len(u.searchMatches)
	needLayout := false
	if !u.isolate && !u.linked && !u.groups[n.Group] {
		u.groups[n.Group] = true
		needLayout = true
	}
	u.pushHistorySelected(n.ID)
	u.selected = n.ID
	u.inspScroll = 0
	if needLayout || u.isolate || u.linked {
		u.rebuildLayout(false)
	}
	u.focusSelection(0.88)
	u.status = fmt.Sprintf("Match %d/%d: %s (%s). Enter for next.", (u.searchIdx+len(u.searchMatches)-1)%len(u.searchMatches)+1, len(u.searchMatches), n.Label, n.Title)
}

func (u *UI) pushHistorySelected(newID string) {
	if u.selected != "" && u.selected != newID {
		u.history = append(u.history, u.selected)
		if len(u.history) > 30 {
			u.history = u.history[len(u.history)-30:]
		}
	}
}

func (u *UI) reload() {
	start := time.Now()
	opts := collect.Options{Root: u.opts.Root, DisableCommands: u.opts.NoCommands}
	if u.opts.TimeoutSeconds > 0 {
		opts.CommandTimeout = time.Duration(u.opts.TimeoutSeconds) * time.Second
	}
	g := collect.Collect(opts)
	layout.AssignRanks(g)
	u.g = g
	u.lastRefresh = time.Since(start)
	if u.selected != "" && g.Node(u.selected) == nil {
		u.selected = ""
	}
	u.updateSearchMatches()
	u.lay = nil
	u.layKey = ""
	u.rebuildLayout(false)
	if u.selected == "" {
		u.selectFirstVisible()
		if u.isolate {
			u.rebuildLayout(false)
		}
	}
	u.focusSelection(0.0)
	u.inspScroll = 0
	u.status = fmt.Sprintf("Rescanned in %s: %d objects, %d flows (%d warnings).", u.lastRefresh.Round(time.Millisecond), len(g.Nodes), len(g.Edges), len(g.Warnings))
}

func (u *UI) exportFiles() {
	dir := "wire-export"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		u.status = "Export failed: " + err.Error()
		return
	}
	text := render.Text(u.g, render.TextOptions{Color: false, Width: 110, ShowAliases: true})
	js, err := render.JSON(u.g)
	if err != nil {
		u.status = "Export failed: " + err.Error()
		return
	}
	files := map[string][]byte{
		"wire.txt":  []byte(text),
		"wire.json": js,
		"wire.dot":  []byte(render.DOT(u.g)),
		"wire.mmd":  []byte(render.Mermaid(u.g)),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			u.status = "Export failed: " + err.Error()
			return
		}
	}
	abs, _ := filepath.Abs(dir)
	u.status = "Exported text, JSON, DOT and Mermaid to " + abs
}
