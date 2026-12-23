package collect

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"wire/internal/model"
)

type alsaCardMeta struct {
	num, id, driver, name, desc string
}

var pcmNameRE = regexp.MustCompile(`^pcmC(\d+)D(\d+)([cp])$`)

// ---- ALSA ----

func (c *collector) collectAudio() {
	c.collectALSA()
	c.collectPipeWire()
	c.collectPulseAudio()
}

func (c *collector) collectALSA() {
	c.g.Source("/sys/class/sound")
	c.g.Source("/proc/asound")
	cards := parseAsoundCards(c.readLines("proc/asound/cards"))
	// Cards first.
	for _, dir := range c.dirs("sys/class/sound") {
		name := filepath.Base(dir)
		if !strings.HasPrefix(name, "card") || !isAllDigits(strings.TrimPrefix(name, "card")) {
			continue
		}
		numS := strings.TrimPrefix(name, "card")
		num := atoiSafe(numS)
		meta := cards[num]
		id := c.read(dir + "/id")
		if id == "" {
			id = meta.id
		}
		drv := ""
		if meta.driver != "" {
			drv = meta.driver
		} else {
			drv = c.driverFromPath(dir + "/device")
		}
		mod := c.moduleForDriver(drv)
		subtitle := joinNonEmpty(" · ", drv, meta.name, meta.desc)
		if subtitle == "" {
			subtitle = "ALSA sound card " + numS
		}
		title := fmt.Sprintf("ALSA sound card %d", num)
		if id != "" {
			title += " (" + id + ")"
		}
		if meta.name != "" {
			title += " · " + meta.name
		}
		attrs := map[string]string{
			"card": strconv.Itoa(num), "id": id, "driver": drv, "module": mod,
			"sysfs": "/sys/class/sound/" + name, "type": "ALSA sound card",
			"name": firstNonEmpty(meta.name, meta.desc), "description": meta.desc,
		}
		if strings.HasPrefix(drv, "USB-Audio") {
			attrs["bus"] = "usb"
		}
		if v := c.read("proc/asound/card" + numS + "/usbbus"); v != "" {
			attrs["usbbus"] = v
		}
		if v := c.read("proc/asound/card" + numS + "/usbid"); v != "" {
			attrs["usbid"] = v
		}
		if c.exists(dir + "/device") {
			attrs["hwpath"] = c.hardwarePath(dir + "/device")
		}
		nodeID := "alsa:card" + numS
		c.g.AddNode(&model.Node{
			ID: nodeID, Kind: "alsa", Group: model.GroupAudio, Label: name + " (" + firstNonEmpty(id, "?") + ")",
			Title: title, Subtitle: subtitle, Status: "active", Attrs: attrs,
		})
		c.alsaCards[numS] = nodeID
		if c.exists(dir + "/device") {
			label := "audio"
			if strings.Contains(drv, "USB") {
				label = "USB audio"
			} else if strings.Contains(drv, "HDA") {
				label = "HDA audio"
			}
			c.attachHardware(nodeID, dir+"/device", label)
		}
	}
	// Other sound class devices.
	soundNames := c.entries("sys/class/sound")
	sort.Strings(soundNames)
	for _, name := range soundNames {
		if strings.HasPrefix(name, "card") && isAllDigits(strings.TrimPrefix(name, "card")) {
			continue
		}
		dir := "sys/class/sound/" + name
		dev := c.read(dir + "/dev")
		if dev == "" {
			continue
		}
		cardNum := ""
		if m := pcmNameRE.FindStringSubmatch(name); m != nil {
			cardNum = m[1]
		} else if strings.HasPrefix(name, "controlC") {
			cardNum = strings.TrimPrefix(name, "controlC")
		} else if strings.HasPrefix(name, "hwC") {
			cardNum = strings.TrimPrefix(name, "hwC")
		} else if strings.HasPrefix(name, "midiC") {
			cardNum = strings.TrimPrefix(name, "midiC")
		} else {
			// OSS compatibility devices and sequencer/timer: read the device
			// symlink to find the card directory.
			if r := c.sysReal("class/sound/" + name + "/device"); r != "" {
				for _, part := range strings.Split(r, "/") {
					if strings.HasPrefix(part, "card") && isAllDigits(strings.TrimPrefix(part, "card")) {
						cardNum = strings.TrimPrefix(part, "card")
					}
				}
			}
		}
		cardID := c.alsaCards[cardNum]
		id := "alsa:dev:" + name
		kind := "alsa"
		label := name
		title := "ALSA device " + name
		subtitle := ""
		attrs := map[string]string{
			"dev": devNodeForSound(name), "dev_name": name, "major_minor": dev,
			"sysfs": "/sys/class/sound/" + name, "card": cardNum,
		}
		edgeLabel := ""
		switch {
		case pcmNameRE.MatchString(name):
			m := pcmNameRE.FindStringSubmatch(name)
			stream := "playback"
			streamLetter := "p"
			if m[3] == "c" {
				stream = "capture"
				streamLetter = "c"
			}
			kind = "alsa-pcm"
			title = fmt.Sprintf("ALSA PCM %s device %s on card %s", stream, m[2], m[1])
			infoRel := fmt.Sprintf("proc/asound/card%s/pcm%s%s/info", m[1], m[2], streamLetter)
			info := c.readKV(infoRel)
			subtitle = joinNonEmpty(" · ", stream, firstNonEmpty(info["id"], info["name"]), "card"+m[1]+" device "+m[2])
			attrs["stream"] = stream
			attrs["device"] = m[2]
			attrs["card"] = m[1]
			attrs["pcm_id"] = info["id"]
			attrs["pcm_name"] = info["name"]
			attrs["subdevice"] = info["subdevice"]
			attrs["subdevices_count"] = info["subdevices_count"]
			if card := c.g.Node(c.alsaCards[m[1]]); card != nil {
				attrs["module"] = card.Attrs["module"]
				attrs["driver"] = card.Attrs["driver"]
			}
			edgeLabel = "PCM " + stream
		case strings.HasPrefix(name, "controlC"):
			title = "ALSA control interface for card " + cardNum
			subtitle = "control interface · card" + cardNum
			edgeLabel = "control"
		case strings.HasPrefix(name, "hwC"):
			title = "ALSA hardware-dependent PCM " + name
			subtitle = "hardware PCM interface · card" + cardNum
			edgeLabel = "hw PCM"
		case strings.HasPrefix(name, "midiC"):
			title = "ALSA raw MIDI " + name
			subtitle = "raw MIDI · card" + cardNum
			edgeLabel = "raw MIDI"
			kind = "alsa-pcm"
		case name == "seq":
			title = "ALSA sequencer"
			subtitle = "ALSA sequencer (MIDI event routing)"
			edgeLabel = ""
		case name == "timer":
			title = "ALSA timer"
			subtitle = "ALSA sequencer timer"
		default:
			// OSS compatibility interface.
			oss := "OSS compatibility"
			switch {
			case strings.HasPrefix(name, "dsp") || strings.HasPrefix(name, "audio"):
				oss = "OSS PCM"
			case strings.HasPrefix(name, "mixer"):
				oss = "OSS mixer"
			case strings.Contains(name, "midi"):
				oss = "OSS MIDI"
			}
			title = "ALSA " + oss + " device /dev/" + name
			subtitle = joinNonEmpty(" · ", oss, "card"+cardNum)
			edgeLabel = oss
			kind = "alsa-pcm"
		}
		if subtitle == "" {
			subtitle = name
		}
		intName := "alsa-pcm"
		if kind == "alsa" {
			intName = "alsa"
		}
		c.g.AddNode(&model.Node{
			ID: id, Kind: kind, Group: model.GroupAudio, Label: label,
			Title: title, Subtitle: subtitle, Status: "active", Attrs: attrs,
		})
		_ = intName
		if cardID != "" && edgeLabel != "" {
			c.g.AddEdge(cardID, id, edgeLabel, model.ClassData, "alsa")
		}
	}
}

