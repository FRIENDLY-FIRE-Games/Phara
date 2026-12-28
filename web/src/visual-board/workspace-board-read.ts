import {StructuralBoardClient,BoardFailure,type Scope,type SnapshotRequest} from "./structural-client.js";
import {PresentationProjection,type PresentationTransport} from "./presentation-projection.js";
import {mountCanvasPrototype} from "./canvas-prototype.js";
type Admission={scope:Scope;key:string;valid:()=>boolean};
type Read=(scope:Scope,q:SnapshotRequest,signal:AbortSignal)=>Promise<unknown>;
export function mountWorkspaceBoardRead(host:HTMLElement,read:Read,presentation:PresentationTransport){
 const button=document.createElement("button"),panel=document.createElement("section"),close=document.createElement("button"),surface=document.createElement("div"),status=document.createElement("output");
 button.type=close.type="button";button.textContent="Доска — просмотр";button.hidden=true;close.textContent="Закрыть доску";panel.hidden=true;panel.className="workspace-board-read-panel";panel.setAttribute("aria-label","Доска пространства — просмотр");status.setAttribute("aria-live","polite");surface.className="workspace-board-read-surface";panel.append(close,status,surface);host.append(button,panel);
 let admission:Admission|undefined,controller:AbortController|undefined,epoch=0,board:StructuralBoardClient|undefined,projection:PresentationProjection|undefined,mounted:ReturnType<typeof mountCanvasPrototype>|undefined,opened=false;
 function scrub(){controller?.abort();++epoch;mounted?.dispose();mounted=undefined;projection?.close();projection=undefined;board?.revoke();board=undefined;surface.replaceChildren();status.textContent="";panel.hidden=true;button.hidden=true;}
 function clear(){admission=undefined;opened=false;scrub();}
 async function update(next?:Admission){
  const keep=!!next&&admission?.key===next.key&&opened;
  scrub();admission=next;opened=keep;if(!next||!next.valid())return;
  const current=new AbortController(),ticket=epoch;controller=current;const alive=()=>epoch===ticket&&!current.signal.aborted&&admission===next&&next.valid();
  // Explicit current verification, not by server name or local storage.
  try{
   if(!keep){const raw=await read(next.scope,{limit:1},current.signal);if(!alive()||!raw||typeof raw!=="object")return;const page=raw as {board?:{id?:unknown;spaceId?:unknown;schema?:unknown;generation?:unknown;revision?:unknown},access?:{canComment?:unknown;canEdit?:unknown},objects?:unknown};if(page.board?.spaceId!==next.scope.spaceId||page.board.schema!==1||typeof page.board.id!=="string"||!/^([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$/.test(page.board.id)||page.board.id==="00000000-0000-0000-0000-000000000000"||!Number.isSafeInteger(page.board.generation)||Number(page.board.generation)<1||!Number.isSafeInteger(page.board.revision)||Number(page.board.revision)<0||typeof page.access?.canEdit!=="boolean"||typeof page.access.canComment!=="boolean"||!Array.isArray(page.objects)||page.objects.length>1)return;button.hidden=false;return;}
   panel.hidden=false;status.textContent="Загрузка доски…";
   const c=new StructuralBoardClient(next.scope,{read(s,q,signal){return read(s,q,AbortSignal.any([signal,current.signal]));},apply(){throw new BoardFailure("denied");}});board=c;
   if(!await c.load()||!alive())throw Error("board unavailable");
   const p=new PresentationProjection(c,(s,q,signal)=>presentation(s,q,AbortSignal.any([signal,current.signal])));projection=p;
   if(!await p.refresh()||!alive())throw Error("presentation unavailable");
   const scene=p.snapshot();if(!scene)throw Error("presentation unavailable");
   mounted=mountCanvasPrototype(surface,scene.scene,{presentation:scene});status.textContent="Только просмотр";button.hidden=false;
  }catch{if(alive()){opened=false;scrub();}}
 }
 button.onclick=()=>{if(admission?.valid()){opened=true;void update(admission);}};
 close.onclick=()=>{const current=admission;opened=false;void update(current);};
 return {update,clear,pause:scrub,dispose(){clear();button.remove();panel.remove();}};
}
