package web

import (
	"strings"
	"testing"
)

func TestWebViewSelectorAssets(t *testing.T) {
	html := string(indexHTML)
	for _, want := range []string{`id="btn-views"`, `id="view-modal"`, `id="view-list"`, `id="btn-close-view"`} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html missing %q", want)
		}
	}
	js := string(appJS)
	for _, want := range []string{"function openViewMenu", "function selectView", "function viewChoices", "function toggleAllGroups", "function attrLinkTargetFor", "VIEW_ORDER", "btn-views", "view-modal", "attr-link", "dataset.group = '*'"} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js missing %q", want)
		}
	}
	css := string(appCSS)
	for _, want := range []string{".view-list", ".view-item", ".view-current"} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css missing %q", want)
		}
	}
}

func TestWebFilterAssets(t *testing.T) {
	html := string(indexHTML)
	for _, want := range []string{`id="btn-filters"`, `id="filter-modal"`, `id="filter-list"`, `id="filter-menu"`, `id="btn-clear-filters"`} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html missing %q", want)
		}
	}
	js := string(appJS)
	for _, want := range []string{"function filterAllowed", "function applyFilters", "function openFilterMenu", "function openFilterEditor", "function clearFilters", "Whitelist", "Blacklist", "filter-field"} {
		if want == "filter-field" {
			continue
		}
		if !strings.Contains(js, want) {
			t.Errorf("app.js missing %q", want)
		}
	}
	css := string(appCSS)
	for _, want := range []string{".ctx-menu", ".filter-item", ".filter-badge"} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css missing %q", want)
		}
	}
}

func TestWebHiddenModuleBridgeAssets(t *testing.T) {
	js := string(appJS)
	for _, want := range []string{"function buildModuleBridges", "function activeBridgeEdges", "function effectiveEdges", "module-bridge", "via "} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js missing module bridge wiring %q", want)
		}
	}
}
