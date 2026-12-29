import {StructuralBoardClient,BoardFailure,type Scope,type View,type BoardObject} from "./structural-client.js";
import {PresentationProjection} from "./presentation-projection.js";
import {PresentationScene,type LabelStyle,type Line} from "./presentation.js";
import {MAX_OBJECTS,type Point} from "./geometry.js";
type WorkflowRequest=Readonly<{template:"workflow-v1";protocol:1;boardId:string;generation:number;baseSeq:number;clientId:string;opId:string;x:number;y:number;frameId:string;firstId:string;secondId:string;arrowId:string}>;
type Plan=Readonly<{request:WorkflowRequest;scene:PresentationScene;base:View;presentation:PresentationScene}>;
type Status="idle"|"preview"|"sending"|"uncertain"|"refreshing"|"accepted"|"conflict"|"unavailable"|"revoked";
type State=Readonly<{status:Status;preview?:PresentationScene;notice?:string}>;
export type WorkflowTransport=(scope:Scope,q:WorkflowRequest,signal:AbortSignal)=>Promise<unknown>;
const validID=(s:unknown):s is string=>typeof s==="string"&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(s)&&s!=="00000000-0000-0000-0000-000000000000";
const exact=(v:unknown,keys:string[]):v is Record<string,unknown>=>!!v&&typeof v==="object"&&!Array.isArray(v)&&Object.keys(v).length===keys.length&&keys.every(k=>Object.hasOwn(v,k));
function geometry(q:WorkflowRequest):BoardObject[]{
 return [{id:q.frameId,boardId:q.boardId,kind:"frame",revision:1,geometry:{x:q.x,y:q.y,width:600,height:240,rotation:0}},{id:q.firstId,boardId:q.boardId,parentId:q.frameId,kind:"shape",revision:1,geometry:{x:40,y:80,width:200,height:100,rotation:0}},{id:q.secondId,boardId:q.boardId,parentId:q.frameId,kind:"shape",revision:1,geometry:{x:360,y:80,width:200,height:100,rotation:0}}];
}
function styles(q:WorkflowRequest):{labels:LabelStyle[];lines:Line[]}{return {labels:[{objectId:q.frameId,label:"Simple workflow",color:"slate"},{objectId:q.firstId,label:"Start",color:"sky"},{objectId:q.secondId,label:"Finish",color:"mint"}],lines:[{id:q.arrowId,color:"slate",arrow:true,from:{anchor:{objectId:q.firstId,side:"right"}},to:{anchor:{objectId:q.secondId,side:"left"}}}]};}
function validateAck(raw:unknown,q:WorkflowRequest){
 if(!exact(raw,["opId","generation","seq","targets"])||raw.opId!==q.opId||raw.generation!==q.generation||raw.seq!==q.baseSeq+1||!Number.isSafeInteger(raw.seq)||!Array.isArray(raw.targets)||raw.targets.length!==4)throw Error("invalid workflow receipt");
 const targets=raw.targets;[q.frameId,q.firstId,q.secondId,q.arrowId].forEach((id,i)=>{const t=targets[i];if(!exact(t,["id","revision","action"])||t.id!==id||t.revision!==1||t.action!=="created")throw Error("invalid workflow target");});
}
function matches(view:View,p:PresentationScene,q:WorkflowRequest){
 for(const expected of geometry(q)){const o=view.objects.find(x=>x.id===expected.id);if(!o||o.kind!==expected.kind||o.parentId!==expected.parentId||o.revision!==1||Object.keys(expected.geometry).some(k=>o.geometry[k as keyof typeof o.geometry]!==expected.geometry[k as keyof typeof expected.geometry]))return false;}
 const expected=styles(q);for(const l of expected.labels){const actual=p.style(l.objectId);if(!actual||actual.label!==l.label||actual.color!==l.color)return false;}
 const actual=p.data.lines.find(l=>l.id===q.arrowId),line=expected.lines[0];return !!actual&&actual.color===line.color&&actual.arrow&&actual.from.anchor?.objectId===q.firstId&&actual.from.anchor.side==="right"&&actual.to.anchor?.objectId===q.secondId&&actual.to.anchor.side==="left";
}
// Dedicated read-only editor panel owns this structural client/projection.
// Never passes a mixed receipt to the ordinary StructuralBoardClient. No
// concurrent structural writer in this panel; exact server revision is CAS.
export class WorkflowTemplateChooser{
 private state:State={status:"idle"};private plan?:Plan;private active?:AbortController;private epoch=0;private closed=false;private ownRefresh=false;private readonly listeners=new Set<()=>void>();private readonly unsubscribe:()=>void;private readonly unsubscribeProjection:()=>void;private readonly clientId:string;
 constructor(readonly board:StructuralBoardClient,readonly projection:PresentationProjection,private readonly apply:WorkflowTransport,private readonly newID=()=>crypto.randomUUID()){
  if(projection.board!==board)throw Error("template projection scope mismatch");this.clientId=newID();if(!validID(this.clientId))throw Error("invalid template client");
  this.unsubscribe=board.subscribe(v=>{if(v.status==="revoked"||v.status==="denied"){this.revoke();return;}if(!this.ownRefresh)this.invalidate();});
  this.unsubscribeProjection=projection.subscribe(()=>{if(!this.ownRefresh)this.invalidate();});
 }
 snapshot(){return this.state;}
 subscribe(fn:()=>void){this.listeners.add(fn);return ()=>this.listeners.delete(fn);}
 private set(s:State){this.state=Object.freeze(s);for(const fn of this.listeners){try{fn();}catch{}}}
 private invalidate(){if(this.closed)return;const unknown=this.state.status==="sending"||this.state.status==="uncertain";if(unknown){this.board.revoke();return;}this.active?.abort();++this.epoch;this.plan=undefined;this.set({status:"unavailable",notice:"Board changed. Refresh first."});}
 private revoke(){if(this.closed)return;this.closed=true;this.active?.abort();++this.epoch;this.plan=undefined;this.projection.close();this.set({status:"revoked"});this.unsubscribe();this.unsubscribeProjection();}
 close(){this.revoke();this.board.revoke();this.listeners.clear();}
 get canPreview(){return !this.closed&&["idle","accepted","preview"].includes(this.state.status)&&this.board.canEdit&&!!this.projection.snapshot();}
 get canRefresh(){return !this.closed&&["idle","accepted","unavailable","conflict","preview"].includes(this.state.status);}
 async refresh(){
  if(!this.canRefresh)return false;this.plan=undefined;const epoch=++this.epoch;this.ownRefresh=true;this.set({status:"refreshing"});
  try{const ok=await this.board.load()&&await this.projection.refresh();if(this.closed||epoch!==this.epoch)return false;this.set(ok?{status:"idle"}:{status:"unavailable",notice:"Current board unavailable."});return ok;}finally{this.ownRefresh=false;}
 }
 preview(center:Point){
  if(!this.canPreview)return false;const base=this.board.snapshot(),p=this.projection.snapshot()!,b=base.board!;
  try{if(base.objects.length+p.data.lines.length+4>MAX_OBJECTS||!Number.isFinite(center.x)||!Number.isFinite(center.y))throw Error("template limit");
   const reserved=new Set([...base.objects.map(o=>o.id),...p.data.lines.map(l=>l.id),this.clientId]),fresh=()=>{const id=this.newID();if(!validID(id)||reserved.has(id))throw Error("fresh ID collision");reserved.add(id);return id;};
   const q:WorkflowRequest=Object.freeze({template:"workflow-v1",protocol:1,boardId:b.id,generation:b.generation,baseSeq:b.revision,clientId:this.clientId,opId:fresh(),x:center.x-300,y:center.y-120,frameId:fresh(),firstId:fresh(),secondId:fresh(),arrowId:fresh()});
   // Validate against full current graph/limits before preview; preview itself
   // renders only explicit code-owned prospective native template, not data.
   const extra=styles(q);new PresentationScene(b.id,[...base.objects,...geometry(q)],{labels:[...p.data.labels,...extra.labels],lines:[...p.data.lines,...extra.lines]});
   const scene=new PresentationScene(b.id,geometry(q),extra);this.plan=Object.freeze({request:q,scene,base,presentation:p});this.set({status:"preview",preview:scene,notice:"Preview only. Insert creates three native objects and one connector."});return true;
  }catch{this.plan=undefined;this.set({status:"idle",notice:"Template unavailable at this position or capacity."});return false;}
 }
 cancel(){if(this.state.status!=="preview")return;this.plan=undefined;this.set({status:"idle",notice:"Preview cancelled."});}
 async confirm(){if(this.state.status!=="preview")return false;return this.send();}
 async retry(){if(this.state.status!=="uncertain")return false;return this.send();}
 private async send(){
  const p=this.plan;if(this.closed||!p||!this.board.canEdit||this.board.snapshot()!==p.base||this.projection.snapshot()!==p.presentation)return false;
  const controller=new AbortController(),epoch=++this.epoch;this.active=controller;this.set({status:"sending"});
  const alive=()=>!this.closed&&this.epoch===epoch&&!controller.signal.aborted;
  try{const raw=await this.apply(this.board.scope,p.request,controller.signal);if(!alive())return false;validateAck(raw,p.request);}
  catch(e){if(!alive())return false;if(e instanceof BoardFailure&&e.kind==="denied"){this.board.revoke();return false;}if(e instanceof BoardFailure&&e.kind==="conflict"){this.plan=undefined;this.set({status:"conflict",notice:"Board changed. Refresh before inserting."});return false;}this.set({status:"uncertain",notice:"Outcome unknown. Retry the same operation."});return false;}
  // Exact acceptance is known: never retry a write because a subsequent read
  // failed. Re-read independent geometry and presentation; no optimistic paint.
  this.plan=undefined;this.ownRefresh=true;this.set({status:"refreshing",notice:"Accepted. Reading current board…"});
  try{
   if(!await this.board.load()||!alive()||!await this.projection.refresh()||!alive()){if(alive())this.set({status:"unavailable",notice:"Template accepted; current view unavailable. Refresh, do not insert again."});return false;}
   const v=this.board.snapshot(),b=v.board!,current=this.projection.snapshot()!;
   if(b.id!==p.request.boardId||b.generation!==p.request.generation||b.revision<p.request.baseSeq+1){this.board.revoke();return false;}
   if(b.revision===p.request.baseSeq+1&&!matches(v,current,p.request)){this.board.revoke();return false;}
   this.set({status:"accepted",notice:b.revision===p.request.baseSeq+1?"Workflow inserted. Verified current presentation.":"Workflow accepted; newer current revision shown."});return true;
  }finally{this.ownRefresh=false;}
 }
}

