/** Pure cache-domain foundation. No storage, network, grants or application entry point. */
export const CACHE_SCHEMA=1 as const;
export const UI_RECORD_MAX=32*1024;
const encoder=new TextEncoder();
const uuid=/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const digest=/^[0-9a-f]{64}$/;
const IS=(value:unknown):value is string=>typeof value==="string"&&uuid.test(value)&&value!=="00000000-0000-0000-0000-000000000000";
const integer=(v:unknown,min=1,max=Number.MAX_SAFE_INTEGER):v is number=>typeof v==="number"&&Number.isSafeInteger(v)&&v>=min&&v<=max;
const isBool=(v:unknown):v is boolean=>typeof v==="boolean";
function shape(value:unknown,required:readonly string[],optional:readonly string[]=[]):Record<string,unknown>|undefined{
 if(!value||typeof value!=="object"||![Object.prototype,null].includes(Object.getPrototypeOf(value)))return;
 const own=Object.getOwnPropertyDescriptors(value);const keys=Reflect.ownKeys(own);if(keys.length>required.length+optional.length||keys.some(k=>typeof k!=="string"||!required.includes(k)&&!optional.includes(k)))return;
 if(required.some(k=>!Object.prototype.hasOwnProperty.call(own,k))||keys.some(k=>!("value" in own[k as string])||!own[k as string].enumerable))return;
 return Object.fromEntries(keys.map(k=>[k,own[k as string].value]));
}
// Shared strict structural helpers for the unconnected auth-grant model.
export {shape as strictCacheObject,IS as validCacheUUID,integer as validCacheInteger};
function oneOf<T extends string>(v:unknown,set:readonly T[]):v is T{return typeof v==="string"&&set.includes(v as T);}
function validOptional<T>(v:unknown,predicate:(x:unknown)=>x is T):v is T|undefined{return v===undefined||predicate(v);}
export function canonicalCacheOrigin(value:unknown):string|undefined{
 if(typeof value!=="string"||value.length>512||!value.startsWith("https://")||/[\\\s\p{Cc}\p{Cf}]/u.test(value))return;
 try{const parsed=new URL(value);if(parsed.protocol!=="https:"||!parsed.hostname||parsed.username||parsed.password||parsed.origin!==value||parsed.port==="0"||parsed.hostname.endsWith("."))return;return parsed.origin;}catch{return;}
}
export type CacheProfile={platform:"windows"|"android"|"browser-memory";id:string};
export type CacheScope={origin:string;serverInstance:string;profile:CacheProfile;accountId:number;authGeneration:number};
export function validateCacheScope(value:unknown):CacheScope|undefined{try{
 const s=shape(value,["origin","serverInstance","profile","accountId","authGeneration"]);if(!s)return;const origin=canonicalCacheOrigin(s.origin),p=shape(s.profile,["platform","id"]);
 if(!origin||!IS(s.serverInstance)||!p||!oneOf(p.platform,["windows","android","browser-memory"] as const)||!IS(p.id)||!integer(s.accountId)||!integer(s.authGeneration))return;
 // A legacy or missing profile is not a cache namespace. Native adapters must
 // supply a verified UUID binding; browser-memory is not a disk entitlement.
 return {origin,serverInstance:s.serverInstance,profile:{platform:p.platform,id:p.id},accountId:s.accountId,authGeneration:s.authGeneration};
}catch{return;}}
const scopeTuple=(s:CacheScope)=>[s.origin,s.serverInstance,s.profile.platform,s.profile.id,s.accountId,s.authGeneration] as const;
export function cacheScopeID(value:unknown):string|undefined{const s=validateCacheScope(value);return s?JSON.stringify([CACHE_SCHEMA,...scopeTuple(s)]):undefined;}
const taskLayouts=["table","board","timeline","links","settings"] as const;
const taskQueryLayouts=["table","board","timeline","links"] as const;
type TaskLayout=typeof taskLayouts[number];
export type CacheSubject=
 | {kind:"workspace-ui";spaceId?:number}
 | {kind:"messenger-ui";channelId?:string}
 | {kind:"workspace-navigation"}
 | {kind:"task-page";spaceId:number;layout:typeof taskQueryLayouts[number];viewId:number;viewVersion:number;filterDigest:string;offset:number;limit:number}
 | {kind:"task-detail";spaceId:number;taskId:number}
 | {kind:"document-tree";spaceId:number;folderId?:number}
 | {kind:"document-detail";spaceId:number;documentId:number;version:number}
 | {kind:"channel-list"}
 | {kind:"message-history";channelId:string;before?:number;limit:number;membershipGeneration:number}
 | {kind:"message-thread";channelId:string;rootId:string;before?:number;limit:number;membershipGeneration:number}
 | {kind:"notifications";service:"workspace"|"messenger";unreadOnly:boolean;offset:number;limit:number};
