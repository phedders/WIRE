package collect

import (
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"

	"wire/internal/model"
)

type socketEntry struct {
	node       *model.Node
	inode      string
	protocol   string // tcp/udp/raw/unix/netlink/packet
	family     string // IPv4/IPv6/UNIX/Netlink/Packet
	state      string // LISTEN/ESTABLISHED/UNCONN/...
	localAddr  string
	localPort  int
	remoteAddr string
	remotePort int
	path       string
	socketType string
}

var inetSocketStates = map[string]string{
	"01": "ESTABLISHED",
	"02": "SYN_SENT",
	"03": "SYN_RECV",
	"04": "FIN_WAIT1",
	"05": "FIN_WAIT2",
	"06": "TIME_WAIT",
	"07": "CLOSE",
	"08": "CLOSE_WAIT",
	"09": "LAST_ACK",
	"0A": "LISTEN",
	"0B": "CLOSING",
	"0C": "NEW_SYN_RECV",
}

func decodeProcNetAddr(raw string, ipv6 bool) (string, int, bool) {
	raw = strings.TrimSpace(raw)
	i := strings.LastIndex(raw, ":")
	if i <= 0 || i == len(raw)-1 {
		return "", 0, false
	}
	addrHex, portHex := raw[:i], raw[i+1:]
	port, err := strconv.ParseUint(portHex, 16, 16)
	if err != nil {
		return "", 0, false
	}
	b, err := hex.DecodeString(addrHex)
	if err != nil {
		return "", 0, false
	}
	if ipv6 {
		if len(b) != 16 {
			return "", 0, false
		}
		// /proc/net/tcp6 stores each 32-bit word in host (little-endian) order.
		for off := 0; off < 16; off += 4 {
			b[off], b[off+3] = b[off+3], b[off]
			b[off+1], b[off+2] = b[off+2], b[off+1]
		}
		return net.IP(b).String(), int(port), true
	}
	if len(b) != 4 {
		return "", 0, false
	}
	for l, r := 0, 3; l < r; l, r = l+1, r-1 {
		b[l], b[r] = b[r], b[l]
	}
	return net.IP(b).String(), int(port), true
}

func socketEndpoint(addr string, port int) string {
	if strings.Contains(addr, ":") {
		return "[" + strings.Trim(addr, "[]") + "]:" + strconv.Itoa(port)
	}
	return addr + ":" + strconv.Itoa(port)
}

func inetSocketState(proto, code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if proto == "udp" && code == "07" {
		return "UNCONN"
	}
	if st, ok := inetSocketStates[code]; ok {
		return st
	}
	return "STATE_" + code
}

func socketStatus(state string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(state), "_", "-"))
}

func socketNodeID(protocol, inode, fallback string) string {
	key := strings.TrimSpace(inode)
	if key == "" || key == "0" {
		key = sanitizeID(fallback)
	}
	return "sock:" + protocol + ":" + key
}

func parseProcNetInet(text, proto, family string, users map[int]string, ipv6 bool) []*socketEntry {
	var out []*socketEntry
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "sl") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 10 {
			continue
		}
		local, lport, ok1 := decodeProcNetAddr(f[1], ipv6)
		remote, rport, ok2 := decodeProcNetAddr(f[2], ipv6)
		if !ok1 || !ok2 {
			continue
		}
		state := inetSocketState(proto, f[3])
		uidStr := f[7]
		inode := f[9]
		user := users[atoiSafe(uidStr)]
		localEp := socketEndpoint(local, lport)
		remoteEp := socketEndpoint(remote, rport)
		label := fmt.Sprintf("%s %s", proto, localEp)
		if rport > 0 {
			label += " → " + remoteEp
		}
		attrs := map[string]string{
			"protocol":       proto,
			"family":         family,
			"state":          state,
			"inode":          inode,
			"local_address":  local,
			"local_port":     strconv.Itoa(lport),
			"uid":            uidStr,
			"transport_type": proto,
		}
		if user != "" {
			attrs["user"] = user
		}
		if rport > 0 || (remote != "" && remote != "0.0.0.0" && remote != "::") {
			attrs["remote_address"] = remote
			attrs["remote_port"] = strconv.Itoa(rport)
		}
		fallback := fmt.Sprintf("%s_%s_%s_%s", family, proto, local, strconv.Itoa(lport))
		id := socketNodeID(proto, inode, fallback)
		sub := joinNonEmpty(" · ", state, proto+" "+family, firstNonEmpty(func() string {
			if user != "" {
				return "uid " + user
			}
			return ""
		}(), "uid "+uidStr))
		title := fmt.Sprintf("%s socket %s (%s)", proto, localEp, state)
		n := &model.Node{
			ID: id, Kind: "netsocket", Group: model.GroupSockets, Label: label,
			Title: title, Subtitle: sub, Status: socketStatus(state), Attrs: attrs,
		}
		out = append(out, &socketEntry{
			node: n, inode: inode, protocol: proto, family: family, state: state,
			localAddr: local, localPort: lport, remoteAddr: remote, remotePort: rport,
		})
	}
	return out
}

