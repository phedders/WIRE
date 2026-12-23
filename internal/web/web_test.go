package web

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"wire/internal/layout"
	"wire/internal/model"
)

func testGraph() *model.Graph {
	g := model.New()
	g.Hostname = "test-host"
	g.Kernel = "6.9-test"
	g.OS = "Test Linux"
	g.UID = 1000
	g.Generator = "wire test"
	g.AddNode(&model.Node{ID: "disk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda", Title: "Test Disk", Attrs: map[string]string{"dev": "/dev/sda", "size": "1T"}})
	g.AddNode(&model.Node{ID: "pci:00", Kind: "pci", Group: model.GroupHardware, Label: "0000:00:1f.2", Attrs: map[string]string{"driver": "ahci"}})
	g.AddNode(&model.Node{ID: "alias:sda", Kind: "alias", Group: model.GroupNaming, Label: "by-id/sda", Attrs: map[string]string{"target": "disk:sda"}})
	g.AddEdge("pci:00", "disk:sda", "ahci", model.ClassData, "driver")
	g.AddEdge("alias:sda", "disk:sda", "alias of", model.ClassInfo, "alias")
	g.Finalize()
	layout.AssignRanks(g)
	return g
}

func TestGeneratePassword(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		pw, err := generatePassword()
		if err != nil {
			t.Fatalf("generatePassword: %v", err)
		}
		if seen[pw] {
			t.Fatalf("duplicate password %q", pw)
		}
		seen[pw] = true
		if len(pw) != 19 || strings.Count(pw, "-") != 3 {
			t.Fatalf("password %q should be 4x4 characters with 3 hyphens", pw)
		}
		norm := normalizePassword(pw)
		if len(norm) != passwordLength {
			t.Fatalf("normalized password %q has length %d, want %d", norm, len(norm), passwordLength)
		}
		for _, r := range norm {
			if !strings.ContainsRune(passwordAlphabet, r) {
				t.Errorf("password contains ambiguous/unknown character %q", r)
			}
		}
	}
	for _, ambiguous := range []rune{'0', 'O', '1', 'I', 'l'} {
		if strings.ContainsRune(passwordAlphabet, ambiguous) {
			t.Errorf("password alphabet contains ambiguous character %q", ambiguous)
		}
	}
	// generatePassword accepts bytes below the largest multiple of the
	// alphabet size that fits in a byte, then takes modulo; verify that range
	// is non-empty and uniform.
	limit := byte(256 / len(passwordAlphabet) * len(passwordAlphabet))
	if limit == 0 || int(limit)%len(passwordAlphabet) != 0 {
		t.Fatalf("password alphabet length %d gives non-uniform rejection limit %d", len(passwordAlphabet), limit)
	}
}

