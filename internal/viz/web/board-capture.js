'use strict';

// Paint only graph primitives. No DOM serialization, page screenshots,
// search input, source snippets or lens events are sent to the server.
function boardCapture(current,shapes) {
  let stream, epoch;
  const W=BoardLayout.width,H=BoardLayout.height;
  const palette={cache:'#ff9084',database:'#83bdff',messaging:'#d4a2ff',metrics:'#6bd6af',logging:'#e8be73',
    observability:'#6bd6af',rpc:'#70c1ff',storage:'#93bcff',tasks:'#e7b486',search:'#c6a8ff',
    command:'#5ee1c3',service:'#5ee1c3',component:'#98c5ff',route:'#70c1ff',
    http:'#70c1ff',sql:'#ffc373',interface:'#ffc373',func:'#97dba7',method:'#97dba7',var:'#97dba7'};
  function paint(req,state) {
    const a=req.board||state.data;
    const separate=!!req.board;
    const w=separate?1600:state.width,h=separate?1000:state.height;
    const byID=separate?BoardLayout.prepare(a,false):state.byID;
    if(separate) BoardLayout.geometry(a,byID);
    const cam=separate?BoardLayout.fit(a.nodes,w,h):state.camera;
    const scale=Math.min(1,1600/w,1000/h);
    const canvas=document.createElement('canvas');
    canvas.width=Math.floor(w*scale);canvas.height=Math.floor(h*scale);
    const ctx=canvas.getContext('2d');
    ctx.scale(scale,scale);
    ctx.fillStyle='#0d1119';ctx.fillRect(0,0,w,h);
    ctx.save();
    ctx.translate(cam.x,cam.y);ctx.scale(cam.z,cam.z);
    const x0=-cam.x/cam.z,x1=x0+w/cam.z,y0=-cam.y/cam.z,y1=y0+h/cam.z;
    const gap=22*cam.z<13?88:22;
    ctx.fillStyle='#303a4c';
    for(let x=Math.floor(x0/gap)*gap;x<x1;x+=gap) for(let y=Math.floor(y0/gap)*gap;y<y1;y+=gap) ctx.fillRect(x,y,1.5,1.5);
    const badges=[];
    const mono='Consolas,monospace';
    function box(x,y,bw,bh,r,fill,stroke) {
      ctx.beginPath();ctx.roundRect(x,y,bw,bh,r);
      ctx.fillStyle=fill;ctx.fill();ctx.strokeStyle=stroke;ctx.stroke();
    }
    function text(value,x,y,font,color,max) {
      ctx.font=font;ctx.fillStyle=color;
      if(max && ctx.measureText(value).width>max) {
        while(value.length && ctx.measureText(value+'…').width>max) value=value.slice(0,-1);
        value+='…';
      }
      ctx.fillText(value,x,y);
    }
    function badge(index,x,y) {badges.push({index,x:x*cam.z+cam.x,y:y*cam.z+cam.y});}
    // A connector can cross the viewport with both endpoints off-screen.
    function middle(path) {
      const segments=[];
      for(let i=1;i<path.length;i++){
        const [x,y]=path[i-1],[u,v]=path[i];
        const left=Math.max(x0,Math.min(x,u)),right=Math.min(x1,Math.max(x,u));
        const top=Math.max(y0,Math.min(y,v)),bottom=Math.min(y1,Math.max(y,v));
        if(left<=right&&top<=bottom) segments.push({x:(left+right)/2,y:(top+bottom)/2,len:right-left+bottom-top});
      }
      return segments.sort((a,b)=>b.len-a.len)[0];
    }
    a.links.forEach((l,i)=>{
      const p=middle(l.points);
      if(!p) return;
      badge(a.nodes.length+i,p.x,p.y);
      const active=!separate && l.wire.classList.contains('active');
      ctx.globalAlpha=!separate && state.picked && !active ? .38 : 1;
      ctx.strokeStyle=active?'#59e1ca':l.mark?'#cf9866':'#788da7';ctx.lineWidth=active?2.4:1.6;
      ctx.setLineDash(l.mark?[6,6]:[]);
      ctx.stroke(new Path2D(BoardLayout.rounded(l.points)));
      ctx.setLineDash([]);
      const [x,y]=l.points.at(-1),[u,v]=l.points.at(-2);
      ctx.save();ctx.translate(x,y);ctx.rotate(Math.atan2(y-v,x-u));
      ctx.fillStyle=ctx.strokeStyle;ctx.fill(new Path2D('M0 0L-9 -4L-9 4Z'));ctx.restore();
      if(l.pos) {
        const [cx,cy]=l.pos;
        box(cx-l.w/2,cy-11,l.w,22,6,'#131b28','#344155');
        ctx.textAlign='center';text(l.text,cx,cy+4,'12px '+mono,l.mark?'#ffbf87':'#becfe4');ctx.textAlign='left';
      }
      ctx.globalAlpha=1;
    });
    a.nodes.forEach((n,i)=>{
      const {x,y}=n;
      if(x>=x1||x+W<=x0||y>=y1||y+H<=y0) return;
      badge(i,x+W-13,y+13);
      const tone=palette[n.kind]||'#b5a1fa';
      const selected=!separate && n===state.picked;
      const has=cls=>!separate && n.card.classList.contains(cls);
      ctx.globalAlpha=has('muted') ? .33 : 1;
      ctx.lineWidth=selected?3:1;
      if(n.mark)ctx.setLineDash([6,5]);
      box(x,y,W,H,13,'#19212f',has('lit')?'#ffba56':selected||has('match')?tone:has('neighbour')?'#58b9ac':tone+'88');
      ctx.setLineDash([]);
      ctx.save();ctx.translate(x+16,y+14);ctx.scale(.75,.75);ctx.strokeStyle=tone;
      ctx.lineWidth=1.7;ctx.stroke(new Path2D(shapes[n.kind]||shapes.code));ctx.restore();
      const kind=n.mark?'Possible · '+n.mark:n.kind==='route'?'HTTP route':n.kind;
      text(kind.toUpperCase()+(n.asyncCall?' · go':''),x+42,y+27,'600 11px system-ui',tone,140);
      text(n.name,x+16,y+58,'600 17px '+mono,'#dde6f4',W-32);
      const route=n.kind==='service' && a.mode==='overview' && n.routes===1 && a.routes?.find(r=>r.service===n.id);
      const detail=n.kind==='package'&&a.service?(n.evidence.length+(n.more||0))+' symbols · '+n.detail:n.detail;
      text(route?route.name:detail,x+16,y+82,'13px system-ui',route?'#9dd7ff':'#a9b6ca',W-32);
      ctx.globalAlpha=1;
    });
    ctx.restore();
    badges.sort((a,b)=>a.index-b.index);
    ctx.textAlign='center';ctx.lineWidth=1.5;
    const placed=[];
    const labels=a.links.filter(l=>l.pos).map(l=>({x:l.pos[0]*cam.z+cam.x,y:l.pos[1]*cam.z+cam.y,w:l.w*cam.z,h:22*cam.z}));
    badges.forEach(({x,y,index},i)=>{
      const link=index>=a.nodes.length;
      const candidates=link?[[0,-20],[0,20],[18,0],[-18,0],[0,-32],[0,32],[0,0]]:[[0,0],[-26,0],[0,26]];
      for(const [dx,dy] of candidates) {
        const u=Math.max(13,Math.min(w-13,x+dx)),v=Math.max(13,Math.min(h-13,y+dy));
        if(link && labels.some(p=>Math.abs(p.x-u)<p.w/2+12 && Math.abs(p.y-v)<p.h/2+12)) continue;
        if(placed.some(p=>Math.hypot(u-p.x,v-p.y)<23)) continue;
        x=u;y=v;break;
      }
      placed.push({x,y});
      box(x-11,y-11,22,22,11,link?'#f6bf85':'#76e0cf','#101722');
      text(String(i+1),x,y+4,'bold 11px '+mono,'#101722');
    });
    const result={id:req.id,viewer:req.viewer,revision:a.revision,visible:badges.map(b=>b.index),
      small:cam.z*scale<.7,selected:separate?0:[...a.nodes,...a.links].indexOf(state.picked)+1};
    if(!separate) result.scope=state.scope;
    if(req.image) {
      const encoded=canvas.toDataURL('image/png').split(',')[1];
      if(encoded && encoded.length<=1398104) result.png=encoded;
    }
    return result;
  }
  function stop(){stream?.close();stream=null;}
  function start(token) {
    if(!token) {stop();return;}
    if(stream && token===epoch) return;
    stop();epoch=token;
    stream=new EventSource('/api/board-session');
    stream.onmessage=async e=>{
      const req=JSON.parse(e.data),state=current();
      if(state.data.capture!==epoch || req.epoch!==epoch) return;
      const stale=!req.board && req.revision!==state.data.revision;
      const result=stale?{id:req.id,viewer:req.viewer,revision:req.revision,stale:true}:paint(req,state);
      try {
        await fetch('/api/board-capture',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(result)});
      } catch { /* The server times out a disconnected viewer. */ }
    };
  }
  return {start,stop};
}
