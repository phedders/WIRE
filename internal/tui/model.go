package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"wire/internal/collect"
	"wire/internal/diff"
	"wire/internal/extras"
	"wire/internal/fds"
	"wire/internal/filter"
	"wire/internal/gitstore"
	"wire/internal/layout"
	"wire/internal/logs"
	"wire/internal/model"
	"wire/internal/packages"
	"wire/internal/refs"
	"wire/internal/render"
	"wire/internal/subsystem"
	"wire/internal/viewlimit"
)

var tabs = []struct {
	key   string // digit key; "" means Tab/Shift+Tab only
	label string
	group string // "" = all groups
}{
	{"1", "All", ""},
	{"2", "Storage", model.GroupStorage},
	{"3", "Net", model.GroupNetwork},
	{"4", "TTY", model.GroupTTY},
	{"5", "Filesystems", model.GroupFilesystem},
	{"6", "Audio", model.GroupAudio},
	{"7", "HW", model.GroupHardware},
	{"8", "Modules", model.GroupModules},
	{"9", "Aliases", model.GroupNaming},
	{"0", "Boot", model.GroupBoot},
	{"", "Services", model.GroupServices},
	{"", "Procs", model.GroupProcesses},
	{"", "Virt", model.GroupVirtualization},
	{"", "Sockets", model.GroupSockets},
	{"", "FDs", model.GroupOpenFiles},
	{"", "Packages", model.GroupPackages},
}

// Isolation stops mirror the GUI slider (Off -> Related -> Direct ->
// Dependencies -> Only selected).
const (
	tuiIsoOff = iota
	tuiIsoRelated
	tuiIsoDirect
	tuiIsoDependencies
	tuiIsoOnly
)

func tuiIsoName(level int) string {
	switch level {
	case tuiIsoRelated:
		return "Related"
	case tuiIsoDirect:
		return "Direct"
	case tuiIsoDependencies:
		return "Dependencies"
	case tuiIsoOnly:
		return "Only selected"
	}
	return "Off"
}

func tuiIsoShort(level int) string {
	switch level {
	case tuiIsoRelated:
		return "Related"
	case tuiIsoDirect:
		return "Direct"
	case tuiIsoDependencies:
		return "Deps"
	case tuiIsoOnly:
		return "Only"
	}
	return "Off"
}

type detailLink struct {
	start, end int
	id         string
	filtered   bool
	filter     filter.Filter
}

type filterMenuItem struct {
	label  string
	kind   string // whitelist, blacklist, field, editor, clear
	filter filter.Filter
}

type tuiModel struct {
	g       *model.Graph
	opts    Options
	width   int
	height  int
	initDur time.Duration

	tabIndex       int
	showAliases    bool
	flow           string
	linked         bool
	isolation      int // tuiIsoOff .. tuiIsoOnly
	isolationLast  int // last non-off stop restored by i
	flipModules    bool
	subsystemID    string // active /sys-modeled subsystem zoom ID, "" = off
	query          string
	mode           string // normal, search, choose, sys, help
	selected       string
	visible        []*model.Node
	nodeLimit      int // 0 auto (viewlimit.DefaultLimit), <0 unlimited, >0 explicit cap
	limitTotal     int
	limitShown     int
	limitHidden    int
	limitEffective int
	detailLinks    []detailLink
	listOffset     int
	detailOffset   int
	detailMax      int

	chooseTitle string
	chooseItems []model.Neighbor
	chooseIndex int

	gitRepo         string
	gitCommit       string
	historyCommits  []gitstore.Commit
	historyQuery    string
	historySel      int
	historyOffset   int
	historyBase     string
	historyDiffPick bool

	compareBranches []gitstore.Branch
	compareQuery    string
	compareSel      int
	compareOffset   int
	compareBase     string

	extras           []extras.Data
	extrasSel        int
	extrasFormat     string
	extrasScroll     int
	extrasListOffset int
	extrasLayoutKey  string
	extrasLines      []string
	extrasVisible    int

	diffReport  *diff.Report
	diffScroll  int
	diffVisible int
	diffLines   []string
	diffWidth   int

	logView    logs.View
	logLines   []string
	logWidth   int
	logScroll  int
	logVisible int

	filters            []filter.Filter
	filterMenuTitle    string
	filterMenuNote     string
	filterMenuItems    []filterMenuItem
	filterMenuSel      int
	filterMenuOffset   int
	filterEditorSel    int
	filterEditorOffset int

	sysExpanded map[string]bool
	sysCursor   string
	sysOffset   int

	viewCursor int
	viewOffset int

	history []string
	status  string

	saveSettings bool
	settingsPath string
	firstUseHelp bool
	helpOffset   int
}

// loadTUIInput loads either a live collection or a Git history snapshot.
// openPicker is true when --git was given without an explicit --commit, so
// the TUI should start in the searchable commit picker.
func loadTUIInput(opts Options) (g *model.Graph, commits []gitstore.Commit, currentCommit string, extraData []extras.Data, openPicker bool, err error) {
	if strings.TrimSpace(opts.GitRepo) == "" {
		copts := collect.Options{Root: opts.Root, DisableCommands: opts.NoCommands, FlipModuleChain: opts.FlipModuleChain}
		if opts.TimeoutSeconds > 0 {
			copts.CommandTimeout = time.Duration(opts.TimeoutSeconds) * time.Second
		}
		g = collect.Collect(copts)
		layout.AssignRanks(g)
		return g, nil, "", nil, false, nil
	}
	commits, err = gitstore.ListCommits(opts.GitRepo)
	if err != nil {
		return nil, nil, "", nil, false, err
	}
	rev := strings.TrimSpace(opts.GitCommit)
	openPicker = rev == ""
	if rev == "" {
		if len(commits) == 0 {
			return nil, nil, "", nil, false, fmt.Errorf("git repository %s has no snapshots", opts.GitRepo)
		}
		rev = commits[0].Hash
	}
	loaded, err := gitstore.Load(opts.GitRepo, rev)
	if err != nil {
		return nil, nil, "", nil, false, err
	}
	return loaded.Graph, commits, loaded.Commit.Hash, append([]extras.Data(nil), loaded.Extras...), openPicker, nil
}

func run(opts Options) error {
	start := time.Now()
	opts = applyTUISettings(opts)
	g, commits, currentCommit, extraData, openPicker, err := loadTUIInput(opts)
	if err != nil {
		return err
	}
	m := newTUIModel(g, opts, time.Since(start))
	if strings.TrimSpace(opts.GitRepo) != "" {
		m.gitRepo = opts.GitRepo
		m.gitCommit = currentCommit
		m.historyCommits = commits
		m.extras = extraData
		if opts.Compare {
			m.openCompare()
		} else if openPicker {
			m.openHistory()
		} else if c := m.currentHistoryCommit(); c != nil {
			m.status = fmt.Sprintf("Loaded snapshot %s — %s", c.Short, c.Subject)
		}
	}
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	final, err := p.Run()
	if fm, ok := final.(*tuiModel); ok {
		fm.persistSettings()
	}
	return err
}

func newTUIModel(g *model.Graph, opts Options, dur time.Duration) *tuiModel {
	m := &tuiModel{
		g: g, opts: opts, initDur: dur, flow: model.FlowAll,
		showAliases: !opts.InitialNoAliases, isolationLast: tuiIsoDirect,
		flipModules: opts.FlipModuleChain, mode: "normal",
		saveSettings: opts.saveSettings, settingsPath: opts.settingsPath,
	}
	if opts.hasInitialTab && opts.InitialTab >= 0 && opts.InitialTab < len(tabs) {
		m.tabIndex = opts.InitialTab
	}
	if opts.InitialFlow == model.FlowAll || opts.InitialFlow == model.FlowData || opts.InitialFlow == model.FlowInfo {
		m.flow = opts.InitialFlow
	}
	if m.tabGroup() == model.GroupNaming {
		m.showAliases = true
	}
	m.rebuildList()
	// Prefer the root mount as the initial object; it sits at the end of a
	// rich upstream chain.
	for _, n := range g.Nodes {
		if n.Kind == "mount" && n.Label == "/" {
			m.selected = n.ID
			break
		}
	}
	if m.selected == "" && len(m.visible) > 0 {
		m.selected = m.visible[0].ID
	}
	m.ensureListVisible()
	if opts.ResetSettings {
		m.status = "Preferences reset to defaults."
	} else if opts.restoredSettings {
		m.status = "Preferences restored."
	}
	if opts.firstUse {
		m.mode = "help"
		m.firstUseHelp = true
		m.helpOffset = 0
	}
	return m
}

func (m *tuiModel) Init() tea.Cmd { return nil }

// ---- filtering / list ----

func (m *tuiModel) tabGroup() string {
	if m.tabIndex < 0 || m.tabIndex >= len(tabs) {
		return ""
	}
	return tabs[m.tabIndex].group
}

func (m *tuiModel) aliasTargetVisible(n *model.Node, seen map[string]bool) bool {
	if n == nil || seen[n.ID] {
		return false
	}
	seen[n.ID] = true
	var targets []string
	if t := n.Attrs["target"]; t != "" {
		targets = append(targets, t)
	}
	for _, e := range m.g.OutEdges(n.ID) {
		if e.Class == model.ClassInfo {
			targets = append(targets, e.To)
		}
	}
	grp := m.tabGroup()
	for _, id := range targets {
		t := m.g.Node(id)
		if t == nil {
			continue
		}
		if t.Kind == "alias" {
			if m.aliasTargetVisible(t, seen) {
				return true
			}
			continue
		}
		if grp == "" || t.Group == grp {
			return true
		}
	}
	return false
}

func (m *tuiModel) nodeAllowed(n *model.Node, subMatch func(*model.Node) bool) bool {
	if !filter.Allowed(m.filters, n) {
		return false
	}
	if subMatch != nil {
		// Subsystem zoom suspends view tabs and the alias toggle, just like
		// the GUI; an active search filter still narrows the branch.
		if !subMatch(n) {
			return false
		}
		if m.query != "" && !n.Match(m.query) {
			return false
		}
		return true
	}
	grp := m.tabGroup()
	if n.Group == model.GroupNaming {
		if !m.showAliases {
			return false
		}
		// On the Aliases view aliases form a standalone naming index. On other
		// views hide orphan aliases whose target is not visible under the
		// active tab, so hidden hardware/char aliases do not look like
		// dependencies of a visible storage device.
		if grp != model.GroupNaming && !m.aliasTargetVisible(n, map[string]bool{}) {
			return false
		}
	} else if grp != "" && n.Group != grp {
		return false
	}
	if m.query != "" && !n.Match(m.query) {
		return false
	}
	return true
}

func tuiKindOrder(kind string) int {
	switch kind {
	case "bios", "system", "baseboard", "chassis":
		return 0
	case "boot":
		return 1
	case "kernel":
		return 2
	case "efi-entry":
		return 3
	case "bootloader":
		return 4
	case "boot-entry":
		return 5
	case "pci", "usb", "platform":
		return 0
	case "disk":
		return 1
	case "part":
		return 2
	case "lvm-pv":
		return 3
	case "lvm-vg":
		return 4
	case "lv", "dm":
		return 5
	case "md", "loop", "zram":
		return 6
	case "fs":
		return 7
	case "mount":
		return 8
	case "swap":
		return 9
	case "netns":
		return 20
	case "netdev":
		return 21
	case "veth-peer":
		return 22
	case "address":
		return 23
	case "route":
		return 24
	case "netsocket":
		return 25
	case "fd":
		return 26
	case "tty":
		return 30
	case "alsa", "alsa-pcm":
		return 40
	case "pw-device", "pw-node", "jack-port", "pulse-node", "btdev":
		return 41
	case "module":
		return 60
	case "package":
		return 62
	case "process":
		return 65
	case "alias":
		return 70
	}
	return 50
}

func (m *tuiModel) isolated() bool { return m.isolation > tuiIsoOff }

func containmentEdge(e *model.Edge) bool {
	return e.Kind == "mount-parent" || e.Kind == "netns"
}

// closureSet returns the selected object plus every object reachable via
// outgoing and incoming edges in the active flow lens.
func (m *tuiModel) closureSet() map[string]bool {
	if m.selected == "" || m.g == nil {
		return nil
	}
	set := map[string]bool{m.selected: true}
	stack := []string{m.selected}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, e := range m.g.OutEdges(id) {
			if !model.FlowMatch(e, m.flow) || set[e.To] || m.g.Node(e.To) == nil {
				continue
			}
			set[e.To] = true
			stack = append(stack, e.To)
		}
	}
	stack = append(stack[:0], m.selected)
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, e := range m.g.InEdges(id) {
			if !model.FlowMatch(e, m.flow) || set[e.From] || m.g.Node(e.From) == nil {
				continue
			}
			set[e.From] = true
			stack = append(stack, e.From)
		}
	}
	return set
}

