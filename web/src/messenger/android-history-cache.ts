/** Only fixed selected-channel read and correlation ID, no path or data arguments. */
export type AndroidHistoryPort={postMessage(message:string):void;onmessage:((event:{data:unknown})=>void)|null};
export function androidHistoryPort():AndroidHistoryPort|undefined{return (window as Window&{pharaMessengerHistoryAndroid?:AndroidHistoryPort}).pharaMessengerHistoryAndroid;}
export async function readAndroidHistory(port:AndroidHistoryPort,signal?:AbortSignal,timeout=5000):Promise<unknown>{
 if(signal?.aborted||port.onmessage)return undefined;
 const id=crypto.randomUUID();
 return new Promise(resolve=>{
  let finished=false,timer:ReturnType<typeof setTimeout>;
  const complete=(result?:unknown)=>{if(finished)return;finished=true;clearTimeout(timer);signal?.removeEventListener("abort",abort);if(port.onmessage===message)port.onmessage=null;resolve(result);};
  const abort=()=>complete();
  const message=(event:{data:unknown})=>{try{
   if(typeof event.data!=="string"||event.data.length>2*1024*1024)return;
   const r=JSON.parse(event.data);if(!r||r.id!==id)return;
   if(r.action!=="messengerHistoryResult"||!r.page||typeof r.page!=="object"||!["snapshot","replay"].includes(r.source)||
      typeof r.serverScope!=="string"||typeof r.channelId!=="string"||!Number.isSafeInteger(r.accountId)||r.accountId<=0)return complete();
   complete({source:r.source,page:r.page,accountId:r.accountId,serverScope:r.serverScope,channelId:r.channelId});
  }catch{complete();}};
  timer=setTimeout(abort,timeout);signal?.addEventListener("abort",abort,{once:true});port.onmessage=message;
  try{port.postMessage(JSON.stringify({action:"read",id}));}catch{complete();}
 });
}
