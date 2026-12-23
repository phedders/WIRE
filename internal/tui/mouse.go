package tui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"wire/internal/model"
)

// paneGeometry mirrors View's layout: innerW = width-4, leftW is the left
// pane content width (clamped 34..76), rightW is the right content width.
// bodyTop is the terminal row of the first content line inside the borders
// (rows 0-2 are header, row 3 is the border top, row 4 is content line 0).
func (m *tuiModel) paneGeometry() (leftW, rightW, contentH, bodyTop int) {
	innerW := m.width - 4
	leftW = innerW * 42 / 100
	if leftW < 34 {
		leftW = 34
	}
	if leftW > 76 {
		leftW = 76
	}
	rightW = innerW - leftW
	bodyH := m.height - 5
	contentH = bodyH - 2
	bodyTop = 4
	return
}

func (m *tuiModel) inLeftPane(x, y, leftW, contentH, bodyTop int) bool {
	return x >= 1 && x <= leftW && y >= bodyTop && y < bodyTop+contentH
}

func (m *tuiModel) inRightPane(x, y, leftW, rightW, contentH, bodyTop int) bool {
	return x >= leftW+3 && x < leftW+3+rightW && y >= bodyTop && y < bodyTop+contentH
}

func (m *tuiModel) tabAtX(x int) int {
	pos := 0
	for i, t := range tabs {
		cnt := 0
		for _, n := range m.g.Nodes {
			if t.group == "" || n.Group == t.group {
				cnt++
			}
		}
		label := t.label
		if t.key != "" {
			label = t.key + " " + t.label
		}
		w := len([]rune(label)) + len(fmt.Sprintf("(%d)", cnt))
		if i == m.tabIndex {
			w = len([]rune(label)) + 2 // active tab has Padding(0, 1)
		}
		if x >= pos && x < pos+w {
			return i
		}
		pos += w + 1 // lipgloss Join space between tabs
		if pos > m.width {
			break
		}
	}
	return -1
}

func (m *tuiModel) clickTab(idx int) {
	if idx < 0 || idx >= len(tabs) {
		return
	}
	if m.linked || m.isolated() {
		m.status = "Linked/Isolate is on — press l or i to exit before switching views."
		return
	}
	if m.subsystemID != "" {
		m.status = "Subsystem zoom is on — press s or Esc to exit before switching views."
		return
	}
	m.tabIndex = idx
	if m.tabGroup() == model.GroupNaming {
		m.showAliases = true
	}
	m.rebuildList()
	m.status = "View: " + tabs[idx].label
}

func (m *tuiModel) clickListRow(row int) {
	if row < 0 || row >= len(m.visible) {
		return
	}
	label := m.visible[row].Label
	m.selected = m.visible[row].ID
	if m.mode == "search" {
		m.mode = "normal"
	}
	if m.linked || m.isolated() {
		m.rebuildList()
	}
	m.ensureListVisible()
	m.detailOffset = 0
	m.status = fmt.Sprintf("Selected %s.", label)
}

func (m *tuiModel) moveListBy(delta int) {
	if len(m.visible) == 0 {
		return
	}
	idx := m.indexOfSelected()
	if idx < 0 {
		idx = 0
	}
	ni := idx + delta
	if ni < 0 {
		ni = 0
	}
	if ni >= len(m.visible) {
		ni = len(m.visible) - 1
	}
	if ni == idx {
		return
	}
	m.selected = m.visible[ni].ID
	if m.linked || m.isolated() {
		m.rebuildList()
	}
	m.ensureListVisible()
	m.detailOffset = 0
}

func (m *tuiModel) moveSysRow(delta int) {
	rows := m.sysRows()
	if len(rows) == 0 {
		return
	}
	idx := m.sysRowIndex(rows, m.sysCursor)
	if idx < 0 {
		idx = 0
	}
	idx += delta
	if idx < 0 {
		idx = 0
	}
	if idx >= len(rows) {
		idx = len(rows) - 1
	}
	m.sysCursor = rows[idx].Node.ID
}

func (m *tuiModel) clickChooseRow(row int, rightW, contentH int) {
	if row < 0 || row >= len(m.chooseItems) {
		return
	}
	avail := contentH - 3
	if avail < 1 {
		avail = 1
	}
	start := 0
	if m.chooseIndex >= avail {
		start = m.chooseIndex - avail + 1
	}
	idx := start + row
	if idx < 0 || idx >= len(m.chooseItems) {
		return
	}
	m.chooseIndex = idx
	it := m.chooseItems[idx]
	m.mode = "normal"
	m.jumpTo(it.Node.ID)
	m.status = "Moved to " + it.Node.Label + "."
}

