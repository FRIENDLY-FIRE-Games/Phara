import assert from "node:assert/strict";
import {createServer,request} from "node:http";
import {connect,isIPv4} from "node:net";
import {chromium} from "playwright-core";
import {build} from "../../web/node_modules/esbuild/lib/main.js";

// The CI harness supplies the verified private IP of the disposable pair
// container (label, exact image, no published ports, exact Docker network).
// Only run on hosted Linux with synthetic DB/fixture marker in the Go test.
if(process.platform!=="linux"||process.env.GITHUB_ACTIONS!=="true"||process.env.RUNNER_ENVIRONMENT!=="github-hosted"||process.env.PHARA_WORKSPACE_ALERT_BROWSER_FIXTURE!=="1"||process.env.PHARA_WORKSPACE_ALERT_OPTIN_FIXTURE!=="1")throw Error("isolated hosted browser fixture only");
const target=process.env.PHARA_WORKSPACE_ALERT_PAIR_IP;
const privateIP=x=>{if(!x||!isIPv4(x))return false;const [a,b]=x.split(".").map(Number);return a===10||a===172&&b>=16&&b<=31||a===192&&b===168;};
if(!privateIP(target))throw Error("requires verified disposable pair private IP");
const port=19092,origin="http://127.0.0.1:"+port;
const root=new URL("../../web/src/",import.meta.url).pathname;
const code=(await build({stdin:{contents:'export {createPresenceConnectionReview,presenceConnectionReviewTransport} from "./presence-connection-review.ts";export {createWorkspaceAlertChrome} from "./workspace-alert-chrome.ts";',resolveDir:root},bundle:true,format:"esm",write:false})).outputFiles[0].text;
const paths=new Set(["/fixture/bootstrap","/fixture/state","/fixture/finished","/api/auth/session","/api/auth/personal/presence-review","/api/auth/personal/presence-review/connect","/api/auth/personal/presence-review/heartbeat","/api/auth/personal/presence-review/close"]);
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
  const {createPresenceConnectionReview,presenceConnectionReviewTransport,createWorkspaceAlertChrome}=await import("/fixture.js");
  const boot=await fetch("/fixture/bootstrap",{method:"POST",credentials:"same-origin",cache:"no-store"});
  if(!boot.ok)throw Error("fixture bootstrap "+boot.status);
  const binding=await boot.json(),identity={serverScope:binding.scope,accountId:binding.accountId,epoch:1};
  if(Object.hasOwn(binding,"alertKey"))throw Error("opt-in fixture must use actual session capability");
  const headers={"X-Phara-Account":String(identity.accountId),"X-Phara-Presence-Scope":identity.serverScope};
  const mode=await fetch("/api/auth/personal/presence-review",{method:"PUT",credentials:"same-origin",cache:"no-store",headers:{...headers,"Content-Type":"application/json"},body:JSON.stringify({kind:"mode",expectedVersion:1,mode:"away"})});
  if(!mode.ok||(await mode.json()).mode!=="away")throw Error("actual ordinary mode CAS failed");
  const response=await fetch("/api/auth/session",{credentials:"same-origin",cache:"no-store",headers:{"X-Phara-Account":String(identity.accountId)}});
  if(!response.ok)throw Error("actual session capability");
  const session=await response.json();
  if(session.accountId!==identity.accountId||session.serverScope!==identity.serverScope||session.presenceReview?.scope!==identity.serverScope||!session.workspaceAlertReview)throw Error("missing actual opt-in capability");
  const listeners=new Set();
  const bridge=createPresenceConnectionReview({identity:()=>identity,transport:presenceConnectionReviewTransport(),confirmed:()=>{},leaseConfirmed:()=>{for(const receive of listeners)receive();}});
  const chrome=createWorkspaceAlertChrome(document.querySelector("#host"),{currentHandle:bridge.currentHandle,subscribeLeaseConfirmation:fn=>{listeners.add(fn);return()=>listeners.delete(fn);}},()=>identity);
  if(!await chrome.sync(session.workspaceAlertReview))throw Error("actual strict capability rejected");
  if(!await bridge.start())throw Error("actual ordinary presence connect denied");
  window.reviewLife={chrome,bridge};
 });
 const notice=page.locator("[data-workspace-alert-dispatch]");
 await notice.waitFor({state:"visible",timeout:10000});
 assert.equal(await notice.innerText(),"Новое уведомление в задачах");assert.equal(await notice.count(),1);
 const until=Date.now()+3500;let verified=false;
 while(Date.now()<until){verified=await page.evaluate(async()=>{const r=await fetch("/fixture/state",{credentials:"same-origin",cache:"no-store"});return r.ok&&(await r.json()).verified===true;});if(verified)break;await new Promise(r=>setTimeout(r,25));}
 assert(verified,"actual opt-in same-socket verified ACK missing");
 assert.equal(await page.locator("#inbox").innerText(),"Unread");
 assert.equal(await page.evaluate(async()=>(await fetch("/fixture/finished",{method:"POST",credentials:"same-origin",cache:"no-store"})).status),204);
 console.log("PASS actual opt-in authenticated session capability, ordinary mode projection, registered socket and real DOM transient ACK");
}finally{
 await browser?.close();
 for(const socket of sockets)socket.destroy();
 if(server.listening)await new Promise(resolve=>server.close(resolve));
}
