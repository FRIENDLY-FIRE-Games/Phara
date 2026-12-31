import {UUID} from "./message-model.js";
export const CHANNEL_INFO_METADATA_CAPABILITY="channel-info-metadata-v1";
export type MetadataScope={key:string;origin:string;accountId:number;serverScope:string;channelId:string;channelVersion:number;epoch:number;canManage:boolean;capabilities:readonly string[]};
export type MetadataReceipt={accountId:number;serverScope:string;channelId:string;membershipProof:string;channelVersion:number;version:number;header:string;handle:string;canManage:boolean};
export type MetadataInput={membershipProof:string;channelVersion:number;version:number;header:string;handle:string};
const proof=/^[A-Za-z0-9_-]{42}[AEIMQUYcgkosw048]$/,handle=/^[a-z][a-z0-9_]{2,31}$/;
const plain=(v:string,max:number)=>Array.from(v).length<=max&&!/[\u0000-\u001f\u007f-\u009f]/.test(v);
const safe=(v:number,minimum:number)=>Number.isSafeInteger(v)&&v>=minimum;
export function validMetadataScope(s:MetadataScope|undefined):s is MetadataScope{
 if(!s||!s.capabilities.includes(CHANNEL_INFO_METADATA_CAPABILITY)||!safe(s.accountId,1)||!safe(s.channelVersion,1)||!safe(s.epoch,0)||!UUID.test(s.serverScope)||!UUID.test(s.channelId)||typeof s.canManage!=="boolean")return false;
 try{const u=new URL(s.origin);return u.origin===s.origin&&["https:","http:"].includes(u.protocol)&&!u.username&&!u.password;}catch{return false;}
}
export function sameMetadataScope(a:MetadataScope|undefined,b:MetadataScope|undefined){return validMetadataScope(a)&&validMetadataScope(b)&&a.key===b.key&&a.origin===b.origin&&a.accountId===b.accountId&&a.serverScope===b.serverScope&&a.channelId===b.channelId&&a.channelVersion===b.channelVersion&&a.epoch===b.epoch&&a.canManage===b.canManage;}
export function decodeMetadata(scope:MetadataScope,raw:unknown):MetadataReceipt|undefined{
 if(!validMetadataScope(scope)||!raw||typeof raw!=="object"||Array.isArray(raw))return;
 const r=raw as Record<string,unknown>;if(Object.keys(r).length!==9||r.accountId!==scope.accountId||r.serverScope!==scope.serverScope||r.channelId!==scope.channelId||r.channelVersion!==scope.channelVersion||r.canManage!==scope.canManage||typeof r.membershipProof!=="string"||!proof.test(r.membershipProof)||typeof r.version!=="number"||!safe(r.version,0)||typeof r.header!=="string"||!plain(r.header,240)||typeof r.handle!=="string"||(r.handle!==""&&!handle.test(r.handle))||(r.version===0&&(r.header!==""||r.handle!=="")))return;
 return r as MetadataReceipt;
}
export function metadataInput(scope:MetadataScope,current:MetadataReceipt,header:string,alias:string):MetadataInput|undefined{
 if(!scope.canManage||!decodeMetadata(scope,current))return;header=header.trim();alias=alias.trim();if(alias!==""){alias=alias.replace(/^@/,"");if(!/^[A-Za-z][A-Za-z0-9_]{2,31}$/.test(alias))return;alias=alias.toLowerCase();}if(!plain(header,240))return;
 return {version:current.version,channelVersion:current.channelVersion,membershipProof:current.membershipProof,header,handle:alias};
}
export function metadataAck(scope:MetadataScope,before:MetadataReceipt,input:MetadataInput,raw:unknown){const next=decodeMetadata(scope,raw),changed=input.header!==before.header||input.handle!==before.handle;return next&&next.membershipProof===before.membershipProof&&next.version===before.version+(changed?1:0)&&next.header===input.header&&next.handle===input.handle?next:undefined;}