export function mountWorkflowTemplateChooser(host:HTMLElement,chooser:WorkflowTemplateChooser,center:()=>Point,render:(host:HTMLElement,scene:PresentationScene)=>()=>void){
 const root=document.createElement("section"),controls=document.createElement("div"),view=document.createElement("div"),status=document.createElement("output");
 root.className="visual-board-workflow-chooser";root.setAttribute("aria-label","Rich board template");view.className="visual-board-workflow-view";status.setAttribute("aria-live","polite");
 const button=(label:string)=>{const b=document.createElement("button");b.type="button";b.textContent=label;controls.append(b);return b;};
 const refresh=button("Refresh native presentation"),preview=button("Preview simple workflow"),insert=button("Insert simple workflow"),cancel=button("Cancel workflow preview"),retry=button("Retry workflow insertion");root.append(controls,status,view);host.append(root);
 let dispose:()=>void=()=>{};const abort=new AbortController();
 function update(){dispose();dispose=()=>{};view.replaceChildren();const state=chooser.snapshot();status.textContent=state.notice??state.status;preview.disabled=!chooser.canPreview;refresh.disabled=!chooser.canRefresh;insert.hidden=cancel.hidden=state.status!=="preview";retry.hidden=state.status!=="uncertain";const scene=state.preview??(["idle","accepted","conflict"].includes(state.status)?chooser.projection.snapshot():undefined);if(scene)dispose=render(view,scene);root.hidden=state.status==="revoked";}
 const unsub=chooser.subscribe(update);refresh.addEventListener("click",()=>void chooser.refresh(),{signal:abort.signal});preview.addEventListener("click",()=>chooser.preview(center()),{signal:abort.signal});insert.addEventListener("click",()=>void chooser.confirm(),{signal:abort.signal});cancel.addEventListener("click",()=>chooser.cancel(),{signal:abort.signal});retry.addEventListener("click",()=>void chooser.retry(),{signal:abort.signal});update();
 return {dispose(){abort.abort();unsub();dispose();chooser.close();root.remove();}};
}
