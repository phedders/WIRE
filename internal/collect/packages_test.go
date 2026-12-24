package collect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wire/internal/model"
)

func TestParseOSPackageFormats(t *testing.T) {
	dpkg := []byte(`Package: bash
Status: install ok installed
Architecture: amd64
Version: 5.2.15-2+b2
Installed-Size: 100
Maintainer: Debian Bash Maintainers <pkg-bash-maint@lists.alioth.debian.org>
Source: bash
Description: GNU Bourne Again SHell
 continuation line

Package: old-config
Status: deinstall ok config-files
Architecture: amd64
Version: 1.0
`)
	recs := parseControlPackages(dpkg, "dpkg")
	if len(recs) != 1 {
		t.Fatalf("dpkg records = %+v", recs)
	}
	r := recs[0]
	if r.Manager != "dpkg" || r.Name != "bash" || r.Version != "5.2.15-2+b2" || r.Arch != "amd64" || r.SizeBytes != 100*1024 || !strings.Contains(r.Description, "GNU Bourne Again SHell") {
		t.Errorf("dpkg record = %+v", r)
	}

	apk := []byte(`C:Q1abc
P:busybox
V:1.36.1-r2
A:x86_64
S:900000
I:1500000
T:Size optimized toolbox of many common UNIX utilities
U:https://busybox.net/
L:GPL-2.0-only
m:Alpine Developers
o:busybox

P:musl
V:1.2.4-r2
A:x86_64
I:600000
T:C standard library
`)
	apkRecs := parseApkInstalled(apk)
	if len(apkRecs) != 2 || apkRecs[0].Name != "busybox" || apkRecs[0].Version != "1.36.1-r2" || apkRecs[0].SizeBytes != 1500000 || apkRecs[0].URL == "" || apkRecs[0].License != "GPL-2.0-only" {
		t.Errorf("apk records = %+v", apkRecs)
	}
	if apkRecs[1].Name != "musl" || apkRecs[1].Arch != "x86_64" || apkRecs[1].SizeBytes != 600000 {
		t.Errorf("apk second record = %+v", apkRecs[1])
	}

	pacman := []byte(`%NAME%
bash
%VERSION%
5.2.026-2
%DESC%
The GNU Bourne Again shell
%ARCH%
x86_64
%PACKAGER%
Arch Team <team@archlinux.org>
%URL%
https://www.gnu.org/software/bash/
%LICENSE%
GPL
%SIZE%
1234567
%INSTALLDATE%
1700000000
`)
	pr, ok := parsePacmanDesc(pacman)
	if !ok || pr.Manager != "pacman" || pr.Name != "bash" || pr.Version != "5.2.026-2" || pr.Arch != "x86_64" || pr.SizeBytes != 1234567 || pr.License != "GPL" || pr.Installed == "" {
		t.Errorf("pacman record = %+v ok=%v", pr, ok)
	}

	rpm := []byte("bash\t5.2.26-1.fc40\tx86_64\t7500000\t1700000000\tFedora Project\tThe GNU Bourne Again shell\tbash-5.2.26-1.fc40.src.rpm\n" +
		"glibc\t2.39-1.fc40\ti686\t16000000\t1700000001\tRed Hat, Inc.\tC library\tglibc-2.39-1.fc40.src.rpm\n")
	rpmRecs := parseRPMQuery(rpm)
	if len(rpmRecs) != 2 || rpmRecs[0].Name != "bash" || rpmRecs[0].Version != "5.2.26-1.fc40" || rpmRecs[0].SizeBytes != 7500000 || rpmRecs[1].Arch != "i686" || rpmRecs[0].Maintainer != "Fedora Project" || rpmRecs[0].Source != "bash-5.2.26-1.fc40.src.rpm" {
		t.Errorf("rpm records = %+v", rpmRecs)
	}
}

