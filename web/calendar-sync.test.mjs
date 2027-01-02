import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
const result = await build({entryPoints:["src/calendar-sync.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {createCalendarSync} = await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));

const tag='"phara-calendar-v1-'+'a'.repeat(64)+'"',responseHeaders={ETag:tag,"Cache-Control":"no-store"};
function device() {
  let revision = 0, data = null;
  return {
    open: async () => ({state:"online",accountId:7,revision,data,until:0}),
    load: async () => ({revision,data}),
    save: async (account, known, next) => { assert.equal(account,7);if (known !== revision) return {saved:false}; revision++; data = next; return {saved:true}; },
  };
}
function server() {
  const state = {online:true, status:200, calls:[]};
  state.request = async (route, init) => {
    if (!state.online) throw new TypeError("offline");
    const headers = init.headers ?? {};
    state.calls.push({route, method:init.method, headers});
    if (init.method !== "GET") return new Response(JSON.stringify(state.status === 200 ? {id:5,version:1} : {error:"calendar-forbidden"}), {status:state.status});
    if (headers["If-None-Match"] === tag) return new Response(null, {status:304,headers:responseHeaders});
    return new Response('{"items":[],"tasks":[],"blocks":[]}', {status:200, headers:responseHeaders});
  };
  return state;
}
const session = {epoch:()=>1,accountId:()=>7,headers:headers=>headers,expired:()=>{}};
const open = (host, remote) => createCalendarSync(session, host, undefined, remote.request);
const task = {method:"POST", route:"/api/calendar/items", body:{categoryId:1,title:"a",priority:0}};
const days = ["2027-01-04","2027-01-10"];

test("no offline private paint; previously persisted key remains pending until actual online acceptance and validator",async()=>{
  const host = device(), remote = server();
  await open(host, remote).range(...days);
  remote.online = false;
  const restarted = open(host, remote);
  assert.deepEqual(await restarted.cached(...days), {range:undefined,categories:undefined});
  await assert.rejects(restarted.range(...days),/offline/);
  await assert.rejects(restarted.write(task, "k1"),{message:"calendar-queued"});
  assert.equal(await restarted.pending(), 1);
  await assert.rejects(restarted.range(...days),/offline/);
  remote.online = true;
  remote.calls.length = 0;
  await restarted.range(...days);
  assert.deepEqual(remote.calls.map(call => [call.method, call.headers["Idempotency-Key"], call.headers["If-None-Match"]]), [["POST","k1",undefined],["GET",undefined,tag]]);
  assert.equal(await restarted.pending(), 0);
});

test("current direct refusal is explicit, never silently accepted or retained",async()=>{
  const remote = server(), sync = open(device(), remote);
  await sync.range(...days);
  remote.status = 403;
  await assert.rejects(sync.write(task, "k1"), {message:"calendar-forbidden"});
  assert.equal(await sync.pending(), 0);
});

test("native host absent or offline/other account: ordinary authorized API only, no cached read or write",async()=>{
  for (const state of ["offline","other","missing"]) {
    const remote=server();
    let accesses=0;
    const host=state==="missing"?undefined:{open:async()=>({state:state==="offline"?"offline":"online",accountId:state==="other"?8:7,revision:0,data:'PRIVATE',until:99}),load:async()=>{accesses++;throw Error("unexpected");},save:async()=>{accesses++;throw Error("unexpected");}};
    const sync=open(host,remote);
    const page=await sync.range(...days);
    assert.deepEqual(await sync.range(...days),page);
    assert.equal(remote.calls.at(-1).headers["If-None-Match"],tag);
    await sync.write(task,"direct");
    assert.equal(remote.calls.at(-1).headers["Idempotency-Key"],"direct");
    assert.equal(accesses,0);
    remote.online=false;
    await assert.rejects(sync.range(...days),/offline/);
    await assert.rejects(sync.write(task,"not-queued"),/offline/);
    assert.equal(await sync.pending(),0);
  }
});

test("old queue load cannot write or send under replacement account/epoch",async()=>{
  const remote=server(), host=device();
  let epoch=1,account=7,release,started;
  const entered=new Promise(r=>started=r);
  host.load=async()=>{started();return new Promise(r=>release=r);};
  let saved=0;host.save=async()=>{saved++;return {saved:true};};
  const sync=createCalendarSync({epoch:()=>epoch,accountId:()=>account,headers:h=>({...h,"X-Phara-Account":String(account)}),expired:()=>{}},host,undefined,remote.request);
  const old=sync.write(task,"old");
  await entered;epoch=2;account=8;release({revision:0,data:null});
  await assert.rejects(old,{status:401});
  assert.equal(saved,0);assert.equal(remote.calls.length,0);
  await sync.write(task,"current");
  assert.equal(remote.calls[0].headers["X-Phara-Account"],"8");
  assert.equal(remote.calls[0].headers["Idempotency-Key"],"current");
});

test("a delayed successful old request cannot advance an old queue or paint new account",async()=>{
  const host=device(),remote=server();
  let epoch=1,account=7,release,started;
  const entered=new Promise(r=>started=r);
  const request=async(route,init)=>{
    if(init.method==="POST"){remote.calls.push({route,method:init.method,headers:init.headers});started();return new Promise(r=>release=r);}
    return remote.request(route,init);
  };
  const sync=createCalendarSync({epoch:()=>epoch,accountId:()=>account,headers:h=>({...h,"X-Phara-Account":String(account)}),expired:()=>{}},host,undefined,request);
  const old=sync.write(task,"old");
  await entered;epoch=2;account=8;
  release(new Response('{"id":5,"version":1}',{status:200}));
  await assert.rejects(old,{status:401});
  assert.equal(remote.calls.length,1);assert.equal(remote.calls[0].headers["X-Phara-Account"],"7");
  assert.equal(JSON.parse((await host.load(7)).data).queue[0].key,"old");
  assert.deepEqual(await sync.cached(...days),{range:undefined,categories:undefined});
});

const bundle=await build({entryPoints:["src/calendar-offline.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {setupOfflineCalendar}=await import("data:text/javascript;base64,"+Buffer.from(bundle.outputFiles[0].text).toString("base64"));
test("pre-auth disconnected startup never opens a native calendar or renders a private view",async()=>{
 let nativeReads=0;Object.defineProperty(globalThis,"window",{configurable:true,get(){nativeReads++;throw Error("private host unavailable");}});
 try{const screen=setupOfflineCalendar(()=>{throw Error("unexpected reconnect")});await screen.open();assert.equal(screen.shown(),false);screen.close();assert.equal(nativeReads,0);}
 finally{delete globalThis.window;}
});
