import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
const result = await build({entryPoints:["src/service-launcher.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {messengerAvailability,messengerRoute,consoleRequested,consoleRoute,serverConsoleAllowed,writeServiceRoute,setupServiceLauncher,calendarRequested} = await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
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
    let active=true,admin=false,opened=0,workspace=0,consoleOpened=0,calendarOpened=0;const queue=[];
    const launcher=setupServiceLauncher(()=>workspace++,()=>new Promise((resolve,reject)=>queue.push({resolve,reject})),()=>active,()=>opened++,()=>admin,()=>consoleOpened++,()=>calendarOpened++);
    const [work,calendar,messenger,consoleTile]=host.children;assert.equal(calendar.dataset.service,"calendar");assert.equal(consoleTile.dataset.service,"system-console");assert.equal(consoleTile.hidden,true);
    const tick=()=>new Promise(resolve=>setImmediate(resolve));
    assert.equal(messenger.disabled,true);work.events.click();assert.equal(workspace,1);
    calendar.events.click();assert.equal(calendarOpened,1);active=false;calendar.events.click();assert.equal(calendarOpened,1);active=true;
    launcher.refresh();queue.shift().resolve(registry(descriptor));await tick();assert.equal(messenger.disabled,false);
    messenger.events.click();assert.equal(messenger.disabled,true);queue.shift().resolve(registry({...descriptor,availability:"unavailable"}));await tick();assert.equal(opened,0);assert.equal(messenger.disabled,true);
    launcher.refresh();const old=queue.shift();launcher.clear();active=false;old.resolve(registry(descriptor));await tick();assert.equal(messenger.disabled,true);assert.equal(opened,0);
    active=true;launcher.refresh();queue.shift().reject(new Error("offline"));await tick();assert.equal(messenger.disabled,true);
    launcher.refresh();queue.shift().resolve(registry(descriptor));await tick();messenger.events.click();queue.shift().resolve(registry(descriptor));await tick();assert.equal(opened,1);
    consoleTile.events.click();assert.equal(consoleOpened,0);admin=true;launcher.refresh();assert.equal(consoleTile.hidden,false);consoleTile.events.click();assert.equal(consoleOpened,1);queue.shift().resolve(registry());await tick();admin=false;consoleTile.events.click();assert.equal(consoleOpened,1);launcher.refresh();assert.equal(consoleTile.hidden,true);queue.shift().resolve(registry());await tick();
  } finally {delete globalThis.document;}
});
test("fixed console route strips private state and accepts only one service",()=>{
  const id="aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee";
  assert.equal(consoleRoute("?space=7&document=9&nativeInstance="+id,true),"/?service=system-console&nativeInstance="+id);
  assert.equal(consoleRoute("?nativeInstance="+id,false),"/?service=system-console");
  for(const s of ["?service=system-console&service=launcher","?service=system-console&space=7","?service=system-console&document=9"])assert.equal(consoleRequested(s),false);
  assert.equal(consoleRequested("?service=system-console"),true);
  assert.equal(serverConsoleAllowed({accountId:7,admin:true}),true);for(const malformed of [{admin:true},{accountId:7,role:"owner"},{accountId:7,admin:"true"},{accountId:0,admin:true},{accountId:8,admin:false}])assert.equal(serverConsoleAllowed(malformed),false);
  const url=new URL("https://fixture.invalid/?space=7&document=9&nativeTab=new");
  writeServiceRoute(url,"system-console");assert.equal(url.search,"?service=system-console");
});
test("calendar route strips private state and accepts only one service",()=>{
  assert.equal(calendarRequested("?service=calendar"),true);
  for(const s of ["","?service=system-console","?service=calendar&service=launcher","?service=calendar&space=7","?service=calendar&document=9"])assert.equal(calendarRequested(s),false);
  const url=new URL("https://fixture.invalid/?space=7&document=9&nativeTab=new");
  writeServiceRoute(url,"calendar");assert.equal(url.search,"?service=calendar");
});
