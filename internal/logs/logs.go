// Package logs builds journal and syslog views for systemd units selected in
// WIRE's front-ends. Journal output comes from an optional journalctl helper;
// syslog scans the common text log files for lines relevant to the unit.
package logs

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"wire/internal/model"
)

const (
	journalLines = 500
	syslogLines  = 500
	maxScanBytes = 16 << 20 // read at most the last 16 MiB of each syslog file
	commandLimit = 6 * time.Second
)

// View is a rendered scrollable log snippet for one systemd unit.
type View struct {
	Title    string
	Subtitle string
	Content  string
}

// DefaultSyslogPaths lists the conventional syslog/daemon/auth log files.
var DefaultSyslogPaths = []string{
	"/var/log/syslog",
	"/var/log/messages",
	"/var/log/system.log",
	"/var/log/daemon.log",
	"/var/log/auth.log",
	"/var/log/user.log",
}

// IsTarget reports whether n is a systemd service or socket unit whose logs
// can be opened.
func IsTarget(n *model.Node) bool {
	if n == nil || n.Group != model.GroupServices {
		return false
	}
	return n.Kind == "service" || n.Kind == "socket"
}

// UnitName returns the systemd unit name for a service/socket node.
func UnitName(n *model.Node) (string, bool) {
	if !IsTarget(n) {
		return "", false
	}
	unit := strings.TrimSpace(n.Attrs["unit"])
	if unit == "" {
		unit = strings.TrimPrefix(n.ID, "unit:")
	}
	if unit == "" {
		unit = strings.TrimSpace(n.Label)
	}
	if unit == "" {
		return "", false
	}
	return unit, true
}

// SyslogTerms derives search terms for a unit: the full unit name, its type
// prefix/base, template base, and the executable basename from ExecStart.
func SyslogTerms(unit, execStart string) []string {
	var terms []string
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(strings.Trim(s, `"'`))
		if s == "" {
			return
		}
		key := strings.ToLower(s)
		if seen[key] {
			return
		}
		seen[key] = true
		terms = append(terms, s)
	}
	unit = strings.TrimSpace(unit)
	add(unit)
	base := unit
	if i := strings.LastIndex(base, "."); i > 0 {
		base = base[:i]
	}
	add(base)
	if at := strings.Index(base, "@"); at > 0 {
		add(base[:at])
	}
	if at := strings.Index(base, "@"); at >= 0 && at+1 < len(base) {
		add(base[at+1:])
	}
	// ExecStart may start with systemd prefixes such as -, @, +, !, :.
	fields := strings.Fields(execStart)
	if len(fields) > 0 {
		bin := strings.TrimLeft(fields[0], "-@+!:\"'")
		if bin != "" {
			exe := filepath.Base(bin)
			switch strings.ToLower(exe) {
			case "sh", "bash", "dash", "env", "python", "python3", "perl", "ruby", "node":
				// Generic interpreters would match too many unrelated lines.
			default:
				if exe != "." && exe != "/" {
					add(exe)
				}
			}
		}
	}
	return terms
}

