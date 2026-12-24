package gui

import (
	"wire/internal/extras"
	"wire/internal/gitstore"
)

// Options configures the desktop UI.
type Options struct {
	Root             string
	NoCommands       bool
	FlipModuleChain  bool
	TimeoutSeconds   int
	Backend          string // auto, wayland, x11
	Width, Height    int
	InitialNoAliases bool
	SnapshotPath     string
	NoSettings       bool   // do not load or save GUI preferences
	ResetSettings    bool   // delete saved preferences before starting
	WidthSet         bool   // user explicitly passed --width (overrides saved size)
	HeightSet        bool   // user explicitly passed --height (overrides saved size)
	GitRepo          string // load snapshots from this git history repository instead of live collection
	GitCommit        string // optional explicit commit/ref (empty = open commit picker on startup)
	Compare          bool   // with GitRepo: open the branch comparison picker on startup

	// Optional startup preference overrides (normally loaded from settings).
	InitialFlow      string
	InitialGroups    map[string]bool
	InitialSpacing   float64
	settingsPath     string
	saveSettings     bool
	restoredSettings bool
	firstUse         bool

	// Loaded git history metadata (set by run/newGUIInput; empty for live runs).
	gitCommits       []gitstore.Commit
	gitCurrentCommit string
	extrasData       []extras.Data
}

// Run starts the desktop UI.
func Run(opts Options) error { return run(opts) }
