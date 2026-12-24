// Package gitstore reads and writes WIRE snapshots stored as subsystem JSON
// objects in a Git repository. Each commit contains a snapshot.json manifest
// plus one subsystems/<group>.json file per non-empty subsystem, so Git
// compresses historical snapshots efficiently and scripts can inspect
// individual subsystems with `git show`/`jq`.
package gitstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"wire/internal/extras"
	"wire/internal/layout"
	"wire/internal/model"
)

const (
	// ManifestFile is the top-level snapshot manifest path in the repo tree.
	ManifestFile = "snapshot.json"
	// SubsystemsDir holds one JSON file per subsystem group.
	SubsystemsDir = "subsystems"
)

// Manifest is the per-commit snapshot.json schema.
type Manifest struct {
	FormatVersion int             `json:"format_version"`
	Generator     string          `json:"generator"`
	GeneratedAt   time.Time       `json:"generated_at"`
	Hostname      string          `json:"hostname"`
	Kernel        string          `json:"kernel"`
	OS            string          `json:"os,omitempty"`
	UID           int             `json:"uid"`
	IsRoot        bool            `json:"is_root"`
	Warnings      []string        `json:"warnings,omitempty"`
	Sources       []string        `json:"sources,omitempty"`
	Summary       model.Summary   `json:"summary"`
	Subsystems    []SubsystemInfo `json:"subsystems"`
	Excluded      []string        `json:"excluded_subsystems,omitempty"`
}

// SubsystemInfo describes one subsystem file in the manifest.
type SubsystemInfo struct {
	Group string `json:"group"`
	Title string `json:"title"`
	File  string `json:"file"`
	Nodes int    `json:"nodes"`
	Edges int    `json:"edges"`
}

// Subsystem is the per-subsystem JSON file schema. Edges are stored once,
// grouped by the group of their upstream (From) endpoint.
type Subsystem struct {
	FormatVersion int           `json:"format_version"`
	Group         string        `json:"group"`
	Title         string        `json:"title"`
	Nodes         []*model.Node `json:"nodes"`
	Edges         []*model.Edge `json:"edges"`
}

// Commit is one entry in the snapshot history picker.
type Commit struct {
	Hash    string    `json:"hash"`
	Short   string    `json:"short"`
	Author  string    `json:"author"`
	Email   string    `json:"email"`
	Date    time.Time `json:"date"`
	Subject string    `json:"subject"`
}

// Branch describes one local branch and its tip commit.
type Branch struct {
	Name   string
	Commit Commit
}

// Loaded is a snapshot read from a Git commit.
type Loaded struct {
	Graph          *model.Graph
	Manifest       Manifest
	Commit         Commit
	Extras         []extras.Data
	ExtrasManifest extras.Manifest
}

// EncodeOptions controls which parts of a graph are written to a snapshot.
type EncodeOptions struct {
	// ExcludeGroups lists subsystem groups (canonical names or aliases) to omit
	// from the snapshot. Nodes and edges touching excluded groups are dropped
	// and the manifest records the excluded subsystems.
	ExcludeGroups []string
}

// WriteOptions controls how a snapshot commit is created.
type WriteOptions struct {
	Message string
	// Extras are optional command outputs stored under extras/ with the commit.
	Extras []extras.Data
	// ExcludeGroups lists subsystem groups to omit from the commit (for example
	// volatile processes/services lists).
	ExcludeGroups []string
	// Branch selects the branch to commit into (default: the current branch).
	// The special value "HOSTNAME" (case-insensitive) uses the system FQDN.
	Branch string
}

// WriteResult describes a successfully written snapshot commit.
type WriteResult struct {
	Repo     string
	Branch   string
	Commit   string
	Files    int
	Extras   int
	Excluded []string
}

type treeEntry struct {
	mode string
	typ  string
	sha  string
}

type gitError struct {
	args   []string
	stderr string
	err    error
}

func (e *gitError) Error() string {
	msg := strings.TrimSpace(e.stderr)
	if msg == "" {
		msg = e.err.Error()
	}
	return fmt.Sprintf("git %s: %s", strings.Join(e.args, " "), msg)
}

func (e *gitError) Unwrap() error { return e.err }

