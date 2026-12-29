import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const compiled=await build({entryPoints:["src/workspace-session.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {workspaceViewMemory,rememberedSpaceView}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const scope={accountId:7,origin:"https://fixture.invalid:8443",epoch:3,space:"1"};
const at=n=>({...scope,space:String(n)});
const doc={view:"documents",space:1,document:9,folder:4,body:"never retain",name:"never retain"};

test("per-space route memory keeps only bounded navigation intent, not content or storage",()=>{
 const m=workspaceViewMemory();m.save(scope,"editor",doc);m.save(at(2),"editor",{view:"tasks",space:2,tasks:{layout:"board",card:6,viewId:0,viewVersion:0,body:"secret"}});
 assert.deepEqual(m.load(scope,"editor"),{view:"documents",space:1,document:9,folder:4});
 assert.deepEqual(m.load(at(2),"editor"),{view:"tasks",space:2,tasks:{layout:"board",card:6,viewId:0,viewVersion:0}});
 const copy=m.load(scope,"editor");copy.document=100;assert.equal(m.load(scope,"editor").document,9);
 assert.equal(m.load(at(3),"editor"),undefined);
 for(const view of ["launcher","settings","profile","search","notifications"])assert.equal(rememberedSpaceView(view),false);
 m.save(scope,"editor",{view:"settings",space:1});assert.equal(m.load(scope,"editor").view,"documents");
 m.save(scope,"editor",{view:"documents",space:2,document:99});assert.equal(m.load(scope,"editor").document,9);
});
test("same actor, origin including port, session epoch and member role are mandatory",()=>{
 const m=workspaceViewMemory();m.save(scope,"editor",doc);
 for(const changed of [{accountId:8},{origin:"https://fixture.invalid"},{epoch:4}])assert.equal(m.load({...scope,...changed},"editor"),undefined);
 assert.equal(m.load(scope,"reader"),undefined);assert.equal(m.load(scope,"editor"),undefined);
 m.save(scope,"editor",doc);assert.equal(m.load(scope,""),undefined);m.save(scope,"",doc);assert.equal(m.load(scope,"editor"),undefined);
 m.save(scope,"editor",doc);m.save({...scope,accountId:8},"editor",doc);assert.equal(m.load(scope,"editor"),undefined);m.clear();assert.equal(m.load({...scope,accountId:8},"editor"),undefined);
});
test("revoked or changed-role spaces are pruned and a busy task view cannot erase its last confirmed layout",()=>{
 const m=workspaceViewMemory();m.save(scope,"editor",doc);m.save(at(2),"editor",{view:"tasks",space:2,tasks:{layout:"timeline",viewId:4,viewVersion:7,timeline:{expanded:[1,2],origin:40,scale:1}}});m.save(at(2),"editor",{view:"tasks",space:2});
 assert.equal(m.load(at(2),"editor").tasks.layout,"timeline");m.prune(scope,[{id:1,role:"reader"},{id:2,role:"editor"}]);assert.equal(m.load(scope,"editor"),undefined);
 m.forget(scope,2);assert.equal(m.load(at(2),"editor"),undefined);
 for(let n=1;n<=8;n++)m.save(at(n),"editor",{view:"overview",space:n});m.load(at(1),"editor");m.save(at(9),"editor",{view:"overview",space:9});assert.equal(m.load(at(2),"editor"),undefined);assert.equal(m.load(at(1),"editor").view,"overview");
});

test("inactive navigation inventory and explicit clear are exact to verified tab actor/origin/epoch and preserve active route",()=>{
 const m=workspaceViewMemory();assert.equal(m.inactiveCount(scope,1),0);assert.equal(m.clearInactive(scope,1),0);
 m.save(scope,"editor",doc);m.save(at(2),"editor",{view:"tasks",space:2,tasks:{layout:"board",card:5}});m.save(at(3),"reader",{view:"overview",space:3});
 assert.equal(m.inactiveCount(scope,1),2);assert.equal(m.inactiveCount(scope),3);for(const changed of [{accountId:8},{origin:"https://fixture.invalid"},{epoch:4},{accountId:0}]){assert.equal(m.inactiveCount({...scope,...changed},1),undefined);assert.equal(m.clearInactive({...scope,...changed},1),undefined);}
 assert.equal(m.clearInactive(scope,-1),undefined);assert.equal(m.inactiveCount(scope,1),2);assert.equal(m.clearInactive(scope,1),2);assert.equal(m.inactiveCount(scope,1),0);assert.equal(m.load(scope,"editor").document,9);assert.equal(m.load(at(2),"editor"),undefined);assert.equal(m.load(at(3),"reader"),undefined);
 m.save(scope,"editor",doc);assert.equal(m.inactiveCount(scope,1),0,"periodic active-route save does not restore cleared inactive entries");m.save(at(2),"editor",{view:"overview",space:2});assert.equal(m.inactiveCount(scope,1),1);assert.equal(m.clearInactive(scope),2);assert.equal(m.load(scope,"editor"),undefined);m.clear();assert.equal(m.inactiveCount({...scope,accountId:8}),0);
});
