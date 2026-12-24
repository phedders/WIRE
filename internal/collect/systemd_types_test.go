package collect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wire/internal/model"
)

func TestSystemdAllUnitTypesFromFiles(t *testing.T) {
	root := t.TempDir()
	writeCollectFile(t, root, "etc/systemd/system/demo.service", `[Unit]
Description=Demo Service
[Service]
Type=notify
ExecStart=/usr/bin/demo --serve
ExecStartPre=-/usr/bin/prep
ExecStop=/usr/bin/demo --stop
User=demo
Group=demo
Restart=on-failure
WorkingDirectory=/var/lib/demo
Environment=DEBUG=1
RemainAfterExit=yes
RuntimeMaxSec=30
WatchdogSec=10
`)
	writeCollectFile(t, root, "etc/systemd/system/demo.socket", `[Unit]
Description=Demo Socket
[Socket]
ListenStream=127.0.0.1:8080
ListenStream=[::1]:8080
ListenDatagram=127.0.0.1:5353
Accept=yes
Backlog=128
ReusePort=yes
SocketMode=0660
DirectoryMode=0755
PassCredentials=yes
KeepAlive=yes
NoDelay=yes
Unit=demo.service
`)
	writeCollectFile(t, root, "etc/systemd/system/demo.timer", `[Unit]
Description=Demo Timer
[Timer]
OnCalendar=*-*-* 03:00:00
OnCalendar=Mon *-*-* 04:00:00
OnBootSec=5min
OnUnitActiveSec=1h
Persistent=true
RandomizedDelaySec=30s
AccuracySec=1min
Unit=demo.service
`)
	writeCollectFile(t, root, "etc/systemd/system/demo.path", `[Unit]
Description=Demo Path
[Path]
PathExists=/run/demo.ready
PathChanged=/etc/demo.conf
PathDirectoryNotEmpty=/var/spool/demo
MakeDirectory=yes
DirectoryMode=0750
Unit=demo.service
`)
	writeCollectFile(t, root, "etc/systemd/system/data.mount", `[Unit]
Description=Data Mount
[Mount]
What=/dev/sdb1
Where=/data
Type=ext4
Options=noatime,nodev
SloppyOptions=yes
`)
	writeCollectFile(t, root, "etc/systemd/system/data.automount", `[Unit]
Description=Data Automount
[Automount]
Where=/data
DirectoryMode=0755
TimeoutIdleSec=60s
`)
	writeCollectFile(t, root, "etc/systemd/system/swapfile.swap", `[Unit]
Description=Swapfile
[Swap]
What=/swapfile
Priority=10
Options=discard
`)
	writeCollectFile(t, root, "etc/systemd/system/demo.slice", "[Unit]\nDescription=Demo Slice\n")
	writeCollectFile(t, root, "etc/systemd/system/demo.scope", "[Unit]\nDescription=Demo Scope\n")
	writeCollectFile(t, root, "etc/systemd/system/demo.device", "[Unit]\nDescription=Demo Device\n")
	writeCollectFile(t, root, "etc/systemd/system/multi-user.target", "[Unit]\nDescription=Multi User\n[Install]\nAlso=demo.service\nAlias=demo-alias.service\nDefaultInstance=tty1\n")

	c := newCollector(Options{Root: root, DisableCommands: true})
	c.collectSystemd()

	cases := []struct {
		name, kind string
	}{
		{"demo.service", "service"}, {"demo.socket", "socket"}, {"demo.timer", "timer"},
		{"demo.path", "path-unit"}, {"data.mount", "mount-unit"}, {"data.automount", "automount"},
		{"swapfile.swap", "swap-unit"}, {"demo.slice", "slice"}, {"demo.scope", "scope"},
		{"demo.device", "device-unit"}, {"multi-user.target", "target"},
	}
	for _, tc := range cases {
		n := c.g.Node("unit:" + tc.name)
		if n == nil || n.Kind != tc.kind || n.Group != model.GroupServices {
			t.Errorf("unit %s = %+v, want kind %s in services", tc.name, n, tc.kind)
		}
	}

	svc := c.g.Node("unit:demo.service")
	for k, want := range map[string]string{
		"service_type": "notify", "restart": "on-failure", "user": "demo", "group": "demo",
		"working_directory": "/var/lib/demo", "environment": "DEBUG=1", "remain_after_exit": "yes",
		"runtime_max": "30", "watchdog_sec": "10", "exec_stop": "/usr/bin/demo --stop", "exec_start_pre": "-/usr/bin/prep",
	} {
		if got := svc.Attrs[k]; got != want {
			t.Errorf("demo.service %s = %q, want %q", k, got, want)
		}
	}

	sock := c.g.Node("unit:demo.socket")
	for k, want := range map[string]string{
		"accept": "yes", "backlog": "128", "reuse_port": "yes", "socket_mode": "0660",
		"directory_mode": "0755", "pass_credentials": "yes", "keep_alive": "yes", "no_delay": "yes",
		"activates": "demo.service",
	} {
		if got := sock.Attrs[k]; got != want {
			t.Errorf("demo.socket %s = %q, want %q", k, got, want)
		}
	}
	if !strings.Contains(sock.Attrs["listen_stream"], "127.0.0.1:8080") || !strings.Contains(sock.Attrs["listen_stream"], "[::1]:8080") {
		t.Errorf("socket listen_stream = %q", sock.Attrs["listen_stream"])
	}
	if !strings.Contains(sock.Attrs["listen"], "127.0.0.1:5353") || !strings.Contains(sock.Attrs["listen"], "[::1]:8080") {
		t.Errorf("socket listen = %q", sock.Attrs["listen"])
	}

	timer := c.g.Node("unit:demo.timer")
	for k, want := range map[string]string{
		"on_boot_sec": "5min", "on_unit_active_sec": "1h", "persistent": "true",
		"randomized_delay_sec": "30s", "accuracy_sec": "1min", "activates": "demo.service",
	} {
		if got := timer.Attrs[k]; got != want {
			t.Errorf("demo.timer %s = %q, want %q", k, got, want)
		}
	}
	if !strings.Contains(timer.Attrs["on_calendar"], "03:00:00") || !strings.Contains(timer.Attrs["on_calendar"], "Mon") {
		t.Errorf("timer on_calendar = %q", timer.Attrs["on_calendar"])
	}

	pathNode := c.g.Node("unit:demo.path")
	if !strings.Contains(pathNode.Attrs["path_conditions"], "PathExists=/run/demo.ready") ||
		!strings.Contains(pathNode.Attrs["path_conditions"], "PathChanged=/etc/demo.conf") ||
		!strings.Contains(pathNode.Attrs["path_conditions"], "PathDirectoryNotEmpty=/var/spool/demo") {
		t.Errorf("path conditions = %q", pathNode.Attrs["path_conditions"])
	}
	if pathNode.Attrs["make_directory"] != "yes" || pathNode.Attrs["directory_mode"] != "0750" || pathNode.Attrs["activates"] != "demo.service" {
		t.Errorf("path attrs = %+v", pathNode.Attrs)
	}

	mount := c.g.Node("unit:data.mount")
	if mount.Attrs["what"] != "/dev/sdb1" || mount.Attrs["where"] != "/data" || mount.Attrs["fstype"] != "ext4" || mount.Attrs["mount_options"] != "noatime,nodev" || mount.Attrs["sloppy_options"] != "yes" {
		t.Errorf("mount attrs = %+v", mount.Attrs)
	}
	automount := c.g.Node("unit:data.automount")
	if automount.Attrs["automount_where"] != "/data" || automount.Attrs["timeout_idle_sec"] != "60s" {
		t.Errorf("automount attrs = %+v", automount.Attrs)
	}
	swap := c.g.Node("unit:swapfile.swap")
	if swap.Attrs["what"] != "/swapfile" || swap.Attrs["swap_priority"] != "10" || swap.Attrs["swap_options"] != "discard" {
		t.Errorf("swap attrs = %+v", swap.Attrs)
	}

	target := c.g.Node("unit:multi-user.target")
	if target.Attrs["also"] != "demo.service" || target.Attrs["alias"] != "demo-alias.service" || target.Attrs["default_instance"] != "tty1" {
		t.Errorf("target install attrs = %+v", target.Attrs)
	}

	// Socket/timer/path activation edges point at the triggered service.
	for _, from := range []string{"unit:demo.socket", "unit:demo.timer", "unit:demo.path"} {
		found := false
		for _, e := range c.g.OutEdges(from) {
			if e.To == "unit:demo.service" && e.Label == "triggers" && e.Kind == "systemd-trigger" && e.Class == model.ClassData {
				found = true
			}
		}
		if !found {
			t.Errorf("missing %s -> demo.service trigger edge", from)
		}
	}
}

