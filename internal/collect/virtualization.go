package collect

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"wire/internal/model"
)

// collectVirtualization explores libvirt virtual machines and container
// engines (Docker, Podman, Incus, LXD and legacy LXC). Every runtime is an
// optional userspace helper: only the live root runs commands, and
// --no-commands disables all of them.
func (c *collector) collectVirtualization() {
	c.collectLibvirt()
	c.collectDocker()
	c.collectPodman()
	c.collectIncus()
	c.collectLXD()
	c.collectLegacyLXC()
}

func setVirtAttr(attrs map[string]string, k, v string) {
	if v = strings.TrimSpace(v); v != "" {
		attrs[k] = v
	}
}

func virtNodeID(kind, runtime, name string) string {
	prefix := "container"
	if kind == "vm" {
		prefix = "vm"
	}
	return prefix + ":" + runtime + ":" + sanitizeID(name)
}

func (c *collector) addVirtNode(kind, runtime, name string, attrs map[string]string, subtitle string) *model.Node {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	if attrs == nil {
		attrs = map[string]string{}
	}
	setVirtAttr(attrs, "runtime", runtime)
	setVirtAttr(attrs, "state", firstNonEmpty(attrs["state"], attrs["status"]))
	setVirtAttr(attrs, "status", firstNonEmpty(attrs["status"], attrs["state"]))
	label := name
	id := virtNodeID(kind, runtime, name)
	title := "container " + name + " (" + runtime + ")"
	if kind == "vm" {
		title = "virtual machine " + name + " (" + runtime + ")"
	}
	state := firstNonEmpty(attrs["state"], "unknown")
	if subtitle == "" {
		subtitle = joinNonEmpty(" · ", runtime, state)
	}
	return c.g.AddNode(&model.Node{
		ID:       id,
		Kind:     kind,
		Group:    model.GroupVirtualization,
		Label:    label,
		Title:    title,
		Subtitle: subtitle,
		Status:   state,
		Attrs:    attrs,
	})
}

// ---- generic JSON helpers ----

func decodeJSONObjects(b []byte) ([]map[string]any, error) {
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return nil, nil
	}
	if b[0] == '[' {
		var arr []map[string]any
		if err := json.Unmarshal(b, &arr); err != nil {
			return nil, err
		}
		return arr, nil
	}
	var out []map[string]any
	dec := json.NewDecoder(bytes.NewReader(b))
	for {
		var obj map[string]any
		err := dec.Decode(&obj)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if obj != nil {
			out = append(out, obj)
		}
	}
	return out, nil
}

func jsonLookup(m map[string]any, keys ...string) (any, bool) {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			return v, true
		}
	}
	for _, k := range keys {
		for mk, v := range m {
			if strings.EqualFold(mk, k) {
				return v, true
			}
		}
	}
	return nil, false
}

func jsonStringValue(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	case bool:
		return strconv.FormatBool(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	case json.Number:
		return t.String()
	case []any:
		var parts []string
		for _, x := range t {
			if s := jsonStringValue(x); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		return ""
	}
	return fmt.Sprint(v)
}

func jsonStr(m map[string]any, keys ...string) string {
	if v, ok := jsonLookup(m, keys...); ok {
		return jsonStringValue(v)
	}
	return ""
}

func jsonMap(m map[string]any, keys ...string) map[string]any {
	if v, ok := jsonLookup(m, keys...); ok {
		if mm, ok := v.(map[string]any); ok {
			return mm
		}
	}
	return nil
}

func jsonStrings(v any) []string {
	var out []string
	add := func(s string) {
		for _, part := range strings.Split(s, ",") {
			if part = strings.TrimSpace(strings.TrimPrefix(part, "/")); part != "" {
				out = append(out, part)
			}
		}
	}
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			switch y := x.(type) {
			case string:
				add(y)
			case map[string]any:
				if s := firstJSON(y, "name", "Name", "id", "Id"); s != "" {
					add(s)
				}
			default:
				if s := jsonStringValue(x); s != "" {
					add(s)
				}
			}
		}
	case string:
		add(t)
	}
	return out
}

func firstJSON(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := jsonStr(m, k); s != "" {
			return s
		}
	}
	return ""
}