func (m *tuiModel) clickSysRow(row int, relX int) {
	rows := m.sysRows()
	start := m.sysOffset
	if start < 0 {
		start = 0
	}
	idx := start + row
	if idx < 0 || idx >= len(rows) {
		return
	}
	r := rows[idx]
	m.sysCursor = r.Node.ID
	markerCol := 2 + r.Depth*2
	if len(r.Node.Children) > 0 && relX >= markerCol && relX <= markerCol+1 {
		m.toggleSysExpanded(r.Node.ID)
		if m.sysExpanded[r.Node.ID] {
			m.status = "Expanded " + r.Node.Path + "."
		} else {
			m.status = "Collapsed " + r.Node.Path + "."
		}
		return
	}
	m.zoomToSubsystem(r.Node.ID)
}

// handleMouse applies a Bubble Tea mouse event to the TUI. Clicks and wheel
// scrolls work on the object list, tabs, detail pane, chooser, subsystem tree,
// git history picker, diff and extra-data viewers, and help overlay.
func (m *tuiModel) handleMouse(msg tea.MouseMsg) {
	if m.width == 0 || m.height == 0 || m.width < 70 || m.height < 16 {
		return
	}
	leftW, rightW, contentH, bodyTop := m.paneGeometry()
	x, y := msg.X, msg.Y
	inLeft := m.inLeftPane(x, y, leftW, contentH, bodyTop)
	inRight := m.inRightPane(x, y, leftW, rightW, contentH, bodyTop)
	wheelUp := msg.Button == tea.MouseButtonWheelUp || msg.Type == tea.MouseWheelUp
	wheelDown := msg.Button == tea.MouseButtonWheelDown || msg.Type == tea.MouseWheelDown
	leftClick := msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress

	if m.mode == "help" {
		if leftClick {
			m.mode = "normal"
		}
		return
	}
	if m.mode == "diff" {
		if wheelUp {
			m.scrollDiff(-3)
		} else if wheelDown {
			m.scrollDiff(3)
		}
		return
	}
	if m.mode == "extras" {
		if inLeft {
			if wheelUp {
				m.moveExtraSel(-3)
			} else if wheelDown {
				m.moveExtraSel(3)
			} else if leftClick {
				contentLine := y - bodyTop
				if contentLine >= 2 {
					m.clickExtraRow(contentLine - 2)
				}
			}
			return
		}
		if inRight {
			if wheelUp {
				m.scrollExtras(-3)
			} else if wheelDown {
				m.scrollExtras(3)
			}
			return
		}
		return
	}
	if m.mode == "history" {
		if inRight {
			if wheelUp {
				m.moveHistorySel(-3)
				return
			}
			if wheelDown {
				m.moveHistorySel(3)
				return
			}
			if leftClick {
				contentLine := y - bodyTop
				if contentLine >= 3 {
					m.clickHistoryRow(contentLine - 3)
				}
				return
			}
		}
		return
	}
	if m.mode == "choose" {
		if inRight {
			if wheelUp {
				if m.chooseIndex > 0 {
					m.chooseIndex--
				}
				return
			}
			if wheelDown {
				if m.chooseIndex < len(m.chooseItems)-1 {
					m.chooseIndex++
				}
				return
			}
			if leftClick {
				contentLine := y - bodyTop
				if contentLine >= 3 {
					m.clickChooseRow(contentLine-3, rightW, contentH)
				}
				return
			}
		}
		return
	}
	if m.mode == "sys" {
		if inRight {
			if wheelUp {
				m.moveSysRow(-3)
				return
			}
			if wheelDown {
				m.moveSysRow(3)
				return
			}
			if leftClick {
				contentLine := y - bodyTop
				if contentLine >= 3 {
					m.clickSysRow(contentLine-3, x-(leftW+3))
				}
				return
			}
		}
		return
	}

	// Normal/search modes.
	if leftClick && y == 1 {
		if idx := m.tabAtX(x); idx >= 0 {
			m.clickTab(idx)
			return
		}
	}
	if inLeft {
		if wheelUp {
			m.moveListBy(-3)
			return
		}
		if wheelDown {
			m.moveListBy(3)
			return
		}
		if leftClick {
			contentLine := y - bodyTop
			if contentLine >= 1 {
				row := contentLine - 1 // content line 0 is the list title
				if m.listOffset+row >= 0 && m.listOffset+row < len(m.visible) {
					m.clickListRow(m.listOffset + row)
				}
			}
			return
		}
	}
	if inRight {
		if wheelUp {
			m.scrollDetailBy(-3)
			return
		}
		if wheelDown {
			m.scrollDetailBy(3)
			return
		}
	}
}