func unixSocketType(hexType string) string {
	switch strings.ToLower(strings.TrimLeft(hexType, "0")) {
	case "1":
		return "stream"
	case "2":
		return "dgram"
	case "3":
		return "raw"
	case "4":
		return "rdm"
	case "5":
		return "seqpacket"
	}
	return "unknown"
}

func parseProcNetUnix(text string) []*socketEntry {
	var out []*socketEntry
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Num") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 7 {
			continue
		}
		flagsHex := f[3]
		typeHex := f[4]
		stHex := f[5]
		inode := f[6]
		path := ""
		if len(f) > 7 {
			path = strings.Join(f[7:], " ")
		}
		stype := unixSocketType(typeHex)
		flags, _ := strconv.ParseUint(strings.ToLower(flagsHex), 16, 64)
		state := "UNCONN"
		if flags&0x10000 != 0 {
			state = "LISTEN"
		} else if stHex == "03" {
			state = "CONNECTED"
		}
		label := "unix " + stype
		if path != "" {
			label = "unix " + path
		}
		attrs := map[string]string{
			"protocol":     "unix",
			"family":       "UNIX",
			"state":        state,
			"inode":        inode,
			"socket_type":  stype,
			"socket_flags": flagsHex,
			"path":         path,
		}
		fallback := "unix_" + stype + "_" + inode
		id := socketNodeID("unix", inode, fallback)
		sub := joinNonEmpty(" · ", state, stype, path)
		n := &model.Node{
			ID: id, Kind: "netsocket", Group: model.GroupSockets, Label: label,
			Title: "unix " + stype + " socket " + path, Subtitle: sub,
			Status: socketStatus(state), Attrs: attrs,
		}
		out = append(out, &socketEntry{
			node: n, inode: inode, protocol: "unix", family: "UNIX",
			state: state, path: path, socketType: stype,
		})
	}
	return out
}

func parseProcNetNetlink(text string) []*socketEntry {
	var out []*socketEntry
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "sk") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 10 {
			continue
		}
		protoNum, pid, groups, inode := f[1], f[2], f[3], f[9]
		state := "OPEN"
		if pid == "0" {
			state = "KERNEL"
		}
		label := fmt.Sprintf("netlink %s pid %s", protoNum, pid)
		if pid == "0" {
			label = fmt.Sprintf("netlink %s kernel", protoNum)
		}
		attrs := map[string]string{
			"protocol":         "netlink",
			"family":           "Netlink",
			"state":            state,
			"inode":            inode,
			"netlink_protocol": protoNum,
			"netlink_pid":      pid,
			"netlink_groups":   groups,
		}
		id := socketNodeID("netlink", inode, "netlink_"+protoNum+"_"+pid)
		n := &model.Node{
			ID: id, Kind: "netsocket", Group: model.GroupSockets, Label: label,
			Title: "netlink socket protocol " + protoNum, Subtitle: joinNonEmpty(" · ", state, "pid "+pid, "groups "+groups),
			Status: socketStatus(state), Attrs: attrs,
		}
		out = append(out, &socketEntry{node: n, inode: inode, protocol: "netlink", family: "Netlink", state: state})
	}
	return out
}