func jsonIntValue(v any) int64 {
	switch t := v.(type) {
	case float64:
		return int64(t)
	case int:
		return int64(t)
	case int64:
		return t
	case json.Number:
		n, _ := t.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(t), 10, 64)
		return n
	}
	return 0
}

func jsonInt(m map[string]any, keys ...string) int64 {
	if v, ok := jsonLookup(m, keys...); ok {
		return jsonIntValue(v)
	}
	return 0
}

func jsonBoolStr(m map[string]any, keys ...string) string {
	v, ok := jsonLookup(m, keys...)
	if !ok {
		return ""
	}
	switch t := v.(type) {
	case bool:
		return strconv.FormatBool(t)
	case string:
		return t
	}
	return ""
}

// ---- libvirt VMs ----

type libvirtDomainXML struct {
	Type        string `xml:"type,attr"`
	Name        string `xml:"name"`
	UUID        string `xml:"uuid"`
	Title       string `xml:"title"`
	Description string `xml:"description"`
	Memory      struct {
		Unit  string `xml:"unit,attr"`
		Value string `xml:",chardata"`
	} `xml:"memory"`
	CurrentMemory struct {
		Unit  string `xml:"unit,attr"`
		Value string `xml:",chardata"`
	} `xml:"currentMemory"`
	VCPU string `xml:"vcpu"`
	OS   struct {
		Type struct {
			Arch  string `xml:"arch,attr"`
			Value string `xml:",chardata"`
		} `xml:"type"`
	} `xml:"os"`
	Devices struct {
		Disks []struct {
			Type   string `xml:"type,attr"`
			Device string `xml:"device,attr"`
			Source struct {
				File string `xml:"file,attr"`
				Dev  string `xml:"dev,attr"`
				Name string `xml:"name,attr"`
			} `xml:"source"`
			Target struct {
				Dev string `xml:"dev,attr"`
				Bus string `xml:"bus,attr"`
			} `xml:"target"`
			Driver struct {
				Name string `xml:"name,attr"`
				Type string `xml:"type,attr"`
			} `xml:"driver"`
			ReadOnly *struct{} `xml:"readonly"`
		} `xml:"disk"`
		Interfaces []struct {
			Type   string `xml:"type,attr"`
			Source struct {
				Network string `xml:"network,attr"`
				Bridge  string `xml:"bridge,attr"`
				Dev     string `xml:"dev,attr"`
			} `xml:"source"`
			Target struct {
				Dev string `xml:"dev,attr"`
			} `xml:"target"`
			MAC struct {
				Address string `xml:"address,attr"`
			} `xml:"mac"`
			Model struct {
				Type string `xml:"type,attr"`
			} `xml:"model"`
		} `xml:"interface"`
		Graphics []struct {
			Type string `xml:"type,attr"`
		} `xml:"graphics"`
	} `xml:"devices"`
}

type libvirtDiskRef struct {
	target string
	source string
	dev    string
	bus    string
}

type libvirtNicRef struct {
	target  string
	network string
	bridge  string
	mac     string
}

type virshDomain struct {
	name  string
	id    string
	state string
}

func isVirtRuleLine(s string) bool {
	hasDash := false
	for _, r := range s {
		if r == '-' {
			hasDash = true
			continue
		}
		if r != ' ' && r != '\t' {
			return false
		}
	}
	return hasDash
}

func parseVirshList(out []byte) []virshDomain {
	var domains []virshDomain
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || isVirtRuleLine(line) {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 3 || strings.EqualFold(f[0], "Id") || strings.EqualFold(f[1], "Name") {
			continue
		}
		if f[0] != "-" {
			if _, err := strconv.Atoi(f[0]); err != nil {
				continue
			}
		}
		domains = append(domains, virshDomain{name: f[1], id: f[0], state: strings.Join(f[2:], " ")})
	}
	return domains
}

func libvirtMemoryBytes(value, unit string) uint64 {
	n, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return 0
	}
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "", "kib", "k":
		return n * 1024
	case "mib", "m":
		return n * 1024 * 1024
	case "gib", "g":
		return n * 1024 * 1024 * 1024
	case "tib", "t":
		return n * 1024 * 1024 * 1024 * 1024
	case "bytes", "b":
		return n
	}
	return n * 1024
}

