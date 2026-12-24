package extras

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadCommandsFileAndDirectory(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "checks.txt")
	content := "# comment\n\necho hello\n  printf 'a b\\n'  \n# another\n"
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cmds, err := LoadCommands(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(cmds) != 2 || cmds[0].Command != "echo hello" || cmds[0].Line != 3 || cmds[1].Command != "printf 'a b\\n'" || cmds[0].Source != "checks.txt" {
		t.Errorf("file commands = %+v", cmds)
	}

	root := filepath.Join(dir, "lists")
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("echo b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("echo a1\necho a2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "c.txt"), []byte("echo c\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmds, err = LoadCommands(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(cmds) != 4 {
		t.Fatalf("dir commands = %+v", cmds)
	}
	// Sorted by relative path: a.txt, b.txt, sub/c.txt.
	wantSrc := []string{"a.txt", "a.txt", "b.txt", "sub/c.txt"}
	for i, c := range cmds {
		if c.Source != wantSrc[i] {
			t.Errorf("cmd %d source = %q, want %q", i, c.Source, wantSrc[i])
		}
	}
	if _, err := LoadCommands(filepath.Join(dir, "missing")); err == nil {
		t.Error("missing command list should error")
	}
	if _, err := LoadCommands(""); err == nil {
		t.Error("empty path should error")
	}
}

func TestDetectFormat(t *testing.T) {
	cases := []struct {
		content string
		want    string
	}{
		{`{"a": 1, "b": [true]}`, "json"},
		{"[1, 2, 3]\n", "json"},
		{"# Title\n\nSome **bold** text\n\n```sh\necho hi\n```\n", "markdown"},
		{"name: demo\ncount: 2\nnested:\n  key: value\n", "yaml"},
		{"name = \"demo\"\ncount = 2\n[section]\nkey = true\n", "toml"},
		{"NAME SIZE\nsda 1T\nsdb 2T\n", "text"},
		{"", "text"},
		{"not json {", "text"},
	}
	for _, tc := range cases {
		if got := DetectFormat([]byte(tc.content)); got != tc.want {
			t.Errorf("DetectFormat(%.40q) = %q, want %q", tc.content, got, tc.want)
		}
	}
	for _, f := range Formats {
		if NormalizeFormat(f) != f || !ValidFormat(f) {
			t.Errorf("format %q did not normalize/validate", f)
		}
	}
	if NormalizeFormat("yml") != "yaml" || NormalizeFormat("md") != "markdown" || NormalizeFormat("nope") != "" {
		t.Errorf("NormalizeFormat aliases failed")
	}
	if FormatExt("json") != ".json" || FormatExt("markdown") != ".md" || FormatExt("yaml") != ".yaml" || FormatExt("toml") != ".toml" || FormatExt("text") != ".txt" {
		t.Errorf("FormatExt mapping failed")
	}
}

func TestRunCommandsCapturesOutputErrorsAndTimeout(t *testing.T) {
	cmds := []Command{
		{Source: "checks.txt", Line: 1, Command: `printf '{"ok":true}\n'`},
		{Source: "checks.txt", Line: 2, Command: `printf '# Heading\n\nBody\n'`},
		{Source: "checks.txt", Line: 3, Command: `printf 'key = "value"\n'`},
		{Source: "checks.txt", Line: 4, Command: `printf 'name: demo\ncount: 2\n'`},
		{Source: "checks.txt", Line: 5, Command: `echo out; echo err >&2; exit 3`},
		{Source: "sub/names.txt", Line: 1, Command: `sleep 1`},
	}
	data := Run(cmds, 150*time.Millisecond)
	if len(data) != 6 {
		t.Fatalf("run results = %d", len(data))
	}
	if data[0].ID != "printf_ok_true_n" || data[1].ID != "printf_heading_n_nbody_n" || data[5].ID != "sleep_1" {
		t.Errorf("ids = %q %q %q", data[0].ID, data[1].ID, data[5].ID)
	}
	if data[0].Format != "json" || !strings.Contains(data[0].Content, `"ok":true`) || data[0].ExitCode != 0 || data[0].Error != "" {
		t.Errorf("json run = %+v content=%q", data[0].Entry, data[0].Content)
	}
	if data[1].Format != "markdown" || data[2].Format != "toml" || data[3].Format != "yaml" {
		t.Errorf("formats = %q %q %q", data[1].Format, data[2].Format, data[3].Format)
	}
	fail := data[4]
	if fail.ExitCode != 3 || fail.Content != "out\n" || !strings.Contains(fail.Stderr, "err") || fail.Bytes != 4 {
		t.Errorf("failed command = %+v content=%q", fail.Entry, fail.Content)
	}
	timeout := data[5]
	if timeout.Error == "" || !strings.Contains(timeout.Error, "timed out") || timeout.ExitCode != -1 {
		t.Errorf("timeout command = %+v", timeout.Entry)
	}
}

