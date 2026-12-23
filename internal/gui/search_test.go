package gui

import (
	"fmt"
	"strings"
	"testing"

	"wire/internal/layout"
	"wire/internal/model"
)

func searchTestGraph(extra int) *model.Graph {
	g := model.New()
	add := func(id, kind, group, label string) {
		g.AddNode(&model.Node{ID: id, Kind: kind, Group: group, Label: label})
	}
	add("disk-a", "disk", model.GroupStorage, "disk alpha")
	add("disk-b", "disk", model.GroupStorage, "disk beta")
	add("disk-c", "part", model.GroupStorage, "disk gamma")
	add("eth0", "netdev", model.GroupNetwork, "eth0")
	for i := 0; i < extra; i++ {
		add(fmt.Sprintf("match-%02d", i), "disk", model.GroupStorage, fmt.Sprintf("match %02d", i))
	}
	g.Finalize()
	layout.AssignRanks(g)
	return g
}

func newSearchUI(t *testing.T, g *model.Graph) *UI {
	t.Helper()
	u, err := NewUI(g, Options{Width: 1440, Height: 900})
	if err != nil {
		t.Fatalf("NewUI: %v", err)
	}
	return u
}

func typeSearch(u *UI, q string) {
	u.HandleEvent(Event{Type: EvKey, Key: "/"})
	for _, r := range q {
		u.HandleEvent(Event{Type: EvKey, Key: string(r), Runes: string(r)})
	}
}

func searchHits(u *UI) []hitRegion {
	var out []hitRegion
	for _, h := range u.hits {
		if h.action == actSearchResult {
			out = append(out, h)
		}
	}
	return out
}

func TestSearchDropdownKeyboardSelectsHighlightedMatch(t *testing.T) {
	g := searchTestGraph(0)
	u := newSearchUI(t, g)
	typeSearch(u, "disk")
	if !u.searchFocused || len(u.searchMatches) != 3 {
		t.Fatalf("after typing: focused=%v matches=%d", u.searchFocused, len(u.searchMatches))
	}
	if u.searchSel != 0 || !u.searchDropdownVisible() {
		t.Fatalf("dropdown should open at match 0: sel=%d visible=%v", u.searchSel, u.searchDropdownVisible())
	}
	_ = u.Render()
	hits := searchHits(u)
	if len(hits) != 3 {
		t.Fatalf("dropdown hit regions = %d, want 3", len(hits))
	}
	if u.searchBox.W <= 0 || u.searchDropRect.W <= 0 {
		t.Errorf("search box/dropdown rect not recorded: box=%+v drop=%+v", u.searchBox, u.searchDropRect)
	}
	// Every dropdown row exposes the object tooltip plus a match hint.
	for i, h := range hits {
		tip := u.defaultTooltip(h)
		if tip.title == "" || !strings.Contains(tip.body, fmt.Sprintf("Match %d/3", i+1)) {
			t.Errorf("row %d tooltip = %+v", i, tip)
		}
	}
	// Tooltips are suppressed while the search box is focused (typing or
	// browsing matches), so they cannot cover the query or dropdown.
	u.HandleEvent(Event{Type: EvMotion, X: hits[1].r.X + 10, Y: hits[1].r.Y + 10})
	if tip := u.activeTooltip(); tip.title != "" || tip.body != "" {
		t.Errorf("tooltip should be hidden while search is focused, got %+v", tip)
	}
	u.HandleEvent(Event{Type: EvMotion, X: u.searchBox.X + 5, Y: u.searchBox.Y + 5})
	if tip := u.activeTooltip(); tip.title != "" || tip.body != "" {
		t.Errorf("search field tooltip should be hidden while typing, got %+v", tip)
	}
	var cardTip *hitRegion
	for i := range u.hits {
		if u.hits[i].action == actNone && u.hits[i].r.W == u.searchDropRect.W && u.hits[i].r.H == u.searchDropRect.H {
			cardTip = &u.hits[i]
		}
	}
	if cardTip == nil || cardTip.tip.title != "Search results" {
		t.Errorf("dropdown backdrop hit/tooltip missing: %+v", cardTip)
	}

	// Down/Down/Up then Enter selects the highlighted middle match.
	u.HandleEvent(Event{Type: EvKey, Key: "down"})
	if u.searchSel != 1 {
		t.Fatalf("Down -> searchSel %d, want 1", u.searchSel)
	}
	if !strings.Contains(u.status, "match 2 highlighted") {
		t.Errorf("status after Down = %q", u.status)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "down"})
	if u.searchSel != 2 {
		t.Fatalf("Down -> searchSel %d, want 2", u.searchSel)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "up"})
	if u.searchSel != 1 {
		t.Fatalf("Up -> searchSel %d, want 1", u.searchSel)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "return"})
	if u.searchFocused || u.selected != "disk-b" {
		t.Fatalf("Enter selected %q (focused=%v), want disk-b", u.selected, u.searchFocused)
	}
	if !strings.Contains(u.status, "Selected match 2/3: disk beta") {
		t.Errorf("selection status = %q", u.status)
	}
	if u.search != "disk" || len(u.searchMatches) != 3 {
		t.Errorf("query/matches should stay active: %q / %d", u.search, len(u.searchMatches))
	}
	_ = u.Render()
	if got := len(searchHits(u)); got != 0 {
		t.Errorf("dropdown should close after selection, hits=%d", got)
	}
	// Enter while the search field is unfocused reopens the dropdown with the
	// previous match highlighted instead of cycling blindly.
	u.HandleEvent(Event{Type: EvKey, Key: "return"})
	if !u.searchFocused || !u.searchDropdownVisible() || u.searchSel != 1 {
		t.Fatalf("Enter unfocused should reopen dropdown at previous match: focused=%v visible=%v sel=%d",
			u.searchFocused, u.searchDropdownVisible(), u.searchSel)
	}
	_ = u.Render()
	u.HandleEvent(Event{Type: EvKey, Key: "end"})
	if u.searchSel != 2 {
		t.Errorf("End -> searchSel %d, want 2", u.searchSel)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "return"})
	if u.selected != "disk-c" {
		t.Errorf("End+Enter selected %q, want disk-c", u.selected)
	}
}