func (c *collector) collectLibvirt() {
	if !c.haveCmd("virsh") {
		return
	}
	out, err := c.runCmd("virsh", "list", "--all")
	if err != nil {
		c.g.Warn("libvirt VM discovery failed (%v); libvirt domains are unavailable.", err)
		return
	}
	domains := parseVirshList(out)
	c.g.Source("virsh list --all / dumpxml (libvirt VMs)")
	for _, d := range domains {
		attrs := map[string]string{"runtime": "libvirt", "state": d.state, "status": d.state}
		setVirtAttr(attrs, "id", d.id)
		var disks []libvirtDiskRef
		var nics []libvirtNicRef
		if xmlOut, err := c.runCmd("virsh", "dumpxml", d.name); err == nil && len(bytes.TrimSpace(xmlOut)) > 0 {
			var dom libvirtDomainXML
			if err := xml.Unmarshal(xmlOut, &dom); err != nil {
				c.g.Warn("Could not parse libvirt XML for %s: %v", d.name, err)
			} else {
				setVirtAttr(attrs, "uuid", dom.UUID)
				setVirtAttr(attrs, "domain_type", dom.Type)
				setVirtAttr(attrs, "os_type", dom.OS.Type.Value)
				setVirtAttr(attrs, "arch", dom.OS.Type.Arch)
				setVirtAttr(attrs, "vcpus", dom.VCPU)
				setVirtAttr(attrs, "title", dom.Title)
				setVirtAttr(attrs, "description", dom.Description)
				if mem := libvirtMemoryBytes(dom.Memory.Value, dom.Memory.Unit); mem > 0 {
					setVirtAttr(attrs, "memory", humanSize(mem))
				}
				if mem := libvirtMemoryBytes(dom.CurrentMemory.Value, dom.CurrentMemory.Unit); mem > 0 {
					setVirtAttr(attrs, "current_memory", humanSize(mem))
				}
				var diskSummaries, nicSummaries, graphics []string
				for _, dk := range dom.Devices.Disks {
					source := firstNonEmpty(dk.Source.Dev, dk.Source.File, dk.Source.Name)
					target := dk.Target.Dev
					bus := dk.Target.Bus
					kind := firstNonEmpty(dk.Device, dk.Type)
					summary := target
					if summary == "" {
						summary = kind
					}
					if source != "" {
						summary += "=" + source
					}
					if bus != "" {
						summary += " (" + bus + ")"
					}
					if dk.ReadOnly != nil {
						summary += " [ro]"
					}
					diskSummaries = append(diskSummaries, summary)
					disks = append(disks, libvirtDiskRef{target: target, source: source, dev: dk.Source.Dev, bus: bus})
				}
				for _, n := range dom.Devices.Interfaces {
					target := firstNonEmpty(n.Target.Dev, n.Source.Dev)
					net := firstNonEmpty(n.Source.Network, n.Source.Bridge)
					summary := target
					if summary == "" {
						summary = n.Type
					}
					if net != "" {
						summary += " → " + net
					}
					if n.MAC.Address != "" {
						summary += " [" + n.MAC.Address + "]"
					}
					nicSummaries = append(nicSummaries, summary)
					nics = append(nics, libvirtNicRef{
						target:  target,
						network: n.Source.Network,
						bridge:  n.Source.Bridge,
						mac:     n.MAC.Address,
					})
				}
				for _, g := range dom.Devices.Graphics {
					if g.Type != "" {
						graphics = append(graphics, g.Type)
					}
				}
				setVirtAttr(attrs, "disks", strings.Join(diskSummaries, "; "))
				setVirtAttr(attrs, "interfaces", strings.Join(nicSummaries, "; "))
				setVirtAttr(attrs, "graphics", strings.Join(graphics, ", "))
			}
		}
		vcpuText := ""
		if attrs["vcpus"] != "" {
			vcpuText = attrs["vcpus"] + " vCPU"
		}
		subtitle := joinNonEmpty(" · ", "libvirt", d.state, attrs["domain_type"], attrs["memory"], vcpuText)
		node := c.addVirtNode("vm", "libvirt", d.name, attrs, subtitle)
		if node == nil {
			continue
		}
		for _, dk := range disks {
			blk := c.findStorageByPath(firstNonEmpty(dk.dev, dk.source))
			if blk == nil {
				continue
			}
			label := "VM disk"
			if dk.target != "" {
				label = "VM disk " + dk.target
			}
			c.g.AddEdge(blk.ID, node.ID, label, model.ClassData, "vm-disk")
		}
		for _, nic := range nics {
			for _, name := range []string{nic.target, nic.bridge} {
				if nd := c.findNetdev(name); nd != nil {
					label := "VM interface"
					if nic.target != "" {
						label = "VM interface " + nic.target
					}
					c.g.AddEdge(nd.ID, node.ID, label, model.ClassData, "vm-net")
					break
				}
			}
		}
		c.linkVMProcess(node.ID, d.name)
	}
}