export type CacheKey={scope:CacheScope;tabId:string;subject:CacheSubject};
function validateSubject(value:unknown):CacheSubject|undefined{
 const raw=shape(value,["kind"],["spaceId","channelId","layout","viewId","viewVersion","filterDigest","offset","limit","taskId","folderId","documentId","version","before","rootId","membershipGeneration","service","unreadOnly"]);if(!raw)return;
 const exact=(required:string[],optional:string[]=[])=>shape(value,["kind",...required],optional);
 switch(raw.kind){
  case "workspace-ui":if(exact([], ["spaceId"])&&validOptional(raw.spaceId,integer))return {kind:raw.kind,spaceId:raw.spaceId};break;
  case "messenger-ui":if(exact([], ["channelId"])&&validOptional(raw.channelId,IS))return {kind:raw.kind,channelId:raw.channelId};break;
  case "workspace-navigation":case "channel-list":if(exact([]))return {kind:raw.kind};break;
  case "task-page":if(exact(["spaceId","layout","viewId","viewVersion","filterDigest","offset","limit"])&&integer(raw.spaceId)&&oneOf(raw.layout,taskQueryLayouts)&&integer(raw.viewId,0)&&integer(raw.viewVersion,0)&&typeof raw.filterDigest==="string"&&digest.test(raw.filterDigest)&&integer(raw.offset,0,1_000_000)&&integer(raw.limit,1,200))return {kind:raw.kind,spaceId:raw.spaceId,layout:raw.layout,viewId:raw.viewId,viewVersion:raw.viewVersion,filterDigest:raw.filterDigest,offset:raw.offset,limit:raw.limit};break;
  case "task-detail":if(exact(["spaceId","taskId"])&&integer(raw.spaceId)&&integer(raw.taskId))return {kind:raw.kind,spaceId:raw.spaceId,taskId:raw.taskId};break;
  case "document-tree":if(exact(["spaceId"],["folderId"])&&integer(raw.spaceId)&&validOptional(raw.folderId,integer))return {kind:raw.kind,spaceId:raw.spaceId,folderId:raw.folderId};break;
  case "document-detail":if(exact(["spaceId","documentId","version"])&&integer(raw.spaceId)&&integer(raw.documentId)&&integer(raw.version,0))return {kind:raw.kind,spaceId:raw.spaceId,documentId:raw.documentId,version:raw.version};break;
  case "message-history":case "message-thread":if(exact(["channelId","limit","membershipGeneration",...(raw.kind==="message-thread"?["rootId"]:[])],["before"])&&IS(raw.channelId)&&integer(raw.limit,1,50)&&integer(raw.membershipGeneration)&&validOptional(raw.before,integer)){const shared={channelId:raw.channelId,before:raw.before,limit:raw.limit,membershipGeneration:raw.membershipGeneration};if(raw.kind==="message-history")return {kind:raw.kind,...shared};if(IS(raw.rootId))return {kind:raw.kind,rootId:raw.rootId,...shared};}break;
  case "notifications":if(exact(["service","unreadOnly","offset","limit"])&&oneOf(raw.service,["workspace","messenger"] as const)&&isBool(raw.unreadOnly)&&integer(raw.offset,0,1_000_000)&&integer(raw.limit,1,200))return {kind:raw.kind,service:raw.service,unreadOnly:raw.unreadOnly,offset:raw.offset,limit:raw.limit};break;
 }
}
export function validateCacheKey(value:unknown):CacheKey|undefined{try{const k=shape(value,["scope","tabId","subject"]);if(!k||!IS(k.tabId))return;const scope=validateCacheScope(k.scope),subject=validateSubject(k.subject);if(scope&&subject)return {scope,tabId:k.tabId,subject};}catch{return;}}
export function cacheKeyID(value:unknown):string|undefined{
 const k=validateCacheKey(value);if(!k)return;return JSON.stringify([CACHE_SCHEMA,...scopeTuple(k.scope),k.tabId,k.subject]);
}

