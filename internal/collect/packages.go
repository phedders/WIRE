package collect

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"wire/internal/model"
)

// pkgRecord is one installed OS package from dpkg, rpm, apk, pacman or opkg.
type pkgRecord struct {
	Manager     string
	Name        string
	Version     string
	Arch        string
	SizeBytes   uint64
	Description string
	Maintainer  string
	Source      string
	URL         string
	License     string
	Origin      string
	Installed   string
	DBStatus    string

	Depends  []string
	Provides []string
	Contents []string
	Extra    map[string]string
}

const (
	rpmPackageQuery  = "%{NAME}\t%{VERSION}-%{RELEASE}\t%{ARCH}\t%{SIZE}\t%{INSTALLTIME}\t%{VENDOR}\t%{SUMMARY}\t%{SOURCERPM}\n"
	rpmRequiresQuery = "[%{NAME}\t%{VERSION}-%{RELEASE}\t%{ARCH}\t%{REQUIRENAME}\n]"
	rpmFilesQuery    = "[%{NAME}\t%{VERSION}-%{RELEASE}\t%{ARCH}\t%{FILENAMES}\n]"

	maxPackageContents = 100
)

var (
	pkgConstraintRE = regexp.MustCompile(`\([^)]*\)`)
	pkgNameRE       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+._-]*$`)
)

func (c *collector) collectPackages() {
	var all []pkgRecord
	addSource := func(src string) { c.g.Source(src) }

	if b := c.readRaw("var/lib/dpkg/status"); len(b) > 0 {
		recs := parseControlPackages(b, "dpkg")
		c.attachInfoContents(recs, "var/lib/dpkg/info/")
		all = append(all, recs...)
		addSource("/var/lib/dpkg/status (dpkg packages)")
	}
	for _, rel := range []string{"usr/lib/opkg/status", "var/lib/opkg/status"} {
		if b := c.readRaw(rel); len(b) > 0 {
			recs := parseControlPackages(b, "opkg")
			c.attachInfoContents(recs, "usr/lib/opkg/info/")
			all = append(all, recs...)
			addSource("/" + rel + " (opkg packages)")
			break
		}
	}
	for _, rel := range []string{"lib/apk/db/installed", "usr/lib/apk/db/installed"} {
		if b := c.readRaw(rel); len(b) > 0 {
			all = append(all, parseApkInstalled(b)...)
			addSource("/" + rel + " (apk packages)")
			break
		}
	}
	pacmanPaths := c.glob("var/lib/pacman/local/*/desc")
	if len(pacmanPaths) > 0 {
		var pacman []pkgRecord
		for _, rel := range pacmanPaths {
			rec, ok := parsePacmanDesc(c.readRaw(rel))
			if !ok {
				continue
			}
			rec.Contents = parsePacmanFiles(c.readRaw(path.Join(path.Dir(rel), "files")))
			pacman = append(pacman, rec)
		}
		if len(pacman) > 0 {
			all = append(all, pacman...)
			addSource("/var/lib/pacman/local (pacman packages)")
		}
	}
	if c.haveCmd("rpm") {
		if out, err := c.runCmd("rpm", "-qa", "--qf", rpmPackageQuery); err == nil && len(bytes.TrimSpace(out)) > 0 {
			recs := parseRPMQuery(out)
			if len(recs) > 0 {
				if reqOut, err := c.runCmd("rpm", "-qa", "--qf", rpmRequiresQuery); err == nil {
					attachRPMRequires(recs, reqOut)
				}
				if fileOut, err := c.runCmd("rpm", "-qa", "--qf", rpmFilesQuery); err == nil {
					attachRPMFiles(recs, fileOut)
				}
				all = append(all, recs...)
				addSource("rpm -qa (RPM packages)")
			}
		}
	}
	if snaps := c.collectSnaps(); len(snaps) > 0 {
		all = append(all, snaps...)
		addSource("snap list / /snap (snap packages)")
	}
	if appImages := c.collectAppImages(); len(appImages) > 0 {
		all = append(all, appImages...)
		addSource("/opt + user Applications + desktop entries (.AppImage packages)")
	}
	if lang := c.collectLanguagePackages(); len(lang) > 0 {
		all = append(all, lang...)
		addSource("language package metadata (pip/cargo/npm/gem/composer)")
	}
	c.addPackages(all)
}

// parseDependencyNames extracts package names from comma/space/pipe-separated
// dependency or Provides expressions, stripping versions, parentheses, arch
// qualifiers and capability prefixes.
func parseDependencyNames(raw string) []string {
	raw = pkgConstraintRE.ReplaceAllString(raw, " ")
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '|' || unicode.IsSpace(r)
	})
	seen := map[string]bool{}
	var out []string
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || !pkgNameRE.MatchString(name) {
			return
		}
		key := strings.ToLower(name)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, key)
	}
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" {
			continue
		}
		if strings.HasPrefix(field, "!") {
			continue
		}
		lower := strings.ToLower(field)
		if strings.HasPrefix(lower, "so:") || strings.HasPrefix(lower, "cmd:") ||
			strings.HasPrefix(lower, "pc:") || strings.HasPrefix(lower, "acct:") {
			continue
		}
		if i := strings.IndexAny(field, "<>=~"); i >= 0 {
			field = field[:i]
		}
		if i := strings.IndexByte(field, ':'); i >= 0 {
			field = field[:i]
		}
		// RPM capability requirements like rpmlib(...)/config(...) survive
		// parenthesis stripping as bare names; skip the well-known prefixes.
		if field == "rpmlib" || field == "config" || field == "rtld" {
			continue
		}
		add(field)
	}
	return out
}

func appendUniqueStrings(dst []string, vals ...string) []string {
	seen := make(map[string]bool, len(dst))
	for _, v := range dst {
		seen[strings.ToLower(v)] = true
	}
	for _, v := range vals {
		v = strings.TrimSpace(v)
		if v == "" || seen[strings.ToLower(v)] {
			continue
		}
		seen[strings.ToLower(v)] = true
		dst = append(dst, v)
	}
	return dst
}

func parseContentList(data []byte) []string {
	var out []string
	seen := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimRight(sc.Text(), "\r"))
		if line == "" || line == "." || line == "/." || seen[line] {
			continue
		}
		seen[line] = true
		out = append(out, line)
	}
	return out
}

// parseControlPackages parses Debian/opkg control-file stanzas (for example
// /var/lib/dpkg/status) and keeps installed packages only.
func parseControlPackages(data []byte, manager string) []pkgRecord {
	var out []pkgRecord
	cur := map[string]string{}
	lastKey := ""
	flush := func() {
		if len(cur) == 0 {
			return
		}
		status := strings.ToLower(strings.TrimSpace(cur["status"]))
		installed := strings.Contains(status, "installed") && !strings.Contains(status, "not-installed") && !strings.Contains(status, "config-files")
		if installed && strings.TrimSpace(cur["package"]) != "" {
			rec := pkgRecord{
				Manager:     manager,
				Name:        strings.TrimSpace(cur["package"]),
				Version:     strings.TrimSpace(cur["version"]),
				Arch:        strings.TrimSpace(cur["architecture"]),
				Description: firstPackageLine(cur["description"]),
				Maintainer:  cleanPackageText(cur["maintainer"]),
				Source:      cleanPackageText(cur["source"]),
				DBStatus:    cleanPackageText(cur["status"]),
				Depends:     parseDependencyNames(cur["pre-depends"] + ", " + cur["depends"]),
				Provides:    parseDependencyNames(cur["provides"]),
			}
			if n, err := strconv.ParseUint(strings.TrimSpace(cur["installed-size"]), 10, 64); err == nil {
				// Debian's Installed-Size field is in KiB.
				rec.SizeBytes = n * 1024
			}
			out = append(out, rec)
		}
		cur = map[string]string{}
		lastKey = ""
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		if (line[0] == ' ' || line[0] == '\t') && lastKey != "" {
			cur[lastKey] += "\n" + strings.TrimSpace(line)
			continue
		}
		if i := strings.IndexByte(line, ':'); i > 0 {
			key := strings.ToLower(strings.TrimSpace(line[:i]))
			cur[key] = strings.TrimSpace(line[i+1:])
			lastKey = key
		}
	}
	flush()
	return out
}

// attachInfoContents reads per-package file lists from a dpkg/opkg info
// directory (for example /var/lib/dpkg/info/<name>:<arch>.list).
func (c *collector) attachInfoContents(recs []pkgRecord, prefix string) {
	for i := range recs {
		name, arch := recs[i].Name, recs[i].Arch
		var candidates []string
		if arch != "" {
			candidates = append(candidates, prefix+name+":"+arch+".list")
		}
		candidates = append(candidates, prefix+name+".list")
		for _, rel := range candidates {
			if b := c.readRaw(rel); len(b) > 0 {
				recs[i].Contents = parseContentList(b)
				break
			}
		}
	}
}

// parseApkInstalled parses Alpine's /lib/apk/db/installed format (one-letter
// field codes P/V/A/I/T/U/L/m/o/D/F/R per blank-line-separated stanza).
func parseApkInstalled(data []byte) []pkgRecord {
	var out []pkgRecord
	var cur pkgRecord
	cur.Manager = "apk"
	curDir := ""
	flush := func() {
		if strings.TrimSpace(cur.Name) != "" {
			out = append(out, cur)
		}
		cur = pkgRecord{Manager: "apk"}
		curDir = ""
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		if len(line) < 2 || line[1] != ':' {
			continue
		}
		val := strings.TrimSpace(line[2:])
		switch line[0] {
		case 'P':
			cur.Name = val
		case 'V':
			cur.Version = val
		case 'A':
			cur.Arch = val
		case 'I', 'S':
			if n, err := strconv.ParseUint(val, 10, 64); err == nil {
				if line[0] == 'I' || cur.SizeBytes == 0 {
					cur.SizeBytes = n
				}
			}
		case 'T':
			cur.Description = cleanPackageText(val)
		case 'U':
			cur.URL = val
		case 'L':
			cur.License = val
		case 'm':
			cur.Maintainer = cleanPackageText(val)
		case 'o':
			cur.Origin = val
		case 'D':
			cur.Depends = appendUniqueStrings(cur.Depends, parseDependencyNames(val)...)
		case 'p':
			cur.Provides = appendUniqueStrings(cur.Provides, parseDependencyNames(val)...)
		case 'F':
			curDir = strings.Trim(val, "/")
		case 'R':
			if strings.TrimSpace(val) == "" {
				continue
			}
			p := val
			if !strings.HasPrefix(p, "/") {
				if curDir != "" {
					p = "/" + curDir + "/" + p
				} else {
					p = "/" + p
				}
			}
			cur.Contents = appendUniqueStrings(cur.Contents, p)
		}
	}
	flush()
	return out
}

// parsePacmanDesc parses Arch Linux's /var/lib/pacman/local/<pkg>/desc format
// (%NAME%, %VERSION%, %DESC%, ...).
func parsePacmanDesc(data []byte) (pkgRecord, bool) {
	sections := map[string][]string{}
	cur := ""
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.HasPrefix(line, "%") && strings.HasSuffix(line, "%") && len(line) > 2 {
			cur = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		if cur != "" && strings.TrimSpace(line) != "" {
			sections[cur] = append(sections[cur], line)
		}
	}
	first := func(key string) string {
		if v := sections[key]; len(v) > 0 {
			return strings.TrimSpace(v[0])
		}
		return ""
	}
	name := first("NAME")
	if name == "" {
		return pkgRecord{}, false
	}
	rec := pkgRecord{
		Manager:     "pacman",
		Name:        name,
		Version:     first("VERSION"),
		Arch:        first("ARCH"),
		Description: firstPackageLine(strings.Join(sections["DESC"], " ")),
		Maintainer:  cleanPackageText(first("PACKAGER")),
		URL:         first("URL"),
		License:     strings.Join(sections["LICENSE"], ", "),
		Depends:     parseDependencyNames(strings.Join(sections["DEPENDS"], ", ")),
		Provides:    parseDependencyNames(strings.Join(sections["PROVIDES"], ", ")),
	}
	if n, err := strconv.ParseUint(first("SIZE"), 10, 64); err == nil {
		rec.SizeBytes = n
	}
	if unix, err := strconv.ParseInt(first("INSTALLDATE"), 10, 64); err == nil && unix > 0 {
		rec.Installed = time.Unix(unix, 0).UTC().Format(time.RFC3339)
	}
	return rec, true
}

// parsePacmanFiles parses the %FILES% section of pacman's local files file.
func parsePacmanFiles(data []byte) []string {
	var out []string
	inFiles := false
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimRight(sc.Text(), "\r"))
		if strings.HasPrefix(line, "%") && strings.HasSuffix(line, "%") && len(line) > 2 {
			inFiles = line == "%FILES%"
			continue
		}
		if !inFiles || line == "" {
			continue
		}
		if !strings.HasPrefix(line, "/") {
			line = "/" + line
		}
		out = appendUniqueStrings(out, line)
	}
	return out
}

// parseRPMQuery parses `rpm -qa --qf` output using rpmPackageQuery.
func parseRPMQuery(data []byte) []pkgRecord {
	var out []pkgRecord
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.SplitN(line, "\t", 8)
		if len(f) < 4 || strings.TrimSpace(f[0]) == "" {
			continue
		}
		for len(f) < 8 {
			f = append(f, "")
		}
		rec := pkgRecord{
			Manager:     "rpm",
			Name:        strings.TrimSpace(f[0]),
			Version:     strings.TrimSpace(f[1]),
			Arch:        strings.TrimSpace(f[2]),
			Description: firstPackageLine(f[6]),
			Maintainer:  cleanPackageText(f[5]),
			Source:      cleanPackageText(f[7]),
		}
		if n, err := strconv.ParseUint(strings.TrimSpace(f[3]), 10, 64); err == nil {
			rec.SizeBytes = n
		}
		if unix, err := strconv.ParseInt(strings.TrimSpace(f[4]), 10, 64); err == nil && unix > 0 {
			rec.Installed = time.Unix(unix, 0).UTC().Format(time.RFC3339)
		}
		out = append(out, rec)
	}
	return out
}

func rpmRecordKey(name, version, arch string) string {
	return strings.ToLower(strings.TrimSpace(name)) + "\x00" + strings.TrimSpace(version) + "\x00" + strings.TrimSpace(arch)
}

func attachRPMRequires(recs []pkgRecord, data []byte) {
	byKey := map[string][]int{}
	for i := range recs {
		k := rpmRecordKey(recs[i].Name, recs[i].Version, recs[i].Arch)
		byKey[k] = append(byKey[k], i)
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		f := strings.SplitN(strings.TrimRight(sc.Text(), "\r"), "\t", 4)
		if len(f) < 4 {
			continue
		}
		idx := byKey[rpmRecordKey(f[0], f[1], f[2])]
		if len(idx) == 0 {
			continue
		}
		names := parseDependencyNames(f[3])
		for _, i := range idx {
			recs[i].Depends = appendUniqueStrings(recs[i].Depends, names...)
		}
	}
}

func attachRPMFiles(recs []pkgRecord, data []byte) {
	byKey := map[string][]int{}
	for i := range recs {
		k := rpmRecordKey(recs[i].Name, recs[i].Version, recs[i].Arch)
		byKey[k] = append(byKey[k], i)
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		f := strings.SplitN(strings.TrimRight(sc.Text(), "\r"), "\t", 4)
		if len(f) < 4 {
			continue
		}
		idx := byKey[rpmRecordKey(f[0], f[1], f[2])]
		if len(idx) == 0 {
			continue
		}
		p := strings.TrimSpace(f[3])
		if p == "" {
			continue
		}
		for _, i := range idx {
			recs[i].Contents = appendUniqueStrings(recs[i].Contents, p)
		}
	}
}

func cleanPackageText(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.Join(strings.Fields(s), " ")
}

func firstPackageLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	return cleanPackageText(s)
}

func packageIDPart(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "/", "_")
	return sanitizeID(s)
}

type addedPackage struct {
	id      string
	manager string
	rec     pkgRecord
}

func (c *collector) addPackages(recs []pkgRecord) {
	if len(recs) == 0 {
		return
	}
	sort.SliceStable(recs, func(i, j int) bool {
		a, b := recs[i], recs[j]
		if a.Manager != b.Manager {
			return a.Manager < b.Manager
		}
		an, bn := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if an != bn {
			return an < bn
		}
		if a.Version != b.Version {
			return a.Version < b.Version
		}
		if a.Arch != b.Arch {
			return a.Arch < b.Arch
		}
		return a.Description < b.Description
	})
	used := map[string]bool{}
	var added []addedPackage
	resolve := map[string][]string{}
	for _, rec := range recs {
		name := strings.TrimSpace(rec.Name)
		if name == "" {
			continue
		}
		manager := strings.ToLower(strings.TrimSpace(rec.Manager))
		if manager == "" {
			manager = "unknown"
		}
		version := strings.TrimSpace(rec.Version)
		arch := strings.TrimSpace(rec.Arch)
		base := fmt.Sprintf("pkg:%s:%s", manager, packageIDPart(name))
		if version != "" {
			base += "@" + packageIDPart(version)
		}
		if arch != "" {
			base += ":" + packageIDPart(arch)
		}
		id := base
		for n := 2; used[id]; n++ {
			id = fmt.Sprintf("%s-%d", base, n)
		}
		used[id] = true

		attrs := map[string]string{
			"manager": manager,
			"package": name,
			"status":  "installed",
			"type":    "OS package",
		}
		set := func(k, v string) {
			if v = strings.TrimSpace(v); v != "" {
				attrs[k] = v
			}
		}
		set("version", version)
		set("arch", arch)
		set("description", rec.Description)
		set("maintainer", rec.Maintainer)
		set("source", rec.Source)
		set("url", rec.URL)
		set("license", rec.License)
		set("origin", rec.Origin)
		set("installed", rec.Installed)
		set("db_status", rec.DBStatus)
		for k, v := range rec.Extra {
			set(k, v)
		}
		if rec.SizeBytes > 0 {
			attrs["size_bytes"] = strconv.FormatUint(rec.SizeBytes, 10)
			attrs["size"] = humanSize(rec.SizeBytes)
		}
		if len(rec.Depends) > 0 {
			set("depends", strings.Join(rec.Depends, ", "))
		}
		if len(rec.Provides) > 0 {
			set("provides", strings.Join(rec.Provides, ", "))
		}
		if len(rec.Contents) > 0 {
			contents := rec.Contents
			attrs["contents_count"] = strconv.Itoa(len(contents))
			if len(contents) > maxPackageContents {
				contents = contents[:maxPackageContents]
				attrs["contents_truncated"] = "yes"
			}
			attrs["contents"] = strings.Join(contents, "\n")
		}
		title := name
		if version != "" {
			title += " " + version
		}
		subtitle := joinNonEmpty(" · ", manager, arch, attrs["size"])
		c.g.AddNode(&model.Node{
			ID:       id,
			Kind:     "package",
			Group:    model.GroupPackages,
			Label:    name,
			Title:    title,
			Subtitle: subtitle,
			Status:   "installed",
			Attrs:    attrs,
		})
		added = append(added, addedPackage{id: id, manager: manager, rec: rec})
		resolve[manager+"\x00"+strings.ToLower(name)] = append(resolve[manager+"\x00"+strings.ToLower(name)], id)
		for _, provide := range rec.Provides {
			key := manager + "\x00" + strings.ToLower(provide)
			resolve[key] = append(resolve[key], id)
		}
	}

	// Add dependency edges (dependency -> requires package) and rewrite the
	// depends attr to resolved installed package names for cleaner display.
	for _, a := range added {
		seen := map[string]bool{}
		depNameSeen := map[string]bool{}
		var depNames []string
		for _, dep := range a.rec.Depends {
			key := a.manager + "\x00" + strings.ToLower(dep)
			for _, depID := range resolve[key] {
				if depID == a.id || seen[depID] {
					continue
				}
				seen[depID] = true
				c.g.AddEdge(depID, a.id, "requires", model.ClassData, "package-dep")
				if dn := c.g.Node(depID); dn != nil {
					labelKey := strings.ToLower(dn.Label)
					if !depNameSeen[labelKey] {
						depNameSeen[labelKey] = true
						depNames = append(depNames, dn.Label)
					}
				}
			}
		}
		if len(depNames) > 0 {
			sort.Strings(depNames)
			c.g.SetAttr(a.id, "depends", strings.Join(depNames, ", "))
		} else {
			delete(c.g.Node(a.id).Attrs, "depends")
		}
	}
}

// ---- Snap packages ----

func parseSnapYAML(data []byte) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "-") || strings.HasPrefix(line, "#") {
			continue
		}
		i := strings.IndexByte(line, ':')
		if i <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:i])
		val := strings.TrimSpace(line[i+1:])
		if val == "|" || val == ">" || strings.HasPrefix(val, "|") || strings.HasPrefix(val, ">") {
			continue
		}
		val = strings.Trim(val, `"'`)
		if key != "" && val != "" {
			out[key] = val
		}
	}
	return out
}

