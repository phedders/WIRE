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
	"wire/internal/diff"
	"wire/internal/extras"
	"wire/internal/filter"
	"wire/internal/gitstore"
	"wire/internal/layout"
	"wire/internal/logs"
	"wire/internal/model"
	"wire/internal/render"
	"wire/internal/viewlimit"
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

	searchDropMaxRows = 8
)

// Isolation slider stops, from least to most isolated. The levels are
// deliberately ordered: Related is the full closure, Direct its immediate
// neighbourhood, Dependencies the backing data-only support chain, and Only
// the selected object by itself.
const (
	isolationOff = iota
	isolationRelated
	isolationDirect
	isolationDeps
	isolationOnly
)

const isolationDefault = isolationDirect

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
	Delta   float64 // wheel steps (+ = wheel up / away from user)
	Shift   bool
	Ctrl    bool
	Right   bool // right mouse button (EvDown)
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
	actIsolation
	actIsolationPill
	actModulePriority
	actSysOpen
	actSysClose
	actSysToggle
	actSysZoom
	actSubsystemPill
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
	actSearchResult
	actBack
	actReload
	actExport
	actExportView
	actContextClose
	actContextAction
	actHelp
	actHelpClose
	actViewOpen
	actViewClose
	actLimitMore
	actLimitAll
	actLimitAuto
	actViewSelect
	actFilterOpen
	actFilterMenuClose
	actFilterMenuSelect
	actFilterEditorClose
	actFilterClear
	actFilterRemove
	actFilterToggle
	actHistoryOpen
	actHistoryClose
	actHistoryCommit
	actHistoryBase
	actHistoryDiff
	actCompareOpen
	actCompareClose
	actCompareBranch
	actCompareBase
	actDiffClose
	actExtrasOpen
	actExtrasClose
	actExtrasItem
	actExtrasFormat
	actLogOpen
	actLogClose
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

type tooltip struct {
	title string
	body  string
}

type hitRegion struct {
	r             rect
	action        action
	arg           string
	idx           int
	tip           tooltip
	filterField   string
	filterDisplay string
	filterValue   string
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

	groups        map[string]bool
	flow          string
	isolation     int  // isolationOff .. isolationOnly
	isolationLast int  // last non-off stop, restored by the i key
	flipModules   bool // driver priority: logical -> module -> hardware when true
	linked        bool
	spacing       float64
	nodeLimit     int // 0 auto (viewlimit.DefaultLimit), <0 unlimited, >0 explicit cap

	limitTotal     int
	limitShown     int
	limitHidden    int
	limitEffective int

	subsystem   string          // active subsystem zoom ID ("" = none)
	sysMenuOpen bool            // subsystem tree selector overlay open
	sysCursor   string          // tree node under the selector cursor
	sysExpanded map[string]bool // expanded tree nodes
	sysOffset   int             // top visible row in the selector

	gitRepo         string
	gitCommit       string // resolved commit hash of the displayed snapshot
	historyCommits  []gitstore.Commit
	historyOpen     bool
	historyQuery    string
	historySel      int
	historyOffset   int
	historyBase     string
	historyDiffPick bool

	compareOpen     bool
	compareBranches []gitstore.Branch
	compareQuery    string
	compareSel      int
	compareOffset   int
	compareBase     string

	diffOpen      bool
	diffReport    *diff.Report
	diffScroll    int
	diffVisible   int
	diffMaxScroll int
	diffLines     []extraLine
	diffWidth     int

	extras           []extras.Data
	extrasOpen       bool
	extrasSel        int
	extrasFormat     string // "" = auto, else text/markdown/json/yaml/toml
	extrasScroll     int
	extrasListOffset int
	extrasLayoutKey  string
	extrasLines      []extraLine
	extrasVisible    int

	logOpen      bool
	logKind      string
	logView      logs.View
	logLines     []extraLine
	logLayoutKey string
	logScroll    int
	logVisible   int
	logViewH     float64

	selected    string
	noSelection bool // user explicitly deselected; keep selection empty across relayouts
	hovered     string
	hoverKey    string

	search           string
	searchFocused    bool
	searchMatches    []*model.Node
	searchSel        int  // highlighted/selected match index in the search dropdown
	searchDropOffset int  // first visible dropdown row
	searchBox        rect // search field rectangle from the last toolbar render
	searchDropRect   rect // dropdown card rectangle from the last render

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

	chooser        *chooserState
	contextNode    string
	contextX       float64
	contextY       float64
	contextBox     rect
	helpOpen       bool
	helpFirstUse   bool
	viewMenuOpen   bool
	viewMenuSel    int
	viewMenuOffset int

	filters            []filter.Filter
	filterMenuOpen     bool
	filterMenuField    string
	filterMenuDisplay  string
	filterMenuValue    string
	filterMenuX        float64
	filterMenuY        float64
	filterMenuBox      rect
	filterMenuSel      int
	filterEditorOpen   bool
	filterEditorSel    int
	filterEditorOffset int
	closed             bool

	dragging          bool
	dragStartX        float64
	dragStartY        float64
	dragTX            float64
	dragTY            float64
	mouseDown         bool
	draggingSlider    bool
	draggingIsolation bool
	isolationRect     rect
	lastMouseX        float64
	lastMouseY        float64

	status       string
	lastRefresh  time.Duration
	fonts        *typefaces
	snapshot     bool
	debug        bool
	saveSettings bool
	settingsPath string
	trail        []*model.Node
	edgeCache    *edgeCache
	edgeGeoms    []edgeGeom
	edgeGeomKey  edgeCacheKey
	trailRects   []struct {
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
		flow: model.FlowAll, isolationLast: isolationDefault, flipModules: opts.FlipModuleChain,
		spacing: spacingDefault, fonts: f, snapshot: opts.SnapshotPath != "",
		saveSettings: opts.saveSettings && opts.SnapshotPath == "", settingsPath: opts.settingsPath,
		groups: map[string]bool{
			model.GroupHardware: true, model.GroupBoot: true, model.GroupStorage: true, model.GroupNetwork: true,
			model.GroupTTY: true, model.GroupFilesystem: true, model.GroupAudio: true,
			model.GroupModules: false, model.GroupServices: false, model.GroupProcesses: false,
			model.GroupVirtualization: false, model.GroupSockets: false, model.GroupOpenFiles: false, model.GroupPackages: false, model.GroupNaming: false,
		},
		gitRepo:        opts.GitRepo,
		gitCommit:      opts.gitCurrentCommit,
		historyCommits: append([]gitstore.Commit(nil), opts.gitCommits...),
		extras:         append([]extras.Data(nil), opts.extrasData...),
	}
	if u.gitRepo != "" {
		if len(u.historyCommits) == 0 {
			if commits, err := gitstore.ListCommits(u.gitRepo); err == nil {
				u.historyCommits = commits
			}
		}
		if u.gitCommit == "" && opts.GitCommit != "" {
			if loaded, err := gitstore.Load(u.gitRepo, opts.GitCommit); err == nil {
				u.gitCommit = loaded.Commit.Hash
			}
		}
	}
	// Persistent preferences supplied by run() (or tests) override defaults.
	if len(opts.InitialGroups) > 0 {
		for _, grp := range model.GroupOrder {
			if v, ok := opts.InitialGroups[grp]; ok {
				u.groups[grp] = v
			}
		}
	}
	if opts.InitialFlow != "" {
		switch opts.InitialFlow {
		case model.FlowAll, model.FlowData, model.FlowInfo:
			u.flow = opts.InitialFlow
		}
	}
	if opts.InitialSpacing > 0 {
		u.spacing = clampSpacing(opts.InitialSpacing)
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
	if opts.ResetSettings {
		u.status = "Preferences reset to defaults."
	} else if opts.restoredSettings {
		if u.status == "" {
			u.status = "Preferences restored."
		} else {
			u.status += " Preferences restored."
		}
	}
	if u.gitRepo != "" {
		if opts.Compare && !u.snapshot {
			u.openCompare()
		} else if opts.GitCommit == "" && !u.snapshot {
			u.openHistory()
		} else if c := u.currentHistoryCommit(); c != nil {
			u.status = fmt.Sprintf("Snapshot %s — %s (%d objects, %d flows). Press h for history.", c.Short, c.Subject, len(u.g.Nodes), len(u.g.Edges))
		}
	}
	if opts.firstUse && !u.snapshot && !u.historyOpen {
		u.helpOpen = true
		u.helpFirstUse = true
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
		case "boot", "bios", "firmware", "boot-bios":
			u.groups[model.GroupBoot] = true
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
		case "services", "svc", "units", "systemd":
			u.groups[model.GroupServices] = true
		case "processes", "process", "procs", "pids":
			u.groups[model.GroupProcesses] = true
		case "modules", "mods":
			u.groups[model.GroupModules] = true
		case "virtualization", "virt", "vms", "vm", "containers", "container", "cts", "ct":
			u.groups[model.GroupVirtualization] = true
		case "sockets", "socket", "sock", "netsockets":
			u.groups[model.GroupSockets] = true
		case "openfiles", "openfile", "fd", "fds":
			u.groups[model.GroupOpenFiles] = true
		case "packages", "package", "pkg", "pkgs", "dpkg", "rpm", "apk", "pacman", "opkg":
			u.groups[model.GroupPackages] = true
		case "aliases", "alias", "naming":
			u.groups[model.GroupNaming] = true
		}
	}
}

// Close asks the backend event loop to exit and persists GUI preferences.
func (u *UI) Close() {
	if u.closed {
		return
	}
	u.closed = true
	u.persistSettings()
}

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

// isolationLevelName returns the full display name of an isolation stop.
func isolationLevelName(level int) string {
	switch level {
	case isolationRelated:
		return "Related"
	case isolationDirect:
		return "Direct"
	case isolationDeps:
		return "Dependencies"
	case isolationOnly:
		return "Only selected"
	}
	return "Off"
}

// isolationLevelShort returns the compact label used on the slider ticks and
// in the isolated-view pill.
func isolationLevelShort(level int) string {
	switch level {
	case isolationRelated:
		return "Related"
	case isolationDirect:
		return "Direct"
	case isolationDeps:
		return "Deps"
	case isolationOnly:
		return "Only"
	}
	return "Off"
}

