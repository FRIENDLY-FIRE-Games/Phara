import {StructuralBoardClient,BoardFailure,type Scope,type BoardMeta,type View} from "./structural-client.js";
import {PresentationScene} from "./presentation.js";
import {MAX_OBJECTS} from "./geometry.js";
type Query=Readonly<{boardId:string;generation:number;revision:number;kind:"labels"|"lines";limit:number;after?:string}>;
export type PresentationTransport=(scope:Scope,q:Query,signal:AbortSignal)=>Promise<unknown>;
const exact=(v:unknown,keys:string[],optional:string[]=[]):v is Record<string,unknown>=>!!v&&typeof v==="object"&&!Array.isArray(v)&&keys.every(k=>Object.hasOwn(v,k))&&Object.keys(v).every(k=>keys.includes(k)||optional.includes(k));
const id=(s:unknown):s is string=>typeof s==="string"&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(s)&&s!=="00000000-0000-0000-0000-000000000000";
const sameBoard=(v:unknown,b:BoardMeta)=>exact(v,["id","spaceId","schema","generation","revision"])&&v.id===b.id&&v.spaceId===b.spaceId&&v.schema===1&&v.generation===b.generation&&v.revision===b.revision;

// A read-only native projection tied to exactly one current geometry View.
// Publish only after all pages validate; clear synchronously on any geometry
// change, revoke, refresh or failure. No optimistic styling, writes or cache.
export class PresentationProjection {
 private value?:PresentationScene;
 private lineVersions=new Map<string,number>();
 private admitted?:View;
 private active?:AbortController;
 private epoch=0;
 private closed=false;
 private readonly listeners=new Set<()=>void>();
 private readonly unsubscribe:()=>void;
 constructor(readonly board:StructuralBoardClient,private readonly read:PresentationTransport,private readonly limit=32){
  if(!Number.isInteger(limit)||limit<1||limit>32)throw Error("invalid presentation page size");
  this.unsubscribe=board.subscribe(()=>this.clear());
 }
 snapshot(){return !this.closed&&this.board.snapshot()===this.admitted?this.value:undefined;}
 lineVersion(id:string){return this.snapshot()?this.lineVersions.get(id):undefined;}
 subscribe(fn:()=>void){this.listeners.add(fn);return ()=>this.listeners.delete(fn);}
 private emit(){for(const fn of this.listeners){try{fn();}catch{}}}
 private clear(){this.active?.abort();++this.epoch;this.value=undefined;this.lineVersions.clear();this.admitted=undefined;this.emit();}
 close(){if(this.closed)return;this.closed=true;this.clear();this.unsubscribe();this.listeners.clear();}
 async refresh(){
  this.clear();const view=this.board.snapshot();if(this.closed||view.status!=="ready"||!view.board||!view.scene)return false;
  const b=view.board,epoch=this.epoch,controller=new AbortController();this.active=controller;
  const alive=()=>!this.closed&&!controller.signal.aborted&&this.epoch===epoch&&this.board.snapshot()===view;
  try{
   const labels:unknown[]=[],lines:unknown[]=[],lineVersions=new Map<string,number>();
   for(const kind of ["labels","lines"] as const){
    let after:string|undefined,pages=0;
    for(;;){
     if(++pages>Math.ceil(MAX_OBJECTS/this.limit)+1)throw Error("presentation page cap");
     const q:Query={boardId:b.id,generation:b.generation,revision:b.revision,kind,limit:this.limit,...(after?{after}:{})};
     const raw=await this.read(this.board.scope,q,controller.signal);if(!alive())return false;
     if(!exact(raw,["board","kind","labels","lines"],["nextAfter"])||!sameBoard(raw.board,b)||raw.kind!==kind||!Array.isArray(raw.labels)||!Array.isArray(raw.lines)||raw.labels.length+raw.lines.length>this.limit||(kind==="labels"?raw.lines.length:raw.labels.length))throw Error("invalid presentation page");
     const entries=kind==="labels"?raw.labels:raw.lines;let prev=after??"";
     for(const item of entries){
      if(kind==="labels"){
       if(!exact(item,["objectId","label","color"])||!id(item.objectId)||item.objectId<=prev)throw Error("invalid label page");prev=item.objectId;labels.push(item);
      }else{
       if(!exact(item,["id","from","to","color","arrow","revision"])||!id(item.id)||item.id<=prev||!Number.isSafeInteger(item.revision)||Number(item.revision)<1||Number(item.revision)>b.revision)throw Error("invalid line page");prev=item.id;const {revision,...line}=item;lineVersions.set(item.id,Number(revision));lines.push(line);
      }
      if(labels.length>view.objects.length||lines.length>MAX_OBJECTS-view.objects.length)throw Error("presentation total cap");
     }
     if(raw.nextAfter===undefined)break;
     if(!id(raw.nextAfter)||raw.nextAfter!==prev||entries.length!==this.limit)throw Error("invalid presentation cursor");after=raw.nextAfter;
    }
   }
   const value=new PresentationScene(b.id,view.objects,{labels,lines});if(!alive())return false;this.value=value;this.lineVersions=lineVersions;this.admitted=view;this.emit();return true;
  }catch(e){if(!alive())return false;this.clear();if(e instanceof BoardFailure&&e.kind==="denied")this.board.revoke();return false;}
 }
}
