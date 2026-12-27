/** Diagnostic only: a separate synthetic account, own grant and exact browser
 * SDK URL, one literal-loopback HTTP upgrade; no redirect, media or raw logs. */
import http from "node:http";
import {createHash,randomBytes} from "node:crypto";
import {wireRoute,httpStatus} from "./messenger-media-diagnostics.mjs";

const errors=new Set(["ECONNREFUSED","ECONNRESET","ETIMEDOUT","EPIPE","ERR_HTTP_HEADERS_SENT","HPE_INVALID_CONSTANT","HPE_INVALID_HEADER_TOKEN","HPE_INVALID_STATUS"]);
export function validateRawProbe(raw,origin,cookie){
 try{
  const base=new URL(origin),url=new URL(raw),route=wireRoute(raw,origin);
  if(base.protocol!=="http:"||base.hostname!=="127.0.0.1"||!base.port||base.username||base.password||base.pathname!=="/"||base.search||base.hash||
     url.protocol!=="ws:"||url.host!==base.host||url.username||url.password||url.hash||route?.route!=="rtc-v1"||
     route.unknown!==0||route.duplicate!==0||!route.accessToken||!route.clientNonce||!/^[-_A-Za-z0-9]{43}$/.test(cookie)||url.search.length>16384)return undefined;
  const token=url.searchParams.get("access_token"),nonce=url.searchParams.get("phara_client_id"),join=url.searchParams.get("join_request");
  if(!token||token.length>4096||!/^[-_A-Za-z0-9]+\.[-_A-Za-z0-9]+\.[-_A-Za-z0-9]+$/.test(token)||!nonce||!/^[0-9a-f]{32}$/.test(nonce)||
     (!join||join.length>12000))return undefined;
  return {port:base.port,path:url.pathname+url.search,route:route.route};
 }catch{return undefined;}
}

export async function rawUpgrade(raw,origin,cookie){
 const target=validateRawProbe(raw,origin,cookie);
 if(!target)return {category:"invalid-fixture-url"};
 const key=randomBytes(16).toString("base64"),accept=createHash("sha1").update(key+"258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest("base64");
 return new Promise(resolve=>{
  let done=false,request;
  const finish=value=>{if(done)return;done=true;clearTimeout(timer);resolve({route:target.route,...value});};
  const timer=setTimeout(()=>{request?.destroy();finish({category:"timeout"});},8000);
  try{
   request=http.request({hostname:"127.0.0.1",port:target.port,path:target.path,method:"GET",agent:false,headers:{
    Origin:origin,Cookie:"phara_session="+cookie,Connection:"Upgrade",Upgrade:"websocket","Sec-WebSocket-Key":key,"Sec-WebSocket-Version":"13","Sec-WebSocket-Extensions":"permessage-deflate; client_max_window_bits"
   }});
   request.on("upgrade",(response,socket)=>{
    const accepted=response.statusCode===101&&response.headers["sec-websocket-accept"]===accept&&String(response.headers.upgrade||"").toLowerCase()==="websocket"&&String(response.headers.connection||"").split(",").some(s=>s.trim().toLowerCase()==="upgrade");
    // No application frame is sent/retained; release this independent probe.
    socket.destroy();finish({category:accepted?"upgrade-accepted":"upgrade-invalid",status:httpStatus(response.statusCode)});
   });
   request.on("response",response=>{const status=httpStatus(response.statusCode);response.destroy();finish({category:"http-response",status});});
   request.on("error",error=>finish({category:errors.has(error?.code)?error.code:"network-other"}));
   request.end();
  }catch{finish({category:"network-other"});}
 });
}
