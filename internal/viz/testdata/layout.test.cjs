// Run with node --test internal/viz/testdata/layout.test.cjs. No npm dependencies.
const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const layout=vm.runInNewContext(fs.readFileSync(__dirname+'/../web/board-layout.js','utf8')+'\nBoardLayout');
function segments(l){return l.points.slice(1).map(([x,y],i)=>{
  const [u,v]=l.points[i];
  return [Math.min(x,u),Math.min(y,v),Math.max(x,u),Math.max(y,v)];
});}
function cross([x,y,u,v],[a,b,c,d]){return x<c && y<d && u>a && v>b;}
for(const name of ['bookshop_overview','login_overview','bookshop_post','services_map']){
  for(const narrow of [false,true])test(name+(narrow?' narrow':' desktop'),()=>{
    function project(){
      const a=JSON.parse(fs.readFileSync(__dirname+'/'+name+'.golden.json'));
      layout.geometry(a,layout.prepare(a,narrow));
      return a;
    }
    const a=project();
    assert.deepEqual(a,project());
    const rects=a.nodes.map(n=>[n.x,n.y,n.x+layout.width,n.y+layout.height]);
    for(const [i,r] of rects.entries()){
      assert(!rects.slice(i+1).some(b=>cross(r,b)));
      assert(!a.links.some(l=>segments(l).some(s=>cross(s,r))));
    }
    for(const [i,l] of a.links.entries()){
      if(!narrow){
        for(const other of a.links.slice(i+1)) assert(!segments(l).some(s=>segments(other).some(t=>cross(s,t))));
      }
      if(name==='services_map'||l.mark==='inferred'||l.label==='go'&&!narrow) assert(l.pos,l.label);
      if(l.mark==='inferred') assert.equal(l.text,'Possible · POST /login');
    }
  });
}
