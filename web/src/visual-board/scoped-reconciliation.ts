import {StructuralBoardClient,type Scope,type View,type Transport} from "./structural-client.js";

// A separate, route-free draft projection. The authenticated server must
// evaluate current board AND source ACL; a board snapshot/cache grant does not
// authorize a task card. This helper never persists or requests source IDs.
export type ReferenceRequest=Readonly<{boardId:string;generation:number;revision:number;objectId:string;objectRevision:number}>;
export type TaskCard=Readonly<{objectId:string;spaceId:number;targetId:number;label:string;version:number;canEdit:boolean}>;
export class ReferenceFailure extends Error {constructor(readonly kind:"source-denied"|"board-denied"|"network"){super(kind);}}
export type ReferenceTransport={read(scope:Scope,request:ReferenceRequest,signal:AbortSignal):Promise<unknown>};
const MAX_VISIBLE_CARDS=32;
const integer=(v:unknown,min:number):v is number=>typeof v==="number"&&Number.isSafeInteger(v)&&v>=min;
const uuid=(v:unknown):v is string=>typeof v==="string"&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(v)&&v!=="00000000-0000-0000-0000-000000000000";
const exact=(v:unknown,keys:readonly string[],optional:readonly string[]=[]):v is Record<string,unknown>=>!!v&&typeof v==="object"&&!Array.isArray(v)&&keys.every(k=>Object.hasOwn(v,k))&&Object.keys(v).every(k=>keys.includes(k)||optional.includes(k));
function parse(raw:unknown,req:ReferenceRequest):TaskCard|undefined{
 if(!exact(raw,["boardId","generation","revision","objectId","objectRevision","available"],["target"])||raw.boardId!==req.boardId||raw.generation!==req.generation||raw.revision!==req.revision||raw.objectId!==req.objectId||raw.objectRevision!==req.objectRevision||typeof raw.available!=="boolean")throw Error("invalid projection envelope");
 if(!raw.available){if(Object.hasOwn(raw,"target"))throw Error("redacted projection includes target");return;}
 const t=raw.target;if(!exact(t,["kind","spaceId","targetId","label","version","canEdit"])||t.kind!=="task"||!integer(t.spaceId,1)||!integer(t.targetId,1)||!integer(t.version,1)||typeof t.canEdit!=="boolean"||typeof t.label!=="string"||t.label.length>1024||new TextEncoder().encode(t.label).length>1024||/[\u0000-\u001f\u007f-\u009f]|[\ud800-\udfff]/u.test(t.label))throw Error("invalid task projection");
 return Object.freeze({objectId:req.objectId,spaceId:t.spaceId,targetId:t.targetId,label:t.label,version:t.version,canEdit:t.canEdit});
}
function requestFor(view:View,id:string):ReferenceRequest|undefined{
 if(view.status!=="ready"||!view.board||!uuid(id))return;
 const object=view.objects.find(o=>o.id===id);if(!object||object.kind!=="reference")return;
 return {boardId:view.board.id,generation:view.board.generation,revision:view.board.revision,objectId:id,objectRevision:object.revision};
}
function same(a:ReferenceRequest|undefined,b:ReferenceRequest){return a!==undefined&&Object.keys(b).every(k=>a[k as keyof ReferenceRequest]===b[k as keyof ReferenceRequest]);}

