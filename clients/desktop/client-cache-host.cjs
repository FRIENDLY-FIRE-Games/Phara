"use strict";
// Proposed host-owned boundary; deliberately NOT imported by main/preload.
// A trusted verifier and native selection generation are mandatory; current APIs do not provide them.
const {randomUUID,createHash}=require("node:crypto");
const {verifyGuest}=require("./ipc-security.cjs");
const {getSessionCookie}=require("./update-source.cjs");
const {WindowsUIRestorationStore}=require("./client-cache-store.cjs");
const digest=raw=>createHash("sha256").update(raw,"utf8").digest("hex");
const bootId=randomUUID();
const hostClock=()=>({bootId,wallMs:Date.now(),monoMs:Math.floor(performance.now())});
const unavailable=()=>Error("private-ui-restoration-unavailable");
const equal=(a,b)=>JSON.stringify(a)===JSON.stringify(b);
function abortable(promise,signal){if(signal.aborted)return Promise.reject(unavailable());return new Promise((resolve,reject)=>{const stop=()=>reject(unavailable());signal.addEventListener("abort",stop,{once:true});Promise.resolve(promise).then(resolve,reject).finally(()=>signal.removeEventListener("abort",stop));});}
function subjectOf(codec,value){const s=codec.strictCacheObject(value,["kind"],["spaceId","channelId"]);if(!s)return;
 if(s.kind==="workspace-ui"&&s.channelId===undefined&&(s.spaceId===undefined||codec.validCacheInteger(s.spaceId)))return {kind:s.kind,spaceId:s.spaceId};
 if(s.kind==="messenger-ui"&&s.spaceId===undefined&&(s.channelId===undefined||codec.validCacheUUID(s.channelId)))return {kind:s.kind,channelId:s.channelId};
}
// First workspace slice is member-space content only. Native tab context and
// explicit root query still cannot turn launcher/account/console into workspace.
function allowedRoute(context,entry,subject,operation){const url=new URL(entry.view.webContents.mainFrame.url),q=url.searchParams,messenger=subject.kind==="messenger-ui",expected=messenger?"messenger":"workspace",services=q.getAll("service"),instances=q.getAll("nativeInstance");
 if(url.hash||services.length>1||services.length===1&&services[0]!==expected||instances.length>1||instances.length===1&&instances[0]!==entry.tab.id||["accountView","returnService","returnChannel","nativeTab","mention","version","revision"].some(name=>q.has(name)))return false;
 if(messenger){const channels=q.getAll("channel");return ["/messenger","/messenger/"].includes(url.pathname)&&entry.context.service==="messenger"&&context.workspaceView===undefined&&!q.has("space")&&channels.length<=1&&(channels.length===0||channels[0]===subject.channelId);}
 const spaces=q.getAll("space");if(operation==="restore"&&[...q.keys()].some(name=>!["space","service","nativeInstance"].includes(name)))return false;return url.pathname==="/"&&(entry.context.service===undefined||entry.context.service==="workspace")&&["overview","documents","tasks"].includes(context.workspaceView)&&subject.spaceId!==undefined&&entry.context.spaceId===subject.spaceId&&spaces.length===1&&spaces[0]===String(subject.spaceId)&&!q.has("channel");
}
function matchesView(context,metadata){return context.subject.kind==="messenger-ui"?metadata?.type==="messenger":metadata?.type==="workspace"&&metadata.view===context.workspaceView;}
function contiguous(a,b,expiry){if(a.bootId!==b.bootId||b.wallMs<a.wallMs||b.monoMs<a.monoMs)return false;const dw=b.wallMs-a.wallMs,dm=b.monoMs-a.monoMs;return Math.abs(dw-dm)<=1000&&Math.max(b.wallMs,a.wallMs+Math.max(dw,dm))<expiry;}
function sample(codec,clock){const c=codec.strictCacheObject(clock(),["bootId","wallMs","monoMs"]);if(!c||!codec.validCacheUUID(c.bootId)||!codec.validCacheInteger(c.wallMs)||!codec.validCacheInteger(c.monoMs,0))throw unavailable();return c;}
/**
 * readContext(event,operation) is MAIN-owned, never the IPC payload. It must expose
 * exact registry/active WebContentsView, profile session, epoch, current target
 * subject and host selectionGeneration plus an optional canonical metadata hint.
 * verifyLive(request) must independently authenticate the pinned cookie via the
 * exact HTTPS origin, check exact selected object ACL and previously-authorized
 * metadata provenance, and return a bounded proof or literal {status:"denied"}.
 * No existing server route implements this full contract. No offline/cold grant.
 */
