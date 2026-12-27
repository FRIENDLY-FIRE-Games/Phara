import type {View} from "./workspace-view.js";
// A directory selection is not a content grant. A manager with no member
// role must open settings, even if a stale menu requested a content view.
export function spaceSelectionView(requested:View,role:unknown,canManage:boolean):View|undefined{
 if(role==="reader"||role==="editor")return requested;
 if(role===""&&canManage===true)return "settings";
 return undefined;
}
// Single-flight session authority checks, with one trailing check when an
// event arrived while the old request was in flight. Scope cancellation
// discards both the request and its queued event.
export function sessionRevalidationQueue(){
 let current:AbortController|undefined,pending=false;
 return {
  begin(){if(current){pending=true;return;}current=new AbortController();return current;},
  pending(controller:AbortController){return current===controller&&pending;},
  finish(controller:AbortController){if(current!==controller)return false;current=undefined;const repeat=pending;pending=false;return repeat;},
  cancel(){current?.abort();current=undefined;pending=false;},
 };
}
// A private request with a previous account binding can be denied despite a
// valid new cookie. Only an authoritative, different account permits re-entry.
export function changedVerifiedAccount(previous:unknown,session:unknown):boolean{
 const value=session as {accountId?:unknown;admin?:unknown}|null;
 return typeof previous==="number"&&Number.isSafeInteger(previous)&&previous>0&&typeof value?.accountId==="number"&&Number.isSafeInteger(value.accountId)&&value.accountId>0&&value.accountId!==previous&&typeof value.admin==="boolean";
}
// Live, in-memory authority only. Nothing here persists private data.
export type WorkspaceAuthority = {accountId:number;origin:string;space:string;epoch:number;request:number};
export const sameWorkspaceAuthority = (a:WorkspaceAuthority,b:WorkspaceAuthority) => a.accountId===b.accountId&&a.origin===b.origin&&a.space===b.space&&a.epoch===b.epoch&&a.request===b.request;
export const accessFailure = (error:unknown) => {const status=(error as {status?:unknown}|null)?.status;return status===401||status===403||status===404?status:undefined;};
export function workspaceRefreshFence(){
 let current:AbortController|undefined;
 return {
  cancel(){current?.abort();current=undefined;},
  begin(authority:WorkspaceAuthority,active:()=>WorkspaceAuthority|undefined){current?.abort();const controller=new AbortController();current=controller;return {signal:controller.signal,valid:()=>{const now=active();return current===controller&&!controller.signal.aborted&&!!now&&sameWorkspaceAuthority(authority,now);},finish(){if(current===controller)current=undefined;}};},
 };
}
// Authoritative detail is applied/revoked before optional list/content waits.
// A stale response that ignored abort is never allowed to publish data.
export async function refreshAuthorizedWorkspace<T>(o:{valid:()=>boolean;signal:AbortSignal;detail:(signal:AbortSignal)=>Promise<T>;apply:(detail:T)=>boolean;secondary:(signal:AbortSignal,valid:()=>boolean)=>Promise<void>;revoke:(status:401|403|404)=>void;failure:(error:unknown)=>void}){
 try{
  const detail=await o.detail(o.signal);if(!o.valid()||o.signal.aborted)return;
  if(!o.apply(detail)||!o.valid()||o.signal.aborted)return;
  await o.secondary(o.signal,o.valid);
 }catch(error){if(!o.valid()||o.signal.aborted)return;const status=accessFailure(error);if(status)o.revoke(status);else o.failure(error);}
}
