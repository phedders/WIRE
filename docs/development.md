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
- [Debugging](#debugging)
- [Documentation screenshots](#documentation-screenshots)
- [Dependencies and licenses](#dependencies-and-licenses)
- [Release process](#release-process)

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
- `pw-dump`, `pactl`, `ip`, `ovs-vsctl` — populate optional subsystems on the
  development host.

## Repository layout

```
cmd/wire/                 CLI entry point and subcommands
  main.go                 argument dispatch, report/export/info, help text
  cmd_gui.go              `wire gui` flags -> internal/gui
  cmd_tui.go              `wire tui` flags -> internal/tui

internal/model/           graph model shared by every front-end
  model.go                Node/Edge/Graph, indexing, search, flow helpers, groups

internal/collect/         system discovery (one collector per subsystem)
  util.go                 Options, collector struct, run order, fs/command helpers
  modules.go              /proc/modules, dependencies, module -> device links
  hardware.go             PCI bridges/functions, USB hub chains, platform devices
  block.go                /sys/class/block, udev properties, LVM PV/VG/LV, DM, MD
  filesystems.go          superblocks, bcachefs/btrfs, LUKS, mounts, swaps, fstab
  network.go              rtnetlink + ip fallback + sysfs, addresses, routes, veth, OVS
  tty.go                  serial/virtual consoles, PTYs, users, UART metadata
  audio.go                ALSA, PipeWire, PulseAudio/PipeWire-Pulse, JACK, Bluetooth
  devscan.go              extra /sys/class/* entries, DRM/input/handlers, /dev walk
  ovs.go                  optional `ovs-vsctl show` parsing
  *_test.go               collection tests

internal/layout/layout.go rank assignment and layered filtered layout

internal/render/          output formats
  text.go                 UTF-8 report and single-object detail
  json.go                 JSON snapshot
  dot.go                  Graphviz DOT
  mermaid.go              Mermaid flowchart
  render_test.go          renderer tests

internal/tui/             Bubble Tea terminal UI
  model.go                model, update, view, list/search/chooser/focus modes
  tui.go                  public Run(opts) wrapper
  linked_test.go          Linked/Isolate/list tests

internal/gui/             native desktop UI
  gui.go                  public Options / Run
  backend.go              collection + backend selection + snapshot runner
  ui.go                   UI state, events, selectors, spacing, search, actions
  render.go               frame composition: canvas, toolbar, inspector, footer, help
  theme.go                palette, group colours, kind codes/titles
  fonts.go                embedded DejaVu loading, measuring/wrapping, software canvas
  wayland.go              pure-Go Wayland client, shm buffers, cursor, pointer/keyboard
  x11.go                  pure-Go X11 window/image/input backend via xgb
  xkb.go                  XKB keymap text parser for Wayland layouts
  assets/fonts/           DejaVu TTFs + DEJAVU-LICENSE.txt
  *_test.go               isolate/linked, spacing and wheel tests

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
go test ./internal/gui -run 'TestLinked|TestIsolate' -v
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
server or network access:

```sh
go test ./...
go vet ./...
```

What is covered:

| Package / file | Focus |
|---|---|
| `internal/collect/collect_test.go`, `extra_test.go` | Graph construction, node/edge invariants, bcachefs/btrfs/LVM/mounts, module links, deterministic ordering, warnings, helper-disabled collection |
| `internal/layout/layout_test.go` | Rank assignment (cycles, aliases), filtered layout, spacing gap changes, empty graph |
| `internal/render/render_test.go` | Text/JSON/DOT/Mermaid output, escaping, aliases, empty/edge cases |
| `internal/gui/isolate_test.go` | Isolate direct scope, Linked additive closure, combined Isolate+Linked, toggling in every order, flow-lens recomputation, anchor counts/labels |
| `internal/gui/spacing_test.go` | Default `1.60×`, range clamp, snapping, selected-node anchoring, slider hit mapping |
| `internal/gui/wheel_test.go` | Wayland vertical/horizontal wheel normalisation; pane scroll, zoom, chooser highlight directions |
| `internal/tui/linked_test.go` | TUI Linked focused list, Isolate direct list, combined precedence, independent toggle behaviour, selectors restored |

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
    c.collectNetwork()
    c.collectTTY()
    c.collectAudio()
    c.collectDevAndSysfs()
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
   - before `linkModules` if devices/filesystems should gain module edges.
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
   - `c.driverFromPath`, `c.moduleForDriver`, `c.addModuleEdge` for driver
     modules;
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
  recomputed. It includes enabled groups, spacing, and — when Isolate/Linked is
  active — selection, Linked state and flow lens. Update the key whenever a new
  input changes the visible set or spacing, or the canvas will display a stale
  layout.
- **Layout branches** in `rebuildLayout`:
  - normal: enabled non-alias groups + `includeAliases`;
  - Isolate: `groups=nil`, `includeAliases=true`, `allow=isolateSet()` or
    `relevantSet()` when Linked is also on;
  - Linked only: allow enabled-group nodes (plus aliases if the chip is on)
    **union** `relevantSet()`.
- **Hit regions:** every frame rebuilt via `Render()` calls `addHit` in paint
  order; `hitAt` walks them in reverse (topmost wins). Actions are dispatched in
  `runAction`. If you add a control, register a hit region during rendering and
  handle its action.
- **Events:** both backends deliver `Event` values (`EvMotion`, `EvDown`,
  `EvUp`, `EvWheel`, `EvKey`, `EvResize`, `EvClose`, `EvEnter`, `EvLeave`) to
  `HandleEvent`. Wheel `Delta` is positive for wheel-up / away from the user;
  negative is wheel-down. Wayland normalises its inverted vertical axis in
  `waylandWheelStep`; X11 button 4/5 maps to the same convention.
- **Keyboard names:** canonical lowercase names (`escape`, `return`, `up`,
  `down`, `left`, `right`, `home`, `end`, `backspace`, `ctrl+c`, `ctrl+q`,
  `ctrl+u`, `shift+tab`, `?`, `/`, printable runes in `Runes`). If adding a
  shortcut, handle it in `handleKey` and update help overlay + docs.
- **Selectors:** Linked and Isolate are independent. `toggleIsolate` and
  `toggleLinked` must not clear each other. When adding tests, cover all four
  combinations, flow-lens recomputation, and turning either off while the other
  stays on. See `internal/gui/isolate_test.go`.
- **Spacing:** constants in `ui.go` (`spacingMin=0.40`, `spacingMax=2.50`,
  `spacingDefault=1.60`, `spacingStep=0.05`). `setSpacing` anchors the selected
  node's screen position (or fits the isolated star) and calls
  `rebuildLayout`. The footer geometry is in `footerLayout`.
- **Snapshot mode:** `runSnapshot` in `backend.go` collects, builds `NewUI`,
  applies snapshot env vars in order (groups/flow/spacing, select, isolate,
  linked, overlay) and writes PNG. Keep it in sync with new snapshot
  overrides.
- **Backends:** `run` in `backend.go` tries Wayland when `WAYLAND_DISPLAY` or
  `WAYLAND_SOCKET` is set, then falls back to X11 if `DISPLAY` is set. Both
  backends call `ui.Resize`, `ui.RebuildForBackend`, `ui.Render`, and deliver
  `Event`s. Wayland minimum size is 1120×620; X11 clamps initial sizes.

Testing GUI changes:

- State/logic: add tests in `internal/gui` using `NewUI` with synthetic graphs
  and call `HandleEvent`, `toggle*`, `setSpacing`, etc. See `isolate_test.go`,
  `spacing_test.go`, `wheel_test.go`.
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
  `isolate`, `linked`, `query`, `mode` (`normal`, `search`, `choose`, `help`),
  selection, `visible` slice, scroll offsets, chooser state, history and status.
- `rebuildList` computes the visible nodes:
  - if Linked is on: `relevantSet()` only (focused list, filters bypassed);
  - else if Isolate is on: selected + direct upstream/downstream neighbours
    (filters bypassed);
  - else: `nodeAllowed` (tab group, alias visibility, query).
  It sorts by group, `tuiKindOrder`, label, ID and repairs selection/offsets.
- `relevantSet`, `isolateLinkedCount`, `relevantCount` mirror GUI semantics
  (outgoing closure ∪ incoming closure in the active flow lens).
- `updateNormal`, `updateSearch`, `updateChoose` handle keys by mode. Focus
  modes reserve tab/digit/alias/search keys with a status hint; `Esc` exits
  search → Linked → Isolate.
- `View` lays out header/context lines, two bordered panes of computed sizes
  and footer/status/trail lines. Long lines are truncated with `ansi.Truncate`.
- `export` writes to `wire-export/`; `refresh` re-collects in place.

Tests live in `internal/tui/linked_test.go` (and can construct a `tuiModel`
directly with a synthetic graph). For visual checks, run inside tmux at a known
size and capture `tmux capture-pane -p -e` (see below).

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

# Isolate alone
WIRE_SNAPSHOT_GROUPS=storage WIRE_SNAPSHOT_SELECT=blk:dm-3 WIRE_SNAPSHOT_ISOLATE=1 \
  wire gui --snapshot docs/screenshots/gui-isolate.png --width 1440 --height 900

# Isolate + Linked
WIRE_SNAPSHOT_SELECT=pci:0000:00:1f.3 WIRE_SNAPSHOT_ISOLATE=1 WIRE_SNAPSHOT_LINKED=1 \
  wire gui --snapshot docs/screenshots/gui-isolate-linked.png --width 1440 --height 900

# Help overlay
WIRE_SNAPSHOT_OVERLAY=help \
  wire gui --snapshot docs/screenshots/gui-help.png --width 1440 --height 900
```

Notes:

- Use `--width 1440 --height 900` for consistency.
- Node IDs are host-dependent for some objects (`blk:sda`, `blk:dm-3` and PCI
  addresses vary by machine). On a different host, pick equivalent objects from
  `wire --format json` and keep the captions accurate. Avoid using a closure
  that is so large the screenshot becomes unreadable; the current combined
  screenshot uses a PCI audio controller with 18 closure objects.
- `WIRE_SNAPSHOT_ISOLATE=1` and `WIRE_SNAPSHOT_LINKED=1` are independent and
  can be combined for the isolated-closure view.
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

## Release process

WIRE uses semantic versioning for the project and an independent integer
`FormatVersion` for JSON compatibility.

1. **Update docs and screenshots** if behaviour or UI changed; check README,
   user/GUI/TUI docs, help overlays and usage text agree.
2. **Bump version** in `internal/model/model.go`:

   ```go
   const (
       Version       = "1.1.0" // binary/report generator version
       FormatVersion = 1       // bump only on breaking JSON schema changes
   )
   ```

3. **Validate:**

   ```sh
   make fmt
   go test -count=1 ./...
   go vet ./...
   CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/wire ./cmd/wire
   file bin/wire && ldd bin/wire || true
   ./bin/wire version
   ./bin/wire --no-commands --format json | head
   ./bin/wire gui --snapshot /tmp/release-check.png --width 1440 --height 900
   ```

4. **Commit and tag** (if working in a git checkout):

   ```sh
   git add -A
   git commit -m "release: v1.1.0"
   git tag -a v1.1.0 -m "WIRE 1.1.0"
   git push origin main --tags
   ```

5. **Publish release assets** on
   [GitHub releases](https://github.com/phedders/wire/releases), for example
   with GitHub CLI:

   ```sh
   cp bin/wire wire-linux-amd64
   sha256sum wire-linux-amd64 > wire-linux-amd64.sha256
   gh release create v1.1.0 wire-linux-amd64 wire-linux-amd64.sha256 \
     --title "WIRE 1.1.0" --generate-notes
   ```

   Cross-compile for another Linux architecture when needed:

   ```sh
   CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
     go build -trimpath -ldflags "-s -w" -o wire-linux-arm64 ./cmd/wire
   ```

6. **Verify** the release page and the README links
   (`releases/latest`, docs and screenshots) from a clean browser session;
   download the attached binary and run `wire version` plus a quick report.
