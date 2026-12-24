package collect

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"wire/internal/model"
)

// Options controls a collection run.
type Options struct {
	// Root is an optional alternate filesystem root (mainly for tests).
	Root string
	// CommandTimeout limits optional helper commands (pw-dump, pactl, ...).
	CommandTimeout time.Duration
	// DisableCommands prevents invoking optional userspace helpers.
	DisableCommands bool
	// FlipModuleChain reverses module-provides edges. The default puts driver
	// modules between physical hardware and logical nodes (hardware -> driver
	// -> logical); flipping gives logical -> driver -> hardware.
	FlipModuleChain bool
}

type collector struct {
	g        *model.Graph
	root     string
	opts     Options
	udev     map[string]map[string]string // "b8:0" -> properties
	udevSyms map[string][]string          // "b8:0" -> symlink names
	modules  map[string]bool
	modInfos map[string]*modInfo
	// block bookkeeping
	blockByDev map[string]*blockInfo // "8:0" -> info
	blockBySys map[string]*blockInfo // "sda" -> info
	fsNodes    map[string]*fsInfo
	blockFS    map[string]string
	mountsByID map[string]*mountInfo
	// hardware bookkeeping
	pciNodes map[string]bool
	usbNodes map[string]bool
	// net bookkeeping
	netByIndex map[int]*netInfo
	// tty bookkeeping
	ttyByDev map[string]string // "4:64" -> node id
	// audio bookkeeping
	alsaCards map[string]string // card number -> node id
	// chardev bookkeeping
	charNodes map[string]string // "10:200" -> node id
	// aliases already added (avoid duplicates)
	aliasSeen map[string]bool
	// cached /proc/<pid>/fd scans shared by socket ownership + open files
	procFDs map[string][]procFDInfo
	// root device major:minor for /dev/root alias
	rootDev string
}

func newCollector(opts Options) *collector {
	root := opts.Root
	if root == "" {
		root = "/"
	}
	root = filepath.Clean(root)
	if opts.CommandTimeout <= 0 {
		opts.CommandTimeout = 4 * time.Second
	}
	return &collector{
		g:          model.New(),
		root:       root,
		opts:       opts,
		udev:       map[string]map[string]string{},
		udevSyms:   map[string][]string{},
		modules:    map[string]bool{},
		modInfos:   map[string]*modInfo{},
		blockByDev: map[string]*blockInfo{},
		blockBySys: map[string]*blockInfo{},
		fsNodes:    map[string]*fsInfo{},
		blockFS:    map[string]string{},
		mountsByID: map[string]*mountInfo{},
		pciNodes:   map[string]bool{},
		usbNodes:   map[string]bool{},
		netByIndex: map[int]*netInfo{},
		ttyByDev:   map[string]string{},
		alsaCards:  map[string]string{},
		charNodes:  map[string]string{},
		aliasSeen:  map[string]bool{},
		procFDs:    map[string][]procFDInfo{},
	}
}

// Collect examines the system and returns a finalized graph.
func Collect(opts Options) *model.Graph {
	c := newCollector(opts)
	c.run()
	return c.g
}

func (c *collector) run() {
	g := c.g
	g.Hostname, _ = os.Hostname()
	g.Kernel = c.read("proc/sys/kernel/osrelease")
	g.UID = os.Getuid()
	g.IsRoot = g.UID == 0
	g.OS = c.osName()
	g.Source("/sys")
	g.Source("/proc")
	g.Source("/dev")
	if c.exists("run/udev/data") {
		g.Source("/run/udev/data (udev database)")
	}
	if !g.IsRoot {
		g.Warn("Running without root: some kernel data is hidden (for example /proc/tty/driver/serial, raw block superblocks, OVSDB and other processes' namespaces).")
	}

	// Order matters: later collectors enrich and connect nodes created earlier.
	c.collectModules()
	c.collectHardware()
	c.collectBlock()
	c.collectFilesystems()
	c.collectDMI()
	c.collectBoot()
	c.collectNetwork()
	c.collectTTY()
	c.collectAudio()
	c.collectSystemd()
	c.collectPackages()
	c.collectProcesses()
	c.collectSockets()
	c.collectOpenFiles()
	c.collectVirtualization()
	c.collectDevAndSysfs()
	c.linkNVMeNamespaces()
	c.linkModules()
	c.finalize()
}

func (c *collector) finalize() {
	// Make sure every node has a title and subtitle.
	for _, n := range c.g.Nodes {
		if n.Title == "" {
			n.Title = n.Label
		}
		if n.Attrs == nil {
			n.Attrs = map[string]string{}
		}
	}
	c.g.Finalize()
}

