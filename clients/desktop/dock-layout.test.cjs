const test=require("node:test"),assert=require("node:assert/strict");
const fs=require("node:fs/promises"),path=require("node:path"),os=require("node:os");const {randomUUID}=require("node:crypto");
const Dock=require("./dock-layout.cjs"),{Registry,partition}=require("./registry.cjs");
const ids=()=>Array.from({length:3},()=>randomUUID());
const primary=layout=>Dock.groupById(layout,layout.primaryGroupId);
function geometry(layout,active,width=1280,height=850){return Dock.computeLayout(layout,width,height,58,active);}
function paneFor(result,id){return result.panes.find(pane=>pane.activeTabId===id);}

test("legacy main stack reorder, all four edges split evenly and undock without changing tab IDs",()=>{
  const [a,b,c]=ids(),base=Dock.defaultLayout([a,b,c],c),main=base.primaryGroupId;
  const reordered=Dock.moveTab(base,b,main,"center",0);assert.deepEqual(primary(reordered).tabs,[b,a,c]);assert.deepEqual(primary(base).tabs,[a,b,c]);
  assert.deepEqual(primary(Dock.moveTab(reordered,b,main,"center",2)).tabs,[a,b,c]);
  for(const edge of ["left","right","top","bottom"]){
    const layout=Dock.moveTab(base,c,main,edge,0),result=geometry(layout,c),primaryPane=paneFor(result,b),docked=paneFor(result,c);
    // The source group selects its neighbour when the formerly active tab moves out.
    assert.ok(primaryPane&&docked);assert.equal(result.groups.length,2);assert.equal(result.splitters.length,1);
    const axis=edge==="left"||edge==="right"?"x":"y";assert.equal(result.splitters[0].axis,axis);assert.equal(result.splitters[0].ratio,.5);
    if(edge==="left")assert.ok(docked.rect.x<primaryPane.rect.x);
    if(edge==="right")assert.ok(docked.rect.x>primaryPane.rect.x);
    if(edge==="top")assert.ok(docked.rect.y<primaryPane.rect.y);
    if(edge==="bottom")assert.ok(docked.rect.y>primaryPane.rect.y);
    assert.ok(Math.abs((axis==="x"?docked.rect.width-primaryPane.rect.width:docked.rect.height-primaryPane.rect.height))<=1);
    assert.equal(docked.content.y-docked.rect.y,Dock.PANE_HEADER);
    const back=Dock.moveTab(layout,c,main,"center",2);assert.deepEqual(primary(back).tabs,[a,b,c]);assert.equal(back.root.kind,"group");
  }
});
test("nested splits, clamp minimums, resize, compact responsive focus and reopen layout",()=>{
  const [a,b,c]=ids(),base=Dock.defaultLayout([a,b,c],c),main=base.primaryGroupId;
  let layout=Dock.moveTab(base,c,main,"right",0);const right=Dock.groupForTab(layout,c);
  layout=Dock.moveTab(layout,b,right.id,"bottom",0);const result=geometry(layout,b);assert.equal(result.panes.length,3);assert.equal(result.splitters.length,2);
  const first=result.splitters[0];Dock.resizeSplit(layout,first.id,.99,result);const resized=geometry(layout,b);
  assert.ok(resized.panes.every(p=>p.rect.width>=Dock.MIN_WIDTH&&p.rect.height>=Dock.MIN_HEIGHT));
  assert.ok(resized.splitters[0].ratio<.99);assert.notEqual(resized.splitters[0].ratio,first.ratio);
  const small=geometry(layout,b,430,480);assert.equal(small.collapsed,true);assert.equal(small.panes.length,1);assert.equal(small.panes[0].activeTabId,b);assert.equal(small.groups.length,3);
  assert.equal(geometry(layout,b).panes.length,3);assert.equal(geometry(layout,b).splitters[0].ratio,resized.splitters[0].ratio);
  const merged=Dock.moveTab(layout,b,right.id,"center",1);assert.equal(geometry(merged,b).panes.length,2);assert.deepEqual(Dock.groupForTab(merged,b).tabs,[c,b]);
});
test("empty main area allowed, close/merge collapses secondary areas, no lost/duplicated tabs on malformed restore",()=>{
  const [a,b]=ids(),base=Dock.defaultLayout([a],a),main=base.primaryGroupId;
  const layout=Dock.moveTab(base,a,main,"right",0);assert.equal(primary(layout).tabs.length,0);assert.equal(Dock.groups(layout.root).length,2);
  assert.throws(()=>Dock.moveTab(layout,a,Dock.groupForTab(layout,a).id,"left",0),/dock-same-pane/);
  Dock.addTab(layout,b);assert.deepEqual(primary(layout).tabs,[b]);
  const back=Dock.moveTab(layout,a,main,"center",1);assert.deepEqual(primary(back).tabs,[b,a]);assert.equal(back.root.kind,"group");
  const malformed=structuredClone(layout);malformed.root.second.tabs=[b];const safe=Dock.sanitizeLayout(malformed,[a,b],a);assert.equal(safe.root.kind,"group");assert.deepEqual(primary(safe).tabs,[a,b]);
  assert.throws(()=>Dock.moveTab(layout,a,"wrong","center",0));assert.throws(()=>Dock.moveTab(layout,a,main,"center",99));
});
test("registry migrates old layouts, persists per-server split ratios and keeps original profile/tab identities",async t=>{
  const directory=await fs.mkdtemp(path.join(os.tmpdir(),"phara-dock-test-"));t.after(()=>fs.rm(directory,{recursive:true,force:true}));
  const registry=new Registry(directory);await registry.load();const a=registry.add({origin:"https://a.example:8443",name:"A"}),b=registry.add({origin:"https://a.example:8444",name:"B"});const first=a.tabs[0],second=registry.addTab(a);
  const oldPrimary=a.layout.primaryGroupId;a.layout=Dock.moveTab(a.layout,second.id,oldPrimary,"bottom",0);registry.activate(a,second);
  const firstGeometry=geometry(a.layout,second.id);Dock.resizeSplit(a.layout,firstGeometry.splitters[0].id,.6,firstGeometry);await registry.save();
  const restored=new Registry(directory);await restored.load();const next=restored.get(a.id),other=restored.get(b.id);
  assert.equal(partition(next),partition(a));assert.equal(partition(other),partition(b));assert.equal(next.layout.primaryGroupId,oldPrimary);assert.equal(geometry(next.layout,second.id).panes.length,2);assert.equal(geometry(next.layout,second.id).splitters[0].ratio,.6);assert.equal(other.layout.root.kind,"group");
  restored.removeTab(next,restored.tab(next,second.id));assert.equal(next.layout.root.kind,"group");assert.deepEqual(primary(next.layout).tabs,[first.id]);
  restored.removeTab(next,restored.tab(next,first.id));assert.equal(next.tabs.length,1);assert.equal(next.layout.root.kind,"group");assert.deepEqual(primary(next.layout).tabs,[next.tabs[0].id]);
  const old=JSON.parse(await fs.readFile(registry.file,"utf8"));delete old.servers[0].layout;await fs.writeFile(registry.file,JSON.stringify(old));
  const migrated=new Registry(directory);await migrated.load();assert.equal(migrated.get(a.id).layout.root.kind,"group");assert.deepEqual(primary(migrated.get(a.id).layout).tabs,[first.id,second.id]);assert.equal(partition(migrated.get(a.id)),partition(a));
});
