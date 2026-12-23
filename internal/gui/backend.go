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
	copts := collect.Options{Root: opts.Root, DisableCommands: opts.NoCommands}
	if opts.TimeoutSeconds > 0 {
		copts.CommandTimeout = time.Duration(opts.TimeoutSeconds) * time.Second
	}
	g := collect.Collect(copts)
	layout.AssignRanks(g)
	guiDebug("collected %d nodes, %d edges in %s", len(g.Nodes), len(g.Edges), time.Since(start).Round(time.Millisecond))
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
	// Isolate and Linked are independent selectors and can be combined: both
	// on isolates the full relevant closure.
	if os.Getenv("WIRE_SNAPSHOT_ISOLATE") == "1" {
		u.toggleIsolate()
		img = u.Render()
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
		}
		img = u.Render()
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