func (c *collector) osName() string {
	b := c.readRaw("etc/os-release")
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			return strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), `"`)
		}
	}
	return ""
}

// ---- filesystem helpers rooted at c.root ----

func (c *collector) p(rel string) string {
	rel = strings.TrimPrefix(rel, "/")
	if c.root == "/" {
		return "/" + rel
	}
	return filepath.Join(c.root, rel)
}

func (c *collector) read(rel string) string {
	b, err := os.ReadFile(c.p(rel))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func (c *collector) readRaw(rel string) []byte {
	b, _ := os.ReadFile(c.p(rel))
	return b
}

func (c *collector) exists(rel string) bool {
	_, err := os.Stat(c.p(rel))
	return err == nil
}

func (c *collector) isDir(rel string) bool {
	st, err := os.Stat(c.p(rel))
	return err == nil && st.IsDir()
}

func (c *collector) readlink(rel string) string {
	s, err := os.Readlink(c.p(rel))
	if err != nil {
		return ""
	}
	return s
}

// real resolves symlinks and returns a path relative to the root, with a
// leading slash (e.g. "/sys/devices/pci0000:00/..."). It returns "" on failure.
func (c *collector) real(rel string) string {
	p := c.p(rel)
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		return ""
	}
	if c.root != "/" {
		if r == c.root {
			return "/"
		}
		if strings.HasPrefix(r, c.root+string(filepath.Separator)) {
			r = strings.TrimPrefix(r, c.root)
		}
	}
	return r
}

// sysReal resolves a /sys path and returns it relative to /sys (no leading slash).
func (c *collector) sysReal(rel string) string {
	r := c.real("sys/" + strings.TrimPrefix(rel, "/"))
	return strings.TrimPrefix(r, "/sys/")
}

// glob returns sorted paths relative to the root.
func (c *collector) glob(rel string) []string {
	matches, _ := filepath.Glob(c.p(rel))
	sort.Strings(matches)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if c.root != "/" {
			if r, err := filepath.Rel(c.root, m); err == nil {
				out = append(out, filepath.ToSlash(r))
				continue
			}
		}
		out = append(out, strings.TrimPrefix(m, "/"))
	}
	return out
}

func (c *collector) dirs(rel string) []string {
	var out []string
	entries, err := os.ReadDir(c.p(rel))
	if err != nil {
		return nil
	}
	for _, e := range entries {
		// sysfs class entries are often symlinks to directories, so follow
		// the link instead of trusting DirEntry.IsDir.
		if st, err := os.Stat(filepath.Join(c.p(rel), e.Name())); err == nil && st.IsDir() {
			out = append(out, strings.TrimPrefix(rel, "/")+"/"+e.Name())
		}
	}
	sort.Strings(out)
	return out
}

func (c *collector) entries(rel string) []string {
	entries, err := os.ReadDir(c.p(rel))
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

func (c *collector) readKV(rel string) map[string]string {
	out := map[string]string{}
	b := c.readRaw(rel)
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexByte(line, '='); i > 0 {
			out[line[:i]] = line[i+1:]
		}
	}
	return out
}

func (c *collector) readLines(rel string) []string {
	b := c.readRaw(rel)
	if len(b) == 0 {
		return nil
	}
	var out []string
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		out = append(out, sc.Text())
	}
	return out
}

func (c *collector) readInt(rel string) int64 {
	v, _ := strconv.ParseInt(strings.TrimSpace(c.read(rel)), 0, 64)
	return v
}

