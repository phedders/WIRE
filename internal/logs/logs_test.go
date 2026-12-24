package logs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wire/internal/model"
)

func unitNode(name, kind string, attrs map[string]string) *model.Node {
	if attrs == nil {
		attrs = map[string]string{}
	}
	attrs["unit"] = name
	return &model.Node{ID: "unit:" + name, Kind: kind, Group: model.GroupServices, Label: name, Attrs: attrs}
}

func TestUnitTargetDetection(t *testing.T) {
	svc := unitNode("ssh.service", "service", nil)
	sock := unitNode("docker.socket", "socket", nil)
	disk := &model.Node{ID: "blk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda"}
	if !IsTarget(svc) || !IsTarget(sock) {
		t.Errorf("service/socket should be log targets")
	}
	if IsTarget(disk) || IsTarget(nil) {
		t.Errorf("non-service/socket should not be target")
	}
	if u, ok := UnitName(svc); !ok || u != "ssh.service" {
		t.Errorf("UnitName(service) = %q/%v", u, ok)
	}
	if _, ok := UnitName(disk); ok {
		t.Errorf("UnitName(disk) should fail")
	}
	terms := SyslogTerms("getty@tty1.service", "/usr/sbin/sshd -D")
	for _, want := range []string{"getty@tty1.service", "getty@tty1", "getty", "tty1", "sshd"} {
		found := false
		for _, term := range terms {
			if term == want {
				found = true
			}
		}
		if !found {
			t.Errorf("SyslogTerms missing %q: %v", want, terms)
		}
	}
}

func TestJournalWithFakeJournalctl(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "journalctl")
	body := `#!/bin/sh
echo "args: $*"
echo "May 10 12:00:00 host demo[1]: hello from journal"
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	n := unitNode("demo.service", "service", nil)
	v := Journal(n)
	if !strings.Contains(v.Title, "demo.service") || !strings.Contains(v.Subtitle, "journalctl") {
		t.Errorf("Journal title/subtitle = %q / %q", v.Title, v.Subtitle)
	}
	if !strings.Contains(v.Content, "--unit demo.service") || !strings.Contains(v.Content, "hello from journal") {
		t.Errorf("Journal content = %q", v.Content)
	}
	if got := Journal(&model.Node{ID: "proc:1", Kind: "process"}); !strings.Contains(got.Content, "service or socket") {
		t.Errorf("Journal non-unit content = %q", got.Content)
	}
}

func TestSyslogRelevanceFiltering(t *testing.T) {
	dir := t.TempDir()
	log1 := filepath.Join(dir, "syslog")
	log2 := filepath.Join(dir, "auth.log")
	lines1 := strings.Join([]string{
		"May 10 12:00:00 host sshd[123]: Accepted password for alice",
		"May 10 12:00:01 host cron[44]: unrelated cron job",
		"May 10 12:00:02 host ssh.service[9]: Started OpenSSH server",
	}, "\n") + "\n"
	lines2 := "May 10 12:00:03 host CRON[45]: unrelated auth noise\nMay 10 12:00:04 host sudo: alice ran sshd reload\n"
	if err := os.WriteFile(log1, []byte(lines1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(log2, []byte(lines2), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WIRE_SYSLOG_PATH", log1+string(os.PathListSeparator)+log2)
	n := unitNode("ssh.service", "service", map[string]string{"exec_start": "-/usr/sbin/sshd -D"})
	v := Syslog(n)
	if v.Title != "Syslog · ssh.service" || !strings.Contains(v.Subtitle, "sshd") {
		t.Errorf("Syslog title/subtitle = %q / %q", v.Title, v.Subtitle)
	}
	for _, want := range []string{"Accepted password", "Started OpenSSH", "sudo: alice ran sshd reload", "== " + log1 + " ==", "== " + log2 + " =="} {
		if !strings.Contains(v.Content, want) {
			t.Errorf("Syslog content missing %q:\n%s", want, v.Content)
		}
	}
	if strings.Contains(v.Content, "unrelated cron job") || strings.Contains(v.Content, "unrelated auth noise") {
		t.Errorf("Syslog content included unrelated lines:\n%s", v.Content)
	}

	// Socket unit uses its base term.
	sock := unitNode("docker.socket", "socket", nil)
	log3 := filepath.Join(dir, "docker.log")
	if err := os.WriteFile(log3, []byte("May 10 host docker[1]: socket activated\nMay 10 host other[2]: nope\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WIRE_SYSLOG_PATH", log3)
	sv := Syslog(sock)
	if !strings.Contains(sv.Content, "socket activated") || strings.Contains(sv.Content, "nope") {
		t.Errorf("socket syslog content = %q", sv.Content)
	}

	// Missing files produce a helpful message.
	t.Setenv("WIRE_SYSLOG_PATH", filepath.Join(dir, "does-not-exist"))
	if missing := Syslog(n); !strings.Contains(missing.Content, "No matching syslog lines") {
		t.Errorf("missing syslog content = %q", missing.Content)
	}
}
