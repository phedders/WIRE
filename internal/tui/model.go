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
	"wire/internal/layout"
	"wire/internal/model"
	"wire/internal/render"
)

var tabs = []struct {
	label string
	group string // "" = all groups
}{
	{"All", ""},
	{"Storage", model.GroupStorage},
	{"Network", model.GroupNetwork},
	{"TTY", model.GroupTTY},
	{"Filesystems", model.GroupFilesystem},
	{"Audio", model.GroupAudio},
	{"Hardware", model.GroupHardware},
	{"Modules", model.GroupModules},
	{"Aliases", model.GroupNaming},
}

type tuiModel struct {
	g       *model.Graph
	opts    Options
	width   int
	height  int
	initDur time.Duration

	tabIndex     int
	showAliases  bool
	flow         string
	isolate      bool
	linked       bool
	query        string
	mode         string // normal, search, choose, help
	selected     string
	visible      []*model.Node
	listOffset   int
	detailOffset int
	detailMax    int

	chooseTitle string
	chooseItems []model.Neighbor
	chooseIndex int

	history []string
	status  string
}

func run(opts Options) error {
	start := time.Now()
	copts := collect.Options{Root: opts.Root, DisableCommands: opts.NoCommands}
	if opts.TimeoutSeconds > 0 {
		copts.CommandTimeout = time.Duration(opts.TimeoutSeconds) * time.Second
	}
	g := collect.Collect(copts)
	layout.AssignRanks(g)
	m := newTUIModel(g, opts, time.Since(start))
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

func newTUIModel(g *model.Graph, opts Options, dur time.Duration) *tuiModel {
	m := &tuiModel{
		g: g, opts: opts, initDur: dur, flow: model.FlowAll,
		showAliases: !opts.InitialNoAliases, mode: "normal",
	}
	m.tabIndex = 0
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

func (m *tuiModel) nodeAllowed(n *model.Node) bool {
	if n.Group == model.GroupNaming && !m.showAliases {
		return false
	}
	if grp := m.tabGroup(); grp != "" && n.Group != grp {
		return false
	}
	if m.query != "" && !n.Match(m.query) {
		return false
	}
	return true
}

func tuiKindOrder(kind string) int {
	switch kind {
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
	case "tty":
		return 30
	case "alsa", "alsa-pcm":
		return 40
	case "pw-device", "pw-node", "jack-port", "pulse-node", "btdev":
		return 41
	case "module":
		return 60
	case "alias":
		return 70
	}
	return 50
}

func (m *tuiModel) isolateLinkedCount() int {
	if !m.isolate || m.selected == "" || m.g == nil {
		return 0
	}
	seen := map[string]bool{m.selected: true}
	n := 0
	add := func(nb model.Neighbor) {
		if nb.Node == nil || seen[nb.Node.ID] {
			return
		}
		seen[nb.Node.ID] = true
		n++
	}
	for _, nb := range m.g.Upstream(m.selected, m.flow) {
		add(nb)
	}
	for _, nb := range m.g.Downstream(m.selected, m.flow) {
		add(nb)
	}
	return n
}

// relevantSet returns the selected object and every object relevant to it in
// the active flow lens (the full upstream and downstream closure). The Linked
// selector ignores view tabs, alias visibility and search filters, so these
// objects are shown even when they belong to a deselected selector.
func (m *tuiModel) relevantSet() map[string]bool {
	if !m.linked || m.selected == "" || m.g == nil {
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

func (m *tuiModel) relevantCount() int {
	if set := m.relevantSet(); len(set) > 0 {
		return len(set) - 1
	}
	return 0
}

func (m *tuiModel) rebuildList() {
	var iso map[string]bool
	if m.isolate && m.selected != "" {
		iso = map[string]bool{m.selected: true}
		for _, nb := range m.g.Upstream(m.selected, m.flow) {
			iso[nb.Node.ID] = true
		}
		for _, nb := range m.g.Downstream(m.selected, m.flow) {
			iso[nb.Node.ID] = true
		}
	}
	var linkedSet map[string]bool
	if m.linked && m.selected != "" {
		linkedSet = m.relevantSet()
	}
	var vis []*model.Node
	for _, n := range m.g.Nodes {
		if linkedSet != nil {
			// Linked selector: show every relevant object regardless of the
			// active tab, alias visibility or search filter.
			if linkedSet[n.ID] {
				vis = append(vis, n)
			}
			continue
		}
		if iso != nil {
			// Isolate shows only the selected object and its directly linked
			// neighbours, regardless of view tabs, aliases or search filters.
			if iso[n.ID] {
				vis = append(vis, n)
			}
			continue
		}
		if m.nodeAllowed(n) {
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

// ensureVisible makes sure a node can be selected (adjusts tab, aliases and
// search filter when necessary). Used when walking upstream/downstream.
func (m *tuiModel) ensureVisible(n *model.Node) {
	if m.linked || m.isolate {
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
	if m.linked || m.isolate {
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
	case tea.KeyMsg:
		m.status = ""
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.mode {
		case "help":
			m.mode = "normal"
			return m, nil
		case "choose":
			return m.updateChoose(msg)
		case "search":
			return m.updateSearch(msg)
		}
		return m.updateNormal(msg)
	}
	return m, nil
}

func (m *tuiModel) updateNormal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "?":
		m.mode = "help"
		return m, nil
	case "up", "k":
		if idx := m.indexOfSelected(); idx > 0 {
			m.selected = m.visible[idx-1].ID
			if m.linked || m.isolate {
				m.rebuildList()
			}
			m.ensureListVisible()
			m.detailOffset = 0
		}
	case "down", "j":
		if idx := m.indexOfSelected(); idx >= 0 && idx < len(m.visible)-1 {
			m.selected = m.visible[idx+1].ID
			if m.linked || m.isolate {
				m.rebuildList()
			}
			m.ensureListVisible()
			m.detailOffset = 0
		}
	case "home":
		if len(m.visible) > 0 {
			m.selected = m.visible[0].ID
			if m.linked || m.isolate {
				m.rebuildList()
			}
			m.ensureListVisible()
			m.detailOffset = 0
		}
	case "end":
		if len(m.visible) > 0 {
			m.selected = m.visible[len(m.visible)-1].ID
			if m.linked || m.isolate {
				m.rebuildList()
			}
			m.ensureListVisible()
			m.detailOffset = 0
		}
	case "pgdown":
		m.detailOffset = minInt(m.detailOffset+maxInt(4, m.detailRows()/2), m.detailMax)
	case "pgup":
		m.detailOffset = maxInt(0, m.detailOffset-maxInt(4, m.detailRows()/2))
	case "tab":
		m.cycleTab(1)
	case "shift+tab":
		m.cycleTab(-1)
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		if m.linked || m.isolate {
			m.status = "Linked/Isolate is on — press l or i to exit before switching views."
			break
		}
		i := int(msg.String()[0] - '1')
		if i < len(tabs) {
			m.tabIndex = i
			if m.tabGroup() == model.GroupNaming {
				m.showAliases = true
			}
			m.rebuildList()
			m.status = "View: " + tabs[m.tabIndex].label
		}
	case "/":
		if m.linked || m.isolate {
			m.status = "Linked/Isolate ignores view filters — press l or i to exit before searching."
			break
		}
		m.mode = "search"
	case "esc":
		if m.query != "" {
			m.query = ""
			m.rebuildList()
			m.status = "Search cleared."
		} else if m.linked {
			m.toggleLinked()
		} else if m.isolate {
			m.toggleIsolate()
		}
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
		if m.isolate || m.linked {
			m.rebuildList()
		}
		if m.linked {
			m.status = fmt.Sprintf("Flow lens: %s — linked selector now shows %d relevant object%s.", m.flow, m.relevantCount(), pluralTUI(m.relevantCount()))
		}
	case "l":
		m.toggleLinked()
	case "i":
		m.toggleIsolate()
	case "a":
		if m.linked || m.isolate {
			m.status = "Linked/Isolate ignores selector filters — press l or i to exit before toggling aliases."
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
	}
	return m, nil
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
			m.selected = m.visible[0].ID
			m.listOffset = 0
			m.detailOffset = 0
			m.status = fmt.Sprintf("%d match(es) for %q; filter stays active until Esc.", len(m.visible), m.query)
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

// toggleIsolate shows only the selected object and its linked neighbours,
// ignoring view tabs, aliases and search filters. Isolate combines with the
// Linked selector: Linked off means direct links; Linked on expands the scope
// to the full relevant closure.
func (m *tuiModel) toggleIsolate() {
	if m.selected == "" {
		m.status = "Select an object first, then press i to isolate its links."
		return
	}
	label := m.selected
	if n := m.g.Node(m.selected); n != nil {
		label = n.Label
	}
	m.isolate = !m.isolate
	m.rebuildList()
	switch {
	case m.isolate && m.linked:
		cnt := m.relevantCount()
		m.status = fmt.Sprintf("Isolate + Linked: showing only %s and %d relevant object%s (%s flow; view selectors bypassed). Press i again to return to Linked only.", label, cnt, pluralTUI(cnt), m.flow)
	case m.isolate:
		cnt := m.isolateLinkedCount()
		m.status = fmt.Sprintf("Isolated %s: showing only %d linked object%s (%s flow; view selectors bypassed). Press i again to show all.", label, cnt, pluralTUI(cnt), m.flow)
	case m.linked:
		cnt := m.relevantCount()
		m.status = fmt.Sprintf("Isolation off — Linked selector still shows %s and %d relevant object%s.", label, cnt, pluralTUI(cnt))
	default:
		m.status = fmt.Sprintf("Isolation off — showing all objects around %s.", label)
	}
}

// toggleLinked switches the Linked selector: the selected object and every
// relevant object (full upstream + downstream closure in the active flow lens)
// are shown even if their groups are deselected in the view tabs, aliases are
// hidden or a search filter is active. It combines with Isolate: both enabled
// lists only the full relevant closure and bypasses view selectors.
func (m *tuiModel) toggleLinked() {
	if m.linked {
		m.linked = false
		// Without Isolate the list follows the view selectors again, so keep
		// the selected object visible under them.
		if !m.isolate {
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
		if m.isolate {
			cnt := m.isolateLinkedCount()
			label := m.selected
			if n := m.g.Node(m.selected); n != nil {
				label = n.Label
			}
			m.status = fmt.Sprintf("Linked selector off — Isolate still shows only %s and %d direct link%s (%s flow; view selectors bypassed).", label, cnt, pluralTUI(cnt), m.flow)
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
	if m.isolate {
		m.status = fmt.Sprintf("Linked selector on + Isolate: showing only %s and %d relevant object%s (%s flow; view selectors bypassed). Press l again to return to direct links.", label, cnt, pluralTUI(cnt), m.flow)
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
	copts := collect.Options{Root: m.opts.Root, DisableCommands: m.opts.NoCommands}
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
	dir := "wire-export"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		m.status = "Export failed: " + err.Error()
		return
	}
	write := func(name string, data []byte) error {
		return os.WriteFile(filepath.Join(dir, name), data, 0o644)
	}
	text := render.Text(m.g, render.TextOptions{Color: false, Width: 110, ShowAliases: m.showAliases})
	js, err := render.JSON(m.g)
	if err == nil {
		err = write("wire.json", js)
	}
	if err == nil {
		err = write("wire.txt", []byte(text))
	}
	if err == nil {
		err = write("wire.dot", []byte(render.DOT(m.g)))
	}
	if err == nil {
		err = write("wire.mmd", []byte(render.Mermaid(m.g)))
	}
	if err != nil {
		m.status = "Export failed: " + err.Error()
		return
	}
	abs, _ := filepath.Abs(dir)
	m.status = "Exported text, JSON, DOT and Mermaid to " + abs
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
		label := fmt.Sprintf("%d %s", i+1, t.label)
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
	if m.isolate && m.linked {
		ctx += "  " + lipgloss.NewStyle().Bold(true).Foreground(accent).Render(fmt.Sprintf("isolate+linked: %d relevant", m.relevantCount()))
	} else if m.isolate {
		ctx += "  " + lipgloss.NewStyle().Bold(true).Foreground(accent).Render(fmt.Sprintf("isolate: %d linked", m.isolateLinkedCount()))
	} else if m.linked {
		ctx += "  " + lipgloss.NewStyle().Bold(true).Foreground(accent).Render(fmt.Sprintf("linked: %d relevant", m.relevantCount()))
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
	listTitle := fmt.Sprintf(" Objects · %s · %d shown ", tabs[m.tabIndex].label, len(m.visible))
	if m.linked {
		label := m.selected
		if sn := m.g.Node(m.selected); sn != nil {
			label = sn.Label
		}
		prefix := "Linked selector"
		if m.isolate {
			prefix = "Isolate + Linked"
		}
		listTitle = fmt.Sprintf(" %s · %s · %d relevant shown ", prefix, label, maxInt(0, len(m.visible)-1))
	} else if m.isolate {
		label := m.selected
		if sn := m.g.Node(m.selected); sn != nil {
			label = sn.Label
		}
		listTitle = fmt.Sprintf(" Isolate · %s · %d linked shown ", label, maxInt(0, len(m.visible)-1))
	}
	if m.query != "" && !m.linked && !m.isolate {
		listTitle = fmt.Sprintf(" Objects · %s · filter %q · %d shown ", tabs[m.tabIndex].label, m.query, len(m.visible))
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
	for len(leftLines) < contentH {
		leftLines = append(leftLines, strings.Repeat(" ", leftW))
	}
	leftBox := lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(borderCol).Width(leftW).Height(contentH).Background(bgPanel).Render(strings.Join(leftLines[:contentH], "\n"))

	// Right pane content.
	var rightLines []string
	switch m.mode {
	case "help":
		rightLines = m.helpLines(rightW)
	case "choose":
		rightLines = m.chooseLines(rightW, contentH)
	default:
		rightLines = m.detailLines(rightW, contentH)
	}
	for len(rightLines) < contentH {
		rightLines = append(rightLines, "")
	}
	rightBox := lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(activeBorder).Width(rightW).Height(contentH).Background(bgPanel).Render(strings.Join(rightLines[:contentH], "\n"))

	body := lipgloss.JoinHorizontal(lipgloss.Top, leftBox, rightBox)

	// Footer.
	hints := "↑↓ select · PgUp/Dn · u/d walk · i isolate · l linked · f flow · Tab view · / find · a aliases · Bksp back · r reload · e export · ? help · q quit"
	footer1 := lipgloss.NewStyle().Foreground(muted).Render(ansi.Truncate(hints, m.width, "…"))
	line2 := ""
	if m.mode == "search" {
		line2 = lipgloss.NewStyle().Foreground(accent).Render("Type to filter · Enter accept · Esc clear")
	} else if m.status != "" {
		line2 = lipgloss.NewStyle().Foreground(lipgloss.Color("#fde68a")).Render(m.status)
	} else if m.selected != "" {
		trail := m.flowTrail(m.selected)
		line2 = lipgloss.NewStyle().Foreground(muted).Render("trail: ") + trail
	}
	footer2 := ansi.Truncate(line2, m.width, "…")

	return hdr.String() + body + "\n" + footer1 + "\n" + footer2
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

func (m *tuiModel) helpLines(w int) []string {
	accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#38bdf8"))
	help := []string{
		accent.Render("WIRE TUI — keys & flow model"),
		"",
		accent.Render("Navigate"),
		"  ↑/↓ or k/j        select object in the list",
		"  Home / End        first / last object",
		"  PgUp / PgDn       scroll the detail pane",
		"  u / d             walk UPSTREAM / DOWNSTREAM from the selected object",
		"                    (one neighbour: jump; several: chooser)",
		"  Backspace         go back in the walk history",
		"  Tab / Shift+Tab   cycle views (All, Storage, Network, TTY, Filesystems,",
		"  or 1…9            Audio, Hardware, Modules, Aliases)",
		"  /                 search/filter id, label, attrs, IP, UUID, mountpoint",
		"                    Enter keeps the filter; Esc clears it",
		"",
		accent.Render("Flow lenses (f)"),
		"  all               logical + informational edges",
		"  data              hardware, backing, mappings, consumers, audio signals",
		"  info              naming only: alias → target",
		"",
		accent.Render("Other"),
		"  a                 show/hide aliases (naming group)",
		"  f                 cycle flow lens (all → data → info)",
		"  i                 isolate: ONLY selected + directly linked objects, ignoring",
		"                    view tabs/aliases/search (toggle; i + l = full relevant closure)",
		"  l                 linked selector: selected + ALL relevant objects, even if",
		"                    their view tab / alias selector is off (toggle; ignores filters)",
		"                    i + l combine: Isolate then shows only the full relevant closure",
		"  r                 re-scan the system",
		"  e                 export text, JSON, DOT and Mermaid to ./wire-export",
		"  ?                 this help",
		"  q                 quit",
		"",
		accent.Render("Reading the map"),
		"  Upstream   = hardware, backing, parents, module dependencies and the",
		"               names/aliases that refer to an object.",
		"  Downstream = filesystems, mounts, upper interfaces, addresses, streams",
		"               and the target an alias resolves to.",
		"  Solid/data edges are logical flows; alias edges are informational.",
		"  Press any key to close this help.",
	}
	for i := range help {
		help[i] = ansi.Truncate(help[i], w, "…")
	}
	return help
}

func (m *tuiModel) detailLines(w int, h int) []string {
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
		} else if n.Status == "degraded" || n.Status == "unknown" || n.Status == "suspended" {
			statusCol = "#fbbf24"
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
	for _, k := range n.SortedAttrKeys() {
		v := n.Attrs[k]
		if v == "" {
			continue
		}
		label := model.AttrDisplayName(k)
		if strings.Contains(v, "\n") {
			lines = append(lines, keyStyle.Render(label+":"))
			for _, part := range strings.Split(v, "\n") {
				for _, ln := range wrapPlain(part, w-2, "") {
					lines = append(lines, textCol.Render("  "+ln))
				}
			}
			continue
		}
		wrapped := wrapPlain(label+": "+v, w, "  ")
		for i, ln := range wrapped {
			if i == 0 {
				rest := strings.TrimPrefix(ln, label+": ")
				lines = append(lines, keyStyle.Render(label+": ")+textCol.Render(rest))
			} else {
				lines = append(lines, textCol.Render(ln))
			}
			if len(lines) > 600 {
				break
			}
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
		lines = append(lines, m.neighborLine(nb, w, false))
	}
	lines = append(lines, "")
	lines = append(lines, accent.Render(fmt.Sprintf("▼ DOWNSTREAM  (%d)  %s", len(down), muted.Render("consumers · targets of aliases"))))
	if len(down) == 0 {
		lines = append(lines, muted.Render("  (none in "+m.flow+" flow)"))
	}
	for _, nb := range down {
		lines = append(lines, m.neighborLine(nb, w, true))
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
			out[h-1] = muted.Render(ansi.Truncate("── scroll PgUp/PgDn ──"+pos+strings.Repeat("─", 40), w, "…"))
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