const workspaceViews=["launcher","overview","documents","tasks","notifications","search","settings","spaces-directory","profile","account-settings","appearance","system-console","calendar"] as const;
type WorkspaceView=typeof workspaceViews[number];
export type PaneState={leftWidth:number;rightWidth?:number;leftCollapsed:boolean};
export type DockNode={kind:"group";id:string;tabs:TaskLayout[];activeTabId:TaskLayout}|{kind:"split";id:string;axis:"x"|"y";ratio:number;first:DockNode;second:DockNode};
export type DockState={primaryGroupId:string;root:DockNode};
export type TaskRestore={layout:TaskLayout;cardId?:number;viewId?:number;viewVersion?:number;filterDigest?:string;timeline?:{expanded:number[];origin:number;scale:number};dock?:DockState};
export type WorkspaceRestore={schema:1;type:"workspace";view:WorkspaceView;spaceId?:number;documentId?:number;folderId?:number;tasks?:TaskRestore;panes?:PaneState;scroll?:{anchorId:number;offset:number};expandedFolders?:number[]};
export type MessengerRestore={schema:1;type:"messenger";channelId?:string;messageId?:string;threadRootId?:string;panes?:PaneState;panel?:"info"|"members"|"thread";scroll?:{anchorId:string;offset:number};collapsedCategories?:string[]};
export type UIRestoration=WorkspaceRestore|MessengerRestore;
function arrayOf<T>(value:unknown,predicate:(v:unknown)=>v is T,max:number):T[]|undefined{
 if(!Array.isArray(value)||value.length>max)return;const seen=new Set<T>(),out:T[]=[];
 for(let i=0;i<value.length;i++){const descriptor=Object.getOwnPropertyDescriptor(value,String(i));if(!descriptor||!("value" in descriptor)||!predicate(descriptor.value)||seen.has(descriptor.value))return;seen.add(descriptor.value);out.push(descriptor.value);}
 if(Reflect.ownKeys(value).length!==value.length+1)return;return out;
}
function panes(value:unknown):PaneState|undefined{
 const p=shape(value,["leftWidth","leftCollapsed"],["rightWidth"]);if(!p||!integer(p.leftWidth,64,640)||!isBool(p.leftCollapsed)||p.rightWidth!==undefined&&!integer(p.rightWidth,180,720))return;
 return {leftWidth:p.leftWidth,leftCollapsed:p.leftCollapsed,rightWidth:p.rightWidth as number|undefined};
}
function dock(value:unknown):DockState|undefined{
 const d=shape(value,["primaryGroupId","root"]);if(!d||!IS(d.primaryGroupId))return;const ids=new Set<string>(),groups=new Set<string>(),tabs=new Set<TaskLayout>();
 function visit(value:unknown,depth:number):DockNode|undefined{
  if(depth>4||ids.size>=9)return;
  const n=shape(value,["kind","id"],["tabs","activeTabId","axis","ratio","first","second"]);if(!n||!IS(n.id)||ids.has(n.id))return;ids.add(n.id);
  if(n.kind==="group"){
   if(!shape(value,["kind","id","tabs","activeTabId"]))return;const groupTabs=arrayOf(n.tabs,(v):v is TaskLayout=>oneOf(v,taskLayouts),5);
   if(!groupTabs?.length||!oneOf(n.activeTabId,taskLayouts)||!groupTabs.includes(n.activeTabId)||groupTabs.some(t=>tabs.has(t)))return;
   groups.add(n.id);groupTabs.forEach(t=>tabs.add(t));return {kind:n.kind,id:n.id,tabs:groupTabs,activeTabId:n.activeTabId};
  }
  if(n.kind==="split"&&shape(value,["kind","id","axis","ratio","first","second"])&&oneOf(n.axis,["x","y"] as const)&&typeof n.ratio==="number"&&Number.isFinite(n.ratio)&&n.ratio>=.1&&n.ratio<=.9){const first=visit(n.first,depth+1),second=visit(n.second,depth+1);if(first&&second)return {kind:n.kind,id:n.id,axis:n.axis,ratio:n.ratio,first,second};}
 }
 const root=visit(d.root,0);if(root&&groups.has(d.primaryGroupId))return {primaryGroupId:d.primaryGroupId,root};
}
function taskRestore(value:unknown):TaskRestore|undefined{
 const t=shape(value,["layout"],["cardId","viewId","viewVersion","filterDigest","timeline","dock"]);if(!t||!oneOf(t.layout,taskLayouts)||!validOptional(t.cardId,integer)||t.viewId!==undefined&&!integer(t.viewId,0)||t.viewVersion!==undefined&&!integer(t.viewVersion,0)||t.filterDigest!==undefined&&(typeof t.filterDigest!=="string"||!digest.test(t.filterDigest)))return;
 const result:TaskRestore={layout:t.layout,cardId:t.cardId,viewId:t.viewId as number|undefined,viewVersion:t.viewVersion as number|undefined,filterDigest:t.filterDigest as string|undefined};
 if(t.timeline!==undefined){const v=shape(t.timeline,["expanded","origin","scale"]);if(!v||!integer(v.origin,-3_999_999,3_999_999)||!integer(v.scale,0,2))return;const expanded=arrayOf(v.expanded,integer,512);if(!expanded)return;result.timeline={expanded,origin:v.origin,scale:v.scale};}
 if(t.dock!==undefined){result.dock=dock(t.dock);if(!result.dock)return;}
 return result;
}
function scroll<T extends string|number>(value:unknown,valid:(v:unknown)=>v is T):{anchorId:T;offset:number}|undefined{
 const s=shape(value,["anchorId","offset"]);if(s&&valid(s.anchorId)&&integer(s.offset,-100_000,100_000))return {anchorId:s.anchorId,offset:s.offset};
}
/** Accept only known UI descriptors, not HTML, routes, messages, credentials, or payloads. */
export function validateUIRestoration(value:unknown):UIRestoration|undefined{try{
 const r=shape(value,["schema","type"],["view","spaceId","documentId","folderId","tasks","panes","scroll","expandedFolders","channelId","messageId","threadRootId","panel","collapsedCategories"]);if(!r||r.schema!==CACHE_SCHEMA)return;
 const p=r.panes===undefined?undefined:panes(r.panes);if(r.panes!==undefined&&!p)return;
 if(r.type==="workspace"){
  if(!shape(value,["schema","type","view"],["spaceId","documentId","folderId","tasks","panes","scroll","expandedFolders"])||!oneOf(r.view,workspaceViews)||!validOptional(r.spaceId,integer)||!validOptional(r.documentId,integer)||!validOptional(r.folderId,integer))return;
  const spaceView=["overview","documents","tasks","settings"].includes(r.view);if(spaceView&&!r.spaceId||(r.view==="launcher"||r.view==="calendar")&&r.spaceId!==undefined||r.view!=="documents"&&(r.documentId!==undefined||r.folderId!==undefined||r.expandedFolders!==undefined)||r.view!=="tasks"&&r.tasks!==undefined)return;
  const t=r.tasks===undefined?undefined:taskRestore(r.tasks),s=r.scroll===undefined?undefined:scroll(r.scroll,integer),expanded=r.expandedFolders===undefined?undefined:arrayOf(r.expandedFolders,integer,512);
  if(r.tasks!==undefined&&!t||r.scroll!==undefined&&!s||r.expandedFolders!==undefined&&!expanded)return;
  return {schema:1,type:r.type,view:r.view,spaceId:r.spaceId,documentId:r.documentId,folderId:r.folderId,tasks:t,panes:p,scroll:s,expandedFolders:expanded};
 }
 if(r.type==="messenger"){
  if(!shape(value,["schema","type"],["channelId","messageId","threadRootId","panes","panel","scroll","collapsedCategories"])||!validOptional(r.channelId,IS)||!validOptional(r.messageId,IS)||!validOptional(r.threadRootId,IS)||r.panel!==undefined&&!oneOf(r.panel,["info","members","thread"] as const)||!r.channelId&&(r.messageId!==undefined||r.threadRootId!==undefined||r.panel!==undefined||r.scroll!==undefined)||r.panel==="thread"&&!r.threadRootId||r.threadRootId&&r.panel!=="thread")return;
  const s=r.scroll===undefined?undefined:scroll(r.scroll,IS),categories=r.collapsedCategories===undefined?undefined:arrayOf(r.collapsedCategories,(v):v is string=>IS(v)||v==="default-text"||v==="default-voice",128);
  if(r.scroll!==undefined&&!s||r.collapsedCategories!==undefined&&!categories)return;
  return {schema:1,type:r.type,channelId:r.channelId,messageId:r.messageId,threadRootId:r.threadRootId,panes:p,panel:r.panel as MessengerRestore["panel"],scroll:s,collapsedCategories:categories};
 }
}catch{return;}}
export function encodeUIRestoration(value:unknown):string|undefined{const dto=validateUIRestoration(value);if(!dto)return;const raw=JSON.stringify(dto);return encoder.encode(raw).length<=UI_RECORD_MAX?raw:undefined;}
export function decodeUIRestoration(raw:unknown):UIRestoration|undefined{
 if(typeof raw!=="string"||raw.length>UI_RECORD_MAX||encoder.encode(raw).length>UI_RECORD_MAX)return;try{return validateUIRestoration(JSON.parse(raw));}catch{return;}
}
export function matchesRestore(k:CacheKey,v:UIRestoration){return k.subject.kind==="workspace-ui"&&v.type==="workspace"&&k.subject.spaceId===v.spaceId||k.subject.kind==="messenger-ui"&&v.type==="messenger"&&k.subject.channelId===v.channelId;}

