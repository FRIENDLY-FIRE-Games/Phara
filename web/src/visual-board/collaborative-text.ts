import * as Y from "yjs";
import {validLabel} from "./presentation.js";

// Draft plain-text CRDT only. Existing pinned Yjs, no Tiptap rich content,
// persistence, network, routes, source references or arbitrary shared types.
export type TextScope=Readonly<{server:string;accountId:number;spaceId:number;boardId:string;generation:number;objectId:string;kind:"sticky"|"text"|"frame"}>;
export type TextAccess=Readonly<{view:boolean;edit:boolean}>;
export type TextState=Readonly<{scope:TextScope;connection:string;revision:number;ack:number;writable:boolean;update:Uint8Array}>;
export type TextTransport={open(scope:TextScope,clientId:string,crdtId:number,signal:AbortSignal):Promise<unknown>;read(scope:TextScope,connection:string,signal:AbortSignal):Promise<unknown>;submit(scope:TextScope,connection:string,seq:number,update:Uint8Array,signal:AbortSignal):Promise<unknown>;close?(scope:TextScope,connection:string):void};
export class TextFailure extends Error {constructor(readonly kind:"denied"|"conflict"|"network"){super(kind);}}
const MAX_UPDATE=16*1024,MAX_STATE=64*1024,MAX_HISTORY=16384,MAX_PEERS=30,MAX_CLIENTS=128,MAX_PENDING=32,MAX_UNDO=32;
const root="label",remote=Symbol("remote plain text");
const uuid=(v:unknown):v is string=>typeof v==="string"&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(v)&&v!=="00000000-0000-0000-0000-000000000000";
const safe=(v:unknown,min:number):v is number=>typeof v==="number"&&Number.isSafeInteger(v)&&v>=min;
const clientNumber=(v:unknown):v is number=>safe(v,1)&&v<=0xffffffff;
const exact=(v:unknown,keys:readonly string[]):v is Record<string,unknown>=>!!v&&typeof v==="object"&&!Array.isArray(v)&&Object.keys(v).length===keys.length&&keys.every(k=>Object.hasOwn(v,k));
const scopeKeys=["server","accountId","spaceId","boardId","generation","objectId","kind"] as const;
function validScope(s:TextScope){let origin:URL;try{origin=new URL(s.server);}catch{return false;}return origin.protocol==="https:"&&origin.origin===s.server&&safe(s.accountId,1)&&safe(s.spaceId,1)&&uuid(s.boardId)&&safe(s.generation,1)&&uuid(s.objectId)&&["sticky","text","frame"].includes(s.kind);}
function sameScope(a:unknown,b:TextScope,includeAccount=true){return exact(a,scopeKeys)&&scopeKeys.every(k=>!includeAccount&&k==="accountId"||a[k]===b[k]);}
function sameBytes(a:Uint8Array,b:Uint8Array){return a.length===b.length&&a.every((n,i)=>n===b[i]);}
function range(clock:number,len:number){return safe(clock,0)&&safe(len,1)&&clock+len<=MAX_HISTORY;}
function validateUpdate(update:Uint8Array,client?:number,limit=MAX_UPDATE){
 if(!(update instanceof Uint8Array)||update.byteLength<2||update.byteLength>limit)throw new TextFailure("conflict");
 try{const parsed=Y.decodeUpdate(update);if(parsed.structs.length>MAX_HISTORY||parsed.ds.clients.size>MAX_CLIENTS)throw Error("oversized update");let units=0,deleted=0;
  for(const s of parsed.structs){if(!clientNumber(s.id.client)||client!==undefined&&s.id.client!==client||!range(s.id.clock,s.length)||(units+=s.length)>MAX_HISTORY)throw Error("invalid struct identity/range");if(s instanceof Y.GC)continue;if(!(s instanceof Y.Item)||s.parentSub!==null||s.parent!==null&&(s.parent as unknown)!==root||!(s.content instanceof Y.ContentString||s.content instanceof Y.ContentDeleted))throw Error("non-plain-text struct");if(s.content instanceof Y.ContentString&&!validLabel(s.content.str))throw Error("invalid inserted text");}
  for(const [id,items] of parsed.ds.clients){if(!clientNumber(id)||items.length>MAX_HISTORY)throw Error("invalid delete set");for(const item of items){if(!range(item.clock,item.len)||(deleted+=item.len)>MAX_HISTORY)throw Error("invalid delete range");}}
 }catch{throw new TextFailure("conflict");}
}
function assertDocument(doc:Y.Doc){const text=doc.getText(root);if(doc.share.size!==1||doc.store.pendingStructs||doc.store.pendingDs||!validLabel(text.toString())||text.toDelta().some((d:{insert?:unknown;attributes?:unknown})=>typeof d.insert!=="string"||d.attributes!==undefined))throw new TextFailure("conflict");let units=0;if(doc.store.clients.size>MAX_CLIENTS)throw new TextFailure("conflict");for(const structs of doc.store.clients.values())for(const s of structs){units+=s.length;if(units>MAX_HISTORY)throw new TextFailure("conflict");}const state=Y.encodeStateAsUpdate(doc);if(state.length>MAX_STATE)throw new TextFailure("conflict");return state;}
function candidate(base:Uint8Array,update:Uint8Array,client?:number,limit=MAX_UPDATE){validateUpdate(update,client,limit);const doc=new Y.Doc();doc.getText(root);try{Y.applyUpdate(doc,base,remote);Y.applyUpdate(doc,update,remote);return assertDocument(doc);}finally{doc.destroy();}}
function parseState(raw:unknown,scope:TextScope,connection?:string):TextState{
 if(!exact(raw,["scope","connection","revision","ack","writable","update"])||!sameScope(raw.scope,scope)||!uuid(raw.connection)||connection!==undefined&&raw.connection!==connection||!safe(raw.revision,0)||!safe(raw.ack,0)||typeof raw.writable!=="boolean"||!(raw.update instanceof Uint8Array))throw new TextFailure("conflict");validateUpdate(raw.update,undefined,MAX_STATE);return {scope,connection:raw.connection,revision:raw.revision,ack:raw.ack,writable:raw.writable,update:raw.update.slice()};
}

