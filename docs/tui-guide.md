# WIRE TUI guide

`wire tui` is the terminal front-end, built with Bubble Tea and Lip Gloss. It
uses the same collected graph, flow lenses and focus modes as the GUI, without
needing a display server — useful locally, in tmux, or over SSH.

```sh
wire tui
wire tui --no-aliases
wire tui --root /mnt/target --no-commands --timeout 3
```

Flags: `--no-aliases`, `--root DIR`, `--no-commands`, `--timeout SECONDS`.
The alternate screen is used; `q` or `Ctrl+C` exits and restores the terminal.

The TUI needs at least **70×16** terminal cells. Below that it displays a resize
message instead of the UI.

![WIRE TUI](screenshots/tui.png)

## Contents

- [Layout](#layout)
- [Views (tabs)](#views-tabs)
- [Key reference](#key-reference)
- [Navigation and chooser](#navigation-and-chooser)
- [Search and filtering](#search-and-filtering)
- [Linked and Isolate](#linked-and-isolate)
- [Flow lenses and trail](#flow-lenses-and-trail)
- [Export and refresh](#export-and-refresh)
- [Differences from the GUI](#differences-from-the-gui)

## Layout

- **Header line 1** — `WIRE TUI`, hostname, kernel, object/flow counts,
  root/non-root and collection time.
- **Header line 2** — numbered view tabs with object counts:
  `1 All`, `2 Storage`, `3 Network`, `4 TTY`, `5 Filesystems`, `6 Audio`,
  `7 Hardware`, `8 Modules`, `9 Aliases`.
- **Context line** — active flow lens (`flow: all|data|info`), alias visibility
  (`aliases: on|off`), and mode indicator (`isolate: N linked`,
  `linked: N relevant`, `isolate+linked: N relevant`). During search it shows the
  query and match count; during a chooser it shows the chooser hint.
- **Left pane** — the object list, sorted by group, then kind order, then label
  and ID. The title shows the active view/count, or the focus mode, selected
  label and count. The selected row is highlighted with `▸`.
- **Right pane** — normally the inspector for the selected object: kind glyph,
  label, status badge, kind/group/ID, title/subtitle, and wrapped attributes
  with upstream/downstream flow lists. It scrolls with `PgUp`/`PgDn` and shows
  a scroll position line. In help or chooser mode it shows that overlay
  instead.
- **Footer** — a line of key hints and a second line with the current status
  message, or the selected object's **trail** when there is no status.

The initial selection is the `/` mount when present, otherwise the first
visible object. The initial view is **All** with aliases shown unless
`--no-aliases` was passed.

## Views (tabs)

| Key | View | Contents |
|---|---|---|
| `1` | All | Every group |
| `2` | Storage | Disks, partitions, LVM, DM, MD, loop, zram |
| `3` | Network | Interfaces, addresses, routes, veth peers, namespaces |
| `4` | TTY | Serial ports, consoles, PTYs |
| `5` | Filesystems | Filesystems, mounts, swaps |
| `6` | Audio | ALSA, PipeWire, PulseAudio, JACK, Bluetooth audio |
| `7` | Hardware | PCI, USB, platform, class devices, char devices |
| `8` | Modules | Loaded kernel modules |
| `9` | Aliases | Naming/alias nodes (automatically enables alias visibility) |

`Tab` and `Shift+Tab` cycle through the views in the same order. Selecting the
Aliases view turns alias visibility on; toggling aliases off while on that tab
returns to the All view.

While **Linked** or **Isolate** is active, view tabs, digits, alias toggle and
search are bypassed and reserved: pressing them shows a status hint instead
(`Linked/Isolate is on — press l or i to exit before …`). The previous view and
alias setting remain intact to apply again when the focus mode ends. (Turning
Linked on clears an active search query; Isolate leaves the query untouched.)

## Key reference

| Key | Action |
|---|---|
| `↑`/`↓`, `j`/`k` | Move selection in the list |
| `Home` / `End` | First / last object |
| `PgUp` / `PgDn` | Scroll the detail pane |
| `u` / `d` | Walk upstream / downstream (chooser if several, direct jump if one) |
| `Enter` | In chooser: choose highlighted neighbour; in search: accept filter and select first match |
| `Esc` | Close help/chooser; clear search; otherwise exit Linked, then Isolate |
| `Backspace` | Back in walk history |
| `Tab` / `Shift+Tab` | Cycle views |
| `1` … `9` | Jump to view (see table above) |
| `/` | Enter search/filter mode |
| `Ctrl+U` | In search: clear the query; `Ctrl+C` always quits |
| `f` | Cycle flow lens All → Data → Info |
| `i` | Toggle **Isolate** (combines with `l`) |
| `l` | Toggle **Linked** selector (combines with `i`) |
| `a` | Show/hide aliases (naming group) |
| `r` | Rescan the system in place |
| `e` | Export text/JSON/DOT/Mermaid to `./wire-export/` |
| `?` | Help overlay (any key closes) |
| `q` | Quit |

## Navigation and chooser

- `u` opens the **upstream** chooser from the selected object in the active flow
  lens; `d` opens the **downstream** chooser.
- If there are no neighbours, the status line explains that and suggests trying
  another flow lens. If there is exactly one, WIRE jumps directly to it.
- With several neighbours, the right pane becomes a chooser:
  - `↑`/`↓` or `k`/`j` move the highlight;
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
- `Enter` keeps the filter active, selects the first match and leaves search
  mode. `Backspace` deletes characters. `Esc` leaves search and clears the
  query. `Ctrl+U` clears the query while staying in search mode.
- With a filter active, normal-mode `Esc` clears it first.
- Search is bypassed while Linked or Isolate is active; exit those modes to use
  it again.

## Linked and Isolate

The TUI's `l` and `i` toggles are independent and can both be on.

| Linked | Isolate | TUI list |
|---|---|---|
| off | off | Current tab, alias setting and search filter |
| on | off | Selected object plus its full relevant closure (a focused list; filters bypassed) |
| off | on | Selected object plus its direct linked neighbours only (filters bypassed) |
| on | on | Selected object plus its full relevant closure (filters bypassed) |

Details:

- **Linked (`l`)** clears any active search and shows exactly the closure:
  every object reachable by repeatedly following outgoing edges downstream,
  every object reachable by repeatedly following incoming edges upstream, plus
  the selected object, all in the active flow lens. The header shows
  `linked: N relevant` and the list title `Linked selector · <label> · N relevant shown`.
- **Isolate (`i`)** shows exactly the selected object and its direct upstream
  and downstream neighbours in the active flow lens. The header shows
  `isolate: N linked` and the title `Isolate · <label> · N linked shown`.
- **Both on** shows the full closure and the header/title read
  `isolate+linked: N relevant` / `Isolate + Linked · <label> · N relevant shown`.
- Turning Linked off while Isolate is on narrows the list back to direct links
  and keeps Isolate on with its bypassed filters. Turning Isolate off while
  Linked is on keeps the focused closure list. Turning both off restores the
  tab and alias state (Linked clears the query when turned on; Isolate leaves
  it untouched).
- Turning Linked off without Isolate adjusts the view if necessary so the
  selected object remains visible under the restored filters (for example it
  switches to All if the object is outside the current group tab).
- `Esc` exits search first, then Linked, then Isolate.
- Changing the flow lens (`f`) recomputes the closure/direct set immediately.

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

- `e` writes four files to `./wire-export/` relative to the directory you
  started WIRE in:
  - `wire.txt` — text report, uncoloured, width 110; respects the current
    `aliases: on/off` setting;
  - `wire.json`, `wire.dot`, `wire.mmd` — full graph (always include aliases
    regardless of `aliases: on/off`).
- `r` re-collects the graph in place. Selection is preserved if the node still
  exists; Linked/Isolate and flow lens remain active and are recomputed. The
  status line reports the refresh time and counts.

## Differences from the GUI

| Aspect | TUI | GUI |
|---|---|---|
| Linked selector | Focused closure-only list | Additive to enabled group chips |
| Isolate | Ignores tabs/aliases/search | Ignores group chips |
| Combined Linked+Isolate | Full closure | Full closure |
| Views/selectors | One group tab at a time + alias toggle | Multiple group chips on at once |
| Layout | Object list + detail pane | Pan/zoom flow canvas |
| Spacing slider | — | Footer slider (`0.40×`–`2.50×`, default `1.60×`) |
| History | `Backspace` | `Backspace` / **‹ Back** |
| Trail | Footer line | Clickable canvas breadcrumb |
| Export text aliases | Follows `aliases: on/off` | Always includes aliases in text export |
| Help | `?` replaces the detail pane | Modal overlay |

See [Internals → TUI](internals.md#tui-architecture) for the implementation.
