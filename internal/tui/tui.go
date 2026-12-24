package tui

// Options configures the terminal UI.
type Options struct {
	Root             string
	NoCommands       bool
	FlipModuleChain  bool
	TimeoutSeconds   int
	InitialNoAliases bool
	NoSettings       bool   // do not load or save persistent TUI preferences
	ResetSettings    bool   // delete saved preferences before starting
	GitRepo          string // load snapshots from this git history repository instead of live collection
	GitCommit        string // optional explicit commit/ref (empty = open commit picker on startup)
	Compare          bool   // with GitRepo: open the branch comparison picker on startup

	// Optional startup preference overrides (normally loaded from settings).
	InitialTab       int
	InitialFlow      string
	hasInitialTab    bool
	settingsPath     string
	saveSettings     bool
	restoredSettings bool
	firstUse         bool
}

// Run starts the terminal UI. It is implemented in model.go.
func Run(opts Options) error { return run(opts) }
