package main

import (
	"flag"
	"strings"
	"testing"
)

func TestOptionalPortFlag(t *testing.T) {
	parse := func(args ...string) (optionalPortFlag, error) {
		var f optionalPortFlag
		fs := flag.NewFlagSet("test", flag.ContinueOnError)
		fs.Var(&f, "web", "web")
		err := fs.Parse(args)
		return f, err
	}

	f, err := parse("--web")
	if err != nil || !f.set || f.port != 0 {
		t.Fatalf("--web -> set=%v port=%d err=%v", f.set, f.port, err)
	}
	f, err = parse("--web=8080")
	if err != nil || !f.set || f.port != 8080 {
		t.Fatalf("--web=8080 -> set=%v port=%d err=%v", f.set, f.port, err)
	}
	f, err = parse("--web=0")
	if err != nil || !f.set || f.port != 0 {
		t.Fatalf("--web=0 -> set=%v port=%d err=%v", f.set, f.port, err)
	}
	f, err = parse("--web=false")
	if err != nil || f.set || f.port != 0 {
		t.Fatalf("--web=false -> set=%v port=%d err=%v", f.set, f.port, err)
	}
	if _, err := parse("--web=abc"); err == nil {
		t.Error("--web=abc should fail")
	}
	if _, err := parse("--web=70000"); err == nil {
		t.Error("--web=70000 should fail")
	}
	if _, err := parse("--web=-1"); err == nil {
		t.Error("--web=-1 should fail")
	}
	if !strings.Contains((&optionalPortFlag{set: true, port: 9123}).String(), "9123") {
		t.Error("String should include the port")
	}
}

func TestWebUsageMentionsFlagAndCommand(t *testing.T) {
	for _, want := range []string{"wire web [flags]", "--web[=PORT]", "WEB MODE", "unique password", "WIRE_NO_BROWSER"} {
		if !strings.Contains(usageText, want) {
			t.Errorf("usageText missing %q", want)
		}
	}
	if got := run([]string{"web", "--help"}); got != 0 {
		t.Errorf("wire web --help exit = %d, want 0", got)
	}
}

func TestReportWebFlagValidation(t *testing.T) {
	cases := [][]string{
		{"--web", "--output", "out.txt"},
		{"--web", "--pager"},
		{"--web", "--pager=less"},
		{"--web", "--format", "json"},
		{"--web", "--format", "git", "--git-dir", "repo"},
		{"--web", "--format", "bogus"},
		{"--web", "--extra-commands", "commands.txt"},
		{"--web", "--git-exclude", "processes"},
		{"--web", "--git-dir", "repo"},
		{"--web=abc"},
		{"--web=70000"},
		{"--web", "extra-arg"},
	}
	for _, args := range cases {
		if code := run(args); code != 2 {
			t.Errorf("run(%q) = %d, want 2", args, code)
		}
	}
}

func TestWebCommandValidation(t *testing.T) {
	cases := [][]string{
		{"web", "--port", "70000"},
		{"web", "--port", "-1"},
		{"web", "extra"},
		{"web", "--unknown"},
	}
	for _, args := range cases {
		if code := run(args); code != 2 {
			t.Errorf("run(%q) = %d, want 2", args, code)
		}
	}
	// A bad Git repository fails before starting the server (exit 1).
	if code := run([]string{"web", "--git", t.TempDir()}); code != 1 {
		t.Errorf("wire web --git empty dir = %d, want 1", code)
	}
}