// parseIsolationSpec reads snapshot isolation values: stop names or the
// numeric stops 0..4.
func parseIsolationSpec(v string) (int, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "0", "off", "none":
		return isolationOff, true
	case "1", "related", "closure", "all":
		return isolationRelated, true
	case "2", "direct", "links":
		return isolationDirect, true
	case "3", "deps", "dependencies", "dependency", "upstream":
		return isolationDeps, true
	case "4", "only", "selected", "only-selected", "self":
		return isolationOnly, true
	}
	return isolationOff, false
}

// containmentEdge reports whether an upstream edge only expresses placement
// in a containing hierarchy (parent mount -> submount, network namespace ->
// interface) rather than a dependency of the selected object. Dependency
// isolation traverses through start nodes without dragging in the whole
// parent filesystem or namespace.
func containmentEdge(e *model.Edge) bool {
	return e.Kind == "mount-parent" || e.Kind == "netns"
}

// edgeMatches reports whether an edge should be drawn in the current view.
// Normally the active flow lens decides; at the Dependencies isolation stop
// the backing data chain is always shown (even when the Info lens is active)
// so the dependency graph stays connected.
func (u *UI) edgeMatches(e *model.Edge) bool {
	if model.FlowMatch(e, u.flow) {
		return true
	}
	return u.isolation == isolationDeps && e.Class == model.ClassData && !containmentEdge(e)
}