// relevantSet returns the selected object and every object relevant to it in
// the active flow lens (the full upstream and downstream closure). The Linked
// selector ignores view tabs, alias visibility and search filters, so these
// objects are shown even when they belong to a deselected selector.
func (m *tuiModel) relevantSet() map[string]bool {
	if !m.linked {
		return nil
	}
	return m.closureSet()
}

// directSet returns the selected object plus its direct upstream/downstream
// neighbours in the active flow lens.
func (m *tuiModel) directSet() map[string]bool {
	if m.selected == "" || m.g == nil {
		return nil
	}
	set := map[string]bool{m.selected: true}
	for _, nb := range m.g.Upstream(m.selected, m.flow) {
		if nb.Node != nil {
			set[nb.Node.ID] = true
		}
	}
	for _, nb := range m.g.Downstream(m.selected, m.flow) {
		if nb.Node != nil {
			set[nb.Node.ID] = true
		}
	}
	return set
}

// dependencyNeighbors mirrors the GUI's Dependencies stop: ordinary data edges
// walk upstream, while module-provides links follow the backing order
// logical -> driver module -> hardware in both priority modes (incoming in
// HW->MOD, outgoing in flipped MOD->HW).
func (m *tuiModel) dependencyNeighbors(id string) []string {
	var out []string
	for _, e := range m.g.InEdges(id) {
		if e.Class != model.ClassData || containmentEdge(e) {
			continue
		}
		if m.flipModules && e.Kind == "module-provides" {
			continue
		}
		out = append(out, e.From)
	}
	if m.flipModules {
		for _, e := range m.g.OutEdges(id) {
			if e.Class != model.ClassData || containmentEdge(e) || e.Kind != "module-provides" {
				continue
			}
			out = append(out, e.To)
		}
	}
	return out
}

// dependencySet returns the selected object plus its backing data-only
// dependency chain, skipping mount-parent/netns containment and info edges.
func (m *tuiModel) dependencySet() map[string]bool {
	if m.selected == "" || m.g == nil {
		return nil
	}
	set := map[string]bool{m.selected: true}
	stack := []string{m.selected}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, next := range m.dependencyNeighbors(id) {
			if set[next] || m.g.Node(next) == nil {
				continue
			}
			set[next] = true
			stack = append(stack, next)
		}
	}
	return set
}

// isolationBaseSet is the scope of a stop before Linked is added.
func (m *tuiModel) isolationBaseSet() map[string]bool {
	if !m.isolated() || m.selected == "" || m.g == nil {
		return nil
	}
	switch m.isolation {
	case tuiIsoRelated:
		return m.closureSet()
	case tuiIsoDirect:
		return m.directSet()
	case tuiIsoDependencies:
		return m.dependencySet()
	case tuiIsoOnly:
		return map[string]bool{m.selected: true}
	}
	return nil
}

// effectiveIsolationSet is the actual visible set: Linked is additive and
// unions the full relevant closure into the selected stop.
func (m *tuiModel) effectiveIsolationSet() map[string]bool {
	base := m.isolationBaseSet()
	if base == nil {
		return nil
	}
	if !m.linked {
		return base
	}
	for id := range m.closureSet() {
		base[id] = true
	}
	return base
}

// isolationScopeCount returns the number of non-selected objects shown by the
// active isolation stop (including Linked's additive closure).
func (m *tuiModel) isolationScopeCount() int {
	set := m.effectiveIsolationSet()
	if len(set) == 0 {
		return 0
	}
	return len(set) - 1
}

func (m *tuiModel) relevantCount() int {
	if set := m.relevantSet(); len(set) > 0 {
		return len(set) - 1
	}
	return 0
}

func (m *tuiModel) rebuildList() {
	var subMatch func(*model.Node) bool
	if m.subsystemID != "" && m.g != nil {
		sub := subsystem.Find(subsystem.Build(m.g), m.subsystemID)
		if sub == nil || sub.Match == nil {
			// The subsystem vanished (e.g. after a refresh): clear the zoom.
			m.subsystemID = ""
		} else {
			subMatch = sub.Match
		}
	}
	var scope map[string]bool
	if m.isolated() && m.selected != "" {
		// Isolation shows only the selected stop's scope, regardless of view
		// tabs, aliases or search. Linked is additive: it unions the full
		// relevant closure into any stop. A subsystem zoom intersects.
		scope = m.effectiveIsolationSet()
	} else if m.linked && m.selected != "" {
		// Linked selector without isolation: focused closure list.
		scope = m.closureSet()
	}
	var vis []*model.Node
	for _, n := range m.g.Nodes {
		if scope != nil {
			if scope[n.ID] && (subMatch == nil || subMatch(n)) && filter.Allowed(m.filters, n) {
				vis = append(vis, n)
			}
			continue
		}
		if m.nodeAllowed(n, subMatch) {
			vis = append(vis, n)
		}
	}
	sort.SliceStable(vis, func(i, j int) bool {
		a, b := vis[i], vis[j]
		ga, gb := model.GroupIndex(a.Group), model.GroupIndex(b.Group)
		if ga != gb {
			return ga < gb
		}
		ka, kb := tuiKindOrder(a.Kind), tuiKindOrder(b.Kind)
		if ka != kb {
			return ka < kb
		}
		la, lb := strings.ToLower(a.Label), strings.ToLower(b.Label)
		if la != lb {
			return la < lb
		}
		return a.ID < b.ID
	})
	priority := map[string]bool{}
	if m.selected != "" {
		for id := range m.directSet() {
			if id != m.selected {
				priority[id] = true
			}
		}
	}
	limitRes := viewlimit.Apply(vis, m.nodeLimit, m.selected, priority)
	m.limitTotal = limitRes.Total
	m.limitShown = limitRes.Shown
	m.limitHidden = limitRes.Hidden
	m.limitEffective = limitRes.Limit
	if limitRes.Hidden > 0 {
		limited := make([]*model.Node, 0, limitRes.Shown)
		for _, n := range vis {
			if limitRes.Allowed[n.ID] {
				limited = append(limited, n)
			}
		}
		vis = limited
	}
	m.visible = vis
	if m.selected != "" && m.indexOfSelected() < 0 {
		if len(vis) > 0 {
			m.selected = vis[0].ID
		} else {
			m.selected = ""
		}
	}
	if m.listOffset > len(vis)-1 {
		m.listOffset = maxInt(0, len(vis)-1)
	}
	m.detailOffset = 0
	m.ensureListVisible()
}

func (m *tuiModel) limitSummary() string {
	if m.limitHidden > 0 {
		return fmt.Sprintf("%d of %d objects shown (%d hidden by limit)", m.limitShown, m.limitTotal, m.limitHidden)
	}
	if m.nodeLimit < 0 {
		return fmt.Sprintf("all %d objects shown (limit off)", m.limitTotal)
	}
	return fmt.Sprintf("%d of %d objects shown (limit %d)", m.limitShown, m.limitTotal, m.limitEffective)
}

func (m *tuiModel) setNodeLimit(limit int) {
	m.nodeLimit = limit
	m.rebuildList()
	m.ensureListVisible()
}

func (m *tuiModel) expandNodeLimit() {
	if m.nodeLimit < 0 {
		m.status = "Already showing all objects in this view (limit is off)."
		return
	}
	if m.limitHidden <= 0 {
		m.status = "All objects in this view are already shown."
		return
	}
	next := viewlimit.NextLimit(m.nodeLimit, m.limitTotal)
	m.setNodeLimit(next)
	if m.limitHidden > 0 {
		m.status = "Node limit expanded — " + m.limitSummary() + ". Press n for more, N for all."
	} else {
		m.status = "Node limit expanded — " + m.limitSummary() + ". Press N to return to the automatic limit."
	}
}

func (m *tuiModel) toggleNodeLimitAll() {
	if m.nodeLimit < 0 {
		m.setNodeLimit(0)
		m.status = "Automatic node limit restored — " + m.limitSummary() + ". Press n to expand, N to show all."
		return
	}
	m.setNodeLimit(-1)
	m.status = "Node limit off — " + m.limitSummary() + ". Press N to return to the automatic limit."
}

func (m *tuiModel) indexOfSelected() int {
	for i, n := range m.visible {
		if n.ID == m.selected {
			return i
		}
	}
	return -1
}

func (m *tuiModel) ensureListVisible() {
	idx := m.indexOfSelected()
	if idx < 0 {
		return
	}
	rows := m.listRows()
	if rows < 1 {
		rows = 1
	}
	if idx < m.listOffset {
		m.listOffset = idx
	}
	if idx >= m.listOffset+rows {
		m.listOffset = idx - rows + 1
	}
	if m.listOffset < 0 {
		m.listOffset = 0
	}
}

func (m *tuiModel) listRows() int {
	// header 3 + footer 2 + pane border 2 + pane title 1
	return m.height - 8
}

func (m *tuiModel) detailRows() int {
	return m.height - 7
}

// key aliases: Bubble Tea normally reports "pgup"/"pgdown"; accept common
// variants too so Page keys work across terminal emulators.
func isPageUpKey(msg tea.KeyMsg) bool {
	if msg.Type == tea.KeyPgUp {
		return true
	}
	switch strings.ToLower(msg.String()) {
	case "pgup", "pageup", "page_up":
		return true
	}
	return false
}

func isPageDownKey(msg tea.KeyMsg) bool {
	if msg.Type == tea.KeyPgDown {
		return true
	}
	switch strings.ToLower(msg.String()) {
	case "pgdown", "pagedown", "page_down", "pgdn":
		return true
	}
	return false
}

// Detail-pane scrolling is on Shift/Ctrl+Up/Down and Ctrl+PgUp/PgDn so plain
// PageUp/PageDown can page the object list (the common TUI expectation).
func isDetailScrollUpKey(msg tea.KeyMsg) bool {
	switch msg.Type {
	case tea.KeyShiftUp, tea.KeyCtrlUp, tea.KeyCtrlPgUp:
		return true
	}
	switch strings.ToLower(msg.String()) {
	case "shift+up", "ctrl+up", "ctrl+pgup", "shift+pgup":
		return true
	}
	return false
}

func isDetailScrollDownKey(msg tea.KeyMsg) bool {
	switch msg.Type {
	case tea.KeyShiftDown, tea.KeyCtrlDown, tea.KeyCtrlPgDown:
		return true
	}
	switch strings.ToLower(msg.String()) {
	case "shift+down", "ctrl+down", "ctrl+pgdown", "shift+pgdown":
		return true
	}
	return false
}

// pageList moves the selection by one list page (up or down), scrolling the
// object list so the new selection is visible.
func (m *tuiModel) pageList(dir int) {
	if len(m.visible) == 0 {
		return
	}
	rows := m.listRows()
	if rows < 1 {
		rows = 1
	}
	idx := m.indexOfSelected()
	if idx < 0 {
		idx = 0
	}
	ni := idx + dir*rows
	if ni < 0 {
		ni = 0
	}
	if ni >= len(m.visible) {
		ni = len(m.visible) - 1
	}
	if ni == idx {
		if dir < 0 {
			m.status = "Already at the first object."
		} else {
			m.status = "Already at the last object."
		}
		return
	}
	m.selected = m.visible[ni].ID
	if m.linked || m.isolated() {
		m.rebuildList()
	}
	m.detailOffset = 0
	// Put the new selection at the top of a fresh page where possible.
	maxOffset := len(m.visible) - rows
	if maxOffset < 0 {
		maxOffset = 0
	}
	m.listOffset = minInt(ni, maxOffset)
	m.ensureListVisible()
	end := minInt(m.listOffset+rows, len(m.visible))
	m.status = fmt.Sprintf("Objects %d–%d of %d", m.listOffset+1, end, len(m.visible))
}

// scrollDetail scrolls the inspector/detail pane by half a page. Plain
// PageUp/PageDown page the object list; Shift/Ctrl+Up/Down and Ctrl+PgUp/PgDn
// scroll this pane.
func (m *tuiModel) scrollDetail(dir int) {
	h := m.detailRows()
	if h < 1 {
		h = 1
	}
	step := maxInt(4, h/2)
	m.scrollDetailBy(dir * step)
}

