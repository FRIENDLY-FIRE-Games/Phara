/** Explicit foreground Workspace-only optional alert composition.
 * Trust comes only from the actual current authenticated session's distinct
 * capability, not socket envelopes or profile/call/presence guesses.
 * Missing/changed capability, account/session/scope, lifecycle or crypto
 * support destroys the old host and receiver. Inert ordinary default. */
import type {OwnPresenceIdentity} from "./own-presence-menu-review.js";
import {mountWorkspaceAlertLifecycleReview} from "./workspace-alert-lifecycle-review.js";
type Presence={currentHandle:(identity:OwnPresenceIdentity)=>string|undefined;subscribeLeaseConfirmation:(listener:()=>void)=>()=>void};
type Capability={version:1;accountId:number;scope:string;incarnation:string;deliveryEpoch:string;publicKey:string};
const uuid=(x:unknown):x is string=>typeof x==="string"&&/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(x)&&x!=="00000000-0000-0000-0000-000000000000";
const obj=(x:unknown):x is Record<string,unknown>=>!!x&&typeof x==="object"&&!Array.isArray(x);
const same=(a:OwnPresenceIdentity|undefined,b:OwnPresenceIdentity|undefined)=>!!a&&!!b&&a.accountId===b.accountId&&a.serverScope===b.serverScope&&a.epoch===b.epoch;
function keyBytes(raw:unknown):Uint8Array<ArrayBuffer>|undefined{
 if(typeof raw!=="string"||!/^[A-Za-z0-9+/]{43}=$/.test(raw))return;
 try{const b=atob(raw);if(b.length!==32||btoa(b)!==raw||!Array.from(b).some(x=>x.charCodeAt(0)!==0))return;return Uint8Array.from(b,x=>x.charCodeAt(0));}catch{return;}
}
export function parseWorkspaceAlertCapability(raw:unknown,identity:OwnPresenceIdentity|undefined):Capability|undefined{
 if(!identity||!uuid(identity.serverScope)||!Number.isSafeInteger(identity.accountId)||identity.accountId<=0||!Number.isSafeInteger(identity.epoch)||identity.epoch<0||!obj(raw)||Object.keys(raw).length!==6||!["version","accountId","scope","incarnation","deliveryEpoch","publicKey"].every(k=>Object.hasOwn(raw,k))||
 raw.version!==1||raw.accountId!==identity.accountId||raw.scope!==identity.serverScope||!uuid(raw.incarnation)||!uuid(raw.deliveryEpoch)||raw.incarnation===raw.deliveryEpoch||!keyBytes(raw.publicKey))return;
 return {version:1,accountId:identity.accountId,scope:identity.serverScope,incarnation:raw.incarnation,deliveryEpoch:raw.deliveryEpoch,publicKey:raw.publicKey as string};
}
const sameCap=(a:Capability|undefined,b:Capability|undefined)=>!!a&&!!b&&a.accountId===b.accountId&&a.scope===b.scope&&a.incarnation===b.incarnation&&a.deliveryEpoch===b.deliveryEpoch&&a.publicKey===b.publicKey;
export function createWorkspaceAlertChrome(parent:HTMLElement,presence:Presence,identity:()=>OwnPresenceIdentity|undefined){
 let selected:OwnPresenceIdentity|undefined,capability:Capability|undefined,generation=0,host:HTMLElement|undefined,life:ReturnType<typeof mountWorkspaceAlertLifecycleReview>|undefined,stop:AbortController|undefined;
 function clear(){generation++;selected=undefined;capability=undefined;stop?.abort();stop=undefined;life?.dispose();life=undefined;host?.remove();host=undefined;}
 async function sync(raw:unknown){
  const current=identity(),next=parseWorkspaceAlertCapability(raw,current);
  if(!next||!current||!parent.isConnected){clear();return false;}
  if(same(selected,current)&&sameCap(capability,next))return true;
  clear();selected={...current};capability=next;const g=generation;
  try{
   const key=await crypto.subtle.importKey("raw",keyBytes(next.publicKey)!,"Ed25519",false,["verify"]);
   if(g!==generation||!same(current,identity())||!sameCap(capability,next)||!parent.isConnected){if(g===generation)clear();return false;}
   const el=document.createElement("div");el.className="workspace-optional-alerts";parent.append(el);host=el;
   const controller=new AbortController();stop=controller;
   life=mountWorkspaceAlertLifecycleReview({host:el,presence,identity:()=>same(selected,identity())?selected:undefined,trustedConfig:()=>g===generation&&sameCap(capability,next)?{scope:next.scope,key,incarnation:next.incarnation,deliveryEpoch:next.deliveryEpoch}:undefined,signal:controller.signal});
   return true;
  }catch{if(g===generation)clear();return false;}
 }
 return {sync,clear};
}
