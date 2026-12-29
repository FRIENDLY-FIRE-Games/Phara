// Actual Chromium -> synthetic Messenger WS receiver -> real owner HTTP/PG.
// GitHub-hosted and named disposable scratch only; no actual media or sound.
import assert from "node:assert/strict";
import {readFile,writeFile,realpath} from "node:fs/promises";
import {createRequire} from "node:module";
import {resolve,relative,isAbsolute,sep} from "node:path";
import {fileURLToPath} from "node:url";
const root=fileURLToPath(new URL("../../",import.meta.url));
if(process.env.GITHUB_ACTIONS!=="true"||process.env.RUNNER_ENVIRONMENT!=="github-hosted"||process.env.PHARA_LOCAL_SYNTHETIC!=="1"||!process.env.RUNNER_TEMP)throw Error("hosted disposable receiver fixture only");
const [operation,dirArg]=process.argv.slice(2);
if(!["build","run"].includes(operation)||!dirArg)throw Error("build/run and scratch required");
const scratch=await realpath(dirArg),runner=await realpath(process.env.RUNNER_TEMP),rel=relative(runner,scratch);
if(!rel||rel.startsWith("..")||isAbsolute(rel)||!rel.split(sep).at(-1).startsWith("phara-quiet-receiver-"))throw Error("not isolated scratch");
if(operation==="build"){
 const {build}=createRequire(new URL("../../web/package.json",import.meta.url))("esbuild");
 const source=`
import {attachQuietReceiver} from "./quiet-receiver-fence.ts";
if(location.protocol!=="http:"||location.hostname!=="127.0.0.1")throw Error("isolated receiver only");
if(navigator.mediaDevices)for(const method of ["getUserMedia","getDisplayMedia"])Object.defineProperty(navigator.mediaDevices,method,{value:()=>{throw Error("media forbidden")}});
let socket,heldAck,mode="normal",active=false,starts=0,stops=0,ignored=0,ready=0,closed=0;
function reconnect(){
 socket=new WebSocket("ws://"+location.host+"/receiver");
 socket.addEventListener("message",ev=>{try{if(JSON.parse(ev.data).type==="sync")ready++}catch{}});
 socket.addEventListener("close",()=>closed++);
 attachQuietReceiver(socket,{start:()=>{starts++;active=true;document.getElementById("status").textContent="synthetic active"},stop:()=>{if(active)stops++;active=false;document.getElementById("status").textContent="synthetic stopped"},ignored:()=>{ignored++},ack:(ack)=>{if(mode==="hold"){heldAck=ack;return}if(mode==="stale"){if(heldAck)socket.send(heldAck);return}socket.send(ack)}});
}
window.__receiver={state:()=>({starts,stops,ignored,ready,closed,active}),mode:v=>{mode=v},reconnect,disconnect:()=>socket.close()};reconnect();
`;
 const compiled=await build({stdin:{contents:source,resolveDir:resolve(root,"web/drafts"),sourcefile:"receiver-fixture.ts",loader:"ts"},bundle:true,format:"esm",platform:"browser",write:false});
 await writeFile(resolve(scratch,"receiver.js"),compiled.outputFiles[0].text);
 console.log("Built synthetic receiver (no media/audio/production imports)");process.exit(0);
}
const ready=JSON.parse(await readFile(resolve(scratch,"ready.json"),"utf8"));
const u=new URL(ready.origin),origin=u.origin;
if(ready.kind!=="synthetic-receiver-fence"||u.protocol!=="http:"||u.hostname!=="127.0.0.1"||Number(u.port)<1024||origin!==ready.origin||typeof ready.controlKey!=="string"||!/^[A-Za-z0-9_-]{43}$/.test(ready.controlKey))throw Error("bad exact loopback ready marker");
const control=async(operation,fields={})=>{
 const r=await fetch(origin+"/fixture-control",{method:"POST",headers:{"Content-Type":"application/json","X-Phara-Fixture-Control":ready.controlKey},body:JSON.stringify({operation,...fields}),redirect:"error",cache:"no-store",signal:AbortSignal.timeout(6000)});
 assert.equal(r.status,200,"fixture control status");return r.json();
};
const {chromium}=createRequire(import.meta.url)("playwright-core");
const browser=await chromium.launch({headless:true}),context=await browser.newContext({serviceWorkers:"block"}),errors=[],frames=[];
try{
 await context.route("**/*",route=>new URL(route.request().url()).origin===origin?route.continue():route.abort());
 const page=await context.newPage();page.setDefaultTimeout(10000);page.on("pageerror",e=>errors.push(e.name));
 page.on("websocket",ws=>{
  if(ws.url()!=="ws://"+u.host+"/receiver")errors.push("unexpected WS");
  const frame=(message,direction)=>{
   try{const x=JSON.parse(message.payload.toString()),keys=Object.keys(x).sort().join(",");
    if(keys!==(x.type==="sync"?"connection,epoch,type":"connection,epoch,id,type")||!["sync","candidate","fence","ack"].includes(x.type)||typeof x.connection!=="string"||!Number.isSafeInteger(x.epoch))errors.push("unexpected wire data");
    frames.push({direction,type:x.type});
   }catch{errors.push("invalid frame");}
  };
  ws.on("framereceived",m=>frame(m,"receive"));ws.on("framesent",m=>frame(m,"send"));
 });
 await page.goto(origin+"/");await page.waitForFunction(()=>window.__receiver?.state().ready===1);
 const state=()=>page.evaluate(()=>window.__receiver.state());
 const wait=async(part)=>{await page.waitForFunction(part=>Object.entries(part).every(([k,v])=>window.__receiver.state()[k]===v),part);};
 const mode=v=>page.evaluate(v=>window.__receiver.mode(v),v);
 const reconnect=async n=>{await page.evaluate(()=>window.__receiver.reconnect());await wait({ready:n});};
 const op=async(name,status,fields={})=>{const x=await control(name,fields);assert.equal(x.status,status,name);return x;};
 const metadata=x=>({id:x.id,connection:x.connection,epoch:x.epoch});
 const first=await op("admit","admitted");await op("emit","sent",{id:first.id});await wait({starts:1,active:true});
 await op("emit","denied",{id:first.id});await op("inject-stale","injected",metadata(first));await wait({ignored:1,starts:1});
 const queued=await op("admit","admitted");
 // Actual owner consume commits before the independent send/queue boundary.
 const inFlight=control("admit-hold");let entered=false;
 for(let i=0;i<60;i++){if((await control("hold-state")).status==="held"){entered=true;break}await new Promise(r=>setTimeout(r,20))}
 assert.equal(entered,true,"owner commit barrier entered");
 await op("quiet","committed-acked");await wait({starts:1,stops:1,active:false});
 await op("release-hold","released");assert.equal((await inFlight).status,"denied","old admitted authorization escaped new fence");
 await op("emit","denied",{id:queued.id});
 await op("inject-stale","injected",metadata(queued));await wait({ignored:2,starts:1,active:false});
 await op("admit","denied");
 await op("clear","committed-acked");const third=await op("admit","admitted");await op("emit","sent",{id:third.id});await wait({starts:2,active:true});
 // Missing ACK cannot block indefinitely or be reported as confirmed.
 await mode("hold");let began=Date.now();await op("quiet","committed-unconfirmed");
 assert.ok(Date.now()-began>=350&&Date.now()-began<2500,"bounded drain timeout");
 await wait({closed:1,active:false,stops:2});await op("admit","denied");
 await reconnect(2);await op("admit","denied");
 await op("inject-stale","injected",metadata(third));await wait({ignored:3,starts:2});
 // Replay old exact ACK on a new connection during a new fence. A stale
 // acknowledgement must not release the current generation or prove drain.
 await mode("stale");began=Date.now();await op("clear","committed-unconfirmed");assert.ok(Date.now()-began>=350&&Date.now()-began<2500);
 await wait({closed:2,active:false});await mode("normal");await reconnect(3);
 const fourth=await op("admit","admitted");assert.notEqual(fourth.connection,third.connection);
 await op("emit","sent",{id:fourth.id});await wait({starts:3,active:true});
 await op("revoke","committed-acked");await wait({closed:3,active:false,stops:3});await op("admit","denied");
 // Existing cookie still present but current owner session revoked: new WS
 // handshake must fail, no old permit or receiver identity may resurrect.
 await page.evaluate(()=>window.__receiver.reconnect());await wait({closed:4,ready:3,starts:3});
 began=Date.now();await op("clear","committed-unconfirmed");assert.ok(Date.now()-began<2000,"disconnected receiver bounded");
 assert.deepEqual(errors,[]);assert.ok(frames.every(x=>x.type!=="ack"||x.direction==="send"));
 assert.ok(frames.some(x=>x.type==="fence")&&frames.some(x=>x.type==="ack"));
 await op("finish","finished");
 console.log("actual browser WS receiver: old consumed-in-flight and queued candidate invalidated; ACK after synthetic stop, stale/duplicate and old connection rejected, timeouts/reconnect/revoke fail closed; no schedule or credentials on wire");
}finally{await context.close();await browser.close();}
