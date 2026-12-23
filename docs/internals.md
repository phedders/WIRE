# WIRE internals

This document describes how WIRE is put together for maintainers and
contributors: the data model, collection pipeline, collector behaviours, rank
and layout algorithms, renderers, CLI dispatch, and the GUI/TUI/backend
implementations. It intentionally records invariants and known caveats that are
easy to miss when changing code.

For build/test workflow and extension checklists see
[Development](development.md). For user-visible behaviour see the
[User guide](user-guide.md).

## Contents

- [Architecture overview](#architecture-overview)
- [Data model](#data-model)
- [Collection pipeline](#collection-pipeline)
- [Collectors](#collectors)
- [Ranks and layout](#ranks-and-layout)
- [Renderers](#renderers)
- [CLI dispatch](#cli-dispatch)
- [GUI architecture](#gui-architecture)
- [TUI architecture](#tui-architecture)
- [Performance and concurrency](#performance-and-concurrency)
- [Invariants checklist](#invariants-checklist)
- [Known internal caveats](#known-internal-caveats)

## Architecture overview

```
                 /sys  /proc  /dev  /run/udev  netlink  helpers
                                    │
                                    ▼
                    internal/collect.Collect(opts)
                       collector.run() in fixed order
                                    │
                                    ▼
               internal/model.Graph { Nodes, Edges, Summary }
                                    │
              layout.AssignRanks(g) │ (longest-path ranks)
                                    │
        ┌───────────────────────────┼───────────────────────────┐
        ▼                           ▼                           ▼
 internal/render             internal/gui                internal/tui
 text / JSON / DOT /     UI + software renderer +    Bubble Tea model,
 Mermaid (CLI, info,     Wayland or X11 backend       Lip Gloss views
 export)                 (snapshot too)
```

Design rules:

- **Collect once, view many:** collectors build a single `model.Graph`; every
  front-end consumes it. `layout.AssignRanks` is called after collection by the
  CLI, GUI and TUI entry points so ranks live on `Node.Rank` and are shared.
- **No global state:** the collector is a struct created per run; the GUI/TUI
  hold their own state around the graph.
- **CGO-free:** the production binary uses only pure-Go dependencies and
  embedded fonts.
- **Deterministic output:** sorted traversal, stable IDs and de-duplicated
  edges keep tests, JSON and screenshots stable.

## Data model

Package `wire/internal/model` (`model.go`).

### Constants

- `Version = "1.0.0"` — binary/report generator version.
- `FormatVersion = 1` — JSON schema version.
- Groups: `hardware`, `storage`, `network`, `tty`, `filesystem`, `audio`,
  `modules`, `naming`; canonical order in `GroupOrder`, display names in
  `GroupTitles`.
- Edge classes: `ClassData = "data"`, `ClassInfo = "info"`.
- Flow lenses: `FlowAll = "all"`, `FlowData = "data"`, `FlowInfo = "info"`.

`GroupForKind(kind)` maps a node kind to a default group. Collectors usually
set `Group` explicitly, but `AddNode` fills it via `GroupForKind` when omitted.

### Node

```go
type Node struct {
    ID       string            `json:"id"`
    Kind     string            `json:"kind"`
    Group    string            `json:"group"`
    Label    string            `json:"label"`
    Title    string            `json:"title,omitempty"`
    Subtitle string            `json:"subtitle,omitempty"`
    Status   string            `json:"status,omitempty"`
    Rank     int               `json:"rank"`
    Attrs    map[string]string `json:"attrs,omitempty"`
}
```

- `ID` is the stable key. Prefixes by domain include `pci:`, `usb:`,
  `platform:`, `blk:`, `pv:`, `vg:`, `fs:`, `mnt:`, `swap:`, `net:`, `addr:`,
  `route:`, `netns:`, `tty:`, `alsa:`, `pwdev:`, `pwnode:`, `pulse:`, `jack:`,
  `btdev:`, `mod:`, `alias:`, plus class prefixes from `devscan`
  (`drm:`, `input:`, `hidraw:`, `char:`, `thermal:`, `gpio:`, `leds:`,
  `hwmon:`, `power:`, `rfkill:`, `watchdog:`, `rtc:`, `tpm:`, `accel:`, `mei:`,
  `bsg:`, `scsi-generic:`, `dma-heap:`, `ptp:`, `pps:`, …).
- `Kind` is specific (`disk`, `part`, `dm`, `lv`, `lvm-pv`, `lvm-vg`, `md`,
  `loop`, `zram`, `bcache`, `fs`, `mount`, `swap`, `netdev`, `address`,
  `route`, `veth-peer`, `netns`, `tty`, `alsa`, `alsa-pcm`, `pw-device`,
  `pw-node`, `pulse-node`, `jack-port`, `btdev`, `module`, `alias`, `pci`,
  `usb`, `platform`, `chardev`, `drm`, `input`, `hidraw`, …).
- `Label` is the short display name; `Title` the longer description;
  `Subtitle` the compact meta line under labels; `Status` drives status colour
  (`active`, `inactive`, `down`, `unbound`, `loaded`, `mounted`, `suspended`,
  `degraded`, …).
- `Attrs` is a string map rendered in curated order by `SortedAttrKeys` (a
  priority list for common keys, then alphabetical). `AttrDisplayName` maps keys
  to human labels and title-cases unknown `snake_case` keys.
- `Rank` is computed by `layout.AssignRanks`, not by collectors.

### Edge

```go
type Edge struct {
    From  string `json:"from"`            // upstream
    To    string `json:"to"`              // downstream
    Label string `json:"label,omitempty"` // human edge label
    Class string `json:"class"`           // data | info
    Kind  string `json:"kind,omitempty"`  // machine edge type
}
```

Edge `Kind` values include `pci-parent`, `usb-controller`, `usb-parent`,
`platform-parent`, `hardware`, `partition`, `lvm-pv`, `lvm-vg`, `lvm-lv`,
`dm-slave`, `md-member`, `filesystem`, `mount`, `mount-parent`, `swap`, `luks`,
`netns`, `master`, `lower`, `veth`, `address`, `route`, `ovs-port`,
`module-dep`, `module-provides`, `alsa`, `pw-device`, `pw-node`,
`pw-alsa-pcm`, `pw-link`, `jack-port`, `pulse-card`, `pulse-endpoint`,
`pulse-stream`, `bt-audio`, `bt-link`, `alias`, `vt`, `pty`,
`console-memory`, `drm-connector`, `input-handler`, `rfkill-control`, …

### Graph

`Graph` holds exported snapshot fields (`FormatVersion`, `Generator`,
`GeneratedAt`, `Hostname`, `Kernel`, `OS`, `UID`, `IsRoot`, `Nodes`, `Edges`,
`Warnings`, `Sources`, `Summary`) and unexported indexes:

- `nodeByID map[string]*Node`
- `outEdges`, `inEdges map[string][]*Edge`
- `edgeSeen map[string]bool`

Operations:

| Method | Behaviour |
|---|---|
| `New()` | Empty graph with `FormatVersion`, `Generator = "wire "+Version`, timestamp and initialized indexes |
| `AddNode(n)` | Requires non-empty ID; fills default group/attrs; if the ID exists, merges non-empty fields and attrs into the existing node; otherwise appends |
| `SetAttr(id,k,v)` | Sets an attr on an existing node |
| `AddEdge(from,to,label,class,kind)` | Ignored for empty IDs, self-loops or missing endpoints; defaults class to `data`; dedupe key is `from\x00to\x00class\x00label`; appends and indexes |
| `Alias(id,label,title,category,target,detail)` | Adds an `alias` node in group `naming` with `alias`/`category` attrs and an `info` edge `alias of` to `target` |
| `Warn(format,args...)` | Appends a unique warning string |
| `Source(s)` | Appends a unique source string |
| `Finalize()` | Sorts nodes (group order → kind → ID) and edges (from → to → class → label), rebuilds indexes, recomputes `Summary` |
| `Node(id)` | Index lookup; lazily reindexes if needed |
| `OutEdges` / `InEdges` | Adjacency slices |
| `Upstream(id,flow)` / `Downstream(id,flow)` | Neighbours matched by `FlowMatch`, sorted by group → label (lowercase) → ID |
| `NeighborCounts(id,flow)` | Raw upstream/downstream counts in a lens |
| `Search(q)` | Scored search, see below |
| `FlowMatch(e,flow)` | `data` → class data; `info` → class info; default true |

`Finalize` computes `Summary`: node/edge counts, data/info edge counts,
`ByGroup`, `ByKind`, warning count, root flag. (`CollectedIn` exists in the
struct as `omitempty` but is not populated by normal collection.)

### Search and matching

- `Node.Match(q)` lowercases the trimmed query and checks ID, kind, group,
  label, title, subtitle, status, and every attr key and value.
- `Graph.Search(q)` scores each match: `100` exact label or ID, `60` label
  prefix, `40` label substring, `25` title substring, otherwise `1`; ties sort
  by ID ascending. Empty query returns nil.

## Collection pipeline

Package `wire/internal/collect` (`util.go`).

### Options and collector state

`Options`:

- `Root` — alternate filesystem root (default `/`), mainly for tests. All
  filesystem reads go through root-aware helpers (`c.p`, `c.read`, `c.glob`, …).
- `CommandTimeout` — per optional helper timeout (default 4 s).
- `DisableCommands` — forbid optional helper execution.

`collector` carries the graph, root, options and per-subsystem bookkeeping
maps (udev properties/symlinks by major:minor, loaded modules and `modInfo`,
block info by dev and sysfs name, filesystem nodes, block→fs map, mounts by ID,
PCI/USB node sets, net info by ifindex, TTY nodes by dev, ALSA card nodes,
char-device nodes by major:minor, alias dedupe set, root device major:minor).

### Run order

`Collect(opts)` creates the collector, calls `run()`, and returns the finalized
graph. `run()`:

1. Fills hostname, kernel release, UID, `IsRoot`, OS pretty name from
   `/etc/os-release` (root-aware).
2. Records core sources (`/sys`, `/proc`, `/dev`) and optional udev data.
3. Warns if non-root.
4. Runs collectors in this fixed order:
   1. `collectModules`
   2. `collectHardware`
   3. `collectBlock`
   4. `collectFilesystems`
   5. `collectNetwork`
   6. `collectTTY`
   7. `collectAudio`
   8. `collectDevAndSysfs`
   9. `linkModules`
   10. `finalize` (fills empty titles, ensures attrs maps, calls `g.Finalize`)
5. Returns the graph.

The order is a dependency chain: block devices need hardware nodes to attach
to; filesystems need block info and mounts; modules link to all devices after
they exist; `/dev` aliases resolve against nodes created by earlier collectors.

### Helper execution

`runCmd(name,args...)` and `haveCmd(name)`:

- return “commands disabled” when `DisableCommands` is set **or** `Root != "/"`;
- look up the helper on `PATH`, run it with `CommandTimeout`, kill it and return
  an error on timeout;
- output is captured and parsed by subsystem code (`ip -j`, `pw-dump`, `pactl`,
  `ovs-vsctl show`).

Collection is strictly sequential in one goroutine; helper commands are
synchronous with a timeout.

## Collectors

### Modules (`modules.go`)

- Reads `/proc/modules` (warns and returns if unreadable).
- Creates `mod:<name>` nodes (group `modules`, kind `module`, status `loaded`)
  with size/refcount/state/dependency attrs and `sysfs`/`requires`/`used_by`.
- Dependency edges are `mod:dependency → mod:module` (`provides`, data).
- `driverModule`, `driverFromPath`, `moduleForDriver`, `usbDeviceModules`
  resolve driver symlinks under `/sys/bus/*/drivers/<drv>/module`,
  `/sys/class/*/<drv>/module`, or loaded-module name variants.
- `moduleForFSType` maps filesystem types to loaded modules; `virtualNetModules`
  maps virtual interface kinds to modules (`bridge`, `bonding`, `vlan`, `veth`,
  `wireguard`, `tun`, …).
- `linkModules()` runs last: builds reverse dependency attrs (`used_by`), then
  for every non-module node collects provider modules from attrs and kind rules
  (PCI/USB/platform drivers, block/NVMe/MMC/virtio drivers, `dm_mod`/`dm_crypt`
  for DM/LVM, `md_mod`, loop/zram, netdev drivers and virtual kinds, TTY
  serial/pty/vt modules, filesystem modules, ALSA drivers, class-device
  drivers) and adds `mod:<m> → node` data edges labelled `drives` or
  `implements`.

### Hardware (`hardware.go`)

- Scans `/sys/bus/pci/devices/*` and `/sys/bus/usb/devices/*` (skipping
  interface entries with `:`), creating `pci:<addr>` and `usb:<name>` nodes.
- PCI nodes include vendor/device/class/class name/subsystem IDs/IRQ/NUMA/
  driver/module/modalias/sysfs. PCI class names come from a lookup table; parent
  edges (`PCI bridge`) follow the nearest PCI ancestor in the real sysfs path.
- USB nodes follow the hub chain (`usbN` root hubs and `N-M[.P]` devices),
  linking to the parent PCI controller (`USB controller`) or parent USB device
  (`USB port`); interface drivers contribute module links and the device title.
- Platform devices (`ensurePlatform`) attach to parent PCI/platform nodes where
  discoverable.
- `attachHardware(nodeID, deviceRel, label)` resolves a functional device's
  sysfs device symlink to the deepest PCI/USB/platform hardware node, creating
  hardware nodes on demand, and adds a data edge (`hardware` / more specific
  label) from hardware → functional node. This is how disks, netdevs, TTYs,
  audio cards and class devices hang off the physical bus tree.

### Block, LVM, DM and MD (`block.go`)

1. Loads udev database from `/run/udev/data/b<major>:<minor>`: `E:` properties
   (unescaping `\xNN`) and `S:` symlink names.
2. Reads every `/sys/class/block` entry into `blockInfo`: name, major:minor,
   size, ro/removable, filesystem/label/UUID/sub-UUID/part UUID/part label/part
   number/diskseq, model/serial/WWID, bus/path, sysfs, hardware path, DM
   name/UUID/type, slaves/holders, mountpoints, bcachefs member info.
   `parseLVMName` splits DM names into VG/LV, treating doubled hyphens as
   literal hyphens.
3. Creates block nodes:
   - `kind` disk / part / dm / lv / md / loop / zram;
   - partition edges `parent → part` (`partition`);
   - DM edges `slave → dm` (`maps`) and MD member edges (`RAID member`);
   - hardware attachment for whole disks;
   - `/dev` naming aliases (block device nodes, `/dev/disk/by-*`, mapper, etc.).
4. LVM pass (`collectLVM`): iterates sorted names, groups LVM LVs by VG,
   creates `pv:<pv-uuid>` nodes for LVM2_member devices (including inactive
   ones), `vg:<vg>` nodes, and edges `PV → VG` (`belongs to`) and
   `VG → LV` (`allocates`); adds slave/DM edges for non-LVM mappings.
5. MD pass (`collectMD`): ensures array membership edges from slaves to arrays.

Stable ordering is enforced by sorting block names and LVM names before
creating nodes/edges so labels/attr values do not depend on map iteration.

### Filesystems, mounts, swap and fstab (`filesystems.go`)

1. `fsFromBlock` inspects each block device (mounted or not), skipping
   `LVM2_member`, `linux_raid_member` and `swap`. Supported fstypes create or
   reuse filesystem nodes:
   - bcachefs and btrfs are grouped as multi-device filesystems keyed by
     filesystem UUID (falling back to device name for bcachefs when unlabeled);
     later members reuse the node and add `member of` edges;
   - LUKS containers link to their `dm-crypt` mapping (`unlocked by`);
   - regular filesystems create `fs:<fstype>:<uuid-or-key>` nodes with
     `block → fs` (`filesystem`) edges.
2. `collectBcachefsSysfs` reads `/sys/fs/bcachefs/<fs-uuid>/dev-*` to add
   members not labelled by udev, annotate member UUID/index/label/state/
   durability/data_allowed/bucket data and create filesystem nodes from the
   kernel registry when needed.
3. `collectMounts` parses `/proc/self/mountinfo`: creates `mnt:<mount-id>`
   nodes for every mount (block, virtual, overlay, FUSE, network), resolves
   block-backed filesystems (including anonymous multi-device pseudo devices
   via source path/major:minor), creates filesystem nodes from mountinfo when
   no udev label exists, links `fs → mount` (`mounted at`) and
   `parent mount → mount` (`submount`), and records options, propagation,
   root, shared/master, fs ID and fstab annotations.
4. `collectSwaps` reads `/proc/swaps`, creates `swap:` nodes linked from their
   backing block node (`swap area`).
5. `collectFstab` parses `/etc/fstab`, annotates matching mounts/filesystems
   and creates pending `fstab` entries for configured but unmounted targets.
6. `refreshFilesystemNodes` recomputes subtitles/attrs for filesystems and
   member blocks.

### Network (`network.go`)

- Primary source is rtnetlink (`AF_NETLINK`, `NETLINK_ROUTE`) dumps of links,
  addresses and routes, parsed into `netInfo` per ifindex.
- If netlink fails (common in sandboxes/containers), falls back to
  `ip -j link/addr/route` (when helper commands are allowed), then to sysfs-only
  discovery (`collectNetworkSysfs`), which still builds interfaces, hardware
  attachments and names but cannot provide addresses/routes.
- Each netdev gets a `net:<name>` node and hardware attachment through its
  sysfs device; virtual kinds are derived from uevent/ARPHRD/flags (bridge,
  bond, vlan, veth, wireguard, tun/tap, dummy, loopback, …).
- Edges: netns `contains`, master/slave (`master`), lower/upper (`lower`, e.g.
  VLAN → parent), veth peer links (placeholder `veth-peer` node for peers in
  another namespace).
- `addNetAddressesAndAliases`: creates address nodes (`addr:<if>:<cidr>`,
  kind `address`) and `netdev → address` edges, default-route nodes
  (`route:…`, `default route` edge) while storing all routes in attrs, and
  naming aliases for alternate names, MAC addresses and `ifalias` (`info`
  alias-of edges). MAC aliases may point at multiple interfaces; altname/MAC
  aliases are de-duplicated via `aliasSeen`.
- `ovs.go` optionally runs `ovs-vsctl show` and adds OVS bridge/port edges;
  without OVSDB permission it records a warning while physical slaves still map
  to `ovs-system`.

### TTY and serial (`tty.go`)

- Scans `/sys/class/tty` and `/proc/tty/driver/serial` (best-effort; often
  root-only), `/proc/consoles`, `/dev/pts` and `/proc/*/fd` for PTY users.
- Creates serial (`ttyS*`, `ttyUSB*`, `ttyACM*`, `ttyAMA*`, …), console, virtual
  console grid (`console → tty0 → tty1…N`, active VT marked), `/dev/tty`,
  `ptmx` and PTY nodes (`pty` edge `ptmx → pts/N`).
- Attaches serial ports to hardware via sysfs device symlink and records UART
  type/port/IRQ/clock/line, driver and module attrs.
- PTY users are best-effort from readable process fd links; other users'
  processes may be unreadable unprivileged.

### Audio (`audio.go`)

- **ALSA:** parses `/proc/asound/cards` metadata and `/sys/class/sound` cards,
  PCM devices (playback/capture), control/hw/raw-MIDI/OSS-compat interfaces,
  sequencer and timer. Creates `alsa:cardN` and `alsa:dev:…` nodes, attaches
  cards to hardware, and links cards → PCMs with labels such as `controlC0`,
  `pcmC0D0p`, etc.
- **PipeWire** (optional `pw-dump`): parses JSON objects, creates
  `pwdev:<id>` devices, `pwnode:<id>` nodes, links ALSA cards ↔ devices,
  ALSA PCMs ↔ nodes, devices → nodes (`provides`), node-to-node links
  (`pw-link`), ports as attrs, and JACK ports exposed through PipeWire
  (`jack:<id>`, `JACK port` edges). Bluetooth audio devices link through
  `btdev:` nodes to adapters.
- **PulseAudio / PipeWire-Pulse** (optional `pactl`): parses cards, sinks,
  sources, sink-inputs and source-outputs; matches to existing PipeWire nodes
  where possible (annotating PulseAudio index/state/volume/default), creates
  `pulse:<type>:<id>` nodes for pure PulseAudio endpoints/streams, links cards
  and endpoints, and adds stream edges in signal direction (application stream
  → sink; source → recording stream).
- PulseAudio annotations are best-effort and skipped when no server is
  reachable for the current user.

### `/dev` and extra sysfs classes (`devscan.go`)

- `collectSysfsClasses` walks a fixed map of sysfs class names
  (`classKind`): `drm`, `graphics`, `input`, `hidraw`, `video4linux`, `leds`,
  `hwmon`, `power_supply`, `bluetooth`, `rfkill`, `watchdog`, `rtc`, `i2c-dev`,
  `scsi_generic`, `bsg`, `tpm`, `tpmrm`, `accel`, `mei`, `dma_heap`, `ptp`,
  `pps`, `lirc`, `rc`, `backlight`, `thermal`, `spidev`, `spi_master`,
  `typec`, `usbmisc`, `uio`, `wwan`, `nd`, `ppdev`, `printer`, `nvme-generic`,
  and dedicated handlers for DRM and input.
- DRM creates card/render nodes and display connectors (`connector` edges from
  card to connector).
- Input creates logical input devices first, then handlers (`eventN`,
  `mouseN`, `jsN`, `mice`) with `event interface`/handler edges.
- GPIO chips come from `/sys/bus/gpio/devices/gpiochip*` (legacy
  `/sys/class/gpio` only holds control files).
- Generic class nodes get kind-specific metadata from uevent/attrs, attach to
  hardware when a sysfs device link exists, and record drivers/modules.
- `collectDev` recursively walks `/dev`:
  - block device nodes link by major:minor (or resolve symlinks) and add
    hard-link aliases if they are not the primary path;
  - character nodes resolve to an existing TTY/audio/class node by
    major:minor or name; uncovered nodes become `char:<name>` (or grouped
    pseudo-families such as `char:vcs`, `char:cpu-msr` with a `devices` attr);
  - symlinks become alias nodes (`addAliasNode`) pointing at the resolved
    target;
  - grouped families keep repetitive devices compact.
- `/dev` aliases carry `category`, `alias`, `target` and optional `detail`
  attrs and use `info` `alias of` edges.

## Ranks and layout

Package `wire/internal/layout` (`layout.go`). Shared by the GUI; rank values
also appear in JSON and DOT/Mermaid ordering.

### Constants

`NodeW=204`, `NodeH=48`, `GapX=78`, `GapY=16`, `Margin=40` (logical pixels).

### `AssignRanks(g)`

1. Reset all ranks to 0.
2. Build a data-only adjacency list for longest-path ranking: skip `info`
   edges, alias endpoints and self-loops; sort/dedupe adjacency.
3. DFS over non-alias nodes to find back edges (cycles); mark them so ranking
   remains acyclic. Dependencies/edges in cycles are ignored for indegree.
4. Kahn topological pass over non-back edges with a sorted queue: for each
   `u → v`, `v.Rank = max(v.Rank, u.Rank+1)`; this yields longest-path ranks
   from data sources.
5. Place alias nodes (`kind == "alias"`) recursively: an alias gets
   `min(target.Rank - 1)` over its `info` out-edges (aliases pointing at aliases
   recurse up to depth 8), or 0 if none. This puts aliases one column left of
   their target without stacking hundreds of aliases in the far-left column.

Ranks are computed on the **full graph**, so filtering never renumbers
columns or changes their meaning.

### `ComputeFilteredSpacing(g, groups, includeAliases, allow, spacing)`

Entry points: `Compute` (all groups/filter none), `ComputeFiltered`,
`ComputeFilteredSpacing`; spacing `<= 0` falls back to `1.0`.

1. **Visibility:**
   - if `allow != nil`, node must be in `allow`;
   - alias (`naming`) nodes are included only when `includeAliases` is true;
   - non-alias groups are unrestricted when `groups` is nil/empty, otherwise
     must be enabled.
   - Note: isolate passes `groups=nil, includeAliases=true, allow=set` so
     chips are bypassed; Linked-only passes enabled groups plus closure nodes
     as `allow` and `groups=nil, includeAliases=true`.
2. **Visible edges:** edges whose both endpoints are visible (data and info
   both count for column ordering).
3. **Compress ranks to columns:** collect used ranks, sort ascending, map rank
   → column index; empty columns vanish.
4. **Initial order in each column:** group order → kind → lowercase label → ID.
5. **Barycenter sweeps:** 10 iterations of forward sweep (sort each column by
   average predecessor position, stable fallback index) and backward sweep
   (average successor position). Positions are per-column row indexes.
6. **Coordinates:** `gapX = 78*spacing`, `gapY = 16*spacing`. Every column is
   vertically centred relative to the tallest column:
   `x = Margin + col*(NodeW+gapX)`,
   `y = Margin + (maxH-colH)/2 + row*(NodeH+gapY)`.
   `W = 2*Margin + cols*NodeW + (cols-1)*gapX`,
   `H = 2*Margin + maxH`, `Columns`, `MaxRank = highest used rank`, `Visible`.
   Empty graph returns size 900×620.

Spacing affects only gaps; node dimensions are fixed. Re-layout is triggered by
the GUI `layoutKey` when any input to visibility changes.

## Renderers

### Text (`render/text.go`)

- `Text(g, TextOptions)` — sections controlled by `Sections` (empty = all):
  header/legend/summary; STORAGE FLOW; NETWORK FLOW; TTY & SERIAL FLOW; AUDIO
  FLOW; FILESYSTEMS; MOUNTS; DEVICE-MAPPER MAPPINGS; KERNEL MODULES; ALIAS & NAME
  INDEX; NOTES & WARNINGS; sources.
- Tree sections use `textTree` with `visited` de-duplication, depth handling,
  compact virtual-console grids and wrapped alias lists (`--width`).
- `TextOptions`: `Color`, `Width`, `ShowAliases`, `Sections`, `HeaderOnly`.
- ANSI colour is 24-bit (`38;2;r;g;b`) via `textPainter`; group colours come
  from `GroupColor` and glyphs from `KindGlyph`.
- `Detail(g, n, color)` renders one node for `wire info`: label, title, meta,
  subtitle, curated attrs, UPSTREAM and DOWNSTREAM neighbour lists with
  `[data]`/`[info]` and edge notes.

### JSON (`render/json.go`)

`JSON(g)` is `json.MarshalIndent(g, "", "  ")` plus trailing newline. Because
`Graph` exposes the snapshot fields and indexes are unexported, the JSON shape
is exactly the public model. Nodes/edges are already sorted by `Finalize`.

### DOT (`render/dot.go`)

`DOT(g)` emits a `digraph wire` with `rankdir=LR`, a dark theme, group-coloured
node borders via `GroupColor`, alias nodes dashed/violet, inactive/down/unbound
nodes dotted, tooltips with title/kind/ID/status, data edges solid and info
edges dashed pink. Edge `id` encodes `from->to:kind`. Node labels include label
plus truncated subtitle (`runeTruncate`).

### Mermaid (`render/mermaid.go`)

`Mermaid(g)` emits `flowchart LR`, a dark `%%{init}%%` block, node IDs
`n0…nN` assigned in graph order, HTML labels (`<b>label</b><br/><small>sub</small>`),
`%% node nN = <id>` comments, data arrows `-->|label|`, info arrows
`-.->|label|`, group `classDef`s and `class` assignments. `mermaidEscape`
escapes `&<>"`, newlines to `<br/>`, and `|` to `&#124;`.

## CLI dispatch

`cmd/wire/main.go`:

- `main` → `run(args)` → `os.Exit`.
- `run` handles top-level `help`/`--help`/`-h`, `version`/`--version`, and
  subcommands `export`, `info` (aliases `show`, `inspect`), `tui`, `gui`/`window`,
  `report`/`map`; otherwise treats args as a report invocation.
- `collectGraph(root, noCommands, timeoutSec)` calls `collect.Collect` then
  `layout.AssignRanks`.
- `autoColor` honours `NO_COLOR`, `TERM=dumb`, and checks stdout is a character
  device for `auto`.
- `normalizeFormat` accepts aliases and maps unknown to `""`.
- `renderFormat` dispatches to renderers; `writeOutput` handles stdout/`-` and
  creates parent dirs.
- `cmdReport` parses flags with `flag.NewFlagSet` (flags must precede
  positionals), rejects unexpected positionals, builds `TextOptions`, renders
  and writes.
- `cmdExport` parses flags, takes optional positional `DIR` (overrides `--dir`),
  builds the wanted format set, creates the directory and writes in fixed order
  `text, json, dot, mermaid` with extensions `.txt`, `.json`, `.dot`, `.mmd`,
  printing each absolute path and byte count.
- `cmdInfo` parses flags, requires a query (joins remaining args with spaces),
  calls `matchNodes`, handles exact/partial/ambiguous matches:
  - exact matches on ID, label, device path (`/dev/...` or bare), kernel, DM
    name, title or attr title, mountpoint, UUID, part UUID, PV UUID, address or
    MAC;
  - partial attr matches on `uuid`, `partuuid`, `address`, `mac`, `mountpoints`,
    `pv_uuid`, `dm_uuid`;
  - fallback to `g.Search`.
  Multiple matches with exactly one exact match resolve to it; otherwise list
  candidates and exit 3. Output is text detail or a JSON `{node, upstream,
  downstream, warnings}` object; neighbours use `FlowAll`.
- `cmdGUI` and `cmdTUI` (`cmd_gui.go`, `cmd_tui.go`) parse flags, convert to
  package `Options`, and map errors to exit code 1.

## GUI architecture

Package `wire/internal/gui`.

### Files and flow

- `backend.go` — `run(opts)`: collects with `collect.Options`, calls
  `layout.AssignRanks`, handles `SnapshotPath` via `runSnapshot`, otherwise
  chooses a backend (`wayland`/`wl`, `x11`/`x`, `auto`). Auto tries Wayland if
  `WAYLAND_DISPLAY` or `WAYLAND_SOCKET` is set, then X11 if `DISPLAY` is set.
  `WIRE_DEBUG=1` logs timings, globals, configure state and backend errors.
- `ui.go` — `UI` state and logic (no OS/display calls).
- `render.go` — draws a frame from state and registers hit regions; returns
  `*image.RGBA`.
- `theme.go` — palette and group/kind helpers.
- `fonts.go` — embedded font loading, measuring/wrapping/fitting, software
  `canvas` raster primitives (blended rectangles, rounded rects/strokes,
  anti-aliased lines/Beziers/dashes, polygons, arrowheads, clipped text).
- `wayland.go` — Wayland client/buffers/input; `xkb.go` — XKB parser;
  `x11.go` — X11 backend.

### UI state

`UI` fields (see `ui.go`):

- graph/options; logical `width,height`; `scale` (device pixel ratio);
- `groups map[string]bool`; `flow`; independent `isolate` and `linked`;
  `spacing` (default `spacingDefault = 1.60`, range `spacingMin=0.40` ..
  `spacingMax=2.50`, snap `0.05`);
- `selected`, hover fields; search query/focus/matches/index; 30-entry history;
- computed `lay *layout.Result`, `layKey`, `view {scale,tx,ty}`, `viewReady`;
- hit regions `hits`, inspector hit/scroll state;
- `chooser`, `helpOpen`, `closed`, drag state (canvas pan or spacer slider),
  last pointer position, status, `lastRefresh`, fonts, `snapshot`, `debug`,
  trail nodes/rects.

`NewUI(g, opts)` loads embedded fonts, applies defaults (size 1440×900 if
unset, `FlowAll`, spacing 1.60, default groups HW/Storage/Net/TTY/FS/Audio on,
Mods/Aliases off, or Aliases off if `InitialNoAliases`), applies snapshot-only
env overrides (groups, flow, spacing), chooses an initial selection (snapshot
`WIRE_SNAPSHOT_SELECT` or root `/` mount or first visible), builds the layout
and centres the selection. Snapshot mode also applies overlay env. `Resize`
clamps to a minimum width and updates size/scale, then layouts.

### Layout keys and filter modes

`layoutKey()` = enabled group key + spacing, plus:

- if `isolate`: `|isolate:<selected>` + `:linked` when linked + `|flow:<flow>`;
- else if `linked`: `|linked:<selected>|flow:<flow>`.

`rebuildLayout(resetView)` recomputes only when `lay` is nil or the key changed:

- normal: `ComputeFilteredSpacing(g, groups, includeAliases, nil, spacing)`.
- isolate: `groups=nil`, `includeAliases=true`,
  `allow = isolateSet()` (selected + direct Upstream/Downstream neighbours in
  the lens), or `relevantSet()` when linked is also on.
- linked only: `allow` = all enabled-group nodes (plus aliases when the alias
  chip is on) union `relevantSet()`; call with `groups=nil`,
  `includeAliases=true`.

`relevantSet()` computes the directional closure in the active lens:
downstream traversal via `OutEdges` to fixpoint, then a fresh upstream
traversal via `InEdges` to fixpoint, starting at `selected`. `isolateSet()`
takes selected plus direct `Upstream`/`Downstream` in the lens.
`isolateLinkedCount` counts unique direct neighbours (valid before/after
isolation); `relevantCount = len(relevantSet)-1`;
`isolatedScopeCount`/`isolatedScopeLabel` choose `relevant` when Linked is on,
else `linked`.

`toggleIsolate` and `toggleLinked` are independent and never clear each
other. Turning Isolate off refits/centres the result; turning Linked off keeps
Isolate if active and refits direct links; otherwise it preserves selection by
enabling the selected object's group chip if needed.

### Rendering and hit-testing

`Render()` allocates an RGBA image at `width*scale × height*scale`, wraps it in
a `canvas{scale}`, resets hit regions, then paints in order:

1. canvas/background grid, edges, cards, trail/breadcrumb, legend;
2. header (logo, title/bacronym, host info, buttons);
3. toolbar (chips, selectors, flow segments, search, zoom controls);
4. inspector (kind tile/status/title/meta/flow buttons/isolate button/note/
   attrs/neighbour rows) with clipping and scroll;
5. footer (status, spacing slider, hints);
6. chooser and help overlay last (modal hit region closes help on any click).

Every interactive element calls `addHit(rect, action, arg, idx)` while drawing;
`hitAt` searches `hits` in reverse paint order so overlays win. `runAction`
dispatches actions (`actSelect`, `actJump`, `actUp`, `actDown`, `actIsolate`,
`actLinked`, `actSpacing`, `actChoose`, `actChooserClose`, `actGroup`,
`actAllGroups`, `actFlow`, `actZoomIn/Out`, `actFit`, `actSearchFocus/Clear`,
`actBack`, `actReload`, `actExport`, `actHelp/HelpClose`, `actClose`).

The canvas paints edges with Bezier curves (solid for data, dashed for info)
and arrowheads, highlights selected node/neighbours and their edges, labels
highlighted edges, and draws cards with kind glyphs, labels/subtitles, status
dots and group accents. The inspector is scrollable via `inspScroll` clamped to
`inspMax`; `PgUp`/`PgDn` are TUI-only.

### Events and input

`HandleEvent(ev)` routes resize/close/key/down/up/motion/wheel/enter/leave.
`handleKey` handles help/chooser/search capture modes first, then normal keys
(`q`, `?`, `/`, `Esc` with order search → Isolate → Linked, `Backspace`, `u`,
`d`, `f`, `i`, `l`, `a`, `[`, `]`, `\`, `0`, `+`/`=`, `-`, `r`, `e`, `Enter`,
arrow pan, `Home`). `handleDown` dispatches hit actions, otherwise unfocuses
search/closes overlays or starts canvas drag. `handleMotion` drags the slider
or pans. `handleWheel`:

- chooser open → move highlight (wheel up = index-1);
- pointer over inspector → `inspScroll -= delta*54` (clamped);
- pointer over canvas → Shift pans horizontally; otherwise zoom at pointer
  using `1.13^delta`.

Wheel convention: **positive delta = wheel up / away from user** (scroll up,
zoom in). Wayland's `wl_pointer.axis` vertical value is positive when scrolling
down, so `waylandWheelStep` negates vertical values and marks horizontal axis
with `horizontal=true` and keeps its direction. Values are normalized to
±3 max, with a minimum magnitude of 0.35 for sub-step events. X11 maps button 4
to positive and button 5 to negative.

### Snapshot mode

`runSnapshot(g, opts)` builds `NewUI`, applies `WIRE_SNAPSHOT_SCALE=2`, renders,
then applies state changes in this order, re-rendering after each:

1. `WIRE_SNAPSHOT_SELECT` (if valid node) via `selectNode(sel,false,true)`;
2. `WIRE_SNAPSHOT_ISOLATE=1` via `toggleIsolate`;
3. `WIRE_SNAPSHOT_LINKED=1` via `toggleLinked`;
4. `WIRE_SNAPSHOT_OVERLAY` (`help`, `upstream`, `downstream`).

Groups/flow/spacing were already applied in `NewUI`. PNG is written to the
snapshot path (creating parent dirs) and the process exits.

### Wayland backend (`wayland.go`)

Pure-Go implementation over a Unix socket to the compositor:

- **Wire codec:** `wlMsg` builds requests (`uint`, `int`, `fixed` Q16.32,
  `newID`, `str` with padding, `array`); `wlConn` tracks object IDs, callbacks,
  globals, buffers and an input buffer/FD queue. `roundtrip` sends `wl_display.sync`
  and dispatches until the callback fires; the main loop uses `pollRead` and
  `readAvailable`/`dispatch` to process events and ancillary FDs.
- **Globals:** binds `wl_compositor` (requires version ≥ 4, caps at 6),
  `wl_shm`, `xdg_wm_base` (caps at 7), optional `wl_seat` (caps at 5),
  `wl_output` objects for scale fallback, and optional
  `wp_cursor_shape_manager_v1`.
- **Surface:** creates `wl_surface`, `xdg_surface`, `xdg_toplevel`; sets title
  and `app_id = "wire"`; sets min size 1120×620; initial empty commit triggers
  configure. `applyConfigure` handles `xdg_surface.configure` +
  `xdg_toplevel.configure`, updates window size/scale, calls `UI.Resize` and
  marks redraw. If no configure arrives in the initial roundtrip, it falls back
  to the requested/minimum size.
- **Shm buffers:** buffers are created with `memfd_create` + `ftruncate` +
  `mmap`, wrapped in `wl_shm_pool`/`wl_buffer`, and pooled (max 3 live
  buffers). `present()` finds a free buffer of the right pixel size, calls
  `UI.Render`, converts RGBA → BGRA/opaque (little-endian XRGB8888 layout as
  written), attaches and damages the whole surface (with buffer scale), and
  commits. `wl_buffer.release` marks a buffer free; when none is free the loop
  retries on a short poll timeout. Stale buffers are destroyed on resize.
- **Scaling:** `wl_surface.set_buffer_scale` and buffer dimensions follow
  `scale`; `preferred_buffer_scale` (compositor ≥ v6) and `wl_output` scales
  update it through `changeScale`, which reallocates buffers and resizes UI.
- **Pointer:** enter/leave/motion/button/axis/frame handling; pointer coordinates
  are converted from surface logical pixels; buttons map to `EvDown`/`EvUp`;
  axis events normalize through `waylandWheelStep` and pass physical Shift
  state. `updateCursor` requests cursor-shape-v1 shapes (`default`, `pointer`,
  `text`, `grabbing`) or falls back to a software arrow cursor surface.
- **Keyboard:** `wl_keyboard.keymap` (XKB text) is parsed by `xkb.go` into
  keycode→keysym tables plus modifier state from `wl_keyboard.modifiers`;
  `waylandKey` maps evdev keycodes + Shift/Ctrl/Caps/AltGr to canonical key
  names and runes; `repeat_info` is accepted but repeat is left to the
  compositor/host. `EvKey` is delivered to the UI.
- **Quit:** closing the window or UI `Close()` breaks the loop; buffers and fd
  are released.

### X11 backend (`x11.go`)

- Connects with `xgb.NewConn()`, reads setup/default screen, selects a 24-bit
  TrueColor visual (32 bpp) and scanline padding.
- Clamps initial size to at least 1120×520, not exceeding the screen width or
  screen height minus 60, with a 480 px minimum height.
- Creates the window with background/border pixel `0x000b1020`, selects
  exposure/structure/key/button/pointer/enter/leave events.
- Sets `WM_PROTOCOLS`/`WM_DELETE_WINDOW`, `_NET_WM_NAME` (UTF8_STRING),
  `WM_NAME`, `WM_CLASS` = `wire\x00wire`, and `_NET_WM_PID`.
- Creates a GC; opens the X `cursor` font and creates default/pointer/text
  glyph cursors (68/60/152) when possible.
- Maps the window, builds `NewUI`, resizes/rebuilds for the real size.
- Keyboard: reads `GetKeyboardMapping`; translates keycodes/keysyms (including
  shifted symbols, keypad, arrows/Home/End/PageUp/PageDown/Backspace/Tab/
  Return/Escape/Delete, etc.) into `Event`s; tracks Shift/Ctrl for rune case
  and shortcut keys.
- Frame upload: `PutImage` `ZPixmap` in horizontal strips sized to stay below
  the core maximum request size (xgb does not enable BIG-REQUESTS), converting
  RGBA to the server's image byte order. Checks each strip and logs errors with
  `WIRE_DEBUG`.
- Input: `ButtonPress` 1 = down, 4/5 = wheel +1/−1, 2/3 middle/right not used;
  `ButtonRelease` = up; motion/enter/leave forwarded; `ConfigureNotify`
  resizes UI and triggers redraw; `Expose` redraws; `ClientMessage` with
  `WM_DELETE_WINDOW` closes.
- Event loop drains queued events with `conn.PollForEvent`/`WaitForEvent`,
  coalescing handling before rendering the next frame when dirty. Cursor shape
  follows UI hit/hover state.

## TUI architecture

Package `wire/internal/tui` (`model.go`, `tui.go`).

- `Options`: `Root`, `NoCommands`, `TimeoutSeconds`, `InitialNoAliases`.
- `run` collects, calls `layout.AssignRanks`, builds `tuiModel`, and runs a
  Bubble Tea program with `tea.WithAltScreen()`.
- `tuiModel` state: graph/options/dimensions/init duration; `tabIndex`,
  `showAliases`, `flow`, `isolate`, `linked`, `query`, `mode`
  (`normal`/`search`/`choose`/`help`); `selected`; `visible []*model.Node`;
  list/detail scroll offsets and detail max; chooser title/items/index; 30-entry
  history; status.
- Tabs (`tabs` slice): All, Storage, Network, TTY, Filesystems, Audio, Hardware,
  Modules, Aliases. `nodeAllowed(n)` applies tab group, alias visibility
  (`showAliases`) and query match.
- `tuiKindOrder` controls sort order inside a group (hardware roots, disks,
  partitions, PV/VG/LV, arrays, fs, mounts, swaps, network, tty, audio, module,
  alias).
- `rebuildList`:
  - Linked on (with selection): visible = `relevantSet()`, regardless of
    tabs/alias/query (focused list);
  - else Isolate on (with selection): visible = selected + direct
    `Upstream`/`Downstream` neighbours, regardless of filters;
  - else: nodes passing `nodeAllowed`.
  It sorts by group → kind order → lowercase label → ID, repairs the selection
  if it vanished, clamps scroll offsets, resets detail scroll and ensures the
  selected row is visible.
- `relevantSet` mirrors the GUI directional closure (outgoing closure ∪
  incoming closure in the active lens); `isolateLinkedCount` counts unique
  direct neighbours. When both Linked and Isolate are on, the Linked branch
  wins (closure, filters bypassed).
- `Update` dispatches `WindowSizeMsg` and `KeyMsg`; `ctrl+c` always quits;
  help/choose/search modes have dedicated update functions; otherwise
  `updateNormal`.
- Normal keys: selection movement (up/down/j/k/Home/End), PgUp/PgDn detail
  scroll, Tab/Shift+Tab cycle tabs, digits jump tabs (blocked by focus modes),
  `/` search (blocked by focus modes), `Esc` (clear query → exit Linked → exit
  Isolate), `f` flow, `l` Linked, `i` Isolate, `a` aliases (blocked by focus
  modes), `u`/`d` neighbour chooser, `Backspace` history, `r` refresh, `e`
  export, `?` help, `q` quit.
- `toggleLinked` on clears the query and enters the focused list; off keeps
  Isolate if active, otherwise adjusts the current tab/alias visibility so the
  selected object stays visible. `toggleIsolate` leaves view filters untouched
  (they are bypassed while active). Focus modes do not clear each other.
- `openChoose` builds `Upstream`/`Downstream` in the lens: none → status hint,
  one → jump, several → chooser mode. `jumpTo`/`goBack` push/pop history and
  rebuild the list.
- `View()` computes header/tab/context lines, a two-pane body (left list ~42%
  width clamped 34–76 columns; right detail/chooser/help), and footer hints plus
  status or trail. Selected rows use a dark highlight; group colours come from
  `render.GroupColor`; glyphs from `render.KindGlyph`.
- Detail pane shows kind glyph, label, status, kind/group/ID, wrapped
  title/subtitle, curated attrs, and upstream/downstream neighbour lists with
  `[data]`/`[info]` and edge labels. `flowTrail`/`bestDataPath` compute the
  longest data-only upstream path avoiding modules/netns for the footer trail.
- `export()` writes `wire.txt` (uncoloured, width 110, aliases per
  `showAliases`), `wire.json`, `wire.dot`, `wire.mmd` to `wire-export/`.
  `refresh()` re-collects and preserves selection/flow/focus modes.

## Performance and concurrency

- Collection is single-goroutine and mostly sequential file reads plus a few
  helper subprocesses limited by `--timeout`. On a typical workstation it
  completes in well under a second; `/dev` and sysfs class scans dominate.
- `/dev` walks use recursive sysfs-friendly routines and group repetitive
  character-device families to keep node counts manageable.
- The graph is small enough (thousands of nodes) for in-memory indexes and
  full layout recomputation; layout is O(iterations × edges + n log n) with 10
  barycenter sweeps. Layout recomputes only when `layoutKey` changes.
- GUI rendering is single-threaded CPU rasterisation into an `image.RGBA`.
  Wayland buffers are pooled (max 3 live) to avoid reallocating on every frame;
  X11 uploads strip-wise. Redraws happen on input/state change or buffer release
  while dirty.
- No shared mutable state exists between collectors, renderers and front-ends
  beyond the graph built before the UI starts. Reload/refresh replaces the graph
  on the UI goroutine (Bubble Tea update or GUI event loop).
- TUI search is a linear scan over nodes/attrs on each keystroke; graphs with
  thousands of nodes remain responsive.

## Invariants checklist

When changing code, preserve these:

- [ ] Every `AddEdge` endpoint exists and direction is upstream → downstream.
- [ ] Data vs info class is correct; flow lenses depend on it.
- [ ] IDs are stable and unique; later collectors merge by ID rather than
      duplicating objects.
- [ ] Node `Group` is set or derivable from `GroupForKind`; group order stays
      consistent across text, TUI tabs and GUI chips.
- [ ] Collection is deterministic: sort map keys/globs before creating nodes or
      edges.
- [ ] Optional helpers respect `DisableCommands`, `Root`, and `CommandTimeout`.
- [ ] Missing data yields warnings, not panics or aborted collection.
- [ ] `Finalize` is called once after all collectors; ranks are assigned by
      `layout.AssignRanks` after collection, not by collectors.
- [ ] `layoutKey` includes every input that changes visible nodes or spacing
      (groups, spacing, isolate/linked, selection, flow lens).
- [ ] Linked and Isolate remain independent toggles in both GUI and TUI;
      combined semantics are: only full closure, filters/chips suspended.
- [ ] Snapshot environment overrides are applied in documented order and only
      with `--snapshot`.
- [ ] Wheel delta sign is positive = wheel up / zoom in / scroll up for both
      backends.
- [ ] UI help text, README, guides, snapshot captions and tests match the
      behaviour.
- [ ] `CGO_ENABLED=0 go build` still produces a static binary.

## Known internal caveats

- **Relevant closure direction:** `relevantSet()` in both GUI and TUI computes
  outgoing reachability from the selected object and incoming reachability from
  the selected object separately. It does **not** alternate directions, so an
  alias pointing at a downstream descendant is not included unless it is
  reachable via the upstream side. This is intentional and documented in the
  user guide, but worth knowing when reasoning about counts.
- **Ranks ignore info edges** except for alias placement one column before the
  target (recursive alias chains capped at depth 8). Cyclic data edges are
  broken by DFS back-edge detection; other cycles are handled by the Kahn pass's
  residual nodes (they keep rank 0 if never enqueued).
- **Layout barycenter uses all visible edges** (data and info), while ranks are
  data-driven.
- **`--no-aliases` affects text only.** JSON/DOT/Mermaid always include alias
  nodes/edges. GUI export always writes text with aliases; TUI export text
  follows current alias visibility.
- **GUI export ignores current filters and spacing:** it exports the full
  in-memory graph (uncoloured text width 110, all renderers), not the visible
  subset.
- **X11 uses a 1× logical frame** (no automatic HiDPI scaling), while Wayland
  supports compositor buffer scales and `preferred_buffer_scale`.
- **Wayland relies on compositor keymap text** for non-US layouts; if the keymap
  is missing, the built-in evdev-to-ASCII map is used. Text input focuses the
  inline search; there is no IME/preedit support.
- **X11 PutImage strips:** xgb does not negotiate BIG-REQUESTS, so frames are
  split into horizontal strips sized under the core maximum request; very large
  windows still work but upload in more requests.
- **Routes:** only default routes become nodes; all routes live in interface
  attributes. Cross-netns peers are placeholders.
- **No persistent settings:** window size, groups, flow lens and spacing reset
  on each launch except within a session (Resize/Reload preserve state).
- **Snapshot env variables are debug-only** and intentionally not exposed as
  normal GUI flags; normal runs ignore them.
- **Text/DOT/Mermaid output can be large** (thousands of nodes, hundreds of
  aliases): DOT/Mermaid renderers include everything; use `--format json` and
  tooling for very large subsets, or `--sections`/`--no-aliases` for text.
