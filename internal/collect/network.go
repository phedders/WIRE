package collect

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"wire/internal/model"
)

const (
	rtmNewLink  = 16
	rtmNewAddr  = 20
	rtmNewRoute = 24

	nlmFRequest = 0x1
	nlmFDump    = 0x300

	nlmsgDone  = 3
	nlmsgError = 2
)

type netAddr struct {
	ifindex   int
	family    int
	ip        string
	prefix    int
	scope     string
	flags     uint32
	label     string
	broadcast string
	peer      string
}

type netRoute struct {
	family    int
	dst       string
	gw        string
	dev       string
	ifindex   int
	table     uint32
	metric    uint32
	proto     string
	scope     string
	typ       string
	prefsrc   string
	srcLen    int
	multipath bool
}

type netInfo struct {
	index         int
	name          string
	kind          string
	slaveKind     string
	masterIndex   int
	master        string
	linkIndex     int
	linkNetnsID   int
	flags         uint32
	flagNames     []string
	operstate     string
	address       string
	permAddress   string
	mtu           int
	ifalias       string
	physPortName  string
	physSwitchID  string
	parentBus     string
	parentDev     string
	altnames      []string
	addrs         []netAddr
	routes        []netRoute
	hwpath        string
	driver        string
	module        string
	status        string
	fromNetlink   bool
	wireless      bool
	hasDevice     bool
	fromSysfsOnly bool
	lowerName     string
	peerName      string
	oddVLAN       string
}

var operstateNames = map[uint8]string{
	0: "unknown", 1: "not-present", 2: "down", 3: "lower-layer-down",
	4: "testing", 5: "dormant", 6: "up",
}

var ifFlagNames = []struct {
	bit  uint32
	name string
}{
	{1, "UP"}, {2, "BROADCAST"}, {4, "DEBUG"}, {8, "LOOPBACK"}, {0x10, "POINTOPOINT"},
	{0x40, "RUNNING"}, {0x80, "NOARP"}, {0x100, "PROMISC"}, {0x200, "ALLMULTI"},
	{0x400, "MASTER"}, {0x800, "SLAVE"}, {0x1000, "MULTICAST"}, {0x10000, "LOWER_UP"},
	{0x20000, "DORMANT"}, {0x40000, "ECHO"},
}

func flagStrings(flags uint32) []string {
	var out []string
	for _, f := range ifFlagNames {
		if flags&f.bit != 0 {
			out = append(out, f.name)
		}
	}
	return out
}

// ---- rtnetlink dump helpers ----

func nlDump(rtmType uint16, payload []byte) ([][]byte, error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.NETLINK_ROUTE)
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	if err := unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, err
	}
	tv := unix.Timeval{Sec: 2}
	_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &tv)
	hdr := make([]byte, 16)
	binary.NativeEndian.PutUint32(hdr[0:4], uint32(16+len(payload)))
	binary.NativeEndian.PutUint16(hdr[4:6], rtmType)
	binary.NativeEndian.PutUint16(hdr[6:8], nlmFRequest|nlmFDump)
	binary.NativeEndian.PutUint32(hdr[8:12], 1)
	binary.NativeEndian.PutUint32(hdr[12:16], 0)
	msg := append(hdr, payload...)
	if err := unix.Sendto(fd, msg, 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, err
	}
	var out [][]byte
	buf := make([]byte, 1<<20)
	for {
		n, _, err := unix.Recvfrom(fd, buf, 0)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return out, err
		}
		msgs, err := syscall.ParseNetlinkMessage(buf[:n])
		if err != nil {
			return out, err
		}
		done := false
		for _, m := range msgs {
			switch m.Header.Type {
			case nlmsgDone:
				done = true
			case nlmsgError:
				if len(m.Data) >= 4 {
					code := int32(binary.NativeEndian.Uint32(m.Data[:4]))
					if code < 0 {
						return out, unix.Errno(-code)
					}
				}
				done = true
			default:
				data := make([]byte, len(m.Data))
				copy(data, m.Data)
				out = append(out, data)
			}
		}
		if done {
			return out, nil
		}
	}
}

type nlAttr struct {
	typ  uint16
	data []byte
}

func parseAttrs(b []byte) []nlAttr {
	var out []nlAttr
	for off := 0; off+4 <= len(b); {
		l := int(binary.NativeEndian.Uint16(b[off : off+2]))
		t := binary.NativeEndian.Uint16(b[off+2 : off+4])
		if l < 4 || off+l > len(b) {
			break
		}
		out = append(out, nlAttr{typ: t & 0x3fff, data: b[off+4 : off+l]})
		off += (l + 3) &^ 3
	}
	return out
}

