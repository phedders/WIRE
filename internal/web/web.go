// Package web serves WIRE's interactive flow map as a local browser
// application. The server binds to loopback, requires a random per-run
// password and has no external assets or network dependencies.
package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"wire/internal/logs"
	"wire/internal/model"
	"wire/internal/render"
)

//go:embed assets/*
var assetsFS embed.FS

const (
	sessionCookieName = "wire_web_session"
	sessionTTL        = 12 * time.Hour
	passwordAlphabet  = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
	passwordLength    = 16
)

var (
	indexHTML = mustAsset("assets/index.html")
	appCSS    = mustAsset("assets/app.css")
	appJS     = mustAsset("assets/app.js")
	loginTmpl = template.Must(template.New("login").Parse(string(mustAsset("assets/login.html"))))
)

func mustAsset(name string) []byte {
	b, err := assetsFS.ReadFile(name)
	if err != nil {
		panic(fmt.Sprintf("web: embedded asset %s: %v", name, err))
	}
	return b
}

// Snapshot describes the Git snapshot shown by the web UI, when one was
// loaded with --git.
type Snapshot struct {
	Repo    string    `json:"repo,omitempty"`
	Commit  string    `json:"commit,omitempty"`
	Short   string    `json:"short,omitempty"`
	Subject string    `json:"subject,omitempty"`
	Author  string    `json:"author,omitempty"`
	Date    time.Time `json:"date,omitempty"`
}

// Options configures the web server.
type Options struct {
	Graph           *model.Graph
	Port            int // 0 picks a random free loopback port
	NoAliases       bool
	Sections        []string // text report sections used by /api/report and text export
	Width           int      // wrap width for the text report (default 110)
	FlipModuleChain bool
	Snapshot        *Snapshot
	Out             io.Writer // startup banner writer (default os.Stdout)
}

type groupMeta struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Count int    `json:"count"`
	Color string `json:"color"`
}

type meta struct {
	Version         string            `json:"version"`
	FormatVersion   int               `json:"format_version"`
	Generator       string            `json:"generator"`
	GeneratedAt     time.Time         `json:"generated_at"`
	Hostname        string            `json:"hostname"`
	Kernel          string            `json:"kernel"`
	OS              string            `json:"os,omitempty"`
	UID             int               `json:"uid"`
	IsRoot          bool              `json:"is_root"`
	Nodes           int               `json:"nodes"`
	Edges           int               `json:"edges"`
	Groups          []groupMeta       `json:"groups"`
	Glyphs          map[string]string `json:"glyphs"`
	NoAliases       bool              `json:"no_aliases"`
	FlipModuleChain bool              `json:"flip_module_chain"`
	Sections        []string          `json:"sections,omitempty"`
	Width           int               `json:"width"`
	DefaultFlow     string            `json:"default_flow"`
	DefaultIso      string            `json:"default_isolation"`
	DefaultSpacing  float64           `json:"default_spacing"`
	DefaultGroups   map[string]bool   `json:"default_groups"`
	Snapshot        *Snapshot         `json:"snapshot,omitempty"`
}

// Server is a configured WIRE web application. It holds the collected graph,
// generated credentials and authenticated sessions in memory.
type Server struct {
	g    *model.Graph
	opts Options

	password  string
	graphJSON []byte
	metaJSON  []byte
	report    []byte

	mu       sync.Mutex
	sessions map[string]time.Time

	listener net.Listener
	port     int
	handler  http.Handler
}

// New creates a web server for g and generates a fresh login password.
func New(g *model.Graph, opts Options) (*Server, error) {
	if g == nil {
		return nil, errors.New("web: no graph")
	}
	if opts.Port < 0 || opts.Port > 65535 {
		return nil, fmt.Errorf("web: invalid port %d (want 0-65535)", opts.Port)
	}
	if opts.Width <= 0 {
		opts.Width = 110
	}
	opts.Sections = append([]string(nil), opts.Sections...)
	if opts.Snapshot != nil {
		cp := *opts.Snapshot
		opts.Snapshot = &cp
	}
	pw, err := generatePassword()
	if err != nil {
		return nil, err
	}
	graphJSON, err := render.JSON(g)
	if err != nil {
		return nil, fmt.Errorf("web: encode graph: %w", err)
	}
	m := buildMeta(g, opts)
	metaJSON, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("web: encode metadata: %w", err)
	}
	for i, s := range opts.Sections {
		opts.Sections[i] = strings.TrimSpace(s)
	}
	report := render.Text(g, render.TextOptions{
		Color:       false,
		Width:       opts.Width,
		ShowAliases: !opts.NoAliases,
		Sections:    opts.Sections,
	})
	s := &Server{
		g:         g,
		opts:      opts,
		password:  pw,
		graphJSON: graphJSON,
		metaJSON:  metaJSON,
		report:    []byte(report),
		sessions:  map[string]time.Time{},
	}
	s.handler = s.routes()
	return s, nil
}

