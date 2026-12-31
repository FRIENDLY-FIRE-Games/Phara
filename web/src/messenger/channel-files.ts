import {validAttachments,appendAttachmentList,type MessageAttachment} from "./attachment-model.js";
import {UUID,sequence} from "./message-model.js";
import {sameChannelAuthority,type Channel} from "./model.js";
import {MessengerError} from "./api.js";

export const CHANNEL_FILES_CAPABILITY="channel-files-v1",CHANNEL_FILES_MAX=256,CHANNEL_FILES_PAGE=20;
export type ChannelFile={messageId:string;messageSeq:number;position:number;threadRootId?:string;attachment:MessageAttachment};
export type FilesScope={channel:Channel;accountId:number;serverScope:string;epoch:number};
const object=(value:unknown):value is Record<string,unknown>=>!!value&&typeof value==="object"&&!Array.isArray(value);
const id=(value:unknown):value is string=>typeof value==="string"&&UUID.test(value);
export function sameFilesScope(a:FilesScope|undefined,b:FilesScope|undefined){return !!a&&!!b&&a.accountId===b.accountId&&a.serverScope===b.serverScope&&a.epoch===b.epoch&&sameChannelAuthority(a.channel,b.channel);}
export function decodeChannelFiles(raw:unknown,channel:Channel):ChannelFile[]|undefined{
 if(!object(raw)||Object.keys(raw).some(k=>!["channelId","channelVersion","files"].includes(k))||raw.channelId!==channel.id||raw.channelVersion!==channel.version||!Array.isArray(raw.files)||raw.files.length>CHANNEL_FILES_MAX)return;
 const result:ChannelFile[]=[],seen=new Set<string>(),messages=new Map<string,{seq:number;root:unknown}>();let seq=Number.MAX_SAFE_INTEGER+1,pos=0,previousMessage="";
 for(const row of raw.files){if(!object(row)||Object.keys(row).some(k=>!["messageId","messageSeq","position","threadRootId","attachment"].includes(k))||!id(row.messageId)||!sequence(row.messageSeq,1)||!sequence(row.position,1)||row.position>4||row.threadRootId!==undefined&&(!id(row.threadRootId)||row.threadRootId===row.messageId)||row.messageSeq>seq||row.messageSeq===seq&&(row.messageId!==previousMessage||row.position<=pos)||!object(row.attachment)||Object.keys(row.attachment).some(k=>!["id","filename","size","contentType","presentation"].includes(k))||!validAttachments([row.attachment]))return;
  const prior=messages.get(row.messageId);if(prior&&(prior.seq!==row.messageSeq||prior.root!==row.threadRootId))return;messages.set(row.messageId,{seq:row.messageSeq,root:row.threadRootId});const attachment=row.attachment as MessageAttachment;if(seen.has(attachment.id))return;seen.add(attachment.id);seq=row.messageSeq;pos=row.position;previousMessage=row.messageId;result.push({messageId:row.messageId,messageSeq:seq,position:pos,...(row.threadRootId?{threadRootId:row.threadRootId as string}:{}),attachment});}
 return result;
}
export function channelFilesPage(files:readonly ChannelFile[],page:number){const pages=Math.max(1,Math.ceil(files.length/CHANNEL_FILES_PAGE)),index=Math.max(0,Math.min(pages-1,Number.isSafeInteger(page)?page:0));return {index,pages,items:files.slice(index*CHANNEL_FILES_PAGE,(index+1)*CHANNEL_FILES_PAGE)};}