func TestSystemdRuntimeShowAllTypes(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
case "$1" in
list-units)
cat <<'EOF'
demo.service loaded active running Demo Service
demo.socket loaded active listening Demo Socket
demo.timer loaded active waiting Demo Timer
demo.path loaded active waiting Demo Path
demo.scope loaded active running Demo Scope
dev-demo.device loaded active plugged Demo Device
EOF
;;
list-unit-files)
cat <<'EOF'
demo.service enabled enabled
demo.socket enabled enabled
demo.timer enabled enabled
demo.path enabled enabled
EOF
;;
show)
cat <<'EOF'
Id=demo.socket
LoadState=loaded
ActiveState=active
SubState=listening
UnitFileState=enabled
FragmentPath=/etc/systemd/system/demo.socket
Description=Demo Socket
Listen=0.0.0.0:8080 (Stream)
Listen=[::]:8080 (Stream)
Accept=yes
NAccepted=3
NConnections=1
NRefused=0
Triggers=demo.service
Result=success

Id=demo.timer
LoadState=loaded
ActiveState=active
SubState=waiting
UnitFileState=enabled
FragmentPath=/etc/systemd/system/demo.timer
Description=Demo Timer
Triggers=demo.service
NextElapseUSecRealtime=Thu 2026-01-01 03:00:00 UTC
LastTriggerUSec=Wed 2025-12-31 03:00:00 UTC
Persistent=yes
Result=success