func TestCollectPackagesRootedFilesAndNodes(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("var/lib/dpkg/status", "Package: curl\nStatus: install ok installed\nArchitecture: amd64\nVersion: 8.5.0-2\nInstalled-Size: 512\nDescription: command line tool for transferring data\n\nPackage: removed\nStatus: deinstall ok config-files\nVersion: 1\n")
	write("lib/apk/db/installed", "P:busybox\nV:1.36.1-r2\nA:x86_64\nI:2048\nT:Alpine toolbox\n\n")
	write("var/lib/pacman/local/coreutils-9.5-1/desc", "%NAME%\ncoreutils\n%VERSION%\n9.5-1\n%ARCH%\nx86_64\n%DESC%\nGNU core utilities\n%SIZE%\n4096\n%LICENSE%\nGPL\n")

	c := newCollector(Options{Root: root, DisableCommands: true})
	c.collectPackages()
	c.g.Finalize()
	byName := map[string]*model.Node{}
	for _, n := range c.g.Nodes {
		if n.Group != model.GroupPackages {
			continue
		}
		if n.Kind != "package" || n.Status != "installed" {
			t.Errorf("package node = %+v", n)
		}
		byName[n.Attrs["package"]] = n
	}
	if len(byName) != 3 {
		t.Fatalf("package nodes = %d: %+v", len(byName), byName)
	}
	if n := byName["curl"]; n == nil || n.Attrs["manager"] != "dpkg" || n.Attrs["version"] != "8.5.0-2" || n.Attrs["arch"] != "amd64" || n.Attrs["size"] != "512K" {
		t.Errorf("curl node = %+v", n)
	}
	if n := byName["busybox"]; n == nil || n.Attrs["manager"] != "apk" || n.Attrs["size"] != "2K" {
		t.Errorf("busybox node = %+v", n)
	}
	if n := byName["coreutils"]; n == nil || n.Attrs["manager"] != "pacman" || n.Attrs["size"] != "4K" || n.Attrs["license"] != "GPL" {
		t.Errorf("coreutils node = %+v", n)
	}
	if byName["removed"] != nil {
		t.Errorf("non-installed package should be skipped: %+v", byName["removed"])
	}
	// IDs include manager/name/version/arch and are unique.
	seen := map[string]bool{}
	for _, n := range byName {
		if seen[n.ID] {
			t.Errorf("duplicate package id %q", n.ID)
		}
		seen[n.ID] = true
		if !strings.HasPrefix(n.ID, "pkg:") {
			t.Errorf("package id %q missing pkg: prefix", n.ID)
		}
	}
}