func TestSearchDropdownClickAndNoDropdownForSingleOrNoMatch(t *testing.T) {
	g := searchTestGraph(0)
	u := newSearchUI(t, g)
	// Single match: no dropdown; Enter selects it directly.
	typeSearch(u, "eth0")
	if len(u.searchMatches) != 1 || u.searchDropdownVisible() {
		t.Fatalf("single match: matches=%d dropdown=%v", len(u.searchMatches), u.searchDropdownVisible())
	}
	_ = u.Render()
	if got := len(searchHits(u)); got != 0 {
		t.Errorf("single match should not show dropdown rows, got %d", got)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "return"})
	if u.selected != "eth0" || u.searchFocused {
		t.Errorf("single Enter selected %q focused=%v", u.selected, u.searchFocused)
	}
	u.HandleEvent(Event{Type: EvKey, Key: "escape"}) // clear query
	if u.search != "" || u.searchMatches != nil || u.searchFocused {
		t.Errorf("Esc should clear search: %q %d focused=%v", u.search, len(u.searchMatches), u.searchFocused)
	}

	// No match: no dropdown, status explains.
	typeSearch(u, "zzz")
	if len(u.searchMatches) != 0 || u.searchDropdownVisible() {
		t.Errorf("no-match should keep dropdown hidden: matches=%d visible=%v", len(u.searchMatches), u.searchDropdownVisible())
	}
	if !strings.Contains(u.status, "No objects match") {
		t.Errorf("no-match status = %q", u.status)
	}
	// Enter with no matches does nothing harmful.
	u.HandleEvent(Event{Type: EvKey, Key: "return"})
	if u.selected == "" {
		t.Errorf("selection should remain set")
	}
	u.HandleEvent(Event{Type: EvKey, Key: "ctrl+u"})
	if u.search != "" || u.searchMatches != nil {
		t.Errorf("Ctrl+U should clear query while staying focused: %q", u.search)
	}

	// Multiple matches: click the third row to select it.
	for _, r := range "disk" {
		u.HandleEvent(Event{Type: EvKey, Key: string(r), Runes: string(r)})
	}
	_ = u.Render()
	hits := searchHits(u)
	if len(hits) != 3 {
		t.Fatalf("dropdown rows = %d, want 3", len(hits))
	}
	clickRect(u, hits[2].r)
	if u.selected != "disk-c" || u.searchFocused {
		t.Fatalf("click row 3 selected %q focused=%v, want disk-c and unfocused", u.selected, u.searchFocused)
	}
	if !strings.Contains(u.status, "Selected match 3/3: disk gamma") {
		t.Errorf("click selection status = %q", u.status)
	}
	// Esc clears an unfocused query too.
	u.HandleEvent(Event{Type: EvKey, Key: "escape"})
	if u.search != "" || u.searchMatches != nil {
		t.Errorf("unfocused Esc should clear query: %q", u.search)
	}
}

