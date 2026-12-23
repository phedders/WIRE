# WIRE user guide

This guide covers everything needed to install and use WIRE: the graph model,
all command-line front-ends and output formats, the Linked/Isolate selectors,
scanning behaviour, permissions, environment variables and troubleshooting.

For the desktop UI controls see the [GUI guide](gui-guide.md); for the terminal
UI see the [TUI guide](tui-guide.md). For architecture and implementation
details see [Internals](internals.md).

## Contents

- [Installation and first run](#installation-and-first-run)
- [Core concepts](#core-concepts)
- [Selectors: Linked and Isolate](#selectors-linked-and-isolate)
- [Command-line reference](#command-line-reference)
- [Output formats](#output-formats)
- [File export](#file-export)
- [Inspecting one object: `wire info`](#inspecting-one-object-wire-info)
- [Interactive front-ends](#interactive-front-ends)
- [What is scanned](#what-is-scanned)
- [Permissions and graceful degradation](#permissions-and-graceful-degradation)
- [Environment variables](#environment-variables)
- [Troubleshooting](#troubleshooting)
- [Limits and caveats](#limits-and-caveats)
- [FAQ](#faq)

## Installation and first run

### Prebuilt release binary

Linux binaries are published on the
[GitHub releases page](https://github.com/phedders/wire/releases/latest).
Download the build for your machine, make it executable and place it on your
`PATH`:

```sh
chmod +x wire
mv wire ~/.local/bin/wire        # or /usr/local/bin/wire
wire version
```

The release binary is statically linked and stripped (`CGO_ENABLED=0`). It has
no shared-library, C compiler, GTK/Qt, Cairo or display-server library
dependency; the GUI draws its own frames and embeds its fonts.

### Install with Go

Go 1.26 or newer is required:

```sh
go install github.com/phedders/wire/cmd/wire@latest
```

### Build from source

```sh
git clone https://github.com/phedders/wire.git
cd wire
make build                      # -> bin/wire, static and stripped
./bin/wire version
```

Equivalent manual build:

```sh
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/wire ./cmd/wire
```

### Optional helper commands

WIRE never requires external tools for its core map. When they are installed,
on `PATH`, and permitted, it uses:

| Helper | Adds |
|---|---|
| `ip` (`ip -j`) | Network fallback when `NETLINK_ROUTE` is blocked (containers/sandboxes) |
| `pw-dump` | PipeWire devices, nodes, ports, links and JACK ports |
| `pactl` | PulseAudio / PipeWire-Pulse cards, sinks, sources, streams, defaults and volumes |
| `ovs-vsctl` | Open vSwitch bridge membership and internal ports |

Use `--no-commands` to forbid all helper execution, or `--timeout SECONDS`
(default `4`) to cap each helper's runtime. Helpers are never run with
`--root` pointing at an alternate filesystem root.

### First commands

```sh
wire                                     # coloured/plain UTF-8 report
wire --format json > snapshot.json       # machine-readable snapshot
wire info /dev/dm-3                      # inspect one object
wire tui                                 # terminal UI
wire gui                                 # desktop GUI (Wayland then X11)
```

> **Flag order:** put flags **before** positional arguments. The CLI uses Go's
> standard flag parser, so `wire info --format json /dev/dm-3` works, while
> `wire info /dev/dm-3 --format json` treats the flags as search terms.

## Core concepts

WIRE builds one `Graph` containing typed **nodes** (objects) and directed
**edges** (flows). Every front-end renders or queries the same graph.

### Groups

Each object belongs to one primary group, used for chips/views, colouring and
filtering:

| Group | CLI section / TUI view | Typical kinds |
|---|---|---|
| **Hardware** (`hardware`) | `hardware` / Hardware | PCI functions, USB devices/hubs, platform devices, DRM, input, hidraw, GPIO, hwmon, thermal, power, Bluetooth, char devices |
| **Storage** (`storage`) | `storage` / Storage | Disks, partitions, device-mapper, LVM PV/VG/LV, MD RAID, loop, zram |
| **Network** (`network`) | `network` / Network | Interfaces, addresses, default routes, veth peers, network namespaces |
| **TTY & Serial** (`tty`) | `tty` / TTY | Serial ports, virtual consoles, consoles, PTYs |
| **Filesystems** (`filesystem`) | `filesystems` / Filesystems | Filesystems, mounts, swaps |
| **Audio** (`audio`) | `audio` / Audio | ALSA cards/PCMs, PipeWire devices/nodes, PulseAudio nodes/streams, JACK ports, Bluetooth audio |
| **Modules** (`modules`) | `modules` / Modules | Loaded kernel modules |
| **Aliases** (`naming`) | `aliases` / Aliases | Symlinks, udev names, altnames, MAC aliases |

### Edge classes and flow lenses

Every edge is directed **upstream → downstream** and has a class:

- **data** (solid line): physical, logical or capability flow — hardware →
  block → partition → PV → VG → LV → filesystem → mount; lower interface →
  VLAN/bridge/bond → address/route; module dependency → module → device; ALSA
  card → PCM → PipeWire node → stream/JACK port.
- **info** (dashed pink line): naming/reference flow — `alias → target`.

Three flow lenses control which edges the interactive front-ends follow:

| Lens | Follows |
|---|---|
| **All** | data + info edges |
| **Data** | data edges only (hides alias-only objects and alias links) |
| **Info** | info/alias edges only |

### Upstream and downstream

- **Upstream ←** where an object comes from: physical port/bus, backing
  disk/partition/LV, lower network device, parent mount, module dependencies,
  audio hardware, and the names/aliases that refer to the object.
- **Downstream →** what it feeds or resolves to: filesystems, mounts, swap,
  upper network devices, addresses/routes, audio streams, the devices a module
  drives, and the target an alias resolves to.

### Object identity and search

Node IDs are stable, prefixed by domain, and visible in the inspector and JSON.
Examples:

| Prefix | Object |
|---|---|
| `pci:`, `usb:`, `platform:` | Hardware bus devices (`pci:0000:00:1f.3`, `usb:2-2`) |
| `blk:` | Block devices (`blk:sda`, `blk:dm-3`); `kind` distinguishes disk/part/lv/dm/md/loop/zram |
| `pv:`, `vg:` | LVM PV and volume group |
| `fs:`, `mnt:`, `swap:` | Filesystem, mount (`mnt:35`), swap area |
| `net:`, `addr:`, `route:`, `netns:` | Interface, address, default route, network namespace |
| `tty:` | Serial/virtual console/TTY (`tty:ttyS0`, `tty:pts/3`) |
| `alsa:`, `pwdev:`, `pwnode:`, `pulse:`, `jack:`, `btdev:` | Audio objects |
| `mod:` | Loaded kernel module (`mod:snd_hda_intel`) |
| `alias:` | Any naming alias (`alias:dev/disk/by-id/...`) |
| Class IDs | `drm:`, `input:`, `hidraw:`, `char:`, `thermal:`, `gpio:`, `leds:`, `hwmon:`, `power:`, … |

Search is case-insensitive and matches IDs, labels, titles, kinds, groups,
statuses and all attribute values — UUIDs, device paths, IPs, mountpoints,
routes, module names and so on. Exact ID/label/device-path matches rank first.

## Selectors: Linked and Isolate

The GUI and TUI both provide **Linked** (`l`) and **Isolate** (`i`). They are
independent toggles and can be active at the same time.

### Behaviour matrix

| Linked | Isolate | GUI canvas | TUI list |
|---|---|---|---|
| off | off | Objects whose group chips are on (normal filtering) | Current tab, alias setting and search filter |
| on | off | Enabled-group objects **plus** the selected object's full relevant closure | Exactly the selected object plus its full relevant closure (focused list) |
| off | on | **Only** the selected object and its direct linked neighbours; group chips suspended | **Only** the selected object and its direct linked neighbours; tabs/aliases/search bypassed |
| on | on | **Only** the selected object and its full relevant closure; group chips suspended | **Only** the selected object and its full relevant closure; filters bypassed |

### What “relevant closure” means

Starting from the selected object in the active flow lens, WIRE takes the union
of:

1. every object reachable by repeatedly following **outgoing** edges
   (downstream), and
2. every object reachable by repeatedly following **incoming** edges
   (upstream),

plus the selected object itself.

The closure follows the active lens: with **Data**, alias edges are excluded;
with **Info**, only alias edges are followed. It is not an arbitrary-direction
walk, so aliases that point at a downstream object are not pulled in unless
they are reachable through the lens along the upstream/downstream directions.

### Linked

- **GUI:** additive to group chips. With only **Storage** on and `sda`
  selected, unrelated storage objects stay visible, the disk's closure
  (hardware chain, volume group, logical volumes, filesystems, mounts, modules,
  aliases) is added even if those groups' chips are off, and unrelated hardware
  remains hidden because the **HW** chip is off. With every chip off, Linked
  alone shows just the closure.
- **TUI:** the list is exactly the closure (a focused list), regardless of the
  active tab, alias setting or search filter. View selectors are left untouched
  and apply again when Linked is turned off.
- Moving selection to a search match, neighbour, breadcrumb or `u`/`d` jump
  re-centres the closure on the new object.
- The closure can be large for highly connected objects (for example a disk
  holding a volume group with many LVs and mounts). Use **Data**/**Info** lenses,
  **Isolate**, or Fit/zoom to keep it readable.

### Isolate

- Isolate alone shows **only** the selected object and every object directly
  connected to it by an edge in the active flow lens (both upstream and
  downstream). It is not the transitive closure.
- Group chips (GUI) and tabs/alias/search filters (TUI) are **suspended**, not
  cleared, while Isolate is on. They keep their state and apply again when
  Isolate ends.
- With **Linked also on**, Isolate expands from direct neighbours to the full
  relevant closure and keeps chips/filters suspended. Turning Linked off keeps
  Isolate on and narrows the scope back to direct links. Turning Isolate off
  keeps Linked on and returns to the Linked (additive or focused) view.

### Counts and status

- The GUI Isolate chip/button badge previews the effective scope: `N linked`
  when Linked is off, `N relevant` when Linked is on, prefixed with `ON · `
  while Isolate is active.
- The isolated-view pill reads `Isolated view` or `Isolated + Linked` and shows
  the scope count.
- The TUI header shows `isolate: N linked`, `linked: N relevant` or
  `isolate+linked: N relevant`, and the list title identifies the mode.

### Flow lens changes

Changing lens (`f`) while Linked or Isolate is active recomputes the closure or
direct-neighbour set immediately. For example, switch to **Info** while
isolating a logical volume to see only its aliases and their target.

## Command-line reference

### Commands

| Command | Purpose |
|---|---|
| `wire [report] [flags]` | UTF-8 flow report to stdout (default). Alias: `wire report`, `wire map` |
| `wire export [flags] [DIR]` | Write text, JSON, DOT and Mermaid files |
| `wire info [flags] <query>` | Inspect one object and its immediate flows. Aliases: `show`, `inspect` |
| `wire tui [flags]` | Interactive terminal UI |
| `wire gui [flags]` | Native Wayland/X11 window. Alias: `window` |
| `wire version`, `--version` | Print version and JSON format version |
| `wire help`, `--help`, `-h` | Print top-level usage |

### Report flags (`wire`)

| Flag | Default | Meaning |
|---|---|---|
| `-f`, `--format FORMAT` | `text` | `text`, `json`, `dot` or `mermaid` (aliases: `txt`/`report`/`utf8`, `gv`/`graphviz`, `mmd`/`md`) |
| `-o`, `--output FILE` | stdout | Write output to `FILE`; `-` means stdout. Parent directories are created |
| `--color MODE` | `auto` | `auto`, `always`, `never` for text output. `auto` honours `NO_COLOR`, `TERM=dumb` and TTY detection |
| `--no-aliases` | off | Hide alias lines and the alias index in text output |
| `--sections LIST` | all | Comma-separated text sections: `storage,network,tty,audio,filesystems,dm,modules,aliases` |
| `--width N` | `110` | Wrap width for text reports |
| `--root DIR` | `/` | Inspect an alternate filesystem root (testing/debugging) |
| `--no-commands` | off | Never execute optional helper commands |
| `--timeout SECONDS` | `4` | Per-helper command timeout |

`--color` only affects `text` formats; JSON, DOT and Mermaid carry their own
structural styling.

### Section selection

`--sections` limits text output to the named sections (the header summary is
always printed):

| Section | Contents |
|---|---|
| `storage` | Storage flow trees from disks, arrays, LVM, bcachefs/btrfs, LUKS, swap |
| `network` | Interface/master/lower/veth trees, addresses, default routes, OVS notes |
| `tty` | Serial ports, UART details, virtual consoles, PTYs and users |
| `audio` | ALSA → PCM → PipeWire → JACK/PulseAudio flows and Bluetooth audio |
| `filesystems` | Filesystem instances **and** all mounts |
| `dm` | Device-mapper mapping table |
| `modules` | Module provides/requires table |
| `aliases` | Alias and name index (omitted by `--no-aliases`) |

Example:

```sh
wire --sections storage,filesystems,aliases --width 132
wire --no-aliases --color never --sections network,modules
```

### Exit codes

| Code | Meaning |
|---|---|
| `0` | Success |
| `1` | Runtime error (collection/render/write failure, no `info` match) |
| `2` | Usage error (unknown flag, bad format, missing query, unexpected argument) |
| `3` | `wire info` query matched multiple objects and no exact match resolved it |

## Output formats

### UTF-8 text (`text`)

Sections appear in this order:

1. Header, host/OS/kernel/uid, timestamp, legend, flow key, object/edge/group counts
2. **STORAGE FLOW** — trees rooted at disks/arrays, through partitions, LVM
   PV → VG → LV, filesystems, mounts, multi-device references, LUKS and swap
3. **NETWORK FLOW** — root/virtual interfaces, master/slave and lower links,
   addresses, default routes, veth peers
4. **TTY & SERIAL FLOW** — serial ports with UART details, virtual-console grid
   with active VT marked `*`, PTY slaves and process users
5. **AUDIO FLOW** — ALSA cards → PCMs → PipeWire devices/nodes → JACK/PulseAudio
   streams and Bluetooth audio
6. **FILESYSTEMS** and **MOUNTS** — every discovered filesystem instance and
   every mount namespace entry
7. **DEVICE-MAPPER MAPPINGS** — kernel name, mapper name, type, size, slaves,
   filesystem, targets
8. **KERNEL MODULES: PROVIDES / REQUIRES** — size, refcount, driven devices and
   dependencies
9. **ALIAS & NAME INDEX** — grouped `alias → target`
10. **NOTES & WARNINGS**, then **sources**

Colour uses 24-bit ANSI SGR and is only emitted when enabled/detected.

### JSON (`json`)

Pretty-printed with stable sorted nodes, edges and a summary. Top-level
schema (`format_version` is `1`):

```json
{
  "format_version": 1,
  "generator": "wire 1.0.0",
  "generated_at": "2026-12-23T13:58:52Z",
  "hostname": "host",
  "kernel": "7.4-amd64",
  "os": "Debian GNU/Linux forky/sid",
  "uid": 1000,
  "is_root": false,
  "nodes": [
    {
      "id": "blk:dm-3",
      "kind": "lv",
      "group": "storage",
      "label": "4tvg-root24c",
      "title": "/dev/mapper/4tvg-root24c (dm-3)",
      "subtitle": "2.03T · bcachefs · root24c",
      "status": "active",
      "rank": 6,
      "attrs": {
        "dev": "/dev/dm-3",
        "dm_name": "4tvg-root24c",
        "fstype": "bcachefs"
      }
    }
  ],
  "edges": [
    {
      "from": "vg:4tvg",
      "to": "blk:dm-3",
      "label": "allocates",
      "class": "data",
      "kind": "lvm-lv"
    }
  ],
  "warnings": [],
  "sources": ["/sys", "/proc", "/dev"],
  "summary": {
    "nodes": 0,
    "edges": 0,
    "data_edges": 0,
    "info_edges": 0,
    "by_group": {},
    "by_kind": {},
    "warnings": 0,
    "root": false
  }
}
```

Node fields:

| Field | Notes |
|---|---|
| `id` | Stable domain-prefixed identifier |
| `kind` | Specific object kind (`disk`, `part`, `lv`, `fs`, `mount`, `netdev`, `alias`, …) |
| `group` | Primary group (`hardware`, `storage`, `network`, `tty`, `filesystem`, `audio`, `modules`, `naming`) |
| `label`, `title`, `subtitle`, `status` | Display strings and state (`active`, `inactive`, `down`, `unbound`, `loaded`, `mounted`, …) |
| `rank` | Computed column rank from `layout.AssignRanks` |
| `attrs` | Free-form string map; alias nodes carry `target` and `category`; many objects carry `dev`, `sysfs`, `module`, UUIDs, sizes, etc. |

Edge fields: `from` (upstream), `to` (downstream), `label`, `class`
(`data`/`info`), `kind` (machine-oriented edge type such as `filesystem`,
`partition`, `module-provides`, `alias`).

`--no-aliases` does **not** remove alias nodes/edges from JSON, DOT or Mermaid;
it only affects text output.

### Graphviz DOT (`dot`)

- `digraph wire` with `rankdir=LR`, dark background `#0b1020`, radial/spline
  styling, rounded filled node boxes.
- Node borders coloured by group; `class="<group>"`; tooltips contain title,
  kind, ID and status.
- Alias nodes use dashed rounded style with a violet fill.
- Inactive/down/unbound nodes use dotted outlines.
- Edges carry `class="data"` or `class="info"`, `style=solid` or `style=dashed`,
  labels and stable edge IDs.
- Render with `dot -Tsvg map.dot -o map.svg`.

### Mermaid (`mermaid`)

- `flowchart LR` with a dark `%%{init: …}%%` block and HTML node labels.
- Solid arrows `-->|label|` for data edges; dotted arrows `-.->|label|` for
  info/alias edges.
- One `classDef` per group and `class` assignments at the end.
- Every node line is preceded by `%% node nN = <wire-id>` so generated Mermaid
  IDs can be mapped back to WIRE IDs.

## File export

`wire export [flags] [DIR]` writes up to four files in one collection pass.
Default directory is `wire-export`; default prefix is `wire`:

| File | Content |
|---|---|
| `wire.txt` | Full text report (all sections; `--no-aliases` and `--width` apply) |
| `wire.json` | Complete JSON snapshot |
| `wire.dot` | Graphviz DOT |
| `wire.mmd` | Mermaid flowchart |

Flags:

| Flag | Default | Meaning |
|---|---|---|
| `--dir DIR` | `wire-export` | Output directory (a positional `DIR` overrides it) |
| `--prefix NAME` | `wire` | Filename prefix (`NAME.txt`, `NAME.json`, …) |
| `--formats LIST` | `text,json,dot,mermaid` | Comma-separated subset |
| `--color MODE` | `never` | Colour for the text export |
| `--no-aliases` | off | Hide aliases in the text export |
| `--width N` | `110` | Text wrap width |
| `--root`, `--no-commands`, `--timeout` | — | As for the report command |

Examples:

```sh
wire export --no-aliases ./out
wire export --formats json,dot --prefix host1 ./out
wire export --dir ./wire-export --prefix snap
```

Each written path and its byte count is printed to stdout.

The GUI **Export** button and TUI `e` key always write the unprefixed four
files to `./wire-export/` in the current working directory, using the graph
currently held in memory.

## Inspecting one object: `wire info`

```sh
wire info [flags] <id | name | uuid | path | ip | mountpoint | search>
```

Prints the node's title, kind, group, ID, status, attributes in curated order,
then upstream and downstream neighbours with `[data]`/`[info]` markers and edge
labels. `--format json` (or `-f json`) outputs:

```json
{
  "node": { "…": "…" },
  "upstream":   [{ "node": {}, "edge": {} }],
  "downstream": [{ "node": {}, "edge": {} }],
  "warnings": []
}
```

Neighbours are returned in **All** flow (data + info).

Query matching first looks for exact matches against ID, label, device path
(`/dev/sda` or `sda`), kernel name, DM name, title, mountpoint, UUID, partition
UUID, PV UUID, IP address and MAC address. If none match exactly, it tries
attribute substring matches (UUIDs, IPs, mountpoints, PV/DM UUIDs) and finally
the general search index.

- No match → error and exit code `1`.
- Multiple ambiguous matches → candidates are listed on stderr and exit code
  `3`; use a more specific ID, path, UUID, IP or mountpoint.
- Multiple matches with exactly one exact match → that object wins.

Flags: `--format`/`-f text|json`, `--color`, `--root`, `--no-commands`,
`--timeout`.

Examples:

```sh
wire info /dev/dm-3
wire info blk:sda
wire info 'disk/by-uuid/598b96bf-940b-4afb-81fd-b3d9e219d96d'
wire info --format json 10.88.8.254
```

## Interactive front-ends

### GUI

```sh
wire gui [flags]
  --backend auto|wayland|x11   display backend (default auto)
  --width N                    initial logical width (default 1440)
  --height N                   initial logical height (default 900)
  --no-aliases                 start with aliases hidden
  --root DIR                   alternate filesystem root
  --no-commands                do not run optional helpers
  --timeout SECONDS            helper command timeout (default 4)
  --snapshot FILE              render one PNG and exit (debug/docs)
```

The GUI has a toolbar with **All**, **Linked**, **Isolate** and group chips,
flow lens segments, search, zoom; a pan/zoom canvas; a scrollable inspector; and
a footer with status, the **Spacing** slider and key hints. Minimum window width
is 1120 logical pixels. See the [GUI guide](gui-guide.md) for every control.

### TUI

```sh
wire tui [flags]
  --no-aliases                 start with aliases hidden
  --root DIR                   alternate filesystem root
  --no-commands                do not run optional helpers
  --timeout SECONDS            helper command timeout (default 4)
```

Requires at least 70×16 terminal cells. Provides views for each group, search,
upstream/downstream walk with chooser, history, flow lenses, Linked/Isolate,
reload, export and help. See the [TUI guide](tui-guide.md).

## What is scanned

| Source | Used for |
|---|---|
| `/sys/class/block`, `/sys/block/*` | Disks, partitions, DM/LVM/MD/loop/zram, `slaves/`, `holders/`, sizes, DM names/UUIDs, MD state, hardware paths |
| `/sys/fs/bcachefs/*/dev-*` | bcachefs membership, member UUID/index, label, state, durability, data_allowed, bucket size, bucket count, recovery/reconcile state |
| `/proc/self/mountinfo`, `/proc/swaps`, `/etc/fstab` | All mounts (block, virtual, overlay, FUSE, network), superblock options, propagation, swap, fstab annotations and pending entries |
| `/sys/class/net`, `/dev/disk/by-*`, `/run/udev/data` | Netdev attributes, udev filesystem labels/UUIDs/part UUIDs, serials/WWIDs, ID_PATH, altnames |
| rtnetlink (`AF_NETLINK`, `NETLINK_ROUTE`) | Links, addresses and routes; falls back to `ip -j`, then sysfs only |
| `/proc/net/*`, `/dev/pts`, `/sys/class/tty`, `/proc/asound` | TTY/serial attributes, PTY users, active VT, ALSA cards and PCM info |
| `/sys/class/sound`, `pw-dump`, `pactl` | ALSA, PipeWire devices/nodes/ports/links, JACK ports, PulseAudio cards/sinks/sources/streams/defaults/volumes |
| `/sys/bus/pci/devices`, `/sys/bus/usb/devices`, `/sys/bus/platform/devices` | PCI bridge tree, USB hub/device chains, drivers/module bindings, hardware attachment for functional devices |
| `/sys/class/{drm,input,hidraw,leds,hwmon,power_supply,bluetooth,rfkill,watchdog,rtc,gpio,i2c-dev,thermal,tpm,accel,mei,bsg,scsi_generic,dma_heap,pps,ptp,…}` | Additional device classes |
| `/sys/bus/gpio/devices/gpiochip*`, `/sys/class/gpio` | GPIO chips and controls |
| `/dev` recursive scan | Every character/block device node; uncovered char devices become nodes; symlinks become alias nodes; repetitive families are grouped with a device-list attribute |
| `/proc/modules`, driver symlinks | Loaded modules, dependencies, devices/filesystems they provide to |
| `ovs-vsctl show` | Open vSwitch bridge membership and internal ports when readable |

Collection order matters: modules → hardware → block → filesystems → network →
TTY → audio → `/dev` and extra sysfs classes → module links. Later collectors
enrich nodes and add edges created earlier.

## Permissions and graceful degradation

**Root is not required.** WIRE records warnings rather than failing when data
is hidden:

- `/proc/tty/driver/serial`, raw block superblocks, other processes' namespaces
  and the OVSDB socket may be unreadable unprivileged.
- If `NETLINK_ROUTE` is blocked (common in containers/sandboxes), WIRE tries
  `ip -j`; if `ip` is unavailable or `--no-commands` is set, sysfs still
  provides interfaces, hardware attachment and names, but not addresses/routes.
- Missing optional helpers (`pw-dump`, `pactl`, `ovs-vsctl`) simply omit that
  subsystem.
- Without PulseAudio/PipeWire-Pulse access, PipeWire data (if `pw-dump` works)
  still appears, and PulseAudio annotations are omitted.
- Unreadable `/sys` or `/proc` entries are skipped; warnings are listed in text
  output, JSON and the GUI/TUI when relevant.
- `--no-commands` guarantees the collector never spawns helper processes.
- `--root DIR` reads files relative to an alternate root for testing; helper
  commands are disabled in that mode.

## Environment variables

| Variable | Applies to | Effect |
|---|---|---|
| `NO_COLOR` | CLI | Disables automatic ANSI colour when set (any non-empty value) |
| `TERM=dumb` | CLI | Disables automatic ANSI colour |
| `WAYLAND_DISPLAY`, `WAYLAND_SOCKET`, `XDG_RUNTIME_DIR` | GUI | Locate the Wayland compositor |
| `DISPLAY` | GUI | Locate the X11 server |
| `WIRE_DEBUG=1` | GUI | Write backend/setup diagnostics to stderr with a `[wire gui]` prefix |
| `WIRE_SNAPSHOT_GROUPS` | `gui --snapshot` | `all` or comma list of `hw,storage,net,tty,fs,audio,modules,aliases` |
| `WIRE_SNAPSHOT_SELECT` | `gui --snapshot` | Node ID to select (also enables its group if needed) |
| `WIRE_SNAPSHOT_FLOW` | `gui --snapshot` | `all`, `data` or `info` |
| `WIRE_SNAPSHOT_ISOLATE=1` | `gui --snapshot` | Turn Isolate on |
| `WIRE_SNAPSHOT_LINKED=1` | `gui --snapshot` | Turn Linked on; **may be combined with `ISOLATE=1`** |
| `WIRE_SNAPSHOT_SPACING` | `gui --snapshot` | Spacing factor, clamped to `0.40`–`2.50` (default `1.60`) |
| `WIRE_SNAPSHOT_OVERLAY` | `gui --snapshot` | `help`, `upstream` or `downstream` |
| `WIRE_SNAPSHOT_SCALE=2` | `gui --snapshot` | Render at 2× pixel density |

Snapshot variables are ignored unless `wire gui --snapshot FILE` is used. They
are applied in the order groups/flow/spacing → select → isolate → linked →
overlay, so both selector flags work together.

Example:

```sh
WIRE_SNAPSHOT_GROUPS=storage \
WIRE_SNAPSHOT_SELECT=blk:sda \
WIRE_SNAPSHOT_LINKED=1 \
WIRE_SNAPSHOT_ISOLATE=1 \
wire gui --snapshot /tmp/isolated-sda.png --width 1440 --height 900
```

`WIRE_SNAPSHOT_SPACING=1.4` changes the layout spacing; the GUI footer and help
show the normal defaults (`1.60×`).

## Troubleshooting

| Symptom | Cause / fix |
|---|---|
| `no display found` | Set `WAYLAND_DISPLAY`/`XDG_RUNTIME_DIR` or `DISPLAY`, or run `wire gui --backend x11` under Xwayland/Xorg |
| Wayland fails, window does not appear | Run with `WIRE_DEBUG=1 wire gui --backend wayland`; compositor must offer `wl_compositor` ≥ v4, `wl_shm` and `xdg_wm_base`. Try `--backend x11` |
| GUI window is forced wider than requested | Minimum width is 1120 logical pixels; X11 also clamps to the screen size and leaves room for window decorations |
| No audio nodes | `pw-dump`/`pactl` missing, server not running for this user, or PipeWire/PulseAudio not accessible; core ALSA/sysfs audio still appears if present |
| No IP addresses or routes in a container | `NETLINK_ROUTE` blocked and `ip` missing/disabled. Install `iproute2` or allow netlink; `--no-commands` disables the `ip` fallback |
| `wire info` says multiple objects match | Use an exact node ID (`blk:sda`), full `/dev` path, UUID, IP or mountpoint shown in the candidate list |
| Piped report has no colour | `auto` mode disables ANSI when stdout is not a TTY. Use `--color always` |
| `wire --format json` includes aliases despite `--no-aliases` | Expected: `--no-aliases` affects text output only |
| `wire export` files missing | Check the positional `DIR`/`--dir` argument and permissions; each written path is reported on stdout |
| Snapshot env vars do nothing | They only apply together with `wire gui --snapshot FILE` |
| TUI shows “needs at least 70×16 cells” | Enlarge the terminal; the TUI refuses to draw an unusable layout below that size |
| Some serial/OVS/other namespace data missing | Usually permission-related; WIRE lists explicit warnings in the report/JSON |

## Limits and caveats

- “All devices” means every device class and `/dev` node discoverable from
  readable sysfs/procfs/devfs data plus optional userspace helpers. Devices
  hidden by permissions, kernel modules not exposing metadata, or closed
  firmware/kernel interfaces cannot be listed.
- WIRE inspects the current mount and network namespace only. veth peers in
  other namespaces appear as placeholder nodes such as `if2 (other netns)`;
  `nsfs` mounts for Docker netns are listed under mounts.
- Open vSwitch internal ports need OVSDB read access; without it a warning is
  shown and only physical slaves mapped to `ovs-system` are linked.
- Routes are stored in each interface's `routes` attribute; only **default**
  routes become graph nodes (a router can have hundreds of routes).
- A kernel driver that is built-in rather than a loaded module is shown on the
  device but does not become a module node.
- Filesystem probing relies on udev/kernel metadata and readable superblocks.
  An unlabelled filesystem on an unmounted block device may not be identified;
  mounted filesystems are still listed from mountinfo.
- The relevant closure is directional (outgoing closure ∪ incoming closure),
  not an arbitrary-direction walk; see
  [What “relevant closure” means](#what-relevant-closure-means).
- Linked/Isolate counts and layouts depend on the active flow lens. A closure
  around a highly connected object can be large; use Fit/zoom, a narrower lens
  or Isolate alone.
- WIRE is a snapshot of the live system at collection time. Use Reload / `r` or
  run it again after hardware, mount or network changes.
- The GUI is single-window and mouse/keyboard driven; there is no settings file
  and no persistent user configuration.
- Snapshot/debug environment variables only apply to `gui --snapshot`.

## FAQ

**Does WIRE need root?** No. Root exposes more kernel metadata and some helper
output, but the map works unprivileged with warnings.

**Does WIRE change my system?** No. It reads sysfs, procfs, devfs, netlink and
runs read-only optional helpers; Export writes files only to `wire-export/` or
the directory you choose.

**Why do some aliases appear as nodes?** Every naming mapping is a first-class
object with an `info` edge (`alias of`) to its target, so you can walk upstream
from a device to see all its names or downstream from an alias to resolve it.

**What is the difference between Linked and Isolate?** Linked shows the
transitive relevant closure (and, in the GUI, is additive to enabled groups).
Isolate alone shows only direct neighbours and suspends group/view filters.
Together they show only the full closure.

**Can I use the outputs in scripts?** Yes — `wire --format json` for structured
data, `wire info --format json` for one object, and `--no-commands` for
deterministic subprocess behaviour. `WIRE_*` snapshot variables are meant for
documentation and tests, not production automation.

**Where do I report bugs or request features?**
[GitHub issues](https://github.com/phedders/wire/issues).