// scrollDetailBy scrolls the detail pane by delta lines and reports the new
// visible line range (shared by keyboard half-page scrolling and mouse wheel).
func (m *tuiModel) scrollDetailBy(delta int) {
	h := m.detailRows()
	if h < 1 {
		h = 1
	}
	if m.detailMax <= 0 {
		m.status = "Detail pane fits on one page — nothing to scroll."
		return
	}
	old := m.detailOffset
	if delta > 0 {
		m.detailOffset = minInt(old+delta, m.detailMax)
		if m.detailOffset == old {
			m.status = "End of detail pane."
			return
		}
	} else if delta < 0 {
		m.detailOffset = maxInt(0, old+delta)
		if m.detailOffset == old {
			m.status = "Top of detail pane."
			return
		}
	}
	total := m.detailMax + h
	end := minInt(m.detailOffset+h, total)
	m.status = fmt.Sprintf("Detail %d–%d / %d — Shift+↑↓ or Ctrl+PgUp/PgDn scrolls", m.detailOffset+1, end, total)
}

// ensureVisible makes sure a node can be selected (adjusts tab, aliases and
// search filter when necessary). Used when walking upstream/downstream.
func (m *tuiModel) ensureVisible(n *model.Node) {
	if m.linked || m.isolated() {
		// The linked/isolated views compute their own membership; view filters
		// are kept untouched so they are restored when those modes end.
		return
	}
	need := false
	if grp := m.tabGroup(); grp != "" && n.Group != grp {
		m.tabIndex = 0
		need = true
	}
	if n.Group == model.GroupNaming && !m.showAliases {
		m.showAliases = true
		need = true
	}
	if m.query != "" && !n.Match(m.query) {
		m.query = ""
		need = true
	}
	if need {
		m.rebuildList()
	}
}

func (m *tuiModel) jumpTo(id string) {
	if m.selected != "" && m.selected != id {
		m.history = append(m.history, m.selected)
		if len(m.history) > 30 {
			m.history = m.history[len(m.history)-30:]
		}
	}
	n := m.g.Node(id)
	if n == nil {
		return
	}
	m.selected = id
	m.ensureVisible(n)
	m.rebuildList()
	m.detailOffset = 0
	m.ensureListVisible()
}

func (m *tuiModel) goBack() {
	if len(m.history) == 0 {
		m.status = "No previous object in history."
		return
	}
	id := m.history[len(m.history)-1]
	m.history = m.history[:len(m.history)-1]
	if n := m.g.Node(id); n != nil {
		m.selected = id
		m.ensureVisible(n)
		m.rebuildList()
		m.detailOffset = 0
		m.ensureListVisible()
	}
}

func (m *tuiModel) cycleTab(delta int) {
	if m.linked || m.isolated() {
		m.status = "Linked/Isolate is on — press l or i to exit before switching views."
		return
	}
	n := len(tabs)
	m.tabIndex = (m.tabIndex + delta + n) % n
	if m.tabGroup() == model.GroupNaming && !m.showAliases {
		m.showAliases = true
	}
	m.rebuildList()
	m.detailOffset = 0
	m.status = "View: " + tabs[m.tabIndex].label
}

// switchTab selects view idx, enforcing the same guards as the view tabs and
// digit shortcuts. It reports whether the view changed.
func (m *tuiModel) switchTab(idx int) bool {
	if idx < 0 || idx >= len(tabs) {
		return false
	}
	if m.linked || m.isolated() {
		m.status = "Linked/Isolate is on — press l or i to exit before switching views."
		return false
	}
	if m.subsystemID != "" {
		m.status = "Subsystem zoom is on — press s or Esc to exit before switching views."
		return false
	}
	m.tabIndex = idx
	if m.tabGroup() == model.GroupNaming {
		m.showAliases = true
	}
	m.rebuildList()
	m.detailOffset = 0
	m.mode = "normal"
	m.status = "View: " + tabs[idx].label
	return true
}

func (m *tuiModel) openViewMenu() {
	if m.linked || m.isolated() {
		m.status = "Linked/Isolate is on — press l or i to exit before switching views."
		return
	}
	if m.subsystemID != "" {
		m.status = "Subsystem zoom is on — press s or Esc to exit before switching views."
		return
	}
	m.mode = "views"
	m.viewCursor = m.tabIndex
	m.viewOffset = 0
	m.status = "View menu: choose a view to jump to (↑↓ move, Enter switch, Esc close)."
}

func (m *tuiModel) updateViews(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if isPageDownKey(msg) {
		m.viewCursor = minInt(len(tabs)-1, m.viewCursor+5)
		return m, nil
	}
	if isPageUpKey(msg) {
		m.viewCursor = maxInt(0, m.viewCursor-5)
		return m, nil
	}
	switch msg.String() {
	case "esc", "q", "v":
		m.mode = "normal"
		m.status = "View menu closed."
	case "up", "k":
		if m.viewCursor > 0 {
			m.viewCursor--
		}
	case "down", "j":
		if m.viewCursor < len(tabs)-1 {
			m.viewCursor++
		}
	case "home":
		m.viewCursor = 0
	case "end":
		m.viewCursor = len(tabs) - 1
	case "enter", "return", " ":
		m.switchTab(m.viewCursor)
	case "1", "2", "3", "4", "5", "6", "7", "8", "9", "0":
		key := msg.String()
		for i, t := range tabs {
			if t.key == key {
				m.viewCursor = i
				m.switchTab(i)
				break
			}
		}
	}
	return m, nil
}

// ---- update ----

func (m *tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.ensureListVisible()
		if m.detailOffset > m.detailMax {
			m.detailOffset = m.detailMax
		}
		return m, nil
	case tea.MouseMsg:
		m.handleMouse(msg)
		return m, nil
	case tea.KeyMsg:
		m.status = ""
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.mode {
		case "help":
			return m.updateHelp(msg)
		case "choose":
			return m.updateChoose(msg)
		case "sys":
			return m.updateSys(msg)
		case "views":
			return m.updateViews(msg)
		case "compare":
			return m.updateCompare(msg)
		case "history":
			return m.updateHistory(msg)
		case "extras":
			return m.updateExtras(msg)
		case "logs":
			return m.updateLogs(msg)
		case "filter":
			return m.updateFilterMenu(msg)
		case "filters":
			return m.updateFilterEditor(msg)
		case "diff":
			return m.updateDiff(msg)
		case "search":
			return m.updateSearch(msg)
		}
		return m.updateNormal(msg)
	}
	return m, nil
}

func (m *tuiModel) updateNormal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if isPageDownKey(msg) {
		m.pageList(1)
		return m, nil
	}
	if isPageUpKey(msg) {
		m.pageList(-1)
		return m, nil
	}
	if isDetailScrollDownKey(msg) {
		m.scrollDetail(1)
		return m, nil
	}
	if isDetailScrollUpKey(msg) {
		m.scrollDetail(-1)
		return m, nil
	}
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "?":
		m.mode = "help"
		m.firstUseHelp = false
		m.helpOffset = 0
		return m, nil
	case "h":
		m.openHistory()
	case "x":
		m.openExtras()
	case "D", "shift+d":
		m.openHistoryForDiff()
	case "C", "shift+c":
		m.openCompare()
	case "J", "shift+j":
		m.openLog("journal")
	case "S", "shift+s":
		m.openLog("syslog")
	case "up", "k":
		if idx := m.indexOfSelected(); idx > 0 {
			m.selected = m.visible[idx-1].ID
			if m.linked || m.isolated() {
				m.rebuildList()
			}
			m.ensureListVisible()
			m.detailOffset = 0
		}
	case "down", "j":
		if idx := m.indexOfSelected(); idx >= 0 && idx < len(m.visible)-1 {
			m.selected = m.visible[idx+1].ID
			if m.linked || m.isolated() {
				m.rebuildList()
			}
			m.ensureListVisible()
			m.detailOffset = 0
		}
	case "home":
		if len(m.visible) > 0 {
			m.selected = m.visible[0].ID
			if m.linked || m.isolated() {
				m.rebuildList()
			}
			m.ensureListVisible()
			m.detailOffset = 0
		}
	case "end":
		if len(m.visible) > 0 {
			m.selected = m.visible[len(m.visible)-1].ID
			if m.linked || m.isolated() {
				m.rebuildList()
			}
			m.ensureListVisible()
			m.detailOffset = 0
		}
	case "tab":
		m.cycleTab(1)
	case "shift+tab":
		m.cycleTab(-1)
	case "v":
		m.openViewMenu()
	case "n":
		m.expandNodeLimit()
	case "N", "shift+n":
		m.toggleNodeLimitAll()
	case "1", "2", "3", "4", "5", "6", "7", "8", "9", "0":
		key := msg.String()
		for i, t := range tabs {
			if t.key == key {
				m.switchTab(i)
				break
			}
		}
	case "/":
		if m.linked || m.isolated() {
			m.status = "Linked/Isolate ignores view filters — press l or i to exit before searching."
			break
		}
		m.mode = "search"
	case "esc":
		if m.query != "" {
			m.query = ""
			m.rebuildList()
			m.status = "Search cleared."
		} else if m.isolated() {
			m.toggleIsolate()
		} else if m.subsystemID != "" {
			m.zoomToSubsystem("all")
		} else if m.linked {
			m.toggleLinked()
		}
	case "F", "shift+f":
		m.openFilterEditor()
	case "f":
		switch m.flow {
		case model.FlowAll:
			m.flow = model.FlowData
		case model.FlowData:
			m.flow = model.FlowInfo
		default:
			m.flow = model.FlowAll
		}
		m.status = "Flow lens: " + m.flow + " (up/down follow " + m.flow + " edges)"
		if m.isolated() || m.linked || m.subsystemID != "" {
			m.rebuildList()
		}
		if m.isolated() {
			m.status = "Flow lens: " + m.flow + " — " + m.isolationStatus()
		} else if m.linked {
			m.status = fmt.Sprintf("Flow lens: %s — linked selector now shows %d relevant object%s.", m.flow, m.relevantCount(), pluralTUI(m.relevantCount()))
		}
	case "l":
		m.toggleLinked()
	case "i":
		m.toggleIsolate()
	case "I", "shift+i":
		m.cycleIsolationStop()
	case "m":
		m.toggleModulePriority()
	case "s":
		m.openSysMenu()
	case "a":
		if m.linked || m.isolated() {
			m.status = "Linked/Isolate ignores selector filters — press l or i to exit before toggling aliases."
			break
		}
		if m.subsystemID != "" {
			m.status = "Subsystem zoom ignores view selectors — press s or Esc to exit before toggling aliases."
			break
		}
		m.showAliases = !m.showAliases
		if !m.showAliases && m.tabGroup() == model.GroupNaming {
			m.tabIndex = 0
		}
		m.rebuildList()
		if m.showAliases {
			m.status = "Aliases shown (naming/info nodes and edges)."
		} else {
			m.status = "Aliases hidden."
		}
	case "u":
		m.openChoose("up")
	case "d":
		m.openChoose("down")
	case "backspace":
		m.goBack()
	case "r":
		m.refresh()
	case "e":
		m.export()
	case "E", "shift+e":
		m.exportVisible()
	}
	return m, nil
}

// toggleModulePriority flips driver module chains on the live graph, mirroring
// the GUI's HW→MOD / MOD→HW toolbar button. Default is hardware → module →
// logical; flipped is logical → module → hardware.
func (m *tuiModel) toggleModulePriority() {
	if m.g == nil {
		return
	}
	flipped := m.g.ReverseEdges("module-provides")
	m.flipModules = !m.flipModules
	m.opts.FlipModuleChain = m.flipModules
	if flipped > 0 {
		m.g.Finalize()
		layout.AssignRanks(m.g)
	}
	m.rebuildList()
	m.ensureListVisible()
	if m.flipModules {
		m.status = fmt.Sprintf("Driver priority: logical → module → hardware (flipped %d module links; e.g. ALSA → driver → PCI). Press m to flip back.", flipped)
	} else {
		m.status = fmt.Sprintf("Driver priority: hardware → module → logical (%d module links; e.g. PCI → driver → ALSA). Press m to flip.", flipped)
	}
}

func (m *tuiModel) subsystemPath() string {
	if m.subsystemID == "" || m.g == nil {
		return ""
	}
	if n := subsystem.Find(subsystem.Build(m.g), m.subsystemID); n != nil {
		return n.Path
	}
	return ""
}