func TestCollectPackagesContentsDependenciesAndProvides(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("var/lib/dpkg/status", `Package: app
Status: install ok installed
Architecture: amd64
Version: 1.0
Depends: libc6 (>= 2.0), virtual-foo
Description: demo app

Package: libc6
Status: install ok installed
Architecture: amd64
Version: 2.0
Description: C library

Package: provpkg
Status: install ok installed
Architecture: amd64
Version: 1.0
Provides: virtual-foo
Description: virtual provider
`)
	write("var/lib/dpkg/info/app:amd64.list", "/usr/bin/app\n/etc/app.conf\n")
	write("var/lib/dpkg/info/libc6:amd64.list", "/lib/x86_64-linux-gnu/libc.so.6\n")
	write("lib/apk/db/installed", "P:tool\nV:1.0-r0\nA:x86_64\nD:musl\nT:demo tool\nF:usr/bin\nR:tool\nF:etc\nR:tool.conf\n\nP:musl\nV:1.2-r0\nA:x86_64\nT:musl libc\n\n")
	write("var/lib/pacman/local/demo-1.0-1/desc", "%NAME%\ndemo\n%VERSION%\n1.0-1\n%ARCH%\nx86_64\n%DEPENDS%\nglibc\n%DESC%\ndemo pkg\n")
	write("var/lib/pacman/local/demo-1.0-1/files", "%FILES%\nusr/\nusr/bin/\nusr/bin/demo\n\n")
	write("var/lib/pacman/local/glibc-2.0-1/desc", "%NAME%\nglibc\n%VERSION%\n2.0-1\n%ARCH%\nx86_64\n%DESC%\nGNU C Library\n")

	c := newCollector(Options{Root: root, DisableCommands: true})
	c.collectPackages()
	c.g.Finalize()

	byKey := map[string]*model.Node{}
	for _, n := range c.g.Nodes {
		if n.Group == model.GroupPackages {
			byKey[n.Attrs["manager"]+":"+n.Label] = n
		}
	}
	app := byKey["dpkg:app"]
	if app == nil {
		t.Fatal("dpkg app node missing")
	}
	if app.Attrs["contents"] != "/usr/bin/app\n/etc/app.conf" || app.Attrs["contents_count"] != "2" {
		t.Errorf("app contents = %q count=%q", app.Attrs["contents"], app.Attrs["contents_count"])
	}
	if !strings.Contains(app.Attrs["depends"], "libc6") || !strings.Contains(app.Attrs["depends"], "provpkg") {
		t.Errorf("app depends = %q", app.Attrs["depends"])
	}
	libc := byKey["dpkg:libc6"]
	prov := byKey["dpkg:provpkg"]
	if libc == nil || prov == nil {
		t.Fatalf("dependency nodes missing: libc=%v prov=%v", libc, prov)
	}
	// Dependency packages are upstream of app; virtual provides also resolve.
	foundLibc, foundProv := false, false
	for _, e := range c.g.InEdges(app.ID) {
		if e.Kind != "package-dep" || e.Label != "requires" {
			continue
		}
		if e.From == libc.ID {
			foundLibc = true
		}
		if e.From == prov.ID {
			foundProv = true
		}
	}
	if !foundLibc || !foundProv {
		t.Errorf("app dependency edges: libc=%v prov=%v in=%+v", foundLibc, foundProv, c.g.InEdges(app.ID))
	}

	tool := byKey["apk:tool"]
	if tool == nil {
		t.Fatal("apk tool node missing")
	}
	if !strings.Contains(tool.Attrs["contents"], "/usr/bin/tool") || !strings.Contains(tool.Attrs["contents"], "/etc/tool.conf") {
		t.Errorf("apk contents = %q", tool.Attrs["contents"])
	}
	musl := byKey["apk:musl"]
	if musl == nil {
		t.Fatal("apk musl node missing")
	}
	if len(c.g.InEdges(tool.ID)) == 0 || c.g.InEdges(tool.ID)[0].From != musl.ID {
		t.Errorf("apk dependency edge missing: %+v", c.g.InEdges(tool.ID))
	}

	demo := byKey["pacman:demo"]
	glibc := byKey["pacman:glibc"]
	if demo == nil || glibc == nil {
		t.Fatal("pacman package nodes missing")
	}
	if !strings.Contains(demo.Attrs["contents"], "/usr/bin/demo") {
		t.Errorf("pacman contents = %q", demo.Attrs["contents"])
	}
	foundGlibc := false
	for _, e := range c.g.InEdges(demo.ID) {
		if e.Kind == "package-dep" && e.From == glibc.ID {
			foundGlibc = true
		}
	}
	if !foundGlibc {
		t.Errorf("pacman dependency edge missing: %+v", c.g.InEdges(demo.ID))
	}
}

func TestParseSnapList(t *testing.T) {
	data := []byte(`Name               Version    Rev    Tracking       Publisher   Notes
core22             20250101   456    latest/stable  canonical✓  base
firefox            132.0     5000    latest/stable  mozilla✓    -
`)
	recs := parseSnapList(data)
	if len(recs) != 2 {
		t.Fatalf("snap list records = %+v", recs)
	}
	if recs[0].Manager != "snap" || recs[0].Name != "core22" || recs[0].Version != "20250101" || recs[0].Extra["revision"] != "456" || recs[0].Extra["channel"] != "latest/stable" || recs[0].Maintainer != "canonical✓" || recs[0].Extra["notes"] != "base" {
		t.Errorf("snap record = %+v", recs[0])
	}
	if recs[1].Name != "firefox" || recs[1].Extra["publisher"] != "mozilla✓" {
		t.Errorf("snap second = %+v", recs[1])
	}
}

