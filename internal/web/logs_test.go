package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wire/internal/model"
)

func logsTestGraph() *model.Graph {
	g := model.New()
	g.Hostname = "logs-web"
	g.AddNode(&model.Node{ID: "unit:demo.service", Kind: "service", Group: model.GroupServices, Label: "demo.service",
		Attrs: map[string]string{"unit": "demo.service", "exec_start": "/usr/sbin/demod -D"}})
	g.AddNode(&model.Node{ID: "blk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda"})
	g.Finalize()
	return g
}

func setupWebLogsEnv(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\necho \"args: $*\"\necho \"web journal line\"\n"
	if err := os.WriteFile(filepath.Join(dir, "journalctl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	syslog := filepath.Join(dir, "syslog")
	if err := os.WriteFile(syslog, []byte("May 10 host demod[1]: web syslog line\nMay 10 host other: ignore\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("WIRE_SYSLOG_PATH", syslog)
}

func TestWebLogsAPI(t *testing.T) {
	setupWebLogsEnv(t)
	s, err := New(logsTestGraph(), Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h := s.Handler()
	token, err := s.createSession()
	if err != nil {
		t.Fatal(err)
	}
	get := func(target string, authed bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1234"+target, nil)
		if authed {
			req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	if rec := get("/api/logs?kind=journal&id=unit:demo.service", false); rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated logs = %d, want 401", rec.Code)
	}
	rec := get("/api/logs?kind=journal&id=unit:demo.service", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("journal logs = %d body=%q", rec.Code, rec.Body.String())
	}
	var got struct {
		Kind     string `json:"kind"`
		ID       string `json:"id"`
		Title    string `json:"title"`
		Subtitle string `json:"subtitle"`
		Content  string `json:"content"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("journal JSON: %v", err)
	}
	if got.Kind != "journal" || got.ID != "unit:demo.service" || !strings.Contains(got.Title, "demo.service") || !strings.Contains(got.Subtitle, "journalctl") || !strings.Contains(got.Content, "web journal line") || !strings.Contains(got.Content, "--unit demo.service") {
		t.Errorf("journal response = %+v", got)
	}

	rec = get("/api/logs?kind=syslog&id=unit:demo.service", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("syslog logs = %d body=%q", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("syslog JSON: %v", err)
	}
	if !strings.Contains(got.Title, "Syslog") || !strings.Contains(got.Content, "web syslog line") || strings.Contains(got.Content, "ignore") {
		t.Errorf("syslog response = %+v", got)
	}

	for _, tc := range []struct {
		target string
		code   int
	}{
		{"/api/logs?kind=bogus&id=unit:demo.service", http.StatusBadRequest},
		{"/api/logs?kind=journal&id=blk:sda", http.StatusBadRequest},
		{"/api/logs?kind=journal&id=missing", http.StatusNotFound},
	} {
		rec = get(tc.target, true)
		if rec.Code != tc.code {
			t.Errorf("%s = %d, want %d", tc.target, rec.Code, tc.code)
		}
	}

	// The embedded web UI includes the log modal and API wiring.
	if !strings.Contains(string(indexHTML), `id="log-modal"`) || !strings.Contains(string(appJS), "/api/logs") {
		t.Errorf("web assets missing log modal/API wiring")
	}
}
