package collect

import (
	"bufio"
	"bytes"
	"encoding/json"
	"path"
	"regexp"
	"sort"
	"strings"
)

// collectLanguagePackages discovers packages installed outside the OS package
// manager by common language toolchains: pip (Python), cargo (Rust), npm
// (Node), gem (Ruby) and composer (PHP).
func (c *collector) collectLanguagePackages() []pkgRecord {
	var all []pkgRecord
	all = append(all, c.collectPipPackages()...)
	all = append(all, c.collectCargoPackages()...)
	all = append(all, c.collectNPMPackages()...)
	all = append(all, c.collectGemPackages()...)
	all = append(all, c.collectComposerPackages()...)
	seen := map[string]int{}
	out := make([]pkgRecord, 0, len(all))
	for _, rec := range all {
		key := strings.ToLower(strings.TrimSpace(rec.Manager)) + "\x00" +
			strings.ToLower(strings.TrimSpace(rec.Name)) + "\x00" + strings.TrimSpace(rec.Version)
		if idx, ok := seen[key]; ok {
			out[idx].Contents = appendUniqueStrings(out[idx].Contents, rec.Contents...)
			out[idx].Depends = appendUniqueStrings(out[idx].Depends, rec.Depends...)
			if out[idx].Description == "" {
				out[idx].Description = rec.Description
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, rec)
	}
	return out
}

func parseMetadataHeaders(data []byte) map[string][]string {
	out := map[string][]string{}
	lastKey := ""
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(line) == "" {
			if len(out) > 0 {
				break
			}
			continue
		}
		if (line[0] == ' ' || line[0] == '\t') && lastKey != "" {
			if vs := out[lastKey]; len(vs) > 0 {
				out[lastKey][len(vs)-1] += " " + strings.TrimSpace(line)
			}
			continue
		}
		if i := strings.IndexByte(line, ':'); i > 0 {
			key := strings.ToLower(strings.TrimSpace(line[:i]))
			out[key] = append(out[key], strings.TrimSpace(line[i+1:]))
			lastKey = key
		}
	}
	return out
}

func metaFirst(m map[string][]string, key string) string {
	if vs := m[key]; len(vs) > 0 {
		return strings.TrimSpace(vs[0])
	}
	return ""
}

func parsePipDependency(raw string) []string {
	if i := strings.IndexAny(raw, ";["); i >= 0 {
		raw = raw[:i]
	}
	return parseDependencyNames(raw)
}

func (c *collector) collectPipPackages() []pkgRecord {
	var out []pkgRecord
	patterns := []string{
		"usr/local/lib/python*/site-packages",
		"usr/local/lib/python*/dist-packages",
		"usr/local/lib64/python*/site-packages",
		"usr/local/lib64/python*/dist-packages",
		"home/*/.local/lib/python*/site-packages",
		"home/*/.local/lib/python*/dist-packages",
		"root/.local/lib/python*/site-packages",
		"root/.local/lib/python*/dist-packages",
		"home/*/.virtualenvs/*/lib/python*/site-packages",
		"home/*/.venv/lib/python*/site-packages",
		"home/*/venv/lib/python*/site-packages",
	}
	seenDir := map[string]bool{}
	for _, pattern := range patterns {
		for _, site := range c.glob(pattern) {
			if seenDir[site] || !c.isDir(site) {
				continue
			}
			seenDir[site] = true
			for _, entry := range c.entries(site) {
				lower := strings.ToLower(entry)
				if !strings.HasSuffix(lower, ".dist-info") && !strings.HasSuffix(lower, ".egg-info") {
					continue
				}
				metaDir := site + "/" + entry
				if !c.isDir(metaDir) {
					continue
				}
				var raw []byte
				for _, name := range []string{"METADATA", "PKG-INFO"} {
					if b := c.readRaw(metaDir + "/" + name); len(b) > 0 {
						raw = b
						break
					}
				}
				if len(raw) == 0 {
					continue
				}
				meta := parseMetadataHeaders(raw)
				name := metaFirst(meta, "name")
				version := metaFirst(meta, "version")
				if name == "" {
					continue
				}
				rec := pkgRecord{
					Manager:     "pip",
					Name:        name,
					Version:     version,
					Description: firstPackageLine(metaFirst(meta, "summary")),
					Maintainer:  cleanPackageText(firstNonEmpty(metaFirst(meta, "author"), metaFirst(meta, "maintainer"))),
					URL:         metaFirst(meta, "home-page"),
					License:     cleanPackageText(metaFirst(meta, "license")),
					Extra: map[string]string{
						"language": "python",
						"location": "/" + site,
						"source":   "pip metadata",
					},
					Contents: []string{"/" + metaDir},
				}
				if tops := c.readLines(metaDir + "/top_level.txt"); len(tops) > 0 {
					var contents []string
					for _, top := range tops {
						top = strings.TrimSpace(top)
						if top == "" || strings.ContainsAny(top, `/\\`) {
							continue
						}
						contents = appendUniqueStrings(contents, "/"+site+"/"+top)
					}
					if len(contents) > 0 {
						rec.Contents = contents
					}
				}
				for _, req := range meta["requires-dist"] {
					rec.Depends = appendUniqueStrings(rec.Depends, parsePipDependency(req)...)
				}
				out = append(out, rec)
			}
		}
	}
	return out
}