func (c *collector) linkVMProcess(vmID, vmName string) {
	if vmName == "" {
		return
	}
	for _, p := range c.g.Nodes {
		if p.Kind != "process" {
			continue
		}
		cmd := p.Attrs["command"]
		comm := p.Attrs["comm"]
		if hasQEMUGuest(cmd, vmName) || (strings.HasPrefix(comm, "qemu") && hasQEMUGuest(cmd, vmName)) {
			c.g.AddEdge(p.ID, vmID, "runs", model.ClassData, "vm-process")
		}
	}
}

func hasQEMUGuest(cmd, name string) bool {
	if cmd == "" || name == "" {
		return false
	}
	tokens := strings.Fields(cmd)
	for i := 0; i < len(tokens); i++ {
		tok := strings.TrimRight(tokens[i], "\x00")
		if strings.HasPrefix(tok, "guest=") {
			guest := strings.Split(strings.TrimPrefix(tok, "guest="), ",")[0]
			if guest == name {
				return true
			}
		}
		if tok == "-name" && i+1 < len(tokens) {
			val := strings.Split(strings.TrimRight(tokens[i+1], "\x00"), ",")[0]
			val = strings.TrimPrefix(val, "guest=")
			if val == name {
				return true
			}
		}
	}
	return false
}

// ---- Docker ----

func (c *collector) collectDocker() {
	if !c.haveCmd("docker") {
		return
	}
	out, err := c.runCmd("docker", "ps", "-a", "--no-trunc", "--format", "{{json .}}")
	if err != nil {
		c.g.Warn("Docker container discovery failed (%v); Docker containers are unavailable.", err)
		return
	}
	objs, err := decodeJSONObjects(out)
	if err != nil {
		c.g.Warn("Could not parse docker ps JSON: %v", err)
		return
	}
	c.g.Source("docker ps -a (Docker containers)")
	for _, o := range objs {
		id := jsonStr(o, "ID", "Id")
		names := jsonStrings(o["Names"])
		if len(names) == 0 && jsonStr(o, "Name") != "" {
			names = jsonStrings(o["Name"])
		}
		name := ""
		if len(names) > 0 {
			name = names[0]
		}
		if name == "" {
			name = shortID(id, 12)
		}
		state := strings.ToLower(firstNonEmpty(jsonStr(o, "State"), jsonStr(o, "Status")))
		status := jsonStr(o, "Status")
		attrs := map[string]string{
			"runtime":      "docker",
			"container_id": id,
			"state":        state,
			"status":       firstNonEmpty(status, state),
		}
		setVirtAttr(attrs, "image", jsonStr(o, "Image"))
		setVirtAttr(attrs, "command", jsonStr(o, "Command"))
		setVirtAttr(attrs, "ports", jsonStr(o, "Ports"))
		setVirtAttr(attrs, "mounts", jsonStr(o, "Mounts"))
		setVirtAttr(attrs, "networks", jsonStr(o, "Networks"))
		setVirtAttr(attrs, "size", jsonStr(o, "Size"))
		setVirtAttr(attrs, "created", firstNonEmpty(jsonStr(o, "CreatedAt", "RunningFor"), jsonStr(o, "Created")))
		if len(names) > 1 {
			setVirtAttr(attrs, "names", strings.Join(names, ", "))
		}
		sub := joinNonEmpty(" · ", "docker", state, jsonStr(o, "Image"))
		node := c.addVirtNode("container", "docker", name, attrs, sub)
		if node == nil {
			continue
		}
		if id != "" {
			c.linkContainerProcesses(node.ID, id)
		}
		c.linkContainerNetworks(node.ID, "docker", parseCSVList(jsonStr(o, "Networks")))
	}
}

