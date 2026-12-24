# WIRE

**Whole-system Inventory & Relationship Explorer**

WIRE maps how a running Linux machine is actually put together. It discovers
BIOS/UEFI firmware, DMI identity and the boot chain (EFI entries, bootloaders,
menu entries, kernels), devices, storage stacks, filesystems and mounts,
network interfaces and addresses, serial ports and TTYs, audio routing, kernel
modules and every naming alias it can find — then connects them into one
directed flow map.

It answers the questions that normally require jumping between a dozen tools:

- *What is this device, and which physical port, bus and driver is behind it?*
- *Which disk, partition, LVM volume, filesystem and mount does this file live on?*
- *Which aliases and udev names point at this object?*
- *Which module drives it, and what depends on it?*
- *Which audio node, JACK port or application stream is connected to this card?*
- *What does this network interface feed, or what is it enslaved to?*

WIRE is a **single static Go binary** with five ways to explore the same graph:
a UTF-8 CLI report, a Bubble Tea TUI, a native Wayland/X11 desktop GUI, a
password-protected local web UI, and machine-readable JSON, Graphviz DOT,
Mermaid and Git-history exports. Snapshots can be committed as subsystem
objects in a Git repository from cron or a systemd timer and replayed later
with a searchable commit picker.

**[Latest release](https://github.com/phedders/wire/releases/latest)** ·
**[All releases](https://github.com/phedders/wire/releases)** ·
**[Package repositories](https://phedders.github.io/WIRE/)** ·
**[Container image](https://github.com/phedders/WIRE/pkgs/container/wire)** ·
**[Documentation](docs/README.md)** ·
**[User guide](docs/user-guide.md)** ·
**[Development](docs/development.md)** ·
**[Internals](docs/internals.md)**

![WIRE desktop GUI showing the full flow map with the root mount selected](docs/screenshots/gui-overview.png)

## Why run WIRE?

- **One map instead of ten commands.** `dmidecode`, `efibootmgr`, `lsblk`, `lspci`, `ip`,
  `findmnt`, `pactl`, `pw-dump`, `lsmod`, `udevadm` and sysfs all describe slices of the
  same system. WIRE joins those slices into one graph of typed objects and
  directed flows.
- **Upstream and downstream are first-class.** Select anything and walk
  *upstream* to find where it comes from (port, backing device, lower interface,
  parent mount, driver, names that refer to it), or *downstream* to find what
  it feeds or resolves to (filesystem, mount, upper interface, address, audio
  stream, alias target).
- **Focus when the map gets big.** The **Linked** selector keeps the selected
  object and everything relevant to it visible. The inspector **Isolation**
  slider scales focus from the whole related neighbourhood down to a single
  object: **Related** (full closure), **Direct** (direct links),
  **Dependencies** (backing data chain: devices, PCI/USB ports and driver
  modules, regardless of module-priority direction; no parent-mount hierarchy
  or aliases) and **Only selected**.
- **Different lenses on the same data.** Switch between **All**, **Data** and
  **Info** flows to hide alias noise, follow only data/backing paths, or study
  naming and alias resolution by itself.
- **Searchable system history.** `wire --format git --git-dir REPO` writes one
  commit per snapshot with `snapshot.json` plus one JSON object per subsystem
  (`subsystems/storage.json`, `subsystems/hardware.json`, …) so Git stores the
  history efficiently and scripts can query it with `git show`/`jq`. Load any
  commit with `--git REPO` (and `--commit REF`); the GUI and TUI start with a
  searchable list of commits to jump to when `--commit` is omitted, and can
  reopen it with `h` or the **History** button. `wire diff --git REPO FROM [TO]`
  compares two snapshots and reports added/removed/changed nodes and edges
  (text, JSON, DOT or Mermaid); in the GUI/TUI press `D` (or `Ctrl+B`/`Ctrl+D`
  in the commit picker, or the **Set base**/**Diff** buttons) to open the
  scrollable diff viewer. Add
  `--extra-commands FILE_OR_DIR` to run your
  own command lists and commit their outputs as viewable extra data (a command
  line ending in `##name##` uses `name` as its output filename).
- **View captured command output.** Snapshots created with `--extra-commands`
  carry `extras/manifest.json` and raw output files. In the GUI click **Data**
  (or press `x`) to browse them and switch between text, Markdown, JSON, YAML
  and TOML views; the TUI has the same viewer on `x`; inspector attributes that reference other
objects (parent PID, systemd unit, devices, paths, mounts, modules) are
clickable. Right-click an inspector attribute (or a TUI list row) to add a
whitelist or blacklist `field = value` filter; `F` / Filters opens the editor
to toggle, remove or clear filters.
- **Page long output.** Add `--pager` (or `--pager=glow`, `--pager=less`,
  `--pager="less -RFX"`) to report, `info` and `diff` commands. Auto mode uses
  glow for Markdown when available, otherwise `$PAGER`, `less -R` or `more`,
  only when stdout is a terminal; `--pager=always` forces it.
- **Remembers preferences.** GUI group chips, flow lens, base spacing, driver
  priority and window size are saved to `$XDG_CONFIG_HOME/wire/gui.json`; TUI
  tab, alias visibility, flow lens and driver priority are saved to
  `$XDG_CONFIG_HOME/wire/tui.json`. Both restore preferences on launch;
  `--no-settings` disables, `--reset-settings` starts from defaults
  (`wire gui`/`wire tui`), and GUI snapshots never read/write settings.
- **Intelligent spacing.** Dense tiers (columns with many objects) automatically
  expand their own vertical row spacing and the horizontal room on either side,
  so fan-out lines stay readable; sparse tiers remain compact. The footer
  **Spacing** slider sets the base factor on top of that adaptive scaling.
- **Search results dropdown.** Type a query in the search field; when several
  objects match, a dropdown lists them with kind tiles, labels, groups and IDs.
  Use ↑↓/PgUp/PgDn/Home/End and Enter, mouse wheel, or click a row to pick one.
  Tooltips are hidden while the search box is focused.
- **Right-click object menu.** Right-click any object card for Select/Deselect,
  Center, Walk upstream/downstream, Isolate Direct/Related/Dependencies, stop
  isolation, toggle Linked, or export the visible view.
- **Export the view you see.** GUI **Export view** / `Shift+E` and TUI `E` write
  the visible objects and edges (groups, lens, Linked/isolation, subsystem zoom
  and search scope applied) as `wire-view.*`, alongside the full-graph export.
- **Systemd services.** The **Services** group / TUI **Services** view lists
  units, dependencies and mount links; off by default to keep the first map
  readable.
- **Process tree.** The **Procs** group / TUI **Procs** view collects running
  processes from `/proc` as a parent → child PID tree (command line, executable,
  user, state, threads, RSS, cgroup) and links systemd services/scopes to the
  processes they own using cgroups, `ControlGroup` and `MainPID`; off by default
  because desktops and servers can run hundreds of processes.
- **Tooltips everywhere.** Hover any object card, chip, header/toolbar button,
  slider, breadcrumb segment, chooser row, inspector button, neighbour,
  attribute or the status/host details for a concise explanation of what it is
  and what clicking/dragging does. Click the selected object again (or its
  breadcrumb segment) to deselect it.
- **Zoom into a subsystem.** Press `s` or click **SYS** to open a tree modeled
  on `/sys` (`bus`, `class`, `block`, `fs`, `firmware`, `module`, `/dev`) and
  zoom the canvas into one branch — for example `/sys/class/sound` or
  `/sys/bus/pci`. The **HW→MOD / MOD→HW** toolbar button (or `m`) flips
  driver-module priority live.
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

### Scale how isolated — the Isolation slider

![WIRE GUI showing a /boot mount isolated at the Dependencies stop with its devices, PCI ports and driver modules](docs/screenshots/gui-isolate-deps.png)

The inspector **Isolation** slider makes isolation a scale rather than a
toggle. Selecting `/boot` at **Dependencies** shows only what the mount depends
on: its filesystem, `sda2`/`sda`, the USB and PCI ports behind the disk, and the
driver modules. The parent `/` mount (and its NVMe stack), `/boot/efi` and
naming aliases are excluded. Stops run from **Off** through **Related** (full
closure), **Direct** (immediate neighbours), **Dependencies** and **Only**.

**Linked** is additive: turning it on while isolated adds the full relevant
closure (so Direct + Linked gives the old isolated-closure view). See the
[GUI guide](docs/gui-guide.md#the-isolation-slider) for all stops, the mouse
control and the Linked interaction.

### Explore boot and BIOS — Boot & BIOS view

![WIRE GUI Boot & BIOS view showing BIOS, system, baseboard, chassis, UEFI mode and an EFI boot entry](docs/screenshots/gui-boot.png)

Click the **Boot** chip (or press `0` in the TUI) to explore firmware, system
identity and the boot chain: BIOS/System/Baseboard/Chassis from `dmidecode` and
`/sys/class/dmi/id`, UEFI vs Legacy mode and Secure Boot, EFI boot entries,
GRUB/systemd-boot menu entries, installed kernels and the running kernel
command line. Boot entries connect back to their ESP filesystem/partition and
forward through the bootloader to kernels and the root filesystem.

WIRE runs `dmidecode` automatically when available. If it is missing or needs
elevated privileges, the Boot nodes are marked **limited** and the report shows
a clear notice explaining that `sudo`/root is required for full SMBIOS details
(serials, UUIDs, complete BIOS/board/chassis fields). See the
[user guide](docs/user-guide.md#boot-and-bios-information).

### Zoom into a subsystem — /sys tree

![WIRE GUI showing the /sys-modeled subsystem zoom tree overlay](docs/screenshots/gui-subsystem-tree.png)

Press **`s`** or click the toolbar **SYS** button to open the subsystem selector
— a tree modeled on `/sys` (`/sys/bus`, `/sys/class`, `/sys/block`, `/sys/fs`,
`/sys/firmware`, `/sys/module`, `/dev`). Use `↑↓` to move, `←/→` to
collapse/expand, and `Enter` or click to zoom into a branch. The canvas then
shows only that subsystem (for example `/sys/class/sound`, shown below), with a
clickable **Subsystem zoom** pill, and group chips are suspended until you
leave with `Esc`/the pill or choose **All systems**.

![WIRE GUI zoomed into /sys/class/sound](docs/screenshots/gui-subsystem.png)

The **HW→MOD / MOD→HW** button (`m`) flips driver-module priority live:
default `hardware → driver → logical` (PCI → `snd_hda_intel` → ALSA), flipped
`logical → driver → hardware`. See the
[GUI guide](docs/gui-guide.md#subsystem-zoom-tree-sys) for the full tree and
interactions.

### Explore from the terminal — TUI

![WIRE terminal UI showing the object list and detail pane for the root mount](docs/screenshots/tui.png)

On the first launch with no saved GUI/TUI settings file, a **first-use help
page** opens with a quick tour of the view selector, filters and shortcuts; the
Web UI shows the same first-use guide on first visit.

Large views use a **dynamic node budget** (120 objects by default) so thousands
of sockets/FDs/processes do not swamp the map: the selected object, search
matches and direct neighbours are kept first, remaining slots are shared fairly
across groups, and the canvas/TUI/Web controls can expand by `+120`, show
**All** (`n`/`N`) or return to the automatic limit.

The TUI gives you the same upstream/downstream walk, flow lenses, search, views,
Linked and isolation modes (all four stops), history, mouse clicks/wheel,
live driver-priority toggle (`m`), view selector menu (`v`, also in the GUI and Web UI), libvirt/container view
(Virt), journal/syslog pager (`J` / `S` on systemd services and sockets), socket and open-file-descriptor explorers and the
`/sys`-modeled subsystem zoom tree (`s`) in any 70×16+ terminal — handy over
SSH. See the
[TUI guide](docs/tui-guide.md), including the isolation stops, subsystem tree
and driver-priority toggle.

### Explore in a browser — Web UI

`wire --web` serves the same interactive map on a local loopback web server,
prints a unique one-time password to the terminal and opens your default
browser. It needs no extra packages, display libraries or external assets:

```sh
wire --web               # random free port + one-time password in the terminal
wire --web=8080          # bind 127.0.0.1:8080
wire web                 # equivalent subcommand (--port N)
wire --web --git /srv/wire-history   # browse a Git snapshot in the browser
```

The browser UI includes search, group chips, the **All/Data/Info** flow lens,
**Linked**, isolation stops (Related, Direct, Dependencies, Only selected),
spacing, pan/zoom, an inspector with attributes and clickable
upstream/downstream walks, the full text report and text/JSON/DOT/Mermaid
downloads. The server listens on `127.0.0.1` only and requires the printed
password for every page and API request; see the
[user guide](docs/user-guide.md#web-ui) for controls and security details.

### Read or pipe the report — CLI

![WIRE coloured UTF-8 CLI report showing the Boot & Firmware and storage flow sections](docs/screenshots/cli-report.png)

The default CLI output is a structured UTF-8 report: firmware/BIOS and boot
entries, storage trees, network flows, TTY/serial topology, audio routing,
filesystem and mount tables, device-mapper mappings, module dependencies and an
alias index. It supports ANSI colour, section selection, wrapping and
`--no-aliases`.

### Keep a searchable history — Git snapshots

Store a snapshot from cron or a systemd timer, then jump between commits later
in the CLI, TUI or GUI:

```sh
# Cron/timer: commit a new snapshot to the history repository
wire --format git --git-dir /srv/wire-history

# Explore any commit (default HEAD) in reports or wire info
wire --git /srv/wire-history --format json | jq '.summary'
wire --git /srv/wire-history --commit v1.0.0~10 info blk:sda

# GUI/TUI with --git but no --commit start with a searchable commit picker
wire gui --git /srv/wire-history
wire tui --git /srv/wire-history

# Capture outputs of commands listed in a file or directory with the commit
wire --format git --git-dir /srv/wire-history --extra-commands /etc/wire/checks.d

# Volatile processes/openfiles/sockets are excluded by default; override with
# ~/.config/wire/git.json, a repo wire-git.json, or --git-exclude
wire --format git --git-dir /srv/wire-history --git-exclude processes,openfiles,sockets,services

# GUI/TUI: open the branch comparison picker on startup, or press C later
wire gui --git /srv/wire-history --compare
wire tui --git /srv/wire-history --compare

# Compare two snapshots (text, JSON, DOT or Mermaid)
wire diff --git /srv/wire-history HEAD~1 HEAD
wire diff --git /srv/wire-history --format json HEAD~1..HEAD | jq '.summary'
wire diff --git /srv/wire-history --format dot HEAD~10 HEAD | dot -Tsvg -o diff.svg

# Scripts can read one subsystem directly from Git
git -C /srv/wire-history show HEAD:subsystems/storage.json | \
  jq -r '.nodes[] | select(.kind=="disk") | .label'
```

Volatile runtime subsystems (`processes`, `openfiles`/FDs and `sockets`) are
excluded by default. Configure different include/exclude rules in
`~/.config/wire/git.json` and/or a repository-root `wire-git.json` (committed
with the history repo), set a default `git_dir`/`git_branch` (for example
`"git_branch": "HOSTNAME"` to use the system FQDN branch) and inline
`extra_commands` in the config, override per run with `--git-branch BRANCH` or
`--extra-commands PATH`, or override exclusions with `--git-exclude LIST`
(`--git-exclude ""` saves every group).

Each commit contains `snapshot.json` (host, kernel, generator, timestamp,
warnings, sources, summary and subsystem index) and
`subsystems/<group>.json` files with that subsystem's nodes and edges. See the
[user guide](docs/user-guide.md#historical-snapshots-with-git) for the format,
cron/systemd timer examples and picker controls.

![WIRE GUI snapshot history picker showing commits from a Git history repository](docs/screenshots/gui-history.png)

### Take it elsewhere — JSON, DOT, Mermaid and text

![WIRE output formats: JSON snapshot, Graphviz DOT and Mermaid flowchart excerpts](docs/screenshots/outputs-formats.png)

`wire export` writes `wire.txt`, `wire.json`, `wire.dot` and `wire.mmd` in one
pass. The GUI **Export view** / TUI `E` additionally write `wire-view.*` for
the visible subset. JSON is intended for tooling; DOT renders with Graphviz; Mermaid pastes
into GitHub, wikis and documentation tools.

## What WIRE discovers

| Group | Examples |
|---|---|
| **Hardware** | PCI functions and bridges, full USB hub/device chains, platform devices, DRM cards/render nodes/connectors, input devices and handlers, hidraw, I2C, GPIO, LEDs, hwmon, power supplies, thermal zones, RTC, TPM, watchdogs, rfkill, Bluetooth, accelerators, MEI, bsg/scsi-generic, dma-heap, PTP/PPS, and uncovered `/dev` character devices |
| **Boot & BIOS** | BIOS, system, baseboard and chassis identity (SMBIOS via `dmidecode`, with `/sys/class/dmi/id` fallback), UEFI/Legacy boot mode, Secure Boot/setup state, EFI boot entries and boot order, GRUB and systemd-boot menu entries, running and installed kernels plus command line; `root=` links to the root filesystem |
| **Services** | All systemd unit types from `/etc`, `/run`, `/usr/lib`/`/lib/systemd/system` plus runtime state/enabled state from `systemctl`: services, sockets, timers, targets, mount/automount/swap/path units, slices, scopes, device units. Parses type-specific directives (socket Listen*/Accept/backlog/options, timer OnCalendar/elapsed/persistent, path conditions, mount/automount/swap settings, service Exec*/user/restart/type, Install Also/Alias) and runtime `systemctl show` properties for every type (Listen, Triggers/TriggeredBy, Result, MainPID/ControlGroup, next/last trigger, socket counters, Where/What/Options). Edges: `requires`/`wants`/`binds to`/`part of` dependencies, wants/requires directories, socket/timer/path `triggers` edges to the activated unit, mount-unit → WIRE mount links and service/scope → process links (`runs`) with per-unit process counts |
| **Processes** | Running processes from `/proc/<pid>`: PID parent → child tree (`process-tree` edges), command name/line, executable, user/UID/GID, state, threads, RSS, cgroup; systemd service/scope ownership resolved from cgroups, `ControlGroup`/`MainPID` (`process-service` edges) and attached to the unit as `process_count` |
| **Open Files** | Open file descriptors collected from `/proc/<pid>/fd` for processes (and aggregated in service/scope/container inspectors): fd number, path (including `(deleted)`), type, regular/dir size, mountpoint, filesystem and backing device. Linked process → fd, mount/fs/device → fd (`process-fd`, `fd-mount`, `fd-fs`, `fd-device`) with clickable FD rows in the TUI detail pane, GUI inspector and Web inspector (off by default; —) |
| **VMs & Containers** | libvirt virtual machines (via `virsh list`/`dumpxml`) and Docker, Podman, Incus, LXD and legacy LXC containers: state, UUID/image/OS, vCPU/memory, command/ports/mounts, profiles/project, IP addresses; links to host QEMU/container processes, VM block disks and bridge/veth netdevs (optional helpers; off by default, `--sections virtualization` / `Virt` chip / TUI Virt tab) |
| **Storage** | Disks, partitions, device-mapper mappings, LVM PV → VG → LV, MD RAID arrays, loop and zram devices. NVMe controllers are linked to their namespace disks/generic devices (`nvme0 --namespace disk--> nvme0n1`) |
| **Network** | Physical and virtual interfaces (bridge, bond, VLAN, veth, OVS, WireGuard, TUN/TAP, …), alternate names, MAC addresses, IPv4/IPv6 addresses, default routes, veth peer endpoints, network namespaces and optional Open vSwitch bridges |
| **Sockets** | Network sockets from `/proc/net/{tcp,tcp6,udp,udp6,raw,raw6,unix,netlink,packet}`: listening/established TCP, UDP, raw, UNIX stream/dgram/seqpacket (including abstract paths), netlink and packet sockets, with local/remote endpoints, state, UID/user, inode, socket options, owner processes (`/proc/<pid>/fd`, `process -> socket` ownership edges) and systemd `.socket` unit → listening socket links; off by default, `--sections sockets` / **Sock** chip / TUI Sockets tab |
| **TTY & Serial** | `ttyS*`, `ttyUSB*`, `ttyACM*`, `ttyAMA*`, virtual consoles `tty0…63`, `console`, `/dev/tty`, `ptmx`, all `/dev/pts/N` pseudo-terminals and their users, hypervisor consoles |
| **Filesystems** | Block-backed filesystems (mounted or not), multi-device bcachefs and btrfs, LUKS containers, all mounts in the mount namespace (block, virtual, overlay, FUSE, network), bind/submount hierarchy, swap areas and `/etc/fstab` entries. Mounted filesystems include live disk usage (size/used/available/usage%) and inode usage (total/used/free/usage%) from `statfs`, shown in the inspector/detail panes, mount subtitles and text mounts table |
| **Audio** | ALSA cards and PCM devices, PipeWire devices/nodes/ports/links, JACK ports exposed through PipeWire, PulseAudio cards/sinks/sources/streams, Bluetooth audio |
| **Modules** | Every loaded module from `/proc/modules`, module dependency edges, and driver chains placed between physical hardware and logical nodes — e.g. PCI → `snd_hda_intel` → ALSA card, USB → `usb_storage` → `sd_mod` → disk, PCI → `igc` → netdev. The GUI toolbar **HW→MOD** button (`m`) or `--flip-module-chain` reverses these module links (logical → driver → hardware) |
| **Packages** | Installed OS packages from Debian/Ubuntu **dpkg** (`/var/lib/dpkg/status` + `/var/lib/dpkg/info/*.list`), **opkg** (`/usr/lib/opkg/status`), Alpine **apk** (`/lib/apk/db/installed`), Arch **pacman** (`/var/lib/pacman/local/*/desc` + `files`), RPM-family **rpm** (`rpm -qa`, optional helper), **snaps** (`snap list` with `/snap/*/current/meta/snap.yaml` fallback, base snap dependencies and mount path contents) and installed **AppImages** (`.AppImage` files in `/opt`, `/usr/local/bin`, `/usr/bin` and user `Applications`/`AppImages`/`.local/bin`/`bin` dirs plus `*.desktop` Exec entries with desktop name/comment/categories/icon), and **language packages** installed outside the OS package manager: **pip** (dist-info/egg-info metadata in `/usr/local/lib/python*/...`, `~/.local/lib/python*/...`, virtualenv site-packages), **cargo** (`~/.cargo/.crates2.json` / `.crates.toml` installed binaries), **npm** global `node_modules/*/package.json` including scoped packages, **gem** specifications and **composer** `installed.json`: package name, version, architecture, manager, installed size, description, maintainer/vendor, source/license/URL, install date plus dependency package links (`requires` edges, virtual provides/Requires-Dist/npm dependencies) and package contents (files, up to 100 stored per package with full count). Off by default in GUI/Web (`Pkgs` chip / Packages view / TUI Packages tab / `--sections packages`); selecting a package shows clickable **Package dependencies** (jump to dependency package) and **Package contents** (click a path to inspect its hosting mount) |
| **Aliases** | `/dev/disk/by-*`, `/dev/mapper/*`, `/dev/<vg>/<lv>`, `/dev/block/*`, `/dev/char/*`, `/dev/root`, `/dev/serial/by-*`, `/dev/dri/by-path/*`, `/dev/input/by-*`, `/dev/snd/by-*`, network altnames/MACs/ifalias and other `/dev` symlinks (`/dev/char/MAJ:MIN` is a `char index symlink` to a character device such as the NVMe controller `nvme0`; `/dev/block/MAJ:MIN` is a `block index symlink` to the block disk `nvme0n1`, which is linked downstream of its controller via a `namespace disk` edge). In group/tab views an alias is shown when its target is visible; the Aliases-only view lists all aliases |

Every edge is directed **upstream → downstream** and classified as **data**
(solid; physical/logical/capability flow) or **info** (dashed pink; alias →
target). The GUI and TUI expose three flow lenses: **All**, **Data** and
**Info**.

## Install

### Prebuilt packages and static binary

GitHub Actions builds and publishes release assets on every `v*` tag to the
**[GitHub releases page](https://github.com/phedders/wire/releases/latest)**:

| Asset | Platform |
|---|---|
| `wire-linux-amd64` / `wire-linux-arm64` | Self-contained static Linux binary |
| `wire_<version>_amd64.deb` / `..._arm64.deb` | Debian / Ubuntu package (installs `/usr/bin/wire`, `wire(1)` man page, desktop entry, icon and docs) |
| `wire-<version>-1.x86_64.rpm` / `...aarch64.rpm` | Fedora / RHEL-family package |
| `wire-<version>-x86_64.AppImage` / `...aarch64.AppImage` | Portable desktop AppImage |
| `checksums.txt` | SHA-256 checksums for all assets |

```sh
# Static binary
chmod +x wire-linux-amd64
mv wire-linux-amd64 ~/.local/bin/wire && wire version

# Debian / Ubuntu
sudo apt install ./wire_1.9.0_amd64.deb

# Fedora / RHEL-family
sudo dnf install ./wire-1.9.0-1.x86_64.rpm

# AppImage (no install)
chmod +x wire-1.9.0-x86_64.AppImage
./wire-1.9.0-x86_64.AppImage gui

# Verify downloads
sha256sum -c checksums.txt
```

Releases are self-contained static binaries; there is no runtime, C library or
desktop toolkit dependency. Packages include the `wire(1)` manual page
(`man wire`). Package maintainers can build the same artifacts
locally with `make packages VERSION=1.9.0` (see the
[development guide](docs/development.md#packaging-and-releases)).

### APT and RPM package repositories

WIRE ships hosted Debian/Ubuntu (APT) and Fedora/RHEL-family (DNF/YUM)
repositories at **<https://phedders.github.io/WIRE/>**. Every release updates
them automatically from the same `.deb` and `.rpm` artifacts attached to the
GitHub release, so `apt upgrade` and `dnf upgrade` pick up new versions.
Earlier versions stay in the repository for rollback or version pinning.

| Repository | URL | Architectures |
|---|---|---|
| APT source line (`wire.list`) | `https://phedders.github.io/WIRE/apt/wire.list` | `amd64`, `arm64` |
| APT repository base | `https://phedders.github.io/WIRE/apt` (`stable main`) | `amd64`, `arm64` |
| APT archive keyring (if signed) | `https://phedders.github.io/WIRE/apt/wire-archive-keyring.gpg` | — |
| DNF/YUM repo file (`wire.repo`) | `https://phedders.github.io/WIRE/wire.repo` | `x86_64`, `aarch64` |
| DNF/YUM repository base | `https://phedders.github.io/WIRE/rpm/$basearch` | `x86_64`, `aarch64` |
| Landing page with copy-paste commands | `https://phedders.github.io/WIRE/` | — |

**Debian / Ubuntu (APT):**

```sh
# Add the repository
curl -fsSL https://phedders.github.io/WIRE/apt/wire.list \
  | sudo tee /etc/apt/sources.list.d/wire.list

# If the repository is signed, also install its archive keyring first
# (the generated wire.list selects it with signed-by=...):
sudo curl -fsSL https://phedders.github.io/WIRE/apt/wire-archive-keyring.gpg \
  -o /usr/share/keyrings/wire-archive-keyring.gpg

sudo apt update
sudo apt install wire        # installs /usr/bin/wire and the wire(1) man page
wire version
```

**Fedora / RHEL / Rocky / AlmaLinux (DNF/YUM):**

```sh
sudo curl -fsSL -o /etc/yum.repos.d/wire.repo https://phedders.github.io/WIRE/wire.repo
sudo dnf install wire
wire version
```

**How the repositories are laid out and maintained:**

- **APT:** a flat `stable main` suite under `apt/` with
  `dists/stable/main/binary-amd64/` and `binary-arm64/` `Packages` indexes,
  `Release`, and signed `InRelease`/`Release.gpg` files when signing is
  enabled; packages live in `apt/pool/main/w/wire/`. `apt/wire.list` contains
  either `[signed-by=/usr/share/keyrings/wire-archive-keyring.gpg]` (signed) or
  `[trusted=yes]` (unsigned).
- **RPM:** per-architecture repositories under `rpm/x86_64/` and
  `rpm/aarch64/` with `createrepo_c`-generated `repodata/` metadata;
  `wire.repo` points `baseurl` at `https://phedders.github.io/WIRE/rpm/$basearch`.
- **Signing:** the APT repository is GPG-signed when the repository defines the
  `GPG_PRIVATE_KEY` Actions secret (optionally `GPG_KEY_ID` and
  `GPG_PASSPHRASE`); without it, `wire.list` uses `[trusted=yes]`. RPM packages
  are currently unsigned and `wire.repo` sets `gpgcheck=0`.
- **Automation:** the `repo` job in `.github/workflows/release.yml` runs after
  the release build, merges both architecture artifacts with
  `packaging/repo/build-package-repo.sh`, commits the updated site to the
  persistent `gh-pages` branch, and deploys it to GitHub Pages. The repository
  is live at <https://phedders.github.io/WIRE/>.
- **Verification:** the package contents and `wire version` output are
  smoke-tested in the release workflow; `sha256sum` checksums for the raw
  release assets remain available on the GitHub release page.
- Maintainer details (local repository builds, signing secrets and Pages setup)
  are in the
  [development guide](docs/development.md#apt-and-dnf-package-repositories).

### Container image (GHCR)

GitHub Actions builds and pushes a multi-architecture (`linux/amd64` and
`linux/arm64`) container image to the GitHub Container Registry on every push
to `main`, every `v*` release tag, and manual workflow dispatch:

```sh
docker run --rm ghcr.io/phedders/wire:latest version
docker run --rm ghcr.io/phedders/wire:latest --no-commands --format json > snapshot.json
docker run --rm -it ghcr.io/phedders/wire:latest tui
docker run --rm -v /srv/wire-history:/history \
  ghcr.io/phedders/wire:latest --format git --git-dir /history
```

| Tag | Source |
|---|---|
| `latest` | Current default-branch build or latest non-prerelease release tag |
| `main`, `edge`, `sha-<short>` | Pushes to `main` (and `workflow_dispatch`) |
| `<version>`, `<major>.<minor>`, `<major>` | Release tags `v<version>` (prereleases only get `<version>`); `latest` also advances |
| `sha-<short>` | Every published build |

The image is based on `debian:bookworm-slim`, uses the static binary as
`ENTRYPOINT`, and includes `wire(1)` (`man wire`), README/DejaVu license docs,
`git`, `less`, `ca-certificates` and `man-db`. Since WIRE needs no runtime C
libraries, the image runs as root by default to expose more kernel metadata and
uses `git config --system --add safe.directory '*'` so mounted history repos
work; use `--user $(id -u):$(id -g)` for host-owned writable volumes. The
container sees its own `/proc`, `/sys` and `/dev`; use host namespaces/mounts
or the native packages when you need full host visibility. Build locally with
`make container VERSION=1.9.0` (amd64 for the host architecture) or
`docker buildx build --platform linux/amd64,linux/arm64 -t wire:local .`.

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
make packages VERSION=1.9.0        # -> dist/ static binary, deb, rpm, AppImage, checksums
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
wire --format git --git-dir ./history   # commit snapshot as subsystem objects
wire --format git --git-dir ./history --extra-commands ./checks.d   # + command outputs
wire --format git --git-dir ./history   # default excludes processes, openfiles, sockets
wire diff --git ./history HEAD~1 HEAD   # added/removed/changed nodes + edges
wire --git ./history --format json      # read a historical snapshot back
wire diff --git ./history HEAD~1 HEAD   # compare two snapshot commits
wire export --no-aliases ./out          # txt + json + dot + mmd in one pass

wire info /dev/dm-3                     # inspect one object and its flows
wire info --format json 'bcachefs'
wire --sections boot,storage,network,filesystems,aliases
wire --flip-module-chain                  # reverse module links (logical -> driver -> hardware)

wire --pager                            # page long text output (glow/less/$PAGER)
wire --pager=glow                       # render through glow (Markdown-friendly)
wire tui                                # interactive terminal UI
wire gui                                # native GUI: Wayland first, X11 fallback
wire gui --backend x11                  # force X11 (also works under Xwayland)
wire gui --backend wayland              # force Wayland
wire gui --git ./history                # start with the searchable commit picker
wire tui --git ./history                # same picker in the terminal UI
wire --web                              # local browser UI: random port + unique password
wire --web=8080                         # local browser UI on 127.0.0.1:8080
wire --web --git ./history              # inspect a Git snapshot in the browser
wire web --no-commands                  # same web UI as a subcommand
```

> Flags must come **before** positional arguments (`wire info --format json
> <query>`, `wire export --formats json ./out`) because the CLI uses Go's
> standard flag parsing.

```sh
$ wire version
wire 1.9.0 (format 1)
```

## Selectors at a glance

| Mode | GUI canvas | TUI list |
|---|---|---|
| Normal (Linked off, Isolation Off) | Objects in groups whose chips are on | Current view tab, alias setting and search filter |
| Linked only | Enabled groups **plus** the selected object's full relevant closure | Selected object plus its full relevant closure |
| Isolation slider (Off → Related → Direct → Dependencies → Only) | **Only** the selected stop's scope; group chips suspended | TUI `i` toggles Off ↔ last stop; `I` cycles the same stops; `l` adds the closure |
| Isolation + Linked | Full relevant closure added to the stop (effectively Related) | Selected object plus its full relevant closure |

The GUI's **Dependencies** stop follows backing data edges (ordinary edges
upstream, plus the module chain logical → driver → hardware in either priority
mode), skips parent-mount/namespace containment edges and aliases, and keeps the
selected object plus its backing filesystem, devices, buses and modules. Group chips and
TUI view filters are suspended while isolated. See the
[user guide](docs/user-guide.md#selectors-linked-and-isolate) for examples and
the exact closure rules.

## Documentation

- **[Documentation index](docs/README.md)** — everything in one place
- **[User guide](docs/user-guide.md)** — installation, CLI, outputs, selectors,
  scanning, permissions, environment variables and troubleshooting
- **[GUI guide](docs/gui-guide.md)** — window layout, mouse/keyboard reference,
  the Isolation slider, Linked selector, spacing, backends and snapshots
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
  `dmidecode`, `efibootmgr`, `ip`, `pw-dump`, `pactl` and `ovs-vsctl` to enrich
  the map. Use `--no-commands` to guarantee no subprocesses are spawned, or
  `--timeout` to cap helper runtime.
- `dmidecode` needs **root/sudo** to read full SMBIOS tables (and some
  `/sys/class/dmi/id` serial/UUID files are root-only). Without it WIRE still
  shows the readable vendor/product/board/chassis fields and marks the DMI
  nodes `limited`, with an explicit notice that sudo/root is required for full
  details.
- Desktop GUI: a Wayland compositor offering `xdg_wm_base`/`wl_shm`, or an X11
  server (including Xwayland). No GTK, Qt, Cairo or C dependencies are used.
- Git history features (`--format git` and `--git`) require the `git` executable
  on `PATH`; WIRE writes objects/refs locally and never pushes to a remote.
  Everything else works without Git.

## Known limits

- WIRE inspects the current mount and network namespace and the live system it
  is run against; other network namespaces are not enumerated.
- Only default routes become graph nodes; the full route table stays in each
  interface's attributes.
- Built-in drivers without a loaded module are shown on the device but do not
  become module nodes.
- Permissions, kernel configuration or closed firmware interfaces can hide
  metadata; WIRE reports warnings rather than failing. In particular full
  DMI/SMBIOS data needs `sudo`/root + `dmidecode`, and UEFI variables or
  `efibootmgr` may need root to list boot entries.
- Bootloader menu parsing covers GRUB and systemd-boot; other loaders (rEFInd,
  Windows Boot Manager, etc.) still appear as EFI boot entries but their own
  menu entries are not parsed.
- Git snapshots store the graph exactly as collected (including the active
  module-chain orientation). The history repository is a local Git repo or bare
  repo; pushing/fetching is left to your normal Git tooling.
- See the [user guide](docs/user-guide.md#limits-and-caveats) for the complete list.

## License and fonts

WIRE source is provided as-is for use on your systems. The embedded DejaVu Sans
fonts are distributed under the DejaVu Fonts license; see
[`internal/gui/assets/fonts/DEJAVU-LICENSE.txt`](internal/gui/assets/fonts/DEJAVU-LICENSE.txt).
