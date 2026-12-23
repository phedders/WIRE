package main

import (
	"flag"
	"fmt"
	"os"

	"wire/internal/gui"
)

func cmdGUI(args []string) int {
	fs := flag.NewFlagSet("wire gui", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprintf(os.Stderr, "Usage: wire gui [flags]\n\nFlags:\n"); fs.PrintDefaults() }
	root := fs.String("root", "", "alternate filesystem root")
	noCommands := fs.Bool("no-commands", false, "do not run optional helper commands")
	timeout := fs.Int("timeout", 4, "timeout in seconds for helper commands")
	backend := fs.String("backend", "auto", "display backend: auto, wayland, x11")
	width := fs.Int("width", 1440, "initial window width in logical pixels")
	height := fs.Int("height", 900, "initial window height in logical pixels")
	noAliases := fs.Bool("no-aliases", false, "start with aliases hidden")
	snapshot := fs.String("snapshot", "", "render a PNG snapshot and exit instead of opening a window (debug)")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if err := gui.Run(gui.Options{Root: *root, NoCommands: *noCommands, TimeoutSeconds: *timeout, Backend: *backend, Width: *width, Height: *height, InitialNoAliases: *noAliases, SnapshotPath: *snapshot}); err != nil {
		fmt.Fprintln(os.Stderr, "wire gui:", err)
		return 1
	}
	return 0
}
