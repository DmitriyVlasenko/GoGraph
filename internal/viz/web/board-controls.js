'use strict';

// Scopes are URL parameters. The same values identify a saved layout, a
// deep link, and the server projection used for a diagram snapshot.
function boardControls(api,button,el,save,refresh,select,open3D) {
  const $=id=>document.getElementById(id);
  const trail=$('trail'), actions=$('actions'), panel=$('inspector');
  let data, scope={mode:'overview'}, historyStack=[], sequence=0;
  function go(next,push=true) {
    save();
    if (push) historyStack.push(scope);
    scope=next;
    $('search').value='';
    return refresh();
  }
  function resume() {
    if (!location.hash) return;
    historyStack=[];
    const params=new URLSearchParams(location.hash.split('?')[1]);
    scope={mode:params.has('service')?'detailed':'overview'};
    for (const key of ['mode','service','expand','focus','route','more','possible','startup','category']) {
      if (params.get(key)) scope[key]=params.get(key);
    }
  }
  function back() {
    if (historyStack.length) go(historyStack.pop(),false);
    else if(scope.focus) go({...scope,focus:''},false);
    else if(scope.expand) go({mode:'detailed',service:scope.service},false);
    else if(scope.mode!=='overview'||scope.service) go({mode:'overview'},false);
  }
  function flow(r) {go({mode:'flow',route:r.id,service:r.service});}
  function detailed(pkg='',service=data.service) {
    go({mode:'detailed',service:service||'',expand:pkg});
  }
  function picker(routes,group='',initial='',service=scope.service) {
    select(null);
    panel.hidden=false;
    panel.classList.remove('left');
    const id=++sequence;
    const services=!routes && scope.mode==='services';
    button(panel,'×',()=>select(null),'dismiss').ariaLabel='Close';
    const input=el('input','filter'), results=el('div','entries');
    input.type='search';
    input.placeholder=routes?'Method, path or command':services?'Service, client or operation':'Package, symbol or connection';
    input.value=initial;
    panel.append(el('h2','',routes?'Choose a route':services?'Service directory':'Browse details'),input,results);
    input.focus();
    let ticket=0;
    async function page(offset=0) {
      const version=++ticket;
      const params=new URLSearchParams({mode:services?'services':'overview',category:services?scope.category||'':'',service:service||'',list:routes?'routes':'members',q:input.value,group,offset});
      try {
        const a=await api('/api/architecture?'+params);
        if(version!==ticket || id!==sequence) return;
        results.replaceChildren(el('p','',a.total?(offset+1)+'–'+(offset+a.items.length)+' of '+a.total:'No matches'));
        for(const r of a.items||[]) {
          const row=button(results,'',()=>{
            if(routes) return flow(r);
            if(r.kind==='map') return go({...scope,focus:r.id});
            if(r.kind==='site') return open3D?open3D(r.id,Number(r.location.split(':').at(-1))):go({...scope,focus:r.group});
            if(['service','command'].includes(r.kind)) return go({mode:'overview',service:r.id});
            if(r.kind==='link'||r.kind==='package'||['http','sql'].includes(r.kind)||BoardLayout.isTechnology(r.kind)) {
              go({mode:'overview',service:a.service||'',focus:r.group,startup:'1',possible:'1'});
            } else if(open3D) open3D(r.id);
            else detailed(r.group,a.service);
          },'proof');
          row.append(el('strong','',r.name),el('span','',r.service||r.kind),el('code','',r.location));
        }
        if(offset) button(results,'Previous',()=>page(offset-24),'jump');
        if(offset+24<a.total) button(results,'Next',()=>page(offset+24),'jump');
        panel.scrollTop=0;
      } catch(e) {results.textContent=e.message;}
    }
    input.oninput=()=>page();
    input.onkeydown=e=>{
      if(e.key==='Enter') results.querySelector('.proof')?.click();
      if(e.key==='Escape') select(null);
      e.stopPropagation();
    };
    page();
  }
  function toggle(key,label,count) {
    const on=!!scope[key];
    if(!on && !count) return;
    button(actions,(on?'Hide ':'Show ')+label+(on?'':' · '+count),()=>go({...scope,[key]:on?'':'1'}),'option').ariaPressed=String(on);
  }
  function render(a) {
    data=a;
    const mode=a.mode;
    for (const key of ['overview','services','flow','detailed']) $(key).ariaPressed=String(mode===key);
    $('overview').onclick=()=>go({mode:'overview'});
    $('services').onclick=()=>go({mode:'services'});
    $('flow').onclick=()=>picker(true,'','','');
    $('detailed').onclick=()=>detailed();
    trail.replaceChildren();
    actions.replaceChildren();
    if(historyStack.length || scope.focus || scope.service || mode==='flow') button(trail,'← Back',back);
    const pretty=id=>id.replace(a.module+'/','').replace(/\.main$/,'');
    const title=mode==='flow'?(a.routes||[]).find(r=>r.id===a.route)?.name||a.route.split(':').at(-1):
      a.service?pretty(a.service):a.module;
    if(mode==='detailed') button(trail,'System',()=>detailed('',''));
    if(mode!=='detailed'||a.service) button(trail,title,()=>mode==='flow'?picker(true):go({mode,service:a.service||''}));
    if(a.expand||scope.focus) trail.append(el('strong','','/ '+pretty(a.expand||scope.focus)));
    if(mode==='overview') {
      if(a.service) for(const r of (a.routes||[]).slice(0,4)) button(actions,r.name,()=>flow(r),'route-chip').title=r.location;
      if(a.routeCount>4||(!a.service&&a.routeCount)) button(actions,'Routes · '+a.routeCount,()=>picker(true),'option');
      toggle('startup','startup',a.startup);
      toggle('possible','possible links',a.possible);
      button(actions,'Browse details',()=>picker(false),'option');
    } else if(mode==='services') {
      for(const [value,title] of [['','All'],...BoardLayout.technologyFilters,['http','HTTP']]) {
        const control=button(actions,title,()=>go({mode,category:value,service:scope.service||''}),'option');
        control.ariaPressed=String((scope.category||'')===value);
      }
      button(actions,'Browse all ↗',()=>picker(false),'option');
    } else if(mode==='flow') {
      toggle('more','more branches',a.hidden);
      toggle('possible','possible targets',a.possible);
      button(actions,'Open in Detailed ↗',()=>detailed(),'option');
    }
    const stats=[['services','overview'].includes(mode)?(a.programs||0)+' program'+(a.programs===1?'':'s'):'',a.nodes.length+(a.nodes.length===1?' card':' cards'),a.links.length+(a.links.length===1?' link':' links')];
    if(mode==='services') stats.splice(1,1,(a.dependencies||0)+' dependency group'+(a.dependencies===1?'':'s'));
    if(mode==='services' && window.innerWidth<600) stats.pop();
    if(a.collapsed) stats.push(a.collapsed+' folded');
    if(a.filtered) stats.push(a.filtered+' filtered');
    if(a.omitted||a.moreLinks) stats.push(a.omitted+' cards, '+a.moreLinks+' links omitted');
    $('board-meta').textContent=stats.filter(Boolean).join('  ·  ');
    $('board-hint').textContent=mode==='flow'?'Source dependencies · No execution order implied':mode==='services'?'Grouped by technology · Instances unknown':'';
    $('board').dataset.mode=mode;
    $('surface').style.top=($('board-top').offsetHeight+$('board-top').offsetTop+6)+'px';
  }
  function inspect(n) {
    if(!n.id) return;
    if(data.mode==='detailed' && n.kind==='route') {
      button(panel,'Request Flow →',()=>picker(true,'',n.name),'primary');
    }
    if(data.mode==='services'){
      if(['service','command'].includes(n.kind)) {
        button(panel,'Explore components →',()=>go({mode:'overview',service:n.id}),'primary');
        if(n.routes) button(panel,'Routes · '+n.routes,()=>picker(true,'','',n.id),'jump');
      }
      if(n.id!==scope.focus) button(panel,'Focus',()=>go({...scope,focus:n.id}),'jump');
      if(BoardLayout.isTechnology(n.kind)) {
        button(panel,'All call sites',()=>picker(false,n.id),'jump');
      }
    }
    if(['services','overview'].includes(data.mode) && BoardLayout.isTechnology(n.kind))
      panel.append(el('p','','Grouped by technology. See call sites for usage in code.'));
    if(data.mode==='overview') {
      if(n.kind==='group') button(panel,'Browse members',()=>picker(false,n.id),'primary');
      if(['service','command'].includes(n.kind)) button(panel,'Explore components →',()=>go({mode:'overview',service:n.id}),'primary');
      if(n.package) {
        button(panel,'Expand symbols →',()=>detailed(n.package),'primary');
        button(panel,'All members',()=>picker(false,n.id),'jump');
      }
      if(n.id!==scope.focus) button(panel,'Focus',()=>go({...scope,focus:n.id,possible:n.package?'1':scope.possible||''}),'jump');
    }
    if(data.mode==='flow'&&n.package) {
      if(n.branches) button(panel,'More branches · '+n.branches,()=>go({...scope,more:n.id}),'primary');
      if(n.targets) button(panel,'Possible targets · '+n.targets,()=>go({...scope,possible:n.id}),'primary');
      if(scope.focus!==n.id) button(panel,'Focus',()=>go({...scope,focus:n.id}),'jump');
      button(panel,'Detailed ↗',()=>detailed(n.package),'jump');
    }
  }
  return {render,inspect,resume,back,picker,detailed,flow,go,get scope(){return scope;}};
}