func TestSanitizeNameAndUniqueCommandIDs(t *testing.T) {
	if got := sanitizeName(`echo "hi: there"; cat 'a b'`); got != "echo_hi_there_cat_a_b" {
		t.Errorf("sanitizeName = %q", got)
	}
	if got := sanitizeName("ls\x00 -la\t/etc:/tmp;true"); got != "ls_la_etc_tmp_true" {
		t.Errorf("sanitizeName control = %q", got)
	}
	if got := sanitizeName("'\"\x01"); got != "" {
		t.Errorf("sanitizeName empty = %q", got)
	}
	used := map[string]bool{}
	if got := uniqueID("df_h", used); got != "df_h" {
		t.Errorf("first uniqueID = %q", got)
	}
	if got := uniqueID("df_h", used); got != "df_h-2" {
		t.Errorf("second uniqueID = %q", got)
	}
	if got := uniqueID("df_h", used); got != "df_h-3" {
		t.Errorf("third uniqueID = %q", got)
	}
	cmds := []Command{
		{Source: "checks.txt", Command: `ls -la /etc`},
		{Source: "checks.txt", Command: `ls -la /etc`},
		{Source: "checks.txt", Command: `echo "a:b"; true`},
	}
	res := Run(cmds, 2*time.Second)
	if len(res) != 3 || res[0].ID != "ls_la_etc" || res[1].ID != "ls_la_etc-2" || res[2].ID != "echo_a_b_true" {
		t.Errorf("command ids = %+v", []string{res[0].ID, res[1].ID, res[2].ID})
	}
}

