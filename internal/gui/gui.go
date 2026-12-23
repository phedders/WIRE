package gui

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
	NoSettings       bool // do not load or save GUI preferences
	ResetSettings    bool // delete saved preferences before starting
	WidthSet         bool // user explicitly passed --width (overrides saved size)
	HeightSet        bool // user explicitly passed --height (overrides saved size)

	// Optional startup preference overrides (normally loaded from settings).
	InitialFlow      string
	InitialGroups    map[string]bool
	InitialSpacing   float64
	settingsPath     string
	saveSettings     bool
	restoredSettings bool
}

// Run starts the desktop UI.
func Run(opts Options) error { return run(opts) }