// lookHelper finds an optional helper command. Non-root users often have
// /usr/sbin and /sbin missing from PATH (dmidecode, ovs-vsctl, ...), so fall
// back to the usual administrative binary directories.
func lookHelper(name string) (string, error) {
	if path, err := exec.LookPath(name); err == nil {
		return path, nil
	}
	for _, dir := range []string{"/usr/sbin", "/sbin", "/usr/local/sbin", "/usr/bin", "/bin"} {
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", exec.ErrNotFound
}

// runCmd runs an optional helper command with a timeout. It returns stdout and
// an error. Commands are only run for the live root.
func (c *collector) runCmd(name string, args ...string) ([]byte, error) {
	out, err, _ := c.runCmdMode(false, name, args...)
	return out, err
}

// runCmdCombined is like runCmd but captures stdout+stderr (for tools such as
// dmidecode whose permission diagnostics are written to stderr).
func (c *collector) runCmdCombined(name string, args ...string) ([]byte, error) {
	out, err, _ := c.runCmdMode(true, name, args...)
	return out, err
}

func (c *collector) runCmdMode(combined bool, name string, args ...string) ([]byte, error, bool) {
	if c.opts.DisableCommands || c.root != "/" {
		return nil, fmt.Errorf("commands disabled"), true
	}
	path, err := lookHelper(name)
	if err != nil {
		return nil, err, false
	}
	ctxTimeout := c.opts.CommandTimeout
	cmd := exec.Command(path, args...)
	cmd.Env = os.Environ()
	done := make(chan struct{})
	var out []byte
	var runErr error
	go func() {
		if combined {
			out, runErr = cmd.CombinedOutput()
		} else {
			out, runErr = cmd.Output()
		}
		close(done)
	}()
	select {
	case <-done:
		return out, runErr, false
	case <-time.After(ctxTimeout):
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		return nil, fmt.Errorf("%s timed out after %s", name, ctxTimeout), false
	}
}

func (c *collector) haveCmd(name string) bool {
	if c.opts.DisableCommands || c.root != "/" {
		return false
	}
	_, err := lookHelper(name)
	return err == nil
}

// ---- formatting helpers ----

func humanSize(n uint64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}
	div, exp := uint64(unit), 0
	for v := n / unit; v >= unit && exp < 5; v /= unit {
		div *= unit
		exp++
	}
	val := float64(n) / float64(div)
	units := "KMGTPE"
	if exp == 0 {
		return fmt.Sprintf("%.0f%s", val, string(units[0]))
	}
	if val >= 100 {
		return fmt.Sprintf("%.0f%s", val, string(units[exp]))
	}
	if val >= 10 {
		return fmt.Sprintf("%.1f%s", val, string(units[exp]))
	}
	return fmt.Sprintf("%.2f%s", val, string(units[exp]))
}

func shortID(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 1 {
		return s[:n]
	}
	return s[:n-1] + "…"
}

func shortUUID(s string) string {
	if len(s) > 13 && strings.Count(s, "-") >= 4 {
		return s[:8] + "…"
	}
	return s
}

func sanitizeID(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, " ", "_")
	return s
}

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func jsonUnmarshal(b []byte, v any) error {
	return json.Unmarshal(b, v)
}

// splitDev splits "8:0" into major/minor.
func splitDev(dev string) (int, int, bool) {
	a, b, ok := strings.Cut(strings.TrimSpace(dev), ":")
	if !ok {
		return 0, 0, false
	}
	maj, e1 := strconv.Atoi(a)
	min, e2 := strconv.Atoi(b)
	if e1 != nil || e2 != nil {
		return 0, 0, false
	}
	return maj, min, true
}

func devString(maj, min int) string { return fmt.Sprintf("%d:%d", maj, min) }

// addAliasNode creates an informational alias node pointing at targetID.
// key is a unique alias key (usually the /dev path without the leading slash).
func (c *collector) addAliasNode(key, label, title, category, targetID, detail string) *model.Node {
	if key == "" || targetID == "" || c.g.Node(targetID) == nil {
		return nil
	}
	if c.aliasSeen[key] {
		return c.g.Node("alias:" + key)
	}
	c.aliasSeen[key] = true
	id := "alias:" + key
	if label == "" {
		label = key
	}
	if title == "" {
		title = key
	}
	n := c.g.Alias(id, label, title, category, targetID, detail)
	if n != nil {
		n.Attrs["target"] = targetID
	}
	return n
}

// addDevAlias adds an alias for a /dev path (e.g. "/dev/disk/by-id/foo").
func (c *collector) addDevAlias(devPath, targetID, detail string) *model.Node {
	devPath = strings.TrimPrefix(devPath, "/")
	key := devPath
	label := strings.TrimPrefix(devPath, "dev/")
	cat := label
	if i := strings.LastIndex(label, "/"); i >= 0 {
		cat = label[:i]
	}
	// Keep the category short for deep paths.
	parts := strings.Split(cat, "/")
	if len(parts) > 2 {
		cat = parts[0] + "/" + parts[1]
	}
	// The /dev/char/<major>:<minor> and /dev/block/<major>:<minor> symlinks are
	// numeric lookup indexes to device nodes rather than descriptive names.
	// Label them explicitly so they are not mistaken for the device itself.
	switch {
	case strings.HasPrefix(devPath, "dev/char/"):
		cat = "char index symlink"
	case strings.HasPrefix(devPath, "dev/block/"):
		cat = "block index symlink"
	}
	return c.addAliasNode(key, label, "/"+devPath, cat, targetID, detail)
}