func parseSnapList(data []byte) []pkgRecord {
	var out []pkgRecord
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimRight(sc.Text(), "\r"))
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 4 || strings.EqualFold(f[0], "name") {
			continue
		}
		pub := ""
		notes := ""
		if len(f) > 4 {
			pub = f[4]
		}
		if len(f) > 5 {
			notes = strings.Join(f[5:], " ")
		}
		rec := pkgRecord{
			Manager:    "snap",
			Name:       f[0],
			Version:    f[1],
			Maintainer: pub,
			Extra: map[string]string{
				"revision": f[2],
				"tracking": f[3],
				"channel":  f[3],
			},
		}
		if pub != "" {
			rec.Extra["publisher"] = pub
		}
		if notes != "" {
			rec.Extra["notes"] = notes
		}
		out = append(out, rec)
	}
	return out
}

func (c *collector) snapMeta(name string) (map[string]string, string, string) {
	base := "snap/" + name
	rev := ""
	if link := c.readlink(base + "/current"); link != "" {
		rev = path.Base(strings.TrimRight(link, "/"))
	}
	metaRel := base + "/current/meta/snap.yaml"
	if !c.exists(metaRel) {
		var revs []string
		for _, e := range c.entries(base) {
			if e == "current" || e == "bin" {
				continue
			}
			if c.exists(base + "/" + e + "/meta/snap.yaml") {
				revs = append(revs, e)
			}
		}
		if len(revs) > 0 {
			sort.Strings(revs)
			rev = revs[len(revs)-1]
			metaRel = base + "/" + rev + "/meta/snap.yaml"
		}
	}
	metaRel = strings.TrimPrefix(metaRel, "/")
	data := c.readRaw(metaRel)
	meta := map[string]string{}
	if len(data) > 0 {
		meta = parseSnapYAML(data)
	}
	if rev == "" {
		rev = meta["revision"]
	}
	snapPath := "/snap/" + name
	if rev != "" {
		snapPath += "/" + rev
	} else {
		snapPath += "/current"
	}
	if len(meta) == 0 {
		return nil, rev, snapPath
	}
	return meta, rev, snapPath
}

