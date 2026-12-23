(() => {
  'use strict';

  const NODE_W = 204;
  const NODE_H = 48;
  const GAP_X = 78;
  const GAP_Y = 16;
  const MARGIN = 40;
  const SPACING_DEFAULT = 1.6;

  const $ = (id) => document.getElementById(id);

  const canvas = $('canvas');
  const ctx = canvas.getContext('2d');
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
    selected: null,
    hover: null,
    search: '',
    searchMatches: [],
    searchTotal: 0,
    searchIndex: 0,
    searchOpen: false,
    visible: new Set(),
    visibleEdges: [],
    layout: null,
    layoutKey: '',
    camera: { scale: 1, tx: 0, ty: 0 },
    viewReady: false,
    dragging: false,
    pointer: null,
    hoverTooltipId: '',
    reportOpen: false,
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
        return eff;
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
    return base;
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
    for (const e of state.edges) {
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
      newLayout = true;
    }
    if (state.selected && !state.layout.positions.has(state.selected)) {
      state.selected = pickFirstVisible(visible);
    }
    if (!state.selected && visible.size) {
      state.selected = pickFirstVisible(visible);
    }
    state.visibleEdges = state.edges.filter((e) => state.visible.has(e.from) && state.visible.has(e.to) && edgeMatchesView(e));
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

  function nodeAt(sx, sy) {
    const pos = state.layout && state.layout.positions;
    if (!pos) return null;
    const g = graphPos(sx, sy);
    let hit = null;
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

  function draw() {
    const { w: cw, h: ch } = wrapSize();
    const dpr = window.devicePixelRatio || 1;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, cw, ch);
    if (!state.layout) return;
    const pos = state.layout.positions;
    const sel = state.selected;
    const hot = [];
    const normal = [];
    for (const e of state.visibleEdges) {
      if (!state.visible.has(e.from) || !state.visible.has(e.to)) continue;
      if (!pos.has(e.from) || !pos.has(e.to)) continue;
      if (sel && (e.from === sel || e.to === sel)) hot.push(e);
      else normal.push(e);
    }
    ctx.save();
    ctx.translate(state.camera.tx, state.camera.ty);
    ctx.scale(state.camera.scale, state.camera.scale);
    for (const e of normal) drawEdge(e, pos, false);
    for (const e of hot) drawEdge(e, pos, true);

    // Search matches get a subtle dashed ring so they stand out on the map.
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

    for (const [id, p] of pos) {
      if (id === sel || id === state.hover) continue;
      drawNode(id, p, false, false);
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

  function drawEdge(e, pos, hot) {
    const a = pos.get(e.from);
    const b = pos.get(e.to);
    if (!a || !b) return;
    const x1 = a.x + NODE_W;
    const y1 = a.y + NODE_H / 2;
    const x2 = b.x;
    const y2 = b.y + NODE_H / 2;
    const info = e.class === 'info';
    const span = Math.abs(x2 - x1);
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
    if (/active|up|running|ok|present|online|loaded/.test(s)) return 'good';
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
    const pt = eventPos(ev);
    const factor = Math.exp(-ev.deltaY * 0.0014);
    zoomAt(pt.x, pt.y, factor);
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

  function neighborItems(id, direction) {
    const source = direction === 'up' ? state.inAdj.get(id) : state.outAdj.get(id);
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
    const keys = Object.keys(n.attrs || {}).sort();
    attrHead.appendChild(el('span', 'n', String(keys.length)));
    attrSection.appendChild(attrHead);
    if (!keys.length) {
      attrSection.appendChild(el('div', 'flow-empty', 'No additional attributes.'));
    } else {
      const table = el('table', 'attr-table');
      for (const k of keys) {
        const tr = el('tr');
        tr.appendChild(el('td', 'k', prettyKey(k)));
        tr.appendChild(el('td', 'v', n.attrs[k]));
        table.appendChild(tr);
      }
      attrSection.appendChild(table);
    }
    inspBody.appendChild(attrSection);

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

  function buildChips() {
    chipsEl.replaceChildren();
    for (const g of state.meta.groups || []) {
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
    for (const b of chipsEl.querySelectorAll('.chip')) {
      const g = b.dataset.group;
      b.classList.toggle('on', !!state.groups[g]);
      b.classList.toggle('suspended', suspended);
      b.setAttribute('aria-pressed', state.groups[g] ? 'true' : 'false');
    }
    if (state.chipsNote) state.chipsNote.hidden = !suspended;
  }

  function updateStatus() {
    if (!state.meta) return;
    const parts = [];
    parts.push(`${state.visible.size} shown / ${state.nodes.size} objects`);
    parts.push(plural(state.visibleEdges.length, 'flow'));
    parts.push(`Flow: ${flowTitle(state.flow)}`);
    if (state.linked) parts.push('Linked');
    if (state.isolation !== 'off') parts.push(`Isolation: ${isoTitle(state.isolation)}`);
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
      if (typing || state.reportOpen) return;
      switch (ev.key) {
        case '/':
          ev.preventDefault();
          searchInput.focus();
          searchInput.select();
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
      wireControls();
      $('app').hidden = false;
      resizeCanvas();
      state.selected = pickFirstVisible(computeVisible());
      relayout('fit');
    } catch (err) {
      if (err && err.message === 'Session expired') return;
      showLoadError(err);
    }
  }

  boot();
})();
