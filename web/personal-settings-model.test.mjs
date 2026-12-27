import {test} from "node:test";
import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {build} from "esbuild";
const result=await build({entryPoints:["src/personal-settings-model.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {parseSnapshot,searchSettings,consoleTileAllowed,createSettingsModel}=await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
const fixture=JSON.parse(await readFile(new URL("./personal-settings-fixture.json",import.meta.url),"utf8"));
const owner={serverScope:fixture.serverScope,accountId:fixture.accountId};
const section=(id)=>structuredClone(fixture.sections.find(s=>s.id===id));
const row=(state,id)=>state.fields.find(f=>f.descriptor.id===id);
const value=(model,sec,id)=>row(model.view(sec),id).value;
function accept(request,current=section(request.section)){
 current.version=request.expectedVersion+1;
 for(const [id,v] of Object.entries(request.values)){const field=row(current,id);field.effective={...field.effective,value:v,source:"explicit"};}
 return {ok:true,...owner,section:current};
}
const never=async()=>{throw Error("unexpected save")};
test("synthetic fixture uses authoritative typed descriptors and rejects forged scope, unsafe locks and malformed field shape",()=>{
 const snapshot=parseSnapshot(fixture);assert.equal(snapshot.sections[0].id,"profile");assert.equal(snapshot.sections.length,3);assert.equal(snapshot.sections[1].fields[0].descriptor.id,"appearance.theme");
 const mutate=fn=>{const data=structuredClone(fixture);fn(data);assert.throws(()=>parseSnapshot(data));};
 mutate(d=>d.accountId=0);mutate(d=>d.serverScope="https://evil.invalid");mutate(d=>d.sections.reverse());mutate(d=>d.sections.push(d.sections[0]));mutate(d=>d.sections[0].fields[0].descriptor.scope="server");mutate(d=>d.sections[0].fields[0].descriptor.danger="step-up");
 mutate(d=>row(d.sections[1],"appearance.theme").descriptor.choices.push("dark"));mutate(d=>row(d.sections[1],"appearance.theme").effective.value="unregistered");
 mutate(d=>row(d.sections[2],"notifications.sound").effective.reason="arbitrary");
 const before=fixture.sections[1].fields[0].descriptor.choices[0];snapshot.sections[1].fields[0].descriptor.choices[0]="changed";assert.equal(fixture.sections[1].fields[0].descriptor.choices[0],before);
});
test("finds titles/descriptions not private values, and console tile respects actual Go actor results and fixed route",()=>{
 const snapshot=parseSnapshot(fixture);
 assert.ok(searchSettings(snapshot,"звук").some(r=>r.field==="notifications.sound"));
 assert.ok(searchSettings(snapshot,"членство").some(r=>r.section==="notifications"));
 assert.deepEqual(searchSettings(snapshot,"Ирина Пример"),[]);
 const service={id:"system-console",route:"/console/",enabled:true,availability:"available"};
 const grant=serverAdmin=>({verified:true,serverAdmin,service});
 assert.equal(consoleTileAllowed(grant(fixture.memberConsole)),false);assert.equal(consoleTileAllowed(grant(fixture.spaceConsole)),false);assert.equal(consoleTileAllowed(grant(fixture.adminConsole)),true);
 assert.equal(consoleTileAllowed({...grant(true),verified:false}),false);assert.equal(consoleTileAllowed({...grant(true),service:{...service,route:"https://other.invalid"}}),false);
});
test("validated locked settings cannot edit; coalesces typed changes into one versioned autosave and updates confirmed values",async()=>{
 const calls=[];let resolveSaved;const model=createSettingsModel(fixture,async(req)=>{calls.push(req);return await new Promise(resolve=>resolveSaved=()=>resolve(accept(req)));},10);
 try{
  assert.equal(model.edit("notifications","notifications.sound",true),false);
  assert.equal(model.edit("appearance","appearance.theme","light"),true);assert.equal(model.edit("appearance","appearance.density","compact"),true);assert.equal(model.view("appearance").status,"dirty");
  for(let i=0;i<100&&!resolveSaved;i++)await new Promise(r=>setTimeout(r,5));assert.ok(resolveSaved);assert.equal(calls.length,1);assert.deepEqual(calls[0],{...owner,section:"appearance",expectedVersion:1,expectedPolicyVersion:3,values:{"appearance.theme":"light","appearance.density":"compact"}});assert.equal(model.view("appearance").status,"saving");
  resolveSaved();for(let i=0;i<100&&model.view("appearance").status!=="saved";i++)await new Promise(r=>setTimeout(r,5));
  assert.equal(model.view("appearance").status,"saved");assert.equal(model.hasUnsaved(),false);assert.equal(model.view("appearance").version,2);assert.equal(value(model,"appearance","appearance.theme"),"light");
 }finally{model.dispose();}
});
test("new edit during in-flight patch is preserved and next patch uses new version; old actor response fails closed",async()=>{
 const queue=[],model=createSettingsModel(fixture,req=>new Promise(resolve=>queue.push({req,resolve})),60000);
 try{
  model.edit("appearance","appearance.theme","light");const first=model.flush("appearance");
  model.edit("appearance","appearance.theme","system");queue[0].resolve(accept(queue[0].req));assert.equal(await first,true);assert.equal(value(model,"appearance","appearance.theme"),"system");assert.equal(model.view("appearance").dirty,true);
  const second=model.flush("appearance");assert.equal(queue[1].req.expectedVersion,2);assert.equal(queue[1].req.values["appearance.theme"],"system");
  queue[1].resolve({...accept(queue[1].req),accountId:8});assert.equal(await second,false);assert.equal(model.view("appearance").status,"error");assert.equal(model.view("appearance").version,2);assert.equal(value(model,"appearance","appearance.theme"),"system");
 }finally{model.dispose();}
});
test("offline errors preserve draft; explicit retry, conflict current version, mandatory lock and discard retain unrelated edits",async()=>{
 let mode="offline",calls=0,current=section("notifications");const model=createSettingsModel(fixture,async(req)=>{calls++;
  if(mode==="offline")throw Error("network");
  if(mode==="conflict"){current.version=2;current.policyVersion=4;for(const f of current.fields)f.effective.policyVersion=4;row(current,"notifications.badges").effective={value:true,source:"server-mandatory",locked:true,reason:"server-policy",policyVersion:4};return {ok:false,...owner,code:"conflict",current};}
  return accept(req,structuredClone(current));
 },60000);
 try{
  model.edit("notifications","notifications.badges",false);model.edit("notifications","notifications.mentions",false);assert.equal(await model.flush("notifications"),false);assert.equal(model.view("notifications").status,"error");assert.equal(value(model,"notifications","notifications.badges"),false);
  mode="conflict";assert.equal(await model.retry("notifications"),false);assert.equal(model.view("notifications").status,"conflict");assert.equal(model.view("notifications").version,2);assert.equal(value(model,"notifications","notifications.badges"),true);assert.equal(value(model,"notifications","notifications.mentions"),false);assert.equal(model.edit("notifications","notifications.badges",false),false);
  mode="success";assert.equal(await model.retry("notifications"),true);assert.equal(model.view("notifications").status,"saved");assert.equal(value(model,"notifications","notifications.mentions"),false);assert.equal(model.hasUnsaved(),false);assert.equal(calls,3);
  model.edit("notifications","notifications.mentions",true);assert.equal(model.discard("notifications"),true);assert.equal(value(model,"notifications","notifications.mentions"),false);
 }finally{model.dispose();}
});
test("invalid draft stays local, no save, and disposing aborts pending request and late update",async()=>{
 let pending,calls=0;const model=createSettingsModel(fixture,(req,signal)=>{calls++;return new Promise(resolve=>pending={req,signal,resolve});},60000);
 model.edit("profile","profile.display-name","");assert.equal(model.view("profile").invalid,true);assert.equal(await model.flush("profile"),false);assert.equal(calls,0);assert.equal(value(model,"profile","profile.display-name"),"");
 model.edit("profile","profile.display-name","Новое имя");const request=model.flush("profile");assert.equal(calls,1);assert.equal(model.discard("profile"),false);model.dispose();assert.equal(pending.signal.aborted,true);pending.resolve(accept(pending.req));assert.equal(await request,false);assert.equal(model.view("profile"),undefined);
 const second=createSettingsModel(fixture,never,60000);try{assert.equal(second.edit("profile","profile.unknown","anything"),false);second.edit("profile","profile.display-name","");assert.equal(second.discard("profile"),true);assert.equal(value(second,"profile","profile.display-name"),"Ирина Пример");}finally{second.dispose();}
});