func (c *collector) collectSnaps() []pkgRecord {
	var out []pkgRecord
	if c.haveCmd("snap") {
		if data, err := c.runCmd("snap", "list"); err == nil && len(bytes.TrimSpace(data)) > 0 {
			out = parseSnapList(data)
			for i := range out {
				meta, rev, snapPath := c.snapMeta(out[i].Name)
				if meta != nil {
					if out[i].Version == "" {
						out[i].Version = meta["version"]
					}
					if out[i].Description == "" {
						out[i].Description = firstPackageLine(firstNonEmpty(meta["summary"], meta["description"]))
					}
					if out[i].Arch == "" {
						out[i].Arch = meta["arch"]
					}
					if base := strings.TrimSpace(meta["base"]); base != "" && base != out[i].Name {
						out[i].Depends = []string{base}
					}
					out[i].Extra["confinement"] = meta["confinement"]
					out[i].Extra["base"] = meta["base"]
				}
				if out[i].Extra == nil {
					out[i].Extra = map[string]string{}
				}
				if rev != "" {
					out[i].Extra["revision"] = rev
				}
				if snapPath != "" {
					out[i].Contents = []string{snapPath}
				}
			}
			return out
		}
	}
	for _, dir := range c.dirs("snap") {
		name := path.Base(dir)
		if name == "bin" {
			continue
		}
		meta, rev, snapPath := c.snapMeta(name)
		if meta == nil {
			continue
		}
		rec := pkgRecord{
			Manager:     "snap",
			Name:        firstNonEmpty(meta["name"], name),
			Version:     meta["version"],
			Arch:        meta["arch"],
			Description: firstPackageLine(firstNonEmpty(meta["summary"], meta["description"])),
			Contents:    []string{snapPath},
			Extra: map[string]string{
				"revision":    rev,
				"confinement": meta["confinement"],
				"base":        meta["base"],
			},
		}
		if base := strings.TrimSpace(meta["base"]); base != "" && base != rec.Name {
			rec.Depends = []string{base}
		}
		out = append(out, rec)
	}
	return out
}