var cratesTomlEntryRE = regexp.MustCompile(`^"([^"]+)"\s*=\s*\[(.*)\]\s*$`)
var quotedRE = regexp.MustCompile(`"([^"]+)"`)

func parseCrateKey(key string) (name, version, source string) {
	key = strings.TrimSpace(key)
	if i := strings.IndexByte(key, '('); i >= 0 {
		source = strings.TrimSuffix(strings.TrimSpace(key[i:]), ")")
		key = strings.TrimSpace(key[:i])
	}
	f := strings.Fields(key)
	if len(f) > 0 {
		name = f[0]
	}
	if len(f) > 1 {
		version = f[1]
	}
	return name, version, source
}

func (c *collector) collectCargoPackages() []pkgRecord {
	type crateInstall struct {
		Bins []string `json:"bins"`
	}
	type crates2File struct {
		Installs map[string]crateInstall `json:"installs"`
	}
	var out []pkgRecord
	bases := []string{}
	for _, h := range c.dirs("home") {
		bases = append(bases, h+"/.cargo")
	}
	if c.exists("root/.cargo") {
		bases = append(bases, "root/.cargo")
	}
	if c.exists("usr/local/cargo") {
		bases = append(bases, "usr/local/cargo")
	}
	seen := map[string]bool{}
	for _, base := range bases {
		if seen[base] {
			continue
		}
		seen[base] = true
		addCrate := func(key string, bins []string) {
			name, version, source := parseCrateKey(key)
			if name == "" {
				return
			}
			var contents []string
			for _, bin := range bins {
				bin = strings.TrimSpace(bin)
				if bin == "" || strings.ContainsAny(bin, `/\\`) {
					continue
				}
				contents = appendUniqueStrings(contents, "/"+base+"/bin/"+bin)
			}
			rec := pkgRecord{
				Manager:  "cargo",
				Name:     name,
				Version:  version,
				Source:   source,
				Contents: contents,
				Extra: map[string]string{
					"language": "rust",
					"location": "/" + base + "/bin",
					"source":   source,
					"bins":     strings.Join(bins, ", "),
				},
			}
			out = append(out, rec)
		}
		if raw := c.readRaw(base + "/.crates2.json"); len(bytes.TrimSpace(raw)) > 0 {
			var cf crates2File
			if err := json.Unmarshal(raw, &cf); err == nil {
				var keys []string
				for k := range cf.Installs {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					addCrate(k, cf.Installs[k].Bins)
				}
				continue
			}
		}
		if lines := c.readLines(base + "/.crates.toml"); len(lines) > 0 {
			for _, line := range lines {
				m := cratesTomlEntryRE.FindStringSubmatch(strings.TrimSpace(line))
				if m == nil {
					continue
				}
				var bins []string
				for _, b := range quotedRE.FindAllStringSubmatch(m[2], -1) {
					bins = append(bins, b[1])
				}
				addCrate(m[1], bins)
			}
		}
	}
	return out
}

func jsonTextValue(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case map[string]any:
		if s, ok := x["name"].(string); ok {
			return strings.TrimSpace(s)
		}
	case []any:
		var parts []string
		for _, item := range x {
			if s := jsonTextValue(item); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	}
	return ""
}

