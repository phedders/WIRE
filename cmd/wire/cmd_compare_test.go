package main

import "testing"

func TestCmdCompareFlagRequiresGit(t *testing.T) {
	if code := run([]string{"gui", "--compare"}); code != 2 {
		t.Errorf("gui --compare without --git exit = %d, want 2", code)
	}
	if code := run([]string{"tui", "--compare"}); code != 2 {
		t.Errorf("tui --compare without --git exit = %d, want 2", code)
	}
}