// ---- AppImage applications ----

var appImageVersionRE = regexp.MustCompile(`(?i)[-_ .]v?([0-9]+(?:\.[0-9]+){1,3})`)

func parseDesktopEntry(data []byte) map[string]string {
	out := map[string]string{}
	inMain := false
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimRight(sc.Text(), "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inMain = line == "[Desktop Entry]"
			continue
		}
		if !inMain {
			continue
		}
		i := strings.IndexByte(line, '=')
		if i <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:i])
		if strings.Contains(key, "[") {
			continue
		}
		out[strings.ToLower(key)] = strings.TrimSpace(line[i+1:])
	}
	return out
}

func splitDesktopExec(s string) []string {
	var args []string
	var b strings.Builder
	var quote rune
	escaped := false
	flush := func() {
		if b.Len() > 0 {
			args = append(args, b.String())
			b.Reset()
		}
	}
	for _, r := range s {
		if escaped {
			b.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && quote != '\'' {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				b.WriteRune(r)
			}
			continue
		}
		if r == '"' || r == '\'' {
			quote = r
			continue
		}
		if unicode.IsSpace(r) {
			flush()
			continue
		}
		b.WriteRune(r)
	}
	flush()
	return args
}

func desktopExecPath(exec string) string {
	for _, tok := range splitDesktopExec(exec) {
		if strings.EqualFold(path.Ext(tok), ".appimage") {
			return tok
		}
	}
	return ""
}