// ---- Podman ----

func (c *collector) collectPodman() {
	if !c.haveCmd("podman") {
		return
	}
	out, err := c.runCmd("podman", "ps", "-a", "--format", "json")
	if err != nil {
		// Older Podman releases do not support a JSON array; try per-line
		// Go-template JSON instead.
		out, err = c.runCmd("podman", "ps", "-a", "--format", "{{json .}}")
	}
	if err != nil {
		c.g.Warn("Podman container discovery failed (%v); Podman containers are unavailable.", err)
		return
	}
	objs, err := decodeJSONObjects(out)
	if err != nil {
		c.g.Warn("Could not parse podman ps JSON: %v", err)
		return
	}
	c.g.Source("podman ps -a (Podman containers)")
	for _, o := range objs {
		id := firstJSON(o, "Id", "ID", "Id")
		names := jsonStrings(o["Names"])
		if len(names) == 0 {
			names = jsonStrings(o["Name"])
		}
		name := ""
		if len(names) > 0 {
			name = names[0]
		}
		if name == "" {
			name = shortID(id, 12)
		}
		state := strings.ToLower(firstNonEmpty(jsonStr(o, "State"), jsonStr(o, "Status")))
		status := jsonStr(o, "Status")
		attrs := map[string]string{
			"runtime":      "podman",
			"container_id": id,
			"state":        state,
			"status":       firstNonEmpty(status, state),
		}
		setVirtAttr(attrs, "image", jsonStr(o, "Image"))
		setVirtAttr(attrs, "command", jsonStr(o, "Command"))
		setVirtAttr(attrs, "ports", formatPortValue(o["Ports"]))
		if s := formatContainerMounts(o["Mounts"]); s != "" {
			setVirtAttr(attrs, "mounts", s)
		}
		if s := strings.Join(jsonStrings(o["Networks"]), ", "); s != "" {
			setVirtAttr(attrs, "networks", s)
		}
		setVirtAttr(attrs, "size", jsonStr(o, "Size"))
		setVirtAttr(attrs, "pod", jsonStr(o, "Pod"))
		setVirtAttr(attrs, "pod_name", jsonStr(o, "PodName"))
		setVirtAttr(attrs, "created", firstNonEmpty(jsonStr(o, "CreatedAt", "Created"), jsonStr(o, "CreatedAt")))
		if len(names) > 1 {
			setVirtAttr(attrs, "names", strings.Join(names, ", "))
		}
		sub := joinNonEmpty(" · ", "podman", state, jsonStr(o, "Image"))
		node := c.addVirtNode("container", "podman", name, attrs, sub)
		if node == nil {
			continue
		}
		if id != "" {
			c.linkContainerProcesses(node.ID, id)
		}
		c.linkContainerNetworks(node.ID, "podman", jsonStrings(o["Networks"]))
	}
}

func parseCSVList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func formatPortValue(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	case []any:
		var parts []string
		for _, x := range t {
			if m, ok := x.(map[string]any); ok {
				ip := jsonStr(m, "host_ip", "HostIp")
				hp := firstNonEmpty(jsonStr(m, "host_port", "HostPort"), jsonNumberStr(m, "host_port", "HostPort"))
				cp := firstNonEmpty(jsonStr(m, "container_port", "ContainerPort"), jsonNumberStr(m, "container_port", "ContainerPort"))
				proto := jsonStr(m, "protocol", "Protocol")
				if cp == "" && hp == "" {
					continue
				}
				s := ""
				if ip != "" || hp != "" {
					s = joinNonEmpty(":", ip, hp)
					s += "->"
				}
				s += cp
				if proto != "" {
					s += "/" + proto
				}
				parts = append(parts, s)
			} else if s := jsonStringValue(x); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	default:
		return jsonStringValue(v)
	}
}

func jsonNumberStr(m map[string]any, keys ...string) string {
	if v, ok := jsonLookup(m, keys...); ok {
		switch t := v.(type) {
		case float64:
			if t == float64(int64(t)) {
				return strconv.FormatInt(int64(t), 10)
			}
			return strconv.FormatFloat(t, 'f', -1, 64)
		}
	}
	return ""
}