type Peer={scope:TextScope;clientId:string;crdtId:number;connection:string;seq:number;last?:Uint8Array};
// Synthetic in-memory authority; actual server must derive scope/permission from
// current authenticated account/board/object ACL, not client JSON. One instance
// per exact server/space/board/generation/object. No auth or DB claims here.
export class DraftTextAuthority implements TextTransport {
 private doc=new Y.Doc();private peers=new Map<string,Peer>();private used=new Set<number>();private revision=0;private closed=false;
 constructor(private readonly identity:TextScope,initial:string,private readonly access:(scope:TextScope)=>TextAccess,private readonly newID=()=>crypto.randomUUID()){
  if(!validScope(identity)||!validLabel(initial))throw new TextFailure("conflict");this.identity=Object.freeze({...identity});const text=this.doc.getText(root);if(initial)text.insert(0,initial);this.used.add(this.doc.clientID);assertDocument(this.doc);
 }
 private permission(s:TextScope){if(this.closed||!sameScope(s,this.identity,false)||!validScope(s))throw new TextFailure("denied");const a=this.access(s);if(!a.view){for(const [id,p] of this.peers)if(sameScope(p.scope,s))this.peers.delete(id);throw new TextFailure("denied");}return a;}
 private peer(s:TextScope,connection:string){const a=this.permission(s),p=this.peers.get(connection);if(!p||!sameScope(s,p.scope))throw new TextFailure("denied");return {p,a};}
 private state(p:Peer,a:TextAccess):TextState{return {scope:Object.freeze({...p.scope}),connection:p.connection,revision:this.revision,ack:p.seq,writable:a.edit,update:assertDocument(this.doc)};}
 async open(s:TextScope,clientId:string,crdtId:number,signal:AbortSignal){if(signal.aborted)throw new TextFailure("network");const a=this.permission(s);if(!uuid(clientId)||!clientNumber(crdtId))throw new TextFailure("conflict");const existing=[...this.peers.values()].find(p=>p.clientId===clientId&&sameScope(p.scope,s));if(existing){if(existing.crdtId!==crdtId)throw new TextFailure("conflict");return this.state(existing,a);}
  if(this.peers.size>=MAX_PEERS||this.used.size>=MAX_CLIENTS||this.used.has(crdtId))throw new TextFailure("conflict");const connection=this.newID();if(!uuid(connection)||this.peers.has(connection))throw new TextFailure("conflict");const p:Peer={scope:Object.freeze({...s}),clientId,crdtId,connection,seq:0};this.used.add(crdtId);this.peers.set(connection,p);return this.state(p,a);
 }
 async read(s:TextScope,connection:string,signal:AbortSignal){if(signal.aborted)throw new TextFailure("network");const {p,a}=this.peer(s,connection);return this.state(p,a);}
 async submit(s:TextScope,connection:string,seq:number,update:Uint8Array,signal:AbortSignal){if(signal.aborted)throw new TextFailure("network");const {p,a}=this.peer(s,connection);if(!a.edit)throw new TextFailure("denied");if(!safe(seq,1)||!(update instanceof Uint8Array)||update.length>MAX_UPDATE)throw new TextFailure("conflict");if(seq===p.seq&&p.last&&sameBytes(p.last,update))return this.state(p,a);if(seq!==p.seq+1||this.revision>=Number.MAX_SAFE_INTEGER)throw new TextFailure("conflict");
  // Validate a disposable candidate first, including unresolved causal deps,
  // aggregate text/history quotas, strict root/content and admitted CRDT ID.
  const base=assertDocument(this.doc);candidate(base,update,p.crdtId);Y.applyUpdate(this.doc,update,remote);assertDocument(this.doc);p.seq=seq;p.last=update.slice();this.revision++;return this.state(p,a);
 }
 close(s:TextScope,connection:string){const p=this.peers.get(connection);if(p&&sameScope(s,p.scope))this.peers.delete(connection);}
 revokeAccount(accountId:number){for(const [id,p] of this.peers)if(p.scope.accountId===accountId)this.peers.delete(id);}
 destroy(){this.closed=true;this.peers.clear();this.used.clear();this.doc.destroy();}
}