func (c *collector) collectNPMPackages() []pkgRecord {
	var out []pkgRecord
	baseDirs := []string{
		"usr/local/lib/node_modules",
		"home/*/.npm-global/lib/node_modules",
		"home/*/.local/lib/node_modules",
		"home/*/.config/yarn/global/node_modules",
		"home/*/.bun/install/global/node_modules",
		"root/.npm-global/lib/node_modules",
	}
	seenBase := map[string]bool{}
	for _, pattern := range baseDirs {
		for _, base := range c.glob(pattern) {
			if seenBase[base] || !c.isDir(base) {
				continue
			}
			seenBase[base] = true
			var pkgDirs []string
			for _, name := range c.entries(base) {
				rel := base + "/" + name
				if !c.isDir(rel) {
					continue
				}
				if strings.HasPrefix(name, "@") {
					for _, sub := range c.entries(rel) {
						if c.isDir(rel + "/" + sub) {
							pkgDirs = append(pkgDirs, rel+"/"+sub)
						}
					}
				} else {
					pkgDirs = append(pkgDirs, rel)
				}
			}
			for _, dir := range pkgDirs {
				raw := c.readRaw(dir + "/package.json")
				if len(raw) == 0 {
					continue
				}
				var pj struct {
					Name                 string         `json:"name"`
					Version              string         `json:"version"`
					Description          string         `json:"description"`
					License              any            `json:"license"`
					Author               any            `json:"author"`
					Homepage             string         `json:"homepage"`
					Dependencies         map[string]any `json:"dependencies"`
					OptionalDependencies map[string]any `json:"optionalDependencies"`
				}
				if err := json.Unmarshal(raw, &pj); err != nil || strings.TrimSpace(pj.Name) == "" {
					continue
				}
				var deps []string
				for _, m := range []map[string]any{pj.Dependencies, pj.OptionalDependencies} {
					for dep := range m {
						dep = strings.ToLower(strings.TrimSpace(dep))
						if dep != "" {
							deps = appendUniqueStrings(deps, dep)
						}
					}
				}
				out = append(out, pkgRecord{
					Manager:     "npm",
					Name:        strings.TrimSpace(pj.Name),
					Version:     strings.TrimSpace(pj.Version),
					Description: firstPackageLine(pj.Description),
					Maintainer:  jsonTextValue(pj.Author),
					URL:         strings.TrimSpace(pj.Homepage),
					License:     jsonTextValue(pj.License),
					Depends:     deps,
					Contents:    []string{"/" + dir},
					Extra: map[string]string{
						"language": "javascript",
						"location": "/" + base,
						"source":   "npm package.json",
					},
				})
			}
		}
	}
	return out
}

var gemspecNameRE = regexp.MustCompile(`(?m)\bname\s*=\s*["']([^"']+)["']`)
var gemspecVersionRE = regexp.MustCompile(`(?m)\bversion\s*=\s*["']([^"']+)["']`)
var gemspecSummaryRE = regexp.MustCompile(`(?m)\bsummary\s*=\s*["']([^"']+)["']`)
var gemspecHomepageRE = regexp.MustCompile(`(?m)\bhomepage\s*=\s*["']([^"']+)["']`)
var gemspecAuthorRE = regexp.MustCompile(`(?m)\bauthors?\s*=\s*(?:\[\s*)?["']([^"']+)["']`)
var gemspecFileRE = regexp.MustCompile(`^(.+)-([0-9][^-]*(?:\.[0-9A-Za-z.-]+)?)(?:-(.+))?\.gemspec$`)