func runGit(repo string, stdin []byte, args ...string) ([]byte, error) {
	full := args
	if repo != "" {
		full = append([]string{"-C", repo}, args...)
	}
	cmd := exec.Command("git", full...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, fmt.Errorf("git executable not found: install git to use --format git or --git")
		}
		return nil, &gitError{args: full, stderr: stderr.String(), err: err}
	}
	return stdout.Bytes(), nil
}

func gitTrim(repo string, args ...string) (string, error) {
	out, err := runGit(repo, nil, args...)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func isGitRepo(repo string) bool {
	if repo == "" {
		return false
	}
	if st, err := os.Stat(repo); err != nil || !st.IsDir() {
		return false
	}
	_, err := runGit(repo, nil, "rev-parse", "--git-dir")
	return err == nil
}

func requireRepo(repo string) (string, error) {
	if strings.TrimSpace(repo) == "" {
		return "", fmt.Errorf("git repository path is required")
	}
	if !isGitRepo(repo) {
		return "", fmt.Errorf("%s is not a git repository", repo)
	}
	abs, err := filepath.Abs(repo)
	if err != nil {
		return "", err
	}
	return abs, nil
}

func initRepo(repo string) error {
	if _, err := os.Stat(repo); err == nil {
		entries, readErr := os.ReadDir(repo)
		if readErr != nil {
			return readErr
		}
		if len(entries) > 0 {
			return fmt.Errorf("%s exists but is not a git repository", repo)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(repo, 0o755); err != nil {
		return err
	}
	if _, err := runGit(repo, nil, "init", "-q"); err != nil {
		return err
	}
	// Use main for new history repositories even on older Git defaults.
	if _, err := runGit(repo, nil, "symbolic-ref", "HEAD", "refs/heads/main"); err != nil {
		return err
	}
	return nil
}

func safeGroupName(group string) string {
	group = strings.TrimSpace(group)
	if group == "" {
		return "other"
	}
	var b strings.Builder
	for _, r := range group {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "other"
	}
	return b.String()
}

var groupAliases = map[string]string{
	"hw": "hardware", "hardware": "hardware",
	"boot": "boot", "bios": "boot", "firmware": "boot", "boot-bios": "boot",
	"services": "services", "service": "services", "svc": "services", "units": "services", "systemd": "services",
	"processes": "processes", "process": "processes", "proc": "processes", "procs": "processes", "pids": "processes",
	"virtualization": "virtualization", "virt": "virtualization", "vms": "virtualization", "vm": "virtualization",
	"containers": "virtualization", "container": "virtualization", "cts": "virtualization", "ct": "virtualization",
	"sockets": "sockets", "socket": "sockets", "sock": "sockets", "netsockets": "sockets",
	"openfiles": "openfiles", "openfile": "openfiles", "fd": "openfiles", "fds": "openfiles",
	"storage": "storage",
	"network": "network", "net": "network",
	"tty":        "tty",
	"filesystem": "filesystem", "filesystems": "filesystem", "fs": "filesystem",
	"audio":   "audio",
	"modules": "modules", "module": "modules", "mods": "modules",
	"packages": "packages", "package": "packages", "pkg": "packages", "pkgs": "packages", "dpkg": "packages", "rpm": "packages", "apk": "packages", "pacman": "packages", "opkg": "packages",
	"naming": "naming", "aliases": "naming", "alias": "naming",
}

func canonicalGroup(raw string) (string, bool) {
	g, ok := groupAliases[strings.ToLower(strings.TrimSpace(raw))]
	return g, ok
}

// ParseExcludeGroups parses a comma-separated --git-exclude value using
// subsystem names or aliases and returns canonical group names in GroupOrder.
func ParseExcludeGroups(spec string) ([]string, error) {
	if strings.TrimSpace(spec) == "" {
		return nil, nil
	}
	set := map[string]bool{}
	var bad []string
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		grp, ok := canonicalGroup(part)
		if !ok {
			bad = append(bad, part)
			continue
		}
		set[grp] = true
	}
	if len(bad) > 0 {
		return nil, fmt.Errorf("unknown subsystem(s) %s (want hardware, boot, services, processes, openfiles, virtualization, storage, network, sockets, tty, filesystem, audio, modules, packages or naming)", strings.Join(bad, ", "))
	}
	return orderedGroups(set), nil
}

func normalizeExcludeGroups(groups []string) ([]string, error) {
	if len(groups) == 0 {
		return nil, nil
	}
	set := map[string]bool{}
	var bad []string
	for _, raw := range groups {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			grp, ok := canonicalGroup(part)
			if !ok {
				bad = append(bad, part)
				continue
			}
			set[grp] = true
		}
	}
	if len(bad) > 0 {
		return nil, fmt.Errorf("unknown subsystem(s) %s", strings.Join(bad, ", "))
	}
	return orderedGroups(set), nil
}

func orderedGroups(set map[string]bool) []string {
	var out []string
	for _, grp := range model.GroupOrder {
		if set[grp] {
			out = append(out, grp)
		}
	}
	return out
}

func summaryFor(g *model.Graph, nodes []*model.Node, edges []*model.Edge) model.Summary {
	s := g.Summary
	s.Nodes = len(nodes)
	s.Edges = len(edges)
	s.DataEdges, s.InfoEdges = 0, 0
	s.ByGroup = map[string]int{}
	s.ByKind = map[string]int{}
	for _, n := range nodes {
		grp := n.Group
		if grp == "" {
			grp = model.GroupForKind(n.Kind)
		}
		s.ByGroup[grp]++
		s.ByKind[n.Kind]++
	}
	for _, e := range edges {
		if e.Class == model.ClassInfo {
			s.InfoEdges++
		} else {
			s.DataEdges++
		}
	}
	s.Warnings = len(g.Warnings)
	s.Root = g.IsRoot
	return s
}

// Encode converts a graph into the files of one snapshot commit. Keys are
// slash-separated paths relative to the repository root.
func Encode(g *model.Graph) (Manifest, map[string][]byte, error) {
	return EncodeWithOptions(g, EncodeOptions{})
}

// EncodeWithOptions converts a graph into snapshot files, optionally omitting
// whole subsystem groups. Edges with an excluded endpoint are dropped too, and
// the manifest summary and subsystems index reflect only the included data.
func EncodeWithOptions(g *model.Graph, opts EncodeOptions) (Manifest, map[string][]byte, error) {
	if g == nil {
		return Manifest{}, nil, fmt.Errorf("nil graph")
	}
	excluded, err := normalizeExcludeGroups(opts.ExcludeGroups)
	if err != nil {
		return Manifest{}, nil, err
	}
	excludedSet := make(map[string]bool, len(excluded))
	for _, grp := range excluded {
		excludedSet[grp] = true
	}
	nodeGroup := make(map[string]string, len(g.Nodes))
	includedNode := make(map[string]bool, len(g.Nodes))
	groupNodes := map[string][]*model.Node{}
	var includedNodes []*model.Node
	for _, n := range g.Nodes {
		grp := n.Group
		if grp == "" {
			grp = model.GroupForKind(n.Kind)
		}
		nodeGroup[n.ID] = grp
		if excludedSet[grp] {
			continue
		}
		includedNode[n.ID] = true
		groupNodes[grp] = append(groupNodes[grp], n)
		includedNodes = append(includedNodes, n)
	}
	groupEdges := map[string][]*model.Edge{}
	var includedEdges []*model.Edge
	for _, e := range g.Edges {
		if !includedNode[e.From] || !includedNode[e.To] {
			continue
		}
		grp, ok := nodeGroup[e.From]
		if !ok {
			grp = nodeGroup[e.To]
		}
		if grp == "" {
			grp = "other"
		}
		groupEdges[grp] = append(groupEdges[grp], e)
		includedEdges = append(includedEdges, e)
	}
	// Canonical group order: known groups first in GroupOrder, then extras.
	var groups []string
	seen := map[string]bool{}
	for _, grp := range model.GroupOrder {
		if len(groupNodes[grp]) > 0 || len(groupEdges[grp]) > 0 {
			groups = append(groups, grp)
			seen[grp] = true
		}
	}
	var extra []string
	for grp := range groupNodes {
		if !seen[grp] {
			extra = append(extra, grp)
		}
	}
	for grp := range groupEdges {
		if !seen[grp] {
			extra = append(extra, grp)
		}
	}
	sort.Strings(extra)
	for _, grp := range extra {
		if !seen[grp] {
			groups = append(groups, grp)
			seen[grp] = true
		}
	}

	files := map[string][]byte{}
	manifest := Manifest{
		FormatVersion: model.FormatVersion,
		Generator:     g.Generator,
		GeneratedAt:   g.GeneratedAt,
		Hostname:      g.Hostname,
		Kernel:        g.Kernel,
		OS:            g.OS,
		UID:           g.UID,
		IsRoot:        g.IsRoot,
		Warnings:      append([]string(nil), g.Warnings...),
		Sources:       append([]string(nil), g.Sources...),
		Summary:       summaryFor(g, includedNodes, includedEdges),
	}
	if len(excluded) > 0 {
		manifest.Excluded = append([]string(nil), excluded...)
	}
	usedNames := map[string]bool{}
	for _, grp := range groups {
		nodes := append([]*model.Node(nil), groupNodes[grp]...)
		sort.SliceStable(nodes, func(i, j int) bool { return nodes[i].ID < nodes[j].ID })
		edges := append([]*model.Edge(nil), groupEdges[grp]...)
		sort.SliceStable(edges, func(i, j int) bool {
			a, b := edges[i], edges[j]
			if a.From != b.From {
				return a.From < b.From
			}
			if a.To != b.To {
				return a.To < b.To
			}
			if a.Class != b.Class {
				return a.Class < b.Class
			}
			if a.Label != b.Label {
				return a.Label < b.Label
			}
			return a.Kind < b.Kind
		})
		title := model.GroupTitles[grp]
		if title == "" {
			title = grp
		}
		base := safeGroupName(grp)
		name := base
		for i := 2; usedNames[name]; i++ {
			name = fmt.Sprintf("%s_%d", base, i)
		}
		usedNames[name] = true
		rel := SubsystemsDir + "/" + name + ".json"
		sub := Subsystem{
			FormatVersion: model.FormatVersion,
			Group:         grp,
			Title:         title,
			Nodes:         nodes,
			Edges:         edges,
		}
		b, err := json.MarshalIndent(sub, "", "  ")
		if err != nil {
			return Manifest{}, nil, err
		}
		b = append(b, '\n')
		files[rel] = b
		manifest.Subsystems = append(manifest.Subsystems, SubsystemInfo{
			Group: grp, Title: title, File: rel, Nodes: len(nodes), Edges: len(edges),
		})
	}
	mb, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return Manifest{}, nil, err
	}
	files[ManifestFile] = append(mb, '\n')
	return manifest, files, nil
}

