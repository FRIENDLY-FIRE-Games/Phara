import assert from "node:assert/strict";
import {createServer} from "node:http";
import {randomUUID} from "node:crypto";
import {fileURLToPath} from "node:url";
import {build} from "../../web/node_modules/esbuild/lib/main.js";
import {chromium} from "playwright-core";
const code=(await build({entryPoints:[fileURLToPath(new URL("../../web/src/messenger/mention-receiver-review.ts",import.meta.url))],bundle:true,format:"esm",write:false})).outputFiles[0].text;
const server=createServer((req,res)=>{if(req.url==="/fixture.js"){res.setHeader("Content-Type","text/javascript");res.end(code);}else{res.setHeader("Content-Type","text/html");res.end('<!doctype html><main id="host"></main><p id="unread">Unread 3</p>');}});
await new Promise(r=>server.listen(0,"127.0.0.1",r));
let browser;
try{
 browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER||undefined,headless:true});
 const origin="http://127.0.0.1:"+server.address().port;
 const phases=["positive","wrong-challenge","stale-identity","invalid-body","duplicate"];
 for(const phase of phases){
  const page=await browser.newPage();
  const connection=randomUUID(),challenge=randomUUID(),dispatch=randomUUID(),nonce=randomUUID(),channel=randomUUID(),message=randomUUID();
  let echoes=0,acks=0;let sent;
  await page.routeWebSocket("**/mention-fixture",ws=>{
   ws.onMessage(raw=>{
    const f=JSON.parse(raw);
    if(f.type==="ring.receiver.echo.v2"){echoes++;assert.equal(f.connection,connection);assert.equal(f.challenge,challenge);
     sent={type:"mention.receiver.delivery.v2",connection,challenge:phase==="wrong-challenge"?randomUUID():challenge,dispatch,nonce,channel,message,reasons:phase==="invalid-body"?4:2};
     if(phase==="stale-identity")setTimeout(()=>ws.send(JSON.stringify(sent)),200);else ws.send(JSON.stringify(sent));
    }else if(f.type==="mention.receiver.ack.v2"){acks++;assert.deepEqual(f,{type:"mention.receiver.ack.v2",connection,challenge,dispatch,nonce});if(phase==="duplicate")ws.send(JSON.stringify(sent));}
   });
   ws.send(JSON.stringify({type:"ring.receiver.challenge.v2",connection,challenge,expiresAt:Date.now()+1800}));
  });
  await page.goto(origin);
  await page.evaluate(async phase=>{const {mountMentionReceiverReview}=await import("/fixture.js");let current=true;const socket=new WebSocket(location.origin.replace("http","ws")+"/mention-fixture");mountMentionReceiverReview(socket,document.querySelector("#host"),()=>current);if(phase==="stale-identity")setTimeout(()=>current=false,75);},phase);
  await page.waitForTimeout(550);
  assert.equal(echoes,1,phase);
  const allow=phase==="positive"||phase==="duplicate";assert.equal(acks,allow?1:0,phase);
  assert.equal(await page.locator("#unread").innerText(),"Unread 3");
  assert.equal(await page.locator("[data-mention-dispatch]").count(),phase==="positive"?1:0,phase);
  await page.close();
 }
 const page=await browser.newPage(),connection=randomUUID(),first=randomUUID(),second=randomUUID(),dispatch=randomUUID(),nonce=randomUUID(),channel=randomUUID(),message=randomUUID();
 let subscribed=0,echoes=0,acks=0;
 await page.routeWebSocket("**/mention-fixture",ws=>{ws.onMessage(raw=>{
  const f=JSON.parse(raw);
  if(f.type==="mention.subscribe.v2"){subscribed++;assert.equal(f.accountId,7);assert.equal(f.presenceHandle,"A".repeat(43));ws.send(JSON.stringify({type:"ring.receiver.challenge.v2",connection,challenge:first,expiresAt:Date.now()+1800}));}
  else if(f.type==="ring.receiver.echo.v2"){echoes++;assert.equal(f.connection,connection);if(echoes===1){assert.equal(f.challenge,first);ws.send(JSON.stringify({type:"mention.receiver.ready.v2",connection}));ws.send(JSON.stringify({type:"ring.receiver.challenge.v2",connection,challenge:second,expiresAt:Date.now()+1800}));}else{assert.equal(f.challenge,second);ws.send(JSON.stringify({type:"mention.receiver.delivery.v2",connection,challenge:second,dispatch,nonce,channel,message,reasons:2}));}}
  else if(f.type==="mention.receiver.ack.v2"){acks++;assert.deepEqual(f,{type:"mention.receiver.ack.v2",connection,challenge:second,dispatch,nonce});}
 });});
 await page.goto(origin);
 await page.evaluate(async()=>{const {mountMentionReceiverReview}=await import("/fixture.js");const socket=new WebSocket(location.origin.replace("http","ws")+"/mention-fixture");mountMentionReceiverReview(socket,document.querySelector("#host"),()=>true,{accountId:7,presenceHandle:"A".repeat(43)});});
 await page.locator("[data-mention-dispatch]").waitFor({state:"visible",timeout:3000});await page.waitForTimeout(100);
 assert.equal(subscribed,1);assert.equal(echoes,2);assert.equal(acks,1);assert.equal(await page.locator("#unread").innerText(),"Unread 3");await page.close();
 console.log("PASS actual browser admitted receiver same connection fresh second challenge and one exact DOM ACK");
 console.log("PASS actual browser mention DOM insertion before exact same-connection ACK, stale/foreign/invalid/replay denied, unread unchanged");
}finally{await browser?.close();await new Promise(r=>server.close(r));}