func devNodeForSound(name string) string {
	if strings.HasPrefix(name, "seq") || name == "timer" {
		return "/dev/snd/" + name
	}
	if strings.HasPrefix(name, "pcm") || strings.HasPrefix(name, "control") || strings.HasPrefix(name, "hw") || strings.HasPrefix(name, "midiC") {
		return "/dev/snd/" + name
	}
	return "/dev/" + name
}

func parseAsoundCards(lines []string) map[int]alsaCardMeta {
	out := map[int]alsaCardMeta{}
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "---") {
			continue
		}
		// Example: " 0 [Gen            ]: USB-Audio - Scarlett 4i4 4th Gen"
		f := strings.Fields(t)
		if len(f) < 2 || !isAllDigits(f[0]) {
			continue
		}
		num := atoiSafe(f[0])
		meta := alsaCardMeta{num: f[0]}
		if a := strings.Index(t, "["); a >= 0 {
			if b := strings.Index(t[a:], "]"); b > 0 {
				meta.id = strings.TrimSpace(t[a+1 : a+b])
			}
		}
		if a := strings.Index(t, "]:"); a >= 0 {
			rest := strings.TrimSpace(t[a+2:])
			if drv, name, ok := strings.Cut(rest, " - "); ok {
				meta.driver, meta.name = strings.TrimSpace(drv), strings.TrimSpace(name)
			} else {
				meta.driver = rest
			}
		}
		// Next indented line is the long description.
		if i+1 < len(lines) {
			next := lines[i+1]
			if len(next) > 0 && (next[0] == ' ' || next[0] == '\t') {
				nt := strings.TrimSpace(next)
				if nt != "" && !strings.HasPrefix(nt, "[") {
					meta.desc = nt
				}
			}
		}
		out[num] = meta
	}
	return out
}

// ---- PipeWire ----

type pwObject struct {
	ID   int    `json:"id"`
	Type string `json:"type"`
	Info struct {
		Props map[string]any `json:"props"`
		State string         `json:"state"`
		Name  string         `json:"name"`
	} `json:"info"`
}

