/** Fixed first page/filter only. The Android owner chooses the active server,
 * account, profile and authorized API route; renderer supplies no private data. */
import type {AndroidHistoryPort} from "./android-history-cache.js";
export function androidDiscussionPagePort():AndroidHistoryPort|undefined{return (window as Window&{pharaMessengerDiscussionAndroid?:AndroidHistoryPort}).pharaMessengerDiscussionAndroid;}
export function readAndroidDiscussionPage(port:AndroidHistoryPort,unreadOnly:boolean,signal?:AbortSignal,timeout=5000):Promise<unknown>{
 if(typeof unreadOnly!=="boolean"||signal?.aborted||port.onmessage)return Promise.resolve(undefined);
 const id=crypto.randomUUID();return new Promise(resolve=>{
  let done=false,timer:ReturnType<typeof setTimeout>;const complete=(value?:unknown)=>{if(done)return;done=true;clearTimeout(timer);signal?.removeEventListener("abort",abort);if(port.onmessage===message)port.onmessage=null;resolve(value);};const abort=()=>complete();
  const message=(event:{data:unknown})=>{try{if(typeof event.data!=="string"||event.data.length>2*1024*1024)return;const r=JSON.parse(event.data);if(!r||r.id!==id)return;if(r.action!=="messengerDiscussionResult"||r.unreadOnly!==unreadOnly||!["live-200","live-304"].includes(r.source)||typeof r.serverScope!=="string"||!Number.isSafeInteger(r.accountId)||r.accountId<=0||!r.page||typeof r.page!=="object")return complete();complete({page:r.page,source:r.source,accountId:r.accountId,serverScope:r.serverScope,unreadOnly});}catch{complete();}};
  timer=setTimeout(abort,timeout);signal?.addEventListener("abort",abort,{once:true});port.onmessage=message;
  try{port.postMessage(JSON.stringify({action:"read",id,unreadOnly}));}catch{complete();}
 });
}
