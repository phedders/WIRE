package collect

import (
	"sort"
	"strconv"
	"strings"

	"wire/internal/model"
)

type processInfo struct {
	pid        int
	ppid       int
	comm       string
	cmdline    string
	exe        string
	user       string
	uid        int
	gid        int
	state      string
	stateCode  string
	threads    int
	rssKB      uint64
	cgroup     string
	cgroupUnit string
	unit       string // resolved systemd unit name (without "unit:" prefix)
}

func processID(pid int) string { return "proc:" + strconv.Itoa(pid) }

func shortenProc(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 1 {
		return string(r[:max])
	}
	return string(r[:max-1]) + "…"
}

// parseProcessState maps the first character of /proc/<pid>/status State
// ("S (sleeping)") to a compact machine code and a human label.
func parseProcessState(raw string) (code, label string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "?", "unknown"
	}
	code = raw[:1]
	switch code {
	case "R":
		return code, "running"
	case "S":
		return code, "sleeping"
	case "D":
		return code, "disk sleep"
	case "Z":
		return code, "zombie"
	case "T":
		return code, "stopped"
	case "t":
		return code, "tracing stop"
	case "I":
		return code, "idle"
	case "X", "x":
		return code, "dead"
	case "W":
		return code, "paging"
	case "P":
		return code, "parked"
	}
	return code, code
}

// parseProcessCgroup returns the primary cgroup path and the last systemd
// unit-like component in it. It understands both cgroup v2 (`0::/path`) and
// hybrid/v1 (`N:name=systemd:/path`) layouts.
func parseProcessCgroup(raw string) (path, unit string) {
	var unified, named, first string
	for _, line := range strings.Split(raw, "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(parts) != 3 {
			continue
		}
		controllers, p := parts[1], parts[2]
		if p == "" {
			continue
		}
		if first == "" {
			first = p
		}
		if parts[0] == "0" && controllers == "" && unified == "" {
			unified = p
		}
		if strings.Contains(controllers, "name=systemd") && named == "" {
			named = p
		}
	}
	path = unified
	if path == "" {
		path = named
	}
	if path == "" {
		path = first
	}
	return path, systemdUnitFromCgroupPath(path)
}

func systemdUnitFromCgroupPath(p string) string {
	parts := strings.Split(strings.TrimSpace(p), "/")
	for i := len(parts) - 1; i >= 0; i-- {
		part := parts[i]
		if part == "" {
			continue
		}
		if kind, _ := systemdKindForName(part); kind != "" {
			return part
		}
	}
	return ""
}

func firstStatusInt(v string) int {
	if f := strings.Fields(v); len(f) > 0 {
		n, _ := strconv.Atoi(f[0])
		return n
	}
	return 0
}

func (c *collector) passwdUsers() map[int]string {
	users := map[int]string{}
	for _, line := range strings.Split(string(c.readRaw("etc/passwd")), "\n") {
		f := strings.Split(line, ":")
		if len(f) < 3 {
			continue
		}
		if uid, err := strconv.Atoi(f[2]); err == nil {
			users[uid] = f[0]
		}
	}
	return users
}

