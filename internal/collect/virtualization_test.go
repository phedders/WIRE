package collect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wire/internal/model"
)

func writeVirtFakeCmd(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestLibvirtVirtualMachineDiscovery(t *testing.T) {
	dir := t.TempDir()
	writeVirtFakeCmd(t, dir, "virsh", `case "$1" in
list)
cat <<'EOF'
 Id   Name     State
-----------------------
 1    win10    running
 -    debian   shut off
EOF
;;
dumpxml)
cat <<'EOF'
<domain type='kvm'>
  <name>win10</name>
  <uuid>11111111-2222-3333-4444-555555555555</uuid>
  <title>Windows workstation</title>
  <memory unit='KiB'>8388608</memory>
  <currentMemory unit='KiB'>4194304</currentMemory>
  <vcpu>4</vcpu>
  <os><type arch='x86_64'>hvm</type></os>
  <devices>
    <disk type='file' device='disk'>
      <driver name='qemu' type='qcow2'/>
      <source file='/dev/sda'/>
      <target dev='vda' bus='virtio'/>
    </disk>
    <interface type='network'>
      <source network='default'/>
      <mac address='52:54:00:aa:bb:cc'/>
      <target dev='vnet0'/>
      <model type='virtio'/>
    </interface>
    <graphics type='spice'/>
  </devices>
</domain>
EOF
;;
esac`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	c := newCollector(Options{})
	c.g.AddNode(&model.Node{ID: "blk:sda", Kind: "disk", Group: model.GroupStorage, Label: "sda",
		Attrs: map[string]string{"dev": "/dev/sda"}})
	c.g.AddNode(&model.Node{ID: "net:vnet0", Kind: "netdev", Group: model.GroupNetwork, Label: "vnet0"})
	c.g.AddNode(&model.Node{ID: "proc:900", Kind: "process", Group: model.GroupProcesses, Label: "qemu-system-x86_64",
		Attrs: map[string]string{"command": "/usr/bin/qemu-system-x86_64 -name guest=win10,debug-threads=on -enable-kvm"}})
	c.collectVirtualization()

	vm := c.g.Node("vm:libvirt:win10")
	if vm == nil || vm.Kind != "vm" || vm.Group != model.GroupVirtualization {
		t.Fatalf("libvirt VM node = %+v", vm)
	}
	if vm.Attrs["runtime"] != "libvirt" || vm.Attrs["state"] != "running" || vm.Attrs["uuid"] != "11111111-2222-3333-4444-555555555555" {
		t.Errorf("VM attrs = %+v", vm.Attrs)
	}
	if vm.Attrs["vcpus"] != "4" || vm.Attrs["memory"] != "8.00G" || vm.Attrs["domain_type"] != "kvm" {
		t.Errorf("VM resource attrs = %+v", vm.Attrs)
	}
	if !strings.Contains(vm.Attrs["disks"], "vda=/dev/sda") || !strings.Contains(vm.Attrs["interfaces"], "vnet0") {
		t.Errorf("VM disk/interface attrs = %+v", vm.Attrs)
	}
	// A shut-off VM still appears as a node.
	debian := c.g.Node("vm:libvirt:debian")
	if debian == nil || debian.Status != "shut off" {
		t.Errorf("shut-off VM = %+v", debian)
	}

	hasEdge := func(from, to, kind string) bool {
		for _, e := range c.g.OutEdges(from) {
			if e.To == to && e.Kind == kind && e.Class == model.ClassData {
				return true
			}
		}
		return false
	}
	for _, tc := range []struct{ from, to, kind string }{
		{"blk:sda", "vm:libvirt:win10", "vm-disk"},
		{"net:vnet0", "vm:libvirt:win10", "vm-net"},
		{"proc:900", "vm:libvirt:win10", "vm-process"},
	} {
		if !hasEdge(tc.from, tc.to, tc.kind) {
			t.Errorf("missing %s edge %s -> %s", tc.kind, tc.from, tc.to)
		}
	}
}

func TestContainerRuntimeDiscovery(t *testing.T) {
	dir := t.TempDir()
	dockerID := strings.Repeat("a", 64)
	podmanID := strings.Repeat("b", 64)
	writeVirtFakeCmd(t, dir, "docker", `cat <<'EOF'
{"ID":"`+dockerID+`","Names":"/web","Image":"nginx:latest","Command":"nginx -g daemon off;","State":"running","Status":"Up 2 hours","Ports":"0.0.0.0:8080->80/tcp","Networks":"bridge","Mounts":"/srv/html:/usr/share/nginx/html","Size":"12MB"}
{"ID":"shortid","Names":"job","Image":"alpine","State":"exited","Status":"Exited (0) 3 hours ago","Networks":"mynet"}
EOF`)
	writeVirtFakeCmd(t, dir, "podman", `cat <<'EOF'
[{"Id":"`+podmanID+`","Names":["api"],"Image":"ghcr.io/example/api","Command":"/app","State":"running","Status":"Up 1 hour","Ports":[{"host_ip":"127.0.0.1","host_port":9000,"container_port":8080,"protocol":"tcp"}],"Networks":["podman"],"PodName":"backend","Mounts":[{"Source":"/data","Destination":"/app/data"}]}]
EOF`)
	writeVirtFakeCmd(t, dir, "incus", `cat <<'EOF'
[
 {"name":"ct1","type":"container","status":"Running","architecture":"x86_64","project":"default","profiles":["default"],
  "config":{"image.os":"Ubuntu","image.release":"24.04"},
  "state":{"pid":200,"processes":5,"memory":{"usage":104857600},"network":{"eth0":{"addresses":[{"family":"inet","address":"10.1.2.3"},{"family":"inet6","address":"fd00::3"}]}}}},
 {"name":"vm1","type":"virtual-machine","status":"Running","config":{"image.os":"Debian"},"state":{"pid":201}}
]
EOF`)
	writeVirtFakeCmd(t, dir, "lxc", `cat <<'EOF'
[{"name":"lxdct","type":"container","status":"Running","config":{"image.os":"Alpine"}}]
EOF`)
	writeVirtFakeCmd(t, dir, "lxc-ls", `cat <<'EOF'
NAME   STATE    AUTOSTART GROUPS IPV4       IPV6 UNPRIVILEGED
lxdct  RUNNING  0         -      10.0.0.9   -    false
lxcct  RUNNING  1         -      10.0.0.10  -    true
EOF`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	c := newCollector(Options{})
	c.g.AddNode(&model.Node{ID: "net:docker0", Kind: "netdev", Group: model.GroupNetwork, Label: "docker0"})
	c.g.AddNode(&model.Node{ID: "net:podman0", Kind: "netdev", Group: model.GroupNetwork, Label: "podman0"})
	c.g.AddNode(&model.Node{ID: "proc:100", Kind: "process", Group: model.GroupProcesses, Label: "nginx",
		Attrs: map[string]string{"ppid": "1", "cgroup": "/system.slice/docker-" + dockerID + ".scope"}})
	c.g.AddNode(&model.Node{ID: "proc:101", Kind: "process", Group: model.GroupProcesses, Label: "nginx-worker",
		Attrs: map[string]string{"ppid": "100", "cgroup": "/system.slice/docker-" + dockerID + ".scope"}})
	c.g.AddNode(&model.Node{ID: "proc:200", Kind: "process", Group: model.GroupProcesses, Label: "init",
		Attrs: map[string]string{"ppid": "1", "cgroup": "/lxc.payload.ct1/init.scope"}})
	c.g.AddNode(&model.Node{ID: "proc:201", Kind: "process", Group: model.GroupProcesses, Label: "qemu-system-x86_64",
		Attrs: map[string]string{"ppid": "1"}})
	c.g.AddNode(&model.Node{ID: "proc:300", Kind: "process", Group: model.GroupProcesses, Label: "lxd-init",
		Attrs: map[string]string{"ppid": "1", "cgroup": "/lxc.payload.lxdct/init.scope"}})
	c.collectVirtualization()

	web := c.g.Node("container:docker:web")
	if web == nil || web.Kind != "container" || web.Group != model.GroupVirtualization {
		t.Fatalf("docker container = %+v", web)
	}
	if web.Attrs["runtime"] != "docker" || web.Attrs["container_id"] != dockerID || web.Attrs["image"] != "nginx:latest" || web.Attrs["state"] != "running" {
		t.Errorf("docker attrs = %+v", web.Attrs)
	}
	if web.Attrs["process_count"] != "1" {
		t.Errorf("docker process_count = %q, want 1 root process", web.Attrs["process_count"])
	}
	if c.g.Node("container:docker:job") == nil {
		t.Errorf("stopped docker container missing")
	}
	api := c.g.Node("container:podman:api")
	if api == nil || api.Attrs["runtime"] != "podman" || api.Attrs["pod_name"] != "backend" || api.Attrs["container_id"] != podmanID {
		t.Fatalf("podman container = %+v", api)
	}
	if !strings.Contains(api.Attrs["ports"], "127.0.0.1:9000->8080/tcp") || !strings.Contains(api.Attrs["mounts"], "/data:/app/data") {
		t.Errorf("podman ports/mounts = %+v", api.Attrs)
	}

	ct1 := c.g.Node("container:incus:ct1")
	if ct1 == nil || ct1.Attrs["runtime"] != "incus" || ct1.Attrs["os"] != "Ubuntu" || ct1.Attrs["ipv4"] != "10.1.2.3" || ct1.Attrs["ipv6"] != "fd00::3" {
		t.Fatalf("incus container = %+v", ct1)
	}
	if ct1.Attrs["memory_usage"] != "100M" || ct1.Attrs["process_count"] != "1" {
		t.Errorf("incus resource attrs = %+v", ct1.Attrs)
	}
	vm1 := c.g.Node("vm:incus:vm1")
	if vm1 == nil || vm1.Kind != "vm" || vm1.Attrs["runtime"] != "incus" {
		t.Fatalf("incus VM = %+v", vm1)
	}
	lxdct := c.g.Node("container:lxd:lxdct")
	if lxdct == nil || lxdct.Attrs["runtime"] != "lxd" {
		t.Fatalf("lxd container = %+v", lxdct)
	}
	lxcct := c.g.Node("container:lxc:lxcct")
	if lxcct == nil || lxcct.Attrs["runtime"] != "lxc" || lxcct.Attrs["ipv4"] != "10.0.0.10" || lxcct.Attrs["unprivileged"] != "true" {
		t.Fatalf("legacy lxc container = %+v", lxcct)
	}
	// lxc-ls duplicates an LXD container; the LXD node is kept only once.
	if c.g.Node("container:lxc:lxdct") != nil {
		t.Errorf("lxc-ls duplicated LXD container lxdct")
	}

	hasEdge := func(from, to, kind string) bool {
		for _, e := range c.g.OutEdges(from) {
			if e.To == to && e.Kind == kind && e.Class == model.ClassData {
				return true
			}
		}
		return false
	}
	for _, tc := range []struct{ from, to, kind string }{
		{"container:docker:web", "proc:100", "container-process"},
		{"net:docker0", "container:docker:web", "container-net"},
		{"net:podman0", "container:podman:api", "container-net"},
		{"container:incus:ct1", "proc:200", "container-process"},
		{"proc:201", "vm:incus:vm1", "vm-process"},
		{"container:lxd:lxdct", "proc:300", "container-process"},
	} {
		if !hasEdge(tc.from, tc.to, tc.kind) {
			t.Errorf("missing %s edge %s -> %s", tc.kind, tc.from, tc.to)
		}
	}
	if hasEdge("container:docker:web", "proc:101", "container-process") {
		t.Errorf("container should link only root processes, not children")
	}
}

func TestVirtualizationDisabledCommandsAndParsers(t *testing.T) {
	dir := t.TempDir()
	writeVirtFakeCmd(t, dir, "docker", `echo '{"ID":"abc","Names":"x"}'; exit 99`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	c := newCollector(Options{DisableCommands: true})
	c.collectVirtualization()
	if len(c.g.Nodes) != 0 || len(c.g.Warnings) != 0 {
		t.Errorf("--no-commands should skip virtualization: nodes=%d warnings=%v", len(c.g.Nodes), c.g.Warnings)
	}

	domains := parseVirshList([]byte(" Id   Name       State\n-----------------------\n 1    web        running\n -    db         shut off\n"))
	if len(domains) != 2 || domains[0].name != "web" || domains[0].state != "running" || domains[1].state != "shut off" {
		t.Errorf("parseVirshList = %+v", domains)
	}
	if !hasQEMUGuest("/usr/bin/qemu-system-x86_64 -name guest=win10,debug-threads=on", "win10") {
		t.Errorf("hasQEMUGuest did not match guest= form")
	}
	if !hasQEMUGuest("/usr/bin/qemu-system-x86_64 -name win10", "win10") {
		t.Errorf("hasQEMUGuest did not match -name form")
	}
	if hasQEMUGuest("/usr/bin/qemu-system-x86_64 -name guest=win10", "win1") {
		t.Errorf("hasQEMUGuest matched prefix")
	}
	if got := libvirtMemoryBytes("1048576", "KiB"); got != 1024*1024*1024 {
		t.Errorf("libvirtMemoryBytes = %d", got)
	}
}
