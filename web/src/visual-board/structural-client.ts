import {SceneIndex,MAX_OBJECTS,MAX_DEPTH,type Geometry,type Kind,type Point,type SceneObject} from "./geometry.js";

// Deliberately injected fixture transport: no fetch, route, credentials,
// persistent storage or private source projection. A new client per scope.
export type Scope=Readonly<{server:string;accountId:number;spaceId:number}>;
export type BoardMeta=Readonly<{id:string;spaceId:number;schema:1;generation:number;revision:number}>;
export type BoardObject=SceneObject&Readonly<{revision:number}>;
export type SnapshotRequest=Readonly<{limit:number;board?:string;generation?:number;revision?:number;after?:string}>;
export type Change=Readonly<{action:"create"|"update";id:string;expectedRevision:number;kind:Kind;parentId?:string|null;geometry:Geometry}>;
export type Operation=Readonly<{protocol:1;boardId:string;generation:number;baseSeq:number;clientId:string;opId:string;operations:readonly Change[]}>;
export type Transport={read(scope:Scope,req:SnapshotRequest,signal:AbortSignal):Promise<unknown>;apply(scope:Scope,req:Operation,signal:AbortSignal):Promise<unknown>};
export class BoardFailure extends Error { readonly kind:"denied"|"conflict"|"network"|"invalid-presence"|"admission-busy"; constructor(kind:"denied"|"conflict"|"network"|"invalid-presence"|"admission-busy"){super(kind);this.kind=kind;} }
export type Status="idle"|"loading"|"ready"|"pending"|"conflict"|"uncertain"|"denied"|"revoked"|"invalid"|"refresh-required";
export type View=Readonly<{status:Status;board?:BoardMeta;access?:Readonly<{canComment:boolean;canEdit:boolean}>;objects:readonly BoardObject[];scene?:SceneIndex}>;
type Base=View&{board:BoardMeta;access:NonNullable<View["access"]>;scene:SceneIndex};
type HistoryEntry=Readonly<{before:readonly Change[];after:readonly Change[]}>;
type HistoryAction="record"|"undo"|"redo";
type Pending={base:Base;request:Operation;objects:readonly BoardObject[];scene:SceneIndex;history:HistoryAction;entry?:HistoryEntry};
const MAX_HISTORY=32;
const sameGeometry=(a:Geometry,b:Geometry)=>a.x===b.x&&a.y===b.y&&a.width===b.width&&a.height===b.height&&a.rotation===b.rotation;
// Only reversible same-parent geometry. Create/reparent/delete/content and
// presentation operations are not silently undone by this draft.
function historyEntry(base:Base,changes:readonly Change[]):HistoryEntry|undefined{
  const map=new Map(base.objects.map(o=>[o.id,o])),before:Change[]=[];
  for(const c of changes){const o=map.get(c.id);if(c.action!=="update"||!o||o.parentId!==(c.parentId??undefined))return;before.push({action:"update",id:o.id,expectedRevision:o.revision,kind:o.kind,parentId:o.parentId,geometry:o.geometry});}
  if(!changes.some((c,i)=>!sameGeometry(c.geometry,before[i].geometry)))return;
  return {before,after:changes};
}
const uuid=/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const id=(value:unknown):value is string=>typeof value==="string"&&uuid.test(value)&&value!=="00000000-0000-0000-0000-000000000000";
const integer=(value:unknown,min:number):value is number=>typeof value==="number"&&Number.isSafeInteger(value)&&value>=min;
const record=(value:unknown):value is Record<string,unknown>=>!!value&&typeof value==="object"&&!Array.isArray(value);
const exact=(value:unknown,keys:readonly string[],optional:readonly string[]=[]):value is Record<string,unknown>=>record(value)&&keys.every(k=>Object.hasOwn(value,k))&&Object.keys(value).every(k=>keys.includes(k)||optional.includes(k));
const contentKinds=new Set<Kind>(["frame","group","sticky","text","shape"]);
const geometry=(value:unknown):Geometry=>{
  if(!exact(value,["x","y","width","height","rotation"])||!Object.values(value).every(n=>typeof n==="number"&&Number.isFinite(n)))throw Error("invalid board geometry");
  return Object.freeze({x:value.x as number,y:value.y as number,width:value.width as number,height:value.height as number,rotation:value.rotation as number});
};
function parsePage(raw:unknown,space:number,request:SnapshotRequest){
  if(!exact(raw,["board","access","objects"],["nextAfter"])||!exact(raw.board,["id","spaceId","schema","generation","revision"])||!exact(raw.access,["canComment","canEdit"])||!Array.isArray(raw.objects)||raw.objects.length>request.limit)throw Error("invalid board page");
  const b=raw.board,a=raw.access;
  if(!id(b.id)||b.spaceId!==space||b.schema!==1||!integer(b.generation,1)||!integer(b.revision,0)||typeof a.canComment!=="boolean"||typeof a.canEdit!=="boolean")throw Error("invalid board metadata");
  const board:BoardMeta=Object.freeze({id:b.id,spaceId:space,schema:1,generation:b.generation,revision:b.revision});
  if(request.board!==undefined&&(board.id!==request.board||board.generation!==request.generation||board.revision!==request.revision))throw new BoardFailure("conflict");
  let previous=request.after??"";const objects:BoardObject[]=[];
  for(const entry of raw.objects){
    if(!exact(entry,["id","boardId","kind","revision","geometry"],["parentId"])||!id(entry.id)||entry.id<=previous||entry.boardId!==board.id||!integer(entry.revision,1)||entry.revision>board.revision||typeof entry.kind!=="string"||(entry.parentId!==undefined&&!id(entry.parentId)))throw Error("invalid board object");
    objects.push(Object.freeze({id:entry.id,boardId:board.id,parentId:entry.parentId as string|undefined,kind:entry.kind as Kind,revision:entry.revision,geometry:geometry(entry.geometry)}));previous=entry.id;
  }
  if(raw.nextAfter!==undefined&&(!id(raw.nextAfter)||raw.nextAfter!==previous||objects.length!==request.limit))throw Error("invalid snapshot cursor");
  return {board,access:Object.freeze({canComment:a.canComment,canEdit:a.canEdit}),objects,nextAfter:raw.nextAfter as string|undefined};
}
function baseView(board:BoardMeta,access:Base["access"],objects:readonly BoardObject[]):Base{return {status:"ready",board,access,objects:Object.freeze([...objects]),scene:new SceneIndex(board.id,objects)};}
function applyPreview(base:Base,changes:readonly Change[]){
  if(!changes.length||changes.length>200)throw Error("invalid change count");
  const objects=new Map(base.objects.map(o=>[o.id,o])),seen=new Set<string>();
  for(const change of changes){
    if(!id(change.id)||seen.has(change.id)||!contentKinds.has(change.kind)||!integer(change.expectedRevision,0)||change.expectedRevision>=Number.MAX_SAFE_INTEGER||(change.parentId!=null&&(!id(change.parentId)||change.parentId===change.id)))throw Error("invalid structural change");seen.add(change.id);
    const old=objects.get(change.id);
    if(change.action==="create"?!!old||change.expectedRevision!==0:change.action!=="update"||!old||old.revision!==change.expectedRevision||old.kind!==change.kind)throw new BoardFailure("conflict");
    objects.set(change.id,Object.freeze({id:change.id,boardId:base.board.id,parentId:change.parentId??undefined,kind:change.kind,revision:change.expectedRevision+1,geometry:geometry(change.geometry)}));
  }
  const result=Object.freeze([...objects.values()]);return {objects:result,scene:new SceneIndex(base.board.id,result)};
}
function validateAck(raw:unknown,request:Operation):number{
  if(!exact(raw,["opId","generation","seq","targets"])||raw.opId!==request.opId||raw.generation!==request.generation||!integer(raw.seq,1)||raw.seq<=request.baseSeq||!Array.isArray(raw.targets)||raw.targets.length!==request.operations.length)throw Error("invalid operation receipt");
  for(let i=0;i<request.operations.length;i++){const c=request.operations[i],t=raw.targets[i];if(!exact(t,["id","revision","action"])||t.id!==c.id||t.revision!==c.expectedRevision+1||t.action!==(c.action==="create"?"created":"updated"))throw Error("invalid receipt target");}
  return raw.seq;
}
function deltaLocal(delta:Point,parentAngle:number):Point{const sin=Math.sin(parentAngle),cos=Math.cos(parentAngle);return {x:delta.x*cos+delta.y*sin,y:-delta.x*sin+delta.y*cos};}