// closureSet returns the selected object plus every object reachable by
// following outgoing edges downstream and incoming edges upstream in the
// active flow lens. It always computes the closure, regardless of Linked.
func (u *UI) closureSet() map[string]bool {
	if u.selected == "" || u.g == nil {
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

// relevantSet returns every object relevant to the selected object under the
// active flow lens when the Linked selector is on. It returns nil otherwise.
func (u *UI) relevantSet() map[string]bool {
	if !u.linked {
		return nil
	}
	return u.closureSet()
}

// directSet returns the selected object plus every direct upstream and
// downstream neighbour in the active flow lens.
func (u *UI) directSet() map[string]bool {
	if u.selected == "" || u.g == nil {
		return nil
	}
	set := map[string]bool{u.selected: true}
	for _, nb := range u.g.Upstream(u.selected, u.flow) {
		if nb.Node != nil {
			set[nb.Node.ID] = true
		}
	}
	for _, nb := range u.g.Downstream(u.selected, u.flow) {
		if nb.Node != nil {
			set[nb.Node.ID] = true
		}
	}
	return set
}

// dependencyNeighbors returns the backing objects that directly feed id in the
// Dependencies view. Normal data edges are followed upstream (incoming). The
// module-provides chain is special: its physical backing order is always
// logical -> driver module -> hardware, regardless of the display priority.
// In default HW→MOD mode that chain points upstream, so incoming edges work; in
// flipped MOD→HW mode those edges point downstream, so they are followed via
// OutEdges instead and incoming module-provides edges (from logical clients)
// are skipped.
func (u *UI) dependencyNeighbors(id string) []string {
	var out []string
	for _, e := range u.g.InEdges(id) {
		if e.Class != model.ClassData || containmentEdge(e) {
			continue
		}
		if u.flipModules && e.Kind == "module-provides" {
			continue
		}
		out = append(out, e.From)
	}
	if u.flipModules {
		for _, e := range u.g.OutEdges(id) {
			if e.Class != model.ClassData || containmentEdge(e) || e.Kind != "module-provides" {
				continue
			}
			out = append(out, e.To)
		}
	}
	return out
}

// dependencySet returns the selected object plus its backing data-only
// dependency chain. Info/alias edges are ignored, downstream consumers are
// excluded, and containment edges (parent mounts and network namespaces) are
// not followed so a mount does not drag in the filesystem it is mounted under.
// The traversal passes through filesystem nodes so their backing devices,
// buses and driver modules are reached. Module edges follow the physical
// logical -> module -> hardware dependency order in both priority modes, so
// flipping MOD→HW never hides the driver modules or hardware.
func (u *UI) dependencySet() map[string]bool {
	if u.selected == "" || u.g == nil {
		return nil
	}
	set := map[string]bool{u.selected: true}
	stack := []string{u.selected}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, next := range u.dependencyNeighbors(id) {
			if set[next] || u.g.Node(next) == nil {
				continue
			}
			set[next] = true
			stack = append(stack, next)
		}
	}
	return set
}

func unionSets(a, b map[string]bool) map[string]bool {
	out := make(map[string]bool, len(a)+len(b))
	for id := range a {
		out[id] = true
	}
	for id := range b {
		out[id] = true
	}
	return out
}

// isolationBaseSet is the scope of an isolation stop before Linked is added.
func (u *UI) isolationBaseSet(level int) map[string]bool {
	if level <= isolationOff || u.selected == "" || u.g == nil {
		return nil
	}
	switch level {
	case isolationRelated:
		return u.closureSet()
	case isolationDirect:
		return u.directSet()
	case isolationDeps:
		return u.dependencySet()
	case isolationOnly:
		return map[string]bool{u.selected: true}
	}
	return nil
}

// effectiveIsolationSet is the actual visible set for an isolation stop. The
// Linked selector is additive: when it is on, the full relevant closure is
// unioned into the isolation scope (so Direct + Linked is the closure, as
// before the slider existed).
func (u *UI) effectiveIsolationSet(level int) map[string]bool {
	set := u.isolationBaseSet(level)
	if set == nil {
		return nil
	}
	if u.linked {
		set = unionSets(set, u.closureSet())
	}
	return set
}

// isolationCountFor returns the number of non-selected objects at a stop.
func (u *UI) isolationCountFor(level int) int {
	set := u.effectiveIsolationSet(level)
	if len(set) == 0 {
		return 0
	}
	return len(set) - 1
}

// isolationScopeCount returns the number of objects shown alongside the
// selected object at the current slider stop.
func (u *UI) isolationScopeCount() int {
	return u.isolationCountFor(u.isolation)
}

// directNeighbourCount returns the number of unique direct neighbours of the
// selected object in the active flow lens.
func (u *UI) directNeighbourCount() int {
	if u.selected == "" || u.g == nil {
		return 0
	}
	seen := map[string]bool{u.selected: true}
	add := func(nb model.Neighbor) {
		if nb.Node != nil {
			seen[nb.Node.ID] = true
		}
	}
	for _, nb := range u.g.Upstream(u.selected, u.flow) {
		add(nb)
	}
	for _, nb := range u.g.Downstream(u.selected, u.flow) {
		add(nb)
	}
	return len(seen) - 1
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
	key := fmt.Sprintf("%s|spacing:%.3f|flip:%v|sub:%s|filters:%s|limit:%d", u.groupKey(), u.spacing, u.flipModules, u.subsystem, filter.Signature(u.filters), u.nodeLimit)
	if u.isolation > isolationOff {
		// The isolated scope depends on the slider stop, the selected object,
		// whether Linked adds the closure, and the active flow lens.
		key += fmt.Sprintf("|isolate:%d:%s", u.isolation, u.selected)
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
		subAllow := u.subsystemSet()
		filterAllow := filter.AllowedSet(u.g, u.filters)
		// Build the ordered candidate list for the active scope and apply the
		// soft node budget before layout. The layout call below intersects this
		// with its existing groups/allow/filter masks, so all modes share the
		// same limiter while keeping the selected object visible.
		var scoped func(*model.Node) bool
		if u.isolation > isolationOff {
			allow := u.effectiveIsolationSet(u.isolation)
			if subAllow != nil {
				allow = intersectSets(allow, subAllow)
			}
			scoped = func(n *model.Node) bool { return allow[n.ID] }
		} else if u.linked {
			allow := map[string]bool{}
			if subAllow != nil {
				if cs := u.closureSet(); len(cs) > 0 {
					allow = intersectSets(cs, subAllow)
				} else {
					allow = subAllow
				}
			} else {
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
			}
			scoped = func(n *model.Node) bool { return allow[n.ID] }
		} else if subAllow != nil {
			scoped = func(n *model.Node) bool { return subAllow[n.ID] }
		} else {
			scoped = func(n *model.Node) bool {
				if n.Group == model.GroupNaming {
					return includeAliases
				}
				return groups[n.Group]
			}
		}
		priority := map[string]bool{}
		for _, m := range u.searchMatches {
			if m != nil {
				priority[m.ID] = true
			}
		}
		if u.selected != "" {
			for id := range u.directSet() {
				if id != u.selected {
					priority[id] = true
				}
			}
		}
		var candidates []*model.Node
		for _, n := range u.g.Nodes {
			if !filter.Allowed(u.filters, n) || !scoped(n) {
				continue
			}
			candidates = append(candidates, n)
		}
		limitRes := viewlimit.Apply(candidates, u.nodeLimit, u.selected, priority)
		u.limitTotal = limitRes.Total
		u.limitShown = limitRes.Shown
		u.limitHidden = limitRes.Hidden
		u.limitEffective = limitRes.Limit
		var limitAllow map[string]bool
		if limitRes.Hidden > 0 {
			limitAllow = limitRes.Allowed
		}
		extraAllow := filterAllow
		if limitAllow != nil {
			if extraAllow == nil {
				extraAllow = limitAllow
			} else {
				merged := make(map[string]bool, len(extraAllow))
				for id := range extraAllow {
					if limitAllow[id] {
						merged[id] = true
					}
				}
				extraAllow = merged
			}
		}
		if u.isolation > isolationOff {
			// Isolation shows only the scope selected by the slider, with
			// group chips suspended. The Linked selector is additive and unions
			// in the full relevant closure. A subsystem zoom intersects the scope.
			groups = nil
			includeAliases = true
			allow := u.effectiveIsolationSet(u.isolation)
			if subAllow != nil {
				allow = intersectSets(allow, subAllow)
			}
			u.lay = layout.ComputeFilteredSpacingWithFilter(u.g, groups, includeAliases, allow, extraAllow, u.spacing)
		} else if u.linked {
			// Linked selector: keep everything allowed by the group chips and
			// add the selected object's full relevant closure, even when those
			// objects belong to groups whose chips are currently off. With a
			// subsystem zoom active, group chips are suspended and the closure
			// is intersected with the subsystem.
			allow := map[string]bool{}
			if subAllow != nil {
				if cs := u.closureSet(); len(cs) > 0 {
					allow = intersectSets(cs, subAllow)
				} else {
					// No selected object for a closure: show the subsystem
					// branch itself rather than an empty map.
					allow = subAllow
				}
			} else {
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
			}
			u.lay = layout.ComputeFilteredSpacingWithFilter(u.g, nil, true, allow, extraAllow, u.spacing)
		} else if subAllow != nil {
			// Subsystem zoom: only objects in the selected /sys-modeled
			// subsystem; group chips are suspended.
			u.lay = layout.ComputeFilteredSpacingWithFilter(u.g, nil, true, subAllow, extraAllow, u.spacing)
		} else {
			u.lay = layout.ComputeFilteredSpacingWithFilter(u.g, groups, includeAliases, nil, extraAllow, u.spacing)
		}
		u.layKey = key
	}
	if u.selected != "" {
		// The layout position is authoritative in every mode (group chips,
		// Linked, isolation and subsystem zoom): if the selected object is not
		// in the computed scope, pick the first visible object instead.
		if u.g.Node(u.selected) == nil {
			u.selected = ""
		} else if _, ok := u.lay.Pos[u.selected]; !ok {
			u.selected = ""
		}
	}
	if u.selected == "" && !u.noSelection {
		u.selectFirstVisibleNoRender()
		if (u.linked || u.subsystem != "") && u.isolation == isolationOff && u.selected != "" && u.layKey != u.layoutKey() {
			// The first selected object brings its closure/subsystem scope into
			// the layout (and changes the layout key).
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
	if u.lay == nil {
		return
	}
	order := []string{model.GroupStorage, model.GroupFilesystem, model.GroupNetwork, model.GroupSockets, model.GroupTTY, model.GroupAudio, model.GroupHardware, model.GroupBoot, model.GroupServices, model.GroupPackages, model.GroupVirtualization, model.GroupOpenFiles, model.GroupModules, model.GroupNaming}
	focused := u.isolation > isolationOff || u.linked || u.subsystem != ""
	for _, grp := range order {
		if !focused && !u.groups[grp] {
			continue
		}
		for _, n := range u.g.Nodes {
			if n.Group != grp {
				continue
			}
			if _, ok := u.lay.Pos[n.ID]; ok {
				u.selected = n.ID
				return
			}
		}
	}
	for _, n := range u.g.Nodes {
		if _, ok := u.lay.Pos[n.ID]; ok {
			u.selected = n.ID
			return
		}
	}
}

func (u *UI) selectFirstVisible() {
	u.selectFirstVisibleNoRender()
	if u.selected != "" {
		u.noSelection = false
	}
}

func (u *UI) isVisible(n *model.Node) bool {
	if n == nil || u.lay == nil {
		return false
	}
	_, ok := u.lay.Pos[n.ID]
	if !ok {
		return false
	}
	if u.isolation > isolationOff || u.linked || u.subsystem != "" {
		// In isolation, linked and subsystem-zoom modes the layout position is
		// authoritative: objects may be visible despite their group chip being off.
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

// focusSelection frames the selected object: while isolated the whole scoped
// set is fitted so no object is clipped; otherwise the view centres on the
// selection at no less than minScale.
func (u *UI) focusSelection(minScale float64) {
	if u.selected == "" {
		u.fitView()
		return
	}
	if u.isolation > isolationOff {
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
		u.Close()
	case EvKey:
		u.handleKey(ev)
	case EvDown:
		if ev.Right {
			u.handleRightClick(ev.X, ev.Y)
		} else {
			u.handleDown(ev.X, ev.Y)
		}
	case EvUp:
		u.mouseDown = false
		u.dragging = false
		u.draggingSlider = false
		u.draggingIsolation = false
		u.updateHover(ev.X, ev.Y)
	case EvMotion:
		u.handleMotion(ev.X, ev.Y)
	case EvWheel:
		u.handleWheel(ev.X, ev.Y, ev.Delta, ev.Shift, ev.Ctrl)
	case EvEnter:
		u.handleMotion(ev.X, ev.Y)
	case EvLeave:
		u.hovered = ""
		u.hoverKey = ""
	}
}

// eventKey canonicalizes shifted-letter key events. Wayland/X11 backends emit
// the lowercase physical key name plus the shifted printable rune (for example
// Key="f", Runes="F" for Shift+F), while shortcuts are written as uppercase
// keys or explicit shift+<letter> bindings.
func eventKey(ev Event) string {
	key := ev.Key
	rs := []rune(ev.Runes)
	if len(rs) == 1 && rs[0] >= 'A' && rs[0] <= 'Z' && key == string(rs[0]+32) {
		return string(rs[0])
	}
	return key
}

func (u *UI) handleKey(ev Event) {
	key := eventKey(ev)
	ev.Key = key
	if u.contextNode != "" {
		if key == "escape" {
			u.closeContextMenu()
			return
		}
		u.closeContextMenu()
	}
	if u.filterMenuOpen {
		u.handleFilterMenuKey(ev)
		return
	}
	if u.filterEditorOpen {
		u.handleFilterEditorKey(ev)
		return
	}
	if u.viewMenuOpen {
		u.handleViewMenuKey(ev)
		return
	}
	if u.logOpen {
		u.handleLogKey(ev)
		return
	}
	if u.diffOpen {
		u.handleDiffKey(ev)
		return
	}
	if u.extrasOpen {
		u.handleExtrasKey(ev)
		return
	}
	if u.compareOpen {
		u.handleCompareKey(ev)
		return
	}
	if u.historyOpen {
		u.handleHistoryKey(ev)
		return
	}
	if u.helpOpen {
		if key == "escape" || key == "return" || key == "?" || key == "q" {
			u.helpOpen = false
			u.helpFirstUse = false
		}
		return
	}
	if u.sysMenuOpen {
		u.handleSysMenuKey(key)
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
			u.clearSearch()
		case "return":
			if len(u.searchMatches) == 0 && strings.TrimSpace(u.search) != "" {
				u.updateSearchMatches()
			}
			if len(u.searchMatches) > 0 {
				u.chooseSearchMatch(u.searchSel)
			}
		case "up":
			u.moveSearchSel(-1)
		case "down":
			u.moveSearchSel(1)
		case "pageup", "pgup", "prior":
			u.moveSearchSel(-5)
		case "pagedown", "pgdown", "next":
			u.moveSearchSel(5)
		case "home":
			if len(u.searchMatches) > 1 {
				u.setSearchSel(0)
				u.status = u.searchDropdownStatus()
			}
		case "end":
			if len(u.searchMatches) > 1 {
				u.setSearchSel(len(u.searchMatches) - 1)
				u.status = u.searchDropdownStatus()
			}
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
		u.Close()
	case "?":
		u.helpOpen = true
		u.helpFirstUse = false
	case "/":
		u.focusSearch()
	case "escape":
		if u.search != "" {
			u.clearSearch()
		} else if u.isolation > isolationOff {
			u.setIsolation(isolationOff)
		} else if u.subsystem != "" {
			u.zoomToSubsystem("all")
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
		if u.isolation > isolationOff {
			u.status = fmt.Sprintf("Flow lens: %s — %s.", flowTitle(u.flow), u.isolationStatus())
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
	case "m":
		u.toggleModulePriority()
	case "s":
		u.openSysMenu()
	case "v":
		u.openViewMenu()
	case "n":
		u.expandNodeLimit()
	case "N", "shift+n":
		u.toggleNodeLimitAll()
	case "F", "shift+f":
		u.openFilterEditor()
	case "h":
		u.openHistory()
	case "D", "shift+d":
		u.openHistoryForDiff()
	case "C", "shift+c":
		u.openCompare()
	case "x":
		u.openExtras()
	case "J", "shift+j":
		u.openLog("journal")
	case "S", "shift+s":
		u.openLog("syslog")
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
		u.status = "Fit: whole visible map. Use + / − or Ctrl+wheel to zoom in; wheel scrolls the canvas."
	case "+", "=", "plus":
		u.zoomCenter(1.22)
	case "-", "minus":
		u.zoomCenter(1 / 1.22)
	case "r":
		u.reload()
	case "e":
		u.exportFiles()
	case "E", "shift+e":
		u.exportVisibleFiles()
	case "return":
		if u.search != "" {
			if len(u.searchMatches) == 0 && strings.TrimSpace(u.search) != "" {
				u.updateSearchMatches()
			}
			if len(u.searchMatches) == 1 {
				u.chooseSearchMatch(0)
			} else if len(u.searchMatches) > 1 {
				// Reopen the results dropdown with the previous selection.
				u.focusSearch()
			}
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

// nodeTooltip builds the hover summary for a graph object.
func (u *UI) nodeTooltip(n *model.Node) tooltip {
	if n == nil {
		return tooltip{}
	}
	body := make([]string, 0, 5)
	if n.Title != "" && n.Title != n.Label {
		body = append(body, n.Title)
	}
	if n.Subtitle != "" {
		body = append(body, n.Subtitle)
	}
	meta := n.Kind + " · " + model.GroupTitles[n.Group] + " · id " + n.ID
	if n.Status != "" {
		meta += " · " + n.Status
	}
	if n.Kind == "alias" {
		desc := n.Attrs["target"]
		if t := u.g.Node(desc); t != nil {
			desc = t.Label + " (" + kindTitle(t.Kind) + ")"
		} else if d := n.Attrs["detail"]; d != "" {
			desc = d
		}
		if desc != "" {
			body = append(body, "Alias of "+desc)
		}
	}
	body = append(body, meta)
	if n.Status == "limited" && n.Attrs["access"] != "" {
		body = append(body, "Limited: "+n.Attrs["access"])
	}
	return tooltip{title: n.Label, body: strings.Join(body, "\n")}
}

// defaultTooltip derives a tooltip for a hit region from its action and the
// current UI state. Custom tips set at addHit time take precedence.
func (u *UI) defaultTooltip(h hitRegion) tooltip {
	if h.tip.title != "" || h.tip.body != "" {
		return h.tip
	}
	switch h.action {
	case actNone:
		return tooltip{}
	case actSelect:
		n := u.g.Node(h.arg)
		if n == nil {
			return tooltip{}
		}
		tip := u.nodeTooltip(n)
		if tip.body != "" {
			tip.body += "\n"
		}
		if h.arg == u.selected {
			tip.body += "Click again to deselect."
		} else {
			tip.body += "Click to select."
		}
		return tip
	case actJump:
		n := u.g.Node(h.arg)
		if n == nil {
			return tooltip{}
		}
		tip := u.nodeTooltip(n)
		if tip.body != "" {
			tip.body += "\n"
		}
		if h.arg == u.selected {
			tip.body += "Click again to deselect."
		} else {
			tip.body += "Click to jump to this object."
		}
		return tip
	case actChoose:
		if u.chooser == nil || h.idx < 0 || h.idx >= len(u.chooser.items) {
			return tooltip{}
		}
		it := u.chooser.items[h.idx]
		if it.Node == nil {
			return tooltip{}
		}
		tip := u.nodeTooltip(it.Node)
		if it.Edge != nil {
			via := it.Edge.Label
			if via == "" {
				via = it.Edge.Kind
			}
			if tip.body != "" {
				tip.body += "\n"
			}
			tip.body += fmt.Sprintf("Reached via %s [%s] · click to jump.", via, it.Edge.Class)
		}
		return tip
	case actUp, actDown:
		label := u.selected
		if n := u.g.Node(u.selected); n != nil {
			label = n.Label
		}
		if h.action == actUp {
			return tooltip{
				title: "Walk upstream",
				body:  fmt.Sprintf("Follow incoming edges from %s in %s flow. One neighbour jumps directly; several open a chooser. Shortcut: u.", label, u.flow),
			}
		}
		return tooltip{
			title: "Walk downstream",
			body:  fmt.Sprintf("Follow outgoing edges from %s in %s flow. One neighbour jumps directly; several open a chooser. Shortcut: d.", label, u.flow),
		}
	case actIsolation:
		title := "Isolation: " + isolationLevelName(u.isolation)
		if u.isolation > isolationOff {
			title += fmt.Sprintf(" · %d object%s", u.isolationScopeCount(), plural(u.isolationScopeCount()))
		}
		return tooltip{
			title: title,
			body: "Drag or click to scale focus: Off → Related (full closure) → Direct (direct links) → Dependencies (backing data chain: devices, buses, modules; module links stay logical → driver → hardware even in MOD→HW; no parent mounts or aliases) → Only selected.\n" +
				"Group chips are paused while isolated. Shortcut: i toggles Off ↔ last stop; Esc exits.",
		}
	case actIsolationPill:
		label := u.selected
		if n := u.g.Node(u.selected); n != nil {
			label = n.Label
		}
		mode := "Isolated (" + isolationLevelShort(u.isolation) + ")"
		if u.linked {
			mode += " + Linked"
		}
		return tooltip{
			title: mode + " · " + label,
			body:  fmt.Sprintf("%d object%s in scope. Click the pill to exit isolation (same as i or Esc).", u.isolationScopeCount(), plural(u.isolationScopeCount())),
		}
	case actModulePriority:
		if u.flipModules {
			return tooltip{
				title: "Driver priority: logical → module → hardware",
				body:  "Module links are flipped: logical device nodes sit upstream of their driver modules, which sit upstream of physical hardware (e.g. ALSA → snd_hda_intel → PCI). Click or press m to restore hardware → module → logical. Same as --flip-module-chain; preserved on Reload.",
			}
		}
		return tooltip{
			title: "Driver priority: hardware → module → logical",
			body:  "Physical hardware sits upstream of its driver modules, which provide logical device nodes (e.g. PCI → snd_hda_intel → ALSA). Click or press m to flip to logical → module → hardware. Same as --flip-module-chain; preserved on Reload.",
		}
	case actSysOpen:
		path := "none"
		if p := u.subsystemPath(); p != "" {
			path = p
		}
		return tooltip{
			title: "Subsystem zoom",
			body:  "Open the /sys-modeled subsystem tree (bus, class, block, fs, firmware, module, dev) to zoom the canvas into a subsystem. Current zoom: " + path + ". Shortcut: s.",
		}
	case actSysToggle:
		if n := findSubsystem(buildSubsystemTree(u.g), h.arg); n != nil {
			action := "Expand"
			if u.sysExpanded[n.ID] {
				action = "Collapse"
			}
			return tooltip{title: action + " " + n.Path, body: fmt.Sprintf("%d object%s under this branch.", n.Count, plural(n.Count))}
		}
		return tooltip{}
	case actSysZoom:
		if n := findSubsystem(buildSubsystemTree(u.g), h.arg); n != nil {
			if n.ID == "all" {
				return tooltip{title: "All systems", body: fmt.Sprintf("Clear the subsystem zoom and show the whole map (%d objects).", n.Count)}
			}
			return tooltip{title: n.Path, body: fmt.Sprintf("%d object%s — click or press Enter to zoom into this subsystem. Group chips are suspended while zoomed; isolation/Linked intersect with it.", n.Count, plural(n.Count))}
		}
		return tooltip{}
	case actSubsystemPill:
		if n := u.subsystemNode(); n != nil {
			return tooltip{title: "Subsystem zoom: " + n.Path, body: fmt.Sprintf("%d object%s in scope. Click the pill, press Esc or choose All systems in the s menu to exit.", u.subsystemObjectCount(), plural(u.subsystemObjectCount()))}
		}
		return tooltip{}
	case actSysClose:
		return tooltip{}
	case actLinked:
		title := "Linked selector: off"
		body := "Keep the selected object and its full relevant closure visible even when group chips are off. Additive to the isolation slider. Shortcut: l."
		if u.linked {
			title = "Linked selector: on"
			body = "The selected object and full relevant closure stay visible regardless of group chips. While isolated, Linked adds the full closure to the selected stop. Click or press l to turn off."
		}
		return tooltip{title: title, body: body}
	case actGroup:
		title := "Toggle " + model.GroupTitles[h.arg] + " group"
		body := "Currently off — click to show these objects."
		if u.groups[h.arg] {
			body = "Currently on — click to hide these objects."
		}
		if u.isolation > isolationOff {
			body += " Group chips are paused while isolation is active."
		}
		if u.subsystem != "" {
			body += " Group chips are paused while subsystem zoom is active."
		}
		return tooltip{title: title, body: body}
	case actAllGroups:
		all := true
		for _, grp := range model.GroupOrder {
			if !u.groups[grp] {
				all = false
				break
			}
		}
		if all {
			return tooltip{title: "All groups", body: "Every system/group is enabled. Click to disable all systems (hide every group)."}
		}
		return tooltip{title: "All groups", body: "Click to enable every system/group, including Services, Processes, VMs & Containers, Sockets, Open Files, Modules, Packages and Aliases."}
	case actFlow:
		switch h.arg {
		case model.FlowData:
			return tooltip{title: "Flow lens: Data", body: "Follow data/logical edges only (hardware, storage, network, audio, modules); alias/info edges are hidden. Shortcut: f cycles All → Data → Info."}
		case model.FlowInfo:
			return tooltip{title: "Flow lens: Info", body: "Follow informational alias/reference edges only (alias → target). Shortcut: f cycles All → Data → Info."}
		}
		return tooltip{title: "Flow lens: All", body: "Follow both data/logical and informational alias edges. Shortcut: f cycles All → Data → Info."}
	case actSearchFocus:
		return tooltip{title: "Search", body: "Click or press /, then type to match ids, labels, titles, kinds, attributes, UUIDs, IPs, mountpoints and more. When several objects match, a dropdown appears: use ↑↓/PgUp/PgDn and Enter, or click a row to select one. With one match, Enter selects it. Esc clears. Tooltips are hidden while the search box is focused."}
	case actSearchClear:
		return tooltip{title: "Clear search", body: "Clear the current search query. Shortcut: Esc."}
	case actSearchResult:
		if h.idx >= 0 && h.idx < len(u.searchMatches) {
			tip := u.nodeTooltip(u.searchMatches[h.idx])
			if tip.body != "" {
				tip.body += "\n"
			}
			tip.body += fmt.Sprintf("Match %d/%d — click to select this object.", h.idx+1, len(u.searchMatches))
			return tip
		}
		return tooltip{title: "Search result", body: "Click to select this search match."}
	case actZoomIn:
		return tooltip{title: "Zoom in", body: "Zoom in around the canvas centre. Shortcuts: + or =. Ctrl+wheel up over the canvas zooms at the pointer."}
	case actZoomOut:
		return tooltip{title: "Zoom out", body: "Zoom out around the canvas centre. Shortcuts: −. Ctrl+wheel down over the canvas zooms at the pointer."}
	case actFit:
		return tooltip{title: "Fit map", body: "Fit the whole visible map (or isolated scope) into the canvas. Shortcuts: 0 or Home."}
	case actBack:
		return tooltip{title: "Back", body: "Return to the previous selection (up to 30 steps of history). Shortcut: Backspace."}
	case actReload:
		if u.gitRepo != "" {
			return tooltip{title: "Reload snapshot", body: fmt.Sprintf("Reload snapshot %s from the history repository, keeping selection, lens, selectors and spacing where possible. Shortcut: r.", shortCommit(u.gitCommit))}
		}
		return tooltip{title: "Reload", body: "Rescan the live system and rebuild the map, keeping selection, lens, selectors and spacing where possible. Shortcut: r."}
	case actCompareOpen:
		if u.gitRepo != "" {
			return tooltip{title: "Branch compare", body: fmt.Sprintf("Open the branch comparison picker for %s (%d branches). Select two branches to show and highlight their snapshot differences. Shortcut: C.", u.gitRepo, len(u.compareBranches))}
		}
		return tooltip{title: "Branch compare", body: "No Git history repository loaded. Start with --git DIR to compare branches."}
	case actCompareClose:
		return tooltip{title: "Close branch compare", body: "Close the branch comparison picker. Shortcut: Esc or C."}
	case actCompareBranch:
		return tooltip{title: "Compare branch", body: "Select this branch as the compare base, or compare it with the selected base branch."}
	case actCompareBase:
		return tooltip{title: "Set compare base", body: "Mark the highlighted branch as the compare base (also b)."}
	case actHistoryOpen:
		if u.gitRepo != "" {
			return tooltip{title: "Snapshot history", body: fmt.Sprintf("Open the searchable commit picker for %s (%d commits). Type to filter by hash, date, author or subject; Enter loads the highlighted snapshot. Shortcut: h.", u.gitRepo, len(u.historyCommits))}
		}
		return tooltip{title: "Snapshot history", body: "No Git history repository loaded. Start with --git DIR to explore snapshots."}
	case actExport:
		return tooltip{title: "Export", body: "Write the full graph as wire.txt, wire.json, wire.dot and wire.mmd to ./wire-export/. Shortcut: e."}
	case actExportView:
		return tooltip{title: "Export visible view", body: "Write only the objects and edges currently visible on the canvas (respecting groups, flow lens, Linked, isolation, subsystem zoom and search scope) as wire-view.txt, wire-view.json, wire-view.dot and wire-view.mmd to ./wire-export/. Shortcut: Shift+E."}
	case actContextClose:
		return tooltip{title: "Close menu", body: "Click outside the context menu or press Esc to close it."}
	case actContextAction:
		return tooltip{title: "Menu action", body: "Click to run this action."}
	case actLimitMore:
		next := viewlimit.NextLimit(u.nodeLimit, u.limitTotal)
		more := fmt.Sprintf("+%d", viewlimit.Step)
		if next < 0 {
			more = "show every remaining object"
		}
		return tooltip{title: "Expand object limit", body: fmt.Sprintf("Show %s more of the %d objects in this view (currently %d shown, %d hidden). Shortcut: n.", more, u.limitTotal, u.limitShown, u.limitHidden)}
	case actLimitAll:
		return tooltip{title: "Show all objects", body: fmt.Sprintf("Remove the node limit and show all %d objects in this view. Shortcut: N (toggles all/auto).", u.limitTotal)}
	case actLimitAuto:
		return tooltip{title: "Auto limit", body: fmt.Sprintf("Return to the automatic %d-object view budget. Shortcut: N (toggles all/auto).", viewlimit.DefaultLimit)}
	case actHelp:
		return tooltip{title: "Help & flow model", body: "Open the key reference and flow-model overlay. Shortcut: ?."}
	case actHelpClose:
		return tooltip{title: "Close help", body: "Close the help overlay. Shortcut: Esc, Enter or ?."}
	case actHistoryClose:
		return tooltip{title: "Close snapshot history", body: "Close the commit picker without changing the displayed snapshot. Shortcut: Esc."}
	case actHistoryCommit:
		return tooltip{title: "Load snapshot", body: "Load this commit and rebuild the map."}
	case actHistoryBase:
		return tooltip{title: "Set diff base", body: "Mark the highlighted commit as the base for comparison (also Ctrl+B)."}
	case actHistoryDiff:
		return tooltip{title: "Diff commits", body: "Open the snapshot diff overlay comparing the diff base (or current snapshot) with the highlighted commit (also Ctrl+D)."}
	case actDiffClose:
		return tooltip{title: "Close diff", body: "Close the snapshot diff overlay and return to the current snapshot. Shortcut: Esc or D."}
	case actExtrasOpen:
		if len(u.extras) > 0 {
			return tooltip{title: "Extra command data", body: fmt.Sprintf("View %d command output%s saved with this git snapshot (text, Markdown, JSON, YAML or TOML). Shortcut: x.", len(u.extras), plural(len(u.extras)))}
		}
		return tooltip{title: "Extra command data", body: "No command outputs are stored with this snapshot. Create them with --extra-commands when committing with --format git."}
	case actLogOpen:
		kind, key := "Journal", "J"
		if h.arg == "syslog" {
			kind, key = "Syslog scan", "S"
		}
		if n := u.g.Node(u.selected); logs.IsTarget(n) {
			return tooltip{title: kind + " · " + n.Label, body: fmt.Sprintf("Open the %s pager for this systemd unit. Shortcut: %s.", strings.ToLower(kind), key)}
		}
		return tooltip{title: kind, body: fmt.Sprintf("Select a systemd service or socket unit in Services first, then click this button or press %s.", key)}
	case actLogClose:
		return tooltip{title: "Close log pager", body: "Click or press Esc to close the journal/syslog pager."}
	case actExtrasClose:
		return tooltip{title: "Close extra data", body: "Close the extra command data viewer. Shortcut: Esc or x."}
	case actExtrasItem:
		if h.idx >= 0 && h.idx < len(u.extras) {
			it := u.extras[h.idx]
			return tooltip{title: "Command output: " + it.ID, body: fmt.Sprintf("%s\nformat: %s · exit %d · %d ms · %d bytes", it.Command, it.Format, it.ExitCode, it.DurationMS, it.Bytes)}
		}
		return tooltip{title: "Command output", body: "Click to view this command output."}
	case actExtrasFormat:
		label := h.arg
		if label == "" {
			label = "Auto-detect"
		}
		return tooltip{title: "View format: " + label, body: "Reinterpret this command output in the selected format. Shortcut: t cycles Auto → Text → Markdown → JSON → YAML → TOML."}
	case actFilterOpen:
		return tooltip{title: "Field filters", body: fmt.Sprintf("%d active whitelist/blacklist filter(s). Click or press F to open the filter editor.", len(u.filters))}
	case actFilterMenuClose:
		return tooltip{title: "Close filter menu", body: "Click outside or press Esc to close the filter menu."}
	case actFilterMenuSelect:
		return tooltip{title: "Filter action", body: "Apply this whitelist/blacklist filter action."}
	case actFilterEditorClose:
		return tooltip{title: "Close filter editor", body: "Close the filter editor without changing filters."}
	case actFilterClear:
		return tooltip{title: "Clear all filters", body: "Remove every active whitelist and blacklist filter."}
	case actFilterRemove:
		return tooltip{title: "Remove filter", body: "Remove this filter."}
	case actFilterToggle:
		return tooltip{title: "Toggle filter mode", body: "Switch this filter between whitelist and blacklist."}
	case actViewOpen:
		return tooltip{title: "View selector", body: "Open the view selector to jump to one group view or All (Shortcut: v)."}
	case actViewClose:
		return tooltip{title: "Close view selector", body: "Click the backdrop or press Esc/v to return to the map."}
	case actViewSelect:
		return tooltip{title: "Select view", body: "Switch the visible group chips to this view."}
	case actClose:
		return tooltip{title: "Quit WIRE", body: "Close the application. Shortcuts: q, Ctrl+Q or Ctrl+C."}
	case actSpacing:
		body := "Drag or click the track to tighten or spread the layout (0.40×–2.50× base, default 1.60×; 0.05× snap). Node cards keep their size. Tiers (columns) with many objects expand their own spacing automatically so cluttered lines stay readable.\nShortcuts: [ / ] step 0.10×; \\ resets to 1.60×."
		if u.lay != nil && u.lay.AdaptiveScale > 1.0001 {
			body += fmt.Sprintf("\nDense tiers: %d auto-expanded, up to %.2f× the base gap.", u.lay.AdaptiveTiers, u.lay.AdaptiveScale)
		}
		return tooltip{
			title: fmt.Sprintf("Spacing: %.2f×", u.spacing),
			body:  body,
		}
	case actChooserClose:
		return tooltip{}
	}
	return tooltip{}
}

// activeTooltip returns the tooltip for the element under the pointer, or an
// empty tooltip while dragging, in a modal overlay, or outside any hit region.
func (u *UI) activeTooltip() tooltip {
	// While the search box is focused (typing or browsing matches), suppress
	// all tooltips so they cannot cover the query or results dropdown.
	if u.searchFocused {
		return tooltip{}
	}
	if u.hoverKey == "" || u.mouseDown || u.dragging || u.draggingSlider || u.draggingIsolation || u.helpOpen || u.viewMenuOpen || u.filterMenuOpen || u.filterEditorOpen {
		return tooltip{}
	}
	h, ok := u.hitAt(u.lastMouseX, u.lastMouseY)
	if !ok {
		return tooltip{}
	}
	return u.defaultTooltip(h)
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
	if u.draggingIsolation && u.mouseDown {
		u.setIsolationFromX(x)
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
		// Clicking any control outside the search field/clear button/results
		// menu leaves search focus (and closes the results dropdown).
		if h.action != actSearchFocus && h.action != actSearchClear && h.action != actSearchResult && h.action != actNone {
			u.searchFocused = false
		}
		u.runAction(h)
		return
	}
	// Clicking empty space: unfocus search, close overlays, otherwise start pan.
	if u.searchFocused {
		u.searchFocused = false
	}
	if u.helpOpen || u.viewMenuOpen || u.filterMenuOpen || u.filterEditorOpen || u.chooser != nil || u.compareOpen || u.historyOpen || u.extrasOpen || u.logOpen || u.diffOpen {
		return
	}
	c := u.canvasRect()
	if c.contains(x, y) {
		u.dragging = true
		u.dragStartX, u.dragStartY = x, y
		u.dragTX, u.dragTY = u.view.tx, u.view.ty
	}
}

func (u *UI) handleWheel(x, y, delta float64, shift, ctrl bool) {
	if delta == 0 {
		return
	}
	if u.helpOpen {
		return
	}
	if u.filterMenuOpen || u.filterEditorOpen {
		return
	}
	if u.viewMenuOpen {
		step := 1
		if delta > 0 {
			step = -1
		}
		u.moveViewSel(step)
		return
	}
	if u.diffOpen {
		u.scrollDiff(func() int {
			if delta > 0 {
				return -3
			}
			return 3
		}())
		return
	}
	if u.extrasOpen {
		u.scrollExtras(func() int {
			if delta > 0 {
				return -3
			}
			return 3
		}())
		return
	}
	if u.logOpen {
		u.scrollLog(func() int {
			if delta > 0 {
				return -3
			}
			return 3
		}())
		return
	}
	if u.compareOpen {
		u.moveCompareSel(func() int {
			if delta > 0 {
				return -3
			}
			return 3
		}())
		return
	}
	if u.historyOpen {
		u.moveHistorySel(func() int {
			if delta > 0 {
				return -3
			}
			return 3
		}())
		return
	}
	if u.searchDropdownVisible() && u.searchDropRect.contains(x, y) {
		if delta > 0 {
			u.moveSearchSel(-3)
		} else {
			u.moveSearchSel(3)
		}
		return
	}
	if u.sysMenuOpen {
		rows := u.sysRows()
		if len(rows) > 0 {
			idx := u.sysRowIndex(rows, u.sysCursor)
			if idx < 0 {
				idx = 0
			}
			if delta > 0 {
				idx -= 3
			} else {
				idx += 3
			}
			if idx < 0 {
				idx = 0
			}
			if idx >= len(rows) {
				idx = len(rows) - 1
			}
			u.sysCursor = rows[idx].Node.ID
		}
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
	if ctrl {
		u.zoomAt(x, y, math.Pow(1.13, delta))
		return
	}
	if shift {
		u.pan(-delta*54, 0)
		return
	}
	// Default wheel scrolls the canvas pane vertically (wheel up reveals
	// content above; wheel down reveals content below).
	u.pan(0, delta*54)
}

func (u *UI) runAction(h hitRegion) {
	u.status = ""
	switch h.action {
	case actSelect:
		if h.arg == u.selected {
			u.deselectNode()
		} else {
			u.selectNode(h.arg, true, false)
		}
	case actJump:
		if h.arg == u.selected {
			u.deselectNode()
		} else {
			u.selectNode(h.arg, true, true)
		}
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
	case actIsolation:
		u.isolationRect = h.r
		u.draggingIsolation = true
		u.draggingSlider = false
		u.dragging = false
		u.setIsolationFromX(u.lastMouseX)
	case actIsolationPill:
		u.setIsolation(isolationOff)
	case actModulePriority:
		u.toggleModulePriority()
	case actSysOpen:
		u.openSysMenu()
	case actSysClose:
		u.sysMenuOpen = false
	case actSysToggle:
		u.toggleSysExpanded(h.arg)
	case actSysZoom:
		u.zoomToSubsystem(h.arg)
	case actSubsystemPill:
		u.zoomToSubsystem("all")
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
			if u.isolation > isolationOff {
				u.status += " " + u.isolationStatus()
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
		u.focusSearch()
	case actSearchClear:
		u.clearSearch()
		u.searchFocused = true
	case actSearchResult:
		u.chooseSearchMatch(h.idx)
	case actBack:
		u.goBack()
	case actReload:
		u.reload()
	case actExport:
		u.exportFiles()
	case actExportView:
		u.exportVisibleFiles()
	case actContextClose:
		u.closeContextMenu()
	case actContextAction:
		u.runContextAction(h.arg)
	case actLimitMore:
		u.expandNodeLimit()
	case actLimitAll:
		if u.nodeLimit < 0 {
			u.resetNodeLimit()
		} else {
			u.setNodeLimit(-1)
		}
	case actLimitAuto:
		u.resetNodeLimit()
	case actHelp:
		u.helpOpen = true
		u.helpFirstUse = false
	case actHelpClose:
		u.helpOpen = false
		u.helpFirstUse = false
	case actViewOpen:
		u.openViewMenu()
	case actViewClose:
		u.closeViewMenu()
	case actViewSelect:
		u.selectView(h.arg)
	case actFilterOpen:
		u.openFilterEditor()
	case actFilterMenuClose:
		u.closeFilterMenu()
	case actFilterMenuSelect:
		u.runFilterMenuAction(h.arg)
	case actFilterEditorClose:
		u.closeFilterEditor()
	case actFilterClear:
		u.clearFilters()
	case actFilterRemove:
		u.removeFilter(h.idx)
	case actFilterToggle:
		u.toggleFilterMode(h.idx)
	case actCompareOpen:
		u.openCompare()
	case actCompareClose:
		u.closeCompare()
	case actCompareBranch:
		u.chooseCompareBranch(h.arg)
	case actCompareBase:
		u.markCompareBase()
	case actHistoryOpen:
		u.openHistory()
	case actHistoryClose:
		u.historyOpen = false
		u.status = "Snapshot history closed."
	case actHistoryCommit:
		u.loadHistoryCommit(h.arg)
	case actHistoryBase:
		u.markHistoryBase()
	case actHistoryDiff:
		u.diffHistorySelection()
	case actDiffClose:
		u.closeDiff()
	case actExtrasOpen:
		u.openExtras()
	case actExtrasClose:
		u.extrasOpen = false
		u.status = "Extra data viewer closed."
	case actExtrasItem:
		u.selectExtra(h.idx)
	case actExtrasFormat:
		u.setExtrasFormat(h.arg)
	case actLogOpen:
		u.openLog(h.arg)
	case actLogClose:
		u.closeLog()
	case actClose:
		u.Close()
	}
}

type contextItem struct {
	label string
	arg   string
	tip   tooltip
}

func (u *UI) contextItems() []contextItem {
	n := u.g.Node(u.contextNode)
	if n == nil {
		return nil
	}
	items := []contextItem{
		{label: "Select", arg: "select", tip: tooltip{title: "Select object", body: "Select this object, or deselect it if it is already selected."}},
		{label: "Center on canvas", arg: "center", tip: tooltip{title: "Center on canvas", body: "Select this object and centre the canvas view on it."}},
		{label: "Walk upstream", arg: "up", tip: tooltip{title: "Walk upstream", body: "Open the upstream chooser (or jump if there is one neighbour) from this object. Shortcut: u."}},
		{label: "Walk downstream", arg: "down", tip: tooltip{title: "Walk downstream", body: "Open the downstream chooser (or jump if there is one neighbour) from this object. Shortcut: d."}},
	}
	if u.selected == u.contextNode {
		items[0].label = "Deselect"
	}
	if logs.IsTarget(n) {
		items = append(items,
			contextItem{label: "Journal (J)", arg: "journal", tip: tooltip{title: "Journal", body: "Open journalctl output for this systemd unit. Shortcut: J."}},
			contextItem{label: "Syslog (S)", arg: "syslog", tip: tooltip{title: "Syslog", body: "Scan syslog for lines relevant to this systemd unit. Shortcut: S."}},
		)
	}
	items = append(items,
		contextItem{label: "Isolate: Direct", arg: "iso:direct", tip: tooltip{title: "Isolate Direct", body: "Show this object and its direct upstream/downstream neighbours in the active flow lens."}},
		contextItem{label: "Isolate: Related", arg: "iso:related", tip: tooltip{title: "Isolate Related", body: "Show this object and its full relevant closure in the active flow lens."}},
		contextItem{label: "Isolate: Dependencies", arg: "iso:deps", tip: tooltip{title: "Isolate Dependencies", body: "Show this object and its backing data-only dependency chain (devices, buses, modules; containment and aliases excluded)."}},
	)
	if u.isolation > isolationOff {
		items = append(items, contextItem{label: "Stop isolation", arg: "iso:off", tip: tooltip{title: "Stop isolation", body: "Turn isolation off and show the normal group-filtered view again."}})
	}
	linkedLabel := "Turn Linked on"
	if u.linked {
		linkedLabel = "Turn Linked off"
	}
	items = append(items,
		contextItem{label: linkedLabel, arg: "linked", tip: tooltip{title: "Linked selector", body: "Toggle the Linked selector (keeps this object and every relevant object visible). Shortcut: l."}},
		contextItem{label: "Export visible view", arg: "export-view", tip: tooltip{title: "Export visible view", body: "Write the currently visible objects and edges as wire-view.* files to ./wire-export/. Shortcut: Shift+E."}},
	)
	return items
}

func (u *UI) closeContextMenu() {
	u.contextNode = ""
	u.contextBox = rect{}
}

func (u *UI) openContextMenu(id string, x, y float64) {
	if u.g.Node(id) == nil {
		return
	}
	u.contextNode = id
	u.contextX, u.contextY = x, y
	u.searchFocused = false
	u.chooser = nil
	u.helpOpen = false
	u.sysMenuOpen = false
	u.historyOpen = false
	u.extrasOpen = false
	u.logOpen = false
	u.diffOpen = false
	u.viewMenuOpen = false
	u.status = "Menu for " + u.g.Node(id).Label + " — choose an action (Esc closes)."
}

func (u *UI) handleRightClick(x, y float64) {
	if u.filterMenuOpen {
		u.closeFilterMenu()
		return
	}
	if u.contextNode != "" {
		u.closeContextMenu()
		return
	}
	if u.helpOpen || u.viewMenuOpen || u.filterEditorOpen || u.sysMenuOpen || u.chooser != nil || u.historyOpen || u.extrasOpen || u.logOpen || u.diffOpen {
		return
	}
	if h, ok := u.hitAt(x, y); ok {
		if h.filterField != "" {
			u.openFilterMenu(h.filterField, h.filterDisplay, h.filterValue, x, y)
			return
		}
		if (h.action == actSelect || h.action == actJump) && u.g.Node(h.arg) != nil {
			u.openContextMenu(h.arg, x, y)
		}
	}
}

func (u *UI) runContextAction(arg string) {
	id := u.contextNode
	u.closeContextMenu()
	n := u.g.Node(id)
	if n == nil {
		return
	}
	selectIfNeeded := func() {
		if u.selected != id {
			u.selectNode(id, true, false)
		}
	}
	switch arg {
	case "select":
		if u.selected == id {
			u.deselectNode()
		} else {
			u.selectNode(id, true, false)
		}
	case "center":
		u.selectNode(id, true, false)
		u.centerOnNode(id, 0.86)
		u.status = "Centered on " + n.Label + "."
	case "up":
		selectIfNeeded()
		u.openChooser("up")
	case "down":
		selectIfNeeded()
		u.openChooser("down")
	case "journal":
		selectIfNeeded()
		u.openLog("journal")
	case "syslog":
		selectIfNeeded()
		u.openLog("syslog")
	case "iso:direct":
		selectIfNeeded()
		u.setIsolation(isolationDirect)
	case "iso:related":
		selectIfNeeded()
		u.setIsolation(isolationRelated)
	case "iso:deps":
		selectIfNeeded()
		u.setIsolation(isolationDeps)
	case "iso:off":
		u.setIsolation(isolationOff)
	case "linked":
		selectIfNeeded()
		u.toggleLinked()
	case "export-view":
		u.exportVisibleFiles()
	}
}

// deselectNode clears the current selection (clicking the selected object
// again). Linked closure/subsystem zoom stay active; isolation is turned off
// because it needs a selected centre. The empty selection is preserved across
// subsequent relayouts until the user selects an object again.
func (u *UI) deselectNode() {
	if u.selected == "" {
		return
	}
	label := u.selected
	if n := u.g.Node(u.selected); n != nil {
		label = n.Label
	}
	wasIsolated := u.isolation > isolationOff
	u.noSelection = true
	u.selected = ""
	if wasIsolated {
		u.isolation = isolationOff
	}
	u.chooser = nil
	u.helpOpen = false
	u.searchFocused = false
	u.inspScroll = 0
	u.trail = nil
	u.lay = nil
	u.layKey = ""
	u.rebuildLayout(false)
	if wasIsolated {
		u.fitView()
		u.status = fmt.Sprintf("Deselected %s — isolation turned off.", label)
	} else {
		u.status = fmt.Sprintf("Deselected %s. Click an object to select it again.", label)
	}
	u.updateHover(u.lastMouseX, u.lastMouseY)
}

func (u *UI) nodeHiddenFromLayout(id string) bool {
	if u.lay == nil {
		return true
	}
	_, ok := u.lay.Pos[id]
	return !ok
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
	clearedSub := false
	if u.subsystem != "" {
		if node := u.subsystemNode(); node == nil || node.Match == nil || !node.Match(n) {
			u.subsystem = ""
			clearedSub = true
		}
	}
	if u.isolation == isolationOff && !u.linked && u.subsystem == "" && !u.groups[n.Group] {
		u.groups[n.Group] = true
		needLayout = true
	}
	u.selected = id
	u.noSelection = false
	u.chooser = nil
	u.helpOpen = false
	u.inspScroll = 0
	u.searchFocused = false
	if needLayout || clearedSub || u.nodeHiddenFromLayout(id) || u.isolation > isolationOff || u.linked || u.subsystem != "" {
		u.lay = nil
		u.layKey = ""
		u.rebuildLayout(false)
	}
	if u.isolation > isolationOff {
		// Clicking a neighbour re-centres the isolation scope around it; always
		// frame the whole new scoped set.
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
	clearedSub := false
	if u.subsystem != "" {
		if sn := u.subsystemNode(); sn == nil || sn.Match == nil || !sn.Match(n) {
			u.subsystem = ""
			clearedSub = true
		}
	}
	needLayout := false
	if u.isolation == isolationOff && !u.linked && u.subsystem == "" && !u.groups[n.Group] {
		u.groups[n.Group] = true
		needLayout = true
	}
	u.selected = id
	u.noSelection = false
	u.chooser = nil
	u.inspScroll = 0
	if needLayout || clearedSub || u.nodeHiddenFromLayout(id) || u.isolation > isolationOff || u.linked || u.subsystem != "" {
		u.lay = nil
		u.layKey = ""
		u.rebuildLayout(false)
	}
	u.focusSelection(0.86)
	u.status = "Back to " + n.Label + "."
	if u.isolation > isolationOff {
		u.status += " " + u.isolationStatus()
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
// the set of visible objects changes with the lens.
func (u *UI) setFlow(flow string) {
	if u.flow == flow {
		return
	}
	u.flow = flow
	if u.isolation > isolationOff {
		u.rebuildLayout(false)
		u.fitView()
	} else if u.linked && u.selected != "" {
		// Recompute the relevant-object closure for the new lens, keeping the
		// selected object in view.
		u.rebuildLayout(false)
		u.centerOnNode(u.selected, 0)
	}
}

// isolationStatus describes the current isolation scope for the status bar.
func (u *UI) isolationStatus() string {
	n := u.g.Node(u.selected)
	label := u.selected
	if n != nil {
		label = n.Label
	}
	cnt := u.isolationScopeCount()
	name := isolationLevelName(u.isolation)
	var detail string
	switch u.isolation {
	case isolationRelated:
		detail = fmt.Sprintf("full relevant closure in %s flow", u.flow)
	case isolationDirect:
		if u.linked {
			detail = "direct links plus the full relevant closure"
		} else {
			detail = fmt.Sprintf("direct links in %s flow", u.flow)
		}
	case isolationDeps:
		if u.linked {
			detail = "backing data dependencies plus the full relevant closure"
		} else {
			detail = "backing data dependency chain (module links follow logical→driver→hardware; parent-mount links and aliases omitted)"
		}
	case isolationOnly:
		if u.linked {
			detail = "the selected object plus the full relevant closure"
		} else {
			return fmt.Sprintf("Isolated (Only selected): showing only %s (group chips paused). Press i or Esc to show all.", label)
		}
	}
	prefix := "Isolated (" + name + ")"
	if u.linked {
		prefix += " + Linked"
	}
	return fmt.Sprintf("%s: showing only %s and %d object%s (%s; group chips paused). Press i or Esc to show all.", prefix, label, cnt, plural(cnt), detail)
}

// setIsolation moves the isolation slider to a stop. 0 turns isolation off;
// 1..4 select Related, Direct, Dependencies and Only selected.
func (u *UI) setIsolation(level int) {
	if level < isolationOff {
		level = isolationOff
	}
	if level > isolationOnly {
		level = isolationOnly
	}
	if level > isolationOff {
		u.isolationLast = level
	}
	if level == u.isolation {
		return
	}
	u.isolation = level
	u.chooser = nil
	u.rebuildLayout(false)
	if u.isolation > isolationOff {
		u.fitView()
	} else if u.g.Node(u.selected) != nil {
		u.centerOnNode(u.selected, 0.86)
	} else {
		u.fitView()
	}
	if u.isolation > isolationOff {
		u.status = u.isolationStatus()
		return
	}
	if n := u.g.Node(u.selected); n != nil {
		if u.linked {
			cnt := u.relevantCount()
			u.status = fmt.Sprintf("Isolation off — Linked selector keeps %s and %d relevant object%s visible (%s flow); group chips filter the rest.", n.Label, cnt, plural(cnt), u.flow)
		} else {
			u.status = fmt.Sprintf("Isolation off — showing the full map around %s.", n.Label)
		}
	} else {
		u.status = "Isolation off — showing the full map."
	}
}

// setIsolationFromX maps a pointer position on the inspector slider track to
// the nearest isolation stop.
func (u *UI) setIsolationFromX(x float64) {
	r := u.isolationRect
	if r.W <= 0 {
		return
	}
	const pad = 10.0
	x0, x1 := r.X+pad, r.X+r.W-pad
	if x1 <= x0 {
		return
	}
	t := (x - x0) / (x1 - x0)
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	level := int(math.Round(t * float64(isolationOnly)))
	u.setIsolation(level)
}

// toggleIsolate turns isolation off, or restores the last non-off slider stop
// (Direct by default). The i key uses this; dragging the slider selects stops
// directly.
func (u *UI) toggleIsolate() {
	if u.selected == "" {
		u.status = "Select an object first, then choose an isolation level."
		return
	}
	if u.isolation > isolationOff {
		u.setIsolation(isolationOff)
		return
	}
	level := u.isolationLast
	if level <= isolationOff {
		level = isolationDefault
	}
	u.setIsolation(level)
}

// toggleModulePriority flips every module-provides edge in place. Default
// priority places physical hardware upstream of its driver modules
// (PCI -> snd_hda_intel -> ALSA); flipped priority reverses that chain
// (ALSA -> snd_hda_intel -> PCI). The graph is re-ranked and the layout rebuilt
// without re-collecting, and the current state is preserved on Reload.
func (u *UI) toggleModulePriority() {
	if u.g == nil {
		return
	}
	flipped := u.g.ReverseEdges("module-provides")
	u.flipModules = !u.flipModules
	u.opts.FlipModuleChain = u.flipModules
	if flipped > 0 {
		u.g.Finalize()
		layout.AssignRanks(u.g)
	}
	u.lay = nil
	u.layKey = ""
	u.rebuildLayout(false)
	if u.selected != "" {
		if u.isolation > isolationOff {
			u.fitView()
		} else {
			u.centerOnNode(u.selected, 0.86)
		}
	} else {
		u.fitView()
	}
	if u.flipModules {
		u.status = fmt.Sprintf("Driver priority: logical → module → hardware (flipped %d module links; e.g. ALSA → driver → PCI). Click HW→MOD or press m to flip back.", flipped)
	} else {
		u.status = fmt.Sprintf("Driver priority: hardware → module → logical (%d module links; e.g. PCI → driver → ALSA). Click HW→MOD or press m to flip.", flipped)
	}
}

// toggleLinked switches the Linked selector. When on, the selected object and
// every object relevant to it (its full relevant closure in the active flow
// lens) stay visible even when their group selector is off; unrelated objects
// in disabled groups are still hidden. Linked is additive to the isolation
// slider: while isolated it unions the full closure into the selected stop.
func (u *UI) toggleLinked() {
	if u.linked {
		u.linked = false
		if u.isolation == isolationOff && u.subsystem == "" {
			// Preserve the selection when returning to plain group filtering.
			if n := u.g.Node(u.selected); n != nil && !u.groups[n.Group] {
				u.groups[n.Group] = true
			}
		}
		u.chooser = nil
		u.inspScroll = 0
		u.rebuildLayout(false)
		if n := u.g.Node(u.selected); n != nil {
			if u.isolation > isolationOff {
				u.fitView()
				u.status = "Linked selector off — " + u.isolationStatus()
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
	if u.isolation > isolationOff {
		u.fitView()
		u.status = "Linked selector on — " + u.isolationStatus()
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
	if u.isolation > isolationOff {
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
	if u.lay != nil && u.lay.AdaptiveScale > 1.0001 {
		u.status += fmt.Sprintf(" Dense tiers auto-expanded by up to %.2f×.", u.lay.AdaptiveScale)
	}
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
			break
		}
	}
	if all {
		for _, grp := range model.GroupOrder {
			u.groups[grp] = false
		}
		u.afterGroupsChanged("All systems disabled — every group hidden. Click All again to enable them all.")
		return
	}
	for _, grp := range model.GroupOrder {
		u.groups[grp] = true
	}
	u.afterGroupsChanged("All systems enabled, including services, processes, VMs/containers, sockets, open files, modules, packages and aliases.")
}

func (u *UI) setNodeLimit(limit int) {
	u.nodeLimit = limit
	u.lay = nil
	u.layKey = ""
	u.rebuildLayout(false)
	if u.selected != "" {
		u.focusSelection(0.80)
	} else {
		u.fitView()
	}
}

func (u *UI) limitSummary() string {
	if u.limitHidden > 0 {
		return fmt.Sprintf("%d of %d objects shown (%d hidden by limit)", u.limitShown, u.limitTotal, u.limitHidden)
	}
	if u.nodeLimit < 0 {
		return fmt.Sprintf("all %d objects shown (limit off)", u.limitTotal)
	}
	return fmt.Sprintf("%d of %d objects shown (limit %d)", u.limitShown, u.limitTotal, u.limitEffective)
}

func (u *UI) expandNodeLimit() {
	if u.nodeLimit < 0 {
		u.status = "Already showing all objects in this view (limit is off)."
		return
	}
	if u.limitHidden <= 0 {
		u.status = "All objects in this view are already shown."
		return
	}
	next := viewlimit.NextLimit(u.nodeLimit, u.limitTotal)
	u.setNodeLimit(next)
	if u.limitHidden > 0 {
		u.status = "Node limit expanded — " + u.limitSummary() + ". Press n for more, N for all."
	} else {
		u.status = "Node limit expanded — " + u.limitSummary() + ". Press N to return to the automatic limit."
	}
}

func (u *UI) toggleNodeLimitAll() {
	if u.nodeLimit < 0 {
		u.setNodeLimit(0)
		u.status = "Automatic node limit restored — " + u.limitSummary() + ". Press n to expand, N to show all."
		return
	}
	u.setNodeLimit(-1)
	u.status = "Node limit off — " + u.limitSummary() + ". Press N to return to the automatic limit."
}

func (u *UI) resetNodeLimit() {
	u.setNodeLimit(0)
	u.status = "Automatic node limit — " + u.limitSummary() + ". Press n to expand, N to show all."
}

func (u *UI) afterGroupsChanged(msg string) {
	u.rebuildLayout(false)
	if u.selected == "" && !u.noSelection && len(u.lay.Pos) > 0 {
		u.selectFirstVisible()
		if u.isolation > isolationOff {
			u.rebuildLayout(false)
		}
	}
	u.chooser = nil
	u.searchFocused = false
	u.inspScroll = 0
	u.focusSelection(0.80)
	if u.subsystem != "" {
		u.status = msg + " Group filters are suspended while subsystem zoom is active."
	} else if u.isolation > isolationOff {
		u.status = msg + " Group filters are suspended while isolation is on."
	} else if u.linked {
		u.status = msg + fmt.Sprintf(" Linked selector keeps %d relevant object%s visible regardless of chips.", u.relevantCount(), plural(u.relevantCount()))
	} else {
		u.status = msg
	}
}

func (u *UI) updateSearchMatches() {
	u.searchSel = 0
	u.searchDropOffset = 0
	if strings.TrimSpace(u.search) == "" {
		u.searchMatches = nil
		return
	}
	u.searchMatches = u.g.Search(u.search)
	switch len(u.searchMatches) {
	case 0:
		u.status = fmt.Sprintf("No objects match %q.", u.search)
	case 1:
		u.status = "1 match — press Enter to select it (Esc clears)."
	default:
		u.status = fmt.Sprintf("%d matches — use ↑↓/PgUp/PgDn and Enter, or click a row; Esc clears.", len(u.searchMatches))
	}
}

// searchDropdownVisible reports whether the search results menu should be
// drawn. It appears while the search field is focused and more than one object
// matches the query.
func (u *UI) searchDropdownVisible() bool {
	return u.searchFocused && strings.TrimSpace(u.search) != "" && len(u.searchMatches) > 1 &&
		!u.helpOpen && !u.sysMenuOpen && !u.historyOpen && u.chooser == nil
}

func (u *UI) searchDropdownStatus() string {
	if len(u.searchMatches) <= 1 {
		return "1 match — press Enter to select it (Esc clears)."
	}
	return fmt.Sprintf("%d matches — match %d highlighted: ↑↓/PgUp/PgDn move, Enter or click selects, Esc clears.",
		len(u.searchMatches), u.searchSel+1)
}

// ensureSearchSelVisible clamps the highlighted match and scrolls the dropdown
// window so that it remains visible.
func (u *UI) ensureSearchSelVisible() {
	n := len(u.searchMatches)
	if n == 0 {
		u.searchSel, u.searchDropOffset = 0, 0
		return
	}
	if u.searchSel < 0 {
		u.searchSel = 0
	}
	if u.searchSel >= n {
		u.searchSel = n - 1
	}
	if u.searchSel < u.searchDropOffset {
		u.searchDropOffset = u.searchSel
	}
	if u.searchSel >= u.searchDropOffset+searchDropMaxRows {
		u.searchDropOffset = u.searchSel - searchDropMaxRows + 1
	}
	maxOff := n - searchDropMaxRows
	if maxOff < 0 {
		maxOff = 0
	}
	if u.searchDropOffset > maxOff {
		u.searchDropOffset = maxOff
	}
	if u.searchDropOffset < 0 {
		u.searchDropOffset = 0
	}
}

func (u *UI) setSearchSel(idx int) {
	if len(u.searchMatches) == 0 {
		u.searchSel, u.searchDropOffset = 0, 0
		return
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= len(u.searchMatches) {
		idx = len(u.searchMatches) - 1
	}
	u.searchSel = idx
	u.ensureSearchSelVisible()
}

func (u *UI) moveSearchSel(delta int) {
	if len(u.searchMatches) <= 1 {
		return
	}
	u.setSearchSel(u.searchSel + delta)
	u.status = u.searchDropdownStatus()
}

// focusSearch focuses the search field and, when several objects match, opens
// the results dropdown with the previous match highlighted.
func (u *UI) focusSearch() {
	u.searchFocused = true
	u.chooser = nil
	u.helpOpen = false
	u.sysMenuOpen = false
	u.historyOpen = false
	u.extrasOpen = false
	u.logOpen = false
	u.diffOpen = false
	u.viewMenuOpen = false
	if strings.TrimSpace(u.search) == "" {
		return
	}
	if len(u.searchMatches) == 0 && strings.TrimSpace(u.search) != "" {
		u.updateSearchMatches()
	}
	switch len(u.searchMatches) {
	case 0:
		u.status = fmt.Sprintf("No objects match %q.", u.search)
	case 1:
		u.searchSel = 0
		u.status = "1 match — press Enter to select it (Esc clears)."
	default:
		u.setSearchSel(u.searchSel)
		u.status = u.searchDropdownStatus()
	}
}

// clearSearch clears the query, matches and dropdown cursor. The caller sets
// searchFocused as appropriate.
func (u *UI) clearSearch() {
	u.searchFocused = false
	if u.search == "" {
		return
	}
	u.search = ""
	u.searchMatches = nil
	u.searchSel = 0
	u.searchDropOffset = 0
	u.status = "Search cleared."
}

// chooseSearchMatch selects one match from the results dropdown (or the single
// match when Enter is pressed). The query stays active so the chosen object
// remains highlighted on the canvas; focus leaves the search field.
func (u *UI) chooseSearchMatch(idx int) {
	if strings.TrimSpace(u.search) == "" {
		return
	}
	if len(u.searchMatches) == 0 {
		u.updateSearchMatches()
	}
	if len(u.searchMatches) == 0 {
		return
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= len(u.searchMatches) {
		idx = len(u.searchMatches) - 1
	}
	u.setSearchSel(idx)
	n := u.searchMatches[idx]
	u.searchFocused = false
	needLayout := false
	clearedSub := false
	if u.subsystem != "" {
		if node := u.subsystemNode(); node == nil || node.Match == nil || !node.Match(n) {
			u.subsystem = ""
			clearedSub = true
		}
	}
	if u.isolation == isolationOff && !u.linked && u.subsystem == "" && !u.groups[n.Group] {
		u.groups[n.Group] = true
		needLayout = true
	}
	u.pushHistorySelected(n.ID)
	u.selected = n.ID
	u.noSelection = false
	u.inspScroll = 0
	if needLayout || clearedSub || u.nodeHiddenFromLayout(n.ID) || u.isolation > isolationOff || u.linked || u.subsystem != "" {
		u.lay = nil
		u.layKey = ""
		u.rebuildLayout(false)
	}
	u.focusSelection(0.88)
	u.status = fmt.Sprintf("Selected match %d/%d: %s (%s).", idx+1, len(u.searchMatches), n.Label, n.Title)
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
	if u.gitRepo != "" {
		loaded, err := gitstore.Load(u.gitRepo, u.gitCommit)
		if err != nil {
			u.status = "Reload failed: " + err.Error()
			return
		}
		if commits, err := gitstore.ListCommits(u.gitRepo); err == nil && len(commits) > 0 {
			u.historyCommits = commits
		}
		u.g = loaded.Graph
		layout.AssignRanks(u.g)
		u.extras = append([]extras.Data(nil), loaded.Extras...)
		u.extrasLayoutKey = ""
		u.extrasLines = nil
		if u.extrasSel >= len(u.extras) {
			u.extrasSel = 0
		}
		u.lastRefresh = time.Since(start)
		if u.selected != "" && u.g.Node(u.selected) == nil {
			u.selected = ""
		}
		u.updateSearchMatches()
		u.lay = nil
		u.layKey = ""
		u.rebuildLayout(false)
		if u.selected == "" && !u.noSelection {
			u.selectFirstVisible()
			if u.isolation > isolationOff {
				u.rebuildLayout(false)
			}
		}
		u.focusSelection(0.0)
		u.inspScroll = 0
		u.status = fmt.Sprintf("Reloaded snapshot %s in %s: %d objects, %d flows.", loaded.Commit.Short, u.lastRefresh.Round(time.Millisecond), len(u.g.Nodes), len(u.g.Edges))
		return
	}
	opts := collect.Options{Root: u.opts.Root, DisableCommands: u.opts.NoCommands, FlipModuleChain: u.flipModules}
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
	if u.selected == "" && !u.noSelection {
		u.selectFirstVisible()
		if u.isolation > isolationOff {
			u.rebuildLayout(false)
		}
	}
	u.focusSelection(0.0)
	u.inspScroll = 0
	u.status = fmt.Sprintf("Rescanned in %s: %d objects, %d flows (%d warnings).", u.lastRefresh.Round(time.Millisecond), len(g.Nodes), len(g.Edges), len(g.Warnings))
}

func (u *UI) exportFiles() {
	u.exportFilesMode("wire-export", false)
}

func (u *UI) exportVisibleFiles() {
	u.exportFilesMode("wire-export", true)
}

// exportFilesMode writes text/JSON/DOT/Mermaid files for either the full
// in-memory graph (prefix wire) or the currently visible view (prefix
// wire-view). The visible view includes exactly the objects laid out on the
// canvas and edges whose endpoints are both visible.
func (u *UI) exportFilesMode(dir string, visible bool) {
	prefix := "wire"
	g := u.g
	label := "full graph"
	if visible {
		if u.lay == nil || len(u.lay.Pos) == 0 {
			u.status = "Export view: no visible objects to export."
			return
		}
		allow := make(map[string]bool, len(u.lay.Pos))
		for id := range u.lay.Pos {
			allow[id] = true
		}
		g = u.g.Subgraph(allow)
		prefix = "wire-view"
		label = "visible view"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		u.status = "Export failed: " + err.Error()
		return
	}
	text := render.Text(g, render.TextOptions{Color: false, Width: 110, ShowAliases: true})
	js, err := render.JSON(g)
	if err != nil {
		u.status = "Export failed: " + err.Error()
		return
	}
	files := map[string][]byte{
		prefix + ".txt":  []byte(text),
		prefix + ".json": js,
		prefix + ".dot":  []byte(render.DOT(g)),
		prefix + ".mmd":  []byte(render.Mermaid(g)),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			u.status = "Export failed: " + err.Error()
			return
		}
	}
	abs, _ := filepath.Abs(dir)
	u.status = fmt.Sprintf("Exported %s (%d objects, %d flows) as %s.* to %s", label, len(g.Nodes), len(g.Edges), prefix, abs)
}
