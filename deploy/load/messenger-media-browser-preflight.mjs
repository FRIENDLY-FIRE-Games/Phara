import http from "node:http";
import {createHash} from "node:crypto";
import {wireRoute,socketFailure} from "./messenger-media-diagnostics.mjs";

/** Exact same-origin HTTP fixture route, with only the intended literal
 * loopback signalling upgrade admitted if Playwright intercepts it. */
export function fixtureRoute(raw,origin,allowWebSocket=true){
 try{
  const url=new URL(raw),base=new URL(origin);
  if(url.username||url.password||url.hash)return "blocked";
  if(url.origin===origin&&["http:","https:"].includes(url.protocol))return "http";
  const expected=base.protocol==="https:"?"wss:":"ws:";
  if(url.protocol===expected&&url.hostname==="127.0.0.1"&&base.hostname==="127.0.0.1"&&url.host===base.host){
   const route=wireRoute(raw,origin);
   if(["rtc","rtc-v1"].includes(route?.route)&&route.unknown===0&&route.duplicate===0&&route.accessToken&&route.clientNonce&&url.search.length<=16384)return allowWebSocket?"exact-ws":"exact-ws-blocked";
  }
  return ["ws:","wss:"].includes(url.protocol)?"blocked-ws":"blocked";
 }catch{return "blocked";}
}

// Real WebSocket preflight in the *same* browser binary/context settings as
// the media fixture. No LiveKit, users, credentials, devices or external
// network: a temporary literal-loopback endpoint only.
export async function browserSocketPreflight(browser){
 const sockets=new Set(),results=[];let upgradeCount=0,origin;
 const html="<!doctype html><meta charset=utf-8><title>Synthetic loopback websocket</title>";
 const server=http.createServer((request,response)=>{if(request.url==="/readyz"){response.setHeader("Content-Type","text/plain; charset=utf-8");response.setHeader("Cache-Control","no-store");response.end("ready\n");}else{response.setHeader("Content-Type","text/html");response.end(html);}});
 server.on("upgrade",(request,socket)=>{
  sockets.add(socket);socket.on("close",()=>sockets.delete(socket));
  const key=request.headers["sec-websocket-key"];
  if(request.headers.origin!==origin||typeof key!=="string"||!request.url?.startsWith("/api/messenger/v1/voice/signal/rtc/v1?")){
   socket.end("HTTP/1.1 403 Forbidden\r\nConnection: close\r\nContent-Length: 0\r\n\r\n");return;
  }
  upgradeCount++;
  const accept=createHash("sha1").update(key+"258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest("base64");
  socket.write("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Accept: "+accept+"\r\n\r\n");
  setTimeout(()=>socket.destroy(),200);
 });
 try{
  await new Promise((resolve,reject)=>{server.once("error",reject);server.listen(0,"127.0.0.1",resolve);});
  origin="http://127.0.0.1:"+server.address().port;
  for(const [fixture,allow,intercept] of [["original-intercepted",false,true],["exact-ws-intercepted",true,true],["actual-ready-document",false,false]]){
   const before=upgradeCount,routeCounts={http:0,exactWs:0,exactWsBlocked:0,blocked:0},errors=[];
   let ctx;
   try{
    ctx=await browser.newContext({viewport:{width:640,height:480},serviceWorkers:"block",permissions:[]});const page=await ctx.newPage();
    page.on("websocket",socket=>socket.on("socketerror",error=>{if(errors.length<8)errors.push(socketFailure(error,true));}));
    await ctx.route("**/*",route=>{
     const decision=fixtureRoute(route.request().url(),origin,allow);
     if(decision==="exact-ws"){routeCounts.exactWs++;return route.continue();}
     if(decision==="exact-ws-blocked"){routeCounts.exactWsBlocked++;return route.abort();}
     if(decision!=="http"){routeCounts.blocked++;return route.abort();}
     routeCounts.http++;
     if(intercept&&new URL(route.request().url()).pathname==="/__fixture")return route.fulfill({contentType:"text/html",body:html});
     return route.continue();
    });
    const document=await page.goto(origin+(intercept?"/__fixture":"/readyz"),{timeout:5000});
    if(!intercept&&(document?.status()!==200||(await document.text())!=="ready\n"))throw Error("fixture-readiness-document");
    const result=await page.evaluate(async expected=>{
     const violations=[];
     const listener=event=>{const directive=event.effectiveDirective;if(["connect-src","default-src","script-src","frame-src","child-src"].includes(directive)&&violations.length<8)violations.push(directive);};
     document.addEventListener("securitypolicyviolation",listener);
     // A larger opaque fake join request also checks browser handling of
     // the exact URL/query structure without transmitting real grant data.
     const path="/api/messenger/v1/voice/signal/rtc/v1?access_token=synthetic.payload.signature&phara_client_id="+"a".repeat(32)+"&join_request="+"b".repeat(8192);
     let socket,opened=false;
     try{opened=await new Promise(resolve=>{socket=new WebSocket(location.origin.replace("http:","ws:")+path,[]);const timer=setTimeout(()=>resolve(false),2500);socket.onopen=()=>{clearTimeout(timer);resolve(true);};socket.onerror=()=>{clearTimeout(timer);resolve(false);};});}
     catch{/* fixed outcome only */}
     finally{try{socket?.close();}catch{}document.removeEventListener("securitypolicyviolation",listener);}
     return {opened,secureContext:isSecureContext,originMatch:location.origin===expected,violations};
    },origin);
    results.push({fixture,...result,serverUpgrades:upgradeCount-before,routeCounts,errors});
   }catch{results.push({fixture,category:"preflight-error",serverUpgrades:upgradeCount-before,routeCounts,errors});}
   finally{if(ctx)await ctx.close();}
  }
 }catch{results.push({category:"preflight-unavailable"});}
 finally{for(const socket of sockets)socket.destroy();if(server.listening)await new Promise(resolve=>{server.close(resolve);server.closeAllConnections?.();});}
 return results;
}