export class StructuralBoardClient {
  readonly scope:Scope;
  private readonly transport:Transport;
  private readonly newID:()=>string;
  private readonly clientId:string;
  private readonly pageSize:number;
  private view:View={status:"idle",objects:[]};
  private stopped=false;
  private epoch=0;
  private active?:AbortController;
  private retryable?:Pending;
  private undoStack:HistoryEntry[]=[];
  private redoStack:HistoryEntry[]=[];
  private readonly listeners=new Set<(view:View)=>void>();
  constructor(scope:Scope,transport:Transport,newID:()=>string=()=>crypto.randomUUID(),pageSize=200){
    if(!scope.server||!integer(scope.accountId,1)||!integer(scope.spaceId,1)||!integer(pageSize,1)||pageSize>200)throw Error("invalid board scope");
    this.scope=Object.freeze({...scope});this.transport=transport;this.newID=newID;this.clientId=newID();if(!id(this.clientId))throw Error("invalid client identity");this.pageSize=pageSize;
  }
  snapshot():View{return this.view;}
  subscribe(listener:(view:View)=>void):()=>void{this.listeners.add(listener);return()=>this.listeners.delete(listener);}
  private set(view:View){this.view=Object.freeze(view);for(const listener of this.listeners){try{listener(this.view);}catch{/* observer failure cannot alter a verified server receipt */}}}
  private clearHistory(){this.undoStack=[];this.redoStack=[];}
  private clear(status:Status){this.retryable=undefined;this.clearHistory();this.set({status,objects:[]});}
  private begin(){this.active?.abort();const controller=new AbortController();this.active=controller;return {epoch:++this.epoch,controller};}
  private alive(epoch:number,controller:AbortController){return !this.stopped&&epoch===this.epoch&&!controller.signal.aborted;}
  revoke(){if(this.stopped)return;this.stopped=true;this.active?.abort();++this.epoch;this.clear("revoked");this.listeners.clear();}
  get canEdit(){return this.view.status==="ready"&&this.view.access?.canEdit===true;}
  get canRetry(){return !this.stopped&&this.view.status==="uncertain"&&this.retryable!==undefined;}
  get canRefresh(){return !this.stopped&&this.view.status!=="pending"&&this.view.status!=="loading"&&!this.canRetry;}
  async load():Promise<boolean>{
    if(!this.canRefresh)return false;
    const {epoch,controller}=this.begin();this.clear("loading");
    try{
      let request:SnapshotRequest={limit:this.pageSize},first:ReturnType<typeof parsePage>|undefined;const objects:BoardObject[]=[];let pages=0;
      for(;;){
        if(++pages>Math.ceil(MAX_OBJECTS/this.pageSize)+1)throw Error("snapshot page limit");
        const raw=await this.transport.read(this.scope,request,controller.signal);if(!this.alive(epoch,controller))return false;
        const page=parsePage(raw,this.scope.spaceId,request);
        if(!first)first=page;else if(page.access.canEdit!==first.access.canEdit||page.access.canComment!==first.access.canComment)throw new BoardFailure("conflict");
        objects.push(...page.objects);if(objects.length>MAX_OBJECTS)throw Error("snapshot object limit");
        if(page.nextAfter===undefined)break;
        request={limit:this.pageSize,board:first.board.id,generation:first.board.generation,revision:first.board.revision,after:page.nextAfter};
      }
      if(!first)throw Error("missing snapshot");const next=baseView(first.board,first.access,objects);if(!this.alive(epoch,controller))return false;this.set(next);return true;
    }catch(error){if(!this.alive(epoch,controller))return false;this.clear(error instanceof BoardFailure?error.kind==="denied"?"denied":error.kind==="conflict"?"conflict":"uncertain":"invalid");return false;}
  }
  private editable():Base{if(!this.canEdit)throw Error("board not editable");return this.view as Base;}
  createAt(kind:"frame"|"group"|"sticky"|"text"|"shape",center:Point,parentId?:string):Change{
    const base=this.editable();const newId=this.newID();if(!id(newId))throw Error("invalid object ID");
    const size=kind==="frame"||kind==="group"?[200,140]:kind==="sticky"?[120,80]:kind==="text"?[160,46]:[80,60];let p=center;
    if(parentId){const parent=base.scene.get(parentId);if(!parent||!(parent.kind==="frame"||parent.kind==="group"))throw Error("invalid parent");p=deltaLocal({x:center.x-parent.x,y:center.y-parent.y},parent.angle);}
    return {action:"create",id:newId,expectedRevision:0,kind,parentId,geometry:{x:p.x-size[0]/2,y:p.y-size[1]/2,width:size[0],height:size[1],rotation:0}};
  }
  private targetObjects(base:Base,ids:readonly string[]):readonly BoardObject[]{
    if(!ids.length||ids.length>200)throw Error("invalid selection movement");const selected=new Set(ids),byID=new Map(base.objects.map(o=>[o.id,o])),targets:BoardObject[]=[];
    for(const object of selected){const current=byID.get(object);if(!current)throw Error("missing selected object");let parent=current.parentId,ancestor=false,depth=0;
      while(parent){if(++depth>MAX_DEPTH)throw Error("invalid hierarchy");if(selected.has(parent)){ancestor=true;break;}parent=byID.get(parent)?.parentId;}
      if(ancestor)continue;if(!contentKinds.has(current.kind))throw Error("unsupported structural movement");targets.push(current);
    }return targets;
  }
  // Lease admission resolves only the ancestor-collapsed IDs, without building
  // a throwaway full spatial scene for a zero-distance preview.
  transformTargets(ids:readonly string[]):readonly string[]{return this.targetObjects(this.editable(),ids).map(o=>o.id);}
  previewMove(ids:readonly string[],delta:Point):{changes:readonly Change[];scene:SceneIndex}{
    const base=this.editable();if(!Number.isFinite(delta.x)||!Number.isFinite(delta.y))throw Error("invalid selection movement");const changes:Change[]=[];
    for(const current of this.targetObjects(base,ids)){
      const local=deltaLocal(delta,current.parentId?base.scene.get(current.parentId)!.angle:0);
      changes.push({action:"update",id:current.id,expectedRevision:current.revision,kind:current.kind,parentId:current.parentId,geometry:{...current.geometry,x:current.geometry.x+local.x,y:current.geometry.y+local.y}});
    }
    return {changes,scene:applyPreview(base,changes).scene};
  }
  // Resize one object around its local origin; descendants retain local
  // geometry (frame resize is not a scaling transform). Rotated world pointer
  // delta is converted to the object's axes before validating the full graph.
  previewResize(id:string,delta:Point):{changes:readonly Change[];scene:SceneIndex}{
    const base=this.editable(),o=base.objects.find(o=>o.id===id),world=base.scene.get(id);if(!o||!world||!contentKinds.has(o.kind)||!Number.isFinite(delta.x)||!Number.isFinite(delta.y))throw Error("invalid resize");
    const local=deltaLocal(delta,world.angle),geometry={...o.geometry,width:Math.max(8,o.geometry.width+local.x),height:Math.max(8,o.geometry.height+local.y)};
    const changes:Change[]=[{action:"update",id,expectedRevision:o.revision,kind:o.kind,parentId:o.parentId,geometry}];return {changes,scene:applyPreview(base,changes).scene};
  }
  get canUndo(){return this.canEdit&&this.undoStack.length>0;}
  get canRedo(){return this.canEdit&&this.redoStack.length>0;}
  async undo():Promise<boolean>{return this.history("undo");}
  async redo():Promise<boolean>{return this.history("redo");}
  private async history(action:"undo"|"redo"):Promise<boolean>{
    if(action==="undo"?!this.canUndo:!this.canRedo)return false;
    const base=this.editable(),entry=(action==="undo"?this.undoStack:this.redoStack).at(-1)!;
    const from=action==="undo"?entry.after:entry.before,to=action==="undo"?entry.before:entry.after,map=new Map(base.objects.map(o=>[o.id,o]));
    const changes:Change[]=[];
    for(let i=0;i<from.length;i++){const c=from[i],o=map.get(c.id);if(!o||o.kind!==c.kind||o.parentId!==(c.parentId??undefined)||!sameGeometry(o.geometry,c.geometry)){this.clearHistory();this.set({...base,status:"conflict"});return false;}changes.push({...to[i],expectedRevision:o.revision});}
    return this.applyHistory(changes,action,entry);
  }
  async apply(changes:readonly Change[]):Promise<boolean>{return this.applyHistory(changes,"record");}
  private async applyHistory(changes:readonly Change[],history:HistoryAction,entry?:HistoryEntry):Promise<boolean>{
    if(!this.canEdit)return false;const base=this.editable();
    try{const copy=structuredClone(changes),preview=applyPreview(base,copy),opId=this.newID();if(!id(opId))throw Error("invalid operation ID");
      const request:Operation={protocol:1,boardId:base.board.id,generation:base.board.generation,baseSeq:base.board.revision,clientId:this.clientId,opId,operations:copy};return this.send({base,request,...preview,history,entry:history==="record"?historyEntry(base,copy):entry});
    }catch{return false;}
  }
  private recordHistory(pending:Pending,contiguous:boolean){
    // Never reconstruct history from other people's snapshots, or infer which
    // unseen edits occurred in a sequence gap. A refresh also clears history.
    if(!contiguous||!pending.entry){this.clearHistory();return;}
    if(pending.history==="record"){this.redoStack=[];this.undoStack.push(pending.entry);if(this.undoStack.length>MAX_HISTORY)this.undoStack.shift();}
    else if(pending.history==="undo"){this.undoStack.pop();this.redoStack.push(pending.entry);}
    else{this.redoStack.pop();this.undoStack.push(pending.entry);}
  }
  async retry():Promise<boolean>{if(this.stopped||this.view.status!=="uncertain"||!this.retryable)return false;return this.send(this.retryable);}
  private async send(pending:Pending):Promise<boolean>{
    const {epoch,controller}=this.begin();this.retryable=undefined;this.set({...pending.base,status:"pending",objects:pending.objects,scene:pending.scene});
    try{
      const raw=await this.transport.apply(this.scope,structuredClone(pending.request),controller.signal);if(!this.alive(epoch,controller))return false;
      const seq=validateAck(raw,pending.request),board=Object.freeze({...pending.base.board,revision:seq});
      // A receipt with an intervening sequence is valid but our local model
      // isn't the entire server snapshot; no more writes until full refresh.
      const contiguous=seq===pending.request.baseSeq+1;this.recordHistory(pending,contiguous);
      this.set({...pending.base,board,objects:pending.objects,scene:pending.scene,status:contiguous?"ready":"refresh-required"});return true;
    }catch(error){if(!this.alive(epoch,controller))return false;
      if(error instanceof BoardFailure&&error.kind==="denied"){this.revoke();return false;}
      if(error instanceof BoardFailure&&error.kind==="conflict"){this.clearHistory();this.set({...pending.base,status:"conflict"});return false;}
      // Unknown outcome (including corrupt ACK): roll back visible guess, keep
      // the exact original operation in memory for explicit same-key retry.
      this.retryable=pending;this.set({...pending.base,status:"uncertain"});return false;
    }
  }
}