type pwPort struct {
	id        int
	nodeID    int
	name      string
	alias     string
	direction string
	group     string
	physical  string
	terminal  string
	props     map[string]string
}

func pwS(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		return fmt.Sprint(x)
	}
}

func (c *collector) collectPipeWire() {
	if !c.haveCmd("pw-dump") {
		return
	}
	b, err := c.runCmd("pw-dump")
	if err != nil || len(b) == 0 {
		c.g.Warn("pw-dump failed (%v); PipeWire audio mappings are unavailable.", err)
		return
	}
	c.g.Source("pw-dump (PipeWire devices, nodes, ports, links)")
	var objs []pwObject
	if err := json.Unmarshal(b, &objs); err != nil {
		c.g.Warn("pw-dump returned unparseable JSON: %v", err)
		return
	}
	devices := map[int]*pwObject{}
	nodes := map[int]*pwObject{}
	ports := map[int]*pwPort{}
	links := []*pwObject{}
	clients := map[int]string{}
	for i := range objs {
		o := &objs[i]
		switch o.Type {
		case "PipeWire:Interface:Device":
			devices[o.ID] = o
		case "PipeWire:Interface:Node":
			nodes[o.ID] = o
		case "PipeWire:Interface:Port":
			p := o.Info.Props
			port := &pwPort{
				id: o.ID, nodeID: atoiSafe(pwS(p, "node.id")), name: pwS(p, "port.name"),
				alias: pwS(p, "port.alias"), direction: pwS(p, "port.direction"),
				group: pwS(p, "port.group"), physical: pwS(p, "port.physical"),
				terminal: pwS(p, "port.terminal"), props: map[string]string{},
			}
			ports[o.ID] = port
		case "PipeWire:Interface:Link":
			links = append(links, o)
		case "PipeWire:Interface:Client":
			p := o.Info.Props
			name := firstNonEmpty(pwS(p, "application.name"), pwS(p, "application.process.binary"))
			if name != "" {
				clients[o.ID] = name
			}
		}
	}
	// Map PipeWire ids to WIRE node ids.
	nodeMap := map[int]string{}
	devMap := map[int]string{}
	devByName := map[string]int{}
	nodeByName := map[string]int{}
	// 1. Audio devices.
	devIDs := make([]int, 0, len(devices))
	for id, o := range devices {
		mc := pwS(o.Info.Props, "media.class")
		if mc == "" {
			continue
		}
		devIDs = append(devIDs, id)
	}
	sort.Ints(devIDs)
	for _, id := range devIDs {
		o := devices[id]
		p := o.Info.Props
		mc := pwS(p, "media.class")
		name := firstNonEmpty(pwS(p, "device.name"), pwS(p, "device.description"))
		desc := firstNonEmpty(pwS(p, "device.description"), pwS(p, "device.nick"), name)
		bus := pwS(p, "device.bus")
		alsaCard := firstNonEmpty(pwS(p, "api.alsa.card"), pwS(p, "alsa.card"))
		subtitle := joinNonEmpty(" · ", mc, bus, desc)
		attrs := map[string]string{
			"pw_id": strconv.Itoa(id), "media_class": mc, "node_name": name,
			"description": desc, "bus": bus, "type": "PipeWire device",
			"api_alsa_card": alsaCard, "device_id": strconv.Itoa(id),
		}
		set := func(k, v string) {
			if v != "" {
				attrs[k] = v
			}
		}
		set("api_alsa_path", pwS(p, "api.alsa.path"))
		set("sysfs", pwS(p, "sysfs.path"))
		set("device_bus_id", pwS(p, "device.bus-id"))
		set("device_bus_path", pwS(p, "device.bus_path"))
		nodeID := "pwdev:" + strconv.Itoa(id)
		c.g.AddNode(&model.Node{
			ID: nodeID, Kind: "pw-device", Group: model.GroupAudio, Label: desc,
			Title: "PipeWire device " + name, Subtitle: subtitle, Status: "active", Attrs: attrs,
		})
		devMap[id] = nodeID
		devByName[name] = id
		// ALSA card link.
		if alsaCard != "" {
			if cardID := c.alsaCards[alsaCard]; cardID != "" {
				c.g.AddEdge(cardID, nodeID, "PipeWire device", model.ClassData, "pw-device")
				if card := c.g.Node(cardID); card != nil {
					if m := card.Attrs["module"]; m != "" {
						c.g.SetAttr(nodeID, "module", m)
					}
					c.g.SetAttr(nodeID, "driver", card.Attrs["driver"])
				}
			}
		}
		// Bluetooth devices get a link from the adapter through a btdev node.
		if bus == "bluetooth" || strings.HasPrefix(name, "bluez_card.") {
			c.linkBluetoothAudioDevice(nodeID, name, desc, id)
		}
	}
	// 2. Nodes.
	nodeIDs := make([]int, 0, len(nodes))
	for id := range nodes {
		nodeIDs = append(nodeIDs, id)
	}
	sort.Ints(nodeIDs)
	for _, id := range nodeIDs {
		o := nodes[id]
		p := o.Info.Props
		mc := pwS(p, "media.class")
		if mc == "" {
			continue // driver nodes without a media class
		}
		// Only audio/midi nodes are relevant here.
		if !(strings.HasPrefix(mc, "Audio/") || strings.HasPrefix(mc, "Midi/") || strings.HasPrefix(mc, "Stream/") || strings.HasPrefix(mc, "Video/")) {
			continue
		}
		if strings.HasPrefix(mc, "Video/") {
			continue
		}
		nodeName := pwS(p, "node.name")
		desc := firstNonEmpty(pwS(p, "node.description"), pwS(p, "node.nick"), stripNodeName(nodeName))
		app := firstNonEmpty(pwS(p, "application.name"), pwS(p, "application.process.binary"))
		if app == "" {
			if cid := pwS(p, "client.id"); cid != "" {
				app = clients[atoiSafe(cid)]
			}
		}
		if app == "" {
			app = pwS(p, "node.driver") // rarely set; harmless
		}
		state := o.Info.State
		status := "active"
		if state == "suspended" || state == "idle" {
			status = "inactive"
		} else if state == "error" {
			status = "error"
		}
		kindDesc := mediaClassShort(mc)
		attrs := map[string]string{
			"pw_id": strconv.Itoa(id), "media_class": mc, "node_name": nodeName,
			"description": desc, "state": state, "type": "PipeWire " + kindDesc,
			"api_alsa_card": firstNonEmpty(pwS(p, "api.alsa.pcm.card"), pwS(p, "api.alsa.card"), pwS(p, "alsa.card")),
		}
		set := func(k, v string) {
			if v != "" {
				attrs[k] = v
			}
		}
		set("client", firstNonEmpty(app, clients[atoiSafe(pwS(p, "client.id"))]))
		set("application", pwS(p, "application.name"))
		set("binary", pwS(p, "application.process.binary"))
		set("pid", pwS(p, "application.process.id"))
		pcmCard := firstNonEmpty(pwS(p, "api.alsa.pcm.card"), pwS(p, "alsa.card"))
		pcmPath := pwS(p, "api.alsa.path")
		pcmDev := firstNonEmpty(pwS(p, "api.alsa.pcm.device"), pwS(p, "alsa.device"))
		if pcmDev == "" {
			// PipeWire playback nodes often only expose "hw:0,0" or "hw:0".
			if i := strings.IndexByte(pcmPath, ','); i >= 0 {
				pcmDev = strings.TrimSpace(pcmPath[i+1:])
			} else {
				pcmDev = "0"
			}
		}
		pcmStream := pwS(p, "api.alsa.pcm.stream")
		set("api_alsa_pcm", pcmCard)
		set("api_alsa_pcm_device", pcmDev)
		set("api_alsa_pcm_stream", pcmStream)
		set("api_alsa_path", pcmPath)
		set("device_id", pwS(p, "device.id"))
		set("priority", pwS(p, "priority.session"))
		set("serial", pwS(p, "object.serial"))
		set("node_nick", pwS(p, "node.nick"))
		set("node_virtual", pwS(p, "node.virtual"))
		subtitle := joinNonEmpty(" · ", kindDesc, state, desc)
		if strings.HasPrefix(mc, "Stream/") && attrs["client"] != "" {
			subtitle = joinNonEmpty(" · ", kindDesc, attrs["client"], state)
		}
		nodeID := "pwnode:" + strconv.Itoa(id)
		c.g.AddNode(&model.Node{
			ID: nodeID, Kind: "pw-node", Group: model.GroupAudio, Label: desc,
			Title: "PipeWire " + kindDesc + " " + nodeName, Subtitle: subtitle, Status: status, Attrs: attrs,
		})
		nodeMap[id] = nodeID
		if nodeName != "" {
			nodeByName[nodeName] = id
		}
		// Parent device.
		devID := atoiSafe(pwS(p, "device.id"))
		if devID != 0 && devMap[devID] != "" {
			c.g.AddEdge(devMap[devID], nodeID, "provides", model.ClassData, "pw-node")
		}
		// ALSA PCM link (when the PCM card/device/stream are known).
		pc, pd, ps := pcmCard, pcmDev, pcmStream
		if pc != "" && pd != "" && ps != "" {
			if pid := c.alsaPCMNode(pc, pd, ps); pid != "" {
				c.g.AddEdge(pid, nodeID, "routes to", model.ClassData, "pw-alsa-pcm")
			}
		}
	}
	// 3. Attach port lists to nodes.
	portIDs := make([]int, 0, len(ports))
	for id := range ports {
		portIDs = append(portIDs, id)
	}
	sort.Ints(portIDs)
	for _, id := range portIDs {
		port := ports[id]
		nodeID := nodeMap[port.nodeID]
		if nodeID == "" {
			continue
		}
		dir := "out"
		if port.direction == "in" {
			dir = "in"
		}
		c.g.SetAttr(nodeID, "ports", appendAttrLine(c.g.Node(nodeID).Attrs["ports"], fmt.Sprintf("%s (%s)", firstNonEmpty(port.name, port.alias), dir)))
	}
	// 4. Links between PipeWire nodes.
	for _, l := range links {
		p := l.Info.Props
		outNode := atoiSafe(firstNonEmpty(pwS(p, "link.output-node"), pwS(p, "link.output.node")))
		inNode := atoiSafe(firstNonEmpty(pwS(p, "link.input-node"), pwS(p, "link.input.node")))
		if outNode == 0 || inNode == 0 {
			continue
		}
		from, to := nodeMap[outNode], nodeMap[inNode]
		if from == "" || to == "" {
			continue
		}
		outPort := atoiSafe(firstNonEmpty(pwS(p, "link.output-port"), pwS(p, "link.output.port")))
		inPort := atoiSafe(firstNonEmpty(pwS(p, "link.input-port"), pwS(p, "link.input.port")))
		label := "PipeWire link"
		if op := ports[outPort]; op != nil {
			label = "PW " + firstNonEmpty(op.name, op.alias)
		}
		if ip := ports[inPort]; ip != nil {
			label += " → " + firstNonEmpty(ip.name, ip.alias)
		}
		c.g.AddEdge(from, to, label, model.ClassData, "pw-link")
	}
	// 5. JACK ports exposed through PipeWire.
	for _, id := range portIDs {
		port := ports[id]
		if !isJackPort(port, nodes[port.nodeID]) {
			continue
		}
		pnode := nodeMap[port.nodeID]
		if pnode == "" {
			continue
		}
		alias := firstNonEmpty(port.alias, port.name)
		client := alias
		if i := strings.IndexByte(alias, ':'); i > 0 {
			client = alias[:i]
		}
		jid := "jack:" + strconv.Itoa(id)
		c.g.AddNode(&model.Node{
			ID: jid, Kind: "jack-port", Group: model.GroupAudio, Label: alias,
			Title: "JACK port " + alias, Subtitle: joinNonEmpty(" · ", "JACK", port.direction, client),
			Status: "active",
			Attrs: map[string]string{
				"jack_port": alias, "jack_client": client, "port_name": port.name,
				"port_alias": port.alias, "direction": port.direction, "port_group": port.group,
				"port_id": strconv.Itoa(id), "pw_node_id": strconv.Itoa(port.nodeID),
				"physical": port.physical, "terminal": port.terminal, "type": "JACK port (via PipeWire)",
			},
		})
		c.g.AddEdge(pnode, jid, "JACK port", model.ClassData, "jack-port")
	}
}

