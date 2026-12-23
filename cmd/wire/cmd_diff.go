package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"wire/internal/diff"
	"wire/internal/gitstore"
	"wire/internal/render"
)

func diffSnapshotMeta(l *gitstore.Loaded) diff.Snapshot {
	s := diff.Snapshot{
		Commit:    l.Commit.Hash,
		Short:     l.Commit.Short,
		Subject:   l.Commit.Subject,
		Author:    l.Commit.Author,
		Hostname:  l.Graph.Hostname,
		Kernel:    l.Graph.Kernel,
		OS:        l.Graph.OS,
		Generator: l.Graph.Generator,
		Nodes:     len(l.Graph.Nodes),
		Edges:     len(l.Graph.Edges),
	}
	if !l.Commit.Date.IsZero() {
		s.Date = l.Commit.Date.Format(time.RFC3339)
	}
	if !l.Graph.GeneratedAt.IsZero() {
		s.GeneratedAt = l.Graph.GeneratedAt.Format(time.RFC3339)
	}
	return s
}

func cmdDiff(args []string) int {
	fs := flag.NewFlagSet("wire diff", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: wire diff --git DIR [flags] <from> [<to>]\n\nFlags:\n")
		fs.PrintDefaults()
	}
	gitRepo := fs.String("git", "", "git history repository containing both snapshot commits (required)")
	format := fs.String("format", "text", "output format: text, json, dot, mermaid")
	fs.StringVar(format, "f", "text", "output format (shorthand)")
	outPath := fs.String("output", "", "write output to file (default stdout)")
	fs.StringVar(outPath, "o", "", "write output to file (shorthand)")
	pagerOpt := &optionalStringFlag{}
	fs.Var(pagerOpt, "pager", "page stdout with glow/less/$PAGER: --pager[=auto|glow|less|more|always|never|COMMAND]")
	colorMode := fs.String("color", "auto", "colorize text output: auto, always, never")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if strings.TrimSpace(*gitRepo) == "" {
		fmt.Fprintln(os.Stderr, "wire diff: --git DIR is required")
		return 2
	}
	if fs.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "wire diff: specify <from> [<to>] (or <from>..<to>)")
		return 2
	}
	if fs.NArg() > 2 {
		fmt.Fprintln(os.Stderr, "wire diff: too many arguments")
		return 2
	}
	var fromRev, toRev string
	if fs.NArg() == 1 {
		arg := fs.Arg(0)
		if a, b, ok := strings.Cut(arg, "..."); ok {
			fromRev, toRev = a, b
		} else if a, b, ok := strings.Cut(arg, ".."); ok {
			fromRev, toRev = a, b
		} else {
			fromRev, toRev = arg, "HEAD"
		}
	} else {
		fromRev, toRev = fs.Arg(0), fs.Arg(1)
	}
	fromRev, toRev = strings.TrimSpace(fromRev), strings.TrimSpace(toRev)
	if fromRev == "" || toRev == "" {
		fmt.Fprintln(os.Stderr, "wire diff: both sides of the range must be non-empty")
		return 2
	}
	f := normalizeFormat(*format)
	if f == "" || f == "git" {
		fmt.Fprintf(os.Stderr, "wire diff: unknown format %q (want text, json, dot or mermaid)\n", *format)
		return 2
	}
	fromLoaded, err := gitstore.Load(*gitRepo, fromRev)
	if err != nil {
		fmt.Fprintln(os.Stderr, "wire diff:", err)
		return 1
	}
	toLoaded, err := gitstore.Load(*gitRepo, toRev)
	if err != nil {
		fmt.Fprintln(os.Stderr, "wire diff:", err)
		return 1
	}
	rep := diff.Compare(diffSnapshotMeta(fromLoaded), diffSnapshotMeta(toLoaded), fromLoaded.Graph, toLoaded.Graph)

	var data []byte
	switch f {
	case "text":
		data = []byte(render.DiffText(rep, render.TextOptions{Color: autoColor(*colorMode), Width: 110}))
	case "json":
		data, err = render.DiffJSON(rep)
	case "dot":
		data = []byte(render.DiffDOT(rep))
	case "mermaid":
		data = []byte(render.DiffMermaid(rep))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "wire diff:", err)
		return 1
	}
	if err := writeOutputPaged(*outPath, data, f, pagerOpt.value); err != nil {
		fmt.Fprintln(os.Stderr, "wire diff:", err)
		return 1
	}
	return 0
}