func TestNormalizeAndCheckPassword(t *testing.T) {
	g := testGraph()
	s, err := New(g, Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	pw := s.Password()
	plain := normalizePassword(pw)
	for _, in := range []string{pw, plain, " " + plain + " "} {
		if !s.checkPassword(in) {
			t.Errorf("checkPassword(%q) = false, want true", in)
		}
	}
	if lower := strings.ToLower(pw); lower != pw && s.checkPassword(lower) {
		t.Error("lowercase password should not be accepted")
	}
	if s.checkPassword("") || s.checkPassword("wrong") {
		t.Error("empty/wrong password accepted")
	}
}

func TestServerAuthAndAPI(t *testing.T) {
	g := testGraph()
	s, err := New(g, Options{
		Sections: []string{"storage"},
		Width:    100,
		Snapshot: &Snapshot{Repo: "/tmp/repo", Commit: "abcdef123456", Short: "abcdef1", Subject: "wire snapshot: test", Author: "tester", Date: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h := s.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1234/", nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Fatalf("GET / unauthenticated = %d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	if got := rec.Header().Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'self'") {
		t.Errorf("CSP header = %q", got)
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("security headers missing: %v", rec.Header())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1234/api/meta", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/meta unauthenticated = %d", rec.Code)
	}

	// Login page is public and carries the password form.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1234/login", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `name="password"`) {
		t.Fatalf("GET /login = %d body=%q", rec.Code, rec.Body.String())
	}

	// Wrong password -> 401 with an inline error.
	form := url.Values{"password": {"wrong"}}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:1234/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "Incorrect password") {
		t.Fatalf("wrong login = %d body=%q", rec.Code, rec.Body.String())
	}

	// Cross-origin login is rejected.
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:1234/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://evil.example")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin login = %d, want 403", rec.Code)
	}

	// Correct password -> 303, cookie and redirect to /.
	form = url.Values{"password": {s.Password()}}
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:1234/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://127.0.0.1:1234")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("login = %d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	cookies := rec.Result().Cookies()
	var session *http.Cookie
	for _, c := range cookies {
		if c.Name == sessionCookieName {
			session = c
		}
	}
	if session == nil || session.Value == "" || !session.HttpOnly || session.SameSite != http.SameSiteStrictMode {
		t.Fatalf("session cookie = %+v", session)
	}
	authed := func(method, target string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, target, nil)
		r.AddCookie(session)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	rec = authed(http.MethodGet, "http://127.0.0.1:1234/")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `id="app"`) {
		t.Fatalf("GET / authed = %d", rec.Code)
	}

	// Metadata and graph are available and protected.
	rec = authed(http.MethodGet, "http://127.0.0.1:1234/api/meta")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/meta = %d", rec.Code)
	}
	var metaData struct {
		Version       string            `json:"version"`
		Hostname      string            `json:"hostname"`
		Nodes         int               `json:"nodes"`
		Edges         int               `json:"edges"`
		Groups        []groupMeta       `json:"groups"`
		Glyphs        map[string]string `json:"glyphs"`
		NoAliases     bool              `json:"no_aliases"`
		DefaultGroups map[string]bool   `json:"default_groups"`
		Sections      []string          `json:"sections"`
		Width         int               `json:"width"`
		Snapshot      *Snapshot         `json:"snapshot"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &metaData); err != nil {
		t.Fatalf("meta JSON: %v", err)
	}
	if metaData.Version != model.Version || metaData.Hostname != "test-host" || metaData.Nodes != 3 || metaData.Edges != 2 {
		t.Errorf("meta = %+v", metaData)
	}
	if metaData.Glyphs["disk"] != "●" {
		t.Errorf("disk glyph = %q", metaData.Glyphs["disk"])
	}
	if metaData.NoAliases || metaData.DefaultGroups[model.GroupStorage] != true || metaData.DefaultGroups[model.GroupNaming] {
		t.Errorf("defaults = noAliases:%v groups:%v", metaData.NoAliases, metaData.DefaultGroups)
	}
	if metaData.Width != 100 || len(metaData.Sections) != 1 || metaData.Sections[0] != "storage" {
		t.Errorf("sections/width = %v/%d", metaData.Sections, metaData.Width)
	}
	if metaData.Snapshot == nil || metaData.Snapshot.Short != "abcdef1" || metaData.Snapshot.Subject != "wire snapshot: test" {
		t.Errorf("snapshot meta = %+v", metaData.Snapshot)
	}
	colors := map[string]string{}
	for _, grp := range metaData.Groups {
		colors[grp.ID] = grp.Color
		if grp.ID == model.GroupStorage && grp.Count != 1 {
			t.Errorf("storage count = %d, want 1", grp.Count)
		}
	}
	if colors[model.GroupStorage] != "#60a5fa" {
		t.Errorf("storage color = %q", colors[model.GroupStorage])
	}

	rec = authed(http.MethodGet, "http://127.0.0.1:1234/api/graph")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/graph = %d", rec.Code)
	}
	var graph model.Graph
	if err := json.Unmarshal(rec.Body.Bytes(), &graph); err != nil {
		t.Fatalf("graph JSON: %v", err)
	}
	if len(graph.Nodes) != 3 || len(graph.Edges) != 2 || graph.Hostname != "test-host" {
		t.Errorf("graph = %d nodes, %d edges, host %q", len(graph.Nodes), len(graph.Edges), graph.Hostname)
	}

	// Report is limited by sections and has no ANSI colour escapes.
	rec = authed(http.MethodGet, "http://127.0.0.1:1234/api/report")
	report := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(report, "WIRE") || !strings.Contains(report, "test-host") {
		t.Fatalf("report = %d %q", rec.Code, report[:min(120, len(report))])
	}
	if strings.Contains(report, "\x1b[") {
		t.Error("report should be plain text without ANSI escapes")
	}
	if !strings.Contains(report, "STORAGE FLOW") || strings.Contains(report, "BOOT & FIRMWARE") {
		t.Error("report sections were not applied")
	}

	// Exports set attachment filenames and render the requested format.
	checks := []struct {
		format   string
		filename string
		needle   string
	}{
		{"text", "wire.txt", "WIRE"},
		{"json", "wire.json", `"hostname": "test-host"`},
		{"dot", "wire.dot", "digraph"},
		{"mermaid", "wire.mmd", "flowchart"},
	}
	for _, c := range checks {
		rec = authed(http.MethodGet, "http://127.0.0.1:1234/api/export?format="+c.format)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), c.needle) {
			t.Errorf("export %s = %d body=%.100q", c.format, rec.Code, rec.Body.String())
		}
		if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, c.filename) {
			t.Errorf("export %s Content-Disposition = %q, want %q", c.format, cd, c.filename)
		}
	}
	rec = authed(http.MethodGet, "http://127.0.0.1:1234/api/export?format=bogus")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("export bogus = %d, want 400", rec.Code)
	}

	// Method restrictions.
	rec = authed(http.MethodPost, "http://127.0.0.1:1234/api/meta")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST /api/meta = %d Allow=%q", rec.Code, rec.Header().Get("Allow"))
	}

	// Static assets are public and typed.
	for path, ctype := range map[string]string{"/static/app.css": "text/css", "/static/app.js": "text/javascript"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1234"+path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), ctype) {
			t.Errorf("GET %s = %d type=%q", path, rec.Code, rec.Header().Get("Content-Type"))
		}
	}

	// Host header validation blocks DNS-rebinding style requests.
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1234/static/app.js", nil)
	req.Host = "evil.example"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("bad Host = %d, want 403", rec.Code)
	}

	// Logout revokes the session and clears the cookie.
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:1234/logout", nil)
	req.AddCookie(session)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Fatalf("logout = %d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	rec = authed(http.MethodGet, "http://127.0.0.1:1234/api/meta")
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("API after logout = %d, want 401", rec.Code)
	}
}

func TestNoAliasesAndSnapshotDefaults(t *testing.T) {
	g := testGraph()
	s, err := New(g, Options{NoAliases: true})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	var m meta
	if err := json.Unmarshal(s.metaJSON, &m); err != nil {
		t.Fatalf("meta: %v", err)
	}
	if !m.NoAliases || m.DefaultGroups[model.GroupNaming] {
		t.Errorf("noAliases defaults = %+v", m)
	}
	report := string(s.report)
	if strings.Contains(report, "ALIAS & NAME INDEX") || strings.Contains(report, "by-id/sda") {
		t.Errorf("--no-aliases report still includes aliases")
	}
}

func TestListenRandomAndFixedPort(t *testing.T) {
	g := testGraph()
	s, err := New(g, Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if s.Port() != 0 || s.URL() != "" {
		t.Fatalf("before Listen: port=%d url=%q", s.Port(), s.URL())
	}
	if err := s.Listen(); err != nil {
		t.Fatalf("Listen random: %v", err)
	}
	defer s.Close()
	if s.Port() == 0 {
		t.Fatal("random port was not recorded")
	}
	if got, want := s.URL(), "http://127.0.0.1:"+strconv.Itoa(s.Port())+"/"; got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
	if ln, ok := s.listener.Addr().(interface{ String() string }); !ok || !strings.HasPrefix(ln.String(), "127.0.0.1:") {
		t.Errorf("listener addr = %v, want loopback only", s.listener.Addr())
	}
	// The chosen port is busy, so a fixed-port server on it must fail cleanly.
	s2, err := New(g, Options{Port: s.Port()})
	if err != nil {
		t.Fatalf("New fixed port: %v", err)
	}
	if err := s2.Listen(); err == nil {
		s2.Close()
		t.Fatalf("Listen on busy port %d unexpectedly succeeded", s.Port())
	}

	// Fixed-port listener binds exactly the requested port once free.
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("probe free port: %v", err)
	}
	freePort := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	s3, err := New(g, Options{Port: freePort})
	if err != nil {
		t.Fatalf("New fixed free port: %v", err)
	}
	if err := s3.Listen(); err != nil {
		t.Fatalf("Listen fixed port: %v", err)
	}
	defer s3.Close()
	if s3.Port() != freePort {
		t.Errorf("fixed port = %d, want %d", s3.Port(), freePort)
	}
}

func TestOpenLocalBrowserHonorsEnv(t *testing.T) {
	t.Setenv("WIRE_NO_BROWSER", "1")
	t.Setenv("BROWSER", "/bin/true")
	if openLocalBrowser("http://127.0.0.1:1/") {
		t.Error("WIRE_NO_BROWSER=1 should disable browser launch")
	}
	t.Setenv("WIRE_NO_BROWSER", "")
	t.Setenv("BROWSER", "/bin/true")
	if !openLocalBrowser("http://127.0.0.1:1/") {
		t.Error("BROWSER=/bin/true should launch successfully")
	}
	t.Setenv("BROWSER", "")
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("WAYLAND_SOCKET", "")
	if openLocalBrowser("http://127.0.0.1:1/") {
		t.Error("headless environment without BROWSER should not claim to open a browser")
	}
}
