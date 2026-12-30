import {BoardFailure,StructuralBoardClient,type BoardMeta,type Scope,type View} from "./structural-client.js";
export type HistoryQuery=Readonly<{boardId:string;generation:number;revision:number;before?:number;limit:number}>;
export type HistoryTarget=Readonly<{id:string;revision:number;action:"created"|"updated"|"deleted"}>;
export type HistoryEntry=Readonly<{seq:number;actorId:number;acceptedAt:string;targets:readonly HistoryTarget[]}>;
export type HistoryPage=Readonly<{board:BoardMeta;entries:readonly HistoryEntry[];nextBefore?:number}>;
export type HistoryRead=(s:Scope,q:HistoryQuery,signal:AbortSignal)=>Promise<unknown>;
export type HistoryView=Readonly<{status:"idle"|"loading"|"ready"|"stale"|"denied"|"unavailable";page?:HistoryPage}>;
const id=(v:unknown):v is string=>typeof v==="string"&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(v)&&v!=="00000000-0000-0000-0000-000000000000";
const int=(v:unknown,min:number,max=Number.MAX_SAFE_INTEGER):v is number=>typeof v==="number"&&Number.isSafeInteger(v)&&v>=min&&v<=max;
const exact=(v:unknown,keys:string[],optional:string[]=[]):v is Record<string,unknown>=>!!v&&typeof v==="object"&&!Array.isArray(v)&&keys.every(k=>Object.hasOwn(v,k))&&Object.keys(v).every(k=>keys.includes(k)||optional.includes(k));
function parse(raw:unknown,q:HistoryQuery,b:BoardMeta):HistoryPage{
 if(!exact(raw,["board","entries"],["nextBefore"])||!exact(raw.board,["id","spaceId","schema","generation","revision"])||raw.board.id!==b.id||raw.board.spaceId!==b.spaceId||raw.board.schema!==1||raw.board.generation!==q.generation||raw.board.revision!==q.revision||!Array.isArray(raw.entries)||raw.entries.length>q.limit)throw Error("history page");
 const entries:HistoryEntry[]=[];let previous=q.before;
 for(const row of raw.entries){if(!exact(row,["seq","actorId","acceptedAt","targets"])||!int(row.seq,1,q.revision)||previous!==undefined&&row.seq>=previous||!int(row.actorId,1)||typeof row.acceptedAt!=="string"||!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d{1,9})?Z$/.test(row.acceptedAt)||!Number.isFinite(Date.parse(row.acceptedAt))||!Array.isArray(row.targets)||row.targets.length<1||row.targets.length>200)throw Error("history entry");const targets:HistoryTarget[]=[],seen=new Set<string>();for(const t of row.targets){if(!exact(t,["id","revision","action"])||!id(t.id)||seen.has(t.id)||!int(t.revision,1)||(t.action!=="created"&&t.action!=="updated"&&t.action!=="deleted"))throw Error("history target");seen.add(t.id);targets.push(Object.freeze({id:t.id,revision:t.revision,action:t.action}));}previous=row.seq;entries.push(Object.freeze({seq:row.seq,actorId:row.actorId,acceptedAt:row.acceptedAt,targets:Object.freeze(targets)}));}
 if(Object.hasOwn(raw,"nextBefore")&&(!int(raw.nextBefore,1,q.revision)||entries.length!==q.limit||raw.nextBefore!==previous))throw Error("history cursor");return Object.freeze({board:Object.freeze({...b}),entries:Object.freeze(entries),...(raw.nextBefore===undefined?{}:{nextBefore:raw.nextBefore as number})});
}
// Current snapshot only, no storage/cache or automatic history fetch. Any
// head/scope/view change aborts and clears payload, including transient reload.
export class BoardHistoryClient{
 private view:HistoryView={status:"idle"};private listeners=new Set<(v:HistoryView)=>void>();private controller?:AbortController;private bound?:View;private epoch=0;private closed=false;private cursor?:number;private back:(number|undefined)[]=[];private readonly unsubscribe:()=>void;
 constructor(readonly board:StructuralBoardClient,private readonly read:HistoryRead,private readonly valid:()=>boolean=()=>true){this.unsubscribe=board.subscribe(v=>{if(this.bound&&v!==this.bound)this.reset("stale");else this.emit();});}
 snapshot(){return this.view;}subscribe(f:(v:HistoryView)=>void){this.listeners.add(f);return()=>this.listeners.delete(f);}
 private emit(){for(const f of this.listeners){try{f(this.view);}catch{}}}
 private set(v:HistoryView){this.view=Object.freeze(v);this.emit();}
 get canRead(){const v=this.board.snapshot();return !this.closed&&this.valid()&&v.status==="ready"&&!!v.board&&!!v.scene&&this.view.status!=="loading"&&this.view.status!=="denied";}
 get canOlder(){return this.canRead&&this.view.status==="ready"&&this.view.page?.nextBefore!==undefined;}
 get canNewer(){return this.canRead&&this.view.status==="ready"&&this.back.length>0;}
 private reset(status:HistoryView["status"]){this.controller?.abort();this.controller=undefined;this.bound=undefined;++this.epoch;this.cursor=undefined;this.back=[];this.set({status});}
 suspend(){if(!this.closed)this.reset("idle");}
 close(){if(this.closed)return;this.closed=true;this.reset("idle");this.unsubscribe();this.listeners.clear();}
 async newest(){return this.load(undefined,[]);}
 async older(){if(!this.canOlder)return false;const back=[...this.back,this.cursor].slice(-128);return this.load(this.view.page!.nextBefore,back);}
 async newer(){if(!this.canNewer)return false;const back=[...this.back],before=back.pop();return this.load(before,back);}
 private async load(before:number|undefined,back:(number|undefined)[]){if(!this.canRead)return false;const view=this.board.snapshot(),b=view.board!,q:HistoryQuery={boardId:b.id,generation:b.generation,revision:b.revision,limit:4,...(before===undefined?{}:{before})};this.controller?.abort();const controller=this.controller=new AbortController(),epoch=++this.epoch;this.bound=view;this.set({status:"loading"});const alive=()=>!this.closed&&this.valid()&&!controller.signal.aborted&&this.epoch===epoch&&this.bound===view&&this.board.snapshot()===view;
  try{const raw=await this.read(this.board.scope,q,controller.signal);if(!alive()){if(this.epoch===epoch&&!this.closed)this.reset("stale");return false;}const page=parse(raw,q,b);this.cursor=before;this.back=back;this.set({status:"ready",page});return true;}catch(e){if(alive())this.reset(e instanceof BoardFailure&&e.kind==="denied"?"denied":e instanceof BoardFailure&&e.kind==="conflict"?"stale":"unavailable");else if(this.epoch===epoch&&!this.closed)this.reset("stale");return false;}}
}