func TestCollectSnapsAndAppImagesRooted(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string, mode os.FileMode) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	write("snap/core22/456/meta/snap.yaml", "name: core22\nversion: 20250101\narch: amd64\nsummary: base snap\nconfinement: strict\n", 0o644)
	write("snap/demo/123/meta/snap.yaml", "name: demo\nversion: 1.4.0\narch: amd64\nbase: core22\nsummary: Demo snap\nconfinement: strict\n", 0o644)
	write("home/alice/Applications/Demo-1.2.3-x86_64.AppImage", "fake-appimage", 0o755)
	write("home/alice/.local/share/applications/demo.desktop", "[Desktop Entry]\nType=Application\nName=Demo App\nExec=/home/alice/Applications/Demo-1.2.3-x86_64.AppImage %U\nComment=Demo application\nCategories=Utility;\nIcon=demo\n", 0o644)
	write("opt/Tool-2.0.AppImage", "fake-tool", 0o755)

	c := newCollector(Options{Root: root, DisableCommands: true})
	c.collectPackages()
	c.g.Finalize()
	byKey := map[string]*model.Node{}
	for _, n := range c.g.Nodes {
		if n.Group == model.GroupPackages {
			byKey[n.Attrs["manager"]+":"+n.Label] = n
		}
	}
	core := byKey["snap:core22"]
	demo := byKey["snap:demo"]
	if core == nil || demo == nil {
		t.Fatalf("snap nodes missing: core=%v demo=%v", core, demo)
	}
	if demo.Attrs["version"] != "1.4.0" || demo.Attrs["revision"] != "123" || demo.Attrs["base"] != "core22" || demo.Attrs["contents"] != "/snap/demo/123" {
		t.Errorf("demo snap = %+v", demo)
	}
	foundDep := false
	for _, e := range c.g.InEdges(demo.ID) {
		if e.Kind == "package-dep" && e.From == core.ID {
			foundDep = true
		}
	}
	if !foundDep {
		t.Errorf("snap base dependency missing: %+v", c.g.InEdges(demo.ID))
	}

	app := byKey["appimage:Demo App"]
	tool := byKey["appimage:Tool"]
	if app == nil || tool == nil {
		t.Fatalf("appimage nodes missing: app=%v tool=%v", app, tool)
	}
	if app.Attrs["version"] != "1.2.3" || app.Attrs["arch"] != "x86_64" || app.Attrs["description"] != "Demo application" || app.Attrs["desktop_entry"] != "/home/alice/.local/share/applications/demo.desktop" || app.Attrs["contents"] != "/home/alice/Applications/Demo-1.2.3-x86_64.AppImage" {
		t.Errorf("Demo AppImage node = %+v", app)
	}
	if tool.Attrs["version"] != "2.0" || tool.Attrs["contents"] != "/opt/Tool-2.0.AppImage" {
		t.Errorf("Tool AppImage node = %+v", tool)
	}
	// Desktop entry + Applications scan must de-duplicate to one node.
	appCount := 0
	for _, n := range c.g.Nodes {
		if n.Group == model.GroupPackages && n.Attrs["manager"] == "appimage" {
			appCount++
		}
	}
	if appCount != 2 {
		t.Errorf("appimage node count = %d, want 2", appCount)
	}
}

