package collect

import (
	"path"
	"sort"
	"strconv"
	"strings"

	"wire/internal/model"
)

type systemdUnit struct {
	name      string
	fragment  string // path relative to the scanned root, e.g. /etc/systemd/system/foo.service
	kind      string
	desc      string
	execStart string
	requires  []string
	wants     []string
	requisite []string
	bindsTo   []string
	partOf    []string
	after     []string
	before    []string
	wantedBy  []string
	reqBy     []string
	listen    string
	what      string
	where     string
	fstype    string

	loadState    string
	active       string
	sub          string
	fileState    string
	hasRuntime   bool
	mainPID      int
	controlGroup string
}

func systemdKindForName(name string) (kind, label string) {
	ext := path.Ext(name)
	switch ext {
	case ".service":
		return "service", "systemd service"
	case ".socket":
		return "socket", "systemd socket"
	case ".timer":
		return "timer", "systemd timer"
	case ".target":
		return "target", "systemd target"
	case ".mount":
		return "mount-unit", "systemd mount unit"
	case ".automount":
		return "automount", "systemd automount"
	case ".swap":
		return "swap-unit", "systemd swap unit"
	case ".path":
		return "path-unit", "systemd path unit"
	case ".slice":
		return "slice", "systemd slice"
	case ".scope":
		return "scope", "systemd scope"
	case ".device":
		return "device-unit", "systemd device unit"
	}
	return "", ""
}

// parseSystemdMountPath converts a systemd mount unit name such as
// boot.mount, boot-efi.mount or -.mount into its mountpoint (/boot, /boot/efi,
// /). systemd escapes '-' as \x2d and '/' as '-'.
func parseSystemdMountPath(unit string) string {
	s := strings.TrimSuffix(unit, ".mount")
	if s == "" {
		return ""
	}
	if s == "-" {
		return "/"
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && s[i+1] == 'x' {
			hi, ok1 := hexVal(s[i+2])
			lo, ok2 := hexVal(s[i+3])
			if ok1 && ok2 {
				b.WriteByte(byte(hi<<4 | lo))
				i += 3
				continue
			}
		}
		if s[i] == '-' {
			b.WriteByte('/')
		} else {
			b.WriteByte(s[i])
		}
	}
	out := b.String()
	if !strings.HasPrefix(out, "/") {
		out = "/" + out
	}
	out = path.Clean(out)
	if out == "." {
		return ""
	}
	return out
}

func hexVal(c byte) (int, bool) {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0'), true
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10, true
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10, true
	}
	return 0, false
}

// parseSystemdUnitFile is a deliberately small systemd unit-file reader: it
// collects the Unit/Install/Service/Mount/Socket keys WIRE displays and links.
func parseSystemdUnitFile(text string) map[string]map[string]string {
	sections := map[string]map[string]string{}
	section := ""
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		for strings.HasSuffix(line, "\\") && i+1 < len(lines) {
			line = strings.TrimSuffix(line, "\\")
			i++
			line += strings.TrimSpace(lines[i])
		}
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			if sections[section] == nil {
				sections[section] = map[string]string{}
			}
			continue
		}
		if section == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		sections[section][strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
	}
	return sections
}

func systemdList(sections map[string]map[string]string, section, key string) []string {
	m := sections[section]
	if m == nil {
		return nil
	}
	return strings.Fields(m[key])
}

func systemdValue(sections map[string]map[string]string, section, key string) string {
	if m := sections[section]; m != nil {
		return m[key]
	}
	return ""
}

