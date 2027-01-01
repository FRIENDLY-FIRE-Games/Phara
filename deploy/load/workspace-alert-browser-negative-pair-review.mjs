import assert from "node:assert/strict";
import {createServer,request} from "node:http";
import {connect,isIPv4} from "node:net";
import {chromium} from "playwright-core";
import {build} from "../../web/node_modules/esbuild/lib/main.js";

// The CI harness supplies the verified private IP of the disposable pair
// container (label, exact image, no published ports, exact Docker network).
// Only run on hosted Linux with synthetic DB/fixture marker in the Go test.
if(process.platform!=="linux"||process.env.GITHUB_ACTIONS!=="true"||process.env.RUNNER_ENVIRONMENT!=="github-hosted"||process.env.PHARA_WORKSPACE_ALERT_BROWSER_FIXTURE!=="1"||process.env.PHARA_WORKSPACE_ALERT_NEGATIVE_BROWSER_FIXTURE!=="1")throw Error("isolated hosted browser fixture only");
const target=process.env.PHARA_WORKSPACE_ALERT_PAIR_IP;
const privateIP=x=>{if(!x||!isIPv4(x))return false;const [a,b]=x.split(".").map(Number);return a===10||a===172&&b>=16&&b<=31||a===192&&b===168;};
if(!privateIP(target))throw Error("requires verified disposable pair private IP");
const port=19092,origin="http://127.0.0.1:"+port;
const root=new URL("../../web/src/",import.meta.url).pathname;
const code=(await build({stdin:{contents:'export {createPresenceConnectionReview,presenceConnectionReviewTransport} from "./presence-connection-review.ts";export {mountWorkspaceAlertLifecycleReview} from "./workspace-alert-lifecycle-review.ts";',resolveDir:root},bundle:true,format:"esm",write:false})).outputFiles[0].text;
const paths=new Set(["/fixture/bootstrap","/fixture/state","/fixture/finished","/api/auth/personal/presence-review/connect","/api/auth/personal/presence-review/heartbeat","/api/auth/personal/presence-review/close"]);
const sockets=new Set();
const server=createServer((req,res)=>{
 if(req.url==="/fixture.js"){res.setHeader("Content-Type","text/javascript");res.end(code);return;}
 if(req.url==="/"){res.setHeader("Content-Type","text/html");res.end('<!doctype html><main id="host"></main><ul id="inbox"><li>Unread</li></ul>');return;}
 if(!paths.has(req.url)){res.writeHead(404).end();return;}
 // Preserve actual browser Origin and HttpOnly cookie; no fake auth headers.
 const upstream=request({hostname:target,port,path:req.url,method:req.method,headers:req.headers,timeout:3000},answer=>{res.writeHead(answer.statusCode,answer.headers);answer.pipe(res);});
 upstream.on("timeout",()=>upstream.destroy());upstream.on("error",()=>{if(!res.headersSent)res.writeHead(502);res.end();});req.pipe(upstream);
});
server.on("upgrade",(req,socket,head)=>{
 if(req.url!=="/api/auth/personal/workspace-alert-review/ws"||req.headers.origin!==origin){socket.destroy();return;}
 const upstream=connect({host:target,port});sockets.add(socket);sockets.add(upstream);
 upstream.once("connect",()=>{
  // Actual raw WebSocket upgrade and bidirectional TCP frames, not
  // Playwright routeWebSocket/mock. Preserve actual authenticated cookie.
  const headers=req.rawHeaders.reduce((out,v,i)=>out+(i%2===0?v+": ":v+"\r\n"),"");
  upstream.write(req.method+" "+req.url+" HTTP/"+req.httpVersion+"\r\n"+headers+"\r\n");
  if(head.length)upstream.write(head);
  socket.pipe(upstream);upstream.pipe(socket);
 });
 const stop=()=>{sockets.delete(socket);sockets.delete(upstream);socket.destroy();upstream.destroy();};
 upstream.on("error",stop);socket.on("error",stop);upstream.on("close",stop);socket.on("close",stop);
});
let browser;
try{
 // Actual pair begins with signed fresh virgin epoch, may still be preparing.
 const deadline=Date.now()+45000;let ready=false;
 while(Date.now()<deadline){
  try{const res=await fetch("http://"+target+":"+port+"/fixture/ready",{signal:AbortSignal.timeout(1000)});if(res.status===204){ready=true;break;}}catch{}
  await new Promise(resolve=>setTimeout(resolve,200));
 }
 assert(ready,"actual marked pair browser fixture did not become ready");
 await new Promise((resolve,reject)=>{server.once("error",reject);server.listen(port,"127.0.0.1",resolve);});
 browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER||undefined,headless:true});
 const page=await browser.newPage();
 await page.goto(origin);
 await page.evaluate(async()=>{
  const {createPresenceConnectionReview,presenceConnectionReviewTransport,mountWorkspaceAlertLifecycleReview}=await import("/fixture.js");
  const boot=await fetch("/fixture/bootstrap",{method:"POST",credentials:"same-origin",cache:"no-store"});
  if(!boot.ok)throw Error("fixture bootstrap "+boot.status);
  const binding=await boot.json(),identity={serverScope:binding.scope,accountId:binding.accountId,epoch:1};
  const key=await crypto.subtle.importKey("raw",Uint8Array.from(atob(binding.alertKey),x=>x.charCodeAt(0)),"Ed25519",false,["verify"]);
  const listeners=new Set(),control=binding.fixtureControl;let phase="",sent=0,lateAttempts=0;
  // Real browser signs/verifies and inserts via actual renderer. Intercept
  // only its genuine DOM ACK to exercise duplicate and delayed TCP writes.
  const NativeSocket=WebSocket,nativeSend=NativeSocket.prototype.send;
  NativeSocket.prototype.send=function(data){
   let value;try{value=JSON.parse(data);}catch{}
   if(value?.type!=="workspace.alert.dom-inserted.v1")return nativeSend.call(this,data);
   sent++;
   if(phase==="replay"){nativeSend.call(this,data);sent++;nativeSend.call(this,data);return;}
   if(phase==="expired"){const ws=this;setTimeout(()=>{lateAttempts++;if(ws.readyState===NativeSocket.OPEN)nativeSend.call(ws,data);},1250);return;}
   return nativeSend.call(this,data);
  };
  const bridge=createPresenceConnectionReview({identity:()=>identity,transport:presenceConnectionReviewTransport(),confirmed:()=>{},leaseConfirmed:()=>{for(const receive of listeners)receive();}});
  const stop=new AbortController();
  const life=mountWorkspaceAlertLifecycleReview({host:document.querySelector("#host"),presence:{currentHandle:bridge.currentHandle,subscribeLeaseConfirmation:fn=>{listeners.add(fn);return()=>listeners.delete(fn);}},identity:()=>identity,trustedConfig:()=>({scope:binding.scope,key}),signal:stop.signal});
  window.negativeState=async()=>{const r=await fetch("/fixture/state",{headers:{"X-Phara-Fixture-Control":control},cache:"no-store"});if(!r.ok)throw Error("fixture state");return await r.json();};
  window.negativeStart=async(next)=>{
   await bridge.stop();await new Promise(r=>setTimeout(r,650));
   phase=next;sent=0;lateAttempts=0;
   if(!await bridge.start())throw Error("actual owner presence admission denied "+next);
  };
  window.negativeCounts=()=>({sent,lateAttempts,dom:document.querySelectorAll("[data-workspace-alert-dispatch]").length,text:document.querySelector("#host").textContent});
  window.negativeFinish=async(next)=>(await fetch("/fixture/finished",{method:"POST",headers:{"X-Phara-Fixture-Control":control,"X-Phara-Fixture-Phase":next},cache:"no-store"})).status;
 });
 // Playwright waitForFunction predicates must be synchronous: an async
 // predicate returns a truthy Promise before the server state is done.
 // Await the actual response in Node and inspect exact phase and boolean.
 async function waitPhase(phase,done){
  const deadline=Date.now()+10000;let last;
  while(Date.now()<deadline){
   last=await page.evaluate(()=>window.negativeState());
   if(last?.phase===phase&&last.done===done)return;
   await new Promise(resolve=>setTimeout(resolve,25));
  }
  throw Error("NEGATIVE_BROWSER_STATE_TIMEOUT "+phase+" done="+done+" last="+JSON.stringify(last));
 }
 for(const phase of ["dnd","quiet","read","revoke","replay","expired","session"]){
  await waitPhase(phase,false);
  console.log("NEGATIVE_BROWSER_STAGE "+phase+" ready");
  await page.evaluate(p=>window.negativeStart(p),phase);
  if(phase==="replay"||phase==="expired"){
   await page.locator("[data-workspace-alert-dispatch]").waitFor({state:"visible",timeout:6000});
   assert.equal(await page.locator("[data-workspace-alert-dispatch]").innerText(),"Новое уведомление в задачах");
  }
  await waitPhase(phase,true);
  console.log("NEGATIVE_BROWSER_STAGE "+phase+" verified");
  if(phase==="expired")await page.waitForFunction(()=>window.negativeCounts().lateAttempts===1,undefined,{timeout:3000});
  const counts=await page.evaluate(()=>window.negativeCounts());
  if(phase==="replay")assert.deepEqual(counts,{sent:2,lateAttempts:0,dom:1,text:"Новое уведомление в задачах"});
  else if(phase==="expired")assert.deepEqual(counts,{sent:1,lateAttempts:1,dom:1,text:"Новое уведомление в задачах"});
  else assert.deepEqual(counts,{sent:0,lateAttempts:0,dom:0,text:""},phase);
  assert.equal(await page.locator("#inbox").innerText(),"Unread");
  assert.equal(await page.evaluate(p=>window.negativeFinish(p),phase),204);
  console.log("NEGATIVE_BROWSER_DOM_PHASE "+phase+" DOM="+counts.dom+" ACK_attempts="+counts.sent+" late="+counts.lateAttempts);
 }
 console.log("PASS actual authenticated negative browser phases: DND/quiet/read/revoke/session denied, duplicate ACK one transient accept, late ACK no accept");
}finally{
 await browser?.close();
 for(const socket of sockets)socket.destroy();
 if(server.listening)await new Promise(resolve=>server.close(resolve));
}
