# WIRE TUI guide

`wire tui` is the terminal front-end, built with Bubble Tea and Lip Gloss. It
uses the same collected graph, flow lenses and focus modes as the GUI, without
needing a display server — useful locally, in tmux, or over SSH.

```sh
wire tui
wire tui --no-aliases
wire tui --root /mnt/target --no-commands --timeout 3
wire tui --no-settings
wire tui --git /srv/wire-history                 # opens the searchable commit picker
wire tui --git /srv/wire-history --commit HEAD~1 # starts on that commit
```

Flags: `--no-aliases`, `--root DIR`, `--no-commands`, `--flip-module-chain`,
`--timeout SECONDS`, `--no-settings`, `--git DIR`, `--commit REF`.
`--flip-module-chain` starts with reversed module-provides
edges (default hardware → driver → logical; flipped logical → driver →
hardware), and `m` flips the live graph in either direction. The alternate
screen is used; `q` or `Ctrl+C` exits and restores the terminal.

The TUI needs at least **70×16** terminal cells. Below that it displays a resize
message instead of the UI.

![WIRE TUI](screenshots/tui.png)

## Contents

- [Layout](#layout)
- [Mouse support](#mouse-support)
- [Views (tabs)](#views-tabs)
- [Key reference](#key-reference)
- [Navigation and chooser](#navigation-and-chooser)
- [Search and filtering](#search-and-filtering)
- [Linked and isolation](#linked-and-isolation)
- [Subsystem zoom and driver priority](#subsystem-zoom-and-driver-priority)
- [Flow lenses and trail](#flow-lenses-and-trail)
- [Export and refresh](#export-and-refresh)
- [Git snapshot history](#git-snapshot-history)
- [Extra command data viewer](#extra-command-data-viewer)
- [Journal and syslog pager](#journal-and-syslog-pager)
- [Diff viewer](#diff-viewer)
- [Persistent settings](#persistent-settings)
- [Differences from the GUI](#differences-from-the-gui)

## Layout

- **Header line 1** — `WIRE TUI`, hostname, kernel, object/flow counts,
  root/non-root and collection time.
- **Header line 2** — view tabs with object counts:
  `1 All`, `2 Storage`, `3 Net`, `4 TTY`, `5 Filesystems`, `6 Audio`,
  `7 HW`, `8 Modules`, `9 Aliases`, `0 Boot`, plus unnumbered `Services`,
  `Procs`, `Virt`, `Sockets`, `FDs` and `Packages` tabs reached with `Tab`/`Shift+Tab` or the `v` view menu.
- **Context line** — active flow lens (`flow: all|data|info`), alias visibility
  (`aliases: on|off`), driver priority (`HW→MOD` or amber `MOD→HW`), active
  subsystem zoom (`sys: /sys/...`), and mode indicator (`isolate: <stop> · N
  objects`, `linked: N relevant`, `isolate+linked: <stop> · N relevant`). During
  search it shows the query and match count; during a chooser or the subsystem
  tree it shows the relevant key hint.
- **Left pane** — the object list, sorted by group, then kind order, then label
  and ID. The title shows the active view/count, or the focus mode, selected
  label and count. The selected row is highlighted with `▸`.
- **Right pane** — normally the inspector for the selected object: kind glyph,
  label, status badge, kind/group/ID, title/subtitle, and wrapped attributes
  with upstream/downstream flow lists. It scrolls with `Shift+↑`/`Shift+↓`,
  `Ctrl+↑`/`Ctrl+↓` or `Ctrl+PgUp`/`Ctrl+PgDn` and shows a scroll position line.
  Attribute values that reference another object (for example `Parent PID` →
  process, `Systemd unit` → unit, device/path/mount/module references) are
  underlined/linked; click them to jump to that object. Upstream/downstream
  rows and the OPEN FILE DESCRIPTORS rows in the detail pane are clickable too.
  In help, chooser or subsystem-tree (`sys`) mode it shows that overlay instead.
- **Footer** — a line of key hints and a second line with the current status
  message, or the selected object's **trail** when there is no status.

The initial selection is the `/` mount when present, otherwise the first
visible object. The initial view is **All** with aliases shown unless
`--no-aliases` was passed. If no saved `tui.json` preferences exist (including
after `--reset-settings` without `--no-settings`), the TUI opens a dedicated
**first-use help** page highlighting the `v` view selector, `F`/right-click
filters, J/S logs, views and other shortcuts; closing it returns to the normal
view and `?` reopens the regular full help.

Large views apply the same **dynamic node budget** as the GUI: the left list
shows a fair 120-object slice by default (selected object, search matches and
direct neighbours first), with the title showing `limit 120/total (n more)`.
Press `n` to expand by 120 objects, or `N` to toggle between showing every object
and the automatic limit. Jumping to a hidden object (search, upstream/downstream
walk, reference click) pulls it into the visible list automatically.

## Mouse support

Mouse reporting is enabled (click + wheel + drag-motion tracking, no hover
noise). TUI mouse actions mirror the keyboard:

| Area / mode | Mouse action |
|---|---|
| Header tab bar | Click a tab to switch views (same guards as digit keys while Linked/isolation/subsystem zoom is active) |
| Object list | Click a visible row to select that object; wheel moves the selection by 3 rows |
| Detail pane | Wheel scrolls the detail/inspector by 3 lines (same range status as keyboard paging) |
| Chooser | Click a row to jump to that neighbour; wheel moves the highlight |
| View menu (`v`) | Click a row to switch views; wheel moves the highlight |
| Subsystem tree (`s`) | Click a row label to zoom to that branch; click the `▸`/`▾` twisty to expand/collapse; wheel moves the tree cursor by 3 rows |
| Extra data (`x`) | Click a command row in the left pane to view it; wheel scrolls content over the right pane (or moves selection over the left pane) |
| Diff (`D` / diff view) | Wheel scrolls the diff content (right pane or window) |
| Help (`?`) | Any click closes the help overlay |

Clicking an object row while in search mode leaves search input mode but keeps
the active query filter. Clicks in the linked/isolation/chooser/subsystem modes
re-centre their scope around the chosen object just like keyboard navigation.
Terminals must forward mouse events (Bubble Tea enables xterm mouse reporting;
most modern terminals including tmux do).

## Views (tabs)

| Key | View | Contents |
|---|---|---|
| `1` | All | Every group |
| `2` | Storage | Disks, partitions, LVM, DM, MD, loop, zram |
| `3` | Net | Interfaces, addresses, routes, veth peers, namespaces |
| `4` | TTY | Serial ports, consoles, PTYs |
| `5` | Filesystems | Filesystems, mounts, swaps |
| `6` | Audio | ALSA, PipeWire, PulseAudio, JACK, Bluetooth audio |
| `7` | HW | PCI, USB, platform, class devices, char devices |
| `8` | Modules | Loaded kernel modules |
| `9` | Aliases | Standalone naming index of every alias (automatically enables alias visibility) |
| `0` | Boot | BIOS/system/baseboard/chassis, UEFI/Legacy mode, EFI entries, bootloaders/menu entries, kernels |
| — (Tab) | Services | systemd units: services, sockets, timers, targets, mount units, … with service → process links |
| — (Tab) | Procs | Running processes: PID parent → child tree, command/user/state, service links |
| — (Tab) | Virt | libvirt VMs and Docker/Podman/Incus/LXD/LXC containers with state, image/OS, resources, disks/interfaces, IPs and host process/storage/network links |
| — (Tab) | Sockets | TCP/UDP/raw/UNIX/netlink/packet sockets with state, local/remote endpoints, user, owner processes and systemd `.socket` unit links |
| — (Tab) | FDs | Open file descriptors from `/proc/<pid>/fd` with fd, path, type/size, mountpoint/filesystem/device and process links |
| — (Tab) | Packages | Installed OS packages from dpkg/opkg/apk/pacman/rpm with manager, version, arch, size, description, maintainer/source/license and install date |

`Tab` and `Shift+Tab` cycle through the views in the same order. Selecting the
Aliases view turns alias visibility on; toggling aliases off while on that tab
returns to the All view. **Services**, **Procs**, **Virt**, **Sockets**,
**FDs** and **Packages** have no digit key (`1`–`9`, `0` stay assigned to the
original ten views); use `Tab`/`Shift+Tab`, the `v` view menu, or click their
tabs. Tab order after Boot is Services, Procs, Virt, Sockets, FDs, then Packages.

The twelve tabs are convenient for the most common groups, but there are enough
of them that a single jump menu is easier. Press `v` to open the **view menu**
in the right pane: it lists every view with its digit key (when assigned) and
object count, marks the active view with `●`, and supports `↑`/`↓` (or `j`/`k`),
`Home`/`End`, `PgUp`/`PgDn`, and `Enter` to switch views. Digits `1`–`9`, `0`
still jump directly from inside the menu, and `Esc`, `q` or `v` closes it
without changing the current view. The menu obeys the same Linked, Isolate and
subsystem-zoom guards as the tabs and digit keys, and the mouse can click a
row or wheel through the list.

On non-Aliases views, an alias is listed only when its target is visible under
the active tab (following alias chains to a visible target). For example, on
the Storage view the aliases of visible disks/partitions appear, but aliases of
hidden hardware/char controllers do not. The **Aliases** tab itself is the
standalone naming index and shows every alias without requiring its target
group. Isolation and Linked scopes are unaffected (their closure decides what
is listed).

The **Boot** view shows DMI nodes with an amber `● limited` status when
`dmidecode` could not read the SMBIOS tables; the detail pane lists the
`Access` and `Notice` attributes telling you to run with sudo/root for full
BIOS/system/board/chassis details.

While **Linked** or **Isolate** is active, view tabs, digits, alias toggle and
search are bypassed and reserved: pressing them shows a status hint instead
(`Linked/Isolate is on — press l or i to exit before …`). The previous view and
alias setting remain intact to apply again when the focus mode ends. (Turning
Linked on clears an active search query; Isolate leaves the query untouched.)
While a **subsystem zoom** is active, view tabs and the alias toggle are
similarly suspended (digits/`a` show a hint); search still narrows the objects
inside the selected subsystem.

## Key reference

| Key | Action |
|---|---|
| `↑`/`↓`, `j`/`k` | Move selection in the list |
| `Home` / `End` | First / last object |
| `PgUp` / `PgDn` | Page the **object list** up / down (moves selection by one visible page) |
| `Shift+↑` / `Shift+↓`, `Ctrl+↑` / `Ctrl+↓`, `Ctrl+PgUp` / `Ctrl+PgDn` | Scroll the detail/inspector pane by half a page |
| `u` / `d` | Walk upstream / downstream (chooser if several, direct jump if one) |
| `Enter` | In chooser: choose highlighted neighbour; in search: accept filter and select first match; in the subsystem tree: zoom to the highlighted branch; in the view menu: switch to the highlighted view |
| `Esc` | Close help/chooser/subsystem tree; clear search; otherwise exit isolation, then subsystem zoom, then Linked |
| `m` | Flip **driver priority** live: hardware → module → logical ↔ logical → module → hardware (re-ranks the graph) |
| `s` | Open the `/sys`-modeled **subsystem zoom tree** (same tree as the GUI) |
| `h` | Open the searchable **Git commit picker** when started with `--git` |
| `D` | Open the commit picker to **diff** the current snapshot against another commit |
| `x` | Open the **extra command data** viewer when the snapshot has `--extra-commands` output |
| `J` | For a selected systemd **service or socket**, open its recent `journalctl --unit <unit>` output in a scrollable pager |
| `S` | For a selected systemd **service or socket**, scan syslog files for relevant lines (unit/base/ExecStart terms) in a scrollable pager |
| `Backspace` | Back in walk history |
| `Tab` / `Shift+Tab` | Cycle views |
| `v` | Open the **view menu** to jump to any view/system (`↑↓/j/k`, `Home`/`End`, `PgUp`/`PgDn`, `Enter` switches; `Esc`/`q`/`v` closes) |
| `1` … `9`, `0` | Jump to view (`0` = Boot & BIOS; see table above); also works inside the view menu |
| `v` | View menu; includes appended **Virt** (VMs & Containers), **Sockets**, **FDs** and **Packages** views |
| `C` | Branch compare: pick two branches (type to filter, `↑↓`/PgUp/PgDn, `Enter` selects base then compares, `b` sets base, `Esc`/`C` closes) |
| `/` | Enter search/filter mode |
| `Ctrl+U` | In search: clear the query; `Ctrl+C` always quits |
| `f` | Cycle flow lens All → Data → Info |
| `i` | Toggle **isolation** Off ↔ the last stop (default **Direct**); combines with `l` |
| `I` | Cycle the isolation stop: Related → Direct → Dependencies → Only selected → Related |
| `l` | Toggle **Linked** selector (combines with isolation) |
| `a` | Show/hide aliases (naming group) |
| `r` | Rescan the system in place |
| `e` | Export full graph (text/JSON/DOT/Mermaid) to `./wire-export/` |
| `E` / `Shift+E` | Export the currently visible list's subset as `wire-view.*` |
| `F` | Open the filter editor (toggle `w`, remove `d`/Del, clear all `c`; `Esc`/q/F closes) |
| right-click | Right-click a detail attribute or object-list row to whitelist/blacklist its field = value |
| `?` | Help overlay (scroll with `↑↓`/`j`/`k`/`PgUp`/`PgDn`/`Home`/`End`; any other key closes) |
| `q` | Quit |

## Navigation and chooser

- `↑`/`↓` (or `j`/`k`) move one object; `PgUp`/`PgDn` move by a full visible
  page of the object list and keep the selection on the new page (`Home`/`End`
  jump to the first/last object). When the list is already at the first/last
  object the status line says so.
- The detail/inspector pane scrolls independently with `Shift+↑`/`Shift+↓`,
  `Ctrl+↑`/`Ctrl+↓` or `Ctrl+PgUp`/`Ctrl+PgDn`. Its last row shows the visible
  line range and a reminder (`── Shift+↑↓ / Ctrl+PgUp/Dn ── 1–34 / 37`). If the
  detail fits on one page the status line says there is nothing to scroll;
  at the top/bottom it reports `Top of detail pane` / `End of detail pane`.
  Detail scrolling also works while in search mode.
- `u` opens the **upstream** chooser from the selected object in the active flow
  lens; `d` opens the **downstream** chooser.
- If there are no neighbours, the status line explains that and suggests trying
  another flow lens. If there is exactly one, WIRE jumps directly to it.
- With several neighbours, the right pane becomes a chooser:
  - `↑`/`↓` or `k`/`j` move the highlight;
  - `PgUp`/`PgDn` move five rows at a time;
  - `Home`/`End` jump to the ends;
  - `Enter` moves to the highlighted neighbour;
  - `Esc` or `q` cancels.
- Each chooser row shows the neighbour's kind glyph, `[data]`/`[info]` class,
  label and the edge label/kind it is reached through.
- Moving pushes the previous selection onto a 30-entry history; `Backspace`
  walks back. The status line confirms movements.
- When Linked or Isolate is active, moving the list selection or jumping
  re-centres the closure or isolated set on the new object.

## Search and filtering

- Press `/` to enter search mode. Typing filters the list live against IDs,
  labels, titles, kinds, groups, statuses and all attribute values (UUIDs,
  device paths, IPs, mountpoints, routes, module names, …).
- The context line shows the query, a cursor and `(N matches)`; the list title
  shows the filter and count.
- `↑`/`↓`, `Home`/`End`, `PgUp`/`PgDn` move the list selection through the
  filtered results while the query stays editable. `Enter` keeps the filter
  active, selects the highlighted match and leaves search mode. `Backspace`
  deletes characters. `Esc` leaves search and clears the query. `Ctrl+U` clears
  the query while staying in search mode.
- With a filter active, normal-mode `Esc` clears it first.
- Search is bypassed while Linked or Isolate is active; exit those modes to use
  it again. With a subsystem zoom active, search filters only objects inside
  that branch (selecting a branch clears an older query).

## Linked and isolation

The TUI exposes the same four isolation stops as the GUI, plus Off, and they
combine with Linked additively.

![WIRE TUI isolation at the Dependencies stop on the root mount](screenshots/tui-isolation.png)

| Isolation stop | TUI list (Linked off) |
|---|---|
| **Off** | Current tab, alias setting and search filter |
| **Related** | Selected object plus its full relevant closure in the active flow lens |
| **Direct** (default) | Selected object plus its direct upstream/downstream neighbours in the active flow lens |
| **Dependencies** | Selected object plus its backing **data-only** dependency chain: filesystem, devices, buses and driver modules; parent-mount/namespace containment and aliases are skipped. Module-provides links follow logical → driver → hardware in both HW→MOD and MOD→HW priority, so modules/hardware stay visible after `m`. The active flow lens is ignored. |
| **Only selected** | Selected object only |

| Linked | Isolation | TUI list |
|---|---|---|
| off | off | Current tab, alias setting and search filter |
| on | off | Selected object plus its full relevant closure (focused list; filters bypassed) |
| off | on | Selected stop's scope only (filters bypassed) |
| on | on | Full relevant closure unioned into the stop (filters bypassed) |

Details:

- **Isolation keys:** `i` toggles isolation Off ↔ the last non-off stop (default
  **Direct**). `I` (Shift+i) cycles through the stops Related → Direct →
  Dependencies → Only selected → Related; from Off it enters at the last stop.
  Every stop ignores view tabs, alias visibility and search; their state is
  preserved for when isolation ends. The context line shows
  `isolate: <stop> · N objects` (or `isolate+linked: <stop> · N relevant`) and
  the list title shows the stop and count.
- **Linked (`l`)** clears any active search and shows exactly the closure: every
  object reachable by repeatedly following outgoing edges downstream, every object
  reachable by repeatedly following incoming edges upstream, plus the selected
  object, all in the active flow lens. The header shows `linked: N relevant` and
  the title `Linked selector · <label> · N relevant shown`.
- **Linked + isolation** is additive: Linked unions the full relevant closure
  into the active stop, so the list shows the closure while the stop stays
  selected. Turning Linked off narrows back to the selected stop; turning
  isolation off while Linked is on keeps the closure list.
- Turning Linked off without isolation adjusts the view if necessary so the
  selected object remains visible under the restored filters (for example it
  switches to All if the object is outside the current group tab).
- `Esc` exits search first, then isolation, then subsystem zoom (if active), then
  Linked. With isolation + Linked on, one `Esc` turns isolation off and keeps
  Linked; another turns Linked off.
- Changing the flow lens (`f`) recomputes Related/Direct and the Linked closure
  immediately; Dependencies always uses backing data edges.
- While a subsystem zoom is active, Linked and isolation scopes are intersected
  with the selected subsystem branch (so only relevant objects inside that
  branch are listed).

## Subsystem zoom and driver priority

The TUI exposes the same `/sys`-modeled subsystem zoom tree and live driver
priority toggle as the GUI, using the same tree/counts/predicates from
`internal/subsystem`.

### Subsystem zoom (`s`)

Press `s` to replace the right pane with the **Subsystem zoom** tree:

![WIRE TUI subsystem zoom tree with /sys/class/sound active](screenshots/tui-subsystem.png)

- **All systems** — clear the zoom and show the whole map.
- **`/sys`** — `bus` (`pci`, `usb`, `platform`), `class` (`net`, `tty`,
  `sound`, `drm`, `input`, `hidraw`, `leds`, `hwmon`, `power_supply`,
  `thermal`, `rtc`, `tpm`, `watchdog`, `bluetooth`, `rfkill`, `gpio`,
  `i2c-dev`, `typec`, `other`), `block` (`disks`, `partitions`,
  `device-mapper`, `LVM`, `MD RAID`, `loop / zram`), `fs` (`filesystems`,
  `mounts`, `swaps`), `firmware` (`dmi`, `efi`, `boot`), `module`.
- **`/dev`** — `char`, `aliases`.
- **`virt`** — `vms` (libvirt/Incus virtual machines) and `containers` (Docker,
  Podman, Incus/LXD/LXC containers).

Each row shows the `/sys` path and object count; `●` marks the active branch.
Top-level branches start expanded. While the tree is open:

| Key | Action |
|---|---|
| `↑`/`↓`, `j`/`k` | Move the tree cursor |
| `PgUp`/`PgDn` | Move five rows |
| `Home`/`End` | First / last row |
| `→` / `l` | Expand a closed branch; on an expanded branch move to its first child |
| `←` / `h` | Collapse an expanded branch; otherwise move to its parent |
| `Enter` | Zoom to the highlighted branch and close the tree |
| `Esc` / `q` / `s` | Close the tree without changing the zoom |

Choosing a branch applies the subsystem zoom:

- The object list shows **only** objects in that branch, with the title
  `Subsystem · /sys/... · N shown`. The current tab and alias toggle are
  suspended (their state is preserved for when the zoom ends).
- The current selection is kept if it lies in the branch; otherwise WIRE
  selects the first matching object (preferring storage, filesystem, network,
  TTY, audio, hardware, boot, VMs/containers, modules, processes, aliases).
- The context line shows `sys: /sys/...`; the footer/status reports the path
  and count. `s` reopens the tree with the active branch highlighted.
- **Linked** and **Isolate** intersect their closure/direct scope with the
  subsystem branch.
- `Esc` on the normal screen clears the zoom; so does choosing **All systems**
  in the tree. Clearing restores the previous tab/alias state when necessary
  so the selected object remains visible.
- `r` refresh keeps the zoom (subsystem IDs are stable paths). If the branch no
  longer exists after refresh, the zoom is cleared automatically.

### Driver priority (`m`)

The TUI context line shows the current module direction:

- **HW→MOD** (default): physical hardware → driver module → logical node, e.g.
  PCI → `snd_hda_intel` → ALSA card.
- **MOD→HW** (amber): module-provides edges are flipped to logical → driver →
  hardware, e.g. ALSA → `snd_hda_intel` → PCI.

Press `m` to reverse the live graph in place (`ReverseEdges("module-provides")`,
`Finalize`, `AssignRanks`), rebuilding the list with the same selection.
`r` refresh and `e` export use the current orientation. `--flip-module-chain`
starts the TUI in the flipped state; `m` then toggles back.

## Flow lenses and trail

| Lens | Edges followed |
|---|---|
| `all` | data + info (default) |
| `data` | data/logical edges only |
| `info` | alias/info edges only |

`f` cycles All → Data → Info. The lens affects `u`/`d` neighbour lists, the
status/trail, the detail-pane flow lists, and Linked/Isolate scope. The detail
pane labels upstream as “backing · parents · names that refer to this object”
and downstream as “consumers · targets of aliases”.

The footer's second line shows a **trail** when no status message is active:
the longest logical data path from a root to the selected object, using `›`
separators (for example
`trail: 0000:00:0d.0 › usb2 › 2-2 › sda › sda3 › vDARJP-7… › … › /`). It is a
quick way to read the storage/backing chain without leaving the list.

## Export and refresh

- `e` writes four full-graph files to `./wire-export/` relative to the
  directory you started WIRE in:
  - `wire.txt` — text report, uncoloured, width 110; respects the current
    `aliases: on/off` setting;
  - `wire.json`, `wire.dot`, `wire.mmd` — full graph (always include aliases
    regardless of `aliases: on/off`).
- `E` / `Shift+E` exports the currently visible list instead (view tab, filter,
  Linked, isolation stop, subsystem zoom and search applied) as
  `wire-view.txt`, `wire-view.json`, `wire-view.dot`, `wire-view.mmd`. Only
  objects in `m.visible` and edges with both endpoints visible are included.
- `r` re-collects the graph in place. Selection is preserved if the node still
  exists; Linked, isolation stop, subsystem zoom, flow lens and driver priority
  remain active and are recomputed. The status line reports the refresh time and
  counts.

## Git snapshot history

Start the TUI with `--git REPO` to explore historical snapshots instead of
scanning the live system:

```sh
wire tui --git /srv/wire-history                 # opens the commit picker
wire tui --git /srv/wire-history --commit HEAD~1 # starts on that commit
```

- When `--commit` is omitted, the newest commit (HEAD) is loaded and the right
  pane shows the **Snapshot history — git commit picker**. It lists all commits
  reachable from HEAD, newest first, with a short hash, local date/time and
  subject; the current snapshot is marked `●`.
- Type to filter by hash, short hash, timestamp, author, email or subject. The
  filter line shows the live query and cursor; the header/count line shows
  `matches/total` commits. `Backspace` deletes a character and `Ctrl+U` clears
  the filter.
- `↑`/`↓`, `PgUp`/`PgDn`, `Home`/`End`, or mouse wheel move the highlight;
  `Enter` or clicking a row loads that snapshot; `Esc` closes the picker without
  changing the displayed graph.
- Loading a commit rebuilds the list/graph and resets selection, search query,
  Linked, isolation, subsystem zoom, module flip and walk history. The active
  view tab, alias visibility, flow lens and terminal settings are kept. The
  status line reports `Loaded snapshot <short> — <subject> (N objects, M flows)`.
- Press `h` in normal mode to reopen the commit picker; `Esc` there closes it.
  In git mode `r`/refresh re-reads the current commit and refreshes the commit
  list instead of collecting live data.
- In the picker, `Ctrl+B` marks the highlighted commit as the diff base (shown
  with a `◆` marker and `base <short>` in the header) and `Ctrl+D` opens the
  diff between that base (or the current snapshot if no base was changed) and
  the highlighted commit. `D` in normal mode opens the picker in diff-pick mode
  where Enter compares the highlighted commit against the current snapshot.
- With an explicit `--commit REF`, the picker does not open at startup; the
  named commit loads directly and `h` still opens the picker.
- The context line shows `snapshot <short>` while exploring git history, and
  the footer shows history-mode key hints.

## Extra command data viewer

When the loaded snapshot contains output captured by `--extra-commands`, the
left pane on `x` becomes the **Extra command data** list and the right pane
shows the selected output.

- Left list: format badge (`[JSON]`, `[MD]`, `[YAML]`, `[TOML]`, `[TXT]`),
  error marker `!` for non-zero exit/error, command id and command text. The
  current selection is highlighted; `↑`/`↓` or mouse click/wheel selects an
  output.
- Right pane: full command, id/source/line/exit/duration/bytes metadata,
  detected or overridden format, optional error/stderr summary, a `View:`
  selector line and the rendered content.
- Format rendering mirrors the GUI: plain text (wrapped monospace with
  preserved indentation), rendered Markdown (headings, bullets, quotes, fenced
  code, links/inline markers), pretty-printed JSON (parse error plus raw text
  on invalid JSON), tinted YAML/TOML comments and sections.
- Keys: `t` cycles Auto → Text → Markdown → JSON → YAML → TOML for the selected
  output; `PgUp`/`PgDn`, `Home`/`End`, or mouse wheel over the right pane
  scroll long content; `Esc`, `q` or `x` closes the viewer.
- Loading another commit from the history picker or reloading (`r`) refreshes
  the available extras (or clears them and refuses to open the viewer when the
  new commit has none).

## Open file descriptors in the detail pane

For a selected process, or a service/scope/container that owns processes, the
right detail pane adds an **OPEN FILE DESCRIPTORS** section listing each
meaningful FD (`fd N /path`, type, size, mountpoint/filesystem/device). Click
an FD row with the mouse to select its `fd:<pid>:<n>` node; the detail pane
shows its full attributes and clickable upstream chain (owner process,
mountpoint, filesystem, backing block device/hardware). FDs from `pipe:[...]`,
`socket:[...]`, `anon_inode` and similar pseudo files are skipped (sockets have
their own Sockets view). The FDs view/tab lists all collected FD nodes.

## Field filters (whitelist / blacklist)

Right-click an attribute line in the detail pane to open a filter menu with
**Whitelist** (show only objects where that field equals the clicked value) or
**Blacklist** (hide objects where the field equals that value), plus **Filter
editor** and **Clear all filters**. Right-click an object-list row to choose
any field of that node (kind, group, status, label, id or any attribute) and
then whitelist/blacklist its value. Attributes are stored as `attr:<key>`;
whitelist requires the field to exist and match case-insensitively, while
blacklist excludes matching nodes but keeps nodes without the field. Filters
compose with linked/isolation scopes and are shown in the context line
(`filters: N`). The editor (`F`) lists active filters with `[W]`/`[B]` badges:
`↑↓`/`j`/`k`/PgUp/PgDn/Home/End select, `w`/space toggles mode, `d`/Del removes,
`c` clears all, and `Esc`/`q`/`F` closes.

## Journal and syslog pager

When the selected object is a systemd **service** or **socket** (`kind` =
`service` or `socket`, group Services), two keys open a pager in the right
pane:

- **`J`** runs `journalctl --no-pager --unit <unit> --lines 500` (with
  `SYSTEMD_PAGER=cat`/`PAGER=cat`) and shows the output.
- **`S`** scans the common syslog files (`/var/log/syslog`,
  `/var/log/messages`, `/var/log/system.log`, `/var/log/daemon.log`,
  `/var/log/auth.log`, `/var/log/user.log`; override with colon-separated
  `WIRE_SYSLOG_PATH`) for lines matching the unit name, base/service/template
  name, and executable basename from `ExecStart`. It keeps the latest 500
  matching lines and shows per-file headings.

The pager supports `↑`/`↓` or `j`/`k`, `PgUp`/`PgDn`, `Home`/`End`, mouse wheel
over the right pane, `J`/`S` to switch source for the selected unit, and
`Esc`/`q` to close. The title/subtitle report the unit and the exact journal
command or syslog search terms. On other object kinds `J`/`S` only show a
status hint. Both actions are live helpers: `journalctl` comes from `PATH`/
standard binary directories; missing journalctl or syslog files produce an
explanatory message in the pager rather than failing. See the GUI and web
sections for the equivalent inspector buttons/shortcuts and `/api/logs`.

## Diff viewer

Press `D` in normal mode (with `--git`) or `Ctrl+D` in the history picker to
open the scrollable snapshot diff. Entering diff does not change the loaded
snapshot graph.

- **Left pane:** diff overview with base/target short commits and subjects,
  node/edge `+`/`-`/`~` totals, per-group deltas, legend and key hints.
- **Right pane:** scrollable coloured diff — from/to commits, summary, groups,
  then `NODES ADDED/REMOVED/CHANGED` and `EDGES ADDED/REMOVED/CHANGED` sections
  with green `+`, red `-` and amber `~` markers, node/group/kind glyphs,
  field-level changes, multiline `from:`/`to:` blocks and edge kind changes.
- Keys: `↑`/`↓` or `k`/`j` scroll one line; `PgUp`/`PgDn` scroll a page;
  `Home`/`End` jump to top/bottom; mouse wheel scrolls; `h` opens the history
  picker; `Esc`, `q` or `D` closes the diff and returns to the snapshot. The
  scroll footer shows the visible line range when the diff overflows.
- The diff uses the same node/edge matching and field rules as `wire diff`
  (nodes by ID, fixed fields + `attr.<key>`, edges by from/to/class/label with
  kind-change detection; layout rank ignored).

## Persistent settings

The TUI remembers a few view preferences between runs in:

```text
$XDG_CONFIG_HOME/wire/tui.json      # ~/.config/wire/tui.json by default on Linux
```

(On other platforms it uses the platform config directory from Go's
`os.UserConfigDir()`.)

Saved after the TUI exits (subject to successful run):

- **View tab** — the active tab index (All, Storage, …, Boot);
- **Alias visibility** — show/hide aliases as set with `a` / the Aliases tab;
- **Flow lens** — All / Data / Info;
- **Driver priority** — the current `HW→MOD` / `MOD→HW` orientation.

Restored on the next normal launch (driver priority before collection so the
edges start in the right orientation). Selection, Linked, isolation stop,
subsystem zoom, search query, tree expansion and terminal size are
intentionally **not** persisted.

- `wire tui --no-settings` disables both loading and saving;
  `wire tui --reset-settings` deletes the saved file and starts with defaults
  (saving fresh preferences after exit unless combined with `--no-settings`).
- Launch status shows `Preferences restored.` or `Preferences reset to
  defaults.` when applicable.
- CLI flags still override: `--flip-module-chain` forces flipped priority and
  `--no-aliases` forces aliases hidden.
- Missing, unreadable or malformed files are ignored (debug logging with
  `WIRE_DEBUG=1`); settings are sanitised on load and written atomically.
  Delete the file to reset preferences.

## Differences from the GUI

| Aspect | TUI | GUI |
|---|---|---|
| Linked selector | Focused closure-only list | Additive to enabled group chips |
| Isolation | `i` toggles Off ↔ last stop, `I` cycles Related/Direct/Dependencies/Only; ignores tabs/aliases/search | Inspector **Isolation** slider with the same stops; ignores group chips |
| Combined Linked + isolation | Full closure (Linked unions the closure into the active stop) | Full closure (Linked unions the closure into any stop) |
| Views/selectors | One group tab at a time + alias toggle | Multiple group chips on at once |
| Layout | Object list + detail pane | Pan/zoom flow canvas |
| Spacing slider | — | Footer slider (`0.40×`–`2.50×`, default `1.60×`) |
| History | `Backspace` | `Backspace` / **‹ Back** |
| Trail | Footer line | Clickable canvas breadcrumb |
| Export text aliases | Follows `aliases: on/off` | Always includes aliases in text export |
| Export visible view | `E` writes `wire-view.*` for the visible list | **Export view** button / `Shift+E` writes `wire-view.*` for the visible canvas |
| Systemd services | `Tab` → Services view | **Svc** chip |
| VMs & containers | `Tab` or `v` → Virt view | **Virt** chip |
| Network sockets | `Tab` or `v` → Sockets view | **Sock** chip |
| Open files (FDs) | `Tab` or `v` → FDs view; click FD row in detail pane | **FDs** chip |
| Process tree | `Tab` → Procs view | **Procs** chip |
| Git history | `--git DIR`; commit picker opens on startup (or `h`); mouse rows/wheel | `--git DIR`; commit picker overlay opens on startup (or `h` / **History** button) |
| Extra command data | `x` opens split list/output viewer; `t` cycles format; mouse list/wheel | **Data** button or `x` opens modal viewer; format chips/`t`; mouse list/wheel |
| Commit diff | `D` diff-pick or picker `Ctrl+B` base + `Ctrl+D`; scrollable coloured diff view | CLI `wire diff` only |
| Persistent settings | `tui.json` (tab/aliases/flow/priority; reset with `--reset-settings`) | `gui.json` (groups/flow/spacing/priority/window size; reset with `--reset-settings`) |
| Help | `?` replaces the detail pane | Modal overlay |
| Mouse | Click tabs/list/chooser/subsystem-tree rows and wheel-scroll list/detail | Full pointer interaction, hover, drag/pan, sliders and tooltips |
| Tooltips | — | Hover any card, chip, button, slider, row, attribute or status/host info |
| Driver priority | `m` toggles live; context chip `HW→MOD` / amber `MOD→HW`; `--flip-module-chain` at startup | Toolbar **HW→MOD / MOD→HW** button or `m` (live re-rank) |
| Subsystem zoom tree | `s` opens the same `/sys`-modeled tree in the right pane; `↑↓/←→/Enter` zooms; `Esc` clears | **SYS** button or `s` opens the tree overlay; click/Enter zooms; pill/`Esc` clears |

See [Internals → TUI](internals.md#tui-architecture) for the implementation.