func (c *collector) readProcess(pid int, users map[int]string) (*processInfo, bool) {
	base := "proc/" + strconv.Itoa(pid)
	status := c.read(base + "/status")
	if status == "" {
		return nil, false
	}
	fields := map[string]string{}
	for _, line := range strings.Split(status, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		fields[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	ppid, ok := fields["PPid"]
	if !ok {
		return nil, false
	}
	pi := &processInfo{pid: pid}
	pi.ppid, _ = strconv.Atoi(ppid)
	pi.comm = c.read(base + "/comm")
	if pi.comm == "" {
		pi.comm = fields["Name"]
	}
	if pi.comm == "" {
		pi.comm = "?"
	}
	pi.stateCode, pi.state = parseProcessState(fields["State"])
	pi.uid = firstStatusInt(fields["Uid"])
	pi.gid = firstStatusInt(fields["Gid"])
	if name, ok := users[pi.uid]; ok && name != "" {
		pi.user = name
	} else {
		pi.user = strconv.Itoa(pi.uid)
	}
	pi.threads = 0
	if v := fields["Threads"]; v != "" {
		pi.threads, _ = strconv.Atoi(v)
	}
	if v := fields["VmRSS"]; v != "" {
		if f := strings.Fields(v); len(f) > 0 {
			pi.rssKB, _ = strconv.ParseUint(f[0], 10, 64)
		}
	}
	raw := c.readRaw(base + "/cmdline")
	if len(raw) > 0 {
		pi.cmdline = strings.Join(strings.Fields(strings.ReplaceAll(string(raw), "\x00", " ")), " ")
	}
	pi.exe = c.readlink(base + "/exe")
	pi.cgroup, pi.cgroupUnit = parseProcessCgroup(c.read(base + "/cgroup"))
	return pi, true
}

func assignableProcessUnit(n *model.Node) bool {
	return n != nil && n.Group == model.GroupServices && (n.Kind == "service" || n.Kind == "scope")
}

func (c *collector) collectProcesses() {
	entries := c.entries("proc")
	if len(entries) == 0 {
		return
	}
	users := c.passwdUsers()
	procs := map[int]*processInfo{}
	for _, name := range entries {
		if !isAllDigits(name) {
			continue
		}
		pid, err := strconv.Atoi(name)
		if err != nil {
			continue
		}
		if pi, ok := c.readProcess(pid, users); ok {
			procs[pid] = pi
		}
	}
	if len(procs) == 0 {
		return
	}
	c.g.Source("/proc/<pid>/{status,comm,cmdline,cgroup} (process tree)")

	// Runtime unit metadata comes from the systemd collector's unit nodes.
	type unitRef struct {
		name, controlGroup string
	}
	var units []unitRef
	unitsByMainPID := map[int]string{}
	for _, n := range c.g.Nodes {
		if !assignableProcessUnit(n) || !strings.HasPrefix(n.ID, "unit:") {
			continue
		}
		name := strings.TrimPrefix(n.ID, "unit:")
		units = append(units, unitRef{name: name, controlGroup: n.Attrs["control_group"]})
		if mp := n.Attrs["main_pid"]; mp != "" {
			if v, err := strconv.Atoi(mp); err == nil && v > 0 {
				unitsByMainPID[v] = name
			}
		}
	}
	// Longest control group first so nested units win over parent slices.
	sort.SliceStable(units, func(i, j int) bool {
		return len(units[i].controlGroup) > len(units[j].controlGroup)
	})

	pids := make([]int, 0, len(procs))
	for pid := range procs {
		pids = append(pids, pid)
	}
	sort.Ints(pids)

	// Resolve which systemd unit owns each process:
	// 1. the last unit-like cgroup component if that unit is in the graph,
	// 2. the longest matching ControlGroup prefix,
	// 3. the service's MainPID.
	for _, pid := range pids {
		pi := procs[pid]
		if pi.cgroupUnit != "" && assignableProcessUnit(c.g.Node("unit:"+pi.cgroupUnit)) {
			pi.unit = pi.cgroupUnit
			continue
		}
		if pi.cgroup != "" {
			matched := false
			for _, u := range units {
				cg := strings.TrimSuffix(u.controlGroup, "/")
				if cg == "" {
					continue
				}
				if pi.cgroup == cg || strings.HasPrefix(pi.cgroup, cg+"/") {
					pi.unit = u.name
					matched = true
					break
				}
			}
			if matched {
				continue
			}
		}
		if name, ok := unitsByMainPID[pid]; ok {
			pi.unit = name
		}
	}

	// Process nodes.
	for _, pid := range pids {
		pi := procs[pid]
		cmd := pi.cmdline
		if cmd == "" {
			if pi.exe != "" {
				cmd = pi.exe
			} else {
				cmd = "[" + pi.comm + "]"
			}
		}
		attrs := map[string]string{
			"pid":        strconv.Itoa(pi.pid),
			"ppid":       strconv.Itoa(pi.ppid),
			"comm":       pi.comm,
			"state":      pi.state,
			"state_code": pi.stateCode,
			"uid":        strconv.Itoa(pi.uid),
			"gid":        strconv.Itoa(pi.gid),
			"user":       pi.user,
		}
		set := func(k, v string) {
			if v != "" {
				attrs[k] = v
			}
		}
		set("command", pi.cmdline)
		set("exe", pi.exe)
		set("cgroup", pi.cgroup)
		set("systemd_unit", pi.unit)
		if pi.threads > 0 {
			attrs["threads"] = strconv.Itoa(pi.threads)
		}
		if pi.rssKB > 0 {
			attrs["memory"] = humanSize(pi.rssKB * 1024)
		}
		subtitle := joinNonEmpty(" · ", "PID "+strconv.Itoa(pi.pid), pi.user, pi.state, shortenProc(cmd, 56))
		c.g.AddNode(&model.Node{
			ID:       processID(pid),
			Kind:     "process",
			Group:    model.GroupProcesses,
			Label:    pi.comm,
			Title:    "process " + pi.comm + " (pid " + strconv.Itoa(pid) + ")",
			Subtitle: subtitle,
			Status:   pi.state,
			Attrs:    attrs,
		})
	}

	// Parent -> child tree edges.
	for _, pid := range pids {
		pi := procs[pid]
		if pi.ppid <= 0 || pi.ppid == pid {
			continue
		}
		if _, ok := procs[pi.ppid]; !ok {
			continue
		}
		c.g.AddEdge(processID(pi.ppid), processID(pid), "child", model.ClassData, "process-tree")
	}

	// Unit -> root process(es) in that unit, plus process_count on the unit.
	counts := map[string]int{}
	for _, pid := range pids {
		pi := procs[pid]
		if pi.unit == "" {
			continue
		}
		unitID := "unit:" + pi.unit
		if c.g.Node(unitID) == nil {
			continue
		}
		counts[pi.unit]++
		parentSame := false
		if parent := procs[pi.ppid]; parent != nil && parent.unit == pi.unit {
			parentSame = true
		}
		if !parentSame {
			c.g.AddEdge(unitID, processID(pid), "runs", model.ClassData, "process-service")
		}
	}
	for unit, n := range counts {
		c.g.SetAttr("unit:"+unit, "process_count", strconv.Itoa(n))
	}
}
