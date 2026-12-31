// Dormant parser for the current selected participant panel only. No ordinary
// registration, global Person DTO, persisted cache, timestamp, or fake DND.
import type {OwnPresenceIdentity,OwnPresenceLabel} from "./own-presence-menu-review.js";
const obj=(x:unknown):x is Record<string,unknown>=>!!x&&typeof x==="object"&&!Array.isArray(x);
const exact=(x:Record<string,unknown>,keys:string[])=>Object.keys(x).length===keys.length&&keys.every(k=>Object.hasOwn(x,k));
const uuid=(x:unknown):x is string=>typeof x==="string"&&/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(x)&&x!=="00000000-0000-0000-0000-000000000000";
const positive=(x:unknown):x is number=>typeof x==="number"&&Number.isSafeInteger(x)&&x>0;
export type MembersPresenceSelection=OwnPresenceIdentity&{channel:string;channelVersion:number;visibleAccounts:readonly number[]};
export type MembersPresenceObservation={entries:MemberPresenceSnapshot[];expiresAtMs:number};
export type MemberPresenceSnapshot={accountId:number;status?:"online"|"away"|"offline";label?:OwnPresenceLabel};
const maxMembers=128;
function valid(s:MembersPresenceSelection|undefined):s is MembersPresenceSelection{return !!s&&uuid(s.serverScope)&&positive(s.accountId)&&Number.isSafeInteger(s.epoch)&&s.epoch>=0&&uuid(s.channel)&&positive(s.channelVersion)&&Array.isArray(s.visibleAccounts)&&s.visibleAccounts.length<=maxMembers&&s.visibleAccounts.every(positive)&&new Set(s.visibleAccounts).size===s.visibleAccounts.length;}
function same(a:MembersPresenceSelection|undefined,b:MembersPresenceSelection|undefined){return valid(a)&&valid(b)&&a.serverScope===b.serverScope&&a.accountId===b.accountId&&a.epoch===b.epoch&&a.channel===b.channel&&a.channelVersion===b.channelVersion&&a.visibleAccounts.length===b.visibleAccounts.length&&a.visibleAccounts.every((id,i)=>id===b.visibleAccounts[i]);}
export function parseMembersPresenceReview(raw:unknown,selection:MembersPresenceSelection,nowMs=Date.now()):MembersPresenceObservation{
 if(!valid(selection)||!obj(raw)||!exact(raw,["serverScope","viewer","channel","channelVersion","expiresAtMs","entries"])||raw.serverScope!==selection.serverScope||raw.viewer!==selection.accountId||raw.channel!==selection.channel||raw.channelVersion!==selection.channelVersion||!Number.isSafeInteger(nowMs)||!positive(raw.expiresAtMs)||raw.expiresAtMs<=nowMs||raw.expiresAtMs-nowMs>2000||!Array.isArray(raw.entries)||raw.entries.length>maxMembers)throw Error("presence-unavailable");
 const visible=new Set(selection.visibleAccounts),out:MemberPresenceSnapshot[]=[];let last=0;
 for(const row of raw.entries){
  if(!obj(row)||Object.keys(row).some(k=>!["accountId","status","label"].includes(k))||!positive(row.accountId)||row.accountId<=last||!visible.has(row.accountId))throw Error("presence-unavailable");last=row.accountId;
  let status:MemberPresenceSnapshot["status"],label:OwnPresenceLabel|undefined;
  if(Object.hasOwn(row,"status")){if(row.status!=="online"&&row.status!=="away"&&row.status!=="offline")throw Error("presence-unavailable");status=row.status;}
  if(Object.hasOwn(row,"label")){const l=row.label;if(!obj(l)||!exact(l,["id","name","emoji"])||!uuid(l.id)||typeof l.name!=="string"||l.name.trim()!==l.name||[...l.name].length<1||[...l.name].length>40||/[\p{Cc}\p{Cf}<>]/u.test(l.name)||typeof l.emoji!=="string"||!l.emoji||new TextEncoder().encode(l.emoji).length>128)throw Error("presence-unavailable");label={id:l.id,name:l.name,emoji:l.emoji};}
  out.push({accountId:row.accountId,...(status?{status}:{}),...(label?{label}:{})});
 }return {entries:out,expiresAtMs:raw.expiresAtMs};
}
// Deliberate selected-panel observation, not an always-on roster cache/poll.
// A future current-member panel supplies the actual verified capability and
// selection; changing account/channel/version/roster aborts the old result.
type Clock={now:()=>number;wall?:()=>number;set:(fn:()=>void,delay:number)=>unknown;clear:(id:unknown)=>void};
const clockDefault:Clock={now:()=>performance.now(),wall:()=>Date.now(),set:(fn,delay)=>setTimeout(fn,delay),clear:id=>clearTimeout(id as ReturnType<typeof setTimeout>)};
export function createMembersPresenceReviewModel(current:()=>MembersPresenceSelection|undefined,transport:(s:MembersPresenceSelection,signal:AbortSignal)=>Promise<unknown>,publish:(rows:readonly MemberPresenceSnapshot[])=>void,clock:Clock=clockDefault){
 let generation=0,controller:AbortController|undefined,timer:unknown,selected:MembersPresenceSelection|undefined,observed:MemberPresenceSnapshot[]|undefined,deadline=0;const starts:number[]=[];
 function clear(){generation++;controller?.abort();controller=undefined;if(timer!==undefined)clock.clear(timer);timer=undefined;selected=undefined;observed=undefined;deadline=0;publish([]);}
 function snapshot(){if(observed&&(!same(selected,current())||clock.now()>=deadline)){clear();return [];}return observed??[];}
 async function refresh(){clear();const s=current();if(!valid(s))return false;const now=clock.now();while(starts.length&&starts[0]<=now-60000)starts.shift();if(starts.length>=16||starts.length&&now-starts[starts.length-1]<3500)return false;starts.push(now);selected={...s,visibleAccounts:[...s.visibleAccounts]};const exactSelection=selected,g=generation,abort=new AbortController();controller=abort;deadline=now+2000;timer=clock.set(()=>{if(g===generation)clear();},2000);try{const raw=await transport(exactSelection,abort.signal);if(g!==generation||!same(exactSelection,current())||clock.now()>=deadline){if(g===generation)clear();return false;}const wall=(clock.wall??Date.now)(),result=parseMembersPresenceReview(raw,exactSelection,wall);deadline=Math.min(deadline,clock.now()+result.expiresAtMs-wall);if(clock.now()>=deadline){clear();return false;}if(timer!==undefined)clock.clear(timer);timer=clock.set(()=>{if(g===generation)clear();},deadline-clock.now());observed=result.entries;publish(observed);return true;}catch{if(g===generation)clear();return false;}finally{if(controller===abort)controller=undefined;}}
 return {refresh,clear,snapshot};
}
