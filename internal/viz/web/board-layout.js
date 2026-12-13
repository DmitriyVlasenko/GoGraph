// Deterministic layout for the bounded architecture projection.
'use strict';
const BoardLayout = (() => {
  const width = 218, height = 104, dx = 366, dy = 194;
  const technologyFilters = [
    ['database','Databases'], ['cache','Cache'], ['messaging','Messaging'], ['metrics','Metrics'],
    ['logging','Logging'], ['observability','Observability'], ['rpc','RPC'], ['storage','Object storage'],
    ['tasks','Background jobs'], ['search','Search'],
  ];
  const isTechnology = kind => technologyFilters.some(([key]) => key === kind);
  function arrange(nodes, links, narrow, mode) {
    const byID = new Map(nodes.map(n => [n.id, n]));
    const reach = new Map(nodes.map(n => [n, new Set([n])]));
    for (const l of links) reach.get(byID.get(l.source)).add(byID.get(l.target));
    // Transitive closure is small (at most 64 cards). Mutually reachable
    // nodes share a column. Longest paths rank the resulting acyclic graph.
    for (const k of nodes) for (const set of reach.values()) {
      if (set.has(k)) for (const n of reach.get(k)) set.add(n);
    }
    const ranks = new Map();
    function rank(n) {
      if (!ranks.has(n)) {
        let r = 0;
        for (const p of nodes) {
          if (reach.get(p).has(n) && !reach.get(n).has(p)) r = Math.max(r, rank(p) + 1);
        }
        ranks.set(n, r);
      }
      return ranks.get(n);
    }
    const columns = [];
    for (const n of nodes) (columns[rank(n)] ??= []).push(n);
    if (mode==='overview') {
      // Put a destination shared across ranks on the outside of the row.
      const degree=n=>links.filter(l=>l.target===n.id).length;
      for (const col of columns) col.sort((a,b)=>degree(a)-degree(b));
    }
    // With two clients of shared products, put the clients on opposite
    // sides. Each operation then has its own lane and label.
    if(mode==='services' && columns.length===2 && columns[0].length===2 && columns[0].every(n=>links.some(l=>l.source===n.id)) &&
        columns[1].length>=2 && columns[1].length<=4 &&
        columns[1].every(n=>isTechnology(n.kind))) {
      const clients=columns[0], products=columns[1];
      const weight=n=>links.filter(l=>l.target===n.id).reduce((sum,l)=>sum+(l.source===clients[0].id?-1:1),0);
      products.sort((a,b)=>weight(a)-weight(b));
      if(narrow) {
        [clients[0],...products,clients[1]].forEach((n,i)=>{n.x=0; n.y=i*144;});
        return;
      }
      products.forEach((n,i)=>{ n.x=440; n.y=(i-(products.length-1)/2)*178; });
      clients.forEach((n,i)=>{
        n.x=i*880;
        const targets=links.filter(l=>l.source===n.id).map(l=>byID.get(l.target).y);
        n.y=targets.reduce((sum,y)=>sum+y,0)/targets.length;
      });
      return;
    }
    if (narrow && nodes.length <= (mode==='detailed'?4:10)) {
      columns.flat().forEach((n,i) => { n.x=0; n.y=i*(mode==="detailed"?168:nodes.length===2?182:136); });
      return;
    }
    let x = 0;
    const rows = Math.max(4, Math.ceil(Math.sqrt(nodes.length)));
    for (const col of columns) {
      for (let i = 0; i < col.length; i += rows) {
        const part = col.slice(i, i + rows);
        part.forEach((n, j) => {
          n.x = x;
          n.y = (j - (part.length - 1) / 2) * (mode==='flow'?144:dy);
          if (mode==='overview' && nodes.length<=6) n.y=j*dy;
          if (mode==='flow' && part.length===1) {
            const source=byID.get(links.find(l=>l.target===n.id)?.source);
            if (source && source.x<x) n.y=source.y;
          }
        });
        // A shared sink can sit below its nearest caller. The long
        // dependency then arrives from the side, avoiding a crossing.
        if (mode==='overview' && part.length===2 && columns.length===3 &&
            col===columns[2] && columns[1].length===1 && columns[0].length===1 &&
            links.filter(l=>l.target===part[1].id).length===2) part[1].x-=dx;
        x += mode==='services'?440:mode==='flow'?294:mode==='overview' && part.some(n=>links.some(l=>l.source===n.id && l.mark==='inferred'))?434:dx;
      }
    }
  }

  function bounds(nodes) {
    const xs = nodes.map(n => n.x), ys = nodes.map(n => n.y);
    const x = Math.min(...xs), y = Math.min(...ys);
    return { x, y, w: Math.max(...xs) - x + width, h: Math.max(...ys) - y + height };
  }

  // Try the closest clear gutter first. Detour above or below intervening
  // cards when a long link would pass through them.
  function route(a, b, nodes, offset, incoming) {
    const right = b.x >= a.x;
    const dir = right ? 1 : -1;
    const x = a.x + (right ? width : 0), y = a.y + height / 2 + offset;
    const u = b.x + (right ? 0 : width), v = b.y + height / 2 + incoming;
    const clear = points => points.every(([x1,y1], i) => {
      if (!i) return true;
      const [x0,y0] = points[i-1];
      return !nodes.some(n => Math.max(x0,x1) > n.x && Math.min(x0,x1) < n.x + width &&
        Math.max(y0,y1) > n.y && Math.min(y0,y1) < n.y + height);
    });
    if ((u-x)*dir < 48) {
      const s = b.y > a.y ? 1 : -1;
      const xx = a.x + width/2 + offset, uu = b.x + width/2 + incoming;
      const yy = a.y + (s > 0 ? height : 0), vv = b.y + (s > 0 ? 0 : height);
      const mid = (yy+vv)/2;
      const vertical = [[xx,yy],[xx,mid],[uu,mid],[uu,vv]];
      if (clear(vertical)) return vertical;
      for (const side of [s,-s]) {
        const start = a.x + (side > 0 ? width : 0), end = b.x + (side > 0 ? width : 0);
        const bend = (side > 0 ? Math.max(start,end) : Math.min(start,end)) + side*(36+offset+Math.min(40,Math.abs(v-y)/12));
        const around = [[start,y],[bend,y],[bend,v],[end,v]];
        if (clear(around)) return around;
      }
      return vertical;
    }
    if (Math.abs(b.x-a.x)>=dx && b.y>a.y+height && !nodes.some(n=>n!==a && n.x===a.x && n.y>a.y && n.y<=b.y)) {
      const down=[[a.x+width/2,a.y+height],[a.x+width/2,v],[u,v]];
      if (clear(down)) return down;
    }
    const start = x + dir*(32 + offset/2), end = u - dir*(32 + offset/2);
    for (const bend of [(x+u)/2 + (offset ? 16-Math.abs(offset) : 0)*dir, start, end]) {
      const elbow = [[x,y],[bend,y],[bend,v],[u,v]];
      if (clear(elbow)) return elbow;
    }
    const middle = (y+v)/2;
    const lanes = nodes.flatMap(n => [n.y-36+offset, n.y+height+36+offset]);
    lanes.sort((l,r) => Math.abs(l-middle)-Math.abs(r-middle));
    for (const lane of lanes) {
      const path = [[x,y],[start,y],[start,lane],[end,lane],[end,v],[u,v]];
      if (clear(path)) return path;
    }
    return [[x,y],[start,y],[start,v],[u,v]];
  }

  function rounded(points) {
    const p = points.filter(([x,y], i) => !i || x !== points[i-1][0] || y !== points[i-1][1]);
    let d = 'M' + p[0];
    for (let i=1; i<p.length-1; i++) {
      const [x,y] = p[i];
      const rel = ([u,v]) => [x + Math.sign(u-x)*Math.min(12,Math.abs(u-x)/2),
        y + Math.sign(v-y)*Math.min(12,Math.abs(v-y)/2)];
      d += ' L' + rel(p[i-1]) + ' Q' + p[i] + ' ' + rel(p[i+1]);
    }
    return d + ' L' + p.at(-1);
  }

  function label(points, w, occupied) {
    const segments = points.slice(1).map(([x,y],i) => {
      const [u,v] = points[i];
      return {x,y,u,v, length:Math.abs(x-u)+Math.abs(y-v)};
    }).sort((a,b) => b.length-a.length);
    // A nearly horizontal elbow can fit a wider label over its bend.
    const [x0,y0] = points[0], [x1,y1] = points.at(-1);
    if (points.length===4 && Math.abs(y0-y1)<20 && Math.abs(x1-x0)>w+12) {
      segments.unshift({x:x0,y:y0,u:x1,v:y1,length:Math.abs(x1-x0)});
    }
    for (const {x,y,u,v,length} of segments) {
      if (length < 28) continue;
      for (const t of [0.5,0.3,0.7]) {
        const cx = x+(u-x)*t, cy = y+(v-y)*t;
        if (occupied.some(r => Math.abs(r.x-cx)<(w+r.w)/2+5 && Math.abs(r.y-cy)<(24+r.h)/2+5)) continue;
        occupied.push({x:cx,y:cy,w,h:24});
        return [cx,cy];
      }
    }
    return null; // Keep the full relation in the hover title and inspector.
  }
  function prepare(data,narrow) {
    const byID=new Map(data.nodes.map(n=>[n.id,n]));
    arrange(data.nodes,data.links,narrow,data.mode);
    for (const n of data.nodes) {
      const spread = (links, other, key) => {
        links.sort((a,b)=>byID.get(a[other]).y-byID.get(b[other]).y);
        links.forEach((l,i)=>{ l[key]=(i-(links.length-1)/2)*Math.min(16,60/links.length); });
      };
      spread(data.links.filter(l=>l.source===n.id),'target','offset');
      spread(data.links.filter(l=>l.target===n.id),'source','incoming');
    }
    return byID;
  }
  function geometry(data,byID) {
    const occupied=data.nodes.map(n=>({x:n.x+width/2,y:n.y+height/2,w:width,h:height}));
    for(const l of data.links) {
      l.points=route(byID.get(l.source),byID.get(l.target),data.nodes,l.offset,l.incoming);
      if(l.label==='go') byID.get(l.target).asyncCall=true;
      const tag=l.mark==='inferred'?'Possible · '+l.label:l.mark?'? '+(l.label==='go'?'go · ':'')+l.mark:
        ['route','calls'].includes(l.label)?'':l.label;
      l.text=tag.length>24?tag.slice(0,23)+'…':tag;
      l.w=l.text.length*7.4+18;
      l.pos=tag && label(l.points,l.w,occupied);
      if (!l.pos && l.mark==='inferred') {
        l.text='Possible'; l.w=78;
        l.pos=label(l.points,l.w,occupied);
      }
      if(!l.pos && tag && l.points.every(p=>Math.abs(p[0]-l.points[0][0])<=24)) {
        l.pos=label([l.points[0],l.points.at(-1)],l.w,occupied);
      }
    }
  }
  function fit(nodes,w,h) {
    const b=nodes.length?bounds(nodes):{x:0,y:0,w:1,h:1};
    const z=Math.max(.08,Math.min(1.18,(w-52)/(b.w+30),(h-40)/(b.h+12)));
    return {x:w/2-(b.x+b.w/2)*z,y:h/2-(b.y+b.h/2)*z,z};
  }
  return {width,height,arrange,bounds,route,rounded,label,prepare,geometry,fit,isTechnology,technologyFilters};
})();