func appendAttrLine(old, line string) string {
	if old == "" {
		return line
	}
	return old + "\n" + line
}

func (c *collector) alsaPCMNode(card, device, stream string) string {
	for _, n := range c.g.Nodes {
		if n.Kind == "alsa-pcm" && n.Attrs["card"] == card && n.Attrs["device"] == device && n.Attrs["stream"] == stream {
			return n.ID
		}
	}
	return ""
}

func stripNodeName(name string) string {
	if i := strings.LastIndex(name, "."); i > 0 && i > len(name)-24 {
		return name[i+1:]
	}
	return name
}

func mediaClassShort(mc string) string {
	switch mc {
	case "Audio/Sink":
		return "sink"
	case "Audio/Source":
		return "source"
	case "Audio/Duplex":
		return "duplex"
	case "Audio/Source/Virtual":
		return "virtual source"
	case "Audio/Sink/Virtual":
		return "virtual sink"
	case "Midi/Bridge":
		return "MIDI bridge"
	case "Midi/Source", "Midi/Sink":
		return "MIDI " + strings.ToLower(strings.TrimPrefix(mc, "Midi/"))
	case "Stream/Output/Audio":
		return "playback stream"
	case "Stream/Input/Audio":
		return "capture stream"
	case "Stream/Input/Audio/Internal":
		return "internal capture stream"
	case "Stream/Output/Audio/Internal":
		return "internal playback stream"
	}
	if strings.HasPrefix(mc, "Stream/Output") {
		return "playback stream"
	}
	if strings.HasPrefix(mc, "Stream/Input") {
		return "capture stream"
	}
	return mc
}