func defaultCommitMessage(g *model.Graph) string {
	host := g.Hostname
	if host == "" {
		host = "unknown-host"
	}
	ts := g.GeneratedAt
	if ts.IsZero() {
		ts = time.Now()
	}
	return fmt.Sprintf("wire snapshot: %s %s", host, ts.UTC().Format(time.RFC3339))
}

func gitIdentity(repo string) (string, string) {
	name := "WIRE"
	email := "wire@localhost"
	if v, err := gitTrim(repo, "config", "--get", "user.name"); err == nil && v != "" {
		name = v
	}
	if v, err := gitTrim(repo, "config", "--get", "user.email"); err == nil && v != "" {
		email = v
	}
	return name, email
}

func parseTreeEntries(out []byte) (map[string]treeEntry, []string, error) {
	entries := map[string]treeEntry{}
	var snapshotPaths []string
	for _, rec := range bytes.Split(out, []byte{0}) {
		rec = bytes.TrimSpace(rec)
		if len(rec) == 0 {
			continue
		}
		meta, path, ok := bytes.Cut(rec, []byte{'\t'})
		if !ok {
			continue
		}
		f := strings.Fields(string(meta))
		if len(f) < 3 {
			continue
		}
		p := string(path)
		if p == ManifestFile || strings.HasPrefix(p, SubsystemsDir+"/") || strings.HasPrefix(p, extras.Dir+"/") {
			snapshotPaths = append(snapshotPaths, p)
			continue
		}
		entries[p] = treeEntry{mode: f[0], typ: f[1], sha: f[2]}
	}
	return entries, snapshotPaths, nil
}

