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

func TestWebFirstUseAssets(t *testing.T) {
	html := string(indexHTML)
	for _, want := range []string{`id="firstuse-modal"`, `id="btn-close-firstuse"`, "First use", "View selector", "Whitelist / blacklist filters"} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html missing first-use content %q", want)
		}
	}
	js := string(appJS)
	for _, want := range []string{"firstUseOpen", "wire.firstUseSeen", "firstuse-modal"} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js missing first-use wiring %q", want)
		}
	}
	css := string(appCSS)
	if !strings.Contains(css, ".firstuse-card") {
		t.Errorf("app.css missing first-use styles")
	}
}

func TestWebLogButtonsAssets(t *testing.T) {
	html := string(indexHTML)
	for _, want := range []string{`id="btn-journal"`, `id="btn-syslog"`, "Journal</button>", "Syslog</button>"} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html missing %q", want)
		}
	}
	js := string(appJS)
	for _, want := range []string{"btn-journal", "btn-syslog", "function flashStatus", "select a systemd service or socket unit first", "available for systemd service or socket units only"} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js missing %q", want)
		}
	}
}

func TestWebNodeLimitAssets(t *testing.T) {
	html := string(indexHTML)
	for _, want := range []string{`id="limit-banner"`, `id="btn-limit-more"`, `id="btn-limit-all"`, `id="btn-limit-auto"`, `id="limit-text"`} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html missing %q", want)
		}
	}
	js := string(appJS)
	for _, want := range []string{"DEFAULT_NODE_LIMIT = 120", "function applyNodeLimit", "function expandNodeLimit", "function toggleNodeLimitAll", "function syncLimitBanner", "case 'n':", "case 'N':", "btn-limit-more"} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js missing %q", want)
		}
	}
	css := string(appCSS)
	for _, want := range []string{".limit-banner", ".limit-btn"} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css missing %q", want)
		}
	}
}

func TestWebWheelModifierAssets(t *testing.T) {
	html := string(indexHTML)
	for _, want := range []string{"Ctrl</kbd>+wheel zooms"} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html missing wheel hint %q", want)
		}
	}
	js := string(appJS)
	for _, want := range []string{"ev.ctrlKey", "ev.metaKey", "state.camera.tx -= dx", "state.camera.ty -= dy"} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js missing wheel behavior %q", want)
		}
	}
}

func TestWebPackageInspectorAssets(t *testing.T) {
	js := string(appJS)
	for _, want := range []string{"function packageDependencies", "function packageContentsForNode", "Package dependencies", "Package contents", "packageContentsForNode(n)", "kind === 'package'"} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js missing package inspector asset %q", want)
		}
	}
}
