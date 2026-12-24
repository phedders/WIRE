(() => {
  'use strict';

  const NODE_W = 204;
  const NODE_H = 48;
  const GAP_X = 78;
  const GAP_Y = 16;
  const MARGIN = 40;
  const SPACING_DEFAULT = 1.6;
  const DEFAULT_NODE_LIMIT = 120;
  const NODE_LIMIT_STEP = 120;

  const $ = (id) => document.getElementById(id);

  const canvas = $('canvas');
  const mainCtx = canvas.getContext('2d');
  let ctx = mainCtx;
  let baseLayer = null;
  let baseLayerKey = '';
  let nodeGrid = null;
  const wrap = $('canvas-wrap');
  const tooltip = $('tooltip');
  const searchInput = $('search');
  const searchResults = $('search-results');
  const isoSelect = $('iso-select');
  const spacingInput = $('spacing');
  const chipsEl = $('chips');
  const inspEmpty = $('insp-empty');
  const inspBody = $('insp-body');
  const reportModal = $('report-modal');
  const reportText = $('report-text');
  const viewModal = $('view-modal');
  const viewList = $('view-list');
  const filterModal = $('filter-modal');
  const filterList = $('filter-list');
  const filterMenu = $('filter-menu');
  const firstUseModal = $('firstuse-modal');
  const limitBanner = $('limit-banner');
  const limitText = $('limit-text');
  const logModal = $('log-modal');
  const logTitle = $('log-title');
  const logSubtitle = $('log-subtitle');
  const logText = $('log-text');
  const exportMenu = $('export-menu');

  const state = {
    meta: null,
    graph: null,
    nodes: new Map(),
    edges: [],
    outAdj: new Map(),
    inAdj: new Map(),
    haystack: new Map(),
    groupOrder: [],
    groupTitle: new Map(),
    groupColorMap: new Map(),
    showAliases: true,
    flipModules: false,
    groups: {},
    flow: 'all',
    linked: false,
    isolation: 'off',
    lastIsolation: 'direct',
    spacing: SPACING_DEFAULT,
    nodeLimit: 0,
    limitInfo: { total: 0, shown: 0, hidden: 0, limit: 0 },
    selected: null,
    hover: null,
    search: '',
    searchMatches: [],
    searchTotal: 0,
    searchIndex: 0,
    searchOpen: false,
    visible: new Set(),
    visibleEdges: [],
    bridgeEdges: [],
    layout: null,
    layoutKey: '',
    camera: { scale: 1, tx: 0, ty: 0 },
    viewReady: false,
    dragging: false,
    pointer: null,
    hoverTooltipId: '',
    reportOpen: false,
    viewOpen: false,
    viewIndex: 0,
    filters: [],
    filterEditorOpen: false,
    filterEditorSel: 0,
    filterMenuItems: [],
    firstUseOpen: false,
    logOpen: false,
    logKind: '',
    logSeq: 0,
    spacingTimer: 0,
    drawQueued: false,
    chipsBuilt: false,
    chipsNote: null,
  };

  // ---------- small helpers ----------
  function clamp(v, lo, hi) {
    return Math.max(lo, Math.min(hi, v));
  }

  function plural(n, word) {
    return `${n} ${word}${n === 1 ? '' : 's'}`;
  }

  function el(tag, className, text) {
    const e = document.createElement(tag);
    if (className) e.className = className;
    if (text !== undefined && text !== null) e.textContent = String(text);
    return e;
  }

  function groupColor(group) {
    return state.groupColorMap.get(group) || '#94a3b8';
  }

  function groupTitle(group) {
    return state.groupTitle.get(group) || group;
  }

  function groupIndex(group) {
    const i = state.groupOrder.indexOf(group);
    return i < 0 ? 999 : i;
  }

  function glyphFor(kind) {
    if (state.meta && state.meta.glyphs && state.meta.glyphs[kind]) return state.meta.glyphs[kind];
    return '•';
  }

  function nodeSecondary(n) {
    const t = String(n.title || '').trim();
    const s = String(n.subtitle || '').trim();
    if (t && s) {
      const tl = t.toLowerCase();
      const sl = s.toLowerCase();
      if (sl.includes(tl)) return s;
      if (tl.includes(sl)) return t;
      return `${t} · ${s}`;
    }
    return s || t || n.kind || '';
  }

  const rgbaCache = new Map();
  function rgba(hex, alpha) {
    const key = hex + '|' + alpha;
    if (rgbaCache.has(key)) return rgbaCache.get(key);
    const m = /^#?([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(hex || '');
    if (!m) return `rgba(148,163,184,${alpha})`;
    const out = `rgba(${parseInt(m[1], 16)},${parseInt(m[2], 16)},${parseInt(m[3], 16)},${alpha})`;
    rgbaCache.set(key, out);
    return out;
  }

  function roundRectPath(c, x, y, w, h, r) {
    const rr = Math.min(r, w / 2, h / 2);
    c.beginPath();
    c.moveTo(x + rr, y);
    c.arcTo(x + w, y, x + w, y + h, rr);
    c.arcTo(x + w, y + h, x, y + h, rr);
    c.arcTo(x, y + h, x, y, rr);
    c.arcTo(x, y, x + w, y, rr);
    c.closePath();
  }

  function truncateText(c, text, maxWidth) {
    const s = String(text || '');
    if (c.measureText(s).width <= maxWidth) return s;
    const ell = '…';
    let lo = 0;
    let hi = s.length;
    while (lo < hi) {
      const mid = Math.ceil((lo + hi) / 2);
      if (c.measureText(s.slice(0, mid) + ell).width <= maxWidth) lo = mid;
      else hi = mid - 1;
    }
    return s.slice(0, Math.max(0, lo)) + ell;
  }

  // ---------- flow / graph helpers ----------
  function flowMatch(e, flow) {
    const f = flow || state.flow;
    return f === 'all' || e.class === f;
  }

  function containmentEdge(e) {
    return e.kind === 'mount-parent' || e.kind === 'netns';
  }

  function edgeMatchesView(e) {
    if (flowMatch(e)) return true;
    return state.isolation === 'deps' && e.class === 'data' && !containmentEdge(e);
  }

  function closureSet(id, flow) {
    if (!id || !state.nodes.has(id)) return null;
    const seen = new Set([id]);
    const stack = [id];
    while (stack.length) {
      const cur = stack.pop();
      for (const e of state.outAdj.get(cur) || []) {
        if (!flowMatch(e, flow) || seen.has(e.to) || !state.nodes.has(e.to)) continue;
        seen.add(e.to);
        stack.push(e.to);
      }
    }
    const up = [id];
    while (up.length) {
      const cur = up.pop();
      for (const e of state.inAdj.get(cur) || []) {
        if (!flowMatch(e, flow) || seen.has(e.from) || !state.nodes.has(e.from)) continue;
        seen.add(e.from);
        up.push(e.from);
      }
    }
    return seen;
  }

  function directSet(id, flow) {
    if (!id || !state.nodes.has(id)) return null;
    const set = new Set([id]);
    for (const e of state.outAdj.get(id) || []) {
      if (flowMatch(e, flow) && state.nodes.has(e.to)) set.add(e.to);
    }
    for (const e of state.inAdj.get(id) || []) {
      if (flowMatch(e, flow) && state.nodes.has(e.from)) set.add(e.from);
    }
    return set;
  }

  function dependencyNeighbors(id) {
    const out = [];
    for (const e of state.inAdj.get(id) || []) {
      if (e.class !== 'data' || containmentEdge(e)) continue;
      if (state.flipModules && e.kind === 'module-provides') continue;
      out.push(e.from);
    }
    if (state.flipModules) {
      for (const e of state.outAdj.get(id) || []) {
        if (e.class !== 'data' || containmentEdge(e) || e.kind !== 'module-provides') continue;
        out.push(e.to);
      }
    }
    return out;
  }

  function dependencySet(id) {
    if (!id || !state.nodes.has(id)) return null;
    const set = new Set([id]);
    const stack = [id];
    while (stack.length) {
      const cur = stack.pop();
      for (const next of dependencyNeighbors(cur)) {
        if (!state.nodes.has(next) || set.has(next)) continue;
        set.add(next);
        stack.push(next);
      }
    }
    return set;
  }

  function isolationBase(level) {
    if (level === 'off' || !state.selected) return null;
    switch (level) {
      case 'related': return closureSet(state.selected);
      case 'direct': return directSet(state.selected);
      case 'deps': return dependencySet(state.selected);
      case 'only': return new Set([state.selected]);
      default: return null;
    }
  }

  function effectiveIsolation(level) {
    const set = isolationBase(level);
    if (!set) return null;
    if (state.linked) {
      const c = closureSet(state.selected);
      if (c) for (const id of c) set.add(id);
    }
    return set;
  }

  function groupsAllowedSet() {
    const set = new Set();
    const namingAllowed = state.showAliases && !!state.groups.naming;
    let anyNonAlias = false;
    for (const n of state.nodes.values()) {
      if (n.group === 'naming') continue;
      if (state.groups[n.group]) {
        set.add(n.id);
        anyNonAlias = true;
      }
    }
    if (!namingAllowed) return set;
    const aliases = [];
    for (const n of state.nodes.values()) {
      if (n.group === 'naming') aliases.push(n);
    }
    if (!anyNonAlias) {
      for (const n of aliases) set.add(n.id);
      return set;
    }
    // Keep aliases whose target chain ends at a visible non-alias object.
    let changed = true;
    while (changed) {
      changed = false;
      for (const n of aliases) {
        if (set.has(n.id)) continue;
        const targets = [];
        if (n.attrs && n.attrs.target) targets.push(n.attrs.target);
        for (const e of state.outAdj.get(n.id) || []) {
          if (e.class === 'info') targets.push(e.to);
        }
        if (targets.some((t) => set.has(t))) {
          set.add(n.id);
          changed = true;
        }
      }
    }
    return set;
  }

  function filterFieldValue(n, field) {
    if (!n) return '';
    if (String(field).startsWith('attr:')) {
      const key = String(field).slice(5);
      if (!n.attrs || n.attrs[key] === undefined || n.attrs[key] === null) return '';
      return String(n.attrs[key]).trim();
    }
    switch (field) {
      case 'kind': return String(n.kind || '').trim();
      case 'group': return String(n.group || '').trim();
      case 'status': return String(n.status || '').trim();
      case 'label': return String(n.label || '').trim();
      case 'id': return String(n.id || '').trim();
      case 'title': return String(n.title || '').trim();
      case 'subtitle': return String(n.subtitle || '').trim();
    }
    if (n.attrs && n.attrs[field] !== undefined && n.attrs[field] !== null) return String(n.attrs[field]).trim();
    return '';
  }

  function filterAllowed(n) {
    if (!state.filters.length) return true;
    for (const f of state.filters) {
      const value = filterFieldValue(n, f.field);
      const match = value !== '' && value.toLowerCase() === String(f.value || '').trim().toLowerCase();
      if (f.whitelist && !match) return false;
      if (!f.whitelist && match) return false;
    }
    return true;
  }

  function applyFilters(set) {
    if (!state.filters.length) return set;
    for (const id of [...set]) {
      const n = state.nodes.get(id);
      if (!n || !filterAllowed(n)) set.delete(id);
    }
    return set;
  }

  function effectiveNodeLimit(limit) {
    if (limit < 0) return 0;
    if (limit === 0) return DEFAULT_NODE_LIMIT;
    return limit;
  }

  function nextNodeLimit(current, total) {
    if (current < 0) return -1;
    const eff = effectiveNodeLimit(current) + NODE_LIMIT_STEP;
    if (total > 0 && eff >= total) return -1;
    return eff;
  }

  function applyNodeLimit(set) {
    const eff = effectiveNodeLimit(state.nodeLimit);
    const total = set.size;
    if (eff === 0 || total <= eff) {
      state.limitInfo = { total, shown: total, hidden: 0, limit: eff };
      return set;
    }
    const selected = state.selected && set.has(state.selected) ? state.selected : null;
    const priority = new Set();
    const q = state.search.trim().toLowerCase();
    if (q) {
      for (const id of set) {
        if ((state.haystack.get(id) || '').includes(q)) priority.add(id);
      }
    }
    if (state.selected) {
      const direct = directSet(state.selected);
      if (direct) {
        for (const id of direct) {
          if (id !== state.selected) priority.add(id);
        }
      }
    }
    const buckets = new Map();
    for (const id of set) {
      if (id === selected) continue;
      const n = state.nodes.get(id);
      if (!n) continue;
      const grp = n.group || '';
      if (!buckets.has(grp)) buckets.set(grp, []);
      buckets.get(grp).push(n);
    }
    if (priority.size) {
      for (const [grp, list] of buckets) {
        if (list.length < 2) continue;
        const hi = [];
        const lo = [];
        for (const n of list) {
          if (priority.has(n.id)) hi.push(n);
          else lo.push(n);
        }
        buckets.set(grp, hi.concat(lo));
      }
    }
    const groupKeys = [];
    for (const grp of state.groupOrder) {
      if (buckets.has(grp) && buckets.get(grp).length) groupKeys.push(grp);
    }
    for (const grp of [...buckets.keys()].sort()) {
      if (!state.groupOrder.includes(grp)) groupKeys.push(grp);
    }
    const allowed = new Set();
    if (selected) allowed.add(selected);
    let shown = allowed.size;
    for (let round = 0; shown < eff; round++) {
      let added = false;
      for (const grp of groupKeys) {
        const list = buckets.get(grp);
        if (!list || round >= list.length) continue;
        const n = list[round];
        if (!n || allowed.has(n.id)) continue;
        allowed.add(n.id);
        shown++;
        added = true;
        if (shown >= eff) break;
      }
      if (!added) break;
    }
    state.limitInfo = { total, shown: allowed.size, hidden: total - allowed.size, limit: eff };
    return allowed;
  }

  function computeVisible() {
    if (state.isolation !== 'off' && state.selected) {
      const eff = effectiveIsolation(state.isolation);
      if (eff) {
        if (!state.showAliases) {
          for (const id of [...eff]) {
            const n = state.nodes.get(id);
            if (n && n.group === 'naming') eff.delete(id);
          }
        }
        return applyNodeLimit(applyFilters(eff));
      }
    }
    const base = groupsAllowedSet();
    if (state.linked && state.selected) {
      const c = closureSet(state.selected);
      if (c) {
        for (const id of c) {
          const n = state.nodes.get(id);
          if (!n) continue;
          if (n.group === 'naming' && !state.showAliases) continue;
          base.add(id);
        }
      }
    }
    return applyNodeLimit(applyFilters(base));
  }

  // ---------- hidden-module bridges ----------
  function buildModuleBridges() {
    const out = new Map();
    for (const e of state.edges) {
      if (e.kind !== 'module-provides' || e.class !== 'data') continue;
      if (!out.has(e.from)) out.set(e.from, []);
      out.get(e.from).push(e);
    }
    const bridges = [];
    const seen = new Set();
    for (const start of state.nodes.values()) {
      if (start.kind === 'module') continue;
      const walk = (cur, mods, pathSeen) => {
        for (const e of out.get(cur) || []) {
          const nxt = state.nodes.get(e.to);
          if (!nxt || pathSeen.has(nxt.id)) continue;
          if (nxt.kind === 'module') {
            pathSeen.add(nxt.id);
            walk(nxt.id, mods.concat([nxt.id]), pathSeen);
            pathSeen.delete(nxt.id);
            continue;
          }
          if (!mods.length || nxt.id === start.id) continue;
          const key = start.id + '\u0000' + nxt.id;
          if (seen.has(key)) continue;
          seen.add(key);
          const names = mods.map((id) => (state.nodes.get(id) || {}).label || id);
          bridges.push({
            from: start.id, to: nxt.id,
            label: 'via ' + names.join(' → '),
            class: 'data', kind: 'module-bridge', modules: mods.slice(),
          });
        }
      };
      walk(start.id, [], new Set([start.id]));
    }
    bridges.sort((a, b) => {
      if (a.from !== b.from) return a.from < b.from ? -1 : 1;
      if (a.to !== b.to) return a.to < b.to ? -1 : 1;
      return a.modules.join(',') < b.modules.join(',') ? -1 : 1;
    });
    return bridges;
  }

  function bridgeModulesActive() {
    return !!(state.groups && !state.groups.modules && state.isolation === 'off' && !state.linked);
  }

  function activeBridgeEdges(visible) {
    if (!bridgeModulesActive() || !state.bridgeEdges.length) return [];
    const out = [];
    for (const b of state.bridgeEdges) {
      if (!visible.has(b.from) || !visible.has(b.to)) continue;
      if (b.modules.some((m) => visible.has(m))) continue;
      out.push(b);
    }
    return out;
  }

  function effectiveEdges(visible) {
    const bridges = activeBridgeEdges(visible);
    if (!bridges.length) return state.edges;
    return state.edges.concat(bridges);
  }

  // ---------- layered layout ----------
  function computeLayout(visible, spacing) {
    const factor = spacing > 0 ? spacing : 1;
    const gapX = GAP_X * factor;
    const gapY = GAP_Y * factor;
    const byRank = new Map();
    for (const id of visible) {
      const n = state.nodes.get(id);
      if (!n) continue;
      const rank = Number.isFinite(n.rank) ? n.rank : 0;
      if (!byRank.has(rank)) byRank.set(rank, []);
      byRank.get(rank).push(n);
    }
    const ranks = [...byRank.keys()].sort((a, b) => a - b);
    const cols = ranks.map((r) => byRank.get(r));
    for (const col of cols) {
      col.sort((a, b) => {
        const ga = groupIndex(a.group);
        const gb = groupIndex(b.group);
        if (ga !== gb) return ga - gb;
        const ka = a.kind || '';
        const kb = b.kind || '';
        if (ka !== kb) return ka < kb ? -1 : 1;
        const la = (a.label || '').toLowerCase();
        const lb = (b.label || '').toLowerCase();
        if (la !== lb) return la < lb ? -1 : 1;
        return a.id < b.id ? -1 : a.id > b.id ? 1 : 0;
      });
    }
    if (!cols.length) return { positions: new Map(), W: 900, H: 620 };

    const outMap = new Map();
    const inMap = new Map();
    for (const id of visible) {
      outMap.set(id, []);
      inMap.set(id, []);
    }
    for (const e of effectiveEdges(visible)) {
      if (!visible.has(e.from) || !visible.has(e.to)) continue;
      outMap.get(e.from).push(e.to);
      inMap.get(e.to).push(e.from);
    }
    const posIdx = new Map();
    const reindex = (c) => {
      for (let i = 0; i < cols[c].length; i++) posIdx.set(cols[c][i].id, i);
    };
    for (let c = 0; c < cols.length; c++) reindex(c);
    const bary = (id, neighbors, fallback) => {
      let sum = 0;
      let cnt = 0;
      for (const nb of neighbors) {
        if (posIdx.has(nb)) {
          sum += posIdx.get(nb);
          cnt++;
        }
      }
      return cnt ? sum / cnt : fallback;
    };
    for (let iter = 0; iter < 8; iter++) {
      for (let c = 1; c < cols.length; c++) {
        const keyed = cols[c].map((n, i) => ({ n, b: bary(n.id, inMap.get(n.id) || [], i), i }));
        keyed.sort((a, b) => (a.b !== b.b ? a.b - b.b : a.i - b.i));
        cols[c] = keyed.map((k) => k.n);
        reindex(c);
      }
      for (let c = cols.length - 2; c >= 0; c--) {
        const keyed = cols[c].map((n, i) => ({ n, b: bary(n.id, outMap.get(n.id) || [], i), i }));
        keyed.sort((a, b) => (a.b !== b.b ? a.b - b.b : a.i - b.i));
        cols[c] = keyed.map((k) => k.n);
        reindex(c);
      }
    }

    const tierScale = cols.map((col) => {
      const n = col.length;
      if (n <= 8) return 1;
      return Math.min(2.3, 1 + 0.18 * Math.log2(n / 8));
    });
    const colGapY = cols.map((_, c) => gapY * tierScale[c]);
    const colH = cols.map((col, c) => (col.length ? col.length * NODE_H + (col.length - 1) * colGapY[c] : 0));
    const maxH = Math.max(0, ...colH);
    const colX = [];
    if (cols.length) colX[0] = MARGIN;
    for (let c = 1; c < cols.length; c++) {
      const scale = Math.max(tierScale[c - 1], tierScale[c]);
      colX[c] = colX[c - 1] + NODE_W + gapX * scale;
    }
    const positions = new Map();
    for (let c = 0; c < cols.length; c++) {
      const offset = (maxH - colH[c]) / 2;
      for (let i = 0; i < cols[c].length; i++) {
        const n = cols[c][i];
        positions.set(n.id, {
          x: colX[c],
          y: MARGIN + offset + i * (NODE_H + colGapY[c]),
        });
      }
    }
    const W = cols.length ? colX[cols.length - 1] + NODE_W + MARGIN : 2 * MARGIN;
    const H = 2 * MARGIN + maxH;
    return { positions, W, H };
  }

  function pickFirstVisible(visible) {
    const order = ['storage', 'filesystem', 'network', 'tty', 'audio', 'hardware', 'boot', 'modules', 'services', 'processes', 'naming'];
    for (const grp of order) {
      for (const n of state.nodes.values()) {
        if (n.group === grp && visible.has(n.id)) return n.id;
      }
    }
    for (const id of visible) return id;
    return null;
  }

  function layoutKey(visible) {
    return visible.size + '|' + state.spacing.toFixed(2) + '|' + [...visible].sort().join('\u0001');
  }

  // mode: 'fit' (fit view when layout changed), 'center' (center selected when
  // layout changed), 'keep' (do not move the camera).
  function relayout(mode) {
    const visible = computeVisible();
    state.visible = visible;
    const key = layoutKey(visible);
    let newLayout = false;
    if (!state.layout || key !== state.layoutKey) {
      state.layout = computeLayout(visible, state.spacing);
      state.layoutKey = key;
      nodeGrid = buildNodeGrid(state.layout.positions);
      newLayout = true;
    }
    if (state.selected && !state.layout.positions.has(state.selected)) {
      state.selected = pickFirstVisible(visible);
    }
    if (!state.selected && visible.size) {
      state.selected = pickFirstVisible(visible);
    }
    state.visibleEdges = effectiveEdges(state.visible).filter((e) => state.visible.has(e.from) && state.visible.has(e.to) && edgeMatchesView(e));
    if (newLayout) {
      const initial = !state.viewReady;
      if (mode === 'center' && state.selected && state.layout.positions.has(state.selected)) {
        if (initial) initialView();
        else centerOnNode(state.selected, state.camera.scale);
      } else if (mode === 'fit' || initial) {
        if (initial && state.selected && state.layout.positions.has(state.selected)) initialView();
        else fitView();
      }
    }
    renderInspector();
    syncChips();
    updateStatus();
    requestDraw();
  }

  // ---------- camera / canvas ----------
  function wrapSize() {
    return {
      w: Math.max(1, wrap.clientWidth),
      h: Math.max(1, wrap.clientHeight),
    };
  }

  function resizeCanvas() {
    const { w, h } = wrapSize();
    const dpr = window.devicePixelRatio || 1;
    const pw = Math.max(1, Math.round(w * dpr));
    const ph = Math.max(1, Math.round(h * dpr));
    if (canvas.width !== pw || canvas.height !== ph) {
      canvas.width = pw;
      canvas.height = ph;
    }
    requestDraw();
  }

  function fitView() {
    const { w: cw, h: ch } = wrapSize();
    const L = state.layout;
    if (!L || !L.W || !L.H) return;
    const pad = 30;
    let s = Math.min((cw - pad * 2) / L.W, (ch - pad * 2) / L.H);
    s = clamp(s, 0.15, 1.15);
    state.camera.scale = s;
    state.camera.tx = (cw - L.W * s) / 2;
    state.camera.ty = (ch - L.H * s) / 2;
    state.viewReady = true;
    updateZoomLabel();
    requestDraw();
  }

  // initialView fits the whole map when it is readable, otherwise starts
  // centered on the selected object at a comfortable zoom so the first screen
  // is useful instead of a wall of tiny cards.
  function initialView() {
    const { w: cw, h: ch } = wrapSize();
    const L = state.layout;
    if (!L || !L.W || !L.H) return;
    const pad = 30;
    const fitScale = clamp(Math.min((cw - pad * 2) / L.W, (ch - pad * 2) / L.H), 0.15, 1.15);
    if (fitScale >= 0.62 || !state.selected || !L.positions.has(state.selected)) {
      fitView();
      return;
    }
    centerOnNode(state.selected, 0.68);
  }

  function centerOnNode(id, scale) {
    const p = state.layout && state.layout.positions.get(id);
    if (!p) return;
    const { w: cw, h: ch } = wrapSize();
    if (scale && Number.isFinite(scale)) {
      state.camera.scale = clamp(scale, 0.15, 4);
    }
    state.camera.tx = cw / 2 - (p.x + NODE_W / 2) * state.camera.scale;
    state.camera.ty = ch / 2 - (p.y + NODE_H / 2) * state.camera.scale;
    state.viewReady = true;
    updateZoomLabel();
    requestDraw();
  }

  function zoomAt(sx, sy, factor) {
    const old = state.camera.scale;
    const next = clamp(old * factor, 0.15, 4);
    if (next === old) return;
    const gx = (sx - state.camera.tx) / old;
    const gy = (sy - state.camera.ty) / old;
    state.camera.scale = next;
    state.camera.tx = sx - gx * next;
    state.camera.ty = sy - gy * next;
    updateZoomLabel();
    requestDraw();
  }

  function zoomCenter(factor) {
    const { w, h } = wrapSize();
    zoomAt(w / 2, h / 2, factor);
  }

  function updateZoomLabel() {
    $('zoom-label').textContent = `${Math.round(state.camera.scale * 100)}%`;
  }

  function eventPos(ev) {
    const r = canvas.getBoundingClientRect();
    return { x: ev.clientX - r.left, y: ev.clientY - r.top };
  }

  function graphPos(sx, sy) {
    return {
      x: (sx - state.camera.tx) / state.camera.scale,
      y: (sy - state.camera.ty) / state.camera.scale,
    };
  }

  function buildNodeGrid(positions) {
    const cell = 128;
    const cells = new Map();
    for (const [id, p] of positions) {
      const x0 = Math.floor(p.x / cell);
      const x1 = Math.floor((p.x + NODE_W - 1) / cell);
      const y0 = Math.floor(p.y / cell);
      const y1 = Math.floor((p.y + NODE_H - 1) / cell);
      for (let gx = x0; gx <= x1; gx++) {
        for (let gy = y0; gy <= y1; gy++) {
          const key = gx + ',' + gy;
          let list = cells.get(key);
          if (!list) { list = []; cells.set(key, list); }
          list.push(id);
        }
      }
    }
    return { cell, cells };
  }

  function nodeAt(sx, sy) {
    const pos = state.layout && state.layout.positions;
    if (!pos) return null;
    const g = graphPos(sx, sy);
    let hit = null;
    if (nodeGrid && nodeGrid.cells) {
      const key = Math.floor(g.x / nodeGrid.cell) + ',' + Math.floor(g.y / nodeGrid.cell);
      for (const id of nodeGrid.cells.get(key) || []) {
        const p = pos.get(id);
        if (p && g.x >= p.x && g.x <= p.x + NODE_W && g.y >= p.y && g.y <= p.y + NODE_H) hit = id;
      }
      return hit;
    }
    for (const [id, p] of pos) {
      if (g.x >= p.x && g.x <= p.x + NODE_W && g.y >= p.y && g.y <= p.y + NODE_H) hit = id;
    }
    return hit;
  }

  // ---------- drawing ----------
  function requestDraw() {
    if (state.drawQueued) return;
    state.drawQueued = true;
    requestAnimationFrame(() => {
      state.drawQueued = false;
      draw();
    });
  }

  function layerKey(cw, ch, dpr, edgeCount) {
    return [
      cw, ch, dpr,
      state.camera.tx.toFixed(2), state.camera.ty.toFixed(2), state.camera.scale.toFixed(4),
      state.layoutKey, edgeCount, state.flow, state.isolation, state.linked ? 1 : 0,
    ].join('|');
  }

  function getViewBounds(cw, ch) {
    const s = state.camera.scale || 1;
    return {
      x0: -state.camera.tx / s,
      y0: -state.camera.ty / s,
      x1: (cw - state.camera.tx) / s,
      y1: (ch - state.camera.ty) / s,
    };
  }

  function getBaseLayer(cw, ch, dpr, pos, sel, bounds) {
    const key = layerKey(cw, ch, dpr, state.visibleEdges.length);
    if (baseLayer && baseLayerKey === key && baseLayer.width === Math.round(cw * dpr) && baseLayer.height === Math.round(ch * dpr)) {
      return baseLayer;
    }
    if (!baseLayer) baseLayer = document.createElement('canvas');
    baseLayer.width = Math.max(1, Math.round(cw * dpr));
    baseLayer.height = Math.max(1, Math.round(ch * dpr));
    const bctx = baseLayer.getContext('2d');
    bctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    bctx.clearRect(0, 0, cw, ch);
    bctx.save();
    bctx.translate(state.camera.tx, state.camera.ty);
    bctx.scale(state.camera.scale, state.camera.scale);
    const prev = ctx;
    ctx = bctx;
    try {
      for (const e of state.visibleEdges) {
        if (!state.visible.has(e.from) || !state.visible.has(e.to)) continue;
        if (!pos.has(e.from) || !pos.has(e.to)) continue;
        drawEdge(e, pos, false, bounds); // neutral; hot edges overlay per-frame
      }
      for (const [id, p] of pos) {
        if (p.x + NODE_W < bounds.x0 || p.x > bounds.x1 || p.y + NODE_H < bounds.y0 || p.y > bounds.y1) continue;
        drawNode(id, p, false, false);
      }
    } finally {
      ctx = prev;
      bctx.restore();
    }
    baseLayerKey = key;
    return baseLayer;
  }

  function draw() {
    const { w: cw, h: ch } = wrapSize();
    const dpr = window.devicePixelRatio || 1;
    ctx = mainCtx;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, cw, ch);
    if (!state.layout) return;
    const pos = state.layout.positions;
    const sel = state.selected;
    const bounds = getViewBounds(cw, ch);
    const base = getBaseLayer(cw, ch, dpr, pos, sel, bounds);
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.drawImage(base, 0, 0);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.save();
    ctx.translate(state.camera.tx, state.camera.ty);
    ctx.scale(state.camera.scale, state.camera.scale);
    if (sel) {
      for (const e of state.visibleEdges) {
        if (e.from !== sel && e.to !== sel) continue;
        if (!state.visible.has(e.from) || !state.visible.has(e.to)) continue;
        if (!pos.has(e.from) || !pos.has(e.to)) continue;
        drawEdge(e, pos, true, bounds);
      }
    }
    if (state.search.trim() && state.searchMatches.length) {
      ctx.save();
      ctx.strokeStyle = 'rgba(52, 211, 153, 0.85)';
      ctx.lineWidth = 1.6;
      ctx.setLineDash([4, 4]);
      for (const n of state.searchMatches) {
        const p = pos.get(n.id);
        if (!p || n.id === sel) continue;
        roundRectPath(ctx, p.x - 4, p.y - 4, NODE_W + 8, NODE_H + 8, 12);
        ctx.stroke();
      }
      ctx.restore();
    }
    if (sel && pos.has(sel)) drawNode(sel, pos.get(sel), true, false);
    if (state.hover && state.hover !== sel && pos.has(state.hover)) {
      drawNode(state.hover, pos.get(state.hover), false, true);
    }
    ctx.restore();
  }

  function bezierPoint(p0, p1, p2, p3, t) {
    const u = 1 - t;
    const a = u * u * u;
    const b = 3 * u * u * t;
    const c = 3 * u * t * t;
    const d = t * t * t;
    return { x: a * p0.x + b * p1.x + c * p2.x + d * p3.x, y: a * p0.y + b * p1.y + c * p2.y + d * p3.y };
  }

  function drawEdge(e, pos, hot, bounds) {
    const a = pos.get(e.from);
    const b = pos.get(e.to);
    if (!a || !b) return;
    const x1 = a.x + NODE_W;
    const y1 = a.y + NODE_H / 2;
    const x2 = b.x;
    const y2 = b.y + NODE_H / 2;
    const info = e.class === 'info';
    const span = Math.abs(x2 - x1);
    if (bounds) {
      const pad = Math.max(100, span * 0.5) + 30;
      if (Math.max(x1, x2) + pad < bounds.x0 || Math.min(x1, x2) - pad > bounds.x1 ||
          Math.max(y1, y2) + 20 < bounds.y0 || Math.min(y1, y2) - 20 > bounds.y1) return;
    }
    const bend = Math.max(46, span * 0.42);
    let c1x;
    let c2x;
    if (x2 >= x1) {
      c1x = x1 + bend;
      c2x = x2 - bend;
    } else {
      const loop = Math.max(90, span * 0.5);
      c1x = x1 + loop;
      c2x = x2 - loop;
    }
    ctx.save();
    if (info) ctx.setLineDash([5, 4]);
    ctx.beginPath();
    ctx.moveTo(x1, y1);
    ctx.bezierCurveTo(c1x, y1, c2x, y2, x2, y2);
    ctx.lineWidth = hot ? 2.2 : 1.15;
    ctx.strokeStyle = hot
      ? (info ? 'rgba(232, 121, 249, 0.95)' : 'rgba(96, 165, 250, 0.95)')
      : (info ? 'rgba(232, 121, 249, 0.28)' : 'rgba(148, 163, 184, 0.28)');
    ctx.stroke();
    // Arrowhead at the target's left edge, following the final bezier tangent.
    // At very low overview zoom skip non-hot arrowheads to keep large maps fast.
    if (hot || state.camera.scale >= 0.30) {
      let dx = x2 - c2x;
      let dy = y2 - y2;
      const len = Math.hypot(dx, dy) || 1;
      dx /= len;
      dy /= len;
      const size = hot ? 8 : 6;
      ctx.beginPath();
      ctx.moveTo(x2, y2);
      ctx.lineTo(x2 - dx * size + dy * size * 0.48, y2 - dy * size - dx * size * 0.48);
      ctx.lineTo(x2 - dx * size - dy * size * 0.48, y2 - dy * size + dx * size * 0.48);
      ctx.closePath();
      ctx.fillStyle = hot
        ? (info ? 'rgba(232, 121, 249, 0.95)' : 'rgba(96, 165, 250, 0.95)')
        : (info ? 'rgba(232, 121, 249, 0.38)' : 'rgba(148, 163, 184, 0.38)');
      ctx.fill();
    }
    ctx.restore();

    if (hot && e.label) {
      const mid = bezierPoint(
        { x: x1, y: y1 },
        { x: c1x, y: y1 },
        { x: c2x, y: y2 },
        { x: x2, y: y2 },
        0.5,
      );
      ctx.save();
      ctx.font = '10px Inter, system-ui, sans-serif';
      const label = String(e.label);
      const tw = ctx.measureText(label).width;
      const bw = tw + 10;
      const bh = 16;
      ctx.fillStyle = 'rgba(10, 18, 32, 0.88)';
      roundRectPath(ctx, mid.x - bw / 2, mid.y - bh / 2, bw, bh, 5);
      ctx.fill();
      ctx.strokeStyle = info ? 'rgba(232,121,249,.35)' : 'rgba(96,165,250,.32)';
      ctx.lineWidth = 1;
      ctx.stroke();
      ctx.fillStyle = info ? '#f0c4fb' : '#c7ddfb';
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      ctx.fillText(label, mid.x, mid.y + 0.5);
      ctx.restore();
    }
  }

  function statusClass(status) {
    const s = String(status || '').toLowerCase();
    if (!s) return '';
    if (/fail|error|down|inactive|dead|stop|offline|absent/.test(s)) return 'bad';
    if (/active|up|running|ok|present|online|loaded|installed/.test(s)) return 'good';
    return '';
  }

  function drawNode(id, p, selected, hover) {
    const n = state.nodes.get(id);
    if (!n) return;
    const color = groupColor(n.group);
    const x = p.x;
    const y = p.y;
    ctx.save();
    if (selected) {
      ctx.shadowColor = color;
      ctx.shadowBlur = 18;
    }
    roundRectPath(ctx, x, y, NODE_W, NODE_H, 9);
    ctx.fillStyle = selected ? '#1c2f4e' : hover ? '#1a2b47' : '#132039';
    ctx.fill();
    ctx.shadowBlur = 0;
    ctx.lineWidth = selected ? 2 : 1;
    ctx.strokeStyle = selected ? color : hover ? 'rgba(148,163,184,.7)' : 'rgba(71,95,132,.7)';
    ctx.stroke();

    ctx.save();
    roundRectPath(ctx, x, y, NODE_W, NODE_H, 9);
    ctx.clip();
    ctx.fillStyle = color;
    ctx.globalAlpha = selected ? 1 : 0.85;
    ctx.fillRect(x, y, 4.5, NODE_H);
    ctx.restore();

    // Low-zoom LOD: skip glyph tile/subtitle/status glyphs when cards are tiny.
    if (state.camera.scale < 0.36) {
      if (state.camera.scale >= 0.24) {
        ctx.textAlign = 'left';
        ctx.textBaseline = 'alphabetic';
        ctx.fillStyle = '#e6edf7';
        ctx.font = '600 13px Inter, system-ui, sans-serif';
        ctx.fillText(truncateText(ctx, n.label || n.id, NODE_W - 20), x + 10, y + 30);
      }
      ctx.restore();
      return;
    }

    // Glyph tile
    const gx = x + 12;
    const gy = y + 10;
    const gs = 28;
    roundRectPath(ctx, gx, gy, gs, gs, 7);
    ctx.fillStyle = rgba(color, 0.15);
    ctx.fill();
    ctx.strokeStyle = rgba(color, 0.36);
    ctx.lineWidth = 1;
    ctx.stroke();
    ctx.fillStyle = color;
    ctx.font = '15px Inter, "DejaVu Sans", system-ui, sans-serif';
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    ctx.fillText(glyphFor(n.kind), gx + gs / 2, gy + gs / 2 + 0.5);

    const textX = x + 49;
    const textW = NODE_W - 60;
    ctx.textAlign = 'left';
    ctx.textBaseline = 'alphabetic';
    ctx.fillStyle = '#e6edf7';
    ctx.font = '600 12.5px Inter, system-ui, sans-serif';
    ctx.fillText(truncateText(ctx, n.label || n.id, textW), textX, y + 21);

    const sub = nodeSecondary(n);
    ctx.fillStyle = 'rgba(147, 164, 189, 0.9)';
    ctx.font = '10.5px Inter, system-ui, sans-serif';
    ctx.fillText(truncateText(ctx, sub, textW), textX, y + 36);

    if (n.status) {
      const cls = statusClass(n.status);
      ctx.beginPath();
      ctx.arc(x + NODE_W - 11, y + 11, 3.2, 0, Math.PI * 2);
      ctx.fillStyle = cls === 'bad' ? '#fb7185' : cls === 'good' ? '#34d399' : '#94a3b8';
      ctx.fill();
    }
    ctx.restore();
  }

  // ---------- interaction ----------
  function updateTooltip() {
    if (!state.hover || !state.layout || !state.layout.positions.has(state.hover)) {
      tooltip.hidden = true;
      state.hoverTooltipId = '';
      return;
    }
    const n = state.nodes.get(state.hover);
    if (!n) {
      tooltip.hidden = true;
      return;
    }
    if (state.hoverTooltipId !== n.id) {
      state.hoverTooltipId = n.id;
      tooltip.replaceChildren();
      tooltip.appendChild(el('div', 'tt-title', n.label || n.id));
      const bits = [n.kind, groupTitle(n.group)];
      tooltip.appendChild(el('div', 'tt-sub', bits.join(' · ')));
      const secondary = nodeSecondary(n);
      if (secondary && secondary !== n.kind) tooltip.appendChild(el('div', 'tt-sub', secondary));
      tooltip.appendChild(el('div', 'tt-hint', 'Click to inspect · double-click to center'));
    }
    tooltip.hidden = false;
  }

  function placeTooltip(sx, sy) {
    if (tooltip.hidden) return;
    const { w: cw, h: ch } = wrapSize();
    const tr = tooltip.getBoundingClientRect();
    let left = sx + 16;
    let top = sy + 16;
    if (left + tr.width > cw - 8) left = sx - tr.width - 14;
    if (top + tr.height > ch - 8) top = sy - tr.height - 14;
    tooltip.style.left = `${Math.max(8, left)}px`;
    tooltip.style.top = `${Math.max(8, top)}px`;
  }

  function onPointerDown(ev) {
    if (ev.button !== 0) return;
    const pt = eventPos(ev);
    const hit = nodeAt(pt.x, pt.y);
    state.pointer = {
      pointerId: ev.pointerId,
      hit,
      startX: pt.x,
      startY: pt.y,
      lastX: pt.x,
      lastY: pt.y,
      moved: false,
    };
    try { canvas.setPointerCapture(ev.pointerId); } catch { /* ignore */ }
    if (!hit) {
      state.dragging = true;
      canvas.classList.add('dragging');
    }
  }

  function onPointerMove(ev) {
    const pt = eventPos(ev);
    const ptr = state.pointer;
    if (ptr && ptr.pointerId === ev.pointerId) {
      const dx = pt.x - ptr.lastX;
      const dy = pt.y - ptr.lastY;
      if (!ptr.moved && Math.hypot(pt.x - ptr.startX, pt.y - ptr.startY) > 3) ptr.moved = true;
      if (!ptr.hit) {
        state.camera.tx += dx;
        state.camera.ty += dy;
        state.viewReady = true;
        requestDraw();
      }
      ptr.lastX = pt.x;
      ptr.lastY = pt.y;
      tooltip.hidden = true;
      return;
    }
    const hit = nodeAt(pt.x, pt.y);
    if (hit !== state.hover) {
      state.hover = hit;
      canvas.classList.toggle('pointing', !!hit);
      updateTooltip();
      requestDraw();
    } else if (hit) {
      updateTooltip();
    }
    if (hit) placeTooltip(pt.x, pt.y);
    else tooltip.hidden = true;
  }

  function onPointerUp(ev) {
    const ptr = state.pointer;
    if (!ptr || ptr.pointerId !== ev.pointerId) return;
    const pt = eventPos(ev);
    const hit = nodeAt(pt.x, pt.y);
    state.pointer = null;
    state.dragging = false;
    canvas.classList.remove('dragging');
    try { canvas.releasePointerCapture(ev.pointerId); } catch { /* ignore */ }
    if (ptr.hit && !ptr.moved && hit === ptr.hit) {
      selectNode(ptr.hit, { center: false });
    }
  }

  function onPointerCancel(ev) {
    if (state.pointer && state.pointer.pointerId === ev.pointerId) {
      state.pointer = null;
      state.dragging = false;
      canvas.classList.remove('dragging');
    }
  }

  function onPointerLeave() {
    if (state.pointer) return;
    if (state.hover) {
      state.hover = null;
      canvas.classList.remove('pointing');
      requestDraw();
    }
    tooltip.hidden = true;
  }

  function onWheel(ev) {
    ev.preventDefault();
    if (ev.ctrlKey || ev.metaKey) {
      const pt = eventPos(ev);
      const factor = Math.exp(-ev.deltaY * 0.0014);
      zoomAt(pt.x, pt.y, factor);
    } else {
      // Default wheel scrolls the canvas pane; Shift+wheel/axis scrolls
      // horizontally. The camera moves opposite to the scroll direction.
      let dx = ev.deltaX || 0;
      let dy = ev.deltaY || 0;
      if (ev.shiftKey && dx === 0) {
        dx = dy;
        dy = 0;
      }
      state.camera.tx -= dx;
      state.camera.ty -= dy;
      requestDraw();
    }
    tooltip.hidden = true;
  }

  function onDoubleClick(ev) {
    const pt = eventPos(ev);
    const hit = nodeAt(pt.x, pt.y);
    if (hit) centerOnNode(hit, Math.max(state.camera.scale, 1.0));
  }

  // ---------- selection / inspector ----------
  function ensureNodeSelectable(id) {
    const n = state.nodes.get(id);
    if (!n) return false;
    if (state.isolation === 'off') {
      if (n.group === 'naming') {
        if (!state.showAliases) return false;
        if (!state.groups.naming) state.groups.naming = true;
      } else if (!state.groups[n.group]) {
        state.groups[n.group] = true;
      }
    }
    return true;
  }

  function selectNode(id, opts) {
    const n = state.nodes.get(id);
    if (!n) return;
    if (n.group === 'naming' && !state.showAliases) return;
    if (!ensureNodeSelectable(id)) return;
    state.selected = id;
    const center = !!(opts && opts.center);
    const focused = state.isolation !== 'off' || state.linked;
    if (center) {
      relayout(focused ? 'center' : 'keep');
      centerOnNode(id, focused ? state.camera.scale : Math.max(state.camera.scale, 0.9));
    } else {
      relayout(focused ? 'center' : 'keep');
    }
  }

  function edgeDisplayLabel(e) {
    if (e.label) return e.label;
    return e.class === 'info' ? 'info' : 'data';
  }

  function effectiveNeighborEdges(id, direction) {
    const source = (direction === 'up' ? state.inAdj.get(id) : state.outAdj.get(id)) || [];
    if (!bridgeModulesActive()) return source;
    const base = source.filter((e) => state.visible.has(direction === 'up' ? e.from : e.to));
    const bridges = state.bridgeEdges.filter((b) => {
      if (direction === 'up' ? b.to !== id : b.from !== id) return false;
      if (!state.visible.has(b.from) || !state.visible.has(b.to)) return false;
      return b.modules.every((m) => !state.visible.has(m));
    });
    return base.concat(bridges);
  }

  function neighborItems(id, direction) {
    const source = effectiveNeighborEdges(id, direction);
    const items = [];
    const seen = new Set();
    for (const e of source || []) {
      if (!edgeMatchesView(e)) continue;
      const otherId = direction === 'up' ? e.from : e.to;
      const other = state.nodes.get(otherId);
      if (!other) continue;
      const key = `${otherId}|${e.label || ''}|${e.class}`;
      if (seen.has(key)) continue;
      seen.add(key);
      items.push({ edge: e, node: other });
    }
    items.sort((a, b) => {
      const la = (a.node.label || '').toLowerCase();
      const lb = (b.node.label || '').toLowerCase();
      if (la !== lb) return la < lb ? -1 : 1;
      return a.node.id < b.node.id ? -1 : 1;
    });
    return items;
  }

  function prettyKey(k) {
    return String(k || '').replace(/_/g, ' ');
  }

  function isLogUnit(n) {
    return !!n && n.group === 'services' && (n.kind === 'service' || n.kind === 'socket');
  }

  function openFDNodesForNode(n) {
    if (!n) return [];
    const ids = new Set();
    const seenProc = new Set();
    const visitProc = (pid) => {
      if (!pid || seenProc.has(pid)) return;
      seenProc.add(pid);
      for (const e of state.outAdj.get(pid) || []) {
        if (e.kind === 'process-fd') {
          const fd = state.nodes.get(e.to);
          if (fd && fd.kind === 'fd') ids.add(fd.id);
        }
      }
      for (const e of state.outAdj.get(pid) || []) {
        if (e.kind === 'process-tree') visitProc(e.to);
      }
    };
    if (n.kind === 'process') {
      visitProc(n.id);
    } else if (n.kind === 'service' || n.kind === 'scope' || n.kind === 'container') {
      for (const e of state.outAdj.get(n.id) || []) {
        if (e.kind === 'process-service' || e.kind === 'container-process') visitProc(e.to);
      }
    }
    return [...ids].map((id) => state.nodes.get(id)).filter((f) => f && f.kind === 'fd').sort((a, b) => {
      const aa = a.attrs || {};
      const bb = b.attrs || {};
      const pa = parseInt(aa.pid || '0', 10);
      const pb = parseInt(bb.pid || '0', 10);
      if (pa !== pb) return pa - pb;
      const pla = String(aa.path || '').toLowerCase();
      const plb = String(bb.path || '').toLowerCase();
      if (pla !== plb) return pla < plb ? -1 : 1;
      return parseInt(aa.fd || '0', 10) - parseInt(bb.fd || '0', 10);
    });
  }

  function packageDependencies(n) {
    if (!n || n.kind !== 'package') return [];
    const seen = new Set();
    const out = [];
    for (const e of state.inAdj.get(n.id) || []) {
      if (!e || e.kind !== 'package-dep') continue;
      const dep = state.nodes.get(e.from);
      if (!dep || dep.id === n.id || seen.has(dep.id)) continue;
      seen.add(dep.id);
      out.push(dep);
    }
    if (!out.length && n.attrs && n.attrs.depends) {
      for (const raw of String(n.attrs.depends).split(',')) {
        const name = raw.trim();
        if (!name) continue;
        const hits = [];
        for (const t of state.nodes.values()) {
          if (t.id === n.id || t.kind !== 'package' || t.label !== name) continue;
          if (n.attrs.manager && t.attrs && t.attrs.manager !== n.attrs.manager) continue;
          hits.push(t);
        }
        if (hits.length === 1 && !seen.has(hits[0].id)) {
          seen.add(hits[0].id);
          out.push(hits[0]);
        }
      }
    }
    out.sort((a, b) => {
      const la = String(a.label || '').toLowerCase();
      const lb = String(b.label || '').toLowerCase();
      if (la !== lb) return la < lb ? -1 : 1;
      return a.id < b.id ? -1 : 1;
    });
    return out;
  }

  function packageContentsForNode(n) {
    if (!n || !n.attrs || !n.attrs.contents) return [];
    const raw = String(n.attrs.contents);
    const paths = [];
    const seen = new Set();
    for (const line of raw.split('\n')) {
      const p = line.trim();
      if (!p || seen.has(p)) continue;
      seen.add(p);
      paths.push(p);
    }
    const mounts = [];
    for (const t of state.nodes.values()) {
      if (!t || t.group !== 'filesystem' || t.kind !== 'mount') continue;
      let mp = String((t.attrs && t.attrs.mountpoint) || t.label || '').trim();
      if (!mp) continue;
      if (mp !== '/') mp = mp.replace(/\/+$/, '');
      mounts.push({ mp, node: t });
    }
    mounts.sort((a, b) => {
      if (a.mp.length !== b.mp.length) return b.mp.length - a.mp.length;
      return a.node.id < b.node.id ? -1 : 1;
    });
    const targetFor = (p) => {
      for (const m of mounts) {
        if (m.mp === '/') { if (p.startsWith('/')) return m.node; continue; }
        if (p === m.mp || p.startsWith(m.mp + '/')) return m.node;
      }
      return null;
    };
    return paths.map((p) => ({ path: p, target: targetFor(p) }));
  }

  function attrLinkTargetFor(n, key, value) {
    if (!n || value === undefined || value === null) return null;
    const raw = String(value).trim();
    if (!raw || raw === '-' || raw.toLowerCase() === 'n/a' || raw.toLowerCase() === 'none' || /[\n\r]/.test(raw)) return null;
    const byId = (id) => {
      const t = state.nodes.get(id);
      return t && t.id !== n.id ? t : null;
    };
    const direct = byId(raw);
    if (direct) return direct;
    const k = String(key || '').toLowerCase();
    const unique = (filter) => {
      let found = null;
      for (const t of state.nodes.values()) {
        if (!t || t.id === n.id || !filter(t)) continue;
        if (found && found.id !== t.id) return null;
        found = t;
      }
      return found;
    };
    const isDerived = (t) => t.kind === 'fd' || t.kind === 'alias';
    const attrMatch = (t, keys) => {
      const a = t.attrs || {};
      return keys.some((f) => a[f] !== undefined && a[f] !== null && a[f] !== '' && String(a[f]) === raw);
    };
    const singleToken = !/[\s,]/.test(raw);
    const unitRef = () => (singleToken ? byId('unit:' + raw) : null);
    const edgeTarget = (kind) => {
      let found = null;
      for (const e of state.edges || []) {
        if (!e || e.kind !== kind) continue;
        let other = null;
        if (e.from === n.id) other = e.to;
        else if (e.to === n.id) other = e.from;
        else continue;
        const t = byId(other);
        if (!t) continue;
        if (found && found.id !== t.id) return null;
        found = t;
      }
      return found;
    };
    const mounting = () => {
      if (raw.includes(',')) return null;
      return unique((t) => t.kind === 'mount' && ((t.attrs && t.attrs.mountpoint === raw) || t.label === raw));
    };
    const devicePath = () => {
      if (!raw.startsWith('/')) return null;
      return unique((t) => {
        if (isDerived(t)) return false;
        if (!['storage', 'hardware', 'tty', 'virtualization', 'audio'].includes(t.group)) return false;
        return (t.attrs && t.attrs.dev === raw) || t.label === raw;
      });
    };
    const moduleRef = () => {
      if (!singleToken) return null;
      return unique((t) => t.kind === 'module' && (t.label === raw || (t.attrs && t.attrs.module === raw)));
    };
    const listeningUnit = () => unique((t) => t.group === 'services' && t.kind === 'socket' &&
      attrMatch(t, ['listen', 'listen_stream', 'listen_datagram', 'listen_fifo', 'listen_netlink', 'listen_special']));
    const socketPath = () => unique((t) => t.kind === 'netsocket' && t.attrs && t.attrs.path === raw);
    const storageName = () => unique((t) => {
      if (isDerived(t) || t.group !== 'storage') return false;
      if (t.label === raw || (t.attrs && (t.attrs.kernel === raw || t.attrs.dev_name === raw))) return true;
      return !!(t.attrs && t.attrs.dev && String(t.attrs.dev).replace(/^\/dev\//, '') === raw);
    });

    // Open-file descriptors carry denormalized mount/filesystem/device values.
    // Their owning graph edges are authoritative and avoid ambiguity with other
    // descriptors sharing the same mountpoint or backing device.
    if (n.kind === 'fd') {
      if (k === 'mountpoint') { const t = edgeTarget('fd-mount'); if (t) return t; }
      if (k === 'filesystem') { const t = edgeTarget('fd-fs'); if (t) return t; }
      if (k === 'device') { const t = edgeTarget('fd-device'); if (t) return t; }
    }

    if (['ppid', 'parent_pid', 'pid', 'owner_pid', 'main_pid', 'netlink_pid'].includes(k)) {
      return /^\d+$/.test(raw) ? byId('proc:' + raw) : null;
    }
    if (['systemd_unit', 'unit_name', 'activates', 'triggered_by', 'triggers',
      'service', 'unit', 'after', 'before', 'wants', 'requires', 'wanted_by',
      'required_by', 'binds_to', 'conflicts', 'also', 'part_of', 'on_failure', 'on_success'].includes(k)) {
      return unitRef();
    }
    if (k === 'target') return byId(raw) || unitRef();
    if (k === 'vg') return byId('vg:' + raw) || unique((x) => x.kind === 'lvm-vg' && (x.label === raw || (x.attrs && x.attrs.vg === raw)));
    if (['module', 'driver', 'depends', 'modules', 'used_by'].includes(k)) return moduleRef();
    if (k === 'peer') return unique((x) => x.group === 'network' && (x.label === raw || (x.attrs && x.attrs.peer === raw)));
    if (k === 'master') return unique((x) => x.kind === 'netdev' && (x.label === raw || x.id === 'net:' + raw));
    if (k === 'netns') return unique((x) => x.kind === 'netns' && (x.label === raw || (x.attrs && x.attrs.dev === raw)));
    if (k === 'device' || k === 'dev') {
      const t = devicePath();
      if (t) return t;
      if (k === 'dev' && raw.includes(':')) {
        return unique((x) => x.group === 'filesystem' && x.kind === 'fs' && x.attrs && x.attrs.dev === raw);
      }
      return null;
    }
    if (k === 'device_node') return unique((x) => x.kind === 'chardev' && x.attrs && x.attrs.major_minor === raw);
    if (k === 'filesystem') return unique((x) => x.kind === 'fs' && (x.label === raw || (x.attrs && x.attrs.fstype === raw)));
    if (['mountpoint', 'mountpoints', 'where', 'automount_where'].includes(k)) return mounting();
    if (k === 'listen') return socketPath() || listeningUnit();
    if (k === 'path') {
      const t = listeningUnit() || socketPath();
      if (t) return t;
    }
    if (['source', 'filename', 'what', 'root'].includes(k)) {
      if (!raw.startsWith('/')) return null;
      return mounting() || devicePath();
    }
    if (['slaves', 'pvs', 'holders', 'lvs', 'members', 'devices'].includes(k)) return storageName();

    // Generic exact reference matching across canonical identity/path attrs.
    // Skip derived nodes (FD rows and alias entries) because they repeat
    // denormalized values such as mountpoint/device and would make almost every
    // shared reference look ambiguous.
    if (!singleToken && !raw.startsWith('/')) return null;
    if (/^\d+$/.test(raw)) return null;
    const identityAttrs = [
      'dev', 'device', 'path', 'sysfs', 'mountpoint', 'where', 'what',
      'unit', 'fragment_path', 'backing_file', 'uuid', 'partuuid', 'wwid',
      'kernel', 'dev_name', 'dm_name', 'dm_uuid', 'usb_name', 'platform_name',
      'major_minor', 'address', 'listen', 'listen_stream', 'listen_datagram',
      'listen_fifo', 'listen_netlink', 'listen_special', 'target', 'module', 'alias',
    ];
    return unique((x) => {
      if (isDerived(x)) return false;
      if (raw.startsWith('/')) {
        return x.id === raw || x.label === raw || attrMatch(x, ['path', 'mountpoint', 'where', 'what', 'source', 'listen', 'listen_stream', 'listen_datagram', 'listen_fifo', 'listen_special', 'fragment_path', 'backing_file', 'dev']);
      }
      return x.id === raw || x.label === raw || attrMatch(x, identityAttrs);
    });
  }

  function renderInspector() {
    const id = state.selected;
    const n = id ? state.nodes.get(id) : null;
    if (!n) {
      inspEmpty.hidden = false;
      inspBody.hidden = true;
      return;
    }
    inspEmpty.hidden = true;
    inspBody.hidden = false;
    inspBody.replaceChildren();
    const color = groupColor(n.group);

    const head = el('div', 'insp-head');
    const glyph = el('div', 'insp-glyph', glyphFor(n.kind));
    glyph.style.setProperty('--group-color', color);
    head.appendChild(glyph);
    const titleWrap = el('div', 'insp-title-wrap');
    titleWrap.appendChild(el('h2', 'insp-title', n.label || n.id));
    const secondary = nodeSecondary(n);
    if (secondary && secondary !== n.label && secondary !== n.kind) {
      titleWrap.appendChild(el('div', 'insp-subtitle', secondary));
    }
    titleWrap.appendChild(el('div', 'insp-id', n.id));
    head.appendChild(titleWrap);
    inspBody.appendChild(head);

    const badges = el('div', 'badge-row');
    const gBadge = el('span', 'badge group', groupTitle(n.group));
    gBadge.style.setProperty('--group-color', color);
    badges.appendChild(gBadge);
    badges.appendChild(el('span', 'badge', n.kind || 'object'));
    if (n.status) {
      const cls = statusClass(n.status);
      badges.appendChild(el('span', 'badge status' + (cls === 'bad' ? ' bad' : cls === '' ? ' off' : ''), n.status));
    }
    const flowCount = (state.inAdj.get(id) || []).length + (state.outAdj.get(id) || []).length;
    badges.appendChild(el('span', 'badge', plural(flowCount, 'flow')));
    inspBody.appendChild(badges);

    const actions = el('div', 'insp-actions');
    const centerBtn = el('button', 'btn', 'Center');
    centerBtn.type = 'button';
    centerBtn.title = 'Center the view on this object';
    centerBtn.addEventListener('click', () => centerOnNode(id, Math.max(state.camera.scale, 0.95)));
    actions.appendChild(centerBtn);

    if (isLogUnit(n)) {
      const journalBtn = el('button', 'btn', 'Journal (J)');
      journalBtn.type = 'button';
      journalBtn.title = 'Open journalctl output for this systemd unit (J)';
      journalBtn.addEventListener('click', () => openLog('journal', id));
      actions.appendChild(journalBtn);

      const syslogBtn = el('button', 'btn', 'Syslog (S)');
      syslogBtn.type = 'button';
      syslogBtn.title = 'Scan syslog for lines relevant to this systemd unit (S)';
      syslogBtn.addEventListener('click', () => openLog('syslog', id));
      actions.appendChild(syslogBtn);
    }

    const linkedBtn = el('button', 'btn toggle' + (state.linked ? ' active' : ''), 'Linked');
    linkedBtn.type = 'button';
    linkedBtn.title = 'Keep this object and its full relevant closure visible';
    linkedBtn.addEventListener('click', toggleLinked);
    actions.appendChild(linkedBtn);

    const isoBtn = el('button', 'btn', state.isolation === 'off' ? 'Isolate' : 'Isolated: ' + isoTitle(state.isolation));
    isoBtn.type = 'button';
    isoBtn.title = 'Toggle Direct isolation for this object';
    isoBtn.addEventListener('click', () => {
      if (state.isolation === 'off') setIsolation('direct');
      else setIsolation('off');
    });
    actions.appendChild(isoBtn);

    const copyBtn = el('button', 'btn ghost', 'Copy ID');
    copyBtn.type = 'button';
    copyBtn.addEventListener('click', async () => {
      try {
        await navigator.clipboard.writeText(id);
        copyBtn.textContent = 'Copied';
        setTimeout(() => { copyBtn.textContent = 'Copy ID'; }, 1200);
      } catch { /* clipboard unavailable */ }
    });
    actions.appendChild(copyBtn);
    inspBody.appendChild(actions);

    // Attributes
    const attrSection = el('section', 'insp-section');
    const attrHead = el('h3');
    attrHead.appendChild(el('span', '', 'Attributes'));
    const keys = Object.keys(n.attrs || {}).filter((k) => !(n.kind === 'package' && (k === 'contents' || k === 'depends'))).sort();
    attrHead.appendChild(el('span', 'n', String(keys.length)));
    attrSection.appendChild(attrHead);
    if (!keys.length) {
      attrSection.appendChild(el('div', 'flow-empty', 'No additional attributes.'));
    } else {
      const table = el('table', 'attr-table');
      for (const k of keys) {
        const tr = el('tr');
        const display = attrDisplayName(k);
        tr.appendChild(el('td', 'k', display));
        tr.addEventListener('contextmenu', (ev) => {
          ev.preventDefault();
          ev.stopPropagation();
          openFilterMenu(ev.clientX, ev.clientY, `attr:${k}`, display, String(n.attrs[k]));
        });
        const valCell = el('td', 'v');
        const target = attrLinkTargetFor(n, k, n.attrs[k]);
        if (target) {
          const link = el('button', 'attr-link', n.attrs[k]);
          link.type = 'button';
          const tip = `Open ${target.label || target.id} (${target.kind || 'object'} · ${target.id})`;
          link.title = tip;
          link.addEventListener('click', (ev) => {
            ev.stopPropagation();
            selectNode(target.id, { center: true });
          });
          valCell.appendChild(link);
          tr.classList.add('attr-link-row');
          tr.title = tip;
          tr.addEventListener('click', () => selectNode(target.id, { center: true }));
        } else {
          valCell.textContent = String(n.attrs[k]);
        }
        tr.appendChild(valCell);
        tr.title = tr.title ? `${tr.title} · right-click to filter` : 'Right-click to whitelist/blacklist this attribute';
        table.appendChild(tr);
      }
      attrSection.appendChild(table);
    }
    inspBody.appendChild(attrSection);

    if (n.kind === 'package') {
      const deps = packageDependencies(n);
      if (deps.length) {
        const depSection = el('section', 'insp-section');
        const depHead = el('h3');
        depHead.appendChild(el('span', '', 'Package dependencies'));
        depHead.appendChild(el('span', 'n', `${deps.length} · click to inspect`));
        depSection.appendChild(depHead);
        const depList = el('div', 'flow-list');
        for (const dep of deps) {
          const btn = el('button', 'flow-item');
          btn.type = 'button';
          btn.title = `Jump to dependency package ${dep.label || dep.id}`;
          const dot = el('span', 'flow-dot');
          dot.style.background = groupColor(dep.group);
          btn.appendChild(dot);
          const main = el('span', 'flow-main');
          main.appendChild(el('span', 'flow-label', dep.label || dep.id));
          main.appendChild(el('span', 'flow-sub', `${dep.kind || 'package'} · ${dep.id}`));
          btn.appendChild(main);
          btn.addEventListener('click', () => selectNode(dep.id, { center: true }));
          depList.appendChild(btn);
        }
        depSection.appendChild(depList);
        inspBody.appendChild(depSection);
      }
      const contents = packageContentsForNode(n);
      if (contents.length) {
        const total = parseInt(String(n.attrs && n.attrs.contents_count || contents.length), 10) || contents.length;
        const truncated = !!(n.attrs && n.attrs.contents_truncated === 'yes');
        const contentSection = el('section', 'insp-section');
        const contentHead = el('h3');
        contentHead.appendChild(el('span', '', 'Package contents'));
        const note = truncated ? `${contents.length} of ${total} · click to inspect mount` : `${total} · click to inspect mount`;
        contentHead.appendChild(el('span', 'n', note));
        contentSection.appendChild(contentHead);
        const contentList = el('div', 'flow-list');
        for (const c of contents) {
          const row = el(c.target ? 'button' : 'div', 'flow-item');
          if (c.target) row.type = 'button';
          row.title = c.target
            ? `${c.path} — hosted on mount ${c.target.label || c.target.id}; click to inspect mount`
            : `${c.path} (no matching mount node)`;
          const dot = el('span', 'flow-dot');
          dot.style.background = groupColor(c.target ? c.target.group : 'packages');
          row.appendChild(dot);
          const main = el('span', 'flow-main');
          main.appendChild(el('span', 'flow-label', c.path));
          main.appendChild(el('span', 'flow-sub', c.target ? `mount ${c.target.label || c.target.id}` : 'no matching mount'));
          row.appendChild(main);
          if (c.target) row.addEventListener('click', () => selectNode(c.target.id, { center: true }));
          contentList.appendChild(row);
        }
        contentSection.appendChild(contentList);
        inspBody.appendChild(contentSection);
      }
    }

    const openFDs = openFDNodesForNode(n);
    if (openFDs.length) {
      const fdSection = el('section', 'insp-section');
      const fdHead = el('h3');
      fdHead.appendChild(el('span', '', 'Open file descriptors'));
      fdHead.appendChild(el('span', 'n', `${openFDs.length} · click to explore`));
      fdSection.appendChild(fdHead);
      const fdList = el('div', 'flow-list');
      for (const fd of openFDs) {
        const fa = fd.attrs || {};
        const fdBtn = el('button', 'flow-item');
        fdBtn.type = 'button';
        fdBtn.title = `Inspect open file descriptor ${fa.fd || ''} (${fa.path || ''}) — size, location and filesystem/device dependencies`;
        const dot = el('span', 'flow-dot');
        dot.style.background = groupColor(fd.group);
        fdBtn.appendChild(dot);
        const fdMain = el('span', 'flow-main');
        const del = fa.deleted === 'yes' ? ' (deleted)' : '';
        fdMain.appendChild(el('span', 'flow-label', `fd ${fa.fd || '?'} · ${fa.path || ''}${del}`));
        const fdMeta = [fa.type || 'file'];
        if (fa.size) fdMeta.push(fa.size);
        if (fa.mountpoint) fdMeta.push(fa.mountpoint);
        if (fa.filesystem) fdMeta.push(fa.filesystem);
        if (fa.device) fdMeta.push(fa.device);
        fdMain.appendChild(el('span', 'flow-sub', fdMeta.join(' · ')));
        fdBtn.appendChild(fdMain);
        fdBtn.addEventListener('click', () => selectNode(fd.id, { center: true }));
        fdList.appendChild(fdBtn);
      }
      fdSection.appendChild(fdList);
      inspBody.appendChild(fdSection);
    }

    appendNeighborSection('Upstream', 'up', id);
    appendNeighborSection('Downstream', 'down', id);
  }

  function appendNeighborSection(title, direction, id) {
    const items = neighborItems(id, direction);
    const section = el('section', 'insp-section');
    const h = el('h3');
    h.appendChild(el('span', '', title));
    h.appendChild(el('span', 'n', `${items.length} · ${flowTitle(state.flow)}`));
    section.appendChild(h);
    if (!items.length) {
      section.appendChild(el('div', 'flow-empty', `No ${direction === 'up' ? 'upstream' : 'downstream'} flows in this lens.`));
      inspBody.appendChild(section);
      return;
    }
    const list = el('div', 'flow-list');
    for (const item of items) {
      const other = item.node;
      const e = item.edge;
      const btn = el('button', 'flow-item');
      btn.type = 'button';
      btn.title = `Select ${other.label || other.id}`;
      const dot = el('span', 'flow-dot');
      dot.style.background = groupColor(other.group);
      btn.appendChild(dot);
      const main = el('span', 'flow-main');
      main.appendChild(el('span', 'flow-label', other.label || other.id));
      main.appendChild(el('span', 'flow-sub', `${other.kind || 'object'} · ${other.id}`));
      btn.appendChild(main);
      btn.appendChild(el('span', 'flow-edge', edgeDisplayLabel(e)));
      btn.addEventListener('click', () => selectNode(other.id, { center: true }));
      list.appendChild(btn);
    }
    section.appendChild(list);
    inspBody.appendChild(section);
  }

  // ---------- toolbar / chips / search ----------
  function flowTitle(f) {
    return f === 'data' ? 'Data' : f === 'info' ? 'Info' : 'All';
  }

  function isoTitle(v) {
    switch (v) {
      case 'related': return 'Related';
      case 'direct': return 'Direct';
      case 'deps': return 'Dependencies';
      case 'only': return 'Only selected';
      default: return 'Off';
    }
  }

  function syncControls() {
    for (const b of $('flow-seg').querySelectorAll('button')) {
      b.classList.toggle('active', b.dataset.flow === state.flow);
    }
    $('btn-linked').classList.toggle('active', state.linked);
    isoSelect.value = state.isolation;
    spacingInput.value = String(state.spacing);
  }

  function setFlow(f) {
    if (!['all', 'data', 'info'].includes(f) || f === state.flow) return;
    state.flow = f;
    syncControls();
    relayout(state.linked || state.isolation !== 'off' ? 'fit' : 'keep');
  }

  function toggleLinked() {
    state.linked = !state.linked;
    syncControls();
    relayout('fit');
  }

  function setIsolation(value) {
    if (!['off', 'related', 'direct', 'deps', 'only'].includes(value)) return;
    if (value !== 'off') state.lastIsolation = value;
    state.isolation = value;
    syncControls();
    relayout('fit');
  }

  function allGroupsEnabled() {
    const groups = (state.meta && state.meta.groups) || [];
    return groups.length > 0 && groups.every((g) => !!state.groups[g.id]);
  }

  function toggleAllGroups() {
    if (state.isolation !== 'off') return;
    const groups = (state.meta && state.meta.groups) || [];
    const enable = !allGroupsEnabled();
    for (const g of groups) state.groups[g.id] = enable;
    relayout('fit');
  }

  function buildChips() {
    chipsEl.replaceChildren();
    const groups = (state.meta && state.meta.groups) || [];
    if (groups.length) {
      const all = el('button', 'chip');
      all.type = 'button';
      all.dataset.group = '*';
      all.style.setProperty('--chip-color', '#94a3b8');
      all.title = 'Enable or disable every system/group';
      all.appendChild(el('span', 'dot'));
      all.appendChild(el('span', '', 'All'));
      all.appendChild(el('span', 'count', String((state.meta && state.meta.nodes) || state.nodes.size || 0)));
      all.addEventListener('click', toggleAllGroups);
      chipsEl.appendChild(all);
    }
    for (const g of groups) {
      if (g.id === 'naming' && !state.showAliases) continue;
      if (!g.count) continue;
      const b = el('button', 'chip');
      b.type = 'button';
      b.dataset.group = g.id;
      b.style.setProperty('--chip-color', g.color);
      b.title = `${g.title} (${plural(g.count, 'object')})`;
      b.appendChild(el('span', 'dot'));
      b.appendChild(el('span', '', g.title));
      b.appendChild(el('span', 'count', String(g.count)));
      b.addEventListener('click', () => {
        if (state.isolation !== 'off') return;
        state.groups[g.id] = !state.groups[g.id];
        relayout('fit');
      });
      chipsEl.appendChild(b);
    }
    const note = el('span', 'chip-note', 'Isolation active — chips suspended');
    note.hidden = true;
    chipsEl.appendChild(note);
    state.chipsNote = note;
    state.chipsBuilt = true;
  }

  function syncChips() {
    if (!state.chipsBuilt) return;
    const suspended = state.isolation !== 'off';
    const allOn = allGroupsEnabled();
    for (const b of chipsEl.querySelectorAll('.chip')) {
      const g = b.dataset.group;
      const on = g === '*' ? allOn : !!state.groups[g];
      b.classList.toggle('on', on);
      b.classList.toggle('suspended', suspended);
      b.setAttribute('aria-pressed', on ? 'true' : 'false');
    }
    if (state.chipsNote) state.chipsNote.hidden = !suspended;
  }

  let statusFlash = '';
  let statusFlashTimer = 0;
  function flashStatus(msg) {
    statusFlash = msg;
    updateStatus();
    clearTimeout(statusFlashTimer);
    statusFlashTimer = setTimeout(() => {
      statusFlash = '';
      updateStatus();
    }, 4000);
  }

  function nodeLimitSummary() {
    const info = state.limitInfo || { total: 0, shown: 0, hidden: 0, limit: 0 };
    if (info.hidden > 0) {
      return `${info.shown} of ${info.total} objects shown (${info.hidden} hidden by limit)`;
    }
    if (state.nodeLimit < 0) {
      return `all ${info.total} objects shown (limit off)`;
    }
    return `${info.shown} of ${info.total} objects shown (limit ${info.limit})`;
  }

  function setNodeLimit(limit) {
    state.nodeLimit = limit;
    relayout('fit');
  }

  function expandNodeLimit() {
    if (state.nodeLimit < 0) {
      flashStatus('Already showing all objects in this view (limit is off).');
      return;
    }
    if (state.limitInfo.hidden <= 0) {
      flashStatus('All objects in this view are already shown.');
      return;
    }
    const next = nextNodeLimit(state.nodeLimit, state.limitInfo.total);
    setNodeLimit(next);
    if (state.limitInfo.hidden > 0) {
      flashStatus(`Node limit expanded — ${nodeLimitSummary()}. Press n for more, N for all.`);
    } else {
      flashStatus(`Node limit expanded — ${nodeLimitSummary()}. Press N to return to the automatic limit.`);
    }
  }

  function toggleNodeLimitAll() {
    if (state.nodeLimit < 0) {
      setNodeLimit(0);
      flashStatus(`Automatic node limit restored — ${nodeLimitSummary()}. Press n to expand, N to show all.`);
      return;
    }
    setNodeLimit(-1);
    flashStatus(`Node limit off — ${nodeLimitSummary()}. Press N to return to the automatic limit.`);
  }

  function syncLimitBanner() {
    if (!limitBanner) return;
    const info = state.limitInfo || { total: 0, shown: 0, hidden: 0, limit: 0 };
    if (!info.total || (state.nodeLimit === 0 && info.hidden === 0 && info.total <= DEFAULT_NODE_LIMIT)) {
      limitBanner.hidden = true;
      return;
    }
    const more = $('btn-limit-more');
    const all = $('btn-limit-all');
    const auto = $('btn-limit-auto');
    let text = '';
    if (info.hidden > 0) {
      text = `Limited · ${info.shown} of ${info.total} objects`;
      more.hidden = false;
      all.hidden = false;
      more.textContent = `+${NODE_LIMIT_STEP}`;
      auto.hidden = state.nodeLimit === 0;
    } else if (state.nodeLimit < 0) {
      text = `Showing all ${info.total} objects · limit off`;
      more.hidden = true;
      all.hidden = true;
      auto.hidden = false;
      auto.textContent = 'Auto limit';
    } else {
      text = `Node limit ${info.limit} · ${info.shown} of ${info.total} shown`;
      more.hidden = false;
      all.hidden = false;
      auto.hidden = false;
    }
    limitText.textContent = text;
    limitBanner.hidden = false;
  }

  function updateStatus() {
    if (!state.meta) return;
    syncLimitBanner();
    if (statusFlash) {
      $('status').textContent = statusFlash;
      return;
    }
    const parts = [];
    parts.push(`${state.visible.size} shown / ${state.nodes.size} objects`);
    if (state.limitInfo.hidden > 0) parts.push(`Limit: ${state.limitInfo.hidden} hidden (n expands, N all)`);
    parts.push(plural(state.visibleEdges.length, 'flow'));
    parts.push(`Flow: ${flowTitle(state.flow)}`);
    if (state.linked) parts.push('Linked');
    if (state.isolation !== 'off') parts.push(`Isolation: ${isoTitle(state.isolation)}`);
    if (state.filters.length) parts.push(`Filters: ${state.filters.length}`);
    if (state.spacing.toFixed(2) !== SPACING_DEFAULT.toFixed(2)) parts.push(`Spacing ${state.spacing.toFixed(2)}x`);
    const q = state.search.trim();
    if (q) parts.push(`Search "${q}": ${state.searchTotal} match${state.searchTotal === 1 ? '' : 'es'}`);
    if (state.selected) {
      const n = state.nodes.get(state.selected);
      if (n) parts.push(`Selected: ${n.label || n.id}`);
    }
    $('status').textContent = parts.join(' · ');
  }

  function runSearch() {
    const q = state.search.trim().toLowerCase();
    if (!q) {
      state.searchMatches = [];
      state.searchTotal = 0;
      state.searchIndex = 0;
      searchResults.hidden = true;
      searchResults.replaceChildren();
      updateStatus();
      requestDraw();
      return;
    }
    const scored = [];
    for (const n of state.nodes.values()) {
      if (n.group === 'naming' && !state.showAliases) continue;
      const hay = state.haystack.get(n.id) || '';
      if (!hay.includes(q)) continue;
      const label = (n.label || '').toLowerCase();
      const id = (n.id || '').toLowerCase();
      let score = 3;
      if (id === q || label === q) score = 0;
      else if (label.startsWith(q) || id.startsWith(q)) score = 1;
      else if (label.includes(q) || id.includes(q)) score = 2;
      scored.push({ n, score });
    }
    scored.sort((a, b) => {
      if (a.score !== b.score) return a.score - b.score;
      const la = (a.n.label || '').toLowerCase();
      const lb = (b.n.label || '').toLowerCase();
      if (la !== lb) return la < lb ? -1 : 1;
      return a.n.id < b.n.id ? -1 : 1;
    });
    state.searchTotal = scored.length;
    state.searchMatches = scored.slice(0, 40).map((x) => x.n);
    state.searchIndex = clamp(state.searchIndex, 0, Math.max(0, state.searchMatches.length - 1));
    renderSearchResults();
    updateStatus();
    requestDraw();
  }

  function renderSearchResults() {
    const q = state.search.trim();
    if (!q) {
      searchResults.hidden = true;
      return;
    }
    searchResults.replaceChildren();
    if (!state.searchMatches.length) {
      searchResults.appendChild(el('div', 'sr-empty', `No objects match “${q}”.`));
    } else {
      state.searchMatches.forEach((n, i) => {
        const b = el('button', i === state.searchIndex ? 'sel' : '');
        b.type = 'button';
        b.dataset.index = String(i);
        const color = groupColor(n.group);
        const glyph = el('span', 'sr-glyph', glyphFor(n.kind));
        glyph.style.color = color;
        glyph.style.background = rgba(color, 0.14);
        b.appendChild(glyph);
        const main = el('span', 'sr-main');
        main.appendChild(el('span', 'sr-label', n.label || n.id));
        main.appendChild(el('span', 'sr-sub', `${n.kind || 'object'} · ${groupTitle(n.group)} · ${n.id}`));
        b.appendChild(main);
        b.addEventListener('click', () => chooseSearchResult(i));
        searchResults.appendChild(b);
      });
      if (state.searchTotal > state.searchMatches.length) {
        searchResults.appendChild(el('div', 'sr-empty', `… and ${state.searchTotal - state.searchMatches.length} more match${state.searchTotal - state.searchMatches.length === 1 ? '' : 'es'}`));
      }
    }
    state.searchOpen = true;
    searchResults.hidden = false;
  }

  function chooseSearchResult(index) {
    const n = state.searchMatches[index];
    if (!n) return;
    state.searchIndex = index;
    state.searchOpen = false;
    searchResults.hidden = true;
    searchInput.blur();
    selectNode(n.id, { center: true });
  }

  function clearSearch() {
    state.search = '';
    state.searchMatches = [];
    state.searchTotal = 0;
    state.searchIndex = 0;
    searchInput.value = '';
    searchResults.hidden = true;
    searchResults.replaceChildren();
    updateStatus();
    requestDraw();
  }

  function moveSearchSelection(delta) {
    if (!state.searchMatches.length) return;
    const n = state.searchMatches.length;
    state.searchIndex = (state.searchIndex + delta + n) % n;
    if (!state.searchOpen) {
      state.searchOpen = true;
      searchResults.hidden = false;
    }
    renderSearchResults();
    const sel = searchResults.querySelector('button.sel');
    if (sel) sel.scrollIntoView({ block: 'nearest' });
  }

  // ---------- journal / syslog pager ----------
  async function openLog(kind, id) {
    const n = state.nodes.get(id || state.selected);
    const label = kind === 'syslog' ? 'Syslog scan' : 'Journal';
    if (!n) {
      flashStatus(`${label}: select a systemd service or socket unit first.`);
      return;
    }
    if (!isLogUnit(n)) {
      flashStatus(`${label} is available for systemd service or socket units only — select one in Services first.`);
      return;
    }
    state.logOpen = true;
    state.logKind = kind;
    const seq = ++state.logSeq;
    logTitle.textContent = kind === 'syslog' ? 'Syslog scan' : 'Journal';
    logSubtitle.textContent = `${n.label || n.id} · loading…`;
    logText.textContent = 'Loading…';
    logModal.hidden = false;
    try {
      const res = await fetch(`/api/logs?kind=${encodeURIComponent(kind)}&id=${encodeURIComponent(n.id)}`, {
        credentials: 'same-origin',
      });
      if (res.status === 401) {
        window.location.href = '/login';
        return;
      }
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();
      if (seq !== state.logSeq) return;
      logTitle.textContent = data.title || (kind === 'syslog' ? 'Syslog scan' : 'Journal');
      logSubtitle.textContent = data.subtitle || (n.label || n.id);
      logText.textContent = data.content || '(empty)';
      logText.scrollTop = 0;
    } catch (err) {
      if (seq === state.logSeq) logText.textContent = `Could not load logs: ${err.message}`;
    }
  }

  function closeLog() {
    state.logSeq++;
    state.logOpen = false;
    logModal.hidden = true;
  }

  // ---------- field filters ----------
  function updateFilterUI() {
    const btn = $('btn-filters');
    if (btn) btn.textContent = state.filters.length ? `Filters (${state.filters.length})` : 'Filters';
  }

  function addFilter(f) {
    if (!f || !f.field || !String(f.value || '').trim()) return;
    const exists = state.filters.some((old) => old.field === f.field && old.whitelist === f.whitelist && String(old.value).trim().toLowerCase() === String(f.value).trim().toLowerCase());
    if (!exists) state.filters.push(f);
    updateFilterUI();
    relayout('fit');
    updateStatus();
  }

  function toggleFilterMode(idx) {
    if (idx < 0 || idx >= state.filters.length) return;
    state.filters[idx].whitelist = !state.filters[idx].whitelist;
    if (state.filterEditorOpen) renderFilterEditor();
    updateFilterUI();
    relayout('fit');
    updateStatus();
  }

  function removeFilter(idx) {
    if (idx < 0 || idx >= state.filters.length) return;
    state.filters.splice(idx, 1);
    if (state.filterEditorSel >= state.filters.length) state.filterEditorSel = Math.max(0, state.filters.length - 1);
    if (state.filterEditorOpen) renderFilterEditor();
    updateFilterUI();
    relayout('fit');
    updateStatus();
  }

  function clearFilters() {
    if (!state.filters.length) return;
    state.filters = [];
    state.filterEditorSel = 0;
    if (state.filterEditorOpen) renderFilterEditor();
    updateFilterUI();
    relayout('fit');
    updateStatus();
  }

  function renderFilterEditor() {
    if (!filterList) return;
    filterList.replaceChildren();
    $('btn-clear-filters').disabled = !state.filters.length;
    if (!state.filters.length) {
      filterList.appendChild(el('div', 'sr-empty', 'No active filters. Right-click an attribute in the inspector and choose Whitelist or Blacklist.'));
      return;
    }
    if (state.filterEditorSel < 0) state.filterEditorSel = 0;
    if (state.filterEditorSel >= state.filters.length) state.filterEditorSel = state.filters.length - 1;
    state.filters.forEach((f, i) => {
      const row = el('div', 'filter-item' + (i === state.filterEditorSel ? ' sel' : ''));
      row.appendChild(el('span', 'filter-badge ' + (f.whitelist ? 'w' : 'b'), f.whitelist ? 'WHITELIST' : 'BLACKLIST'));
      const toggle = el('button', 'filter-toggle', `${f.display || f.field} = ${f.value}`);
      toggle.type = 'button';
      toggle.title = 'Click to switch between whitelist and blacklist';
      toggle.addEventListener('click', () => toggleFilterMode(i));
      row.appendChild(toggle);
      const rm = el('button', 'filter-remove', '×');
      rm.type = 'button';
      rm.title = `Remove filter ${f.display || f.field} = ${f.value}`;
      rm.addEventListener('click', () => removeFilter(i));
      row.appendChild(rm);
      row.addEventListener('mouseenter', () => {
        if (state.filterEditorSel !== i) {
          state.filterEditorSel = i;
          renderFilterEditor();
        }
      });
      filterList.appendChild(row);
    });
  }

  function openFilterEditor() {
    state.filterEditorOpen = true;
    state.filterMenuItems = [];
    filterMenu.hidden = true;
    viewModal.hidden = true;
    state.viewOpen = false;
    filterModal.hidden = false;
    renderFilterEditor();
  }

  function closeFilterEditor() {
    state.filterEditorOpen = false;
    filterModal.hidden = true;
  }

  function closeFilterMenu() {
    state.filterMenuItems = [];
    filterMenu.hidden = true;
  }

  function renderFilterMenu() {
    filterMenu.replaceChildren();
    state.filterMenuItems.forEach((it, i) => {
      const b = el('button', 'ctx-item' + (it.cls ? ' ' + it.cls : ''), it.label);
      b.type = 'button';
      b.addEventListener('click', () => {
        closeFilterMenu();
        it.action();
      });
      filterMenu.appendChild(b);
    });
  }

  function openFilterMenu(x, y, field, display, value) {
    value = String(value || '').trim();
    if (!field || !value) return;
    const items = [
      {
        label: `Whitelist  ${display} = ${value}`,
        cls: 'whitelist',
        action: () => addFilter({ field, display, value, whitelist: true }),
      },
      {
        label: `Blacklist  ${display} = ${value}`,
        cls: 'blacklist',
        action: () => addFilter({ field, display, value, whitelist: false }),
      },
      { label: 'Filter editor…', cls: '', action: openFilterEditor },
      { label: `Clear all filters (${state.filters.length})`, cls: '', action: clearFilters },
    ];
    state.filterMenuItems = items;
    renderFilterMenu();
    filterMenu.hidden = false;
    const r = filterMenu.getBoundingClientRect();
    let left = x;
    let top = y;
    if (left + r.width > window.innerWidth - 8) left = window.innerWidth - r.width - 8;
    if (top + r.height > window.innerHeight - 8) top = window.innerHeight - r.height - 8;
    filterMenu.style.left = `${Math.max(8, left)}px`;
    filterMenu.style.top = `${Math.max(8, top)}px`;
  }

  function attrDisplayName(k) {
    return String(k || '').replace(/_/g, ' ').replace(/\b\w/g, (c) => c.toUpperCase());
  }

  // ---------- view selector ----------  // ---------- view selector ----------
  const VIEW_ORDER = [
    'storage', 'network', 'tty', 'filesystem', 'audio', 'hardware',
    'modules', 'naming', 'boot', 'services', 'processes',
    'virtualization', 'sockets', 'openfiles',
  ];

  function viewChoices() {
    const groups = (state.meta && state.meta.groups) || [];
    const byId = new Map(groups.map((g) => [g.id, g]));
    const seen = new Set();
    const out = [{ id: '*', title: 'All', count: (state.meta && state.meta.nodes) || state.nodes.size || 0, color: '#38bdf8' }];
    const add = (g) => {
      if (!g || seen.has(g.id)) return;
      seen.add(g.id);
      out.push({ id: g.id, title: g.title, count: g.count, color: g.color });
    };
    for (const id of VIEW_ORDER) add(byId.get(id));
    for (const g of groups) add(g);
    return out;
  }

  function activeViewID() {
    const groups = (state.meta && state.meta.groups) || [];
    const enabled = groups.filter((g) => !!state.groups[g.id]);
    if (!enabled.length) return '';
    if (enabled.length === groups.length) return '*';
    if (enabled.length === 1) return enabled[0].id;
    return '';
  }

  function renderViewList() {
    const choices = viewChoices();
    if (state.viewIndex >= choices.length) state.viewIndex = Math.max(0, choices.length - 1);
    const active = activeViewID();
    viewList.replaceChildren();
    choices.forEach((ch, i) => {
      const b = el('button', 'view-item' + (i === state.viewIndex ? ' sel' : '') + (ch.id === active ? ' active' : ''));
      b.type = 'button';
      b.style.setProperty('--view-color', ch.color || '#94a3b8');
      b.dataset.index = String(i);
      b.setAttribute('role', 'option');
      b.setAttribute('aria-selected', i === state.viewIndex ? 'true' : 'false');
      b.appendChild(el('span', 'view-dot'));
      const main = el('span', 'view-main');
      main.appendChild(el('span', 'view-title', ch.title));
      main.appendChild(el('span', 'view-meta', `${ch.count} object${ch.count === 1 ? '' : 's'}`));
      b.appendChild(main);
      if (ch.id === active) b.appendChild(el('span', 'view-current', 'current'));
      b.addEventListener('click', () => selectView(ch.id));
      viewList.appendChild(b);
    });
    const sel = viewList.querySelector('.view-item.sel');
    if (sel) sel.scrollIntoView({ block: 'nearest' });
  }

  function openViewMenu() {
    state.viewOpen = true;
    const choices = viewChoices();
    const active = activeViewID();
    const idx = choices.findIndex((c) => c.id === active);
    state.viewIndex = idx >= 0 ? idx : 0;
    viewModal.hidden = false;
    renderViewList();
  }

  function closeViewMenu() {
    state.viewOpen = false;
    viewModal.hidden = true;
  }

  function moveViewSel(delta) {
    const choices = viewChoices();
    if (!choices.length) return;
    state.viewIndex = clamp(state.viewIndex + delta, 0, choices.length - 1);
    renderViewList();
  }

  function selectView(id) {
    closeViewMenu();
    const groups = (state.meta && state.meta.groups) || [];
    for (const g of groups) {
      state.groups[g.id] = id === '*' ? true : g.id === id;
    }
    syncChips();
    relayout('fit');
    updateStatus();
  }

  // ---------- report / export ----------
  async function openReport() {
    state.reportOpen = true;
    reportModal.hidden = false;
    reportText.textContent = 'Loading report…';
    try {
      const res = await fetch('/api/report', { credentials: 'same-origin' });
      if (res.status === 401) {
        window.location.href = '/login';
        return;
      }
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      reportText.textContent = await res.text();
      reportText.scrollTop = 0;
    } catch (err) {
      reportText.textContent = `Could not load the report: ${err.message}`;
    }
  }

  function closeReport() {
    state.reportOpen = false;
    reportModal.hidden = true;
  }

  function toggleExportMenu(force) {
    const show = force !== undefined ? force : exportMenu.hidden;
    exportMenu.hidden = !show;
    $('btn-export').setAttribute('aria-expanded', show ? 'true' : 'false');
  }

  // ---------- controls wiring ----------
  function wireControls() {
    $('flow-seg').addEventListener('click', (ev) => {
      const b = ev.target.closest('button[data-flow]');
      if (b) setFlow(b.dataset.flow);
    });
    $('btn-linked').addEventListener('click', toggleLinked);
    isoSelect.addEventListener('change', () => setIsolation(isoSelect.value));

    spacingInput.addEventListener('input', () => {
      const v = parseFloat(spacingInput.value);
      if (!Number.isFinite(v)) return;
      state.spacing = clamp(v, 0.4, 2.5);
      clearTimeout(state.spacingTimer);
      state.spacingTimer = setTimeout(() => relayout('fit'), 70);
      updateStatus();
    });

    $('btn-fit').addEventListener('click', fitView);
    $('btn-zin').addEventListener('click', () => zoomCenter(1.2));
    $('btn-zout').addEventListener('click', () => zoomCenter(1 / 1.2));
    $('btn-limit-more').addEventListener('click', expandNodeLimit);
    $('btn-limit-all').addEventListener('click', toggleNodeLimitAll);
    $('btn-limit-auto').addEventListener('click', () => setNodeLimit(0));

    const closeFirstUse = () => {
      state.firstUseOpen = false;
      firstUseModal.hidden = true;
      try { localStorage.setItem('wire.firstUseSeen', '1'); } catch { /* storage unavailable */ }
    };
    $('btn-close-firstuse').addEventListener('click', closeFirstUse);
    firstUseModal.addEventListener('click', (ev) => {
      if (ev.target === firstUseModal) closeFirstUse();
    });
    $('btn-filters').addEventListener('click', openFilterEditor);
    $('btn-journal').addEventListener('click', () => openLog('journal', state.selected));
    $('btn-syslog').addEventListener('click', () => openLog('syslog', state.selected));
    $('btn-close-filters').addEventListener('click', closeFilterEditor);
    $('btn-clear-filters').addEventListener('click', clearFilters);
    filterModal.addEventListener('click', (ev) => {
      if (ev.target === filterModal) closeFilterEditor();
    });
    document.addEventListener('click', (ev) => {
      if (!ev.target.closest('#filter-menu')) closeFilterMenu();
    });
    document.addEventListener('contextmenu', (ev) => {
      if (!ev.target.closest('.attr-table')) closeFilterMenu();
    });
    $('btn-views').addEventListener('click', openViewMenu);
    $('btn-close-view').addEventListener('click', closeViewMenu);
    viewModal.addEventListener('click', (ev) => {
      if (ev.target === viewModal) closeViewMenu();
    });
    $('btn-report').addEventListener('click', openReport);
    $('btn-close-report').addEventListener('click', closeReport);
    reportModal.addEventListener('click', (ev) => {
      if (ev.target === reportModal) closeReport();
    });
    $('btn-copy-report').addEventListener('click', async () => {
      const btn = $('btn-copy-report');
      try {
        await navigator.clipboard.writeText(reportText.textContent || '');
        btn.textContent = 'Copied';
        setTimeout(() => { btn.textContent = 'Copy'; }, 1200);
      } catch { /* clipboard unavailable */ }
    });

    $('btn-close-log').addEventListener('click', closeLog);
    logModal.addEventListener('click', (ev) => {
      if (ev.target === logModal) closeLog();
    });
    $('btn-copy-log').addEventListener('click', async () => {
      const btn = $('btn-copy-log');
      try {
        await navigator.clipboard.writeText(logText.textContent || '');
        btn.textContent = 'Copied';
        setTimeout(() => { btn.textContent = 'Copy'; }, 1200);
      } catch { /* clipboard unavailable */ }
    });

    $('btn-export').addEventListener('click', (ev) => {
      ev.stopPropagation();
      toggleExportMenu();
    });
    for (const link of exportMenu.querySelectorAll('a')) {
      link.addEventListener('click', () => toggleExportMenu(false));
    }
    document.addEventListener('click', (ev) => {
      if (!ev.target.closest('.menu-wrap')) toggleExportMenu(false);
      if (!ev.target.closest('.search-wrap')) {
        state.searchOpen = false;
        searchResults.hidden = true;
      }
    });

    // Canvas events
    canvas.addEventListener('pointerdown', onPointerDown);
    canvas.addEventListener('pointermove', onPointerMove);
    canvas.addEventListener('pointerup', onPointerUp);
    canvas.addEventListener('pointercancel', onPointerCancel);
    canvas.addEventListener('pointerleave', onPointerLeave);
    canvas.addEventListener('wheel', onWheel, { passive: false });
    canvas.addEventListener('dblclick', onDoubleClick);
    canvas.addEventListener('contextmenu', (ev) => ev.preventDefault());

    // Search events
    searchInput.addEventListener('input', () => {
      state.search = searchInput.value;
      state.searchIndex = 0;
      runSearch();
    });
    searchInput.addEventListener('focus', () => {
      if (state.search.trim()) renderSearchResults();
    });
    searchInput.addEventListener('keydown', (ev) => {
      if (ev.key === 'ArrowDown') {
        ev.preventDefault();
        moveSearchSelection(1);
      } else if (ev.key === 'ArrowUp') {
        ev.preventDefault();
        moveSearchSelection(-1);
      } else if (ev.key === 'Enter') {
        ev.preventDefault();
        chooseSearchResult(state.searchIndex);
      } else if (ev.key === 'Escape') {
        ev.preventDefault();
        ev.stopPropagation();
        clearSearch();
        searchInput.blur();
      }
    });

    // Global keyboard shortcuts
    document.addEventListener('keydown', (ev) => {
      const tag = document.activeElement && document.activeElement.tagName;
      const typing = tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT';
      if (ev.key === 'Escape') {
        if (state.firstUseOpen) {
          ev.preventDefault();
          firstUseModal.hidden = true;
          state.firstUseOpen = false;
          try { localStorage.setItem('wire.firstUseSeen', '1'); } catch { /* storage unavailable */ }
          return;
        }
        if (!filterMenu.hidden || state.filterMenuItems.length) {
          ev.preventDefault();
          closeFilterMenu();
          return;
        }
        if (state.filterEditorOpen) {
          ev.preventDefault();
          closeFilterEditor();
          return;
        }
        if (state.viewOpen) {
          ev.preventDefault();
          closeViewMenu();
          return;
        }
        if (state.logOpen) {
          ev.preventDefault();
          closeLog();
          return;
        }
        if (state.reportOpen) {
          ev.preventDefault();
          closeReport();
          return;
        }
        if (state.search.trim() || state.searchOpen) {
          ev.preventDefault();
          clearSearch();
          if (typing && document.activeElement === searchInput) searchInput.blur();
          return;
        }
        if (state.isolation !== 'off') {
          ev.preventDefault();
          setIsolation('off');
          return;
        }
        if (state.linked) {
          ev.preventDefault();
          toggleLinked();
        }
        return;
      }
      if (state.filterEditorOpen) {
        if (ev.key === 'ArrowDown' || ev.key === 'j') {
          ev.preventDefault();
          state.filterEditorSel = Math.min(Math.max(0, state.filters.length - 1), state.filterEditorSel + 1);
          renderFilterEditor();
        } else if (ev.key === 'ArrowUp' || ev.key === 'k') {
          ev.preventDefault();
          state.filterEditorSel = Math.max(0, state.filterEditorSel - 1);
          renderFilterEditor();
        } else if (ev.key === 'Home') {
          ev.preventDefault();
          state.filterEditorSel = 0;
          renderFilterEditor();
        } else if (ev.key === 'End') {
          ev.preventDefault();
          state.filterEditorSel = Math.max(0, state.filters.length - 1);
          renderFilterEditor();
        } else if (ev.key === 'w' || ev.key === ' ') {
          ev.preventDefault();
          if (state.filters.length) toggleFilterMode(state.filterEditorSel);
        } else if (ev.key === 'd' || ev.key === 'Delete' || ev.key === 'Backspace' || ev.key === 'x') {
          ev.preventDefault();
          if (state.filters.length) removeFilter(state.filterEditorSel);
        } else if (ev.key === 'c') {
          ev.preventDefault();
          clearFilters();
        } else if (ev.key === 'F' || ev.key === 'f' || ev.key === 'q') {
          ev.preventDefault();
          closeFilterEditor();
        }
        return;
      }
      if (state.viewOpen) {
        if (ev.key === 'ArrowDown' || ev.key === 'j' || ev.key === 'PageDown') {
          ev.preventDefault();
          moveViewSel(ev.key === 'PageDown' ? 5 : 1);
        } else if (ev.key === 'ArrowUp' || ev.key === 'k' || ev.key === 'PageUp') {
          ev.preventDefault();
          moveViewSel(ev.key === 'PageUp' ? -5 : -1);
        } else if (ev.key === 'Home') {
          ev.preventDefault();
          state.viewIndex = 0;
          renderViewList();
        } else if (ev.key === 'End') {
          ev.preventDefault();
          state.viewIndex = Math.max(0, viewChoices().length - 1);
          renderViewList();
        } else if (ev.key === 'Enter') {
          ev.preventDefault();
          const ch = viewChoices()[state.viewIndex];
          if (ch) selectView(ch.id);
        } else if (ev.key === 'v' || ev.key === 'V' || ev.key === 'q') {
          ev.preventDefault();
          closeViewMenu();
        }
        return;
      }
      if (state.logOpen) {
        if (ev.key === 'J' || ev.key === 'j') {
          ev.preventDefault();
          openLog('journal', state.selected);
        } else if (ev.key === 'S' || ev.key === 's') {
          ev.preventDefault();
          openLog('syslog', state.selected);
        } else if (ev.key === 'PageDown' || ev.key === 'ArrowDown') {
          ev.preventDefault();
          logText.scrollBy({ top: ev.key === 'PageDown' ? logText.clientHeight - 32 : 36 });
        } else if (ev.key === 'PageUp' || ev.key === 'ArrowUp') {
          ev.preventDefault();
          logText.scrollBy({ top: ev.key === 'PageUp' ? -(logText.clientHeight - 32) : -36 });
        } else if (ev.key === 'Home') {
          ev.preventDefault();
          logText.scrollTop = 0;
        } else if (ev.key === 'End') {
          ev.preventDefault();
          logText.scrollTop = logText.scrollHeight;
        }
        return;
      }
      if (typing || state.reportOpen) return;
      switch (ev.key) {
        case '/':
          ev.preventDefault();
          searchInput.focus();
          searchInput.select();
          break;
        case 'v':
        case 'V':
          ev.preventDefault();
          openViewMenu();
          break;
        case 'n':
          ev.preventDefault();
          expandNodeLimit();
          break;
        case 'N':
          ev.preventDefault();
          toggleNodeLimitAll();
          break;
        case 'F':
        case 'Shift+F':
          ev.preventDefault();
          openFilterEditor();
          break;
        case 'J':
        case 'j':
          ev.preventDefault();
          openLog('journal', state.selected);
          break;
        case 'S':
        case 's':
          ev.preventDefault();
          openLog('syslog', state.selected);
          break;
        case 'l':
          toggleLinked();
          break;
        case 'f': {
          const idx = Math.max(0, ['all', 'data', 'info'].indexOf(state.flow));
          setFlow(['all', 'data', 'info'][(idx + 1) % 3]);
          break;
        }
        case 'i':
          if (state.isolation === 'off') setIsolation(state.lastIsolation || 'direct');
          else setIsolation('off');
          break;
        case '0':
        case 'Home':
          fitView();
          break;
        case '+':
        case '=':
          zoomCenter(1.2);
          break;
        case '-':
        case '_':
          zoomCenter(1 / 1.2);
          break;
        default:
          break;
      }
    });

    if (window.ResizeObserver) {
      new ResizeObserver(() => resizeCanvas()).observe(wrap);
    } else {
      window.addEventListener('resize', resizeCanvas);
    }
    window.addEventListener('resize', resizeCanvas);
  }

  // ---------- boot ----------
  function indexGraph(graph) {
    state.graph = graph;
    for (const n of graph.nodes || []) {
      state.nodes.set(n.id, n);
      state.outAdj.set(n.id, []);
      state.inAdj.set(n.id, []);
      const attrs = n.attrs || {};
      const parts = [n.id, n.kind, n.label, n.title, n.subtitle, n.status];
      for (const [k, v] of Object.entries(attrs)) {
        parts.push(k, v);
      }
      state.haystack.set(n.id, parts.filter(Boolean).join('\n').toLowerCase());
    }
    state.edges = (graph.edges || []).filter((e) => state.nodes.has(e.from) && state.nodes.has(e.to));
    for (const e of state.edges) {
      state.outAdj.get(e.from).push(e);
      state.inAdj.get(e.to).push(e);
    }
    state.bridgeEdges = buildModuleBridges();
  }

  function renderHeader() {
    const m = state.meta;
    $('version').textContent = m.version ? `v${m.version}` : '';
    document.title = `WIRE — ${m.hostname || 'flow map'}`;
    const sub = $('snapshot-line');
    if (m.snapshot && (m.snapshot.short || m.snapshot.commit)) {
      const s = m.snapshot;
      const subject = s.subject ? ` · ${s.subject}` : '';
      sub.textContent = `Git snapshot ${s.short || String(s.commit).slice(0, 8)}${subject}`;
      sub.title = [s.repo, s.commit, s.subject].filter(Boolean).join(' · ');
    } else {
      sub.textContent = 'Live system snapshot';
      sub.title = m.generator || '';
    }
    const bits = [];
    if (m.hostname) bits.push(m.hostname);
    if (m.os) bits.push(m.os);
    if (m.kernel) bits.push(`kernel ${m.kernel}`);
    bits.push(`uid ${m.uid} (${m.is_root ? 'root' : 'non-root'})`);
    if (m.generated_at && !m.generated_at.startsWith('0001-')) {
      const d = new Date(m.generated_at);
      if (!Number.isNaN(d.getTime())) bits.push(`collected ${d.toLocaleString()}`);
    }
    bits.push(plural(m.nodes, 'object'));
    bits.push(plural(m.edges, 'flow'));
    $('hostline').textContent = bits.join(' · ');
    $('hostline').title = bits.join(' · ');
  }

  function showLoadError(err) {
    $('app').hidden = false;
    const note = $('empty-note');
    note.hidden = false;
    note.replaceChildren();
    note.appendChild(el('div', '', 'Could not load the WIRE snapshot.'));
    note.appendChild(el('span', '', err && err.message ? err.message : String(err)));
  }

  async function fetchJSON(url) {
    const res = await fetch(url, { credentials: 'same-origin', headers: { Accept: 'application/json' } });
    if (res.status === 401) {
      window.location.href = '/login';
      throw new Error('Session expired');
    }
    if (!res.ok) throw new Error(`HTTP ${res.status} for ${url}`);
    return res.json();
  }

  async function boot() {
    try {
      const [meta, graph] = await Promise.all([fetchJSON('/api/meta'), fetchJSON('/api/graph')]);
      state.meta = meta;
      state.showAliases = !meta.no_aliases;
      state.flipModules = !!meta.flip_module_chain;
      state.flow = meta.default_flow || 'all';
      state.spacing = Number.isFinite(meta.default_spacing) ? meta.default_spacing : SPACING_DEFAULT;
      state.groups = Object.assign({}, meta.default_groups || {});
      if (!state.showAliases) state.groups.naming = false;
      state.groupOrder = (meta.groups || []).map((g) => g.id);
      for (const g of meta.groups || []) {
        state.groupTitle.set(g.id, g.title);
        state.groupColorMap.set(g.id, g.color);
      }
      indexGraph(graph);
      renderHeader();
      buildChips();
      syncControls();
      updateFilterUI();
      wireControls();
      $('app').hidden = false;
      resizeCanvas();
      state.selected = pickFirstVisible(computeVisible());
      relayout('fit');
      let firstSeen = false;
      try { firstSeen = localStorage.getItem('wire.firstUseSeen') === '1'; } catch { firstSeen = false; }
      if (!firstSeen) {
        state.firstUseOpen = true;
        firstUseModal.hidden = false;
      }
    } catch (err) {
      if (err && err.message === 'Session expired') return;
      showLoadError(err);
    }
  }

  boot();
})();