Id=demo.path
LoadState=loaded
ActiveState=active
SubState=waiting
Description=Demo Path
Triggers=demo.service
Result=success

Id=demo.service
LoadState=loaded
ActiveState=active
SubState=running
UnitFileState=enabled
FragmentPath=/etc/systemd/system/demo.service
Description=Demo Service
MainPID=4242
ControlGroup=/system.slice/demo.service
Type=notify
Restart=on-failure
ExecMainStatus=0
Result=success
TriggeredBy=demo.socket demo.timer

Id=demo.scope
LoadState=loaded
ActiveState=active
SubState=running
Description=Demo Scope
ControlGroup=/system.slice/demo.scope
Result=success

Id=dev-demo.device
LoadState=loaded
ActiveState=active
SubState=plugged
Description=Demo Device
EOF
;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "systemctl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	c := newCollector(Options{})
	c.collectSystemd()

	check := func(name, kind, status, attr, want string) {
		t.Helper()
		n := c.g.Node("unit:" + name)
		if n == nil {
			t.Errorf("missing unit %s", name)
			return
		}
		if kind != "" && n.Kind != kind {
			t.Errorf("%s kind = %q, want %q", name, n.Kind, kind)
		}
		if status != "" && n.Status != status {
			t.Errorf("%s status = %q, want %q", name, n.Status, status)
		}
		if attr != "" && n.Attrs[attr] != want {
			t.Errorf("%s attr %s = %q, want %q", name, attr, n.Attrs[attr], want)
		}
	}
	check("demo.socket", "socket", "active", "listen", "0.0.0.0:8080 (Stream), [::]:8080 (Stream)")
	check("demo.socket", "", "", "accept", "yes")
	check("demo.socket", "", "", "n_accepted", "3")
	check("demo.socket", "", "", "n_connections", "1")
	check("demo.socket", "", "", "result", "success")
	check("demo.timer", "timer", "active", "next_elapse", "Thu 2026-01-01 03:00:00 UTC")
	check("demo.timer", "", "", "last_trigger", "Wed 2025-12-31 03:00:00 UTC")
	check("demo.timer", "", "", "persistent", "yes")
	check("demo.path", "path-unit", "active", "triggers", "demo.service")
	check("demo.service", "service", "active", "main_pid", "4242")
	check("demo.service", "", "", "control_group", "/system.slice/demo.service")
	check("demo.service", "", "", "service_type", "notify")
	check("demo.service", "", "", "restart", "on-failure")
	check("demo.service", "", "", "triggered_by", "demo.socket, demo.timer")
	check("demo.scope", "scope", "active", "control_group", "/system.slice/demo.scope")
	check("dev-demo.device", "device-unit", "active", "", "")

	for _, from := range []string{"unit:demo.socket", "unit:demo.timer", "unit:demo.path"} {
		found := false
		for _, e := range c.g.OutEdges(from) {
			if e.To == "unit:demo.service" && e.Kind == "systemd-trigger" {
				found = true
			}
		}
		if !found {
			t.Errorf("runtime missing trigger edge %s -> demo.service", from)
		}
	}
}

func TestParseSystemdShowUnitsPreservesRepeatedProperties(t *testing.T) {
	props := parseSystemctlShowUnits("Id=a.socket\nListen=:80 (Stream)\nListen=:443 (Stream)\nTriggers=x.service\n\nId=b.timer\nNextElapseUSecRealtime=soon\n")
	sock := props["a.socket"]
	if got := sock.list("Listen"); len(got) != 2 || got[0] != ":80 (Stream)" || got[1] != ":443 (Stream)" {
		t.Errorf("Listen multi = %v", got)
	}
	if sock.get("Triggers") != "x.service" || props["b.timer"].get("NextElapseUSecRealtime") != "soon" {
		t.Errorf("show props = %+v", props)
	}
	svcs := parseSystemctlShowServices("Id=ssh.service\nMainPID=3046\nControlGroup=/system.slice/ssh.service\n")
	if svcs["ssh.service"].mainPID != 3046 || svcs["ssh.service"].controlGroup != "/system.slice/ssh.service" {
		t.Errorf("legacy service parser = %+v", svcs)
	}
}
