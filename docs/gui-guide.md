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
```

## Contents

- [Window layout](#window-layout)
- [Mouse and keyboard reference](#mouse-and-keyboard-reference)
- [Selectors: Linked, Isolate and combined](#selectors-linked-isolate-and-combined)
- [Inspector, chooser and search](#inspector-chooser-and-search)
- [Flow lenses and edges](#flow-lenses-and-edges)
- [Spacing slider](#spacing-slider)
- [History, reload and export](#history-reload-and-export)
- [Display backends](#display-backends)
- [Snapshot and debug mode](#snapshot-and-debug-mode)
- [GUI troubleshooting](#gui-troubleshooting)

![WIRE GUI overview](screenshots/gui-overview.png)

## Window layout

The window is split into five regions:

1. **Header** — WIRE logo and bacronym, host/OS/kernel/counts/collection time,
   and buttons **×** (close), **?** (help), **Export**, **Reload**, **‹ Back**.
2. **Toolbar** — selectors and group chips (`All`, `Linked`, `Isolate`, then
   `HW`, `Storage`, `Net`, `TTY`, `FS`, `Audio`, `Mods`, `Aliases`), flow-lens
   segments (`All`, `Data`, `Info`), search field (`−`, zoom percentage, `+`,
   `Fit`).
3. **Canvas** — pan/zoom layered flow map, upstream on the left and downstream
   on the right. It contains a breadcrumb/trail at the top-left, the object
   cards, edges and a legend at the bottom-left.
4. **Inspector** — kind tile, status, title, ID, `▲ Upstream (n)` and
   `▼ Downstream (n)` buttons, the full-width **Isolate** button, a mode note,
   scrollable attributes, and clickable upstream/downstream neighbour rows.
5. **Footer** — status message on the left; the **Spacing** slider, value
   readout and contextual key hints on the right.

Minimum size and responsive behaviour:

- Minimum window width is **1120 logical pixels**.
- Wayland enforces a minimum of **1120×620**; X11 clamps a requested size to
  at least **1120×520** (further limited by the screen size and room for
  decorations).
- Below roughly 1200 px wide the inline search field collapses to make room for
  the zoom controls and chips. Press `/` to search from the keyboard.
- In very narrow windows the footer key hints collapse first so the Spacing
  slider stays usable.

### Group chips and defaults

Initially **Hardware, Storage, Network, TTY, Filesystems and Audio** are on;
**Modules** and **Aliases** are off to keep the first view readable.

- Click any group chip to toggle it. Layout recomputes; the selected object is
  kept in view.
- Click **All** to show every group including modules and aliases. When every
  group is already on, clicking **All** again restores the default set
  (modules and aliases hidden).
- The **Aliases** chip and the `a` key toggle the naming group.
- Group changes never alter the flow lens.
- In **Isolate**, group chips are suspended: they keep their state and apply
  again when Isolate ends.

## Mouse and keyboard reference

| Action | Mouse | Keyboard |
|---|---|---|
| Select object | click a card, breadcrumb segment or inspector neighbour row | `u`/`d` jump to a neighbour; `Enter` after search jumps to next match |
| Walk upstream / downstream | click `▲ Upstream` / `▼ Downstream` or a neighbour row | `u` / `d` |
| Choose among several neighbours | click a chooser row; click outside closes | `↑`/`↓`, `j`/`k`, `Home`/`End`, `Enter`; `Esc` closes |
| Back in history | `‹ Back` button | `Backspace` |
| Pan canvas | drag empty canvas | arrow keys |
| Zoom | wheel up = zoom in at pointer; wheel down = zoom out at pointer; `−`/`+`/`Fit` buttons | `+`/`=`, `-`, `0` or `Home` (fit) |
| Horizontal scroll | Shift+wheel over canvas | arrow keys |
| Scroll inspector | wheel over inspector | — |
| Scroll a list/chooser | wheel moves the chooser highlight | — |
| Focus search | click search field | `/` |
| Search next match | click the search field then `Enter` | `Enter` when a query is set |
| Clear search | click `×` in the search field | `Esc` in search; `Esc` when a query is active |
| Toggle group chip | click chip or **All** | — |
| Show/hide aliases | `Aliases` chip | `a` |
| Flow lens | click `All` / `Data` / `Info` | `f` cycles All → Data → Info |
| Linked selector | `Linked` chip | `l` |
| Isolate | `Isolate` chip or inspector **Isolate** button or isolated-view pill | `i` |
| Exit focused modes | click chips/pill/button again | `Esc` (search cleared first, then Isolate, then Linked) |
| Spacing | drag footer **Spacing** slider or click its track | `[` / `]` step `0.10×`; `\` resets `1.60×` |
| Rescan | `Reload` | `r` |
| Export files | `Export` | `e` |
| Help overlay | `?` button | `?`; `Esc`, `Enter`, `?`, `q` or any click closes |
| Quit | `×` | `q`, `Ctrl+Q`, `Ctrl+C` |

Notes:

- While the chooser is open, arrow keys and `j`/`k` move its highlight and
  `Enter` selects. `Esc` cancels.
- While the help overlay is open, most keys are ignored until it is closed.
- Search typing appends to the query; `Backspace` deletes, `Ctrl+U` clears.
  Search matches are highlighted with an amber border and dot.

## Selectors: Linked, Isolate and combined

The toolbar `Linked` and `Isolate` chips are independent toggles; both can be
highlighted at once. The inspector also has a full-width **Isolate** button, and
an **Isolated view** pill appears at the top-left of the canvas while Isolate is
active.

| Linked | Isolate | What the canvas shows |
|---|---|---|
| off | off | Objects in groups whose chips are on |
| on | off | Enabled-group objects **plus** the selected object's full relevant closure, even when closure objects belong to disabled groups |
| off | on | **Only** the selected object and its direct linked neighbours (all chips suspended) |
| on | on | **Only** the selected object and its full relevant closure (all chips suspended) |

### Linked

Click **Linked** or press `l`.

- The selected object and every object relevant to it stay visible regardless
  of group chips. Unrelated objects still obey their chips.
- **Additive behaviour:** enabled groups remain visible. To see only the
  closure, turn all group chips off (or use Isolate + Linked).
- The closure is recomputed when you change the selection or flow lens.
- The chip has a small linked-nodes glyph. The inspector notes
  `linked selector: N relevant objects`.
- Turning Linked off re-applies the chips. If the selected object's group chip
  was off, that chip is enabled so the selection does not disappear.

### Isolate alone

Click **Isolate**, the inspector **Isolate** button, or press `i`.

- Shows **only** the selected object plus every object directly connected to it
  by an edge in the active lens (upstream and downstream).
- Group chips are suspended, so aliases, modules or devices from disabled groups
  are still shown when directly linked.
- The canvas is refitted to the isolated star. The pill reads
  `Isolated view · <label> · N linked objects · <lens> flow · click to exit`.
- Clicking any isolated neighbour re-centres isolation on that neighbour.
- The Isolate button badge previews the scope as `N linked` (or `ON · N linked`
  while active).

![WIRE GUI Isolation mode](screenshots/gui-isolate.png)

### Isolate + Linked

Enable both (in either order).

- The isolated scope expands from direct neighbours to the **full relevant
  closure**; chips remain suspended.
- The pill reads `Isolated + Linked · <label> · N relevant objects · …`; the
  inspector mode note says `isolate + linked: only N relevant objects (chips
  paused)`; the Isolate badge shows `ON · N relevant`.
- Turning Linked off while Isolate stays on narrows the view back to direct
  links. Turning Isolate off while Linked stays on returns to the Linked
  (additive) map.
- `Esc` exits Isolate first, then Linked, once any search query is cleared.

![WIRE GUI Isolate + Linked](screenshots/gui-isolate-linked.png)

### What counts as “relevant”

In the active flow lens, WIRE takes the union of the selected object, every
object reachable by repeatedly following outgoing edges downstream, and every
object reachable by repeatedly following incoming edges upstream. It is not an
arbitrary-direction walk. With **All** both data and alias edges are followed;
**Data** excludes alias edges; **Info** follows only alias edges.

Large closures (for example a disk that backs many LVs and mounts) can be
zoomed out substantially. Use Fit, the **Data**/**Info** lens, or Isolate alone
to reduce scope.

## Inspector, chooser and search

### Inspector

- Shows kind/group, status badge, title, ID, and the `Upstream`/`Downstream`
  count buttons.
- Clicking **▲ Upstream** or **▼ Downstream**:
  - with no neighbours, shows a status hint to try another flow lens;
  - with exactly one neighbour, jumps directly to it;
  - with several neighbours, opens a chooser overlay listing group/kind,
    `[data]`/`[info]` class and the edge label.
- The **Isolate** button sits below the flow buttons and carries the effective
  scope badge.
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
- `Enter` or clicking the field while a query is active jumps to the next match
  and centres it.
- In normal mode, jumping to a match whose group is hidden enables that group.
- With Linked on, the match is reached without changing chips and the closure
  re-centres around it.
- In Isolate mode, the isolated view re-centres on the chosen match.
- Click the `×` in the field, or press `Esc` while editing or with an active
  query, to clear.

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
  Linked closure, and the Isolate direct-neighbour scope.
- In the normal (unfiltered) view the lens does **not** move nodes. In Linked
  or Isolate the layout is recomputed because the visible scope can change.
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
- The slider scales horizontal gaps between columns and vertical gaps between
  cards in a column.
- Re-layout anchors the selected object at its current screen position so the
  map does not jump under the pointer. In Isolate the isolated star is refitted.
- Spacing is preserved across selector toggles, flow lens changes and rescans,
  and applies to normal, Linked and Isolate layouts.

## History, reload and export

- **Back** / `Backspace` walks back through the last 30 selections. Group state
  is adjusted if needed so the historical object is visible.
- **Reload** / `r` rescans the system in place, preserving selection, flow lens,
  selectors, spacing and zoom where possible. The status bar reports collection
  time, object/edge counts and warning count.
- **Export** / `e` writes all four files to `./wire-export/` in the process's
  current working directory: `wire.txt`, `wire.json`, `wire.dot`, `wire.mmd`.
  The export uses the graph currently in memory and is not affected by active
  filters; `wire.txt` is always written uncoloured, at width 110, with aliases
  included.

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

Wayland pointer axis is normalised so **wheel up = positive / zoom in / scroll
up** and **wheel down = negative / zoom out / scroll down**. Horizontal axis
scrolls/pans horizontally.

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
| `WIRE_SNAPSHOT_GROUPS` | `all` or `hw,storage,net,tty,fs,audio,modules,aliases` (aliases/names accepted) | Override enabled group chips |
| `WIRE_SNAPSHOT_SELECT` | node ID | Select an object; enables its group if needed |
| `WIRE_SNAPSHOT_FLOW` | `all`, `data`, `info` | Flow lens |
| `WIRE_SNAPSHOT_ISOLATE` | `1` | Turn Isolate on |
| `WIRE_SNAPSHOT_LINKED` | `1` | Turn Linked on; independent of `ISOLATE` |
| `WIRE_SNAPSHOT_SPACING` | float | Clamped to `0.40`–`2.50` |
| `WIRE_SNAPSHOT_OVERLAY` | `help`, `upstream`, `downstream` | Open help or a neighbour chooser |
| `WIRE_SNAPSHOT_SCALE` | `2` | Render at 2× scale |

Order of application: groups/flow/spacing → select → isolate → linked → overlay.
`WIRE_SNAPSHOT_ISOLATE=1 WIRE_SNAPSHOT_LINKED=1` therefore produces the
combined isolated-closure view.

```sh
# Overview
wire gui --snapshot docs/screenshots/gui-overview.png --width 1440 --height 900

# Linked selector with only Storage on
WIRE_SNAPSHOT_GROUPS=storage WIRE_SNAPSHOT_SELECT=blk:sda WIRE_SNAPSHOT_LINKED=1 \
  wire gui --snapshot docs/screenshots/gui-linked.png --width 1440 --height 900

# Isolate alone
WIRE_SNAPSHOT_GROUPS=storage WIRE_SNAPSHOT_SELECT=blk:dm-3 WIRE_SNAPSHOT_ISOLATE=1 \
  wire gui --snapshot docs/screenshots/gui-isolate.png --width 1440 --height 900

# Isolate + Linked
WIRE_SNAPSHOT_SELECT=pci:0000:00:1f.3 WIRE_SNAPSHOT_ISOLATE=1 WIRE_SNAPSHOT_LINKED=1 \
  wire gui --snapshot docs/screenshots/gui-isolate-linked.png --width 1440 --height 900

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
