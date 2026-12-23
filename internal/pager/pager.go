// Package pager pipes human-readable command output through an appropriate
// pager: Markdown uses glow when available, other output prefers $PAGER then
// less (with colour passthrough) or more. Explicit commands are also accepted.
package pager

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"wire/internal/extras"
)

// ResolveOptions controls pager selection. Zero values are useful in tests;
// Page fills in OS defaults for empty fields.
type ResolveOptions struct {
	Spec     string // --pager value: "", auto/true, always, false/never, glow, less, or a command
	Format   string // text, markdown, json, dot, mermaid
	TTY      bool   // stdout is a terminal
	Getenv   func(string) string
	LookPath func(string) (string, error)
}

// PageOptions controls Page.
type PageOptions struct {
	ResolveOptions
	Stdout io.Writer
	Stderr io.Writer
	Env    []string
}

func (o ResolveOptions) env(name string) string {
	if o.Getenv != nil {
		return o.Getenv(name)
	}
	return os.Getenv(name)
}

func (o ResolveOptions) look(name string) bool {
	if o.LookPath != nil {
		_, err := o.LookPath(name)
		return err == nil
	}
	_, err := exec.LookPath(name)
	return err == nil
}

func autoPager(format string, o ResolveOptions) string {
	if strings.EqualFold(strings.TrimSpace(format), "markdown") || strings.EqualFold(strings.TrimSpace(format), "md") {
		if o.look("glow") {
			return "glow -p -"
		}
	}
	if p := strings.TrimSpace(o.env("PAGER")); p != "" {
		return p
	}
	if o.look("less") {
		return "less -R"
	}
	if o.look("more") {
		return "more"
	}
	return ""
}

// Resolve returns the pager command to run and whether paging is enabled.
// Bare --pager (true/yes/on/auto) only pages when stdout is a TTY; "always"
// picks a pager even for non-TTY stdout; any other value is treated as an
// explicit pager command.
func Resolve(o ResolveOptions) (string, bool, error) {
	spec := strings.TrimSpace(o.Spec)
	lower := strings.ToLower(spec)
	switch lower {
	case "", "false", "no", "off", "never", "0":
		return "", false, nil
	case "true", "yes", "on", "auto", "1":
		if !o.TTY {
			return "", false, nil
		}
		cmd := autoPager(o.Format, o)
		return cmd, cmd != "", nil
	case "always":
		cmd := autoPager(o.Format, o)
		return cmd, cmd != "", nil
	case "glow":
		return "glow -p -", true, nil
	case "less":
		return "less -R", true, nil
	case "more":
		return "more", true, nil
	default:
		return spec, true, nil
	}
}

// Page writes data either directly to stdout (no pager selected) or through
// the resolved pager command. If format is empty/"auto", Markdown detection is
// applied so glow can be selected automatically for Markdown content.
func Page(data []byte, o PageOptions) error {
	out := o.Stdout
	if out == nil {
		out = os.Stdout
	}
	errOut := o.Stderr
	if errOut == nil {
		errOut = os.Stderr
	}
	format := strings.TrimSpace(o.Format)
	if format == "" || strings.EqualFold(format, "auto") {
		format = extras.DetectFormat(data)
	}
	ro := o.ResolveOptions
	ro.Format = format
	cmdStr, enabled, err := Resolve(ro)
	if err != nil {
		return err
	}
	if !enabled || cmdStr == "" {
		_, err := out.Write(data)
		return err
	}
	cmd := exec.Command("/bin/sh", "-c", cmdStr)
	cmd.Stdin = bytes.NewReader(data)
	cmd.Stdout = out
	cmd.Stderr = errOut
	if len(o.Env) > 0 {
		cmd.Env = o.Env
	} else {
		cmd.Env = os.Environ()
	}
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return fmt.Errorf("pager %q not found", cmdStr)
		}
		return fmt.Errorf("pager %q failed: %w", cmdStr, err)
	}
	return nil
}