func hashBlob(repo string, data []byte) (string, error) {
	out, err := runGit(repo, data, "hash-object", "-w", "--stdin")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

type dirNode struct {
	files map[string]treeEntry
	dirs  map[string]*dirNode
}

func newDirNode() *dirNode {
	return &dirNode{files: map[string]treeEntry{}, dirs: map[string]*dirNode{}}
}

func (d *dirNode) insert(path string, e treeEntry) {
	parts := strings.Split(path, "/")
	for _, p := range parts[:len(parts)-1] {
		child := d.dirs[p]
		if child == nil {
			child = newDirNode()
			d.dirs[p] = child
		}
		d = child
	}
	d.files[parts[len(parts)-1]] = e
}

type treeLine struct {
	name  string
	entry treeEntry
	isDir bool
}

func writeTree(repo string, d *dirNode) (string, error) {
	var lines []treeLine
	for name, e := range d.files {
		lines = append(lines, treeLine{name: name, entry: e})
	}
	for name, child := range d.dirs {
		sha, err := writeTree(repo, child)
		if err != nil {
			return "", err
		}
		lines = append(lines, treeLine{name: name, entry: treeEntry{mode: "040000", typ: "tree", sha: sha}, isDir: true})
	}
	// Git tree order: byte order, with directory names compared as if they
	// have a trailing '/'.
	sort.Slice(lines, func(i, j int) bool {
		a, b := lines[i].name, lines[j].name
		if lines[i].isDir {
			a += "/"
		}
		if lines[j].isDir {
			b += "/"
		}
		return a < b
	})
	var buf bytes.Buffer
	for _, ln := range lines {
		fmt.Fprintf(&buf, "%s %s %s\t%s\n", ln.entry.mode, ln.entry.typ, ln.entry.sha, ln.name)
	}
	out, err := runGit(repo, buf.Bytes(), "mktree")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".wire-snapshot-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// hostFQDN resolves the canonical fully-qualified hostname for branch naming.
// It prefers the supplied hostname when it already contains a domain, otherwise
// tries DNS canonical-name/address lookups with a short timeout and falls back
// to the original hostname.
func hostFQDN(fallback string) string {
	name := strings.TrimSuffix(strings.TrimSpace(fallback), ".")
	if name == "" {
		name, _ = os.Hostname()
		name = strings.TrimSuffix(strings.TrimSpace(name), ".")
	}
	if name == "" {
		return ""
	}
	if strings.Contains(name, ".") {
		return name
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if cname, err := net.DefaultResolver.LookupCNAME(ctx, name); err == nil {
		cname = strings.TrimSuffix(strings.TrimSpace(cname), ".")
		if cname != "" && strings.Contains(cname, ".") {
			return cname
		}
	}
	if addrs, err := net.DefaultResolver.LookupHost(ctx, name); err == nil {
		for _, ip := range addrs {
			if names, err := net.DefaultResolver.LookupAddr(ctx, ip); err == nil {
				for _, n := range names {
					n = strings.TrimSuffix(strings.TrimSpace(n), ".")
					if n != "" && strings.Contains(n, ".") {
						return n
					}
				}
			}
		}
	}
	return name
}

// ValidateBranchName checks that branch is a valid Git branch name.
func ValidateBranchName(branch string) error {
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return fmt.Errorf("empty git branch name")
	}
	if _, err := runGit("", nil, "check-ref-format", "--branch", branch); err != nil {
		return fmt.Errorf("invalid git branch %q", branch)
	}
	return nil
}

func resolveWriteBranch(repo, requested string, g *model.Graph) (string, string, error) {
	current, curErr := gitTrim(repo, "symbolic-ref", "--quiet", "--short", "HEAD")
	requested = strings.TrimSpace(requested)
	if requested == "" {
		if curErr != nil || current == "" {
			return "", current, fmt.Errorf("cannot write snapshot: repository %s has a detached HEAD (check out a branch first)", repo)
		}
		return current, current, nil
	}
	branch := requested
	if strings.EqualFold(branch, "HOSTNAME") {
		branch = hostFQDN(g.Hostname)
		if branch == "" {
			return "", current, fmt.Errorf("cannot resolve HOSTNAME for git branch")
		}
	}
	if err := ValidateBranchName(branch); err != nil {
		return "", current, err
	}
	return branch, current, nil
}

// WriteSnapshot creates a new commit containing the graph's subsystem files in
// repo and advances the current branch. A missing/empty directory is
// initialised as a new Git repository on branch main. Non-bare repositories
// have the snapshot files and index synchronised so the working tree stays
// clean; bare repositories receive only Git objects and refs.
func WriteSnapshot(repo string, g *model.Graph, opts WriteOptions) (WriteResult, error) {
	if g == nil {
		return WriteResult{}, fmt.Errorf("nil graph")
	}
	absRepo := repo
	if st, err := os.Stat(repo); err != nil {
		if !os.IsNotExist(err) {
			return WriteResult{}, err
		}
		if err := os.MkdirAll(repo, 0o755); err != nil {
			return WriteResult{}, err
		}
		absRepo, _ = filepath.Abs(repo)
	} else if !st.IsDir() {
		return WriteResult{}, fmt.Errorf("%s is not a directory", repo)
	}
	if !isGitRepo(absRepo) {
		if err := initRepo(absRepo); err != nil {
			return WriteResult{}, err
		}
	}
	absRepo, err := filepath.Abs(absRepo)
	if err != nil {
		return WriteResult{}, err
	}
	branch, currentBranch, err := resolveWriteBranch(absRepo, opts.Branch, g)
	if err != nil {
		return WriteResult{}, err
	}
	parent := ""
	branchExisted := false
	if out, err := gitTrim(absRepo, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		parent = out
		branchExisted = true
	} else if branch != currentBranch {
		// New target branch: fork from current HEAD if the repo already has commits.
		if out, err := gitTrim(absRepo, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err == nil {
			parent = out
		}
	}
	bareOut, err := gitTrim(absRepo, "rev-parse", "--is-bare-repository")
	if err != nil {
		return WriteResult{}, err
	}
	bare := bareOut == "true"
	if !bare && parent != "" {
		if _, err := runGit(absRepo, nil, "diff", "--cached", "--quiet"); err != nil {
			return WriteResult{}, fmt.Errorf("repository %s has staged changes; commit or reset them before writing a snapshot", absRepo)
		}
	}
	entries := map[string]treeEntry{}
	var oldSnapshotPaths []string
	if parent != "" {
		out, err := runGit(absRepo, nil, "ls-tree", "-r", "-z", parent)
		if err != nil {
			return WriteResult{}, err
		}
		entries, oldSnapshotPaths, err = parseTreeEntries(out)
		if err != nil {
			return WriteResult{}, err
		}
	}
	manifest, files, err := EncodeWithOptions(g, EncodeOptions{ExcludeGroups: opts.ExcludeGroups})
	if err != nil {
		return WriteResult{}, err
	}
	extraCount := 0
	if len(opts.Extras) > 0 {
		_, extraFiles, err := extras.BuildFiles(opts.Extras, time.Now().UTC())
		if err != nil {
			return WriteResult{}, err
		}
		for path, data := range extraFiles {
			files[path] = data
		}
		extraCount = len(opts.Extras)
	}
	blobSHAs := make(map[string]string, len(files))
	for rel, data := range files {
		sha, err := hashBlob(absRepo, data)
		if err != nil {
			return WriteResult{}, err
		}
		blobSHAs[rel] = sha
		entries[rel] = treeEntry{mode: "100644", typ: "blob", sha: sha}
	}
	root := newDirNode()
	for path, e := range entries {
		root.insert(path, e)
	}
	treeSHA, err := writeTree(absRepo, root)
	if err != nil {
		return WriteResult{}, err
	}
	name, email := gitIdentity(absRepo)
	msg := strings.TrimSpace(opts.Message)
	if msg == "" {
		msg = defaultCommitMessage(g)
	}
	commitArgs := []string{"-c", "user.name=" + name, "-c", "user.email=" + email, "commit-tree", treeSHA}
	if parent != "" {
		commitArgs = append(commitArgs, "-p", parent)
	}
	out, err := runGit(absRepo, []byte(msg+"\n"), commitArgs...)
	if err != nil {
		return WriteResult{}, err
	}
	commit := strings.TrimSpace(string(out))
	if _, err := runGit(absRepo, nil, "update-ref", "refs/heads/"+branch, commit); err != nil {
		return WriteResult{}, err
	}

	// Synchronise non-bare working tree snapshot files and the index.
	if !bare {
		if branch != currentBranch {
			if branchExisted {
				// Switching to an existing branch: check out its new tip so
				// HEAD, index, unrelated tracked files and worktree agree.
				if _, err := runGit(absRepo, nil, "checkout", "-q", "-f", branch); err != nil {
					return WriteResult{}, err
				}
			} else {
				// New branch forked from the current worktree/HEAD: simply
				// point HEAD at it and update the snapshot files below.
				if _, err := runGit(absRepo, nil, "symbolic-ref", "HEAD", "refs/heads/"+branch); err != nil {
					return WriteResult{}, err
				}
			}
		}
		top, err := gitTrim(absRepo, "rev-parse", "--show-toplevel")
		if err != nil || top == "" {
			top = absRepo
		}
		// Remove snapshot files from the previous commit that no longer exist.
		for _, rel := range oldSnapshotPaths {
			if _, keep := files[rel]; keep {
				continue
			}
			_ = os.Remove(filepath.Join(top, filepath.FromSlash(rel)))
		}
		paths := make([]string, 0, len(files))
		for rel := range files {
			paths = append(paths, rel)
		}
		sort.Strings(paths)
		for _, rel := range paths {
			if err := writeFileAtomic(filepath.Join(top, filepath.FromSlash(rel)), files[rel]); err != nil {
				return WriteResult{}, err
			}
		}
		if _, err := runGit(absRepo, nil, "read-tree", commit); err != nil {
			return WriteResult{}, err
		}
	}
	return WriteResult{Repo: absRepo, Branch: branch, Commit: commit, Files: len(files), Extras: extraCount, Excluded: manifest.Excluded}, nil
}

func parseLogOutput(out []byte) []Commit {
	var commits []Commit
	for _, rec := range strings.Split(string(out), "\x1e") {
		rec = strings.TrimSpace(rec)
		if rec == "" {
			continue
		}
		f := strings.Split(rec, "\x1f")
		if len(f) < 6 {
			continue
		}
		c := Commit{Hash: f[0], Short: f[1], Author: f[2], Email: f[3], Subject: f[5]}
		if ts, err := time.Parse(time.RFC3339, f[4]); err == nil {
			c.Date = ts
		}
		commits = append(commits, c)
	}
	return commits
}

const logFormat = "--format=%H%x1f%h%x1f%an%x1f%ae%x1f%aI%x1f%s%x1e"

// ListBranches returns local branches with their tip commit metadata, newest
// commit first and then by branch name.
func ListBranches(repo string) ([]Branch, error) {
	absRepo, err := requireRepo(repo)
	if err != nil {
		return nil, err
	}
	out, err := runGit(absRepo, nil, "for-each-ref", "--format=%(refname:short)", "refs/heads")
	if err != nil {
		return nil, err
	}
	var branches []Branch
	for _, line := range strings.Split(string(out), "\n") {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}
		c, err := commitByHash(absRepo, "refs/heads/"+name)
		if err != nil {
			return nil, err
		}
		branches = append(branches, Branch{Name: name, Commit: c})
	}
	sort.SliceStable(branches, func(i, j int) bool {
		a, b := branches[i], branches[j]
		if !a.Commit.Date.Equal(b.Commit.Date) {
			return a.Commit.Date.After(b.Commit.Date)
		}
		return a.Name < b.Name
	})
	return branches, nil
}

// ListCommits returns the commits reachable from HEAD, newest first.
func ListCommits(repo string) ([]Commit, error) {
	absRepo, err := requireRepo(repo)
	if err != nil {
		return nil, err
	}
	out, err := runGit(absRepo, nil, "log", logFormat, "HEAD")
	if err != nil {
		// Distinguish an empty repository from other failures.
		if _, revErr := gitTrim(absRepo, "rev-parse", "--verify", "--quiet", "HEAD"); revErr != nil {
			return nil, fmt.Errorf("git repository %s has no commits", absRepo)
		}
		return nil, err
	}
	return parseLogOutput(out), nil
}

func commitByHash(repo, hash string) (Commit, error) {
	out, err := runGit(repo, nil, "log", "-1", logFormat, hash)
	if err != nil {
		return Commit{}, err
	}
	commits := parseLogOutput(out)
	if len(commits) == 0 {
		return Commit{}, fmt.Errorf("cannot read commit %s", hash)
	}
	return commits[0], nil
}

// Load reads the snapshot at rev (default HEAD) from repo and reconstructs the
// graph with ranks assigned.
func Load(repo, rev string) (*Loaded, error) {
	absRepo, err := requireRepo(repo)
	if err != nil {
		return nil, err
	}
	rev = strings.TrimSpace(rev)
	if rev == "" {
		rev = "HEAD"
	}
	if strings.HasPrefix(rev, "-") {
		return nil, fmt.Errorf("invalid git revision %q", rev)
	}
	hash, err := gitTrim(absRepo, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil || hash == "" {
		return nil, fmt.Errorf("unknown git revision %q in %s", rev, absRepo)
	}
	commit, err := commitByHash(absRepo, hash)
	if err != nil {
		return nil, err
	}
	mb, err := runGit(absRepo, nil, "show", hash+":"+ManifestFile)
	if err != nil {
		return nil, fmt.Errorf("commit %s is not a WIRE git snapshot (missing %s)", commit.Short, ManifestFile)
	}
	var manifest Manifest
	if err := json.Unmarshal(mb, &manifest); err != nil {
		return nil, fmt.Errorf("commit %s has an invalid %s: %w", commit.Short, ManifestFile, err)
	}
	if manifest.FormatVersion <= 0 || manifest.FormatVersion > model.FormatVersion {
		return nil, fmt.Errorf("commit %s uses unsupported WIRE snapshot format version %d", commit.Short, manifest.FormatVersion)
	}
	g := model.New()
	g.FormatVersion = manifest.FormatVersion
	g.Generator = manifest.Generator
	g.GeneratedAt = manifest.GeneratedAt
	g.Hostname = manifest.Hostname
	g.Kernel = manifest.Kernel
	g.OS = manifest.OS
	g.UID = manifest.UID
	g.IsRoot = manifest.IsRoot
	g.Warnings = append([]string(nil), manifest.Warnings...)
	g.Sources = append([]string(nil), manifest.Sources...)
	var edges []*model.Edge
	for _, info := range manifest.Subsystems {
		file := strings.TrimSpace(info.File)
		if file == "" || strings.HasPrefix(file, "/") || strings.Contains(file, "..") {
			return nil, fmt.Errorf("commit %s references invalid subsystem file %q", commit.Short, info.File)
		}
		b, err := runGit(absRepo, nil, "show", hash+":"+file)
		if err != nil {
			return nil, fmt.Errorf("commit %s is missing subsystem file %s", commit.Short, file)
		}
		var sub Subsystem
		if err := json.Unmarshal(b, &sub); err != nil {
			return nil, fmt.Errorf("commit %s has invalid subsystem file %s: %w", commit.Short, file, err)
		}
		for _, n := range sub.Nodes {
			if n == nil {
				continue
			}
			g.AddNode(n)
		}
		for _, e := range sub.Edges {
			if e == nil {
				continue
			}
			edges = append(edges, e)
		}
	}
	for _, e := range edges {
		g.AddEdge(e.From, e.To, e.Label, e.Class, e.Kind)
	}
	g.Finalize()
	layout.AssignRanks(g)

	loaded := &Loaded{Graph: g, Manifest: manifest, Commit: commit}
	if _, err := runGit(absRepo, nil, "cat-file", "-e", hash+":"+extras.ManifestFile); err == nil {
		eb, err := runGit(absRepo, nil, "show", hash+":"+extras.ManifestFile)
		if err != nil {
			return nil, fmt.Errorf("commit %s is missing %s: %w", commit.Short, extras.ManifestFile, err)
		}
		em, err := extras.ParseManifest(eb)
		if err != nil {
			return nil, fmt.Errorf("commit %s has an invalid %s: %w", commit.Short, extras.ManifestFile, err)
		}
		loaded.ExtrasManifest = em
		for _, entry := range em.Commands {
			if err := extras.ValidateFilePath(entry.File); err != nil {
				return nil, fmt.Errorf("commit %s extras entry %q: %w", commit.Short, entry.ID, err)
			}
			content, err := runGit(absRepo, nil, "show", hash+":"+entry.File)
			if err != nil {
				return nil, fmt.Errorf("commit %s is missing extras file %s: %w", commit.Short, entry.File, err)
			}
			loaded.Extras = append(loaded.Extras, extras.Data{Entry: entry, Content: string(content)})
		}
	}
	return loaded, nil
}
