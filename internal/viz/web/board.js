'use strict';

function createBoard(api, open3D) {
  const $ = id => document.getElementById(id);
  const surface = $('surface'), world = $('world'), inspector = $('inspector');
  const {width:W, height:H} = BoardLayout;
  const storage = new Map();
  const narrow = matchMedia('(max-width: 720px)');
  const shapes = {
    service: 'M4 4h16v6H4zM4 14h16v6H4zM7 7h1m-1 10h1',
    command: 'M3 4h18v16H3zM7 9l3 3-3 3m6 0h4',
    route: 'M3 12h18m-6-6 6 6-6 6M3 6v12',
    package: 'M12 3 3 8v9l9 5 9-5V8zM3 8l9 5 9-5m-9 5v9M8 5l9 5',
    http: 'M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0M3 12h18M12 3q-8 9 0 18 8-9 0-18',
    cache:'M12 3 2 8l10 5 10-5-10-5ZM2 12l10 5 10-5M2 16l10 5 10-5',
    messaging:'M5 9a3 3 0 1 0 0 6 3 3 0 1 0 0-6Zm14-7a3 3 0 1 0 0 6 3 3 0 1 0 0-6Zm0 14a3 3 0 1 0 0 6 3 3 0 1 0 0-6ZM8 12h4l4-7m-4 7 4 7',
    database:'M4 6a8 3 0 1 0 16 0 8 3 0 1 0-16 0v12a8 3 0 0 0 16 0V6M4 12a8 3 0 0 0 16 0',
    sql: 'M4 6a8 3 0 1 0 16 0 8 3 0 1 0-16 0v12a8 3 0 0 0 16 0V6M4 12a8 3 0 0 0 16 0',
    code: 'M7 7l-5 5 5 5m10-10 5 5-5 5M14 4l-4 16',
  };
  let data, byID, key, camera, picked, drag, request = 0, lastMove = 0, matches = [], hit = -1;
  let service = '', compact = false;
  const clamp = z => Math.min(2.5, Math.max(0.08, z));
  const isCommand = n => ['command','service'].includes(n.kind);
  const idOf = n => n.id || JSON.stringify([n.source,n.target,n.label,n.mark]);
  const el = (tag, cls, text) => {
    const node = document.createElement(tag);
    node.className = cls;
    node.textContent = text || '';
    return node;
  };
  const controls=boardControls(api,button,el,save,refresh,select,open3D);
  let renderedScope;
  const capture=boardCapture(()=>({data,camera,byID,picked,scope:renderedScope,
    width:surface.clientWidth,height:surface.clientHeight}),shapes);
  function button(parent, text, fn, cls = '') {
    const b = el('button', cls, text);
    b.onclick = fn;
    parent.append(b);
    return b;
  }
  function svg(tag, attrs) {
    const n = document.createElementNS('http://www.w3.org/2000/svg', tag);
    for (const [k,v] of Object.entries(attrs)) n.setAttribute(k, v);
    return n;
  }
  function save() {
    if (!data) return;
    const pins = data.nodes.filter(n => n.pinned).map(n => [n.id,n.x,n.y]);
    const state = JSON.stringify({pins, camera, width:surface.clientWidth, height:surface.clientHeight,
      selected:picked && idOf(picked)});
    storage.set(key, state);
    try { localStorage.setItem(key, state); } catch { /* Memory-only layout. */ }
  }
  function restore() {
    let state = {};
    try { state = JSON.parse(storage.get(key) || localStorage.getItem(key)) || {}; } catch {}
    if (Array.isArray(state.pins)) for (const pin of state.pins) {
      if (!Array.isArray(pin)) continue;
      const [id,x,y] = pin, n = byID.get(id);
      if (n && Number.isFinite(x) && Number.isFinite(y)) Object.assign(n,{x,y,pinned:true});
    }
    const c = state.camera;
    if (c && state.width===surface.clientWidth && state.height===surface.clientHeight &&
        [c.x,c.y,c.z].every(Number.isFinite)) camera = {...c,z:clamp(c.z)};
    else fit(true);
    return [...data.nodes,...data.links].find(n => idOf(n) === state.selected);
  }
  function transform() {
    if (!camera) return;
    const {x,y,z} = camera;
    world.style.transform = `translate(${x}px,${y}px) scale(${z})`;
    surface.style.backgroundSize = (22*z < 13 ? 88*z : 22*z) + 'px ' + (22*z < 13 ? 88*z : 22*z) + 'px';
    surface.style.backgroundPosition = x + 'px ' + y + 'px';
    $('zoom-value').textContent = Math.round(z*100) + '%';
  }
  function fit(initial=false) {
    if (!data) return;
    const w = surface.clientWidth, h = surface.clientHeight;
    camera=BoardLayout.fit(data.nodes,w,h);
    const z=camera.z;
    // Keep labels readable on first entry. Explicit Fit always shows the whole map.
    if (initial && z<0.70 && data.nodes.length) {
      const first = data.nodes.find(n=>n.kind==='route') || data.nodes[0];
      camera = narrow.matches?{x:(w-W)/2-first.x,y:20-first.y,z:1}:
          {x:Math.min(80,w/2-W*0.4)-first.x*0.8,y:h/2-(first.y+H/2)*0.8,z:0.8};
    }
    transform();
  }
  function zoom(value, x=surface.clientWidth/2, y=surface.clientHeight/2) {
    if (!camera) return;
    const z = clamp(value), ratio = z/camera.z;
    camera = {x:x+(camera.x-x)*ratio,y:y+(camera.y-y)*ratio,z};
    transform();
    save();
  }
  function center(n) {
    const z = Math.max(camera.z, 0.9);
    inspector.classList.remove('left');
    const side = inspector.hidden || narrow.matches ? 0 : inspector.offsetWidth;
    const bottom = inspector.hidden || !narrow.matches ? 0 : inspector.offsetHeight;
    camera = {x:(surface.clientWidth-side)/2-(n.x+W/2)*z,y:(surface.clientHeight-bottom)/2-(n.y+H/2)*z,z};
    transform();
    save();
  }

  function drawCard(n) {
    const card = el('div','block ' + n.kind);
    card.tabIndex=0;
    card.setAttribute('role','button');
    card.onkeydown=e=>{if(e.target===card && ['Enter',' '].includes(e.key)){ e.preventDefault();select(n); }};
    if(n.mark) card.classList.add('uncertain');
    const icon = svg('svg',{viewBox:'0 0 24 24','aria-hidden':'true'});
    icon.append(svg('path',{d:shapes[n.kind] || (n.kind==='shared' ? shapes.package : shapes.code)}));
    const top = el('span','block-top');
    const canExpand = n.kind==='component' || isCommand(n) || (service && n.kind==='package');
    top.append(icon, el('span','',n.mark?'Possible · '+n.mark:n.kind === 'route' ? 'HTTP route' : n.kind));
    if (canExpand) top.append(el('span','enter','↗'));
    const detail = n.kind==='package' && service
      ? `${n.evidence.length + (n.more||0)} symbols  ·  ${n.detail}` : n.detail;
    if(data.links.some(l=>l.target===n.id && l.label==='go')) top.append(el('span','async-call','go'));
    card.append(top,el('strong','',n.name),el('span','block-detail',detail));
    if(data.mode==='overview' && isCommand(n) && n.routes) {
      card.lastChild.remove();
      const r=data.routes?.find(r=>r.service===n.id);
      const chip=button(card,n.routes===1 && r?r.name:n.routes+' routes',()=>n.routes===1 && r?controls.flow(r):controls.picker(true,'','',n.id),'route-chip');
      chip.onpointerdown=e=>e.stopPropagation();
      chip.ondblclick=e=>e.stopPropagation();
    }
    card.title = n.name + ' · ' + detail + (canExpand ? ' · Double-click to open' : '');
    n.card = card;
    card.style.transform = `translate(${n.x}px,${n.y}px)`;
    card.onpointerdown = e => startDrag(e,n);
    card.onclick = e => { if (!e.detail && e.target===card) select(n); };
    card.ondblclick = () => open(n);
    $('blocks').append(card);
  }

  function drawLinks() {
    $('relation').hidden=true;
    const layer = $('wires');
    layer.replaceChildren();
    const defs = svg('defs',{});
    for (const [name,color] of [['solid','#8498b1'],['possible','#d79f66'],['active','#59e1ca']]) {
      const marker = svg('marker',{id:'tip-'+name,viewBox:'0 0 10 10',refX:9,refY:5,markerWidth:8,markerHeight:8,orient:'auto',markerUnits:'userSpaceOnUse'});
      marker.append(svg('path',{d:'M0 0L10 5L0 10Z',fill:color}));
      defs.append(marker);
    }
    layer.append(defs);
    BoardLayout.geometry(data,byID);
    const tags = [];
    for (const l of data.links) {
      const a = byID.get(l.source), b = byID.get(l.target);
      const points = l.points;
      const d = BoardLayout.rounded(points);
      const g = svg('g',{class:'wire' + (l.mark ? ' possible' : ''),role:'button',tabindex:0});
      const title = svg('title',{});
      title.textContent = `${a.name} → ${b.name} · ${l.label} ${l.mark||''}`;
      if(l.mark==='inferred') title.textContent+=' · Possible destination by method and path only';
      const describe=()=>{ $('relation').textContent=title.textContent; $('relation').hidden=false; };
      g.onfocus=g.onmouseenter=describe;
      g.onblur=g.onmouseleave=()=>{$('relation').hidden=true;};
      g.setAttribute('aria-label',title.textContent);
      g.append(title,svg('path',{d,class:'wire-hit'}),svg('path',{d,class:'stroke'}));
      g.onclick = () => select(l);
      g.onkeydown = e => { if (e.key==='Enter') select(l); };
      l.wire = g;
      layer.append(g);
      const {text:short,w,pos}=l;
      l.tag = null;
      if (pos) {
        const tag = svg('g',{class:'wire-tag'+(l.mark?' possible':''),transform:'translate('+pos+')'});
        tag.append(svg('rect',{x:-w/2,y:-11,width:w,height:22,rx:6}),svg('text',{y:4,'text-anchor':'middle'}));
        tag.lastChild.textContent = short;
        tag.onclick = g.onclick;
        tag.onmouseenter=describe;
        tag.onmouseleave=g.onmouseleave;
        l.tag = tag;
        tags.push(tag);
      }
    }
    layer.append(...tags);
    markSelection();
  }
  function markSelection() {
    $('wires').classList.toggle('focused',!!picked);
    const near=new Set();
    for(const l of data.links) if(l===picked||l.source===picked?.id||l.target===picked?.id) {
      near.add(l.source);near.add(l.target);
    }
    for (const n of data.nodes) {
      n.card.classList.toggle('selected',n===picked);
      n.card.classList.toggle('neighbour',near.has(n.id));
    }
    for (const l of data.links) {
      const on = l===picked || (picked && (l.source===picked.id || l.target===picked.id));
      l.wire.classList.toggle('active',!!on);
      l.tag?.classList.toggle('active',!!on);
    }
  }
  function open(n) {
    if(isCommand(n) && ['overview','services'].includes(data.mode)) controls.go({mode:'overview',service:n.id});
    else if (isCommand(n)) controls.detailed('',n.id);
    else if(n.kind==='component'||service && n.kind==='package') controls.detailed(n.id);
    else if(n.kind==='group') controls.picker(false,n.id);
    else if (open3D) open3D(n.kind==='package'||n.kind==='shared' ? n.id : n.evidence[0].id);
  }
  function select(item) {
    picked = item;
    inspector.replaceChildren();
    inspector.hidden = !item;
    markSelection();
    if (!item) { save(); return; }
    const edge = !!item.source;
    inspector.classList.toggle('left', !edge && camera.x+(item.x+W)*camera.z > surface.clientWidth-inspector.offsetWidth-22);
    button(inspector,'×',()=>select(null),'dismiss').setAttribute('aria-label','Close inspector');
    inspector.append(el('small','eyebrow',edge ? 'Connection' : item.kind),
      el('h2','',edge ? byID.get(item.source).name+' → '+byID.get(item.target).name : item.name));
    const confidence = {
      dyn:'Possible call · VTA data flow',
      iface:'Possible call · unresolved interface',
      inferred:'Possible HTTP destination · method and path match only',
    };
    const detail = edge ? item.label : item.detail;
    inspector.append(el('p','',detail),el('span','confidence'+(item.mark?' possible':''),
      confidence[item.mark] || (item.kind==='service' ? 'Inferred role · HTTP code found' : 'Source fact')));
    controls.inspect(item);
    if (isCommand(item) && data.mode==='detailed') button(inspector,'Explore '+item.kind+' →',()=>open(item),'primary');
    if (service && item.kind==='package') button(inspector,'Expand symbols →',()=>open(item),'primary');
    if (open3D) {
      const id = item.kind==='package'||item.kind==='shared' ? item.id : item.evidence[0].id;
      button(inspector,'Open in 3D ↗',()=>open3D(id),'jump');
    }
    inspector.append(el('h3','eyebrow',item.kind==='package'&&service ? 'Symbols' : 'Source evidence'));
    for (const ev of item.evidence) {
      const row = el(open3D?'button':'div','proof');
      row.append(el('strong','',ev.name),el('span','',ev.detail),
        el('code','',ev.file+(ev.line?':'+ev.line:'')));
      if (open3D) row.onclick=()=>open3D(ev.id,ev.line);
      inspector.append(row);
    }
    if (item.more) inspector.append(el('p','',item.more+' more entries'));
    if(!edge && ['overview','services'].includes(data.mode)) {
      const adjacent=data.links.filter(l=>l.source===item.id||l.target===item.id);
      if(adjacent.length) inspector.append(el('h3','eyebrow','Immediate connections'));
      for(const l of adjacent) button(inspector,(l.mark?'Possible · ':'')+byID.get(l.source).name+' → '+byID.get(l.target).name+' · '+l.label,()=>select(l),'proof');
    }
    inspector.scrollTop = 0;
    if (!edge) {
      const rect=item.card.getBoundingClientRect(),box=inspector.getBoundingClientRect();
      if(rect.bottom>box.top && rect.top<box.bottom && rect.left<box.right && rect.right>box.left) center(item);
    }
    save();
  }

  function render() {
    compact = narrow.matches;
    service=data.service || '';
    controls.render(data);
    key = data.mode==='detailed'?'architecture.v1:'+JSON.stringify([data.module,service,data.expand||'',compact]):
      'architecture.v2:'+JSON.stringify([data.module,compact,...Object.entries(controls.scope).filter(([,v])=>v).sort()]);
    byID = BoardLayout.prepare(data,compact);
    const restored = restore();
    $('board-note').textContent = data.gap || data.note || (!data.nodes.length ? 'No production packages found' : '');
    $('blocks').replaceChildren();
    data.nodes.forEach(drawCard);
    drawLinks();
    transform();
    select(restored);
  }

  async function refresh() {
    const version=++request;
    const params = new URLSearchParams(controls.scope);
    for (const k of [...params.keys()]) if (!params.get(k)) params.delete(k);
    $('board-note').textContent = 'Loading architecture…';
    try {
      const next = await api('/api/architecture?'+params);
      if (version!==request) return;
      data=next;
      renderedScope=Object.fromEntries(params);
      const hash = '#architecture?'+params;
      if (location.hash!==hash) history.replaceState(null,'',hash);
      render();
      capture.start(data.capture);
      search($('search').value);
    } catch (err) {
      if (version!==request) return;
      if (err.message.startsWith('Choose a registration')) {
        await controls.go({mode:'overview'},false);
        if(data) controls.picker(true,'',params.get('route')||'');
        return;
      }
      if (err.message.startsWith('unknown') && params.toString()!=='mode=overview') {
        controls.go({mode:'overview'},false);
        return;
      }
      $('board-note').textContent = err.message;
    }
  }
  function resume() {controls.resume();refresh();}
  function back() {
    if (!inspector.hidden) select(null);
    else controls.back();
  }
  function startDrag(e,n) {
    if (e.button!==0 || !camera || drag) return;
    e.stopPropagation();
    const target = n ? n.card : surface;
    target.setPointerCapture(e.pointerId);
    drag = {id:e.pointerId,n,clientX:e.clientX,clientY:e.clientY,x:(n||camera).x,y:(n||camera).y};
  }
  surface.onpointerdown = e => {
    if (e.target===surface) startDrag(e,null);
  };
  surface.onpointermove = e => {
    if (!drag || drag.id!==e.pointerId) return;
    const dx=e.clientX-drag.clientX, dy=e.clientY-drag.clientY;
    if (!drag.moved && Math.hypot(dx,dy)<4) return;
    drag.moved=true;
    lastMove=performance.now();
    const n=drag.n;
    if (n) {
      n.x=drag.x+dx/camera.z; n.y=drag.y+dy/camera.z; n.pinned=true;
      n.card.style.transform=`translate(${n.x}px,${n.y}px)`;
      if (!drag.frame) drag.frame=requestAnimationFrame(()=>{if(drag) drag.frame=0; drawLinks();});
    } else {
      camera.x=drag.x+dx; camera.y=drag.y+dy;
      transform();
    }
  };
  surface.onpointerup = surface.onpointercancel = e => {
    if (!drag || drag.id!==e.pointerId) return;
    if (!drag.moved && e.type==='pointerup') select(drag.n);
    else save();
    drag=null;
  };
  surface.onwheel = e => {
    e.preventDefault();
    if (!camera) return;
    lastMove=performance.now();
    const rect=surface.getBoundingClientRect();
    zoom(camera.z*Math.exp(-e.deltaY*0.0015),e.clientX-rect.left,e.clientY-rect.top);
  };
  $('zoom-in').onclick=()=>zoom(camera?.z*1.2);
  $('zoom-out').onclick=()=>zoom(camera?.z/1.2);
  $('zoom-value').onclick=()=>zoom(1);
  $('fit-board').onclick=()=>{fit();save();};
  $('reset-board').onclick=()=>{
    if (!data) return;
    for (const n of data.nodes) n.pinned=false;
    camera=null; picked=null; save(); render();
  };
  window.addEventListener('resize',()=>{
    if (!data || $('board').hidden) return;
    if (narrow.matches!==compact) {
      for (const n of data.nodes) n.pinned=false;
      render();
    } else { controls.render(data);fit(true); }
  });

  function search(text) {
    if (!data) return;
    const q=text.trim().toLowerCase();
    matches=[]; hit=-1;
    const exact=[];
    for (const n of data.nodes) {
      const names=[n.name,...n.evidence.map(ev=>ev.name)];
      const match=q && [...names,n.detail,...(n.packages||[]),...(data.mode==='services'?n.evidence.map(ev=>ev.detail||''):[])].some(s=>s.toLowerCase().includes(q));
      n.card.classList.toggle('match',!!match);
      n.card.classList.toggle('muted',!!q&&!match);
      if (match) {
        const full=names.some(s=>s.toLowerCase()===q || s.toLowerCase().endsWith('.'+q));
        (full ? exact : matches).push(n);
      }
    }
    matches=exact.concat(matches);
    $('board-note').textContent = q ? (matches.length ? matches.length+' matches · Enter to focus' : ['overview','services'].includes(data.mode)?'Enter to search all members':'No matches in this view') : data.gap || data.note || (data.nodes.length ? '' : 'No production packages found');
  }
  function keyDown(e) {
    const input=$('search');
    if (document.activeElement===input) {
      if (e.key==='Escape') {input.value='';search('');input.blur();}
      if (e.key==='Enter' && !matches.length && ['overview','services'].includes(data?.mode)) controls.picker(false,'',input.value);
      if (e.key==='Enter' && matches.length) {
        hit=(hit+1)%matches.length;
        select(matches[hit]);center(matches[hit]);
      }
    } else if (e.key==='Escape') back();
    else if (e.key==='f') {fit();save();}
  }
  function contains(n, symbol) {
    return n.id===symbol.id || n.packages?.includes(symbol.pkg) ||
      ((n.kind==='shared' || n.kind==='package') && n.name===symbol.pkg) ||
      n.evidence.some(ev=>ev.id===symbol.id);
  }
  function light(symbols) {
    if (!data) return;
    for (const n of data.nodes) {
      if (!symbols.some(s=>!s.ext && contains(n,s))) continue;
      n.card.classList.add('lit');
      clearTimeout(n.timer);
      n.timer=setTimeout(()=>n.card.classList.remove('lit'),2200);
    }
  }
  function follow(symbol) {
    if (!data || drag) return;
    const n=data.nodes.find(n=>n.id===symbol.id) || data.nodes.find(n=>contains(n,symbol));
    if (n) center(n);
  }
  return {resume,refresh,light,follow,search,key:keyDown,get lastMove(){return lastMove;},
    pause(){capture.stop();request++;save();drag=null;}};
}
