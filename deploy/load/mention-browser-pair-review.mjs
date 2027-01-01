import assert from "node:assert/strict";
import {createServer,request} from "node:http";
import {connect,isIPv4} from "node:net";
import {chromium} from "playwright-core";
import {build} from "../../web/node_modules/esbuild/lib/main.js";
if(process.platform!=="linux"||process.env.GITHUB_ACTIONS!=="true"||process.env.RUNNER_ENVIRONMENT!=="github-hosted"||process.env.PHARA_QUIET_MENTION_BROWSER_FIXTURE!=="1")throw Error("isolated hosted browser fixture only");
const target=process.env.PHARA_MENTION_PAIR_IP;
const privateIP=x=>{if(!x||!isIPv4(x))return false;const [a,b]=x.split(".").map(Number);return a===10||a===172&&b>=16&&b<=31||a===192&&b===168;};
if(!privateIP(target))throw Error("requires verified disposable pair private IP");
const port=19092,origin="http://127.0.0.1:"+port,root=new URL("../../web/src/",import.meta.url).pathname;
const code=(await build({stdin:{contents:'export {mountMentionReceiverReview} from "./messenger/mention-receiver-review.ts";export {createPresenceConnectionReview,presenceConnectionReviewTransport} from "./presence-connection-review.ts";',resolveDir:root},bundle:true,format:"esm",write:false})).outputFiles[0].text;
const paths=new Set(["/fixture/bootstrap","/api/messenger/v1/session","/fixture/state","/fixture/finished","/api/auth/personal/presence-review/connect","/api/auth/personal/presence-review/heartbeat","/api/auth/personal/presence-review/close"]);
const sockets=new Set();
const server=createServer((req,res)=>{
 if(req.url==="/fixture.js"){res.setHeader("Content-Type","text/javascript");res.end(code);return;}
 if(req.url==="/"){res.setHeader("Content-Type","text/html");res.end('<!doctype html><main id="host"></main><p id="unread">Unread 1</p>');return;}
 if(!paths.has(req.url)){res.writeHead(404).end();return;}
 const upstream=request({hostname:target,port,path:req.url,method:req.method,headers:req.headers,timeout:3000},answer=>{res.writeHead(answer.statusCode,answer.headers);answer.pipe(res);});
 upstream.on("timeout",()=>upstream.destroy());upstream.on("error",()=>{if(!res.headersSent)res.writeHead(502);res.end();});req.pipe(upstream);
});
server.on("upgrade",(req,socket,head)=>{
 if(req.url!=="/api/messenger/v1/mention-events-review"||req.headers.origin!==origin){socket.destroy();return;}
 const upstream=connect({host:target,port});sockets.add(socket);sockets.add(upstream);
 upstream.once("connect",()=>{
  const headers=req.rawHeaders.reduce((out,v,i)=>out+(i%2===0?v+": ":v+"\r\n"),"");
  upstream.write(req.method+" "+req.url+" HTTP/"+req.httpVersion+"\r\n"+headers+"\r\n");if(head.length)upstream.write(head);
  socket.pipe(upstream);upstream.pipe(socket);
 });
 const stop=()=>{sockets.delete(socket);sockets.delete(upstream);socket.destroy();upstream.destroy();};
 upstream.on("error",stop);socket.on("error",stop);upstream.on("close",stop);socket.on("close",stop);
});
let browser;
try{
 const deadline=Date.now()+45000;let ready=false;
 while(Date.now()<deadline){try{const r=await fetch("http://"+target+":"+port+"/fixture/ready",{signal:AbortSignal.timeout(1000)});if(r.status===204){ready=true;break;}}catch{}await new Promise(r=>setTimeout(r,200));}
 assert(ready,"actual marked mention pair not ready");
 await new Promise((resolve,reject)=>{server.once("error",reject);server.listen(port,"127.0.0.1",resolve);});
 browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER||undefined,headless:true});
 const page=await browser.newPage();await page.goto(origin);
 await page.evaluate(async()=>{
  const {mountMentionReceiverReview,createPresenceConnectionReview,presenceConnectionReviewTransport}=await import("/fixture.js");
  const boot=await fetch("/fixture/bootstrap",{method:"POST",credentials:"same-origin",cache:"no-store"});if(!boot.ok)throw Error("actual fixture bootstrap");
  const binding=await boot.json(),identity={serverScope:binding.scope,accountId:binding.accountId,epoch:1};
  const sessionResp=await fetch("/api/messenger/v1/session",{credentials:"same-origin",cache:"no-store"});if(!sessionResp.ok)throw Error("actual mention capability session");const session=await sessionResp.json();if(session.accountId!==identity.accountId||session.serverScope!==identity.serverScope||!["channel-mention-send-v1","channel-mention-here-v1","mention-receiver-v2"].every(c=>session.capabilities.includes(c)))throw Error("actual current mention capabilities missing");
  const bridge=createPresenceConnectionReview({identity:()=>identity,transport:presenceConnectionReviewTransport(),confirmed:()=>{}});
  if(!await bridge.start())throw Error("actual authenticated ordinary owner presence lease failed");
  const handle=bridge.currentHandle(identity);if(!handle)throw Error("missing actual lease handle");
  const ws=new WebSocket(location.origin.replace("http","ws")+"/api/messenger/v1/mention-events-review");
  const life=mountMentionReceiverReview(ws,document.querySelector("#host"),()=>bridge.currentHandle(identity)===handle,{accountId:identity.accountId,presenceHandle:handle});
  window.mentionReview={bridge,life};
 });
 const notice=page.locator("[data-mention-dispatch]");await notice.waitFor({state:"visible",timeout:10000});
 assert.equal(await notice.count(),1);assert.equal(await notice.innerText(),"Новое упоминание в канале");
 const dispatch=await notice.getAttribute("data-mention-dispatch");assert(dispatch);
 let confirmed=false;const until=Date.now()+3500;
 while(Date.now()<until){confirmed=await page.evaluate(async id=>{const r=await fetch("/fixture/state",{credentials:"same-origin",cache:"no-store"});if(!r.ok)return false;const v=await r.json();return v.verified===true&&v.dispatch===id;},dispatch);if(confirmed)break;await new Promise(r=>setTimeout(r,25));}
 assert(confirmed,"actual same-socket browser DOM ACK + paired digest missing");
 assert.equal(await page.locator("#unread").innerText(),"Unread 1");
 assert.equal(await page.evaluate(async()=>(await fetch("/fixture/finished",{method:"POST",credentials:"same-origin",cache:"no-store"})).status),204);
 console.log("PASS actual browser normal owner lease, admitted same connection, normal postcommit mention source, real DOM ACK and exact paired digest, unread unchanged");
}finally{await browser?.close();for(const socket of sockets)socket.destroy();if(server.listening)await new Promise(r=>server.close(r));}
