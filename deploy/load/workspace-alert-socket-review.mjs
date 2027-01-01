import assert from "node:assert/strict";
import {createServer} from "node:http";
import {createHash,generateKeyPairSync,sign,randomUUID} from "node:crypto";
import {build} from "../../web/node_modules/esbuild/lib/main.js";
import {chromium} from "playwright-core";

// Synthetic transport source, real browser WebSocket event delivery via the
// Playwright route, real WebCrypto/DOM. Go fixture separately uses real TCP WS.
const code=(await build({entryPoints:[new URL("../../web/src/workspace-alert-socket-review.ts",import.meta.url).pathname.replace(/^\/(?=[A-Za-z]:)/,"")],bundle:true,format:"esm",write:false})).outputFiles[0].text;
const server=createServer((req,res)=>{
 if(req.url==="/socket.js"){res.setHeader("Content-Type","text/javascript");res.end(code);}
 else {res.setHeader("Content-Type","text/html");res.end('<!doctype html><main id="host"></main><ul id="inbox"><li>Unread</li></ul>');}
});
await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));
const key=generateKeyPairSync("ed25519"),scope=randomUUID(),accountId=7,handle=Buffer.alloc(32,5).toString("base64url");
const pub=key.publicKey.export({format:"jwk"}),hash=raw=>createHash("sha256").update(raw).digest("hex");
function signed(domain,value,type){
 const raw=Buffer.from(domain+"\0"+JSON.stringify(value));
 return {type,proof:raw.toString("base64"),signature:sign(null,raw,key.privateKey).toString("base64")};
}
let browser;
try{
 browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
 for(const mode of ["success","late-valid","wrong-challenge","wrong-binding","bad-signature","hidden","foreign-admission"]){
  const page=await browser.newPage();const acks=[];let echoSeen=false,expected;
  await page.routeWebSocket("**/review",ws=>{
   const socketId=randomUUID(),challenge=randomUUID(),expiresAt=Date.now()+1900;
   ws.onMessage(raw=>{
    const v=JSON.parse(raw);
    if(v.type==="workspace.alert.echo.v1"){
     assert.deepEqual(v,{type:"workspace.alert.echo.v1",socketId,challenge,scope,accountId,handle});echoSeen=true;
     const r={Scope:mode==="foreign-admission"?randomUUID():scope,Incarnation:randomUUID(),DeliveryEpoch:randomUUID(),Recipient:accountId,SessionID:randomUUID(),SessionEpoch:2,LeaseID:randomUUID(),ConnectionID:randomUUID(),ExpiresAt:Date.now()+5000};
     const admittedExpiry=mode==="late-valid"?Date.now()+4500:expiresAt;
     ws.send(JSON.stringify(signed("phara-workspace-alert-socket-admission-v1",{SocketID:socketId,Challenge:challenge,Receiver:r,ExpiresAt:admittedExpiry},"workspace.alert.admitted.v1")));
     const deliver=()=>{const now=Date.now(),Event={Scope:scope,Recipient:accountId,Source:"task",NotificationID:4,CreatedAtMicros:now*1000};
     const rawId=createHash("sha256").update("phara-prospective-workspace-alert-dispatch-v1\0"+JSON.stringify({Scope:scope,Recipient:accountId,Source:"task",NotificationID:4})).digest();
     rawId[6]=(rawId[6]&15)|128;rawId[8]=(rawId[8]&63)|128;const h=rawId.subarray(0,16).toString("hex"),DispatchID=[h.slice(0,8),h.slice(8,12),h.slice(12,16),h.slice(16,20),h.slice(20)].join("-");
     const ReceiverDigest=hash("phara-prospective-workspace-alert-receiver-v1\0"+JSON.stringify(r)),d="a".repeat(64),until=Math.min(now+1000,admittedExpiry);
     const permit={Event,DispatchID,Incarnation:r.Incarnation,DeliveryEpoch:r.DeliveryEpoch,SessionID:r.SessionID,SessionEpoch:r.SessionEpoch,ReceiverDigest,GlobalDigest:d,RecipientDigest:d,GlobalGeneration:1,RecipientGeneration:1,ObservedAt:now,ExpiresAt:until};
     const p=Buffer.from("phara-prospective-workspace-in-app-permit-v1\0"+JSON.stringify(permit)),PermitDigest=hash(p),Nonce=randomUUID();
     const attempt=signed("phara-workspace-alert-socket-attempt-v1",{SocketID:socketId,Challenge:mode==="wrong-challenge"?randomUUID():challenge,Nonce,DispatchID,PermitDigest:mode==="wrong-binding"?d:PermitDigest,ReceiverDigest,ExpiresAt:until},"workspace.alert.attempt.v1");
     if(mode==="bad-signature"){let bs=Buffer.from(attempt.signature,"base64");bs[0]^=1;attempt.signature=bs.toString("base64");}
     const frame={...attempt,envelope:{permit:p.toString("base64"),signature:sign(null,p,key.privateKey).toString("base64")}};
     expected={type:"workspace.alert.dom-inserted.v1",socketId,challenge,nonce:Nonce,dispatchId:DispatchID,permitDigest:PermitDigest,connectionId:r.ConnectionID};
     ws.send(JSON.stringify(frame));};
     if(mode==="late-valid")setTimeout(deliver,2200);else deliver();
    }else{acks.push(v);ws.close();}
   });
   ws.send(JSON.stringify({type:"workspace.alert.challenge.v1",socketId,challenge,expiresAt}));
  });
  await page.goto("http://127.0.0.1:"+server.address().port);
  await page.evaluate(async({pub,scope,accountId,handle,mode})=>{
   const {mountWorkspaceAlertSocketReview}=await import("/socket.js");
   const key=await crypto.subtle.importKey("jwk",pub,"Ed25519",false,["verify"]);
   const host=document.querySelector("#host");
   if(mode==="hidden")host.hidden=true;
   const socket=new WebSocket("ws://"+location.host+"/review"),abort=new AbortController();
   window.testAbort=abort;
   window.testClosed=false;socket.addEventListener("close",()=>window.testClosed=true);
   mountWorkspaceAlertSocketReview({socket,host,key,scope,accountId,handle,signal:abort.signal,current:()=>true});
  },{pub,scope,accountId,handle,mode});
  await page.waitForFunction(()=>window.testClosed,{timeout:4000});
  assert.equal(echoSeen,true,mode);
  if(mode==="success"||mode==="late-valid"){
   assert.deepEqual(acks,[expected]);assert.equal(await page.locator("#host").innerText(),"Новое уведомление в задачах");
   await page.evaluate(()=>window.testAbort.abort());assert.equal(await page.locator("#host").innerText(),"");
  }else{assert.deepEqual(acks,[],mode);assert.equal(await page.locator("#host").innerText(),"",mode);}
  assert.equal(await page.locator("#inbox").innerText(),"Unread");
  await page.close();
 }
 console.log("Workspace review socket browser: actual Ed25519 admission/attempt verification, one challenge-bound actual DOM ACK, invalid challenge/permit/signature/recipient/hidden denied; inbox unchanged");
}finally{await browser?.close();await new Promise(resolve=>server.close(resolve));}
