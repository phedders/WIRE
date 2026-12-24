// Package extras runs command lists supplied for git history snapshots and
// stores their captured output as viewable extra data (text, Markdown, JSON,
// YAML or TOML) alongside each commit.
package extras

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode"
)

const (
	FormatVersion = 1
	// Dir is the top-level directory for extra command data in a git snapshot.
	Dir = "extras"
	// ManifestFile lists command runs and their output files.
	ManifestFile = Dir + "/manifest.json"
	// DefaultTimeout limits each user-supplied extra command.
	DefaultTimeout = 30 * time.Second
)

// Formats are the viewable content formats supported for extra command data.
var Formats = []string{"text", "markdown", "json", "yaml", "toml"}

// Command is one command line from a command-list file.
type Command struct {
	Source  string
	Line    int
	Command string
}

// Entry is the manifest record for one captured command output.
type Entry struct {
	ID         string `json:"id"`
	Source     string `json:"source,omitempty"`
	Line       int    `json:"line,omitempty"`
	Command    string `json:"command"`
	ExitCode   int    `json:"exit_code"`
	Error      string `json:"error,omitempty"`
	Stderr     string `json:"stderr,omitempty"`
	DurationMS int64  `json:"duration_ms"`
	Format     string `json:"format"`
	File       string `json:"file,omitempty"`
	Bytes      int    `json:"bytes"`
}

// Data is an Entry plus its captured stdout content (not duplicated in the
// manifest; content lives in the referenced output file in git).
type Data struct {
	Entry
	Content string `json:"-"`
}

// Manifest is the extras/manifest.json schema.
type Manifest struct {
	FormatVersion int       `json:"format_version"`
	GeneratedAt   time.Time `json:"generated_at"`
	Commands      []Entry   `json:"commands"`
}

// maxIDLen keeps generated extras IDs/filenames comfortably short while
// remaining readable.
const maxIDLen = 64

// sanitizeName converts a command/name into a safe file-friendly ID fragment:
// quotes/backticks and control characters are removed, whitespace and
// punctuation (including colons/semicolons) become collapsed underscore
// separators, and leading/trailing separators are trimmed. Returns "" when
// nothing remains.
func sanitizeName(s string) string {
	var b strings.Builder
	lastSep := false
	for _, r := range s {
		if unicode.IsControl(r) {
			continue
		}
		switch r {
		case '\'', '"', '`':
			continue
		}
		writeSep := func() {
			if b.Len() > 0 && !lastSep {
				b.WriteByte('_')
				lastSep = true
			}
		}
		if unicode.IsSpace(r) || r == ':' || r == ';' {
			writeSep()
			continue
		}
		r = unicode.ToLower(r)
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastSep = false
		case r == '_' || r == '-':
			if b.Len() > 0 && !lastSep {
				b.WriteRune(r)
				lastSep = true
			}
		default:
			writeSep()
		}
	}
	out := strings.Trim(b.String(), "_-")
	if len(out) > maxIDLen {
		out = strings.Trim(out[:maxIDLen], "_-")
	}
	return out
}

// uniqueID returns base for the first use and appends -2, -3, ... on
// collisions. usedIDs records every returned ID (and is updated in place).
func uniqueID(base string, usedIDs map[string]bool) string {
	if base == "" {
		base = "cmd"
	}
	id := base
	for n := 2; usedIDs[id]; n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	usedIDs[id] = true
	return id
}

func parseCommandFile(data []byte, source string) []Command {
	var out []Command
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, Command{Source: source, Line: lineNo, Command: line})
	}
	return out
}

// LoadCommands reads a command-list file, or every regular file in a
// directory (recursively, in path order). Each file has one shell command per
// line; blank lines and lines starting with '#' are ignored.
func LoadCommands(path string) ([]Command, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("command list path is empty")
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return parseCommandFile(b, filepath.Base(path)), nil
	}
	type fileRef struct {
		rel string
		abs string
	}
	var files []fileRef
	err = filepath.WalkDir(path, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(path, p)
		if err != nil {
			return err
		}
		files = append(files, fileRef{rel: filepath.ToSlash(rel), abs: p})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })
	var out []Command
	for _, f := range files {
		b, err := os.ReadFile(f.abs)
		if err != nil {
			return nil, err
		}
		out = append(out, parseCommandFile(b, f.rel)...)
	}
	return out, nil
}

