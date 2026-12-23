package tui

// Options configures the terminal UI.
type Options struct {
	Root             string
	NoCommands       bool
	FlipModuleChain  bool
	TimeoutSeconds   int
	InitialNoAliases bool
	NoSettings       bool // do not load or save persistent TUI preferences
	ResetSettings    bool // delete saved preferences before starting

	// Optional startup preference overrides (normally loaded from settings).
	InitialTab       int
	InitialFlow      string
	hasInitialTab    bool
	settingsPath     string
	saveSettings     bool
	restoredSettings bool
}

// Run starts the terminal UI. It is implemented in model.go.
func Run(opts Options) error { return run(opts) }
