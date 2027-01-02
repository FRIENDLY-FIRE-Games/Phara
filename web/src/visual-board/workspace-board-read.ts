import {StructuralBoardClient,BoardFailure,type Scope,type SnapshotRequest} from "./structural-client.js";
import {PresentationProjection,type PresentationTransport} from "./presentation-projection.js";
import {LiveBoardClient,type LiveTransport} from "./live-client.js";
import {CommentClient,type CommentTransport} from "./comment-client.js";
import {mountWorkspaceBoardPolicy,type PolicyTransport} from "./workspace-board-policy.js";
import {BoardHistoryClient,type HistoryRead} from "./history-client.js";
import {mountBoardHistory} from "./history-panel.js";
import {mountCanvasPrototype} from "./canvas-prototype.js";
type Admission={scope:Scope;key:string;comments?:boolean;history?:boolean;live?:boolean;rootCreate?:boolean;rootLabel?:boolean;rootDelete?:boolean;connectorCreate?:boolean;connectorMutation?:boolean;connectorReanchor?:boolean;childCreate?:boolean;leafReparent?:boolean;leafGroup?:boolean;leafUngroup?:boolean;leafInverse?:boolean;valid:()=>boolean};
type Read=(scope:Scope,q:SnapshotRequest,signal:AbortSignal)=>Promise<unknown>;
export type BoardReadBundle={snapshot:{board:{id:string;generation:number;revision:number};nextAfter?:unknown};labels:{nextAfter?:unknown};lines:{nextAfter?:unknown}};
export function completeBoardReadBundle(raw:unknown):BoardReadBundle|undefined{
 if(!raw||typeof raw!=="object"||Array.isArray(raw))return;const x=raw as BoardReadBundle;
 if(!x.snapshot?.board||!x.labels||!x.lines||Object.keys(x).length!==3||x.snapshot.nextAfter!==undefined||x.labels.nextAfter!==undefined||x.lines.nextAfter!==undefined)return;
 return x;
}
export function mountWorkspaceBoardRead(host:HTMLElement,read:Read,presentation:PresentationTransport,extra?:{policy:PolicyTransport;comments:CommentTransport;history?:HistoryRead;live?:LiveTransport;bundle?:(scope:Scope,signal:AbortSignal)=>Promise<BoardReadBundle|undefined>}){
 const button=document.createElement("button"),panel=document.createElement("section"),close=document.createElement("button"),surface=document.createElement("div"),status=document.createElement("output"),mode=document.createElement("button"),reconnect=document.createElement("button");
 button.type=close.type="button";button.textContent="Доска — просмотр";button.hidden=true;close.textContent="Закрыть доску";panel.hidden=true;panel.className="workspace-board-read-panel";panel.setAttribute("aria-label","Доска пространства — просмотр");status.setAttribute("aria-live","polite");surface.className="workspace-board-read-surface";mode.type=reconnect.type="button";mode.hidden=reconnect.hidden=true;mode.textContent="Совместный режим";reconnect.textContent="Переподключиться";panel.append(close,mode,reconnect,status,surface);host.append(button,panel);
 let admission:Admission|undefined,controller:AbortController|undefined,epoch=0,board:StructuralBoardClient|undefined,projection:PresentationProjection|undefined,mounted:ReturnType<typeof mountCanvasPrototype>|undefined,opened=false,disposePolicy:(()=>void)|undefined,live:LiveBoardClient|undefined,disposeProjection:(()=>void)|undefined,liveMode=false,resumeEpoch=0,history:ReturnType<typeof mountBoardHistory>|undefined,liveComments:CommentClient|undefined,liveCommentsAttached=false;
 function scrub(){++resumeEpoch;liveCommentsAttached=false;liveComments?.revoke();liveComments=undefined;history?.dispose();history=undefined;controller?.abort();disposeProjection?.();disposeProjection=undefined;live?.revoke();live=undefined;disposePolicy?.();disposePolicy=undefined;++epoch;mounted?.dispose();mounted=undefined;projection?.close();projection=undefined;board?.revoke();board=undefined;surface.replaceChildren();if(surface.parentElement!==panel)panel.append(surface);status.textContent="";panel.hidden=true;button.hidden=true;mode.hidden=reconnect.hidden=true;}
 function clear(){admission=undefined;opened=false;liveMode=false;scrub();}
 function syncLiveComments(){liveComments?.setLiveAuthority(liveCommentsAttached?live?.commentAuthority:undefined);}
 function detachLive(){history?.hide();liveCommentsAttached=false;syncLiveComments();mounted?.hideLiveComments();surface.remove();if(live?.snapshot().status==="connected"&&live.snapshot().lease!=="none")live.cancelTransform();}
 function pause(){if(live&&opened){++resumeEpoch;disposePolicy?.();disposePolicy=undefined;detachLive();panel.hidden=true;button.hidden=true;}else scrub();}
 async function verifyLive(next:Admission){const current=live,attempt=++resumeEpoch;if(!current)return false;detachLive();const ok=await current.verifyCurrent();if(attempt!==resumeEpoch||current!==live||admission?.key!==next.key||!next.valid())return false;panel.hidden=false;button.hidden=false;mode.hidden=false;reconnect.hidden=ok;if(ok){if(surface.parentElement!==panel)panel.append(surface);liveCommentsAttached=true;syncLiveComments();history?.sync();status.textContent=next.rootCreate?"Совместный режим: создание объектов, перемещение и размер":"Совместный режим: перемещение и размер";}else status.textContent="Нет подтверждённого соединения с доской";return ok;}
 async function update(next?:Admission){
  const same=!!next&&admission?.key===next.key,keep=same&&opened;
  if(keep&&live&&liveMode&&next?.live&&next.valid()&&controller&&!controller.signal.aborted){admission=next;const current=controller;disposePolicy?.();disposePolicy=undefined;if(next.comments&&extra)disposePolicy=mountWorkspaceBoardPolicy(host,next.scope,extra.policy,current.signal,()=>admission?.key===next.key&&next.valid()&&!current.signal.aborted,()=>void update(next));await verifyLive(next);return;}
  if(!same)liveMode=false;
  scrub();admission=next;opened=keep;if(!next||!next.valid())return;
  const current=new AbortController(),ticket=epoch;controller=current;const alive=()=>epoch===ticket&&!current.signal.aborted&&admission?.key===next.key&&admission.valid();
  if(next.comments&&extra)disposePolicy=mountWorkspaceBoardPolicy(host,next.scope,extra.policy,current.signal,alive,()=>{if(alive())void update(next);});
  // Explicit current verification, not by server name or local storage.
  try{
   if(!keep){const raw=await read(next.scope,{limit:1},current.signal);if(!alive()||!raw||typeof raw!=="object")return;const page=raw as {board?:{id?:unknown;spaceId?:unknown;schema?:unknown;generation?:unknown;revision?:unknown},access?:{canComment?:unknown;canEdit?:unknown},objects?:unknown};if(page.board?.spaceId!==next.scope.spaceId||page.board.schema!==1||typeof page.board.id!=="string"||!/^([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$/.test(page.board.id)||page.board.id==="00000000-0000-0000-0000-000000000000"||!Number.isSafeInteger(page.board.generation)||Number(page.board.generation)<1||!Number.isSafeInteger(page.board.revision)||Number(page.board.revision)<0||typeof page.access?.canEdit!=="boolean"||typeof page.access.canComment!=="boolean"||!Array.isArray(page.objects)||page.objects.length>1)return;button.hidden=false;return;}
   panel.hidden=false;status.textContent="Загрузка доски…";
   mode.hidden=!next.live||!extra?.live;mode.textContent=liveMode?"Просмотр и комментарии":"Совместный режим";
   if(liveMode&&next.live&&extra?.live){
    const l=new LiveBoardClient(next.scope,(s,q,signal)=>read(s,q,AbortSignal.any([signal,current.signal,AbortSignal.timeout(5000)])),{request:(s,q,signal)=>extra.live!.request(s,q,AbortSignal.any([signal,current.signal]))},undefined,200,undefined,true,next.rootCreate===true,next.rootLabel===true,next.rootDelete===true,next.connectorCreate===true,next.connectorMutation===true,next.connectorReanchor===true,next.childCreate===true,next.leafReparent===true,next.leafGroup===true,next.leafUngroup===true,next.leafInverse===true);live=l;board=l.board;
    if(!await l.connect()||!alive()||!await l.verifyCurrent()||!alive())throw Error("live unavailable");
    const p=new PresentationProjection(l.board,(s,q,signal)=>presentation(s,q,AbortSignal.any([signal,current.signal,AbortSignal.timeout(5000)])));projection=p;
    if(!await p.refresh()||!alive()||!l.board.snapshot().scene)throw Error("live projection unavailable");
    disposeProjection=l.board.subscribe(v=>{if(alive()&&v.status==="ready")void p.refresh();});
    const meta=l.board.snapshot().board;if(next.comments&&meta){liveComments=new CommentClient(next.scope,meta,{read:(s,q,signal)=>extra.comments.read(s,q,AbortSignal.any([signal,current.signal,AbortSignal.timeout(5000)])),apply:(s,q,signal)=>extra.comments.apply(s,q,AbortSignal.any([signal,current.signal,AbortSignal.timeout(5000)]))},undefined,20,true);liveCommentsAttached=true;syncLiveComments();}
    mounted=mountCanvasPrototype(surface,l.board.snapshot().scene!,{live:l,livePresentation:p,liveComments});
    if(next.history&&extra.history)history=mountBoardHistory(panel,surface,new BoardHistoryClient(l.board,(s,q,signal)=>extra.history!(s,q,AbortSignal.any([signal,current.signal,AbortSignal.timeout(5000)])),()=>alive()&&l.snapshot().status==="connected"),()=>{if(alive()){opened=false;scrub();}});
    l.subscribe(v=>{if(!alive())return;syncLiveComments();if(v.status==="revoked"){opened=false;scrub();}else if(v.status==="offline"){detachLive();reconnect.hidden=false;status.textContent="Нет подтверждённого соединения с доской";}});
    status.textContent=next.rootCreate?"Совместный режим: создание объектов, перемещение и размер":"Совместный режим: перемещение и размер";button.hidden=false;return;
   }
   // Only the detached read-only path can request this one current complete
   // native representation. Never use it to enter live collaboration.
   let bundle=await extra?.bundle?.(next.scope,current.signal);if(!alive())return;
   const c=new StructuralBoardClient(next.scope,{read(s,q,signal){if(bundle&&q.limit===200&&q.board===undefined&&q.after===undefined)return Promise.resolve(bundle.snapshot);return read(s,q,AbortSignal.any([signal,current.signal]));},apply(){throw new BoardFailure("denied");}});board=c;
   if(!await c.load()||!alive())throw Error("board unavailable");
   const p=new PresentationProjection(c,(s,q,signal)=>{const b=bundle?.snapshot.board;if(bundle&&b&&q.limit===32&&q.after===undefined&&q.boardId===b.id&&q.generation===b.generation&&q.revision===b.revision)return Promise.resolve(bundle[q.kind]);return presentation(s,q,AbortSignal.any([signal,current.signal]));});projection=p;
   if(!await p.refresh()||!alive())throw Error("presentation unavailable");
   // No indefinite renderer cache or second use after current load.
   bundle=undefined;
   const scene=p.snapshot();if(!scene)throw Error("presentation unavailable");
   const meta=c.snapshot().board;const comments=next.comments&&extra&&meta?new CommentClient(next.scope,meta,{read:(s,q,signal)=>extra.comments.read(s,q,AbortSignal.any([signal,current.signal])),apply:(s,q,signal)=>extra.comments.apply(s,q,AbortSignal.any([signal,current.signal]))}):undefined;
   comments?.subscribe(v=>{if(v.status==="revoked"&&alive()){opened=false;scrub();}});
   mounted=mountCanvasPrototype(surface,scene.scene,{presentation:scene,readOnlyComments:comments});if(next.history&&extra?.history)history=mountBoardHistory(panel,surface,new BoardHistoryClient(c,(s,q,signal)=>extra.history!(s,q,AbortSignal.any([signal,current.signal,AbortSignal.timeout(5000)])),alive),()=>{if(alive()){opened=false;scrub();}});status.textContent=comments?"Просмотр и комментарии согласно правам":"Только просмотр";button.hidden=false;
  }catch{if(alive()){const failedLive=liveMode;liveMode=false;if(failedLive&&keep){scrub();opened=true;await update(next);if(admission?.key===next.key&&next.valid()&&!panel.hidden)status.textContent="Совместный режим недоступен. Просмотр и комментарии согласно правам";}else{opened=false;if(keep){void update(next);}else{panel.hidden=true;button.hidden=true;}}}}
 }
 button.onclick=()=>{if(admission?.valid()){opened=true;void update(admission);}};
 close.onclick=()=>{const current=admission;opened=false;liveMode=false;void update(current);};
 mode.onclick=()=>{if(!admission?.valid()||!admission.live||!extra?.live)return;liveMode=!liveMode;if(!liveMode){scrub();}void update(admission);};
 reconnect.onclick=()=>{if(admission?.valid())void verifyLive(admission);};
 return {update,clear,pause,dispose(){clear();button.remove();panel.remove();}};
}
