package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCmdPagerOptions(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "report.json")
	// --output FILE bypasses the pager even when one is requested.
	if code := run([]string{"--no-commands", "--format", "json", "--output", out, "--pager=cat"}); code != 0 {
		t.Fatalf("json --output with --pager exit = %d", code)
	}
	if b, err := os.ReadFile(out); err != nil || len(b) == 0 {
		t.Errorf("output file not written: %v", err)
	}
	// --pager is rejected with side-effecting git output.
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", filepath.Join(dir, "repo"), "--pager"}); code != 2 {
		t.Errorf("git format with --pager exit = %d, want 2", code)
	}
	if code := run([]string{"--no-commands", "--format", "git", "--git-dir", filepath.Join(dir, "repo"), "--pager=false"}); code != 0 {
		t.Errorf("git format with --pager=false exit = %d, want 0", code)
	}
}