func (c *collector) collectSystemd() {
	c.g.Source("/etc/systemd/system")
	units := map[string]*systemdUnit{}

	// Read unit files from lowest to highest precedence, so /etc overrides
	// /run, which overrides /usr/lib (/lib is usually a symlink to /usr/lib).
	dirs := []string{
		"usr/lib/systemd/system",
		"lib/systemd/system",
		"run/systemd/system",
		"etc/systemd/system",
	}
	for _, dir := range dirs {
		if !c.isDir(dir) {
			continue
		}
		for _, name := range c.entries(dir) {
			kind, _ := systemdKindForName(name)
			if kind == "" {
				continue
			}
			rel := dir + "/" + name
			if c.isDir(rel) {
				continue
			}
			text := c.read(rel)
			if text == "" {
				continue
			}
			secs := parseSystemdUnitFile(text)
			desc := systemdValue(secs, "unit", "description")
			u := &systemdUnit{
				name:      name,
				fragment:  "/" + rel,
				kind:      kind,
				desc:      desc,
				execStart: systemdValue(secs, "service", "execstart"),
				requires:  append(systemdList(secs, "unit", "requires"), systemdList(secs, "unit", "requisite")...),
				wants:     systemdList(secs, "unit", "wants"),
				requisite: systemdList(secs, "unit", "requisite"),
				bindsTo:   systemdList(secs, "unit", "bindsto"),
				partOf:    systemdList(secs, "unit", "partof"),
				after:     systemdList(secs, "unit", "after"),
				before:    systemdList(secs, "unit", "before"),
				wantedBy:  systemdList(secs, "install", "wantedby"),
				reqBy:     systemdList(secs, "install", "requiredby"),
				listen:    firstNonEmpty(systemdValue(secs, "socket", "listenstream"), systemdValue(secs, "socket", "listendatagram"), systemdValue(secs, "socket", "listensequential")),
				what:      systemdValue(secs, "mount", "what"),
				where:     firstNonEmpty(systemdValue(secs, "mount", "where"), systemdValue(secs, "swap", "what")),
				fstype:    systemdValue(secs, "mount", "type"),
			}
			units[name] = u
		}
	}

	// Runtime state from systemctl (live root only, never with --no-commands).
	if c.haveCmd("systemctl") {
		c.g.Source("systemctl (systemd runtime state)")
		if out, err := c.runCmd("systemctl", "list-units", "--all", "--plain", "--no-legend", "--no-pager"); err == nil {
			for name, st := range parseSystemctlUnits(string(out)) {
				u := units[name]
				if u == nil {
					kind, _ := systemdKindForName(name)
					if kind == "" {
						continue
					}
					u = &systemdUnit{name: name, kind: kind}
					units[name] = u
				}
				u.loadState, u.active, u.sub, u.hasRuntime = st.load, st.active, st.sub, true
				if st.desc != "" && u.desc == "" {
					u.desc = st.desc
				}
			}
		}
		if out, err := c.runCmd("systemctl", "list-unit-files", "--no-legend", "--no-pager"); err == nil {
			for name, state := range parseSystemctlUnitFiles(string(out)) {
				u := units[name]
				if u == nil {
					kind, _ := systemdKindForName(name)
					if kind == "" {
						continue
					}
					u = &systemdUnit{name: name, kind: kind}
					units[name] = u
				}
				u.fileState = state
			}
		}
		// MainPID and ControlGroup tie running processes to their service.
		if out, err := c.runCmd("systemctl", "show", "*.service", "--property=Id,MainPID,ControlGroup", "--no-pager"); err == nil {
			c.g.Source("systemctl (service MainPID/ControlGroup)")
			for name, svc := range parseSystemctlShowServices(string(out)) {
				kind, _ := systemdKindForName(name)
				if kind != "service" {
					continue
				}
				u := units[name]
				if u == nil {
					u = &systemdUnit{name: name, kind: kind}
					units[name] = u
				}
				u.mainPID = svc.mainPID
				u.controlGroup = svc.controlGroup
			}
		}
	}

	// Collect wants/requires symlink directories.
	type depRef struct{ from, to, label string }
	var extraDeps []depRef
	for _, dir := range dirs {
		if !c.isDir(dir) {
			continue
		}
		for _, entry := range c.entries(dir) {
			label := ""
			target := ""
			switch {
			case strings.HasSuffix(entry, ".wants"):
				label = "wants"
				target = strings.TrimSuffix(entry, ".wants")
			case strings.HasSuffix(entry, ".requires"):
				label = "requires"
				target = strings.TrimSuffix(entry, ".requires")
			default:
				continue
			}
			if target == "" {
				continue
			}
			rel := dir + "/" + entry
			if !c.isDir(rel) {
				continue
			}
			for _, memb := range c.entries(rel) {
				if kind, _ := systemdKindForName(memb); kind == "" {
					continue
				}
				extraDeps = append(extraDeps, depRef{from: target, to: memb, label: label})
			}
		}
	}

	// Make sure dependency targets referenced by unit files exist as nodes too
	// (standard targets like timers.target are often referenced without a
	// local override).
	ensureUnit := func(name string) *systemdUnit {
		if u := units[name]; u != nil {
			return u
		}
		kind, _ := systemdKindForName(name)
		if kind == "" {
			return nil
		}
		u := &systemdUnit{name: name, kind: kind}
		units[name] = u
		return u
	}
	for _, u := range units {
		for _, dep := range append(append(append([]string{}, u.requires...), u.wants...), append(append([]string{}, u.requisite...), u.bindsTo...)...) {
			ensureUnit(dep)
		}
		for _, dep := range u.partOf {
			ensureUnit(dep)
		}
		for _, dep := range append(append([]string{}, u.wantedBy...), u.reqBy...) {
			ensureUnit(dep)
		}
	}
	for _, d := range extraDeps {
		ensureUnit(d.from)
		ensureUnit(d.to)
	}

	// Sort names for deterministic node/edge creation.
	names := make([]string, 0, len(units))
	for name := range units {
		names = append(names, name)
	}
	sort.Strings(names)
	unitID := func(name string) string { return "unit:" + name }
	for _, name := range names {
		u := units[name]
		_, label := systemdKindForName(name)
		if label == "" {
			label = "systemd unit"
		}
		status := "inactive"
		switch u.active {
		case "active", "activating", "reloading":
			status = "active"
		case "failed":
			status = "degraded"
		}
		state := ""
		if u.hasRuntime {
			state = joinNonEmpty(" · ", firstNonEmpty(u.active, "unknown"), firstNonEmpty(u.sub, u.loadState))
		}
		subtitle := joinNonEmpty(" · ", label, state, u.fileState, u.desc)
		title := label + " " + name
		if u.desc != "" {
			title += " — " + u.desc
		}
		attrs := map[string]string{
			"unit":      name,
			"unit_type": u.kind,
			"subsystem": "systemd",
		}
		set := func(k, v string) {
			if v != "" {
				attrs[k] = v
			}
		}
		set("description", u.desc)
		set("fragment_path", u.fragment)
		set("load_state", u.loadState)
		set("active_state", u.active)
		set("sub_state", u.sub)
		set("unit_file_state", u.fileState)
		set("exec_start", u.execStart)
		if u.mainPID > 0 {
			attrs["main_pid"] = strconv.Itoa(u.mainPID)
		}
		set("control_group", u.controlGroup)
		set("listen", u.listen)
		set("what", u.what)
		set("where", u.where)
		set("fstype", u.fstype)
		if len(u.requires) > 0 {
			attrs["requires"] = strings.Join(u.requires, ", ")
		}
		if len(u.wants) > 0 {
			attrs["wants"] = strings.Join(u.wants, ", ")
		}
		if len(u.bindsTo) > 0 {
			attrs["binds_to"] = strings.Join(u.bindsTo, ", ")
		}
		if len(u.partOf) > 0 {
			attrs["part_of"] = strings.Join(u.partOf, ", ")
		}
		if len(u.after) > 0 {
			attrs["after"] = strings.Join(u.after, ", ")
		}
		if len(u.before) > 0 {
			attrs["before"] = strings.Join(u.before, ", ")
		}
		if len(u.wantedBy) > 0 {
			attrs["wanted_by"] = strings.Join(u.wantedBy, ", ")
		}
		if len(u.reqBy) > 0 {
			attrs["required_by"] = strings.Join(u.reqBy, ", ")
		}
		c.g.AddNode(&model.Node{
			ID: unitID(name), Kind: u.kind, Group: model.GroupServices,
			Label: name, Title: title, Subtitle: subtitle, Status: status, Attrs: attrs,
		})
	}

	addDep := func(from, to, label string) {
		if from == "" || to == "" || from == to {
			return
		}
		fromID, toID := unitID(from), unitID(to)
		if c.g.Node(fromID) == nil || c.g.Node(toID) == nil {
			return
		}
		c.g.AddEdge(fromID, toID, label, model.ClassData, "systemd-dep")
	}
	for _, name := range names {
		u := units[name]
		for _, dep := range u.requires {
			addDep(dep, name, "requires")
		}
		for _, dep := range u.requisite {
			addDep(dep, name, "requisite")
		}
		for _, dep := range u.wants {
			addDep(dep, name, "wants")
		}
		for _, dep := range u.bindsTo {
			addDep(dep, name, "binds to")
		}
		for _, dep := range u.partOf {
			addDep(dep, name, "part of")
		}
		for _, dep := range u.wantedBy {
			addDep(dep, name, "wants")
		}
		for _, dep := range u.reqBy {
			addDep(dep, name, "requires")
		}
	}
	for _, d := range extraDeps {
		addDep(d.from, d.to, d.label)
	}

	// Link mount units to the WIRE mount node for their mountpoint.
	for _, name := range names {
		u := units[name]
		if u.kind != "mount-unit" {
			continue
		}
		mp := parseSystemdMountPath(name)
		if mp == "" {
			continue
		}
		for _, n := range c.g.Nodes {
			if n.Kind == "mount" && n.Attrs["mountpoint"] == mp {
				c.g.AddEdge(unitID(name), n.ID, "mounts", model.ClassData, "systemd-mount")
				c.g.SetAttr(unitID(name), "mountpoint", mp)
				break
			}
		}
	}
}

