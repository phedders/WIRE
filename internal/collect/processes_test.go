package collect

import (
	"strings"
	"testing"

	"wire/internal/model"
)

func writeFakeProc(t *testing.T, root, pid, name, state, ppid, uid, gid, threads, rssKB, cmdline, cgroup string) {
	t.Helper()
	status := "Name:\t" + name + "\n" +
		"State:\t" + state + "\n" +
		"Pid:\t" + pid + "\n" +
		"PPid:\t" + ppid + "\n" +
		"Uid:\t" + uid + "\t" + uid + "\t" + uid + "\t" + uid + "\n" +
		"Gid:\t" + gid + "\t" + gid + "\t" + gid + "\t" + gid + "\n" +
		"Threads:\t" + threads + "\n" +
		"VmRSS:\t" + rssKB + " kB\n"
	writeCollectFile(t, root, "proc/"+pid+"/status", status)
	writeCollectFile(t, root, "proc/"+pid+"/comm", name+"\n")
	writeCollectFile(t, root, "proc/"+pid+"/cmdline", cmdline)
	writeCollectFile(t, root, "proc/"+pid+"/cgroup", cgroup)
}

func TestProcessTreeAndServiceLinks(t *testing.T) {
	root := t.TempDir()
	writeCollectFile(t, root, "etc/passwd", "root:x:0:0:root:/root:/bin/sh\nalice:x:1000:1000:Alice:/home/alice:/bin/sh\n")
	writeFakeProc(t, root, "1", "systemd", "S (sleeping)", "0", "0", "0", "1", "1024", "/sbin/init\x00", "0::/init.scope\n")
	writeFakeProc(t, root, "100", "sshd", "S (sleeping)", "1", "0", "0", "1", "2048", "/usr/sbin/sshd\x00-D\x00", "0::/system.slice/ssh.service\n")
	writeFakeProc(t, root, "101", "sshd-worker", "R (running)", "100", "1000", "1000", "3", "4096", "/usr/sbin/sshd\x00worker\x00", "0::/system.slice/ssh.service\n")
	writeFakeProc(t, root, "102", "sshd-helper", "S (sleeping)", "1", "0", "0", "1", "512", "", "0::/system.slice/ssh.service\n")
	writeFakeProc(t, root, "300", "fallback", "D (disk sleep)", "1", "0", "0", "1", "0", "/usr/bin/fallback\x00", "0::/\n")
	writeFakeProc(t, root, "401", "userproc", "S (sleeping)", "1", "1000", "1000", "2", "8192", "/home/alice/bin/app\x00--flag\x00", "0::/user.slice/user-1000.slice/user@1000.service/app.slice/foo.scope\n")
	writeFakeProc(t, root, "402", "userchild", "S (sleeping)", "401", "1000", "1000", "1", "1024", "/home/alice/bin/app\x00child\x00", "0::/user.slice/user-1000.slice/user@1000.service/app.slice/foo.scope\n")
	writeCollectFile(t, root, "proc/notapid/status", "Name:\tnope\n")

	c := newCollector(Options{Root: root, DisableCommands: true})
	addUnit := func(name, kind string, attrs map[string]string) {
		c.g.AddNode(&model.Node{ID: "unit:" + name, Kind: kind, Group: model.GroupServices, Label: name, Attrs: attrs})
	}
	addUnit("ssh.service", "service", map[string]string{"control_group": "/system.slice/ssh.service", "main_pid": "100"})
	addUnit("fallback.service", "service", map[string]string{"main_pid": "300"})
	addUnit("user@1000.service", "service", map[string]string{"control_group": "/user.slice/user-1000.slice/user@1000.service", "main_pid": "401"})
	c.collectProcesses()

	proc := func(pid string) *model.Node { return c.g.Node("proc:" + pid) }
	p1 := proc("1")
	if p1 == nil || p1.Kind != "process" || p1.Group != model.GroupProcesses {
		t.Fatalf("proc:1 = %+v", p1)
	}
	if p1.Attrs["pid"] != "1" || p1.Attrs["ppid"] != "0" || p1.Attrs["user"] != "root" || p1.Attrs["state"] != "sleeping" || p1.Attrs["command"] != "/sbin/init" {
		t.Errorf("proc:1 attrs = %+v", p1.Attrs)
	}
	if proc("100").Attrs["command"] != "/usr/sbin/sshd -D" || proc("100").Attrs["memory"] != "2.00M" {
		t.Errorf("proc:100 attrs = %+v", proc("100").Attrs)
	}
	p101 := proc("101")
	if p101 == nil || p101.Attrs["user"] != "alice" || p101.Status != "running" || p101.Attrs["state_code"] != "R" || p101.Attrs["threads"] != "3" || p101.Attrs["memory"] != "4.00M" {
		t.Errorf("proc:101 = %+v", p101)
	}
	if proc("102") == nil || !strings.Contains(proc("102").Subtitle, "[sshd-helper]") {
		t.Errorf("proc:102 = %+v", proc("102"))
	}
	if proc("notapid") != nil {
		t.Errorf("non-numeric /proc entry should be ignored")
	}
	// Unit resolution: cgroup token, control-group prefix and MainPID fallback.
	wantUnit := map[string]string{
		"100": "ssh.service", "101": "ssh.service", "102": "ssh.service",
		"300": "fallback.service", "401": "user@1000.service", "402": "user@1000.service",
	}
	for pid, unit := range wantUnit {
		if got := proc(pid).Attrs["systemd_unit"]; got != unit {
			t.Errorf("proc:%s unit = %q, want %q", pid, got, unit)
		}
	}

	hasEdge := func(from, to, label, kind string) bool {
		for _, e := range c.g.OutEdges(from) {
			if e.To == to && e.Label == label && e.Kind == kind && e.Class == model.ClassData {
				return true
			}
		}
		return false
	}
	for _, tc := range []struct{ from, to string }{
		{"proc:1", "proc:100"}, {"proc:100", "proc:101"}, {"proc:1", "proc:102"},
		{"proc:1", "proc:300"}, {"proc:1", "proc:401"}, {"proc:401", "proc:402"},
	} {
		if !hasEdge(tc.from, tc.to, "child", "process-tree") {
			t.Errorf("missing process-tree edge %s -> %s", tc.from, tc.to)
		}
	}
	for _, tc := range []struct{ unit, proc string }{
		{"unit:ssh.service", "proc:100"}, {"unit:ssh.service", "proc:102"},
		{"unit:fallback.service", "proc:300"}, {"unit:user@1000.service", "proc:401"},
	} {
		if !hasEdge(tc.unit, tc.proc, "runs", "process-service") {
			t.Errorf("missing process-service edge %s -> %s", tc.unit, tc.proc)
		}
	}
	// Child processes in the same unit are reached through the process tree,
	// not with a duplicate edge from the unit.
	if hasEdge("unit:ssh.service", "proc:101", "runs", "process-service") {
		t.Errorf("unexpected direct service edge to child proc:101")
	}
	if hasEdge("unit:user@1000.service", "proc:402", "runs", "process-service") {
		t.Errorf("unexpected direct service edge to child proc:402")
	}
	if got := c.g.Node("unit:ssh.service").Attrs["process_count"]; got != "3" {
		t.Errorf("ssh.service process_count = %q, want 3", got)
	}
	if got := c.g.Node("unit:user@1000.service").Attrs["process_count"]; got != "2" {
		t.Errorf("user@1000.service process_count = %q, want 2", got)
	}
	if got := c.g.Node("unit:fallback.service").Attrs["process_count"]; got != "1" {
		t.Errorf("fallback.service process_count = %q, want 1", got)
	}
}