type Elements={details:HTMLElement;header:HTMLElement;handle:HTMLElement;edit:HTMLButtonElement;form:HTMLFormElement;headerInput:HTMLInputElement;handleInput:HTMLInputElement;save:HTMLButtonElement;cancel:HTMLButtonElement;status:HTMLElement};
type Request=(route:string,method:string,body:unknown,signal:AbortSignal)=>Promise<unknown>;
/** Scoped durable GET/explicit versioned PUT only. No local metadata fallback. */
export function setupChannelInfoMetadata(el:Elements,scope:()=>MetadataScope|undefined,request:Request){
 let active:MetadataScope|undefined,receipt:MetadataReceipt|undefined,controller:AbortController|undefined,attempted=false,editing=false;
 const current=(s:MetadataScope)=>sameMetadataScope(s,active)&&sameMetadataScope(s,scope());
 const status=(s:string)=>{el.status.textContent=s;el.status.hidden=!s;};
 function paint(){const s=scope(),valid=!!receipt&&sameMetadataScope(s,active)&&!!s&&!!decodeMetadata(s,receipt);el.details.hidden=!valid||(!receipt!.header&&!receipt!.handle);el.header.textContent=valid?receipt!.header:"";el.handle.textContent=valid&&receipt!.handle?`@${receipt!.handle}`:"";el.header.hidden=!el.header.textContent;el.handle.hidden=!el.handle.textContent;el.edit.hidden=!valid||!receipt!.canManage||editing;el.form.hidden=!valid||!editing;el.edit.disabled=!!controller;el.save.disabled=!!controller;el.cancel.disabled=!!controller;}
 function clear(){controller?.abort();controller=undefined;active=undefined;receipt=undefined;attempted=false;editing=false;el.headerInput.value=el.handleInput.value="";status("");paint();}
 function route(s:MetadataScope){return `/channels/${s.channelId}/info-metadata`;}
 async function load(s:MetadataScope,note=""){const ctrl=new AbortController();controller=ctrl;attempted=true;paint();try{const raw=await request(`${route(s)}?version=${s.channelVersion}`,"GET",undefined,ctrl.signal);if(controller!==ctrl||ctrl.signal.aborted||!current(s))return;receipt=decodeMetadata(s,raw);status(receipt?note:"Дополнительные сведения недоступны.");}catch{if(controller===ctrl&&!ctrl.signal.aborted&&current(s)){receipt=undefined;status("Дополнительные сведения недоступны.");}}finally{if(controller===ctrl){controller=undefined;paint();}}}
 async function sync(refresh=false){const s=scope();if(!validMetadataScope(s)){if(active||controller||receipt)clear();return;}if(!sameMetadataScope(active,s)){clear();active={...s,capabilities:[...s.capabilities]};}if((!attempted||refresh)&&!controller&&!editing)await load(s);else paint();}
 function edit(){const s=scope();if(!s||!receipt||!current(s)||!receipt.canManage||controller)return;editing=true;el.headerInput.value=receipt.header;el.handleInput.value=receipt.handle;status("");paint();el.headerInput.focus();}
 function cancel(){if(controller)return;editing=false;el.headerInput.value=el.handleInput.value="";status("");paint();if(!el.edit.hidden)el.edit.focus();}
 async function save(){const s=scope(),before=receipt;if(!s||!before||!current(s)||!editing||controller)return;const input=metadataInput(s,before,el.headerInput.value,el.handleInput.value);if(!input){status("Проверьте заголовок и идентификатор: от 3 до 32 латинских символов, цифр или подчёркиваний; первый символ — буква.");return;}const ctrl=new AbortController();controller=ctrl;status("");paint();let refresh=false;try{const raw=await request(route(s),"PUT",input,ctrl.signal);if(controller!==ctrl||ctrl.signal.aborted||!current(s))return;const ack=metadataAck(s,before,input,raw);if(ack){receipt=ack;editing=false;el.headerInput.value=el.handleInput.value="";status("Сведения сохранены.");}else refresh=true;}catch{if(controller===ctrl&&!ctrl.signal.aborted&&current(s))refresh=true;}finally{if(controller===ctrl){controller=undefined;if(refresh){receipt=undefined;editing=false;el.headerInput.value=el.handleInput.value="";paint();await load(s,"Изменение не подтверждено. Показаны актуальные сведения.");}else paint();}}}
 el.edit.addEventListener("click",edit);el.cancel.addEventListener("click",cancel);el.form.addEventListener("submit",e=>{e.preventDefault();void save();});clear();return {sync,clear,edit,cancel,save};
}