func isJackPort(p *pwPort, node *pwObject) bool {
	if p == nil {
		return false
	}
	if !strings.Contains(firstNonEmpty(p.alias, p.name), ":") {
		return false
	}
	if strings.HasPrefix(p.group, "client_") {
		return true
	}
	if node != nil {
		mc := pwS(node.Info.Props, "media.class")
		if strings.HasPrefix(mc, "Midi/") {
			return true
		}
		if v := pwS(node.Info.Props, "jack.client"); v != "" {
			return true
		}
	}
	return false
}

// ---- PulseAudio ----

type pulseInfo struct {
	serverName, serverVersion, defaultSink, defaultSource string
}

func (c *collector) collectPulseAudio() {
	if !c.haveCmd("pactl") {
		return
	}
	infoOut, err := c.runCmd("pactl", "info")
	if err != nil {
		// No running PulseAudio/PipeWire-Pulse server for this user.
		return
	}
	pi := pulseInfo{}
	for _, line := range strings.Split(string(infoOut), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "Server Name":
			pi.serverName = v
		case "Server Version":
			pi.serverVersion = v
		case "Default Sink":
			pi.defaultSink = v
		case "Default Source":
			pi.defaultSource = v
		}
	}
	c.g.Source("pactl (PulseAudio/PipeWire-Pulse mappings)")
	server := joinNonEmpty(" ", pi.serverName, pi.serverVersion)
	// Index maps.
	pulseCardNodes := map[int]string{}     // pulse card index -> node
	pulseCardByName := map[string]string{} // alsa_card.* name -> node
	pulseSinkNodes := map[int]string{}     // pulse sink index -> node
	pulseSourceNodes := map[int]string{}   // pulse source index -> node
	pulseCardOfSink := map[int]string{}    // sink index -> pulse card node id

	// Cards.
	var cards []map[string]any
	if out, err := c.runCmd("pactl", "-f", "json", "list", "cards"); err == nil {
		_ = json.Unmarshal(out, &cards)
	}
	for _, card := range cards {
		idx := intFromAny(card["index"])
		name := strFromAny(card["name"])
		props := mapAny(card["properties"])
		desc := firstNonEmpty(strFromAny(card["description"]), pwS(props, "device.description"), name)
		alsaCard := firstNonEmpty(pwS(props, "api.alsa.card"), pwS(props, "alsa.card"))
		// Find the PipeWire device for this card.
		target := ""
		if id, ok := c.pwDeviceByName(name); ok {
			target = id
		}
		cardNodeID := target
		if cardNodeID == "" {
			// Pure PulseAudio card (or PipeWire device missing from pw-dump).
			cardNodeID = "pulse:card:" + strconv.Itoa(idx)
			subtitle := joinNonEmpty(" · ", "PulseAudio card", strFromAny(card["driver"]), desc)
			c.g.AddNode(&model.Node{
				ID: cardNodeID, Kind: "pulse-node", Group: model.GroupAudio, Label: desc,
				Title: "PulseAudio card " + name, Subtitle: subtitle, Status: "active",
				Attrs: map[string]string{
					"pulse_index": strconv.Itoa(idx), "node_name": name, "driver": strFromAny(card["driver"]),
					"description": desc, "api_alsa_card": alsaCard, "type": "PulseAudio card",
					"pulse_server": server,
				},
			})
			if alsaCard != "" {
				if aid := c.alsaCards[alsaCard]; aid != "" {
					c.g.AddEdge(aid, cardNodeID, "PulseAudio card", model.ClassData, "pulse-card")
				}
			}
		}
		pulseCardNodes[idx] = cardNodeID
		pulseCardByName[name] = cardNodeID
		// Annotate card node with PulseAudio info.
		if n := c.g.Node(cardNodeID); n != nil {
			c.g.SetAttr(cardNodeID, "pulse_card_index", strconv.Itoa(idx))
			c.g.SetAttr(cardNodeID, "pulse_card_name", name)
			c.g.SetAttr(cardNodeID, "pulse_driver", strFromAny(card["driver"]))
			if ap, ok := card["active_profile"].(map[string]any); ok {
				c.g.SetAttr(cardNodeID, "pulse_active_profile", strFromAny(ap["description"]))
			}
			c.g.SetAttr(cardNodeID, "pulse_server", server)
			if alsaCard != "" {
				c.g.SetAttr(cardNodeID, "api_alsa_card", alsaCard)
			}
		}
	}
	// helper to attach a sink/source to an existing PipeWire node or create one.
	attachStreamEndpoint := func(kindWord, mediaClass string, obj map[string]any, defaults map[int]string) string {
		idx := intFromAny(obj["index"])
		name := strFromAny(obj["name"])
		desc := firstNonEmpty(strFromAny(obj["description"]), name)
		props := mapAny(obj["properties"])
		state := firstNonEmpty(strFromAny(obj["state"]), "unknown")
		isDefault := name == defaults[0] || (kindWord == "sink" && name == pi.defaultSink) || (kindWord == "source" && name == pi.defaultSource)
		vol := pulseVolume(obj["volume"])
		// Match by node.name.
		nodeID := ""
		if id, ok := c.pwNodeByName(name); ok {
			nodeID = id
		}
		if nodeID == "" {
			for _, cand := range []string{pwS(props, "node.name"), pwS(props, "pulse.name")} {
				if cand == "" {
					continue
				}
				if id, ok := c.pwNodeByName(cand); ok {
					nodeID = id
					break
				}
			}
		}
		if nodeID == "" {
			// Create a PulseAudio endpoint node (pure PulseAudio server or an
			// endpoint hidden from PipeWire).
			nodeID = "pulse:" + kindWord + ":" + strconv.Itoa(idx)
			status := "active"
			if state == "SUSPENDED" || state == "IDLE" {
				status = "inactive"
			}
			attrs := map[string]string{
				"pulse_index": strconv.Itoa(idx), "node_name": name, "description": desc,
				"media_class": mediaClass, "state": state, "driver": strFromAny(obj["driver"]),
				"sample_specification": strFromAny(obj["sample_specification"]),
				"channel_map":          strFromAny(obj["channel_map"]), "type": "PulseAudio " + kindWord,
				"pulse_server": server,
			}
			if vol != "" {
				attrs["pulse_volume"] = vol
			}
			if b, ok := obj["mute"].(bool); ok {
				attrs["mute"] = strconv.FormatBool(b)
			}
			c.g.AddNode(&model.Node{
				ID: nodeID, Kind: "pulse-node", Group: model.GroupAudio, Label: desc,
				Title:    "PulseAudio " + kindWord + " " + name,
				Subtitle: joinNonEmpty(" · ", kindWord, state, desc), Status: status, Attrs: attrs,
			})
		}
		// Annotate (whether matched or newly created).
		c.g.SetAttr(nodeID, "pulse_index", strconv.Itoa(idx))
		c.g.SetAttr(nodeID, "pulse_state", state)
		c.g.SetAttr(nodeID, "pulse_driver", strFromAny(obj["driver"]))
		c.g.SetAttr(nodeID, "pulse_server", server)
		if vol != "" {
			c.g.SetAttr(nodeID, "pulse_volume", vol)
		}
		if isDefault {
			c.g.SetAttr(nodeID, "pulse_default", "yes")
		}
		if b, ok := obj["mute"].(bool); ok {
			c.g.SetAttr(nodeID, "mute", strconv.FormatBool(b))
		}
		if mon := strFromAny(obj["monitor_source"]); mon != "" {
			c.g.SetAttr(nodeID, "monitor_source", mon)
		}
		// Link to PulseAudio card by card property or name prefix.
		cardNode := ""
		if ac := firstNonEmpty(pwS(props, "alsa.card"), pwS(props, "api.alsa.card"), pwS(props, "device.card")); ac != "" {
			for _, cn := range pulseCardNodes {
				if n := c.g.Node(cn); n != nil && (n.Attrs["api_alsa_card"] == ac || n.Attrs["card"] == ac) {
					cardNode = cn
				}
			}
		}
		if cardNode == "" {
			for cname, cn := range pulseCardByName {
				if cname != "" && strings.HasPrefix(name, cname) {
					cardNode = cn
				}
			}
		}
		if cardNode != "" && cardNode != nodeID {
			cn := c.g.Node(cardNode)
			// A PipeWire device already reaches its nodes through the
			// "provides" edge; only add an explicit edge for pure PulseAudio
			// cards or unmatched PulseAudio endpoints.
			if cn != nil && cn.Kind != "pw-device" {
				c.g.AddEdge(cardNode, nodeID, "PulseAudio "+kindWord, model.ClassData, "pulse-endpoint")
			}
		}
		// If the matched node is a PipeWire node not yet linked to a device,
		// link from the PulseAudio card if different from the PW device.
		if pcn := c.g.Node(nodeID); pcn != nil && pcn.Kind == "pw-node" && cardNode != "" {
			hasDevice := false
			for _, e := range c.g.InEdges(nodeID) {
				if e.Kind == "pw-node" {
					hasDevice = true
				}
			}
			if !hasDevice {
				c.g.AddEdge(cardNode, nodeID, "provides", model.ClassData, "pulse-endpoint")
			}
		}
		return nodeID
	}
	// Sinks.
	var sinks []map[string]any
	if out, err := c.runCmd("pactl", "-f", "json", "list", "sinks"); err == nil {
		_ = json.Unmarshal(out, &sinks)
	}
	for _, s := range sinks {
		idx := intFromAny(s["index"])
		id := attachStreamEndpoint("sink", "Audio/Sink", s, map[int]string{0: pi.defaultSink})
		pulseSinkNodes[idx] = id
		_ = pulseCardOfSink
	}
	// Sources.
	var sources []map[string]any
	if out, err := c.runCmd("pactl", "-f", "json", "list", "sources"); err == nil {
		_ = json.Unmarshal(out, &sources)
	}
	for _, s := range sources {
		idx := intFromAny(s["index"])
		id := attachStreamEndpoint("source", "Audio/Source", s, map[int]string{0: pi.defaultSource})
		pulseSourceNodes[idx] = id
	}
	// Helper to create stream nodes for sink-inputs / source-outputs.
	endpointIndexKey := func(obj map[string]any, key string) int {
		return intFromAny(obj[key])
	}
	createStream := func(kindWord string, obj map[string]any) {
		idx := intFromAny(obj["index"])
		props := mapAny(obj["properties"])
		app := firstNonEmpty(pwS(props, "application.name"), pwS(props, "application.process.binary"), pwS(props, "media.name"), "unknown application")
		media := firstNonEmpty(pwS(props, "media.name"), pwS(props, "media.title"), app)
		clientID := intFromAny(obj["client"])
		streamDesc := media
		if streamDesc == "" || streamDesc == app {
			streamDesc = app
		}
		var endpointID string
		edgeLabel := ""
		if kindWord == "sink-input" {
			endpointID = pulseSinkNodes[endpointIndexKey(obj, "sink")]
			edgeLabel = "PulseAudio sink-input"
		} else {
			endpointID = pulseSourceNodes[endpointIndexKey(obj, "source")]
			edgeLabel = "PulseAudio source-output"
		}
		if endpointID == "" {
			return
		}
		sid := "pulse:" + kindWord + ":" + strconv.Itoa(idx)
		attrs := map[string]string{
			"pulse_index": strconv.Itoa(idx), "application": app, "media_name": media,
			"client": strconv.Itoa(clientID), "driver": strFromAny(obj["driver"]),
			"type": "PulseAudio " + kindWord, "pulse_server": server,
			"corked": strFromAny(obj["corked"]), "mute": strFromAny(obj["mute"]),
		}
		if v := pulseVolume(obj["volume"]); v != "" {
			attrs["pulse_volume"] = v
		}
		for _, k := range []string{"application.process.id", "application.process.binary", "media.role"} {
			if v := pwS(props, k); v != "" {
				attrs[strings.ReplaceAll(k, ".", "_")] = v
			}
		}
		c.g.AddNode(&model.Node{
			ID: sid, Kind: "pulse-node", Group: model.GroupAudio, Label: streamDesc,
			Title:    "PulseAudio " + kindWord + " " + media + " (" + app + ")",
			Subtitle: joinNonEmpty(" · ", "stream", app, "corked "+strFromAny(obj["corked"])),
			Status:   "active", Attrs: attrs,
		})
		c.g.SetAttr(endpointID, "pulse_streams", appendAttrLine(c.g.Node(endpointID).Attrs["pulse_streams"], streamDesc))
		if kindWord == "sink-input" {
			// Audio signal direction: application stream -> sink.
			c.g.AddEdge(sid, endpointID, edgeLabel, model.ClassData, "pulse-stream")
		} else {
			// Audio signal direction: source -> recording application.
			c.g.AddEdge(endpointID, sid, edgeLabel, model.ClassData, "pulse-stream")
		}
	}
	var sinkInputs []map[string]any
	if out, err := c.runCmd("pactl", "-f", "json", "list", "sink-inputs"); err == nil {
		_ = json.Unmarshal(out, &sinkInputs)
	}
	for _, s := range sinkInputs {
		createStream("sink-input", s)
	}
	var sourceOutputs []map[string]any
	if out, err := c.runCmd("pactl", "-f", "json", "list", "source-outputs"); err == nil {
		_ = json.Unmarshal(out, &sourceOutputs)
	}
	for _, s := range sourceOutputs {
		createStream("source-output", s)
	}
}