func TestCollectLanguagePackagesRooted(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("usr/local/lib/python3.12/site-packages/requests-2.31.0.dist-info/METADATA",
		"Metadata-Version: 2.1\nName: requests\nVersion: 2.31.0\nSummary: HTTP library\nHome-page: https://requests.example\nLicense: Apache-2.0\nRequires-Dist: urllib3 (<3,>=1.21.1)\nRequires-Dist: idna<4,>=2.5 ; extra == 'tests'\n\nDescription body ignored.\n")
	write("usr/local/lib/python3.12/site-packages/requests-2.31.0.dist-info/top_level.txt", "requests\n")
	write("usr/local/lib/python3.12/site-packages/urllib3-2.0.0.dist-info/METADATA", "Name: urllib3\nVersion: 2.0.0\nSummary: HTTP client\n")
	write("usr/local/lib/python3.12/site-packages/urllib3-2.0.0.dist-info/top_level.txt", "urllib3\n")
	write("home/alice/.cargo/.crates2.json", `{"installs":{"ripgrep 14.1.0 (registry+https://github.com/rust-lang/crates.io-index)":{"bins":["rg"]}}}`)
	write("usr/local/lib/node_modules/@scope/demo/package.json", `{"name":"@scope/demo","version":"1.2.0","description":"Scoped demo","license":"MIT","author":{"name":"Alice"},"homepage":"https://npm.example","dependencies":{"left-pad":"^1.0.0"}}`)
	write("usr/local/lib/node_modules/left-pad/package.json", `{"name":"left-pad","version":"1.3.0","description":"Pad helper","license":"WTFPL","author":"Bob"}`)
	write("usr/local/lib/ruby/gems/3.3.0/specifications/foo-1.2.3.gemspec", `Gem::Specification.new do |s|
  s.name = "foo"
  s.version = "1.2.3"
  s.summary = "Foo gem"
  s.homepage = "https://ruby.example"
  s.authors = ["Carol"]
end
`)
	write("home/alice/.config/composer/vendor/composer/installed.json", `{"packages":[{"name":"vendor/app","version":"2.0.0","description":"PHP app","homepage":"https://php.example","license":["MIT"],"authors":[{"name":"Dave"}],"require":{"php":">=8.1","ext-json":"*","vendor/dep":"^1.0"}},{"name":"vendor/dep","version":"1.5.0","description":"PHP dep"}]}`)

	c := newCollector(Options{Root: root, DisableCommands: true})
	c.collectPackages()
	c.g.Finalize()
	byKey := map[string]*model.Node{}
	for _, n := range c.g.Nodes {
		if n.Group == model.GroupPackages {
			byKey[n.Attrs["manager"]+":"+n.Label] = n
		}
	}
	req := byKey["pip:requests"]
	urllib3 := byKey["pip:urllib3"]
	if req == nil || urllib3 == nil {
		t.Fatalf("pip nodes missing: req=%v urllib3=%v", req, urllib3)
	}
	if req.Attrs["version"] != "2.31.0" || req.Attrs["description"] != "HTTP library" || req.Attrs["contents"] != "/usr/local/lib/python3.12/site-packages/requests" || !strings.Contains(req.Attrs["depends"], "urllib3") {
		t.Errorf("pip requests = %+v", req)
	}
	foundPipDep := false
	for _, e := range c.g.InEdges(req.ID) {
		if e.Kind == "package-dep" && e.From == urllib3.ID {
			foundPipDep = true
		}
	}
	if !foundPipDep {
		t.Errorf("pip dependency edge missing: %+v", c.g.InEdges(req.ID))
	}

	if n := byKey["cargo:ripgrep"]; n == nil || n.Attrs["version"] != "14.1.0" || n.Attrs["contents"] != "/home/alice/.cargo/bin/rg" || !strings.Contains(n.Attrs["source"], "crates.io") {
		t.Errorf("cargo ripgrep = %+v", n)
	}
	npm := byKey["npm:@scope/demo"]
	leftPad := byKey["npm:left-pad"]
	if npm == nil || leftPad == nil {
		t.Fatalf("npm nodes missing: npm=%v leftpad=%v", npm, leftPad)
	}
	if npm.Attrs["version"] != "1.2.0" || npm.Attrs["maintainer"] != "Alice" || npm.Attrs["license"] != "MIT" || npm.Attrs["contents"] != "/usr/local/lib/node_modules/@scope/demo" {
		t.Errorf("npm scoped = %+v", npm)
	}
	foundNpmDep := false
	for _, e := range c.g.InEdges(npm.ID) {
		if e.Kind == "package-dep" && e.From == leftPad.ID {
			foundNpmDep = true
		}
	}
	if !foundNpmDep {
		t.Errorf("npm dependency edge missing: %+v", c.g.InEdges(npm.ID))
	}
	if n := byKey["gem:foo"]; n == nil || n.Attrs["version"] != "1.2.3" || n.Attrs["description"] != "Foo gem" || n.Attrs["maintainer"] != "Carol" {
		t.Errorf("gem foo = %+v", n)
	}
	comp := byKey["composer:vendor/app"]
	compDep := byKey["composer:vendor/dep"]
	if comp == nil || compDep == nil {
		t.Fatalf("composer nodes missing: app=%v dep=%v", comp, compDep)
	}
	if comp.Attrs["version"] != "2.0.0" || comp.Attrs["license"] != "MIT" || comp.Attrs["maintainer"] != "Dave" || comp.Attrs["contents"] != "/home/alice/.config/composer/vendor/vendor/app" {
		t.Errorf("composer app = %+v", comp)
	}
	foundCompDep := false
	for _, e := range c.g.InEdges(comp.ID) {
		if e.Kind == "package-dep" && e.From == compDep.ID {
			foundCompDep = true
		}
	}
	if !foundCompDep {
		t.Errorf("composer dependency edge missing: %+v", c.g.InEdges(comp.ID))
	}
}
