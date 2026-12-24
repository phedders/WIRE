package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"wire/internal/gui"
)

func cmdGUI(args []string) int {
	fs := flag.NewFlagSet("wire gui", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprintf(os.Stderr, "Usage: wire gui [flags]\n\nFlags:\n"); fs.PrintDefaults() }
	root := fs.String("root", "", "alternate filesystem root")
	noCommands := fs.Bool("no-commands", false, "do not run optional helper commands")
	flipModuleChain := fs.Bool("flip-module-chain", false, "reverse module links (default hardware -> driver -> logical; flipped logical -> driver -> hardware)")
	timeout := fs.Int("timeout", 4, "timeout in seconds for helper commands")
	backend := fs.String("backend", "auto", "display backend: auto, wayland, x11")
	width := fs.Int("width", 1440, "initial window width in logical pixels")
	height := fs.Int("height", 900, "initial window height in logical pixels")
	noAliases := fs.Bool("no-aliases", false, "start with aliases hidden")
	noSettings := fs.Bool("no-settings", false, "do not load or save persistent GUI preferences")
	resetSettings := fs.Bool("reset-settings", false, "delete saved GUI preferences before starting")
	snapshot := fs.String("snapshot", "", "render a PNG snapshot and exit instead of opening a window (debug)")
	gitRepo := fs.String("git", "", "load snapshots from this git history repository instead of scanning the live system")
	gitCommit := fs.String("commit", "", "commit or ref to load with --git (default: open the commit picker)")
	compare := fs.Bool("compare", false, "with --git: open the branch comparison picker on startup")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	widthSet, heightSet := false, false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "width":
			widthSet = true
		case "height":
			heightSet = true
		}
	})
	if *compare && strings.TrimSpace(*gitRepo) == "" {
		fmt.Fprintln(os.Stderr, "wire gui: --compare requires --git DIR")
		return 2
	}
	if err := gui.Run(gui.Options{Root: *root, NoCommands: *noCommands, FlipModuleChain: *flipModuleChain, TimeoutSeconds: *timeout, Backend: *backend, Width: *width, Height: *height, WidthSet: widthSet, HeightSet: heightSet, InitialNoAliases: *noAliases, SnapshotPath: *snapshot, NoSettings: *noSettings, ResetSettings: *resetSettings, GitRepo: *gitRepo, GitCommit: *gitCommit, Compare: *compare}); err != nil {
		fmt.Fprintln(os.Stderr, "wire gui:", err)
		return 1
	}
	return 0
}