// NormalizeFormat maps format aliases to one of Formats, or "" if unknown.
func NormalizeFormat(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "txt", "text", "plain", "log":
		return "text"
	case "md", "markdown":
		return "markdown"
	case "json":
		return "json"
	case "yaml", "yml":
		return "yaml"
	case "toml":
		return "toml"
	}
	return ""
}

// ValidFormat reports whether s is a canonical format name.
func ValidFormat(s string) bool { return NormalizeFormat(s) != "" }

// FormatExt returns the output file extension for a content format.
func FormatExt(format string) string {
	switch NormalizeFormat(format) {
	case "markdown":
		return ".md"
	case "json":
		return ".json"
	case "yaml":
		return ".yaml"
	case "toml":
		return ".toml"
	}
	return ".txt"
}

func looksLikeTOML(s string) bool {
	keyLines, other := 0, 0
	inMultiline := false
	for _, raw := range strings.Split(s, "\n") {
		line := strings.TrimSpace(raw)
		if inMultiline {
			if strings.Contains(line, `"""`) || strings.Contains(line, "'''") {
				inMultiline = false
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") && len(line) > 2 {
			continue
		}
		if i := strings.Index(line, "="); i > 0 {
			key := strings.TrimSpace(line[:i])
			if key != "" && !strings.ContainsAny(key, " \t:#") {
				keyLines++
				continue
			}
		}
		if strings.Contains(line, `"""`) || strings.Contains(line, "'''") {
			inMultiline = true
			continue
		}
		other++
	}
	return keyLines > 0 && other == 0
}

func looksLikeYAML(s string) bool {
	keyLines, other := 0, 0
	for _, raw := range strings.Split(s, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || line == "---" || line == "..." {
			continue
		}
		if strings.HasPrefix(line, "- ") || line == "-" {
			continue
		}
		if i := strings.Index(line, ":"); i > 0 {
			key := strings.TrimSpace(line[:i])
			rest := line[i+1:]
			if key != "" && !strings.ContainsAny(key, " \t\"'{}[]") && (rest == "" || strings.HasPrefix(rest, " ")) {
				keyLines++
				continue
			}
		}
		other++
	}
	return keyLines >= 2 && other <= keyLines
}

func looksLikeMarkdown(s string) bool {
	lines := strings.Split(s, "\n")
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "### ") {
			return true
		}
		if strings.HasPrefix(line, "```") {
			return true
		}
	}
	if strings.Contains(s, "**") && strings.Contains(s, "](http") {
		return true
	}
	return false
}

// DetectFormat heuristically identifies the content format. JSON is checked
// with encoding/json; TOML/YAML use conservative line-shape checks; Markdown
// needs headings/fences; everything else falls back to text. The GUI viewer
// also lets the user switch the view format manually.
func DetectFormat(content []byte) string {
	trimmed := bytes.TrimSpace(content)
	if len(trimmed) == 0 {
		return "text"
	}
	if (trimmed[0] == '{' || trimmed[0] == '[') && json.Valid(trimmed) {
		return "json"
	}
	s := string(content)
	if looksLikeTOML(s) {
		return "toml"
	}
	if looksLikeYAML(s) {
		return "yaml"
	}
	if looksLikeMarkdown(s) {
		return "markdown"
	}
	return "text"
}

func sourceBaseName(source string) string {
	if ext := filepath.Ext(source); ext != "" {
		source = strings.TrimSuffix(source, ext)
	}
	return sanitizeName(source)
}

func commandID(command, source string, usedIDs map[string]bool) string {
	base := sanitizeName(command)
	if base == "" {
		base = sourceBaseName(source)
	}
	return uniqueID(base, usedIDs)
}

// splitCommandName recognises a trailing "##name##" marker on a command
// line. It returns the command without the marker and the requested output
// name. A marker with an empty/unusable name or without a command is left
// untouched so it is treated as ordinary shell text.
func splitCommandName(command string) (cmd, name string) {
	trimmed := strings.TrimRight(command, " \t\r\n")
	if !strings.HasSuffix(trimmed, "##") {
		return command, ""
	}
	body := strings.TrimSuffix(trimmed, "##")
	start := strings.LastIndex(body, "##")
	if start < 0 {
		return command, ""
	}
	n := strings.TrimSpace(body[start+2:])
	if n == "" || strings.ContainsAny(n, "#[]") || sanitizeName(n) == "" {
		return command, ""
	}
	c := strings.TrimSpace(body[:start])
	if c == "" {
		return command, ""
	}
	return c, n
}

