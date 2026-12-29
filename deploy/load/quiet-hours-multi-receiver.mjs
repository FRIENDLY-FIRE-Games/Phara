// Actual Chromium contexts/tabs -> synthetic multi-receiver barrier -> real
// owner HTTP/PG and independent Messenger PG queue. No actual sound/media.
import assert from "node:assert/strict";
import {readFile,writeFile,realpath} from "node:fs/promises";
import {createRequire} from "node:module";
import {resolve,relative,isAbsolute,sep} from "node:path";
import {fileURLToPath} from "node:url";
const root=fileURLToPath(new URL("../../",import.meta.url));
if(process.env.GITHUB_ACTIONS!=="true"||process.env.RUNNER_ENVIRONMENT!=="github-hosted"||process.env.PHARA_LOCAL_SYNTHETIC!=="1"||!process.env.RUNNER_TEMP)throw Error("hosted disposable multi fixture only");
const [operation,dirArg]=process.argv.slice(2);
if(!["build","run"].includes(operation)||!dirArg)throw Error("build/run and scratch required");
const scratch=await realpath(dirArg),runner=await realpath(process.env.RUNNER_TEMP),rel=relative(runner,scratch);
if(!rel||rel.startsWith("..")||isAbsolute(rel)||!rel.split(sep).at(-1).startsWith("phara-quiet-multi-"))throw Error("not isolated scratch");
if(operation==="build"){
 const {build}=createRequire(new URL("../../web/package.json",import.meta.url))("esbuild");
 const source=`
import {attachQuietReceiver} from "./quiet-receiver-fence.ts";
if(location.protocol!=="http:"||location.hostname!=="127.0.0.1")throw Error("isolated receiver only");
if(navigator.mediaDevices)for(const method of ["getUserMedia","getDisplayMedia"])Object.defineProperty(navigator.mediaDevices,method,{value:()=>{throw Error("media forbidden")}});
let socket,heldAck,lastAck,mode="normal",active=false,starts=0,stops=0,ignored=0,ready=0,closed=0,connection="",epoch=0;
function reconnect(){
 socket=new WebSocket("ws://"+location.host+"/receiver");
 socket.addEventListener("message",ev=>{try{const x=JSON.parse(ev.data);if(x.type==="sync"){ready++;connection=x.connection;epoch=x.epoch}else if(x.type==="fence")epoch=x.epoch}catch{}});
 socket.addEventListener("close",()=>closed++);
 attachQuietReceiver(socket,{start:()=>{starts++;active=true;document.getElementById("status").textContent="synthetic active"},stop:()=>{if(active)stops++;active=false;document.getElementById("status").textContent="synthetic stopped"},ignored:()=>{ignored++},ack:(ack)=>{lastAck=ack;if(mode==="hold"){heldAck=ack;return}socket.send(ack)}});
}
window.__multi={state:()=>({starts,stops,ignored,ready,closed,active,connection,epoch}),mode:v=>{mode=v},reconnect,disconnect:()=>socket.close(),lastAck:()=>lastAck,send:a=>socket.send(a),release:()=>{if(heldAck){socket.send(heldAck);heldAck=undefined}}};reconnect();
`;
 const compiled=await build({stdin:{contents:source,resolveDir:resolve(root,"web/drafts"),sourcefile:"multi-receiver-fixture.ts",loader:"ts"},bundle:true,format:"esm",platform:"browser",write:false});
 await writeFile(resolve(scratch,"receiver.js"),compiled.outputFiles[0].text);console.log("Built synthetic multi receiver, no media or production imports");process.exit(0);
}
const ready=JSON.parse(await readFile(resolve(scratch,"ready.json"),"utf8"));
const u=new URL(ready.origin),origin=u.origin;
if(ready.kind!=="synthetic-multi-receiver"||u.protocol!=="http:"||u.hostname!=="127.0.0.1"||Number(u.port)<1024||origin!==ready.origin||typeof ready.controlKey!=="string"||!/^[A-Za-z0-9_-]{43}$/.test(ready.controlKey))throw Error("bad exact loopback ready marker");
const control=async(operation,fields={})=>{
 const r=await fetch(origin+"/fixture-control",{method:"POST",headers:{"Content-Type":"application/json","X-Phara-Fixture-Control":ready.controlKey},body:JSON.stringify({operation,...fields}),redirect:"error",cache:"no-store",signal:AbortSignal.timeout(6000)});
 assert.equal(r.status,200,"fixture control status");return r.json();
};
const {chromium}=createRequire(import.meta.url)("playwright-core"),browser=await chromium.launch({headless:true}),contexts=[],errors=[],frames=[];
const context=async()=>{const c=await browser.newContext({serviceWorkers:"block"});contexts.push(c);await c.route("**/*",route=>new URL(route.request().url()).origin===origin?route.continue():route.abort());return c;};
const makePage=async(c,session,label)=>{
 const p=await c.newPage();p.setDefaultTimeout(10000);p.on("pageerror",e=>errors.push(e.name));
 p.on("websocket",ws=>{
  if(ws.url()!=="ws://"+u.host+"/receiver")errors.push("unexpected WS");
  const frame=(message,direction)=>{
   try{const x=JSON.parse(message.payload.toString()),keys=Object.keys(x).sort().join(",");
    if(keys!==(x.type==="sync"?"connection,epoch,type":"connection,epoch,id,type")||!["sync","candidate","fence","ack"].includes(x.type)||typeof x.connection!=="string"||!Number.isSafeInteger(x.epoch))errors.push("unexpected wire data");
    frames.push({label,direction,type:x.type});
   }catch{errors.push("invalid frame");}
  };
  ws.on("framereceived",m=>frame(m,"receive"));ws.on("framesent",m=>frame(m,"send"));
 });
 await p.goto(origin+"/fixture-page/"+session);await p.waitForFunction(()=>window.__multi?.state().ready===1);return p;
};
const state=p=>p.evaluate(()=>window.__multi.state());
const wait=(p,part)=>p.waitForFunction(part=>Object.entries(part).every(([k,v])=>window.__multi.state()[k]===v),part);
const mode=(p,v)=>p.evaluate(v=>window.__multi.mode(v),v);
const reconnect=async(p,n)=>{await p.evaluate(()=>window.__multi.reconnect());await wait(p,{ready:n});};
const op=async(name,status,fields={})=>{const x=await control(name,fields);assert.equal(x.status,status,name);return x;};
const admission=async(p,target,expect="admitted")=>op("admit",expect,{target,connection:(await state(p)).connection});
const emit=(x,target,status="sent")=>op("emit",status,{target,connection:x.connection,id:x.id});
const stale=async(p,x,target)=>op("inject-stale","injected",{target,connection:(await state(p)).connection,wireConnection:x.connection,id:x.id,epoch:x.epoch});
const barrier=async(required,acknowledged)=>{
 for(let i=0;i<80;i++){const x=await control("state",{target:"a"});if(x.required===required&&x.acknowledged===acknowledged)return x;await new Promise(r=>setTimeout(r,10))}
 throw Error("required ACK barrier did not reach expected state");
};
try{
 const ca=await context(),cb=await context(),cc=await context();
 const a=await makePage(ca,"a1","a-session1-tab1"),tab=await makePage(ca,"a1","a-session1-tab2"),b=await makePage(cb,"a2","a-session2"),c=await makePage(cc,"c1","unrelated");
 const group=[a,tab,b],initial=await Promise.all(group.map(state));assert.equal(new Set(initial.map(x=>x.connection)).size,3);
 assert.equal((await control("state",{target:"a"})).peers,3);
 for(const p of group){await emit(await admission(p,"a"),"a");await wait(p,{starts:1,active:true})}
 await emit(await admission(c,"c"),"c");await wait(c,{starts:1,active:true});
 const old=await admission(a,"a"),otherQueued=await admission(c,"c"),otherEpoch=(await state(c)).epoch;
 // Three actual connection ACKs, two distinct real same-account sessions,
 // and one shared-session tab. A's exact ACK replayed through B cannot
 // satisfy B. Hold B, check barrier, replay A's ACK, then release B's own.
 await mode(b,"hold");const pending=control("quiet",{target:"a"});
 await barrier(3,2);const aAck=await a.evaluate(()=>window.__multi.lastAck());
 assert.equal(typeof aAck,"string");await b.evaluate(raw=>window.__multi.send(raw),aAck);
 await new Promise(r=>setTimeout(r,80));const afterReplay=await control("state",{target:"a"});assert.equal(afterReplay.phase,"pending");assert.equal(afterReplay.acknowledged,2);
 await barrier(3,2);await b.evaluate(()=>window.__multi.release());
 const confirmed=await pending;assert.equal(confirmed.status,"committed-acked");assert.equal(confirmed.required,3);assert.equal(confirmed.acknowledged,3);
 for(const p of group)await wait(p,{starts:1,stops:1,active:false});
 await emit(old,"a","denied");await stale(a,old,"a");await wait(a,{ignored:1,starts:1});
 await admission(a,"a","denied");await emit(otherQueued,"c");await wait(c,{starts:2,stops:0,active:true,epoch:otherEpoch});
 // Disconnect a member during the next drain; it stays required rather than
 // disappearing from expected set. Other two ACKs cannot confirm it.
 await mode(b,"normal");const clear=await op("clear","committed-acked",{target:"a"});assert.equal(clear.acknowledged,3);
 for(const p of group){await emit(await admission(p,"a"),"a");await wait(p,{starts:2,active:true})}
 await mode(b,"hold");const started=Date.now(),missing=control("quiet",{target:"a"});
 await barrier(3,2);await b.evaluate(()=>window.__multi.disconnect());
 const unconfirmed=await missing;assert.equal(unconfirmed.status,"committed-unconfirmed");assert.equal(unconfirmed.required,3);assert.equal(unconfirmed.acknowledged,2);assert.ok(Date.now()-started>=700&&Date.now()-started<3500);
 assert.equal(unconfirmed.phase,"unknown");for(const p of group)await wait(p,{closed:1,active:false,stops:2});
 await a.evaluate(()=>window.__multi.reconnect());await wait(a,{closed:2,ready:1});
 await op("reconcile","reconciled",{target:"a"});await mode(b,"normal");
 for(const p of group)await reconnect(p,2);await admission(a,"a","denied"); // persisted quiet owner mutation, not rollback
 await op("clear","committed-acked",{target:"a"});
 // Durable pending state survives a controlled coordinator replacement.
 // Queue one event from now-clear policy; commit quiet and stop before fence,
 // prove dispatch frozen, then replace coordinator from persisted ledger.
 const crashQueued=await admission(a,"a");
 const crash=await op("crash-quiet","committed-pending",{target:"a"});assert.equal(crash.required,3);
 await emit(crashQueued,"a","denied");await admission(a,"a","denied");
 const before=await control("state",{target:"a"});assert.equal(before.phase,"pending");
 const restarted=await op("restart","restarted-unknown",{target:"a"});assert.equal(restarted.epoch,before.epoch+1);
 await wait(a,{closed:3});await wait(tab,{closed:2});await wait(b,{closed:2});
 await a.evaluate(()=>window.__multi.reconnect());await wait(a,{closed:4,ready:2});
 // Unrelated recipient is not drained, timed out, or reset by target crash.
 await wait(c,{starts:2,stops:0,active:true,epoch:otherEpoch,closed:0});
 await emit(await admission(c,"c"),"c");await wait(c,{starts:3,stops:0});
 await op("reconcile","reconciled",{target:"a"});for(const p of group)await reconnect(p,3);
 await admission(a,"a","denied"); // actual owner preference committed before crash
 await stale(a,crashQueued,"a");await wait(a,{ignored:2,starts:2});
 await op("clear","committed-acked",{target:"a"});const fresh=await admission(a,"a");assert.notEqual(fresh.connection,crashQueued.connection);
 await emit(fresh,"a");await wait(a,{starts:3,active:true});
 assert.deepEqual(errors,[]);assert.ok(frames.every(x=>x.label!=="unrelated"||x.type!=="fence"&&x.type!=="ack"));
 await op("finish","finished");
 console.log("actual multi Chromium WS receiver: all 3 same-account connections required, cross-peer ACK rejected, disconnect timeout committed-unconfirmed, durable pending coordinator replacement blocked until reconciliation, unrelated recipient unaffected, no schedule or credentials on wire");
}finally{for(const c of contexts)await c.close();await browser.close();}
