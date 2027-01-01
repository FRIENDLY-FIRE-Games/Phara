import assert from "node:assert/strict";
import {createServer} from "node:http";
import {generateKeyPairSync,randomUUID} from "node:crypto";
import {build} from "../../web/node_modules/esbuild/lib/main.js";
import {chromium} from "playwright-core";

// Actual presence bridge and alert lifecycle modules, synthetic confirmed
// owner responses and WebSocket routing. No ordinary route is mounted.
const root=new URL("../../web/src/",import.meta.url).pathname.replace(/^\/(?=[A-Za-z]:)/,"");
const code=(await build({stdin:{contents:'export {createPresenceConnectionReview} from "./presence-connection-review.ts";export {mountWorkspaceAlertLifecycleReview} from "./workspace-alert-lifecycle-review.ts";',resolveDir:root},bundle:true,format:"esm",write:false})).outputFiles[0].text;
const server=createServer((req,res)=>{if(req.url==="/fixture.js"){res.setHeader("Content-Type","text/javascript");res.end(code);}else{res.setHeader("Content-Type","text/html");res.end("<!doctype html><main id=host></main>");}});
await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));
let browser;
try{
 browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
 const page=await browser.newPage(),pub=generateKeyPairSync("ed25519").publicKey.export({format:"jwk"}),scope=randomUUID(),handle=Buffer.alloc(32,7).toString("base64url");
 const opens=[],echoes=[];
 await page.routeWebSocket("**/api/auth/personal/workspace-alert-review/ws",ws=>{
  const socketId=randomUUID(),challenge=randomUUID();
  opens.push(socketId);
  ws.onMessage(raw=>{echoes.push(JSON.parse(raw));}); // no fabricated admission/ACK
  ws.send(JSON.stringify({type:"workspace.alert.challenge.v1",socketId,challenge,expiresAt:Date.now()+1900}));
 });
 await page.goto("http://127.0.0.1:"+server.address().port);
 await page.evaluate(async({pub,scope,handle})=>{
  const {createPresenceConnectionReview,mountWorkspaceAlertLifecycleReview}=await import("/fixture.js");
  let identity={serverScope:scope,accountId:7,epoch:1},config,timer;
  const listeners=new Set(),key=await crypto.subtle.importKey("jwk",pub,"Ed25519",false,["verify"]);
  const bridge=createPresenceConnectionReview({identity:()=>identity,clock:{set:fn=>{timer=fn;return 1;},clear:()=>{timer=undefined;}},confirmed:()=>{},leaseConfirmed:()=>{for(const receive of listeners)receive();},transport:async(i,op)=>op==="close"?undefined:op==="connect"?{serverScope:i.serverScope,accountId:i.accountId,status:"online",handle,heartbeatAfterMs:15000}:{serverScope:i.serverScope,accountId:i.accountId,status:"online"}});
  const ownerAbort=new AbortController();
  const life=mountWorkspaceAlertLifecycleReview({host:document.querySelector("#host"),presence:{currentHandle:bridge.currentHandle,subscribeLeaseConfirmation:fn=>{listeners.add(fn);return()=>listeners.delete(fn);}},identity:()=>identity,trustedConfig:()=>config,signal:ownerAbort.signal});
  await bridge.start();
  window.enable=()=>{config={scope,key};life.sync();};
  window.pulse=()=>timer?.();
  window.invalidate=()=>{identity={...identity,epoch:2};bridge.clear();};
  window.disposeReview=()=>ownerAbort.abort();
 },{pub,scope,handle});
 await page.waitForTimeout(100);assert.equal(opens.length,0,"absent config must remain inert");
 await page.evaluate(()=>window.enable());
 await page.waitForTimeout(600);assert.equal(opens.length,1);assert.equal(echoes.length,1);assert.equal(echoes[0].handle,handle);
 await page.evaluate(()=>window.pulse()); // actual confirmed unchanged online status
 await page.waitForTimeout(600);assert.equal(opens.length,2,"confirmed heartbeat must renew once");assert.equal(echoes.length,2);
 await page.evaluate(()=>window.invalidate());await page.waitForTimeout(600);
 assert.equal(opens.length,2,"no old-handle reconnect on invalidation");
 await page.evaluate(()=>window.disposeReview());await page.waitForTimeout(100);assert.equal(opens.length,2);
 console.log("Workspace review lifecycle: absent trust inert, actual confirmed presence handle, unchanged-status lease renewal, identity invalidation and no retry");
}finally{await browser?.close();await new Promise(resolve=>server.close(resolve));}