func parseProcNetPacket(text string) []*socketEntry {
	var out []*socketEntry
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "sk") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 9 {
			continue
		}
		sockType, protoHex, iface, uid, inode := f[2], f[3], f[4], f[7], f[8]
		state := "OPEN"
		label := fmt.Sprintf("packet iface %s proto %s", iface, protoHex)
		attrs := map[string]string{
			"protocol":     "packet",
			"family":       "Packet",
			"state":        state,
			"inode":        inode,
			"socket_type":  sockType,
			"packet_proto": protoHex,
			"ifindex":      iface,
			"uid":          uid,
		}
		id := socketNodeID("packet", inode, "packet_"+iface+"_"+protoHex)
		n := &model.Node{
			ID: id, Kind: "netsocket", Group: model.GroupSockets, Label: label,
			Title: "packet socket " + label, Subtitle: joinNonEmpty(" · ", state, "ifindex "+iface, "proto "+protoHex),
			Status: socketStatus(state), Attrs: attrs,
		}
		out = append(out, &socketEntry{node: n, inode: inode, protocol: "packet", family: "Packet", state: state})
	}
	return out
}

func (c *collector) collectSockets() {
	users := c.passwdUsers()
	seen := map[string]*socketEntry{}
	var entries []*socketEntry
	add := func(list []*socketEntry) {
		for _, e := range list {
			if e == nil || e.node == nil {
				continue
			}
			if old := seen[e.node.ID]; old != nil {
				continue
			}
			seen[e.node.ID] = e
			entries = append(entries, e)
		}
	}

	for _, f := range []struct {
		rel, proto, family string
		ipv6               bool
	}{
		{"proc/net/tcp", "tcp", "IPv4", false},
		{"proc/net/tcp6", "tcp", "IPv6", true},
		{"proc/net/udp", "udp", "IPv4", false},
		{"proc/net/udp6", "udp", "IPv6", true},
		{"proc/net/raw", "raw", "IPv4", false},
		{"proc/net/raw6", "raw", "IPv6", true},
	} {
		text := c.read(f.rel)
		if text == "" {
			continue
		}
		list := parseProcNetInet(text, f.proto, f.family, users, f.ipv6)
		if len(list) > 0 {
			c.g.Source("/" + f.rel + " (sockets)")
		}
		add(list)
	}
	if text := c.read("proc/net/unix"); text != "" {
		list := parseProcNetUnix(text)
		if len(list) > 0 {
			c.g.Source("/proc/net/unix (sockets)")
		}
		add(list)
	}
	if text := c.read("proc/net/netlink"); text != "" {
		list := parseProcNetNetlink(text)
		if len(list) > 0 {
			c.g.Source("/proc/net/netlink (sockets)")
		}
		add(list)
	}
	if text := c.read("proc/net/packet"); text != "" {
		list := parseProcNetPacket(text)
		if len(list) > 0 {
			c.g.Source("/proc/net/packet (sockets)")
		}
		add(list)
	}
	if len(entries) == 0 {
		return
	}

	byInode := map[string][]*socketEntry{}
	for _, e := range entries {
		c.g.AddNode(e.node)
		if e.inode != "" && e.inode != "0" {
			byInode[e.inode] = append(byInode[e.inode], e)
		}
	}

	// Map socket inodes to owning PIDs by scanning /proc/<pid>/fd symlinks.
	owners := map[string][]string{}
	foundOwner := false
	for _, name := range c.entries("proc") {
		if !isAllDigits(name) {
			continue
		}
		fdRel := "proc/" + name + "/fd"
		fdEntries, err := os.ReadDir(c.p(fdRel))
		if err != nil {
			continue
		}
		seenPID := map[string]bool{}
		for _, de := range fdEntries {
			target := c.readlink(fdRel + "/" + de.Name())
			if !strings.HasPrefix(target, "socket:[") || !strings.HasSuffix(target, "]") {
				continue
			}
			inode := strings.TrimSuffix(strings.TrimPrefix(target, "socket:["), "]")
			if _, ok := byInode[inode]; !ok || seenPID[inode] {
				continue
			}
			seenPID[inode] = true
			owners[inode] = append(owners[inode], name)
			foundOwner = true
		}
	}
	if foundOwner {
		c.g.Source("/proc/<pid>/fd (socket ownership)")
	}
	for inode := range owners {
		sort.Slice(owners[inode], func(i, j int) bool {
			a, _ := strconv.Atoi(owners[inode][i])
			b, _ := strconv.Atoi(owners[inode][j])
			return a < b
		})
	}

	for inode, list := range byInode {
		pids := owners[inode]
		if len(pids) == 0 {
			continue
		}
		for _, e := range list {
			attrs := e.node.Attrs
			attrs["owner_pids"] = strings.Join(pids, ", ")
			attrs["process_count"] = strconv.Itoa(len(pids))
			var procLabels []string
			for _, pid := range pids {
				pidStr := "proc:" + pid
				proc := c.g.Node(pidStr)
				if proc == nil {
					continue
				}
				c.g.AddEdge(pidStr, e.node.ID, "owns socket", model.ClassData, "process-socket")
				procLabels = append(procLabels, fmt.Sprintf("%s[%s]", proc.Label, pid))
				if attrs["uid"] == "" {
					attrs["uid"] = proc.Attrs["uid"]
				}
				if attrs["user"] == "" {
					attrs["user"] = proc.Attrs["user"]
				}
			}
			if len(procLabels) > 0 {
				attrs["owner_processes"] = strings.Join(procLabels, ", ")
				e.node.Subtitle = joinNonEmpty(" · ", e.node.Subtitle, "pid "+strings.Join(pids, ", "))
			}
		}
	}

	c.linkSystemdSocketUnits(entries)
}