// Run executes commands through /bin/sh -c, capturing stdout/stderr, exit
// code, duration and detected content format. Each command runs in its own
// process group so the whole command (including pipelines/children) is killed
// on timeout. The timeout applies per command.
func Run(commands []Command, timeout time.Duration) []Data {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	usedIDs := map[string]bool{}
	out := make([]Data, 0, len(commands))
	for _, c := range commands {
		command, requestedName := splitCommandName(c.Command)
		var id string
		if requestedName != "" {
			id = uniqueID(sanitizeName(requestedName), usedIDs)
		} else {
			id = commandID(command, c.Source, usedIDs)
		}
		entry := Entry{
			ID:      id,
			Source:  c.Source,
			Line:    c.Line,
			Command: command,
		}
		start := time.Now()
		cmd := exec.Command("/bin/sh", "-c", command)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Start(); err != nil {
			entry.Error = err.Error()
			entry.ExitCode = -1
			entry.DurationMS = time.Since(start).Milliseconds()
			entry.Format = "text"
			out = append(out, Data{Entry: entry})
			continue
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		timer := time.NewTimer(timeout)
		var err error
		timedOut := false
		select {
		case err = <-done:
			timer.Stop()
		case <-timer.C:
			timedOut = true
			if cmd.Process != nil {
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
			err = <-done
		}
		entry.DurationMS = time.Since(start).Milliseconds()
		if timedOut {
			entry.Error = fmt.Sprintf("timed out after %s", timeout)
			entry.ExitCode = -1
		} else if err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				entry.ExitCode = ee.ExitCode()
			} else {
				entry.Error = err.Error()
				entry.ExitCode = -1
			}
		}
		if stderr.Len() > 0 {
			entry.Stderr = stderr.String()
		}
		entry.Format = DetectFormat(stdout.Bytes())
		entry.Bytes = stdout.Len()
		out = append(out, Data{Entry: entry, Content: stdout.String()})
	}
	return out
}

// BuildFiles prepares output files and extras/manifest.json for a git commit.
// It assigns unique IDs/file paths, fills sizes and detected formats, and
// returns the manifest plus a path->bytes map (keys relative to repo root).
func BuildFiles(data []Data, generatedAt time.Time) (Manifest, map[string][]byte, error) {
	manifest := Manifest{FormatVersion: FormatVersion, GeneratedAt: generatedAt.UTC(), Commands: []Entry{}}
	files := map[string][]byte{}
	if len(data) == 0 {
		return manifest, files, nil
	}
	usedIDs := map[string]bool{}
	for i := range data {
		e := data[i].Entry
		command, requestedName := splitCommandName(e.Command)
		if requestedName != "" {
			e.Command = command
			if strings.TrimSpace(e.ID) == "" {
				e.ID = requestedName
			}
		}
		base := sanitizeName(e.ID)
		if base == "" {
			base = sanitizeName(e.Command)
		}
		if base == "" {
			base = sourceBaseName(e.Source)
		}
		id := uniqueID(base, usedIDs)
		e.ID = id
		format := NormalizeFormat(e.Format)
		if format == "" {
			format = DetectFormat([]byte(data[i].Content))
		}
		e.Format = format
		ext := FormatExt(format)
		e.File = Dir + "/" + id + ext
		e.Bytes = len([]byte(data[i].Content))
		files[e.File] = []byte(data[i].Content)
		manifest.Commands = append(manifest.Commands, e)
	}
	mb, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return Manifest{}, nil, err
	}
	files[ManifestFile] = append(mb, '\n')
	return manifest, files, nil
}

// ParseManifest decodes and validates extras/manifest.json.
func ParseManifest(b []byte) (Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return Manifest{}, err
	}
	if m.FormatVersion <= 0 || m.FormatVersion > FormatVersion {
		return Manifest{}, fmt.Errorf("unsupported extras manifest version %d", m.FormatVersion)
	}
	return m, nil
}

// ValidateFilePath checks that a manifest output path is relative and stays
// inside the extras directory.
func ValidateFilePath(file string) error {
	file = strings.TrimSpace(file)
	if file == "" {
		return fmt.Errorf("empty extras output file path")
	}
	if strings.HasPrefix(file, "/") || strings.Contains(file, "..") || strings.Contains(file, "\\") {
		return fmt.Errorf("invalid extras output file path %q", file)
	}
	if file != ManifestFile && !strings.HasPrefix(file, Dir+"/") {
		return fmt.Errorf("extras output file %q is outside %s/", file, Dir)
	}
	return nil
}