func (m *tuiModel) sysRows() []subsystem.Row {
	if m.g == nil {
		return nil
	}
	if m.sysExpanded == nil {
		m.sysExpanded = subsystem.ExpandAll(subsystem.Build(m.g))
	}
	return subsystem.VisibleRows(subsystem.Build(m.g), m.sysExpanded)
}

func (m *tuiModel) sysRowIndex(rows []subsystem.Row, id string) int {
	for i, r := range rows {
		if r.Node.ID == id {
			return i
		}
	}
	return -1
}

func (m *tuiModel) openSysMenu() {
	if m.g == nil {
		return
	}
	if m.sysExpanded == nil {
		m.sysExpanded = subsystem.ExpandAll(subsystem.Build(m.g))
	}
	if m.subsystemID != "" {
		m.sysCursor = m.subsystemID
	} else {
		m.sysCursor = "all"
	}
	m.mode = "sys"
	m.sysOffset = 0
	m.status = "Subsystem zoom: choose a /sys-modeled subsystem (↑↓ move, ←/→ expand/collapse, Enter zoom, Esc close)."
}

func (m *tuiModel) toggleSysExpanded(id string) {
	if m.sysExpanded == nil {
		m.sysExpanded = subsystem.ExpandAll(subsystem.Build(m.g))
	}
	m.sysExpanded[id] = !m.sysExpanded[id]
	rows := m.sysRows()
	found := false
	for _, r := range rows {
		if r.Node.ID == m.sysCursor {
			found = true
			break
		}
	}
	if !found {
		m.sysCursor = id
	}
}

func (m *tuiModel) updateSys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	rows := m.sysRows()
	if len(rows) == 0 {
		m.mode = "normal"
		return m, nil
	}
	idx := m.sysRowIndex(rows, m.sysCursor)
	if idx < 0 {
		idx = 0
		m.sysCursor = rows[0].Node.ID
	}
	if isPageDownKey(msg) {
		m.sysCursor = rows[minInt(len(rows)-1, idx+5)].Node.ID
		return m, nil
	}
	if isPageUpKey(msg) {
		m.sysCursor = rows[maxInt(0, idx-5)].Node.ID
		return m, nil
	}
	switch msg.String() {
	case "esc", "q", "s":
		m.mode = "normal"
		m.status = "Subsystem zoom menu closed."
	case "up", "k":
		if idx > 0 {
			m.sysCursor = rows[idx-1].Node.ID
		}
	case "down", "j":
		if idx < len(rows)-1 {
			m.sysCursor = rows[idx+1].Node.ID
		}
	case "home":
		m.sysCursor = rows[0].Node.ID
	case "end":
		m.sysCursor = rows[len(rows)-1].Node.ID
	case "right", "l":
		row := rows[idx]
		if len(row.Node.Children) > 0 {
			if !row.Expanded {
				m.sysExpanded[row.Node.ID] = true
			} else {
				m.sysCursor = row.Node.Children[0].ID
			}
		}
	case "left", "h":
		row := rows[idx]
		if len(row.Node.Children) > 0 && row.Expanded {
			m.sysExpanded[row.Node.ID] = false
		} else if row.Parent != nil {
			m.sysCursor = row.Parent.ID
		}
	case "enter", "return":
		m.zoomToSubsystem(m.sysCursor)
	}
	return m, nil
}

// zoomToSubsystem applies (or clears, for "all") the /sys-modeled subsystem
// zoom. Group tabs and the alias toggle are suspended while zoomed; Linked and
// Isolate intersect with the subsystem branch.
func (m *tuiModel) zoomToSubsystem(id string) {
	if m.g == nil {
		return
	}
	node := subsystem.Find(subsystem.Build(m.g), id)
	if node == nil {
		return
	}
	m.mode = "normal"
	if node.ID == "all" || node.Path == "/" {
		was := m.subsystemID != ""
		m.subsystemID = ""
		if was && !m.isolated() && !m.linked {
			// Preserve the selected object when returning to view filters.
			if n := m.g.Node(m.selected); n != nil {
				if n.Group == model.GroupNaming && !m.showAliases {
					m.showAliases = true
				}
				if grp := m.tabGroup(); grp != "" && n.Group != grp {
					m.tabIndex = 0
				}
			}
		}
		m.rebuildList()
		m.ensureListVisible()
		if was {
			m.status = "Subsystem zoom off — showing the whole map again (tabs, aliases, Linked and Isolate apply as active)."
		}
		return
	}
	m.subsystemID = node.ID
	m.query = ""
	m.sysCursor = node.ID
	if n := m.g.Node(m.selected); n == nil || node.Match == nil || !node.Match(n) {
		// Pick an object inside the new subsystem before recomputing any
		// Linked/Isolate closure around it.
		m.selected = subsystem.FirstMatching(m.g, node.Match)
	}
	m.rebuildList()
	m.ensureListVisible()
	cnt := len(m.visible)
	m.status = fmt.Sprintf("Subsystem zoom: %s · %d object%s. Press s to change, Esc to exit.", node.Path, cnt, pluralTUI(cnt))
}

func (m *tuiModel) openChoose(dir string) {
	if m.selected == "" {
		return
	}
	n := m.g.Node(m.selected)
	if n == nil {
		return
	}
	var items []model.Neighbor
	var title string
	if dir == "up" {
		items = m.g.Upstream(m.selected, m.flow)
		title = fmt.Sprintf("▲ UPSTREAM from %s  [%s flow]", n.Label, m.flow)
	} else {
		items = m.g.Downstream(m.selected, m.flow)
		title = fmt.Sprintf("▼ DOWNSTREAM from %s  [%s flow]", n.Label, m.flow)
	}
	if len(items) == 0 {
		m.status = fmt.Sprintf("No %s neighbours in %s flow.", dir, m.flow)
		return
	}
	if len(items) == 1 {
		m.jumpTo(items[0].Node.ID)
		m.status = fmt.Sprintf("Moved %s to %s.", dir, items[0].Node.Label)
		return
	}
	m.mode = "choose"
	m.chooseTitle = title
	m.chooseItems = items
	m.chooseIndex = 0
}

func (m *tuiModel) updateChoose(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if isPageDownKey(msg) {
		if len(m.chooseItems) > 0 {
			m.chooseIndex = minInt(len(m.chooseItems)-1, m.chooseIndex+5)
		}
		return m, nil
	}
	if isPageUpKey(msg) {
		m.chooseIndex = maxInt(0, m.chooseIndex-5)
		return m, nil
	}
	switch msg.String() {
	case "esc", "q":
		m.mode = "normal"
	case "up", "k":
		if m.chooseIndex > 0 {
			m.chooseIndex--
		}
	case "down", "j":
		if m.chooseIndex < len(m.chooseItems)-1 {
			m.chooseIndex++
		}
	case "home":
		m.chooseIndex = 0
	case "end":
		m.chooseIndex = len(m.chooseItems) - 1
	case "enter":
		if m.chooseIndex >= 0 && m.chooseIndex < len(m.chooseItems) {
			it := m.chooseItems[m.chooseIndex]
			m.mode = "normal"
			m.jumpTo(it.Node.ID)
			m.status = "Moved to " + it.Node.Label
		}
	}
	return m, nil
}

func (m *tuiModel) updateSearch(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if isDetailScrollDownKey(msg) {
		m.scrollDetail(1)
		return m, nil
	}
	if isDetailScrollUpKey(msg) {
		m.scrollDetail(-1)
		return m, nil
	}
	// Arrow/Page/Home/End navigate the filtered result list while the query
	// stays editable; Enter accepts the highlighted match.
	switch msg.String() {
	case "up":
		m.moveListBy(-1)
		return m, nil
	case "down":
		m.moveListBy(1)
		return m, nil
	case "home":
		m.moveListBy(-len(m.visible))
		return m, nil
	case "end":
		m.moveListBy(len(m.visible))
		return m, nil
	case "pgup":
		m.moveListBy(-maxInt(1, m.listRows()))
		return m, nil
	case "pgdown":
		m.moveListBy(maxInt(1, m.listRows()))
		return m, nil
	}
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = "normal"
		if m.query != "" {
			m.query = ""
			m.rebuildList()
			m.status = "Search cleared."
		}
	case tea.KeyEnter:
		m.mode = "normal"
		if len(m.visible) > 0 {
			idx := m.indexOfSelected()
			if idx < 0 {
				idx = 0
			}
			m.selected = m.visible[idx].ID
			m.ensureListVisible()
			m.detailOffset = 0
			matches := m.limitTotal
			if matches == 0 {
				matches = len(m.visible)
			}
			m.status = fmt.Sprintf("%d match(es) for %q; filter stays active until Esc.", matches, m.query)
		} else {
			m.status = "No objects match " + fmt.Sprintf("%q", m.query)
		}
	case tea.KeyBackspace:
		r := []rune(m.query)
		if len(r) > 0 {
			m.query = string(r[:len(r)-1])
			m.rebuildList()
		}
	case tea.KeyCtrlU:
		m.query = ""
		m.rebuildList()
	default:
		if len(msg.Runes) > 0 {
			m.query += string(msg.Runes)
			m.rebuildList()
		}
	}
	return m, nil
}

// toggleIsolate switches isolation Off <-> the last stop (default Direct),
// mirroring the GUI's i key. The stop's scope ignores view tabs, alias
// visibility and search filters; Linked is additive and unions the full
// relevant closure into any stop.
func (m *tuiModel) toggleIsolate() {
	if m.isolated() {
		m.setIsolation(tuiIsoOff)
		return
	}
	if m.selected == "" {
		m.status = "Select an object first, then press i to isolate its links."
		return
	}
	level := m.isolationLast
	if level == tuiIsoOff {
		level = tuiIsoDirect
	}
	m.setIsolation(level)
}

// cycleIsolationStop advances the isolation stop (I / Shift+i):
// Related -> Direct -> Dependencies -> Only selected -> Related. From Off it
// enters isolation at the last stop (default Direct).
func (m *tuiModel) cycleIsolationStop() {
	if m.selected == "" && m.isolation == tuiIsoOff {
		m.status = "Select an object first, then press i or I to isolate its links."
		return
	}
	next := m.isolation
	switch next {
	case tuiIsoOff:
		next = m.isolationLast
		if next == tuiIsoOff {
			next = tuiIsoDirect
		}
	case tuiIsoRelated:
		next = tuiIsoDirect
	case tuiIsoDirect:
		next = tuiIsoDependencies
	case tuiIsoDependencies:
		next = tuiIsoOnly
	default:
		next = tuiIsoRelated
	}
	m.setIsolation(next)
}

// isolationStatus is the status line for an active isolation stop.
func (m *tuiModel) isolationStatus() string {
	if !m.isolated() || m.selected == "" {
		return ""
	}
	label := m.selected
	if n := m.g.Node(m.selected); n != nil {
		label = n.Label
	}
	name := tuiIsoName(m.isolation)
	cnt := m.isolationScopeCount()
	if m.isolation == tuiIsoOnly && !m.linked {
		return fmt.Sprintf("Isolated (Only selected): showing only %s (view selectors bypassed). Press i or Esc to show all; I cycles stops.", label)
	}
	if m.linked {
		return fmt.Sprintf("Isolated (%s) + Linked: showing only %s and %d object%s (%s flow; view selectors bypassed). Press i or Esc to exit isolation; I cycles stops.", name, label, cnt, pluralTUI(cnt), m.flow)
	}
	var detail string
	switch m.isolation {
	case tuiIsoRelated:
		detail = fmt.Sprintf("full relevant closure in %s flow", m.flow)
	case tuiIsoDirect:
		detail = fmt.Sprintf("direct links in %s flow", m.flow)
	case tuiIsoDependencies:
		detail = "backing data dependency chain (module links follow logical → driver → hardware)"
	}
	return fmt.Sprintf("Isolated (%s) — %s: showing %s and %d object%s. Press i or Esc to exit; I cycles stops.", name, detail, label, cnt, pluralTUI(cnt))
}

// setIsolation selects an isolation stop. Turning isolation Off restores the
// normal list (Linked keeps its focused closure if still on).
func (m *tuiModel) setIsolation(level int) {
	if level < tuiIsoOff || level > tuiIsoOnly {
		return
	}
	if level > tuiIsoOff {
		m.isolationLast = level
	}
	if level == m.isolation {
		m.status = m.isolationStatus()
		return
	}
	m.isolation = level
	if level > tuiIsoOff && m.selected == "" {
		m.isolation = tuiIsoOff
		m.status = "Select an object first, then press i or I to isolate its links."
		return
	}
	m.rebuildList()
	m.ensureListVisible()
	if m.isolated() {
		m.status = m.isolationStatus()
		return
	}
	label := m.selected
	if n := m.g.Node(m.selected); n != nil {
		label = n.Label
	}
	if m.linked {
		cnt := m.relevantCount()
		m.status = fmt.Sprintf("Isolation off — Linked selector still shows %s and %d relevant object%s.", label, cnt, pluralTUI(cnt))
	} else {
		m.status = fmt.Sprintf("Isolation off — showing all objects around %s.", label)
	}
}

