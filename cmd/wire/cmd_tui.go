package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"wire/internal/tui"
)

func cmdTUI(args []string) int {
	fs := flag.NewFlagSet("wire tui", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprintf(os.Stderr, "Usage: wire tui [flags]\n\nFlags:\n"); fs.PrintDefaults() }
	root := fs.String("root", "", "alternate filesystem root")
	noCommands := fs.Bool("no-commands", false, "do not run optional helper commands")
	flipModuleChain := fs.Bool("flip-module-chain", false, "reverse module links (default hardware -> driver -> logical; flipped logical -> driver -> hardware)")
	timeout := fs.Int("timeout", 4, "timeout in seconds for helper commands")
	noAliases := fs.Bool("no-aliases", false, "start with aliases hidden")
	noSettings := fs.Bool("no-settings", false, "do not load or save persistent TUI preferences")
	resetSettings := fs.Bool("reset-settings", false, "delete saved TUI preferences before starting")
	gitRepo := fs.String("git", "", "load snapshots from this git history repository instead of scanning the live system")
	gitCommit := fs.String("commit", "", "commit or ref to load with --git (default: open the commit picker)")
	compare := fs.Bool("compare", false, "with --git: open the branch comparison picker on startup")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if *compare && strings.TrimSpace(*gitRepo) == "" {
		fmt.Fprintln(os.Stderr, "wire tui: --compare requires --git DIR")
		return 2
	}
	if err := tui.Run(tui.Options{Root: *root, NoCommands: *noCommands, FlipModuleChain: *flipModuleChain, TimeoutSeconds: *timeout, InitialNoAliases: *noAliases, NoSettings: *noSettings, ResetSettings: *resetSettings, GitRepo: *gitRepo, GitCommit: *gitCommit, Compare: *compare}); err != nil {
		fmt.Fprintln(os.Stderr, "wire tui:", err)
		return 1
	}
	return 0
}