export type TextStatus="idle"|"connecting"|"ready"|"offline"|"conflict"|"revoked";
export type TextView=Readonly<{status:TextStatus;value:string;writable:boolean;pending:number;canUndo:boolean;canRedo:boolean;revision:number}>;
type Pending={seq:number;update:Uint8Array};
function boundary(value:string,pos:number){return Number.isSafeInteger(pos)&&pos>=0&&pos<=value.length&&!(pos>0&&pos<value.length&&/^[\ud800-\udbff]$/.test(value[pos-1])&&/^[\udc00-\udfff]$/.test(value[pos]));}
export class BoardTextClient{
 readonly scope:TextScope;private readonly doc=new Y.Doc();private readonly text=this.doc.getText(root);private readonly own=Symbol("own text transaction");private readonly undo=new Y.UndoManager(this.text,{trackedOrigins:new Set([this.own]),captureTimeout:0});
 private readonly clientId:string;private status:TextStatus="idle";private connection?:string;private writable=false;private pending:Pending[]=[];private nextSeq=0;private revision=0;private stopped=false;private requestEpoch=0;private active?:AbortController;private syncing?:Promise<boolean>;
 private readonly listeners=new Set<(v:TextView)=>void>();private localUpdate?:Uint8Array;private timer?:ReturnType<typeof setInterval>;
 constructor(scope:TextScope,private readonly transport:TextTransport,newID=()=>crypto.randomUUID()){
  if(!validScope(scope))throw new TextFailure("conflict");this.scope=Object.freeze({...scope});this.clientId=newID();if(!uuid(this.clientId))throw new TextFailure("conflict");this.doc.on("update",(update,origin)=>{if(origin===this.own||origin===this.undo)this.localUpdate=this.localUpdate?Y.mergeUpdates([this.localUpdate,update]):update.slice();});
 }
 snapshot():TextView{return Object.freeze({status:this.status,value:this.stopped||this.status==="conflict"?"":this.text.toString(),writable:!this.stopped&&this.status==="ready"&&this.writable&&this.pending.length<MAX_PENDING, pending:this.pending.length,canUndo:!this.stopped&&this.status==="ready"&&this.writable&&this.undo.canUndo(),canRedo:!this.stopped&&this.status==="ready"&&this.writable&&this.undo.canRedo(),revision:this.revision});}
 subscribe(fn:(v:TextView)=>void){this.listeners.add(fn);return()=>this.listeners.delete(fn);}
 private changed(){const view=this.snapshot();for(const f of this.listeners){try{f(view);}catch{/* observer cannot change CRDT authority */}}}
 private begin(){this.active?.abort();const controller=new AbortController();this.active=controller;return {controller,epoch:++this.requestEpoch};}
 private async request<T>(parent:AbortController,call:(signal:AbortSignal)=>Promise<T>):Promise<T>{const child=new AbortController(),abort=()=>child.abort();parent.signal.addEventListener("abort",abort,{once:true});const timer=setTimeout(abort,3000);if(parent.signal.aborted)abort();try{if(child.signal.aborted)throw new TextFailure("network");const interrupted=new Promise<never>((_,reject)=>child.signal.addEventListener("abort",()=>reject(new TextFailure("network")),{once:true}));return await Promise.race([call(child.signal),interrupted]);}finally{clearTimeout(timer);parent.signal.removeEventListener("abort",abort);}}
 private alive(epoch:number,c:AbortController){return !this.stopped&&this.requestEpoch===epoch&&!c.signal.aborted;}
 private fail(e:unknown){if(this.stopped)return;if(e instanceof TextFailure&&e.kind==="denied"){this.revoke();return;}if(e instanceof TextFailure&&e.kind==="conflict"){this.status="conflict";this.pending=[];this.undo.clear();this.writable=false;}else this.status="offline";this.changed();}
 private merge(raw:unknown,expectedAck?:number){const s=parseState(raw,this.scope,this.connection);if(s.revision<this.revision||s.ack>this.nextSeq||expectedAck!==undefined&&s.ack!==expectedAck)throw new TextFailure("conflict");candidate(assertDocument(this.doc),s.update,undefined,MAX_STATE);Y.applyUpdate(this.doc,s.update,remote);assertDocument(this.doc);this.connection=s.connection;this.revision=s.revision;this.writable=s.writable;if(!s.writable)this.undo.clear();if(!s.writable&&this.pending.length){this.revoke();throw new TextFailure("denied");}this.changed();return s;}
 async connect():Promise<boolean>{if(this.stopped||this.status==="conflict"||this.status==="connecting"||this.syncing)return false;if(this.status==="ready")return true;this.status="connecting";this.changed();const {controller,epoch}=this.begin();try{const raw=await this.request(controller,signal=>this.transport.open(this.scope,this.clientId,this.doc.clientID,signal));if(!this.alive(epoch,controller))return false;const s=this.merge(raw);if(!this.alive(epoch,controller))return false;if(s.ack<this.nextSeq-this.pending.length||s.ack>this.nextSeq)throw new TextFailure("conflict");this.pending=this.pending.filter(p=>p.seq>s.ack);this.status="ready";this.changed();return true;}catch(e){if(this.alive(epoch,controller))this.fail(e);return false;}}
 startPolling(){if(!this.timer&&!this.stopped)this.timer=setInterval(()=>{if(this.status==="ready")void this.sync();},300);}
 edit(index:number,deleteCount:number,insert:string):boolean{const view=this.snapshot();if(!view.writable||!safe(deleteCount,0)||!boundary(view.value,index)||!boundary(view.value,index+deleteCount)||!validLabel(insert)||!validLabel(view.value.slice(0,index)+insert+view.value.slice(index+deleteCount)))return false;if(!deleteCount&&!insert)return true;return this.mutate(()=>this.doc.transact(()=>{if(deleteCount)this.text.delete(index,deleteCount);if(insert)this.text.insert(index,insert);},this.own));}
 undoOwn(){return this.snapshot().canUndo&&this.snapshot().writable&&this.mutate(()=>{this.undo.undo();});}
 redoOwn(){return this.snapshot().canRedo&&this.snapshot().writable&&this.mutate(()=>{this.undo.redo();});}
 private mutate(run:()=>void){this.localUpdate=undefined;try{this.undo.stopCapturing();run();const update=this.localUpdate as Uint8Array|undefined;if(!update)return false;validateUpdate(update,this.doc.clientID);assertDocument(this.doc);if(this.pending.length>=MAX_PENDING||this.pending.reduce((n,p)=>n+p.update.length,update.length)>MAX_STATE)throw new TextFailure("conflict");this.pending.push({seq:++this.nextSeq,update});if(this.undo.undoStack.length>MAX_UNDO||this.undo.redoStack.length>MAX_UNDO)this.undo.clear();this.changed();return true;}catch(e){this.fail(e);return false;}finally{this.localUpdate=undefined;}}
 async sync():Promise<boolean>{if(this.syncing)return this.syncing;if(this.stopped||this.status!=="ready"||!this.connection)return false;const {controller,epoch}=this.begin();const run=(async()=>{try{let steps=0;while(this.pending.length&&steps++<4){const p=this.pending[0],raw=await this.request(controller,signal=>this.transport.submit(this.scope,this.connection!,p.seq,p.update.slice(),signal));if(!this.alive(epoch,controller))return false;this.merge(raw,p.seq);if(!this.alive(epoch,controller))return false;this.pending.shift();this.changed();}if(!this.pending.length){const raw=await this.request(controller,signal=>this.transport.read(this.scope,this.connection!,signal));if(!this.alive(epoch,controller))return false;this.merge(raw,this.nextSeq);}return this.alive(epoch,controller);}catch(e){if(this.alive(epoch,controller))this.fail(e);return false;}})();this.syncing=run;try{return await run;}finally{if(this.syncing===run)this.syncing=undefined;}}
 relative(index:number):Y.RelativePosition|undefined{if(this.stopped||this.status==="conflict"||!boundary(this.text.toString(),index))return;return Y.createRelativePositionFromTypeIndex(this.text,index);}
 resolve(position:Y.RelativePosition|undefined):number|undefined{if(this.stopped||this.status==="conflict"||!position)return;const p=Y.createAbsolutePositionFromRelativePosition(position,this.doc);return p?.type===this.text?p.index:undefined;}
 revoke(){if(this.stopped)return;this.stopped=true;this.status="revoked";this.writable=false;this.requestEpoch++;this.active?.abort();this.pending=[];this.undo.destroy();this.doc.destroy();if(this.timer)clearInterval(this.timer);this.timer=undefined;this.changed();this.listeners.clear();}
 close(){const connection=this.connection;this.revoke();if(connection)this.transport.close?.(this.scope,connection);}
}