func expandDesktopPath(root, desktopRel, p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if strings.HasPrefix(p, "~/") {
		parts := strings.Split(desktopRel, "/")
		if len(parts) > 2 && parts[0] == "home" {
			p = "/home/" + parts[1] + "/" + strings.TrimPrefix(p, "~/")
		} else if root == "/" {
			if home, err := os.UserHomeDir(); err == nil && home != "" {
				p = path.Join(home, strings.TrimPrefix(p, "~/"))
			}
		}
	} else if p == "~" {
		if root == "/" {
			if home, err := os.UserHomeDir(); err == nil {
				p = home
			}
		}
	}
	if !strings.HasPrefix(p, "/") {
		return ""
	}
	return path.Clean(p)
}

func appImageNameAndVersion(filename string) (string, string) {
	base := path.Base(filename)
	if strings.EqualFold(path.Ext(base), ".appimage") {
		base = strings.TrimSuffix(base, path.Ext(base))
	}
	version := ""
	if m := appImageVersionRE.FindStringSubmatch(base); len(m) > 1 {
		version = m[1]
	}
	arch := ""
	lower := strings.ToLower(base)
	for _, a := range []string{"x86_64", "aarch64", "arm64", "i686", "i386"} {
		if strings.Contains(lower, a) {
			arch = a
			break
		}
	}
	if version != "" {
		if i := strings.Index(base, version); i > 0 {
			base = base[:i]
		}
		base = strings.TrimSpace(strings.TrimRight(base, "-_ .vV"))
	}
	if base == "" {
		base = filename
	}
	_ = arch
	return base, version
}