func (c *collector) collectGemPackages() []pkgRecord {
	var out []pkgRecord
	patterns := []string{
		"usr/local/lib/ruby/gems/*/specifications",
		"usr/local/lib/ruby/gems/*/specifications/default",
		"home/*/.local/share/gem/specs",
		"root/.local/share/gem/specs",
		"home/*/.gem/ruby/*/specifications",
	}
	seen := map[string]bool{}
	for _, pattern := range patterns {
		for _, specsDir := range c.glob(pattern) {
			if seen[specsDir] || !c.isDir(specsDir) {
				continue
			}
			seen[specsDir] = true
			for _, name := range c.entries(specsDir) {
				if !strings.HasSuffix(name, ".gemspec") {
					continue
				}
				rel := specsDir + "/" + name
				raw := c.readRaw(rel)
				pkgName, version := "", ""
				if m := gemspecNameRE.FindSubmatch(raw); len(m) > 1 {
					pkgName = string(m[1])
				}
				if m := gemspecVersionRE.FindSubmatch(raw); len(m) > 1 {
					version = string(m[1])
				}
				stem := strings.TrimSuffix(name, ".gemspec")
				if pkgName == "" || version == "" {
					if m := gemspecFileRE.FindStringSubmatch(name); m != nil {
						if pkgName == "" {
							pkgName = m[1]
						}
						if version == "" {
							version = m[2]
						}
					}
				}
				if pkgName == "" {
					pkgName = stem
				}
				desc, homepage, author := "", "", ""
				if m := gemspecSummaryRE.FindSubmatch(raw); len(m) > 1 {
					desc = string(m[1])
				}
				if m := gemspecHomepageRE.FindSubmatch(raw); len(m) > 1 {
					homepage = string(m[1])
				}
				if m := gemspecAuthorRE.FindSubmatch(raw); len(m) > 1 {
					author = string(m[1])
				}
				contents := []string{"/" + rel}
				gemDir := path.Join(path.Dir(specsDir), "gems", stem)
				if c.isDir(gemDir) {
					contents = []string{"/" + gemDir}
				}
				out = append(out, pkgRecord{
					Manager:     "gem",
					Name:        pkgName,
					Version:     version,
					Description: firstPackageLine(desc),
					Maintainer:  cleanPackageText(author),
					URL:         strings.TrimSpace(homepage),
					Contents:    contents,
					Extra: map[string]string{
						"language": "ruby",
						"location": "/" + specsDir,
						"source":   "gem specifications",
					},
				})
			}
		}
	}
	return out
}

func (c *collector) collectComposerPackages() []pkgRecord {
	var out []pkgRecord
	patterns := []string{
		"home/*/.config/composer/vendor/composer/installed.json",
		"home/*/.composer/vendor/composer/installed.json",
		"root/.config/composer/vendor/composer/installed.json",
		"usr/local/lib/composer/vendor/composer/installed.json",
	}
	seen := map[string]bool{}
	for _, rel := range patterns {
		for _, file := range c.glob(rel) {
			if seen[file] {
				continue
			}
			seen[file] = true
			raw := c.readRaw(file)
			if len(raw) == 0 {
				continue
			}
			type composerPkg struct {
				Name        string         `json:"name"`
				Version     string         `json:"version"`
				Description string         `json:"description"`
				Homepage    string         `json:"homepage"`
				License     any            `json:"license"`
				Authors     any            `json:"authors"`
				Require     map[string]any `json:"require"`
			}
			var pkgs []composerPkg
			trimmed := bytes.TrimSpace(raw)
			if len(trimmed) > 0 && trimmed[0] == '{' {
				var wrap struct {
					Packages []composerPkg `json:"packages"`
				}
				if err := json.Unmarshal(trimmed, &wrap); err == nil {
					pkgs = wrap.Packages
				}
			} else if len(trimmed) > 0 && trimmed[0] == '[' {
				_ = json.Unmarshal(trimmed, &pkgs)
			}
			vendorDir := path.Dir(path.Dir(file))
			for _, p := range pkgs {
				if strings.TrimSpace(p.Name) == "" {
					continue
				}
				var deps []string
				for dep := range p.Require {
					dep = strings.ToLower(strings.TrimSpace(dep))
					if dep == "" || dep == "php" || strings.HasPrefix(dep, "ext-") ||
						strings.HasPrefix(dep, "lib-") || dep == "composer-runtime-api" ||
						dep == "composer-plugin-api" {
						continue
					}
					deps = appendUniqueStrings(deps, dep)
				}
				out = append(out, pkgRecord{
					Manager:     "composer",
					Name:        strings.TrimSpace(p.Name),
					Version:     strings.TrimSpace(p.Version),
					Description: firstPackageLine(p.Description),
					Maintainer:  jsonTextValue(p.Authors),
					URL:         strings.TrimSpace(p.Homepage),
					License:     jsonTextValue(p.License),
					Depends:     deps,
					Contents:    []string{"/" + vendorDir + "/" + p.Name},
					Extra: map[string]string{
						"language": "php",
						"location": "/" + vendorDir,
						"source":   "composer installed.json",
					},
				})
			}
		}
	}
	return out
}