func TestBuildFilesManifestAndValidation(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	data := []Data{
		{Entry: Entry{ID: "checks-1", Command: "echo hi", Format: "text"}, Content: "hi\n"},
		{Entry: Entry{ID: "checks-1", Command: "printf {}", Format: "json"}, Content: "{}"},
		{Entry: Entry{ID: "bad/id", Command: "x", Format: ""}, Content: "name: test\nvalue: 1\n"},
	}
	manifest, files, err := BuildFiles(data, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Commands) != 3 || manifest.Commands[0].ID != "checks-1" || manifest.Commands[1].ID != "checks-1-2" || manifest.Commands[2].File == "" {
		t.Errorf("manifest commands = %+v", manifest.Commands)
	}
	if manifest.Commands[0].File != "extras/checks-1.txt" || manifest.Commands[1].File != "extras/checks-1-2.json" || !strings.HasPrefix(manifest.Commands[2].File, "extras/bad_id") {
		t.Errorf("files = %q %q %q", manifest.Commands[0].File, manifest.Commands[1].File, manifest.Commands[2].File)
	}
	if manifest.Commands[2].Format != "yaml" || manifest.Commands[2].Bytes != len("name: test\nvalue: 1\n") {
		t.Errorf("third entry = %+v", manifest.Commands[2])
	}
	// Empty IDs fall back to the sanitised command text and stay unique.
	fallback, fallbackFiles, err := BuildFiles([]Data{
		{Entry: Entry{Command: `echo "hello: world"; true`, Format: "text"}, Content: "a"},
		{Entry: Entry{Command: `echo "hello: world"; true`, Format: "text"}, Content: "b"},
		{Entry: Entry{Source: "checks.txt", Command: "'\"", Format: "text"}, Content: "c"},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(fallback.Commands) != 3 || fallback.Commands[0].ID != "echo_hello_world_true" ||
		fallback.Commands[1].ID != "echo_hello_world_true-2" || fallback.Commands[2].ID != "checks" {
		t.Errorf("fallback IDs = %+v", fallback.Commands)
	}
	if _, ok := fallbackFiles["extras/echo_hello_world_true.txt"]; !ok {
		t.Errorf("fallback main file missing: %v", fallbackFiles)
	}
	for _, e := range manifest.Commands {
		if _, ok := files[e.File]; !ok {
			t.Errorf("missing content file %s", e.File)
		}
	}
	if _, ok := files[ManifestFile]; !ok {
		t.Error("manifest file not built")
	}
	parsed, err := ParseManifest(files[ManifestFile])
	if err != nil || len(parsed.Commands) != 3 || !parsed.GeneratedAt.Equal(now) {
		t.Errorf("ParseManifest = %+v err=%v", parsed, err)
	}
	if _, err := ParseManifest([]byte(`{"format_version": 99}`)); err == nil {
		t.Error("unsupported manifest version should error")
	}
	if _, err := ParseManifest([]byte(`not json`)); err == nil {
		t.Error("invalid manifest JSON should error")
	}
	if ValidateFilePath("extras/ok.txt") != nil || ValidateFilePath("extras/manifest.json") != nil {
		t.Error("valid extras paths rejected")
	}
	for _, bad := range []string{"", "/abs", "../x", "extras/../x", "snapshot.json", `extras\a`} {
		if err := ValidateFilePath(bad); err == nil {
			t.Errorf("ValidateFilePath(%q) should fail", bad)
		}
	}
}

func TestCommandTrailingNameSuffix(t *testing.T) {
	cmds := []Command{
		{Source: "checks.txt", Line: 1, Command: `printf '{"ok":true}\n' ##health report##`},
		{Source: "checks.txt", Line: 2, Command: `printf '# Heading\n\nBody\n' ##health report##`},
		{Source: "checks.txt", Line: 3, Command: `echo raw ##../bad:name!##`},
		{Source: "checks.txt", Line: 4, Command: `echo auto`},
		{Source: "checks.txt", Line: 5, Command: `echo invalid ####`},
		{Source: "checks.txt", Line: 6, Command: `echo compact ##CPU##`},
		{Source: "checks.txt", Line: 7, Command: `echo compact2 ##CPU##`},
		{Source: "checks.txt", Line: 8, Command: `echo bracket ##[ignored]##`},
	}
	res := Run(cmds, 2*time.Second)
	if len(res) != len(cmds) {
		t.Fatalf("results = %d", len(res))
	}
	if res[0].ID != "health_report" || res[0].Format != "json" || res[0].Command != `printf '{"ok":true}\n'` || res[0].Content != "{\"ok\":true}\n" {
		t.Errorf("named json = %+v", res[0].Entry)
	}
	if res[1].ID != "health_report-2" || res[1].Format != "markdown" || res[1].Command != `printf '# Heading\n\nBody\n'` {
		t.Errorf("duplicate named = %+v", res[1].Entry)
	}
	if res[2].ID != "bad_name" || res[2].Command != "echo raw" || res[2].Content != "raw\n" {
		t.Errorf("sanitised named = %+v", res[2].Entry)
	}
	if res[3].ID != "echo_auto" || res[3].Command != "echo auto" {
		t.Errorf("automatic id = %+v", res[3].Entry)
	}
	if res[4].ID != "echo_invalid" || res[4].Command != "echo invalid ####" {
		t.Errorf("invalid marker should remain ordinary command = %+v", res[4].Entry)
	}
	if res[5].ID != "cpu" || res[5].Command != "echo compact" || res[5].Content != "compact\n" {
		t.Errorf("compact named = %+v", res[5].Entry)
	}
	if res[6].ID != "cpu-2" || res[6].Command != "echo compact2" {
		t.Errorf("compact duplicate = %+v", res[6].Entry)
	}
	if res[7].ID != "echo_bracket_ignored" || res[7].Command != "echo bracket ##[ignored]##" || res[7].Content != "bracket\n" {
		t.Errorf("bracket form should remain ordinary command = %+v", res[7].Entry)
	}

	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	manifest, files, err := BuildFiles(res, now)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Commands[0].File != "extras/health_report.json" || manifest.Commands[1].File != "extras/health_report-2.md" ||
		manifest.Commands[2].File != "extras/bad_name.txt" {
		t.Errorf("named files = %q %q %q", manifest.Commands[0].File, manifest.Commands[1].File, manifest.Commands[2].File)
	}
	for _, e := range manifest.Commands {
		if _, ok := files[e.File]; !ok {
			t.Errorf("missing content file %s", e.File)
		}
	}
	if manifest.Commands[5].File != "extras/cpu.txt" || manifest.Commands[6].File != "extras/cpu-2.txt" {
		t.Errorf("compact files = %q %q", manifest.Commands[5].File, manifest.Commands[6].File)
	}

	// Explicit-marker names also participate in uniqueness against auto IDs.
	wrap := []Data{
		{Entry: Entry{Command: `echo auto`, Format: "text"}, Content: "a"},
		{Entry: Entry{Command: `echo other ##echo auto##`, Format: "text"}, Content: "b"},
	}
	m2, _, err := BuildFiles(wrap, now)
	if err != nil {
		t.Fatal(err)
	}
	if m2.Commands[0].ID != "echo_auto" || m2.Commands[1].ID != "echo_auto-2" || m2.Commands[1].File != "extras/echo_auto-2.txt" {
		t.Errorf("cross collision ids/files = %+v", m2.Commands)
	}
}
