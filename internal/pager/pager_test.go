package pager

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func testLook(found ...string) func(string) (string, error) {
	return func(name string) (string, error) {
		for _, f := range found {
			if f == name {
				return "/usr/bin/" + name, nil
			}
		}
		return "", errors.New("not found")
	}
}

func TestResolvePagerModes(t *testing.T) {
	env := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	cases := []struct {
		name    string
		opts    ResolveOptions
		wantCmd string
		wantOn  bool
	}{
		{"empty", ResolveOptions{TTY: true, LookPath: testLook("less")}, "", false},
		{"false", ResolveOptions{Spec: "false", TTY: true, LookPath: testLook("less")}, "", false},
		{"never", ResolveOptions{Spec: "never", TTY: true, LookPath: testLook("less")}, "", false},
		{"auto non-tty", ResolveOptions{Spec: "auto", TTY: false, LookPath: testLook("less")}, "", false},
		{"auto bare less", ResolveOptions{Spec: "true", TTY: true, LookPath: testLook("less", "glow")}, "less -R", true},
		{"auto more fallback", ResolveOptions{Spec: "auto", TTY: true, LookPath: testLook("more")}, "more", true},
		{"auto no tools", ResolveOptions{Spec: "auto", TTY: true, LookPath: testLook()}, "", false},
		{"auto PAGER env", ResolveOptions{Spec: "auto", TTY: true, Getenv: env(map[string]string{"PAGER": "most"}), LookPath: testLook("less")}, "most", true},
		{"auto markdown glow", ResolveOptions{Spec: "auto", Format: "markdown", TTY: true, Getenv: env(map[string]string{"PAGER": "less"}), LookPath: testLook("glow", "less")}, "glow -p -", true},
		{"auto markdown no glow", ResolveOptions{Spec: "auto", Format: "markdown", TTY: true, LookPath: testLook("less")}, "less -R", true},
		{"always non-tty", ResolveOptions{Spec: "always", TTY: false, LookPath: testLook("less")}, "less -R", true},
		{"explicit glow", ResolveOptions{Spec: "glow", TTY: false, LookPath: testLook()}, "glow -p -", true},
		{"explicit less", ResolveOptions{Spec: "less", TTY: false, LookPath: testLook()}, "less -R", true},
		{"explicit more", ResolveOptions{Spec: "more", TTY: false, LookPath: testLook()}, "more", true},
		{"explicit command", ResolveOptions{Spec: "less -RFX", TTY: false}, "less -RFX", true},
		{"explicit cat", ResolveOptions{Spec: "cat", TTY: false}, "cat", true},
	}
	for _, tc := range cases {
		cmd, on, err := Resolve(tc.opts)
		if err != nil {
			t.Errorf("%s: unexpected error %v", tc.name, err)
			continue
		}
		if cmd != tc.wantCmd || on != tc.wantOn {
			t.Errorf("%s: Resolve = %q/%v, want %q/%v", tc.name, cmd, on, tc.wantCmd, tc.wantOn)
		}
	}
}

func TestPageFallbackAndExplicitCommand(t *testing.T) {
	var out bytes.Buffer
	data := []byte("hello\nworld\n")
	if err := Page(data, PageOptions{ResolveOptions: ResolveOptions{Spec: ""}, Stdout: &out}); err != nil {
		t.Fatal(err)
	}
	if out.String() != string(data) {
		t.Errorf("fallback output = %q", out.String())
	}

	out.Reset()
	if err := Page(data, PageOptions{ResolveOptions: ResolveOptions{Spec: "tr a-z A-Z", TTY: false}, Stdout: &out, Stderr: &out}); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "HELLO") || !strings.Contains(got, "WORLD") {
		t.Errorf("paged output = %q", got)
	}

	out.Reset()
	if err := Page(data, PageOptions{ResolveOptions: ResolveOptions{Spec: "auto", TTY: false}, Stdout: &out}); err != nil {
		t.Fatal(err)
	}
	if out.String() != string(data) {
		t.Errorf("auto non-tty should write directly, got %q", out.String())
	}
}
