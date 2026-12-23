package main

import (
	"flag"
	"fmt"
	"os"

	"wire/internal/tui"
)

func cmdTUI(args []string) int {
	fs := flag.NewFlagSet("wire tui", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprintf(os.Stderr, "Usage: wire tui [flags]\n\nFlags:\n"); fs.PrintDefaults() }
	root := fs.String("root", "", "alternate filesystem root")
	noCommands := fs.Bool("no-commands", false, "do not run optional helper commands")
	timeout := fs.Int("timeout", 4, "timeout in seconds for helper commands")
	noAliases := fs.Bool("no-aliases", false, "start with aliases hidden")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if err := tui.Run(tui.Options{Root: *root, NoCommands: *noCommands, TimeoutSeconds: *timeout, InitialNoAliases: *noAliases}); err != nil {
		fmt.Fprintln(os.Stderr, "wire tui:", err)
		return 1
	}
	return 0
}