// cycleIsolation is an alias used by tests and docs.
func (m *tuiModel) cycleIsolation() { m.cycleIsolationStop() }

// toggleLinked switches the Linked selector: the selected object and every
// relevant object (full upstream + downstream closure in the active flow lens)
// are shown even if their groups are deselected in the view tabs, aliases are
// hidden or a search filter is active. It combines with Isolate: both enabled
// lists only the full relevant closure and bypasses view selectors.
func (m *tuiModel) toggleLinked() {
	if m.linked {
		m.linked = false
		// Without Isolate or a subsystem zoom the list follows the view
		// selectors again, so keep the selected object visible under them.
		if !m.isolated() && m.subsystemID == "" {
			if n := m.g.Node(m.selected); n != nil {
				if grp := m.tabGroup(); grp != "" && n.Group != grp {
					m.tabIndex = 0
				}
				if n.Group == model.GroupNaming && !m.showAliases {
					m.showAliases = true
				}
			}
		}
		m.rebuildList()
		if m.selected != "" {
			m.ensureListVisible()
		}
		if m.isolated() {
			cnt := m.isolationScopeCount()
			label := m.selected
			if n := m.g.Node(m.selected); n != nil {
				label = n.Label
			}
			m.status = fmt.Sprintf("Linked selector off — Isolation (%s) still shows %s and %d object%s (%s flow; view selectors bypassed).", tuiIsoName(m.isolation), label, cnt, pluralTUI(cnt), m.flow)
		} else {
			m.status = "Linked selector off — view tabs, aliases and search filter the list again."
		}
		return
	}
	if m.selected == "" {
		m.status = "Select an object first, then press l for the Linked selector."
		return
	}
	m.linked = true
	m.mode = "normal"
	m.query = ""
	label := m.selected
	if n := m.g.Node(m.selected); n != nil {
		label = n.Label
	}
	m.rebuildList()
	cnt := m.relevantCount()
	if m.isolated() {
		name := tuiIsoName(m.isolation)
		m.status = fmt.Sprintf("Linked selector on + Isolation (%s): showing only %s and %d relevant object%s (%s flow; view selectors bypassed). Press l again to return to the %s stop.", name, label, cnt, pluralTUI(cnt), m.flow, name)
	} else {
		m.status = fmt.Sprintf("Linked selector on: %s and %d relevant object%s shown regardless of view tabs, aliases or search (%s flow). Press l again to exit.", label, cnt, pluralTUI(cnt), m.flow)
	}
}