function createWindowsUIRestorationHost({enabled=false,platform=process.platform,codec,protector,directory,readContext,verifyLive,clock=hostClock}){
 const configured=enabled===true&&platform==="win32"&&typeof readContext==="function"&&typeof verifyLive==="function"&&typeof clock==="function"&&!!codec&&!!protector;
 let generation=0,pending=null,authority=null,store=null,scopeFence=null,purging=null,blocked=false;
 const source=()=>{try{if(!authority||!pending||pending.signal.aborted||pending.generation!==generation)return;pending.check();return {...authority,clock:sample(codec,clock)};}catch{return;}};
 const storage=()=>store??=new WindowsUIRestorationStore({directory,codec,protector,authority:source});
 // Only the trusted main host calls this; never exposed as a guest command.
 // Exact owner's disposable vault, including records from an earlier process.
 function invalidate(){generation++;authority=null;scopeFence=null;pending?.controller.abort();if(!configured)return Promise.resolve(true);if(purging)return purging;blocked=true;
  try{const task=storage().purge();purging=task.then(ok=>{blocked=ok!==true;return !blocked;},()=>false).finally(()=>{purging=null;});return purging;}catch{return Promise.resolve(false);}}
 function capture(event,operation){const context=readContext(event,operation),entry=verifyGuest(event,context?.entry,context?.registry),server=entry.server,tab=entry.tab;
  if(context.activeEntry!==entry||context.available!==true||context.validated!==true||entry.error||context.registry.get(server.id)!==server||context.registry.tab(server,tab.id)!==tab||!context.session||!codec.validCacheUUID(server.profileId)||!codec.validCacheUUID(tab.id)||codec.canonicalCacheOrigin(server.origin)!==server.origin||!codec.validCacheInteger(context.epoch,0)||!codec.validCacheInteger(entry.documentGeneration,0)||!codec.validCacheInteger(context.selectionGeneration)||entry.context?.signedIn!==true||!codec.validCacheInteger(entry.context.accountId))throw unavailable();
  const subject=subjectOf(codec,context.subject);if(!subject||!allowedRoute(context,entry,subject,operation))throw unavailable();
  let raw;if(operation==="remember"){raw=codec.encodeUIRestoration(context.metadata);if(!raw||!matchesView({subject,workspaceView:context.workspaceView},codec.decodeUIRestoration(raw)))throw unavailable();}
  return {entry,server,tab,session:context.session,origin:server.origin,profileId:server.profileId,tabId:tab.id,accountId:entry.context.accountId,epoch:context.epoch,documentGeneration:entry.documentGeneration,selectionGeneration:context.selectionGeneration,workspaceView:context.workspaceView,subject,raw};
 }
 function same(a,b){return a.entry===b.entry&&a.server===b.server&&a.tab===b.tab&&a.session===b.session&&a.origin===b.origin&&a.profileId===b.profileId&&a.tabId===b.tabId&&a.accountId===b.accountId&&a.epoch===b.epoch&&a.documentGeneration===b.documentGeneration&&a.selectionGeneration===b.selectionGeneration&&a.workspaceView===b.workspaceView&&equal(a.subject,b.subject)&&a.raw===b.raw;}
 function validateProof(p,context,checked){const e=codec.strictCacheObject(p,["status","key","sessionBinding","sessionEpoch","permissionEpoch","permissionLineage","sessionExpiresAt","receiptExpiresAt","metadataDigest","previouslyAuthorized"]);if(!e||e.status!=="authorized"||e.previouslyAuthorized!==true||!codec.validCacheUUID(e.sessionBinding)||!codec.validCacheInteger(e.sessionEpoch)||!codec.validCacheInteger(e.permissionEpoch)||!codec.validCacheUUID(e.permissionLineage)||!codec.validCacheInteger(e.receiptExpiresAt)||e.receiptExpiresAt<=checked.wallMs||e.receiptExpiresAt>e.sessionExpiresAt||!codec.validCacheInteger(e.sessionExpiresAt)||e.sessionExpiresAt<=checked.wallMs||typeof e.metadataDigest!=="string"||!/^[a-f0-9]{64}$/.test(e.metadataDigest))throw unavailable();
  const key=codec.validateCacheKey(e.key);if(!key||key.scope.authGeneration!==e.sessionEpoch||key.scope.origin!==context.origin||key.scope.profile.platform!=="windows"||key.scope.profile.id!==context.profileId||key.scope.accountId!==context.accountId||key.tabId!==context.tabId||!equal(key.subject,context.subject)||context.raw!==undefined&&(!codec.matchesRestore(key,codec.decodeUIRestoration(context.raw))||digest(context.raw)!==e.metadataDigest))throw unavailable();
  return {key,sessionBinding:e.sessionBinding,sessionEpoch:e.sessionEpoch,permissionEpoch:e.permissionEpoch,permissionLineage:e.permissionLineage,sessionExpiresAt:e.sessionExpiresAt,receiptExpiresAt:e.receiptExpiresAt,metadataDigest:e.metadataDigest,previouslyAuthorized:true};
 }
 async function invoke(event,operation,...payload){const fallback=operation==="remember"?false:undefined;if(!configured||blocked||pending||purging||payload.length!==0||!["remember","restore"].includes(operation))return fallback;
  let original;try{original=capture(event,operation);}catch{return fallback;}
  const controller=new AbortController(),timeout=AbortSignal.timeout(10000),signal=AbortSignal.any([controller.signal,timeout]),initial=generation,bindingId=randomUUID();let accessed=false,success=false,pinnedCookie;
  const check=()=>{if(signal.aborted||initial!==generation||!same(original,capture(event,operation)))throw unavailable();};
  const cookie=async()=>{check();const value=await abortable(getSessionCookie(original.session,original.origin),signal);check();if(!value||pinnedCookie!==undefined&&value.value!==pinnedCookie)throw unavailable();pinnedCookie=value.value;};
  const verify=async phase=>{await cookie();const response=await abortable(verifyLive({operation,phase,workspaceView:original.workspaceView,origin:original.origin,profileId:original.profileId,tabId:original.tabId,accountHint:original.accountId,subject:{...original.subject},metadata:original.raw===undefined?undefined:codec.decodeUIRestoration(original.raw),cookie:pinnedCookie,session:original.session,signal,assertCurrent:check}),signal);check();await cookie();
   if(codec.strictCacheObject(response,["status"])?.status==="denied"){await invalidate();throw unavailable();}const checked=sample(codec,clock);return {proof:validateProof(response,original,checked),checked};};
  pending={controller,signal,generation:initial,check};
  try{
   const first=await verify("before");check();const id=codec.cacheScopeID(first.proof.key.scope);if(!id)throw unavailable();const fence=JSON.stringify([id,first.proof.sessionBinding,first.proof.sessionEpoch,first.proof.permissionLineage,first.proof.permissionEpoch,first.proof.sessionExpiresAt]);if(scopeFence!==null&&scopeFence!==fence){await invalidate();return fallback;}scopeFence=fence;
   authority={...first.proof,bindingId,liveAuthorization:first.checked};accessed=true;const owned=storage();
   const value=operation==="remember"?await owned.write(first.proof.key,codec.decodeUIRestoration(original.raw)):await owned.read(first.proof.key);check();if(operation==="remember"?value!==true:!value){await invalidate();return fallback;}
   // Revalidate the exact record after disk/crypto, not just the cookie. Revoked
   // permissions, changed generation, or stale completion cannot release metadata.
   const final=await verify("after");check();if(!equal(first.proof,final.proof)||!contiguous(first.checked,final.checked,final.proof.receiptExpiresAt))throw unavailable();
   if(operation==="restore"){const raw=codec.encodeUIRestoration(value);if(!raw||!matchesView(original,value)||digest(raw)!==final.proof.metadataDigest||!codec.matchesRestore(final.proof.key,value))throw unavailable();}
   check();if(!contiguous(final.checked,sample(codec,clock),final.proof.receiptExpiresAt))throw unavailable();success=true;return value;
  }catch{if((accessed||store)&&initial===generation)await invalidate();return fallback;}
  finally{authority=null;pinnedCookie=undefined;if(pending?.controller===controller)pending=null;if(!success)controller.abort();}
 }
 return Object.freeze({invoke,invalidate});
}
module.exports={createWindowsUIRestorationHost};