import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const compiled=await build({entryPoints:["src/workspace-refresh.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {sameWorkspaceAuthority,workspaceRefreshFence,refreshAuthorizedWorkspace,accessFailure,spaceSelectionView}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const scope={accountId:7,origin:"https://fixture.invalid",space:"3",epoch:1,request:2};
const defer=()=>{let resolve,reject;const promise=new Promise((a,b)=>{resolve=a;reject=b});return {promise,resolve,reject};};
const tick=()=>new Promise(resolve=>setImmediate(resolve));
function fixture(overrides={}){const events=[],controller=new AbortController(),state={active:true};const o={valid:()=>state.active,signal:controller.signal,detail:async()=>({role:"editor"}),apply:detail=>{events.push(["apply",detail]);return true;},secondary:async()=>events.push("secondary"),revoke:status=>events.push(["revoke",status]),failure:()=>events.push("transient"),...overrides};return {o,events,state,controller};}
test("same mounted authority is retained during pending detail; apply before optional data",async()=>{
 const detail=defer(),secondary=defer();const f=fixture({detail:()=>detail.promise,secondary:async()=>{f.events.push("secondary");await secondary.promise;}});const p=refreshAuthorizedWorkspace(f.o);await tick();assert.deepEqual(f.events,[]);detail.resolve({role:"editor"});await tick();assert.deepEqual(f.events,[["apply",{role:"editor"}],"secondary"]);secondary.resolve();await p;
});
test("explicit authority loss and HTTP failures revoke before optional requests",async()=>{
 const f=fixture({apply:()=>{f.events.push("clear");return false;}});await refreshAuthorizedWorkspace(f.o);assert.deepEqual(f.events,["clear"]);
 for(const status of [401,403,404]){const e=Object.assign(new Error(),{status}),x=fixture({detail:async()=>{throw e;}});await refreshAuthorizedWorkspace(x.o);assert.deepEqual(x.events,[["revoke",status]]);assert.equal(accessFailure(e),status);}
 const slow=fixture({secondary:async()=>{throw Object.assign(new Error(),{status:403});}});await refreshAuthorizedWorkspace(slow.o);assert.deepEqual(slow.events,[["apply",{role:"editor"}],["revoke",403]]);
 for(const e of [new TypeError(),Object.assign(new Error(),{status:503}),Object.assign(new Error(),{status:429})]){const x=fixture({detail:async()=>{throw e;}});await refreshAuthorizedWorkspace(x.o);assert.deepEqual(x.events,["transient"]);}
});
test("aborted or stale response cannot apply even if fetch ignored cancellation",async()=>{
 const delayed=defer(),f=fixture({detail:()=>delayed.promise});const p=refreshAuthorizedWorkspace(f.o);f.controller.abort();delayed.resolve({role:"editor"});await p;assert.deepEqual(f.events,[]);
 const d=defer(),x=fixture({detail:()=>d.promise});const q=refreshAuthorizedWorkspace(x.o);x.state.active=false;d.reject(Object.assign(new Error(),{status:401}));await q;assert.deepEqual(x.events,[]);
});
test("generation fences include account, origin, space, epoch and request",()=>{
 let current={...scope};const fence=workspaceRefreshFence(),a=fence.begin(scope,()=>current);assert.equal(a.valid(),true);
 for(const changed of [{accountId:8},{origin:"https://other.invalid"},{space:"4"},{epoch:2},{request:3}]){current={...scope,...changed};assert.equal(a.valid(),false);assert.equal(sameWorkspaceAuthority(scope,current),false);}
 current={...scope};const b=fence.begin(scope,()=>current);assert.equal(a.signal.aborted,true);assert.equal(a.valid(),false);assert.equal(b.valid(),true);a.finish();assert.equal(b.valid(),true);fence.cancel();assert.equal(b.signal.aborted,true);assert.equal(b.valid(),false);
});

test("explicit space navigation keeps member views but never grants content to a manager without a member role",()=>{
 for(const member of ["reader","editor"])for(const view of ["overview","documents","tasks","settings"]){
  assert.equal(spaceSelectionView(view,member,false),view);
  assert.equal(spaceSelectionView(view,member,true),view);
 }
 for(const view of ["overview","documents","tasks","settings"]){
  assert.equal(spaceSelectionView(view,"",true),"settings");
  assert.equal(spaceSelectionView(view,"",false),undefined);
  assert.equal(spaceSelectionView(view,undefined,true),undefined);
  assert.equal(spaceSelectionView(view,"admin",true),undefined);
 }
});