func formatContainerMounts(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case []any:
		var parts []string
		for _, x := range t {
			if m, ok := x.(map[string]any); ok {
				src := firstJSON(m, "Source", "source", "Name", "name")
				dst := firstJSON(m, "Destination", "destination", "Target", "target")
				if src == "" && dst == "" {
					continue
				}
				parts = append(parts, joinNonEmpty(":", src, dst))
			} else if s := jsonStringValue(x); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	default:
		return jsonStringValue(v)
	}
}

// ---- Incus / LXD ----

func (c *collector) collectIncus() {
	if !c.haveCmd("incus") {
		return
	}
	c.collectIncusLike("incus", "incus")
}

func (c *collector) collectLXD() {
	if !c.haveCmd("lxc") {
		return
	}
	c.collectIncusLike("lxd", "lxc")
}

func (c *collector) collectIncusLike(runtime, bin string) {
	out, err := c.runCmd(bin, "list", "--format", "json")
	if err != nil {
		out, err = c.runCmd(bin, "list", "--format=json")
	}
	if err != nil {
		c.g.Warn("%s instance discovery failed (%v); %s containers/VMs are unavailable.", runtime, err, runtime)
		return
	}
	objs, err := decodeJSONObjects(out)
	if err != nil {
		c.g.Warn("Could not parse %s list JSON: %v", runtime, err)
		return
	}
	c.g.Source(bin + " list --format json (" + runtime + " containers/VMs)")
	for _, o := range objs {
		name := jsonStr(o, "name", "Name")
		if name == "" {
			continue
		}
		typ := jsonStr(o, "type", "Type")
		kind := "container"
		lowerType := strings.ToLower(typ)
		if lowerType == "virtual-machine" || lowerType == "vm" || lowerType == "virtual_machine" {
			kind = "vm"
		}
		status := firstNonEmpty(jsonStr(o, "status", "Status"), "unknown")
		stateLower := strings.ToLower(status)
		attrs := map[string]string{
			"runtime": runtime,
			"state":   stateLower,
			"status":  status,
		}
		setVirtAttr(attrs, "type", typ)
		setVirtAttr(attrs, "architecture", jsonStr(o, "architecture", "Architecture"))
		setVirtAttr(attrs, "project", jsonStr(o, "project", "Project"))
		setVirtAttr(attrs, "location", jsonStr(o, "location", "Location"))
		setVirtAttr(attrs, "ephemeral", jsonBoolStr(o, "ephemeral", "Ephemeral"))
		setVirtAttr(attrs, "created_at", jsonStr(o, "created_at", "CreatedAt"))
		setVirtAttr(attrs, "profiles", strings.Join(jsonStrings(o["profiles"]), ", "))
		if cfg := jsonMap(o, "config", "Config"); cfg != nil {
			setVirtAttr(attrs, "os", firstJSON(cfg, "image.os", "os"))
			setVirtAttr(attrs, "release", firstJSON(cfg, "image.release", "release"))
			setVirtAttr(attrs, "image", firstJSON(cfg, "volatile.base_image", "image"))
			setVirtAttr(attrs, "cpu_limit", firstJSON(cfg, "limits.cpu", "limits_cpu"))
			setVirtAttr(attrs, "memory_limit", firstJSON(cfg, "limits.memory", "limits_memory"))
			setVirtAttr(attrs, "privileged", firstJSON(cfg, "security.privileged"))
			setVirtAttr(attrs, "nesting", firstJSON(cfg, "security.nesting"))
		}
		if devs := jsonMap(o, "devices", "Devices"); devs != nil {
			names := make([]string, 0, len(devs))
			for k := range devs {
				names = append(names, k)
			}
			sort.Strings(names)
			var summaries []string
			for _, dn := range names {
				dm, ok := devs[dn].(map[string]any)
				if !ok {
					continue
				}
				dt := jsonStr(dm, "type")
				detail := firstJSON(dm, "path", "source", "network", "pool")
				s := dn
				if dt != "" {
					s += ":" + dt
				}
				if detail != "" {
					s += "=" + detail
				}
				summaries = append(summaries, s)
			}
			setVirtAttr(attrs, "devices", strings.Join(summaries, "; "))
		}
		pids := jsonInt(o, "pid", "PID")
		var pidNode string
		if st := jsonMap(o, "state", "State"); st != nil {
			if v := jsonInt(st, "pid", "PID"); v > 0 {
				pids = v
			}
			if v := jsonInt(st, "processes", "Processes"); v > 0 {
				setVirtAttr(attrs, "processes", strconv.FormatInt(v, 10))
			}
			if mem := jsonMap(st, "memory", "Memory"); mem != nil {
				if usage := jsonInt(mem, "usage", "Usage"); usage > 0 {
					setVirtAttr(attrs, "memory_usage", humanSize(uint64(usage)))
				}
			}
			if netm := jsonMap(st, "network", "Network"); netm != nil {
				var v4, v6 []string
				ifaces := make([]string, 0, len(netm))
				for k := range netm {
					ifaces = append(ifaces, k)
				}
				sort.Strings(ifaces)
				for _, iface := range ifaces {
					im, ok := netm[iface].(map[string]any)
					if !ok {
						continue
					}
					addrs, _ := im["addresses"].([]any)
					for _, a := range addrs {
						am, ok := a.(map[string]any)
						if !ok {
							continue
						}
						fam := strings.ToLower(jsonStr(am, "family", "Family"))
						addr := jsonStr(am, "address", "Address")
						if addr == "" {
							continue
						}
						if fam == "inet" {
							v4 = append(v4, addr)
						} else if fam == "inet6" {
							v6 = append(v6, addr)
						}
					}
				}
				setVirtAttr(attrs, "ipv4", strings.Join(v4, ", "))
				setVirtAttr(attrs, "ipv6", strings.Join(v6, ", "))
			}
		}
		if pids > 0 {
			pidNode = "proc:" + strconv.FormatInt(pids, 10)
		}
		sub := joinNonEmpty(" · ", runtime, firstNonEmpty(status, kind), attrs["os"], attrs["image"])
		node := c.addVirtNode(kind, runtime, name, attrs, sub)
		if node == nil {
			continue
		}
		if pidNode != "" && c.g.Node(pidNode) != nil {
			if kind == "vm" {
				c.g.AddEdge(pidNode, node.ID, "runs", model.ClassData, "vm-process")
			} else if c.g.AddEdge(node.ID, pidNode, "runs", model.ClassData, "container-process") {
				if c.g.Node(node.ID).Attrs["process_count"] == "" {
					c.g.SetAttr(node.ID, "process_count", "1")
				}
			}
		}
		if kind == "container" {
			c.linkIncusProcesses(node.ID, runtime, name)
		}
	}
}