func splitSystemdListenValues(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ", ") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// linkSystemdSocketUnits connects systemd .socket units to the kernel socket
// listening on the configured endpoint or filesystem/abstract path.
func (c *collector) linkSystemdSocketUnits(entries []*socketEntry) {
	type listenSpec struct {
		proto string
		path  string
		port  int
		host  string
	}
	parseAttr := func(n *model.Node, attrKey, defaultProto string) []listenSpec {
		var specs []listenSpec
		for _, raw := range splitSystemdListenValues(n.Attrs[attrKey]) {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			proto := defaultProto
			if i := strings.Index(raw, " ("); i > 0 {
				meta := raw[i+1:]
				switch {
				case strings.HasPrefix(meta, "(Stream)"), strings.HasPrefix(meta, "(SequentialPacket)"):
					proto = "tcp"
				case strings.HasPrefix(meta, "(Datagram)"):
					proto = "udp"
				}
				raw = strings.TrimSpace(raw[:i])
			}
			if strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "@") {
				specs = append(specs, listenSpec{proto: proto, path: raw})
				continue
			}
			host, portStr := "", ""
			if i := strings.LastIndex(raw, ":"); i >= 0 {
				host = strings.Trim(raw[:i], "[]")
				portStr = raw[i+1:]
			} else if _, err := strconv.Atoi(raw); err == nil {
				portStr = raw
			}
			if port, err := strconv.Atoi(portStr); err == nil && port > 0 {
				specs = append(specs, listenSpec{proto: proto, port: port, host: strings.TrimSpace(host)})
			}
		}
		return specs
	}
	for _, n := range c.g.Nodes {
		if n.Group != model.GroupServices || n.Kind != "socket" {
			continue
		}
		var specs []listenSpec
		specs = append(specs, parseAttr(n, "listen_stream", "tcp")...)
		specs = append(specs, parseAttr(n, "listen_datagram", "udp")...)
		specs = append(specs, parseAttr(n, "listen_sequential", "tcp")...)
		if len(specs) == 0 {
			specs = append(specs, parseAttr(n, "listen", "tcp")...)
		}
		for _, sp := range specs {
			for _, e := range entries {
				match := false
				if sp.path != "" {
					match = e.protocol == "unix" && e.path == sp.path
				} else if sp.port > 0 && e.protocol == sp.proto && e.localPort == sp.port {
					if sp.host == "" || sp.host == "*" || sp.host == "0.0.0.0" || sp.host == "::" || e.localAddr == sp.host {
						match = true
					}
				}
				if match {
					c.g.AddEdge(n.ID, e.node.ID, "listens on", model.ClassData, "systemd-socket")
				}
			}
		}
	}
}
