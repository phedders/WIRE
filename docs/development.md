# WIRE development guide

This guide is for contributors working on WIRE: setting up a toolchain,
building and testing, conventions, extending collectors/renderers/front-ends,
regenerating documentation screenshots and preparing a release.

For the architecture and algorithms see [Internals](internals.md). For how to
use WIRE see the [User guide](user-guide.md).

## Contents

- [Toolchain and prerequisites](#toolchain-and-prerequisites)
- [Repository layout](#repository-layout)
- [Build, run and test](#build-run-and-test)
- [Make targets](#make-targets)
- [Testing](#testing)
- [Coding conventions](#coding-conventions)
- [Extending collectors](#extending-collectors)
- [Adding a node kind or group](#adding-a-node-kind-or-group)
- [Extending renderers and output formats](#extending-renderers-and-output-formats)
- [Working on the GUI](#working-on-the-gui)
- [Working on the TUI](#working-on-the-tui)
- [Working on the web UI](#working-on-the-web-ui)
- [Debugging](#debugging)
- [Documentation screenshots](#documentation-screenshots)
- [Dependencies and licenses](#dependencies-and-licenses)
- [Packaging and releases](#packaging-and-releases)

## Toolchain and prerequisites

Required:

- **Linux** development host (WIRE reads Linux `/proc`, `/sys`, `/dev` at
  runtime; tests exercise pure logic and synthetic graphs but the binary is
  Linux-targeted).
- **Go 1.26 or newer** (`go.mod` declares `go 1.26.0`).
- `make` for the convenience targets (optional; plain `go` commands work).

No C compiler or GUI development libraries are needed: the project builds with
`CGO_ENABLED=0`, and both display backends are pure Go.

Optional tools for docs and manual verification:

- `tmux` — capture real TUI frames for screenshots;
- `chromium` (or another headless browser) and Python 3 — render captured ANSI
  output into terminal-style PNGs;
- ImageMagick (`import`, `convert`), `xdotool`, a nested compositor such as
  Weston, or Xvfb/Xorg — interactive GUI backend checks;
- `graphviz` (`dot`) and a Mermaid renderer — validate exported graphs;
- `dmidecode`, `efibootmgr` (often need root) — full BIOS/SMBIOS and EFI boot
  entry data for manual boot checks;
- `pw-dump`, `pactl`, `ip`, `ovs-vsctl` — populate optional subsystems on the
  development host.

## Repository layout

```
Dockerfile                multi-stage container image (static binary + Debian runtime)
.dockerignore             build context exclusions
cmd/wire/                 CLI entry point and subcommands
  main.go                 argument dispatch, report/export/info, help text
  cmd_gui.go              `wire gui` flags -> internal/gui
  cmd_diff.go             `wire diff` command: compare two git snapshot commits
  cmd_tui.go              `wire tui` flags -> internal/tui
  cmd_web.go              `wire web` and `--web[=PORT]` flag handling -> internal/web

internal/model/           graph model shared by every front-end
  model.go                Node/Edge/Graph, indexing, search, flow helpers, groups, Subgraph

internal/collect/         system discovery (one collector per subsystem)
  util.go                 Options, collector struct, run order, fs/command helpers
  modules.go              /proc/modules, dependencies, module -> device links
  hardware.go             PCI bridges/functions, USB hub chains, platform devices
  block.go                /sys/class/block, udev properties, LVM PV/VG/LV, DM, MD
  filesystems.go          superblocks, bcachefs/btrfs, LUKS, mounts, swaps, fstab
  boot.go                 DMI/BIOS (dmidecode + sysfs), UEFI/EFI entries, GRUB/systemd-boot, kernels
  network.go              rtnetlink + ip fallback + sysfs, addresses, routes, veth, OVS
  tty.go                  serial/virtual consoles, PTYs, users, UART metadata
  audio.go                ALSA, PipeWire, PulseAudio/PipeWire-Pulse, JACK, Bluetooth
  systemd.go              all unit types: directives, runtime properties, triggers, deps, mount links, MainPID/ControlGroup
  processes.go            /proc process tree, users, cgroups, systemd service -> process links
  virtualization.go       libvirt VMs + Docker/Podman/Incus/LXD/LXC containers and links
  sockets.go              /proc/net* TCP/UDP/raw/UNIX/netlink/packet sockets + process/systemd links
  fds.go                  /proc/<pid>/fd open files, sizes, mount/fs/device links
  devscan.go              extra /sys/class/* entries, DRM/input/handlers, /dev walk
  nvme.go                 NVMe controller → namespace disk/generic sysfs links
  ovs.go                  optional `ovs-vsctl show` parsing
  boot_test.go            DMI/EFI/GRUB parsing and root-fallback boot collector tests
  *_test.go               collection tests

internal/layout/layout.go rank assignment and layered filtered layout

internal/subsystem/       shared /sys-modeled subsystem tree for GUI + TUI
  subsystem.go            tree predicates/paths/counts, lookup, rows, ExpandAll, SetFor, FirstMatching

internal/render/          output formats
  text.go                 UTF-8 report and single-object detail
  json.go                 JSON snapshot
  dot.go                  Graphviz DOT
  mermaid.go              Mermaid flowchart
  diff.go                 text/JSON/DOT/Mermaid snapshot diff renderers
  render_test.go          renderer tests
  diff_test.go            diff text/JSON/DOT/Mermaid output tests

internal/gitstore/        git history format and --git input
  gitstore.go             snapshot.json + subsystems/*.json encode/load, git plumbing, commit listing
  config.go               git exclusion defaults + global/repo config loading and merge/resolve
  config_test.go          default exclusions, include/exclude/defaults semantics, config merge and HEAD fallback
  gitstore_test.go        encode/round-trip, history/rev selection, bare/preserved files, staged-change safety

internal/diff/            snapshot comparison model
  diff.go                 Compare, field/edge change detection, summaries, group counts
  diff_test.go            added/removed/changed nodes/edges/attrs, rank ignore, nil/identical graphs

internal/extras/          extra command data for git snapshots
internal/logs/            shared journal/syslog pager views for TUI, GUI and web
internal/fds/             open-FD lookup helper used by TUI/GUI/Web inspectors
internal/refs/            attribute-value → node reference resolver for clickable attributes
internal/filter/          whitelist/blacklist field filter model + matching helpers
internal/modbridge/       synthetic via-module edges when Modules group is hidden
  extras.go               command-list loading, execution/timeouts, format detection, manifest build
  extras_test.go          file/dir loading, format detection, execution/errors/timeout, manifest validation

internal/pager/           output pager selection and execution
  pager.go                --pager resolution (glow/less/$PAGER/more/custom), stdin piping, direct fallback
  pager_test.go           auto/explicit/never/always selection, fallback, explicit pager execution

internal/tui/             Bubble Tea terminal UI
  model.go                model, update, view, list/search/chooser/sys/focus modes, priority flip
  history.go              searchable git commit picker, commit loading, refresh from git
  extras.go               extra command data viewer (list/content, text/md/json/yaml/toml)
  diff.go                 scrollable commit diff viewer and history diff-pick flow
  mouse.go                mouse geometry, tab/list/chooser/sys/history/extras/diff clicks, wheel scrolling
  settings.go             persistent TUI preferences (tab/aliases/flow/priority)
  tui.go                  public Run(opts) wrapper
  linked_test.go          Linked/Isolate/list tests
  help_scroll_test.go     help scrolling and search arrow navigation tests
  isolation_test.go       all isolation stops, Linked additive, Esc order, flow lens, flipped deps
  subsystem_test.go       live driver-priority toggle, subsystem tree/zoom/alias/intersection tests

internal/web/             local browser UI (loopback HTTP server + embedded SPA)
  web.go                  options, random password, sessions/login/logout, auth middleware, Host/CSP checks, API + export handlers, browser launch, Run
  assets/index.html       single-page app shell (toolbar, chips, canvas, inspector, report modal)
  assets/login.html       password form (html/template)
  assets/app.css          dark theme, layout, inspector, modal and login styling
  assets/app.js           graph indexing, client layout, canvas map, search, chips, flow lens, Linked/isolation, inspector, report/export, keyboard shortcuts
  web_test.go             password generation, login/session/logout, API/export, security headers, Host validation, --no-aliases, random/fixed port binding, browser env

internal/gui/             native desktop UI
  gui.go                  public Options / Run
  backend.go              live/git input loading + backend selection + snapshot runner
  ui.go                   UI state, events, selectors, spacing, search, actions
  history.go              git snapshot history overlay, filtering, base/diff controls, commit loading
  diff.go                 snapshot diff overlay, overview/content panes, scrolling, diff picker actions
  extras.go               extra command data viewer overlay, format rendering (text/markdown/json/yaml/toml)
  settings.go             persistent GUI preferences (groups/flow/spacing/priority/window size/reset)
  subsystem.go            GUI wrappers + subsystem zoom filter/state/menu overlay (shared tree in internal/subsystem)
  render.go               frame composition: canvas, toolbar, inspector, footer, help
  theme.go                palette, group colours, kind codes/titles
  fonts.go                embedded DejaVu loading, measuring/wrapping, software canvas
  wayland.go              pure-Go Wayland client, shm buffers, cursor, pointer/keyboard
  x11.go                  pure-Go X11 window/image/input backend via xgb
  xkb.go                  XKB keymap text parser for Wayland layouts
  assets/fonts/           DejaVu TTFs + DEJAVU-LICENSE.txt
  *_test.go               isolate/linked, spacing and wheel tests

packaging/                Linux packaging metadata and build scripts
  linux/wire.desktop      desktop entry (Exec=wire gui)
  linux/copyright         Debian copyright file
  icons/wire.png|svg      application icon
  man/wire.1              wire(1) manual page (installed gzip-compressed in packages)
  rpm/wire.spec           RPM spec (version/release/build arch passed via rpmbuild --define)
  build-deb.sh            .deb builder (dpkg-deb, root-owned staging)
  build-rpm.sh            .rpm builder (rpmbuild)
  build-appimage.sh       AppImage builder (AppDir + appimagetool auto-download)
  smoke-test.sh           package smoke tests (real installs on CI; extraction locally)
  repo/build-package-repo.sh  APT + DNF repository generator (gh-pages site tree)
  systemd/                example wire-snapshot.service + .timer for scheduled git history

.github/workflows/        GitHub Actions pipelines
  ci.yml                  test, vet, static build and CI package artifacts (amd64 + arm64)
  release.yml             tag/manual release build matrix, GitHub Releases and package repositories
  container.yml           multi-arch GHCR image build/push on main, tags and dispatch

docs/                     user, GUI, TUI, development and internals docs
  screenshots/            generated documentation images
Makefile                  build/test/vet/snapshot/export helpers
README.md                 GitHub landing page
```

## Build, run and test

```sh
# Build the static stripped binary
make build
# or
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/wire ./cmd/wire

./bin/wire version
./bin/wire                         # CLI report
./bin/wire gui                     # desktop GUI
./bin/wire tui                     # terminal UI
```

Fast inner loop:

```sh
make fmt                           # gofmt -w cmd internal
make test                          # go test ./...
make vet                           # go vet ./...
make build
```

Run only a package or test while iterating:

```sh
go test ./internal/gui -run 'TestLinked|TestIsolation' -v
go test ./internal/tui -run TestTUICombinedLinkedAndIsolate -v
go test ./internal/layout -count=1
```

To verify the binary is static:

```sh
make static                        # runs `file` and `ldd` on bin/wire
# bin/wire: ELF 64-bit LSB executable, x86-64, statically linked, stripped
# not a dynamic executable
```

To try the CLI on a safe subset without spawning helpers:

```sh
./bin/wire --no-commands --root / --sections storage,filesystems
```

## Make targets

| Target | What it does |
|---|---|
| `make` / `make all` / `make build` | `CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/wire ./cmd/wire` |
| `make static` | Build, then print `file` and `ldd` output for the binary |
| `make test` | `go test ./...` |
| `make vet` | `go vet ./...` |
| `make run` | Build and run the CLI report |
| `make run-tui` | Build and start `wire tui` |
| `make run-gui` | Build and start `wire gui` |
| `make snapshot` | Build and write `docs/screenshots/gui-overview.png` (1440×900) |
| `make snapshots` | Build and regenerate all GUI documentation screenshots |
| `make export` | Build and run `wire export wire-export` |
| `make fmt` | `gofmt -w cmd internal` |
| `make clean` | Remove `bin/` and `wire-export/` |

## Testing

The suite is pure Go and requires no display server, root privileges, audio
server or network access. The `gitstore`, GUI/TUI history tests use the local
`git` executable and skip those cases when it is unavailable:

```sh
go test ./...
go vet ./...
```

What is covered:

| Package / file | Focus |
|---|---|
| `internal/collect/collect_test.go`, `extra_test.go` | Graph construction, node/edge invariants, bcachefs/btrfs/LVM/mounts, module links, deterministic ordering, warnings, helper-disabled collection |
| `internal/collect/boot_test.go` | dmidecode output parsing, chassis type names, `efibootmgr -v` parsing, GRUB menu parsing, kernel release extraction, root/sudo-limited Boot collector fallback with an alternate root |
| `internal/collect/modules_test.go` | Default physical hardware → driver module → logical node chain (PCI → mod → ALSA, USB → usb_storage → sd_mod → disk), `--flip-module-chain` reversed chain, `ReverseEdges` and `RemoveEdge` index rebuilds |
| `internal/collect/extra_test.go` (NVMe/dev aliases) | NVMe controller → namespace disk/generic sysfs symlink resolution, edge kind/labels and controller attrs; `/dev/char`/`block` index alias categories |
| `internal/collect/systemd_test.go` | Unit-file parsing, dependency edges (Requires/Wants/BindsTo/WantedBy/wants dirs), mount-unit links, status/attrs and systemctl/parser helpers; `systemd_types_test.go` covers all unit types (socket/timer/path/target/mount/automount/swap/slice/scope/device), repeated directives, trigger edges, fake `systemctl show` runtime properties and multi-value parser |
| `internal/collect/processes_test.go` | Rooted `/proc` process tree parsing (status/comm/cmdline/cgroup), user lookup, state/cgroup helpers, process-tree edges and service -> root-process links via cgroup/ControlGroup/MainPID with `process_count` |
| `internal/collect/filesystems_usage_test.go`, `internal/render/usage_test.go` | `statfs` mount disk/inode usage attrs, mounted-fs subtitle/attrs integration and text mounts usage columns |
| `internal/collect/fds_test.go` | Rooted `/proc/<pid>/fd` open-file collection, sizes/types, deleted markers, mountpoint/filesystem/device attrs and process/mount/fs/device edges |
| `internal/collect/packages_test.go`, `internal/render/packages_test.go`, `internal/packages/packages_test.go`, `internal/gui/package_test.go`, `internal/tui/package_test.go` | OS package parsers (dpkg/opkg control stanzas, apk installed DB, pacman desc/files, rpm query, snap list/yaml, desktop Exec AppImage metadata), rooted dpkg/apk/pacman/snap/AppImage and language-package (pip/cargo/npm/gem/composer) collection attrs/status/size/IDs, contents/dependency/provides/base-snap/language dependency edges, AppImage dedupe, hosting-mount resolution and clickable package contents/dependency inspector rows in GUI/TUI/Web + text section rendering |
| `internal/modbridge/modbridge_test.go`, `internal/gui/modbridge_test.go` | Hidden-module bridge path building/activation, GUI display edges and inspector upstream hardware fallback when Modules is off; Web bridge asset wiring test |
| `internal/tui/firstuse_test.go`, `internal/gui/firstuse_test.go`, Web asset test | Missing-settings first-use detection, reset behavior, TUI/GUI first-use help overlays and Web first-use modal wiring |
| `internal/filter/filter_test.go` | Whitelist/blacklist matching, case-insensitive values, missing-field semantics, add/dedupe/remove/toggle/signature helpers |
| `internal/tui/filters_test.go`, `internal/gui/filters_test.go` | Right-click attr/list filter menus, whitelist/blacklist visibility effects, filter editor keyboard/click toggle, remove, clear and header/close buttons |
| `internal/web/views_test.go` (`TestWebFilterAssets`) | Web filter button/modal/menu assets and JS/CSS wiring |
| `internal/refs/refs_test.go` | Attribute reference resolution (ppid/systemd_unit/device/mount/FD mountpoint-device-filesystem, socket listen/path, module/target/ids, non-reference and ambiguous values) |
| `internal/viewlimit/viewlimit_test.go`, `internal/gui/limit_test.go`, `internal/tui/limit_test.go`, `internal/web/views_test.go` (limit assets) | Dynamic 120-object budget: unlimited/small views, fair group allocation, priority/selected retention, GUI/TUI expander controls (`n`/`N`, banner/list title), hidden selection jump, Web banner/key wiring |
| `internal/fds/fds_test.go` | FD aggregation for process/service/container traversal and summary formatting |
| `internal/collect/sockets_test.go` | Rooted `/proc/net/{tcp,tcp6,udp,raw,unix,netlink,packet}` parsing, address/state helpers, `/proc/<pid>/fd` socket-owner edges, systemd `.socket` unit matching and process attributes |
| `internal/collect/virtualization_test.go` | Fake-helper libvirt `virsh` XML/state parsing, VM process/disk/netdev links, Docker/Podman/Incus/LXD/LXC JSON/table container parsing, cgroup process roots, runtime network links, `--no-commands` skipping and parser helpers |
| `internal/gitstore/gitstore_test.go` | Encode/round-trip of manifest + subsystem JSON, cross-group edge ownership, git commit history and revision loading, worktree cleanliness, preservation of unrelated files, bare repos, staged-change rejection, invalid/non-WIRE commits; `extras_test.go` covers extras commit/load/removal; `exclude_test.go` covers `--git-exclude` aliases/errors, filtering/dropped edges, manifest excluded list, stale file removal and re-inclusion; `config_test.go` covers volatile defaults, include/exclude/defaults semantics, `git_dir`/`git_branch`/`extra_commands` fields, global config path and repo worktree/HEAD config loading; `branch_test.go` covers explicit branch commits/creation/checkout (non-bare/bare), HOSTNAME FQDN resolution, invalid branch rejection, branch switching and ListBranches |
| `internal/diff/diff_test.go` | Node/edge added/removed/changed detection, attribute and multi-line fields, edge kind changes, rank ignored, group counts, nil/identical graphs |
| `internal/extras/extras_test.go` | Command-list file/directory parsing, format detection (JSON/Markdown/YAML/TOML/text), command-name ID sanitising/uniqueness, trailing `##name##` filename overrides with marker stripping/sanitising/collision suffixing, shell execution/errors/timeouts/process-group kill, manifest build/validation |
| `internal/logs/logs_test.go` | Service/socket target detection, syslog term derivation, fake journalctl output/args, syslog relevance filtering/headers/missing files |
| `internal/tui/refs_test.go`, `internal/gui/refs_test.go` | Clickable attribute references in TUI detail pane and GUI inspector (systemd unit parent PID/unit and FD mountpoint/device/filesystem click-through, tooltips) |
| `internal/tui/fds_test.go`, `internal/gui/fds_test.go`, `internal/web/fds_test.go` | Clickable open-FD sections/details in TUI detail pane, GUI inspector and Web assets/group metadata |
| `internal/tui/logs_test.go`, `internal/gui/logs_test.go`, `internal/web/logs_test.go` | J/S pager flows, scrolling/close/switch source, non-unit rejection, GUI modal hit/keys, web `/api/logs` success/auth/validation and asset wiring |
| `internal/pager/pager_test.go` | Pager mode resolution (auto/TTY/PAGER/glow/less/more/always/never/custom), Markdown glow preference, direct fallback and explicit pager piping |
| `internal/render/diff_test.go` | Diff text sections/multi-line values/colors, JSON schema, DOT/Mermaid classes/context and edge styles |
| `cmd/wire/cmd_diff_test.go` | `wire diff` JSON/text/DOT/Mermaid end-to-end with a temp history repo, ranges, and error exit codes |
| `cmd/wire/cmd_compare_test.go`, `internal/gui/compare_test.go`, `internal/tui/compare_test.go` | `--compare` validation, GUI/TUI branch picker filtering/base selection/two-branch diff overlay, branch labels/status and highlighted added/removed/changed snapshot differences |
| `cmd/wire/cmd_exclude_test.go`, `cmd/wire/cmd_config_test.go` | `--git-exclude` via `wire --format git` and `wire export --formats git`, default volatile exclusions, global/repo config precedence and preservation, `git_dir` default/override with `~` expansion, `git_branch`/`--git-branch`/HOSTNAME and invalid branch errors, config `extra_commands` global/repo/CLI precedence and empty override, invalid/non-git usage errors |
| `cmd/wire/cmd_pager_test.go` | `--pager` with `--output` bypass, `--format git` rejection, `--pager=false` acceptance |
| `cmd/wire/cmd_web_test.go` | `--web[=PORT]` optional port parsing, usage text, incompatible-flag errors, `wire web` validation and missing Git repo errors |
| `internal/web/web_test.go` | Random password format/uniqueness, password normalisation, login/session/logout and cookie flags, auth-protected `/api/*`, graph/meta/report/export responses, CSP/security headers, Host-header rejection, `--no-aliases`, random and fixed port binding, `WIRE_NO_BROWSER`/`BROWSER` handling |
| `internal/model/subgraph_test.go` | Subgraph copies visible nodes/attrs/edges, nil allow copies all, original graph untouched |
| `internal/layout/layout_test.go` | Rank assignment (cycles, aliases), filtered layout, alias target-visibility pruning (storage+aliases vs aliases-only vs allow-map), spacing gap changes, adaptive per-tier spacing (crowded tiers expand, sparse tiers stay compact, cap/monotonicity, base multiplier), empty graph |
| `internal/subsystem/subsystem_test.go` | Shared `/sys` tree counts, ID/path/parent lookup, ExpandAll/VisibleRows collapse, SetFor and FirstMatching |
| `internal/render/render_test.go` | Text/JSON/DOT/Mermaid output, escaping, aliases, empty/edge cases |
| `internal/gui/isolate_test.go` | Isolation slider stops (Related/Direct/Dependencies/Only), mount-dependency example (no parent mount/submount/alias), Linked additive closure, slider hit/drag and pill exit, flow-lens recomputation |
| `internal/gui/alias_test.go` | Alias target-visibility pruning with Hardware off/on and clicking visible char/block aliases selects the correct alias |
| `internal/gui/spacing_test.go` | Default `1.60×`, range clamp, snapping, selected-node anchoring, slider hit mapping, adaptive dense-tier tooltip/status reporting |
| `internal/gui/wheel_test.go` | Wayland vertical/horizontal wheel normalisation; canvas vertical scroll, Shift horizontal scroll, Ctrl+wheel zoom, inspector scroll, chooser highlight directions |
| `internal/gui/tooltip_test.go` | Every hit region exposes a tooltip, node/control tooltip content, slider-drag/help-overlay suppression, mouse-leave hiding |
| `internal/gui/deselect_test.go` | Clicking the selected card/breadcrumb again deselects it, reselect/select-other, deselection with Isolation (turns off), Linked/subsystem zoom retained |
| `internal/gui/search_test.go` | Search results dropdown: multi-match rows/tooltips, keyboard ↑↓/Home/End/PgUp/PgDn/Enter, click selection, single/no-match/no-dropdown, reopen with Enter, wheel scrolling and Esc clear |
| `internal/gui/settings_test.go` | Settings path under XDG_CONFIG_HOME, missing/malformed ignore, sanitisation, initial group/flow/spacing/priority/window-size application and CLI size overrides, save on Close round-trip, snapshot/no-save and `--reset-settings` behavior |
| `internal/gui/context_test.go` | Right-click menu open/close, backdrop/Esc, all menu actions (select/deselect, isolate stop, center), tooltips on backdrop/card/rows |
| `internal/gui/export_test.go` | Export visible view writes `wire-view.*` subset JSON/text/DOT/Mermaid; full export still `wire.*` full graph |
| `internal/gui/history_test.go` | Git history picker opens on startup without explicit commit, filters/types/Enter/History button/h/Esc/backspace/ctrl+u, commit loading and explicit-commit direct load |
| `internal/gui/extras_test.go` | Extra data viewer header/button/x, command selection, format rendering (JSON/Markdown/YAML/TOML/text), t cycle, scrolling/End/Home, error/stderr content, extras loaded/cleared across git commits |
| `internal/gui/diff_test.go` | GUI diff picker D/Ctrl+B/Ctrl+D/Enter, Set base/Diff buttons, diff overlay content builder, scrolling/End/Home/wheel, Esc/h/backdrop close and snapshot preservation |
| `internal/tui/extras_test.go` | TUI extras loading from git, format lines (JSON/Markdown/YAML/TOML/text/error), x viewer navigation/t cycle/PgDown/End/Home/Esc, extras cleared/restored across commits |
| `internal/tui/diff_test.go` | TUI diff viewer summary/content sections, PgUp/PgDn/Home/End/mouse scroll, Esc close, D diff-pick and picker Ctrl+B/Ctrl+D flows |
| `internal/gui/render_cache_test.go` | Static canvas cache (edges + neutral cards) reused across hover/selection and invalidated by pan/layout change |
| `internal/gui/module_priority_test.go` | Toolbar module priority button and `m` key flip module edges live, restore them, tooltips and `Options.FlipModuleChain` initialization; Dependencies isolation keeps modules/hardware in both priority modes (live flip and startup flag) |
| `internal/gui/subsystem_test.go` | `/sys`-modeled tree counts/coverage, subsystem filter and isolation intersection, pill exit, SYS button, tree expand/collapse/cursor and Enter/Esc navigation |
| `internal/tui/linked_test.go` | TUI Linked focused list, Direct isolate list, combined precedence, independent toggle behaviour, selectors restored |
| `internal/tui/isolation_test.go` | TUI Related/Direct/Dependencies/Only stops, `i` toggle + `I` cycle, Linked additive closure, flow-lens behaviour, last-stop restore, Esc order, subsystem intersection, flattened dependencies in flipped mode |
| `internal/tui/alias_test.go` | TUI alias visibility per tab (Storage/HW/All/Aliases), hidden-target pruning and standalone Aliases index |
| `internal/tui/subsystem_test.go` | TUI `m` live driver-priority flip/restore/chip, `s` subsystem tree navigation, zoom filtering/alias suspension, Linked intersection, Esc clear order and view restoration |
| `internal/tui/mouse_test.go` | TUI mouse geometry: tab clicks (and guards), list row click/wheel selection, detail wheel, chooser click/wheel, subsystem tree zoom/twisty/wheel, help click close |
| `internal/tui/settings_test.go` | TUI settings path/load/sanitise, `applyTUISettings`, `--no-settings`/`--reset-settings`, model preference application, persist round-trip, invalid tab/flow ignored |
| `internal/tui/export_test.go` | TUI visible-view export writes `wire-view.*` subset with no leaked edges; full export uses `wire.*` |
| `internal/tui/history_test.go` | TUI git input loading (latest/explicit/invalid), searchable commit picker typing/Enter/load/`h` reopen/Esc and Backspace/Ctrl+U filtering |
| `internal/tui/help_scroll_test.go` | Help scrolling/range footer/close and search arrow/Enter/Pg navigation through filtered results |
| `internal/tui/services_tab_test.go` | Services tab digit mapping (0 stays Boot), Tab cycling, Services list filter and tab-bar click geometry |

When fixing a bug, add a focused regression test next to the affected package.
For GUI behaviour, prefer driving `UI` through `NewUI`/`HandleEvent`/state
helpers rather than needing a compositor. For snapshot visual checks, use the
`gui --snapshot` environment variables described below.

`go test -count=1 ./...` avoids cached results when validating a change.

## Coding conventions

- **Go style:** run `gofmt`; keep comments focused on *why* and invariants.
  Exported identifiers in `internal/` packages do not need doc comments for
  lint, but existing exported APIs are documented.
- **No cgo:** all production builds use `CGO_ENABLED=0`. Do not introduce
  libraries that require C or external runtime libraries.
- **One graph, many views:** collectors only build `model.Graph`; front-ends and
  renderers consume it. Avoid reaching back into sysfs from a front-end.
- **Determinism:** sort map keys and directory/iterator results before adding
  nodes, edges or output lines. Stable IDs, ordering and edge de-duplication
  matter for tests, screenshots and JSON diffs.
- **Stable IDs:** IDs are user-visible query keys and JSON identifiers. Prefer
  domain prefixes and natural kernel/udev names (`blk:sda`, `pci:0000:00:1f.3`,
  `alias:dev/disk/by-id/...`). Adding information to an existing ID is better
  than renaming it.
- **Warnings, not failures:** collection is best-effort. Use `g.Warn(...)` for
  missing permissions/tools instead of aborting; de-duplicate warnings
  automatically via `Warn`.
- **Graceful command use:** optional helper commands must go through
  `runCmd`/`haveCmd`, respect `DisableCommands`, `CommandTimeout` and the
  live-root restriction, and never be required for core collection.
- **Edge classes:** use `model.ClassData` for physical/logical/capability flow
  and `model.ClassInfo` for naming/alias/reference flow. The flow lenses depend
  on this split.
- **Module direction:** by default driver modules sit **between** physical
  hardware and logical device nodes: `hardware → module → logical node` (e.g.
  PCI → `snd_hda_intel` → ALSA, USB → `usb_storage` → `sd_mod` → disk).
  Physical bus nodes (`pci`, `usb`, `platform`) point at driver modules;
  modules point at logical nodes/filesystems. `linkModules` rewires direct
  `hardware` / `usb-controller` edges through the module chain and removes the
  shortcut. `Options.FlipModuleChain` (`--flip-module-chain`, wired through
  CLI/GUI/TUI options) reverses all `module-provides` edges with
  `Graph.ReverseEdges("module-provides")` so the chain is logical → driver →
  hardware. Test both directions when changing module linking.
- **Front-end state:** keep mode combinations independent (see Linked/Isolate);
  update README, GUI/TUI guides, help overlays and snapshot handling together
  whenever behaviour changes.
- **No secrets or host-specific assumptions:** code must work on any Linux
  system, with or without systemd, containers, PulseAudio, PipeWire, OVS, etc.

## Extending collectors

A collector is a method on `*collector` in `internal/collect` invoked from
`collector.run()` in `util.go`:

```go
func (c *collector) run() {
    ...
    c.collectModules()
    c.collectHardware()
    c.collectBlock()
    c.collectFilesystems()
    c.collectDMI()
    c.collectBoot()
    c.collectNetwork()
    c.collectTTY()
    c.collectAudio()
    c.collectSystemd()
    c.collectProcesses()
    c.collectDevAndSysfs()
    c.linkNVMeNamespaces()
    c.linkModules()
    c.finalize()
}
```

Add a new subsystem by following these steps:

1. **Create `internal/collect/foo.go`** with `func (c *collector) collectFoo()`.
2. **Register the call in `run()`** at the right point in the dependency order:
   - before `collectHardware` if you create hardware nodes other collectors
     attach to;
   - after `collectHardware`/`collectBlock` if you enrich existing objects;
   - before `linkModules` if devices/filesystems should gain module edges;
   - after `collectSystemd` for consumers of systemd unit nodes (for example
     `collectProcesses` links service/scope units to `/proc` processes).
3. **Use root-aware helpers:** `c.p(rel)`, `c.read(rel)`, `c.readRaw`,
   `c.readLines`, `c.readKV`, `c.exists`, `c.isDir`, `c.readlink`, `c.real`,
   `c.sysReal`, `c.glob`, `c.entries`, `c.dirs`. Relative paths are resolved
   under `Options.Root`; never hard-code `/proc` or `/sys`.
4. **Record provenance:** call `c.g.Source("/sys/...")` for each data source you
   consult.
5. **Add nodes with stable IDs and kinds:** `c.g.AddNode(&model.Node{...})`
   merges fields/attrs when the ID already exists, which is how later
   collectors enrich earlier nodes. Set `Kind`, `Group` (or let
   `GroupForKind` default it), display `Label`/`Title`/`Subtitle`/`Status` and
   `Attrs`.
6. **Attach to existing infrastructure where possible:**
   - `c.attachHardware(nodeID, deviceRel, label)` for a sysfs device symlink;
   - `c.driverFromPath`, `c.moduleForDriver` and the `nodeModules`/`linkModules`
     rules for driver modules (hardware → module → logical node);
   - `c.addAliasNode` / `c.addDevAlias` for naming info nodes;
   - `c.addNetAddressesAndAliases`, `c.linkBluetoothAudioDevice`, etc. for
     subsystem-specific enrichment.
7. **Add edges with `AddEdge(from, to, label, class, kind)`** where direction is
   upstream → downstream. Edges are ignored if either endpoint does not exist
   yet, so create endpoints first or add edges in a later pass.
8. **Handle optional commands carefully:** only for the live root, via
   `runCmd`/`haveCmd`; record a warning when an optional helper is available but
   fails in a way that hides data.
9. **Keep iteration deterministic:** collect maps into sorted slices before
   adding nodes/edges.
10. **Test it:** add cases in `internal/collect/*_test.go` (synthetic graph or
    fixture root if practical) and verify `go test ./...` and
    `go vet ./...`. Update [User guide → What is scanned](user-guide.md#what-is-scanned)
    and [Internals → Collectors](internals.md#collectors).

## Adding a node kind or group

Node kinds are strings; groups are constants in `internal/model/model.go`.

1. **`internal/model/model.go`** — add the kind to `GroupForKind`; for a new
   group, add a constant, entry in `GroupOrder`/`GroupTitles`, update
   `GroupForKind`, and handle it in `layout` filtering if it is special (only
   `naming` aliases are special today).
2. **`internal/render/text.go`** — add a glyph in `KindGlyph`, a colour in
   `GroupColor` (for a new group), a sample kind in `groupSampleKind`, and
   include it in the appropriate text section if it needs a dedicated tree.
3. **`internal/render/dot.go` / `mermaid.go`** — group colour comes from
   `GroupColor`; node kind usually needs no special casing unless you want a
   distinct shape/style (alias nodes are dashed).
4. **`internal/gui/theme.go`** — add a short kind code/title in `kindCode` /
   `kindTitle` (fallback rendering exists for unknown kinds).
5. **`internal/gui/render.go`** — inspector kind tile and node card subtitle use
   `KindGlyph`/kind titles; check icons/labels fit.
6. **`internal/tui/model.go`** — add an ordering entry in `tuiKindOrder` if the
   default position is wrong; the list uses glyphs from `render.KindGlyph`.
7. **`internal/render/dot.go`, `text.go` aliases** — alias styling is keyed on
   `kind == "alias"`.
8. **Docs and tests** — update the group/kind tables in
   [User guide](user-guide.md#groups) and [README](../README.md), and add
   node/edge expectations where relevant.

## Extending renderers and output formats

- Renderer entry points:
  - `render.Text(g, render.TextOptions)` — UTF-8 report
  - `render.Detail(g, n, color)` — `wire info` text output
  - `render.JSON(g)` — JSON snapshot
  - `render.DOT(g)`, `render.Mermaid(g)`
- CLI format aliases and dispatch live in `cmd/wire/main.go`:
  `normalizeFormat`, `renderFormat`, `cmdReport` flags, and `cmdExport`'s
  extension/order maps.
- To add a format:
  1. add the renderer function in `internal/render/`;
  2. extend `normalizeFormat`, `renderFormat`, and export extension/order maps;
  3. update usage text in `cmd/wire/main.go` and `README.md`/docs;
  4. add tests covering empty and non-empty graphs, escaping and stable output;
  5. decide whether `wire info --format` should support it (currently only
     `text` and `json`).
- JSON is a public schema: bump `model.FormatVersion` for breaking changes and
  update the user guide and tests. Adding optional fields is non-breaking.
- Keep node/edge ordering in output deterministic (the model is sorted during
  `Finalize`).

## Working on the GUI

Files:

| File | Responsibility |
|---|---|
| `gui.go` | Public `Options` and `Run` |
| `backend.go` | Collection, backend selection, snapshot mode, `WIRE_DEBUG` logging |
| `ui.go` | UI state, layout invalidation, selectors, spacing, input/event handling, actions |
| `render.go` | Composes each frame and registers hit regions; draws header/toolbar/canvas/inspector/footer/help/chooser |
| `theme.go` | Palette, group colours, kind labels |
| `fonts.go` | Embedded fonts, text measuring/wrapping, software raster primitives (`canvas`) |
| `wayland.go` | Wayland wire protocol, shm buffers, xdg-shell, pointer/keyboard, cursors |
| `x11.go` | Pure-Go X11 via `xgb` |
| `xkb.go` | XKB keymap parsing |

Key concepts before changing UI behaviour:

- **Logical coordinates:** `UI.width/height` are logical pixels. `u.view` maps
  layout coordinates to screen coordinates (`toScreen`, `nodeRect`). Rendering
  uses `canvas.scale` for HiDPI; snapshot `WIRE_SNAPSHOT_SCALE=2` sets scale 2.
- **Layout invalidation:** `u.layoutKey()` determines when the layout must be
  recomputed. It includes enabled groups, spacing, and — when isolation or
  Linked is active — the isolation stop, selection, Linked state and flow lens.
  Update the key whenever a new input changes the visible set or spacing, or
  the canvas will display a stale layout.
- **Layout branches** in `rebuildLayout`:
  - normal: enabled non-alias groups + `includeAliases`;
  - isolation (`u.isolation > isolationOff`): `groups=nil`,
    `includeAliases=true`, `allow=effectiveIsolationSet(u.isolation)`; the
    base set comes from `isolationBaseSet` (closure / direct / dependency /
    only) and Linked unions in the closure;
  - Linked only: allow enabled-group nodes (plus aliases if the chip is on)
    **union** `relevantSet()`.
- **Hit regions:** every frame rebuilt via `Render()` calls `addHit` in paint
  order; `hitAt` walks them in reverse (topmost wins). Actions are dispatched in
  `runAction`. If you add a control, register a hit region during rendering and
  handle its action. `addHit` optionally takes a `tooltip` (custom text wins);
  otherwise `defaultTooltip` derives one from the action/state, so every hit
  region has a tooltip. See `internal/gui/tooltip_test.go`.
- **Events:** both backends deliver `Event` values (`EvMotion`, `EvDown`,
  `EvUp`, `EvWheel`, `EvKey`, `EvResize`, `EvClose`, `EvEnter`, `EvLeave`) to
  `HandleEvent`. Wheel `Delta` is positive for wheel-up / away from the user;
  negative is wheel-down. Wayland normalises its inverted vertical axis in
  `waylandWheelStep`; X11 button 4/5 maps to the same convention.
- **Keyboard names:** canonical lowercase names (`escape`, `return`, `up`,
  `down`, `left`, `right`, `home`, `end`, `backspace`, `ctrl+c`, `ctrl+q`,
  `ctrl+u`, `shift+tab`, `?`, `/`, printable runes in `Runes`). If adding a
  shortcut, handle it in `handleKey` and update help overlay + docs.
- **Selectors:** Linked and the Isolation slider are independent.
  `u.isolation` holds the stop (`isolationOff`..`isolationOnly`), while
  `u.isolationLast` remembers the last non-Off stop for the `i` key. Linked is
  additive to every stop. `isolationBaseSet` / `effectiveIsolationSet` /
  `isolationCountFor` centralise scope logic; `dependencySet` walks upstream
  data edges and skips `mount-parent`/`netns` containment. The inspector slider
  is drawn by `isolationSlider` and uses `actIsolation` (drag/click) plus
  `actIsolationPill` on the canvas pill. When adding tests, cover all stops,
  Linked union, flow-lens behaviour, and slider hit/drag. See
  `internal/gui/isolate_test.go`.
- **Selection:** `selectNode` sets `noSelection=false`; clicking an already
  selected card/breadcrumb calls `deselectNode`, which sets `noSelection=true`,
  clears `selected`, turns isolation off if needed, rebuilds without
  auto-selecting and updates the hover/tooltip. `rebuildLayout` only auto-selects
  the first visible node when `!noSelection`; `selectNode`, search jumps,
  history and explicit `selectFirstVisible` clear the flag. Tooltips switch the
  click hint on selected nodes/breadcrumbs to "Click again to deselect."
- **Driver priority:** `u.flipModules` mirrors `Options.FlipModuleChain`.
  `toggleModulePriority` (toolbar `HW→MOD` chip / `m`) calls
  `u.g.ReverseEdges("module-provides")`, `u.g.Finalize()` and
  `layout.AssignRanks(u.g)`, updates `u.opts.FlipModuleChain`, clears `lay` and
  rebuilds. Reload uses `u.flipModules`; exports reflect the live graph. The
  chip label/tooltip switches between `HW→MOD` and `MOD→HW`. TUI `m` performs
  the same graph reversal/rank update in `tuiModel.toggleModulePriority` and
  `refresh` uses `m.flipModules`.
- **Subsystem zoom:** `internal/subsystem` builds the shared `/sys`-modeled
  tree of `Node` predicates (root → `/sys`/`/dev` → bus/class/block/fs/
  firmware/module/char/aliases); GUI `subsystem.go` wraps it and keeps the
  menu/overlay/filter state. TUI `s` renders the same rows in the right pane
  (`mode == "sys"`) and applies `m.subsystemID` as an intersect filter in
  `rebuildList`. `u.subsystem` holds the active ID;
  `subsystemSet()` is intersected in `rebuildLayout` (isolation/Linked) or used
  directly as the allow-set (normal mode, chips suspended). `sysMenuOpen` /
  `sysCursor` / `sysExpanded` / `sysOffset` drive the `drawSysMenu` overlay and
  `handleSysMenuKey`; `actSysOpen/Toggle/Zoom/Close/SubsystemPill` wire the SYS
  button, tree rows/twisties and canvas pill. `zoomToSubsystem` selects a
  first matching node before rebuilding when needed. `WIRE_SNAPSHOT_SUBSYSTEM`
  and `WIRE_SNAPSHOT_OVERLAY=systems` drive snapshot docs/tests.
- **Spacing:** constants in `ui.go` (`spacingMin=0.40`, `spacingMax=2.50`,
  `spacingDefault=1.60`, `spacingStep=0.05`). `setSpacing` anchors the selected
  node's screen position (or fits the isolated scope) and calls
  `rebuildLayout`. The footer geometry is in `footerLayout`. The slider value
  is the base multiplier; `internal/layout` adapts it per tier automatically
  (`densityThreshold=8`, `densityGain=0.18`, `densityCap=2.30`). The resulting
  `Result.AdaptiveScale` / `Result.AdaptiveTiers` are reported by the spacing
  tooltip and by `setSpacing`'s status message.
- **Snapshot mode:** `runSnapshot` in `backend.go` collects, builds `NewUI`,
  applies snapshot env vars in order (groups/flow/spacing, select, legacy
  `WIRE_SNAPSHOT_ISOLATE` → Direct, `WIRE_SNAPSHOT_ISOLATION` stop, Linked,
  overlay incl. `systems`, `WIRE_SNAPSHOT_SUBSYSTEM`, hover) and writes PNG.
  Keep it in sync with new snapshot overrides.
- **Backends:** `run` in `backend.go` tries Wayland when `WAYLAND_DISPLAY` or
  `WAYLAND_SOCKET` is set, then falls back to X11 if `DISPLAY` is set. Both
  backends call `ui.Resize`, `ui.RebuildForBackend`, `ui.Render`, and deliver
  `Event`s. Wayland minimum size is 1120×620; X11 clamps initial sizes.

Testing GUI changes:

- State/logic: add tests in `internal/gui` using `NewUI` with synthetic graphs
  and call `HandleEvent`, `setIsolation`, `toggle*`, `setSpacing`, etc. See
  `isolate_test.go`, `spacing_test.go`, `wheel_test.go`.
- Visual: render snapshots and inspect PNGs, e.g.

```sh
go build -o bin/wire ./cmd/wire
WIRE_SNAPSHOT_GROUPS=storage WIRE_SNAPSHOT_SELECT=blk:sda \
  WIRE_SNAPSHOT_LINKED=1 WIRE_SNAPSHOT_ISOLATE=1 \
  ./bin/wire gui --snapshot /tmp/check.png --width 1440 --height 900
```

- Interactive backends: run `./bin/wire gui --backend x11` under Xorg/Xvfb or
  `--backend wayland` under a compositor; use `WIRE_DEBUG=1` to see global
  negotiation and failures.

## Working on the TUI

Files: `internal/tui/model.go` (Bubble Tea model, update, view, list logic) and
`internal/tui/tui.go` (options/Run). Key structure:

- `tuiModel` holds graph, dimensions, view `tabIndex`, `showAliases`, `flow`,
  `linked`, `isolation` (`tuiIsoOff`..`tuiIsoOnly`), `isolationLast`,
  `flipModules`, `subsystemID`, `query`, `mode` (`normal`, `search`, `choose`,
  `sys`, `help`), selection, `visible` slice, scroll offsets, chooser state,
  subsystem tree cursor/expansion/offset, history and status.
- `rebuildList` computes the visible nodes:
  - computes `subMatch` from `internal/subsystem.Build` for `subsystemID`
    (clearing the zoom if the branch no longer exists);
  - if isolation is active (with a selection): visible =
    `effectiveIsolationSet()` (base stop, unioned with `closureSet()` when
    Linked is on), intersected with `subMatch`;
  - else if Linked is on: `closureSet()` intersected with `subMatch`;
  - else: `nodeAllowed(n, subMatch)` where an active subsystem ignores tab
    group and alias visibility (query still narrows inside the branch).
  It sorts by group, `tuiKindOrder`, label, ID and repairs selection/offsets.
- `closureSet`, `directSet`, `dependencySet`, `isolationBaseSet` and
  `effectiveIsolationSet` mirror the GUI stops (Related closure, Direct,
  Dependencies backing data chain with flipped-module handling, Only) and
  Linked additive behaviour; `isolationScopeCount` and `relevantCount` feed
  the context line and status.
- `Update` also dispatches `tea.MouseMsg` to `handleMouse` (`mouse.go`), which
  mirrors View's pane geometry: tab-bar clicks, list row clicks and wheel
  selection movement, detail wheel scrolling, chooser click/wheel and
  subsystem-tree row/twisty/wheel actions; any click closes help.
- `updateNormal`, `updateSearch`, `updateChoose`, `updateSys` handle keys by
  mode. Focus modes reserve tab/digit/alias/search keys with a status hint;
  `Esc` exits search → isolation → subsystem → Linked. `i` calls
  `toggleIsolate` (Off ↔ last stop), `I` calls `cycleIsolationStop`
  (Related → Direct → Dependencies → Only), `m` calls
  `toggleModulePriority`; `s` opens the tree (`openSysMenu`), `updateSys`
  handles ↑↓/j/k/PgUp/PgDn/Home/End/←→/h/l/Enter/Esc/s, and `zoomToSubsystem`
  applies/clears the branch (picking `subsystem.FirstMatching` when needed).
- `View` lays out header/context lines (flow, aliases, `HW→MOD`/`MOD→HW`, active
  `sys`), two bordered panes of computed sizes and footer/status/trail lines.
  Right pane renders `subsystemLines` in `sys` mode. Long lines are truncated
  with `ansi.Truncate`.
- `export` writes to `wire-export/`; `refresh` re-collects in place using
  `m.flipModules` and preserves subsystem zoom/selection/focus state.

Tests live in `internal/tui/linked_test.go`, `isolation_test.go`,
`subsystem_test.go` and `page_test.go` (they construct a `tuiModel` directly
with a synthetic graph).
For visual checks, run inside tmux at a known size and capture
`tmux capture-pane -p -e` (see below).

## Working on the web UI

`internal/web` embeds a dependency-free single-page app (`assets/index.html`,
`app.css`, `app.js`) with `go:embed`. `web.go` serves it on `127.0.0.1` only:
`--web`/`wire web --port 0` binds a random free port and generates a fresh
16-character password (four groups of four, unambiguous alphabet, 93 bits),
which is printed to the terminal; `BROWSER` can override the browser command
and `WIRE_NO_BROWSER=1` disables auto-launch. The browser logs in via
`POST /login`; successful logins get an in-memory `HttpOnly`, `SameSite=Strict`
session token (12-hour TTL) and logout revokes it. Every app page and
`/api/*` request requires that session; static CSS/JS assets are public and
contain no snapshot data. Responses set a strict CSP, `nosniff`,
`X-Frame-Options: DENY`, `Referrer-Policy: same-origin` and `no-store`;
requests with non-loopback `Host` headers and cross-origin POSTs are rejected.

Server endpoints:

| Endpoint | Purpose |
|---|---|
| `GET /`, `GET /login`, `POST /login`, `POST /logout` | Login flow and embedded app shell |
| `GET /static/app.css`, `GET /static/app.js` | Embedded assets |
| `GET /api/meta` | Version, host/snapshot metadata, group order/titles/colours/counts, kind glyphs, defaults (`no_aliases`, flow, spacing, groups) |
| `GET /api/graph` | Complete graph JSON (same schema as `wire --format json`) |
| `GET /api/report` | Plain text report respecting `--sections`, `--width`, `--no-aliases` |
| `GET /api/export?format=text|json|dot|mermaid` | Attachment download generated from the preloaded graph/report |

`app.js` also builds an **All** toggle chip (enable/disable every group) and a
**Views** modal (`v`) listing All plus every single-group view with counts.
`app.js` builds its own client-side layered layout from each node's `rank`
(barycenter sweeps, adaptive dense-tier spacing, spacing slider) and implements
the same visibility rules as the GUI: group chips with alias-target pruning,
All/Data/Info flow lens, Linked closure, and isolation stops (Related, Direct,
Dependencies with module-provides handling and containment exclusion, Only).
The canvas handles pan/wheel zoom/hover/click/double-click; the DOM inspector
renders attributes and clickable upstream/downstream lists. A first-use guide
modal is shown on first visit (localStorage marker `wire.firstUseSeen`). The header/`v`
**Views** modal lists All + every group with counts and sets single-view group
filters on selection. Right-click attribute rows opens the whitelist/blacklist
filter menu; `Filters`/`F` opens the client-side filter editor; filters are
applied in `computeVisible`. Keep `app.js`
free of third-party dependencies and escape data by using `textContent`
(`el()` helper) rather than interpolating graph strings into HTML.

`go test ./internal/web ./cmd/wire` covers the server, auth, flag paths and asset/view-selector wiring.
`app.js` syntax can be checked with `node --check internal/web/assets/app.js`;
for an end-to-end browser check run `WIRE_NO_BROWSER=1 ./bin/wire --web
--no-commands`, log in with the printed password, and exercise search, chips,
Link/Isolate, the inspector, Report and Export (headless Chromium works via the
DevTools protocol).

## Debugging

- **GUI diagnostics:** `WIRE_DEBUG=1 wire gui` logs collection timing and
  backend/global/scale details to stderr.
- **Snapshot env vars:** see [GUI guide → Snapshot and debug mode](gui-guide.md#snapshot-and-debug-mode).
  They only apply with `gui --snapshot`.
- **No helpers:** `--no-commands` prevents any subprocess; useful for sandboxed
  environments and reproducible runs.
- **Alternate root:** `--root DIR` reads `etc`, `proc`, `sys`, `dev`, `run`
  under `DIR` and disables helper execution (commands require the live root).
- **Inspect JSON:** `wire --format json > /tmp/wire.json` then use `jq`/Python
  to query nodes/edges; `wire info --format json <query>` for one object.
- **TUI capture:**

  ```sh
  tmux new-session -d -s wire-shot -x 150 -y 42 './bin/wire tui'
  sleep 1
  tmux capture-pane -t wire-shot -p -e > /tmp/tui.ansi
  tmux send-keys -t wire-shot q
  ```

- **X11 screenshot/check:**

  ```sh
  ./bin/wire gui --backend x11 --width 1440 --height 900 &
  xdotool search --name 'WIRE'                # find the window
  import -window "$(xdotool search --name 'WIRE' | tail -1)" /tmp/gui.png
  ```

## Documentation screenshots

All documentation images live in `docs/screenshots/` and are referenced from
README, the docs index and the guides.

### GUI screenshots

Use `wire gui --snapshot` with the environment overrides. `make snapshots`
regenerates the set:

```sh
# Overview (default groups, selected root mount)
wire gui --snapshot docs/screenshots/gui-overview.png --width 1440 --height 900

# Linked (Storage chip only, sda selected)
WIRE_SNAPSHOT_GROUPS=storage WIRE_SNAPSHOT_SELECT=blk:sda WIRE_SNAPSHOT_LINKED=1 \
  wire gui --snapshot docs/screenshots/gui-linked.png --width 1440 --height 900

# Isolation slider at Direct (/boot mount)
WIRE_SNAPSHOT_SELECT=mnt:65 WIRE_SNAPSHOT_ISOLATION=direct \
  wire gui --snapshot docs/screenshots/gui-isolate.png --width 1440 --height 900

# Isolation slider at Dependencies (/boot mount)
WIRE_SNAPSHOT_SELECT=mnt:65 WIRE_SNAPSHOT_ISOLATION=deps \
  wire gui --snapshot docs/screenshots/gui-isolate-deps.png --width 1440 --height 900

# Linked + Direct isolation (full closure)
WIRE_SNAPSHOT_SELECT=pci:0000:00:1f.3 WIRE_SNAPSHOT_ISOLATION=direct WIRE_SNAPSHOT_LINKED=1 \
  wire gui --snapshot docs/screenshots/gui-isolate-linked.png --width 1440 --height 900

# Boot & BIOS view (Boot group only, UEFI boot mode selected)
WIRE_SNAPSHOT_GROUPS=boot WIRE_SNAPSHOT_SELECT=boot:mode \
  wire gui --snapshot docs/screenshots/gui-boot.png --width 1440 --height 900

# Tooltip (hover a BIOS card; coordinates are logical window pixels)
WIRE_SNAPSHOT_GROUPS=boot WIRE_SNAPSHOT_SELECT=bios:0 WIRE_SNAPSHOT_HOVER=480,487 \
  wire gui --snapshot docs/screenshots/gui-tooltip.png --width 1440 --height 900

# Subsystem zoom tree overlay and /sys/class/sound zoom
WIRE_SNAPSHOT_OVERLAY=systems wire gui --snapshot docs/screenshots/gui-subsystem-tree.png --width 1440 --height 900
WIRE_SNAPSHOT_SUBSYSTEM=/sys/class/sound wire gui --snapshot docs/screenshots/gui-subsystem.png --width 1440 --height 900

# Default driver priority: PCI -> snd_hda_intel -> ALSA
WIRE_SNAPSHOT_GROUPS=hardware,audio,modules,storage WIRE_SNAPSHOT_SELECT=alsa:card1 WIRE_SNAPSHOT_ISOLATION=related \
  wire gui --snapshot docs/screenshots/gui-module-chain.png --width 1440 --height 900

# Services + Processes isolated on ssh.service (unit -> process edge)
WIRE_SNAPSHOT_GROUPS=services,processes WIRE_SNAPSHOT_SELECT=unit:ssh.service WIRE_SNAPSHOT_ISOLATION=direct \
  wire gui --snapshot docs/screenshots/gui-processes.png --width 1440 --height 900

# Git commit picker and snapshot diff overlay (demo history repo)
wire --format git --git-dir /tmp/wire-history-demo
sleep 1 && wire --format git --git-dir /tmp/wire-history-demo
WIRE_SNAPSHOT_OVERLAY=history wire gui --git /tmp/wire-history-demo \
  --snapshot docs/screenshots/gui-history.png --width 1440 --height 900
WIRE_SNAPSHOT_OVERLAY=diff WIRE_SNAPSHOT_DIFF_FROM=HEAD~1 WIRE_SNAPSHOT_DIFF_TO=HEAD \
  wire gui --git /tmp/wire-history-demo --snapshot docs/screenshots/gui-diff.png --width 1440 --height 900

# Help overlay
WIRE_SNAPSHOT_OVERLAY=help \
  wire gui --snapshot docs/screenshots/gui-help.png --width 1440 --height 900
```

Notes:

- Use `--width 1440 --height 900` for consistency.
- Node IDs are host-dependent for some objects (`blk:sda`, `blk:dm-3`, mount
  IDs like `mnt:65`, and PCI addresses vary by machine). On a different host,
  pick equivalent objects from `wire --format json` and keep the captions
  accurate. `make snapshots` uses this host's IDs; update the Makefile target if
  your host differs.
- Avoid using a closure that is so large the screenshot becomes unreadable; the
  current Linked+Direct screenshot uses a PCI audio controller with 18 closure
  objects. The Dependencies screenshot uses `/boot` and shows the 13-node chain
  of modules, PCI/USB ports, storage and backing filesystem.
- `WIRE_SNAPSHOT_ISOLATION` accepts `off|related|direct|deps|only` or `0..4`;
  `WIRE_SNAPSHOT_ISOLATE=1` remains a legacy alias for `direct`. Linked is
  additive and can be combined with any isolation stop.
- `WIRE_SNAPSHOT_GROUPS` also accepts `boot` (or `bios`/`firmware`), `svc`,
  `procs`/`pids`/`processes`, `mods` and `aliases`. The Boot group is on by
  default along with Hardware, Storage, Network, TTY, Filesystems and Audio;
  Services, Processes, Modules, Packages and Aliases remain off by default.
- `gui-boot.png` is generated on a non-root host so it shows the `limited` DMI
  status and sudo/root notice. On a root host dmidecode succeeds and the nodes
  show `active` with full fields instead; the Boot table/graph still matches.
- `WIRE_SNAPSHOT_HOVER=x,y` moves the pointer to logical coordinates and
  redraws so the tooltip under that point is included; it is applied last.
- `WIRE_SNAPSHOT_OVERLAY=systems` opens the subsystem tree and
  `WIRE_SNAPSHOT_SUBSYSTEM=/sys/class/sound` applies a zoom (path or subsystem
  ID). `--flip-module-chain` at startup sets the flipped driver priority; the
  flipped toolbar label is `MOD→HW`.
- Snapshot environment variables only apply with `--snapshot`.

### CLI, TUI and format images

Terminal images are rendered from real captured output, wrapped in a simple
window frame:

```sh
# CLI report with ANSI colour
wire --format text --color always --width 120 > /tmp/report.ansi
# first 42 lines show header + storage flow
sed -n '1,42p' /tmp/report.ansi

# TUI at 150x42
tmux new-session -d -s wire-shot -x 150 -y 42 './bin/wire tui'
sleep 1
tmux capture-pane -t wire-shot -p -e > /tmp/tui.ansi
tmux send-keys -t wire-shot q
```

Convert the SGR sequences to HTML spans and screenshot the HTML with headless
Chromium (`--headless=new --screenshot=... --window-size=W,H`), or use any
ANSI-to-image pipeline. For `outputs-formats.png`, show short real excerpts of
JSON (`wire --format json`), DOT (`wire --format dot`) and Mermaid
(`wire --format mermaid`) in three side-by-side cards.

Keep captions in README/docs aligned with what each image actually shows, and
re-run the image commands after UI changes that alter the toolbar, footer,
selectors, help text or spacing default.

## Dependencies and licenses

Direct dependencies (`go.mod`):

| Module | Used for |
|---|---|
| `github.com/charmbracelet/bubbletea` | TUI event loop / terminal program |
| `github.com/charmbracelet/lipgloss` | TUI styling and layout |
| `github.com/charmbracelet/x/ansi` | ANSI-aware width/truncation in the TUI |
| `github.com/jezek/xgb` | Pure-Go X11 protocol bindings |
| `golang.org/x/image` | TrueType/OpenType font parsing and rasterisation |
| `golang.org/x/sys/unix` | Wayland Unix socket, `memfd_create`, `mmap`, poll |

The GUI uses no external protocol libraries for Wayland: wire encoding,
buffers, xdg-shell, cursor-shape, pointer/keyboard and XKB parsing are
implemented in-repo. Fonts (`DejaVuSans.ttf`, `DejaVuSans-Bold.ttf`,
`DejaVuSansMono.ttf`) are embedded from `internal/gui/assets/fonts` under the
DejaVu Fonts license (`DEJAVU-LICENSE.txt`).

Add new dependencies sparingly, keep `CGO_ENABLED=0`, run `go mod tidy`, and
ensure the static binary and tests still pass.

## Packaging and releases

CI and release packaging run on GitHub-hosted runners (`.github/workflows/`).
The static binary is pure Go (`CGO_ENABLED=0`), so the `.deb`, `.rpm` and
AppImage packages are self-contained.

### Local builds

Requirements: `go`, `dpkg-deb` (Debian/Ubuntu), `rpmbuild` (package `rpm`), and
`curl`/`wget` for the AppImage tool. `appimagetool` is downloaded automatically
from the official `AppImage/appimagetool` continuous release when no
`APPIMAGETOOL` path/command is available; in CI or offline builds you can pass
`APPIMAGETOOL=/path/to/appimagetool`.

```sh
make packages VERSION=1.9.0 GOARCH=amd64
make packages VERSION=1.9.0 GOARCH=arm64   # cross/native; package metadata uses
                                            # arm64/aarch64/armhf mappings
make deb VERSION=1.9.0
make rpm VERSION=1.9.0
make appimage VERSION=1.9.0
make checksums
make smoke-packages VERSION=1.9.0 GOARCH=amd64   # build + smoke-test dist/
make clean-dist
```

`packaging/smoke-test.sh` (also run via `make smoke-packages`) checks
`checksums.txt`, runs the static binary and each packaged `wire version`, and
exercises a real `--no-commands --format mermaid` report from the binary inside
each artifact. It validates the installed/extracted desktop file (with
`desktop-file-validate` when available), icon and docs, and when run as root or
with passwordless `sudo` it actually installs and removes the `.deb` and `.rpm`
and checks the AppImage runtime via `--appimage-extract-and-run`. Without those
privileges it extracts the `.deb`/`.rpm` payloads and tests them in a temporary
directory, so the same script works locally.

`make build` injects `Version` with
`-ldflags "-X wire/internal/model.Version=$(VERSION)"`; the default `VERSION` is
`1.9.0`. Outputs go to `dist/`:

| Target | Output |
|---|---|
| `package-bin` | `wire-linux-$(GOARCH)` |
| `deb` | `wire_<version>_<debarch>.deb` (installs `/usr/bin/wire`, desktop, icon, docs, copyright) |
| `rpm` | `wire-<version>-1.<rpmarch>.rpm` (same payload) |
| `appimage` | `wire-<version>-<appimage arch>.AppImage` (AppRun, desktop, icon, docs) |
| `checksums` | `dist/checksums.txt` (SHA-256 of all `wire*` assets) |
| `packages` | all of the above |
| `smoke-packages` | `packages`, then runs `packaging/smoke-test.sh` against `dist/` |
| `container` | Local `docker build` -> `wire:local` (host architecture; requires Docker) |

Version metadata accepts semantic tags like `v1.2.3` (`1.2.3` after stripping
`v`). Hyphens in prerelease versions are mapped to `~` for Debian/RPM version
fields. Architecture mapping: `amd64→amd64/x86_64/x86_64`,
`arm64→arm64/aarch64/aarch64`, `386→i386/i686/i686`,
`arm→armhf/armv7hl/armhf`.

Package contents:

- `/usr/bin/wire` — static binary
- `/usr/share/man/man1/wire.1.gz` — `wire(1)` manual page from
  `packaging/man/wire.1` (validate with `man -l packaging/man/wire.1` or
  `groff -man -Tutf8`)
- `/usr/share/applications/wire.desktop` — `Exec=wire gui`
- `/usr/share/icons/hicolor/256x256/apps/wire.png` (and scalable SVG in AppImage)
- `/usr/share/doc/wire/README.md`, `DEJAVU-LICENSE.txt`, Debian `copyright`
- `.deb` `postinst` refreshes desktop/icon caches best-effort; no runtime
  `Depends` are required. `smoke-test.sh` checks `gzip -t` and the man page
  content after installing/extracting each package and in the AppDir.

### APT and DNF package repositories

`packaging/repo/build-package-repo.sh INCOMING_DIR SITE_DIR` merges release
`.deb`/`.rpm` files from `INCOMING_DIR` into a package repository tree at
`SITE_DIR`, preserving packages already there (older versions stay available).
It uses `dpkg-scanpackages` + `apt-ftparchive` to create a signed/unsigned APT
repository under `apt/` (flat `stable main` suite, `pool/main/w/wire/`,
per-architecture `Packages`/`Packages.gz`, `Release`) and `createrepo_c` for
RPM repositories under `rpm/x86_64/` and `rpm/aarch64/`. It also writes
`apt/wire.list`, `wire.repo`, `index.html` and `.nojekyll`.

- **Base URL** defaults to `https://<owner>.github.io/<repo>` (derived from
  `GITHUB_REPOSITORY`); set `REPO_BASE_URL` to override, e.g. for a local test.
- **Signing** is optional: set the `GPG_PRIVATE_KEY` Actions secret (armored
  secret key; optionally `GPG_KEY_ID` and `GPG_PASSPHRASE`) to have the script
  sign `Release` as `InRelease`/`Release.gpg`, export
  `apt/wire-archive-keyring.gpg`/`.asc`, and emit a `signed-by=` source line.
  Without the secret, `apt/wire.list` uses `[trusted=yes]`. RPM packages are
  not GPG-signed and `wire.repo` sets `gpgcheck=0`.
- **Local test** (needs `dpkg-dev`, `apt-utils` and `createrepo-c`):

  ```sh
  make deb rpm VERSION=1.9.0 GOARCH=amd64 DIST=/tmp/wire-incoming
  VERSION=1.9.0 GITHUB_REPOSITORY=phedders/WIRE \
    bash packaging/repo/build-package-repo.sh /tmp/wire-incoming /tmp/wire-site
  python3 -m http.server 8099 --directory /tmp/wire-site
  ```

  The repository files then use `https://phedders.github.io/WIRE` unless
  `REPO_BASE_URL=http://127.0.0.1:8099` is set; a local APT source line can
  point at `http://127.0.0.1:8099/apt stable main` and DNF at
  `http://127.0.0.1:8099/rpm/$basearch`.

The `repo` job in `.github/workflows/release.yml` runs after the release job
with `contents: write`, `pages: write` and `id-token: write`. It downloads the
`wire-release-*` artifacts from both architectures, checks out the persistent
`gh-pages` branch into a worktree (creating an orphan branch on first run),
runs `build-package-repo.sh incoming site`, commits/pushes the updated site to
`gh-pages`, then deploys the same tree with `actions/upload-pages-artifact` and
`actions/deploy-pages` to the `github-pages` environment. GitHub Pages for the
repository uses **Settings → Pages → Source: GitHub Actions**; the site is
served at <https://phedders.github.io/WIRE/>. The `gh-pages` branch is the
persistent package store (older `.deb`/`.rpm` files are kept across releases).

### Container image (GHCR)

`Dockerfile` builds a static `wire` binary in a Go 1.26 build stage
(`CGO_ENABLED=0`, `GOOS/GOARCH` from BuildKit target args), gzip-compresses
`packaging/man/wire.1`, then copies the binary, man page, README and DejaVu
license into `debian:bookworm-slim` with `ca-certificates`, `git`, `less`,
`man-db` and system Git `safe.directory=*`. The image entrypoint is
`/usr/bin/wire` with default `help`.

Local build: `make container VERSION=1.9.0` (or
`docker build --build-arg VERSION=1.9.0 -t wire:local .`). Test with
`docker run --rm wire:local version` and
`docker run --rm -v "$PWD/history:/history" wire:local --git /history version`.

`.github/workflows/container.yml` runs on pushes to `main`, `v*` tags and
`workflow_dispatch` with `contents: read`, `packages: write` and a
per-ref concurrency group. It resolves the version (`GITHUB_REF_NAME` without
`v` for tags, otherwise `git describe --tags --always --dirty` with `v`
stripped), sets up QEMU and Buildx, logs in to `ghcr.io` with
`GITHUB_TOKEN`, and uses `docker/metadata-action` + `docker/build-push-action`
to build/push `linux/amd64,linux/arm64` to
`ghcr.io/<owner>/wire`:

- `main`: `main`, `edge`, `latest`, `sha-<short>`;
- `v<version>` tag: `<version>`, `<major>.<minor>`, `<major>`,
  `latest` (non-prerelease; prereleases only get `<version>`), `sha-<short>`;
- build args: `VERSION`, `REVISION` (`github.sha`), `CREATED` (metadata
  timestamp); OCI labels from metadata-action plus title/description.

GHCR packages created from a public repository may need their visibility set to
public once under **Packages → wire → Package settings**; the package is linked
to the repository via `org.opencontainers.image.source`.

### GitHub Actions release flow

- **`ci.yml`** runs on pushes to `main` and pull requests: `gofmt` check,
  `go test -count=1 ./...`, `go vet ./...`, static build, and amd64 + arm64
  package builds smoke-tested with `packaging/smoke-test.sh` and uploaded as
  workflow artifacts (14-day retention).
- **`release.yml`** runs on `v*` tags or manual **workflow_dispatch** with an
  optional tag input (defaulting to the selected ref's tag):
  1. test/vet job runs first;
  2. matrix builds on `ubuntu-latest` (amd64) and `ubuntu-24.04-arm` (arm64):
     installs `rpm`, `squashfs-tools`, `desktop-file-utils`, runs
     `make packages VERSION=<tag without v>`, smoke-tests the artifacts
     (including real `.deb`/`.rpm` install-and-remove and AppImage execution),
     verifies `file`/`ldd`/`wire version` and `sha256sum -c checksums.txt`, and
     uploads `dist/*`;
  3. the release job downloads all artifacts and uses the preinstalled `gh` CLI
     with `GITHUB_TOKEN` (`contents: write`) to create or update the GitHub
     Release for the tag and upload every asset with `--clobber`;
  4. the repo job (after `build` and `release`) rebuilds the APT and DNF
     repositories from all downloaded artifacts, pushes the updated site to
     `gh-pages` and deploys it to GitHub Pages.
- Published assets: `wire-linux-amd64/arm64`, `.deb` (amd64/arm64), `.rpm`
  (x86_64/aarch64), `.AppImage` (x86_64/aarch64) and `checksums.txt`.
- Package repositories: <https://phedders.github.io/WIRE/> (`apt/wire.list`,
  `wire.repo`; packages retained on the `gh-pages` branch).

To cut a release:

```sh
go test -count=1 ./... && go vet ./...
git add -A && git commit -m "release: v1.9.0"
git tag -a v1.9.0 -m "WIRE 1.9.0"
git push origin main --tags
```

For a manual run use **Actions → Release packages → Run workflow** and enter
the tag (the workflow creates the GitHub Release if it does not exist).
Before tagging, update the default `var Version` in `internal/model/model.go`
(and docs/screenshots if behaviour or UI changed); release builds inject the
tag version via ldflags. Verify the release page and download the binary/packages
from a clean browser session.
