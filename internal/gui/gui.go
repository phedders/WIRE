package gui

// Options configures the desktop UI.
type Options struct {
	Root             string
	NoCommands       bool
	TimeoutSeconds   int
	Backend          string // auto, wayland, x11
	Width, Height    int
	InitialNoAliases bool
	SnapshotPath     string
}

// Run starts the desktop UI.
func Run(opts Options) error { return run(opts) }
