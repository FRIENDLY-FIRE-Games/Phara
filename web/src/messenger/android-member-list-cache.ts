/** Only fixed joined-list read, no renderer account/paths or query filters. */
import type {AndroidHistoryPort} from "./android-history-cache.js";
export function androidMemberListPort():AndroidHistoryPort|undefined{return (window as Window&{pharaMessengerMemberListAndroid?:AndroidHistoryPort}).pharaMessengerMemberListAndroid;}
export async function readAndroidMemberList(port:AndroidHistoryPort,signal?:AbortSignal,timeout=5000):Promise<unknown>{
 if(signal?.aborted||port.onmessage)return undefined;
 const id=crypto.randomUUID();
 return new Promise(resolve=>{
  let finished=false,timer:ReturnType<typeof setTimeout>;
  const complete=(result?:unknown)=>{if(finished)return;finished=true;clearTimeout(timer);signal?.removeEventListener("abort",abort);if(port.onmessage===message)port.onmessage=null;resolve(result);};
  const abort=()=>complete();
  const message=(event:{data:unknown})=>{try{
   if(typeof event.data!=="string"||event.data.length>2*1024*1024)return;
   const r=JSON.parse(event.data);if(!r||r.id!==id)return;
   if(r.action!=="messengerMemberListResult"||!Array.isArray(r.channels)||!["live-200","live-304"].includes(r.source)||
      typeof r.serverScope!=="string"||!Number.isSafeInteger(r.accountId)||r.accountId<=0)return complete();
   complete({source:r.source,channels:r.channels,accountId:r.accountId,serverScope:r.serverScope});
  }catch{complete();}};
  timer=setTimeout(abort,timeout);signal?.addEventListener("abort",abort,{once:true});port.onmessage=message;
  try{port.postMessage(JSON.stringify({action:"read",id}));}catch{complete();}
 });
}
