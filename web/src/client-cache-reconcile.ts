/** Pure cache-first refresh state machine; not a data cache, transport or authorization service. */
import {cacheScopeID,cacheKeyID,validateCacheScope,validateCacheKey,validateUIRestoration,encodeUIRestoration,decodeUIRestoration,matchesRestore,strictCacheObject as shape,validCacheInteger as int,validCacheUUID as uuid,type CacheKey,type CacheContext,type UIRestoration} from "./client-cache-domain.js";
export const MAX_AUTOMATIC_RETRIES=2,MAX_RETRY_DELAY=30_000;
export type RevisionFence={kind:"version"|"cursor";value:number};
export type CacheBinding=Readonly<{generation:number}>;
export type RefreshOperation=Readonly<{generation:number;signal:AbortSignal;attempt:number;requireSnapshot:boolean}>;
export type RefreshPhase="neutral"|"stale"|"refreshing"|"fresh"|"retry-wait"|"error"|"invalidated"|"locked";
// Observed evidence is never a committed history/replay cursor.
export type CacheProjection={phase:RefreshPhase;view?:UIRestoration;observedRevision?:RevisionFence;retryAt?:number;needsSnapshot:boolean};
export type CachedViewCandidate={key:CacheKey;permissionGeneration:number;view:UIRestoration;revision?:RevisionFence};
export type RefreshOutcome="applied"|"local-edit-kept"|"unchanged"|"retry"|"invalidated"|"locked"|"ignored"|"error";
type Context={key:CacheKey;id:string;permissionGeneration:number;phase:RefreshPhase;view?:UIRestoration;revision?:RevisionFence;floor?:RevisionFence;localVersion:number;retries:number;gapUsed:boolean;retryAt?:number;needsSnapshot:boolean;lastNow?:number};
type Pending={operation:RefreshOperation;controller:AbortController;localVersion:number;id:string;context:Context};
const uiKey=(key:CacheKey)=>key.subject.kind==="workspace-ui"||key.subject.kind==="messenger-ui";
function revision(value:unknown):RevisionFence|undefined{const r=shape(value,["kind","value"]);if(r&&(r.kind==="version"||r.kind==="cursor")&&int(r.value,0))return {kind:r.kind,value:r.value};}
function viewFor(key:CacheKey,value:unknown){const raw=encodeUIRestoration(value),v=raw===undefined?undefined:decodeUIRestoration(raw);if(v&&matchesRestore(key,v))return v;}
function candidate(value:unknown,key:CacheKey,permissionGeneration:number){try{
 const c=shape(value,["key","permissionGeneration","view"],["revision"]);if(!c||!int(c.permissionGeneration)||c.permissionGeneration!==permissionGeneration||cacheKeyID(c.key)!==cacheKeyID(key))return;
 const view=viewFor(key,c.view),fence=c.revision===undefined?undefined:revision(c.revision);if(!view||c.revision!==undefined&&!fence)return;return {view,revision:fence};
}catch{return;}}
function contextMatches(key:CacheKey,value:unknown){const c=shape(value,["kind","id"]);if(!c)return false;switch(c.kind){case "tab":return uuid(c.id)&&key.tabId===c.id;case "space":return int(c.id)&&"spaceId" in key.subject&&key.subject.spaceId===c.id;case "channel":return uuid(c.id)&&"channelId" in key.subject&&key.subject.channelId===c.id;default:return false;}}
/**
 * One active view/record per coordinator. The future host owns I/O, cache storage,
 * and trusted authorization, and may supply only a candidate already admitted for
 * this exact record (not a remembered route or renderer assertion). A binding token
 * is a local cancellation fence, NEVER proof of authentication or permission.
 */