// pwDeviceByName finds the WIRE node for a PipeWire device by its
// device.name property.
func (c *collector) pwDeviceByName(name string) (string, bool) {
	for _, n := range c.g.Nodes {
		if n.Kind == "pw-device" && n.Attrs["node_name"] == name {
			return n.ID, true
		}
	}
	return "", false
}

func (c *collector) pwNodeByName(name string) (string, bool) {
	if name == "" {
		return "", false
	}
	for _, n := range c.g.Nodes {
		if n.Kind == "pw-node" && n.Attrs["node_name"] == name {
			return n.ID, true
		}
	}
	return "", false
}

func mapAny(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func strFromAny(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return fmt.Sprint(x)
	}
}

func intFromAny(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case string:
		n, _ := strconv.Atoi(x)
		return n
	}
	return 0
}

// pulseVolume condenses the first channel of a pactl volume object.
func pulseVolume(v any) string {
	m := mapAny(v)
	if len(m) == 0 {
		return ""
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	first := mapAny(m[keys[0]])
	pct := strFromAny(first["value_percent"])
	db := strFromAny(first["db"])
	if pct == "" {
		return ""
	}
	if db != "" {
		return pct + " (" + db + ")"
	}
	return pct
}

// linkBluetoothAudioDevice creates a Bluetooth device node for a bluez audio
// card and links it from the Bluetooth adapter.
func (c *collector) linkBluetoothAudioDevice(pwDevID, name, desc string, pwID int) {
	mac := ""
	if strings.HasPrefix(name, "bluez_card.") {
		mac = strings.TrimPrefix(name, "bluez_card.")
		mac = strings.ReplaceAll(mac, "_", ":")
	}
	if mac == "" {
		return
	}
	mac = strings.ToUpper(mac)
	btID := "btdev:" + mac
	if c.g.Node(btID) == nil {
		c.g.AddNode(&model.Node{
			ID: btID, Kind: "btdev", Group: model.GroupAudio, Label: desc,
			Title: "Bluetooth device " + mac, Subtitle: joinNonEmpty(" · ", "Bluetooth audio", desc),
			Status: "active",
			Attrs:  map[string]string{"mac": mac, "type": "Bluetooth audio device", "description": desc},
		})
	}
	c.g.AddEdge(btID, pwDevID, "Bluetooth audio", model.ClassData, "bt-audio")
	// Link from Bluetooth adapters (audio routing uses the first available).
	adapters := c.g.Nodes
	var ids []string
	for _, n := range adapters {
		if n.Kind == "bluetooth" {
			ids = append(ids, n.ID)
		}
	}
	sort.Strings(ids)
	if len(ids) > 0 {
		c.g.AddEdge(ids[0], btID, "Bluetooth link", model.ClassData, "bt-link")
	}
}