func syslogPaths() []string {
	if v := strings.TrimSpace(os.Getenv("WIRE_SYSLOG_PATH")); v != "" {
		var out []string
		for _, p := range strings.Split(v, string(os.PathListSeparator)) {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return append([]string(nil), DefaultSyslogPaths...)
}

func lineMatches(line string, lowerTerms []string) bool {
	lower := strings.ToLower(line)
	for _, t := range lowerTerms {
		if t != "" && strings.Contains(lower, t) {
			return true
		}
	}
	return false
}

// Journal returns the recent journal entries for the selected service/socket.
func Journal(n *model.Node) View {
	unit, ok := UnitName(n)
	if !ok {
		return View{Title: "Journal", Content: "Journal is available for systemd service or socket units."}
	}
	title := "Journal · " + unit
	args := []string{"--no-pager", "--unit", unit, "--lines", strconv.Itoa(journalLines)}
	subtitle := "journalctl " + strings.Join(args, " ")
	path, err := exec.LookPath("journalctl")
	if err != nil {
		for _, dir := range []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"} {
			if p := filepath.Join(dir, "journalctl"); fileExists(p) {
				path, err = p, nil
				break
			}
		}
	}
	if err != nil {
		return View{
			Title:    title,
			Subtitle: subtitle,
			Content:  "journalctl was not found. Install systemd's journalctl (or make it available in PATH) to read this unit's journal.",
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), commandLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = append(os.Environ(), "SYSTEMD_PAGER=cat", "PAGER=cat", "LC_ALL=C")
	out, runErr := cmd.CombinedOutput()
	content := strings.TrimRight(string(out), "\r\n")
	if ctx.Err() == context.DeadlineExceeded {
		if content != "" {
			content += "\n"
		}
		content += fmt.Sprintf("journalctl timed out after %s.", commandLimit)
	} else if runErr != nil {
		msg := fmt.Sprintf("journalctl failed: %v", runErr)
		if content != "" {
			msg += "\n" + content
		}
		content = msg
	} else if strings.TrimSpace(content) == "" {
		content = fmt.Sprintf("(no journal entries for %s)", unit)
	}
	return View{Title: title, Subtitle: subtitle, Content: content}
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// Syslog scans the configured syslog files for lines matching the unit and
// returns matching lines grouped by file, keeping the most recent entries.
func Syslog(n *model.Node) View {
	unit, ok := UnitName(n)
	if !ok {
		return View{Title: "Syslog", Content: "Syslog scan is available for systemd service or socket units."}
	}
	terms := SyslogTerms(unit, n.Attrs["exec_start"])
	title := "Syslog · " + unit
	subtitle := "syslog scan · terms: " + strings.Join(terms, ", ")
	lowerTerms := make([]string, 0, len(terms))
	for _, t := range terms {
		lowerTerms = append(lowerTerms, strings.ToLower(t))
	}

	paths := syslogPaths()
	type fileResult struct {
		path  string
		lines []string
	}
	var results []fileResult
	total := 0
	var truncated bool
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		if st.Size() > maxScanBytes {
			if _, err := f.Seek(st.Size()-maxScanBytes, io.SeekStart); err == nil {
				// Discard the partial first line after seeking into the middle.
				r := bufio.NewReader(f)
				_, _ = r.ReadString('\n')
				lines := scanReader(r, lowerTerms, syslogLines)
				_ = f.Close()
				if len(lines) > 0 {
					results = append(results, fileResult{path: p, lines: lines})
					total += len(lines)
					if len(lines) >= syslogLines {
						truncated = true
					}
				}
				continue
			}
			_, _ = f.Seek(0, io.SeekStart)
		}
		lines := scanReader(f, lowerTerms, syslogLines)
		_ = f.Close()
		if len(lines) > 0 {
			results = append(results, fileResult{path: p, lines: lines})
			total += len(lines)
			if len(lines) >= syslogLines {
				truncated = true
			}
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "syslog scan for %s\n", unit)
	fmt.Fprintf(&b, "terms: %s\n", strings.Join(terms, ", "))
	if len(results) == 0 {
		fmt.Fprintf(&b, "\nNo matching syslog lines found. Searched: %s\n", strings.Join(paths, ", "))
		return View{Title: title, Subtitle: subtitle, Content: strings.TrimRight(b.String(), "\n")}
	}
	// Keep the most recent matching lines across all files.
	remaining := syslogLines
	if truncated || total > syslogLines {
		truncated = true
	}
	for i := len(results) - 1; i >= 0; i-- {
		if remaining <= 0 {
			break
		}
		lines := results[i].lines
		if len(lines) > remaining {
			lines = lines[len(lines)-remaining:]
		}
		remaining -= len(lines)
		results[i].lines = lines
	}
	// Drop any files trimmed completely.
	kept := results[:0]
	for _, r := range results {
		if len(r.lines) > 0 {
			kept = append(kept, r)
		}
	}
	results = kept
	if truncated {
		fmt.Fprintf(&b, "\n(showing the last %d matching lines)\n", syslogLines)
	}
	for _, r := range results {
		fmt.Fprintf(&b, "\n== %s ==\n", r.path)
		for _, line := range r.lines {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	return View{Title: title, Subtitle: subtitle, Content: strings.TrimRight(b.String(), "\n")}
}

func scanReader(r io.Reader, lowerTerms []string, limit int) []string {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	var lines []string
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if !lineMatches(line, lowerTerms) {
			continue
		}
		lines = append(lines, line)
		if len(lines) > limit*2 {
			lines = append([]string(nil), lines[len(lines)-limit:]...)
		}
	}
	if len(lines) > limit {
		lines = append([]string(nil), lines[len(lines)-limit:]...)
	}
	return lines
}

// UnitNames is a helper primarily useful to front-ends/tests that need a
// deterministic diagnostic list of units exposed by a graph.
func UnitNames(g *model.Graph) []string {
	if g == nil {
		return nil
	}
	var out []string
	for _, n := range g.Nodes {
		if u, ok := UnitName(n); ok {
			out = append(out, u)
		}
	}
	sort.Strings(out)
	return out
}