func TestProcessHelpers(t *testing.T) {
	if code, label := parseProcessState("Z (zombie)"); code != "Z" || label != "zombie" {
		t.Errorf("parseProcessState zombie = %q/%q", code, label)
	}
	if code, label := parseProcessState("I (idle)"); code != "I" || label != "idle" {
		t.Errorf("parseProcessState idle = %q/%q", code, label)
	}
	path, unit := parseProcessCgroup("0::/user.slice/user-1000.slice/user@1000.service/app.slice/foo.scope\n")
	if path != "/user.slice/user-1000.slice/user@1000.service/app.slice/foo.scope" || unit != "foo.scope" {
		t.Errorf("parseProcessCgroup v2 = %q / %q", path, unit)
	}
	path, unit = parseProcessCgroup("1:name=systemd:/system.slice/ssh.service\n2:cpu:/system.slice/ssh.service\n")
	if path != "/system.slice/ssh.service" || unit != "ssh.service" {
		t.Errorf("parseProcessCgroup v1 = %q / %q", path, unit)
	}
	if unit := systemdUnitFromCgroupPath("/"); unit != "" {
		t.Errorf("systemdUnitFromCgroupPath(/) = %q", unit)
	}
	svcs := parseSystemctlShowServices("Id=ssh.service\nMainPID=3046\nControlGroup=/system.slice/ssh.service\n\nId=idle.service\nMainPID=0\nControlGroup=\n")
	if len(svcs) != 2 || svcs["ssh.service"].mainPID != 3046 || svcs["ssh.service"].controlGroup != "/system.slice/ssh.service" || svcs["idle.service"].mainPID != 0 {
		t.Errorf("parseSystemctlShowServices = %+v", svcs)
	}
}
