package gui

import (
	"fmt"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"wire/internal/collect"
	"wire/internal/extras"
	"wire/internal/gitstore"
	"wire/internal/layout"
	"wire/internal/model"
)

var debugLog = log.New(os.Stderr, "[wire gui] ", log.LstdFlags|log.Lmicroseconds)

func guiDebug(format string, args ...any) {
	if os.Getenv("WIRE_DEBUG") == "1" {
		debugLog.Printf(format, args...)
	}
}

func run(opts Options) error {
	start := time.Now()
	// Restore GUI preferences for interactive windows (never for snapshots).
	opts = applyGUISettings(opts)
	var g *model.Graph
	if strings.TrimSpace(opts.GitRepo) != "" {
		commits, err := gitstore.ListCommits(opts.GitRepo)
		if err != nil {
			return err
		}
		rev := strings.TrimSpace(opts.GitCommit)
		if rev == "" {
			if len(commits) == 0 {
				return fmt.Errorf("git repository %s has no snapshots", opts.GitRepo)
			}
			rev = commits[0].Hash
		}
		loaded, err := gitstore.Load(opts.GitRepo, rev)
		if err != nil {
			return err
		}
		g = loaded.Graph
		layout.AssignRanks(g)
		opts.gitCommits = commits
		opts.gitCurrentCommit = loaded.Commit.Hash
		opts.extrasData = append([]extras.Data(nil), loaded.Extras...)
		guiDebug("loaded git snapshot %s (%d nodes, %d edges) in %s", loaded.Commit.Short, len(g.Nodes), len(g.Edges), time.Since(start).Round(time.Millisecond))
	} else {
		copts := collect.Options{Root: opts.Root, DisableCommands: opts.NoCommands, FlipModuleChain: opts.FlipModuleChain}
		if opts.TimeoutSeconds > 0 {
			copts.CommandTimeout = time.Duration(opts.TimeoutSeconds) * time.Second
		}
		g = collect.Collect(copts)
		layout.AssignRanks(g)
		guiDebug("collected %d nodes, %d edges in %s", len(g.Nodes), len(g.Edges), time.Since(start).Round(time.Millisecond))
	}
	if opts.SnapshotPath != "" {
		return runSnapshot(g, opts)
	}
	switch strings.ToLower(opts.Backend) {
	case "wayland", "wl":
		return runWayland(g, opts)
	case "x11", "x":
		return runX11(g, opts)
	case "", "auto":
		var wlErr error
		if os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("WAYLAND_SOCKET") != "" {
			wlErr = runWayland(g, opts)
			if wlErr == nil {
				return nil
			}
			guiDebug("Wayland backend failed: %v", wlErr)
		}
		if os.Getenv("DISPLAY") != "" {
			xErr := runX11(g, opts)
			if xErr == nil {
				return nil
			}
			if wlErr != nil {
				return fmt.Errorf("Wayland failed (%v); X11 failed (%v)", wlErr, xErr)
			}
			return xErr
		}
		if wlErr != nil {
			return wlErr
		}
		return fmt.Errorf("no display found: set WAYLAND_DISPLAY (Wayland) or DISPLAY (X11)")
	default:
		return fmt.Errorf("unknown backend %q (want auto, wayland or x11)", opts.Backend)
	}
}