func appImageArch(filename string) string {
	lower := strings.ToLower(path.Base(filename))
	for _, a := range []string{"x86_64", "aarch64", "arm64", "i686", "i386"} {
		if strings.Contains(lower, a) {
			return a
		}
	}
	return ""
}

func (c *collector) appImageRecord(displayPath, name string, fields map[string]string, desktopRel string) (pkgRecord, bool) {
	rel := strings.TrimPrefix(displayPath, "/")
	st, err := os.Stat(c.p(rel))
	if err != nil || !st.Mode().IsRegular() {
		return pkgRecord{}, false
	}
	stem, version := appImageNameAndVersion(displayPath)
	if name == "" {
		name = stem
	}
	extra := map[string]string{
		"path":        displayPath,
		"arch":        appImageArch(displayPath),
		"modified":    st.ModTime().UTC().Format(time.RFC3339),
		"desktop_app": "yes",
	}
	if desktopRel != "" {
		extra["desktop_entry"] = "/" + strings.TrimPrefix(desktopRel, "/")
	}
	if len(fields) > 0 {
		for _, key := range []string{"comment", "categories", "icon", "exec"} {
			if v := strings.TrimSpace(fields[key]); v != "" {
				extra[key] = v
			}
		}
	}
	return pkgRecord{
		Manager:     "appimage",
		Name:        name,
		Version:     version,
		Arch:        extra["arch"],
		SizeBytes:   uint64(st.Size()),
		Description: cleanPackageText(fields["comment"]),
		Contents:    []string{displayPath},
		Extra:       extra,
	}, true
}