// ---- legacy LXC ----

func (c *collector) collectLegacyLXC() {
	if !c.haveCmd("lxc-ls") {
		return
	}
	out, err := c.runCmd("lxc-ls", "-f")
	if err != nil {
		c.g.Warn("Legacy LXC container discovery failed (%v).", err)
		return
	}
	c.g.Source("lxc-ls -f (LXC containers)")
	lines := strings.Split(string(out), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "NAME ") || strings.HasPrefix(line, "---") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 2 || strings.EqualFold(f[0], "NAME") {
			continue
		}
		name := f[0]
		if c.hasVirtContainerLabel(name) {
			continue
		}
		state := strings.ToLower(f[1])
		attrs := map[string]string{"runtime": "lxc", "state": state, "status": firstNonEmpty(f[1], state)}
		if len(f) > 2 {
			setVirtAttr(attrs, "autostart", f[2])
		}
		if len(f) > 3 {
			setVirtAttr(attrs, "groups", f[3])
		}
		if len(f) > 4 {
			setVirtAttr(attrs, "ipv4", f[4])
		}
		if len(f) > 5 {
			setVirtAttr(attrs, "ipv6", f[5])
		}
		if len(f) > 6 {
			setVirtAttr(attrs, "unprivileged", f[6])
		}
		sub := joinNonEmpty(" · ", "lxc", firstNonEmpty(f[1], state))
		node := c.addVirtNode("container", "lxc", name, attrs, sub)
		if node != nil {
			c.linkIncusProcesses(node.ID, "lxc", name)
		}
	}
}

func (c *collector) hasVirtContainerLabel(name string) bool {
	for _, n := range c.g.Nodes {
		if n.Kind == "container" && n.Label == name {
			return true
		}
	}
	return false
}

