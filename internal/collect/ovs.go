package collect

import (
	"strings"

	"wire/internal/model"
)

// collectOVS adds Open vSwitch bridge memberships when ovs-vsctl can reach the
// OVSDB socket. Without permission the physical slaves still map to
// ovs-system; a warning explains why internal OVS ports are not grouped.
func (c *collector) collectOVS() {
	if c.root != "/" {
		return
	}
	out, err := c.runCmd("ovs-vsctl", "--timeout=2", "show")
	if err != nil {
		if c.exists("run/openvswitch/db.sock") || c.exists("var/run/openvswitch/db.sock") {
			c.g.Warn("Open vSwitch database is not accessible (%v); OVS bridge membership is incomplete (internal OVS ports appear unlinked, physical slaves still map to ovs-system).", err)
		}
		return
	}
	bridges := map[string][]string{}
	curBridge := ""
	inPorts := false
	for _, raw := range strings.Split(string(out), "\n") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		line := strings.TrimSpace(raw)
		switch {
		case indent == 0 && strings.HasPrefix(line, "Bridge "):
			curBridge = strings.Trim(strings.TrimPrefix(line, "Bridge "), `"`)
			bridges[curBridge] = nil
			inPorts = false
		case indent == 4 && strings.HasPrefix(line, "Port "):
			inPorts = true
		case indent == 8 && strings.HasPrefix(line, "Interface ") && curBridge != "" && inPorts:
			iface := strings.Trim(strings.TrimPrefix(line, "Interface "), `"`)
			bridges[curBridge] = appendUnique(bridges[curBridge], iface)
		case indent <= 4:
			if indent == 4 {
				inPorts = false
			}
		}
	}
	if len(bridges) == 0 {
		return
	}
	c.g.Source("ovs-vsctl show (Open vSwitch bridges and ports)")
	for br, ifaces := range bridges {
		id := "ovsbr:" + br
		c.g.AddNode(&model.Node{
			ID: id, Kind: "netdev", Group: model.GroupNetwork, Label: br,
			Title:    "Open vSwitch bridge " + br,
			Subtitle: joinNonEmpty(" · ", "Open vSwitch bridge", itoa(len(ifaces))+" ports"),
			Status:   "active",
			Attrs: map[string]string{
				"kind": "openvswitch-bridge", "type": "Open vSwitch bridge",
				"ports": strings.Join(ifaces, ", "), "bridge": br,
			},
		})
		for _, iface := range ifaces {
			nid := "net:" + iface
			if c.g.Node(nid) == nil {
				continue
			}
			c.g.AddEdge(nid, id, "OVS port", model.ClassData, "ovs-port")
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