func buildMeta(g *model.Graph, opts Options) meta {
	counts := map[string]int{}
	kinds := map[string]bool{}
	for _, n := range g.Nodes {
		counts[n.Group]++
		kinds[n.Kind] = true
	}
	groups := make([]groupMeta, 0, len(model.GroupOrder))
	for _, grp := range model.GroupOrder {
		r, gg, b := render.GroupColor(grp)
		groups = append(groups, groupMeta{
			ID:    grp,
			Title: model.GroupTitles[grp],
			Count: counts[grp],
			Color: fmt.Sprintf("#%02x%02x%02x", r, gg, b),
		})
	}
	glyphs := make(map[string]string, len(kinds))
	for kind := range kinds {
		glyphs[kind] = render.KindGlyph(kind)
	}
	defaultGroups := map[string]bool{
		model.GroupHardware:       true,
		model.GroupBoot:           true,
		model.GroupStorage:        true,
		model.GroupNetwork:        true,
		model.GroupTTY:            true,
		model.GroupFilesystem:     true,
		model.GroupAudio:          true,
		model.GroupModules:        false,
		model.GroupServices:       false,
		model.GroupProcesses:      false,
		model.GroupVirtualization: false,
		model.GroupSockets:        false,
		model.GroupOpenFiles:      false,
		model.GroupPackages:       false,
		model.GroupNaming:         false,
	}
	return meta{
		Version:         model.Version,
		FormatVersion:   model.FormatVersion,
		Generator:       g.Generator,
		GeneratedAt:     g.GeneratedAt,
		Hostname:        g.Hostname,
		Kernel:          g.Kernel,
		OS:              g.OS,
		UID:             g.UID,
		IsRoot:          g.IsRoot,
		Nodes:           len(g.Nodes),
		Edges:           len(g.Edges),
		Groups:          groups,
		Glyphs:          glyphs,
		NoAliases:       opts.NoAliases,
		FlipModuleChain: opts.FlipModuleChain,
		Sections:        opts.Sections,
		Width:           opts.Width,
		DefaultFlow:     model.FlowAll,
		DefaultIso:      "off",
		DefaultSpacing:  1.6,
		DefaultGroups:   defaultGroups,
		Snapshot:        opts.Snapshot,
	}
}

// generatePassword returns a human-friendly 16-character password in four
// groups of four, drawn uniformly from an unambiguous alphabet.
func generatePassword() (string, error) {
	const limit = byte(256 / len(passwordAlphabet) * len(passwordAlphabet))
	out := make([]byte, 0, passwordLength)
	buf := make([]byte, passwordLength*2)
	for len(out) < passwordLength {
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("web: generate password: %w", err)
		}
		for _, b := range buf {
			if b >= limit {
				continue
			}
			out = append(out, passwordAlphabet[int(b)%len(passwordAlphabet)])
			if len(out) == passwordLength {
				break
			}
		}
	}
	return string(out[0:4]) + "-" + string(out[4:8]) + "-" + string(out[8:12]) + "-" + string(out[12:16]), nil
}

