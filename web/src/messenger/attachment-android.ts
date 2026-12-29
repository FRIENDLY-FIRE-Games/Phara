import {MAX_ATTACHMENT_BYTES,validAttachmentFilename,type MessageAttachment} from "./attachment-model.js";
export type AndroidAttachmentPort={postMessage(message:string):void;onmessage:((event:{data:unknown})=>void)|null};
const CHUNK=32*1024;
export function androidAttachmentPort():AndroidAttachmentPort|undefined {
 const host=window as Window&{pharaAttachmentAndroid?:AndroidAttachmentPort};return host.pharaAttachmentAndroid;
}
/** Caller is an explicit Save button. The native confirmation/SAF selection happens before the authenticated GET. */
export async function saveAndroidAttachment(port:AndroidAttachmentPort,file:MessageAttachment,accountId:number,load:()=>Promise<Blob>,signal:AbortSignal):Promise<boolean>{
 if(!Number.isSafeInteger(accountId)||accountId<=0||!validAttachmentFilename(file.filename)||!Number.isSafeInteger(file.size)||file.size<1||file.size>MAX_ATTACHMENT_BYTES||signal.aborted||port.onmessage)return false;
 const id=crypto.randomUUID();let waiting:((value:boolean)=>void)|undefined,expected="",offset=0,ended=false;
 const send=(action:string,data:Record<string,unknown>={})=>port.postMessage(JSON.stringify({action,id,...data}));
 const resolve=(result:boolean)=>{const handler=waiting;waiting=undefined;handler?.(result);};
 const abort=()=>{ended=true;resolve(false);try{send("cancel");}catch{}};
 const timer=window.setTimeout(abort,180000);signal.addEventListener("abort",abort,{once:true});
 const onmessage=(event:{data:unknown})=>{try{if(typeof event.data!=="string"||event.data.length>256)return;const value=JSON.parse(event.data);if(value.id!==id)return;if(["cancelled","rejected"].includes(value.action)){ended=true;resolve(false);return;}if(value.action!==expected||value.offset!==offset){abort();return;}resolve(true);}catch{abort();}};port.onmessage=onmessage;
 const exchange=(action:string,response:string,nextOffset:number,data:Record<string,unknown>={})=>new Promise<boolean>(done=>{if(ended||signal.aborted){done(false);return;}waiting=done;expected=response;offset=nextOffset;try{send(action,data);}catch{abort();}});
 try{
  if(!await exchange("begin","ready",0,{filename:file.filename,size:file.size,accountId}))return false;
  if(ended||signal.aborted)return false;const blob=await load();if(ended||signal.aborted||blob.size!==file.size||blob.type!=="application/octet-stream")return false;
  for(let start=0;start<blob.size;start+=CHUNK){const bytes=new Uint8Array(await blob.slice(start,start+CHUNK).arrayBuffer());let data="";try{for(const byte of bytes)data+=String.fromCharCode(byte);data=btoa(data);}finally{bytes.fill(0);}if(!await exchange("chunk","ack",Math.min(start+CHUNK,blob.size),{offset:start,data}))return false;}
  return await exchange("finish","saved",blob.size);
 }finally{window.clearTimeout(timer);signal.removeEventListener("abort",abort);if(!ended)try{send("cancel");}catch{}if(port.onmessage===onmessage)port.onmessage=null;waiting=undefined;ended=true;}
}
