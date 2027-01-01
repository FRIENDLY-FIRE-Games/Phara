// Dormant per-app-instance owner connection bridge. Nothing imports/mounts it
// in ordinary apps. Requires verified presence feature scope and same current
// human account/session epoch. No client status/time/device fingerprint, no
// storage or background OS activity tracking. Server alone derives status.
import type {OwnPresenceIdentity,OwnPresenceStatus} from "./own-presence-menu-review.js";
const root="/api/auth/personal/presence-review/";
const handleSyntax=/^[A-Za-z0-9_-]{43}$/;
const uuid=(v:string)=>/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(v)&&v!=="00000000-0000-0000-0000-000000000000";
const validIdentity=(i:OwnPresenceIdentity|undefined):i is OwnPresenceIdentity=>!!i&&uuid(i.serverScope)&&Number.isSafeInteger(i.accountId)&&i.accountId>0&&Number.isSafeInteger(i.epoch)&&i.epoch>=0;
const same=(a:OwnPresenceIdentity|undefined,b:OwnPresenceIdentity|undefined)=>!!a&&!!b&&a.serverScope===b.serverScope&&a.accountId===b.accountId&&a.epoch===b.epoch;
const status=(v:unknown):v is OwnPresenceStatus=>v==="online"||v==="away"||v==="dnd"||v==="offline";
const object=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==="object"&&!Array.isArray(v);
const exact=(v:Record<string,unknown>,keys:string[])=>Object.keys(v).length===keys.length&&keys.every(k=>Object.hasOwn(v,k));
type Operation="connect"|"heartbeat"|"close";
type Pulse={handle:string;sequence:number;activity:boolean};
type Reply={serverScope:string;accountId:number;status:OwnPresenceStatus;handle?:string;heartbeatAfterMs?:number};
type Transport=(identity:OwnPresenceIdentity,op:Operation,body:Record<string,unknown>,signal:AbortSignal)=>Promise<unknown>;
const isHandle=(v:unknown):v is string=>typeof v==="string"&&handleSyntax.test(v);
export function parsePresenceConnectionReview(raw:unknown,identity:OwnPresenceIdentity,op:"connect"|"heartbeat"):Reply{
 const keys=op==="connect"?["serverScope","accountId","status","handle","heartbeatAfterMs"]:["serverScope","accountId","status"];
 if(!validIdentity(identity)||!object(raw)||!exact(raw,keys)||raw.serverScope!==identity.serverScope||raw.accountId!==identity.accountId||!status(raw.status)||op==="connect"&&(!isHandle(raw.handle)||raw.heartbeatAfterMs!==15000))throw Error("presence-unavailable");
 return {serverScope:identity.serverScope,accountId:identity.accountId,status:raw.status,...(op==="connect"?{handle:raw.handle as string,heartbeatAfterMs:15000}:{})};
}
export function presenceConnectionReviewTransport(request:typeof fetch=fetch):Transport{return async(identity,op,body,signal)=>{
 if(!validIdentity(identity)||!["connect","heartbeat","close"].includes(op))throw Error("presence-unavailable");const response=await request(root+op,{method:"POST",credentials:"same-origin",cache:"no-store",redirect:"error",signal:AbortSignal.any([signal,AbortSignal.timeout(2000)]),headers:{"X-Phara-Account":String(identity.accountId),"X-Phara-Presence-Scope":identity.serverScope,"Content-Type":"application/json"},body:JSON.stringify(body)});if(!response.ok)throw Error("presence-unavailable");if(op==="close"){if(response.status!==204)throw Error("presence-unavailable");return undefined;}return await response.json();
};}
type Scheduler={set(fn:()=>void,delay:number):unknown;clear(id:unknown):void};
const scheduler:Scheduler={set:(fn,delay)=>setTimeout(fn,delay),clear:id=>clearTimeout(id as ReturnType<typeof setTimeout>)};
export type PresenceConnectionReviewOptions={identity:()=>OwnPresenceIdentity|undefined;transport:Transport;confirmed:(status:OwnPresenceStatus|undefined)=>void;leaseConfirmed?:()=>void;clock?:Scheduler};
export function createPresenceConnectionReview(options:PresenceConnectionReviewOptions){
 const clock=options.clock??scheduler;let owner:OwnPresenceIdentity|undefined,handle:string|undefined,sequence=0,pendingActivity=false,request:AbortController|undefined,timer:unknown,generation=0,last:OwnPresenceStatus|undefined;
 const report=(v:OwnPresenceStatus|undefined)=>{if(v!==last){last=v;options.confirmed(v);}};
 const notifyLease=()=>{try{options.leaseConfirmed?.();}catch{/* optional review observer cannot reset ordinary presence */}};
 const clearTimer=()=>{if(timer!==undefined){clock.clear(timer);timer=undefined;}};
 function reset(){generation++;request?.abort();request=undefined;clearTimer();owner=undefined;handle=undefined;sequence=0;pendingActivity=false;report(undefined);notifyLease();}
 // Close only while exact same verified account/session epoch still current.
 // Account switch or lost response relies on bounded server lease expiry; never
 // send old handle with a new cookie, never report Offline as a local guess.
 async function stop(){const old=owner,token=handle;reset();if(old&&token&&same(old,options.identity())){try{await options.transport(old,"close",{handle:token},AbortSignal.timeout(2000));}catch{/* bounded server expiry, no retry */}}}
 function schedule(g:number){clearTimer();timer=clock.set(()=>{timer=undefined;void pulse(g);},15000);}
 async function pulse(g:number){
  if(g!==generation)return;if(!owner||!handle||!same(owner,options.identity())||request){reset();return;}
  const active={...owner},token=handle;if(sequence>=Number.MAX_SAFE_INTEGER){await stop();return;}const body:Pulse={handle:token,sequence:++sequence,activity:pendingActivity};pendingActivity=false;const controller=new AbortController();request=controller;
  try{const raw=await options.transport(active,"heartbeat",body,controller.signal);if(g!==generation||!same(active,options.identity())){if(g===generation)reset();return;}const reply=parsePresenceConnectionReview(raw,active,"heartbeat");report(reply.status);schedule(g);notifyLease();}
  catch{if(g===generation)reset();}finally{if(request===controller)request=undefined;}
 }
 async function start(){
  const candidate=options.identity();if(!validIdentity(candidate)){reset();return false;}const actual={...candidate};if(same(owner,actual)&&handle)return true;if(same(owner,actual)&&request)return false;
  const closing=stop(),startingGeneration=generation;await closing;if(startingGeneration!==generation)return false;const current=options.identity();if(!validIdentity(current)||!same(actual,current)){reset();return false;}owner={...current};const active={...current},g=++generation,controller=new AbortController();request=controller;
  try{const raw=await options.transport(active,"connect",{},controller.signal);if(g!==generation||!same(active,options.identity())){if(g===generation)reset();return false;}const reply=parsePresenceConnectionReview(raw,active,"connect");handle=reply.handle;report(reply.status);schedule(g);notifyLease();return true;}
  catch{if(g===generation)reset();return false;}finally{if(request===controller)request=undefined;}
 }
 // Coarse pulse only from trusted Phara UI events; no key/pointer values or
 // timestamps, and no fabricated physical-human/OS telemetry. Browser clients
 // are still untrusted; actual owner session + lease is the authority.
 function activity(event:Event){if(event.isTrusted&&(event.type==="pointerdown"||event.type==="keydown")&&!("repeat" in event&&event.repeat===true)&&owner&&same(owner,options.identity()))pendingActivity=true;}
 // Opaque handle stays in memory; only the exact currently verified owner may use it for the scoped app socket. Status is never inferred here.
 function currentHandle(candidate:OwnPresenceIdentity){return handle&&same(owner,candidate)&&same(owner,options.identity())&&last!==undefined?handle:undefined;}
 return {start,stop,activity,clear:reset,currentHandle};
}
// Future explicitly gated app composition supplies the authenticated Phara UI
// root only, not OS hooks or background browser tabs without current identity.
// Listener never reads actual key/text/pointer/coordinates. No mount at import.
export function mountPresenceConnectionReview(options:PresenceConnectionReviewOptions,root:EventTarget){
 const bridge=createPresenceConnectionReview(options),activity=(event:Event)=>bridge.activity(event);root.addEventListener("pointerdown",activity,{capture:true,passive:true});root.addEventListener("keydown",activity,{capture:true,passive:true});
 return {...bridge,async dispose(){root.removeEventListener("pointerdown",activity,true);root.removeEventListener("keydown",activity,true);await bridge.stop();}};
}
