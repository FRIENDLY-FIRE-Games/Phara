/** Only fixed selected-channel read and correlation ID, no path or data arguments. */
export type AndroidHistoryPort={postMessage(message:string):void;onmessage:((event:{data:unknown})=>void)|null};
export function androidHistoryPort():AndroidHistoryPort|undefined{return (window as Window&{pharaMessengerHistoryAndroid?:AndroidHistoryPort}).pharaMessengerHistoryAndroid;}
export function readAndroidHistory(port:AndroidHistoryPort,signal?:AbortSignal,timeout=5000):Promise<unknown>{return read(port,undefined,signal,timeout);}
export function readAndroidOlderHistory(port:AndroidHistoryPort,before:number,signal?:AbortSignal,timeout=5000):Promise<unknown>{if(!Number.isSafeInteger(before)||before<=0)return Promise.resolve(undefined);return read(port,before,signal,timeout);}
async function read(port:AndroidHistoryPort,before:number|undefined,signal?:AbortSignal,timeout=5000):Promise<unknown>{
 if(signal?.aborted||port.onmessage)return undefined;
 const id=crypto.randomUUID();
 return new Promise(resolve=>{
  let finished=false,timer:ReturnType<typeof setTimeout>;
  const complete=(result?:unknown)=>{if(finished)return;finished=true;clearTimeout(timer);signal?.removeEventListener("abort",abort);if(port.onmessage===message)port.onmessage=null;resolve(result);};
  const abort=()=>complete();
  const message=(event:{data:unknown})=>{try{
   if(typeof event.data!=="string"||event.data.length>2*1024*1024)return;
   const r=JSON.parse(event.data);if(!r||r.id!==id)return;
   if(r.action!=="messengerHistoryResult"||!r.page||typeof r.page!=="object"||!(before===undefined?["snapshot","replay"]:["older-200","older-304"]).includes(r.source)||
      typeof r.serverScope!=="string"||typeof r.channelId!=="string"||!Number.isSafeInteger(r.accountId)||r.accountId<=0)return complete();
   if(before===undefined){if(r.before!==undefined&&r.before!==0)return complete();complete({source:r.source,page:r.page,accountId:r.accountId,serverScope:r.serverScope,channelId:r.channelId});}else{if(r.before!==before)return complete();complete({source:r.source,page:r.page,accountId:r.accountId,serverScope:r.serverScope,channelId:r.channelId,before});}
  }catch{complete();}};
  timer=setTimeout(abort,timeout);signal?.addEventListener("abort",abort,{once:true});port.onmessage=message;
  try{port.postMessage(JSON.stringify(before===undefined?{action:"read",id}:{action:"readOlder",id,before}));}catch{complete();}
 });
}
