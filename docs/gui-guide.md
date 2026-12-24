# WIRE GUI guide

`wire gui` opens a native desktop window drawn entirely in Go: one software
renderer produces RGBA frames, and two pure-Go backends present them directly
over Wayland or X11. No GTK/Qt/Cairo libraries or C compiler are involved, and
the DejaVu fonts are embedded in the binary.

```sh
wire gui                          # auto: Wayland first, X11 fallback
wire gui --backend wayland        # force Wayland
wire gui --backend x11            # force X11 (Xorg or Xwayland)
wire gui --width 1600 --height 1000 --no-aliases
wire gui --no-settings            # ignore/save no persistent preferences
wire gui --reset-settings         # delete saved preferences before starting
wire gui --git /srv/wire-history  # start with the searchable commit picker
wire gui --git /srv/wire-history --commit HEAD~1   # load a commit directly
```

## Contents

- [Window layout](#window-layout)
- [Mouse and keyboard reference](#mouse-and-keyboard-reference)
- [Tooltips](#tooltips)
- [Subsystem zoom tree (/sys)](#subsystem-zoom-tree-sys)
- [Selectors: Linked and the Isolation slider](#selectors-linked-and-the-isolation-slider)
- [Inspector, chooser and search](#inspector-chooser-and-search)
- [Right-click object menu](#right-click-object-menu)
- [Flow lenses and edges](#flow-lenses-and-edges)
- [Spacing slider](#spacing-slider)
- [Persistent settings](#persistent-settings)
- [History, reload and export](#history-reload-and-export)
- [Git snapshot history](#git-snapshot-history)
- [Snapshot diff overlay](#snapshot-diff-overlay)
- [Extra command data viewer](#extra-command-data-viewer)
- [Journal and syslog pager](#journal-and-syslog-pager)
- [Display backends](#display-backends)
- [Snapshot and debug mode](#snapshot-and-debug-mode)
- [GUI troubleshooting](#gui-troubleshooting)

![WIRE GUI overview](screenshots/gui-overview.png)

## Window layout

The window is split into five regions:

1. **Header** — WIRE logo and bacronym, host/OS/kernel/counts/collection time,
   and buttons **×** (close), **?** (help), **Export view** (visible scope),
   **Export** (full graph), **Views** (view selector), **Filters** (field-filter editor, count when active), **Reload**, **‹ Back**, plus **History** when a Git
   history repository is loaded (`--git`) and **Data** when the loaded snapshot
   contains captured command outputs (`--extra-commands`).
2. **Toolbar** — selector and group chips (`All`, `Linked`, then `HW`,
   `Boot`, `Svc`, `Procs`, `Virt`, `Storage`, `Net`, `Sock`, `FDs`, `TTY`, `FS`, `Audio`,
   `Mods`, `Pkgs`, `Aliases`), the
   **HW→MOD** driver-priority button, the **SYS** subsystem zoom menu button,
   flow-lens segments (`All`, `Data`, `Info`), search field (`−`, zoom
   percentage, `+`, `Fit`). At narrower widths the chips become compact and the
   search field collapses first.
3. **Canvas** — pan/zoom layered flow map, upstream on the left and downstream
   on the right. It contains a breadcrumb/trail at the top-left, the object
   cards, edges and a legend at the bottom-left.
4. **Inspector** — kind tile, status, title, ID, `▲ Upstream (n)` and
   `▼ Downstream (n)` buttons, the **Isolation** slider, a mode note, scrollable
   attributes, and clickable upstream/downstream neighbour rows.
5. **Footer** — status message on the left; the **Spacing** slider, value
   readout and contextual key hints on the right.

Minimum size and responsive behaviour:

- Minimum window width is **1120 logical pixels**.
- Wayland enforces a minimum of **1120×620**; X11 clamps a requested size to
  at least **1120×520** (further limited by the screen size and room for
  decorations).
- Below roughly 1220 px wide the inline search field collapses to make room for
  the zoom controls and chips. Press `/` to search from the keyboard.
- In very narrow windows the footer key hints collapse first so the Spacing
  slider stays usable.

### First-use help

When no saved `gui.json` exists (first launch, or `--reset-settings` without
`--no-settings`), the GUI opens a **first-use help** overlay on startup with a
compact tour of the new view selector (`Views`/`v`), whitelist/blacklist
filters (`Filters`/`F` and right-click attribute rows), clickable inspector
attributes/FDs, J/S logs and other shortcuts. `Esc`/`Enter`/`?`/`q` or any
click closes it; pressing `?` later opens the regular contextual help (which
contains the same first-use highlights only on first launch). Snapshots and
`--no-settings` never trigger the first-use overlay.

## Dynamic node budget

Large views are automatically limited to **120 objects** so cluttered graphs
stay readable and responsive. A small **Limited · shown of total objects**
banner appears at the bottom-left of the canvas with clickable controls:

- **+120** expands the budget by 120 objects (or shows the remainder);
- **All** removes the limit for the current view;
- **Auto** / **Auto limit** restores the automatic 120-object default.

Keyboard shortcuts mirror the banner: `n` expands one step and `N` toggles
between show-all and the automatic limit. The selected object is always kept,
search matches and direct neighbours are prioritised, and remaining slots are
picked round-robin across groups so a huge group (for example Open Files or
Sockets) cannot crowd out Storage, Services or the rest of the map. Picking a
hidden search result or following a reference into a hidden object brings it
into the limited layout automatically.

## View selector

Click the header **Views** button or press `v` to open the **View selector**
modal. It lists **All** and every group view in canonical tab order (Storage,
Network, TTY, Filesystems, Audio, Hardware, Modules, Aliases, Boot & BIOS,
Services, Processes, VMs & Containers, Sockets, Open Files, Packages) with object counts
and the current single view marked. Use `↑`/`↓` or `j`/`k`, `PgUp`/`PgDn`,
`Home`/`End`, and `Enter`, or click a row; `Esc`/`q`/`v` or clicking the
backdrop closes it. Choosing a group enables only that group (choosing **All**
enables every group and disables nothing permanently) while individual group
chips remain available for custom combinations afterward.

## Group chips and defaults

Initially **Hardware, Boot & BIOS, Storage, Network, TTY, Filesystems and
Audio** are on; **Services**, **Processes**, **VMs & Containers**, **Sockets**,
**Open Files**, **Modules**, **Packages** and **Aliases** are off
to keep the first view readable.

- Click any group chip to toggle it. Layout recomputes; the selected object is
  kept in view.
- When **Modules** is off, paths through hidden module nodes are drawn as
  synthetic `via <module>` edges (`module-bridge`) between visible hardware and
  logical objects so e.g. USB hardware still connects to its ALSA card; the
  inspector Upstream/Downstream lists follow the same bridge. Enabling Modules
  restores the explicit hardware → module → logical edges.
- Click **All** to enable every system/group, including services, processes,
  VMs/containers, sockets, open files, modules, packages and aliases. When every group is
  already on, clicking **All** again disables all systems (hides every group);
  clicking it once more re-enables them all.
- **Svc** shows systemd units (services, sockets, timers, targets, mount units,
  …) with dependency edges (`requires`, `wants`, `binds to`, `part of`), state
  (`active`/`inactive`/`degraded`), mount-unit links to WIRE mounts and
  service/scope → process links (`runs`).
- **FDs** shows open file descriptors from `/proc/<pid>/fd` with fd, path,
  type/size, mountpoint/filesystem/device and process links.
- **Sock** shows TCP/UDP/raw IPv4+IPv6, UNIX, netlink and packet sockets from
  `/proc/net`, with local/remote endpoints, state, user, owner processes and
  links to systemd `.socket` units.
- **Virt** shows libvirt virtual machines and Docker/Podman/Incus/LXD/LXC
  containers with state, image/OS, resources, disks/interfaces, IP addresses and
  links to host QEMU/container processes, VM disks and network devices.
- **Procs** shows the running process tree from `/proc`: PID parent → child
  edges, label = command name, subtitle with PID/user/state/command line, and
  an inspector with executable, user/UID/GID, threads, RSS, cgroup and systemd
  unit. Enabling it together with **Svc** (or selecting a process/service)
  shows unit → process links; it is off by default because systems can have
  hundreds of processes.

![Services + Processes isolated on ssh.service: unit dependencies and its sshd process](screenshots/gui-processes.png)
- The **Aliases** chip and the `a` key toggle the naming group.
- Aliases decorate their targets: with other groups enabled, an alias is shown
  only when its target's group is visible (an alias chain follows through to a
  visible target). This keeps aliases of hidden hardware/char controllers from
  appearing beside a visible disk's aliases. With **only** the Aliases chip
  enabled, every alias is shown as a standalone naming index. Isolation,
  Linked and subsystem zoom (`/dev/aliases`) use their own scope instead.
- Group changes never alter the flow lens.
- While isolation is on (any non-Off slider stop) or a subsystem zoom is
  active, group chips are suspended: they keep their state and apply again when
  the focused mode ends.

### Driver priority (module direction)

By default driver modules sit between physical hardware and logical device
nodes: PCI → driver → ALSA, USB → `usb_storage` → `sd_mod` → disk. The toolbar
**HW→MOD** button controls this live:

- **HW→MOD** (default, neutral chip): physical hardware is upstream of its
  driver module, which is upstream of the logical node (e.g. PCI →
  `snd_hda_intel` → ALSA).
- **MOD→HW** (amber chip): module-provides edges are flipped to logical →
  driver → hardware (e.g. ALSA → `snd_hda_intel` → PCI).

Click the button or press `m` to flip. The graph is re-ranked and the layout
rebuilt immediately without re-collecting; selection, isolation, Linked and
subsystem zoom state are preserved. The current priority is used by **Reload**
and by **Export** (the exported graph reflects the current orientation). The
same option is available at startup as `--flip-module-chain`; its tooltip
always explains the active direction.

![Default HW→MOD driver priority: PCI → snd_hda_intel → ALSA](screenshots/gui-module-chain.png)

### Boot & BIOS exploration

The **Boot** chip (on by default) reveals firmware and boot objects:

- BIOS (`bios:0`), System (`system:1`), Baseboard (`baseboard:2`) and Chassis
  (`chassis:3`) from `dmidecode` or `/sys/class/dmi/id`.
- Boot mode (`boot:mode`): UEFI or Legacy BIOS, bitness, Secure Boot/Setup
  mode, firmware vendor, boot order/current/timeout.
- EFI boot entries (`boot:efi:XXXX`): active/current/order, partition GUID,
  loader and device path.
- Bootloaders (`boot:loader:grub`, `boot:loader:systemd-boot`) and their menu
  entries (`boot-entry`): title, kernel, initrd, command line, default/current/
  recovery flags.
- Running and installed kernels (`kernel`): release, boot image, initrd,
  command line and `root=` target.

Follow the chain from BIOS → UEFI → EFI entry → bootloader → menu entry →
kernel, or from the root filesystem → `/boot` → GRUB → entries → kernel. Boot
entries link back to the ESP filesystem/partition via their partition GUID.

When `dmidecode` cannot read the SMBIOS tables (typically missing or not root),
the DMI nodes are marked **limited** (amber status), their subtitle ends in
`limited`, and the inspector shows `Access: limited — run with sudo/root for
full SMBIOS details` plus the full `Notice`. Run WIRE with `sudo` (`sudo -E
wire gui …` to keep display variables) for full BIOS/system/board/chassis data,
serials and UUIDs.

![WIRE GUI Boot & BIOS view](screenshots/gui-boot.png)

## Mouse and keyboard reference

| Action | Mouse | Keyboard |
|---|---|---|
| Select object | click a card, breadcrumb segment, inspector neighbour row or search dropdown row | `u`/`d` jump to a neighbour; `Enter` picks a search result |
| Object actions | right-click a card | — (center, walk, isolate, Linked, export view) |
| Deselect object | click the selected card or its breadcrumb segment again | — (select another object or use `Backspace` history) |
| Walk upstream / downstream | click `▲ Upstream` / `▼ Downstream` or a neighbour row | `u` / `d` |
| Choose among several neighbours | click a chooser row; click outside closes | `↑`/`↓`, `j`/`k`, `Home`/`End`, `Enter`; `Esc` closes |
| Back in history | `‹ Back` button | `Backspace` |
| Pan canvas | drag empty canvas or wheel-scroll the canvas vertically | arrow keys |
| Zoom | `Ctrl`+wheel over canvas (up = zoom in at pointer, down = zoom out); `−`/`+`/`Fit` buttons | `+`/`=`, `-`, `0` or `Home` (fit) |
| Tooltip | hover any card, chip, button, slider, breadcrumb, row, attribute, status or host info | — |
| Horizontal scroll | `Shift`+wheel over canvas | arrow keys |
| Scroll inspector | wheel over inspector | — |
| Scroll a list/chooser | wheel moves the chooser highlight | — |
| Focus search | click search field | `/` |
| Choose search result | click a row in the results dropdown | `↑`/`↓` or `Home`/`End`, `PgUp`/`PgDn` move; `Enter` selects; wheel scrolls the list |
| Clear search | click `×` in the search field | `Esc` in search; `Esc` when a query is active |
| Toggle group chip | click chip or **All** | — |
| Branch compare | `--compare` with `--git` on startup, then click branches; or press `C` | `C` opens branch picker; `↑`/`↓`/`PgUp`/`PgDn` move, typing filters, `Enter`/click selects base then compares, `b` sets base, `Esc`/`C` closes |
| View selector | click **Views** header button, then click a view | `v` opens; `↑`/`↓`/`j`/`k`, `PgUp`/`PgDn`, `Home`/`End`, `Enter` selects; `Esc`/`q`/`v` closes |
| Dynamic node limit | click **+120** / **All** / **Auto** on the canvas limit banner | `n` expands by 120; `N` toggles show-all ↔ automatic limit |
| Field filters | right-click inspector attribute; **Filters** button opens editor; click rows/×/Clear all | `F` editor; `w`/space toggle; `d`/Del remove; `c` clear; `Esc` close |
| Show/hide aliases | `Aliases` chip | `a` |
| Flow lens | click `All` / `Data` / `Info` | `f` cycles All → Data → Info |
| Linked selector | `Linked` chip | `l` |
| Isolation slider | drag/click the inspector **Isolation** track | `i` toggles Off ↔ last stop (default Direct) |
| Isolate / exit | click the isolated-view pill, the Off stop, or press `i` | `Esc` (search cleared first, then isolation Off, then subsystem, then Linked) |
| Driver priority | click the **HW→MOD / MOD→HW** toolbar button | `m` toggles hardware → module → logical ↔ logical → module → hardware |
| Subsystem zoom | click **SYS**, then click a tree row/twisty | `s` opens; `↑↓`, `←→`, `Enter`, `Esc`; `Esc` on canvas clears zoom |
| Linked + isolated | `Linked` chip while isolated (adds the full closure) | `l` |
| Spacing | drag footer **Spacing** slider or click its track | `[` / `]` step `0.10×`; `\` resets `1.60×` (dense tiers auto-expand on top of the base) |
| Rescan | `Reload` | `r` |
| Export full graph | click **Export** | `e` |
| Export visible view | click **Export view** | `Shift+E` |
| Git commit picker | **History** button (git mode) or type/click rows when open; **Set base** / **Diff** buttons | `h` opens; type to filter; `↑`/`↓`, `PgUp`/`PgDn`, `Home`/`End`; `Enter` or click loads; `Ctrl+B` set base; `Ctrl+D` diff; `D` opens diff-pick; `Esc` closes |
| Snapshot diff overlay | wheel scrolls content | `↑`/`↓`/`j`/`k`, `PgUp`/`PgDn`, `Home`/`End` scroll; `h` history; `Esc`/`q`/`D` closes |
| Extra data viewer | **Data** button (when snapshot has extras); click command rows and format chips | `x` opens; `↑`/`↓` choose output; `t` cycles format; `PgUp`/`PgDn`/`Home`/`End`/wheel scroll; `Esc` closes |
| Journal / syslog pager | select a systemd service/socket, click **Journal** or **Syslog** in the header, inspector, or right-click menu | `J` journal, `S` syslog (service/socket only); `↑`/`↓`/`j`/`k`, `PgUp`/`PgDn`, `Home`/`End` scroll; `Esc` closes; `J`/`S` switches source |
| Help overlay | `?` button | `?`; `Esc`, `Enter`, `?`, `q` or any click closes |
| Quit | `×` | `q`, `Ctrl+Q`, `Ctrl+C` |

Notes:

- While the chooser is open, arrow keys and `j`/`k` move its highlight and
  `Enter` selects. `Esc` cancels.
- While the help overlay is open, most keys are ignored until it is closed.
- Search typing appends to the query; `Backspace` deletes, `Ctrl+U` clears.
  Search matches are highlighted with an amber border and dot.

### Clickable attribute references

Attribute values that reference another graph object are highlighted and
clickable throughout the inspector (and the same hover/click behavior applies
to TUI detail rows and Web inspector rows): parent PID/PPID → process node,
`systemd_unit`/unit fields → systemd unit node, device/path/mountpoint/sysfs →
matching device/mount node, module/driver → module node, target/VG and other
exact path/ID/label references. Clicking anywhere on the attribute row (or its
value) selects that referenced object and centers the layout on it; non-reference
values such as state codes remain plain text.

## Field filters (whitelist / blacklist)

Right-click an attribute row in the inspector to open a field filter menu:
**Whitelist <Field> = <value>** shows only objects whose field equals that
value; **Blacklist <Field> = <value>** hides matching objects. The menu also
offers **Filter editor…** and **Clear all filters (N)**; `w`/`b`/`e`/`c` and
`↑`/`↓`/`Enter` work while it is open, `Esc` closes. Whitelist requires the
field to exist and match case-insensitively; blacklist keeps objects missing
the field.

The **Filters** header button (label includes the active count) or `F` opens
the modal **Filter editor**: each filter shows a green `[W]` or red `[B]`
badge and `field = value`; click a row (or `w`/space) to toggle
whitelist/blacklist, click its **×** (`d`/Del) to remove, and **Clear all
filters** (`c`) to remove everything. `↑`/`↓`/`j`/`k`, PgUp/PgDn, Home/End move;
`Esc`/`q`/`F`/Close closes. Filters compose with group chips, view selector,
Linked/isolation and search, and re-fit the canvas when changed.

## Tooltips

Hover any interactive or informational element to show a compact tooltip near
the pointer. Tooltips flip to stay inside the window, and are hidden while
dragging a slider/canvas or while the help overlay is open.

What every tooltip covers:

- **Object cards:** label, full title, subtitle, kind/group/status, object ID,
  a click-to-select hint and — for restricted DMI nodes — the limited-access
  warning.
- **Header buttons:** Quit, Help, Export view, Export, Reload and Back, with
  their keyboard shortcuts.
- **Toolbar chips:** `All`, `Linked`, every group chip (state on/off, and
  whether chips are paused by isolation or subsystem zoom), the exact effect of
  the action.
- **Alias cards:** show the symlink name, its category (for example `char index
  symlink` / `block index symlink` for `/dev/char/MAJ:MIN` and
  `/dev/block/MAJ:MIN`), and `Alias of <target> (<kind>)` so it is clear which
  device node an alias resolves to.
- **Driver priority button:** the active module direction and an explanation of
  what clicking/`m` will flip.
- **SYS button:** the subsystem zoom tree and current subsystem; **tree rows and
  twisties** show path/count/zoom or expand/collapse hints; the **subsystem
  pill** explains how to exit.
- **Export view button / right-click menu rows:** explain visible-view export
  and each object action.
- Tooltips are hidden while the help overlay, isolation/spacing drag or the
  focused search box is active.
- **Flow lenses:** All/Data/Info explanation and the `f` cycle.
- **Search:** field purpose and the clear button.
- **Zoom controls:** zoom in/out at the centre, `Ctrl`+wheel-at-pointer note and Fit; plain wheel scrolls the canvas pane.
- **Isolation slider:** current stop, object count and the full
  Off → Related → Direct → Dependencies → Only scale.
- **Isolated-view pill:** current mode/scope and click-to-exit behaviour.
- **Inspector:** Upstream/Downstream buttons, every clickable neighbour row
  (with edge class/label), every attribute row (full value), and the Isolate
  slider. Attribute tooltips are especially useful for long UUIDs, command
  lines or multi-line lists.
- **Breadcrumb/trail segments** and **chooser rows** (target node plus edge
  label/class).
- **Footer status line** (full untruncated status) and **header host info**
  (full host/OS/kernel/uid/counts, collection time and warning count).
- **Spacing slider:** current base factor, range/default, keyboard shortcuts and the active automatic dense-tier expansion (tier count and max multiplier).

![Hover tooltip on a BIOS node](screenshots/gui-tooltip.png)

Tooltips are drawn from the same hit map as clicks, so anything clickable has a
tooltip automatically. `WIRE_SNAPSHOT_HOVER=x,y` (logical window pixels) can be
used with `gui --snapshot` to capture a tooltip in documentation screenshots.

## Subsystem zoom tree (/sys)

Press **`s`** or click the toolbar **SYS** button to open a selector tree
modeled on `/sys`. Selecting a branch zooms the canvas to only the objects in
that subsystem — useful for focusing on one Linux subsystem without toggling
many group chips.

![Subsystem zoom tree overlay](screenshots/gui-subsystem-tree.png)

### Tree branches

| Branch | Children / contents |
|---|---|
| **All systems** (`/`) | Clear the zoom and show the whole map |
| **/sys** overall | Every `/sys`-modeled branch below (excludes `/dev` nodes) |
| `/sys/bus` | `pci`, `usb`, `platform` |
| `/sys/class` | `net` (all network objects), `tty`, `sound` (all audio), `drm`, `input`, `hidraw`, `leds`, `hwmon`, `power_supply`, `thermal`, `rtc`, `tpm`, `watchdog`, `bluetooth`, `rfkill`, `gpio`, `i2c-dev`, `typec`, `other` (remaining hardware classes) |
| `/sys/block` | `disks`, `partitions`, `device-mapper` (DM + LV), `LVM` (PV/VG), `MD RAID`, `loop / zram` |
| `/sys/fs` | `filesystems`, `mounts`, `swaps` |
| `/sys/firmware` | `dmi` (BIOS/system/board/chassis), `efi` (boot mode + EFI entries), `boot` (bootloaders, menu entries, kernels) |
| `/sys/module` | Loaded kernel modules |
| `/dev` | `char` (uncovered character devices), `aliases` (all naming aliases) |
| `/virt` (WIRE view) | `vms` (libvirt/Incus VMs), `containers` (Docker/Podman/Incus/LXD/LXC) |

Each row shows its object count. Top-level branches default expanded; collapse
any branch to shorten the list. `/sys` and `/dev` branches are disjoint by
design, and every node belongs to one of them (or **All systems**).

### Controls

| Action | Mouse | Keyboard |
|---|---|---|
| Open selector | click **SYS** in the toolbar | `s` |
| Move cursor | hover highlights a row; click a row to zoom | `↑`/`↓`, `j`/`k`, `Home`/`End` |
| Expand branch | click the `▸`/`▾` twisty | `→` / `l`; `←` / `h` collapses (or moves to parent) |
| Zoom to branch | click the row | `Enter` |
| Clear zoom | choose **All systems**, click the canvas pill, or `Esc` | `Esc` (search → isolation → subsystem → Linked) |
| Cancel menu | click outside the card | `Esc` or `s` |
| Scroll the tree | mouse wheel over the card | `↑`/`↓`/`Page` movement follows the cursor |

### Behaviour

- Applying a subsystem zoom shows **only** matching objects, fits the canvas
  and selects the first matching object (or keeps the current selection if it
  matches). Group-chip filtering is suspended while zoomed; chip states are
  untouched and reapply when zoom ends.
- A blue **Subsystem zoom · /sys/class/sound · N objects** pill appears at the
  top-left of the canvas. Click it or press `Esc` to exit (if Isolate is also
  active, the isolated-view pill is shown first; clear Isolate to see the
  subsystem pill, or use the `s` menu / `Esc` twice).
- **Isolation** and **Linked** combine with subsystem zoom by **intersection**:
  the isolated/Linked scope is restricted to objects inside the selected
  subsystem. Selecting a node outside the subsystem clears the zoom so the
  object is visible.
- **Search** can jump to any object; jumping outside the zoom clears the
  subsystem so the match is shown.
- Opening the tree sets a status hint; choosing a branch reports the path and
  count. The selector closes on zoom/exit. Tooltips on rows show the full path,
  count and click hint; twisty tooltips explain expand/collapse.
- `Reload` keeps the active subsystem (IDs are stable paths).

![Canvas zoomed into /sys/class/sound](screenshots/gui-subsystem.png)

For screenshots, `WIRE_SNAPSHOT_OVERLAY=systems` opens the tree and
`WIRE_SNAPSHOT_SUBSYSTEM=/sys/class/sound` applies a subsystem zoom.

## Selectors: Linked and the Isolation slider

The toolbar **Linked** chip (`l`) and the inspector **Isolation** slider are
independent. The slider has five stops; group chips are suspended at every
non-Off stop.

| Linked | Isolation | What the canvas shows |
|---|---|---|
| off | Off | Objects in groups whose chips are on |
| on | Off | Enabled-group objects **plus** the selected object's full relevant closure, even when closure objects belong to disabled groups |
| off | any stop | **Only** the scope of that isolation stop (all chips suspended) |
| on | any stop | The isolation stop **unioned with the full relevant closure** (effectively the full closure) |

### The Isolation slider

The slider lives in the inspector where the old Isolate button used to be. Drag
the knob or click anywhere on the track; it snaps to five stops:

| Stop | Label | Scope |
|---|---|---|
| 0 | **Off** | Normal group-chip filtering |
| 1 | **Related** | Selected object + full relevant closure (outgoing and incoming reachability in the active lens) |
| 2 | **Direct** | Selected object + immediate upstream and downstream neighbours in the active lens |
| 3 | **Dependencies** | Selected object + backing **data-only** dependency chain (see below) |
| 4 | **Only** | Selected object by itself |

The readout on the right shows the stop name and object count (for example
`Dependencies · 12`). The canvas shows a pill such as
`Isolated (Deps) · /boot · 12 objects · click to exit`; click the pill to turn
isolation off. The inspector note shows
`isolation: Deps · 12 objects (chips paused)`.

![WIRE GUI Dependencies isolation on /boot](screenshots/gui-isolate-deps.png)

#### Dependencies stop

Dependencies answers “what does this object actually depend on?” without the
rest of the filesystem hierarchy:

- Follows **data** edges to full depth; **info/alias** edges are ignored, so
  naming aliases do not appear.
- Ordinary data edges are followed upstream; downstream consumers/child mounts
  are excluded. The **module-provides** chain is followed in its physical
  backing order — logical device → driver module → hardware — in both driver
  priority modes. In default **HW→MOD** that is the incoming direction; in
  flipped **MOD→HW** those edges point downstream, so they are followed
  outgoing. Switching priority therefore never hides modules or hardware from
  the Dependencies view.
- Does not follow hierarchy **containment** edges (`mount-parent` for parent
  mount → submount, `netns` for namespace → interface). A mount therefore does
  not drag in the parent mount and its backing stack.
- Traverses **through** filesystem nodes so the storage devices, buses and
  modules behind them are reached.

Example: select `/boot`. Direct shows the parent `/` mount and the child
`/boot/efi` submount plus the backing filesystem. At **Dependencies** those
mounts disappear and the canvas keeps only `/boot`, its ext2 filesystem,
`sda2`, `sda`, the USB hub/device chain, the PCI controller, and the driver
modules (`usb_storage`, `uas`, `sd_mod`, `xhci_pci`, …). The parent `/` mount's
NVMe/bcachefs stack, `/boot/efi`, unrelated disks and aliases are excluded.

Dependency edges are always drawn as data dependencies, even if the flow lens
is set to **Info**. The lens still applies to Related, Direct and the Linked
closure.

#### Direct stop

![WIRE GUI Direct isolation on /boot](screenshots/gui-isolate.png)

**Direct** shows the selected object and every object directly connected to it
by an edge in the active lens (upstream and downstream). Group chips are
suspended, so aliases, modules or devices from otherwise hidden groups are
shown when directly linked. Clicking an isolated neighbour re-centres the scope
on that neighbour and refits the canvas.

#### Related stop

**Related** shows only the selected object and its full relevant closure in the
active lens. It is the focused equivalent of turning Linked on while isolated.

#### Only stop

**Only** shows the selected object by itself and refits it to the canvas. It is
useful for reading the inspector and attributes without visual distraction.

### Linked

Click **Linked** or press `l`.

- The selected object and every object relevant to it stay visible regardless
  of group chips. Unrelated objects still obey their chips.
- **Additive behaviour:** enabled groups remain visible when isolation is Off.
  To see only the closure, turn all group chips off (or isolate at Related).
- **Additive to isolation:** while isolated, Linked unions the full relevant
  closure into the selected stop. Direct + Linked reproduces the earlier
  isolated-closure view; because the closure contains the other stops, the
  scope is effectively the closure while Linked is on. Turn Linked off to
  narrow the map with the slider.
- The closure is recomputed when you change the selection or flow lens.
- The chip has a small linked-nodes glyph. The inspector notes
  `linked selector: N relevant objects`.
- Turning Linked off re-applies the chips. If the selected object's group chip
  was off and isolation is Off, that chip is enabled so the selection does not
  disappear.

![WIRE GUI Linked + Direct isolation](screenshots/gui-isolate-linked.png)

With Linked + isolation the pill reads
`Isolated (Direct) + Linked · <label> · N objects · click to exit`; the
inspector note shows `isolation: Direct + Linked · N objects (chips paused)`.

### What counts as “relevant”

In the active flow lens, WIRE takes the union of the selected object, every
object reachable by repeatedly following outgoing edges downstream, and every
object reachable by repeatedly following incoming edges upstream. It is not an
arbitrary-direction walk. With **All** both data and alias edges are followed;
**Data** excludes alias edges; **Info** follows only alias edges.

Large closures (for example a disk that backs many LVs and mounts) can be
zoomed out substantially. Use **Direct**, **Dependencies**, Only, Fit, or a
narrower lens to reduce scope.

## Inspector, chooser and search

### Selection and deselection

- Clicking any card selects it. Clicking the **already selected** card again
  deselects it; the inspector switches to **No object selected**, the canvas
  clears highlights and the breadcrumb disappears. The card's tooltip changes
  from `Click to select.` to `Click again to deselect.`
- Clicking the selected object's own breadcrumb segment (a breadcrumb/neighbour
  jump) also deselects it; other breadcrumb segments still jump to that object.
- Deselecting during **Isolation** turns isolation off (isolation needs a
  selected centre) and returns to the normal/unfiltered layout. **Linked** and a
  **subsystem zoom** stay active; Linked then just shows enabled groups, while
  the subsystem branch remains visible with no selected object.
- An explicit deselection is preserved across relayouts (group toggles, flow
  lens, spacing, subsystem changes, Reload) until you select an object again
  (click a card/neighbour/breadcrumb, search jump, Backspace history, or a
  chooser entry).
- The `s` subsystem zoom tree, SYS button, tooltips and status line continue to
  work with no selection (`All systems` / zoom rows still apply).

### Inspector

- Shows kind/group, status badge, title, ID, and the `Upstream`/`Downstream`
  count buttons.
- Clicking **▲ Upstream** or **▼ Downstream**:
  - with no neighbours, shows a status hint to try another flow lens;
  - with exactly one neighbour, jumps directly to it;
  - with several neighbours, opens a chooser overlay listing group/kind,
    `[data]`/`[info]` class and the edge label.
- The **Isolation** slider sits below the flow buttons; its readout shows the
  current stop and object count, and the whole track is clickable/draggable.
- While isolation is active, group chips are paused and any wheel/typing keys
  still work as normal (search re-centres the isolated scope).
- The attribute list is scrollable with the wheel. Attribute values wrap.
- Neighbour rows list upstream and downstream objects with edge notes and are
  clickable.
- Choosing a neighbour or clicking a row pushes the previous selection onto
  history.

### Search

- Press `/` or click the search field. The field searches IDs, labels, titles,
  kinds, groups, statuses and all attributes (UUIDs, paths, IPs, mountpoints,
  routes, module names, …).
- Matches are highlighted on the canvas; the field shows a match count.
- **Multiple matches open a dropdown** below the search field. Each row shows
  the kind tile, label, kind/group and ID:

  ![GUI search results dropdown for nvme](screenshots/gui-search.png)
  - `↑`/`↓` (or `Home`/`End`, `PgUp`/`PgDn`) move the highlighted row;
    the list scrolls automatically when there are more than 8 matches.
  - Mouse wheel over the dropdown scrolls it. Tooltips are suppressed while
    the search box is focused (typing or browsing matches) so they cannot cover
    the query or results; they return when the field loses focus.
  - `Enter` selects the highlighted row; clicking a row selects that object
    immediately. The chosen match is centred and the query stays active so all
    matches remain highlighted (the field count shows `selected/total`).
  - Pressing `Enter` when the field is not focused reopens the dropdown with
    the previous match highlighted. With a single match `Enter` selects it
    directly (no dropdown); with no matches the status line says so.
- In normal mode, selecting a match whose group is hidden enables that group.
- With Linked on, the match is reached without changing chips and the closure
  re-centres around it.
- While isolated, the scope re-centres on the chosen match.
- Click the `×` in the field, or press `Esc` while editing or with an active
  query, to clear and close the dropdown. Clicking outside the search box or
  dropdown leaves the field and closes the menu while keeping the query.

### Right-click object menu

Right-click any object card to open the action menu for that object:

- **Select / Deselect**, **Center on canvas**
- **Walk upstream** / **Walk downstream** (same chooser/jump rules as `u`/`d`)
- **Isolate: Direct**, **Isolate: Related**, **Isolate: Dependencies**, and
  **Stop isolation** when isolation is active
- **Turn Linked on/off**
- **Export visible view**

Actions that need a focus object select the right-clicked card first. The menu
closes after an action, on `Esc`, or when clicking outside; right-clicking
another object reopens it. Rows show hover tooltips explaining the action.
X11 and Wayland both deliver right-button events.

### Breadcrumb/trail

A clickable trail at the top-left of the canvas shows the longest logical
upstream data path to the selected object (for example
`0000:00:0d.0 › usb2 › 2-2 › sda › sda3 › … › /`). Click any segment to jump to
that object. The trail is recomputed as the selection changes.

## Flow lenses and edges

| Lens | Edge classes followed | Typical use |
|---|---|---|
| **All** | data + info | Complete picture including aliases and naming |
| **Data** | data only | Storage, hardware, network and audio signal paths without alias noise |
| **Info** | info only | Alias resolution (`alias → target`) by itself |

- Switch with the toolbar segments or `f`.
- The lens changes Upstream/Downstream chooser contents, edge highlighting, the
  Linked closure, the Related/Direct stops, and the Linked closure union.
- The **Dependencies** stop follows backing data edges (incoming, plus the
  module chain logical → driver → hardware in its current orientation) and
  keeps its chain visible even under the Info lens.
- In the normal (unfiltered) view the lens does **not** move nodes. In Linked
  or Isolation the layout is recomputed because the visible scope can change.
- Solid lines are data/logical flows; dashed pink lines are alias/info flows.
  Edge labels appear on highlighted edges. Selected objects glow, and direct
  neighbours and their edges are highlighted.

## Spacing slider

The footer **Spacing** slider tightens or spreads the layout without changing
card sizes.

- Range **0.40×–2.50×**, default **1.60×** (the knob starts at 1.60× and a
  small notch marks the default on the track).
- Drag the knob or click anywhere on the track. Values snap to **0.05×** steps
  while dragging.
- `[` / `]` adjust by `[-0.10×` / `+0.10×`; `\` resets to `1.60×`.
- The slider sets the **base** spacing factor. It scales horizontal gaps
  between columns and vertical gaps between cards in a column.
- **Intelligent per-tier spacing** is layered on top of the base factor:
  - a tier (column) with more than **8 objects** automatically expands its own
    vertical row gap smoothly (logarithmic, capped at **2.30×** the base gap),
    so cards and edge anchor points in crowded tiers get more room;
  - the horizontal gaps immediately before and after a crowded tier grow by the
    larger of the two adjacent tier multipliers, giving fan-out/fan-in lines
    more horizontal space;
  - sparse tiers (8 objects or fewer) keep the base spacing untouched and stay
    compact, and node-card sizes never change.
  Dense tiers are recomputed whenever the visible set changes (group chips,
  Linked, Isolation, subsystem zoom, module priority flip or Reload).
- Hovering the slider reports the current **base** factor and, when adaptive
  scaling is active, how many dense tiers expanded and the largest multiplier
  (`Dense tiers: N auto-expanded, up to X× the base gap`). Changing spacing
  appends the same adaptive note to the status line.
- Re-layout anchors the selected object at its current screen position so the
  map does not jump under the pointer. While isolated the whole scoped set is
  refitted.
- Spacing is preserved across selector toggles, flow lens changes and rescans,
  and applies to normal, Linked and isolated layouts.

## Persistent settings

The GUI remembers your view preferences between runs in:

```text
$XDG_CONFIG_HOME/wire/gui.json      # ~/.config/wire/gui.json by default on Linux
```

(On other platforms it uses the platform config directory from Go's
`os.UserConfigDir()`.)

Saved on exit (closing the window, `q`, `Ctrl+Q`/`Ctrl+C` or the toolbar `×`):

- **Group chips** — every group's on/off state, including Services, Processes,
  VMs & Containers, Sockets, Open Files, Modules, Packages and Aliases;
- **Flow lens** — All / Data / Info;
- **Spacing** — the base slider factor (dense-tier adaptive expansion is
  computed automatically and not stored);
- **Driver priority** — the current `HW→MOD` / `MOD→HW` orientation;
- **Window size** — the logical window width/height after any resizing.

Restored on the next normal launch before the first frame is drawn. Selection,
Linked, isolation stop, subsystem zoom, zoom/pan and search query are
intentionally **not** persisted.

- `wire gui --no-settings` disables both loading and saving;
  `wire gui --reset-settings` deletes the saved file before starting with
  defaults (and still saves fresh preferences on exit unless combined with
  `--no-settings`). Snapshot mode (`--snapshot`) never reads or writes
  settings.
- Launch status appends `Preferences restored.` when a saved file was loaded,
  or shows `Preferences reset to defaults.` after `--reset-settings`.
- CLI flags still override restored values in the usual way:
  `--flip-module-chain` forces flipped priority, `--no-aliases` forces aliases
  off, explicit `--width`/`--height` override the saved window size, and
  snapshot env overrides apply on top for snapshots.
- A missing, unreadable or malformed settings file is ignored silently (debug
  logging with `WIRE_DEBUG=1`); WIRE always starts with its defaults.
- The file is written atomically to a temporary file and renamed into place.
  Delete it to reset preferences.

## History, reload and export

- **Back** / `Backspace` walks back through the last 30 selections. Group state
  is adjusted if needed so the historical object is visible.
- **Reload** / `r` rescans the live system in place, preserving selection, flow
  lens, selectors, spacing and zoom where possible. In `--git` mode it re-reads
  the current snapshot commit from the repository and refreshes the commit list
  instead of touching the live system. The status bar reports collection/reload
  time, object/edge counts and warning count.
- **Export** / `e` writes all four full-graph files to `./wire-export/` in the
  process's current working directory: `wire.txt`, `wire.json`, `wire.dot`,
  `wire.mmd`.
- **Export view** / `Shift+E` writes the currently visible scope instead
  (respecting group chips, flow lens, Linked, isolation, subsystem zoom and the
  active search scope) as `wire-view.txt`, `wire-view.json`, `wire-view.dot`,
  `wire-view.mmd`; the status line reports the object/flow counts. The visible
  subset contains exactly the laid-out objects and edges whose endpoints are
  both visible; full and view exports do not overwrite each other.
- The full export is **not** affected by filters; use Export view for the
  filtered subset.
  The export uses the graph currently in memory and is not affected by active
  filters; `wire.txt` is always written uncoloured, at width 110, with aliases
  included.

## Git snapshot history

Start with `--git REPO` to explore historical snapshots instead of scanning the
live system:

```sh
wire gui --git /srv/wire-history                 # opens the searchable commit picker
wire gui --git /srv/wire-history --commit HEAD~1 # starts on that commit
```

- When `--commit` is omitted, the newest commit (HEAD) is loaded behind a
  **Snapshot history** overlay containing a searchable list of all commits
  reachable from HEAD, newest first. Type to filter by full/short hash,
  timestamp, author, email or commit subject; the match count updates live.
- The current snapshot is marked with a blue dot. `↑`/`↓`, `PgUp`/`PgDn`,
  `Home`/`End` or mouse wheel move the highlight; `Enter` or clicking a row
  loads that commit; `Esc` or clicking the backdrop closes the picker without
  changing the displayed snapshot. Backspace deletes a filter character;
  `Ctrl+U` clears the filter.
- Loading a commit rebuilds the graph, selection, layout and inspector.
  Selection, Linked, isolation, subsystem zoom, search and module flip reset for
  the new graph; group chips, flow lens, spacing, window size and saved
  preferences are kept. The status line reports
  `Loaded snapshot <short> — <subject> (N objects, M flows)`.
- The header shows a **History** button while a history repository is loaded;
  click it or press `h` to reopen the picker at any time. The header counts and
  inspector show the historical snapshot's data.
- **Reload** / `r` re-reads the current commit and refreshes the commit list;
  it never falls back to live collection in git mode.
- With an explicit `--commit REF`, the picker does not open at startup; the
  named commit is loaded directly (and `h`/History still opens the picker).
- **Diff base and compare:** in the picker, `Ctrl+B` or the **Set base** button
  marks the highlighted commit as the diff base (shown with a `BASE` badge and
  `base <short>` in the subtitle). `Ctrl+D` or the **Diff** button opens the
  snapshot diff between that base (or the current snapshot if no base was
  changed) and the highlighted commit. Pressing `D` in normal mode opens the
  picker in diff-pick mode: Enter compares the highlighted commit against the
  current snapshot; Ctrl+B changes the base; Esc cancels. Ctrl+D/B are used
  instead of plain letters so typing in the filter field still works.

![WIRE snapshot history picker](screenshots/gui-history.png)

## Branch compare

With a multi-branch history repository (for example one branch per host created
with `--git-branch HOSTNAME`), press `C` or start with `wire gui --git REPO
--compare` to open the **Branch compare** picker. It lists local branches with
their tip commit, date and subject. Type to filter, move with `↑`/`↓`/`PgUp`/
`PgDn`/`Home`/`End`, and press `Enter` or click the first branch to mark it as
the compare base (`b` also sets base directly), then choose a second branch and
press `Enter`/click to open the snapshot diff overlay with added/removed/changed
objects and edges highlighted in green/red/amber. `Esc`/`C` closes the picker.

## Snapshot diff overlay

`D`, `Ctrl+D`, or the **Diff** picker button opens the scrollable snapshot diff
overlay without changing the loaded snapshot graph:

- **Left pane:** diff overview with base/target short commits and subjects,
  coloured node/edge `+`/`-`/`~` totals, per-group deltas, legend and key
  hints.
- **Right pane:** scrollable coloured diff — from/to commits, summary, groups,
  then `NODES ADDED/REMOVED/CHANGED` and `EDGES ADDED/REMOVED/CHANGED`
  sections with green `+`, red `-` and amber `~` entries, node/group/kind
  glyphs, field-level changes (`attr.<key>` included), multiline `from:`/`to:`
  blocks and edge kind changes. A scrollbar appears when content overflows.
- Controls: `↑`/`↓` or `j`/`k` scroll one line; `PgUp`/`PgDn` scroll a page;
  `Home`/`End` jump to top/bottom; mouse wheel scrolls; `h` opens the history
  picker; `Esc`, `q` or `D` closes the overlay and returns to the current
  snapshot; clicking the backdrop closes it too.
- The diff uses the same matching rules as `wire diff`: nodes by ID, changed
  fields `kind/group/label/title/subtitle/status` plus `attr.<key>` (layout
  rank ignored), edges by `(from, to, class, label)` with kind-change
  detection.

![WIRE GUI snapshot diff overlay](screenshots/gui-diff.png)

## Open file descriptors in the inspector

Select a process, or a service/scope/container with linked processes, to show
an **OPEN FILE DESCRIPTORS** section in the inspector. Each clickable row shows
`fd N path` with type, size, mountpoint, filesystem and backing device. Click
a row to select its FD node (`fd:<pid>:<fd>`); the inspector then exposes the
full attributes and the clickable upstream chain to the owning process, mount,
filesystem and storage/hardware device nodes. Generic pseudo-descriptors
(pipes, sockets, anon_inode) are skipped.

## Journal and syslog pager

Select a systemd **service** or **socket** object. The **Journal** and **Syslog**
buttons are always available in the header, and the inspector actions and
right-click menu also show **Journal (J)** / **Syslog (S)** buttons for a
selected service/socket unit. The same uppercase key shortcuts work from the
keyboard:

- **`J`** opens a modal pager with the recent `journalctl --no-pager --unit
  <unit> --lines 500` output.
- **`S`** opens a modal pager with relevant lines from the common syslog files
  (`/var/log/syslog`, `/var/log/messages`, `/var/log/system.log`,
  `/var/log/daemon.log`, `/var/log/auth.log`, `/var/log/user.log`; override via
  `WIRE_SYSLOG_PATH`), matching the unit name/base/ExecStart executable.

The pager overlay scrolls with `↑`/`↓` or `j`/`k`, `PgUp`/`PgDn`, `Home`/`End`,
or the mouse wheel; `J`/`S` switches between journal and syslog for the same
unit, and `Esc`/`q` or clicking the backdrop closes it. Other objects only get
a status hint. The web UI exposes the same modal pager and a protected
`/api/logs?kind=journal|syslog&id=<node>` endpoint.

## Extra command data viewer

Snapshots created with `wire --format git ... --extra-commands FILE_OR_DIR` store
captured command output under `extras/`. Load such a snapshot with
`wire gui --git REPO [--commit REF]`; the header shows a **Data** button.

- Click **Data** or press `x` to open the **Extra command data** overlay. The
  left column lists every captured command with a format badge (TXT/MD/JSON/
  YAML/TOML), the command text, source file/line, exit status or error marker,
  and duration.
- Click a row or use `↑`/`↓` to select an output. The right pane shows the full
  command, metadata (id, source line, exit code, duration, bytes, detected or
  overridden format) and any error/stderr summary.
- The **View** chips `Auto`, `Text`, `Markdown`, `JSON`, `YAML`, `TOML` (or the
  `t` key cycling through them) reinterpret the selected output:
  - **Auto** uses the format stored in `extras/manifest.json` (detected when the
    command ran); `Text` is plain monospace with preserved wrapping.
  - **Markdown** renders headings, paragraphs, bullets/numbered lists, block
    quotes, fenced code blocks, links and emphasis markers as styled text.
  - **JSON** pretty-prints valid JSON with indentation; invalid JSON shows a
    parse error followed by the raw output.
  - **YAML** and **TOML** show monospace output with comments/sections tinted.
- Scroll long output with the mouse wheel, `PgUp`/`PgDn`, `Home`/`End`; a
  scrollbar appears when content overflows. `Esc`/`x`/clicking the backdrop
  closes the overlay.
- Loading another commit via the history picker updates the available extra
  data (or clears it if that commit has no `extras/`); `Reload`/`r` refreshes
  extras from the current commit too.
- Outputs with empty stdout show `(no output)` in the content pane; for failed
  commands the error/exit code is displayed in the metadata, and stderr is used
  as the pane content when stdout is empty (otherwise shown as a stderr line).

![Markdown extra command output rendered in the GUI viewer](screenshots/gui-extras-markdown.png)

![JSON extra command output pretty-printed in the GUI viewer](screenshots/gui-extras-json.png)

## Display backends

### `auto` (default)

If `WAYLAND_DISPLAY` or `WAYLAND_SOCKET` is set, WIRE tries Wayland first. If
that fails and `DISPLAY` is set, it falls back to X11. With neither set it
returns `no display found`.

### Wayland

Implemented directly against the wire protocol (no libwayland, no cgo):

- `wl_display`, `wl_registry`, `wl_callback`, `wl_compositor` (v4–v6, uses
  `preferred_buffer_scale`), `wl_shm`, `wl_shm_pool`, `wl_buffer`;
- `xdg_wm_base`, `xdg_surface`, `xdg_toplevel` (with minimum size 1120×620);
- `wl_seat`, `wl_pointer`, `wl_keyboard`, `wl_output` (scale fallback);
- `wp_cursor_shape_manager_v1` when offered, with a software arrow-cursor
  surface fallback;
- XKB keymap text from `wl_keyboard.keymap` is parsed so non-US layouts and
  virtual keyboards work;
- HiDPI buffers use the compositor buffer scale.

Wayland pointer axis is normalised so **wheel up = positive / scroll up** and
**wheel down = negative / scroll down**; plain wheel pans the canvas pane
vertically, `Ctrl`+wheel zooms at the pointer, and `Shift`+wheel/horizontal axis
pans horizontally.

### X11

Implemented with pure-Go `xgb` over the X protocol:

- selects a 24-bit TrueColor visual (32 bpp), creates the window, atoms,
  `WM_DELETE_WINDOW`, `WM_CLASS=wire`, `_NET_WM_PID`, `_NET_WM_NAME`;
- uploads frames via strip-wise `PutImage` to stay under the core request size
  limit without BIG-REQUESTS;
- uses the X cursor font for default/pointer/text cursors when available;
- translates keycodes/keysyms, including shifted and non-US keys;
- coalesces queued events before rendering.

Use `--backend x11` to force X11, including under Xwayland.

## Snapshot and debug mode

`wire gui --snapshot FILE` collects the graph, renders one frame and exits
without opening a window. Useful for documentation, visual regression checks and
working over SSH.

Snapshot-only environment variables (ignored in normal GUI runs):

| Variable | Values | Effect |
|---|---|---|
| `WIRE_SNAPSHOT_GROUPS` | `all` or `hw,boot,services,processes,virt,storage,net,tty,fs,audio,modules,aliases` (`svc`, `procs`/`pids`, `vms`/`containers`, `units` accepted) | Override enabled group chips |
| `WIRE_SNAPSHOT_SELECT` | node ID | Select an object; enables its group if needed |
| `WIRE_SNAPSHOT_FLOW` | `all`, `data`, `info` | Flow lens |
| `WIRE_SNAPSHOT_ISOLATION` | `off`, `related`, `direct`, `deps`, `only` (or `0`–`4`) | Move the Isolation slider to that stop |
| `WIRE_SNAPSHOT_ISOLATE` | `1` | Legacy alias for `WIRE_SNAPSHOT_ISOLATION=direct` |
| `WIRE_SNAPSHOT_LINKED` | `1` | Turn Linked on; independent of isolation, may be combined with either isolation variable |
| `WIRE_SNAPSHOT_SPACING` | float | Clamped to `0.40`–`2.50` |
| `WIRE_SNAPSHOT_OVERLAY` | `help`, `upstream`, `downstream`, `systems`, `history`, `extras`, `diff` | Open help, a neighbour chooser, the subsystem tree, the Git commit picker (`history`; combine with `--git`), the extra command data viewer (`extras`/`data`/`commands`) or the snapshot diff overlay (`diff`; combine with `--git`) |
| `WIRE_SNAPSHOT_DIFF_FROM`, `WIRE_SNAPSHOT_DIFF_TO` | commits/refs | With `WIRE_SNAPSHOT_OVERLAY=diff`, compare these revisions (defaults `HEAD~1` and `HEAD`) |
| `WIRE_SNAPSHOT_EXTRA_INDEX` | zero-based index | Select that captured command output (with `WIRE_SNAPSHOT_OVERLAY=extras`) |
| `WIRE_SNAPSHOT_EXTRA_FORMAT` | `text`, `markdown`, `json`, `yaml`, `toml` | Override the viewer format (with `WIRE_SNAPSHOT_OVERLAY=extras`) |
| `WIRE_SNAPSHOT_SUBSYSTEM` | `/sys`-style path or ID (e.g. `/sys/class/sound`, `sys/bus/pci`) | Apply a subsystem zoom |
| `WIRE_SNAPSHOT_SEARCH` | Query text | Fill/focus the search field and open the multi-match dropdown |
| `WIRE_SNAPSHOT_SEARCH_INDEX` | Zero-based row index | Highlight that row in the search dropdown (with `WIRE_SNAPSHOT_SEARCH`) |
| `WIRE_SNAPSHOT_CONTEXT` | node ID | Open the right-click action menu for that object |
| `WIRE_SNAPSHOT_HOVER` | `x,y` in logical pixels | Move the pointer there to show the tooltip under that point (applied last) |
| `WIRE_SNAPSHOT_SCALE` | `2` | Render at 2× scale |

Order of application: groups/flow/spacing → select → isolation → linked →
overlay → subsystem zoom → search → context menu → hover. (The
`--flip-module-chain` CLI flag sets the graph priority before the window
opens.) If both `WIRE_SNAPSHOT_ISOLATE` and `WIRE_SNAPSHOT_ISOLATION` are set,
the explicit `ISOLATION` value is applied last and wins. Linked while isolated
is additive: `WIRE_SNAPSHOT_ISOLATION=direct WIRE_SNAPSHOT_LINKED=1` produces
the full-closure isolated view.

```sh
# Overview
wire gui --snapshot docs/screenshots/gui-overview.png --width 1440 --height 900

# Linked selector with only Storage on
WIRE_SNAPSHOT_GROUPS=storage WIRE_SNAPSHOT_SELECT=blk:sda WIRE_SNAPSHOT_LINKED=1 \
  wire gui --snapshot docs/screenshots/gui-linked.png --width 1440 --height 900

# Direct isolation
WIRE_SNAPSHOT_GROUPS=storage WIRE_SNAPSHOT_SELECT=blk:dm-3 WIRE_SNAPSHOT_ISOLATION=direct \
  wire gui --snapshot docs/screenshots/gui-isolate.png --width 1440 --height 900

# Dependencies isolation (e.g. /boot mount; use the actual mount ID)
WIRE_SNAPSHOT_SELECT=mnt:65 WIRE_SNAPSHOT_ISOLATION=deps \
  wire gui --snapshot docs/screenshots/gui-isolate-deps.png --width 1440 --height 900

# Linked + Direct isolation (additive closure)
WIRE_SNAPSHOT_SELECT=pci:0000:00:1f.3 WIRE_SNAPSHOT_ISOLATION=direct WIRE_SNAPSHOT_LINKED=1 \
  wire gui --snapshot docs/screenshots/gui-isolate-linked.png --width 1440 --height 900

# Boot & BIOS view
WIRE_SNAPSHOT_GROUPS=boot WIRE_SNAPSHOT_SELECT=boot:mode \
  wire gui --snapshot docs/screenshots/gui-boot.png --width 1440 --height 900

# Tooltip (hover a BIOS card)
WIRE_SNAPSHOT_GROUPS=boot WIRE_SNAPSHOT_SELECT=bios:0 WIRE_SNAPSHOT_HOVER=480,487 \
  wire gui --snapshot docs/screenshots/gui-tooltip.png --width 1440 --height 900

# Subsystem zoom tree overlay
WIRE_SNAPSHOT_OVERLAY=systems wire gui --snapshot docs/screenshots/gui-subsystem-tree.png --width 1440 --height 900

# Zoomed into /sys/class/sound
WIRE_SNAPSHOT_SUBSYSTEM=/sys/class/sound wire gui --snapshot docs/screenshots/gui-subsystem.png --width 1440 --height 900

# Default driver priority: PCI -> snd_hda_intel -> ALSA card
WIRE_SNAPSHOT_GROUPS=hardware,audio,modules,storage WIRE_SNAPSHOT_SELECT=alsa:card1 WIRE_SNAPSHOT_ISOLATION=related \
  wire gui --snapshot docs/screenshots/gui-module-chain.png --width 1440 --height 900

# Search results dropdown (query "nvme" matches several objects)
WIRE_SNAPSHOT_SEARCH=nvme wire gui --snapshot docs/screenshots/gui-search.png --width 1440 --height 900

# Services + Processes isolated on ssh.service (service -> process edge)
WIRE_SNAPSHOT_GROUPS=services,processes WIRE_SNAPSHOT_SELECT=unit:ssh.service WIRE_SNAPSHOT_ISOLATION=direct \
  wire gui --snapshot docs/screenshots/gui-processes.png --width 1440 --height 900

# Git commit picker (create a history repo with at least two snapshots first)
wire --format git --git-dir /tmp/wire-history-demo
sleep 1 && wire --format git --git-dir /tmp/wire-history-demo
WIRE_SNAPSHOT_OVERLAY=history wire gui --git /tmp/wire-history-demo \
  --snapshot docs/screenshots/gui-history.png --width 1440 --height 900

# Snapshot diff overlay (two commits in the history repo)
WIRE_SNAPSHOT_OVERLAY=diff WIRE_SNAPSHOT_DIFF_FROM=HEAD~1 WIRE_SNAPSHOT_DIFF_TO=HEAD \
  wire gui --git /tmp/wire-history-demo --snapshot docs/screenshots/gui-diff.png --width 1440 --height 900

# Extra command data viewer (history repo with captures from --extra-commands)
WIRE_SNAPSHOT_OVERLAY=extras WIRE_SNAPSHOT_EXTRA_INDEX=1 wire gui --git /tmp/wire-extras-demo \
  --snapshot docs/screenshots/gui-extras-markdown.png --width 1440 --height 900
WIRE_SNAPSHOT_OVERLAY=extras WIRE_SNAPSHOT_EXTRA_INDEX=0 wire gui --git /tmp/wire-extras-demo \
  --snapshot docs/screenshots/gui-extras-json.png --width 1440 --height 900

# Help overlay
WIRE_SNAPSHOT_OVERLAY=help wire gui --snapshot docs/screenshots/gui-help.png
```

Set `WIRE_DEBUG=1` to log backend setup and failures to stderr with a
`[wire gui]` prefix.

![WIRE GUI help overlay](screenshots/gui-help.png)

## GUI troubleshooting

| Symptom | What to try |
|---|---|
| `no display found` | Set `WAYLAND_DISPLAY`/`XDG_RUNTIME_DIR` or `DISPLAY`; under Xwayland use `--backend x11` |
| Wayland connect fails | Check `XDG_RUNTIME_DIR` and socket permissions; inspect `WIRE_DEBUG=1` output; try `--backend x11` |
| Wayland window fails after connect | Compositor must expose `wl_compositor` ≥ v4, `wl_shm` and `xdg_wm_base`; older compositors may need X11 |
| Window smaller than requested | Requested size is clamped to minimum 1120 px width and available screen area |
| Search field missing | Window is narrow; press `/` to search |
| Text or UI looks small/large | HiDPI scale comes from the compositor on Wayland; on X11 WIRE uses a 1× logical pixel frame |
| Chars render as boxes | Unusual glyphs (some device icons) may be absent from the embedded DejaVu fonts; labels and attributes remain readable |
| `wire gui --snapshot` hangs or opens no window | It should exit after printing `wrote GUI snapshot …`; check the path is writable and `WIRE_DEBUG=1` output |
| Export wrote where? | `./wire-export/` relative to the directory you launched `wire` from |

See [Internals → GUI](internals.md#gui-architecture) for implementation details
and [Development → Screenshots](development.md#documentation-screenshots) for
regenerating the images.
