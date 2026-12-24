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
- [Git snapshot store](#git-snapshot-store)
- [Extra command data](#extra-command-data)
- [Pager integration](#pager-integration)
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
- **Shared view budget:** `internal/viewlimit` applies the automatic 120-object
  slice (selected/priority first, fair round-robin across groups) used by the
  GUI, TUI and Web UIs.
- **No global state:** the collector is a struct created per run; the GUI/TUI
  hold their own state around the graph.
- **CGO-free:** the production binary uses only pure-Go dependencies and
  embedded fonts.
- **Deterministic output:** sorted traversal, stable IDs and de-duplicated
  edges keep tests, JSON and screenshots stable.

## Data model

Package `wire/internal/model` (`model.go`).

### Constants

- `Version = "1.9.0"` (var; overridden at build time by `-ldflags -X wire/internal/model.Version=<version>`) — binary/report generator version.
- `FormatVersion = 1` — JSON schema version.
- Groups: `hardware`, `boot`, `services`, `processes`, `openfiles`,
  `virtualization`, `storage`, `network`, `sockets`, `tty`, `filesystem`,
  `audio`, `modules`, `packages`, `naming`;
  canonical order in `GroupOrder`, display names in `GroupTitles` (`Boot &
  BIOS` for `boot`, `Services` for `services`, `Processes` for `processes`,
  `VMs & Containers` for `virtualization`, `Sockets` for `sockets`, `Open Files`
  for `openfiles`, `Packages` for `packages`).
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
- Boot/BIOS kinds (all group `boot`): `bios`, `system`, `baseboard`, `chassis`,
  `boot` (boot mode), `efi-entry`, `bootloader`, `boot-entry`, `kernel`. IDs:
  `bios:0`, `system:1`, `baseboard:2`, `chassis:3`, `boot:mode`,
  `boot:efi:<4-hex>`, `boot:loader:grub`, `boot:loader:systemd-boot`,
  `boot:grub:<n>`, `boot:sd-boot:<n>`, `boot:kernel`, `boot:kernel:<release>`.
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
`module-dep`, `module-provides` (hardware → module → logical), `alsa`, `pw-device`, `pw-node`,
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
| `RemoveEdge(from,to,kind)` | Removes matching edges (kind optional) and rebuilds indexes; returns count. Used when module chains replace direct hardware shortcuts |
| `ReverseEdges(kind)` | Flips `from`/`to` for all edges of `kind` and rebuilds indexes; used by `--flip-module-chain` on `module-provides` edges |
| `Subgraph(allow)` | Deep-copies allowed nodes/attrs and edges with both endpoints allowed into a finalized graph; nil allow means all. Used by GUI/TUI export-visible view |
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
   5. `collectDMI` (inside `boot.go`)
   6. `collectBoot` (inside `boot.go`)
   7. `collectNetwork`
   8. `collectTTY`
   9. `collectAudio`
   10. `collectSystemd`
   11. `collectDevAndSysfs`
   12. `linkNVMeNamespaces` (controller char device → namespace disk/generic)
   13. `linkModules`
   14. `finalize` (fills empty titles, ensures attrs maps, calls `g.Finalize`)
5. Returns the graph.

The order is a dependency chain: block devices need hardware nodes to attach
to; filesystems need block info and mounts; boot/BIOS needs mounts, filesystems
and block partitions for ESP/root/bootloader links; NVMe controller character
nodes are linked to their namespace devices after devscan; modules link to all
devices after they exist; `/dev` aliases resolve against nodes created by
earlier collectors.

### Helper execution

`runCmd(name,args...)` and `haveCmd(name)`:

- return “commands disabled” when `DisableCommands` is set **or** `Root != "/"`;
- find the helper via `PATH`, then common administrative directories
  (`/usr/sbin`, `/sbin`, `/usr/local/sbin`, `/usr/bin`, `/bin`) — needed for
  `dmidecode`/`ovs-vsctl` on non-root `PATH`s;
- run it with `CommandTimeout`, kill it and return an error on timeout;
- capture stdout (`runCmd`) or stdout+stderr (`runCmdCombined`, used by
  `dmidecode`/`efibootmgr` to detect permission errors);
- subsystem code parses the output (`dmidecode`, `efibootmgr -v`, `ip -j`,
  `pw-dump`, `pactl`, `ovs-vsctl show`).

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
- `nodeModules(n)` collects the loaded modules associated with a node from
  attrs and kind rules (PCI/USB/platform drivers, block/NVMe/MMC/virtio
  drivers, `dm_mod`/`dm_crypt` for DM/LVM, `md_mod`, loop/zram, netdev drivers
  and virtual kinds, TTY serial/pty/vt modules, filesystem modules, ALSA
  drivers — falling back to the attached hardware's driver for legacy ALSA
  names such as `HDA-Intel` → `snd_hda_intel` — and class-device drivers).
- `linkModules()` runs last. Direction is always **physical hardware → driver
  module → logical node**:
  1. Builds reverse dependency attrs (`used_by`).
  2. **Physical bus nodes** (`pci`, `usb`, `platform`) point at their driver
     modules: `hw → mod:<m>` label `driver`; all other nodes with a module get
     `mod:<m> → node` label `provides`.
  3. Walks direct `hardware` (and `usb-controller`) attachment edges and
     replaces each with a module chain when modules exist on either side:
     - hardware module only: `hw → mod → node` (PCI → `snd_hda_intel` → ALSA);
     - logical module only: `hw → mod → node`;
     - both and different: `hw → hwmod → nodemod → node` (USB → `usb_storage`
       → `sd_mod` → disk);
     - same module on both sides: `hw → mod → node` (PCI → `nvme` → disk).
     The original shortcut edge is removed with `Graph.RemoveEdge` (which
     rebuilds adjacency indexes). Nodes with no loaded module keep their direct
     hardware edge (e.g. built-in `serial8250` TTYs).
  4. `usb-controller` edges are rewired the same way so PCI → `xhci_pci` → USB
     root hub. Hardware hierarchy edges (`pci-parent`, `usb-parent`,
     `platform-parent`) and logical-to-logical edges are left untouched.
- Module nodes are shared by all devices they drive: e.g. `sd_mod` is downstream
  of `usb_storage` and upstream of every `sd_mod` disk by design.
- **Optional flip:** `collect.Options.FlipModuleChain` (`--flip-module-chain`)
  makes `linkModules` finish with `g.ReverseEdges("module-provides")`, flipping
  every hardware→module and module→logical/provider edge to the reverse chain
  (ALSA → `snd_hda_intel` → PCI, disk → `sd_mod` → `usb_storage` → USB).
  Module dependency edges (`module-dep`) are left as dependency → module, and
  direct hardware edges for nodes with no loaded module are untouched. The
  option is plumbed through report/export/info, GUI and TUI options and is
  preserved on GUI Reload / TUI refresh.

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

### NVMe controller/namespace links (`nvme.go`)

`linkNVMeNamespaces` runs after devscan and before module linking. It indexes
NVMe controller character nodes (`char:nvme:nvme0`, `/dev/nvme0`) by their
resolved sysfs path/basename, then reads:

- `/sys/class/block/nvme0n1/device` → `.../nvme/nvme0`: adds a data edge
  `controller --namespace disk--> blk:nvme0n1` (kind `nvme-namespace`) and
  sets the disk's `controller` attribute;
- `/sys/class/nvme-generic/ng0n1/device` → same controller: adds
  `controller --generic namespace--> nvme-generic:ng0n1`.

The edge is independent of `--flip-module-chain`; module links still attach
both controller and namespace to the `nvme` driver module. This makes the
NVMe hierarchy (PCI → module → controller → namespace disk → partitions)
explicit and keeps `/dev/char/*` and `/dev/block/*` aliases pointing at the
right distinct nodes.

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
   root, shared/master, fs ID and fstab annotations. `addMountUsage` runs rooted
   `syscall.Statfs` on each mountpoint and adds `disk_size`, `disk_used`,
   `disk_available`, `disk_use_percent` (used / (used + available), like df)
   plus `inode_total`, `inode_used`, `inode_free`, `inode_use_percent` when the
   filesystem reports inodes; the compact usage summary is appended to the
   mount subtitle and displayed in the text MOUNTS table (`disk XX% (used/size)`
   and `inode XX% (used/total)`).
4. `collectSwaps` reads `/proc/swaps`, creates `swap:` nodes linked from their
   backing block node (`swap area`).
5. `collectFstab` parses `/etc/fstab`, annotates matching mounts/filesystems
   and creates pending `fstab` entries for configured but unmounted targets.
6. `refreshFilesystemNodes` recomputes subtitles/attrs for filesystems and
   member blocks.

### Boot and BIOS (`boot.go`)

Two methods run after filesystems:

**`collectDMI()`**

- Tries `dmidecode` via `runCmdCombined` (src `dmidecode (SMBIOS)`) and parses
  DMI types 0 BIOS, 1 System, 2 Baseboard, 3 Chassis into normalized attr maps.
- If `dmidecode` fails or is unavailable, reads `/sys/class/dmi/id/*` fallback
  fields (BIOS vendor/version/date, system/board/chassis identity, chassis
  type). Permission-denied sysfs reads are tracked.
- Creates `bios:0`, `system:1`, `baseboard:2`, `chassis:3` (group `boot`) with
  `access`, `dmi_source`, and (when limited) `notice` attrs. Limited DMI nodes
  get status `limited`, a `limited` subtitle suffix and a title mentioning
  sudo/root. Full dmidecode data gets status `active` and `access=full`.
- Emits one explicit warning/notice when limited:
  - dmidecode present but permission denied → "requires sudo/root access to
    read SMBIOS tables";
  - dmidecode missing → install dmidecode + run with sudo/root;
  - `--no-commands`/alternate root → dmidecode was not run.
- `sysfsDMI` reads only root-aware paths via `readSysFile`; `chassisTypeName`
  maps SMBIOS chassis numbers (35 = Mini PC, etc.).

**`collectBoot()`**

- Boot mode: detects `/sys/firmware/efi`, reads `fw_platform_size`,
  `fw_vendor`, parses `SecureBoot`/`SetupMode` EFI variables via
  `readEfiVarBool` (skips the 4-byte efivar attributes header) and creates
  `boot:mode`. Edge `bios:0 → boot:mode` (`firmware`) when BIOS exists.
- Running kernel: reads `/proc/cmdline` + `/proc/sys/kernel/osrelease`, parses
  `BOOT_IMAGE`, `root=`, `rootfstype`, `resume`; locates initrd files under
  `/boot`; creates `boot:kernel` with cmdline/image/initrd/root attrs. Edge
  `boot:mode → boot:kernel` (`boots`).
- Root link: `addRootInfoEdge` adds an **info** edge
  `kernel → root filesystem` (`boots root`) resolved from `UUID=`, `PARTUUID=`,
  `LABEL=`, `/dev/mapper/...`, or `/dev/...`. Using `ClassInfo` keeps the edge
  out of rank assignment, avoiding a rank cycle through `/boot`.
- EFI entries: tries `efibootmgr -v`; parses `BootCurrent`, `BootOrder`,
  `Timeout` and `BootXXXX[*] description<TAB>devicepath` lines, extracting
  `HD(...,GUID,...)` partition UUID and `.efi` loader path. If efibootmgr is
  unavailable/fails, `parseEFIVars` reads `BootCurrent`/`BootOrder`/`Timeout`
  and `BootXXXX-*` variables directly (UTF-16LE description, active bit,
  device-path walk to the HD node GUID). Creates `boot:efi:XXXX` nodes with
  active/current/order/partition/loader attrs, edges `boot:mode → entry` and
  `ESP filesystem or block partition → entry` via `targetForPartUUID`
  (`blockFS` preference). Warns when UEFI entries cannot be read either way.
- Bootloaders: `collectBootloaders` parses GRUB (`/boot/grub/grub.cfg`,
  `/boot/grub2/grub.cfg`, `/boot/efi/EFI/*/grub.cfg`) and systemd-boot
  (`loader/entries/*.conf`). `parseGRUBCfg` tracks `menuentry` blocks,
  `linux`/`initrd` lines, `set default=...`, recovery flags and root specs;
  entries with no kernel (`fwsetup`) are kept as menu entries without a kernel
  edge. Creates `boot:loader:*` and `boot:grub:N`/`boot:sd-boot:N` nodes, links
  `current EFI entry → loader` (`loads`) and `config filesystem → loader`
  (`bootloader files` via `fsForPath`), then `loader → entry` (`menu entry`).
- Kernels: each menu entry's kernel path is mapped to a release
  (`kernelReleaseFromPath`); entries for the running release reuse
  `boot:kernel`, other releases get `boot:kernel:<release>`. Edges
  `entry → kernel` (`boots`). If no bootloader is found, `boot:mode → kernel`
  is added as direct boot.
- `resolveRoot`/`specMatchesRoot` match root specs to filesystem nodes (by
  UUID/label/backing block) for root info edges.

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

### Systemd units (`systemd.go`)

`collectSystemd` reads unit files from `/usr/lib/systemd/system`,
`/lib/systemd/system`, `/run/systemd/system` and `/etc/systemd/system` in
increasing precedence (so `/etc` overrides `/run`, which overrides `/usr/lib`).
Recognized suffixes map to node kinds in group `services`: `.service`, `.socket`,
`.timer`, `.target`, `.mount` (`mount-unit`), `.automount`, `.swap`
(`swap-unit`), `.path` (`path-unit`), `.slice`, `.scope`, `.device`
(`device-unit`).

The INI reader has two forms: `parseSystemdUnitFileAll` keeps repeated
directives (multiple `ListenStream=`, `OnCalendar=`, `ExecStart=`, `Path*=`,
`Requires=` lines) and `parseSystemdUnitFile` collapses to the last value for
backward compatibility. The collector parses:

- **`[Unit]`** — Description, Requires, Requisite, Wants, BindsTo, PartOf,
  After, Before, OnFailure, OnSuccess, Upholds, Conflicts, JoinsNamespaceOf,
  RequiresMountsFor, Documentation, StopWhenUnneeded.
- **`[Install]`** — WantedBy, RequiredBy, Also, Alias, DefaultInstance.
- **`[Service]`** — ExecStart (all occurrences joined), ExecStartPre/Post,
  ExecStop, ExecReload, Type, Restart, User, Group, WorkingDirectory,
  Environment, RemainAfterExit, RuntimeMaxSec, WatchdogSec.
- **`[Socket]`** — all Listen* kinds (stream/datagram/sequential/FIFO/special/
  message-queue/netlink/USB), Accept, BindIPv6Only, Backlog, SocketMode,
  DirectoryMode, ReusePort, FreeBind, Transparent, Broadcast, PassCredentials,
  PassSecurity, MaxConnections, MaxConnectionsPerSource, KeepAlive, NoDelay,
  DeferAcceptSec, ReceiveBuffer, SendBuffer, IPTOS, IPTTL, PipeSize, Mark,
  FileDescriptorName, Service/Unit.
- **`[Timer]`** — every OnCalendar (repeated), OnActiveSec, OnBootSec,
  OnStartupSec, OnUnitActiveSec, OnUnitInactiveSec, AccuracySec,
  RandomizedDelaySec, Persistent, WakeSystem, RemainAfterElapse, Unit.
- **`[Path]`** — PathExists, PathExistsGlob, PathChanged, PathModified,
  PathDirectoryNotEmpty, DirectoryNotEmpty (formatted as `path_conditions`),
  MakeDirectory, DirectoryMode, Unit.
- **`[Mount]`/`[Automount]`/`[Swap]`** — What/Where/Type/Options, sloppy/lazy/
  force unmount, timeout/directory modes, swap priority/options, automount
  Where/TimeoutIdleSec.
- **Activation targets** — socket/timer/path units resolve their target from
  `Unit=` (or socket `Service=`), otherwise the same basename as `.service`.
  Explicit targets are created as placeholder unit nodes when needed;
  `trigger → target` edges use label `triggers`, `class=data`,
  `kind=systemd-trigger`.

On the live root with commands enabled it runs `systemctl list-units --all
--plain --no-legend --no-pager` and `systemctl list-unit-files --no-legend
--no-pager` to add runtime-only units and enrich
`load_state`/`active_state`/`sub_state`/`unit_file_state` and descriptions.
It then runs `systemctl show` with patterns for all eleven unit types and
properties (`MainPID`, `ControlGroup`, `Listen`, `Triggers`, `TriggeredBy`,
`Result`, `ExecMainStatus`, service Type/Restart/User/Group/WorkingDirectory,
socket Accept/counters, timer NextElapseUSecRealtime/LastTriggerUSec/Persistent,
mount Where/What/Options, Following, Unit, ...). `parseSystemctlShowUnits`
parses blank-line-separated `Key=Value` records preserving repeated keys (such
as `Listen=`); `parseSystemctlShowServices` remains as a compatibility wrapper
for the old service-only `MainPID`/`ControlGroup` summary. Runtime properties
fill node attrs (`n_accepted`, `n_connections`, `n_refused`, `next_elapse`,
`last_trigger`, `result`, `exit_status`, `listen`, `where`, `what`, ...) and
`Triggers`/`TriggeredBy` add missing trigger edges and `triggers`/`triggered_by`
attributes. If the all-type show query fails, the collector falls back to the
legacy `systemctl show '*.service'` query.

`*.wants` and `*.requires` directories add dependency edges alongside the
explicit `Requires`/`Wants`/`BindsTo`/`PartOf`/`WantedBy`/`RequiredBy` lists.
Edges are `dependency → unit` data edges (`kind=systemd-dep`, labels `requires`,
`requisite`, `wants`, `binds to`, `part of`) plus `systemd-trigger` edges from
sockets/timers/paths to their activated service. `.mount` units are linked to
the matching WIRE mount node by `parseSystemdMountPath` (`boot.mount` → `/boot`,
`-.mount` → `/`, `\x2d` escapes decoded) with `unit --mounts--> mount`
(`kind=systemd-mount`). Referenced dependencies without a unit file are created
as minimal unit nodes so edges remain valid. Node status is `active` for
active/activating/reloading, `degraded` for failed, otherwise `inactive`.

The text Services section (`textServices`) shows every unit with active/enabled
state, description, and type-specific summaries (listen addresses, timer
calendar/next elapse, path conditions, mount/swap What/Where, activated target,
trigger sources, non-success results and process counts).

### Process tree (`processes.go`)

`collectProcesses` walks numeric `/proc/<pid>` directories and reads `status`
(Name, State, PPid, Uid/Gid, Threads, VmRSS), `comm`, `cmdline`, the `exe`
symlink and `cgroup`. Usernames come from `/etc/passwd` with numeric UID
fallback. `/proc/<pid>/cgroup` is parsed for both cgroup v2 (`0::/path`) and
v1/hybrid (`N:name=systemd:/path`); the path and its last systemd-unit-like
component are kept.

Nodes are `proc:<pid>` (`kind=process`, group `processes`, label = command
name, status = state label, attrs `pid`/`ppid`/`comm`/`state`/`state_code`/
`uid`/`gid`/`user`/`command`/`exe`/`cgroup`/`systemd_unit`, optional `threads`
and human-readable `memory` RSS). Parent → child edges use label `child`,
`class=data`, `kind=process-tree`.

Unit ownership is resolved against systemd unit nodes of kind `service` or
`scope` in this order:

1. the last unit-like component of the process cgroup path, if that unit node
   exists (for example `/system.slice/ssh.service` → `ssh.service`);
2. the longest matching `control_group` prefix from `systemctl show` metadata
   (handles nested scopes and user-manager units);
3. the unit whose `main_pid` matches the PID (fallback when cgroup metadata is
   missing or restricted).

Each unit gets one `runs` (`class=data`, `kind=process-service`) edge to every
*root* process owned by that unit — a process whose parent is missing or owned
by a different unit. Descendants in the same unit are reached through the
process-tree edges rather than duplicate service edges. Units with owned
processes receive `process_count`. Collection is root-aware (`/proc` paths and
`/etc/passwd` go through the rooted helpers), so tests use a temporary root.
Processes that vanish or are unreadable are skipped.

### Hidden-module bridges (`internal/modbridge`)

`modbridge.Build` finds non-module → module(s) → non-module paths along
`module-provides` data edges in the current orientation; `Active(g, visible)`
returns synthetic `model.Edge{Kind:"module-bridge", Class:"data",
Label:"via <module>"}` edges when both endpoints are visible and every
intermediate module node is hidden. GUI (`displayEdges`/`displayFlowNeighbors`,
used by canvas drawing, selected-neighbour highlighting and inspector
Upstream/Downstream lists) and Web (`buildModuleBridges`/`activeBridgeEdges`,
used by layout adjacency, visible edges and inspector neighbour lists) enable
bridges only when the Modules group is off with isolation Off and Linked off.
Enabling Modules restores the explicit hardware → module → logical chain.

### Field filters (`internal/filter`)

`internal/filter` defines `Filter{Field, Display, Value, Whitelist}` and shared
matching: `Value(n, field)` reads pseudo-fields (`kind`, `group`, `status`,
`label`, `id`, `title`, `subtitle`) or `attr:<key>` attributes; `Match` compares
trimmed values case-insensitively; `Allowed` requires every whitelist filter to
match and rejects matching blacklist filters (missing fields fail whitelist but
survive blacklist). `AllowedSet(g, filters)` is the node-ID mask used by GUI
layout (`layout.ComputeFilteredSpacingWithFilter` extraAllow), `Signature`
participates in GUI `layoutKey`, and `Add`/`Remove`/`ToggleMode` provide editor
operations.

- **TUI:** right-click detail attribute hits (`detailLink.filter`) opens the
  whitelist/blacklist/editor/clear menu (`mode="filter"`, `updateFilterMenu`),
  right-click list rows opens a field chooser over pseudo-fields + attrs;
  `nodeAllowed` and the isolation/linked branch in `rebuildList` apply
  `filter.Allowed`; `F` opens `mode="filters"` editor (`updateFilterEditor`,
  `filterEditorLines`: toggle `w`/space, remove `d`/Del, clear `c`, Esc close);
  context line shows `filters: N`.
- **GUI:** `inspItem` carries `filterField/Display/Value`; attribute hit
  regions expose them for `handleRightClick` → `openFilterMenu`/`drawFilterMenu`
  (`actFilterMenuSelect` whitelist/blacklist/editor/clear); `filters` is applied
  in `rebuildLayout` via `filter.AllowedSet`, `layoutKey` includes its
  signature; header **Filters (N)** button and `F` open `drawFilterEditor`
  (`actFilterToggle`/`actFilterRemove`/`actFilterClear`/`actFilterEditorClose`).
- **Web:** `state.filters` is applied at the end of `computeVisible` via
  `applyFilters`; attribute table `contextmenu` opens `#filter-menu`
  (`openFilterMenu`: Whitelist/Blacklist/editor/clear); `#filter-modal` editor
  renders `#filter-list` with mode badges, toggle/remove/clear controls;
  header `#btn-filters` / `F` open it, status bar shows `Filters: N`.

### Clickable attribute references (`internal/refs`)

`refs.ResolveAttr(g, n, key, value)` resolves a single attribute value to a
referenced graph node. It is key-aware and prefers direct IDs, FD ownership
edges (`fd-mount`/`fd-fs`/`fd-device`), process PID fields, systemd unit
references (including dependency/relation fields), module/driver names,
network peer/master/netns, VG names, socket listen/path pairs, storage
`/dev/*` paths, device major/minor nodes, and mountpoints. Generic exact
matching over canonical identity/path attrs skips derived `fd`/`alias` nodes so
shared denormalized values (for example `/` or `/dev/dm-3` on thousands of FDs)
do not make a reference look ambiguous. Literal multi-value/comma/newline
attributes still return nil, keeping non-reference values plain text. TUI detail
rows, GUI inspector attribute items and Web attr-table rows use the same logic
to make attribute rows clickable (`actJump`/selected-node links); the
GUI/Web/TUI neighbor/upstream/downstream rows already use the same jump
behavior. Tests live in `internal/refs/refs_test.go` plus the TUI/GUI reference
click tests.

### Dynamic object budget (`internal/viewlimit`)

`viewlimit.Apply(nodes, limit, selected, priority)` keeps large views readable:
an effective limit (negative = unlimited, `0` = `DefaultLimit` 120, positive =
explicit cap; `NextLimit` adds `Step` 120 and returns `-1` once the total is
covered) selects a subset of the visible candidates. The selected object is
always kept, priority nodes (search matches and direct neighbours) are placed
first inside their group bucket, and remaining slots are filled round-robin
across groups in canonical order so huge groups such as Open Files or Sockets
cannot crowd out others. `Result` reports `Total`/`Shown`/`Hidden`/`Limit` and
the allowed-ID mask.

- **GUI:** `UI.nodeLimit` (0 auto, <0 all, >0 explicit) plus `limitTotal`,
  `limitShown`, `limitHidden` and `limitEffective`. `rebuildLayout` builds the
  scoped candidate list (groups, Linked, isolation, subsystem, filters),
  applies `viewlimit.Apply` with search matches/`directSet` as priority and
  intersects the allowed mask with the existing filter mask through the layout
  `extraAllow` argument. `layoutKey` includes `|limit:<nodeLimit>`;
  `setNodeLimit` invalidates/recomputes layout and `selectNode`/`goBack`/
  `chooseSearchMatch` force a layout when the selected node was hidden.
  `drawLimitBanner` draws the canvas **Limited / +120 / All / Auto** controls
  (`actLimitMore`/`actLimitAll`/`actLimitAuto`), mirrored by `n`/`N`.
- **TUI:** `tuiModel.nodeLimit` and the same `limit*` stats; `rebuildList`
  sorts candidates then applies `viewlimit.Apply` before assigning
  `m.visible`; `n`/`N` call `expandNodeLimit`/`toggleNodeLimitAll` and the list
  title shows `limit shown/total (n more)` or `all total (limit off, N auto)`.
- **Web:** `state.nodeLimit`/`state.limitInfo`; `computeVisible` wraps its
  isolation/linked/group/filter result in `applyNodeLimit`, a JS mirror of the
  shared resolver (selected kept, search/direct priority, group round-robin).
  `relayout` updates `#limit-banner` (`+120`, `All`, `Auto`) and global `n`/`N`
  keys call `expandNodeLimit`/`toggleNodeLimitAll`.

### Open file descriptors (`fds.go` + `internal/fds`)

`collectOpenFiles` runs after `collectSockets` and scans `/proc/<pid>/fd` for
every process node. It skips pseudo descriptors (`pipe:[`, `socket:[`,
`anon_inode`, `memfd:`, `eventfd:`, `signalfd:`, `timerfd:`, `pidfd:`, inotify)
and non-absolute targets, and caps at 64 FDs per process. Each remaining FD
becomes `fd:<pid>:<n>` (`kind=fd`, group `openfiles`, status `open`):

- **Attrs:** `fd`, `pid`, `path` (with trailing ` (deleted)` split into
  `deleted=yes`), `type` (regular file/directory/fifo/block device/char
  device/socket), `size` via rooted `os.Stat` of the target (block sizes fall
  back to the linked block node), `mode`, `modified`, `mountpoint`,
  `filesystem`, `device`, and `device_node` major:minor for device inodes.
- **Dependency resolution:** the longest matching mount node for the path is
  found; mounting edges to its upstream `fs` and then BFS upstream data edges
  to the first storage node produce the filesystem/backing device attributes.
  `/dev/...` FDs also resolve directly to block/hardware/tty nodes by `dev`.
- **Edges:** `process -> fd` (`process-fd`, label `holds open`),
  `mount -> fd` (`fd-mount`, `hosts open file`), `fs -> fd` (`fd-fs`),
  `device -> fd` (`fd-device`). The process gets `open_fd_count`.
- `internal/fds.ForNode` returns FD nodes for a process or for the processes
  linked to a `service`/`scope`/`container` (recursing `process-tree`), sorted
  by pid/path/fd. TUI detail lines, GUI inspector items and Web inspector
  sections render these rows; clicking a row selects the FD node so the normal
  upstream/downstream walk explores mount → filesystem → device. The text
  report adds an `openfiles` section (`textOpenFiles`).

### Network sockets (`sockets.go`)

`collectSockets` runs after `collectProcesses` and parses
`/proc/net/{tcp,tcp6,udp,udp6,raw,raw6,unix,netlink,packet}` into
`kind=netsocket` nodes in group `sockets` (`sock:<proto>:<inode>` IDs):

- **INET rows:** `/proc/net` local/remote hex addresses are decoded (IPv4
  byte-reversed, IPv6 per 32-bit word), ports/states mapped, uid resolved via
  `/etc/passwd`; attrs include `protocol`, `family`, `state`, `inode`,
  `local_address`/`local_port`, `remote_address`/`remote_port`, `uid`/`user`.
  UDP state `07` is `UNCONN`; TCP state `0A` is `LISTEN` and `06` is
  `TIME_WAIT`, etc. Labels show `tcp 127.0.0.1:8080` or `... → remote`.
- **UNIX:** parses flags/type/state/inode/path (including `@abstract`), attrs
  `socket_type` (stream/dgram/raw/rdm/seqpacket), `socket_flags`, `path`;
  `SO_ACCEPTCON` (flag `0x10000`) sets `LISTEN`, state `03` `CONNECTED`, else
  `UNCONN`.
- **Netlink/packet:** protocol number, PID/groups, packet type/proto/ifindex,
  UID and inode.
- **Ownership:** scans `/proc/<pid>/fd` symlinks (`socket:[inode]`) into
  inode → sorted PIDs, adds `process --owns socket--> socket`
  (`kind=process-socket`) edges, `owner_pids`/`owner_processes` and
  `process_count`, and copies uid/user from the first owner when missing.
- **Systemd socket units:** matches `listen_stream/listen_datagram/
  listen_sequential/listen` endpoint or UNIX path to socket nodes and adds
  `.socket` unit → socket `listens on` edges (`kind=systemd-socket`).

The text report has a `sockets` section (`textSockets`, aliases `socket`/
`netsockets`) listing protocol/endpoint, state, user and owner details.

### VMs and containers (`virtualization.go`)

`collectVirtualization` runs after `collectProcesses` and before
`collectDevAndSysfs`, so VM/container links can reference existing process,
storage and network nodes. All helpers are optional and run only on the live
root without `--no-commands`:

- **libvirt (`virsh`):** `virsh list --all` is parsed into domain
  name/id/state (`parseVirshList` skips rule and header lines and keeps
  shut-off domains); `virsh dumpxml NAME` is unmarshalled into
  `libvirtDomainXML` for UUID, domain type, OS type/arch, vCPUs, memory,
  title/description, disks, interfaces and graphics. Nodes are
  `vm:libvirt:<name>` (`kind=vm`, group `virtualization`, attrs include
  `runtime`, `state`/`status`, `uuid`, `domain_type`, `os_type`, `arch`,
  `vcpus`, `memory`, `disks`, `interfaces`). Links: QEMU process →
  VM (`runs`, `kind=vm-process`, matching `-name guest=<name>` or
  `-name <name>`), host block → VM (`VM disk`, `kind=vm-disk` for `/dev/...`
  sources), host netdev → VM (`VM interface`, `kind=vm-net` for target/bridge
  netdevs).
- **Docker:** `docker ps -a --no-trunc --format '{{json .}}'` is decoded as
  newline-delimited JSON objects; nodes are `container:docker:<name>` with
  `runtime=docker`, `container_id`, `image`, `command`, `state`/`status`,
  `ports`, `mounts`, `networks`, `size`, `created`.
- **Podman:** `podman ps -a --format json` (falling back to per-line
  `{{json .}}`) yields `container:podman:<name>` with the same common attrs
  plus `pod`/`pod_name`, `mounts` and formatted port mappings.
- **Incus/LXD/LXC:** `incus list --format json` and `lxc list --format json`
  (also `--format=json`) are decoded generically; `type=virtual-machine` uses
  `kind=vm`, containers use `kind=container`, IDs are
  `<kind>:<runtime>:<name>` for `incus`/`lxd`. Attrs capture state,
  architecture, project, location, profiles, ephemeral/created, selected
  config (`image.os`, `image.release`, `volatile.base_image`, limits/security),
  devices summary, state PID/processes/memory and IPv4/IPv6 addresses. Legacy
  `lxc-ls -f` adds `container:lxc:<name>` nodes (skipping names already added by
  LXD/Incus) with autostart/groups/IPs/unprivileged. Container PID/process
  cgroups (`.payload.<name>`, PID attr) link container → process
  (`runs`, `kind=container-process`); Incus VM PID links QEMU process → VM
  (`kind=vm-process`).
- **Shared links:** Docker/Podman process matching searches process `cgroup`
  and `systemd_unit` for the full container ID, falling back to the 12-char
  short ID; `addContainerProcessEdges` links only root processes of the
  container and sets `process_count`. Container networks matching host netdevs
  (including Docker `bridge`→`docker0` and Podman `podman`→`podman0`) add
  netdev → container (`container network`, `kind=container-net`). Command
  failures are recorded as warnings for available helpers; malformed JSON/XML
  is warned and skipped.

### Journal and syslog pager (`internal/logs` + front-ends)

`internal/logs` provides the shared log viewer used by TUI, GUI and web:

- `IsTarget(n)` is true only for Services-group nodes with kind `service` or
  `socket`; `UnitName(n)` reads `attrs["unit"]` (falling back to `unit:` ID
  label).
- `Journal(n)` runs `journalctl --no-pager --unit <unit> --lines 500` with
  `SYSTEMD_PAGER=cat`, `PAGER=cat`, `LC_ALL=C`, a 6-second timeout, combined
  stdout/stderr, and a helpful message if journalctl is missing/timeout/empty.
- `Syslog(n)` reads `WIRE_SYSLOG_PATH` (colon-separated) or
  `DefaultSyslogPaths` (`/var/log/syslog`, `messages`, `system.log`,
  `daemon.log`, `auth.log`, `user.log`), tails at most 16 MiB per file,
  matches case-insensitively with `SyslogTerms` (full unit, type-stripped base,
  template base/instance, ExecStart executable basename, skipping generic
  shells/interpreters), keeps the latest 500 matching lines and renders
  per-file `== path ==` sections.
- **First use:** `applyTUISettings`/`applyGUISettings` set `Options.firstUse`
  when the settings file is absent (or after `--reset-settings`); `newTUIModel`
  opens `mode="help"` with `firstUseHelp` and a quick-tour block at the top of
  `helpLines`, while `NewUI` sets `helpOpen`/`helpFirstUse` and `drawHelp`
  prepends a FIRST USE block. Closing clears the flag; `?` later opens regular
  help. Web shows `#firstuse-modal` on first load using `localStorage`
  `wire.firstUseSeen` and closes via button/backdrop/Esc.
- **TUI:** `J`/`S` (`J`/`shift+j`, `S`/`shift+s`) call `openLog("journal" |
  "syslog")`, setting `mode="logs"` and `logView`/`logLines`; right pane
  `logsDetailLines` renders header/subtitle/wrapped lines with scroll footer.
  `updateLogs` handles ↑↓/j/k, PgUp/PgDn, Home/End, J/S switch, Esc/q close;
  mouse wheel over the right pane calls `scrollLog`.
- **GUI:** `openLog` fills `logOpen`/`logKind`/`logView`; `drawLog` renders a
  modal pager with `extraMonoLines` and a scrollbar; `handleLogKey` mirrors the
  TUI keys/wheel, `actLogClose` backdrop/card close, and the normal keyboard
  handler routes uppercase `J`/`S` (plus `shift+j`/`shift+s`); `eventKey`
  canonicalizes shifted-letter backend events (`Key="j", Runes="S"` etc.).
  `actLogOpen` header buttons, inspector buttons for service/socket targets,
  and right-click menu entries open the pager directly.
- **Web:** authenticated `GET /api/logs?kind=journal|syslog&id=<node>` validates
  the node is a service/socket and returns `{kind,id,title,subtitle,content}`;
  the client adds top-bar and inspector **Journal**/**Syslog** buttons, a
  `#log-modal` pager overlay with Copy/Close, native scroll plus PgUp/PgDn/
  Home/End/arrow scrolling, Esc close, and uppercase `J`/`S` shortcuts; invalid
  targets show a short status-bar explanation.

### OS packages (`packages.go`)

`collectPackages` adds `kind=package`, `group=packages` nodes (`id` =
`pkg:<manager>:<name>@<version>:<arch>`, with `-N` collision suffix) for
installed OS packages:

- Debian/Ubuntu **dpkg** from `/var/lib/dpkg/status` and **opkg** from
  `/usr/lib/opkg/status` (control-file stanzas; only `Status` containing
  `installed` and not config-files; `Installed-Size` KiB converted to bytes).
- Alpine **apk** from `/lib/apk/db/installed` (`P/V/A/I/T/U/L/m/o` codes).
- Arch **pacman** from `/var/lib/pacman/local/*/desc` (`%NAME%`, `%VERSION%`,
  `%ARCH%`, `%DESC%`, `%SIZE%`, `%URL%`, `%LICENSE%`, `%INSTALLDATE%`).
- RPM-family via `rpm -qa --qf` plus optional `REQUIRENAME`/`FILENAMES`
  queries (optional helper; skipped with `--no-commands` or alternate `--root`;
  tab-separated name/version/arch/size/installtime/vendor/summary/sourcerpm).
- **Snaps** via `snap list` when available, enriched from
  `/snap/<name>/current/meta/snap.yaml` (name/version/summary/base/confinement/
  arch, revision/tracking/publisher/notes); falls back to scanning `/snap/*`
  metadata directories without commands. Base snaps become `requires`
  dependencies and the snap mount path is recorded as package content.
- **AppImages** from `.AppImage` files in `/opt` (including one level of app
  subdirs), `/usr/local/bin`, `/usr/bin` and user `Applications`, `AppImages`,
  `.local/bin`, `bin` dirs, plus `*.desktop` files whose `Exec`/`TryExec` points
  at an `.AppImage` (providing display name, comment, categories, icon and
  desktop entry path). Filename versions/arches are parsed and the AppImage
  path is stored as content. Desktop and directory scans are de-duplicated.
- **Language packages** (`langpkgs.go`, deduplicated by manager/name/version):
  - **pip** `.dist-info`/`.egg-info` metadata (`METADATA`/`PKG-INFO`, `top_level.txt`)
    under `/usr/local/lib{,64}/python*/{site,dist}-packages`, user
    `~/.local/lib/python*/...` and common virtualenv paths; `Requires-Dist`
    entries become dependency names.
  - **cargo** `.cargo/.crates2.json` (fallback `.crates.toml`) installs with
    binary names and source registry; contents point at `.cargo/bin/<bin>`.
  - **npm** global `node_modules/*/package.json` (including `@scope/name`)
    under `/usr/local/lib/node_modules` and user npm/yarn/bun global dirs;
    dependencies/optionalDependencies become dependency names.
  - **gem** `*.gemspec` specifications under `/usr/local/lib/ruby/gems/*`,
    `~/.local/share/gem/specs`, `~/.gem/ruby/*`; fields/filename fallback.
  - **composer** `vendor/composer/installed.json` (v1 array/v2 packages
    object) under `~/.config/composer`, `~/.composer`, `root` and
    `/usr/local/lib/composer`; `require` entries (excluding php/ext-*/lib-*)
    become dependencies.
  Contents/location attrs point at package metadata/binary/gem/module dirs for
  clickable mount inspection; all appear as `kind=package`, `group=packages`
  with their language manager attr.

Parsers extract package file lists (`Contents`) and dependency/provides names
(`parseDependencyNames` strips parentheses/version constraints, arch/capability
prefixes and invalid tokens): dpkg/opkg `.list` files under the info directory,
apk `F:`/`R:` entries and `D:`/`p:` lines, pacman `files` `%FILES%` and
`%DEPENDS%`/`%PROVIDES%`, rpm extra queries. `addPackages` stores up to
`maxPackageContents` (100) paths in attr `contents` with `contents_count` and
`contents_truncated=yes` when capped, sets `depends` to resolved installed
package names and adds dependency edges `dep -> package` (`label=requires`,
`kind=package-dep`, `class=data`), resolving both package names and virtual
Provides within the same manager.

Nodes expose attrs `manager`, `package`, `version`, `arch`, `status`,
`size`/`size_bytes`, `description`, `maintainer`, `source`, `url`, `license`,
`origin`, `installed`, `db_status`, `contents*`, `depends` and `provides`;
package names are sorted manager/name/version/arch. The text report renders
them in the `packages` section (`pkg`/`pkgs`/`dpkg`/`rpm`/`apk`/`pacman`
aliases accepted). `internal/packages` provides shared helpers used by the
GUIs/TUI/Web inspector: `Dependencies` (incoming `package-dep` nodes, with a
`depends` attr fallback), `Contents*` and `ContentsForNode` (resolves each
path to the deepest hosting `mount` node). Package inspectors render clickable
**Package dependencies** rows (jump to package) and **Package contents** rows
(jump to hosting mount); raw `contents`/`depends` attrs are hidden from the
generic attribute table in GUI/TUI/Web.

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
   - Note: isolation passes `groups=nil, includeAliases=true, allow=set` so
     chips are bypassed; Linked-only passes enabled groups plus closure nodes
     as `allow` and `groups=nil, includeAliases=true`.
   - **Alias target visibility:** when `groups` enables at least one non-alias
     group (normal GUI chips / TUI tabs), aliases are pruned unless their info
     target is visible, following alias chains iteratively. An alias-only view
     (only naming enabled) skips pruning and shows every alias as a naming
     index; allow-map views (isolation, Linked, subsystem `/dev/aliases`) also
     skip pruning because the allowed scope explicitly decides membership.
2. **Visible edges:** edges whose both endpoints are visible (data and info
   both count for column ordering).
3. **Compress ranks to columns:** collect used ranks, sort ascending, map rank
   → column index; empty columns vanish.
4. **Initial order in each column:** group order → kind → lowercase label → ID.
5. **Barycenter sweeps:** 10 iterations of forward sweep (sort each column by
   average predecessor position, stable fallback index) and backward sweep
   (average successor position). Positions are per-column row indexes.
6. **Intelligent tier spacing:** base gaps are `gapX = 78*spacing`,
   `gapY = 16*spacing`. Each tier (column, `n = len(cols[c])`) gets an adaptive
   multiplier:
   - `scale(c) = 1` when `n <= 8` (`densityThreshold`);
   - otherwise `scale(c) = min(2.30, 1 + 0.18*log2(n/8))` (`densityCap`,
     `densityGain`), so crowded tiers grow smoothly and huge tiers stay bounded.
   - The tier's vertical row gap is `tierGapY[c] = gapY*scale(c)`.
   - The horizontal gap between columns `c` and `c+1` is
     `gapX*max(scale(c), scale(c+1))`, giving fan-out/fan-in room around a
     crowded tier while sparse-to-sparse boundaries stay at the base gap.
   - `Result.AdaptiveScale` is the largest `scale(c)` (1 when none) and
     `Result.AdaptiveTiers` counts tiers with `scale > 1`.
7. **Coordinates:** every column is vertically centred relative to the tallest
   column:
   `colX[0] = Margin`, `colX[c] = colX[c-1] + NodeW + gapBetween(c-1,c)`,
   `colH(c) = n*NodeH + (n-1)*tierGapY[c]`,
   `x = colX[c]`, `y = Margin + (maxH-colH(c))/2 + row*(NodeH+tierGapY[c])`.
   `W = colX[last]+NodeW+Margin`, `H = 2*Margin + maxH`, `Columns`,
   `MaxRank = highest used rank`, `Visible`.
   Empty graph returns size 900×620 with `AdaptiveScale = 1`.

Spacing affects only gaps; node dimensions are fixed. The GUI spacing slider
sets the base `spacing` factor (0.40–2.50, default 1.60); adaptive scaling is
applied by the layout on top of it. Re-layout is triggered by the GUI
`layoutKey` when any input to visibility or base spacing changes. The layout
tests use sparse graphs where all tiers are at or below the threshold, so
existing base-gap expectations are unchanged.

## Renderers

### Text (`render/text.go`)

- `Text(g, TextOptions)` — sections controlled by `Sections` (empty = all; see
  `--sections`), including `services` (`textServices`: systemd units with
  active/unit-file state, descriptions and process counts), `processes`
  (`textProcesses`: indented PID tree with user/state/command/unit) and
  `virtualization` (`textVirtualization`: VMs/containers with runtime/state and
  image/resource/port summary; aliases `virt`, `vms`, `containers`):
  header/legend/summary; BOOT & FIRMWARE (`textBoot`: firmware/mode, EFI entries,
  bootloaders + menu entries, kernels, DMI identity, limited notice); STORAGE
  FLOW; NETWORK FLOW; TTY & SERIAL FLOW; AUDIO FLOW; FILESYSTEMS; MOUNTS;
  DEVICE-MAPPER MAPPINGS; KERNEL MODULES; SYSTEMD SERVICES & UNITS; PROCESS
  TREE; VIRTUAL MACHINES & CONTAINERS; ALIAS & NAME INDEX; NOTES & WARNINGS;
  sources.
- (`Text` header/legend/summary order follows `GroupOrder`; process nodes use
  the lime group colour and `❯` glyph.)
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

## Git snapshot store

Package `wire/internal/gitstore` (`gitstore.go`) implements the `git` output
format and `--git` history input using the `git` executable (no Git library or
CGO dependency).

### On-disk object format

`Encode(g)` splits a finalized graph into deterministic JSON files (plus
optional `extras/` files supplied via `WriteOptions.Extras`):

- `subsystems/<group>.json`: `format_version`, `group`, `title`, `nodes` and
  `edges` for that group. Nodes are sorted by ID; edges by
  From/To/Class/Label/Kind. Each edge is stored once under the group of its
  upstream (`From`) node (falling back to the downstream group, then `other`).
  Non-empty groups follow `model.GroupOrder`, then any extra groups sorted;
  filenames are sanitised to `[A-Za-z0-9_-]`.
- `snapshot.json`: `Manifest` with format version, generator, generated_at,
  hostname, kernel, OS, UID, is_root, warnings, sources, a freshly computed
  `Summary`, and a `subsystems` index (group, title, file, node/edge counts).
- optional `extras/manifest.json` and `extras/<id>.<ext>`: captured command
  outputs from `--extra-commands` (see below). Previous `extras/` paths are
  treated as snapshot-owned paths and stale files are removed when a new
  commit omits or shrinks them.
- `EncodeWithOptions(g, EncodeOptions{ExcludeGroups})` (used by
  `WriteOptions.ExcludeGroups`) parses group names/aliases via
  `ParseExcludeGroups` (canonical order from `model.GroupOrder`), drops
  excluded nodes and any edge with an excluded endpoint, writes no file for
  excluded groups, recomputes `Summary`/subsystems counts from the included
  data, and records `excluded_subsystems` in `manifest`. Stale excluded
  subsystem files are removed from new commits/worktrees like other snapshot
  paths.

### Exclusion policy (`config.go`)

`DefaultExcludeGroups` omits volatile runtime groups (`processes`, `openfiles`,
`sockets`). `GlobalConfigPath()` resolves `$XDG_CONFIG_HOME/wire/git.json` via
`os.UserConfigDir`; `LoadGlobalConfig`/`LoadRepoConfig` read JSON optional
fields `include`, `exclude`, `defaults`, `git_dir`, `git_branch`, `extra_commands` (unknown fields are rejected).
`LoadRepoConfig` reads `<repo>/wire-git.json` from the worktree, falling back to
`git show HEAD:wire-git.json` for bare repos; the config file is an unrelated
tracked file so `WriteSnapshot` preserves it across commits. `MergeConfig`
layers repository fields over global fields (explicit empty arrays clear an
inherited list). `ResolveExclusions` canonicalises names/aliases: a non-empty
`include` is a whitelist that supersedes the built-in defaults; otherwise all
groups minus defaults (unless `defaults:false`) minus `exclude`; `exclude`
always wins. In `cmd/wire`, `resolveGitExclusions` applies precedence CLI
`--git-exclude` (including explicit empty to disable) > repo config > global
config > defaults before `WriteSnapshot`. `configuredGitDir` reads the global
`git_dir` field (expanding leading `~` via `expandConfigPath`) and supplies the
destination for `wire --format git` when `--git-dir`/`--output` is absent, and
for `wire export --formats git` when `--dir`/positional `DIR` is absent.
`resolveExtraCommands` merges config `extra_commands` (repo overriding global;
explicit empty array clears) into `extras.Command` entries with source
`git-config` and line indices, then runs them with the configured timeout; an
explicit CLI `--extra-commands PATH` (or empty value to disable) overrides config
extras. `resolveGitBranch` applies the same precedence for
`git_branch`/`--git-branch`;
`ValidateBranchName` checks ref syntax and `WriteOptions.Branch` selects the
commit target (`HOSTNAME` resolves via `hostFQDN`, trimming any trailing dot,
passing through qualified names and using a short DNS CNAME/PTR lookup when the
hostname is unqualified).

`WriteSnapshot(repo, g, opts)`:

1. creates or validates the repository (missing/empty directories are
   initialised on branch `main`); with no explicit branch a detached HEAD is
   rejected; otherwise the requested branch is validated and used;
2. checks non-bare repositories for staged changes so they are never discarded
   or committed silently;
3. reads the target branch's parent tree (or the current `HEAD` when creating a
   new branch); preserves unrelated tracked files and records previous snapshot
   paths (`snapshot.json`, `subsystems/*`);
4. writes blobs with `git hash-object -w --stdin`, builds nested trees bottom-up
   with `git mktree` in Git tree order (directories compared with a trailing
   slash), and creates the commit with `git commit-tree` (default message
   `wire snapshot: <hostname> <UTC RFC3339>`, identity from repo config with
   `WIRE`/`wire@localhost` fallback);
5. advances `refs/heads/<branch>` with `git update-ref`;
6. for non-bare repositories, new branches point `HEAD` at the new branch and
   existing target branches are checked out (`git checkout -f`), removes stale
   snapshot files from the worktree, atomically writes the new
   `snapshot.json`/`subsystems/*` files, and runs `git read-tree <commit>` so
   the index matches and the worktree is clean. Bare repositories only receive
   objects/refs (and the target branch ref).

`Load(repo, rev)` resolves `rev^{commit}` (default `HEAD`), reads
`snapshot.json` with `git show`, validates its format version and referenced
subsystem paths (rejecting absolute/`..` paths), loads every subsystem file,
rebuilds the graph with `AddNode`/`AddEdge`, calls `Finalize`, and assigns
ranks. Non-WIRE commits produce a clear "not a WIRE git snapshot" error.
`ListCommits(repo)` parses `git log --format=... HEAD` (newest first) into
`Commit{Hash,Short,Author,Email,Date,Subject}`. `ListBranches(repo)` enumerates
`refs/heads/*` via `git for-each-ref`, resolves each tip with `commitByHash`,
and sorts newest commit first then branch name (`Branch{Name, Commit}`). `Encode` is also reused by tests
for schema/round-trip checks.

`Load` also reads `extras/manifest.json` when present (`git cat-file -e`
guards the optional lookup), validates every output path with
`extras.ValidateFilePath`, reads each output file with `git show`, and returns
`Loaded.Extras []extras.Data` plus `ExtrasManifest`; absent extras are simply
empty.

### CLI and front-end integration

- `normalizeFormat` maps `git`; `loadGraph(...)` loads `gitstore.Load` when
  `--git` is set and otherwise runs live collection. `cmdReport` special-cases
  `git` to call `WriteSnapshot` (destination `--git-dir`, else `--output`),
  printing the commit hash, repository path, branch and file count. `cmdExport`
  accepts `git` only as an exclusive format with the output directory as repo.
  `cmdInfo`, `cmdReport` and `cmdExport` all accept `--git`/`--commit`, so the
  same lookup logic works against historical snapshots.
- GUI (`gui.Options.GitRepo`/`GitCommit`, `backend.go`) and TUI
  (`tui.Options.GitRepo`/`GitCommit`, `loadTUIInput`) list commits and load
  HEAD (or the explicit commit) instead of collecting live data. With no
  explicit `--commit`, both open a searchable history picker at startup; `h`
  reopens it later, and `r`/Reload re-reads the current commit and refreshes the
  commit list. Selecting another commit rebuilds the graph/layout and resets
  selection/search/isolation/Linked/subsystem-zoom/module flip while keeping
  view preferences.

### Snapshot diff (`internal/diff`, `render/diff.go`, `cmd_diff.go`)

`internal/diff.Compare(fromMeta, toMeta, fromGraph, toGraph)` builds a
`diff.Report`:

- nodes matched by ID: `Nodes.Added`, `Nodes.Removed`, and `Nodes.Changed`
  (`NodeChange` with `Before`/`After` and `Changes []{Field,From,To}`). Fixed
  fields `kind`, `group`, `label`, `title`, `subtitle`, `status` and sorted
  attribute keys (`attr.<key>`) are compared; `rank` and all other fields are
  ignored. Only changed nodes with at least one field difference are emitted.
- edges matched by identity `edgeIdentity = from\0to\0class\0label`: added,
  removed, and changed (`EdgeChange` with `kind` change only). Added/removed
  edges are sorted by identity+kind; nodes by ID.
- `Summary` holds the six counts; `GroupCounts()` returns per-group node
  deltas in canonical `GroupOrder`; `NodeFor(id, fromSide)` resolves endpoint
  nodes from unexported context maps (kept out of JSON) for DOT/Mermaid
  context nodes; `Empty()` handles identical reports.

`render.DiffText`, `DiffJSON`, `DiffDOT` and `DiffMermaid` render the report.
Text prints snapshot headers, summary, per-group deltas and non-empty
added/removed/changed node and edge sections with green/red/amber markers;
multi-line attribute values use `from:`/`to:` blocks. DOT emits `digraph
wire_diff` with `diff-added`/`diff-removed`/`diff-changed` classes and grey
context nodes; Mermaid emits `flowchart LR` with matching `classDef`s and
per-edge `linkStyle` colours.

`cmd/wire/cmd_diff.go` (`wire diff`, alias `compare`) requires `--git DIR`,
accepts `<from> [<to>]` (TO defaults to `HEAD`) or `<from>..<to>`/`...`
ranges, loads both commits with `gitstore.Load`, builds snapshot metadata
(commit hash/short/subject/date and graph host/kernel/OS/generator/generated
time/node/edge counts), and renders text/JSON/DOT/Mermaid to stdout or
`--output`. Unknown revisions exit 1; usage errors exit 2.

## Extra command data

Package `wire/internal/extras` (`extras.go`) implements command-list loading,
execution, format detection and manifest/content file preparation.

- `LoadCommands(path)`: a single file or recursive directory of regular files
  sorted by relative path. Each file is parsed line-by-line: trimmed blank lines
  and lines starting with `#` are skipped; all other lines are shell commands
  (source path + 1-based line recorded).
- `Run(commands, timeout)` executes each command with `/bin/sh -c` in its own
  process group (`Setpgid`) so timeouts kill the whole pipeline/children, not
  just the shell. It captures stdout/stderr, exit code, error, duration, byte
  count, and `DetectFormat(stdout)`. IDs are generated from a sanitised version
  of the command line (control characters/quotes removed, whitespace plus
  colons/semicolons and other punctuation folded to collapsed `_`/`-`, length
  capped) via `uniqueID`, which
  appends `-2`, `-3`, … on collisions; if nothing remains the sanitised source
  basename is used, then `cmd`. Nonzero exits are recorded without aborting
  later commands; `timeout` defaults to 30s (`--extra-timeout` overrides).
- `DetectFormat`: valid JSON via `encoding/json` when content starts with `{`
  or `[`; conservative TOML key/section line-shape check; YAML multi-key line
  check; Markdown heading/fence check; otherwise `text`. `NormalizeFormat`
  accepts aliases (`md`, `yml`, `txt`). `FormatExt` maps to `.md/.json/.yaml/
  .toml/.txt`.
- `splitCommandName` recognises a trailing `##name##` marker on a command
  line (returning the command with the marker stripped and the requested name;
  an empty/unusable name or marker-only line is left unchanged). `Run` uses the
  sanitised requested name as the ID when present, otherwise derives it from
  the command, and all IDs share one `usedIDs` set so `-2`, `-3`, … collisions
  apply across explicit and automatic names. `BuildFiles(data, generatedAt)`
  fills IDs/formats/file paths/sizes (sanitising existing IDs or falling back
  to an explicit trailing marker, the sanitised command, or source via
  `uniqueID`),
  writes one content file per output under `extras/`, and serialises `extras/manifest.json`
  (`Manifest{FormatVersion, GeneratedAt, Commands []Entry}`; entry fields `id`,
  `source`, `line`, `command`, `exit_code`, `error`, `stderr`, `duration_ms`,
  `format`, `file`, `bytes`). `ParseManifest` and `ValidateFilePath` guard
  loading (version, relative `extras/` paths, no `..`/backslashes/absolute).

`cmdReport` and `cmdExport` accept `--extra-commands PATH` and
`--extra-timeout SECONDS` only for the git format; they call
`collectExtraCommands` and pass the resulting `[]extras.Data` in
`gitstore.WriteOptions.Extras`. Output lines mention the extra output count.

GUI integration (`internal/gui/extras.go`):

- `Options.extrasData` is populated from `gitstore.Loaded.Extras` in
  `backend.go` and on GUI history commit load/reload; `UI` stores `extras`,
  `extrasOpen`, `extrasSel`, `extrasFormat` ("" = auto override), `extrasScroll`,
  `extrasListOffset`, `extrasLayoutKey`, `extrasLines`, `extrasVisible`.
- Header **Data** button (`actExtrasOpen`, shown when `len(extras)>0`) and `x`
  open the modal; `Esc`/`x`/backdrop close. Hit actions: `actExtrasItem`
  selects a command, `actExtrasFormat` sets the view override; `t` cycles
  Auto→Text→Markdown→JSON→YAML→TOML; Up/Down select output; PgUp/PgDn/Home/End
  and wheel scroll the content pane; modal state resets when switching commits.
- Line builders: plain text uses a rune-wise monospace wrapper that preserves
  indentation; JSON uses `json.Indent` (invalid input shows parse error then
  raw); Markdown renders headings (19/15/13 bold), blockquotes, lists, fenced
  code blocks (mono) and strips inline `**`/`__`/backticks while expanding
  Markdown links to `label (url)`; YAML/TOML use monospace lines with
  comment/section tinting.
  A `maxExtraScroll` helper finds the last fitting start line for clamping; the
  rendered line cache is invalidated by selection/format/width/content changes.

## Pager integration

Package `wire/internal/pager` (`pager.go`) selects and runs a pager for
report/info/diff stdout:

- `Resolve(ResolveOptions{Spec,Format,TTY,Getenv,LookPath})` parses the
  `--pager` value: empty/never/false/off/0 disables; bare/auto/true/yes/on/1
  enables only when `TTY` and selects a pager; `always` selects regardless of
  TTY; `glow` returns `glow -p -`; `less` returns `less -R`; `more` returns
  `more`; any other string is an explicit shell command. Auto selection tries
  `glow -p -` for Markdown (`Format` or `extra` detection from content) when
  glow is on PATH, then `$PAGER`, then `less -R`, then `more`, else disabled
  (output written directly).
- `Page(data, PageOptions)` detects Markdown when `Format` is empty/auto, runs
  the resolved command through `/bin/sh -c` with `data` on stdin and stdout/
  stderr wired to the terminal (or caller buffers), and writes `data` directly
  when disabled. Explicit pager failures return errors (exit 1 in CLI).
- `cmd/wire/main.go` defines `optionalStringFlag` (implements
  `flag.IsBoolFlag`, so bare `--pager` sets `"true"` and `--pager=glow` sets
  the value) plus `stdoutIsTerminal`/`writeOutputPaged`; `--output FILE`
  bypasses paging. `cmdReport`, `cmdInfo` and `cmdDiff` register `--pager`;
  `cmdReport` rejects `--pager` with `--format git` (exit 2). `wire export`
  does not accept it.

## CLI dispatch

`cmd/wire/main.go`:

- `main` → `run(args)` → `os.Exit`.
- `run` handles top-level `help`/`--help`/`-h`, `version`/`--version`, and
  subcommands `export`, `info` (aliases `show`, `inspect`), `diff`/`compare`,
  `tui`, `gui`/`window`, `report`/`map`; otherwise treats args as a report
  invocation.
- `collectGraph(root, noCommands, timeoutSec)` calls `collect.Collect` then
  `layout.AssignRanks`. `loadGraph(gitRepo, gitCommit, ...)` loads
  `gitstore.Load` when `--git` is non-empty and otherwise calls
  `collectGraph`.
- `autoColor` honours `NO_COLOR`, `TERM=dumb`, and checks stdout is a character
  device for `auto`.
- `normalizeFormat` accepts aliases plus `git` and maps unknown to `""`.
- `renderFormat` dispatches to renderers; `writeOutput` handles stdout/`-` and
  creates parent dirs.
- `cmdReport` parses flags with `flag.NewFlagSet` (flags must precede
  positionals), rejects unexpected positionals, builds `TextOptions`, renders
  and writes. `--format git` requires `--git-dir` or `--output`, writes a
  gitstore commit instead, and accepts `--extra-commands`/`--extra-timeout` and
  `--git-exclude` (rejected with non-git formats); `--git`/`--commit` choose
  historical input.
- `cmdExport` parses flags, takes optional positional `DIR` (overrides `--dir`),
  builds the wanted format set, creates the directory and writes in fixed order
  `text, json, dot, mermaid` with extensions `.txt`, `.json`, `.dot`, `.mmd`,
  printing each absolute path and byte count. `--formats git` must be selected
  alone and treats `DIR`/`--dir` as the history repository; `--git`/`--commit`
  load historical input for file exports too.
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
- `cmdDiff` (`cmd_diff.go`) loads two git snapshots via `gitstore.Load`,
  compares them with `internal/diff`, and renders `render.DiffText`/`DiffJSON`/
  `DiffDOT`/`DiffMermaid` to `--output`/stdout (through `writeOutputPaged` when
  `--pager` is set).
- `cmdGUI` and `cmdTUI` (`cmd_gui.go`, `cmd_tui.go`) parse flags, convert to
  package `Options`, and map errors to exit code 1.

## GUI architecture

Package `wire/internal/gui`.

### Files and flow

- `backend.go` — `run(opts)`: applies persistent preferences
  (`applyGUISettings`: groups/flow/spacing/driver priority/window size unless
  `--no-settings`/snapshot; `--reset-settings` deletes the file first), collects
  with `collect.Options`, calls `layout.AssignRanks`, handles `SnapshotPath`
  via `runSnapshot`, otherwise chooses a backend (`wayland`/`wl`, `x11`/`x`, `auto`). Auto tries Wayland if
  `WAYLAND_DISPLAY` or `WAYLAND_SOCKET` is set, then X11 if `DISPLAY` is set.
  `WIRE_DEBUG=1` logs timings, globals, configure state and backend errors.
- `ui.go` — `UI` state and logic (no OS/display calls), selectors, module
  priority flip, subsystem zoom filtering, actions and key handling.
- `settings.go` — persistent GUI preferences (`guiSettings`: groups, flow lens,
  spacing, driver priority, window size; path under
  `os.UserConfigDir()/wire/gui.json`, sanitised load, atomic save on `Close`,
  `applyGUISettings` with reset/no-settings handling).
- `subsystem.go` — GUI wrappers for the shared `internal/subsystem` tree,
  subsystem zoom filter/state (`u.subsystem`), selector navigation and the
  `drawSysMenu` overlay.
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
  git history state `gitRepo`, `gitCommit` (resolved hash), `historyCommits`,
  `historyOpen`, `historyQuery`, `historySel`, `historyOffset`, `historyBase`,
  `historyDiffPick` (picker helpers in `history.go`); snapshot diff state
  `diffOpen`, `diffReport`, `diffScroll`, `diffVisible`, `diffMaxScroll`,
  `diffLines`, `diffWidth` (`diff.go`); extra command data viewer state `extras`, `extrasOpen`,
  `extrasSel`, `extrasFormat`, `extrasScroll`, `extrasListOffset`,
  `extrasLayoutKey`, `extrasLines`, `extrasVisible` (`extras.go`); view
  selector `viewMenuOpen`/`viewMenuSel`/`viewMenuOffset` (`views.go`:
  `openViewMenu`, `viewChoices`, `activeViewID`, `selectView`, `drawViewMenu`,
  header **Views** button / `v` key, arrow/Pg/Home/End/Enter/Esc handling and
  `actViewOpen`/`actViewClose`/`actViewSelect` hits);
- `groups map[string]bool`; `flow`; `isolation` (slider stop `isolationOff=0`
  .. `isolationOnly=4`), `isolationLast` (last non-off stop restored by `i`,
  default `isolationDirect`), `flipModules` (driver priority, initialized from
  `Options.FlipModuleChain`); `linked`; `subsystem` (active subsystem zoom ID,
  `""` = off); `sysMenuOpen`, `sysCursor`, `sysExpanded`, `sysOffset` (subsystem
  tree selector state);
  `spacing` (default `spacingDefault = 1.60`, range `spacingMin=0.40` ..
  `spacingMax=2.50`, snap `0.05`); `nodeLimit`/`limitTotal`/`limitShown`/
  `limitHidden`/`limitEffective` for the dynamic object budget;
- `selected`, `noSelection` (explicit deselection persists across relayouts),
  hover fields; search query/focus/matches/selection/dropdown offset/rect;
  right-click `contextNode`/`contextX,Y`/`contextBox`; 30-entry history;
- computed `lay *layout.Result`, `layKey`, `view {scale,tx,ty}`, `viewReady`;
- hit regions `hits`, inspector hit/scroll state;
- `chooser`, `helpOpen`, `closed`, drag state (canvas pan, spacing slider,
  isolation slider), `isolationRect`, last pointer position, status,
  `lastRefresh`, fonts, `snapshot`, `debug`, trail nodes/rects, `edgeCache`
  (static canvas edge layer cache), `saveSettings`/`settingsPath`.

`NewUI(g, opts)` loads embedded fonts, applies defaults (size 1440×900 if
unset, `FlowAll`, spacing 1.60, default groups HW/Boot/Storage/Net/TTY/FS/Audio
on, Services/Processes/Mods/Aliases off, or Aliases off if `InitialNoAliases`), applies
optional startup preference overrides (`InitialGroups`, `InitialFlow`,
`InitialSpacing`), applies snapshot-only env overrides (groups, flow, spacing),
chooses an initial selection (snapshot `WIRE_SNAPSHOT_SELECT` or root `/` mount
or first visible), builds the layout and centres the selection. Snapshot mode
also applies overlay env. With `GitRepo` set it seeds `historyCommits` and
opens the history picker (`openHistory`) for normal interactive runs when
`GitCommit` is empty. `Resize` clamps to a minimum width and updates
size/scale, then layouts.

### Layout keys and filter modes

`layoutKey()` = enabled group key + spacing + `|flip:<flipModules>` +
`|sub:<subsystem>` + `|filters:<signature>` + `|limit:<nodeLimit>`, plus:

- if `isolation > isolationOff`: `|isolate:<level>:<selected>` + `:linked`
  when linked + `|flow:<flow>`;
- else if `linked`: `|linked:<selected>|flow:<flow>`.

`rebuildLayout(resetView)` recomputes only when `lay` is nil or the key changed:

- normal (no subsystem zoom): `ComputeFilteredSpacing(g, groups,
  includeAliases, nil, spacing)`.
- subsystem zoom only: `groups=nil`, `includeAliases=true`,
  `allow = subsystemSet()`; group chips are suspended.
- isolation: `groups=nil`, `includeAliases=true`,
  `allow = effectiveIsolationSet(u.isolation)`; if subsystem zoom is active,
  intersect with `subsystemSet()`. Group chips are bypassed.
- linked only: `allow` = all enabled-group nodes (plus aliases when the alias
  chip is on) union `relevantSet()`; with subsystem zoom active, chips are
  suspended and `allow = closureSet() ∩ subsystemSet()`; call with `groups=nil`,
  `includeAliases=true`.
- After layout, if `selected` is not in `lay.Pos` it is cleared and the first
  visible node is selected (preferred group order in focused modes).

Isolation scope helpers:

- `closureSet()` computes the directional closure in the active lens:
  downstream traversal via `OutEdges` to fixpoint, then a fresh upstream
  traversal via `InEdges` to fixpoint, starting at `selected`.
  `relevantSet()` returns it only when `linked` is on; `relevantCount =
  len(relevantSet)-1`.
- `directSet()` = selected + direct `Upstream`/`Downstream` in the active lens.
  `directNeighbourCount()` counts unique direct neighbours.
- `dependencySet()` = selected + backing data-only closure. `dependencyNeighbors`
  follows `InEdges` where `Class == data` (skipping `containmentEdge`, i.e.
  `mount-parent`/`netns`); when `flipModules` is on it instead follows outgoing
  `module-provides` edges and skips incoming `module-provides`, keeping the
  backing order logical → driver → hardware in both priorities. It ignores
  downstream non-module and info/alias edges and passes through filesystem
  nodes; independent of the active flow lens.
- `isolationBaseSet(level)` maps stops: Related → `closureSet`, Direct →
  `directSet`, Dependencies → `dependencySet`, Only → `{selected}`.
- `effectiveIsolationSet(level)` = base set, unioned with `closureSet()` when
  `linked` is on (Linked is additive). `isolationCountFor(level)` =
  `len(set)-1`; `isolationScopeCount()` evaluates the current stop.
- `edgeMatches(e)` uses the active lens, except at the Dependencies stop where
  data edges excluding containment are always shown so the chain stays
  connected under the Info lens.

`setIsolation(level)` updates state, rebuilds/fits or centres, and sets status;
`setIsolationFromX` maps a pointer x to the nearest stop using
`isolationRect`; `toggleIsolate` (the `i` key) toggles Off ↔ `isolationLast`
(default Direct). `toggleLinked` is independent and never turns isolation off:
turning Linked off while isolated narrows to the base stop; turning isolation
off while Linked remains returns to the additive Linked map; otherwise turning
Linked off preserves selection by enabling the selected object's group chip if
needed. `Esc` order: clear search → isolation Off → Linked off.

### Selection and deselection

`runAction` handles `actSelect` (card click) and `actJump` (breadcrumb,
neighbour row, chooser) by checking whether `arg == u.selected`: if so it calls
`deselectNode`, otherwise `selectNode`. `deselectNode` sets `noSelection=true`,
clears `selected`/trail/tooltip state, turns `isolation` off if active (isolation
requires a selected centre; Linked and subsystem zoom are retained), clears the
layout cache and calls `rebuildLayout(false)` without auto-selecting. The
`noSelection` flag suppresses automatic first-object selection in
`rebuildLayout`, `afterGroupsChanged`, `reload`, and subsystem application;
`selectNode`, `chooseSearchMatch`, `goBack`, explicit `selectFirstVisible`, and
subsystem zoom when not explicitly deselected clear it. Linked with subsystem
zoom and no selection falls back to the subsystem allow-set rather than an empty
closure. `defaultTooltip` shows `Click again to deselect.` on the selected
node/breadcrumb and `Click to select.`/`Click to jump…` elsewhere.

### Driver priority and subsystem zoom

- **Driver priority:** `toggleModulePriority` (toolbar `HW→MOD`/`MOD→HW` chip or
  `m`) calls `u.g.ReverseEdges("module-provides")` on the live graph, then
  `u.g.Finalize()` and `layout.AssignRanks(u.g)` (when edges were reversed),
  flips `u.flipModules`, updates `u.opts.FlipModuleChain`, clears `layKey` and
  rebuilds/refits. Toggling twice restores the graph. `reload` collects with
  `FlipModuleChain: u.flipModules`; exports serialize the live graph.
- **Subsystem tree (`internal/subsystem` + GUI `subsystem.go`):**
  `subsystem.Build(g)` creates a predicate tree with stable path IDs; GUI
  helpers (`buildSubsystemTree`, `findSubsystem`, `visibleSubsystemRows`) are
  thin wrappers so both front-ends share one definition:
  - `Node{ID, Name, Path, Match, Children, Count}` and `Row{Node, Depth, Parent,
    Expanded}`; `Build(g)` counts nodes per predicate, `Find`/`FindByPath`/
    `FindParent` resolve IDs or `/sys/...` paths, `VisibleRows` flattens the
    expanded branches, `ExpandAll` seeds the selector, `SetFor` builds the GUI
    allow-map and `FirstMatching` picks the initial selection inside a branch.
  - root `all` (match everything) → `sys` (`/sys`) and `dev` (`/dev`);
  - `sys` → `bus` (pci/usb/platform), `class` (net, tty, sound, drm, input,
    hidraw, leds, hwmon, power_supply, thermal, rtc, tpm, watchdog, bluetooth,
    rfkill, gpio, i2c-dev, typec, other), `block` (disks, partitions,
    device-mapper, LVM, MD RAID, loop/zram), `fs` (filesystems, mounts, swaps),
    `firmware` (dmi, efi, boot), `module`;
  - `dev` → `char`, `aliases`.
  Counts scan the graph per node predicate; `/sys` and `/dev` branches cover
  all nodes disjointly (chardev is under `/dev/char`, not `class/other`).
  Lookup accepts IDs or `/sys/...` paths.
- `subsystemSet()` builds the allow-map for `u.subsystem`; `zoomToSubsystem(id)`
  applies/clears it, picks a first matching node (`firstMatchingNode`) before
  rebuilding when the current selection is outside, fits the view and sets a
  status; clearing keeps the selected object's group visible in normal mode.
  `zoomToSubsystemPath` supports snapshot/test paths.
- **Selector overlay:** `openSysMenu` (the `SYS` toolbar button or `s`) resets
  cursor to the current subsystem (or `all`), expands all branches by default,
  and closes help/chooser/search. `visibleSubsystemRows` flattens expanded
  branches; `handleSysMenuKey` handles ↑↓/j/k/Home/End, ←/→/h/l, Enter, Esc/s.
  `drawSysMenu` paints the modal card, rows (markers, counts, active dot),
  scrollbar and registers backdrop `actSysClose`, card `actNone` swallow, row
  `actSysZoom` and twisty `actSysToggle` hit regions with tooltips. Mouse wheel
  moves the tree cursor by 3 rows. `zoomToSubsystem` closes the menu.
- **Subsystem pill / notes:** when not isolated, `drawTrail` shows a clickable
  `Subsystem zoom · <path>` pill (`actSubsystemPill` clears zoom); while
  isolated the isolation pill keeps precedence and the inspector note appends
  `sub · <path>`. Rendering, tooltips and search work as usual; selecting an
  object outside the zoom clears `u.subsystem` first.
- **Keys/Esc order:** normal-mode `s` opens the tree, `m` flips driver priority;
  `Esc` clears search → turns isolation off → clears subsystem zoom → turns
  Linked off. `sysMenuOpen` takes key precedence and suppresses canvas drag.

### Search results dropdown

`searchMatches` is filled by `g.Search` in `updateSearchMatches`. When the
search field is focused and more than one object matches, `drawSearchDropdown`
paints a card below `u.searchBox` (recorded by `drawToolbar`) with up to
`searchDropMaxRows = 8` visible rows, a count/range header, scrollbar and
`actSearchResult` hit regions (`idx` = match index, tooltip from
`nodeTooltip` + match number). `searchSel` is the highlighted/selected match,
`searchDropOffset` is the first visible row and `ensureSearchSelVisible` keeps
the cursor in view. Keys while focused: ↑↓/PgUp/PgDn/Home/End move, Enter calls
`chooseSearchMatch`, typing/Backspace/Ctrl+U update matches and reset the
cursor, Esc calls `clearSearch`. Mouse wheel over `u.searchDropRect` moves the
selection by 3; clicking a row selects it. `chooseSearchMatch` applies the
existing match-jump rules (enable hidden group, clear subsystem zoom if needed,
recompute Linked/isolation, centre selection), sets `searchFocused=false` and
keeps the query/matches active. Enter while unfocused reopens the dropdown
(`focusSearch`) with the previous match highlighted; a single match is selected
directly. Clicking another control leaves search focus and closes the menu.

### Context menu and export visible view

- **Right-click menu:** backends deliver right-button press as
  `Event{Type: EvDown, Right: true}`. `handleRightClick` opens
  `contextNode`/`contextX,Y` at the clicked card (closing search/chooser/help/sys
  overlays). `drawContextMenu` paints a clamped action card (Select/Deselect,
  Center, Walk upstream/downstream, Isolate Direct/Related/Dependencies,
  Stop isolation when active, Linked toggle, Export visible view), with a
  full-window `actContextClose` backdrop and `actContextAction` rows carrying
  tooltips. `runContextAction` selects the target when needed and invokes the
  normal actions (`selectNode`, `openChooser`, `setIsolation`, `toggleLinked`,
  `exportVisibleFiles`). Esc, an action, or clicking the backdrop closes it.
- **Export visible view:** `exportFilesMode(dir, visible)` either serializes the
  whole in-memory graph (`wire.*`) or builds `g.Subgraph(allow)` from
  `u.lay.Pos` and writes `wire-view.txt/json/dot/mmd`; the status line reports
  object/flow counts. Header **Export view** (`actExportView`) and `Shift+E`
  call the visible version; **Export**/`e` remains full graph.

### Rendering and hit-testing

`Render()` allocates an RGBA image at `width*scale × height*scale`, wraps it in
a `canvas{scale}`, resets hit regions, then paints in order:

1. canvas: cached background grid + normal edges + neutral cards (`edgeCache`),
   dynamic highlighted/hovered edges, highlighted/selected/neighbour/hover
   cards, trail/breadcrumb, legend, chooser;
2. header (logo, title/bacronym, host info, Export view/Export/Reload/Back);
3. toolbar (chips including Services and Processes, selectors, flow segments, search, zoom);
4. inspector (kind tile/status/title/meta/flow buttons/Isolation slider/note/
   attrs/neighbour rows) with clipping and scroll;
5. footer (status, spacing slider, hints);
6. search results dropdown, right-click context menu, chooser/help/sys
   overlays and tooltip last as applicable.

`edgeCache` stores the background grid, every normal-style edge and every
neutral node card in an RGBA image keyed by `(graph pointer, layout pointer,
width/height/scale, view, flow, isolation)`. `drawCanvas` copies the cached
layer, registers node hit regions, and overlays only highlighted/hovered edges
and selected/neighbour/hover/search cards plus menu overlays. Hover/selection
in the same layout and view reuse the cache, while pan/zoom/resize/relayout/
flow/isolation changes recompute it. The Web canvas uses the same split via
`getBaseLayer()`.

Every interactive element calls `addHit(rect, action, arg, idx)` while drawing
(optionally with a `tooltip{title, body}`); `hitAt` searches `hits` in reverse
paint order so overlays win. `runAction` dispatches actions (`actSelect`, `actJump`, `actUp`, `actDown`, `actIsolation`,
`actIsolationPill`, `actLinked`, `actSpacing`, `actChoose`, `actChooserClose`, `actGroup`,
`actAllGroups`, `actFlow`, `actZoomIn/Out`, `actFit`, `actSearchFocus/Clear/Result`,
`actBack`, `actReload`, `actExport`, `actExportView`, `actContextClose/Action`,
`actHelp/HelpClose`, `actClose`).

The canvas paints edges with Bezier curves (solid for data, dashed for info)
and arrowheads, highlights selected node/neighbours and their edges, labels
highlighted edges, and draws cards with kind glyphs, labels/subtitles, status
dots and group accents. The inspector is scrollable via `inspScroll` clamped to
`inspMax`; the GUI has no keyboard page-scroll (wheel over the inspector).

**Tooltips:** `hitRegion.tip` holds optional custom `<title, body>` content
(`addHit` variadic argument); `defaultTooltip(h)` derives content from the
action and live UI state when no custom tip is set (node cards, chips, buttons,
sliders, flow lenses, zoom, search, spacing, isolation, etc.). Custom hits cover
neighbour rows (including edge label/class), attribute rows (full value),
header host info (full snapshot/warning count) and the footer status line.
`activeTooltip()` checks the topmost hit at the current pointer, returns empty
while dragging (`mouseDown`, spacing/isolation drag, canvas drag), when the help
overlay is open, when the search box is focused (`searchFocused` — typing or
browsing the results dropdown), when the pointer is outside any hit
(`hoverKey==""`, including `EvLeave`) or on the chooser backdrop. `drawTooltip` runs last in `Render`:
wraps the body at ~320 px, clamps/flips near window edges and paints a shadowed
accent card at pointer + (16,18). The chooser row tooltip is derived from
`chooser.items[idx]` including the edge label/class.

### Events and input

`HandleEvent(ev)` routes resize/close/key/down/up/motion/wheel/enter/leave.
`handleKey` handles context-menu Esc close, the diff overlay modal, the extras
viewer modal, the history picker modal, help/chooser/sys/search capture modes
first, then normal keys (`q`, `?`, `/`, `Esc` with order search → isolation Off
→ subsystem → Linked, `Backspace`, `u`, `d`, `f`, `i`, `l`, `m`, `s`, `h`
history, `x` extra data, `D`/`shift+d` diff picker, `a`, `[`, `]`, `\`, `0`,
`+`/`=`, `-`, `r`, `e`, `E`/`shift+e`, `Enter`, arrow pan, `Home`). History
capture supports `Ctrl+B` (set diff base) and `Ctrl+D` (open diff), and Enter
opens the diff in diff-pick mode; `markHistoryBase`/`diffHistorySelection` and
the `actHistoryBase`/`actHistoryDiff` buttons share that logic. `openDiff`
loads both commits via `gitstore.Load`, compares them with `internal/diff`, and
`drawDiff` renders the overview pane plus cached, scrolled diff lines with
`handleDiffKey`/wheel/backdrop actions. Search capture handles
typing, Backspace/Ctrl+U, Up/Down/PgUp/PgDn/Home/End for the results highlight
and Enter to choose. History capture types into `historyQuery`, navigates with
arrows/Page/Home/End, loads a commit with Enter or `actHistoryCommit` click,
and closes with Esc (`drawHistory` renders the modal list/filter/scrollbar).
In git mode `reload()` re-reads `gitCommit` and refreshes the commit list
instead of collecting live data; `History` header button/h opens the picker.
`handleDown` dispatches hit actions (isolation slider drag/pill etc.), otherwise
unfocuses search/closes overlays or starts canvas drag; right-button `EvDown`
goes to `handleRightClick`. `handleMotion` drags the spacing slider, isolation
slider, or pans. `handleWheel`:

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
2. `WIRE_SNAPSHOT_ISOLATE=1` via `setIsolation(isolationDirect)` (legacy);
3. `WIRE_SNAPSHOT_ISOLATION` via `parseIsolationSpec` + `setIsolation(level)`
   (names `off|related|direct|deps|only` or `0..4`; applied after the legacy
   variable, so it wins if both are set);
4. `WIRE_SNAPSHOT_LINKED=1` via `toggleLinked`;
5. `WIRE_SNAPSHOT_OVERLAY` (`help`, `upstream`, `downstream`, `systems`,
   `history`, `extras`, `diff`; history/extras/diff open the git commit
   picker/extra data viewer/snapshot diff when `--git` is loaded;
   `WIRE_SNAPSHOT_EXTRA_INDEX`/`WIRE_SNAPSHOT_EXTRA_FORMAT` select an output
   and view format and `WIRE_SNAPSHOT_DIFF_FROM`/`WIRE_SNAPSHOT_DIFF_TO`
   choose diff revisions, defaulting `HEAD~1`/`HEAD`);
6. `WIRE_SNAPSHOT_SUBSYSTEM` via `zoomToSubsystemPath` (path or ID);
7. `WIRE_SNAPSHOT_SEARCH` fills and focuses the search query (updating matches
   and opening the multi-match dropdown); `WIRE_SNAPSHOT_SEARCH_INDEX` selects
   a zero-based dropdown row;
8. `WIRE_SNAPSHOT_CONTEXT` opens the right-click action menu for a node ID;
9. `WIRE_SNAPSHOT_HOVER=x,y` via `HandleEvent(EvMotion)` + re-render (tooltip
   at the logical pointer location; applied last).
`--flip-module-chain` is applied during collection before `NewUI` (the UI
initializes `flipModules` from `Options.FlipModuleChain`).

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

Package `wire/internal/tui` (`model.go`, `mouse.go`, `history.go`,
`settings.go`, `tui.go`); it imports the shared `internal/subsystem` tree for
the subsystem zoom selector and `internal/gitstore` for history input.

- `Options`: `Root`, `NoCommands`, `FlipModuleChain`, `TimeoutSeconds`,
  `InitialNoAliases`, `NoSettings`, `GitRepo`, `GitCommit`, plus startup
  preference overrides (`InitialTab`/`hasInitialTab`, `InitialFlow`,
  `settingsPath`, `saveSettings`).
- `loadTUIInput` collects live data or lists/loads git snapshots;
  `run` calls `applyTUISettings` (loads `$XDG_CONFIG_HOME/wire/tui.json` unless
  `NoSettings`; sets initial tab/aliases/flow and flipped module priority
  before collection), loads the graph via `loadTUIInput`, calls
  `layout.AssignRanks`, builds `tuiModel`, seeds git fields and opens the
  history picker when `--git` has no explicit `--commit`, then runs a Bubble
  Tea program with `tea.WithAltScreen()` and `tea.WithMouseCellMotion()`. After
  `p.Run()` returns, the final `*tuiModel` persists preferences via
  `persistSettings` (`settings.go`).
- `tuiModel` state: graph/options/dimensions/init duration; `tabIndex`,
  `showAliases`, `flow`, `linked`, `isolation` (`tuiIsoOff`..`tuiIsoOnly`),
  `isolationLast`, `flipModules`, `subsystemID`, `query`, `mode`
  (`normal`/`search`/`choose`/`sys`/`history`/`extras`/`diff`/`help`),
  `helpOffset`; git `gitRepo`/`gitCommit`/`historyCommits`/`historyQuery`/
  `historySel`/`historyOffset`/`historyBase`/`historyDiffPick`; extras viewer
  `extras`/`extrasSel`/`extrasFormat`/`extrasScroll`/`extrasListOffset`/
  `extrasLayoutKey`/`extrasLines`/`extrasVisible` (`extras.go`); diff viewer
  `diffReport`/`diffScroll`/`diffVisible`/`diffLines`/`diffWidth` (`diff.go`);
  `selected`; `visible []*model.Node`; `nodeLimit`/`limitTotal`/`limitShown`/
  `limitHidden`/`limitEffective`; list/detail scroll offsets and detail max;
  chooser title/items/index; subsystem `sysExpanded`/`sysCursor`/`sysOffset`;
  30-entry history; status.
- `loadTUIInput` returns loaded git extras as well as graph/commits/current
  commit; history load and refresh update `extras` and clear viewer state.
  `x`/`openExtras` uses `extras.go`: left-pane list + right-pane renderer with
  text/JSON/Markdown/YAML/TOML formatting (same conservative formats as GUI;
  JSON via `json.Indent`, Markdown heading/list/code rendering, preserved-space
  wrapping) and `t` format cycling. `D`/`openHistoryForDiff` and picker
  `Ctrl+B`/`Ctrl+D`/Enter drive `diff.go` (`openDiff` loads both commits with
  `gitstore.Load`, compares with `internal/diff`, builds styled scrollable
  lines and overview, supports keys/wheel/Esc/h). Mouse handling in
  `mouse.go` handles extras list click/wheel, extras content scroll and diff
  wheel.
- History picker (`history.go`): `openHistory`/`h`, typing filters
  `historyCommits` by hash/date/author/email/subject, arrows/Page/Home/End and
  mouse wheel move `historySel`, Enter/row click loads the commit via
  `gitstore.Load` (resetting selection/search/Linked/isolation/subsystem/module
  flip/history but keeping tab/aliases/flow), Esc closes. `refresh` reloads the
  current git commit in git mode.
- Branch compare (`compare.go`): `--compare` with `--git` or `C` opens
  `mode="compare"` with `compareBranches` from `gitstore.ListBranches`, a
  filter/query and base selection; `Enter`/click selects base then compares two
  branch tips via `openBranchDiff` → `openDiff` (subjects prefixed with branch
  names), `b` sets base, and mouse wheel/click follow the right-pane rows.
- Tabs (`tabs` slice): All, Storage, Net, TTY, Filesystems, Audio, HW, Modules,
  Aliases, Boot, Services, Procs, Virt, Sockets. Each entry has an explicit digit
  `key`: `1`–`9` map to the first nine, `0` to Boot (kept at index 9 for
  settings compatibility), and Services (index 10), Procs (index 11), Virt
  (index 12) and Sockets (index 13) have empty keys so they are reached via `Tab`/`Shift+Tab`, the `v` view
  menu, or by clicking their tabs; Packages (index 14) is appended the same
  way. Appending keeps existing saved tab indices stable.
  `nodeAllowed(n, subMatch)` applies tab group, alias visibility
  (`showAliases`) and query match; when a subsystem zoom is active (`subMatch`
  non-nil) it ignores the tab and alias toggle but still applies `query`.
  On non-Aliases tabs an alias also requires `aliasTargetVisible` (its target
  chain must end at a node visible under the active tab); the Aliases tab is a
  standalone index and does not require targets.
- `tuiKindOrder` controls sort order inside a group (boot: DMI roles, boot mode,
  kernels, EFI entries, bootloader, boot entries; hardware roots, disks,
  partitions, PV/VG/LV, arrays, fs, mounts, swaps, network, tty, audio, module,
  alias).
- `rebuildList`:
  - if `subsystemID` is set, resolve `subMatch` with `subsystem.Build`/`Find`
    (clear the zoom if the branch vanished);
  - isolation active (with selection): visible = `effectiveIsolationSet()`
    (the selected stop's base scope, unioned with `closureSet()` when Linked is
    on), intersected with `subMatch`;
  - else Linked on (with selection): visible = `closureSet()`, intersected with
    `subMatch` when a subsystem zoom is active (focused list);
  - else: nodes passing `nodeAllowed`.
  It sorts by group → kind order → lowercase label → ID, repairs the selection
  if it vanished, clamps scroll offsets, resets detail scroll and ensures the
  selected row is visible.
- Isolation scopes mirror the GUI: `closureSet` (outgoing ∪ incoming closure in
  the active lens), `directSet` (direct neighbours in the lens),
  `dependencySet`/`dependencyNeighbors` (backing data chain; ordinary edges
  incoming, `module-provides` incoming in HW→MOD and outgoing in flipped
  MOD→HW, containment skipped), `isolationBaseSet` mapping stops, and
  `effectiveIsolationSet` unioning `closureSet()` when Linked is on. Because
  isolation takes precedence in `rebuildList` and unions the closure, Linked +
  isolation always shows the full closure, matching the GUI.
- **Driver priority (`m`):** `flipModules` starts from `Options.FlipModuleChain`;
  `toggleModulePriority` calls `g.ReverseEdges("module-provides")`, flips the
  flag, updates `opts.FlipModuleChain`, then `g.Finalize()` and
  `layout.AssignRanks(g)` when edges were reversed, rebuilds the list and sets
  a status. The context line shows neutral `HW→MOD` or amber `MOD→HW`.
  `refresh` passes `FlipModuleChain: m.flipModules`; exports serialize the
  live graph.
- **Subsystem selector (`s`):** `openSysMenu` expands all branches with
  `subsystem.ExpandAll` if needed and sets `mode="sys"` with the active zoom
  (or `all`) under the cursor. The right pane renders `subsystemLines` (title,
  hint, flattened rows with marker/path/count/active dot, scroll footer);
  `updateSys` handles ↑↓/j/k, PgUp/PgDn (5 rows), Home/End, ←→/h/l,
  Enter/return, Esc/q/s. `zoomToSubsystem` sets/clears `subsystemID`, clears an
  active query, picks `subsystem.FirstMatching` when the selection is outside,
  rebuilds and restores tab/alias state on clear so the selected object stays
  visible. TUI view tabs and alias toggles are suspended while zoomed; search
  narrows within the branch.
- **View menu (`v`):** `openViewMenu` sets `mode="views"` with `viewCursor` on
  the active tab (blocked by Linked/Isolate and subsystem zoom like tabs and
  digits). The right pane renders `viewLines` (all views with digit key,
  object count, active dot and scroll footer; the left list stays visible);
  `updateViews` handles ↑↓/j/k, PgUp/PgDn, Home/End, Enter/return/space,
  direct digit selection, and Esc/q/v close. `switchTab` is shared with the
  tabs, digit shortcuts and view-menu rows and switches the view, enabling
  aliases on the Aliases tab and closing the menu. Mouse clicks/wheel work on
  view-menu rows and tabs.
- `Update` dispatches `WindowSizeMsg`, `KeyMsg` and `MouseMsg`; `ctrl+c` always
  quits; help/choose/search/sys/views modes have dedicated update functions
  (`updateHelp` scrolls wrapped help with ↑↓/j/k/PgUp/PgDn/Home/End and closes
  on any other key; `updateSearch` supports ↑↓/Home/End/PgUp/PgDn through
  filtered results and Enter selects the highlighted match); otherwise
  `updateNormal`. `run` enables mouse cell-motion reporting
  (`tea.WithMouseCellMotion`). `handleMouse` (`mouse.go`) uses the same pane
  geometry as `View` (`paneGeometry`: leftW/rightW/contentH/bodyTop=4) for tab
  clicks (`tabAtX`/`clickTab`), object-row clicks (`clickListRow`), 3-row wheel
  selection (`moveListBy`), detail wheel scrolling (`scrollDetailBy`), chooser
  row click/wheel, subsystem row click/twisty/wheel (`clickSysRow`,
  `moveSysRow`), view-menu row click/wheel (`clickViewRow`) and help
  click-to-close.
- Normal keys: selection movement (up/down/j/k/Home/End), PgUp/PgDn page the
  object list (`pageList`), detail scrolling on Shift/Ctrl+Up/Down and
  Ctrl+PgUp/PgDn (`scrollDetail`; also handled in search mode and paging in the
  chooser), Tab/Shift+Tab cycle tabs, digits jump tabs (blocked by focus modes
  and subsystem zoom), `/` search (blocked by Linked/isolation), `Esc` (clear
  query → turn isolation off → clear subsystem zoom → exit Linked), `f` flow,
  `m` driver priority, `s` subsystem tree, `v` view menu, `l` Linked,
  `i` toggle isolation
  Off ↔ last stop, `I`/`shift+i` cycle stops Related → Direct → Dependencies →
  Only, `a` aliases (blocked by focus modes and subsystem zoom), `u`/`d`
  neighbour chooser, `Backspace` history, `r` refresh, `e` full export, `E`
  visible-view export, `?` help, `q` quit. The Services and Procs tabs have no
  digit key (use Tab/Shift+Tab or click their tabs).
- `toggleLinked` on clears the query and enters the focused list/closure; off
  keeps the active isolation stop, otherwise adjusts the current tab/alias
  visibility so the selected object stays visible. `toggleIsolate` and
  `setIsolation` leave view filters untouched (they are bypassed while active);
  `cycleIsolationStop` advances the stop and restores `isolationLast` on
  `i`. Focus modes do not clear each other.
- `openChoose` builds `Upstream`/`Downstream` in the lens: none → status hint,
  one → jump, several → chooser mode. `jumpTo`/`goBack` push/pop history and
  rebuild the list.
- `View()` computes header/tab/context lines (flow, aliases, `HW→MOD`/`MOD→HW`,
  active `sys` path, isolation stop/count, focus/search/mode hints), a two-pane
  body (left list ~42%
  width clamped 34–76 columns; right detail/chooser/help/subsystem tree), and
  footer hints plus status or trail. Selected rows use a dark highlight; group
  colours come from `render.GroupColor`; glyphs from `render.KindGlyph`.
- Detail pane shows kind glyph, label, status, kind/group/ID, wrapped
  title/subtitle, curated attrs, and upstream/downstream neighbour lists with
  `[data]`/`[info]` and edge labels. `flowTrail`/`bestDataPath` compute the
  longest data-only upstream path avoiding modules/netns for the footer trail.
- `export()` writes `wire.txt` (uncoloured, width 110, aliases per
  `showAliases`), `wire.json`, `wire.dot`, `wire.mmd` to `wire-export/`.
  `refresh()` re-collects with `m.flipModules` and preserves
  selection/flow/focus/subsystem state.

## Performance and concurrency

- Collection is single-goroutine and mostly sequential file reads plus a few
  helper subprocesses limited by `--timeout`. On a typical workstation it
  completes in well under a second; `/dev` and sysfs class scans dominate.
- `/dev` walks use recursive sysfs-friendly routines and group repetitive
  character-device families to keep node counts manageable.
- `/proc/<pid>/fd` is scanned once per process into a shared cache used by both
  socket ownership and open-FD collection; FD target stat/mount/backing lookups
  are deduplicated per distinct path (libraries and devices opened by many
  processes resolve once), and device-path lookup uses an index instead of
  rescanning the graph per FD.
- The graph is small enough (thousands of nodes) for in-memory indexes and
  full layout recomputation; layout is O(iterations × edges + n log n) with 10
  barycenter sweeps. Layout recomputes only when `layoutKey` changes.
- GUI rendering is single-threaded CPU rasterisation into an `image.RGBA`.
  `lineSeg` draws anti-aliased lines with a major-axis scanline band (not a
  full bounding-box Hypot per pixel), and `edgeCache` reuses the grid + normal
  edges + neutral cards across hover/selection redraws. Web offloads static
  edges/cards to an offscreen base canvas and uses a node grid for hit-testing.
  Wayland buffers are pooled (max 3 live);
  X11 uploads strip-wise. Redraws happen on input/state change or buffer
  release while dirty.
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
      (groups, spacing, isolation stop, linked, selection, flow lens). Adaptive
      tier spacing depends only on the visible columns, so visibility changes
      recompute it automatically; keep spacing tests aware of dense-tier
      auto-expansion (use sparse tiers for exact base-gap assertions).
- [ ] New groups are added consistently to `model.GroupOrder`/`GroupTitles`/
      `GroupForKind`, text renderer colours/glyphs/sections, GUI chips/defaults
      and snapshot group parsing, TUI tabs/digit handling and `tuiKindOrder`.
- [ ] Linked and the Isolation slider remain independent in the GUI; Linked is
      additive to any stop. TUI Linked and isolation stops behave the same
      (i toggles Off ↔ last stop, I cycles Related/Direct/Dependencies/Only;
      Linked unions the closure into the active stop). Group chips/view filters
      stay suspended while isolated or while a subsystem zoom is active.
- [ ] `layoutKey` includes `flipModules` and `subsystem`; subsystem zoom
      intersects isolation/Linked scopes and clears when selection jumps outside.
- [ ] GUI and TUI share the subsystem tree in `internal/subsystem`; `m` flips
      driver priority live in both and `r`/Reload keep the current orientation.
- [ ] Every new GUI control registers a hit region and a tooltip; update the
      help overlay, GUI/user docs and snapshot capture list with it.
- [ ] Full export (`wire.*`) and visible-view export (`wire-view.*` from
      `g.Subgraph`) stay distinct; `Export view`/`Shift+E` and TUI `E` use the
      visible layout/list scope. Right-click context actions reuse normal
      selection/isolation/Linked/export paths.
- [ ] New groups (e.g. `services`) are added to GroupOrder/titles/kinds, group
      colors/glyphs, GUI chips/default groups/snapshot parser, TUI tabs/key
      mapping, text sections and settings sanitisation.
- [ ] Preferences (`gui.json`/`tui.json`) only store view preferences and are
      sanitised, atomic, skipped in snapshots/`--no-settings`, and reset by
      `--reset-settings`; schema changes preserve/ignore old files safely.
- [ ] Normal group/tab views hide aliases whose target chain does not reach a
      visible non-alias node; aliases-only and allow-map views keep them.
- [ ] `Dependencies` follows backing data edges (ordinary data edges upstream,
      module-provides in logical → driver → hardware order regardless of
      `flipModules`), skips `mount-parent`/`netns` containment, and passes
      through filesystem nodes.
- [ ] Snapshot environment overrides are applied in documented order and only
      with `--snapshot`.
- [ ] Wheel delta sign is positive = wheel up / scroll up (Ctrl+wheel zooms in) for both
      backends.
- [ ] UI help text, README, guides, snapshot captions and tests match the
      behaviour.
- [ ] `CGO_ENABLED=0 go build` still produces a static binary.

## Known internal caveats

- **Dependencies semantics:** `dependencySet()`/`dependencyNeighbors()` walks
  backing data edges: ordinary edges are followed via `InEdges`, while
  `module-provides` edges follow the logical → driver → hardware dependency
  order (incoming in default HW→MOD, outgoing in flipped MOD→HW so the flipped
  display direction never hides modules/hardware). It skips `mount-parent` and
  `netns` containment and ignores info/alias edges. It is intentionally not a
  general SAT/dependency solver: it only reflects edges present in the graph,
  and the displayed dependency chain is forced visible under any flow lens.
- **GUI slider interaction with Linked:** because Linked unions the full closure
  into the selected stop, every non-Off stop effectively shows the closure while
  Linked is on. This preserves the old Linked + Isolate combination and is
  documented; turn Linked off to use narrower stops.
- **Boot edges and ranks:** `boots root` edges from kernels to root filesystems
  are intentionally `ClassInfo` so they do not inflate ranks or create a cycle
  through the `/boot` offset; they still appear in All/Info views. GRUB entries
  for the running kernel share `boot:kernel`; recovery entries link to the same
  kernel node but are not marked current/active. Bootloader menu parsing is
  regex/brace based and covers standard generated GRUB/systemd-boot configs, not
  arbitrary scripts; `fwsetup`-style entries are kept without a kernel edge.
- **Systemd units:** collection combines unit files and optional `systemctl`
  state; it does not model cgroup/PID process trees. Template units are listed
  as units; dependency edges come from [Unit]/[Install] keys and `.wants`/
  `.requires` directories; mount units link only when a matching WIRE mount
  exists. On alternate roots or `--no-commands`, unit-file data is available
  but runtime active/sub state is absent (nodes default to `inactive` unless
  the file is present, with `unit_file_state` unavailable).
- **DMI/sudo notification invariants:** when `dmidecode` is not fully readable
  the collector must keep the readable `/sys/class/dmi/id` fields, mark DMI
  nodes `limited`, set `access`/`notice` attrs and emit one warning containing
  the sudo/root guidance. Tests in `boot_test.go` and text `textBoot` rely on
  this; do not silently drop the notice when changing helper handling.
- **Relevant closure direction:** `relevantSet()`/`closureSet()` in both GUI and TUI computes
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
- **Full GUI export ignores filters/spacing** (it exports the full in-memory
  graph; uncoloured text width 110, all renderers). **Export view** / TUI `E`
  instead exports `g.Subgraph` of visible objects/edges as `wire-view.*`;
  spacing/viewport are layout-only and not serialized.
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
- **Persistent settings:** the GUI saves view preferences (group chips, flow
  lens, base spacing, driver priority) and the logical window size on `Close()`
  to `$XDG_CONFIG_HOME/wire/gui.json` via `settings.go` (`guiSettings` JSON,
  atomic write, sanitised on load; `applyGUISettings` restores before
  collection, with explicit `--width`/`--height` overriding saved size). The
  TUI saves its active tab, alias visibility, flow lens and driver priority
  after exit to `$XDG_CONFIG_HOME/wire/tui.json` via
  `internal/tui/settings.go` (`tuiSettings`; `applyTUISettings` runs before
  collection so flipped module priority shapes the graph). `--no-settings`
  disables load/save on both; snapshots never read or write GUI settings.
  Selection, Linked, isolation, subsystem zoom, search and zoom/pan still
  reset each launch.
- **Snapshot env variables are debug-only** and intentionally not exposed as
  normal GUI flags; normal runs ignore them.
- **Text/DOT/Mermaid output can be large** (thousands of nodes, hundreds of
  aliases): DOT/Mermaid renderers include everything; use `--format json` and
  tooling for very large subsets, or `--sections`/`--no-aliases` for text.
