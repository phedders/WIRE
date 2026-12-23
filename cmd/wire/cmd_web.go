package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"flag"

	"wire/internal/gitstore"
	"wire/internal/model"
	"wire/internal/web"
)

// optionalPortFlag implements --web[=PORT]. Bare --web or --web=0 selects a
// random free port; --web=8080 binds that port on loopback.
type optionalPortFlag struct {
	set  bool
	port int
}

func (f *optionalPortFlag) String() string {
	if !f.set {
		return ""
	}
	return strconv.Itoa(f.port)
}

func (f *optionalPortFlag) IsBoolFlag() bool { return true }

func (f *optionalPortFlag) Set(s string) error {
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "", "true":
		f.set = true
		f.port = 0
		return nil
	case "false":
		f.set = false
		f.port = 0
		return nil
	}
	p, err := strconv.Atoi(s)
	if err != nil || p < 0 || p > 65535 {
		return fmt.Errorf("invalid port %q (want a number from 0 to 65535)", s)
	}
	f.set = true
	f.port = p
	return nil
}

// loadWebGraph loads a Git snapshot when gitRepo is set (with metadata for the
// web header) or collects the live system.
func loadWebGraph(gitRepo, gitCommit, root string, noCommands, flipModuleChain bool, timeoutSec int) (*model.Graph, *web.Snapshot, error) {
	if strings.TrimSpace(gitRepo) != "" {
		loaded, err := gitstore.Load(gitRepo, gitCommit)
		if err != nil {
			return nil, nil, err
		}
		snap := &web.Snapshot{
			Repo:    gitRepo,
			Commit:  loaded.Commit.Hash,
			Short:   loaded.Commit.Short,
			Subject: loaded.Commit.Subject,
			Author:  loaded.Commit.Author,
			Date:    loaded.Commit.Date,
		}
		return loaded.Graph, snap, nil
	}
	return collectGraph(root, noCommands, flipModuleChain, timeoutSec), nil, nil
}

func splitWebSections(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func startWebUI(g *model.Graph, snap *web.Snapshot, port int, noAliases bool, sections string, width int, flipModuleChain bool, label string) int {
	opts := web.Options{
		Graph:           g,
		Port:            port,
		NoAliases:       noAliases,
		Sections:        splitWebSections(sections),
		Width:           width,
		FlipModuleChain: flipModuleChain,
		Snapshot:        snap,
	}
	if err := web.Run(opts); err != nil {
		fmt.Fprintf(os.Stderr, "wire %s: %v\n", label, err)
		return 1
	}
	return 0
}

func cmdWeb(args []string) int {
	fs := flag.NewFlagSet("wire web", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: wire web [flags]\n\nServe the interactive web UI on 127.0.0.1 and open a local browser.\nA random port and unique one-time password are chosen unless --port is given.\n\nFlags:\n")
		fs.PrintDefaults()
	}
	port := fs.Int("port", 0, "TCP port on 127.0.0.1 (0 picks a random free port)")
	root := fs.String("root", "", "alternate filesystem root")
	noCommands := fs.Bool("no-commands", false, "do not run optional helper commands")
	flipModuleChain := fs.Bool("flip-module-chain", false, "reverse module links (default hardware -> driver -> logical; flipped logical -> driver -> hardware)")
	timeout := fs.Int("timeout", 4, "timeout in seconds for helper commands")
	noAliases := fs.Bool("no-aliases", false, "start with aliases hidden")
	sections := fs.String("sections", "", "comma-separated sections for the web text report")
	width := fs.Int("width", 110, "wrap width for the web text report")
	gitRepo := fs.String("git", "", "load snapshots from this git history repository instead of scanning the live system")
	gitCommit := fs.String("commit", "", "commit or ref to load with --git (default HEAD)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "wire web: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if *port < 0 || *port > 65535 {
		fmt.Fprintf(os.Stderr, "wire web: invalid port %d (want 0-65535)\n", *port)
		return 2
	}
	if *width <= 0 {
		*width = 110
	}
	g, snap, err := loadWebGraph(*gitRepo, *gitCommit, *root, *noCommands, *flipModuleChain, *timeout)
	if err != nil {
		fmt.Fprintln(os.Stderr, "wire web:", err)
		return 1
	}
	return startWebUI(g, snap, *port, *noAliases, *sections, *width, *flipModuleChain, "web")
}
