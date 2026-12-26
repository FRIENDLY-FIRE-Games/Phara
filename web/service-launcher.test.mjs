import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
const result = await build({entryPoints:["src/service-launcher.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {messengerAvailability,messengerRoute,setupServiceLauncher} = await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
const descriptor = {id:"messenger",enabled:true,availability:"available",route:"/messenger/",capabilities:["platform-session-v1","webhook-v1"]};
const registry = (...services) => ({services});
test("launcher requires one exact available authenticated messenger descriptor, never trusts remote routes",()=>{
  assert.equal(messengerAvailability(registry(descriptor)),"available");
  assert.equal(messengerAvailability(registry({...descriptor,enabled:false,availability:"disabled"})),"disabled");
  for(const value of [null,{},registry(),registry(descriptor,descriptor),registry({...descriptor,enabled:"true"}),registry({...descriptor,availability:"unavailable"}),registry({...descriptor,route:"https://other.invalid/messenger/"}),registry({...descriptor,route:"//other.invalid"}),registry({...descriptor,capabilities:["webhook-v1"]})]) assert.equal(messengerAvailability(value),"unavailable");
  const tab="aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee";
  assert.equal(messengerRoute(`?nativeInstance=${tab}&space=7&document=8&channel=private`,true),`/messenger/?nativeInstance=${tab}`);
  assert.equal(messengerRoute(`?nativeInstance=${tab}&space=7`,false),"/messenger/");
  assert.equal(messengerRoute("?nativeInstance=//other.invalid&channel=private",true),"/messenger/");
});
test("entry check, fresh recheck, stale response and failure cannot open a different session",async()=>{
  class Element {
    children=[]; events={}; dataset={}; disabled=false;
    append(...children){this.children.push(...children);}
    setAttribute(){}
    addEventListener(name,fn){this.events[name]=fn;}
  }
  const host=new Element();
  globalThis.document={querySelector:()=>host,createElement:()=>new Element(),createElementNS:()=>new Element()};
  try{
    let active=true,opened=0,workspace=0;const queue=[];
    const launcher=setupServiceLauncher(()=>workspace++,()=>new Promise((resolve,reject)=>queue.push({resolve,reject})),()=>active,()=>opened++);
    const [work,messenger]=host.children;
    const tick=()=>new Promise(resolve=>setImmediate(resolve));
    assert.equal(messenger.disabled,true);work.events.click();assert.equal(workspace,1);
    launcher.refresh();queue.shift().resolve(registry(descriptor));await tick();assert.equal(messenger.disabled,false);
    messenger.events.click();assert.equal(messenger.disabled,true);queue.shift().resolve(registry({...descriptor,availability:"unavailable"}));await tick();assert.equal(opened,0);assert.equal(messenger.disabled,true);
    launcher.refresh();const old=queue.shift();launcher.clear();active=false;old.resolve(registry(descriptor));await tick();assert.equal(messenger.disabled,true);assert.equal(opened,0);
    active=true;launcher.refresh();queue.shift().reject(new Error("offline"));await tick();assert.equal(messenger.disabled,true);
    launcher.refresh();queue.shift().resolve(registry(descriptor));await tick();messenger.events.click();queue.shift().resolve(registry(descriptor));await tick();assert.equal(opened,1);
  } finally {delete globalThis.document;}
});
