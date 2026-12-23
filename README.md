# WIRE

**Whole-system Inventory & Relationship Explorer**

WIRE maps how a running Linux machine is actually put together. It discovers
devices, storage stacks, filesystems and mounts, network interfaces and
addresses, serial ports and TTYs, audio routing, kernel modules and every naming
alias it can find — then connects them into one directed flow map.

It answers the questions that normally require jumping between a dozen tools:

- *What is this device, and which physical port, bus and driver is behind it?*
- *Which disk, partition, LVM volume, filesystem and mount does this file live on?*
- *Which aliases and udev names point at this object?*
- *Which module drives it, and what depends on it?*
- *Which audio node, JACK port or application stream is connected to this card?*
- *What does this network interface feed, or what is it enslaved to?*

WIRE is a **single static Go binary** with four ways to explore the same graph:
a UTF-8 CLI report, a Bubble Tea TUI, a native Wayland/X11 desktop GUI, and
machine-readable JSON, Graphviz DOT and Mermaid exports.

**[Latest release](https://github.com/phedders/wire/releases/latest)** ·
**[All releases](https://github.com/phedders/wire/releases)** ·
**[Documentation](docs/README.md)** ·
**[User guide](docs/user-guide.md)** ·
**[Development](docs/development.md)** ·
**[Internals](docs/internals.md)**

![WIRE desktop GUI showing the full flow map with the root mount selected](docs/screenshots/gui-overview.png)

## Why run WIRE?

- **One map instead of ten commands.** `lsblk`, `lspci`, `ip`, `findmnt`,
  `pactl`, `pw-dump`, `lsmod`, `udevadm` and sysfs all describe slices of the
  same system. WIRE joins those slices into one graph of typed objects and
  directed flows.
- **Upstream and downstream are first-class.** Select anything and walk
  *upstream* to find where it comes from (port, backing device, lower interface,
  parent mount, driver, names that refer to it), or *downstream* to find what
  it feeds or resolves to (filesystem, mount, upper interface, address, audio
  stream, alias target).
- **Focus when the map gets big.** The **Linked** selector keeps the selected
  object and everything relevant to it visible. **Isolate** reduces the canvas
  to the selected object and its direct links. Use both together to isolate the
  full relevant closure — or none of them to browse the whole system.
- **Different lenses on the same data.** Switch between **All**, **Data** and
  **Info** flows to hide alias noise, follow only data/backing paths, or study
  naming and alias resolution by itself.
- **Works on real machines without root.** WIRE reads sysfs, procfs, devfs,
  netlink and udev data, degrades gracefully where permissions hide things, and
  records explicit warnings instead of failing. No root daemon, database, C
  compiler, GUI toolkit or runtime is needed.
- **Every output is scriptable.** The same snapshot powers the interactive GUI,
  the TUI, a readable text report, stable JSON, Graphviz DOT and Mermaid. Click
  **Export** or run `wire export` to write all four files at once.

## A quick tour

### Follow the relevant objects — Linked selector

![WIRE GUI with the Linked selector active on disk sda](docs/screenshots/gui-linked.png)

With **Linked** on, the selected object and its full relevant closure stay
visible even when their group chips are off. Here `sda` is selected with only
**Storage** enabled: the map still brings in the USB and PCI hardware chain,
the LVM volume group, logical volumes, filesystems, mounts, driver modules and
every alias naming the disk.

### Isolate the full closure — Isolate + Linked

![WIRE GUI with Isolate and Linked active on a PCI audio controller](docs/screenshots/gui-isolate-linked.png)

**Isolate** normally hides everything except the selected object and its direct
neighbours. Turn **Linked** on as well and the isolated scope expands to the
whole relevant closure, with group chips suspended. Both selectors stay active
and can be toggled independently. See the
[GUI guide](docs/gui-guide.md#selectors-linked-isolate-and-combined) for the full
four-mode matrix and an Isolate-only screenshot.

### Explore from the terminal — TUI

![WIRE terminal UI showing the object list and detail pane for the root mount](docs/screenshots/tui.png)

The TUI gives you the same upstream/downstream walk, flow lenses, search, views,
Linked and Isolate modes, and history in any 70×16+ terminal — handy over SSH.
See the [TUI guide](docs/tui-guide.md).

### Read or pipe the report — CLI

![WIRE coloured UTF-8 CLI report showing the storage flow tree](docs/screenshots/cli-report.png)

The default CLI output is a structured UTF-8 report: storage trees, network
flows, TTY/serial topology, audio routing, filesystem and mount tables,
device-mapper mappings, module dependencies and an alias index. It supports
ANSI colour, section selection, wrapping and `--no-aliases`.

### Take it elsewhere — JSON, DOT, Mermaid and text

![WIRE output formats: JSON snapshot, Graphviz DOT and Mermaid flowchart excerpts](docs/screenshots/outputs-formats.png)

`wire export` writes `wire.txt`, `wire.json`, `wire.dot` and `wire.mmd` in one
pass. JSON is intended for tooling; DOT renders with Graphviz; Mermaid pastes
into GitHub, wikis and documentation tools.

## What WIRE discovers

| Group | Examples |
|---|---|
| **Hardware** | PCI functions and bridges, full USB hub/device chains, platform devices, DRM cards/render nodes/connectors, input devices and handlers, hidraw, I2C, GPIO, LEDs, hwmon, power supplies, thermal zones, RTC, TPM, watchdogs, rfkill, Bluetooth, accelerators, MEI, bsg/scsi-generic, dma-heap, PTP/PPS, and uncovered `/dev` character devices |
| **Storage** | Disks, partitions, device-mapper mappings, LVM PV → VG → LV, MD RAID arrays, loop and zram devices |
| **Network** | Physical and virtual interfaces (bridge, bond, VLAN, veth, OVS, WireGuard, TUN/TAP, …), alternate names, MAC addresses, IPv4/IPv6 addresses, default routes, veth peer endpoints, network namespaces and optional Open vSwitch bridges |
| **TTY & Serial** | `ttyS*`, `ttyUSB*`, `ttyACM*`, `ttyAMA*`, virtual consoles `tty0…63`, `console`, `/dev/tty`, `ptmx`, all `/dev/pts/N` pseudo-terminals and their users, hypervisor consoles |
| **Filesystems** | Block-backed filesystems (mounted or not), multi-device bcachefs and btrfs, LUKS containers, all mounts in the mount namespace (block, virtual, overlay, FUSE, network), bind/submount hierarchy, swap areas and `/etc/fstab` entries |
| **Audio** | ALSA cards and PCM devices, PipeWire devices/nodes/ports/links, JACK ports exposed through PipeWire, PulseAudio cards/sinks/sources/streams, Bluetooth audio |
| **Modules** | Every loaded module from `/proc/modules`, module dependency edges, and module → device/filesystem “drives/implements” links |
| **Aliases** | `/dev/disk/by-*`, `/dev/mapper/*`, `/dev/<vg>/<lv>`, `/dev/block/*`, `/dev/char/*`, `/dev/root`, `/dev/serial/by-*`, `/dev/dri/by-path/*`, `/dev/input/by-*`, `/dev/snd/by-*`, network altnames/MACs/ifalias and other `/dev` symlinks |

Every edge is directed **upstream → downstream** and classified as **data**
(solid; physical/logical/capability flow) or **info** (dashed pink; alias →
target). The GUI and TUI expose three flow lenses: **All**, **Data** and
**Info**.

## Install

### Prebuilt binary (recommended)

Download the latest Linux binary from the
**[GitHub releases page](https://github.com/phedders/wire/releases/latest)**, make
it executable and put it on your `PATH`:

```sh
chmod +x wire
mv wire ~/.local/bin/wire          # or /usr/local/bin/wire
wire version
```

Releases are self-contained static binaries; there is no runtime, C library or
desktop toolkit dependency.

### `go install`

With Go 1.26 or newer:

```sh
go install github.com/phedders/wire/cmd/wire@latest
```

### Build from source

```sh
git clone https://github.com/phedders/wire.git
cd wire
make build                         # -> bin/wire (static, stripped)
./bin/wire version
```

Or without `make`:

```sh
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/wire ./cmd/wire
```

See the [development guide](docs/development.md) for tests, `make` targets,
cross-compilation and contribution notes.

## Run it

```sh
wire                                    # UTF-8 flow report to stdout
wire --no-aliases --color never         # compact plain report
wire --format json > snapshot.json      # complete machine-readable snapshot
wire --format dot > map.dot             # dot -Tsvg map.dot -o map.svg
wire --format mermaid > map.mmd         # paste into a Mermaid renderer
wire export --no-aliases ./out          # txt + json + dot + mmd in one pass

wire info /dev/dm-3                     # inspect one object and its flows
wire info --format json 'bcachefs'
wire --sections storage,network,filesystems,aliases

wire tui                                # interactive terminal UI
wire gui                                # native GUI: Wayland first, X11 fallback
wire gui --backend x11                  # force X11 (also works under Xwayland)
wire gui --backend wayland              # force Wayland
```

> Flags must come **before** positional arguments (`wire info --format json
> <query>`, `wire export --formats json ./out`) because the CLI uses Go's
> standard flag parsing.

```sh
$ wire version
wire 1.0.0 (format 1)
```

## Selectors at a glance

| Linked | Isolate | GUI canvas | TUI list |
|---|---|---|---|
| off | off | Objects in groups whose chips are on | Current view tab, alias setting and search filter |
| on | off | Enabled groups **plus** the selected object's full relevant closure | Selected object plus its full relevant closure |
| off | on | **Only** the selected object and its direct links | Selected object plus direct links |
| on | on | **Only** the selected object and its full relevant closure | Selected object plus its full relevant closure |

Group chips and view filters are suspended in Isolate; **Linked + Isolate**
bypasses them and shows the full closure. See the
[user guide](docs/user-guide.md#selectors-linked-and-isolate) for examples and
the exact closure rules.

## Documentation

- **[Documentation index](docs/README.md)** — everything in one place
- **[User guide](docs/user-guide.md)** — installation, CLI, outputs, selectors,
  scanning, permissions, environment variables and troubleshooting
- **[GUI guide](docs/gui-guide.md)** — window layout, mouse/keyboard reference,
  Linked/Isolate, spacing, backends and snapshots
- **[TUI guide](docs/tui-guide.md)** — terminal views, keys, search and focused modes
- **[Development guide](docs/development.md)** — repository layout, build/test
  workflow, adding collectors or renderers, documentation screenshots and releases
- **[Internals](docs/internals.md)** — data model, collection pipeline, layout
  algorithm, renderers, GUI/TUI architecture, Wayland/X11 implementation details
- **[Releases](https://github.com/phedders/wire/releases)** — binaries and
  release notes

## Requirements and optional helpers

- Linux (procfs, sysfs, devfs and udev data). Root is **not** required; some
  kernel data is simply hidden when unprivileged.
- WIRE runs without any helper commands. If present and permitted, it uses
  `ip`, `pw-dump`, `pactl` and `ovs-vsctl` to enrich the map. Use
  `--no-commands` to guarantee no subprocesses are spawned, or `--timeout` to
  cap helper runtime.
- Desktop GUI: a Wayland compositor offering `xdg_wm_base`/`wl_shm`, or an X11
  server (including Xwayland). No GTK, Qt, Cairo or C dependencies are used.

## Known limits

- WIRE inspects the current mount and network namespace and the live system it
  is run against; other network namespaces are not enumerated.
- Only default routes become graph nodes; the full route table stays in each
  interface's attributes.
- Built-in drivers without a loaded module are shown on the device but do not
  become module nodes.
- Permissions, kernel configuration or closed firmware interfaces can hide
  metadata; WIRE reports warnings rather than failing.
- See the [user guide](docs/user-guide.md#limits-and-caveats) for the complete list.

## License and fonts

WIRE source is provided as-is for use on your systems. The embedded DejaVu Sans
fonts are distributed under the DejaVu Fonts license; see
[`internal/gui/assets/fonts/DEJAVU-LICENSE.txt`](internal/gui/assets/fonts/DEJAVU-LICENSE.txt).
