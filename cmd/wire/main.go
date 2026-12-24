// Command wire examines a Linux system and produces a flow map of devices,
// aliases and mappings as UTF-8 text, JSON, Graphviz DOT, Mermaid, a TUI, a
// native Wayland/X11 desktop window or a local browser UI.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"wire/internal/collect"
	"wire/internal/extras"
	"wire/internal/gitstore"
	"wire/internal/layout"
	"wire/internal/model"
	"wire/internal/pager"
	"wire/internal/render"
)

const usageText = `WIRE — Whole-system Inventory & Relationship Explorer
Device, alias & mapping flow map for Linux

USAGE
  wire [report] [flags]            UTF-8 flow map to stdout (default)
  wire export [flags] [DIR]        write text, JSON, DOT, Mermaid or Git snapshot files
  wire info [flags] <query>        inspect one object and its flows
  wire diff [flags] --git DIR <from> [<to>]
                                   compare two snapshot commits (text/json/dot/mermaid)
  wire tui [flags]                 interactive terminal UI
  wire gui [flags]                 native Wayland/X11 window
  wire web [flags]                 local browser UI (alias for wire --web)
  wire version
  wire help

REPORT / EXPORT FORMATS
  text      UTF-8 flow report with trees, tables and alias index (default)
  json      complete machine-readable snapshot (nodes, edges, attrs, summary)
  dot       Graphviz DOT digraph (rankdir=LR; dashed = alias/info edges)
  mermaid   Mermaid flowchart LR (solid = data, dotted = alias/info)
  git       commit snapshot.json + subsystems/<group>.json objects to a Git
            repository (history storage; see --git-dir)

COMMON FLAGS
  --format, -f FORMAT     text | json | dot | mermaid | git   (report; default text)
  --web[=PORT]            serve the interactive flow map on 127.0.0.1:PORT
                          and open a local browser; bare --web (or =0) picks a
                          random free port and prints a unique one-time password
                          to the terminal. Works with --git/--commit, --root,
                          --no-commands, --flip-module-chain, --no-aliases,
                          --sections and --width. Not with --output/--pager.
  --output, -o FILE       write output to FILE instead of stdout
  --pager[=MODE]          page stdout: bare/auto picks glow for Markdown, else
                          $PAGER/less -R/more (only on a terminal); also glow,
                          less, more, always, never, or a custom command
                          (e.g. --pager="less -RFX"); not with --output FILE
  --git-dir DIR           destination Git repo for --format git (or --output DIR;
                          default git_dir from ~/.config/wire/git.json)
  --git-branch BRANCH     branch to commit into (default current branch; use
                          HOSTNAME for the system FQDN)
  --extra-commands PATH   file or directory of command-list files to run and
                          save with the git commit (one shell command per line;
                          blank lines and # comments ignored; end a line with
                          ##name## to choose its output filename; overrides
                          config extra_commands)
  --extra-timeout SECONDS per-command timeout for --extra-commands (default 30)
  --git-exclude LIST      comma-separated subsystems to omit from --format git
                          snapshots (e.g. processes,services,naming); aliases such
                          as procs/svc/fs/hw are accepted
  --git DIR               load a snapshot from this Git history repo instead of
                          scanning the live system (works with report, export,
                          info, tui and gui; combine with --commit REF)
  --commit REF            with --git: commit/ref to load (default HEAD). In gui
                          and tui, omitting it opens the searchable commit picker.
  --color MODE            auto | always | never             (default auto)
  --no-aliases            hide alias index and alias lines in text reports
  --sections LIST         comma-separated text sections: boot,storage,network,
                          tty,audio,filesystems,dm,modules,packages,services,
                          processes,virtualization,sockets,openfiles,aliases
  --width N               wrap width for text reports (default 110)
  --root DIR              inspect an alternate filesystem root (testing)
  --no-commands           do not run optional helpers (pw-dump, pactl, ip, ...)
  --flip-module-chain     reverse module links (default physical hardware -> driver
                          module -> logical node; flipped: logical -> driver -> hardware)
  --timeout SECONDS       timeout for optional helper commands (default 4)

EXPORT FLAGS
  --dir DIR               output directory (default wire-export; git format
                          uses configured git_dir when available)
  --git-branch BRANCH     git format: branch to commit into (default current;
                          HOSTNAME = system FQDN)
  --prefix NAME           file prefix (default wire)
  --formats LIST          text,json,dot,mermaid,git (default all four; git must
                          be selected alone)

DIFF FLAGS
  --git DIR               history repository containing both commits (required)
  --format, -f FORMAT     text | json | dot | mermaid       (default text)
  --output, -o FILE       write output to FILE instead of stdout
  --color MODE            auto | always | never             (default auto)
  --pager[=MODE]          page stdout with glow/less/$PAGER (see COMMON FLAGS)
  FROM [TO]               commits/refs to compare; TO defaults to HEAD; FROM..TO accepted

WEB MODE
  wire --web starts the web UI on 127.0.0.1 with a random free port and a
  unique password printed to the terminal, and opens the default browser when
  a graphical session is available (set WIRE_NO_BROWSER=1 to skip, BROWSER to
  override). wire --web=8080 binds port 8080; wire web [--port N] is the same
  mode. The browser UI offers the flow map, search, group chips, All/Data/Info
  flow lens, Linked, isolation stops, spacing, an object inspector with
  upstream/downstream walks, the full text report and text/JSON/DOT/Mermaid
  exports. The server listens on loopback only and requires the password for
  every page and API request.

TUI / GUI
  See 'wire tui --help' and 'wire gui --help'.
  GUI: click any object; Upstream/Downstream (u/d) walk the graph; 'f' switches
  All/Data/Info. The inspector ISOLATION slider scales focus: Related (full
  relevant closure), Direct (direct links), Dependencies (upstream data
  dependency chain: backing devices, buses and modules; parent-mount links and
  aliases omitted), Only selected. 'i' toggles isolation Off <-> last stop.
  The 'Linked' selector (l) keeps the selected object and every object relevant
  to it visible even when group chips are off; while isolated it adds the full
  closure to the selected stop. Drag the footer Spacing slider (or use [ / ];
  \ resets) to tighten or spread the layout from 0.40x to 2.50x.
  Boot & BIOS: the Boot toolbar chip / TUI view (0) shows BIOS/System/Baseboard/
  Chassis, UEFI/Legacy boot mode, EFI boot entries, GRUB/systemd-boot entries
  and kernels. dmidecode is used for full SMBIOS details when available; run
  with sudo/root for serials, UUIDs and full BIOS tables (a notice is shown
  when access is limited).
  Driver priority: the toolbar HW->MOD / MOD->HW button (m, or the startup
  flag --flip-module-chain) flips module chains between hardware -> driver ->
  logical and logical -> driver -> hardware.
  Subsystem zoom: SYS button or 's' opens the /sys-modeled tree (/sys/bus,
  /sys/class, /sys/block, /sys/fs, /sys/firmware, /sys/module, /dev); arrow
  keys move/expand, Enter zooms the canvas into a branch, Esc or the pill exits.
  Services: the Svc chip / TUI Services tab (Tab) shows all systemd unit types
  (services, sockets, timers, targets, mounts, automounts, swaps, paths, slices,
  scopes, devices) with dependencies, triggers/activation links, mount-unit
  links and type-specific details (socket Listen/Accept options, timer
  calendars/elapsed, path conditions, runtime result/listen/state, process
  counts; off by default; --sections services in text reports).
  Processes: the Procs chip / TUI Procs tab (Tab) shows running processes from
  /proc as a PID parent -> child tree, with systemd service -> process links
  (off by default; --sections processes in text reports).
  Sockets: the Sock chip / TUI Sockets tab (Tab or v menu) shows TCP/UDP/raw/
  unix/netlink/packet sockets from /proc/net plus /proc/<pid>/fd ownership
  links to processes and systemd .socket unit activation links (off by default;
  --sections sockets in text reports).
  Open files: process, service, scope and container inspectors list their open
  file descriptors (regular files, directories, devices) with fd number, path,
  size, type and mount/filesystem/backing-device dependencies. Click a row in
  the GUI/Web info pane or TUI detail pane to select the FD node and explore
  its upstream mount → filesystem → device chain (FDs chip or TUI FDs tab;
  off by default; --sections openfiles in text reports).
  Virtualization: the Virt chip / TUI Virt tab (Tab or v menu) shows libvirt VMs
  and Docker, Podman, Incus, LXD/LXC containers with state, image/OS, resources,
  disks, interfaces, process links and host storage/network connections (off by
  default; --sections virtualization in text reports; uses optional helpers
  virsh, docker, podman, incus, lxc, lxc-ls, disabled by --no-commands).
  Search: multiple GUI matches open a results dropdown (arrows/wheel/Enter or
  click); TUI arrows move through filtered results. Right-click an object card
  for Select/Center/Walk/Isolate/Linked/Export view. GUI/TUI Export view (Shift+E
  or TUI E) writes wire-view.* for the visible scope.
  Preferences: GUI group chips, flow lens, base spacing, driver priority and
  window size plus TUI tab, alias visibility, flow lens and driver priority are
  saved on exit and restored next launch (--no-settings disables,
  --reset-settings starts fresh; snapshots skip).
  View selector: TUI v menu, GUI Views header button (v) and Web Views button
  (v) list every view/group with object counts; selecting one sets the group
  filters to that single view (or All), while group chips can still customize.
  Field filters: right-click an inspector attribute (or a TUI list row) to
  whitelist (show only field = value) or blacklist (hide field = value); F and
  the Filters button open the editor to toggle/remove/clear filters.
  TUI: the same flow walk with u/d/f, l linked selector, i isolation toggle,
  I isolation stops (Related/Direct/Deps/Only), / search, m live driver
  priority, s subsystem zoom tree, h git commit picker, mouse clicks/wheel and
  scrollable help.
  Logs: select a systemd service or socket and press J for its journal
  (journalctl) or S to scan syslog for relevant lines in a scrollable pager.
  The same J/S shortcuts work in the GUI (plus an inspector/modal pager) and
  in the web UI (inspector buttons, J/S keys, /api/logs).
  Git history: store snapshots from cron/systemd timers with
  'wire --format git --git-dir /path/to/repo'; explore them later with
  'wire --git /path/to/repo [--commit REF]' for reports and info, or
  'wire tui|gui --git /path/to/repo' to open the searchable commit picker
  (reopen it with h; a History header button appears in the GUI). Compare two
  commits with 'wire diff --git /path/to/repo FROM TO' (text, JSON, DOT or
  Mermaid).

FLOW DIRECTION
  upstream   ← where an object comes from: hardware, backing devices, lower
               interfaces, module dependencies, and names/aliases that refer to it
  downstream → what it provides or resolves to: filesystems, mounts, upper
               interfaces, addresses, consuming streams, and alias targets
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) > 0 {
		switch args[0] {
		case "help", "--help", "-h":
			fmt.Print(usageText)
			return 0
		case "version", "--version":
			fmt.Printf("wire %s (format %d)\n", model.Version, model.FormatVersion)
			return 0
		case "export":
			return cmdExport(args[1:])
		case "info", "show", "inspect":
			return cmdInfo(args[1:])
		case "diff", "compare":
			return cmdDiff(args[1:])
		case "tui":
			return cmdTUI(args[1:])
		case "gui", "window":
			return cmdGUI(args[1:])
		case "web":
			return cmdWeb(args[1:])
		case "report", "map":
			return cmdReport(args[1:])
		}
	}
	return cmdReport(args)
}

func collectGraph(root string, noCommands, flipModuleChain bool, timeoutSec int) *model.Graph {
	opts := collect.Options{Root: root, DisableCommands: noCommands, FlipModuleChain: flipModuleChain}
	if timeoutSec > 0 {
		opts.CommandTimeout = time.Duration(timeoutSec) * time.Second
	}
	g := collect.Collect(opts)
	layout.AssignRanks(g)
	return g
}

func autoColor(mode string) bool {
	switch strings.ToLower(mode) {
	case "always", "yes", "on", "true":
		return true
	case "never", "no", "off", "false":
		return false
	}
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	st, err := os.Stdout.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func normalizeFormat(f string) string {
	switch strings.ToLower(strings.TrimSpace(f)) {
	case "", "text", "txt", "tree", "report", "utf8", "utf-8":
		return "text"
	case "json":
		return "json"
	case "dot", "gv", "graphviz":
		return "dot"
	case "mermaid", "mmd", "md":
		return "mermaid"
	case "git":
		return "git"
	}
	return ""
}

// flagWasSet reports whether name appeared on the command line (even with an
// empty value), allowing --git-exclude "" to override configured exclusions.
func flagWasSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	return set
}

// resolveGitExclusions applies CLI > repository config > user config >
// built-in volatile defaults precedence. A missing config file is fine; a
// malformed config or unknown subsystem is returned as an error.
func resolveGitExclusions(repo, cliValue string, cliSet bool) ([]string, error) {
	if cliSet {
		return gitstore.ParseExcludeGroups(cliValue)
	}
	global, _, err := gitstore.LoadGlobalConfig()
	if err != nil {
		return nil, err
	}
	repoCfg, _, err := gitstore.LoadRepoConfig(repo)
	if err != nil {
		return nil, err
	}
	return gitstore.ResolveExclusions(global, repoCfg)
}

// expandConfigPath expands a leading ~ or ~/ in a config path.
func expandConfigPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if path == "~" {
				return home
			}
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

// configuredGitDir returns the optional global default history repository
// path (git_dir in ~/.config/wire/git.json), expanded for a leading ~.
func configuredGitDir() (string, error) {
	cfg, _, err := gitstore.LoadGlobalConfig()
	if err != nil {
		return "", err
	}
	return expandConfigPath(cfg.GitDir), nil
}

// resolveGitBranch applies CLI > repo config > global config for the branch to
// commit into. An empty result means use the repository's current branch.
func resolveGitBranch(repo, cliValue string, cliSet bool) (string, error) {
	if cliSet {
		branch := strings.TrimSpace(cliValue)
		if branch != "" && !strings.EqualFold(branch, "HOSTNAME") {
			if err := gitstore.ValidateBranchName(branch); err != nil {
				return "", err
			}
		}
		return branch, nil
	}
	global, _, err := gitstore.LoadGlobalConfig()
	if err != nil {
		return "", err
	}
	repoCfg, _, err := gitstore.LoadRepoConfig(repo)
	if err != nil {
		return "", err
	}
	cfg := gitstore.MergeConfig(global, repoCfg)
	branch := strings.TrimSpace(cfg.GitBranch)
	if branch != "" && !strings.EqualFold(branch, "HOSTNAME") {
		if err := gitstore.ValidateBranchName(branch); err != nil {
			return "", err
		}
	}
	return branch, nil
}

// resolveExtraCommands applies CLI > repo config > global config for extras.
// An explicit --extra-commands (including an empty value, which disables
// configured extras) overrides inline extra_commands from config; otherwise
// the merged config command array is executed.
func resolveExtraCommands(repo, cliPath string, cliSet bool, timeoutSeconds int) ([]extras.Data, error) {
	if cliSet {
		if strings.TrimSpace(cliPath) == "" {
			return nil, nil
		}
		return collectExtraCommands(cliPath, timeoutSeconds)
	}
	global, _, err := gitstore.LoadGlobalConfig()
	if err != nil {
		return nil, err
	}
	repoCfg, _, err := gitstore.LoadRepoConfig(repo)
	if err != nil {
		return nil, err
	}
	cfg := gitstore.MergeConfig(global, repoCfg)
	var cmds []extras.Command
	for i, raw := range cfg.ExtraCommands {
		cmd := strings.TrimSpace(raw)
		if cmd == "" || strings.HasPrefix(cmd, "#") {
			continue
		}
		cmds = append(cmds, extras.Command{Source: "git-config", Line: i + 1, Command: cmd})
	}
	if len(cmds) == 0 {
		return nil, nil
	}
	timeout := time.Duration(timeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = extras.DefaultTimeout
	}
	return extras.Run(cmds, timeout), nil
}

func gitWriteMessage(res gitstore.WriteResult) string {
	msg := fmt.Sprintf("wrote git snapshot %s to %s (branch %s, %d files", res.Commit, res.Repo, res.Branch, res.Files)
	if res.Extras > 0 {
		msg += fmt.Sprintf(", %d extra outputs", res.Extras)
	}
	if len(res.Excluded) > 0 {
		msg += ", excluding " + strings.Join(res.Excluded, ", ")
	}
	return msg + ")"
}

// optionalStringFlag implements a flag that may be given bare (--pager) or
// with an attached value (--pager=glow, --pager=never). Bare --pager sets
// "true", which pager.Resolve treats as auto mode.
type optionalStringFlag struct {
	value string
	set   bool
}

func (f *optionalStringFlag) String() string { return f.value }
func (f *optionalStringFlag) Set(s string) error {
	f.value = s
	f.set = true
	return nil
}
func (f *optionalStringFlag) IsBoolFlag() bool { return true }

func pagerRequested(f *optionalStringFlag) bool {
	if f == nil || !f.set {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(f.value)) {
	case "", "false", "no", "off", "never", "0":
		return false
	}
	return true
}

func stdoutIsTerminal() bool {
	st, err := os.Stdout.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// writeOutputPaged writes output directly to a file, or to stdout through the
// selected pager. Paging is bypassed when writing to a named file.
func writeOutputPaged(outPath string, data []byte, format, pagerSpec string) error {
	if outPath != "" && outPath != "-" {
		return writeOutput(outPath, data)
	}
	return pager.Page(data, pager.PageOptions{
		ResolveOptions: pager.ResolveOptions{
			Spec: pagerSpec, Format: format, TTY: stdoutIsTerminal(),
		},
	})
}

// collectExtraCommands loads a command-list file/directory and runs all
// commands with timeoutSeconds per command. Returns nil when path is empty.
func collectExtraCommands(path string, timeoutSeconds int) ([]extras.Data, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	cmds, err := extras.LoadCommands(path)
	if err != nil {
		return nil, fmt.Errorf("extra commands: %w", err)
	}
	timeout := time.Duration(timeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = extras.DefaultTimeout
	}
	return extras.Run(cmds, timeout), nil
}

// loadGraph loads a historical snapshot from a Git repository when gitRepo is
// set, otherwise collects the live system.
func loadGraph(gitRepo, gitCommit, root string, noCommands, flipModuleChain bool, timeoutSec int) (*model.Graph, error) {
	if strings.TrimSpace(gitRepo) != "" {
		loaded, err := gitstore.Load(gitRepo, gitCommit)
		if err != nil {
			return nil, err
		}
		return loaded.Graph, nil
	}
	return collectGraph(root, noCommands, flipModuleChain, timeoutSec), nil
}

func renderFormat(g *model.Graph, format string, textOpt render.TextOptions) ([]byte, error) {
	switch normalizeFormat(format) {
	case "text":
		return []byte(render.Text(g, textOpt)), nil
	case "json":
		return render.JSON(g)
	case "dot":
		return []byte(render.DOT(g)), nil
	case "mermaid":
		return []byte(render.Mermaid(g)), nil
	}
	return nil, fmt.Errorf("unknown format %q (want text, json, dot, mermaid or git)", format)
}

func writeOutput(outPath string, data []byte) error {
	if outPath == "" || outPath == "-" {
		_, err := os.Stdout.Write(data)
		return err
	}
	if dir := filepath.Dir(outPath); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(outPath, data, 0o644)
}

func cmdReport(args []string) int {
	fs := flag.NewFlagSet("wire report", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprintf(os.Stderr, "Usage: wire [report] [flags]\n\nFlags:\n"); fs.PrintDefaults() }
	format := fs.String("format", "text", "output format: text, json, dot, mermaid, git")
	fs.StringVar(format, "f", "text", "output format (shorthand)")
	outPath := fs.String("output", "", "write output to file (default stdout)")
	fs.StringVar(outPath, "o", "", "write output to file (shorthand)")
	pagerOpt := &optionalStringFlag{}
	fs.Var(pagerOpt, "pager", "page stdout with glow/less/$PAGER: --pager[=auto|glow|less|more|always|never|COMMAND]")
	webOpt := &optionalPortFlag{}
	fs.Var(webOpt, "web", "serve the web UI on 127.0.0.1:PORT and open a browser (bare --web picks a random port)")
	gitDir := fs.String("git-dir", "", "destination git repository for --format git (or use --output; default git_dir from config)")
	gitBranch := fs.String("git-branch", "", "branch to commit into for --format git (default current branch; HOSTNAME uses the system FQDN)")
	extraCommands := fs.String("extra-commands", "", "file or directory of shell command lists to run and save with --format git (overrides config extra_commands)")
	extraTimeout := fs.Int("extra-timeout", 30, "per-command timeout in seconds for --extra-commands")
	gitExclude := fs.String("git-exclude", "", "comma-separated subsystems to omit from --format git snapshots (overrides config/defaults; e.g. processes,services)")
	gitRepo := fs.String("git", "", "load a snapshot from this git history repository instead of scanning the live system")
	gitCommit := fs.String("commit", "", "commit or ref to load with --git (default HEAD)")
	colorMode := fs.String("color", "auto", "colorize output: auto, always, never")
	noAliases := fs.Bool("no-aliases", false, "hide alias index and alias lines in text output")
	sections := fs.String("sections", "", "comma-separated text sections to show")
	width := fs.Int("width", 110, "wrap width for text output")
	root := fs.String("root", "", "alternate filesystem root")
	noCommands := fs.Bool("no-commands", false, "do not run optional helper commands")
	flipModuleChain := fs.Bool("flip-module-chain", false, "reverse module links (default hardware -> driver -> logical; flipped logical -> driver -> hardware)")
	timeout := fs.Int("timeout", 4, "timeout in seconds for helper commands")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "wire: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	gitExcludeSet := flagWasSet(fs, "git-exclude")
	gitBranchSet := flagWasSet(fs, "git-branch")
	extraCommandsSet := flagWasSet(fs, "extra-commands")
	f := normalizeFormat(*format)
	if f == "" {
		fmt.Fprintf(os.Stderr, "wire: unknown format %q (want text, json, dot, mermaid or git)\n", *format)
		return 2
	}
	if webOpt.set {
		if f != "text" {
			fmt.Fprintf(os.Stderr, "wire: --web cannot be combined with --format %q (want text)\n", *format)
			return 2
		}
		if strings.TrimSpace(*outPath) != "" {
			fmt.Fprintln(os.Stderr, "wire: --web is not used with --output")
			return 2
		}
		if pagerRequested(pagerOpt) {
			fmt.Fprintln(os.Stderr, "wire: --web is not used with --pager")
			return 2
		}
		if strings.TrimSpace(*extraCommands) != "" {
			fmt.Fprintln(os.Stderr, "wire: --extra-commands is only used with --format git")
			return 2
		}
		if strings.TrimSpace(*gitExclude) != "" {
			fmt.Fprintln(os.Stderr, "wire: --git-exclude is only used with --format git")
			return 2
		}
		if strings.TrimSpace(*gitDir) != "" {
			fmt.Fprintln(os.Stderr, "wire: --git-dir is only used with --format git")
			return 2
		}
		if strings.TrimSpace(*gitBranch) != "" {
			fmt.Fprintln(os.Stderr, "wire: --git-branch is only used with --format git")
			return 2
		}
		g, snap, err := loadWebGraph(*gitRepo, *gitCommit, *root, *noCommands, *flipModuleChain, *timeout)
		if err != nil {
			fmt.Fprintln(os.Stderr, "wire:", err)
			return 1
		}
		return startWebUI(g, snap, webOpt.port, *noAliases, *sections, *width, *flipModuleChain, "")
	}
	if f == "git" {
		if pagerRequested(pagerOpt) {
			fmt.Fprintln(os.Stderr, "wire: --pager is not used with --format git")
			return 2
		}
		dest := *gitDir
		if dest == "" && *outPath != "" {
			dest = *outPath
		}
		if dest == "" {
			cfgDir, err := configuredGitDir()
			if err != nil {
				fmt.Fprintln(os.Stderr, "wire:", err)
				return 2
			}
			dest = cfgDir
		}
		if dest == "" || dest == "-" {
			fmt.Fprintln(os.Stderr, "wire: git format requires --git-dir DIR, --output DIR or git_dir in ~/.config/wire/git.json")
			return 2
		}
		g, err := loadGraph(*gitRepo, *gitCommit, *root, *noCommands, *flipModuleChain, *timeout)
		if err != nil {
			fmt.Fprintln(os.Stderr, "wire:", err)
			return 1
		}
		excludeGroups, err := resolveGitExclusions(dest, *gitExclude, gitExcludeSet)
		if err != nil {
			fmt.Fprintln(os.Stderr, "wire:", err)
			return 2
		}
		branch, err := resolveGitBranch(dest, *gitBranch, gitBranchSet)
		if err != nil {
			fmt.Fprintln(os.Stderr, "wire:", err)
			return 2
		}
		extraData, err := resolveExtraCommands(dest, *extraCommands, extraCommandsSet, *extraTimeout)
		if err != nil {
			fmt.Fprintln(os.Stderr, "wire:", err)
			return 1
		}
		res, err := gitstore.WriteSnapshot(dest, g, gitstore.WriteOptions{Extras: extraData, ExcludeGroups: excludeGroups, Branch: branch})
		if err != nil {
			fmt.Fprintln(os.Stderr, "wire:", err)
			return 1
		}
		fmt.Println(gitWriteMessage(res))
		return 0
	}
	if strings.TrimSpace(*extraCommands) != "" {
		fmt.Fprintln(os.Stderr, "wire: --extra-commands is only used with --format git")
		return 2
	}
	if strings.TrimSpace(*gitExclude) != "" {
		fmt.Fprintln(os.Stderr, "wire: --git-exclude is only used with --format git")
		return 2
	}
	if strings.TrimSpace(*gitBranch) != "" {
		fmt.Fprintln(os.Stderr, "wire: --git-branch is only used with --format git")
		return 2
	}
	g, err := loadGraph(*gitRepo, *gitCommit, *root, *noCommands, *flipModuleChain, *timeout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "wire:", err)
		return 1
	}
	textOpt := render.TextOptions{
		Color:       autoColor(*colorMode) && f == "text",
		Width:       *width,
		ShowAliases: !*noAliases,
	}
	if *sections != "" {
		for _, s := range strings.Split(*sections, ",") {
			if s = strings.TrimSpace(s); s != "" {
				textOpt.Sections = append(textOpt.Sections, s)
			}
		}
	}
	data, err := renderFormat(g, f, textOpt)
	if err != nil {
		fmt.Fprintln(os.Stderr, "wire:", err)
		return 1
	}
	if err := writeOutputPaged(*outPath, data, f, pagerOpt.value); err != nil {
		fmt.Fprintln(os.Stderr, "wire:", err)
		return 1
	}
	return 0
}

func cmdExport(args []string) int {
	fs := flag.NewFlagSet("wire export", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: wire export [flags] [DIR]\n\nFlags:\n")
		fs.PrintDefaults()
	}
	dir := fs.String("dir", "wire-export", "output directory (git format defaults to configured git_dir when set)")
	gitBranch := fs.String("git-branch", "", "branch to commit into for git format (default current branch; HOSTNAME uses system FQDN)")
	prefix := fs.String("prefix", "wire", "output filename prefix")
	formats := fs.String("formats", "text,json,dot,mermaid", "comma-separated formats to export (text,json,dot,mermaid,git)")
	extraCommands := fs.String("extra-commands", "", "file or directory of shell command lists to run and save with the git format (overrides config extra_commands)")
	extraTimeout := fs.Int("extra-timeout", 30, "per-command timeout in seconds for --extra-commands")
	gitExclude := fs.String("git-exclude", "", "comma-separated subsystems to omit from git snapshots (overrides config/defaults; e.g. processes,services)")
	gitRepo := fs.String("git", "", "load a snapshot from this git history repository instead of scanning the live system")
	gitCommit := fs.String("commit", "", "commit or ref to load with --git (default HEAD)")
	colorMode := fs.String("color", "never", "colorize text export: auto, always, never")
	noAliases := fs.Bool("no-aliases", false, "hide alias index and alias lines in text export")
	width := fs.Int("width", 110, "wrap width for text export")
	root := fs.String("root", "", "alternate filesystem root")
	noCommands := fs.Bool("no-commands", false, "do not run optional helper commands")
	flipModuleChain := fs.Bool("flip-module-chain", false, "reverse module links (default hardware -> driver -> logical; flipped logical -> driver -> hardware)")
	timeout := fs.Int("timeout", 4, "timeout in seconds for helper commands")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	outDir := *dir
	dirExplicit := flagWasSet(fs, "dir")
	if fs.NArg() > 0 {
		outDir = fs.Arg(0)
		dirExplicit = true
	}
	if fs.NArg() > 1 {
		fmt.Fprintln(os.Stderr, "wire export: too many arguments")
		return 2
	}
	gitExcludeSet := flagWasSet(fs, "git-exclude")
	gitBranchSet := flagWasSet(fs, "git-branch")
	extraCommandsSet := flagWasSet(fs, "extra-commands")
	want := map[string]bool{}
	for _, f := range strings.Split(*formats, ",") {
		f = normalizeFormat(f)
		if f == "" {
			fmt.Fprintf(os.Stderr, "wire export: unknown format in %q\n", *formats)
			return 2
		}
		want[f] = true
	}
	g, err := loadGraph(*gitRepo, *gitCommit, *root, *noCommands, *flipModuleChain, *timeout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "wire export:", err)
		return 1
	}
	if want["git"] {
		if len(want) != 1 {
			fmt.Fprintln(os.Stderr, "wire export: git format must be exported alone")
			return 2
		}
		if !dirExplicit {
			cfgDir, err := configuredGitDir()
			if err != nil {
				fmt.Fprintln(os.Stderr, "wire export:", err)
				return 2
			}
			if cfgDir != "" {
				outDir = cfgDir
			}
		}
		excludeGroups, err := resolveGitExclusions(outDir, *gitExclude, gitExcludeSet)
		if err != nil {
			fmt.Fprintln(os.Stderr, "wire export:", err)
			return 2
		}
		branch, err := resolveGitBranch(outDir, *gitBranch, gitBranchSet)
		if err != nil {
			fmt.Fprintln(os.Stderr, "wire export:", err)
			return 2
		}
		extraData, err := resolveExtraCommands(outDir, *extraCommands, extraCommandsSet, *extraTimeout)
		if err != nil {
			fmt.Fprintln(os.Stderr, "wire export:", err)
			return 1
		}
		res, err := gitstore.WriteSnapshot(outDir, g, gitstore.WriteOptions{Extras: extraData, ExcludeGroups: excludeGroups, Branch: branch})
		if err != nil {
			fmt.Fprintln(os.Stderr, "wire export:", err)
			return 1
		}
		fmt.Println(gitWriteMessage(res))
		return 0
	}
	if strings.TrimSpace(*extraCommands) != "" {
		fmt.Fprintln(os.Stderr, "wire export: --extra-commands is only used with the git format")
		return 2
	}
	if strings.TrimSpace(*gitExclude) != "" {
		fmt.Fprintln(os.Stderr, "wire export: --git-exclude is only used with the git format")
		return 2
	}
	if strings.TrimSpace(*gitBranch) != "" {
		fmt.Fprintln(os.Stderr, "wire export: --git-branch is only used with the git format")
		return 2
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "wire export:", err)
		return 1
	}
	textOpt := render.TextOptions{Color: autoColor(*colorMode), Width: *width, ShowAliases: !*noAliases}
	exts := map[string]string{"text": ".txt", "json": ".json", "dot": ".dot", "mermaid": ".mmd"}
	order := []string{"text", "json", "dot", "mermaid"}
	for _, f := range order {
		if !want[f] {
			continue
		}
		data, err := renderFormat(g, f, textOpt)
		if err != nil {
			fmt.Fprintln(os.Stderr, "wire export:", err)
			return 1
		}
		path := filepath.Join(outDir, *prefix+exts[f])
		if err := os.WriteFile(path, data, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "wire export:", err)
			return 1
		}
		abs, _ := filepath.Abs(path)
		fmt.Printf("wrote %s (%d bytes)\n", abs, len(data))
	}
	return 0
}

type infoOutput struct {
	Node       *model.Node    `json:"node"`
	Upstream   []infoNeighbor `json:"upstream"`
	Downstream []infoNeighbor `json:"downstream"`
	Warnings   []string       `json:"warnings,omitempty"`
}

type infoNeighbor struct {
	Node *model.Node `json:"node"`
	Edge *model.Edge `json:"edge"`
}

func cmdInfo(args []string) int {
	fs := flag.NewFlagSet("wire info", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: wire info [flags] <id | name | uuid | path | ip | mountpoint | search>\n\nFlags:\n")
		fs.PrintDefaults()
	}
	format := fs.String("format", "text", "text or json")
	fs.StringVar(format, "f", "text", "text or json (shorthand)")
	pagerOpt := &optionalStringFlag{}
	fs.Var(pagerOpt, "pager", "page stdout with glow/less/$PAGER: --pager[=auto|glow|less|more|always|never|COMMAND]")
	gitRepo := fs.String("git", "", "load a snapshot from this git history repository instead of scanning the live system")
	gitCommit := fs.String("commit", "", "commit or ref to load with --git (default HEAD)")
	colorMode := fs.String("color", "auto", "colorize text output: auto, always, never")
	root := fs.String("root", "", "alternate filesystem root")
	noCommands := fs.Bool("no-commands", false, "do not run optional helper commands")
	flipModuleChain := fs.Bool("flip-module-chain", false, "reverse module links (default hardware -> driver -> logical; flipped logical -> driver -> hardware)")
	timeout := fs.Int("timeout", 4, "timeout in seconds for helper commands")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "wire info: a query is required")
		return 2
	}
	q := strings.Join(fs.Args(), " ")
	g, err := loadGraph(*gitRepo, *gitCommit, *root, *noCommands, *flipModuleChain, *timeout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "wire info:", err)
		return 1
	}
	matches := matchNodes(g, q)
	if len(matches) == 0 {
		fmt.Fprintf(os.Stderr, "wire info: no object matches %q\n", q)
		return 1
	}
	if len(matches) > 1 {
		// If there is an exact match, use it; otherwise list candidates.
		var exact []*model.Node
		for _, n := range matches {
			if strings.EqualFold(n.ID, q) || strings.EqualFold(n.Label, q) || strings.EqualFold(n.Attrs["dev"], q) || strings.EqualFold(n.Title, q) {
				exact = append(exact, n)
			}
		}
		if len(exact) == 1 {
			matches = exact
		} else {
			fmt.Fprintf(os.Stderr, "%d objects match %q:\n", len(matches), q)
			for i, n := range matches {
				if i >= 30 {
					fmt.Fprintf(os.Stderr, "  … and %d more\n", len(matches)-i)
					break
				}
				fmt.Fprintf(os.Stderr, "  %-8s %-46s %s\n", n.Kind, n.ID, n.Label)
			}
			fmt.Fprintln(os.Stderr, "Use a more specific query (an exact id, /dev path, UUID, IP or mountpoint).")
			return 3
		}
	}
	n := matches[0]
	if strings.EqualFold(*format, "json") {
		up := g.Upstream(n.ID, model.FlowAll)
		down := g.Downstream(n.ID, model.FlowAll)
		out := infoOutput{Node: n}
		for _, x := range up {
			out.Upstream = append(out.Upstream, infoNeighbor{x.Node, x.Edge})
		}
		for _, x := range down {
			out.Downstream = append(out.Downstream, infoNeighbor{x.Node, x.Edge})
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		b = append(b, '\n')
		if err := writeOutputPaged("", b, "json", pagerOpt.value); err != nil {
			fmt.Fprintln(os.Stderr, "wire info:", err)
			return 1
		}
		return 0
	}
	data := []byte(render.Detail(g, n, autoColor(*colorMode)))
	if err := writeOutputPaged("", data, "text", pagerOpt.value); err != nil {
		fmt.Fprintln(os.Stderr, "wire info:", err)
		return 1
	}
	return 0
}

// matchNodes finds nodes by exact ID, label, dev path or attribute, then falls
// back to a general search.
func matchNodes(g *model.Graph, q string) []*model.Node {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil
	}
	ql := strings.ToLower(q)
	var exact []*model.Node
	var partial []*model.Node
	for _, n := range g.Nodes {
		dev := strings.ToLower(n.Attrs["dev"])
		if strings.ToLower(n.ID) == ql || strings.ToLower(n.Label) == ql || dev == ql || "/dev/"+ql == dev ||
			strings.ToLower(n.Attrs["kernel"]) == ql || strings.ToLower(n.Attrs["dm_name"]) == ql ||
			strings.ToLower(n.Attrs["title"]) == ql || strings.ToLower(n.Title) == ql || strings.ToLower(n.Attrs["mountpoint"]) == ql ||
			strings.ToLower(n.Attrs["uuid"]) == ql || strings.ToLower(n.Attrs["partuuid"]) == ql ||
			strings.ToLower(n.Attrs["pv_uuid"]) == ql || strings.ToLower(n.Attrs["address"]) == ql ||
			strings.ToLower(n.Attrs["mac"]) == ql {
			exact = append(exact, n)
			continue
		}
		for _, k := range []string{"uuid", "partuuid", "address", "mac", "mountpoints", "pv_uuid", "dm_uuid"} {
			if v := n.Attrs[k]; v != "" && (strings.EqualFold(v, q) || strings.Contains(strings.ToLower(v), ql)) {
				partial = append(partial, n)
				break
			}
		}
	}
	if len(exact) > 0 {
		return exact
	}
	if len(partial) > 0 {
		return partial
	}
	return g.Search(q)
}
