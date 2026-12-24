package collect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wire/internal/model"
)

func writeSocketFixture(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSocketExplorerCollection(t *testing.T) {
	root := t.TempDir()
	writeSocketFixture(t, root, "etc/passwd", "root:x:0:0:root:/root:/bin/sh\nalice:x:1000:1000:Alice:/home/alice:/bin/sh\n")
	writeSocketFixture(t, root, "proc/net/tcp", `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 12345 1 00000000 100 0 0 10 0
   1: 0100007F:1F90 0100007F:C350 01 00000000:00000000 00:00000000 00000000  1000        0 12346 1 00000000 20 4 30 10 -1
`)
	writeSocketFixture(t, root, "proc/net/tcp6", `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000000000000:0050 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 12347 1 00000000 100 0 0 10 0
`)
	writeSocketFixture(t, root, "proc/net/udp", `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops
   0: 0100007F:14E9 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 12348 2 00000000 0
`)
	writeSocketFixture(t, root, "proc/net/raw", `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops
   0: 00000000:0001 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 12353 2 00000000 0
`)
	writeSocketFixture(t, root, "proc/net/unix", `Num       RefCount Protocol Flags    Type St Inode Path
0000000000000000: 00000002 00000000 00010000 0001 01 12349 /run/demo.sock
0000000000000000: 00000002 00000000 00000000 0002 01 12350 @demo-abstract
`)
	writeSocketFixture(t, root, "proc/net/netlink", `sk               Eth Pid    Groups   Rmem     Wmem     Dump  Locks    Drops    Inode
0000000000000000 0   0 00000000 0 0 0 2 0 12351
`)
	writeSocketFixture(t, root, "proc/net/packet", `sk               RefCnt Type Proto  Iface R Rmem   User   Inode
0000000000000000 3      3    0003   2     1 0      0      12352
`)
	// Processes 100 and 101 share the listening TCP socket; 100 also owns
	// the established TCP connection.
	for _, pid := range []string{"100", "101"} {
		dir := filepath.Join(root, "proc", pid, "fd")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("socket:[12345]", filepath.Join(root, "proc/100/fd/3")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("socket:[12346]", filepath.Join(root, "proc/100/fd/4")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("socket:[12345]", filepath.Join(root, "proc/101/fd/7")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("pipe:[999]", filepath.Join(root, "proc/101/fd/8")); err != nil {
		t.Fatal(err)
	}

	c := newCollector(Options{Root: root, DisableCommands: true})
	c.g.AddNode(&model.Node{ID: "proc:100", Kind: "process", Group: model.GroupProcesses, Label: "sshd",
		Attrs: map[string]string{"pid": "100", "uid": "0", "user": "root"}})
	c.g.AddNode(&model.Node{ID: "proc:101", Kind: "process", Group: model.GroupProcesses, Label: "sshd-worker",
		Attrs: map[string]string{"pid": "101", "uid": "0", "user": "root"}})
	c.g.AddNode(&model.Node{ID: "unit:demo.socket", Kind: "socket", Group: model.GroupServices, Label: "demo.socket",
		Attrs: map[string]string{"listen_stream": "127.0.0.1:8080"}})
	c.g.AddNode(&model.Node{ID: "unit:demo-unix.socket", Kind: "socket", Group: model.GroupServices, Label: "demo-unix.socket",
		Attrs: map[string]string{"listen_stream": "/run/demo.sock"}})
	c.collectSockets()

	tcp := c.g.Node("sock:tcp:12345")
	if tcp == nil || tcp.Kind != "netsocket" || tcp.Group != model.GroupSockets {
		t.Fatalf("tcp listener node = %+v", tcp)
	}
	if tcp.Label != "tcp 127.0.0.1:8080" || tcp.Attrs["state"] != "LISTEN" || tcp.Attrs["local_address"] != "127.0.0.1" || tcp.Attrs["local_port"] != "8080" {
		t.Errorf("tcp listener = label %q attrs %+v", tcp.Label, tcp.Attrs)
	}
	if tcp.Attrs["protocol"] != "tcp" || tcp.Attrs["family"] != "IPv4" || tcp.Attrs["user"] != "root" {
		t.Errorf("tcp listener identity attrs = %+v", tcp.Attrs)
	}
	if tcp.Attrs["owner_pids"] != "100, 101" || tcp.Attrs["process_count"] != "2" || !strings.Contains(tcp.Subtitle, "pid 100, 101") {
		t.Errorf("tcp listener ownership = subtitle %q attrs %+v", tcp.Subtitle, tcp.Attrs)
	}

	est := c.g.Node("sock:tcp:12346")
	if est == nil || est.Attrs["state"] != "ESTABLISHED" || est.Attrs["local_port"] != "8080" || est.Attrs["remote_address"] != "127.0.0.1" || est.Attrs["remote_port"] != "50000" || est.Attrs["user"] != "alice" {
		t.Fatalf("established socket = %+v", est)
	}
	if !strings.Contains(est.Label, "→ 127.0.0.1:50000") {
		t.Errorf("established label = %q", est.Label)
	}

	v6 := c.g.Node("sock:tcp:12347")
	if v6 == nil || v6.Attrs["family"] != "IPv6" || v6.Attrs["local_address"] != "::" || v6.Attrs["local_port"] != "80" || v6.Attrs["state"] != "LISTEN" {
		t.Errorf("tcp6 listener = %+v", v6)
	}
	udp := c.g.Node("sock:udp:12348")
	if udp == nil || udp.Attrs["state"] != "UNCONN" || udp.Attrs["local_port"] != "5353" || udp.Attrs["owner_pids"] != "" {
		t.Errorf("udp socket = %+v", udp)
	}
	if raw := c.g.Node("sock:raw:12353"); raw == nil || raw.Attrs["protocol"] != "raw" {
		t.Errorf("raw socket = %+v", raw)
	}
	unix := c.g.Node("sock:unix:12349")
	if unix == nil || unix.Label != "unix /run/demo.sock" || unix.Attrs["state"] != "LISTEN" || unix.Attrs["socket_type"] != "stream" {
		t.Errorf("unix socket = %+v", unix)
	}
	abstract := c.g.Node("sock:unix:12350")
	if abstract == nil || abstract.Label != "unix @demo-abstract" || abstract.Attrs["socket_type"] != "dgram" {
		t.Errorf("abstract unix socket = %+v", abstract)
	}
	if nl := c.g.Node("sock:netlink:12351"); nl == nil || nl.Attrs["protocol"] != "netlink" || nl.Attrs["family"] != "Netlink" {
		t.Errorf("netlink socket = %+v", nl)
	}
	if pk := c.g.Node("sock:packet:12352"); pk == nil || pk.Attrs["protocol"] != "packet" || pk.Attrs["ifindex"] != "2" {
		t.Errorf("packet socket = %+v", pk)
	}

	hasEdge := func(from, to, kind string) bool {
		for _, e := range c.g.OutEdges(from) {
			if e.To == to && e.Kind == kind && e.Class == model.ClassData {
				return true
			}
		}
		return false
	}
	for _, from := range []string{"proc:100", "proc:101"} {
		if !hasEdge(from, "sock:tcp:12345", "process-socket") {
			t.Errorf("missing ownership edge %s -> sock:tcp:12345", from)
		}
	}
	if !hasEdge("proc:100", "sock:tcp:12346", "process-socket") {
		t.Errorf("missing established socket owner edge")
	}
	if !hasEdge("unit:demo.socket", "sock:tcp:12345", "systemd-socket") {
		t.Errorf("missing systemd socket -> tcp listener edge")
	}
	if !hasEdge("unit:demo-unix.socket", "sock:unix:12349", "systemd-socket") {
		t.Errorf("missing systemd socket -> unix listener edge")
	}
	// Pipe symlink must not create an owner link.
	if hasEdge("proc:101", "sock:tcp:12346", "process-socket") {
		t.Errorf("only process 100 owns established socket")
	}
}

func TestSocketAddressHelpers(t *testing.T) {
	if addr, port, ok := decodeProcNetAddr("0100007F:1F90", false); !ok || addr != "127.0.0.1" || port != 8080 {
		t.Errorf("IPv4 decode = %q/%d/%v", addr, port, ok)
	}
	if addr, port, ok := decodeProcNetAddr("00000000000000000000000001000000:0050", true); !ok || addr != "::1" || port != 80 {
		t.Errorf("IPv6 decode = %q/%d/%v", addr, port, ok)
	}
	if st := inetSocketState("udp", "07"); st != "UNCONN" {
		t.Errorf("udp state = %q", st)
	}
	if st := inetSocketState("tcp", "0A"); st != "LISTEN" {
		t.Errorf("tcp state = %q", st)
	}
	if st := inetSocketState("tcp", "06"); st != "TIME_WAIT" {
		t.Errorf("tcp state 06 = %q", st)
	}
}