export class TaskCardGate{
 private cards=new Map<string,TaskCard>();
 private requests=new Map<string,AbortController>();
 private stopped=false;
 private readonly unsubscribe:()=>void;
 constructor(private readonly board:StructuralBoardClient,private readonly transport:ReferenceTransport,private readonly changed:()=>void){
  // Deliberately conservative: any board reconciliation/operation transition
  // invalidates old projections, which are fetched separately from geometry.
  this.unsubscribe=board.subscribe(()=>this.invalidate());
 }
 snapshot():readonly TaskCard[]{return Object.freeze([...this.cards.values()]);}
 invalidate(objectId?:string){
  if(objectId===undefined){for(const c of this.requests.values())c.abort();this.requests.clear();this.cards.clear();}
  else{this.requests.get(objectId)?.abort();this.requests.delete(objectId);this.cards.delete(objectId);}
  this.changed();
 }
 // An independent source-access event may provide only the board object ID,
 // or invalidate all visible projections; never depend on private source IDs.
 async load(objectId:string):Promise<boolean>{
  if(this.stopped)return false;const req=requestFor(this.board.snapshot(),objectId);if(!req)return false;
  const known=this.cards.has(objectId)||this.requests.has(objectId);if(!known&&new Set([...this.cards.keys(),...this.requests.keys()]).size>=MAX_VISIBLE_CARDS)return false;
  this.invalidate(objectId);if(this.stopped||!same(requestFor(this.board.snapshot(),objectId),req))return false;const controller=new AbortController();this.requests.set(objectId,controller);
  const alive=()=>!this.stopped&&!controller.signal.aborted&&this.requests.get(objectId)===controller&&same(requestFor(this.board.snapshot(),objectId),req);
  try{const raw=await this.transport.read(this.board.scope,req,controller.signal);if(!alive())return false;const card=parse(raw,req);if(card)this.cards.set(objectId,card);this.changed();return card!==undefined;}
  catch(error){if(!alive())return false;if(error instanceof ReferenceFailure&&error.kind==="board-denied"){this.board.revoke();return false;}this.cards.delete(objectId);this.changed();return false;}
  finally{if(this.requests.get(objectId)===controller)this.requests.delete(objectId);}
 }
 close(){if(this.stopped)return;this.stopped=true;this.unsubscribe();this.invalidate();}
}

export type SessionView=Readonly<{scope?:Scope;board?:View;cards:readonly TaskCard[]}>;
export type SessionTransport=Readonly<{board:Transport;references:ReferenceTransport}>;
type Current={board:StructuralBoardClient;cards:TaskCardGate;unsubscribe:()=>void};
// Owns one visible scope; never reuses client instances on switch/re-login,
// even when all server-issued IDs collide. No offline/read grant is inferred.
export class ScopedBoardSession{
 private current?:Current;
 private readonly listeners=new Set<(view:SessionView)=>void>();
 snapshot():SessionView{const x=this.current;return Object.freeze(x?{scope:x.board.scope,board:x.board.snapshot(),cards:x.cards.snapshot()}:{cards:Object.freeze([])});}
 subscribe(fn:(view:SessionView)=>void){this.listeners.add(fn);return()=>this.listeners.delete(fn);}
 private changed(){const view=this.snapshot();for(const f of this.listeners){try{f(view);}catch{/* observer cannot alter scope */}}}
 activate(scope:Scope,transport:SessionTransport,newID?:()=>string,pageSize=200){
  // Origin must be canonical, HTTPS, no hidden credential/path/query; actual
  // selected server/account/space and current auth supplied by trusted adapter.
  this.revoke();let origin:URL;try{origin=new URL(scope.server);}catch{throw Error("invalid board origin");}if(origin.protocol!=="https:"||origin.origin!==scope.server)throw Error("invalid board origin");
  const board=new StructuralBoardClient(scope,transport.board,newID,pageSize);let current:Current;
  const gate=new TaskCardGate(board,transport.references,()=>{if(this.current===current)this.changed();});
  current={board,cards:gate,unsubscribe:board.subscribe(()=>{if(this.current===current)this.changed();})};this.current=current;this.changed();return {board,cards:gate};
 }
 // Must be called synchronously on logout, account disable, origin or account
 // switch, or board access revoke BEFORE displaying a different scope.
 revoke(){const prior=this.current;this.current=undefined;if(prior){prior.unsubscribe();prior.cards.close();prior.board.revoke();}this.changed();}
}