func (c *collector) collectAppImages() []pkgRecord {
	records := map[string]pkgRecord{}
	desktopPatterns := []string{
		"usr/share/applications/*.desktop",
		"usr/local/share/applications/*.desktop",
		"home/*/.local/share/applications/*.desktop",
		"root/.local/share/applications/*.desktop",
	}
	for _, pattern := range desktopPatterns {
		for _, rel := range c.glob(pattern) {
			fields := parseDesktopEntry(c.readRaw(rel))
			exec := fields["exec"]
			if exec == "" {
				exec = fields["tryexec"]
			}
			p := desktopExecPath(exec)
			if p == "" {
				p = desktopExecPath(fields["tryexec"])
			}
			p = expandDesktopPath(c.root, rel, p)
			if p == "" {
				continue
			}
			rec, ok := c.appImageRecord(p, fields["name"], fields, rel)
			if !ok {
				continue
			}
			records[p] = rec
		}
	}
	var dirs []string
	baseDirs := []string{"opt", "usr/local/bin", "usr/bin"}
	for _, h := range append(c.dirs("home"), "root") {
		if h != "root" || c.exists("root") {
			baseDirs = append(baseDirs, h+"/Applications", h+"/AppImages", h+"/.local/bin", h+"/bin")
		}
	}
	for _, d := range c.dirs("opt") {
		baseDirs = append(baseDirs, d)
	}
	seenDir := map[string]bool{}
	for _, d := range baseDirs {
		if seenDir[d] || !c.isDir(d) {
			continue
		}
		seenDir[d] = true
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	for _, dir := range dirs {
		for _, name := range c.entries(dir) {
			if !strings.EqualFold(path.Ext(name), ".appimage") {
				continue
			}
			display := "/" + strings.TrimPrefix(dir+"/"+name, "/")
			if _, exists := records[display]; exists {
				continue
			}
			rec, ok := c.appImageRecord(display, "", nil, "")
			if !ok {
				continue
			}
			rec.Extra["desktop_app"] = ""
			records[display] = rec
		}
	}
	out := make([]pkgRecord, 0, len(records))
	for _, rec := range records {
		out = append(out, rec)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ai, aj := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if ai != aj {
			return ai < aj
		}
		return out[i].Extra["path"] < out[j].Extra["path"]
	})
	return out
}
