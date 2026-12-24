# WIRE user guide

This guide covers everything needed to install and use WIRE: the graph model,
all command-line front-ends and output formats, the Linked selector and Isolation slider,
scanning behaviour, permissions, environment variables and troubleshooting.

For the desktop UI controls see the [GUI guide](gui-guide.md); for the terminal
UI see the [TUI guide](tui-guide.md). For architecture and implementation
details see [Internals](internals.md).

## Contents

- [Installation and first run](#installation-and-first-run)
- [Core concepts](#core-concepts)
- [Selectors: Linked and Isolate](#selectors-linked-and-isolate)
- [Subsystem zoom and driver priority (GUI and TUI)](#subsystem-zoom-and-driver-priority-gui-and-tui)
- [Command-line reference](#command-line-reference)
- [Output formats](#output-formats)
- [Historical snapshots with Git](#historical-snapshots-with-git)
- [File export](#file-export)
- [Inspecting one object: `wire info`](#inspecting-one-object-wire-info)
- [Interactive front-ends](#interactive-front-ends)
- [Boot and BIOS information](#boot-and-bios-information)
- [What is scanned](#what-is-scanned)
- [Permissions and graceful degradation](#permissions-and-graceful-degradation)
- [Environment variables](#environment-variables)
- [Troubleshooting](#troubleshooting)
- [Limits and caveats](#limits-and-caveats)
- [FAQ](#faq)

## Installation and first run

### Prebuilt packages and static binary

GitHub Actions builds the static binary, `.deb`, `.rpm` and AppImage for
`amd64` and `arm64` and publishes them on the
[GitHub releases page](https://github.com/phedders/wire/releases/latest)
together with `checksums.txt`. Assets:

| Asset | Install |
|---|---|
| `wire-linux-amd64` / `wire-linux-arm64` | `chmod +x`, place on `PATH` |
| `wire_<version>_amd64.deb` / `..._arm64.deb` | `sudo apt install ./wire_<version>_amd64.deb` |
| `wire-<version>-1.x86_64.rpm` / `...aarch64.rpm` | `sudo dnf install ./wire-<version>-1.x86_64.rpm` |
| `wire-<version>-x86_64.AppImage` / `...aarch64.AppImage` | `chmod +x`, run directly (e.g. `./wire-...AppImage gui`) |

Each package installs `/usr/bin/wire`, the `wire(1)` manual page at
`/usr/share/man/man1/wire.1.gz` (`man wire`), the `wire gui` desktop entry, the
`wire` icon under `hicolor`, README/license docs, and the Debian/RPM metadata.
Verify downloads with `sha256sum -c checksums.txt`.

The release binary is statically linked and stripped (`CGO_ENABLED=0`). It has
no shared-library, C compiler, GTK/Qt, Cairo or display-server library
dependency; the GUI draws its own frames and embeds its fonts.

### APT and DNF package repositories

GitHub Actions also publishes static package repositories for WIRE on GitHub
Pages at <https://phedders.github.io/WIRE/> on every release. They carry both
architectures of the release packages (`amd64`/`arm64` `.deb` and
`x86_64`/`aarch64` `.rpm`), retain earlier versions, and can be used as normal
package sources.

**Debian / Ubuntu (APT):**

```sh
curl -fsSL https://phedders.github.io/WIRE/apt/wire.list | sudo tee /etc/apt/sources.list.d/wire.list
sudo apt update
sudo apt install wire
```

If the repository is signed (the maintainer configured the `GPG_PRIVATE_KEY`
Actions secret), install the archive keyring first and use the generated
`wire.list`, which contains `signed-by=/usr/share/keyrings/wire-archive-keyring.gpg`:

```sh
sudo curl -fsSL https://phedders.github.io/WIRE/apt/wire-archive-keyring.gpg \
  -o /usr/share/keyrings/wire-archive-keyring.gpg
```

**Fedora / RHEL-family (DNF/YUM):**

```sh
sudo curl -fsSL -o /etc/yum.repos.d/wire.repo https://phedders.github.io/WIRE/wire.repo
sudo dnf install wire
```

The RPM repository is unsigned (`gpgcheck=0`). The generated repository files
(`apt/wire.list`, `wire.repo`, keyrings and `index.html`) and all packages live
on the `gh-pages` branch and are served from the Pages site; the workflow runs
in the `repo` job of `release.yml`.

### Container image (GHCR)

GitHub Actions builds and publishes a multi-architecture (`linux/amd64`,
`linux/arm64`) image to `ghcr.io/phedders/wire`. The image has `wire` as its entrypoint (default command `help`), includes the
static binary, `/usr/share/man/man1/wire.1.gz` (`man wire`), README/DejaVu
license docs, `git`, `less`, `ca-certificates` and `man-db`, and uses
`debian:bookworm-slim` as its base.

```sh
docker run --rm ghcr.io/phedders/wire:latest version
docker run --rm ghcr.io/phedders/wire:latest --no-commands --format json > snapshot.json
docker run --rm -it ghcr.io/phedders/wire:latest tui
docker run --rm ghcr.io/phedders/wire:latest --pager --sections boot

# Capture command outputs into a mounted history repo
docker run --rm -v /srv/wire-history:/history \
  -v /etc/wire/checks.d:/checks:ro \
  ghcr.io/phedders/wire:latest --format git --git-dir /history --extra-commands /checks

# View the image man page (entrypoint is wire, so override it)
docker run --rm --entrypoint man ghcr.io/phedders/wire:latest wire
```

- **Tags:** `latest` (current main build or latest non-prerelease release),
  `main`/`edge` and `sha-<short>` for `main` pushes; release tags `v1.9.0`
  publish `1.9.0`, `1.3`, `1` and `latest` (prerelease tags only publish their
  version). Every build also gets `sha-<short>`.
- **Root/user:** the image runs as root by default and configures Git
  `safe.directory=*` system-wide so mounted repositories work. Use
  `--user $(id -u):$(id -g)` when writing to host-owned volumes; commits use
  the repo's Git identity or WIRE fallback (`WIRE <wire@localhost>`).
- **Visibility:** a container sees its own `/proc`, `/sys` and `/dev` (and lacks
  optional host helpers such as `dmidecode`/`pw-dump`); for full host inspection
  use the native packages/binary or run the container with appropriate host
  namespaces and mounts. `git` history and `--extra-commands` operations work
  normally inside the container.
- Local builds: `make container VERSION=1.9.0` builds a local `wire:local`
  image for the host architecture; the workflow uses Buildx/QEMU to build both
  architectures.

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

Package locally (needs `dpkg-deb`, `rpmbuild`; AppImage downloads `appimagetool`):

```sh
make packages VERSION=1.9.0 GOARCH=amd64   # -> dist/wire-linux-amd64,
                                           #    wire_1.9.0_amd64.deb,
                                           #    wire-1.9.0-1.x86_64.rpm,
                                           #    wire-1.9.0-x86_64.AppImage,
                                           #    checksums.txt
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
| `journalctl` | TUI/GUI/Web `J` pager for a selected systemd service/socket (`--no-pager --unit <unit> --lines 500`) |
| syslog files | TUI/GUI/Web `S` pager scans `/var/log/syslog`, `messages`, `system.log`, `daemon.log`, `auth.log`, `user.log` (override with `WIRE_SYSLOG_PATH`) for unit/ExecStart terms |
| `virsh` (`list --all`, `dumpxml`) | libvirt virtual machines: UUID, state, vCPU/memory, disks, interfaces, graphics |
| `docker ps -a` | Docker containers (running and stopped): ID, image, command, state, ports, mounts, networks |
| `podman ps -a` | Podman containers: ID, image, command, state, ports, mounts, networks, pod |
| `incus list` / `lxc list` | Incus and LXD containers/VMs: type, state, project, profiles, config, devices, IP addresses, processes/memory |
| `lxc-ls -f` | Legacy LXC containers when the LXD/Incus JSON listing is not available |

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
| **Hardware** (`hardware`) | `hardware` / HW | PCI functions, USB devices/hubs, platform devices, DRM, input, hidraw, GPIO, hwmon, thermal, power, Bluetooth, char devices |
| **Boot & BIOS** (`boot`) | `boot` / Boot (`0`) | BIOS, system, baseboard, chassis, boot mode, EFI entries, bootloaders/menu entries, kernels |
| **Services** (`services`) | `services` / Services (Tab; GUI **Svc**) | systemd services, sockets, timers, targets, mount/automount/swap/path units, slices, scopes, device units; unit dependencies, mount-unit links and service/scope → process links |
| **Processes** (`processes`) | `processes` / Procs (Tab; GUI **Procs**) | Running processes from `/proc`: PID parent → child tree, command/executable, user, state, threads, RSS, cgroup and systemd unit ownership |
| **Open Files** (`openfiles`) | `openfiles` (`fd`/`fds` accepted) / FDs (Tab or `v` menu; GUI **FDs**) | Open file descriptors from `/proc/<pid>/fd`: fd number, path, `(deleted)`, type, size, mountpoint, filesystem and backing device; ownership/dependency links (`process-fd`, `fd-mount`, `fd-fs`, `fd-device`) and clickable rows in process/service/scope/container info panes |
| **VMs & Containers** (`virtualization`) | `virtualization` (`virt`/`vms`/`containers` accepted) / Virt (Tab or `v` menu; GUI **Virt**) | libvirt VMs and Docker/Podman/Incus/LXD/LXC containers: state, UUID/image/OS, vCPU/memory, command/ports/mounts, profiles/project, IPs, with links to QEMU/container processes, VM disks and host netdevs |
| **Storage** (`storage`) | `storage` / Storage | Disks, partitions, device-mapper, LVM PV/VG/LV, MD RAID, loop, zram |
| **Network** (`network`) | `network` / Net | Interfaces, addresses, default routes, veth peers, network namespaces |
| **Sockets** (`sockets`) | `sockets` / Sockets (Tab or `v` menu; GUI **Sock**) | TCP/UDP/raw (IPv4+IPv6), UNIX stream/dgram/seqpacket/abstract, netlink and packet sockets from `/proc/net`; local/remote endpoint, state, UID/user, inode, socket type/flags, owner processes (`/proc/<pid>/fd` ownership edges) and systemd `.socket` unit → listening socket links |
| **TTY & Serial** (`tty`) | `tty` / TTY | Serial ports, virtual consoles, consoles, PTYs |
| **Filesystems** (`filesystem`) | `filesystems` / Filesystems | Filesystems, mounts, swaps |
| **Audio** (`audio`) | `audio` / Audio | ALSA cards/PCMs, PipeWire devices/nodes, PulseAudio nodes/streams, JACK ports, Bluetooth audio |
| **Modules** (`modules`) | `modules` / Modules | Loaded kernel modules |
| **Packages** (`packages`) | `packages` (`pkg`/`pkgs` accepted) / Packages (Tab or `v` menu; GUI **Pkgs**) | Installed OS packages from dpkg (`/var/lib/dpkg/status` + `/var/lib/dpkg/info/*.list`), opkg (`/usr/lib/opkg/status`), apk (`/lib/apk/db/installed`), pacman (`/var/lib/pacman/local/*/desc` + `files`), rpm (`rpm -qa`), snaps (`snap list` / `/snap/*/current/meta/snap.yaml`), installed AppImages (`.AppImage` files in common app dirs plus `*.desktop` Exec entries), and language packages installed outside the OS package manager: pip metadata (`dist-info`/`egg-info`), cargo `~/.cargo/.crates2.json`/`.crates.toml`, npm global `node_modules`, Ruby gem specifications and PHP composer `installed.json`: name, version, arch, manager, installed size, description, maintainer/source/license/URL, install date/revision/channel/categories/language/location, dependency `requires` edges (including virtual Provides, snap base dependencies, pip Requires-Dist and npm/composer dependencies) and package contents (file lists, capped at 100 stored paths per package with full `contents_count`). Package inspectors show clickable **Package dependencies** (jump to dependency package nodes) and **Package contents** (click a path to jump to its hosting mount node) |
| **Aliases** (`naming`) | `aliases` / Aliases | Symlinks, udev names, altnames, MAC aliases. In normal group/tab views aliases are shown when their target is visible; the Aliases-only view lists every alias |

### Edge classes and flow lenses

Every edge is directed **upstream → downstream** and has a class:

- **data** (solid line): physical, logical or capability flow — hardware →
  driver module → logical node (PCI → `snd_hda_intel` → ALSA card; USB →
  `usb_storage` → `sd_mod` → disk; PCI → `igc` → netdev); block → partition →
  PV → VG → LV → filesystem → mount; lower interface → VLAN/bridge/bond →
  address/route; module dependency → module; ALSA card → PCM → PipeWire node →
  stream/JACK port; systemd unit → root process (`runs`) and process → child
  process (`child`); container → root process (`runs`), QEMU process → VM
  (`runs`), host disk → VM (`VM disk`), host netdev → VM/container (`VM
  interface`/`container network`). Driver modules sit between physical hardware and logical
  nodes by default (PCI → driver → ALSA); pass `--flip-module-chain` to reverse
  those module links (logical → driver → hardware).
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

### Device node aliases (`/dev/char`, `/dev/block`)

`/dev/char/<major>:<minor>` and `/dev/block/<major>:<minor>` are major:minor
lookup symlinks (the `/dev/char` and `/dev/block` indexes) to device nodes.
They are collected as ordinary aliases and resolve to exactly the node they
point at:

- `/dev/char/244:0 → ../nvme0` is an alias of the **character device**
  `/dev/nvme0` — the NVMe controller, shown with the **CHR** tile and a
  `character device` subtitle. The alias card is labeled
  `char index symlink`.
- `/dev/block/259:0 → ../nvme0n1` is an alias of the **block disk**
  `/dev/nvme0n1` — the namespace you mount and partition. The alias card is
  labeled `block index symlink`.

`nvme0` (controller character device) and `nvme0n1` (block namespace) are
different Linux devices and different nodes in WIRE. WIRE links them with a
real data edge: `/sys/block/nvme0n1/device -> .../nvme/nvme0` becomes
`nvme0 --namespace disk--> nvme0n1` (and a generic namespace device such as
`ng0n1` is linked as `generic namespace`). Alias tooltips name the target and
its kind (`Alias of nvme0 (character device)`), and the target is what the
dashed `alias of` edge points to.

## Selectors: Linked and Isolate

The GUI and TUI share the **Linked** selector (`l`). Isolation is controlled by
an **Isolation slider** in the GUI inspector; the TUI keeps an `i` toggle for
direct links. Linked and isolation can be active together.

### GUI Isolation slider

The slider has five stops, from least to most isolated:

| Stop | What the canvas shows |
|---|---|
| **Off** | Normal group-chip filtering |
| **Related** | **Only** the selected object and its full relevant closure in the active flow lens (both upstream and downstream) |
| **Direct** | **Only** the selected object and every object directly connected to it by an edge in the active flow lens (upstream and downstream) |
| **Dependencies** | **Only** the selected object and its backing **data-only** dependency chain |
| **Only** | **Only** the selected object |

Group chips are **suspended**, not cleared, at every non-Off stop. They keep
their state and apply again when the slider returns to Off.

#### Dependencies stop

The Dependencies stop is designed for questions like *“what does this mount
actually depend on?”*:

- Starting from the selected object, WIRE follows **data** edges to full depth.
- **Info/alias edges are ignored**, so naming aliases do not appear.
- Ordinary data edges are followed **upstream**, so child mounts and
  downstream consumers do not appear. The **module-provides** chain is always
  followed in backing order — logical device → driver module → hardware — even
  when driver priority is flipped to **MOD→HW** (where those edges point
  downstream). Flipping priority therefore never hides driver modules or
  hardware from Dependencies.
- **Containment edges are not followed**: `mount-parent` (parent mount →
  submount) and `netns` (network namespace → interface) only express placement
  in a hierarchy, not a dependency. This prevents a mount from dragging in the
  parent filesystem and its whole backing stack.
- The traversal still passes **through** filesystem nodes, so the storage
  devices, buses and driver modules behind them are reached.

Example: select `/boot` and drag the slider to **Dependencies**. The map shows
`/boot` plus its backing ext2 filesystem, `sda2`, `sda`, the USB device/root
hub, the PCI controller, and the driver modules (`usb_storage`, `uas`, `sd_mod`,
`xhci_pci`, …). It excludes the parent `/` mount and its NVMe/bcachefs stack,
the `/boot/efi` submount, unrelated storage, and aliases.

Dependency edges are always shown as data dependencies, even when the flow lens
is set to **Info**. The active lens still applies to Related/Direct and to the
Linked closure.

### TUI isolation stops

- `i` toggles isolation Off ↔ the last stop (default **Direct**); `I`
  (Shift+i) cycles Related → Direct → Dependencies → Only selected → Related.
- **Related** is the full relevant closure in the active flow lens; **Direct**
  is the selected object plus its direct upstream/downstream neighbours;
  **Dependencies** is the same backing data-only chain as the GUI (devices,
  buses, modules; module links follow logical → driver → hardware in both
  priority modes; containment and aliases excluded); **Only selected** is the
  selected object alone.
- Every stop ignores tabs, alias visibility and search while active; their
  state is restored when isolation ends.
- With **Linked also on**, the list is the full relevant closure unioned into
  the active stop (equivalent to the GUI's additive Linked behaviour). Turn
  Linked off to return to the stop itself.
- `Esc` turns isolation off first (keeping Linked if on), then clears
  subsystem zoom, then Linked; `i` also turns isolation off.

### Linked

- **GUI:** additive to group chips and to the isolation slider. With only
  **Storage** on and `sda` selected, unrelated storage objects stay visible, the
  disk's closure (hardware chain, volume group, logical volumes, filesystems,
  mounts, modules, aliases) is added even if those groups' chips are off, and
  unrelated hardware remains hidden because the **HW** chip is off. With every
  chip off, Linked alone shows just the closure.
- **Linked is additive to isolation too:** it unions the full relevant closure
  into the selected slider stop. Direct + Linked therefore reproduces the
  earlier isolated-closure view. Because the closure already contains the other
  stops, the scope is effectively the full closure while Linked is on; turn
  Linked off to narrow the map with the slider.
- **TUI:** the list is exactly the closure (a focused list), regardless of the
  active tab, alias setting or search filter. View selectors are left untouched
  and apply again when Linked is turned off.
- Moving selection to a search match, neighbour, breadcrumb or `u`/`d` jump
  re-centres the closure/isolation scope on the new object.
- The closure can be large for highly connected objects (for example a disk
  holding a volume group with many LVs and mounts); use the **Dependencies** or
  **Direct** stops, a **Data**/**Info** lens, or Fit/zoom to keep it readable.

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
walk, so aliases that point at a downstream object are not pulled in unless they
are reachable through the lens along the upstream/downstream directions.

### Controls, counts and status

- **GUI slider:** drag the knob or click anywhere on the inspector track; it
  snaps to the five stops. The readout shows the stop name and object count
  (for example `Dependencies · 12`).
- **Keyboard:** `i` toggles isolation Off ↔ the last non-off stop (default
  **Direct**); `Esc` clears search first, then turns isolation Off, then turns
  Linked off. Clicking the canvas pill also exits isolation.
- The canvas pill shows `Isolated (<stop>) · <label>` (plus `+ Linked` when
  Linked is on) and the scope count.
- The inspector note shows `flow lens: … · isolation: <stop> · N objects (chips
  paused)`.
- The TUI context line shows `isolate: <stop> · N objects`, `linked: N
  relevant` or `isolate+linked: <stop> · N relevant`, and the list title
  identifies the mode/stop.

### Flow lens changes

Changing lens (`f`) while Linked or isolated recomputes the scope immediately.
**Related** and **Direct** follow the active lens. **Dependencies** always uses
backing data edges (including the module chain logical → driver → hardware in
either priority mode) and stays connected even under the Info lens. **Linked**
adds the closure computed in the active lens. For example, switch to **Info**
while isolating a logical volume at Direct to see only its aliases and their
target.

## Subsystem zoom and driver priority (GUI and TUI)

The GUI toolbar and the TUI expose the same `/sys`-modeled subsystem zoom tree
and live driver-priority toggle (both front-ends share the tree in
`internal/subsystem`).

### Subsystem zoom tree (`s` / **SYS**)

In the GUI, the **SYS** button (or key `s`) opens a selector tree modeled on
`/sys` over the canvas; in the TUI, `s` shows the same tree in the right pane.
The branches are:

- `/sys` → `bus` (`pci`, `usb`, `platform`), `class` (`net`, `tty`, `sound`,
  `drm`, `input`, `hidraw`, `leds`, `hwmon`, `power_supply`, `thermal`, `rtc`,
  `tpm`, `watchdog`, `bluetooth`, `rfkill`, `gpio`, `i2c-dev`, `typec`,
  `other`), `block` (`disks`, `partitions`, `device-mapper`, `LVM`, `MD RAID`,
  `loop / zram`), `fs` (`filesystems`, `mounts`, `swaps`), `firmware` (`dmi`,
  `efi`, `boot`), `module`
- `/dev` → `char`, `aliases`
- **All systems** — clears the zoom

Use `↑↓`/`j`/`k`, `Home`/`End` to move, `→`/`←` (or `l`/`h`) to
expand/collapse, `Enter` or click a row to zoom, and `Esc`/`s` or a click
outside to close the tree. The canvas/list then shows only objects in that
subsystem (the GUI fits it to the window and shows a clickable **Subsystem
zoom** pill; the TUI title shows `Subsystem · /sys/... · N shown`).

- Group chips (**tabs** in the TUI) and the alias toggle are **suspended**
  while a subsystem zoom is active; their state is preserved and returns when
  the zoom ends. In the TUI, search still filters within the active branch.
- **Isolation** and **Linked** intersect with the subsystem zoom, so focused
  views stay inside the chosen subsystem.
- **Esc** order: clear search → turn isolation off → clear subsystem zoom →
  turn Linked off. Clicking the GUI pill, choosing **All systems**, or pressing
  `Esc` on the TUI main screen also clears it.
- `s` reopens the tree with the current subsystem highlighted; **Reload** /
  TUI `r` keep the zoom because subsystem IDs are stable paths.
- Selecting a search match outside the zoom clears the subsystem so the match
  is visible (GUI).

### Driver priority (**HW→MOD** / **MOD→HW**, `m`)

The GUI toolbar button and the TUI context chip show the current module-chain
direction:

- **HW→MOD** (default): physical hardware → driver module → logical node,
  e.g. PCI → `snd_hda_intel` → ALSA card; USB → `usb_storage` → `sd_mod` → disk.
- **MOD→HW** (amber): logical node → driver module → physical hardware.

In the GUI click the button or press `m`; in the TUI press `m`. The graph is
re-ranked and the view rebuilt immediately; selection, isolation, Linked and
subsystem zoom are preserved, and **Reload** / **Export** (TUI `r` / `e`) use
the current direction. The same setting can be chosen at startup with
`--flip-module-chain` for `wire gui`, `wire tui`, `wire`, `wire export` and
`wire info`.

## Command-line reference

### Commands

| Command | Purpose |
|---|---|
| `wire [report] [flags]` | UTF-8 flow report to stdout (default). Alias: `wire report`, `wire map` |
| `wire export [flags] [DIR]` | Write text, JSON, DOT, Mermaid or Git snapshot files |
| `wire info [flags] <query>` | Inspect one object and its immediate flows. Aliases: `show`, `inspect` |
| `wire diff --git DIR [flags] <from> [<to>]` | Compare two snapshot commits: added/removed/changed nodes and edges (aliases: `compare`) |
| `wire tui [flags]` | Interactive terminal UI |
| `wire gui [flags]` | Native Wayland/X11 window. Alias: `window` |
| `wire web [flags]` | Local password-protected browser UI (same mode as `wire --web[=PORT]`; `--port N`) |
| `wire version`, `--version` | Print version and JSON format version |
| `wire help`, `--help`, `-h` | Print top-level usage |

### Report flags (`wire`)

| Flag | Default | Meaning |
|---|---|---|
| `-f`, `--format FORMAT` | `text` | `text`, `json`, `dot`, `mermaid` or `git` (aliases: `txt`/`report`/`utf8`, `gv`/`graphviz`, `mmd`/`md`) |
| `-o`, `--output FILE` | stdout | Write output to `FILE`; `-` means stdout. Parent directories are created. For `git`, the destination repo when `--git-dir` is unset |
| `--web[=PORT]` | — | Serve the browser UI on `127.0.0.1:PORT` and open a local browser; bare `--web` or `--web=0` picks a random free port and prints a unique one-time password. Works with `--git`/`--commit`, `--root`, `--no-commands`, `--flip-module-chain`, `--timeout`, `--no-aliases`, `--sections` and `--width`; not with `--output`, `--pager`, non-text `--format`, `--git-dir`, `--extra-commands` or `--git-exclude` |
| `--git-dir DIR` | config `git_dir` or — | Destination Git repository for `--format git` (overrides `--output` and configured `git_dir`) |
| `--git-branch BRANCH` | config `git_branch` or current branch | For `--format git`: commit into `BRANCH` (creates/switches branch); `HOSTNAME` uses the system FQDN |
| `--extra-commands PATH` | — | For `--format git`: run commands listed in a file or a directory of command-list files and commit their output under `extras/` |
| `--extra-timeout SECONDS` | `30` | Per-command timeout for `--extra-commands` |
| `--git-exclude LIST` | — | For `--format git`: comma-separated subsystems to omit from the commit (overrides config/defaults; `--git-exclude ""` disables exclusions; e.g. `processes,services`; aliases such as `procs`, `svc`, `fs`, `hw` accepted) |
| `--git DIR` | — | Load a snapshot from this Git history repository instead of scanning the live system |
| `--commit REF` | `HEAD` for report/export/info | Commit or ref to load with `--git`; omitted in GUI/TUI opens the searchable commit picker |
| `--color MODE` | `auto` | `auto`, `always`, `never` for text output. `auto` honours `NO_COLOR`, `TERM=dumb` and TTY detection |
| `--no-aliases` | off | Hide alias lines and the alias index in text output |
| `--sections LIST` | all | Comma-separated text sections: `boot,storage,network,sockets,tty,audio,filesystems,dm,modules,packages,services,processes,openfiles,virtualization,aliases` |
| `--width N` | `110` | Wrap width for text reports |
| `--root DIR` | `/` | Inspect an alternate filesystem root (testing/debugging) |
| `--no-commands` | off | Never execute optional helper commands |
| `--flip-module-chain` | off | Reverse module links. Default: physical hardware → driver module → logical node (PCI → `snd_hda_intel` → ALSA). Flipped: logical node → driver module → physical hardware (ALSA → `snd_hda_intel` → PCI) |
| `--timeout SECONDS` | `4` | Per-helper command timeout |

`--color` only affects `text` formats; JSON, DOT, Mermaid and Git snapshots
carry their own structural styling.

### Section selection

`--sections` limits text output to the named sections (the header summary is
always printed):

| Section | Contents |
|---|---|
| `boot` | Boot & firmware: DMI/BIOS, UEFI/Legacy mode, EFI entries, bootloaders, menu entries, kernels and access notices |
| `storage` | Storage flow trees from disks, arrays, LVM, bcachefs/btrfs, LUKS, swap |
| `network` | Interface/master/lower/veth trees, addresses, default routes, OVS notes |
| `tty` | Serial ports, UART details, virtual consoles, PTYs and users |
| `audio` | ALSA → PCM → PipeWire → JACK/PulseAudio flows and Bluetooth audio |
| `filesystems` | Filesystem instances **and** all mounts |
| `dm` | Device-mapper mapping table |
| `modules` | Module provides/requires table |
| `packages` | Installed OS packages (dpkg/opkg/apk/pacman/rpm) with manager, version, arch, size, description (`pkg`, `pkgs`, `dpkg`, `rpm`, `apk`, `pacman` accepted) |
| `services` | systemd units with active/enabled state, descriptions and process counts |
| `processes` | PID process tree with user, state, command line and systemd unit |
| `openfiles` | Open file descriptors with fd, path, type, size, mountpoint, filesystem and device (`fd`, `fds` accepted) |
| `virtualization` | VMs and containers with runtime, state, image/OS, resources, ports and summaries (`virt`, `vms`, `containers` accepted) |
| `sockets` | TCP/UDP/raw/UNIX/netlink/packet sockets with state, endpoints, user and owner processes (`socket`, `netsockets` accepted) |
| `aliases` | Alias and name index (omitted by `--no-aliases`) |

Example:

```sh
wire --sections boot,storage,filesystems,aliases --width 132
wire --no-aliases --color never --sections network,modules
```

### Paging output

`wire`, `wire info` and `wire diff` accept `--pager` to pipe human-readable
output through a pager. Flags must come before positional arguments:
`wire --pager --sections storage`, `wire info --pager /dev/sda`,
`wire diff --pager --git REPO HEAD~1 HEAD`. Writing to a named file with
`--output FILE` bypasses the pager.

| Spec | Behaviour |
|---|---|
| `--pager` / `--pager=auto` / `=true` | Page only when stdout is a terminal. Markdown content uses `glow -p -` when `glow` is installed; otherwise `$PAGER` if set, then `less -R` (preserves ANSI colour), then `more`; if none is available output is written directly |
| `--pager=always` | Same pager selection but runs even when stdout is not a terminal (useful for tests/pipes) |
| `--pager=glow` | Use `glow -p -` explicitly |
| `--pager=less` | Use `less -R` explicitly |
| `--pager=more` | Use `more` explicitly |
| `--pager="COMMAND ARGS"` | Run the given command through `/bin/sh -c` with output on stdin (e.g. `--pager="less -RFX"`, `--pager="bat --paging=always"`) |
| `--pager=never` / `=false` / `=off` | Disable paging |

Bare `--pager` does not take a separate argument; use `--pager=glow` (or quote a
command with spaces) rather than `--pager glow`. Explicit pager commands are
runnable shell command lines, so only pass trusted values (same for `$PAGER`).
`--pager` is not used with `--format git` (side-effecting snapshot output) or
`wire export`, and errors from a requested pager produce exit code 1.

```sh
wire --pager --sections storage,network
wire --pager=glow --sections boot
PAGER='less -RFX' wire --pager --no-aliases
wire info --pager=less /dev/sda
wire diff --pager --git /srv/wire-history HEAD~1 HEAD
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
2. **BOOT & FIRMWARE** — DMI/BIOS/system/board/chassis, UEFI/Legacy mode, EFI
   boot entries, bootloaders and menu entries, kernels and any limited-access
   notice (dmidecode/sudo)
3. **STORAGE FLOW** — trees rooted at disks/arrays, through partitions, LVM
   PV → VG → LV, filesystems, mounts, multi-device references, LUKS and swap
4. **NETWORK FLOW** — root/virtual interfaces, master/slave and lower links,
   addresses, default routes, veth peers
5. **NETWORK SOCKETS** — TCP/UDP/raw, UNIX, netlink and packet sockets with
   state, endpoints, user and owning processes
6. **TTY & SERIAL FLOW** — serial ports with UART details, virtual-console grid
   with active VT marked `*`, PTY slaves and process users
7. **AUDIO FLOW** — ALSA cards → PCMs → PipeWire devices/nodes → JACK/PulseAudio
   streams and Bluetooth audio
8. **FILESYSTEMS** and **MOUNTS** — every discovered filesystem instance and
   every mount namespace entry
9. **DEVICE-MAPPER MAPPINGS** — kernel name, mapper name, type, size, slaves,
   filesystem, targets
10. **KERNEL MODULES: PROVIDES / REQUIRES** — size, refcount, driven devices and
    dependencies
11. **SYSTEMD SERVICES & UNITS** — units with state, description, process count
    and mount/dependency summary
12. **PROCESS TREE** — indented PID parent → child tree with user, state,
    command line and owning systemd unit
13. **OPEN FILE DESCRIPTORS** — per-process files with fd, path, type/size and
    mount/filesystem/device dependencies
14. **VIRTUAL MACHINES & CONTAINERS** — libvirt VMs and Docker/Podman/Incus/
    LXD/LXC containers with runtime, state and image/OS/resource/port summary
15. **ALIAS & NAME INDEX** — grouped `alias → target`
16. **NOTES & WARNINGS**, then **sources**

Colour uses 24-bit ANSI SGR and is only emitted when enabled/detected.

### JSON (`json`)

Pretty-printed with stable sorted nodes, edges and a summary. Top-level
schema (`format_version` is `1`):

```json
{
  "format_version": 1,
  "generator": "wire 1.9.0",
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
| `group` | Primary group (`hardware`, `boot`, `services`, `processes`, `openfiles`, `virtualization`, `storage`, `network`, `sockets`, `tty`, `filesystem`, `audio`, `modules`, `naming`) |
| `label`, `title`, `subtitle`, `status` | Display strings and state (`active`, `inactive`, `down`, `unbound`, `loaded`, `mounted`, `limited`, `available`, …) |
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

## Historical snapshots with Git

The `git` output format stores snapshots as subsystem objects in a repository;
`--git` loads them back for reports, exports, `info`, the TUI and the GUI.

For a history repo with one branch per system, `wire gui --git REPO --compare`
or `wire tui --git REPO --compare` (shortcut `C` in either UI) opens a branch
picker listing all local branches; select a base branch and a second branch to
show the snapshot diff overlay with added/removed/changed objects and edges
highlighted. `wire diff --git REPO BRANCH_A BRANCH_B` compares branches
non-interactively too.

`wire --format git --git-dir REPO` (or `--output REPO`) stores one snapshot as
a new commit on the repository's current branch, or on the branch selected by
`--git-branch BRANCH` / config `git_branch`. The special value `HOSTNAME`
(case-insensitive) uses the system FQDN as the branch name. A missing branch is
created from the current `HEAD` commit and checked out; an existing branch is
checked out, committed, and kept independent. A missing or empty directory is
initialised as a repository on `main`; existing commits, branches and unrelated
tracked files are preserved. Bare repositories are supported (the branch ref
is updated without touching a worktree). WIRE uses the `git` executable with
plumbing (`hash-object`/`mktree`/`commit-tree`/`update-ref`); it never pushes or
fetches.

Commit layout:

```text
snapshot.json                 manifest + metadata + subsystem index
extras/manifest.json          optional command outputs metadata (--extra-commands)
extras/<id>.<ext>             raw captured output files (txt/md/json/yaml/toml)
subsystems/audio.json         nodes + outgoing edges for group audio
subsystems/boot.json
subsystems/filesystem.json
subsystems/hardware.json
subsystems/modules.json
subsystems/naming.json
subsystems/network.json
subsystems/processes.json
subsystems/services.json
subsystems/storage.json
subsystems/tty.json
```

- Only non-empty subsystems are written. Each `subsystems/<group>.json` file has
  `format_version`, `group`, `title`, `nodes` and `edges`.
- Every edge is stored once, in the file for its upstream (`from`) node's
  group; an edge whose upstream group is unknown falls back to the downstream
  group (`other` if both are missing).
- `snapshot.json` mirrors the graph metadata (`generator`, `generated_at`,
  `hostname`, `kernel`, `os`, `uid`, `is_root`), `warnings`, `sources`,
  `summary` and a `subsystems` list with group/title/file/node/edge counts.
  Excluded subsystems (from defaults, config or `--git-exclude`) are recorded
  in `excluded_subsystems`.
- Nodes and edges are sorted deterministically and JSON keys are stable, so Git
  deltas and diffs stay meaningful across snapshots. Commit messages default to
  `wire snapshot: <hostname> <UTC timestamp>`.
- In a non-bare repository the worktree snapshot files and index are updated to
  match the new commit (staged unrelated changes cause a clear error rather than
  being committed or discarded). A bare repository only receives objects/refs.

Extra command data (`--extra-commands PATH` or config `extra_commands`):

```sh
# Single file: one shell command per line (# comments and blank lines ignored)
wire --format git --git-dir /srv/wire-history --extra-commands checks.txt

# Directory: every regular file (recursively, in relative path order) is a
# command list; filenames become source labels / id prefixes
wire --format git --git-dir /srv/wire-history --extra-commands /etc/wire/checks.d
```

- Path can be a file or directory. Each file contains shell commands, one per
  line; lines starting with `#` after optional whitespace and blank lines are
  ignored. Commands run through `/bin/sh -c` **with the invoking user's
  privileges** — only point this at trusted command lists (especially under
  cron/systemd timers).
- Each command runs in its own process group with a per-command timeout
  (`--extra-timeout`, default 30 seconds). Stdout is saved as the output content;
  stderr is recorded in the manifest (`stderr`), along with `exit_code`,
  `duration_ms`, source file and line, `bytes`, detected `format` and output
  `file`. Timeouts are killed as a process group and reported with `error` and
  `exit_code: -1`.
- Output IDs (and therefore filenames) are derived from a sanitised/stripped
  version of the command itself: lower-cased, quotes/backticks and control
  characters removed, spaces as well as colons/semicolons and other punctuation
  converted to collapsed `_`/`-` separators (for example
  `printf '{"ok":true}\n'` → `printf_ok_true_n`). A command line ending with
  `##name##` uses `name` for its output filename instead, without passing the
  marker to the shell; the name is sanitised the same way. IDs are capped in
  length and made unique with `-2`, `-3`, … suffixes when commands sanitise to
  the same name, repeat, or an explicit name collides with another output ID.
  If the command is entirely punctuation the command-list filename is used as
  fallback. Extensions follow the detected or declared format: `.txt`, `.md`,
  `.json`, `.yaml`, `.toml`.

  ```sh
  # -> extras/disk_usage.txt (marker is stripped before running the command)
  df -h ##disk usage##
  ```
- `extras/manifest.json` lists every command run (`id`, `source`, `line`,
  `command`, `exit_code`, `error`, `stderr`, `duration_ms`, `format`, `file`,
  `bytes`); each `extras/<id>.<ext>` contains the raw stdout bytes. Scripts can
  read them with `git show HEAD:extras/manifest.json` and
  `git show HEAD:extras/<id>.<ext>`.
- Format detection is conservative: valid JSON is detected as JSON, TOML uses
  key/section line patterns, YAML needs multi-key lines, Markdown needs
  headings/fences, otherwise text. The GUI viewer can override the format for
  any item (Auto/Text/Markdown/JSON/YAML/TOML).
- `--extra-commands`/config `extra_commands` are accepted by
  `wire --format git` and `wire export --formats git` (the CLI flag is rejected
  for other output formats). Running a new commit without extras removes stale
  `extras/` files from that commit and the worktree, while older commits keep
  their own data.

Default exclusions and configuration:

- By default `wire --format git` and `wire export --formats git` omit volatile
  runtime subsystems that change constantly: **`processes`**, **`openfiles`**
  (FDs) and **`sockets`**. Static inventory (hardware, storage, filesystems,
  network, boot, modules, services, aliases, …) is saved.
- Two optional JSON policy files are supported:
  - global: `$XDG_CONFIG_HOME/wire/git.json` (normally
    `~/.config/wire/git.json`);
  - repository: `wire-git.json` at the history repository root (commit it so
    clones share the policy; bare repositories read it from `HEAD`).
  Repository fields override matching global fields; missing files are fine and
  malformed JSON or unknown groups fail with exit 2.
- Schema:

  ```json
  {
    "git_dir": "~/wire-history",
    "git_branch": "HOSTNAME",
    "extra_commands": ["uname -a", "df -h"],
    "exclude": ["services", "modules"],
    "include": [],
    "defaults": true
  }
  ```

  - `git_dir`: optional default history-repository path for `wire --format git`
    and `wire export --formats git` when `--git-dir`/`--output`/`--dir`/positional
    `DIR` is omitted (global config only; a leading `~`/`~/` expands to the
    user home directory). CLI destination flags always override it.
  - `git_branch`: optional default branch to commit into (repo config overrides
    global; CLI `--git-branch` overrides both). `HOSTNAME` (case-insensitive)
    resolves to the system FQDN. Empty or omitted uses the repository's current
    branch.
  - `extra_commands`: optional inline array of shell commands captured into
    `extras/` on every `wire --format git` / `wire export --formats git`
    snapshot (same execution/timeout behaviour as `--extra-commands PATH`;
    blank lines and `#` comments are ignored). Repo config overrides the global
    array; an explicit empty array clears inherited commands. CLI
    `--extra-commands PATH` overrides config extras completely, and
    `--extra-commands ""` disables configured extras for one run. Commands run
    with your user privileges — only use trusted config/`wire-git.json` files
    (especially in shared history repositories).
  - `exclude`: extra subsystem names/aliases to omit (always wins).
  - `include`: non-empty whitelist; only these subsystems are saved and it
    supersedes the automatic volatile defaults (so you can explicitly save
    `processes`). Empty or omitted means no whitelist.
  - `defaults`: when `include` is empty, `true` (or omitted) applies the
    built-in exclusions (`processes`, `openfiles`, `sockets`); set `false` to
    save every subsystem except `exclude`.
- Examples:

  ```sh
  # Global: default history repo and also exclude services
  mkdir -p ~/.config/wire
  printf '{"git_dir":"~/wire-history","git_branch":"HOSTNAME","exclude":["services"]}\n' > ~/.config/wire/git.json

  # History repo: save only storage, network and services
  cat >/srv/wire-history/wire-git.json <<'JSON'
  {"include":["storage","network","services"]}
  JSON
  ```

- `--git-exclude LIST` (available on `wire --format git` and
  `wire export --formats git`) overrides both config files and the built-in
  defaults completely; `--git-exclude ""` disables exclusions and saves every
  subsystem:

  ```sh
  # Explicit list (save processes too, but omit services)
  wire --format git --git-dir /srv/wire-history --git-exclude services,openfiles,sockets
  ```

- `LIST` is comma-separated subsystem names or aliases: `hardware`/`hw`,
  `boot`/`bios`/`firmware`, `services`/`service`/`svc`/`units`/`systemd`, `sockets`/`sock`, `openfiles`/`fd`/`fds`,
  `processes`/`process`/`proc`/`procs`/`pids`, `storage`, `network`/`net`,
  `tty`, `filesystem`/`filesystems`/`fs`, `audio`,
  `modules`/`module`/`mods`, `naming`/`aliases`/`alias`. Unknown names are a
  usage error (exit 2). The option is only accepted with the git format in
  `wire --format git` and `wire export --formats git`.
- Excluded groups get no `subsystems/<group>.json` file. Nodes in those groups
  and every edge with an excluded endpoint are dropped from the remaining
  subsystem files, so loaded snapshots have no dangling edges. The manifest
  `summary` and `subsystems` index describe only what was included, and
  `excluded_subsystems` lists the omitted groups (canonical names, ordered).
- Excluding a group removes its old `subsystems/<group>.json` from the new
  commit and the non-bare worktree. Earlier commits keep their own data, so
  `wire diff` across an exclusion boundary reports the omitted subsystems as
  changes. Re-including a group later restores its file and clears
  `excluded_subsystems` when nothing is excluded.
- Snapshots written with exclusions load normally with `wire --git`, reports,
  `info`, `diff`, TUI and GUI; excluded group chips simply have no objects.
- Other common choices: `services` (runtime counters/process counts),
  `naming` (alias churn) or `modules` (refcounts). `processes` (PIDs/memory/
  command lines) changes constantly and is excluded by default.

Viewing captured data: load a snapshot containing extras with
`wire gui --git /srv/wire-history [--commit REF]` or
`wire tui --git /srv/wire-history [--commit REF]`, then click the GUI **Data**
header button / press `x` in either interface. The viewer lists every captured
command with format badge, source/line, exit status and duration; click or
`↑`/`↓` to select, then read it as rendered Markdown, pretty-printed JSON,
syntax-tinted YAML/TOML or plain text. Use the format chips / `t` to cycle
Auto → Text → Markdown → JSON → YAML → TOML, `PgUp`/`PgDn`/wheel/`Home`/`End`
to scroll content, and `Esc` to close. In the TUI the output list replaces the
left pane while viewing; mouse clicks on its rows select an output and wheel
over the right pane scrolls content. Erroring commands show exit
code/error/stderr metadata (and stderr is used as the viewer content when
stdout is empty).

Historical input:

```sh
# Load a commit instead of collecting live data (report/export/info)
wire --git /srv/wire-history --format json | jq '.summary'
wire --git /srv/wire-history --commit HEAD~1 --format text --sections storage
wire export --git /srv/wire-history --formats text,json --dir ./out
wire info --git /srv/wire-history blk:sda

# GUI/TUI: omit --commit to start with the searchable commit picker
wire gui --git /srv/wire-history
wire tui --git /srv/wire-history
wire gui --git /srv/wire-history --commit v2026-12-23   # load directly; h reopens picker
```

`--git` takes precedence over live collection flags (`--root`, `--no-commands`,
`--timeout`, `--flip-module-chain`). In the GUI/TUI, the commit picker filters
by hash, short hash, date, author, email and commit subject; `↑`/`↓`,
`PgUp`/`PgDn`, `Home`/`End` move, `Enter` or click loads the commit, and `Esc`
closes. `h` (or the GUI **History** header button) reopens it; `r`/Reload
re-reads the current commit. Loading a commit resets selection/isolation/
Linked/subsystem zoom/search for the new graph while keeping view preferences
such as groups, flow lens, spacing and window/tab layout.

Automation with cron or a systemd timer:

```cron
# Every 15 minutes, append a snapshot commit to a dedicated history repo
*/15 * * * * /usr/bin/wire --format git --git-dir /srv/wire-history \
  >>/var/log/wire-history.log 2>&1
```

```sh
# Or ship the example units from packaging/systemd/ and adjust --git-dir
sudo cp packaging/systemd/wire-snapshot.service packaging/systemd/wire-snapshot.timer /etc/systemd/system/
sudo systemctl edit wire-snapshot.service      # set the repository path / flags
sudo systemctl enable --now wire-snapshot.timer
```

Scripts can query the repository with ordinary Git tools, for example:

```sh
git -C /srv/wire-history log --oneline
git -C /srv/wire-history show HEAD:subsystems/storage.json | jq '.nodes[] | .label'
git -C /srv/wire-history show HEAD~1:subsystems/network.json | jq '.edges[] | select(.kind=="route")'
```

If the repository has no commits or the selected commit has no `snapshot.json`,
the command exits with an error. WIRE snapshots are read-only history: use
`wire --git` to inspect them, and `--format git` to commit new live snapshots.

### Comparing commits (`wire diff`)

`wire diff` compares two snapshot commits and reports what changed:

```sh
wire diff --git /srv/wire-history HEAD~1 HEAD
wire diff --git /srv/wire-history --format json HEAD~1..HEAD | jq '.summary'
wire diff --git /srv/wire-history --format dot HEAD~24 HEAD | dot -Tsvg -o diff.svg
wire diff --git /srv/wire-history --format mermaid --output diff.mmd HEAD~24 HEAD
```

Usage and flags:

```text
wire diff --git DIR [flags] <from> [<to>]
wire diff --git DIR [flags] <from>..<to>      # .. or ... ranges are accepted

  --git DIR               history repository containing both commits (required)
  --format, -f FORMAT     text | json | dot | mermaid       (default text)
  --output, -o FILE       write output to FILE instead of stdout
  --color MODE            auto | always | never             (default auto)
  --pager[=MODE]          page stdout with glow/less/$PAGER (see Paging output)
```

- `TO` defaults to `HEAD` when only one revision is given. Flags must precede
  revisions, like every WIRE command (`wire diff --format json --git REPO A B`).
- Nodes are matched by ID. A node is **added** when only in `to`, **removed**
  when only in `from`, and **changed** when any of `kind`, `group`, `label`,
  `title`, `subtitle`, `status` or an attribute value differs. Attribute
  changes use field names `attr.<key>`; layout-derived `rank` is ignored.
- Edges are matched by identity `(from, to, class, label)`; added/removed
  edges are classified directly and an edge whose `kind` changed is reported as
  changed (`kind: old → new`).
- Text output prints commits, snapshot metadata, a count summary with per-group
  node deltas, then `NODES ADDED/REMOVED/CHANGED` and
  `EDGES ADDED/REMOVED/CHANGED` sections (colour: green/red/amber markers;
  multi-line attribute values are shown as `from:`/`to:` blocks). If the
  snapshots are identical it prints `No differences between the two snapshots.`
- JSON output has `from`/`to` snapshot metadata, `summary` counts, and
  `nodes`/`edges` objects each with `added`, `removed` and `changed` arrays.
  Node changes include `before`, `after` and a `changes` list of
  `{field, from, to}`; edge changes include `before`, `after` and `changes`.
  Unchanged nodes referenced by changed edges are available to graph renderers
  but are not emitted as extra JSON fields.
- DOT and Mermaid outputs draw only changed nodes/edges plus grey context
  endpoints: added nodes/edges green, removed red, changed amber; removed and
  changed edges are dashed/dotted.
- Unknown revisions or a repository without snapshot commits fail with exit
  code `1`; missing `--git`, missing/extra revisions or bad formats exit `2`.
- The GUI and TUI have interactive diff viewers too: start with
  `wire gui --git REPO` or `wire tui --git REPO`, press `D` and choose a commit
  to compare with the currently displayed snapshot (Enter opens the diff). In
  the commit picker (`h`/History), `Ctrl+B` or the GUI **Set base** button marks
  the highlighted commit as the diff base, `Ctrl+D` or the GUI **Diff** button
  compares that base (or the current snapshot) with the highlighted commit, and
  Enter loads the commit normally when not in `D` diff-pick mode. The diff view
  has a summary/group overview in the left pane and a scrollable coloured diff
  in the right pane (`↑`/`↓` or `j`/`k`, PgUp/PgDn, Home/End, mouse wheel;
  `Esc`/`q`/`D` closes; `h` opens history). `D`/`Ctrl+D` are not used for
  filtering because typing in the picker remains the search input.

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
| `--dir DIR` | `wire-export` (or config `git_dir` for git format) | Output directory (a positional `DIR` overrides it; for git format configured `git_dir` applies when no `--dir`/positional is given) |
| `--prefix NAME` | `wire` | Filename prefix (`NAME.txt`, `NAME.json`, …) |
| `--formats LIST` | `text,json,dot,mermaid` | Comma-separated subset; `git` must be selected alone and treats `DIR` as the history repository |
| `--git DIR`, `--commit REF` | — | Read the snapshot from a Git history repo instead of collecting live data |
| `--extra-commands PATH`, `--extra-timeout SECONDS` | — / `30` | With `git` format: run command-list file/directory and store outputs with the commit |
| `--git-branch BRANCH` | config `git_branch` or current branch | With `git` format: commit into `BRANCH`; `HOSTNAME` uses the system FQDN |
| `--git-exclude LIST` | — | With `git` format: comma-separated subsystems to omit (overrides config/defaults; empty disables exclusions) |
| `--color MODE` | `never` | Colour for the text export |
| `--no-aliases` | off | Hide aliases in the text export |
| `--width N` | `110` | Text wrap width |
| `--root`, `--no-commands`, `--flip-module-chain`, `--timeout` | — | As for the report command |

Examples:

```sh
wire export --no-aliases ./out
wire export --formats json,dot --prefix host1 ./out
wire export --dir ./wire-export --prefix snap
wire export --formats git --dir /srv/wire-history
wire export --git /srv/wire-history --formats json --dir ./historical-out
```

Each written path and its byte count is printed to stdout.

The GUI **Export** button and TUI `e` key write the unprefixed four full-graph
files (`wire.*`) to `./wire-export/` in the current working directory, using
the graph currently held in memory. GUI **Export view** / `Shift+E` and TUI `E`
write only the currently visible objects/edges as `wire-view.*` (filters,
Linked/isolation, subsystem zoom and search scope applied).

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

Flags: `--format`/`-f text|json`, `--color`, `--pager[=MODE]`, `--git DIR`,
`--commit REF`, `--root`, `--no-commands`, `--flip-module-chain`, `--timeout`.

Examples:

```sh
wire info /dev/dm-3
wire info blk:sda
wire info 'disk/by-uuid/598b96bf-940b-4afb-81fd-b3d9e219d96d'
wire info --format json 10.88.8.254
wire info --git /srv/wire-history --commit HEAD~1 blk:sda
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
  --flip-module-chain          reverse module links (logical -> driver -> hardware)
  --timeout SECONDS            helper command timeout (default 4)
  --snapshot FILE              render one PNG and exit (debug/docs)
  --no-settings                do not load or save persistent GUI preferences
  --reset-settings             delete saved GUI preferences before starting
  --git DIR                    explore snapshots from a Git history repo
  --commit REF                 load this commit directly (omit to open the picker)
```

The GUI has a toolbar with **All**, **Linked** and group chips (including
**Svc** for systemd services and **Procs** for the process tree), flow lens
segments, search and zoom; a pan/zoom
canvas; a scrollable inspector with the **Isolation** slider and flow buttons;
and a footer with status, the **Spacing** slider and key hints. Spacing is
intelligent: crowded tiers automatically expand their local vertical and
adjacent horizontal gaps on top of the slider's base factor, while sparse tiers
stay compact. The toolbar also has the **HW→MOD / MOD→HW** driver priority
button (`m`) and the **SYS** subsystem zoom tree button (`s`). Search shows a
multi-match results dropdown with keyboard/mouse selection. Right-click any
object card for actions (center, walk, isolate, Linked, export visible view).
Header **Export** (`e`) writes the full graph; **Export view** (`Shift+E`) writes
only the visible scope as `wire-view.*`. When a git snapshot contains extra
command data, a **Data** header button (`x`) opens a viewer for text, Markdown,
JSON, YAML and TOML outputs saved with the commit. Every card, chip, button, slider, row,
attribute and status area has a hover tooltip (suppressed while typing in
search). Click an already-selected object (or its breadcrumb segment) again to
deselect it; deselection during Isolate turns isolation off, while
Linked/subsystem zoom remain active. Group chips, flow lens, base spacing,
driver priority and window size are saved on exit and restored next launch
(`--no-settings` disables, `--reset-settings` starts from defaults; see
[Persistent settings](gui-guide.md#persistent-settings)). Minimum window width
is 1120 logical pixels. See the [GUI guide](gui-guide.md) for every control.

### TUI

```sh
wire tui [flags]
  --no-aliases                 start with aliases hidden
  --root DIR                   alternate filesystem root
  --no-commands                do not run optional helpers
  --flip-module-chain          reverse module links (logical -> driver -> hardware)
  --timeout SECONDS            helper command timeout (default 4)
  --no-settings                do not load or save persistent TUI preferences
  --reset-settings             delete saved TUI preferences before starting
  --git DIR                    explore snapshots from a Git history repo
  --commit REF                 load this commit directly (omit to open the picker)
```

Requires at least 70×16 terminal cells. Provides views for each group
(including **Services** on `Tab`), search with arrow navigation through filtered
results, upstream/downstream walk with chooser, history, flow lenses,
Linked/isolation stops, mouse clicks/wheel, live driver-priority toggle (`m`),
the `/sys`-modeled subsystem zoom tree (`s`), scrollable help, reload, full
export (`e`) and visible-view export (`E`). The active tab, alias visibility,
flow lens and driver priority are saved on exit and restored next launch
(`--no-settings` disables, `--reset-settings` starts from defaults; see
[Persistent settings](tui-guide.md#persistent-settings)). See the
[TUI guide](tui-guide.md).

### Web UI

`wire --web` starts WIRE's interactive browser front-end on a loopback-only HTTP
server, opens the default browser when a graphical session is available, and
prints the URL and a unique one-time password to the terminal:

```sh
wire --web                 # random free port + password
wire --web=8080            # fixed port 127.0.0.1:8080
wire web                   # equivalent subcommand; --port 8080
wire --web --git /srv/wire-history --commit HEAD~1
wire --web --no-commands --no-aliases --sections boot,storage --width 120
```

```text
  WIRE web UI  http://127.0.0.1:43123/
  Password     aB3d-E5fG-hJ7k-Lm9n

  Opening the local browser… Enter the password above to unlock the UI.
  Listening on 127.0.0.1 only. Press Ctrl+C to stop.
```

The browser opens on a password form; enter the password printed in the
terminal. A new random 16-character password is generated on every start (shown
in four groups; hyphens are optional when typing). Sessions last 12 hours or
until **Logout** / `Ctrl+C`. The server binds to `127.0.0.1` only, rejects
non-loopback `Host` headers and cross-origin form posts, and requires the
session cookie for the app page and all `/api/*` endpoints. Static app
assets are served without secrets. Set `WIRE_NO_BROWSER=1` to skip launching a
browser (for example on a headless host or when using SSH port forwarding);
`BROWSER` overrides the browser command (it may be a colon-separated list).

The web UI includes:

- **First-use guide:** on the first visit (no `wire.firstUseSeen` marker in
  browser local storage), a **First use — jump into WIRE** modal highlights the
  view selector (`Views`/`v`), whitelist/blacklist filters (`Filters`/`F` and
  right-click attribute rows), clickable inspector references/FDs and
  shortcuts; **Start exploring**, the backdrop or `Esc` dismisses it and stores
  the marker.
- **Flow map canvas:** pan by dragging the background or scrolling the wheel
  (pans vertically; `Shift`+wheel pans horizontally), zoom with `Ctrl`+wheel
  (or `⌘`+wheel on macOS) or **+**/**−**/**Fit**, click an object to inspect
  it, double-click to center it, and hover for a tooltip. **Spacing**
  (0.40×–2.50×) relayouts the map with adaptive dense-tier expansion.
- **Dynamic node budget:** large views default to a fair **120-object** slice
  (selected object, search matches and direct neighbours first) and show a
  canvas banner with **+120**, **All** and **Auto** (or **Auto limit**) buttons;
  `n` expands one step and `N` toggles show-all ↔ automatic limit. Jumping to a
  hidden object from search or a reference includes it automatically.
- **Search (`/`):** multi-match dropdown over labels, IDs, titles, attributes
  and kinds; `↑`/`↓` move through results, `Enter` selects, `Esc` clears.
  Selecting a hidden object auto-enables its group.
- **View selector (Views button / `v`):** modal list of All plus every group
  view (Storage, Network, TTY, Filesystems, Audio, Hardware, Modules, Aliases,
  Boot & BIOS, Services, Processes, VMs & Containers, Sockets, Open Files,
  Packages) with
  object counts and the current view marked. `↑`/`↓`/`j`/`k`/`PgUp`/`PgDn`/
  `Home`/`End` move, `Enter` or click selects, `Esc`/`v` closes. Selecting a
  view enables only that group (or all groups for All); chips remain available
  to customize afterward.
- **Group chips:** an **All** toggle plus Hardware, Boot & BIOS, Services,
  Processes, Open Files, VMs & Containers, Storage, Network, Sockets, TTY &
  Serial, Filesystems, Audio, Modules, Packages and Aliases; defaults match the
  GUI (Services/Processes/VMs & Containers/Sockets/Open Files/Modules/Packages/
  Aliases off, Aliases hidden with `--no-aliases`). The **All** toggle enables every
  system/group when any is off and disables every system when all are on. Chips
  are suspended while isolation is active. With Modules off, hidden-module
  paths are bridged with a `via <module>` edge so visible hardware still links
  to its logical device (e.g. USB → ALSA card).
- **Flow lens:** **All**, **Data** and **Info** (alias) flows; shortcut `f`
  cycles them. **Linked** (`l`) keeps the selected object's full relevant
  closure visible even when its groups are off.
- **Isolation:** **Off**, **Related** (full closure), **Direct** (immediate
  neighbours), **Dependencies** (backing data-only chain: devices, buses and
  driver modules, excluding parent mounts/aliases) and **Only selected**.
  `i` toggles Off ↔ last stop; `Esc` clears search, then turns isolation off,
  then Linked.
- **Inspector:** group/kind/status badges, node ID, all attributes and
  clickable **Upstream** and **Downstream** flow lists in the active lens.
  Attribute rows whose values reference another object (parent PID/systemd
  unit/device/path/mount/module/target, etc.) are clickable and jump to that
  object; clickable upstream/downstream rows and clickable attribute values
  work the same way as in the GUI/TUI.
- **Field filters:** right-click any inspector attribute row to open a menu
  with **Whitelist State = LISTEN** (show only objects whose field equals that
  value) or **Blacklist State = LISTEN** (hide matching objects). **Filters**
  in the header or `F` opens the filter editor: click a row/`w` to toggle
  whitelist↔blacklist, click **×**/`d`/Del to remove, **Clear all**/`c` removes
  every filter; `Esc`/`F` closes. Active filters also appear in the status
  bar and compose with group chips, views, isolation and search.
  Buttons center the object, toggle Linked/isolation, or copy its ID.
- **Report and export:** **Report** opens the rendered text report (limited by
  `--sections`/`--width`, aliases respecting `--no-aliases`); **Export**
  downloads the text report, JSON snapshot, Graphviz DOT or Mermaid from
  `/api/export?format=…`.
- **Snapshots:** `--web` accepts `--git DIR [--commit REF]` and displays the
  snapshot commit in the header; `--root`, `--no-commands`,
  `--flip-module-chain` and `--timeout` control collection exactly as in other
  modes.

`--web` cannot be combined with `--output`, `--pager`, `--format` other than
`text`, `--git-dir`, `--extra-commands` or `--git-exclude`. The server is
intended for local use; use SSH port forwarding rather than exposing the port,
and stop the process with `Ctrl+C` when finished.

## Boot and BIOS information

WIRE collects firmware, system-identity and boot data into the **Boot & BIOS**
group (`boot`). It appears in the GUI toolbar as **Boot**, in the TUI as view
`0`, in text reports as the **BOOT & FIRMWARE** section, and in JSON/DOT/Mermaid
exports automatically.

### Objects and flows

| Object / kind | What it represents |
|---|---|
| `bios:0` (`bios`) | SMBIOS BIOS Information: vendor, version, release date, ROM/runtime size, address, revisions, characteristics, SMBIOS version |
| `system:1` (`system`) | System Information: manufacturer, product name, version, serial, UUID, SKU, family, wake-up type |
| `baseboard:2` (`baseboard`) | Base Board Information: manufacturer, product, version, serial, asset tag, board type, location |
| `chassis:3` (`chassis`) | Chassis Information: manufacturer, type (e.g. `Mini PC`), version, serial, asset tag, boot/power/thermal/security state |
| `boot:mode` (`boot`) | UEFI or Legacy BIOS, firmware bitness, Secure Boot and Setup mode, firmware vendor, EFI boot order/current/timeout |
| `boot:efi:XXXX` (`efi-entry`) | UEFI boot entries (Boot0008 `debian`, USB media, etc.): active/current/order, partition GUID, loader path, device path |
| `boot:loader:grub`, `boot:loader:systemd-boot` (`bootloader`) | Discovered bootloader and config location/entry count/default |
| `boot:grub:N`, `boot:sd-boot:N` (`boot-entry`) | Bootloader menu entries: title, kernel image, initrd, command line, root spec, recovery/default/current flags |
| `boot:kernel` (`kernel`) | Running kernel: release, boot image, initrd, full command line, root/resume/rootfstype |
| `boot:kernel:<release>` (`kernel`) | Other installed kernels referenced by menu entries |

Edges connect the boot chain to the rest of the map:

- `bios:0 → boot:mode` (`firmware`) and `boot:mode → boot:efi:XXXX` (`boot option`)
- ESP filesystem/partition `→ boot:efi:XXXX` (`boot entry`) when the EFI
  partition GUID matches a block partition (`partuuid`)
- current EFI entry `→ bootloader` (`loads`); `/boot` filesystem `→ bootloader`
  (`bootloader files`)
- `bootloader → boot-entry` (`menu entry`); `boot-entry → kernel` (`boots`)
- `boot:mode → boot:kernel` when no bootloader menu is found
- each kernel `→` its root filesystem (`boots root`, an informational edge from
  `root=UUID=…`/`PARTUUID=…`/`LABEL=…`/`/dev/…`)

That makes the chain explorable end to end: select `/` → downstream `/boot` →
filesystem → GRUB → menu entry → kernel, or select BIOS → UEFI mode → EFI
entry → GRUB → running kernel.

### Examples

```sh
wire --sections boot
wire --color always --sections boot,storage
wire info bios:0
wire info boot:kernel
wire info boot:efi:0008
wire info boot:grub:2
wire --format json | jq '.nodes[] | select(.group=="boot")'
```

In the GUI, enable **Boot** (on by default) and click any BIOS/system/EFI/
bootloader/kernel card; the inspector shows all SMBIOS or boot attributes.
In the TUI press `0` or cycle with `Tab`.

### Sources and sudo/root notification

- **DMI/SMBIOS:** WIRE runs `dmidecode` when available (searching `PATH` and
  common `/usr/sbin`, `/sbin` paths). If it cannot run, WIRE falls back to
  readable fields in `/sys/class/dmi/id`.
- **EFI boot entries:** `efibootmgr -v` when available, otherwise raw
  `BootXXXX`/`BootOrder`/`BootCurrent` variables from
  `/sys/firmware/efi/efivars`.
- **Boot mode:** `/sys/firmware/efi`, `fw_platform_size`, `fw_vendor`,
  `SecureBoot`/`SetupMode` EFI variables.
- **Bootloaders:** `/boot/grub/grub.cfg` (and common GRUB paths), systemd-boot
  `loader/entries/*.conf`.
- **Kernel:** `/proc/cmdline`, `/proc/sys/kernel/osrelease`, kernel/initrd
  files under `/boot`.

`dmidecode` normally needs **root/sudo** to read the SMBIOS tables, and some
`/sys/class/dmi/id` fields (serials, UUID) are root-only. When full data is not
available:

- the Boot section starts with a `!` notice and the same message appears in
  **NOTES & WARNINGS** and JSON `warnings`;
- the DMI nodes get status **`limited`**, a subtitle suffix `limited`, and
  attributes `Access: limited — run with sudo/root for full SMBIOS details` and
  `Notice: <full message>`;
- the GUI inspector and TUI detail pane show those attributes and the amber
  `limited` status.

To get the complete information, run WIRE as root (`sudo wire`, `sudo wire tui`,
or `sudo -E wire gui …` so display variables are preserved) and ensure
`dmidecode` (and optionally `efibootmgr`) is installed. Example notice:

> BIOS/DMI details are limited: dmidecode requires sudo/root access to read
> SMBIOS tables. Run WIRE with sudo (or as root) for full BIOS, system,
> baseboard and chassis details.

If `dmidecode` is absent the notice also tells you to install it. If
`--no-commands` is used, the notice explains that helper commands were disabled
and how to rerun as root without it. UEFI boot entries may also be restricted
when neither `efibootmgr` nor efivarfs is readable; a separate warning is
added in that case.

## What is scanned

| Source | Used for |
|---|---|
| `dmidecode` (optional helper) | Full SMBIOS tables: BIOS (type 0), System (1), Baseboard (2), Chassis (3); needs sudo/root for full data |
| `/sys/class/dmi/id` | Non-root fallback DMI identity fields (vendor, product, board, chassis type, BIOS version/date); serials/UUID may be root-only |
| `/sys/firmware/efi`, EFI variables | UEFI vs Legacy, firmware bitness/vendor, Secure Boot/Setup mode, raw BootOrder/BootCurrent/BootXXXX entries |
| `efibootmgr -v` (optional helper) | UEFI boot entries with descriptions, device paths, active/current flags and partition GUIDs |
| `/proc/cmdline`, `/proc/sys/kernel/osrelease`, `/boot/vmlinuz-*`, `/boot/initrd*` | Running kernel, boot image, initrd, command line, root/resume/rootfstype |
| `/boot/grub/grub.cfg` (and common GRUB paths), systemd-boot `loader/entries/*.conf` | Bootloader and menu entries (title, kernel, initrd, cmdline, default/current/recovery) |
| `/sys/class/block`, `/sys/block/*` | Disks, partitions, DM/LVM/MD/loop/zram, `slaves/`, `holders/`, sizes, DM names/UUIDs, MD state, hardware paths |
| `/sys/fs/bcachefs/*/dev-*` | bcachefs membership, member UUID/index, label, state, durability, data_allowed, bucket size, bucket count, recovery/reconcile state |
| `/proc/self/mountinfo`, `/proc/swaps`, `/etc/fstab`, `statfs` | All mounts (block, virtual, overlay, FUSE, network), superblock options, propagation, swap, fstab annotations and pending entries; mounted filesystems get live disk usage (`disk_size`/`disk_used`/`disk_available`/`disk_use_percent`) and inode usage (`inode_total`/`inode_used`/`inode_free`/`inode_use_percent`) attributes |
| `/sys/class/net`, `/dev/disk/by-*`, `/run/udev/data` | Netdev attributes, udev filesystem labels/UUIDs/part UUIDs, serials/WWIDs, ID_PATH, altnames |
| `/proc/net/{tcp,tcp6,udp,udp6,raw,raw6,unix,netlink,packet}`, `/proc/<pid>/fd/*` | Network sockets (`netsocket` nodes): endpoints, state, uid/user, inode, socket type/flags, owner PIDs; `/proc/<pid>/fd` symlinks map socket inodes to process nodes (`process -> socket` ownership edges) and systemd `.socket` units link to matching listening endpoints (`systemd-socket` edges) |
| `/proc/<pid>/fd/*` (open files) | Open file descriptors (`fd:<pid>:<n>` nodes, kind `fd`): resolved target path, `(deleted)` marker, file type, size (stat), mode/mtime, mountpoint, filesystem, backing device; edges process → fd, mount/fs/device → fd; clickable rows in TUI detail pane, GUI/Web inspector for process/service/scope/container |
| rtnetlink (`AF_NETLINK`, `NETLINK_ROUTE`) | Links, addresses and routes; falls back to `ip -j`, then sysfs only |
| `/proc/net/*`, `/dev/pts`, `/sys/class/tty`, `/proc/asound` | TTY/serial attributes, PTY users, active VT, ALSA cards and PCM info |
| `/sys/class/sound`, `pw-dump`, `pactl` | ALSA, PipeWire devices/nodes/ports/links, JACK ports, PulseAudio cards/sinks/sources/streams/defaults/volumes |
| `/sys/bus/pci/devices`, `/sys/bus/usb/devices`, `/sys/bus/platform/devices` | PCI bridge tree, USB hub/device chains, drivers/module bindings, hardware attachment for functional devices |
| `/sys/class/{drm,input,hidraw,leds,hwmon,power_supply,bluetooth,rfkill,watchdog,rtc,gpio,i2c-dev,thermal,tpm,accel,mei,bsg,scsi_generic,dma_heap,pps,ptp,…}` | Additional device classes |
| `/sys/bus/gpio/devices/gpiochip*`, `/sys/class/gpio` | GPIO chips and controls |
| `/dev` recursive scan | Every character/block device node; uncovered char devices become nodes; symlinks become alias nodes; repetitive families are grouped with a device-list attribute |
| `/proc/modules`, driver symlinks | Loaded modules, dependencies, devices/filesystems they provide to |
| `/etc/systemd/system`, `/run/systemd/system`, `/usr/lib/systemd/system`, `/lib/systemd/system`, `systemctl` | All unit types with repeated directives preserved: service Exec*/Type/Restart/User/Group, socket Listen*/Accept/options, timer OnCalendar/OnBootSec/OnUnitActiveSec/Persistent, path conditions/MakeDirectory, mount/automount/swap What/Where/Options/Priority, plus [Unit]/[Install] dependencies and Also/Alias/DefaultInstance. Runtime `systemctl list-units`, `list-unit-files` and `systemctl show` across all types add active/sub/load/enabled state, `MainPID`/`ControlGroup`, socket `Listen`/Accept/counters, timer next/last trigger, path/mount/swap properties, Result/exit status and Triggers/TriggeredBy; socket/timer/path → service edges use `kind=systemd-trigger` |
| `/proc/<pid>/{status,comm,cmdline,cgroup}`, `/etc/passwd` | Process tree: PID/PPID, command name/line, executable, user, state, threads, RSS, cgroup paths and systemd unit ownership |
| `ovs-vsctl show` | Open vSwitch bridge membership and internal ports when readable |
| `virsh list --all` / `virsh dumpxml NAME` | libvirt VMs (`vm:libvirt:<name>`): state, UUID, domain type, OS/arch, vCPU/memory, disks, interfaces, graphics; linked to QEMU process, VM block disks and host netdevs |
| `docker ps -a --no-trunc --format '{{json .}}'` | Docker containers (`container:docker:<name>`): ID, image, command, state/status, ports, mounts, networks, size |
| `podman ps -a --format json` | Podman containers (`container:podman:<name>`): ID, image, command, state, ports, mounts, networks, pod |
| `incus list --format json`, `lxc list --format json`, `lxc-ls -f` | Incus/LXD/LXC containers and Incus VMs: state, type, project, profiles, config, devices, IP addresses, process count/memory, PID; linked to container/QEMU processes |

Collection order matters: modules → hardware → block → filesystems → DMI/BIOS
and boot → network → TTY → audio → systemd units → process tree → VMs and
containers → `/dev` and extra sysfs classes → NVMe controller/namespace links
→ module links. Later
collectors enrich nodes and add edges created earlier.

## Permissions and graceful degradation

**Root is not required.** WIRE records warnings rather than failing when data
is hidden:

- `/proc/tty/driver/serial`, raw block superblocks, other processes' namespaces
  and the OVSDB socket may be unreadable unprivileged.
- Full SMBIOS/DMI data requires `dmidecode` running as root/sudo; some
  `/sys/class/dmi/id` serial/UUID files are also root-only. WIRE falls back to
  readable DMI fields, marks the nodes `limited` and prints a clear sudo/root
  notice in the boot section and warnings. UEFI boot entries may likewise need
  root/efivarfs access or `efibootmgr`.
- If `NETLINK_ROUTE` is blocked (common in containers/sandboxes), WIRE tries
  `ip -j`; if `ip` is unavailable or `--no-commands` is set, sysfs still
  provides interfaces, hardware attachment and names, but not addresses/routes.
- Missing optional helpers (`pw-dump`, `pactl`, `ovs-vsctl`, `systemctl`,
  `virsh`, `docker`, `podman`, `incus`, `lxc`, `lxc-ls`) simply omit that
  subsystem; without `systemctl` service process links rely on process cgroup
  paths and unit files only. Container discovery requires the helper to be able
  to reach its runtime/daemon and the user to have permission to list it.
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
| `BROWSER` | Web | Browser command for `wire --web` (colon-separated list allowed) |
| `WIRE_NO_BROWSER=1` | Web | Do not launch a browser from `wire --web`; URL and password are still printed |
| `WIRE_SYSLOG_PATH` | TUI/GUI/Web | Colon-separated alternate syslog file list for the `S` log scan (default common `/var/log` files) |
| `WIRE_DEBUG=1` | GUI | Write backend/setup diagnostics to stderr with a `[wire gui]` prefix |
| `WIRE_SNAPSHOT_GROUPS` | `gui --snapshot` | `all` or comma list of `hw,boot,services,processes,virt,storage,net,tty,fs,audio,modules,aliases` (`svc`, `procs`/`pids`, `vms`/`containers` accepted) |
| `WIRE_SNAPSHOT_SELECT` | `gui --snapshot` | Node ID to select (also enables its group if needed) |
| `WIRE_SNAPSHOT_FLOW` | `gui --snapshot` | `all`, `data` or `info` |
| `WIRE_SNAPSHOT_ISOLATION` | `gui --snapshot` | Isolation slider stop: `off`, `related`, `direct`, `deps`, `only` (or `0`–`4`) |
| `WIRE_SNAPSHOT_ISOLATE=1` | `gui --snapshot` | Legacy alias for `WIRE_SNAPSHOT_ISOLATION=direct` |
| `WIRE_SNAPSHOT_LINKED=1` | `gui --snapshot` | Turn Linked on; **may be combined with `ISOLATE` / `ISOLATION`** |
| `WIRE_SNAPSHOT_SPACING` | `gui --snapshot` | Base spacing factor, clamped to `0.40`–`2.50` (default `1.60`); dense tiers expand automatically on top |
| `WIRE_SNAPSHOT_OVERLAY` | `gui --snapshot` | `help`, `upstream`, `downstream` or `systems` (subsystem tree) |
| `WIRE_SNAPSHOT_SUBSYSTEM` | `gui --snapshot` | Subsystem zoom path/ID (e.g. `/sys/class/sound`, `sys/bus/pci`) |
| `WIRE_SNAPSHOT_SEARCH` | `gui --snapshot` | Search query; fills/focuses the search field and opens the multi-match dropdown |
| `WIRE_SNAPSHOT_SEARCH_INDEX` | `gui --snapshot` | Zero-based highlighted row in the search dropdown (with `WIRE_SNAPSHOT_SEARCH`) |
| `WIRE_SNAPSHOT_CONTEXT` | `gui --snapshot` | Open the right-click action menu for a node ID |
| `WIRE_SNAPSHOT_HOVER` | `gui --snapshot` | Logical pointer position `x,y` to show the tooltip under that point (applied last) |
| `WIRE_SNAPSHOT_SCALE=2` | `gui --snapshot` | Render at 2× pixel density |

Snapshot variables are ignored unless `wire gui --snapshot FILE` is used. They
are applied in the order groups/flow/spacing → select → isolation → linked →
overlay → subsystem zoom → search → context menu → hover, so both selector flags work
together. If both `WIRE_SNAPSHOT_ISOLATION` and `WIRE_SNAPSHOT_ISOLATE` are set,
the explicit `ISOLATION` value wins.

Example:

```sh
# Direct isolation on a disk
WIRE_SNAPSHOT_GROUPS=storage \
WIRE_SNAPSHOT_SELECT=blk:dm-3 \
WIRE_SNAPSHOT_ISOLATION=direct \
wire gui --snapshot /tmp/isolated-dm3.png --width 1440 --height 900

# Dependencies-only view of a mount (e.g. /boot; use the actual mount ID)
WIRE_SNAPSHOT_SELECT=mnt:65 \
WIRE_SNAPSHOT_ISOLATION=deps \
wire gui --snapshot /tmp/isolated-boot-deps.png --width 1440 --height 900
```

`WIRE_SNAPSHOT_SPACING=1.4` changes the base layout spacing; the GUI footer and
help show the normal defaults (`1.60×`). Dense tiers still expand automatically
on top of that base (the slider tooltip reports the resulting adaptive scale).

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
| `wire --web=PORT` says address already in use | Choose another port, use bare `wire --web` for a random free port, or stop the process using that port |
| `wire --web` does not open a browser | No graphical session or browser launcher found; open the printed URL manually (or set `BROWSER=...`). `WIRE_NO_BROWSER=1` intentionally disables auto-open |
| Browser shows the password form again | Session expired/restarted, or the server was restarted (a new password is printed each start); enter the current terminal password |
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
- Services cover every systemd unit type from readable unit files under `/etc`,
  `/run`, `/usr/lib` and `/lib/systemd/system` (plus `systemctl` runtime/enabled
  state and `systemctl show` properties across all types when available on the
  live root). Template units are listed as templates; transient units come from
  `systemctl list-units`/`show`. Socket/timer/path units link to their activated
  service (`triggers`, `kind=systemd-trigger`) using `Unit=`/`Service=` or the
  same base name. Running processes
  are collected from `/proc/<pid>` and linked to systemd services/scopes via
  the last unit-like cgroup component, `ControlGroup` prefix or service
  `MainPID`; when cgroup metadata is unavailable (for example under
  `--no-commands` or restricted `/proc`) the process tree is still collected
  but service links may be incomplete. Only root processes of each unit get a
  direct `runs` edge; children are reached through `process-tree` edges. Mount
  units with a matching WIRE mount get a `mounts` edge; other resource links are
  unit dependencies and device/mount metadata only.
- Processes hidden by `/proc` permissions (for example `hidepid=2`) or exiting
  while WIRE reads them are skipped; attributes such as RSS, threads, exe or
  cgroup may be absent for protected processes. Processes whose parent is not
  visible become roots in the process tree.
- VMs and containers are collected only from the available optional helpers
  (`virsh`, `docker`, `podman`, `incus`, `lxc`, `lxc-ls`) on the live root;
  `--root` and `--no-commands` skip them. A runtime that is installed but not
  running or not permitted records a warning and is omitted. Rootless container
  stores for other users, remote-only daemons and Kubernetes pods are not
  inspected. Process links rely on cgroup/PID metadata; VM disk links cover
  host `/dev` devices (not arbitrary image files), and network links cover
  host netdevs visible in the graph.
- DMI/SMBIOS fields are only as complete as `dmidecode`/sysfs allows. Without
  sudo/root the BIOS/system/board/chassis nodes are `limited` (vendor, product,
  version, date and chassis type are still shown where readable). SMBIOS
  vendor strings and OEM fields vary by firmware.
- Bootloader menu parsing covers GRUB (`grub.cfg`) and systemd-boot
  (`loader/entries/*.conf`). Other bootloaders (rEFInd, Windows Boot Manager,
  etc.) still appear as EFI boot entries, but their internal menu entries are
  not parsed. GRUB configuration generated dynamically or with non-standard
  syntax may hide some entries.
- EFI boot entries can be unavailable if neither `efibootmgr` nor efivarfs is
  readable without root; a warning is recorded and the rest of the boot map
  still works.
- The running kernel's link to its root filesystem (`boots root`) is an
  informational edge based on `root=` in `/proc/cmdline`; it does not imply
  that every installed kernel has been booted.
- Filesystem probing relies on udev/kernel metadata and readable superblocks.
  An unlabelled filesystem on an unmounted block device may not be identified;
  mounted filesystems are still listed from mountinfo.
- The relevant closure is directional (outgoing closure ∪ incoming closure),
  not an arbitrary-direction walk; see
  [What “relevant closure” means](#what-relevant-closure-means).
- Linked/isolation counts and layouts depend on the active flow lens. A
  Related closure around a highly connected object can be large; use the
  Direct/Dependencies stops, a narrower lens, or Fit/zoom. Dependencies always
  traverses backing data edges (module chain logical → driver → hardware in
  either priority mode), even under the Info lens.
- The Dependencies stop follows backing data edges (ordinary edges upstream
  and the module chain logical → driver → hardware in either priority),
  excludes hierarchy containment (`mount-parent`, `netns`) and aliases, and is
  not a complete dependency solver (for example a network bridge's downstream
  ports or custom non-kernel dependencies are not inferred).
- WIRE is a snapshot of the live system at collection time. Use Reload / `r` or
  run it again after hardware, mount or network changes.
- The GUI is single-window and mouse/keyboard driven. It persists view
  preferences (group chips, flow lens, base spacing, driver priority) in
  `$XDG_CONFIG_HOME/wire/gui.json` on exit and restores them on launch;
  `--no-settings` disables this, `--reset-settings` deletes the saved file
  before starting, and snapshots never read/write settings. Window size is
  persisted too (explicit `--width`/`--height` override it). Selection, Linked,
  isolation, subsystem zoom and search are not persisted. The TUI similarly
  persists its active tab, alias visibility, flow lens and driver priority in
  `$XDG_CONFIG_HOME/wire/tui.json`; `wire tui --no-settings` / `--reset-settings`
  control it.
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
transitive relevant closure (and, in the GUI, is additive to enabled groups and
to the Isolation slider). The GUI Isolation slider scales focus through Related
(full closure), Direct (immediate neighbours), Dependencies (backing data
chain: devices, buses and modules, regardless of driver-priority direction,
without parent-mount hierarchy or aliases)
and Only selected; chips are suspended while isolated. The TUI exposes the same
stops with `i` (toggle Off ↔ last stop) and `I` (cycle stops), and `i` + `l`
adds the closure. Linked + isolated adds the full closure to the selected stop
in both front-ends.

**Why does BIOS say `limited` / why do I see a sudo notice?** Full SMBIOS
tables are read by `dmidecode`, which normally requires root. Unprivileged WIRE
shows the readable `/sys/class/dmi/id` fields and marks DMI nodes `limited` with
a notice. Install `dmidecode` and re-run with `sudo` (or as root) for full BIOS,
system, baseboard and chassis data including serials/UUIDs. UEFI boot entries
may also need root or readable efivarfs/`efibootmgr`.

**How do I reverse the hardware → driver → logical chain?** In the GUI use
the toolbar **HW→MOD / MOD→HW** button; in both GUI and TUI press `m` to flip
live. From any front-end pass `--flip-module-chain` to `wire`, `wire export`,
`wire info`, `wire gui` or `wire tui`. The default places physical hardware
upstream of its driver module (PCI → `snd_hda_intel` → ALSA); flipping reverses
module-provides edges to logical → driver → hardware (ALSA → `snd_hda_intel` →
PCI).

**Can I use the outputs in scripts?** Yes — `wire --format json` for structured
data, `wire info --format json` for one object, and `--no-commands` for
deterministic subprocess behaviour. `WIRE_*` snapshot variables are meant for
documentation and tests, not production automation.

**Where do I report bugs or request features?**
[GitHub issues](https://github.com/phedders/wire/issues).