func runSnapshot(g *model.Graph, opts Options) error {
	u, err := NewUI(g, opts)
	if err != nil {
		return err
	}
	if v := os.Getenv("WIRE_SNAPSHOT_SCALE"); v == "2" {
		u.scale = 2
	}
	img := u.Render()
	// Optionally apply snapshot-only state actions (e.g. select an object or
	// set an overlay) supplied through environment variables.
	if sel := os.Getenv("WIRE_SNAPSHOT_SELECT"); sel != "" && g.Node(sel) != nil {
		u.selectNode(sel, false, true)
		img = u.Render()
	}
	// Isolation slider / legacy Isolate toggle. WIRE_SNAPSHOT_ISOLATE=1 keeps
	// its old meaning (Direct links); WIRE_SNAPSHOT_ISOLATION selects any stop
	// by name or number (off, related, direct, deps, only).
	if os.Getenv("WIRE_SNAPSHOT_ISOLATE") == "1" {
		u.setIsolation(isolationDirect)
		img = u.Render()
	}
	if v := os.Getenv("WIRE_SNAPSHOT_ISOLATION"); v != "" {
		if level, ok := parseIsolationSpec(v); ok {
			u.setIsolation(level)
			img = u.Render()
		}
	}
	if os.Getenv("WIRE_SNAPSHOT_LINKED") == "1" {
		u.toggleLinked()
		img = u.Render()
	}
	if ov := os.Getenv("WIRE_SNAPSHOT_OVERLAY"); ov != "" {
		switch ov {
		case "help":
			u.helpOpen = true
		case "upstream":
			u.openChooser("up")
		case "downstream":
			u.openChooser("down")
		case "systems", "sys", "subsystems":
			u.openSysMenu()
		case "history", "commits":
			u.openHistory()
		case "diff", "snapshot-diff":
			fromRev := os.Getenv("WIRE_SNAPSHOT_DIFF_FROM")
			toRev := os.Getenv("WIRE_SNAPSHOT_DIFF_TO")
			if fromRev == "" {
				fromRev = "HEAD~1"
			}
			if toRev == "" {
				toRev = "HEAD"
			}
			u.openDiff(fromRev, toRev)
		case "extras", "data", "commands":
			u.openExtras()
			if v := os.Getenv("WIRE_SNAPSHOT_EXTRA_INDEX"); v != "" {
				var idx int
				if _, err := fmt.Sscanf(v, "%d", &idx); err == nil {
					u.selectExtra(idx)
				}
			}
			if f := os.Getenv("WIRE_SNAPSHOT_EXTRA_FORMAT"); f != "" {
				u.setExtrasFormat(f)
			}
		}
		img = u.Render()
	}
	// Optional subsystem zoom for documentation/tests: a /sys-style path or
	// subsystem ID (e.g. "/sys/class/sound").
	if sub := os.Getenv("WIRE_SNAPSHOT_SUBSYSTEM"); sub != "" {
		if u.zoomToSubsystemPath(sub) {
			img = u.Render()
		}
	}
	// Optional search query for screenshots/docs: focuses the search field and
	// opens the multi-match dropdown when more than one object matches.
	if q := os.Getenv("WIRE_SNAPSHOT_SEARCH"); q != "" {
		u.search = q
		u.updateSearchMatches()
		u.searchFocused = true
		if v := os.Getenv("WIRE_SNAPSHOT_SEARCH_INDEX"); v != "" {
			var idx int
			if _, err := fmt.Sscanf(v, "%d", &idx); err == nil {
				u.setSearchSel(idx)
			}
		}
		if u.searchDropdownVisible() {
			u.status = u.searchDropdownStatus()
		}
		img = u.Render()
	}
	// Optional right-click context menu screenshot for a node ID.
	if id := os.Getenv("WIRE_SNAPSHOT_CONTEXT"); id != "" {
		if n := g.Node(id); n != nil {
			if r, ok := u.nodeRect(n); ok {
				u.openContextMenu(id, r.X+r.W-6, r.Y+r.H/2)
				img = u.Render()
			}
		}
	}
	// Optional pointer hover for tooltip screenshots: "x,y" in logical pixels.
	if hv := os.Getenv("WIRE_SNAPSHOT_HOVER"); hv != "" {
		var x, y float64
		if _, err := fmt.Sscanf(hv, "%f,%f", &x, &y); err == nil {
			u.HandleEvent(Event{Type: EvMotion, X: x, Y: y})
			img = u.Render()
		}
	}
	if err := os.MkdirAll(filepath.Dir(opts.SnapshotPath), 0o755); err != nil {
		return err
	}
	f, err := os.Create(opts.SnapshotPath)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		return err
	}
	fmt.Printf("wrote GUI snapshot %s (%dx%d px)\n", opts.SnapshotPath, img.Bounds().Dx(), img.Bounds().Dy())
	return nil
}