export type CacheOperation=Readonly<{generation:number}>;
type Pending={operation:CacheOperation;key:CacheKey};
type MemoryRecord={key:CacheKey;raw:string;bytes:number};
export type CacheContext={kind:"space";id:number}|{kind:"channel";id:string}|{kind:"tab";id:string};
/**
 * Memory-only structural model for a future authenticated caller. A binding is
 * NOT a grant and cannot authenticate anything. Never instantiate it from URL,
 * storage, a renderer assertion, or a remembered account alone. No I/O here.
 */
export class UIRestorationCache {
 private bound?:string;private serial=0;private used=0;
 private readonly records=new Map<string,MemoryRecord>();private readonly pending=new Map<string,Pending>();
 private readonly budget:number;private readonly entries:number;private readonly pendingLimit:number;
 constructor(budget=256*1024,entries=8,pendingLimit=32){
  if(!integer(budget,1,1024*1024)||!integer(entries,1,8)||!integer(pendingLimit,1,32))throw Error("invalid-cache-budget");this.budget=budget;this.entries=entries;this.pendingLimit=pendingLimit;
 }
 bindVerifiedScope(value:unknown):boolean{const next=cacheScopeID(value);if(!next){this.unbind();return false;}if(next!==this.bound){this.unbind();this.bound=next;}return true;}
 unbind(){this.bound=undefined;this.records.clear();this.pending.clear();this.used=0;}
 private accepted(value:unknown){const key=validateCacheKey(value);if(!key||!this.bound||cacheScopeID(key.scope)!==this.bound||!oneOf(key.subject.kind,["workspace-ui","messenger-ui"] as const))return;return {key,id:cacheKeyID(key)!};}
 begin(value:unknown):CacheOperation|undefined{
  const target=this.accepted(value);if(!target||!this.pending.has(target.id)&&this.pending.size>=this.pendingLimit||this.serial>=Number.MAX_SAFE_INTEGER)return;
  const operation=Object.freeze({generation:++this.serial});this.pending.set(target.id,{operation,key:target.key});return operation;
 }
 private take(operation:CacheOperation){for(const [id,p] of this.pending){if(p.operation===operation){this.pending.delete(id);return {id,key:p.key};}}}
 cancel(operation:CacheOperation):boolean{return !!this.take(operation);}
 commit(operation:CacheOperation,value:unknown):boolean{
  const target=this.take(operation);if(!target||!this.bound||cacheScopeID(target.key.scope)!==this.bound)return false;
  const raw=encodeUIRestoration(value),dto=raw===undefined?undefined:decodeUIRestoration(raw);if(!raw||!dto||!matchesRestore(target.key,dto))return false;
  const bytes=encoder.encode(target.id).length+encoder.encode(raw).length;if(bytes>this.budget)return false;
  this.drop(target.id);while(this.records.size>=this.entries||this.used+bytes>this.budget){const oldest=this.records.keys().next().value;if(oldest===undefined)return false;this.drop(oldest);}
  this.records.set(target.id,{key:target.key,raw,bytes});this.used+=bytes;return true;
 }
 read(value:unknown):UIRestoration|undefined{
  const target=this.accepted(value);if(!target)return;const record=this.records.get(target.id);if(!record)return;
  const dto=decodeUIRestoration(record.raw);if(!dto||!matchesRestore(target.key,dto)){this.drop(target.id);return;}
  this.records.delete(target.id);this.records.set(target.id,record);return dto;
 }
 private drop(id:string){const record=this.records.get(id);if(record){this.used-=record.bytes;this.records.delete(id);}}
 invalidate(value:unknown):boolean{const target=this.accepted(value);if(!target)return false;this.pending.delete(target.id);this.drop(target.id);return true;}
 invalidateContext(scope:unknown,value:unknown):boolean{try{
  if(!this.bound||cacheScopeID(scope)!==this.bound)return false;const c=shape(value,["kind","id"]);if(!c||!oneOf(c.kind,["space","channel","tab"] as const)||!(c.kind==="space"?integer(c.id):IS(c.id)))return false;
  const match=(k:CacheKey)=>c.kind==="tab"?k.tabId===c.id:c.kind==="space"?"spaceId" in k.subject&&k.subject.spaceId===c.id:"channelId" in k.subject&&k.subject.channelId===c.id;
  for(const [id,record] of this.records)if(match(record.key))this.drop(id);
  for(const [id,p] of this.pending)if(match(p.key))this.pending.delete(id);
  return true;
 }catch{return false;}}
 /** Counts only; no scope names, keys or contents are exposed through metrics. */
 stats(){return {entries:this.records.size,bytes:this.used,pending:this.pending.size};}
}