func attrString(a nlAttr) string {
	b := a.data
	if i := strings.IndexByte(string(b), 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

func attrU32(a nlAttr) uint32 {
	if len(a.data) >= 4 {
		return binary.NativeEndian.Uint32(a.data[:4])
	}
	return 0
}

func attrU8(a nlAttr) uint8 {
	if len(a.data) >= 1 {
		return a.data[0]
	}
	return 0
}

func firstAttr(attrs []nlAttr, typ uint16) (nlAttr, bool) {
	for _, a := range attrs {
		if a.typ == typ {
			return a, true
		}
	}
	return nlAttr{}, false
}

func formatHWAddr(b []byte) string {
	if len(b) == 6 {
		return net.HardwareAddr(b).String()
	}
	if len(b) == 0 {
		return ""
	}
	return fmt.Sprintf("%x", b)
}

func (c *collector) collectNetwork() {
	c.g.Source("rtnetlink (links, addresses, routes)")
	c.netByIndex = map[int]*netInfo{}
	links, err := nlDump(rtmNewLink, make([]byte, 16))
	if err != nil {
		// Sandboxes and some containers deny NETLINK_ROUTE; try iproute2's
		// JSON output before falling back to sysfs-only information.
		if ipErr := c.collectNetworkFromIP(); ipErr != nil {
			c.g.Warn("rtnetlink dump failed (%v) and iproute2 fallback failed (%v); using /sys/class/net only (no addresses or routes).", err, ipErr)
		}
	} else {
		for _, data := range links {
			if len(data) < 16 {
				continue
			}
			ni := parseLink(data)
			if ni.name == "" {
				continue
			}
			ni.fromNetlink = true
			c.netByIndex[ni.index] = ni
		}
		if len(c.netByIndex) > 0 {
			if addrs, err := nlDump(rtmNewAddr, make([]byte, 8)); err == nil {
				for _, data := range addrs {
					parseAddr(data, c.netByIndex)
				}
			} else {
				c.g.Warn("rtnetlink address dump failed: %v", err)
			}
			if routes, err := nlDump(rtmNewRoute, make([]byte, 12)); err == nil {
				for _, data := range routes {
					parseRoute(data, c.netByIndex)
				}
			} else {
				c.g.Warn("rtnetlink route dump failed: %v", err)
			}
		}
	}
	c.collectNetworkSysfs()
	c.buildNetwork()
	c.collectOVS()
}

// collectNetworkFromIP parses iproute2 JSON when rtnetlink is unavailable.
func (c *collector) collectNetworkFromIP() error {
	if !c.haveCmd("ip") {
		return fmt.Errorf("ip command not found")
	}
	jb, err := c.runCmd("ip", "-j", "-d", "link")
	if err != nil {
		return fmt.Errorf("ip -j -d link: %w", err)
	}
	var rawLinks []map[string]any
	if err := json.Unmarshal(jb, &rawLinks); err != nil {
		return fmt.Errorf("parse ip link JSON: %w", err)
	}
	byName := map[string]*netInfo{}
	for _, m := range rawLinks {
		ni := &netInfo{fromNetlink: true}
		ni.index = intFromAny(m["ifindex"])
		ni.name = strFromAny(m["ifname"])
		if ni.name == "" {
			continue
		}
		ni.flags = 0
		for _, f := range anySlice(m["flags"]) {
			fs := strFromAny(f)
			ni.flagNames = append(ni.flagNames, fs)
			for _, x := range ifFlagNames {
				if x.name == fs {
					ni.flags |= x.bit
				}
			}
		}
		ni.mtu = intFromAny(m["mtu"])
		ni.operstate = strings.ToLower(strFromAny(m["operstate"]))
		ni.address = strFromAny(m["address"])
		ni.permAddress = firstNonEmpty(strFromAny(m["perm_address"]), strFromAny(m["permaddr"]))
		ni.ifalias = strFromAny(m["ifalias"])
		ni.physPortName = strFromAny(m["phys_port_name"])
		ni.physSwitchID = strFromAny(m["phys_switch_id"])
		ni.parentBus = strFromAny(m["parentbus"])
		ni.parentDev = strFromAny(m["parentdev"])
		ni.master = strFromAny(m["master"])
		ni.linkIndex = intFromAny(m["link_index"])
		ni.linkNetnsID = intFromAny(m["link_netnsid"])
		ni.lowerName = strFromAny(m["link"])
		for _, a := range anySlice(m["altnames"]) {
			if s := strFromAny(a); s != "" {
				ni.altnames = append(ni.altnames, s)
			}
		}
		if li, ok := m["linkinfo"].(map[string]any); ok {
			ni.kind = strFromAny(li["info_kind"])
			ni.slaveKind = strFromAny(li["info_slave_kind"])
			if idata, ok := li["info_data"].(map[string]any); ok && ni.kind == "vlan" {
				if id := strFromAny(idata["id"]); id != "" {
					ni.oddVLAN = id
				}
			}
		}
		if ni.kind == "" {
			if lt := strFromAny(m["link_type"]); lt == "loopback" || ni.flags&8 != 0 {
				ni.kind = "loopback"
			}
		}
		c.netByIndex[ni.index] = ni
		byName[ni.name] = ni
	}
	// Resolve master names and link indexes.
	for _, ni := range byName {
		if ni.master != "" {
			if m := byName[ni.master]; m != nil {
				ni.masterIndex = m.index
			}
		}
		if ni.kind == "veth" && ni.lowerName != "" {
			if p := byName[ni.lowerName]; p != nil {
				ni.linkIndex = p.index
			} else if ni.linkIndex == 0 {
				// ip prints veth@ifN when the peer is in another namespace.
				if i := strings.IndexByte(ni.lowerName, ' '); i > 0 {
					ni.lowerName = ni.lowerName[:i]
				}
				if strings.HasPrefix(ni.lowerName, "if") {
					ni.linkIndex = atoiSafe(strings.TrimPrefix(ni.lowerName, "if"))
				}
			}
		}
	}
	// Addresses.
	if ab, err := c.runCmd("ip", "-j", "addr", "show"); err == nil {
		var rawAddrs []map[string]any
		if json.Unmarshal(ab, &rawAddrs) == nil {
			for _, m := range rawAddrs {
				name := strFromAny(m["ifname"])
				ni := byName[name]
				if ni == nil {
					continue
				}
				for _, ai := range anySlice(m["addr_info"]) {
					am, ok := ai.(map[string]any)
					if !ok {
						continue
					}
					fam := strings.ToLower(strFromAny(am["family"]))
					na := netAddr{ifindex: ni.index, ip: strFromAny(am["local"]), prefix: intFromAny(am["prefixlen"]), scope: firstNonEmpty(strFromAny(am["scope"]), "global"), label: strFromAny(am["label"]), broadcast: strFromAny(am["broadcast"])}
					switch fam {
					case "inet":
						na.family = unix.AF_INET
					case "inet6":
						na.family = unix.AF_INET6
					default:
						continue
					}
					if b, _ := am["secondary"].(bool); b || (na.label != "" && na.label != name) {
						na.flags |= 0x01
					}
					if b, _ := am["dynamic"].(bool); b {
						na.flags |= 0x02
					}
					if na.ip != "" {
						ni.addrs = append(ni.addrs, na)
					}
				}
			}
		}
	}
	// Routes (IPv4 and IPv6, all tables).
	for _, fam := range []int{unix.AF_INET, unix.AF_INET6} {
		args := []string{"-j"}
		if fam == unix.AF_INET6 {
			args = append(args, "-6")
		}
		args = append(args, "route", "show", "table", "all")
		rb, err := c.runCmd("ip", args...)
		if err != nil {
			continue
		}
		var rawRoutes []map[string]any
		if json.Unmarshal(rb, &rawRoutes) != nil {
			continue
		}
		for _, m := range rawRoutes {
			dev := strFromAny(m["dev"])
			ni := byName[dev]
			if ni == nil {
				continue
			}
			r := netRoute{
				family: fam, dst: firstNonEmpty(strFromAny(m["dst"]), "default"),
				gw: strFromAny(m["gateway"]), dev: dev, ifindex: ni.index,
				prefsrc: strFromAny(m["prefsrc"]), proto: firstNonEmpty(strFromAny(m["protocol"]), "boot"),
				scope: firstNonEmpty(strFromAny(m["scope"]), "global"), typ: firstNonEmpty(strFromAny(m["type"]), "unicast"),
			}
			// Some gateways are arrays (ECMP); use the first for display.
			if gws := anySlice(m["gateway"]); len(gws) > 0 {
				r.gw = strFromAny(gws[0])
			}
			r.metric = uint32(intFromAny(m["metric"]))
			switch tv := m["table"].(type) {
			case string:
				switch tv {
				case "main", "":
					r.table = 254
				case "local":
					r.table = 255
				case "default":
					r.table = 253
				default:
					if n, e := strconv.ParseUint(tv, 10, 32); e == nil {
						r.table = uint32(n)
					} else {
						r.table = 254
					}
				}
			case float64:
				r.table = uint32(tv)
			default:
				r.table = 254
			}
			rdst := r.dst
			if rdst == "default" {
				if fam == unix.AF_INET6 {
					rdst = "::/0"
				} else {
					rdst = "0.0.0.0/0"
				}
			} else if !strings.Contains(rdst, "/") {
				if fam == unix.AF_INET6 {
					rdst += "/128"
				} else {
					rdst += "/32"
				}
			}
			if rdst == "::/0" || rdst == "0.0.0.0/0" {
				r.dst = "default"
			} else {
				r.dst = rdst
			}
			ni.routes = append(ni.routes, r)
		}
	}
	c.g.Source("ip -j (fallback for links, addresses, routes)")
	return nil
}

func anySlice(v any) []any {
	if s, ok := v.([]any); ok {
		return s
	}
	return nil
}

func parseLink(data []byte) *netInfo {
	ni := &netInfo{}
	ni.index = int(int32(binary.NativeEndian.Uint32(data[4:8])))
	ni.flags = binary.NativeEndian.Uint32(data[8:12])
	ni.flagNames = flagStrings(ni.flags)
	attrs := parseAttrs(data[16:])
	var altnames []string
	for _, a := range attrs {
		switch a.typ {
		case unix.IFLA_IFNAME:
			ni.name = attrString(a)
		case unix.IFLA_MASTER:
			ni.masterIndex = int(attrU32(a))
		case unix.IFLA_LINK:
			ni.linkIndex = int(int32(attrU32(a)))
		case unix.IFLA_LINK_NETNSID:
			ni.linkNetnsID = int(int32(attrU32(a)))
		case unix.IFLA_ADDRESS:
			ni.address = formatHWAddr(a.data)
		case unix.IFLA_PERM_ADDRESS:
			ni.permAddress = formatHWAddr(a.data)
		case unix.IFLA_OPERSTATE:
			ni.operstate = operstateNames[attrU8(a)]
		case unix.IFLA_MTU:
			ni.mtu = int(attrU32(a))
		case unix.IFLA_IFALIAS:
			ni.ifalias = attrString(a)
		case unix.IFLA_PHYS_PORT_NAME:
			ni.physPortName = attrString(a)
		case unix.IFLA_PHYS_SWITCH_ID:
			ni.physSwitchID = fmt.Sprintf("%x", a.data)
		case unix.IFLA_PARENT_DEV_BUS_NAME:
			ni.parentBus = attrString(a)
		case unix.IFLA_PARENT_DEV_NAME:
			ni.parentDev = attrString(a)
		case unix.IFLA_PROP_LIST:
			for _, p := range parseAttrs(a.data) {
				if p.typ == unix.IFLA_ALT_IFNAME {
					if s := attrString(p); s != "" {
						altnames = append(altnames, s)
					}
				}
			}
		case unix.IFLA_LINKINFO:
			for _, li := range parseAttrs(a.data) {
				switch li.typ {
				case unix.IFLA_INFO_KIND:
					ni.kind = attrString(li)
				case unix.IFLA_INFO_SLAVE_KIND:
					ni.slaveKind = attrString(li)
				}
			}
		}
	}
	ni.altnames = altnames
	if ni.kind == "" {
		// Derive a useful kind from ARPHRD type and flags.
		arpType := binary.NativeEndian.Uint16(data[2:4])
		switch {
		case arpType == 772 || ni.flags&8 != 0:
			ni.kind = "loopback"
		default:
			ni.kind = ""
		}
	}
	return ni
}

func parseAddr(data []byte, byIndex map[int]*netInfo) {
	if len(data) < 8 {
		return
	}
	family := int(data[0])
	prefix := int(data[1])
	flags := uint32(data[2])
	scope := uint8(data[3])
	index := int(binary.NativeEndian.Uint32(data[4:8]))
	ni := byIndex[index]
	if ni == nil {
		return
	}
	attrs := parseAttrs(data[8:])
	na := netAddr{ifindex: index, family: family, prefix: prefix, flags: flags, scope: scopeName(scope)}
	var addr, local, label, bcast, peer []byte
	for _, a := range attrs {
		switch a.typ {
		case unix.IFA_ADDRESS:
			addr = a.data
		case unix.IFA_LOCAL:
			local = a.data
		case unix.IFA_LABEL:
			label = []byte(attrString(a))
		case unix.IFA_BROADCAST:
			bcast = a.data
		case 8: // IFA_FLAGS
			flags = attrU32(a)
		}
	}
	na.flags = flags
	r := addr
	if family == unix.AF_INET && len(local) > 0 {
		r = local
		if len(addr) > 0 && string(addr) != string(local) {
			peer = addr
		}
	}
	if len(r) == 0 {
		return
	}
	ip := net.IP(r)
	na.ip = ip.String()
	if len(peer) > 0 {
		na.peer = net.IP(peer).String()
	}
	if len(bcast) > 0 {
		na.broadcast = net.IP(bcast).String()
	}
	na.label = string(label)
	ni.addrs = append(ni.addrs, na)
}

func scopeName(s uint8) string {
	switch s {
	case 0:
		return "global"
	case 200:
		return "site"
	case 253:
		return "link"
	case 254:
		return "host"
	case 255:
		return "nowhere"
	}
	return fmt.Sprintf("scope-%d", s)
}

func rtTableName(t uint32) string {
	switch t {
	case 255:
		return "local"
	case 254:
		return "main"
	case 253:
		return "default"
	case 0:
		return "unspec"
	}
	return fmt.Sprintf("table-%d", t)
}

func routeProtoName(p uint8) string {
	switch p {
	case 2:
		return "kernel"
	case 3:
		return "boot"
	case 4:
		return "static"
	case 9:
		return "ra"
	case 11:
		return "zebra"
	case 12:
		return "bird"
	case 16:
		return "dhcp"
	case 18:
		return "keepalived"
	case 186:
		return "bgp"
	case 187:
		return "isis"
	case 188:
		return "ospf"
	case 189:
		return "rip"
	case 192:
		return "eigrp"
	}
	return fmt.Sprintf("proto-%d", p)
}

func routeTypeName(t uint8) string {
	switch t {
	case 1:
		return "unicast"
	case 2:
		return "local"
	case 3:
		return "broadcast"
	case 4:
		return "anycast"
	case 5:
		return "multicast"
	case 6:
		return "blackhole"
	case 7:
		return "unreachable"
	case 8:
		return "prohibit"
	case 9:
		return "throw"
	case 10:
		return "nat"
	}
	return fmt.Sprintf("type-%d", t)
}

func parseRoute(data []byte, byIndex map[int]*netInfo) {
	if len(data) < 12 {
		return
	}
	family := int(data[0])
	dstLen := int(data[1])
	srcLen := int(data[3])
	table := uint32(data[4])
	proto := data[5]
	scope := data[6]
	typ := data[7]
	attrs := parseAttrs(data[12:])
	r := netRoute{
		family: family, table: table, proto: routeProtoName(proto),
		scope: scopeName(scope), typ: routeTypeName(typ), srcLen: srcLen,
	}
	var oif uint32
	for _, a := range attrs {
		switch a.typ {
		case unix.RTA_DST:
			if len(a.data) > 0 {
				r.dst = net.IP(a.data).String()
			}
		case unix.RTA_GATEWAY:
			if len(a.data) > 0 {
				r.gw = net.IP(a.data).String()
			}
		case unix.RTA_OIF:
			oif = attrU32(a)
		case unix.RTA_PRIORITY:
			r.metric = attrU32(a)
		case unix.RTA_PREFSRC:
			if len(a.data) > 0 {
				r.prefsrc = net.IP(a.data).String()
			}
		case unix.RTA_TABLE:
			r.table = attrU32(a)
		case unix.RTA_MULTIPATH:
			r.multipath = true
		}
	}
	r.ifindex = int(oif)
	if r.family == unix.AF_INET6 && r.dst == "" {
		r.dst = "::"
	}
	if r.family == unix.AF_INET && r.dst == "" {
		r.dst = "0.0.0.0"
	}
	if r.dst != "" && dstLen > 0 && !strings.Contains(r.dst, ":") {
		r.dst = fmt.Sprintf("%s/%d", r.dst, dstLen)
	} else if r.dst != "" && dstLen > 0 {
		r.dst = fmt.Sprintf("%s/%d", r.dst, dstLen)
	}
	if dstLen == 0 {
		r.dst = "default"
	}
	if ni := byIndex[int(oif)]; ni != nil {
		r.dev = ni.name
		ni.routes = append(ni.routes, r)
	}
}

// collectNetworkSysfs enriches netlink data and creates fallback interfaces.
func (c *collector) collectNetworkSysfs() {
	c.g.Source("/sys/class/net")
	for _, dir := range c.dirs("sys/class/net") {
		name := filepath.Base(dir)
		var ni *netInfo
		for _, x := range c.netByIndex {
			if x.name == name {
				ni = x
				break
			}
		}
		if ni == nil {
			ni = &netInfo{name: name, fromSysfsOnly: true}
			if idx := int(c.readInt(dir + "/ifindex")); idx > 0 {
				ni.index = idx
			}
			ni.kind = c.sysfsNetKind(name)
		}
		// sysfs values fill gaps and provide driver/device links.
		if ni.address == "" {
			ni.address = c.read(dir + "/address")
		}
		if ni.operstate == "" {
			ni.operstate = c.read(dir + "/operstate")
		}
		if ni.mtu == 0 {
			ni.mtu = int(c.readInt(dir + "/mtu"))
		}
		if ni.ifalias == "" {
			ni.ifalias = c.read(dir + "/ifalias")
		}
		if ni.physPortName == "" {
			ni.physPortName = c.read(dir + "/phys_port_name")
		}
		if ni.physSwitchID == "" {
			ni.physSwitchID = c.read(dir + "/phys_switch_id")
		}
		if c.exists(dir + "/device") {
			ni.hasDevice = true
			ni.hwpath = c.hardwarePath(dir + "/device")
			ni.driver = c.driverFromPath(dir + "/device")
			ni.module = c.moduleForDriver(ni.driver)
		}
		if c.exists(dir+"/wireless") || c.exists(dir+"/phy80211") {
			ni.wireless = true
		}
		if ni.kind == "" {
			ni.kind = c.sysfsNetKind(name)
		}
		if ni.masterIndex == 0 {
			if m := c.readlink(dir + "/master"); m != "" {
				ni.master = filepath.Base(m)
			}
		}
		if len(ni.altnames) == 0 {
			for _, f := range c.glob(dir + "/altname*") {
				if s := c.read(strings.TrimPrefix(f, "/")); s != "" {
					ni.altnames = append(ni.altnames, s)
				}
			}
		}
		// Find its index in the map (fallback interfaces may not have been inserted).
		if _, ok := c.netByIndex[ni.index]; !ok {
			c.netByIndex[ni.index] = ni
		}
	}
	// Resolve master names from indexes and sysfs.
	for _, ni := range c.netByIndex {
		if ni.master == "" && ni.masterIndex != 0 {
			if m := c.netByIndex[ni.masterIndex]; m != nil {
				ni.master = m.name
			}
		}
		if ni.kind == "" {
			if ni.hasDevice {
				ni.kind = "physical"
			} else {
				ni.kind = c.sysfsNetKind(ni.name)
			}
		}
	}
}

func (c *collector) sysfsNetKind(name string) string {
	dir := "sys/class/net/" + name
	switch {
	case c.exists(dir + "/bridge"):
		return "bridge"
	case c.exists(dir + "/bonding"):
		return "bond"
	case c.exists(dir+"/wireless") || c.exists(dir+"/phy80211"):
		if c.exists(dir + "/device") {
			return "wireless"
		}
		return "wireless"
	case c.exists(dir + "/device"):
		return "physical"
	}
	if c.read(dir+"/type") == "772" {
		return "loopback"
	}
	if c.read(dir+"/type") == "65534" {
		return "tun"
	}
	// Look at uevent for virtual kinds.
	ue := c.readKV(dir + "/uevent")
	if k := ue["DEVTYPE"]; k != "" {
		return k
	}
	return "virtual"
}

func (c *collector) buildNetwork() {
	indexes := make([]int, 0, len(c.netByIndex))
	for idx := range c.netByIndex {
		indexes = append(indexes, idx)
	}
	sort.Ints(indexes)
	// 1. Create nodes.
	for _, idx := range indexes {
		ni := c.netByIndex[idx]
		c.createNetNode(ni)
	}
	// 2. Network namespace node.
	netnsID := ""
	if target := c.readlink("proc/self/ns/net"); target != "" {
		inode := target
		if i := strings.IndexByte(target, '['); i >= 0 {
			inode = strings.TrimSuffix(target[i+1:], "]")
		}
		netnsID = "netns:" + sanitizeID(inode)
		c.g.AddNode(&model.Node{
			ID: netnsID, Kind: "netns", Group: model.GroupNetwork, Label: target,
			Title: "network namespace " + target, Subtitle: fmt.Sprintf("%d interfaces", len(indexes)),
			Status: "active",
			Attrs: map[string]string{
				"inode": inode, "sysfs": "/proc/self/ns/net", "type": "network namespace",
				"interface_count": strconv.Itoa(len(indexes)),
			},
		})
	}
	byName := map[string]*netInfo{}
	for _, ni := range c.netByIndex {
		byName[ni.name] = ni
	}
	// 3. Data edges: netns, master/slave, lower/upper, veth peers.
	for _, idx := range indexes {
		ni := c.netByIndex[idx]
		id := "net:" + ni.name
		if netnsID != "" {
			c.g.AddEdge(netnsID, id, "contains", model.ClassData, "netns")
		}
		// Enslaved / master.
		if ni.master != "" {
			mid := "net:" + ni.master
			if mn := c.g.Node(mid); mn != nil {
				label := "enslaved to"
				switch mn.Attrs["kind"] {
				case "bridge":
					label = "bridge port"
				case "bond":
					label = "bond member"
				case "openvswitch":
					label = "OVS port"
				case "team":
					label = "team port"
				}
				c.g.AddEdge(id, mid, label, model.ClassData, "master")
			}
		}
		// Lower device (VLAN, macvlan, ipvlan, ...).
		if ni.kind != "veth" {
			lower := c.netByIndex[ni.linkIndex]
			if lower == nil && ni.lowerName != "" {
				lower = byName[ni.lowerName]
			}
			if lower != nil && lower.name != ni.name {
				label := "lower"
				switch ni.kind {
				case "vlan":
					label = "VLAN on"
				case "macvlan":
					label = "macvlan on"
				case "ipvlan":
					label = "ipvlan on"
				case "macvtap":
					label = "macvtap on"
				case "ipvtap":
					label = "ipvtap on"
				}
				c.g.AddEdge("net:"+lower.name, id, label, model.ClassData, "lower")
			}
		}
		// veth peer.
		if ni.kind == "veth" {
			var peer *netInfo
			if ni.linkNetnsID == 0 && ni.linkIndex != 0 {
				peer = c.netByIndex[ni.linkIndex]
			}
			if peer != nil && peer.name != ni.name && ni.lowerName == "" {
				// Add one edge per pair, ordered by ifindex.
				if ni.index < peer.index {
					c.g.AddEdge(id, "net:"+peer.name, "veth peer", model.ClassData, "veth")
				}
			} else if ni.linkIndex != 0 {
				// Peer is in another namespace; create a placeholder endpoint.
				pid := "vethpeer:" + strconv.Itoa(ni.linkIndex)
				if c.g.Node(pid) == nil {
					c.g.AddNode(&model.Node{
						ID: pid, Kind: "veth-peer", Group: model.GroupNetwork,
						Label:    fmt.Sprintf("if%d (other netns)", ni.linkIndex),
						Title:    fmt.Sprintf("veth peer ifindex %d in another network namespace", ni.linkIndex),
						Subtitle: "veth endpoint in another netns", Status: "unknown",
						Attrs: map[string]string{
							"ifindex": strconv.Itoa(ni.linkIndex), "type": "veth peer endpoint",
							"detail": "The peer interface is not visible in this network namespace.",
						},
					})
				}
				c.g.AddEdge(id, pid, "veth peer", model.ClassData, "veth")
			}
		}
	}
	// 4. Addresses, default routes and naming aliases.
	for _, idx := range indexes {
		ni := c.netByIndex[idx]
		c.addNetAddressesAndAliases(ni)
	}
}

func (c *collector) createNetNode(ni *netInfo) *model.Node {
	id := "net:" + ni.name
	kind := ni.kind
	if kind == "" {
		kind = "netdev"
	}
	status := "unknown"
	up := false
	for _, f := range ni.flagNames {
		if f == "UP" {
			up = true
		}
	}
	if ni.fromSysfsOnly {
		up = ni.operstate == "up" || ni.operstate == "unknown"
	}
	switch {
	case ni.operstate == "up" || (up && (ni.operstate == "unknown" || ni.operstate == "")):
		status = "up"
	case !up || ni.operstate == "down" || ni.operstate == "lower-layer-down" || ni.operstate == "not-present":
		status = "down"
	}
	// Address subtitle preference: global IPv4, global IPv6, link-local, other.
	addrs := append([]netAddr(nil), ni.addrs...)
	sort.SliceStable(addrs, func(i, j int) bool {
		return addrRank(addrs[i]) < addrRank(addrs[j])
	})
	var addrStrings []string
	for _, a := range addrs {
		addrStrings = append(addrStrings, fmt.Sprintf("%s/%d", a.ip, a.prefix))
	}
	subtitle := ""
	if len(addrStrings) > 0 {
		subtitle = strings.Join(addrStrings[:min(2, len(addrStrings))], " · ")
	} else {
		subtitle = joinNonEmpty(" · ", kind, ni.operstate)
		if ni.address != "" && ni.address != "00:00:00:00:00:00" {
			subtitle = joinNonEmpty(" · ", subtitle, ni.address)
		}
	}
	attrs := map[string]string{
		"kind": kind, "ifindex": strconv.Itoa(ni.index), "operstate": ni.operstate,
		"flags": strings.Join(ni.flagNames, ","), "mtu": strconv.Itoa(ni.mtu),
		"mac": ni.address, "sysfs": "/sys/class/net/" + ni.name,
	}
	set := func(k, v string) {
		if v != "" {
			attrs[k] = v
		}
	}
	set("master", ni.master)
	set("slave_kind", ni.slaveKind)
	set("vlan_id", ni.oddVLAN)
	set("altnames", strings.Join(ni.altnames, ", "))
	set("ifalias", ni.ifalias)
	set("perm_address", ni.permAddress)
	set("phys_port_name", ni.physPortName)
	set("phys_switch_id", ni.physSwitchID)
	set("parent_bus", ni.parentBus)
	set("parent_dev", ni.parentDev)
	set("hwpath", ni.hwpath)
	set("driver", ni.driver)
	set("module", ni.module)
	if ni.linkIndex != 0 {
		if lower := c.netByIndex[ni.linkIndex]; lower != nil && ni.kind != "veth" {
			set("lower", lower.name)
		} else if ni.lowerName != "" && ni.kind != "veth" {
			set("lower", ni.lowerName)
		} else if ni.kind == "veth" {
			set("peer_ifindex", strconv.Itoa(ni.linkIndex))
			if ni.linkNetnsID != 0 || c.netByIndex[ni.linkIndex] == nil {
				set("peer_netns", "another namespace")
			}
		}
	}
	// Physical properties.
	dev := "sys/class/net/" + ni.name
	set("speed", c.read(dev+"/speed"))
	set("duplex", c.read(dev+"/duplex"))
	set("carrier", c.read(dev+"/carrier"))
	set("addr_assign_type", c.read(dev+"/addr_assign_type"))
	if ni.wireless {
		attrs["wireless"] = "yes"
	}
	if len(addrStrings) > 0 {
		attrs["addresses"] = strings.Join(addrStrings, ", ")
	}
	// Routes summary (all routes; default routes are also graph nodes).
	if len(ni.routes) > 0 {
		rs := append([]netRoute(nil), ni.routes...)
		sort.SliceStable(rs, func(i, j int) bool {
			if rs[i].family != rs[j].family {
				return rs[i].family < rs[j].family
			}
			if rs[i].metrics() != rs[j].metrics() {
				return rs[i].metrics() < rs[j].metrics()
			}
			return rs[i].dst < rs[j].dst
		})
		var lines []string
		for _, r := range rs {
			lines = append(lines, r.String())
		}
		attrs["routes"] = strings.Join(lines, "\n")
		attrs["route_count"] = strconv.Itoa(len(rs))
	}
	title := "network interface " + ni.name
	if kind != "physical" && kind != "wireless" && kind != "" {
		title = "network interface " + ni.name + " (" + kind + ")"
	}
	n := c.g.AddNode(&model.Node{
		ID: id, Kind: "netdev", Group: model.GroupNetwork, Label: ni.name,
		Title: title, Subtitle: subtitle, Status: status, Attrs: attrs,
	})
	if ni.hasDevice {
		c.attachHardware(id, "sys/class/net/"+ni.name+"/device", "NIC")
	}
	// Fallback sysfs relationships when netlink was not available.
	if ni.fromSysfsOnly {
		dir := "sys/class/net/" + ni.name
		if ni.masterIndex == 0 && ni.master == "" {
			if m := c.readlink(dir + "/master"); m != "" {
				attrs["master"] = filepath.Base(m)
				ni.master = filepath.Base(m)
			}
		}
	}
	return n
}

func (r netRoute) metrics() uint32 { return r.metric }

func (r netRoute) String() string {
	parts := []string{r.dst}
	if r.gw != "" {
		parts = append(parts, "via "+r.gw)
	}
	if r.dev != "" {
		parts = append(parts, "dev "+r.dev)
	}
	if r.prefsrc != "" {
		parts = append(parts, "src "+r.prefsrc)
	}
	if r.metric != 0 {
		parts = append(parts, "metric "+strconv.FormatUint(uint64(r.metric), 10))
	}
	if r.table != 254 {
		parts = append(parts, "table "+rtTableName(r.table))
	}
	if r.proto != "" && r.proto != "boot" && r.proto != "static" {
		parts = append(parts, "proto "+r.proto)
	}
	if r.typ != "" && r.typ != "unicast" {
		parts = append(parts, r.typ)
	}
	if r.scope != "" && r.scope != "global" && r.scope != "universe" {
		parts = append(parts, "scope "+r.scope)
	}
	return strings.Join(parts, " ")
}

func addrRank(a netAddr) int {
	global := a.scope == "global" || a.scope == ""
	switch {
	case a.family == unix.AF_INET && global:
		return 0
	case a.family == unix.AF_INET6 && global:
		return 1
	case a.family == unix.AF_INET:
		return 2
	default:
		return 3
	}
}

func (c *collector) addNetAddressesAndAliases(ni *netInfo) {
	id := "net:" + ni.name
	// Alternate interface names.
	for _, alt := range ni.altnames {
		if alt == "" || alt == ni.name {
			continue
		}
		key := "net/altname/" + alt
		c.addAliasNode(key, "altname/"+alt, "network alternate name "+alt, "net/altname", id,
			"alternate interface name for "+ni.name)
	}
	// MAC address as a naming alias (may point to multiple interfaces).
	mac := strings.ToLower(ni.address)
	if mac != "" && mac != "00:00:00:00:00:00" {
		key := "net/mac/" + mac
		title := "MAC address " + mac
		if existing := c.g.Node("alias:" + key); existing != nil {
			if existing.Attrs["shared_by"] != "" {
				c.g.SetAttr(existing.ID, "shared_by", existing.Attrs["shared_by"]+", "+ni.name)
			} else {
				c.g.SetAttr(existing.ID, "shared_by", ni.name)
			}
			c.g.AddEdge(existing.ID, id, "alias of", model.ClassInfo, "alias")
		} else {
			an := c.addAliasNode(key, "mac/"+mac, title, "net/mac", id, "link-layer address of "+ni.name)
			if an != nil {
				c.g.SetAttr(an.ID, "mac", mac)
			}
		}
	}
	// Descriptive ifalias is also a name alias.
	if ni.ifalias != "" {
		key := "net/ifalias/" + ni.name + "/" + ni.ifalias
		c.addAliasNode(key, "ifalias/"+ni.ifalias, "interface alias "+ni.ifalias+" for "+ni.name, "net/ifalias", id, "descriptive alias of "+ni.name)
	}
	// IP addresses.
	sorted := append([]netAddr(nil), ni.addrs...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if addrRank(sorted[i]) != addrRank(sorted[j]) {
			return addrRank(sorted[i]) < addrRank(sorted[j])
		}
		return sorted[i].ip < sorted[j].ip
	})
	for _, a := range sorted {
		famName := "IPv6"
		if a.family == unix.AF_INET {
			famName = "IPv4"
		}
		aid := fmt.Sprintf("addr:%s:%s/%d", ni.name, strings.ReplaceAll(a.ip, ":", "_"), a.prefix)
		label := fmt.Sprintf("%s/%d", a.ip, a.prefix)
		attrs := map[string]string{
			"address": label, "ip": a.ip, "prefixlen": strconv.Itoa(a.prefix),
			"family": famName, "scope": a.scope, "ifname": ni.name,
			"flags": addrFlags(a.flags),
		}
		if a.label != "" && a.label != ni.name {
			attrs["label"] = a.label
		}
		if a.broadcast != "" {
			attrs["broadcast"] = a.broadcast
		}
		if a.peer != "" {
			attrs["peer"] = a.peer
		}
		kindText := "address"
		if a.flags&1 != 0 {
			kindText = "secondary address"
		}
		c.g.AddNode(&model.Node{
			ID: aid, Kind: "address", Group: model.GroupNetwork, Label: label,
			Title:    fmt.Sprintf("%s %s on %s", famName, label, ni.name),
			Subtitle: joinNonEmpty(" · ", famName, a.scope, kindText), Status: "active",
			Attrs: attrs,
		})
		c.g.AddEdge(id, aid, kindText, model.ClassData, "address")
	}
	// Default routes become graph nodes; other routes stay in interface attrs.
	defaultCount := 0
	for _, r := range ni.routes {
		if r.dst != "default" || r.typ != "unicast" {
			continue
		}
		famName := "IPv6"
		if r.family == unix.AF_INET {
			famName = "IPv4"
		}
		defaultCount++
		rid := fmt.Sprintf("route:%s:%s:%d:%d:%d", ni.name, famName, r.table, r.metric, defaultCount)
		label := "default"
		if r.gw != "" {
			label = "default via " + r.gw
		} else {
			label = "default dev " + ni.name
		}
		attrs := map[string]string{
			"family": famName, "destination": "default", "gateway": r.gw, "dev": ni.name,
			"table": rtTableName(r.table), "metric": strconv.FormatUint(uint64(r.metric), 10),
			"protocol": r.proto, "scope": r.scope, "type": r.typ, "prefsrc": r.prefsrc,
		}
		c.g.AddNode(&model.Node{
			ID: rid, Kind: "route", Group: model.GroupNetwork, Label: label,
			Title:    fmt.Sprintf("%s default route via %s", famName, firstNonEmpty(r.gw, "dev "+ni.name)),
			Subtitle: joinNonEmpty(" · ", famName, rtTableName(r.table), "metric "+strconv.FormatUint(uint64(r.metric), 10)),
			Status:   "active", Attrs: attrs,
		})
		c.g.AddEdge(id, rid, "default route", model.ClassData, "route")
		c.g.SetAttr(id, "default_gateway", r.gw)
	}
}

func addrFlags(f uint32) string {
	var out []string
	names := []struct {
		bit  uint32
		name string
	}{
		{0x01, "secondary"}, {0x02, "nodad"}, {0x04, "optimistic"}, {0x08, "dadfailed"},
		{0x10, "homeaddress"}, {0x20, "deprecated"}, {0x40, "tentative"},
		{0x80, "permanent"}, {0x100, "mngtmpaddr"}, {0x200, "noprefixroute"},
	}
	for _, x := range names {
		if f&x.bit != 0 {
			out = append(out, x.name)
		}
	}
	return strings.Join(out, ",")
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
