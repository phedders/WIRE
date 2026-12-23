# WIRE documentation

WIRE (**Whole-system Inventory & Relationship Explorer**) builds one directed
flow map of a running Linux system — devices, storage stacks, filesystems and
mounts, network interfaces and addresses, TTYs, audio routing, kernel modules
and naming aliases — and exposes it through a CLI, a TUI, a native GUI and
machine-readable exports.

This directory contains the full documentation. Pick a starting point:

| Document | Audience | What it covers |
|---|---|---|
| [User guide](user-guide.md) | Everyone | Installation, core concepts, every CLI command and output format, selectors, scanning and permissions, environment variables, troubleshooting and limits |
| [GUI guide](gui-guide.md) | Desktop users | Window layout, complete mouse/keyboard reference, Linked/Isolate/combined modes, spacing slider, Wayland/X11 backends, snapshots and GUI troubleshooting |
| [TUI guide](tui-guide.md) | Terminal users | Views, navigation, searching, chooser, history, Linked/Isolate modes, export and key reference |
| [Development guide](development.md) | Contributors | Repository layout, build and test loop, Make targets, conventions, adding collectors/rendering features, documentation screenshots and release steps |
| [Internals](internals.md) | Contributors / maintainers | Data model, collection pipeline, layout algorithm, renderer details, GUI architecture, pure-Go Wayland/X11 implementations, TUI internals, invariants and caveats |
| [Project README](../README.md) | New users | Pitch, gallery, quick install and first commands |

## Screenshot gallery

All screenshots live in [`screenshots/`](screenshots/) and are generated from
real WIRE output on a live Linux system.

| Image | Shows |
|---|---|
| [`screenshots/gui-overview.png`](screenshots/gui-overview.png) | GUI default view: full map, toolbar selectors, inspector and spacing slider |
| [`screenshots/gui-linked.png`](screenshots/gui-linked.png) | GUI **Linked** selector on `sda` with only Storage enabled |
| [`screenshots/gui-isolate.png`](screenshots/gui-isolate.png) | GUI **Isolate** only: selected logical volume and direct links |
| [`screenshots/gui-isolate-linked.png`](screenshots/gui-isolate-linked.png) | GUI **Isolate + Linked**: full relevant closure for a PCI audio controller |
| [`screenshots/gui-help.png`](screenshots/gui-help.png) | GUI in-app help / flow model overlay |
| [`screenshots/tui.png`](screenshots/tui.png) | TUI object list, detail pane, trail and key hints |
| [`screenshots/cli-report.png`](screenshots/cli-report.png) | Coloured UTF-8 CLI storage flow report |
| [`screenshots/outputs-formats.png`](screenshots/outputs-formats.png) | JSON, Graphviz DOT and Mermaid output excerpts |

## Quick links

- [Latest release](https://github.com/phedders/wire/releases/latest)
- [All releases](https://github.com/phedders/wire/releases)
- [Source repository](https://github.com/phedders/wire)
- [Report an issue](https://github.com/phedders/wire/issues)

## Documentation conventions

- Commands are written for the installed binary `wire`; from a source checkout
  use `./bin/wire` instead.
- “Upstream” always means where an object comes from; “downstream” always means
  what it feeds or resolves to.
- Flags in examples appear before positional arguments, matching the CLI parser.
- `WIRE_*` environment variables are intended for debugging, snapshots and
  automation; normal use needs none of them.