type Options={host:HTMLElement;count:HTMLElement;current:()=>FilesScope|undefined;request:(scope:FilesScope,signal:AbortSignal)=>Promise<unknown>;save:(file:ChannelFile,scope:FilesScope,button:HTMLButtonElement,current:()=>boolean,signal:AbortSignal)=>void;authLost:()=>void};
/** Only mounted Info/Files scope owns a short-lived complete authorized snapshot. */
export function setupChannelFiles(options:Options){
 let scope:FilesScope|undefined,mode:"info"|"files"|undefined,files:ChannelFile[]|undefined,request:AbortController|undefined,life=new AbortController(),timer=0,page=0,error=false,loading=false,generation=0,painted="";
 const current=()=>sameFilesScope(scope,options.current())&&document.visibilityState==="visible";
 const button=(label:string,action:()=>void)=>{const b=document.createElement("button");b.type="button";b.className="button-quiet";b.textContent=label;b.addEventListener("click",action);return b;};
 function paint(){const live=current(),data=live?files:undefined,count=options.count;count.hidden=data===undefined;count.textContent=data===undefined?"":String(data.length);const stamp=JSON.stringify([mode,live,generation,data!==undefined,page,loading,error]);if(stamp===painted)return;painted=stamp;options.host.replaceChildren();if(mode!=="files"||!live)return;
  if(!data){const status=document.createElement("p");status.className="muted";status.setAttribute("role","status");status.textContent=loading?"Загрузка файлов…":"Не удалось загрузить файлы.";options.host.append(status);if(!loading)options.host.append(button("Повторить",()=>void load()));return;}
  if(!data.length){const status=document.createElement("p");status.className="muted";status.setAttribute("role","status");status.textContent="Нет доступных файлов.";options.host.append(status);return;}
  const view=channelFilesPage(data,page);page=view.index;const bound=scope!,g=generation;for(const item of view.items)appendAttachmentList(options.host,[item.attachment],(_,anchor)=>{const valid=()=>current()&&generation===g&&files===data&&mode==="files"&&anchor.isConnected;if(valid())options.save(item,bound,anchor,valid,life.signal);});
  if(view.pages>1){const nav=document.createElement("div");nav.className="messenger-files-page";const previous=button("Назад",()=>{if(current()&&files===data){life.abort();life=new AbortController();page--;paint();}}),next=button("Далее",()=>{if(current()&&files===data){life.abort();life=new AbortController();page++;paint();}}),label=document.createElement("span");label.textContent=`${view.index+1} / ${view.pages}`;label.setAttribute("aria-live","polite");previous.disabled=view.index===0;next.disabled=view.index+1===view.pages;nav.append(previous,label,next);options.host.append(nav);}
 }
 function invalidateData(){generation++;request?.abort();request=undefined;life.abort();life=new AbortController();window.clearTimeout(timer);timer=0;files=undefined;page=0;loading=false;error=false;}
 function clear(){invalidateData();scope=undefined;mode=undefined;paint();}
 async function load(){if(!current()||request||!scope)return;invalidateData();const bound=scope,g=generation,controller=new AbortController();request=controller;loading=true;paint();try{const raw=await options.request(bound,controller.signal);if(g!==generation||controller.signal.aborted||!current())return;const next=decodeChannelFiles(raw,bound.channel);if(!next)throw Error("invalid-channel-files");files=next;timer=window.setTimeout(()=>invalidate(),30_000);}catch(e){if(g===generation&&!controller.signal.aborted&&current()){error=true;if(e instanceof MessengerError&&e.status===401){clear();options.authLost();return;}}}finally{if(g===generation){request=undefined;loading=false;paint();}}}
 function invalidate(){invalidateData();if(current()){loading=true;timer=window.setTimeout(()=>{timer=0;void load();},600);}paint();}
 function sync(next:FilesScope|undefined,nextMode:"info"|"files"|undefined){if(!next||!nextMode){clear();return;}const changed=!sameFilesScope(scope,next);if(changed){invalidateData();scope=next;}if(mode==="files"&&nextMode!=="files"){life.abort();life=new AbortController();}mode=nextMode;if(document.visibilityState!=="visible"){invalidateData();paint();return;}if(changed||!files&&!request&&!timer&&!error)void load();else paint();}
 function visibility(){if(!current()){invalidateData();paint();}else if(!files&&!request)void load();}
 function offline(){invalidateData();error=true;paint();}
 function online(){if(current())void load();}
 return {sync,clear,invalidate,visibility,offline,online};
}
