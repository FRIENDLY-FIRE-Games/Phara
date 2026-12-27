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
