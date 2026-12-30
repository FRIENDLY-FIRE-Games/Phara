import {StructuralBoardClient,BoardFailure,type Scope,type Transport,type Operation,type Change} from "./structural-client.js";
import {validLabel,palette,type Side,type Color} from "./presentation.js";
import {MAX_COORDINATE,MAX_OBJECTS,MIN_SCALE,MAX_SCALE,type Point,type Camera} from "./geometry.js";

// Injected live HTTP adapter. No direct fetch/credentials or persistence; one
// instance per current authenticated scope. Runtime mode requires durable head.
export type LiveTransport={request(scope:Scope,body:Readonly<Record<string,unknown>>,signal:AbortSignal):Promise<unknown>};
export type LivePeer=Readonly<{participant:number;accountId:number;seq:number;cursor?:Point;selected:readonly string[]}>;
export type LiveStatus="idle"|"joining"|"connected"|"offline"|"revoked";
export type PresenterCamera=Readonly<{x:number;y:number;scale:number}>;
export type LivePresenter=Readonly<{ownerParticipant:number;session:number;camera:PresenterCamera}>;
export type LiveTimer=Readonly<{ownerParticipant:number;durationSeconds:number;remainingMs:number}>;
export type LiveVoting=Readonly<{ownerParticipant:number;round:number;choices:readonly string[];open:boolean;ownChoice?:string;results?:readonly Readonly<{choice:string;count:number}>[]}>;
export type LiveView=Readonly<{status:LiveStatus;peers:readonly LivePeer[];lease:"none"|"acquiring"|"held";participant?:number;timer?:LiveTimer;timerBusy:boolean;presenter?:LivePresenter;presenterBusy:boolean;voting?:LiveVoting;votingBusy:boolean}>;
type DeleteOperation=Readonly<{protocol:1;boardId:string;generation:number;baseSeq:number;clientId:string;opId:string;objectId:string;expectedRevision:number;confirm:true}>;
type LabelOperation=Readonly<{protocol:1;boardId:string;generation:number;baseSeq:number;clientId:string;opId:string;objectId:string;expectedRevision:number;label:string}>;
export type ConnectorAnchor=Readonly<{objectId:string;side:Side;expectedRevision:number}>;
type ConnectorOperation=Readonly<{protocol:1;boardId:string;generation:number;baseSeq:number;clientId:string;opId:string;lineId:string;fromObjectId:string;fromSide:Side;fromExpectedRevision:number;toObjectId:string;toSide:Side;toExpectedRevision:number;color:Color;arrow:boolean;expectedRevision?:number;confirm?:true;end?:"from"|"to";newObjectId?:string;newSide?:Side;newExpectedRevision?:number}>;
type ConnectorAction="connector-create"|"connector-update"|"connector-delete"|"connector-reanchor";
type ChildOperation=Readonly<{protocol:1;boardId:string;generation:number;baseSeq:number;clientId:string;opId:string;childId:string;parentId:string;parentExpectedRevision:number;kind:"frame"|"sticky"|"text"|"shape";geometry:Change["geometry"]}>;
type UngroupOperation=Readonly<{protocol:1;boardId:string;generation:number;baseSeq:number;clientId:string;opId:string;groupId:string;parentId:string;parentExpectedRevision:number;groupExpectedRevision:number;leaves:readonly Readonly<{id:string;expectedRevision:number}>[];confirm:true}>;
type GroupOperation=Readonly<{protocol:1;boardId:string;generation:number;baseSeq:number;clientId:string;opId:string;groupId:string;parentId:string;parentExpectedRevision:number;leaves:readonly Readonly<{id:string;expectedRevision:number}>[]}>;
type InverseIdentity=Readonly<{protocol:1;boardId:string;generation:number;baseSeq:number;clientId:string;opId:string}>;
type ReparentInverseOperation=Readonly<InverseIdentity&{direction:"undo"|"redo";original:ReparentOperation;undo?:InverseIdentity;confirm:true}>;
type ReparentOperation=Readonly<{protocol:1;boardId:string;generation:number;baseSeq:number;clientId:string;opId:string;objectId:string;objectExpectedRevision:number;fromParentId:string;fromExpectedRevision:number;toParentId:string;toExpectedRevision:number}>;
type Grant={fence:number;targets:readonly string[];deadline:number;epoch:number};
const uuid=(v:unknown):v is string=>typeof v==="string"&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(v)&&v!=="00000000-0000-0000-0000-000000000000";
const number=(v:unknown,min:number):v is number=>typeof v==="number"&&Number.isSafeInteger(v)&&v>=min;
const exact=(v:unknown,keys:readonly string[],opt:readonly string[]=[]):v is Record<string,unknown>=>!!v&&typeof v==="object"&&!Array.isArray(v)&&keys.every(k=>Object.hasOwn(v,k))&&Object.keys(v).every(k=>keys.includes(k)||opt.includes(k));
// Both live 429 response codes are emitted before command dispatch. Only
// join/presence admission can safely retry automatically; no durable writes,
// lease commands, malformed responses, or generic network failures qualify.
export function isLiveAdmissionBusy(action:unknown,status:number,payload:unknown):boolean{return (action==="join"||action==="presence")&&status===429&&exact(payload,["error"])&&(payload.error==="board-live"||payload.error==="board-busy");}
const LIVE_COMPLETION_GAP_MS=60;
const point=(v:unknown):v is Point=>exact(v,["x","y"])&&typeof v.x==="number"&&typeof v.y==="number"&&Number.isFinite(v.x)&&Number.isFinite(v.y)&&Math.abs(v.x)<=MAX_COORDINATE&&Math.abs(v.y)<=MAX_COORDINATE;
const sorted=(ids:readonly string[])=>[...ids].sort();
const same=(a:readonly string[],b:readonly string[])=>a.length===b.length&&a.every((id,i)=>id===b[i]);
const pause=(ms:number)=>new Promise<void>(resolve=>setTimeout(resolve,ms));
const conflict=()=>new BoardFailure("conflict"),network=()=>new BoardFailure("network");
function parsePeers(raw:unknown,own:number):readonly LivePeer[]{
 if(!exact(raw,["ok","presence"],["timer","presenter","voting","head"])||raw.ok!==true||!Array.isArray(raw.presence)||raw.presence.length>30)throw network();const peers:LivePeer[]=[],seen=new Set<number>();
 for(const p of raw.presence){if(!exact(p,["participant","accountId","seq"],["cursor","selected"])||!number(p.participant,1)||seen.has(p.participant)||!number(p.accountId,1)||!number(p.seq,0)||(p.cursor!==undefined&&!point(p.cursor))||(p.selected!==undefined&&(!Array.isArray(p.selected)||p.selected.length>32||!p.selected.every(uuid)||new Set(p.selected).size!==p.selected.length)))throw network();seen.add(p.participant);if(p.participant!==own)peers.push(Object.freeze({participant:p.participant,accountId:p.accountId,seq:p.seq,cursor:p.cursor?Object.freeze({...p.cursor as Point}):undefined,selected:Object.freeze([...(p.selected as string[]|undefined??[])])}));}return Object.freeze(peers);
}
function parseTimer(raw:unknown):LiveTimer|undefined{if(raw===undefined)return; if(!exact(raw,["ownerParticipant","durationSeconds","remainingMs"])||!number(raw.ownerParticipant,1)||!number(raw.durationSeconds,10)||raw.durationSeconds>1800||!number(raw.remainingMs,1)||raw.remainingMs>raw.durationSeconds*1000)throw network();return {ownerParticipant:raw.ownerParticipant,durationSeconds:raw.durationSeconds,remainingMs:raw.remainingMs};}
function cameraWire(v:unknown):v is PresenterCamera{return exact(v,["x","y","scale"])&&typeof v.x==="number"&&typeof v.y==="number"&&typeof v.scale==="number"&&Number.isFinite(v.x)&&Number.isFinite(v.y)&&Math.abs(v.x)<=MAX_COORDINATE&&Math.abs(v.y)<=MAX_COORDINATE&&Number.isFinite(v.scale)&&v.scale>=MIN_SCALE&&v.scale<=MAX_SCALE;}
function parsePresenter(v:unknown):LivePresenter|undefined{if(v===undefined)return;if(!exact(v,["ownerParticipant","session","camera"])||!number(v.ownerParticipant,1)||!number(v.session,1)||!cameraWire(v.camera))throw network();return Object.freeze({ownerParticipant:v.ownerParticipant,session:v.session,camera:Object.freeze({...v.camera})});}
const validChoices=(v:unknown):v is string[]=>Array.isArray(v)&&v.length>=2&&v.length<=16&&v.every(uuid)&&new Set(v).size===v.length;
function parseVoting(v:unknown):LiveVoting|undefined{
 if(v===undefined)return;
 if(!exact(v,["ownerParticipant","round","choices","open"],["ownChoice","results"])||!number(v.ownerParticipant,1)||!number(v.round,1)||!validChoices(v.choices)||typeof v.open!=="boolean"||v.ownChoice!==undefined&&(!uuid(v.ownChoice)||!v.choices.includes(v.ownChoice)))throw network();
 let results:LiveVoting["results"];if(v.open){if(v.results!==undefined)throw network();}else{
  if(!Array.isArray(v.results)||v.results.length!==v.choices.length)throw network();const total=v.results.reduce((n,r,i)=>{if(!exact(r,["choice","count"])||r.choice!==(v.choices as string[])[i]||!number(r.count,0)||r.count>30)throw network();return n+r.count;},0);if(total>30||v.ownChoice!==undefined&&!v.results.some(r=>r.choice===v.ownChoice&&r.count>0))throw network();results=Object.freeze(v.results.map(r=>Object.freeze({choice:r.choice as string,count:r.count as number})));
 }
 return Object.freeze({ownerParticipant:v.ownerParticipant,round:v.round,choices:Object.freeze([...v.choices]),open:v.open,ownChoice:v.ownChoice as string|undefined,results});
}
export class LiveBoardClient{
 readonly board:StructuralBoardClient;
 private readonly clientId:string;
 private status:LiveStatus="idle";
 private peers:readonly LivePeer[]=[];private facilitator?:{ownerParticipant:number;durationSeconds:number;deadline:number;seen:number};private timerCommand=false;private voting?:{value:LiveVoting;seen:number};private votingCommand=false;private presenter?:{value:LivePresenter;seen:number};private presenterCommand=false;private localCamera?:PresenterCamera;
 private connection?:string;private participant?:number;private generation?:number;private boardId?:string;
 private active?:Grant;private acquiring=false;private leaseEpoch=0;private connectionEpoch=0;private stopped=false;private running=false;
 private seq=0;private presenceSeq=0;private desired:{cursor?:Point;selected:readonly string[]}={selected:[]};private dirty=true;private lastPresence=0;
 private readonly life=new AbortController();private tail:Promise<unknown>=Promise.resolve();private queued=0;private lastFinished=-Infinity;private timer?:ReturnType<typeof setInterval>;
 // Fresh validated presence head permission, independent of geometry edits.
 private headCanComment?:boolean;
 get commentAuthority():boolean|undefined{return this.reconcile&&!this.stopped&&this.status==="connected"?this.headCanComment:undefined;}
 private applying=false;private retrying=false;private creating=false;private labelPending?:LabelOperation;private labelOutcome:"idle"|"pending"|"uncertain"|"conflict"|"saved"="idle";private readonly newCommandID:()=>string;private deletePending?:DeleteOperation;private deleteOutcome:"idle"|"pending"|"uncertain"|"conflict"|"saved"="idle";private ungroupPending?:UngroupOperation;private ungroupOutcome:"idle"|"pending"|"uncertain"|"conflict"|"saved"="idle";private groupPending?:GroupOperation;private groupOutcome:"idle"|"pending"|"uncertain"|"conflict"|"saved"="idle";private inversePending?:ReparentInverseOperation;private inverseChain?:{original:ReparentOperation;undo?:InverseIdentity};private inverseOutcome:"idle"|"pending"|"uncertain"|"conflict"|"saved"="idle";private reparentPending?:ReparentOperation;private reparentOutcome:"idle"|"pending"|"uncertain"|"conflict"|"saved"="idle";private childPending?:ChildOperation;private childOutcome:"idle"|"pending"|"uncertain"|"conflict"|"saved"="idle";private connectorPending?:ConnectorOperation;private connectorAction:ConnectorAction="connector-create";private connectorOutcome:"idle"|"pending"|"uncertain"|"conflict"|"saved"="idle";private nextReconcile=0;
 private readonly listeners=new Set<(v:LiveView)=>void>();
 constructor(readonly scope:Scope,read:Transport["read"],private readonly transport:LiveTransport,newID:()=>string=()=>crypto.randomUUID(),pageSize=200,private readonly now=()=>performance.now(),private readonly reconcile=false,readonly supportsRootCreate=false,readonly supportsRootLabel=false,readonly supportsRootDelete=false,readonly supportsConnectorCreate=false,readonly supportsConnectorMutation=false,readonly supportsConnectorReanchor=false,readonly supportsChildCreate=false,readonly supportsLeafReparent=false,readonly supportsLeafGroup=false,readonly supportsLeafUngroup=false,readonly supportsLeafInverse=false){
  const origin=new URL(scope.server);if(origin.protocol!=="https:"||origin.origin!==scope.server)throw Error("invalid live origin");this.newCommandID=newID;this.clientId=newID();if(!uuid(this.clientId))throw Error("invalid live client ID");let first=true;this.board=new StructuralBoardClient(scope,{read,apply:(s,r,a)=>this.applyWire(s,r,a)},()=>{if(first){first=false;return this.clientId;}return newID();},pageSize);this.scope=this.board.scope;
  this.board.subscribe(v=>{if(v.status==="revoked"||v.status==="denied")this.revoke();else if(v.board&&(this.generation!==undefined&&(v.board.id!==this.boardId||v.board.generation!==this.generation)))this.revoke();});
 }
 snapshot():LiveView{return Object.freeze({status:this.status,peers:this.peers,lease:this.acquiring?"acquiring":this.active?"held":"none",participant:this.participant,timer:this.currentTimer(),timerBusy:this.timerCommand,presenter:this.currentPresenter(),presenterBusy:this.presenterCommand,voting:this.currentVoting(),votingBusy:this.votingCommand});}
 subscribe(fn:(v:LiveView)=>void){this.listeners.add(fn);return()=>this.listeners.delete(fn);}
 private currentVoting(){return this.status==="connected"&&this.voting&&this.now()-this.voting.seen<=3500?this.voting.value:undefined;}
 private setVoting(value:LiveVoting|undefined){this.voting=value?{value,seen:this.now()}:undefined;}
 async startVoting(choices:readonly string[]){if(this.votingCommand||this.status!=="connected"||!this.board.canEdit||this.currentVoting()?.open||!validChoices(choices)||!choices.every(id=>this.board.snapshot().scene?.get(id)))return false;return this.voteCommand("voting-start",{choices:[...choices]},v=>v.ownerParticipant===this.participant&&v.open&&same(sorted(v.choices),sorted(choices))&&!v.ownChoice);}
 async castVote(choice:string){const v=this.currentVoting();if(this.votingCommand||!v?.open||v.ownChoice||!v.choices.includes(choice)||!this.board.snapshot().scene?.get(choice))return false;return this.voteCommand("voting-cast",{round:v.round,choice},next=>next.round===v.round&&next.ownerParticipant===v.ownerParticipant&&same(next.choices,v.choices)&&next.open&&next.ownChoice===choice);}
 async stopVoting(){const v=this.currentVoting();if(this.votingCommand||!v?.open||v.ownerParticipant!==this.participant||!this.board.canEdit)return false;return this.voteCommand("voting-stop",{round:v.round},next=>next.round===v.round&&next.ownerParticipant===this.participant&&same(next.choices,v.choices)&&!next.open);}
 private async voteCommand(action:string,fields:Record<string,unknown>,accept:(v:LiveVoting)=>boolean){this.votingCommand=true;this.changed();try{const raw=await this.send(action,{seq:++this.seq,...fields});if(!exact(raw,["ok","voting"])||raw.ok!==true)throw network();const v=parseVoting(raw.voting);if(!v||!accept(v))throw network();this.setVoting(v);return true;}catch{return false;}finally{this.votingCommand=false;this.changed();}}
 private currentPresenter(){return this.status==="connected"&&this.presenter&&this.now()-this.presenter.seen<=3500?this.presenter.value:undefined;}
 private setPresenter(value:LivePresenter|undefined){this.presenter=value?{value,seen:this.now()}:undefined;if(!value||value.ownerParticipant!==this.participant)this.localCamera=undefined;}
 setCamera(c:Camera){const v=this.currentPresenter(),wire={x:c.center.x,y:c.center.y,scale:c.scale};if(v?.ownerParticipant!==this.participant||!v||!cameraWire(wire))return;const old=this.localCamera;if(old?.x===wire.x&&old.y===wire.y&&old.scale===wire.scale)return;this.localCamera=wire;this.dirty=true;}
 async startPresenter(c:Camera){const wire={x:c.center.x,y:c.center.y,scale:c.scale};if(this.presenterCommand||this.status!=="connected"||!this.board.canEdit||this.currentPresenter()||!cameraWire(wire))return false;this.presenterCommand=true;this.changed();try{const raw=await this.send("presenter-start",{seq:++this.seq,camera:wire});if(!exact(raw,["ok","presenter"])||raw.ok!==true)throw network();const v=parsePresenter(raw.presenter);if(v?.ownerParticipant!==this.participant||!v)throw network();this.setPresenter(v);this.localCamera=wire;this.dirty=true;return true;}catch{return false;}finally{this.presenterCommand=false;this.changed();}}
 async stopPresenter(){const v=this.currentPresenter();if(this.presenterCommand||this.status!=="connected"||!v||v.ownerParticipant!==this.participant||!this.board.canEdit)return false;this.presenterCommand=true;this.changed();try{const raw=await this.send("presenter-stop",{seq:++this.seq,session:v.session});if(!exact(raw,["ok"])||raw.ok!==true)throw network();this.setPresenter(undefined);return true;}catch{return false;}finally{this.presenterCommand=false;this.changed();}}
 private currentTimer():LiveTimer|undefined{const timer=this.facilitator,now=this.now();if(this.status!=="connected"||!timer||now-timer.seen>3500||now>=timer.deadline)return;return {ownerParticipant:timer.ownerParticipant,durationSeconds:timer.durationSeconds,remainingMs:Math.ceil(timer.deadline-now)};}
 private setTimer(timer:LiveTimer|undefined,started:number){this.facilitator=timer?{ownerParticipant:timer.ownerParticipant,durationSeconds:timer.durationSeconds,deadline:started+timer.remainingMs,seen:this.now()}:undefined;}
 async startTimer(seconds:number){if(this.timerCommand||this.status!=="connected"||!this.board.canEdit||this.currentTimer()||!number(seconds,10)||seconds>1800)return false;this.timerCommand=true;this.changed();const started=this.now();try{const raw=await this.send("timer-start",{seq:++this.seq,durationSeconds:seconds});if(!exact(raw,["ok","timer"])||raw.ok!==true)throw network();const timer=parseTimer(raw.timer);if(!timer||timer.ownerParticipant!==this.participant||timer.durationSeconds!==seconds)throw network();this.setTimer(timer,started);return true;}catch{return false;}finally{this.timerCommand=false;this.changed();}}
 async stopTimer(){if(this.timerCommand||this.status!=="connected"||this.currentTimer()?.ownerParticipant!==this.participant||!this.board.canEdit)return false;this.timerCommand=true;this.changed();try{const raw=await this.send("timer-stop",{seq:++this.seq});if(!exact(raw,["ok"])||raw.ok!==true)throw network();this.facilitator=undefined;return true;}catch{return false;}finally{this.timerCommand=false;this.changed();}}
 private changed(){const v=this.snapshot();for(const f of this.listeners){try{f(v);}catch{/* observers cannot grant leases */}}}
 get canStart(){return this.status==="connected"&&this.board.canEdit&&!this.acquiring&&!this.active&&!this.applying&&!this.labelPending&&!this.deletePending&&!this.connectorPending&&!this.childPending&&!this.reparentPending&&!this.groupPending&&!this.ungroupPending&&!this.inversePending;}
 get ungroupStatus(){return this.ungroupOutcome;}
 private ungroupSelection(id:string){const objects=this.board.snapshot().objects,group=objects.find(o=>o.id===id);if(!group||group.kind!=="group"||!group.parentId)return;const parent=objects.find(o=>o.id===group.parentId),leaves=objects.filter(o=>o.parentId===id).sort((a,b)=>a.id<b.id?-1:a.id>b.id?1:0),containers=new Set(objects.map(o=>o.parentId));if(!parent||parent.kind!=="frame"&&parent.kind!=="group"||leaves.length<1||leaves.length>=200||leaves.some(o=>!["sticky","text","shape"].includes(o.kind)||containers.has(o.id)))return;return {group,parent,leaves:leaves.map(o=>({id:o.id,expectedRevision:o.revision}))};}
 canUngroupLeaves(id:string){return this.supportsLeafUngroup&&this.canStart&&!!this.ungroupSelection(id);}
 get canRetryUngroup(){return this.supportsLeafUngroup&&this.status==="connected"&&this.ungroupOutcome==="uncertain"&&!!this.ungroupPending&&!this.applying&&this.board.canEdit;}
 async ungroupLeaves(id:string,confirm:boolean){const before=this.board.snapshot(),selection=this.ungroupSelection(id);if(confirm!==true||!this.canUngroupLeaves(id)||!before.board||!selection)return false;
  if(!await this.beginTransform([selection.parent.id])){this.ungroupOutcome="conflict";this.changed();return false;}
  const lease=this.active;if(!lease||!this.hasLease||this.board.snapshot()!==before){this.cancelTransform();this.ungroupOutcome="conflict";this.changed();return false;}
  const opId=this.newCommandID();if(!uuid(opId)){this.cancelTransform();return false;}
  const op:UngroupOperation={protocol:1,boardId:before.board.id,generation:before.board.generation,baseSeq:before.board.revision,clientId:this.clientId,opId,groupId:selection.group.id,parentId:selection.parent.id,parentExpectedRevision:selection.parent.revision,groupExpectedRevision:selection.group.revision,leaves:selection.leaves,confirm:true};
  this.ungroupPending=op;this.setPresence(this.desired.cursor,this.desired.selected);this.applying=true;this.ungroupOutcome="pending";this.changed();try{return await this.sendUngroup(op,lease.fence);}finally{this.applying=false;if(this.active?.fence===lease.fence){this.active=undefined;await this.releaseGrant(lease);}this.changed();}
 }
 async retryUngroup(){if(!this.canRetryUngroup)return false;const op=this.ungroupPending!;this.applying=true;this.ungroupOutcome="pending";this.changed();try{return await this.sendUngroup(op,0);}finally{this.applying=false;this.changed();}}
 private async sendUngroup(op:UngroupOperation,fence:number){try{
  const raw=await this.send("leaf-ungroup",{fence,ungroupOperation:op}),expected=[...op.leaves.map(o=>({id:o.id,revision:o.expectedRevision+1,action:"updated"})),{id:op.groupId,revision:op.groupExpectedRevision+1,action:"deleted"}];if(!exact(raw,["ok","ack"])||raw.ok!==true||!exact(raw.ack,["opId","generation","seq","targets"])||raw.ack.opId!==op.opId||raw.ack.generation!==op.generation||raw.ack.seq!==op.baseSeq+1||!Array.isArray(raw.ack.targets)||raw.ack.targets.length!==expected.length||raw.ack.targets.some((o,i)=>!exact(o,["id","revision","action"])||o.id!==expected[i].id||o.revision!==expected[i].revision||o.action!==expected[i].action))throw network();
  this.ungroupPending=undefined;this.ungroupOutcome="saved";if(this.board.canRefresh)await this.board.load();return !this.stopped;
 }catch(e){if(this.stopped)return false;if(e instanceof BoardFailure&&e.kind==="conflict"){this.ungroupPending=undefined;this.ungroupOutcome="conflict";if(this.board.canRefresh)await this.board.load();}else this.ungroupOutcome="uncertain";return false;}}
 get groupStatus(){return this.groupOutcome;}
 private groupSelection(ids:readonly string[]){if(ids.length<2||ids.length>=200||new Set(ids).size!==ids.length)return;const objects=this.board.snapshot().objects,byId=new Map(objects.map(o=>[o.id,o])),containers=new Set(objects.map(o=>o.parentId));const leaves=[...ids].sort().map(id=>byId.get(id));const parentId=leaves[0]?.parentId;if(!parentId||leaves.some(o=>!o||o.parentId!==parentId||!["sticky","text","shape"].includes(o.kind)||containers.has(o.id)))return;const parent=byId.get(parentId);if(!parent||parent.kind!=="frame"&&parent.kind!=="group")return;return {parent,leaves:leaves.map(o=>({id:o!.id,expectedRevision:o!.revision}))};}
 canGroupLeaves(ids:readonly string[]){return this.supportsLeafGroup&&this.canStart&&!!this.groupSelection(ids);}
 get canRetryGroup(){return this.supportsLeafGroup&&this.status==="connected"&&this.groupOutcome==="uncertain"&&!!this.groupPending&&!this.applying&&this.board.canEdit;}
 async groupLeaves(ids:readonly string[]){const before=this.board.snapshot(),selection=this.groupSelection(ids);if(!this.canGroupLeaves(ids)||!before.board||!selection)return false;
  if(!await this.beginTransform([selection.parent.id])){this.groupOutcome="conflict";this.changed();return false;}
  const lease=this.active;if(!lease||!this.hasLease||this.board.snapshot()!==before){this.cancelTransform();this.groupOutcome="conflict";this.changed();return false;}
  const opId=this.newCommandID(),groupId=this.newCommandID();if(!uuid(opId)||!uuid(groupId)||groupId===opId||before.objects.some(o=>o.id===groupId)){this.cancelTransform();return false;}
  const op:GroupOperation={protocol:1,boardId:before.board.id,generation:before.board.generation,baseSeq:before.board.revision,clientId:this.clientId,opId,groupId,parentId:selection.parent.id,parentExpectedRevision:selection.parent.revision,leaves:selection.leaves};
  this.groupPending=op;this.applying=true;this.groupOutcome="pending";this.changed();try{return await this.sendGroup(op,lease.fence);}finally{this.applying=false;if(this.active?.fence===lease.fence){this.active=undefined;await this.releaseGrant(lease);}this.changed();}
 }
 async retryGroup(){if(!this.canRetryGroup)return false;const op=this.groupPending!;this.applying=true;this.groupOutcome="pending";this.changed();try{return await this.sendGroup(op,0);}finally{this.applying=false;this.changed();}}
 private async sendGroup(op:GroupOperation,fence:number){try{
  const raw=await this.send("leaf-group",{fence,groupOperation:op}),expected=[{id:op.groupId,revision:1,action:"created"},...op.leaves.map(o=>({id:o.id,revision:o.expectedRevision+1,action:"updated"}))];if(!exact(raw,["ok","ack"])||raw.ok!==true||!exact(raw.ack,["opId","generation","seq","targets"])||raw.ack.opId!==op.opId||raw.ack.generation!==op.generation||raw.ack.seq!==op.baseSeq+1||!Array.isArray(raw.ack.targets)||raw.ack.targets.length!==expected.length||raw.ack.targets.some((o,i)=>!exact(o,["id","revision","action"])||o.id!==expected[i].id||o.revision!==expected[i].revision||o.action!==expected[i].action))throw network();
  this.groupPending=undefined;this.groupOutcome="saved";if(this.board.canRefresh)await this.board.load();return !this.stopped;
 }catch(e){if(this.stopped)return false;if(e instanceof BoardFailure&&e.kind==="conflict"){this.groupPending=undefined;this.groupOutcome="conflict";if(this.board.canRefresh)await this.board.load();}else this.groupOutcome="uncertain";return false;}}
 get inverseStatus(){return this.inverseOutcome;}
 private inverseCurrent(direction:"undo"|"redo"){const chain=this.inverseChain,v=this.board.snapshot();if(!this.supportsLeafInverse||!this.canStart||!chain||!v.board||direction==="undo"&&chain.undo||direction==="redo"&&!chain.undo)return;const o=chain.original,step=direction==="undo"?1:2;if(v.board.id!==o.boardId||v.board.generation!==o.generation||v.board.revision!==o.baseSeq+step||o.clientId!==this.clientId)return;const child=v.objects.find(x=>x.id===o.objectId),from=v.objects.find(x=>x.id===o.fromParentId),to=v.objects.find(x=>x.id===o.toParentId);if(!child||!from||!to||child.revision!==o.objectExpectedRevision+step||child.parentId!==(direction==="undo"?to.id:from.id)||from.revision!==o.fromExpectedRevision||to.revision!==o.toExpectedRevision)return;return chain;}
 get canUndoReparent(){return !!this.inverseCurrent("undo");}
 get canRedoReparent(){return !!this.inverseCurrent("redo");}
 get canRetryInverse(){return this.supportsLeafInverse&&this.status==="connected"&&this.inverseOutcome==="uncertain"&&!!this.inversePending&&!this.applying&&this.board.canEdit;}
 async inverseReparent(direction:"undo"|"redo",confirm:boolean){const before=this.board.snapshot(),chain=this.inverseCurrent(direction);if(confirm!==true||!chain||!before.board)return false;
  if(!await this.beginTransform([chain.original.fromParentId,chain.original.toParentId])){this.inverseOutcome="conflict";this.changed();return false;}
  const lease=this.active;if(!lease||!this.hasLease||this.board.snapshot()!==before||this.inverseChain!==chain){this.cancelTransform();this.inverseOutcome="conflict";this.changed();return false;}
  const opId=this.newCommandID();if(!uuid(opId)||opId===chain.original.opId||opId===chain.undo?.opId){this.cancelTransform();return false;}
  const op:ReparentInverseOperation={protocol:1,boardId:before.board.id,generation:before.board.generation,baseSeq:before.board.revision,clientId:this.clientId,opId,direction,original:chain.original,...(chain.undo?{undo:chain.undo}:{}),confirm:true};this.inversePending=op;this.applying=true;this.inverseOutcome="pending";this.changed();try{return await this.sendInverse(op,lease.fence);}finally{this.applying=false;if(this.active?.fence===lease.fence){this.active=undefined;await this.releaseGrant(lease);}this.changed();}
 }
 async retryInverse(){if(!this.canRetryInverse)return false;const op=this.inversePending!;this.applying=true;this.inverseOutcome="pending";this.changed();try{return await this.sendInverse(op,0);}finally{this.applying=false;this.changed();}}
 private async sendInverse(op:ReparentInverseOperation,fence:number){try{
  const raw=await this.send("leaf-reparent-inverse",{fence,inverseOperation:op}),expected=op.original.objectExpectedRevision+(op.direction==="undo"?2:3);if(!exact(raw,["ok","ack"])||raw.ok!==true||!exact(raw.ack,["opId","generation","seq","targets"])||raw.ack.opId!==op.opId||raw.ack.generation!==op.generation||raw.ack.seq!==op.baseSeq+1||!Array.isArray(raw.ack.targets)||raw.ack.targets.length!==1||!exact(raw.ack.targets[0],["id","revision","action"])||raw.ack.targets[0].id!==op.original.objectId||raw.ack.targets[0].revision!==expected||raw.ack.targets[0].action!=="updated")throw network();
  this.inversePending=undefined;this.inverseChain=op.direction==="undo"?{original:op.original,undo:{protocol:op.protocol,boardId:op.boardId,generation:op.generation,baseSeq:op.baseSeq,clientId:op.clientId,opId:op.opId}}:undefined;this.inverseOutcome="saved";if(this.board.canRefresh)await this.board.load();return !this.stopped;
 }catch(e){if(this.stopped)return false;if(e instanceof BoardFailure&&e.kind==="conflict"){this.inversePending=undefined;this.inverseOutcome="conflict";if(this.board.canRefresh)await this.board.load();}else this.inverseOutcome="uncertain";return false;}}
 get reparentStatus(){return this.reparentOutcome;}
 clearReparentStatus(){if(!this.reparentPending&&!this.applying){this.reparentOutcome="idle";this.changed();}}
 canReparentLeaf(id:string,targetId?:string){const objects=this.board.snapshot().objects,o=objects.find(o=>o.id===id),from=o?.parentId?objects.find(x=>x.id===o.parentId):undefined,to=targetId?objects.find(x=>x.id===targetId):undefined;return this.supportsLeafReparent&&this.canStart&&!!o&&["sticky","text","shape"].includes(o.kind)&&!objects.some(x=>x.parentId===id)&&!!from&&(from.kind==="frame"||from.kind==="group")&&(targetId?!!to&&to.id!==from.id&&(to.kind==="frame"||to.kind==="group"):objects.some(x=>x.id!==from.id&&(x.kind==="frame"||x.kind==="group")));}
 get canRetryReparent(){return this.supportsLeafReparent&&this.status==="connected"&&this.reparentOutcome==="uncertain"&&!!this.reparentPending&&!this.applying&&this.board.canEdit;}
 async reparentLeaf(id:string,toId:string):Promise<boolean>{
  const before=this.board.snapshot(),child=before.objects.find(o=>o.id===id),from=child?.parentId?before.objects.find(o=>o.id===child.parentId):undefined,to=before.objects.find(o=>o.id===toId);if(!this.canReparentLeaf(id,toId)||!before.board||!child||!from||!to)return false;
  if(!await this.beginTransform([from.id,to.id])){this.reparentOutcome="conflict";this.changed();return false;}
  const lease=this.active;if(!lease||!this.hasLease||this.board.snapshot()!==before){this.cancelTransform();this.reparentOutcome="conflict";this.changed();return false;}
  const opId=this.newCommandID();if(!uuid(opId)){this.cancelTransform();return false;}
  const op:ReparentOperation={protocol:1,boardId:before.board.id,generation:before.board.generation,baseSeq:before.board.revision,clientId:this.clientId,opId,objectId:child.id,objectExpectedRevision:child.revision,fromParentId:from.id,fromExpectedRevision:from.revision,toParentId:to.id,toExpectedRevision:to.revision};
  this.reparentPending=op;this.applying=true;this.reparentOutcome="pending";this.changed();try{return await this.sendReparent(op,lease.fence);}finally{this.applying=false;if(this.active?.fence===lease.fence){this.active=undefined;await this.releaseGrant(lease);}this.changed();}
 }
 async retryReparent(){if(!this.canRetryReparent)return false;const op=this.reparentPending!;this.applying=true;this.reparentOutcome="pending";this.changed();try{return await this.sendReparent(op,0);}finally{this.applying=false;this.changed();}}
 private async sendReparent(op:ReparentOperation,fence:number){try{
  const raw=await this.send("leaf-reparent",{fence,reparentOperation:op});if(!exact(raw,["ok","ack"])||raw.ok!==true||!exact(raw.ack,["opId","generation","seq","targets"])||raw.ack.opId!==op.opId||raw.ack.generation!==op.generation||raw.ack.seq!==op.baseSeq+1||!Array.isArray(raw.ack.targets)||raw.ack.targets.length!==1||!exact(raw.ack.targets[0],["id","revision","action"])||raw.ack.targets[0].id!==op.objectId||raw.ack.targets[0].revision!==op.objectExpectedRevision+1||raw.ack.targets[0].action!=="updated")throw network();
  this.reparentPending=undefined;this.reparentOutcome="saved";if(this.supportsLeafInverse){this.inverseChain={original:op};this.inverseOutcome="idle";}if(this.board.canRefresh)await this.board.load();return !this.stopped;
 }catch(e){if(this.stopped)return false;if(e instanceof BoardFailure&&e.kind==="conflict"){this.reparentPending=undefined;this.reparentOutcome="conflict";if(this.board.canRefresh)await this.board.load();}else this.reparentOutcome="uncertain";return false;}}
 get childCreateStatus(){return this.childOutcome;}
 canCreateChild(parentID:string){const o=this.board.snapshot().objects.find(o=>o.id===parentID);return this.supportsChildCreate&&this.canStart&&this.board.snapshot().objects.length<MAX_OBJECTS&&!!o&&(o.kind==="frame"||o.kind==="group");}
 get canRetryChild(){return this.supportsChildCreate&&this.status==="connected"&&this.childOutcome==="uncertain"&&!!this.childPending&&!this.applying&&this.board.canEdit;}
 async createChild(kind:"frame"|"sticky"|"text"|"shape",parentId:string,center:Point):Promise<string|undefined>{
  const before=this.board.snapshot(),parent=before.objects.find(o=>o.id===parentId);if(!this.canCreateChild(parentId)||!before.board||!parent||!["frame","sticky","text","shape"].includes(kind))return;
  let change:Change;try{change=this.board.createAt(kind,center,parentId);}catch{return;}
  if(!await this.beginTransform([parentId])){this.childOutcome="conflict";this.changed();return;}
  const lease=this.active;if(!lease||!this.hasLease||this.board.snapshot()!==before){this.cancelTransform();this.childOutcome="conflict";this.changed();return;}
  const opId=this.newCommandID();if(!uuid(opId)||!uuid(change.id)||opId===change.id||change.id===parentId){this.cancelTransform();return;}
  const op:ChildOperation={protocol:1,boardId:before.board.id,generation:before.board.generation,baseSeq:before.board.revision,clientId:this.clientId,opId,childId:change.id,parentId,parentExpectedRevision:parent.revision,kind,geometry:change.geometry};
  this.childPending=op;this.applying=true;this.childOutcome="pending";this.changed();try{return await this.sendChild(op,lease.fence)?op.childId:undefined;}finally{this.applying=false;if(this.active?.fence===lease.fence){this.active=undefined;await this.releaseGrant(lease);}this.changed();}
 }
 async retryChild(){if(!this.canRetryChild)return;const op=this.childPending!;this.applying=true;this.childOutcome="pending";this.changed();try{return await this.sendChild(op,0)?op.childId:undefined;}finally{this.applying=false;this.changed();}}
 private async sendChild(op:ChildOperation,fence:number){try{
  const raw=await this.send("child-create",{fence,childOperation:op});if(!exact(raw,["ok","ack"])||raw.ok!==true||!exact(raw.ack,["opId","generation","seq","targets"])||raw.ack.opId!==op.opId||raw.ack.generation!==op.generation||raw.ack.seq!==op.baseSeq+1||!Array.isArray(raw.ack.targets)||raw.ack.targets.length!==1||!exact(raw.ack.targets[0],["id","revision","action"])||raw.ack.targets[0].id!==op.childId||raw.ack.targets[0].revision!==1||raw.ack.targets[0].action!=="created")throw network();
  this.childPending=undefined;this.childOutcome="saved";if(this.board.canRefresh)await this.board.load();return !this.stopped;
 }catch(e){if(this.stopped)return false;if(e instanceof BoardFailure&&e.kind==="conflict"){this.childPending=undefined;this.childOutcome="conflict";if(this.board.canRefresh)await this.board.load();}else this.childOutcome="uncertain";return false;}}
 get canCreate(){return this.supportsRootCreate&&this.canStart&&this.board.snapshot().objects.length<MAX_OBJECTS;}
 async createRoot(kind:"frame"|"sticky"|"text"|"shape",center:Point):Promise<string|undefined>{if(!this.canCreate)return;let change:Change;try{change=this.board.createAt(kind,center);}catch{return;}this.applying=true;this.creating=true;this.changed();try{return await this.board.apply([change])?change.id:undefined;}finally{this.creating=false;this.applying=false;this.changed();}}
 get hasLease(){return this.status==="connected"&&!!this.active&&this.now()<this.active.deadline;}
 private async send(action:string,fields:Record<string,unknown>={},outer?:AbortSignal):Promise<unknown>{
  if(this.stopped||this.queued>=3)throw network();const prior=this.tail,epoch=this.connectionEpoch;this.queued++;
  const task=(async()=>{
   await prior.catch(()=>{});const current=()=>!this.stopped&&!outer?.aborted&&epoch===this.connectionEpoch&&(action==="join"||this.status==="connected");if(!current())throw network();
   const body={action,boardId:this.boardId,generation:this.generation,clientId:this.clientId,...(action==="join"?{}:{connection:this.connection,participant:this.participant}),...fields};
   const admission=action==="join"||action==="presence";
   for(let attempt=0;;attempt++){
    // Pace from completion rather than pre-request dispatch: variable transit
    // and server decision time must not erode the server's 50ms acceptance gap.
    const delay=LIVE_COMPLETION_GAP_MS-(this.now()-this.lastFinished);if(delay>0)await pause(delay);if(!current())throw network();
    const controller=new AbortController(),abort=()=>controller.abort(),life=this.life.signal;life.addEventListener("abort",abort,{once:true});outer?.addEventListener("abort",abort,{once:true});const timer=setTimeout(abort,3000);if(life.aborted||outer?.aborted)abort();
    try{if(controller.signal.aborted)throw network();const interrupted=new Promise<never>((_,reject)=>controller.signal.addEventListener("abort",()=>reject(network()),{once:true}));const raw=await Promise.race([this.transport.request(this.scope,body,controller.signal),interrupted]);if(controller.signal.aborted||!current())throw network();return raw;}
    catch(e){if(epoch===this.connectionEpoch&&e instanceof BoardFailure&&e.kind==="denied")this.revoke();if(attempt===0&&admission&&current()&&!controller.signal.aborted&&e instanceof BoardFailure&&e.kind==="admission-busy")continue;throw e;}
    finally{this.lastFinished=this.now();clearTimeout(timer);life.removeEventListener("abort",abort);outer?.removeEventListener("abort",abort);}
   }
  })();this.tail=task.catch(()=>{});try{return await task;}finally{this.queued--;}
 }
 async connect():Promise<boolean>{
  if(this.stopped||this.status==="joining")return false;if(this.status==="connected")return true;this.connectionEpoch++;this.headCanComment=undefined;this.status="joining";this.changed();
  try{if(!this.board.snapshot().board&&!await this.board.load())throw network();const board=this.board.snapshot().board;if(!board||this.stopped)throw network();this.boardId=board.id;this.generation=board.generation;
   const raw=await this.send("join");if(!exact(raw,["ok","connection","participant"])||raw.ok!==true||!uuid(raw.connection)||!number(raw.participant,1))throw network();if(this.stopped)return false;
   if(this.connection!==raw.connection||this.participant!==raw.participant){this.seq=0;this.presenceSeq=0;}this.connection=raw.connection;this.participant=raw.participant;this.status="connected";this.dirty=true;this.lastPresence=0;this.changed();if(!this.timer)this.timer=setInterval(()=>void this.tick(),100);void this.tick();return true;
  }catch{if(!this.stopped)this.offline();return false;}
 }
 private offline(){if(this.stopped)return;this.connectionEpoch++;this.headCanComment=undefined;this.status="offline";this.peers=[];this.facilitator=undefined;this.setPresenter(undefined);this.setVoting(undefined);this.active=undefined;this.leaseEpoch++;this.changed();}
 setPresence(cursor:Point|undefined,selected:readonly string[]){const c=cursor&&point(cursor)?Object.freeze({...cursor}):undefined,ids=[...new Set(selected.filter(id=>uuid(id)&&id!==this.deletePending?.objectId&&id!==this.ungroupPending?.groupId))].slice(0,32);if(this.desired.cursor?.x===c?.x&&this.desired.cursor?.y===c?.y&&same(this.desired.selected,ids))return;this.desired={cursor:c,selected:ids};this.dirty=true;}
 private grant(raw:unknown,ids:readonly string[],started:number,fence?:number):Grant{
  if(!exact(raw,["ok","grant"])||raw.ok!==true||!exact(raw.grant,["participant","fence","targets","expiresAt"])||raw.grant.participant!==this.participant||!number(raw.grant.fence,1)||(fence!==undefined&&raw.grant.fence!==fence)||!Array.isArray(raw.grant.targets)||!raw.grant.targets.every(uuid)||!same(sorted(raw.grant.targets),sorted(ids))||typeof raw.grant.expiresAt!=="string"||!Number.isFinite(Date.parse(raw.grant.expiresAt))||this.now()>=started+4500)throw network();return {fence:raw.grant.fence,targets:Object.freeze(sorted(ids)),deadline:started+4500,epoch:this.connectionEpoch};
 }
 private async reconcileHead(raw:unknown,epoch:number,force=false){
  if(!this.reconcile)return;
  if(!exact(raw,["boardId","generation","revision","canEdit","canComment"])||raw.boardId!==this.boardId||raw.generation!==this.generation||!number(raw.revision,0)||typeof raw.canEdit!=="boolean"||typeof raw.canComment!=="boolean")throw network();
  const view=this.board.snapshot();if(this.stopped||epoch!==this.connectionEpoch)return;
  if(this.headCanComment!==raw.canComment){this.headCanComment=raw.canComment;this.changed();}
  const changedAccess=view.access&& (view.access.canEdit!==raw.canEdit||view.access.canComment!==raw.canComment);
  // An uncertain command must retain its exact identity; a revoked edit must
  // never allow the old receipt or pending local content to survive.
  if(this.board.canRetry||this.labelPending||this.deletePending||this.connectorPending||this.childPending||this.reparentPending||this.groupPending||this.ungroupPending||this.inversePending){if(!raw.canEdit)this.revoke();return;}
  if(this.applying||view.status==="pending"||view.status==="loading")return;
  if(changedAccess||!view.board||raw.revision>view.board.revision||view.status==="conflict"||view.status==="invalid"||view.status==="uncertain"||view.status==="refresh-required"){
   if(!force&&!changedAccess&&this.now()<this.nextReconcile)return;
   if(this.active||this.acquiring)this.cancelTransform();if(this.board.canRefresh){this.nextReconcile=this.now()+2000;await this.board.load();}
  }
 }
 // Fresh same-scope proof before restoring a temporarily detached workspace.
 // Do not discard an uncertain exact operation on successful auth refresh.
 async verifyCurrent():Promise<boolean>{if(!this.reconcile||this.stopped)return false;if(this.status!=="connected"&&!await this.connect())return false;const epoch=this.connectionEpoch;try{const raw=await this.send("presence",{seq:++this.presenceSeq,selected:[]});parsePeers(raw,this.participant!);await this.reconcileHead((raw as Record<string,unknown>).head,epoch,true);return !this.stopped&&epoch===this.connectionEpoch&&this.status==="connected"&&!!this.board.snapshot().board;}catch{return false;}}
 // A peer may tombstone a selected object before this heartbeat arrives. The
 // server still rejects unknown selections; retry only an explicit 400 from
 // presence once, with a fresh sequence and no selection. A denied or failed
 // retry still follows the normal revoke/offline path and cannot renew edits.
 private async sendPresence(desired:typeof this.desired,epoch:number):Promise<unknown>{
  const fields={...(desired.cursor?{cursor:desired.cursor}:{}),...(this.currentPresenter()?.ownerParticipant===this.participant&&this.localCamera?{presenter:{session:this.currentPresenter()!.session,camera:this.localCamera}}:{})};
  try{return await this.send("presence",{seq:++this.presenceSeq,...fields,selected:desired.selected});}catch(e){if(!(e instanceof BoardFailure)||e.kind!=="invalid-presence"||!desired.selected.length||this.stopped||this.status!=="connected"||this.connectionEpoch!==epoch)throw e;if(this.desired===desired)this.setPresence(desired.cursor,[]);return this.send("presence",{seq:++this.presenceSeq,...fields,selected:[]});}
 }
 private async tick(){if(this.voting&&!this.currentVoting()){this.setVoting(undefined);this.changed();}if(this.presenter&&!this.currentPresenter()){this.setPresenter(undefined);this.changed();}if(this.facilitator&&!this.currentTimer()){this.facilitator=undefined;this.changed();}if(this.stopped||this.status!=="connected"||this.running||this.queued)return;this.running=true;const epoch=this.connectionEpoch;
  try{const lease=this.active;if(lease&&this.now()>=lease.deadline){this.active=undefined;this.changed();}else if(lease&&lease.deadline-this.now()<2200&&!this.applying){const start=this.now(),raw=await this.send("renew",{seq:++this.seq,fence:lease.fence});if(this.active===lease)this.active=this.grant(raw,lease.targets,start,lease.fence);this.changed();return;}
   if(this.dirty||this.now()-this.lastPresence>=1000){const desired=this.desired;this.dirty=false;const started=this.now(),raw=await this.sendPresence(desired,epoch);this.lastPresence=this.now();if(this.status==="connected"&&!this.stopped){const next=parsePeers(raw,this.participant!),visualChanged=next.length!==this.peers.length||next.some((p,i)=>{const old=this.peers[i];return !old||p.participant!==old.participant||p.accountId!==old.accountId||p.cursor?.x!==old.cursor?.x||p.cursor?.y!==old.cursor?.y||!same(p.selected,old.selected);});const timer=parseTimer((raw as Record<string,unknown>).timer);if(timer&&timer.ownerParticipant!==this.participant&&!next.some(p=>p.participant===timer.ownerParticipant))throw network();const had=!!this.facilitator;this.setTimer(timer,started);const presenter=parsePresenter((raw as Record<string,unknown>).presenter);if(presenter&&presenter.ownerParticipant!==this.participant&&!next.some(p=>p.participant===presenter.ownerParticipant))throw network();const hadPresenter=!!this.presenter;this.setPresenter(presenter);const voting=parseVoting((raw as Record<string,unknown>).voting);if(voting&&voting.ownerParticipant!==this.participant&&!next.some(p=>p.participant===voting.ownerParticipant))throw network();const hadVoting=!!this.voting;this.setVoting(voting);this.peers=next;await this.reconcileHead((raw as Record<string,unknown>).head,epoch);if(this.stopped)return;if(visualChanged||had||timer||hadPresenter||presenter||hadVoting||voting)this.changed();}}
  }catch(e){if(epoch!==this.connectionEpoch)return;if(e instanceof BoardFailure&&e.kind==="conflict"&&this.active){this.active=undefined;this.changed();}else if(!this.stopped)this.offline();}finally{this.running=false;}
 }
 // Literal CAS editing is a distinct command and receipt; never an opaque
 // collaborative text update or generic presentation mutation.
 get labelStatus(){return this.labelOutcome;}
 clearLabelStatus(){if(!this.labelPending&&!this.applying){this.labelOutcome="idle";this.changed();}}
 get canRetryLabel(){return this.supportsRootLabel&&this.status==="connected"&&this.labelOutcome==="uncertain"&&!!this.labelPending&&!this.applying&&this.board.canEdit;}
 canEditRootLabel(id:string){const o=this.board.snapshot().objects.find(o=>o.id===id);return this.supportsRootLabel&&this.canStart&&!!o&&!o.parentId&&(o.kind==="sticky"||o.kind==="text");}
 async editRootLabel(id:string,revision:number,label:string):Promise<boolean>{
  const before=this.board.snapshot(),o=before.objects.find(o=>o.id===id);if(!this.canEditRootLabel(id)||!o||o.revision!==revision||!before.board||!validLabel(label))return false;
  if(!await this.beginTransform([id]))return false;const lease=this.active,current=this.board.snapshot();
  if(!lease||!this.hasLease||current!==before){this.cancelTransform();this.labelOutcome="conflict";this.changed();return false;}
  const opId=this.newCommandID();if(!uuid(opId)){this.cancelTransform();return false;}
  const op:LabelOperation={protocol:1,boardId:before.board.id,generation:before.board.generation,baseSeq:before.board.revision,clientId:this.clientId,opId,objectId:id,expectedRevision:revision,label};
  this.labelPending=op;this.applying=true;this.labelOutcome="pending";this.changed();try{return await this.sendRootLabel(op,lease.fence);}finally{this.applying=false;if(this.active?.fence===lease.fence){this.active=undefined;await this.releaseGrant(lease);}this.changed();}
 }
 async retryRootLabel(){if(!this.canRetryLabel)return false;const op=this.labelPending!;this.applying=true;this.labelOutcome="pending";this.changed();try{return await this.sendRootLabel(op,0);}finally{this.applying=false;this.changed();}}
 private async sendRootLabel(op:LabelOperation,fence:number){try{
  const raw=await this.send("label",{fence,labelOperation:op});if(!exact(raw,["ok","ack"])||raw.ok!==true||!exact(raw.ack,["opId","generation","seq","targets"])||raw.ack.opId!==op.opId||raw.ack.generation!==op.generation||raw.ack.seq!==op.baseSeq+1||!Array.isArray(raw.ack.targets)||raw.ack.targets.length!==1||!exact(raw.ack.targets[0],["id","revision","action"])||raw.ack.targets[0].id!==op.objectId||raw.ack.targets[0].revision!==op.expectedRevision+1||raw.ack.targets[0].action!=="updated")throw network();
  this.labelPending=undefined;this.labelOutcome="saved";if(this.board.canRefresh)await this.board.load();return !this.stopped;
 }catch(e){if(this.stopped)return false;if(e instanceof BoardFailure&&e.kind==="conflict"){this.labelPending=undefined;this.labelOutcome="conflict";if(this.board.canRefresh)await this.board.load();}else this.labelOutcome="uncertain";return false;}}
 // Explicit deletion of one blank root. No optimistic tombstone/content loss.
 get deleteStatus(){return this.deleteOutcome;}
 clearDeleteStatus(){if(!this.deletePending&&!this.applying){this.deleteOutcome="idle";this.changed();}}
 get canRetryRootDelete(){return this.supportsRootDelete&&this.status==="connected"&&this.deleteOutcome==="uncertain"&&!!this.deletePending&&!this.applying&&this.board.canEdit;}
 canDeleteRoot(id:string){const view=this.board.snapshot(),o=view.objects.find(o=>o.id===id);return this.supportsRootDelete&&this.canStart&&!!o&&!o.parentId&&["frame","sticky","text","shape"].includes(o.kind)&&!view.objects.some(child=>child.parentId===id);}
 async deleteBlankRoot(id:string,revision:number,confirm:boolean):Promise<boolean>{
  const before=this.board.snapshot(),o=before.objects.find(o=>o.id===id);if(!confirm||!this.canDeleteRoot(id)||!o||o.revision!==revision||!before.board)return false;
  if(!await this.beginTransform([id]))return false;const lease=this.active,current=this.board.snapshot();if(!lease||!this.hasLease||current!==before){this.cancelTransform();this.deleteOutcome="conflict";this.changed();return false;}
  const opId=this.newCommandID();if(!uuid(opId)){this.cancelTransform();return false;}
  const op:DeleteOperation={protocol:1,boardId:before.board.id,generation:before.board.generation,baseSeq:before.board.revision,clientId:this.clientId,opId,objectId:id,expectedRevision:revision,confirm:true};this.deletePending=op;this.setPresence(this.desired.cursor,this.desired.selected);this.applying=true;this.deleteOutcome="pending";this.changed();try{return await this.sendRootDelete(op,lease.fence);}finally{this.applying=false;if(this.active?.fence===lease.fence){this.active=undefined;await this.releaseGrant(lease);}this.changed();}
 }
 async retryRootDelete(){if(!this.canRetryRootDelete)return false;const op=this.deletePending!;this.applying=true;this.deleteOutcome="pending";this.changed();try{return await this.sendRootDelete(op,0);}finally{this.applying=false;this.changed();}}
 private async sendRootDelete(op:DeleteOperation,fence:number){try{
  const raw=await this.send("delete-root",{fence,deleteOperation:op});if(!exact(raw,["ok","ack"])||raw.ok!==true||!exact(raw.ack,["opId","generation","seq","targets"])||raw.ack.opId!==op.opId||raw.ack.generation!==op.generation||raw.ack.seq!==op.baseSeq+1||!Array.isArray(raw.ack.targets)||raw.ack.targets.length!==1||!exact(raw.ack.targets[0],["id","revision","action"])||raw.ack.targets[0].id!==op.objectId||raw.ack.targets[0].revision!==op.expectedRevision+1||raw.ack.targets[0].action!=="deleted")throw network();
  this.deletePending=undefined;this.deleteOutcome="saved";if(this.board.canRefresh)await this.board.load();return !this.stopped;
 }catch(e){if(this.stopped)return false;if(e instanceof BoardFailure&&e.kind==="conflict"){this.deletePending=undefined;this.deleteOutcome="conflict";if(this.board.canRefresh)await this.board.load();}else this.deleteOutcome="uncertain";return false;}}
 // One native anchored connector, exact endpoint CAS and collapsed existing
 // transform lease. No optimistic line or arbitrary presentation mutation.
 get connectorStatus(){return this.connectorOutcome;}
 get canCreateConnector(){return this.supportsConnectorCreate&&this.canStart&&this.board.snapshot().objects.length<MAX_OBJECTS;}
 get canRetryConnector(){return (this.supportsConnectorCreate||this.supportsConnectorMutation||this.supportsConnectorReanchor)&&this.status==="connected"&&this.connectorOutcome==="uncertain"&&!!this.connectorPending&&!this.applying&&this.board.canEdit;}
 clearConnectorStatus(){if(!this.connectorPending&&!this.applying){this.connectorOutcome="idle";this.changed();}}
 async createConnector(from:ConnectorAnchor,to:ConnectorAnchor,color:Color,arrow:boolean):Promise<boolean>{
  const before=this.board.snapshot(),valid=(a:ConnectorAnchor)=>{const o=before.objects.find(o=>o.id===a.objectId);return uuid(a.objectId)&&["top","right","bottom","left"].includes(a.side)&&number(a.expectedRevision,1)&&!!o&&o.revision===a.expectedRevision&&["frame","sticky","text","shape"].includes(o.kind);};
  if(!this.canCreateConnector||!before.board||!valid(from)||!valid(to)||from.objectId===to.objectId||!Object.hasOwn(palette,color)||typeof arrow!=="boolean")return false;
  if(!await this.beginTransform([from.objectId,to.objectId])){this.connectorOutcome="conflict";this.changed();return false;}
  const lease=this.active,current=this.board.snapshot();if(!lease||!this.hasLease||current!==before){this.cancelTransform();this.connectorOutcome="conflict";this.changed();return false;}
  const lineId=this.newCommandID(),opId=this.newCommandID();if(!uuid(lineId)||!uuid(opId)||lineId===opId||lineId===from.objectId||lineId===to.objectId){this.cancelTransform();return false;}
  const op:ConnectorOperation={protocol:1,boardId:before.board.id,generation:before.board.generation,baseSeq:before.board.revision,clientId:this.clientId,opId,lineId,fromObjectId:from.objectId,fromSide:from.side,fromExpectedRevision:from.expectedRevision,toObjectId:to.objectId,toSide:to.side,toExpectedRevision:to.expectedRevision,color,arrow};
  this.connectorAction="connector-create";this.connectorPending=op;this.applying=true;this.connectorOutcome="pending";this.changed();try{return await this.sendConnector(op,lease.fence,"connector-create");}finally{this.applying=false;if(this.active?.fence===lease.fence){this.active=undefined;await this.releaseGrant(lease);}this.changed();}
 }
 get canMutateConnector(){return this.supportsConnectorMutation&&this.canStart;}
 async mutateConnector(lineId:string,expectedRevision:number,from:ConnectorAnchor,to:ConnectorAnchor,color:Color,arrow:boolean,remove=false,confirm=false):Promise<boolean>{
  const before=this.board.snapshot(),valid=(a:ConnectorAnchor)=>{const o=before.objects.find(o=>o.id===a.objectId);return uuid(a.objectId)&&["top","right","bottom","left"].includes(a.side)&&number(a.expectedRevision,1)&&!!o&&o.revision===a.expectedRevision&&["frame","sticky","text","shape"].includes(o.kind);};
  if(!this.canMutateConnector||!before.board||!uuid(lineId)||!number(expectedRevision,1)||!valid(from)||!valid(to)||from.objectId===to.objectId||lineId===from.objectId||lineId===to.objectId||!Object.hasOwn(palette,color)||typeof arrow!=="boolean"||remove!==confirm)return false;
  if(!await this.beginTransform([from.objectId,to.objectId])){this.connectorOutcome="conflict";this.changed();return false;}
  const lease=this.active,current=this.board.snapshot();if(!lease||!this.hasLease||current!==before){this.cancelTransform();this.connectorOutcome="conflict";this.changed();return false;}
  const opId=this.newCommandID();if(!uuid(opId)||opId===lineId){this.cancelTransform();return false;}
  const op:ConnectorOperation={protocol:1,boardId:before.board.id,generation:before.board.generation,baseSeq:before.board.revision,clientId:this.clientId,opId,lineId,fromObjectId:from.objectId,fromSide:from.side,fromExpectedRevision:from.expectedRevision,toObjectId:to.objectId,toSide:to.side,toExpectedRevision:to.expectedRevision,color,arrow,expectedRevision,...(remove?{confirm:true as const}:{})};
  const action:ConnectorAction=remove?"connector-delete":"connector-update";this.connectorAction=action;this.connectorPending=op;this.applying=true;this.connectorOutcome="pending";this.changed();try{return await this.sendConnector(op,lease.fence,action);}finally{this.applying=false;if(this.active?.fence===lease.fence){this.active=undefined;await this.releaseGrant(lease);}this.changed();}
 }
 get canReanchorConnector(){return this.supportsConnectorReanchor&&this.canStart;}
 async reanchorConnector(lineId:string,expectedRevision:number,from:ConnectorAnchor,to:ConnectorAnchor,color:Color,arrow:boolean,end:"from"|"to",target:ConnectorAnchor):Promise<boolean>{
  const before=this.board.snapshot(),valid=(a:ConnectorAnchor)=>{const o=before.objects.find(o=>o.id===a.objectId);return uuid(a.objectId)&&["top","right","bottom","left"].includes(a.side)&&number(a.expectedRevision,1)&&!!o&&o.revision===a.expectedRevision&&["frame","sticky","text","shape"].includes(o.kind);};
  const old=end==="from"?from:to,other=end==="from"?to:from;
  if(!this.canReanchorConnector||!before.board||!uuid(lineId)||!number(expectedRevision,1)||!valid(from)||!valid(to)||!valid(target)||from.objectId===to.objectId||target.objectId===other.objectId||target.objectId===old.objectId&&target.side===old.side||[from.objectId,to.objectId,target.objectId].includes(lineId)||!Object.hasOwn(palette,color)||typeof arrow!=="boolean"||!(end==="from"||end==="to"))return false;
  if(!await this.beginTransform([...new Set([from.objectId,to.objectId,target.objectId])])){this.connectorOutcome="conflict";this.changed();return false;}
  const lease=this.active,current=this.board.snapshot();if(!lease||!this.hasLease||current!==before){this.cancelTransform();this.connectorOutcome="conflict";this.changed();return false;}
  const opId=this.newCommandID();if(!uuid(opId)||opId===lineId){this.cancelTransform();return false;}
  const op:ConnectorOperation={protocol:1,boardId:before.board.id,generation:before.board.generation,baseSeq:before.board.revision,clientId:this.clientId,opId,lineId,fromObjectId:from.objectId,fromSide:from.side,fromExpectedRevision:from.expectedRevision,toObjectId:to.objectId,toSide:to.side,toExpectedRevision:to.expectedRevision,color,arrow,expectedRevision,end,newObjectId:target.objectId,newSide:target.side,newExpectedRevision:target.expectedRevision};
  const action:ConnectorAction="connector-reanchor";this.connectorAction=action;this.connectorPending=op;this.applying=true;this.connectorOutcome="pending";this.changed();try{return await this.sendConnector(op,lease.fence,action);}finally{this.applying=false;if(this.active?.fence===lease.fence){this.active=undefined;await this.releaseGrant(lease);}this.changed();}
 }
 async retryConnector(){if(!this.canRetryConnector)return false;const op=this.connectorPending!;this.applying=true;this.connectorOutcome="pending";this.changed();try{return await this.sendConnector(op,0,this.connectorAction);}finally{this.applying=false;this.changed();}}
 private async sendConnector(op:ConnectorOperation,fence:number,action:ConnectorAction){try{
  const raw=await this.send(action,{fence,connectorOperation:op});if(!exact(raw,["ok","ack"])||raw.ok!==true||!exact(raw.ack,["opId","generation","seq","targets"])||raw.ack.opId!==op.opId||raw.ack.generation!==op.generation||raw.ack.seq!==op.baseSeq+1||!Array.isArray(raw.ack.targets)||raw.ack.targets.length!==1||!exact(raw.ack.targets[0],["id","revision","action"])||raw.ack.targets[0].id!==op.lineId||raw.ack.targets[0].revision!==(op.expectedRevision??0)+1||raw.ack.targets[0].action!==(action==="connector-create"?"created":action==="connector-delete"?"deleted":"updated"))throw network();
  this.connectorPending=undefined;this.connectorOutcome="saved";if(this.board.canRefresh)await this.board.load();return !this.stopped;
 }catch(e){if(this.stopped)return false;if(e instanceof BoardFailure&&e.kind==="conflict"){this.connectorPending=undefined;this.connectorOutcome="conflict";if(this.board.canRefresh)await this.board.load();}else this.connectorOutcome="uncertain";return false;}}
 async beginTransform(ids:readonly string[]):Promise<boolean>{
  if(!this.canStart)return false;let targets:readonly string[];try{targets=this.board.transformTargets(ids);}catch{return false;}const epoch=++this.leaseEpoch,connectionEpoch=this.connectionEpoch;this.acquiring=true;this.changed();const started=this.now();
  try{const raw=await this.send("acquire",{seq:++this.seq,targets}),g=this.grant(raw,targets,started);if(this.stopped||this.leaseEpoch!==epoch||this.status!=="connected"){if(!this.stopped)void this.releaseGrant(g);return false;}this.active=g;return true;}
  catch(e){if(connectionEpoch===this.connectionEpoch&&!(e instanceof BoardFailure&&e.kind==="conflict")&&!this.stopped)this.offline();return false;}
  finally{this.acquiring=false;this.changed();}
 }
 private async releaseGrant(g:Grant){if(g.epoch!==this.connectionEpoch||this.status!=="connected")return;try{await this.send("release",{seq:++this.seq,fence:g.fence});}catch{/* bounded server expiry, never fabricate release */}}
 cancelTransform(){this.leaseEpoch++;const g=this.active;this.active=undefined;if(g&&!this.stopped)void this.releaseGrant(g);this.changed();}
 async commit(changes:readonly Change[]):Promise<boolean>{if(!this.hasLease||this.applying||!this.active)return false;const lease=this.active;if(!same(sorted(changes.map(c=>c.id)),lease.targets))return false;this.applying=true;try{return await this.board.apply(changes);}finally{this.applying=false;if(this.active?.fence===lease.fence){this.active=undefined;this.changed();await this.releaseGrant(lease);}}}
 async retry():Promise<boolean>{if(this.stopped||this.status!=="connected"||!this.board.canRetry||this.applying)return false;this.applying=true;this.retrying=true;try{return await this.board.retry();}finally{this.retrying=false;this.applying=false;this.changed();}}
 private async applyWire(s:Scope,op:Operation,signal:AbortSignal):Promise<unknown>{
  if(s!==this.scope||this.status!=="connected"||!this.applying||op.clientId!==this.clientId||op.boardId!==this.boardId||op.generation!==this.generation)throw conflict();const rootCreate=op.operations.length===1&&op.operations[0].action==="create"&&op.operations[0].parentId===undefined&&["frame","sticky","text","shape"].includes(op.operations[0].kind);
  if(rootCreate){if(!this.supportsRootCreate||!this.creating&&!this.retrying)throw conflict();const raw=await this.send("create",{operation:op},signal);if(!exact(raw,["ok","ack"])||raw.ok!==true)throw network();return raw.ack;}
  if(this.creating)throw conflict();const lease=this.active,fence=this.retrying?0:lease?.fence;if(fence===undefined||!this.retrying&&(!this.hasLease||!same(sorted(op.operations.map(c=>c.id)),lease!.targets)))throw conflict();const raw=await this.send("apply",{fence,operation:op},signal);if(!exact(raw,["ok","ack"])||raw.ok!==true)throw network();return raw.ack;
 }
 async disconnect(){if(this.stopped)return;try{if(this.status==="connected")await this.send("leave");}catch{/* lease expires server-side */}finally{this.revoke();}}
 revoke(){if(this.stopped)return;this.stopped=true;this.connectionEpoch++;this.headCanComment=undefined;this.status="revoked";this.life.abort();this.labelPending=undefined;this.labelOutcome="idle";this.deletePending=undefined;this.deleteOutcome="idle";this.connectorPending=undefined;this.connectorOutcome="idle";this.childPending=undefined;this.childOutcome="idle";this.reparentPending=undefined;this.reparentOutcome="idle";this.groupPending=undefined;this.groupOutcome="idle";this.ungroupPending=undefined;this.ungroupOutcome="idle";this.inversePending=undefined;this.inverseChain=undefined;this.inverseOutcome="idle";this.active=undefined;this.acquiring=false;this.leaseEpoch++;this.peers=[];this.facilitator=undefined;this.setPresenter(undefined);this.setVoting(undefined);if(this.timer)clearInterval(this.timer);this.timer=undefined;this.board.revoke();this.changed();this.listeners.clear();}
}
