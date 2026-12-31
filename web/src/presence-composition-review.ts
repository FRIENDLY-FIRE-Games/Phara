// Dormant #211 composition boundary. No ordinary imports or registration.
import type {OwnPresenceIdentity,OwnPresenceStatus,OwnPresenceLabel} from "./own-presence-menu-review.js";
const obj=(x:unknown):x is Record<string,unknown>=>!!x&&typeof x==="object"&&!Array.isArray(x);
const exact=(x:Record<string,unknown>,keys:string[])=>Object.keys(x).length===keys.length&&keys.every(k=>Object.hasOwn(x,k));
const uuid=(x:unknown):x is string=>typeof x==="string"&&/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(x)&&x!=="00000000-0000-0000-0000-000000000000";
const positive=(x:unknown):x is number=>typeof x==="number"&&Number.isSafeInteger(x)&&x>0;
const status=(x:unknown):x is OwnPresenceStatus=>x==="online"||x==="away"||x==="dnd"||x==="offline";
export type PresenceReviewCapabilities={scope:string;self:true;direct:boolean;members?:true};
// Only the explicitly current, authenticated session response supplies this
// distinct capability; never derive it from profile-details or socket count.
export function parsePresenceReviewCapabilities(raw:unknown,expectedScope?:string):PresenceReviewCapabilities|undefined{
 if(!obj(raw)||!(exact(raw,["version","scope","self","direct"])||exact(raw,["version","scope","self","direct","members"])&&raw.members===true)||raw.version!==1||!uuid(raw.scope)||expectedScope!==undefined&&raw.scope!==expectedScope||raw.self!==true||typeof raw.direct!=="boolean")return;
 return {scope:raw.scope,self:true,direct:raw.direct,...(raw.members===true?{members:true as const}:{})};
}
// Only a confirmed offline selected DM can supply this timestamp. Use local
// calendar days and clock, never infer last seen from current browser time.
export function formatDirectPresenceLastSeen(value:string,now=new Date()):string|undefined{
 const t=new Date(value);if(!Number.isFinite(t.getTime())||!Number.isFinite(now.getTime())||t.getTime()>now.getTime())return;
 const day=(d:Date)=>`${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`,yesterday=new Date(now.getFullYear(),now.getMonth(),now.getDate()-1);
 const when=day(t)===day(now)?"сегодня":day(t)===day(yesterday)?"вчера":new Intl.DateTimeFormat("ru-RU",{year:"numeric",month:"2-digit",day:"2-digit"}).format(t);
 const time=new Intl.DateTimeFormat("ru-RU",{hour:"2-digit",minute:"2-digit",hourCycle:"h23"}).format(t);
 return `Был(а) в сети ${when} в ${time}`;
}
export type DirectPresenceSelection=OwnPresenceIdentity&{channel:string;peer:number};
export type DirectPresenceReviewSnapshot={status:OwnPresenceStatus;label?:OwnPresenceLabel;lastConfirmedOnline?:string};
type Transport=(selection:DirectPresenceSelection,signal:AbortSignal)=>Promise<unknown>;
const valid=(s:DirectPresenceSelection|undefined):s is DirectPresenceSelection=>!!s&&uuid(s.serverScope)&&positive(s.accountId)&&Number.isSafeInteger(s.epoch)&&s.epoch>=0&&uuid(s.channel)&&positive(s.peer)&&s.peer!==s.accountId;
const same=(a:DirectPresenceSelection|undefined,b:DirectPresenceSelection|undefined)=>valid(a)&&valid(b)&&a.serverScope===b.serverScope&&a.accountId===b.accountId&&a.epoch===b.epoch&&a.channel===b.channel&&a.peer===b.peer;
export function parseDirectPresenceReview(raw:unknown,selection:DirectPresenceSelection):DirectPresenceReviewSnapshot{
 if(!valid(selection)||!obj(raw)||!exact(raw,["serverScope","viewer","channel","peer","projection"])||raw.serverScope!==selection.serverScope||raw.viewer!==selection.accountId||raw.channel!==selection.channel||raw.peer!==selection.peer||!obj(raw.projection))throw Error("presence-unavailable");
 const p=raw.projection;if(Object.keys(p).some(k=>!["status","label","lastConfirmedOnline"].includes(k))||!status(p.status))throw Error("presence-unavailable");
 let label:OwnPresenceLabel|undefined,lastConfirmedOnline:string|undefined;
 if(Object.hasOwn(p,"label")){const l=p.label;if(!obj(l)||!exact(l,["id","name","emoji"])||!uuid(l.id)||typeof l.name!=="string"||l.name.trim()!==l.name||[...l.name].length<1||[...l.name].length>40||/[\p{Cc}\p{Cf}<>]/u.test(l.name)||typeof l.emoji!=="string"||!l.emoji||new TextEncoder().encode(l.emoji).length>128)throw Error("presence-unavailable");label={id:l.id,name:l.name,emoji:l.emoji};}
 if(Object.hasOwn(p,"lastConfirmedOnline")){const t=p.lastConfirmedOnline;if(p.status!=="offline"||typeof t!=="string"||!/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d{1,9})?(?:Z|[+-]\d\d:\d\d)$/.test(t)||!Number.isFinite(Date.parse(t)))throw Error("presence-unavailable");lastConfirmedOnline=t;}
 return {status:p.status,...(label?{label}:{}),...(lastConfirmedOnline?{lastConfirmedOnline}:{})};
}
// Only selected, currently authorized DM peer, no Person DTO enrichment,
// global list, persisted cache or browser-supplied target authority. Future
// Messenger endpoint derives peer from channel ACL (client peer only binds
// response). Clear immediately on selection/capability/session/member invalidation.
// Transport absent => no projection. UI observation expires conservatively;
// cannot prove distributed ACL atomicity after last server authorization.
const directLifetimeMs=2000;
type DirectPresenceClock={now:()=>number;set:(fn:()=>void,delay:number)=>unknown;clear:(id:unknown)=>void};
const directClock:DirectPresenceClock={now:()=>performance.now(),set:(fn,delay)=>setTimeout(fn,delay),clear:id=>clearTimeout(id as ReturnType<typeof setTimeout>)};
export function createDirectPresenceReviewModel(current:()=>DirectPresenceSelection|undefined,transport:Transport|undefined,publish:(v:DirectPresenceReviewSnapshot|undefined)=>void,clock:DirectPresenceClock=directClock){
 let generation=0,request:AbortController|undefined,timer:unknown,observed:DirectPresenceReviewSnapshot|undefined,selected:DirectPresenceSelection|undefined,deadline=0;
 function clear(){generation++;request?.abort();request=undefined;if(timer!==undefined)clock.clear(timer);timer=undefined;observed=undefined;selected=undefined;deadline=0;publish(undefined);}
 // Browser background throttling must not let a delayed timer repaint an old observation.
 function snapshot(){if(observed&&(!same(selected,current())||clock.now()>=deadline)){clear();return undefined;}return observed;}
 async function refresh(){clear();const s=current();if(!valid(s)||!transport)return false;selected={...s};const exactSelection=selected,g=generation,controller=new AbortController();request=controller;deadline=clock.now()+directLifetimeMs;timer=clock.set(()=>{if(g===generation)clear();},directLifetimeMs);try{const raw=await transport(exactSelection,controller.signal);if(g!==generation||!same(exactSelection,current())||clock.now()>=deadline){if(g===generation)clear();return false;}observed=parseDirectPresenceReview(raw,exactSelection);publish(observed);return true;}catch{if(g===generation)clear();return false;}finally{if(request===controller)request=undefined;}}
 return {refresh,clear,dispose:clear,snapshot,busy:()=>request!==undefined};
}
// Selected-view event budget only: no poll, queue or retry. Stricter than the
// authoritative 20/min owner budget, across all account/channel switches in
// this page; independent tabs still rely on the durable owner enforcement.
export function createSelectedDirectPresenceRefresh(current:()=>DirectPresenceSelection|undefined,transport:Transport,publish:(v:DirectPresenceReviewSnapshot|undefined)=>void,clock:DirectPresenceClock=directClock){
 const model=createDirectPresenceReviewModel(current,transport,publish,clock),starts:number[]=[];
 function refresh(invalidate=false):Promise<boolean>{
  if(invalidate)model.clear();
  if(!valid(current())){model.clear();return Promise.resolve(false);}
  if(model.busy()||model.snapshot())return Promise.resolve(false);
  const now=clock.now();
  while(starts.length&&starts[0]<=now-60_000)starts.shift();
  if(starts.length>=16||starts.length&&now-starts[starts.length-1]<3500)return Promise.resolve(false);
  starts.push(now);
  return model.refresh();
 }
 // Caller must be a current authenticated selected-channel authority event,
 // never a global presence/socket count. Status/peer/target not accepted here.
 // Clear immediately even when budget refuses a new request.
 function invalidateChannel(channel:string){const s=current();if(!valid(s)||s.channel!==channel)return Promise.resolve(false);return refresh(true);}
 return {refresh,invalidateChannel,clear:model.clear,snapshot:model.snapshot};
}
