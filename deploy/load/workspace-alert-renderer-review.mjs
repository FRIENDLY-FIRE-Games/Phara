import assert from "node:assert/strict";
import {createServer} from "node:http";
import {build} from "../../web/node_modules/esbuild/lib/main.js";
import {chromium} from "playwright-core";

// Standalone local synthetic connection fixture: actual browser WebCrypto,
// DOM and wire format; no server route or deployed data.
const code=(await build({entryPoints:[new URL("../../web/src/workspace-alert-receiver-review.ts",import.meta.url).pathname.replace(/^\/(?=[A-Za-z]:)/,"")],bundle:true,format:"esm",write:false})).outputFiles[0].text;
const server=createServer((req,res)=>{
 if(req.url==="/receiver.js"){res.setHeader("Content-Type","text/javascript");res.end(code);}
 else {res.setHeader("Content-Type","text/html");res.end('<!doctype html><main id="host"></main><ul id="inbox"><li>Unread</li></ul>');}
});
await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));
let browser;
try{
 browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
 const page=await browser.newPage();await page.goto("http://127.0.0.1:"+server.address().port);
 const result=await page.evaluate(async()=>{
  const {mountWorkspaceAlertReceiverReview}=await import("/receiver.js");
  const sign=await crypto.subtle.generateKey("Ed25519",true,["sign","verify"]);
  const other=await crypto.subtle.generateKey("Ed25519",true,["sign","verify"]);
  const host=document.querySelector("#host"),inbox=document.querySelector("#inbox");
  const uuid=()=>crypto.randomUUID(),enc=new TextEncoder();
  const hex=a=>Array.from(a,x=>x.toString(16).padStart(2,"0")).join("");
  const hash=async b=>new Uint8Array(await crypto.subtle.digest("SHA-256",b));
  const b64=a=>btoa(String.fromCharCode(...a));
  const receiver={Scope:uuid(),Incarnation:uuid(),DeliveryEpoch:uuid(),Recipient:7,SessionID:uuid(),SessionEpoch:2,LeaseID:uuid(),ConnectionID:uuid(),ExpiresAt:Date.now()+10000};
  const recvDigest=hex(await hash(enc.encode("phara-prospective-workspace-alert-receiver-v1\0"+JSON.stringify(receiver))));
  let id=0;const digest="a".repeat(64);
  async function envelope({age=0,recipient=7,scope=receiver.Scope,receiverDigest=recvDigest,privateKey=sign.privateKey,source="task",alter=false}={}){
   const now=Date.now()-age;
   const Event={Scope:scope,Recipient:recipient,Source:source,NotificationID:++id,CreatedAtMicros:now*1000};
   const h=await hash(enc.encode("phara-prospective-workspace-alert-dispatch-v1\0"+JSON.stringify({Scope:scope,Recipient:recipient,Source:source,NotificationID:id})));h[6]=(h[6]&15)|128;h[8]=(h[8]&63)|128;
   const s=hex(h.subarray(0,16)),DispatchID=[s.slice(0,8),s.slice(8,12),s.slice(12,16),s.slice(16,20),s.slice(20)].join("-");
   const p={Event,DispatchID,Incarnation:receiver.Incarnation,DeliveryEpoch:receiver.DeliveryEpoch,SessionID:receiver.SessionID,SessionEpoch:receiver.SessionEpoch,ReceiverDigest:receiverDigest,GlobalDigest:digest,RecipientDigest:digest,GlobalGeneration:1,RecipientGeneration:1,ObservedAt:now,ExpiresAt:now+1000};
   const data=enc.encode("phara-prospective-workspace-in-app-permit-v1\0"+JSON.stringify(p));
   const signature=new Uint8Array(await crypto.subtle.sign("Ed25519",privateKey,data));
   if(alter)signature[0]^=1;
   return {wire:{permit:b64(data),signature:b64(signature)},p,permitDigest:hex(await hash(data))};
  }
  let current=true,failACK=false;const acks=[],abort=new AbortController();
  const listener=mountWorkspaceAlertReceiverReview(host,{receiver,key:sign.publicKey,signal:abort.signal,current:()=>current,acknowledge:x=>{acks.push({...x,inserted:!!host.querySelector('[data-workspace-alert-dispatch="'+x.dispatchId+'"]')});if(failACK)throw Error("transport uncertain");}});
  const denied=await listener.receive(null);
  const x=await envelope(),accepted=await listener.receive(x.wire),replay=await listener.receive(x.wire),taskText=host.textContent;
  const rejected=[];
  for(const options of [{alter:true},{age:1100},{recipient:8},{scope:uuid()},{receiverDigest:digest},{privateKey:other.privateKey}])rejected.push(await listener.receive((await envelope(options)).wire));
  host.hidden=true;const hidden=await listener.receive((await envelope()).wire);host.hidden=false;
  current=false;const stale=await listener.receive((await envelope()).wire);current=true;
  const doc=await envelope({source:"document"});failACK=true;
  const docAccepted=await listener.receive(doc.wire),docReplay=await listener.receive(doc.wire),docText=host.textContent;
  abort.abort();const afterAbort=await listener.receive((await envelope()).wire);
  return {denied,accepted,replay,taskText,rejected,hidden,stale,docAccepted,docReplay,docText,afterAbort,remain:host.childElementCount,inbox:inbox.textContent,acks,expected:[{dispatchId:x.p.DispatchID,permitDigest:x.permitDigest},{dispatchId:doc.p.DispatchID,permitDigest:doc.permitDigest}],connection:receiver.ConnectionID};
 });
 assert.equal(result.denied,false);assert.equal(result.accepted,true);assert.equal(result.replay,false);
 assert.equal(result.taskText,"Новое уведомление в задачах");assert.deepEqual(result.rejected,[false,false,false,false,false,false]);
 assert.equal(result.hidden,false);assert.equal(result.stale,false);assert.equal(result.docAccepted,true);assert.equal(result.docReplay,false);
 assert.match(result.docText,/Новое уведомление в документах/);assert.equal(result.afterAbort,false);assert.equal(result.remain,0);assert.equal(result.inbox,"Unread");
 assert.equal(result.acks.length,2);
 for(let i=0;i<2;i++)assert.deepEqual(result.acks[i],{kind:"workspace-in-app-dom-inserted-v1",...result.expected[i],connectionId:result.connection,inserted:true});
 console.log("Workspace optional alert review: signed browser DOM insertion, exact same-connection receipt, tamper/stale/foreign/replay/hidden/abort denied; inbox unchanged; transport failure no retry");
}finally{await browser?.close();await new Promise(resolve=>server.close(resolve));}