func normalizePassword(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '-' || unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (s *Server) checkPassword(input string) bool {
	a := normalizePassword(input)
	b := normalizePassword(s.password)
	if len(a) != len(b) || len(a) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// Password returns the generated login password (hyphenated for display).
func (s *Server) Password() string { return s.password }

// Handler returns the HTTP handler, including Host validation and security
// headers. It is safe to serve with httptest or any http.Server.
func (s *Server) Handler() http.Handler { return s.handler }

// Listen binds the configured loopback port (or a random free one when Port
// is 0) and records the actual port.
func (s *Server) Listen() error {
	if s.listener != nil {
		return errors.New("web: server already listening")
	}
	ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", s.opts.Port))
	if err != nil {
		return fmt.Errorf("listen on 127.0.0.1:%d: %w", s.opts.Port, err)
	}
	s.listener = ln
	if addr, ok := ln.Addr().(*net.TCPAddr); ok {
		s.port = addr.Port
	}
	return nil
}

// Port returns the bound TCP port, or 0 before Listen succeeds.
func (s *Server) Port() int { return s.port }

// URL returns the local web UI URL, or an empty string before Listen.
func (s *Server) URL() string {
	if s.port == 0 {
		return ""
	}
	return fmt.Sprintf("http://127.0.0.1:%d/", s.port)
}

// Close closes the listening socket, if any.
func (s *Server) Close() error {
	if s.listener != nil {
		return s.listener.Close()
	}
	return nil
}

// routes builds the handler table.
func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/login", s.handleLogin)
	mux.HandleFunc("/logout", s.handleLogout)
	mux.HandleFunc("/static/", s.handleStatic)
	mux.HandleFunc("/api/meta", s.requireAuth(s.handleMeta))
	mux.HandleFunc("/api/graph", s.requireAuth(s.handleGraph))
	mux.HandleFunc("/api/report", s.requireAuth(s.handleReport))
	mux.HandleFunc("/api/logs", s.requireAuth(s.handleLogs))
	mux.HandleFunc("/api/export", s.requireAuth(s.handleExport))
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	return securityHeaders(loopbackHostOnly(mux))
}

const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; font-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// loopbackHostOnly rejects requests whose Host header is not a loopback name,
// mitigating DNS-rebinding attacks against the local server.
func loopbackHostOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.ToLower(strings.Trim(host, "[]"))
		switch host {
		case "127.0.0.1", "localhost", "::1":
		default:
			http.Error(w, "invalid Host header", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func allowMethods(w http.ResponseWriter, r *http.Request, methods ...string) bool {
	for _, m := range methods {
		if r.Method == m {
			return true
		}
	}
	w.Header().Set("Allow", strings.Join(methods, ", "))
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	return false
}

func sameOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || !strings.EqualFold(u.Host, r.Host) {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

func (s *Server) isAuthed(r *http.Request) bool {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return false
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.sessions[c.Value]
	if !ok {
		return false
	}
	if !now.Before(exp) {
		delete(s.sessions, c.Value)
		return false
	}
	return true
}

func (s *Server) createSession() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	now := time.Now()
	s.mu.Lock()
	for token, exp := range s.sessions {
		if !now.Before(exp) {
			delete(s.sessions, token)
		}
	}
	s.sessions[token] = now.Add(sessionTTL)
	s.mu.Unlock()
	return token, nil
}

func (s *Server) revokeSession(token string) {
	if token == "" {
		return
	}
	s.mu.Lock()
	delete(s.sessions, token)
	s.mu.Unlock()
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !allowMethods(w, r, http.MethodGet, http.MethodHead) {
			return
		}
		if !s.isAuthed(r) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}` + "\n"))
			return
		}
		next(w, r)
	}
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if !allowMethods(w, r, http.MethodGet, http.MethodHead) {
		return
	}
	if !s.isAuthed(r) {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(indexHTML)
}

type loginData struct {
	Error string
}

func (s *Server) renderLogin(w http.ResponseWriter, status int, errMsg string) {
	var buf bytes.Buffer
	if err := loginTmpl.Execute(&buf, loginData{Error: errMsg}); err != nil {
		http.Error(w, "login template error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodGet, http.MethodHead, http.MethodPost) {
		return
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		if s.isAuthed(r) {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		s.renderLogin(w, http.StatusOK, "")
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "cross-origin request rejected", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		s.renderLogin(w, http.StatusBadRequest, "Could not read the login form.")
		return
	}
	if !s.checkPassword(r.PostFormValue("password")) {
		// Slow down password guessing without making the UI feel sluggish.
		time.Sleep(100 * time.Millisecond)
		s.renderLogin(w, http.StatusUnauthorized, "Incorrect password. Check the terminal for the current password.")
		return
	}
	token, err := s.createSession()
	if err != nil {
		http.Error(w, "could not create session", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int(sessionTTL.Seconds()),
		Expires:  time.Now().Add(sessionTTL),
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodPost) {
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "cross-origin request rejected", http.StatusForbidden)
		return
	}
	if c, err := r.Cookie(sessionCookieName); err == nil {
		s.revokeSession(c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodGet, http.MethodHead) {
		return
	}
	var body []byte
	var ctype string
	switch r.URL.Path {
	case "/static/app.css":
		body, ctype = appCSS, "text/css; charset=utf-8"
	case "/static/app.js":
		body, ctype = appJS, "text/javascript; charset=utf-8"
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ctype)
	_, _ = w.Write(body)
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(s.metaJSON)
}

func (s *Server) handleGraph(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(s.graphJSON)
}

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write(s.report)
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind")))
	if kind != "journal" && kind != "syslog" {
		http.Error(w, `{"error":"kind must be journal or syslog"}`, http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	n := s.g.Node(id)
	if n == nil {
		http.Error(w, `{"error":"unknown object"}`, http.StatusNotFound)
		return
	}
	if !logs.IsTarget(n) {
		http.Error(w, `{"error":"journal/syslog is available for systemd service or socket units only"}`, http.StatusBadRequest)
		return
	}
	var view logs.View
	if kind == "syslog" {
		view = logs.Syslog(n)
	} else {
		view = logs.Journal(n)
	}
	_ = json.NewEncoder(w).Encode(struct {
		Kind     string `json:"kind"`
		ID       string `json:"id"`
		Title    string `json:"title"`
		Subtitle string `json:"subtitle"`
		Content  string `json:"content"`
	}{Kind: kind, ID: id, Title: view.Title, Subtitle: view.Subtitle, Content: view.Content})
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "text"
	}
	var body []byte
	var name, ctype string
	switch format {
	case "text", "txt":
		body, name, ctype = s.report, "wire.txt", "text/plain; charset=utf-8"
	case "json":
		body, name, ctype = s.graphJSON, "wire.json", "application/json; charset=utf-8"
	case "dot", "gv":
		body, name, ctype = []byte(render.DOT(s.g)), "wire.dot", "text/vnd.graphviz; charset=utf-8"
	case "mermaid", "mmd":
		body, name, ctype = []byte(render.Mermaid(s.g)), "wire.mmd", "text/plain; charset=utf-8"
	default:
		http.Error(w, "unknown format (want text, json, dot or mermaid)", http.StatusBadRequest)
		return
	}
	if cd := mime.FormatMediaType("attachment", map[string]string{"filename": name}); cd != "" {
		w.Header().Set("Content-Disposition", cd)
	}
	w.Header().Set("Content-Type", ctype)
	_, _ = w.Write(body)
}

// Run starts the web server, prints its URL and unique password, opens a local
// browser when a display is available, and blocks until interrupted.
func Run(opts Options) error {
	s, err := New(opts.Graph, opts)
	if err != nil {
		return err
	}
	if err := s.Listen(); err != nil {
		return err
	}
	defer s.Close()
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	fmt.Fprintf(out, "\n  WIRE web UI  %s\n  Password     %s\n\n", s.URL(), s.Password())
	if openLocalBrowser(s.URL()) {
		fmt.Fprintln(out, "  Opening the local browser… Enter the password above to unlock the UI.")
	} else {
		fmt.Fprintln(out, "  Open the URL above in a browser and enter the password to unlock the UI.")
	}
	fmt.Fprintln(out, "  Listening on 127.0.0.1 only. Press Ctrl+C to stop.")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	hs := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- hs.Serve(s.listener) }()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = hs.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

// openLocalBrowser tries to launch the user's browser without blocking or
// failing the server. WIRE_NO_BROWSER disables it; BROWSER overrides the
// command. Without a graphical session (and no BROWSER) it only prints the URL.
func openLocalBrowser(rawURL string) bool {
	if os.Getenv("WIRE_NO_BROWSER") != "" {
		return false
	}
	var cmd *exec.Cmd
	if b := strings.TrimSpace(os.Getenv("BROWSER")); b != "" {
		// BROWSER may be a colon-separated preference list (e.g. firefox:chromium).
		for _, candidate := range strings.Split(b, ":") {
			fields := strings.Fields(candidate)
			if len(fields) == 0 {
				continue
			}
			path, err := exec.LookPath(fields[0])
			if err != nil {
				continue
			}
			cmd = exec.Command(path, append(fields[1:], rawURL)...)
			break
		}
	} else {
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" && os.Getenv("WAYLAND_SOCKET") == "" {
			return false
		}
		for _, name := range []string{"xdg-open", "sensible-browser", "x-www-browser"} {
			if path, err := exec.LookPath(name); err == nil {
				cmd = exec.Command(path, rawURL)
				break
			}
		}
	}
	if cmd == nil {
		return false
	}
	cmd.Stdin = nil
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return false
	}
	go func() { _ = cmd.Wait() }()
	return true
}
