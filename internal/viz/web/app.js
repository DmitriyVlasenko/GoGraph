// gograph viewer: a dependency-free WebGL renderer for the code graph.
// Nodes are glowing point sprites blended additively, edges are lines
// (dashed for possible calls through interfaces), and particles flow along
// calls from caller to callee. Layout is a small 3D force simulation.
// The agent lens: when the MCP server runs in this process (mcp --viz), every
// tool call arrives over /api/events and the nodes it touched glow and fade.
'use strict';
(() => {
  const $ = (id) => document.getElementById(id);
  const canvas = $('gl');
  const gl = canvas.getContext('webgl', { antialias: true, alpha: false, premultipliedAlpha: false });
  let architecture = false;
  const preference = (value) => {
    try {
      if (value !== undefined) localStorage.setItem('gograph.follow', value ? '1' : '0');
      return localStorage.getItem('gograph.follow') === '1';
    } catch { return false; }
  };

  // ---------------------------------------------------------------- palette
  const EDGE = {
    imports: [0.36, 0.56, 1.0, 0.30],
    calls: [0.30, 0.86, 1.0, 0.40],
    implements: [1.0, 0.78, 0.30, 0.70],
    embeds: [0.76, 0.48, 1.0, 0.70],
    contains: [1.0, 1.0, 1.0, 0.14],
    dispatch: [1.0, 0.60, 0.24, 0.55],
    references: [0.66, 0.66, 0.72, 0.18],
  };
  const EDGE_LABEL = {
    imports: 'imports', calls: 'calls', implements: 'implements', embeds: 'embeds',
    contains: 'contains', dispatch: 'possible call via interface', references: 'references',
  };
  const KIND = {
    interface: [1.0, 0.80, 0.36], struct: [0.36, 0.84, 1.0], type: [0.36, 1.0, 0.80],
    alias: [0.55, 0.92, 0.92], func: [0.48, 1.0, 0.56], method: [0.58, 0.70, 1.0],
    field: [0.62, 0.66, 0.78], var: [1.0, 0.52, 0.76], const: [1.0, 0.64, 0.90],
    package: [0.62, 0.80, 1.0],
  };
  const SHAPE = { interface: 1, field: 2, var: 2, const: 2 }; // 0 disc, 1 ring, 2 small dot
  const AGENT = [1.0, 0.72, 0.28]; // the agent lens: amber, unused by kinds and edges
  const LENS_TAU = 5000;           // ms: a touched node's glow falls by e every 5 s
  const RIPPLE_MS = 1400;          // a focus node's flash
  const mix = (a, b, t) => [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t, a[2] + (b[2] - a[2]) * t];

  function hsl(h, s, l) {
    const a = s * Math.min(l, 1 - l);
    const f = (n) => { const k = (n + h / 30) % 12; return l - a * Math.max(-1, Math.min(k - 3, 9 - k, 1)); };
    return [f(0), f(8), f(4)];
  }
  // Distinct, vivid hues first; generated ones after the twelfth group.
  const PALETTE = [195, 330, 100, 45, 270, 0, 150, 225, 300, 75, 15, 175];
  const groupColors = new Map();
  function groupColor(name) {
    if (!groupColors.has(name)) {
      const k = groupColors.size;
      const hue = k < PALETTE.length ? PALETTE[k] : (k * 137.508) % 360;
      groupColors.set(name, hsl(hue, 0.8, k % 2 ? 0.66 : 0.6));
    }
    return groupColors.get(name);
  }
  function hash(s) { let h = 2166136261; for (let i = 0; i < s.length; i++) { h ^= s.charCodeAt(i); h = Math.imul(h, 16777619); } return h >>> 0; }

  // ------------------------------------------------------------------- math
  function perspective(fovy, aspect, near, far) {
    const f = 1 / Math.tan(fovy / 2), nf = 1 / (near - far);
    return new Float32Array([f / aspect, 0, 0, 0, 0, f, 0, 0, 0, 0, (far + near) * nf, -1, 0, 0, 2 * far * near * nf, 0]);
  }
  function lookAt(e, c, up) {
    let zx = e[0] - c[0], zy = e[1] - c[1], zz = e[2] - c[2];
    let l = Math.hypot(zx, zy, zz) || 1; zx /= l; zy /= l; zz /= l;
    let xx = up[1] * zz - up[2] * zy, xy = up[2] * zx - up[0] * zz, xz = up[0] * zy - up[1] * zx;
    l = Math.hypot(xx, xy, xz) || 1; xx /= l; xy /= l; xz /= l;
    const yx = zy * xz - zz * xy, yy = zz * xx - zx * xz, yz = zx * xy - zy * xx;
    return new Float32Array([xx, yx, zx, 0, xy, yy, zy, 0, xz, yz, zz, 0,
      -(xx * e[0] + xy * e[1] + xz * e[2]), -(yx * e[0] + yy * e[1] + yz * e[2]), -(zx * e[0] + zy * e[1] + zz * e[2]), 1]);
  }

  // ---------------------------------------------------------------- shaders
  function program(vs, fs) {
    if (!gl) return null;
    const p = gl.createProgram();
    for (const [type, src] of [[gl.VERTEX_SHADER, vs], [gl.FRAGMENT_SHADER, fs]]) {
      const s = gl.createShader(type);
      gl.shaderSource(s, src);
      gl.compileShader(s);
      if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(s));
      gl.attachShader(p, s);
    }
    gl.linkProgram(p);
    if (!gl.getProgramParameter(p, gl.LINK_STATUS)) throw new Error(gl.getProgramInfoLog(p));
    return p;
  }
  const pointProg = program(`
    attribute vec3 aPos; attribute vec3 aColor; attribute float aSize; attribute float aShape; attribute float aAlpha;
    uniform mat4 uView; uniform mat4 uProj; uniform float uScale;
    varying vec3 vColor; varying float vShape; varying float vAlpha;
    void main() {
      vec4 mv = uView * vec4(aPos, 1.0);
      gl_Position = uProj * mv;
      gl_PointSize = clamp(aSize * uScale / max(-mv.z, 1.0), 2.0, 220.0);
      vColor = aColor; vShape = aShape; vAlpha = aAlpha;
    }`, `
    precision mediump float;
    varying vec3 vColor; varying float vShape; varying float vAlpha;
    void main() {
      vec2 p = gl_PointCoord * 2.0 - 1.0;
      float r = length(p);
      if (r > 1.0) discard;
      float core;
      if (vShape < 0.5) core = smoothstep(0.40, 0.30, r);
      else if (vShape < 1.5) core = smoothstep(0.09, 0.0, abs(r - 0.32));
      else core = smoothstep(0.24, 0.14, r);
      float glow = exp(-r * r * 6.0) * 0.6;
      float hot = smoothstep(0.16, 0.0, r) * (vShape < 1.5 ? 0.55 : 0.2);
      gl_FragColor = vec4((vColor * (core * 1.1 + glow) + vec3(hot)) * vAlpha, 1.0);
    }`);
  const lineProg = program(`
    attribute vec3 aPos; attribute vec4 aColor; attribute float aT; attribute float aDash;
    uniform mat4 uView; uniform mat4 uProj;
    varying vec4 vColor; varying float vT; varying float vDash;
    void main() { gl_Position = uProj * uView * vec4(aPos, 1.0); vColor = aColor; vT = aT; vDash = aDash; }`, `
    precision mediump float;
    varying vec4 vColor; varying float vT; varying float vDash;
    void main() {
      if (vDash > 0.5 && fract(vT / 7.0) > 0.5) discard;
      gl_FragColor = vec4(vColor.rgb * vColor.a, 1.0);
    }`);
  const loc = (p, names) => p && Object.fromEntries(names.map((n) => [n, n[0] === 'a' ? gl.getAttribLocation(p, n) : gl.getUniformLocation(p, n)]));
  const PL = loc(pointProg, ['aPos', 'aColor', 'aSize', 'aShape', 'aAlpha', 'uView', 'uProj', 'uScale']);
  const LL = loc(lineProg, ['aPos', 'aColor', 'aT', 'aDash', 'uView', 'uProj']);
  const pointBuf = gl?.createBuffer(), lineBuf = gl?.createBuffer(), partBuf = gl?.createBuffer(), haloBuf = gl?.createBuffer();

  // ------------------------------------------------------------------ state
  const S = {
    view: null, nodes: [], links: [], byId: new Map(), byName: new Map(), heat: new Float32Array(0),
    pos: new Float32Array(0), vel: new Float32Array(0), mass: new Float32Array(0), radius: new Float32Array(0),
    alpha: 0, ticks: 0, fitAt: 0,
    hover: -1, selected: -1, near: new Set(),
    pkg: null, pendingFocus: null, lastInput: performance.now(),
  };
  const cam = { yaw: 0.6, pitch: 0.35, dist: 600, target: [0, 0, 0], goal: null };
  const lens = {
    on: false, calls: 0, tokens: 0, feed: [], last: 0, ripples: [],
    hot: new Map(),    // node id -> {t, s}: when the agent touched it, and how strongly
    pkgHot: new Map(), // package display path -> {t, s}: lights packages in the galaxy
    follow: preference(), followAt: 0,
  };
  let proj = null, view = null, uScale = 1;

  // ---------------------------------------------------------------- loading
  async function api(path) {
    const r = await fetch(path, { cache: 'no-store' });
    const j = await r.json().catch(() => ({ error: r.statusText }));
    if (!r.ok) throw new Error(j.error || r.statusText);
    return j;
  }
  async function openPackages(keepCamera) {
    try {
      setView(await api('/api/graph?view=packages'), null, keepCamera);
    } catch (e) { toast(e.message); }
  }
  async function openPackage(pkg, focusId, keepCamera, line) {
    try {
      setView(await api('/api/graph?view=symbols&pkg=' + encodeURIComponent(pkg)), pkg, keepCamera);
      S.pendingFocus = focusId ? {id:focusId, line} : null;
    } catch (e) { toast(e.message); }
  }

  function setView(v, pkg, keepCamera) {
    S.pendingFocus = null;
    const old = new Map(S.nodes.map((n, i) => [n.id, [S.pos[3 * i], S.pos[3 * i + 1], S.pos[3 * i + 2]]]));
    S.view = v; S.pkg = pkg; S.nodes = v.nodes; S.byId = new Map(v.nodes.map((n, i) => [n.id, i]));
    S.byName = new Map(v.nodes.map((n, i) => [n.name, i]));
    S.heat = new Float32Array(v.nodes.length);
    S.links = [];
    for (const l of v.links) {
      const s = S.byId.get(l.source), t = S.byId.get(l.target);
      if (s !== undefined && t !== undefined && s !== t) S.links.push({ s, t, kind: l.kind, weight: l.weight || 1, flags: l.flags || '' });
    }
    const n = S.nodes.length;
    S.pos = new Float32Array(3 * n); S.vel = new Float32Array(3 * n);
    S.mass = new Float32Array(n); S.radius = new Float32Array(n);
    const R = 40 * Math.cbrt(n + 1);
    S.nodes.forEach((node, i) => {
      node.color = pkg ? (KIND[node.kind] || KIND.func) : groupColor(node.group);
      if (node.outer) node.color = node.color.map((c) => c * 0.55 + 0.12);
      node.shape = pkg ? (SHAPE[node.kind] || 0) : 0;
      const size = node.size || 1;
      S.mass[i] = 1 + Math.sqrt(size) * 0.4;
      S.radius[i] = pkg ? (node.kind === 'field' ? 2.2 : node.shape === 2 ? 3 : 4.5) + Math.sqrt(size) * 0.9
        : 3.5 + Math.sqrt(size) * 1.6;
      const keep = old.get(node.id);
      if (keep) { S.pos.set(keep, 3 * i); return; }
      // Seed nodes of one group (top-level dir, or package) in one direction,
      // so groups settle as separate arms of the galaxy.
      const h = hash(node.outer || !pkg ? node.group : node.kind);
      const th = (h % 1000) / 1000 * Math.PI * 2, ph = Math.acos(((h >>> 10) % 1000) / 500 - 1);
      const far = node.outer ? 1.5 : 0.6;
      const j = () => (Math.random() - 0.5) * R * 0.6;
      S.pos[3 * i] = Math.sin(ph) * Math.cos(th) * R * far + j();
      S.pos[3 * i + 1] = Math.cos(ph) * R * far + j();
      S.pos[3 * i + 2] = Math.sin(ph) * Math.sin(th) * R * far + j();
    });
    S.alpha = 1; S.ticks = 0; S.fitAt = keepCamera ? -1 : 70;
    S.hover = -1; deselect();
    if (!keepCamera) { cam.target = [0, 0, 0]; cam.dist = R * 4; }
    crumbs(); legend(); status();
  }

  // ----------------------------------------------------------------- layout
  const REST = { contains: 16, calls: 55, imports: 90, implements: 60, embeds: 45, dispatch: 70, references: 70 };
  const SPRING = { contains: 0.20, calls: 0.03, imports: 0.025, implements: 0.04, embeds: 0.05, dispatch: 0.015, references: 0.01 };
  function tick() {
    const n = S.nodes.length, p = S.pos, v = S.vel, m = S.mass, a = S.alpha, r = S.radius;
    const rep = 6000 * a;
    for (let i = 0; i < n; i++) {
      const xi = p[3 * i], yi = p[3 * i + 1], zi = p[3 * i + 2], mi = m[i];
      for (let j = i + 1; j < n; j++) {
        const dx = p[3 * j] - xi, dy = p[3 * j + 1] - yi, dz = p[3 * j + 2] - zi;
        const d2 = dx * dx + dy * dy + dz * dz + 25;
        if (d2 > 1440000) continue;
        const d = Math.sqrt(d2);
        let f = rep * mi * m[j] / (d2 * d);
        // Collision: glowing discs must not merge, whatever the springs want.
        const gap = (r[i] + r[j]) * 1.6 + 6 - d;
        if (gap > 0) f += gap * 0.35 / d;
        v[3 * i] -= dx * f / mi; v[3 * i + 1] -= dy * f / mi; v[3 * i + 2] -= dz * f / mi;
        v[3 * j] += dx * f / m[j]; v[3 * j + 1] += dy * f / m[j]; v[3 * j + 2] += dz * f / m[j];
      }
    }
    for (const l of S.links) {
      const s = l.s, t = l.t;
      const dx = p[3 * t] - p[3 * s], dy = p[3 * t + 1] - p[3 * s + 1], dz = p[3 * t + 2] - p[3 * s + 2];
      const d = Math.sqrt(dx * dx + dy * dy + dz * dz) || 1;
      const f = (SPRING[l.kind] || 0.02) * (d - (REST[l.kind] || 60)) * a / d;
      v[3 * s] += dx * f / m[s]; v[3 * s + 1] += dy * f / m[s]; v[3 * s + 2] += dz * f / m[s];
      v[3 * t] -= dx * f / m[t]; v[3 * t + 1] -= dy * f / m[t]; v[3 * t + 2] -= dz * f / m[t];
    }
    for (let i = 0; i < 3 * n; i++) {
      v[i] = (v[i] - p[i] * 0.0025 * a) * 0.82;
      if (v[i] > 30) v[i] = 30; else if (v[i] < -30) v[i] = -30;
      p[i] += v[i];
    }
    S.alpha = Math.max(S.alpha * 0.988, 0.004);
    S.ticks++;
  }

  // ----------------------------------------------------------------- camera
  function eye() {
    const c = Math.cos(cam.pitch);
    return [cam.target[0] + cam.dist * c * Math.sin(cam.yaw), cam.target[1] + cam.dist * Math.sin(cam.pitch), cam.target[2] + cam.dist * c * Math.cos(cam.yaw)];
  }
  function fit() {
    const n = S.nodes.length;
    if (!n) return;
    let cx = 0, cy = 0, cz = 0;
    for (let i = 0; i < n; i++) { cx += S.pos[3 * i]; cy += S.pos[3 * i + 1]; cz += S.pos[3 * i + 2]; }
    cx /= n; cy /= n; cz /= n;
    const ds = [];
    for (let i = 0; i < n; i++) ds.push(Math.hypot(S.pos[3 * i] - cx, S.pos[3 * i + 1] - cy, S.pos[3 * i + 2] - cz));
    ds.sort((a, b) => a - b);
    // Small graphs: everything in frame. Large ones: ignore the 5% stragglers.
    const r = Math.max((n <= 60 ? ds[ds.length - 1] : ds[Math.floor(ds.length * 0.95)]) || 50, 40) + 30;
    cam.goal = { target: [cx, cy, cz], dist: r / Math.tan(Math.PI / 7.2) * 1.1 };
  }
  function flyTo(i) {
    cam.goal = { target: [S.pos[3 * i], S.pos[3 * i + 1], S.pos[3 * i + 2]], dist: Math.max(140, Math.min(cam.dist, 320)) };
  }

  // ---------------------------------------------------------------- drawing
  function resize() {
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    const w = Math.floor(canvas.clientWidth * dpr), h = Math.floor(canvas.clientHeight * dpr);
    if (canvas.width !== w || canvas.height !== h) { canvas.width = w; canvas.height = h; }
    gl.viewport(0, 0, w, h);
    proj = perspective(Math.PI / 3.6, w / Math.max(h, 1), 1, 200000);
    uScale = proj[5] * h / 2;
  }
  function attrib(locs, buf, layout) {
    gl.bindBuffer(gl.ARRAY_BUFFER, buf);
    const stride = layout.reduce((s, [, n]) => s + n, 0) * 4;
    let off = 0;
    for (const [name, n] of layout) {
      const l = locs[name];
      if (l >= 0) { gl.enableVertexAttribArray(l); gl.vertexAttribPointer(l, n, gl.FLOAT, false, stride, off); }
      off += n * 4;
    }
  }
  function nodeAlpha(i) {
    if (S.selected < 0) return S.nodes[i].test ? 0.6 : 1;
    return i === S.selected || S.near.has(i) ? 1 : 0.14;
  }
  function draw(time) {
    resize();
    const e = eye();
    view = lookAt(e, cam.target, [0, 1, 0]);
    gl.clearColor(0.016, 0.024, 0.047, 1);
    gl.clear(gl.COLOR_BUFFER_BIT);
    gl.disable(gl.DEPTH_TEST);
    gl.enable(gl.BLEND);
    gl.blendFunc(gl.ONE, gl.ONE);
    const p = S.pos, sel = S.selected, H = S.heat, now = Date.now();
    const linkHeat = (l) => Math.min(H[l.s], H[l.t]);

    // Edges. An edge between two nodes the agent touched glows with them.
    const L = S.links.length;
    if (L) {
      const lb = new Float32Array(L * 2 * 9);
      let o = 0;
      for (const l of S.links) {
        const c = EDGE[l.kind] || EDGE.references;
        let a = c[3] * Math.min(1 + Math.log2(l.weight) * 0.3, 2);
        if (sel >= 0) a = l.s === sel || l.t === sel ? Math.min(a * 2.2, 1) : a * 0.12;
        const lh = linkHeat(l), lc = lh > 0 ? mix(c, AGENT, lh) : c;
        if (lh > 0) a = Math.max(a, 0.85 * lh);
        const dx = p[3 * l.t] - p[3 * l.s], dy = p[3 * l.t + 1] - p[3 * l.s + 1], dz = p[3 * l.t + 2] - p[3 * l.s + 2];
        const len = Math.sqrt(dx * dx + dy * dy + dz * dz), dash = l.kind === 'dispatch' ? 1 : 0;
        for (const [k, t] of [[l.s, 0], [l.t, len]]) {
          lb[o++] = p[3 * k]; lb[o++] = p[3 * k + 1]; lb[o++] = p[3 * k + 2];
          lb[o++] = lc[0]; lb[o++] = lc[1]; lb[o++] = lc[2]; lb[o++] = a; lb[o++] = t; lb[o++] = dash;
        }
      }
      gl.useProgram(lineProg);
      gl.uniformMatrix4fv(LL.uView, false, view); gl.uniformMatrix4fv(LL.uProj, false, proj);
      gl.bindBuffer(gl.ARRAY_BUFFER, lineBuf);
      gl.bufferData(gl.ARRAY_BUFFER, lb, gl.DYNAMIC_DRAW);
      attrib(LL, lineBuf, [['aPos', 3], ['aColor', 4], ['aT', 1], ['aDash', 1]]);
      gl.drawArrays(gl.LINES, 0, L * 2);
    }

    gl.useProgram(pointProg);
    gl.uniformMatrix4fv(PL.uView, false, view); gl.uniformMatrix4fv(PL.uProj, false, proj); gl.uniform1f(PL.uScale, uScale);

    // Particles flowing along directed edges (calls, imports), source to target.
    const flowing = S.links.filter((l) => ((l.kind === 'calls' || l.kind === 'imports') && (sel < 0 || l.s === sel || l.t === sel))
      || ((l.kind === 'calls' || l.kind === 'dispatch') && linkHeat(l) > 0.15)).slice(0, 3000);
    if (flowing.length) {
      const pb = new Float32Array(flowing.length * 9);
      let o = 0;
      flowing.forEach((l, k) => {
        const f = (time * 0.00022 * (l.kind === 'calls' ? 1.4 : 1) + (hash(l.s + ':' + l.t) % 1000) / 1000) % 1;
        const hot = linkHeat(l) > 0.15, c = hot ? AGENT : EDGE[l.kind];
        for (let d = 0; d < 3; d++) pb[o++] = p[3 * l.s + d] + (p[3 * l.t + d] - p[3 * l.s + d]) * f;
        pb[o++] = c[0]; pb[o++] = c[1]; pb[o++] = c[2];
        pb[o++] = sel >= 0 || hot ? 7 : 5; pb[o++] = 2; pb[o++] = sel >= 0 || hot ? 1 : 0.7;
      });
      gl.bindBuffer(gl.ARRAY_BUFFER, partBuf);
      gl.bufferData(gl.ARRAY_BUFFER, pb, gl.DYNAMIC_DRAW);
      attrib(PL, partBuf, [['aPos', 3], ['aColor', 3], ['aSize', 1], ['aShape', 1], ['aAlpha', 1]]);
      gl.drawArrays(gl.POINTS, 0, flowing.length);
    }

    // Agent lens: a halo around every touched node, and an expanding ring
    // where a call's focus landed.
    const halos = [];
    for (let i = 0; i < S.nodes.length; i++) {
      if (H[i] > 0) halos.push([i, S.radius[i] * 5 * (2.4 + 1.6 * H[i]), 0, 0.55 * H[i]]);
    }
    lens.ripples = lens.ripples.filter((r) => now - r.t < RIPPLE_MS);
    for (const r of lens.ripples) {
      const i = lensIndex(r.n);
      if (i === undefined) continue;
      const age = (now - r.t) / RIPPLE_MS;
      halos.push([i, S.radius[i] * 5 * (1.3 + 5 * age), 1, (1 - age) * 0.9]);
    }
    if (halos.length) {
      const hb = new Float32Array(halos.length * 9);
      let o = 0;
      for (const [i, size, shape, alpha] of halos) {
        hb[o++] = p[3 * i]; hb[o++] = p[3 * i + 1]; hb[o++] = p[3 * i + 2];
        hb[o++] = AGENT[0]; hb[o++] = AGENT[1]; hb[o++] = AGENT[2];
        hb[o++] = size; hb[o++] = shape; hb[o++] = alpha;
      }
      gl.bindBuffer(gl.ARRAY_BUFFER, haloBuf);
      gl.bufferData(gl.ARRAY_BUFFER, hb, gl.DYNAMIC_DRAW);
      attrib(PL, haloBuf, [['aPos', 3], ['aColor', 3], ['aSize', 1], ['aShape', 1], ['aAlpha', 1]]);
      gl.drawArrays(gl.POINTS, 0, halos.length);
    }

    // Nodes. A touched node is brighter and larger, and never dimmed by a
    // selection: what the agent looks at stays visible.
    const N = S.nodes.length;
    if (N) {
      const nb = new Float32Array(N * 9);
      let o = 0;
      for (let i = 0; i < N; i++) {
        const node = S.nodes[i];
        nb[o++] = p[3 * i]; nb[o++] = p[3 * i + 1]; nb[o++] = p[3 * i + 2];
        const h = H[i], c = h > 0 ? mix(node.color, [1, 1, 1], 0.3 * h) : node.color;
        nb[o++] = c[0]; nb[o++] = c[1]; nb[o++] = c[2];
        nb[o++] = S.radius[i] * 5 * (i === sel || i === S.hover ? 1.5 : 1) * (1 + 0.7 * h);
        nb[o++] = node.shape; nb[o++] = Math.max(nodeAlpha(i), h);
      }
      gl.bindBuffer(gl.ARRAY_BUFFER, pointBuf);
      gl.bufferData(gl.ARRAY_BUFFER, nb, gl.DYNAMIC_DRAW);
      attrib(PL, pointBuf, [['aPos', 3], ['aColor', 3], ['aSize', 1], ['aShape', 1], ['aAlpha', 1]]);
      gl.drawArrays(gl.POINTS, 0, N);
    }
  }

  // Projects node i to CSS pixels; null when behind the camera.
  function project(i) {
    const x = S.pos[3 * i], y = S.pos[3 * i + 1], z = S.pos[3 * i + 2], v = view, P = proj;
    const vx = v[0] * x + v[4] * y + v[8] * z + v[12], vy = v[1] * x + v[5] * y + v[9] * z + v[13], vz = v[2] * x + v[6] * y + v[10] * z + v[14];
    if (vz > -1) return null;
    const cx = P[0] * vx, cy = P[5] * vy, w = -vz;
    const dpr = canvas.width / canvas.clientWidth;
    return { x: (cx / w * 0.5 + 0.5) * canvas.clientWidth, y: (0.5 - cy / w * 0.5) * canvas.clientHeight, depth: w,
      r: Math.max(S.radius[i] * uScale / w / dpr, 3) };
  }
  function pick(mx, my) {
    let best = -1, bestScore = Infinity;
    for (let i = 0; i < S.nodes.length; i++) {
      const q = project(i);
      if (!q) continue;
      const d = Math.hypot(q.x - mx, q.y - my);
      if (d <= q.r + 5) {
        const score = q.depth * 0.001 + d / (q.r + 5);
        if (score < bestScore) { bestScore = score; best = i; }
      }
    }
    return best;
  }

  // ----------------------------------------------------------------- labels
  const labelsEl = $('labels');
  const pool = [];
  function labels() {
    const want = new Map();
    const N = S.nodes.length;
    const add = (i, cls) => { if (i >= 0 && !want.has(i)) want.set(i, cls); };
    add(S.selected, 'sel'); add(S.hover, 'sel');
    if (lens.last) {
      const hot = [];
      for (let i = 0; i < N; i++) if (S.heat[i] > 0.3) hot.push(i);
      hot.sort((a, b) => S.heat[b] - S.heat[a]).slice(0, 12).forEach((i) => add(i, 'hot'));
    }
    if (S.selected >= 0) [...S.near].slice(0, 40).forEach((i) => add(i, ''));
    else if (N <= 70) for (let i = 0; i < N; i++) add(i, S.nodes[i].outer ? 'dim' : '');
    else {
      const top = [...S.nodes.keys()].sort((a, b) => (S.nodes[b].size || 1) - (S.nodes[a].size || 1)).slice(0, 24);
      top.forEach((i) => add(i, 'big'));
    }
    let k = 0;
    for (const [i, cls] of want) {
      const q = project(i);
      if (!q) continue;
      let el = pool[k];
      if (!el) { el = document.createElement('div'); labelsEl.appendChild(el); pool.push(el); }
      el.className = 'label ' + cls;
      el.textContent = shortName(S.nodes[i]);
      el.style.left = q.x + 'px';
      el.style.top = (q.y - q.r * 0.4) + 'px';
      el.style.display = '';
      k++;
    }
    for (; k < pool.length; k++) pool[k].style.display = 'none';
  }
  function shortName(n) {
    if (!S.pkg || n.outer) return n.name;
    const p = S.pkg + '.';
    return n.name.startsWith(p) ? n.name.slice(p.length) : n.name;
  }

  // ------------------------------------------------------------------- loop
  function frame(time) {
    if (architecture) return;
    if (S.alpha > 0.005) {
      const steps = S.nodes.length > 1200 ? 1 : S.nodes.length > 400 ? 2 : 3;
      for (let s = 0; s < steps; s++) tick();
      if (S.fitAt >= 0 && S.ticks >= S.fitAt) { fit(); S.fitAt = -1; }
    }
    if (S.pendingFocus && S.ticks > 40) {
      const {id,line} = S.pendingFocus;
      const i = S.byId.get(id);
      S.pendingFocus = null;
      if (i !== undefined) { select(i,line); flyTo(i); }
      else toast('Symbol outside this view');
    }
    if (cam.goal) {
      const g = cam.goal;
      for (let d = 0; d < 3; d++) cam.target[d] += (g.target[d] - cam.target[d]) * 0.08;
      cam.dist += (g.dist - cam.dist) * 0.08;
      if (Math.abs(g.dist - cam.dist) < 0.5 && Math.hypot(g.target[0] - cam.target[0], g.target[1] - cam.target[1], g.target[2] - cam.target[2]) < 0.5) cam.goal = null;
    } else if (!drag && S.selected < 0 && performance.now() - S.lastInput > 4000) {
      cam.yaw += 0.0009; // slow drift while idle
    }
    heat();
    draw(time);
    labels();
    frameID = requestAnimationFrame(frame);
  }

  // ------------------------------------------------------------------ input
  let drag = null;
  canvas.addEventListener('contextmenu', (e) => e.preventDefault());
  canvas.addEventListener('mousedown', (e) => {
    S.lastInput = performance.now();
    drag = { x: e.clientX, y: e.clientY, moved: 0, pan: e.button === 2 || e.shiftKey };
    canvas.classList.add('dragging');
  });
  window.addEventListener('mouseup', (e) => {
    if (!drag) return;
    const click = drag.moved < 4 && e.target === canvas && e.button === 0;
    drag = null;
    canvas.classList.remove('dragging');
    if (click) { const i = pick(e.clientX, e.clientY); if (i >= 0) select(i); else deselect(); }
  });
  window.addEventListener('mousemove', (e) => {
    if (drag) {
      const dx = e.clientX - drag.x, dy = e.clientY - drag.y;
      drag.x = e.clientX; drag.y = e.clientY; drag.moved += Math.abs(dx) + Math.abs(dy);
      S.lastInput = performance.now();
      cam.goal = null;
      if (drag.pan) {
        const k = cam.dist * 0.0013, v = view;
        for (let d = 0; d < 3; d++) cam.target[d] += -dx * k * v[d * 4] + dy * k * v[d * 4 + 1];
      } else {
        cam.yaw -= dx * 0.005;
        cam.pitch = Math.max(-1.45, Math.min(1.45, cam.pitch + dy * 0.005));
      }
      return;
    }
    if (e.target !== canvas) return;
    const i = pick(e.clientX, e.clientY);
    S.hover = i;
    canvas.classList.toggle('pointing', i >= 0);
  });
  canvas.addEventListener('wheel', (e) => {
    e.preventDefault();
    S.lastInput = performance.now();
    if (cam.goal) cam.goal.dist *= Math.exp(e.deltaY * 0.0012);
    cam.dist = Math.max(20, Math.min(100000, cam.dist * Math.exp(e.deltaY * 0.0012)));
  }, { passive: false });
  canvas.addEventListener('dblclick', (e) => {
    const i = pick(e.clientX, e.clientY);
    if (i < 0) { fit(); return; }
    open(i);
  });
  function open(i) {
    const n = S.nodes[i];
    if (n.kind === 'package') openPackage(n.name);
    else if (n.outer) openPackage(n.group, n.id);
    else { select(i); flyTo(i); }
  }
  // Any input outside the canvas (panels, feed, search) also counts as the
  // user being busy, for follow.
  window.addEventListener('pointerdown', () => { S.lastInput = performance.now(); }, true);
  window.addEventListener('keydown', (e) => {
    S.lastInput = performance.now();
    if (e.key === '/' && document.activeElement !== searchEl) { e.preventDefault(); searchEl.focus(); return; }
    if (architecture) { board.key(e); return; }
    if (e.key === 'Escape') {
      if (document.activeElement === searchEl) { searchEl.blur(); results.hidden = true; return; }
      if (S.selected >= 0) { deselect(); return; }
      if (S.pkg) openPackages();
      return;
    }
    if (document.activeElement === searchEl) return;
    if (e.key === 'f') fit();
  });
  window.addEventListener('resize', () => { if (!architecture) resize(); });

  // -------------------------------------------------------------- selection
  const panel = $('panel');
  let cardSeq = 0;
  async function select(i, line) {
    S.selected = i;
    S.near = new Set();
    for (const l of S.links) { if (l.s === i) S.near.add(l.t); if (l.t === i) S.near.add(l.s); }
    const n = S.nodes[i], seq = ++cardSeq;
    showPanel(n, null);
    try {
      const c = await api('/api/node?id=' + encodeURIComponent(n.id));
      if (seq === cardSeq) {
        showPanel(n, c);
        if (line && line!==c.node.line) {
          $('card').prepend('Evidence at '+c.node.file+':'+line+'\n\n');
        }
      }
    } catch (err) { if (seq === cardSeq) $('card').textContent = err.message; }
  }
  function deselect() {
    S.selected = -1; S.near = new Set(); cardSeq++;
    panel.hidden = true;
  }
  function showPanel(n, c) {
    panel.hidden = false;
    const head = $('panel-head');
    head.textContent = n.kind + ' ' + n.name;
    const canOpen = n.kind === 'package' || n.outer;
    if (canOpen) {
      const a = document.createElement('span');
      a.className = 'open'; a.textContent = 'open';
      a.onclick = () => open(S.byId.get(n.id));
      head.appendChild(a);
    }
    $('card').textContent = c ? c.text : '...';
    const rel = $('related');
    rel.textContent = '';
    if (!c) return;
    const titles = { caller: 'callers', callee: 'callees', implements: 'implements', 'implemented-by': 'implemented by', member: 'methods' };
    for (const key of Object.keys(titles)) {
      const items = c.related.filter((r) => r.rel === key);
      if (!items.length) continue;
      const h = document.createElement('h4');
      h.textContent = titles[key];
      rel.appendChild(h);
      for (const r of items) {
        const a = document.createElement('a');
        a.textContent = r.name;
        if (r.mark) { const m = document.createElement('span'); m.className = 'mark'; m.textContent = '[' + r.mark + ']'; a.appendChild(m); }
        a.onclick = () => focusId(r.id);
        rel.appendChild(a);
      }
    }
  }
  async function focusId(id, line) {
    const i = S.byId.get(id);
    if (i !== undefined) { select(i,line); flyTo(i); return; }
    try {
      const c = await api('/api/node?id=' + encodeURIComponent(id));
      if (c.node.id && c.pkg) openPackage(c.pkg, c.node.kind === 'package' ? null : c.node.id, false, line);
    } catch (e) { toast(e.message); }
  }

  // ----------------------------------------------------------------- search
  const searchEl = $('search'), results = $('results');
  let searchTimer = 0, hits = [], active = 0;
  searchEl.addEventListener('input', () => {
    clearTimeout(searchTimer);
    if (architecture) { board.search(searchEl.value); return; }
    searchTimer = setTimeout(runSearch, 140);
  });
  searchEl.addEventListener('keydown', (e) => {
    if (architecture) return;
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      active = (active + (e.key === 'ArrowDown' ? 1 : hits.length - 1)) % Math.max(hits.length, 1);
      renderHits();
    } else if (e.key === 'Enter' && hits.length) {
      choose(hits[active]);
    }
  });
  async function runSearch() {
    const q = searchEl.value.trim();
    if (!q) { results.hidden = true; return; }
    try { hits = await api('/api/search?q=' + encodeURIComponent(q)); } catch { hits = []; }
    if (architecture || searchEl.value.trim() !== q) return;
    active = 0;
    renderHits();
  }
  function renderHits() {
    results.textContent = '';
    results.hidden = !hits.length;
    hits.forEach((h, k) => {
      const li = document.createElement('li');
      if (k === active) li.className = 'active';
      const kind = document.createElement('span');
      kind.className = 'kind'; kind.textContent = h.kind;
      li.append(kind, document.createTextNode(h.name));
      li.onmousedown = (e) => { e.preventDefault(); choose(h); };
      results.appendChild(li);
    });
  }
  function choose(h) {
    results.hidden = true;
    searchEl.blur();
    if (h.kind === 'package') openPackage(h.name);
    else if (S.byId.has(h.id)) focusId(h.id);
    else openPackage(h.rel, h.id);
  }

  // ------------------------------------------------------------- agent lens
  // Each MCP tool call names the nodes it touched (focus: what was asked
  // about; the rest: what the answer listed). They glow, then fade. In the
  // galaxy a package glows for the symbols in it.
  function heatAt(r, now) {
    if (!r) return 0;
    const d = now - r.t;
    return d <= 0 ? r.s : r.s * Math.exp(-d / LENS_TAU);
  }
  function heat() {
    const n = S.nodes.length, H = S.heat, now = Date.now();
    if (!lens.last || now - lens.last > LENS_TAU * 8) { if (lens.last) H.fill(0); return; }
    for (let i = 0; i < n; i++) {
      const node = S.nodes[i];
      let h = heatAt(lens.hot.get(node.id), now);
      if (!S.pkg) h = Math.max(h, heatAt(lens.pkgHot.get(node.name), now));
      H[i] = h < 0.01 ? 0 : h;
    }
  }
  // lensIndex finds where a touched node is drawn in this view: itself, or
  // in the galaxy, its package.
  function lensIndex(n) {
    const i = S.byId.get(n.id);
    if (i !== undefined || S.pkg) return i;
    return S.byName.get(n.pkg);
  }
  function bump(m, key, t, s) {
    const r = m.get(key);
    if (!r || heatAt(r, t) < s) m.set(key, { t, s });
  }
  function onLens(ev) {
    lens.feed.unshift(ev);
    if (lens.feed.length > 40) lens.feed.length = 40;
    lens.calls++; lens.tokens += ev.tokens || 0;
    // Replayed history (the page opened after the calls) fills the feed but
    // does not glow.
    if (Date.now() - ev.time < 5000) {
      const t = Date.now();
      lens.last = t;
      for (const n of ev.nodes) {
        if (n.ext) continue;
        const s = n.focus ? 1 : 0.7;
        bump(lens.hot, n.id, t, s);
        if (n.pkg) bump(lens.pkgHot, n.pkg, t, s);
        if (n.focus && !architecture) lens.ripples.push({ n, t });
      }
      if (lens.hot.size > 5000) {
        for (const [k, r] of lens.hot) if (t - r.t > LENS_TAU * 8) lens.hot.delete(k);
      }
      const dot = $('lens-dot');
      dot.classList.remove('blink'); void dot.offsetWidth; dot.classList.add('blink');
      const focus = ev.nodes.find((n) => n.focus && !n.ext);
      if (architecture) board.light(ev.nodes);
      if (lens.follow && focus) follow(focus);
    }
    renderFeed();
  }
  // follow flies to what the agent asked about, opening its package if it
  // is not in this view.
  // It waits while the user is busy (camera, keys, clicks in the panels, a
  // focused search box) and moves at most every 1.5 s, so a burst of calls
  // does not make the view jump from package to package.
  function follow(n) {
    const now = performance.now();
    if (now - Math.max(S.lastInput, architecture ? board.lastMove : 0) < 2500 || now - lens.followAt < 1500 || document.activeElement === searchEl) return;
    lens.followAt = now;
    if (architecture) { board.follow(n); return; }
    const i = lensIndex(n);
    if (i !== undefined) { flyTo(i); return; }
    if (n.pkg) openPackage(n.pkg, n.name === n.pkg ? null : n.id, false); // a package's name is its pkg
  }
  function argText(a) {
    if (!a) return '';
    const main = a.name ?? a.query ?? a.path ?? (Array.isArray(a.names) ? a.names.join(', ') : undefined);
    const rest = Object.entries(a).filter(([k]) => !['name', 'query', 'path', 'names'].includes(k)).map(([k, v]) => k + '=' + v);
    return [main, ...rest].filter((x) => x !== undefined && x !== '').join(' ');
  }
  function ago(ms) {
    const s = Math.max(0, Math.round((Date.now() - ms) / 1000));
    return s < 60 ? s + 's' : s < 3600 ? Math.round(s / 60) + 'm' : Math.round(s / 3600) + 'h';
  }
  function renderFeed() {
    const ol = $('feed');
    ol.textContent = '';
    for (const ev of lens.feed.slice(0, 10)) {
      const li = document.createElement('li');
      if (!ev.ok) li.className = 'miss';
      const tool = document.createElement('span');
      tool.className = 'tool'; tool.textContent = ev.tool;
      const arg = document.createElement('span');
      arg.className = 'arg'; arg.textContent = argText(ev.args);
      const meta = document.createElement('span');
      meta.className = 'meta';
      const count = ev.nodes.length + (ev.more || 0);
      const nodes = count ? count + (count === 1 ? ' node · ' : ' nodes · ') : '';
      meta.textContent = (ev.ok ? nodes : 'unresolved · ') + ev.tokens + ' tok · ' + ago(ev.time);
      li.append(tool, arg, meta);
      const target = ev.nodes.find((n) => n.focus && !n.ext) || ev.nodes.find((n) => !n.ext);
      if (target) {
        li.classList.add('go');
        li.title = target.name;
        li.onclick = () => architecture ? board.follow(target) : focusId(target.id);
      }
      ol.appendChild(li);
    }
    $('lens-total').textContent = lens.calls
      ? `${lens.calls} call${lens.calls === 1 ? '' : 's'} · ${lens.tokens.toLocaleString('en-US')} tokens answered`
      : 'waiting for the agent’s first tool call';
  }
  function connectLens() {
    const es = new EventSource('/api/events');
    const box = $('lens'), state = $('lens-state');
    es.onopen = () => {
      lens.on = true; box.hidden = false; state.textContent = '';
      $('lens-dot').classList.remove('off');
      legend(); renderFeed();
    };
    es.onmessage = (m) => {
      let ev;
      try { ev = JSON.parse(m.data); } catch { return; }
      onLens(ev);
    };
    es.onerror = () => {
      // Never connected: no MCP server in this process (plain serve).
      if (!lens.on) { es.close(); return; }
      // Connected before: the agent session ended; the browser retries.
      $('lens-dot').classList.add('off');
      state.textContent = 'disconnected';
    };
    const toggle = $('follow');
    toggle.checked = lens.follow;
    toggle.onchange = () => { lens.follow = toggle.checked; preference(lens.follow); };
    setInterval(() => { if (lens.feed.length) renderFeed(); }, 1000);
  }

  // ----------------------------------------------------------------- chrome
  function crumbs() {
    const el = $('crumbs');
    el.textContent = '';
    const root = document.createElement('a');
    root.textContent = S.view && S.view.view === 'packages' ? S.view.title : 'packages';
    root.onclick = () => openPackages();
    el.appendChild(root);
    if (S.pkg) {
      const sep = document.createElement('span');
      sep.className = 'sep'; sep.textContent = '/';
      const cur = document.createElement('span');
      cur.textContent = S.pkg;
      el.append(sep, cur);
    }
  }
  function legend() {
    const el = $('legend');
    el.textContent = '';
    const item = (html) => { const s = document.createElement('span'); s.innerHTML = html; el.appendChild(s); };
    const rgb = (c, a = 1) => `rgba(${c.slice(0, 3).map((x) => Math.round(Math.min(x, 1) * 255)).join(',')},${a})`;
    if (S.pkg) {
      const kinds = [...new Set(S.nodes.filter((n) => !n.outer).map((n) => n.kind))];
      for (const k of kinds) item(`<span class="dot${SHAPE[k] === 1 ? ' ring' : ''}" style="background:${rgb(KIND[k] || KIND.func)};border-color:${rgb(KIND[k] || KIND.func)}"></span>${k}`);
      if (S.nodes.some((n) => n.outer)) item(`<span class="dot" style="background:rgba(120,130,150,1)"></span>other packages`);
    } else {
      const groups = [...new Set(S.nodes.map((n) => n.group))].slice(0, 12);
      for (const g of groups) item(`<span class="dot" style="background:${rgb(groupColor(g))}"></span>${escapeHTML(g)}`);
    }
    if (lens.on) item(`<span class="dot" style="background:${rgb(AGENT)}"></span>agent is looking`);
    for (const k of [...new Set(S.links.map((l) => l.kind))]) {
      const c = EDGE[k] || EDGE.references;
      item(`<span class="sw${k === 'dispatch' ? ' dash' : ''}" style="border-color:${rgb(c, Math.min(c[3] * 1.8, 1))}"></span>${EDGE_LABEL[k] || k}`);
    }
  }
  function status(extra) {
    const v = S.view;
    if (!v) return;
    let s = `${v.nodes.length} nodes · ${v.links.length} links`;
    if (v.omitted) s += ` · ${v.omitted} not shown`;
    const el = $('status');
    el.textContent = s;
    const note = extra || v.note;
    if (note) { const n = document.createElement('div'); n.className = 'note'; n.textContent = note; el.prepend(n); }
  }
  function toast(msg) { status(msg); }
  function escapeHTML(s) { return s.replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c])); }
  $('close').onclick = deselect;
  $('refresh').onclick = () => architecture ? board.refresh() : (S.pkg ? openPackage(S.pkg, null, true) : openPackages(true));
  $('lens-toggle').onclick = () => {
    const open = $('lens').classList.toggle('expanded');
    $('lens-toggle').setAttribute('aria-expanded', String(open));
  };
  const placeholder = searchEl.placeholder;
  let frameID;
  const board = createBoard(api, gl && ((id,line) => mode(false,id,line)));
  function mode(show,id,line) {
    if (show === architecture) return;
    if (!show) board.pause();
    architecture = show;
    document.body.classList.toggle('architecture', show);
    $('mode-board').setAttribute('aria-pressed', String(show));
    $('mode-graph').setAttribute('aria-pressed', String(!show));
    $('board').hidden = !show;
    clearTimeout(searchTimer);
    searchEl.placeholder = show ? 'Find a card or symbol  ( / )' : placeholder;
    searchEl.value = '';
    results.hidden = true;
    hits = [];
    if (show) {
      cancelAnimationFrame(frameID);
      board.resume();
    } else {
      history.replaceState(null,'',location.pathname+location.search);
      if (id) focusId(id,line);
      else if (!S.view) openPackages();
      frameID = requestAnimationFrame(frame);
    }
  }
  $('mode-board').onclick = () => mode(true);
  $('mode-graph').onclick = () => mode(false);
  const boardURL = () => location.hash.split('?')[0]==='#architecture';
  window.addEventListener('hashchange',()=>{
    if (architecture && boardURL()) board.resume();
    else mode(!gl || boardURL());
  });

  if (!gl) {
    $('mode-graph').disabled = true;
    $('mode-graph').title = 'WebGL is unavailable in this browser';
    mode(true);
  } else if (boardURL()) {
    mode(true);
  } else {
    resize();
    openPackages();
    frameID = requestAnimationFrame(frame);
  }
  connectLens();
})();