// ---- links ----

func (c *collector) findStorageByPath(path string) *model.Node {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	if !strings.HasPrefix(path, "/dev/") {
		return nil
	}
	base := strings.TrimPrefix(path, "/dev/")
	if n := c.g.Node("blk:" + base); n != nil {
		return n
	}
	mapper := strings.TrimPrefix(path, "/dev/mapper/")
	for _, n := range c.g.Nodes {
		if n.Group != model.GroupStorage {
			continue
		}
		if n.Attrs["dev"] == path || n.Label == base || n.Attrs["kernel"] == base {
			return n
		}
		if strings.HasPrefix(path, "/dev/mapper/") && (n.Label == mapper || n.Attrs["dm_name"] == mapper) {
			return n
		}
	}
	return nil
}

func (c *collector) findNetdev(name string) *model.Node {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	if n := c.g.Node("net:" + name); n != nil {
		return n
	}
	for _, n := range c.g.Nodes {
		if n.Kind == "netdev" && n.Label == name {
			return n
		}
	}
	return nil
}

func (c *collector) linkContainerNetworks(nodeID, runtime string, networks []string) {
	seen := map[string]bool{}
	for _, raw := range networks {
		name := strings.TrimSpace(strings.Split(raw, "/")[0])
		if name == "" || name == "host" || name == "none" || name == "default" {
			if name == "default" && runtime == "docker" {
				name = "docker0"
			} else {
				continue
			}
		}
		if runtime == "docker" && (name == "bridge" || name == "default") {
			name = "docker0"
		}
		if runtime == "podman" && name == "podman" {
			name = "podman0"
		}
		if seen[name] {
			continue
		}
		nd := c.findNetdev(name)
		if nd == nil {
			continue
		}
		seen[name] = true
		c.g.AddEdge(nd.ID, nodeID, "container network "+name, model.ClassData, "container-net")
	}
}

func (c *collector) linkContainerProcesses(containerID, fullID string) {
	if containerID == "" || fullID == "" {
		return
	}
	findMatched := func(ids []string) []*model.Node {
		var matched []*model.Node
		for _, p := range c.g.Nodes {
			if p.Kind != "process" {
				continue
			}
			hay := p.Attrs["cgroup"] + " " + p.Attrs["systemd_unit"]
			if hay == " " {
				continue
			}
			for _, id := range ids {
				if id != "" && strings.Contains(hay, id) {
					matched = append(matched, p)
					break
				}
			}
		}
		return matched
	}
	matched := findMatched([]string{fullID})
	if len(matched) == 0 && len(fullID) >= 12 {
		matched = findMatched([]string{fullID[:12]})
	}
	c.addContainerProcessEdges(containerID, matched)
}

func (c *collector) linkIncusProcesses(containerID, runtime, name string) {
	if name == "" {
		return
	}
	var matched []*model.Node
	for _, p := range c.g.Nodes {
		if p.Kind != "process" {
			continue
		}
		hay := p.Attrs["cgroup"] + " " + p.Attrs["systemd_unit"]
		if hay == " " {
			continue
		}
		needles := []string{
			".payload." + name + "/",
			".payload." + name + " ",
			"/" + name + "/",
			"-" + name + ".scope",
		}
		if runtime == "lxc" {
			needles = append(needles, "lxc.payload."+name)
		}
		found := false
		for _, n := range needles {
			if strings.Contains(hay, n) {
				found = true
				break
			}
		}
		if found {
			matched = append(matched, p)
		}
	}
	c.addContainerProcessEdges(containerID, matched)
}

func (c *collector) addContainerProcessEdges(containerID string, matched []*model.Node) {
	if len(matched) == 0 {
		return
	}
	set := map[string]bool{}
	for _, p := range matched {
		set[p.ID] = true
	}
	count := 0
	for _, p := range matched {
		parentIsMember := false
		if pp := p.Attrs["ppid"]; pp != "" && pp != "0" {
			if set["proc:"+pp] {
				parentIsMember = true
			}
		}
		if !parentIsMember {
			c.g.AddEdge(containerID, p.ID, "runs", model.ClassData, "container-process")
			count++
		}
	}
	if count > 0 {
		c.g.SetAttr(containerID, "process_count", strconv.Itoa(count))
	}
}