export class CacheReconciliation {
 private bound?:{id:string;token:CacheBinding};private active?:Context;private pending?:Pending;private serial=0;
 private next(){return this.serial<Number.MAX_SAFE_INTEGER?++this.serial:undefined;}
 bindVerifiedScope(value:unknown):CacheBinding|undefined{
  const scope=validateCacheScope(value),id=scope&&cacheScopeID(scope);if(!scope||!id){this.unbind();return;}
  if(this.bound?.id===id)return this.bound.token;this.unbind();const generation=this.next();if(generation===undefined)return;
  const token=Object.freeze({generation});this.bound={id,token};return token;
 }
 unbind(){this.abort();this.active=undefined;this.bound=undefined;}
 private current(token:CacheBinding){return this.bound?.token===token;}
 private abort(){const old=this.pending;this.pending=undefined;old?.controller.abort();}
 /** Candidate is caller-authorized metadata only; no candidate -> neutral shell. */
 open(token:CacheBinding,keyValue:unknown,permissionGeneration:unknown,cached?:unknown):boolean{
  if(!this.current(token))return false;const key=validateCacheKey(keyValue),id=key&&cacheKeyID(key);
  const prior=this.active;this.abort();this.active=undefined;if(!key||!id||cacheScopeID(key.scope)!==this.bound!.id||!int(permissionGeneration)||prior?.id===id&&permissionGeneration<prior.permissionGeneration)return false;
  const same=prior?.id===id&&prior.permissionGeneration===permissionGeneration?prior:undefined;let c=uiKey(key)?candidate(cached,key,permissionGeneration):undefined;
  if(same&&(same.phase==="invalidated"||same.phase==="locked"||same.floor&&(!c?.revision||c.revision.kind!==same.floor.kind||c.revision.value<same.floor.value)))c=undefined;
  this.active={key,id,permissionGeneration,phase:c?"stale":"neutral",view:c?.view,revision:c?.revision,floor:c?.revision??same?.floor,localVersion:0,retries:0,gapUsed:false,needsSnapshot:!c?.revision};return true;
 }
 /** Scope/context changes or an expired read admission clear the projection before any late reply. */
 revoke(token:CacheBinding):boolean{if(!this.current(token))return false;this.unbind();return true;}
 invalidateKey(token:CacheBinding,key:unknown):boolean{if(!this.current(token)||!this.active||cacheKeyID(key)!==this.active.id)return false;this.clear("invalidated");return true;}
 invalidateContext(token:CacheBinding,value:CacheContext):boolean{try{if(!this.current(token)||!this.active||!contextMatches(this.active.key,value))return false;this.clear("invalidated");return true;}catch{return false;}}
 private clear(phase:"invalidated"|"locked"){
  this.abort();const c=this.active;if(!c)return;c.view=undefined;c.revision=undefined;c.retryAt=undefined;c.phase=phase;c.needsSnapshot=true;
 }
 /** Local UI metadata only, already checked by the future caller. No queued mutation. */
 updateLocalView(token:CacheBinding,value:unknown):boolean{
  const c=this.active;if(!this.current(token)||!c||c.phase==="locked"||c.phase==="invalidated"||!uiKey(c.key)||!c.view||c.localVersion>=Number.MAX_SAFE_INTEGER)return false;
  const view=viewFor(c.key,value);if(!view)return false;c.view=view;c.localVersion++;c.needsSnapshot=true;if(c.phase==="fresh")c.phase="stale";return true;
 }
 private time(c:Context,now:unknown):now is number{
  if(!int(now,0)||c.lastNow!==undefined&&now<c.lastNow){this.clear("locked");return false;}c.lastNow=now;return true;
 }
 /** A new manual cycle is explicit. Never automatically reset a retry budget. */
 restart(token:CacheBinding):boolean{
  const c=this.active;if(!this.current(token)||!c||c.phase==="locked"||c.phase==="invalidated")return false;
  this.abort();c.retries=0;c.gapUsed=false;c.retryAt=undefined;c.needsSnapshot=true;c.phase=c.view?"stale":"neutral";return true;
 }
 /** No timer/network here. A caller may begin only when its monotonic retry deadline permits. */
 begin(token:CacheBinding,now:unknown):RefreshOperation|undefined{
  const c=this.active;if(!this.current(token)||!c||c.phase==="invalidated"||c.phase==="locked"||c.phase==="error"||!this.time(c,now)||c.retryAt!==undefined&&now<c.retryAt)return;
  // Repeated pending begin supersedes without resetting retries or a gap fence.
  this.abort();const generation=this.next();if(generation===undefined)return;const controller=new AbortController(),operation=Object.freeze({generation,signal:controller.signal,attempt:c.retries+1,requireSnapshot:c.needsSnapshot});
  c.retryAt=undefined;c.phase="refreshing";this.pending={operation,controller,id:c.id,context:c,localVersion:c.localVersion};return operation;
 }
 cancel(token:CacheBinding,operation:RefreshOperation):boolean{
  if(!this.current(token)||this.pending?.operation!==operation)return false;this.abort();const c=this.active;if(c){c.retryAt=undefined;c.phase=c.view?"stale":"neutral";}return true;
 }
 private retry(c:Context,now:number,after?:number):RefreshOutcome{
  if(c.retries>=MAX_AUTOMATIC_RETRIES||after!==undefined&&after>MAX_RETRY_DELAY||now>Number.MAX_SAFE_INTEGER-MAX_RETRY_DELAY){c.phase="error";c.retryAt=undefined;return "error";}
  c.retries++;c.retryAt=now+Math.max(c.retries===1?250:1000,after??0);c.phase="retry-wait";return "retry";
 }
 private gap(c:Context,now:number):RefreshOutcome{
  c.view=undefined;c.revision=undefined;c.needsSnapshot=true;
  if(c.gapUsed){c.phase="error";c.retryAt=undefined;return "error";}c.gapUsed=true;return this.retry(c,now);
 }
 /**
  * Accept one verified response projection. A complete exact-record snapshot is
  * required when revision evidence is unavailable. No payload/ETag/ACK/mutation
  * may enter this contract. A caller maps actual server outcomes, not guesses.
  */
 complete(token:CacheBinding,operation:RefreshOperation,value:unknown,now:unknown):RefreshOutcome{
  const p=this.pending,c=this.active;if(!this.current(token)||!p||p.operation!==operation||p.controller.signal.aborted||!c||p.context!==c||p.id!==c.id)return "ignored";
  this.pending=undefined;if(!this.time(c,now))return "locked";
  try{
   const r=shape(value,["kind","key"],["permissionGeneration","revision","coverage","view","retryAfterMs"]);if(!r||cacheKeyID(r.key)!==c.id){c.phase="error";return "error";}
   if(r.kind==="session-expired"&&shape(value,["kind","key"])){this.revoke(token);return "locked";}
   if(!int(r.permissionGeneration)||r.permissionGeneration!==c.permissionGeneration){this.clear("locked");return "locked";}
   if((r.kind==="removed"||r.kind==="permission-denied")&&shape(value,["kind","key","permissionGeneration"])){this.clear(r.kind==="removed"?"invalidated":"locked");return r.kind==="removed"?"invalidated":"locked";}
   if(r.kind==="gap"&&shape(value,["kind","key","permissionGeneration"]))return this.gap(c,now);
   if(r.kind==="transient"&&shape(value,["kind","key","permissionGeneration"],["retryAfterMs"])&&(r.retryAfterMs===undefined||int(r.retryAfterMs,0)))return this.retry(c,now,r.retryAfterMs as number|undefined);
   const fence=r.revision===undefined?undefined:revision(r.revision);if(r.revision!==undefined&&!fence){c.phase="error";return "error";}
   if(r.kind==="unchanged"&&shape(value,["kind","key","permissionGeneration","revision"])){
    // Never infer unchanged from a partial response, absence, or invented ETag.
    if(p.operation.requireSnapshot||!c.revision||!fence||c.revision.kind!==fence.kind||c.revision.value!==fence.value)return this.gap(c,now);
    c.retries=0;c.gapUsed=false;if(c.localVersion!==p.localVersion){c.phase="stale";c.needsSnapshot=true;return "local-edit-kept";}if(c.needsSnapshot)return this.gap(c,now);c.phase="fresh";return "unchanged";
   }
   if(r.kind!=="snapshot"||r.coverage!=="complete"||!shape(value,["kind","key","permissionGeneration","coverage"],["revision","view"])){
    c.phase="error";return "error";
   }
   if(c.floor&&(!fence||c.floor.kind!==fence.kind))return this.gap(c,now);
   if(c.floor&&fence&&fence.value<c.floor.value){c.needsSnapshot=true;return this.retry(c,now);}
   const view=uiKey(c.key)?viewFor(c.key,r.view):undefined;
   if(uiKey(c.key)?!view:r.view!==undefined){c.phase="error";return "error";}
   c.retries=0;c.gapUsed=false;c.retryAt=undefined;
   // A concurrent local layout/selection must not be overwritten. Access denial
   // and invalidation above always win; a fresh check for the edited view is needed.
   if(c.localVersion!==p.localVersion){c.phase="stale";c.needsSnapshot=true;return "local-edit-kept";}
   c.revision=fence;c.floor=fence;c.needsSnapshot=!fence;c.view=view;c.phase="fresh";return "applied";
  }catch{c.phase="error";return "error";}
 }
 /** A projection is synthetic metadata, never a read grant or proof of a server mutation. */
 projection(token:CacheBinding):CacheProjection{
  const c=this.active;if(!this.current(token)||!c)return {phase:"neutral",needsSnapshot:true};
  return {phase:c.phase,view:c.view?validateUIRestoration(c.view):undefined,observedRevision:c.revision?{...c.revision}:undefined,retryAt:c.retryAt,needsSnapshot:c.needsSnapshot};
 }
}