type systemctlServiceState struct {
	mainPID      int
	controlGroup string
}

// parseSystemctlShowServices parses `systemctl show '*.service'
// --property=Id,MainPID,ControlGroup` output (blank-line separated records).
func parseSystemctlShowServices(out string) map[string]systemctlServiceState {
	res := map[string]systemctlServiceState{}
	id := ""
	cur := systemctlServiceState{}
	flush := func() {
		if id != "" {
			res[id] = cur
		}
		id = ""
		cur = systemctlServiceState{}
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			flush()
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch k {
		case "Id":
			if id != "" && id != v {
				flush()
			}
			id = v
		case "MainPID":
			cur.mainPID, _ = strconv.Atoi(v)
		case "ControlGroup":
			cur.controlGroup = v
		}
	}
	flush()
	return res
}

type systemctlUnitState struct {
	load, active, sub, desc string
}

func parseSystemctlUnits(out string) map[string]systemctlUnitState {
	res := map[string]systemctlUnitState{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		name := f[0]
		if kind, _ := systemdKindForName(name); kind == "" {
			continue
		}
		desc := ""
		if len(f) > 4 {
			desc = strings.Join(f[4:], " ")
		}
		res[name] = systemctlUnitState{load: f[1], active: f[2], sub: f[3], desc: desc}
	}
	return res
}

func parseSystemctlUnitFiles(out string) map[string]string {
	res := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		name := f[0]
		if kind, _ := systemdKindForName(name); kind == "" {
			continue
		}
		res[name] = f[1]
	}
	return res
}
