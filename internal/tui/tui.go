package tui

// Options configures the terminal UI.
type Options struct {
	Root             string
	NoCommands       bool
	TimeoutSeconds   int
	InitialNoAliases bool
}

// Run starts the terminal UI. It is implemented in model.go.
func Run(opts Options) error { return run(opts) }
