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

	// attrs carries type-specific unit-file directives and runtime metadata
	// (socket/timer/path/mount/swap/service details, result, trigger sets, ...).
	attrs map[string]string

	triggerUnit     string // service/unit activated by a socket, timer or path
	triggerExplicit bool   // Unit=/Service= was explicitly set in the file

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

// parseSystemdUnitFileAll preserves repeated directives (multiple ListenStream=,
// OnCalendar=, ExecStart=, ...), which the single-value parser intentionally
// collapses for compatibility.
func parseSystemdUnitFileAll(text string) map[string]map[string][]string {
	sections := map[string]map[string][]string{}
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
				sections[section] = map[string][]string{}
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
		key := strings.ToLower(strings.TrimSpace(k))
		sections[section][key] = append(sections[section][key], strings.TrimSpace(v))
	}
	return sections
}

func parseSystemdUnitFile(text string) map[string]map[string]string {
	all := parseSystemdUnitFileAll(text)
	out := map[string]map[string]string{}
	for sec, kv := range all {
		m := map[string]string{}
		for k, vals := range kv {
			if len(vals) > 0 {
				m[k] = vals[len(vals)-1]
			}
		}
		out[sec] = m
	}
	return out
}

func systemdRawValues(sections map[string]map[string][]string, section, key string) []string {
	if sections == nil || sections[section] == nil {
		return nil
	}
	return append([]string(nil), sections[section][strings.ToLower(key)]...)
}

func systemdLastValue(sections map[string]map[string][]string, section, key string) string {
	vals := systemdRawValues(sections, section, key)
	if len(vals) == 0 {
		return ""
	}
	return vals[len(vals)-1]
}

func systemdListValues(sections map[string]map[string][]string, section, key string) []string {
	var out []string
	for _, v := range systemdRawValues(sections, section, key) {
		out = append(out, strings.Fields(v)...)
	}
	return out
}

func concatSystemdValues(parts ...[]string) []string {
	var out []string
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}

func uniqueSystemdStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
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
			secs := parseSystemdUnitFileAll(text)
			value := func(section, key string) string { return systemdLastValue(secs, section, key) }
			raw := func(section, key string) []string { return systemdRawValues(secs, section, key) }
			list := func(section, key string) []string { return systemdListValues(secs, section, key) }
			attrs := map[string]string{}
			setAttr := func(k, v string) {
				if v = strings.TrimSpace(v); v != "" {
					attrs[k] = v
				}
			}

			listenAll := concatSystemdValues(
				raw("socket", "listenstream"),
				raw("socket", "listendatagram"),
				raw("socket", "listensequentialpacket"),
				raw("socket", "listenfifo"),
				raw("socket", "listenspecial"),
				raw("socket", "listenmessagequeue"),
				raw("socket", "listennetlink"),
				raw("socket", "listenusbfunction"),
			)
			u := &systemdUnit{
				name:      name,
				fragment:  "/" + rel,
				kind:      kind,
				desc:      value("unit", "description"),
				execStart: strings.Join(raw("service", "execstart"), " · "),
				requires:  append(list("unit", "requires"), list("unit", "requisite")...),
				wants:     list("unit", "wants"),
				requisite: list("unit", "requisite"),
				bindsTo:   list("unit", "bindsto"),
				partOf:    list("unit", "partof"),
				after:     list("unit", "after"),
				before:    list("unit", "before"),
				wantedBy:  list("install", "wantedby"),
				reqBy:     list("install", "requiredby"),
				listen:    strings.Join(listenAll, ", "),
				what:      firstNonEmpty(value("mount", "what"), value("swap", "what")),
				where:     firstNonEmpty(value("mount", "where"), value("automount", "where"), value("swap", "what")),
				fstype:    value("mount", "type"),
				attrs:     attrs,
			}

			// [Unit] extra relationships / metadata.
			setAttr("upholds", strings.Join(list("unit", "upholds"), ", "))
			setAttr("conflicts", strings.Join(list("unit", "conflicts"), ", "))
			setAttr("on_failure", strings.Join(list("unit", "onfailure"), ", "))
			setAttr("on_success", strings.Join(list("unit", "onsuccess"), ", "))
			setAttr("joins_namespace_of", strings.Join(list("unit", "joinsnamespaceof"), ", "))
			setAttr("requires_mounts_for", strings.Join(list("unit", "requiresmountsfor"), ", "))
			setAttr("documentation", strings.Join(list("unit", "documentation"), ", "))
			setAttr("stop_when_unneeded", value("unit", "stopwhenunneeded"))

			// [Install] extras.
			setAttr("also", strings.Join(list("install", "also"), ", "))
			setAttr("alias", strings.Join(list("install", "alias"), ", "))
			setAttr("default_instance", value("install", "defaultinstance"))

			// [Service] details beyond ExecStart/MainPID.
			setAttr("exec_start_pre", strings.Join(raw("service", "execstartpre"), " · "))
			setAttr("exec_start_post", strings.Join(raw("service", "execstartpost"), " · "))
			setAttr("exec_stop", strings.Join(raw("service", "execstop"), " · "))
			setAttr("exec_reload", strings.Join(raw("service", "execreload"), " · "))
			setAttr("service_type", value("service", "type"))
			setAttr("restart", value("service", "restart"))
			setAttr("user", value("service", "user"))
			setAttr("group", value("service", "group"))
			setAttr("working_directory", value("service", "workingdirectory"))
			setAttr("remain_after_exit", value("service", "remainafterexit"))
			setAttr("runtime_max", firstNonEmpty(value("service", "runtimemaxsec"), value("service", "runtimemaxsec")))
			setAttr("watchdog_sec", value("service", "watchdogsec"))
			setAttr("environment", strings.Join(raw("service", "environment"), " · "))

			// [Socket] details (all Listen* variants + accept/backlog/socket opts).
			setAttr("listen_stream", strings.Join(raw("socket", "listenstream"), ", "))
			setAttr("listen_datagram", strings.Join(raw("socket", "listendatagram"), ", "))
			setAttr("listen_sequential", strings.Join(raw("socket", "listensequentialpacket"), ", "))
			setAttr("listen_fifo", strings.Join(raw("socket", "listenfifo"), ", "))
			setAttr("listen_special", strings.Join(raw("socket", "listenspecial"), ", "))
			setAttr("listen_message_queue", strings.Join(raw("socket", "listenmessagequeue"), ", "))
			setAttr("listen_netlink", strings.Join(raw("socket", "listennetlink"), ", "))
			setAttr("listen_usb", strings.Join(raw("socket", "listenusbfunction"), ", "))
			setAttr("accept", value("socket", "accept"))
			setAttr("bind_ipv6_only", value("socket", "bindipv6only"))
			setAttr("backlog", value("socket", "backlog"))
			setAttr("socket_mode", value("socket", "socketmode"))
			setAttr("directory_mode", firstNonEmpty(value("socket", "directorymode"), value("automount", "directorymode"), value("path", "directorymode"), value("mount", "directorymode")))
			setAttr("reuse_port", value("socket", "reuseport"))
			setAttr("free_bind", value("socket", "freebind"))
			setAttr("transparent", value("socket", "transparent"))
			setAttr("broadcast", value("socket", "broadcast"))
			setAttr("pass_credentials", value("socket", "passcredentials"))
			setAttr("pass_security", value("socket", "passsecurity"))
			setAttr("max_connections", value("socket", "maxconnections"))
			setAttr("max_connections_per_source", value("socket", "maxconnectionspersource"))
			setAttr("keep_alive", value("socket", "keepalive"))
			setAttr("no_delay", value("socket", "nodelay"))
			setAttr("defer_accept_sec", value("socket", "deferacceptsec"))
			setAttr("receive_buffer", value("socket", "receivebuffer"))
			setAttr("send_buffer", value("socket", "sendbuffer"))
			setAttr("ip_tos", value("socket", "iptos"))
			setAttr("ip_ttl", value("socket", "ipttl"))
			setAttr("pipe_size", value("socket", "pipesize"))
			setAttr("mark", value("socket", "mark"))
			setAttr("file_descriptor_name", value("socket", "filedescriptorname"))
			setAttr("service", value("socket", "service"))

			// [Timer] directives.
			setAttr("on_calendar", strings.Join(raw("timer", "oncalendar"), ", "))
			setAttr("on_active_sec", value("timer", "onactivesec"))
			setAttr("on_boot_sec", value("timer", "onbootsec"))
			setAttr("on_startup_sec", value("timer", "onstartupsec"))
			setAttr("on_unit_active_sec", value("timer", "onunitactivesec"))
			setAttr("on_unit_inactive_sec", value("timer", "onunitinactivesec"))
			setAttr("accuracy_sec", value("timer", "accuracysec"))
			setAttr("randomized_delay_sec", value("timer", "randomizeddelaysec"))
			setAttr("persistent", value("timer", "persistent"))
			setAttr("wake_system", value("timer", "wakesystem"))
			setAttr("remain_after_elapse", value("timer", "remainafterelapse"))

			// [Path] directives.
			var pathConds []string
			for _, entry := range []struct{ key, name string }{
				{"pathexists", "PathExists"},
				{"pathexistsglob", "PathExistsGlob"},
				{"pathchanged", "PathChanged"},
				{"pathmodified", "PathModified"},
				{"pathdirectorynotempty", "PathDirectoryNotEmpty"},
				{"directorynotempty", "DirectoryNotEmpty"},
			} {
				for _, v := range raw("path", entry.key) {
					pathConds = append(pathConds, entry.name+"="+v)
				}
			}
			setAttr("path_conditions", strings.Join(pathConds, ", "))
			setAttr("make_directory", value("path", "makedirectory"))

			// [Automount]/[Mount]/[Swap] extras.
			setAttr("automount_where", value("automount", "where"))
			setAttr("timeout_idle_sec", value("automount", "timeoutidlesec"))
			setAttr("mount_options", value("mount", "options"))
			setAttr("sloppy_options", value("mount", "sloppyoptions"))
			setAttr("lazy_unmount", value("mount", "lazyunmount"))
			setAttr("force_unmount", value("mount", "forceunmount"))
			setAttr("mount_timeout_sec", value("mount", "timeoutsec"))
			setAttr("swap_priority", value("swap", "priority"))
			setAttr("swap_options", value("swap", "options"))
			setAttr("swap_timeout_sec", value("swap", "timeoutsec"))

			// Resolve activation targets for socket/timer/path units.
			switch kind {
			case "socket":
				explicit := firstNonEmpty(value("socket", "unit"), value("socket", "service"))
				if explicit != "" {
					u.triggerUnit, u.triggerExplicit = explicit, true
				} else if base := strings.TrimSuffix(name, ".socket"); base != "" {
					u.triggerUnit = base + ".service"
				}
			case "timer":
				explicit := value("timer", "unit")
				if explicit != "" {
					u.triggerUnit, u.triggerExplicit = explicit, true
				} else if base := strings.TrimSuffix(name, ".timer"); base != "" {
					u.triggerUnit = base + ".service"
				}
			case "path-unit":
				explicit := value("path", "unit")
				if explicit != "" {
					u.triggerUnit, u.triggerExplicit = explicit, true
				} else if base := strings.TrimSuffix(name, ".path"); base != "" {
					u.triggerUnit = base + ".service"
				}
			}
			units[name] = u
		}
	}

	ensureUnit := func(name string) *systemdUnit {
		if name = strings.TrimSpace(name); name == "" {
			return nil
		}
		if u := units[name]; u != nil {
			if u.attrs == nil {
				u.attrs = map[string]string{}
			}
			return u
		}
		kind, _ := systemdKindForName(name)
		if kind == "" {
			return nil
		}
		u := &systemdUnit{name: name, kind: kind, attrs: map[string]string{}}
		units[name] = u
		return u
	}

	type triggerRef struct{ from, to string }
	var triggerRefs []triggerRef
	addTriggerRef := func(from, to string) {
		from, to = strings.TrimSpace(from), strings.TrimSpace(to)
		if from == "" || to == "" || from == to {
			return
		}
		triggerRefs = append(triggerRefs, triggerRef{from: from, to: to})
	}

	// Runtime state from systemctl (live root only, never with --no-commands).
	if c.haveCmd("systemctl") {
		c.g.Source("systemctl (systemd runtime state)")
		if out, err := c.runCmd("systemctl", "list-units", "--all", "--plain", "--no-legend", "--no-pager"); err == nil {
			for name, st := range parseSystemctlUnits(string(out)) {
				u := ensureUnit(name)
				if u == nil {
					continue
				}
				u.loadState, u.active, u.sub, u.hasRuntime = st.load, st.active, st.sub, true
				if st.desc != "" && u.desc == "" {
					u.desc = st.desc
				}
			}
		}
		if out, err := c.runCmd("systemctl", "list-unit-files", "--no-legend", "--no-pager"); err == nil {
			for name, state := range parseSystemctlUnitFiles(string(out)) {
				u := ensureUnit(name)
				if u == nil {
					continue
				}
				u.fileState = state
			}
		}
		// Runtime properties across every unit type. Keep the legacy
		// service-only property query as a fallback for older systemctl.
		showProps := "Id,LoadState,ActiveState,SubState,UnitFileState,FragmentPath,Description,MainPID,ControlGroup,Listen,Triggers,TriggeredBy,Following,Unit,Result,Type,Restart,User,Group,WorkingDirectory,Where,What,Options,NextElapseUSecRealtime,LastTriggerUSec,NAccepted,NConnections,NRefused,Accept,Persistent,ExecMainStatus,Service"
		showOut, showErr := c.runCmd("systemctl", "show",
			"*.service", "*.socket", "*.timer", "*.target", "*.mount", "*.automount", "*.swap", "*.path", "*.slice", "*.scope", "*.device",
			"--property="+showProps, "--no-pager")
		props := map[string]systemdShowUnit{}
		if showErr == nil {
			c.g.Source("systemctl show (all unit types: runtime properties)")
			props = parseSystemctlShowUnits(string(showOut))
		} else if out, err := c.runCmd("systemctl", "show", "*.service", "--property=Id,MainPID,ControlGroup", "--no-pager"); err == nil {
			c.g.Source("systemctl (service MainPID/ControlGroup)")
			props = parseSystemctlShowUnits(string(out))
		}
		for name, rec := range props {
			u := ensureUnit(name)
			if u == nil {
				continue
			}
			if u.attrs == nil {
				u.attrs = map[string]string{}
			}
			set := func(k, v string) {
				if v = strings.TrimSpace(v); v != "" {
					u.attrs[k] = v
				}
			}
			setIfEmpty := func(k, v string) {
				if v = strings.TrimSpace(v); v != "" && u.attrs[k] == "" {
					u.attrs[k] = v
				}
			}
			u.loadState = firstNonEmpty(rec.get("LoadState"), u.loadState)
			u.active = firstNonEmpty(rec.get("ActiveState"), u.active)
			u.sub = firstNonEmpty(rec.get("SubState"), u.sub)
			u.fileState = firstNonEmpty(rec.get("UnitFileState"), u.fileState)
			if u.desc == "" {
				u.desc = rec.get("Description")
			}
			if u.fragment == "" {
				if fp := rec.get("FragmentPath"); fp != "" {
					u.fragment = fp
				}
			}
			if u.loadState != "" || u.active != "" || u.sub != "" {
				u.hasRuntime = true
			}
			if mp := rec.getInt("MainPID"); mp > 0 {
				u.mainPID = int(mp)
			}
			if cg := rec.get("ControlGroup"); cg != "" {
				u.controlGroup = cg
			}
			setIfEmpty("service_type", rec.get("Type"))
			setIfEmpty("restart", rec.get("Restart"))
			setIfEmpty("user", rec.get("User"))
			setIfEmpty("group", rec.get("Group"))
			setIfEmpty("working_directory", rec.get("WorkingDirectory"))
			set("result", rec.get("Result"))
			if es := rec.get("ExecMainStatus"); es != "" && es != "0" {
				set("exit_status", es)
			}
			if fp := rec.get("FragmentPath"); fp != "" {
				u.fragment = fp
			}
			if listens := rec.list("Listen"); len(listens) > 0 {
				// systemd prints one Listen= line per configured endpoint.
				set("listen", strings.Join(listens, ", "))
			}
			setIfEmpty("accept", rec.get("Accept"))
			set("persistent", firstNonEmpty(rec.get("Persistent"), u.attrs["persistent"]))
			if v := rec.get("NAccepted"); v != "" && v != "0" {
				set("n_accepted", v)
			}
			if v := rec.get("NConnections"); v != "" && v != "0" {
				set("n_connections", v)
			}
			if v := rec.get("NRefused"); v != "" && v != "0" {
				set("n_refused", v)
			}
			if v := rec.get("NextElapseUSecRealtime"); v != "" && v != "n/a" {
				set("next_elapse", v)
			}
			if v := rec.get("LastTriggerUSec"); v != "" && v != "n/a" {
				set("last_trigger", v)
			}
			if v := rec.get("Where"); v != "" {
				u.where = v
				set("where", v)
			}
			if v := rec.get("What"); v != "" {
				u.what = v
				set("what", v)
			}
			if v := rec.get("Options"); v != "" {
				if u.kind == "mount" {
					setIfEmpty("mount_options", v)
				} else if u.kind == "swap-unit" {
					setIfEmpty("swap_options", v)
				}
			}
			if v := rec.get("Following"); v != "" && v != "-" {
				set("following", v)
			}
			if v := rec.get("Unit"); v != "" && u.kind != "socket" && u.kind != "timer" && u.kind != "path-unit" {
				setIfEmpty("activates", v)
			}
			// Activation/trigger relationships reported by systemd.
			triggers := uniqueSystemdStrings(strings.Fields(strings.Join(rec.list("Triggers"), " ")))
			triggeredBy := uniqueSystemdStrings(strings.Fields(strings.Join(rec.list("TriggeredBy"), " ")))
			for _, t := range triggers {
				if ensureUnit(t) != nil {
					addTriggerRef(name, t)
				}
			}
			for _, t := range triggeredBy {
				if ensureUnit(t) != nil {
					addTriggerRef(t, name)
				}
			}
			if len(triggers) > 0 {
				set("triggers", strings.Join(triggers, ", "))
			}
			if len(triggeredBy) > 0 {
				set("triggered_by", strings.Join(triggeredBy, ", "))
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

	// Resolve file-defined socket/timer/path activation targets and create
	// placeholder units for explicit Unit= targets.
	for _, u := range units {
		if u.triggerUnit == "" {
			continue
		}
		if u.triggerExplicit {
			ensureUnit(u.triggerUnit)
		}
		if units[u.triggerUnit] != nil {
			addTriggerRef(u.name, u.triggerUnit)
		}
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
			if v = strings.TrimSpace(v); v != "" {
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
		if u.triggerUnit != "" && (u.triggerExplicit || units[u.triggerUnit] != nil) {
			set("activates", u.triggerUnit)
		}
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
		for k, v := range u.attrs {
			if strings.TrimSpace(v) != "" {
				attrs[k] = v
			}
		}
		c.g.AddNode(&model.Node{
			ID: unitID(name), Kind: u.kind, Group: model.GroupServices,
			Label: name, Title: title, Subtitle: subtitle, Status: status, Attrs: attrs,
		})
	}

	addDep := func(from, to, label string, kind string) {
		if from == "" || to == "" || from == to {
			return
		}
		fromID, toID := unitID(from), unitID(to)
		if c.g.Node(fromID) == nil || c.g.Node(toID) == nil {
			return
		}
		c.g.AddEdge(fromID, toID, label, model.ClassData, kind)
	}
	for _, name := range names {
		u := units[name]
		for _, dep := range u.requires {
			addDep(dep, name, "requires", "systemd-dep")
		}
		for _, dep := range u.requisite {
			addDep(dep, name, "requisite", "systemd-dep")
		}
		for _, dep := range u.wants {
			addDep(dep, name, "wants", "systemd-dep")
		}
		for _, dep := range u.bindsTo {
			addDep(dep, name, "binds to", "systemd-dep")
		}
		for _, dep := range u.partOf {
			addDep(dep, name, "part of", "systemd-dep")
		}
		for _, dep := range u.wantedBy {
			addDep(dep, name, "wants", "systemd-dep")
		}
		for _, dep := range u.reqBy {
			addDep(dep, name, "requires", "systemd-dep")
		}
	}
	for _, d := range extraDeps {
		addDep(d.from, d.to, d.label, "systemd-dep")
	}
	for _, tr := range triggerRefs {
		addDep(tr.from, tr.to, "triggers", "systemd-trigger")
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

type systemdShowUnit struct {
	values map[string]string
	multi  map[string][]string
}

func (r systemdShowUnit) get(key string) string {
	if r.values == nil {
		return ""
	}
	return r.values[key]
}

func (r systemdShowUnit) getInt(key string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(r.get(key)), 10, 64)
	return n
}

func (r systemdShowUnit) list(key string) []string {
	if r.multi == nil {
		return nil
	}
	return append([]string(nil), r.multi[key]...)
}

// parseSystemctlShowUnits parses `systemctl show` output for any unit types:
// blank-line separated records of Key=Value lines, preserving repeated keys
// such as Listen= and Triggers=.
func parseSystemctlShowUnits(out string) map[string]systemdShowUnit {
	res := map[string]systemdShowUnit{}
	cur := systemdShowUnit{values: map[string]string{}, multi: map[string][]string{}}
	flush := func() {
		id := strings.TrimSpace(cur.values["Id"])
		if id == "" {
			id = strings.TrimSpace(cur.values["id"])
		}
		if id != "" {
			res[id] = cur
		}
		cur = systemdShowUnit{values: map[string]string{}, multi: map[string][]string{}}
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
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		if key == "Id" && cur.values["Id"] != "" && cur.values["Id"] != val {
			flush()
		}
		cur.values[key] = val
		cur.multi[key] = append(cur.multi[key], val)
	}
	flush()
	return res
}

type systemctlServiceState struct {
	mainPID      int
	controlGroup string
}

// parseSystemctlShowServices keeps compatibility with callers/tests expecting
// the service-only summary; it now delegates to the all-unit parser.
func parseSystemctlShowServices(out string) map[string]systemctlServiceState {
	res := map[string]systemctlServiceState{}
	for id, rec := range parseSystemctlShowUnits(out) {
		res[id] = systemctlServiceState{
			mainPID:      int(rec.getInt("MainPID")),
			controlGroup: rec.get("ControlGroup"),
		}
	}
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
