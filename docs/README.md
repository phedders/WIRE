# WIRE documentation

WIRE (**Whole-system Inventory & Relationship Explorer**) builds one directed
flow map of a running Linux system — BIOS/UEFI firmware and boot chain,
devices, storage stacks, filesystems and mounts, network interfaces and
addresses, TTYs, audio routing, kernel modules and naming aliases — and exposes
it through a CLI, a TUI, a native GUI, a local browser UI and machine-readable
exports.

This directory contains the full documentation. Pick a starting point:

| Document | Audience | What it covers |
|---|---|---|
| [User guide](user-guide.md) | Everyone | Installation, core concepts, every CLI command and output format, selectors, the local web UI, scanning and permissions, environment variables, troubleshooting and limits |
| [GUI guide](gui-guide.md) | Desktop users | Window layout, complete mouse/keyboard reference, right-click menu, search dropdown, Linked/Isolate/combined modes, spacing slider, persistent settings, Wayland/X11 backends, snapshots and GUI troubleshooting |
| [TUI guide](tui-guide.md) | Terminal users | Views (including Services), navigation, mouse support, searching, chooser, history, Linked/isolation stops, subsystem zoom tree, live driver priority, persistent settings, full/view export and key reference |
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
| [`screenshots/gui-isolate.png`](screenshots/gui-isolate.png) | GUI Isolation slider at **Direct** on the `/boot` mount (parent mount and submount included) |
| [`screenshots/gui-isolate-deps.png`](screenshots/gui-isolate-deps.png) | GUI Isolation slider at **Dependencies** on `/boot`: backing devices, PCI/USB ports and driver modules only |
| [`screenshots/gui-boot.png`](screenshots/gui-boot.png) | GUI **Boot & BIOS** view: BIOS/system/baseboard/chassis, UEFI mode and EFI boot entry; limited DMI access notice |
| [`screenshots/gui-tooltip.png`](screenshots/gui-tooltip.png) | Hover tooltip on a BIOS object showing its details, limited-access warning and click hint |
| [`screenshots/gui-search.png`](screenshots/gui-search.png) | Search for `nvme`: multi-match results dropdown with kind tiles, labels and IDs |
| [`screenshots/gui-services.png`](screenshots/gui-services.png) | Systemd **Services** group with unit dependencies around `sshd.service` |
| [`screenshots/gui-processes.png`](screenshots/gui-processes.png) | **Services + Processes** view isolated on `ssh.service`: unit dependencies and its `runs` process (`sshd`, PID 3046) with process attrs |
| [`screenshots/gui-history.png`](screenshots/gui-history.png) | Searchable **Snapshot history** commit picker opened with `wire gui --git REPO` |
| [`screenshots/gui-diff.png`](screenshots/gui-diff.png) | Snapshot diff overlay comparing two history commits with overview and scrollable added/removed/changed sections |
| [`screenshots/gui-extras-markdown.png`](screenshots/gui-extras-markdown.png) | Extra command data viewer with rendered Markdown output captured by `--extra-commands` |
| [`screenshots/gui-extras-json.png`](screenshots/gui-extras-json.png) | Extra command data viewer showing pretty-printed JSON output with format controls |
| [`screenshots/gui-context-menu.png`](screenshots/gui-context-menu.png) | Right-click object action menu on `sshd.service` |
| [`screenshots/gui-module-chain.png`](screenshots/gui-module-chain.png) | Default driver priority: PCI → `snd_hda_intel` → ALSA card with ALSA/PipeWire children |
| [`screenshots/gui-subsystem-tree.png`](screenshots/gui-subsystem-tree.png) | Subsystem zoom selector tree modeled on `/sys` |
| [`screenshots/gui-subsystem.png`](screenshots/gui-subsystem.png) | Canvas zoomed into `/sys/class/sound` |
| [`screenshots/gui-isolate-linked.png`](screenshots/gui-isolate-linked.png) | GUI **Linked + Direct**: full relevant closure for a PCI audio controller |
| [`screenshots/gui-help.png`](screenshots/gui-help.png) | GUI in-app help / flow model overlay |
| [`screenshots/tui.png`](screenshots/tui.png) | TUI object list, detail pane, trail, driver-priority chip and key hints |
| [`screenshots/tui-subsystem.png`](screenshots/tui-subsystem.png) | TUI subsystem zoom tree with `/sys/class/sound` active and aliases suspended |
| [`screenshots/tui-isolation.png`](screenshots/tui-isolation.png) | TUI isolation at **Dependencies** on `/`: backing storage stack, driver modules and drivers shown |
| [`screenshots/cli-report.png`](screenshots/cli-report.png) | Coloured UTF-8 CLI report: Boot & Firmware section (with limited-dmidecode notice) plus storage flow |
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