func TestSearchDropdownScrollingAndWheel(t *testing.T) {
	g := searchTestGraph(12)
	u := newSearchUI(t, g)
	typeSearch(u, "match")
	if len(u.searchMatches) != 12 || !u.searchDropdownVisible() {
		t.Fatalf("matches=%d dropdown=%v", len(u.searchMatches), u.searchDropdownVisible())
	}
	_ = u.Render()
	hits := searchHits(u)
	if len(hits) != searchDropMaxRows {
		t.Fatalf("visible rows = %d, want %d", len(hits), searchDropMaxRows)
	}
	if u.searchSel != 0 || u.searchDropOffset != 0 {
		t.Fatalf("initial sel/offset = %d/%d", u.searchSel, u.searchDropOffset)
	}
	// End jumps to the last match and scrolls the window.
	u.HandleEvent(Event{Type: EvKey, Key: "end"})
	if u.searchSel != 11 || u.searchDropOffset != 4 {
		t.Fatalf("End: sel=%d offset=%d, want 11/4", u.searchSel, u.searchDropOffset)
	}
	_ = u.Render()
	hits = searchHits(u)
	if len(hits) != searchDropMaxRows {
		t.Fatalf("rows after End = %d", len(hits))
	}
	tip := u.defaultTooltip(hits[0])
	if !strings.Contains(tip.body, "Match 5/12") {
		t.Errorf("first visible row after End should be match 5: %+v", tip)
	}
	// PgUp moves five rows and keeps the cursor visible.
	u.HandleEvent(Event{Type: EvKey, Key: "pgup"})
	if u.searchSel != 6 {
		t.Errorf("PgUp sel = %d, want 6", u.searchSel)
	}
	// Mouse wheel down (delta -1) moves three rows within the dropdown.
	_ = u.Render()
	// Wheel at the dropdown card centre.
	cx, cy := u.searchDropRect.X+u.searchDropRect.W/2, u.searchDropRect.Y+u.searchDropRect.H/2
	u.HandleEvent(Event{Type: EvWheel, X: cx, Y: cy, Delta: -1})
	if u.searchSel != 9 {
		t.Errorf("wheel down sel = %d, want 9", u.searchSel)
	}
	u.HandleEvent(Event{Type: EvWheel, X: cx, Y: cy, Delta: 1})
	if u.searchSel != 6 {
		t.Errorf("wheel up sel = %d, want 6", u.searchSel)
	}
	// Home returns to the first row and first scroll window.
	u.HandleEvent(Event{Type: EvKey, Key: "home"})
	if u.searchSel != 0 || u.searchDropOffset != 0 {
		t.Errorf("Home: sel=%d offset=%d, want 0/0", u.searchSel, u.searchDropOffset)
	}
	// Escape while focused clears the query and closes the dropdown.
	u.HandleEvent(Event{Type: EvKey, Key: "escape"})
	if u.search != "" || u.searchFocused || u.searchDropdownVisible() || u.searchMatches != nil {
		t.Errorf("Esc should clear search and close dropdown: q=%q focused=%v matches=%d", u.search, u.searchFocused, len(u.searchMatches))
	}
}
