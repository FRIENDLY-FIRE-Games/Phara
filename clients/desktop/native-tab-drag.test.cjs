const test=require("node:test");
const assert=require("node:assert/strict");
const fs=require("node:fs/promises");
const os=require("node:os"),path=require("node:path");
const {randomUUID}=require("node:crypto");
const Dock=require("./dock-layout.cjs"),Drag=require("./native-tab-drag.cjs");
const {Registry}=require("./registry.cjs"),{allowed,OVERLAY_URL,createNativeTabOverlay}=require("./native-tab-overlay.cjs");
const [a,b]=[randomUUID(),randomUUID()];
test("candidate never changes committed Dock layout, same-slot and blocked docking deny",()=>{
 const original=Dock.defaultLayout([a,b],a),before=structuredClone(original);
 assert.equal(Drag.candidate(original,a,original.primaryGroupId,"center",0,984,640,46),null);
 assert.equal(Drag.candidate(original,a,original.primaryGroupId,"center",1,984,640,46),null);
 const reorder=Drag.candidate(original,b,original.primaryGroupId,"center",0,984,640,46);
 assert.deepEqual(Dock.groups(reorder.next.root)[0].tabs,[b,a]);assert.deepEqual(original,before);
 assert.equal(Drag.candidate(original,a,original.primaryGroupId,"left",0,430,540,46),null);
 const edge=Drag.candidate(original,b,original.primaryGroupId,"left",0,984,640,46);assert.ok(edge.pane.width<984);assert.ok(edge.pane.height>100);assert.deepEqual(original,before);
});
test("ordinary reorder only thin vertical insertion line; region allowed only for dock placement",()=>{
 const original=Dock.defaultLayout([a,b],a),reorder=Drag.candidate(original,b,original.primaryGroupId,"center",0,984,640,46);
 const input={source:{x:120,y:6,width:150,height:32},x:400,y:18,gripX:45,gripY:15,indicator:{x:116,y:6,width:4,height:32}};
 const visual=Drag.visual(input,984,640,reorder,"insert");
 assert.deepEqual(visual.clone,{x:355,y:3,width:150,height:32});assert.deepEqual(visual.indicator,{...input.indicator,kind:"insert"});
 const bad=Drag.visual({...input,indicator:{x:116,y:6,width:160,height:32}},984,640,reorder,"insert");assert.equal(bad.indicator,null);assert.equal(Drag.visual({...input,indicator:{x:116,y:6,width:160,height:32}},984,640,reorder,"pane").indicator,null,"ordinary same-strip reorder cannot request a pane rectangle");
 const dock=Drag.candidate(original,b,original.primaryGroupId,"right",0,984,640,46);
 assert.deepEqual(Drag.visual(input,984,640,dock,"pane").indicator,{...dock.pane,kind:"pane"});
 assert.equal(Drag.visual(input,984,640,null,"pane").indicator,null);
 for(const patch of [{x:Infinity},{gripX:-1},{source:{x:0,y:0,width:400,height:32}},{x:9000}])assert.equal(Drag.visual({...input,...patch},984,640,reorder,"insert"),null);
});
async function fixture(t){
 const dir=await fs.mkdtemp(path.join(os.tmpdir(),"phara-native-dock-ack-"));t.after(()=>fs.rm(dir,{recursive:true,force:true}));
 const registry=new Registry(dir);await registry.load();
 const server=registry.add({origin:"https://fixture.invalid",name:"Fixture"}),first=server.tabs[0],second=registry.addTab(server);
 Object.assign(first,{title:"Before",service:undefined});Object.assign(second,{title:"Other",service:undefined});registry.activate(server,first);await registry.save();
 const next=Dock.moveTab(server.layout,second.id,server.layout.primaryGroupId,"center",0);
 return{dir,registry,server,first,second,next};
}
test("durable ACK does not publish guest order until serial staged write resolves; context save uses current acknowledged order",async t=>{
 const f=await fixture(t),{registry,server,first,second,next}=f,before=structuredClone(server.layout),beforeDisk=await fs.readFile(registry.file,"utf8");
 const write=registry.writeSnapshot.bind(registry);let entered,release;const observed=new Promise(r=>entered=r),gate=new Promise(r=>release=r);
 registry.writeSnapshot=async(...args)=>{entered();await gate;return write(...args);};
 const pending=registry.commitDockMove(server,second,next,()=>true);await observed;
 assert.deepEqual(server.layout,before);assert.equal(await fs.readFile(registry.file,"utf8"),beforeDisk);
 first.title="Changed during durable ACK";const contextSave=registry.save();release();await pending;await contextSave;
 assert.deepEqual(Dock.groups(server.layout.root)[0].tabs,[second.id,first.id]);
 const loaded=new Registry(f.dir);await loaded.load();assert.deepEqual(Dock.groups(loaded.get(server.id).layout.root)[0].tabs,[second.id,first.id]);assert.equal(loaded.tab(loaded.get(server.id),first.id).title,"Changed during durable ACK");
});
test("disk rejection or invalidated scope cannot publish candidate; reconcile post-rename authority",async t=>{
 const f=await fixture(t),{registry,server,first,second,next}=f,before=structuredClone(server.layout),disk=await fs.readFile(registry.file,"utf8");
 const originalWrite=registry.writeSnapshot.bind(registry);
 registry.writeSnapshot=async()=>{throw Error("synthetic disk failure");};
 await assert.rejects(registry.commitDockMove(server,second,next,()=>true),/synthetic disk failure/);assert.deepEqual(server.layout,before);assert.equal(await fs.readFile(registry.file,"utf8"),disk);
 let authorized=true,firstWrite=true,contextSave;
 registry.writeSnapshot=async(...args)=>{await originalWrite(...args);if(firstWrite){firstWrite=false;authorized=false;registry.clearServerDisplay(server);contextSave=registry.save();}};
 await assert.rejects(registry.commitDockMove(server,second,next,()=>authorized),/stale-dock/);await contextSave;
 assert.deepEqual(server.layout,before);const restored=new Registry(f.dir);await restored.load();
 assert.deepEqual(restored.get(server.id).layout,before);assert.notEqual(restored.tab(restored.get(server.id),first.id).title,"Before");
});
test("overlay only fixed local assets and passive display preload, no IPC invoke/guest powers; package includes assets",async()=>{
 assert.ok(allowed(OVERLAY_URL));assert.ok(allowed("phara-shell://app/drag-overlay.js"));for(const value of ["https://app/drag-overlay.html","phara-shell://evil/drag-overlay.html","phara-shell://app/shell.html","phara-shell://app/drag-overlay.html?x=1","file:///tmp/drag-overlay.html"])assert.equal(allowed(value),false);
 const preload=await fs.readFile(path.join(__dirname,"drag-overlay-preload.cjs"),"utf8"),host=await fs.readFile(path.join(__dirname,"native-tab-overlay.cjs"),"utf8");
 assert.doesNotMatch(preload,/ipcRenderer\.(invoke|send|sendSync)\s*\(/);assert.doesNotMatch(preload,/pharaDesktop|pharaShell/);
 assert.match(host,/setIgnoreMouseEvents\(true\)/);assert.match(host,/focusable:false/);assert.match(host,/contextIsolation:true,sandbox:true,nodeIntegration:false/);
 const files=JSON.parse(await fs.readFile(path.join(__dirname,"package.json"),"utf8")).build.files;
 for(const f of ["native-tab-drag.cjs","native-tab-overlay.cjs","drag-overlay.html","drag-overlay.css","drag-overlay.js","drag-overlay-preload.cjs"])assert.ok(files.includes(f));
});

test("compositor construction failure destroys partial passive window and releases drag admission",()=>{
 let destroyed=0,hidden=0,attempts=0;
 const fakeSession={setPermissionRequestHandler(){},setPermissionCheckHandler(){},setDevicePermissionHandler(){},webRequest:{onBeforeRequest(){}},protocol:{handle(){}}};
 class PartialWindow{constructor(){attempts++;}setIgnoreMouseEvents(){throw Error("synthetic compositor construction fail");}hide(){hidden++;}isDestroyed(){return false;}destroy(){destroyed++;}}
 let dragging=true,token="active",cancelled=0;
 const cancel=()=>{dragging=false;token=null;cancelled++;};
 assert.throws(()=>Drag.requireOverlay(null,()=>createNativeTabOverlay({BrowserWindow:PartialWindow,session:{fromPartition:()=>fakeSession},parent:{},root:__dirname,onFailure(){}}),cancel),/synthetic compositor construction fail/);
 assert.equal(attempts,1);assert.equal(destroyed,1);assert.equal(hidden,1);assert.equal(cancelled,1);assert.equal(dragging,false);assert.equal(token,null);
 const existing={};assert.equal(Drag.requireOverlay(existing,()=>{throw Error("must not create twice");},cancel),existing);assert.equal(cancelled,1);
 assert.throws(()=>Drag.requireOverlay(null,()=>null,cancel),/native-drag-overlay-unavailable/);assert.equal(cancelled,2);
});