// pluralTUI is a small English plural helper for TUI status strings.
func pluralTUI(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func (m *tuiModel) refresh() {
	start := time.Now()
	if m.gitRepo != "" {
		loaded, err := gitstore.Load(m.gitRepo, m.gitCommit)
		if err != nil {
			m.status = "Refresh failed: " + err.Error()
			return
		}
		if commits, err := gitstore.ListCommits(m.gitRepo); err == nil {
			m.historyCommits = commits
		}
		m.g = loaded.Graph
		m.extras = append([]extras.Data(nil), loaded.Extras...)
		m.extrasLayoutKey = ""
		m.extrasLines = nil
		if m.extrasSel >= len(m.extras) {
			m.extrasSel = 0
		}
		layout.AssignRanks(m.g)
		m.initDur = time.Since(start)
		if m.g.Node(m.selected) == nil {
			m.selected = ""
		}
		m.rebuildList()
		if m.selected == "" && len(m.visible) > 0 {
			m.selected = m.visible[0].ID
		}
		m.ensureListVisible()
		m.status = fmt.Sprintf("Reloaded snapshot %s in %s: %d objects, %d flows.", loaded.Commit.Short, m.initDur.Round(time.Millisecond), len(m.g.Nodes), len(m.g.Edges))
		return
	}
	m.opts.FlipModuleChain = m.flipModules
	copts := collect.Options{Root: m.opts.Root, DisableCommands: m.opts.NoCommands, FlipModuleChain: m.flipModules}
	if m.opts.TimeoutSeconds > 0 {
		copts.CommandTimeout = time.Duration(m.opts.TimeoutSeconds) * time.Second
	}
	g := collect.Collect(copts)
	layout.AssignRanks(g)
	m.g = g
	m.initDur = time.Since(start)
	if m.g.Node(m.selected) == nil {
		m.selected = ""
	}
	m.rebuildList()
	if m.selected == "" && len(m.visible) > 0 {
		m.selected = m.visible[0].ID
	}
	m.ensureListVisible()
	m.status = fmt.Sprintf("Refreshed in %s: %d objects, %d flows.", m.initDur.Round(time.Millisecond), len(g.Nodes), len(g.Edges))
}

func (m *tuiModel) export() {
	m.exportMode("wire-export", false)
}

func (m *tuiModel) exportVisible() {
	m.exportMode("wire-export", true)
}

// exportMode writes the full graph (prefix wire) or the currently visible
// list's subset (prefix wire-view).
func (m *tuiModel) exportMode(dir string, visible bool) {
	prefix := "wire"
	g := m.g
	label := "full graph"
	if visible {
		allow := make(map[string]bool, len(m.visible))
		for _, n := range m.visible {
			allow[n.ID] = true
		}
		if len(allow) == 0 {
			m.status = "Export view: no visible objects to export."
			return
		}
		g = m.g.Subgraph(allow)
		prefix = "wire-view"
		label = "visible view"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		m.status = "Export failed: " + err.Error()
		return
	}
	write := func(name string, data []byte) error {
		return os.WriteFile(filepath.Join(dir, name), data, 0o644)
	}
	text := render.Text(g, render.TextOptions{Color: false, Width: 110, ShowAliases: m.showAliases})
	js, err := render.JSON(g)
	if err == nil {
		err = write(prefix+".json", js)
	}
	if err == nil {
		err = write(prefix+".txt", []byte(text))
	}
	if err == nil {
		err = write(prefix+".dot", []byte(render.DOT(g)))
	}
	if err == nil {
		err = write(prefix+".mmd", []byte(render.Mermaid(g)))
	}
	if err != nil {
		m.status = "Export failed: " + err.Error()
		return
	}
	abs, _ := filepath.Abs(dir)
	m.status = fmt.Sprintf("Exported %s (%d objects, %d flows) as %s.* to %s", label, len(g.Nodes), len(g.Edges), prefix, abs)
}

// ---- view ----

func groupLip(group string) lipgloss.Color {
	r, g, b := render.GroupColor(group)
	return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", r, g, b))
}

func (m *tuiModel) View() string {
	if m.width == 0 || m.height == 0 {
		return "Loading WIRE…"
	}
	if m.height < 16 || m.width < 70 {
		return ansi.Truncate(fmt.Sprintf("WIRE TUI needs at least 70×16 cells (now %d×%d). Resize or press q.", m.width, m.height), maxInt(20, m.width), "…")
	}
	accent := lipgloss.Color("#38bdf8")
	muted := lipgloss.Color("#94a3b8")
	textCol := lipgloss.Color("#e2e8f0")
	borderCol := lipgloss.Color("#334155")
	activeBorder := lipgloss.Color("#38bdf8")
	bgSel := lipgloss.Color("#17324d")
	bgPanel := lipgloss.Color("#0f172a")

	// Header.
	var hdr strings.Builder
	scope := "non-root"
	if m.g.IsRoot {
		scope = "root"
	}
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#f8fafc")).Render("⬡ WIRE TUI")
	info := lipgloss.NewStyle().Foreground(muted).Render(fmt.Sprintf("  %s · %s · %d objects / %d flows · %s · collected in %s", m.g.Hostname, m.g.Kernel, len(m.g.Nodes), len(m.g.Edges), scope, m.initDur.Round(time.Millisecond)))
	hdr.WriteString(ansi.Truncate(title+info, m.width, "…") + "\n")

	// Tab bar.
	var tabParts []string
	for i, t := range tabs {
		cnt := 0
		for _, n := range m.g.Nodes {
			if t.group == "" || n.Group == t.group {
				cnt++
			}
		}
		label := t.label
		if t.key != "" {
			label = fmt.Sprintf("%s %s", t.key, t.label)
		}
		if m.tabIndex == i {
			tabParts = append(tabParts, lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#0b1020")).Background(accent).Padding(0, 1).Render(label))
		} else {
			tabParts = append(tabParts, lipgloss.NewStyle().Foreground(muted).Render(label+fmt.Sprintf("(%d)", cnt)))
		}
	}
	hdr.WriteString(ansi.Truncate(strings.Join(tabParts, " "), m.width, "…") + "\n")

	// Context line: flow lens, search, aliases.
	flowStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#0b1020")).Background(lipgloss.Color("#fbbf24")).Padding(0, 1)
	flowColor := map[string]string{model.FlowAll: "#fbbf24", model.FlowData: "#34d399", model.FlowInfo: "#e879f9"}[m.flow]
	flowStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#0b1020")).Background(lipgloss.Color(flowColor)).Padding(0, 1)
	ctx := flowStyle.Render("flow: "+m.flow) + " "
	if m.showAliases {
		ctx += lipgloss.NewStyle().Foreground(lipgloss.Color("#e879f9")).Render("aliases: on")
	} else {
		ctx += lipgloss.NewStyle().Foreground(muted).Render("aliases: off")
	}
	if m.flipModules {
		ctx += "  " + lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24")).Render("MOD→HW")
	} else {
		ctx += "  " + lipgloss.NewStyle().Foreground(muted).Render("HW→MOD")
	}
	if m.subsystemID != "" {
		path := m.subsystemPath()
		if path == "" {
			path = m.subsystemID
		}
		ctx += "  " + lipgloss.NewStyle().Bold(true).Foreground(accent).Render("sys: "+path)
	}
	if m.isolated() && m.linked {
		ctx += "  " + lipgloss.NewStyle().Bold(true).Foreground(accent).Render(fmt.Sprintf("isolate+linked: %s · %d relevant", tuiIsoName(m.isolation), m.relevantCount()))
	} else if m.isolated() {
		ctx += "  " + lipgloss.NewStyle().Bold(true).Foreground(accent).Render(fmt.Sprintf("isolate: %s · %d object%s", tuiIsoName(m.isolation), m.isolationScopeCount(), pluralTUI(m.isolationScopeCount())))
	} else if m.linked {
		ctx += "  " + lipgloss.NewStyle().Bold(true).Foreground(accent).Render(fmt.Sprintf("linked: %d relevant", m.relevantCount()))
	}
	if len(m.filters) > 0 {
		ctx += "  " + lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24")).Render(fmt.Sprintf("filters: %d", len(m.filters)))
	}
	if m.mode == "search" {
		ctx += "   " + lipgloss.NewStyle().Bold(true).Foreground(accent).Render("Search: ") + m.query + lipgloss.NewStyle().Foreground(accent).Render("█")
		if m.query != "" {
			ctx += lipgloss.NewStyle().Foreground(muted).Render(fmt.Sprintf("  (%d matches)", len(m.visible)))
		}
	} else if m.query != "" {
		ctx += lipgloss.NewStyle().Foreground(muted).Render(fmt.Sprintf("   filter: %q (%d)", m.query, len(m.visible)))
	}
	if m.mode == "choose" {
		ctx += "   " + lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24")).Render("choose a neighbour ↑↓ + Enter, Esc cancels")
	}
	if m.mode == "sys" {
		ctx += "   " + lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24")).Render("subsystem zoom ↑↓ ←→ Enter zoom Esc cancel")
	}
	if m.mode == "views" {
		ctx += "   " + lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24")).Render("view menu ↑↓ Enter switch Esc cancel")
	}
	if m.mode == "history" {
		hint := "history: type to filter ↑↓ Enter load Esc close"
		if m.historyDiffPick {
			hint = "history: choose commit for diff · Enter show · Ctrl+B base · Esc cancel"
		} else {
			hint = "history: type to filter ↑↓ Enter load · Ctrl+D diff · Esc close"
		}
		ctx += "   " + lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24")).Render(hint)
	} else if m.mode == "extras" {
		ctx += "   " + lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24")).Render("extra data: ↑↓ output · t format · PgUp/PgDn scroll · Esc close")
	} else if m.mode == "logs" {
		ctx += "   " + lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24")).Render("log pager: ↑↓/j/k PgUp/PgDn scroll · Esc close")
	} else if m.mode == "filter" {
		ctx += "   " + lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24")).Render("filter menu: ↑↓ Enter select · Esc close")
	} else if m.mode == "filters" {
		ctx += "   " + lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24")).Render("filter editor: ↑↓ select · w toggle · d remove · c clear · Esc close")
	} else if m.mode == "diff" {
		ctx += "   " + lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24")).Render("diff: ↑↓ PgUp/PgDn scroll · Esc close")
	} else if m.gitRepo != "" {
		short := m.gitCommit
		if len(short) > 8 {
			short = short[:8]
		}
		ctx += "  " + lipgloss.NewStyle().Foreground(muted).Render("snapshot "+short)
	}
	hdr.WriteString(ansi.Truncate(ctx, m.width, "…") + "\n")

	// Layout geometry.
	bodyH := m.height - 5
	contentH := bodyH - 2
	innerW := m.width - 4
	leftW := innerW * 42 / 100
	if leftW < 34 {
		leftW = 34
	}
	if leftW > 76 {
		leftW = 76
	}
	rightW := innerW - leftW

	// Left pane: object list.
	var leftLines []string
	if m.mode == "extras" {
		leftLines = m.extrasListLines(leftW, contentH)
	} else if m.mode == "diff" {
		leftLines = m.diffOverviewLines(leftW, contentH)
	} else {
		listTitle := fmt.Sprintf(" Objects · %s · %d shown ", tabs[m.tabIndex].label, len(m.visible))
		if m.subsystemID != "" {
			path := m.subsystemPath()
			if path == "" {
				path = m.subsystemID
			}
			prefix := "Subsystem"
			switch {
			case m.isolated() && m.linked:
				prefix = fmt.Sprintf("Isolation (%s) + Linked + Subsystem", tuiIsoShort(m.isolation))
			case m.isolated():
				prefix = fmt.Sprintf("Isolation (%s) + Subsystem", tuiIsoShort(m.isolation))
			case m.linked:
				prefix = "Linked + Subsystem"
			}
			listTitle = fmt.Sprintf(" %s · %s · %d shown ", prefix, path, len(m.visible))
			if m.query != "" {
				listTitle += fmt.Sprintf("· filter %q ", m.query)
			}
		} else if m.linked || m.isolated() {
			label := m.selected
			if sn := m.g.Node(m.selected); sn != nil {
				label = sn.Label
			}
			switch {
			case m.isolated() && m.linked:
				listTitle = fmt.Sprintf(" Isolation (%s) + Linked · %s · %d relevant shown ", tuiIsoShort(m.isolation), label, maxInt(0, len(m.visible)-1))
			case m.isolated():
				listTitle = fmt.Sprintf(" Isolation (%s) · %s · %d shown ", tuiIsoShort(m.isolation), label, len(m.visible))
			default:
				listTitle = fmt.Sprintf(" Linked selector · %s · %d relevant shown ", label, maxInt(0, len(m.visible)-1))
			}
		} else if m.query != "" {
			listTitle = fmt.Sprintf(" Objects · %s · filter %q · %d shown ", tabs[m.tabIndex].label, m.query, len(m.visible))
		}
		if m.limitHidden > 0 {
			listTitle = strings.TrimSuffix(listTitle, " ") + fmt.Sprintf(" · limit %d/%d (n more) ", m.limitShown, m.limitTotal)
		} else if m.nodeLimit < 0 && m.limitTotal > 0 {
			listTitle = strings.TrimSuffix(listTitle, " ") + fmt.Sprintf(" · all %d (limit off, N auto) ", m.limitTotal)
		}
		leftLines = append(leftLines, lipgloss.NewStyle().Bold(true).Foreground(accent).Render(ansi.Truncate(listTitle, leftW, "…")))
		m.ensureListVisible()
		if len(m.visible) == 0 {
			leftLines = append(leftLines, lipgloss.NewStyle().Foreground(muted).Render("  (no objects in this view)"))
		}
		for i := m.listOffset; i < len(m.visible) && len(leftLines) < contentH; i++ {
			n := m.visible[i]
			glyph := lipgloss.NewStyle().Foreground(groupLip(n.Group)).Render(render.KindGlyph(n.Kind))
			label := n.Label
			suffix := ""
			if n.Kind == "alias" {
				if t := m.g.Node(n.Attrs["target"]); t != nil {
					suffix = " → " + t.Label
				}
			} else if n.Subtitle != "" {
				suffix = "  " + n.Subtitle
			}
			plain := ansi.Truncate(glyph+" "+label+lipgloss.NewStyle().Foreground(muted).Render(suffix), leftW-2, "…")
			if n.ID == m.selected {
				leftLines = append(leftLines, lipgloss.NewStyle().Background(bgSel).Foreground(textCol).Bold(true).Width(leftW).Render("▸ "+plain))
			} else {
				leftLines = append(leftLines, lipgloss.NewStyle().Width(leftW).Render("  "+plain))
			}
		}
	}
	for len(leftLines) < contentH {
		leftLines = append(leftLines, strings.Repeat(" ", leftW))
	}
	leftBox := lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(borderCol).Width(leftW).Height(contentH).Background(bgPanel).Render(strings.Join(leftLines[:contentH], "\n"))

	// Right pane content.
	var rightLines []string
	switch m.mode {
	case "help":
		allHelp := m.helpLines(rightW)
		m.helpOffset = m.clampHelpOffset(len(allHelp), contentH)
		end := minInt(len(allHelp), m.helpOffset+contentH)
		rightLines = append(rightLines, allHelp[m.helpOffset:end]...)
	case "choose":
		rightLines = m.chooseLines(rightW, contentH)
	case "sys":
		rightLines = m.subsystemLines(rightW, contentH)
	case "views":
		rightLines = m.viewLines(rightW, contentH)
	case "compare":
		rightLines = m.compareLines(rightW, contentH)
	case "history":
		rightLines = m.historyLines(rightW, contentH)
	case "extras":
		rightLines = m.extrasDetailLines(rightW, contentH)
	case "logs":
		rightLines = m.logsDetailLines(rightW, contentH)
	case "filter":
		rightLines = m.filterMenuLines(rightW, contentH)
	case "filters":
		rightLines = m.filterEditorLines(rightW, contentH)
	case "diff":
		rightLines = m.diffContentLines(rightW, contentH)
	default:
		rightLines = m.detailLines(rightW, contentH)
	}
	for len(rightLines) < contentH {
		rightLines = append(rightLines, "")
	}
	rightBox := lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(activeBorder).Width(rightW).Height(contentH).Background(bgPanel).Render(strings.Join(rightLines[:contentH], "\n"))

	body := lipgloss.JoinHorizontal(lipgloss.Top, leftBox, rightBox)

	// Footer.
	hints := "↑↓ · PgUp/Dn · Shift/Ctrl+↑↓ detail · u/d · i iso · I stop · l link · f flow · F filters · m prio · s sys · v views · n/N limit · h hist · C compare · x data · D diff · J journal · S syslog · Tab · / find · a · Bksp · r · e export · ?/q"
	footer1 := lipgloss.NewStyle().Foreground(muted).Render(ansi.Truncate(hints, m.width, "…"))
	line2 := ""
	if m.mode == "help" {
		_, rw, ch, _ := m.paneGeometry()
		total := len(m.helpLines(rw))
		first := m.clampHelpOffset(total, ch) + 1
		last := minInt(total, first+ch-1)
		helpLabel := "Help"
		if m.firstUseHelp {
			helpLabel = "First-use help"
		}
		line2 = lipgloss.NewStyle().Foreground(accent).Render(fmt.Sprintf("%s %d–%d of %d · ↑↓/PgUp/PgDn scroll · any other key closes", helpLabel, first, last, total))
	} else if m.mode == "search" {
		line2 = lipgloss.NewStyle().Foreground(accent).Render("Type to filter · ↑↓/PgUp/PgDn select · Enter accept · Esc clear")
	} else if m.mode == "sys" {
		line2 = lipgloss.NewStyle().Foreground(accent).Render("↑↓/j/k move · ←/→ or h/l expand/collapse · Home/End · PgUp/PgDn · Enter zoom · Esc/s close")
	} else if m.mode == "views" {
		line2 = lipgloss.NewStyle().Foreground(accent).Render("↑↓/j/k move · Home/End · PgUp/PgDn · Enter switch · digits jump · Esc/v close")
	} else if m.mode == "compare" {
		line2 = lipgloss.NewStyle().Foreground(accent).Render("Type to filter · ↑↓/PgUp/PgDn · Enter select/compare · b base · Esc/C close")
	} else if m.mode == "history" {
		hint := "Type to filter commits · ↑↓/PgUp/PgDn select · Enter load snapshot · Esc close"
		if m.historyDiffPick {
			hint = "Type to filter · ↑↓/PgUp/PgDn select · Enter diff · Ctrl+B base · Esc close"
		} else {
			hint = "Type to filter · ↑↓/PgUp/PgDn select · Enter load · Ctrl+D diff · Ctrl+B base · Esc close"
		}
		line2 = lipgloss.NewStyle().Foreground(accent).Render(hint)
	} else if m.mode == "extras" {
		line2 = lipgloss.NewStyle().Foreground(accent).Render("↑↓ choose output · t cycles format · PgUp/PgDn scroll · Esc close")
	} else if m.mode == "filter" {
		line2 = lipgloss.NewStyle().Foreground(accent).Render("↑↓/j/k move · Enter choose · Esc/q close")
	} else if m.mode == "filters" {
		line2 = lipgloss.NewStyle().Foreground(accent).Render("↑↓/j/k move · w/space toggle whitelist/blacklist · d/Del remove · c clear all · Esc/q/F close")
	} else if m.mode == "logs" {
		total := len(m.logLines)
		first := m.logScroll + 1
		last := minInt(total, m.logScroll+m.logVisible)
		if total == 0 {
			first, last = 0, 0
		}
		line2 = lipgloss.NewStyle().Foreground(accent).Render(fmt.Sprintf("%s · %d–%d of %d · ↑↓/j/k PgUp/PgDn scroll · J journal · S syslog · Esc closes", m.logView.Title, first, last, total))
	} else if m.mode == "diff" {
		line2 = lipgloss.NewStyle().Foreground(accent).Render("↑↓/PgUp/PgDn/Home/End scroll diff · h history · Esc close (returns to snapshot)")
	} else if m.status != "" {
		line2 = lipgloss.NewStyle().Foreground(lipgloss.Color("#fde68a")).Render(m.status)
	} else if m.selected != "" {
		trail := m.flowTrail(m.selected)
		line2 = lipgloss.NewStyle().Foreground(muted).Render("trail: ") + trail
	}
	footer2 := ansi.Truncate(line2, m.width, "…")

	return hdr.String() + body + "\n" + footer1 + "\n" + footer2
}

func (m *tuiModel) subsystemLines(w, h int) []string {
	accent := lipgloss.Color("#38bdf8")
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8"))
	bold := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24"))
	lines := []string{
		bold.Render(ansi.Truncate(" Subsystem zoom — tree modeled on /sys", w, "…")),
		muted.Render(ansi.Truncate(" Choose a branch to zoom the object list; view tabs and aliases are suspended while zoomed.", w, "…")),
		"",
	}
	rows := m.sysRows()
	if len(rows) == 0 {
		return append(lines, muted.Render("  (no subsystems)"))
	}
	if m.sysCursor == "" {
		m.sysCursor = rows[0].Node.ID
	}
	idx := m.sysRowIndex(rows, m.sysCursor)
	if idx < 0 {
		idx = 0
		m.sysCursor = rows[0].Node.ID
	}
	avail := h - len(lines)
	if avail < 1 {
		avail = 1
	}
	footer := len(rows) > avail
	if footer && avail > 1 {
		avail--
	}
	if idx < m.sysOffset {
		m.sysOffset = idx
	}
	if idx >= m.sysOffset+avail {
		m.sysOffset = idx - avail + 1
	}
	maxOff := len(rows) - avail
	if maxOff < 0 {
		maxOff = 0
	}
	if m.sysOffset > maxOff {
		m.sysOffset = maxOff
	}
	if m.sysOffset < 0 {
		m.sysOffset = 0
	}
	for i := m.sysOffset; i < len(rows) && i < m.sysOffset+avail && len(lines) < h; i++ {
		row := rows[i]
		isCursor := row.Node.ID == m.sysCursor
		isActive := row.Node.ID == m.subsystemID || (m.subsystemID == "" && row.Node.ID == "all")
		marker := "·"
		if len(row.Node.Children) > 0 {
			marker = "▸"
			if row.Expanded {
				marker = "▾"
			}
		}
		indent := strings.Repeat("  ", row.Depth)
		activeMark := "  "
		if isActive {
			activeMark = lipgloss.NewStyle().Foreground(accent).Render("● ")
		}
		label := row.Node.Name
		pathInfo := ""
		if row.Node.Path != "" && row.Node.Path != "/" && row.Node.Path != row.Node.Name {
			pathInfo = "  " + muted.Render(row.Node.Path)
		}
		count := muted.Render(fmt.Sprintf("  (%d)", row.Node.Count))
		plain := fmt.Sprintf("%s%s %s%s%s%s", indent, marker, activeMark, label, pathInfo, count)
		if isCursor {
			lines = append(lines, lipgloss.NewStyle().Background(lipgloss.Color("#17324d")).Bold(true).Width(w).Render("▸ "+ansi.Truncate(plain, w-2, "…")))
		} else {
			lines = append(lines, "  "+ansi.Truncate(plain, w-2, "…"))
		}
	}
	if footer && len(lines) < h {
		footerText := fmt.Sprintf("  %d–%d of %d · ↑↓ move · ←→ expand/collapse · Enter zoom · Esc close",
			m.sysOffset+1, minInt(len(rows), m.sysOffset+avail), len(rows))
		lines = append(lines, muted.Render(ansi.Truncate(footerText, w, "…")))
	}
	return lines
}

func (m *tuiModel) viewLines(w, h int) []string {
	accent := lipgloss.Color("#38bdf8")
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8"))
	bold := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24"))
	lines := []string{
		bold.Render(ansi.Truncate(" View menu — jump to a system view", w, "…")),
		muted.Render(ansi.Truncate(" Choose a view to switch the object list; Esc cancels.", w, "…")),
		"",
	}
	if len(tabs) == 0 {
		return lines
	}
	avail := h - len(lines)
	if avail < 1 {
		avail = 1
	}
	footer := len(tabs) > avail
	if footer && avail > 1 {
		avail--
	}
	if m.viewCursor < 0 {
		m.viewCursor = 0
	}
	if m.viewCursor >= len(tabs) {
		m.viewCursor = len(tabs) - 1
	}
	if m.viewCursor < m.viewOffset {
		m.viewOffset = m.viewCursor
	}
	if m.viewCursor >= m.viewOffset+avail {
		m.viewOffset = m.viewCursor - avail + 1
	}
	maxOff := len(tabs) - avail
	if maxOff < 0 {
		maxOff = 0
	}
	if m.viewOffset > maxOff {
		m.viewOffset = maxOff
	}
	if m.viewOffset < 0 {
		m.viewOffset = 0
	}
	for i := m.viewOffset; i < len(tabs) && i < m.viewOffset+avail && len(lines) < h; i++ {
		t := tabs[i]
		key := "  "
		if t.key != "" {
			key = t.key + " "
		}
		active := "  "
		if i == m.tabIndex {
			active = lipgloss.NewStyle().Foreground(accent).Render("● ")
		}
		label := fmt.Sprintf("%s%-14s %d object%s", key, t.label, m.tabCount(i), pluralTUI(m.tabCount(i)))
		plain := fmt.Sprintf("%s%s", active, label)
		if i == m.viewCursor {
			lines = append(lines, lipgloss.NewStyle().Background(lipgloss.Color("#17324d")).Bold(true).Width(w).Render("▸ "+ansi.Truncate(plain, w-2, "…")))
		} else {
			lines = append(lines, "  "+ansi.Truncate(plain, w-2, "…"))
		}
	}
	if footer && len(lines) < h {
		footerText := fmt.Sprintf("  %d–%d of %d · ↑↓ move · Enter switch · Esc close", m.viewOffset+1, minInt(len(tabs), m.viewOffset+avail), len(tabs))
		lines = append(lines, muted.Render(ansi.Truncate(footerText, w, "…")))
	}
	return lines
}

func (m *tuiModel) chooseLines(w, h int) []string {
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8"))
	bold := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24"))
	lines := []string{bold.Render(ansi.Truncate(m.chooseTitle, w, "…")), muted.Render("Select a neighbour to move to it; Esc cancels."), ""}
	avail := h - len(lines)
	if avail < 1 {
		avail = 1
	}
	start := 0
	if m.chooseIndex >= avail {
		start = m.chooseIndex - avail + 1
	}
	for i := start; i < len(m.chooseItems) && len(lines) < h; i++ {
		it := m.chooseItems[i]
		via := it.Edge.Label
		if via == "" {
			via = it.Edge.Kind
		}
		cls := it.Edge.Class
		plain := fmt.Sprintf("%s %-8s %-34s %s", render.KindGlyph(it.Node.Kind), "["+cls+"]", it.Node.Label, muted.Render("via "+via))
		if i == m.chooseIndex {
			lines = append(lines, lipgloss.NewStyle().Background(lipgloss.Color("#17324d")).Bold(true).Width(w).Render("▸ "+ansi.Truncate(plain, w-2, "…")))
		} else {
			lines = append(lines, "  "+ansi.Truncate(plain, w-2, "…"))
		}
	}
	if len(m.chooseItems) > avail {
		lines = append(lines, muted.Render(fmt.Sprintf("  %d–%d of %d", start+1, minInt(len(m.chooseItems), start+avail-1), len(m.chooseItems))))
	}
	return lines
}

// clampHelpOffset keeps the help scroll window within the wrapped help lines.
func (m *tuiModel) clampHelpOffset(total, visible int) int {
	if visible < 1 {
		visible = 1
	}
	maxOff := total - visible
	if maxOff < 0 {
		maxOff = 0
	}
	if m.helpOffset > maxOff {
		m.helpOffset = maxOff
	}
	if m.helpOffset < 0 {
		m.helpOffset = 0
	}
	return m.helpOffset
}

func (m *tuiModel) scrollHelp(delta int) {
	_, rw, ch, _ := m.paneGeometry()
	total := len(m.helpLines(rw))
	m.helpOffset += delta
	m.clampHelpOffset(total, ch)
}

func (m *tuiModel) updateHelp(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if isPageDownKey(msg) {
		m.scrollHelp(maxInt(2, m.detailRows()-2))
		return m, nil
	}
	if isPageUpKey(msg) {
		m.scrollHelp(-maxInt(2, m.detailRows()-2))
		return m, nil
	}
	switch msg.String() {
	case "up", "k":
		m.scrollHelp(-1)
		return m, nil
	case "down", "j":
		m.scrollHelp(1)
		return m, nil
	case "home":
		m.helpOffset = 0
		return m, nil
	case "end":
		_, rw, ch, _ := m.paneGeometry()
		m.helpOffset = len(m.helpLines(rw))
		m.clampHelpOffset(len(m.helpLines(rw)), ch)
		return m, nil
	}
	m.mode = "normal"
	m.firstUseHelp = false
	m.helpOffset = 0
	return m, nil
}

func (m *tuiModel) helpLines(w int) []string {
	accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#38bdf8"))
	var firstUse []string
	if m.firstUseHelp {
		amber := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24"))
		firstUse = []string{
			amber.Render("FIRST USE — quick tour of new ways to navigate"),
			"",
			accent.Render("View selector"),
			"  v  view menu: jump to any view/system or All",
			"     ↑↓/j/k · Home/End · PgUp/PgDn · Enter · Esc closes",
			"",
			accent.Render("Filters (right-click / F)"),
			"  right-click attr/list row → whitelist or blacklist",
			"     whitelist shows field = value; blacklist hides it",
			"  F  editor: w/space toggle, d/Del remove, c clear all",
			"",
			accent.Render("Other shortcuts"),
			"  v views · F filters · J journal · S syslog · x data",
			"  D diff · h history · s subsystem tree · / search",
			"  f flow · m driver priority · i isolate · I stops",
			"  l Linked · a aliases · r rescan · e/E export · ? help",
			"",
			lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8")).Render("Press ↑↓/PgUp/PgDn to scroll; any other key closes."),
			"",
		}
	}
	help := append(firstUse, []string{
		accent.Render("WIRE TUI — keys & flow model"),
		"",
		accent.Render("Navigate"),
		"  ↑/↓ or k/j        select object in the list   ·   Home/End first / last",
		"  PgUp / PgDn       page the object list up / down",
		"  Shift/Ctrl+↑↓     scroll the detail pane (also Ctrl+PgUp/PgDn)",
		"  mouse             click tabs/list/chooser/sys rows; wheel scrolls list/detail",
		"  u / d             walk UPSTREAM / DOWNSTREAM from the selected object",
		"                    (one neighbour: jump; several: chooser)",
		"  Backspace         go back in the walk history",
		"  Tab / Shift+Tab   cycle views (All, Storage, Net, TTY, Filesystems,",
		"  or 1…9, 0         Audio, HW, Modules, Aliases, Boot & BIOS, Services, Procs, Virt, Sockets, FDs, Packages)",
		"  v                 view menu: jump to any view/system (↓/↑ Enter; Esc closes)",
		"  n / N             expand the node budget (+120) / toggle show-all ↔ automatic limit",
		"  /                 search/filter id, label, attrs, IP, UUID, mountpoint",
		"                    Enter keeps the filter; Esc clears it",
		"",
		accent.Render("Flow lenses (f)"),
		"  all               logical + informational edges",
		"  data              hardware, backing, mappings, consumers, audio signals",
		"  info              naming only: alias → target",
		"",
		accent.Render("Other"),
		"  a                 show/hide aliases (visible targets; Aliases tab = all)",
		"  f                 cycle flow lens (all → data → info)",
		"  m                 driver priority: hardware → module → logical / reverse",
		"  s                 subsystem zoom tree (/sys/modeled); Esc exits zoom",
		"  h                 git history: searchable commit picker (when started with --git)",
		"  C                 branch compare: pick two branches to diff their snapshot heads",
		"                    Ctrl+B marks diff base; Ctrl+D compares base/current with highlighted commit",
		"  x                 extra command data viewer (when snapshot has --extra-commands); t cycles format",
		"  D                 compare current snapshot with another commit (opens diff picker)",
		"  i                 isolate Off <-> last stop (default Direct); ignores filters",
		"  I                 cycle isolation stop: Related → Direct → Deps → Only",
		"  l                 linked: selected + ALL relevant objects; ignores filters",
		"                    i + l combine: only the full relevant closure",
		"  r                 re-scan the system",
		"  e / E             export full graph / visible view to ./wire-export (wire*. / wire-view*)",
		"  click             click an OPEN FILE DESCRIPTORS row in the detail pane to inspect the file",
		"  right click       right-click a detail attribute or list row to whitelist/blacklist its field = value",
		"  F                 filter editor: list/toggle/remove/clear active whitelist/blacklist filters",
		"  J                 journal for the selected systemd service/socket (scrollable pager)",
		"  S                 scan syslog for the selected systemd service/socket (scrollable pager)",
		"  ?                 this help (↑↓/PgUp/PgDn scroll; any other key closes)",
		"  q                 quit",
		accent.Render("Reading the map"),
		"  Upstream   = hardware, backing, parents, module dependencies, aliases.",
		"  Downstream = filesystems, mounts, upper interfaces, addresses, streams.",
		"  Solid/data edges are logical flows; alias edges are informational.",
		"  ↑↓ / PgUp / PgDn scroll this help; any other key closes it.",
	}...)
	for i := range help {
		help[i] = ansi.Truncate(help[i], w, "…")
	}
	return help
}

func (m *tuiModel) detailLines(w int, h int) []string {
	m.detailLinks = nil
	n := m.g.Node(m.selected)
	if n == nil {
		return []string{lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8")).Render("No object selected.")}
	}
	accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#38bdf8"))
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8"))
	textCol := lipgloss.NewStyle().Foreground(lipgloss.Color("#e2e8f0"))
	keyStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#7dd3fc"))
	glyph := lipgloss.NewStyle().Foreground(groupLip(n.Group)).Render(render.KindGlyph(n.Kind))
	title := glyph + " " + lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#f8fafc")).Render(n.Label)
	if n.Status != "" {
		statusCol := "#34d399"
		if n.Status == "inactive" || n.Status == "down" || n.Status == "unbound" || n.Status == "error" {
			statusCol = "#f87171"
		} else if n.Status == "degraded" || n.Status == "unknown" || n.Status == "suspended" || n.Status == "limited" {
			statusCol = "#fbbf24"
		} else if n.Status == "available" {
			statusCol = "#94a3b8"
		}
		title += "  " + lipgloss.NewStyle().Foreground(lipgloss.Color(statusCol)).Render("● "+n.Status)
	}
	var lines []string
	lines = append(lines, ansi.Truncate(title, w, "…"))
	meta := fmt.Sprintf("%s · %s · id %s", n.Kind, model.GroupTitles[n.Group], n.ID)
	lines = append(lines, muted.Render(ansi.Truncate(meta, w, "…")))
	if n.Title != "" && n.Title != n.Label {
		for _, ln := range wrapPlain(n.Title, w, "") {
			lines = append(lines, textCol.Render(ln))
		}
	}
	if n.Subtitle != "" {
		for _, ln := range wrapPlain(n.Subtitle, w, "") {
			lines = append(lines, lipgloss.NewStyle().Italic(true).Foreground(lipgloss.Color("#cbd5e1")).Render(ln))
		}
	}
	lines = append(lines, muted.Render(strings.Repeat("─", maxInt(10, minInt(w, 60)))))
	lines = append(lines, accent.Render("ATTRIBUTES"))
	linkStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#38bdf8")).Underline(true)
	for _, k := range n.SortedAttrKeys() {
		v := n.Attrs[k]
		if v == "" {
			continue
		}
		if n.Kind == "package" && (k == "contents" || k == "depends") {
			continue
		}
		label := model.AttrDisplayName(k)
		linkTarget := refs.ResolveAttr(m.g, n, k, v)
		if strings.Contains(v, "\n") {
			lines = append(lines, keyStyle.Render(label+":"))
			for _, part := range strings.Split(v, "\n") {
				for _, ln := range wrapPlain(part, w-2, "") {
					lines = append(lines, textCol.Render("  "+ln))
				}
			}
			continue
		}
		start := len(lines)
		wrapped := wrapPlain(label+": "+v, w, "  ")
		for i, ln := range wrapped {
			if i == 0 {
				rest := strings.TrimPrefix(ln, label+": ")
				restStyled := textCol.Render(rest)
				if linkTarget != nil {
					restStyled = linkStyle.Render(rest)
				}
				lines = append(lines, keyStyle.Render(label+": ")+restStyled)
			} else if linkTarget != nil && strings.TrimSpace(ln) != "" {
				lines = append(lines, linkStyle.Render(ln))
			} else {
				lines = append(lines, textCol.Render(ln))
			}
			if len(lines) > 600 {
				break
			}
		}
		dl := detailLink{start: start, end: len(lines) - 1, filtered: true, filter: filter.FromAttr(k, v, true)}
		if linkTarget != nil {
			dl.id = linkTarget.ID
		}
		m.detailLinks = append(m.detailLinks, dl)
	}
	if n.Kind == "package" {
		if deps := packages.Dependencies(m.g, n); len(deps) > 0 {
			lines = append(lines, "")
			lines = append(lines, accent.Render(fmt.Sprintf("PACKAGE DEPENDENCIES  (%d)  ", len(deps)))+muted.Render("click to inspect package"))
			for _, dep := range deps {
				start := len(lines)
				plain := fmt.Sprintf("  %s %s", render.KindGlyph(dep.Kind), dep.Label)
				if dep.Subtitle != "" {
					plain += "  ·  " + dep.Subtitle
				}
				lines = append(lines, lipgloss.NewStyle().Foreground(lipgloss.Color("#e2e8f0")).Render(ansi.Truncate(plain, w, "…")))
				m.detailLinks = append(m.detailLinks, detailLink{start: start, end: start, id: dep.ID})
			}
		}
		if contents := packages.ContentsForNode(m.g, n); len(contents) > 0 {
			total := packages.ContentsCount(n)
			if total < len(contents) {
				total = len(contents)
			}
			note := "click to inspect hosting mount"
			if packages.ContentsTruncated(n) {
				note = fmt.Sprintf("showing %d of %d · click to inspect hosting mount", len(contents), total)
			}
			lines = append(lines, "")
			lines = append(lines, accent.Render(fmt.Sprintf("PACKAGE CONTENTS  (%d)  ", total))+muted.Render(note))
			for _, c := range contents {
				start := len(lines)
				plain := "  " + c.Path
				if c.Target != nil {
					plain += "  →  " + c.Target.Label
				}
				style := textCol
				if c.Target != nil {
					style = linkStyle
				}
				lines = append(lines, style.Render(ansi.Truncate(plain, w, "…")))
				if c.Target != nil {
					m.detailLinks = append(m.detailLinks, detailLink{start: start, end: start, id: c.Target.ID})
				}
			}
		}
	}
	if openFDs := fds.ForNode(m.g, n); len(openFDs) > 0 {
		lines = append(lines, "")
		lines = append(lines, accent.Render(fmt.Sprintf("OPEN FILE DESCRIPTORS  (%d)  ", len(openFDs)))+muted.Render("click to inspect size · path · fs/device"))
		for _, fd := range openFDs {
			start := len(lines)
			path := fd.Attrs["path"]
			if fd.Attrs["deleted"] == "yes" {
				path += " (deleted)"
			}
			extra := fds.Summary(fd)
			plain := fmt.Sprintf("  fd %-4s %s", fd.Attrs["fd"], path)
			if extra != "" {
				plain += "  ·  " + extra
			}
			lines = append(lines, lipgloss.NewStyle().Foreground(lipgloss.Color("#e2e8f0")).Render(ansi.Truncate(plain, w, "…")))
			m.detailLinks = append(m.detailLinks, detailLink{start: start, end: start, id: fd.ID})
		}
	}
	up := m.g.Upstream(n.ID, m.flow)
	down := m.g.Downstream(n.ID, m.flow)
	lines = append(lines, "")
	lines = append(lines, accent.Render(fmt.Sprintf("▲ UPSTREAM  (%d)  %s", len(up), muted.Render("backing · parents · names that refer to this object"))))
	if len(up) == 0 {
		lines = append(lines, muted.Render("  (none in "+m.flow+" flow)"))
	}
	for _, nb := range up {
		start := len(lines)
		lines = append(lines, m.neighborLine(nb, w, false))
		m.detailLinks = append(m.detailLinks, detailLink{start: start, end: start, id: nb.Node.ID})
	}
	lines = append(lines, "")
	lines = append(lines, accent.Render(fmt.Sprintf("▼ DOWNSTREAM  (%d)  %s", len(down), muted.Render("consumers · targets of aliases"))))
	if len(down) == 0 {
		lines = append(lines, muted.Render("  (none in "+m.flow+" flow)"))
	}
	for _, nb := range down {
		start := len(lines)
		lines = append(lines, m.neighborLine(nb, w, true))
		m.detailLinks = append(m.detailLinks, detailLink{start: start, end: start, id: nb.Node.ID})
	}
	_ = h
	m.detailMax = maxInt(0, len(lines)-h)
	if m.detailOffset > m.detailMax {
		m.detailOffset = m.detailMax
	}
	if m.detailOffset < 0 {
		m.detailOffset = 0
	}
	end := m.detailOffset + h
	if end > len(lines) {
		end = len(lines)
	}
	out := append([]string(nil), lines[m.detailOffset:end]...)
	if m.detailMax > 0 {
		// Scroll indicator in the last row if we have room.
		pos := fmt.Sprintf(" %d–%d / %d ", m.detailOffset+1, end, len(lines))
		if len(out) >= h {
			out[h-1] = muted.Render(ansi.Truncate("── Shift+↑↓ / Ctrl+PgUp/Dn ──"+pos+strings.Repeat("─", 30), w, "…"))
		}
	}
	return out
}

func (m *tuiModel) neighborLine(nb model.Neighbor, w int, down bool) string {
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94a3b8"))
	glyph := lipgloss.NewStyle().Foreground(groupLip(nb.Node.Group)).Render(render.KindGlyph(nb.Node.Kind))
	via := nb.Edge.Label
	if via == "" {
		via = nb.Edge.Kind
	}
	prefix := "  ← "
	if down {
		prefix = "  → "
	}
	tail := muted.Render(fmt.Sprintf("  [%s] %s", nb.Edge.Class, via))
	main := fmt.Sprintf(" %s  %s", glyph, nb.Node.Label)
	line := prefix + main + tail
	if ansi.StringWidth(line) > w {
		// Truncate the label part, keeping the edge annotation.
		room := w - ansi.StringWidth(prefix) - ansi.StringWidth(tail) - 4
		if room < 8 {
			return ansi.Truncate(prefix+main, w, "…")
		}
		main = fmt.Sprintf(" %s  %s", glyph, ansi.Truncate(nb.Node.Label, room, "…"))
		line = prefix + main + tail
	}
	return line
}

// flowTrail shows the longest logical upstream path ending at id, followed by
// the alias target if the selected node is an alias.
func (m *tuiModel) flowTrail(id string) string {
	n := m.g.Node(id)
	if n == nil {
		return ""
	}
	var path []*model.Node
	if n.Kind == "alias" {
		path = append(path, n)
		if t := m.g.Node(n.Attrs["target"]); t != nil {
			path = append(path, m.bestDataPath(t.ID, map[string]bool{})...)
		}
	} else {
		path = m.bestDataPath(id, map[string]bool{})
	}
	if len(path) == 0 {
		return n.Label
	}
	var labels []string
	for _, p := range path {
		lbl := p.Label
		if len([]rune(lbl)) > 22 {
			lbl = string([]rune(lbl)[:21]) + "…"
		}
		labels = append(labels, lbl)
	}
	txt := strings.Join(labels, " › ")
	// Keep the end (closest to the selected object) if it is too long.
	for ansi.StringWidth(txt) > m.width-8 && len(labels) > 2 {
		labels = labels[1:]
		txt = "… › " + strings.Join(labels, " › ")
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color("#cbd5e1")).Render(ansi.Truncate(txt, m.width-7, "…"))
}

func (m *tuiModel) bestDataPath(id string, seen map[string]bool) []*model.Node {
	n := m.g.Node(id)
	if n == nil || seen[id] {
		return nil
	}
	seen[id] = true
	defer delete(seen, id)
	var best []*model.Node
	for _, e := range m.g.InEdges(id) {
		if e.Class != model.ClassData {
			continue
		}
		src := m.g.Node(e.From)
		if src == nil {
			continue
		}
		// Prefer the logical/data providers; modules and namespace containers
		// make poor trail roots.
		if src.Kind == "module" || src.Kind == "netns" {
			continue
		}
		cand := m.bestDataPath(src.ID, seen)
		if len(cand) > len(best) {
			best = cand
		}
	}
	return append(best, n)
}

// ---- plain-text wrapping ----

func wrapPlain(s string, width int, contPrefix string) []string {
	if width < 8 {
		width = 8
	}
	if s == "" {
		return []string{""}
	}
	var out []string
	var cur []rune
	curW := 0
	flush := func() {
		out = append(out, string(cur))
		cur = nil
		curW = 0
	}
	words := strings.Fields(s)
	if len(words) == 0 {
		return []string{""}
	}
	spaceLeft := func() int {
		if len(out) == 0 {
			return width
		}
		return width - len([]rune(contPrefix))
	}
	for _, w := range words {
		r := []rune(w)
		if curW > 0 && curW+1+len(r) > spaceLeft() {
			flush()
		}
		if curW > 0 {
			cur = append(cur, ' ')
			curW++
		}
		// Hard-break very long tokens (UUIDs, device paths).
		for len(r) > 0 {
			room := spaceLeft() - curW
			if room <= 0 {
				flush()
				prefix := []rune(contPrefix)
				cur = append(cur, prefix...)
				curW = len(prefix)
				room = spaceLeft() - (curW - len(prefix))
				if room <= 0 {
					room = 8
				}
			}
			if len(r) <= room {
				cur = append(cur, r...)
				curW += len(r)
				break
			}
			cur = append(cur, r[:room]...)
			curW += room
			r = r[room:]
			flush()
			prefix := []rune(contPrefix)
			cur = append(cur, prefix...)
			curW = len(prefix)
		}
	}
	if len(cur) > 0 {
		out = append(out, string(cur))
	}
	return out
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
