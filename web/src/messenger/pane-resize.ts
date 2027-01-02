import {applyPanelLayout,readPanelLayout,type PanelLayout,type PanelLayoutSnapshot} from "../panel-layout-portable.js";
import {resetLayoutKey} from "../panel-layout-reset.js";
import type {Session} from "./model.js";
export type PaneWidths={left:number;right:number};
const DEFAULTS:PaneWidths={left:240,right:360};
// Gaps around and between the panels; with a right panel open its own 8px is already in the limits below.
const PANEL_GAPS=24;
const clamp=(value:number,min:number,max:number)=>Math.round(Math.max(min,Math.min(max,Number.isFinite(value)?value:min)));
export function widthKey(identity:Pick<Session,"serverScope"|"accountId">|undefined){return identity&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(identity.serverScope)&&Number.isSafeInteger(identity.accountId)&&identity.accountId>0?`phara:messenger:panes:${identity.serverScope}:${identity.accountId}`:undefined;}
export function readWidths(raw:string|null):PaneWidths{try{const value=JSON.parse(raw??"null");if(value&&Number.isFinite(value.left)&&Number.isFinite(value.right))return {left:clamp(value.left,180,460),right:clamp(value.right,220,640)};}catch{}return {...DEFAULTS};}
export function paneLimits(total:number,rightOpen:boolean,voiceOpen:boolean,directPresence=false){const reserve=rightOpen?(directPresence?390:300)+220+8:voiceOpen?320+280+8:320;return {leftMax:clamp(total-reserve,180,460)};}
export function rightLimit(total:number,left:number,directPresence=false){return clamp(total-left-(directPresence?390:300)-8,220,640);}

/** CSS-only resize: the mounted timeline, editors and voice stage are never replaced. */
export function setupMessengerPaneResize(shell:HTMLElement,sidebar:HTMLElement,info:HTMLElement,chat:HTMLElement,body:HTMLElement){
 const thread=chat.querySelector<HTMLElement>(".messenger-thread-panel")!;if(!thread)throw Error("missing-thread-panel");
 const desktop=matchMedia("(min-width:641px)"),infoDesktop=matchMedia("(min-width:901px)"),threadDesktop=matchMedia("(min-width:781px)");
 const root=document.body;let key:string|undefined,preferred={...DEFAULTS},actual={...DEFAULTS},max={left:460,right:640};
 let drag:{handle:HTMLElement;side:keyof PaneWidths;pointer:number;x:number;width:number;old:number;scope:string}|undefined;
 const handle=(side:keyof PaneWidths,label:string)=>{const node=document.createElement("div");node.className="messenger-pane-resize messenger-pane-resize-"+side;node.setAttribute("role","separator");node.setAttribute("aria-orientation","vertical");node.setAttribute("aria-label",label);node.tabIndex=0;node.hidden=true;return node;};
 const left=handle("left","\u0428\u0438\u0440\u0438\u043d\u0430 \u043b\u0435\u0432\u043e\u0439 \u043f\u0430\u043d\u0435\u043b\u0438"),rightInfo=handle("right","\u0428\u0438\u0440\u0438\u043d\u0430 \u043f\u0440\u0430\u0432\u043e\u0439 \u043f\u0430\u043d\u0435\u043b\u0438"),rightThread=handle("right","\u0428\u0438\u0440\u0438\u043d\u0430 \u0432\u0435\u0442\u043a\u0438");
 thread.id=thread.id||"messenger-thread-panel";left.setAttribute("aria-controls",sidebar.id);rightInfo.setAttribute("aria-controls",info.id);rightThread.setAttribute("aria-controls",thread.id);sidebar.after(left);info.before(rightInfo);thread.before(rightThread);
 const save=()=>{if(key)try{localStorage.setItem(key,JSON.stringify(preferred));}catch{}};
 const read=()=>{try{return readWidths(key?localStorage.getItem(key):null);}catch{return {...DEFAULTS};}};
 function apply(){
  const total=(shell.clientWidth||document.documentElement.clientWidth)-PANEL_GAPS,voice=body.dataset.voice==="true",voiceOpen=voice&&body.dataset.voiceChat==="true"&&infoDesktop.matches&&info.hidden===true;
  const showInfo=!!key&&!shell.hidden&&!info.hidden&&infoDesktop.matches,showThread=!!key&&!shell.hidden&&!thread.hidden&&!voice&&threadDesktop.matches;
  const showLeft=!!key&&!shell.hidden&&desktop.matches;
  // A direct peer identity needs a physically usable title/status area in the common header. Responsive only; preferred widths are not rewritten.
  const directPresence=root.dataset.directPresenceChrome==="true"&&(showInfo||showThread);
  max.left=paneLimits(total,showInfo||showThread,voiceOpen,directPresence).leftMax;actual.left=clamp(preferred.left,180,max.left);
  max.right=rightLimit(total,actual.left,directPresence);actual.right=clamp(preferred.right,220,max.right);
  root.style.setProperty("--messenger-rail-width",actual.left+"px");root.style.setProperty("--messenger-right-width",actual.right+"px");
  left.hidden=!showLeft;rightInfo.hidden=!showInfo;rightThread.hidden=!showThread;
  for(const [node,side] of [[left,"left"],[rightInfo,"right"],[rightThread,"right"]] as const){node.setAttribute("aria-valuemin",side==="left"?"180":"220");node.setAttribute("aria-valuemax",String(max[side]));node.setAttribute("aria-valuenow",String(actual[side]));node.setAttribute("aria-valuetext",actual[side]+" px");}
 }
 function stop(commit:boolean){const active=drag;if(!active)return;drag=undefined;active.handle.removeAttribute("data-resizing");root.removeAttribute("data-pane-resizing");if(active.handle.hasPointerCapture(active.pointer))active.handle.releasePointerCapture(active.pointer);if(active.scope===key){if(commit)save();else preferred[active.side]=active.old;apply();}}
 function update(){if(drag&&drag.handle.hidden)stop(false);apply();if(drag&&drag.handle.hidden)stop(false);}
 function bind(node:HTMLElement,side:keyof PaneWidths){
  node.addEventListener("pointerdown",e=>{if(e.button!==0||!key||node.hidden||drag)return;e.preventDefault();drag={handle:node,side,pointer:e.pointerId,x:e.clientX,width:actual[side],old:preferred[side],scope:key};node.setPointerCapture(e.pointerId);node.dataset.resizing="true";root.dataset.paneResizing="true";});
  node.addEventListener("pointermove",e=>{if(!drag||drag.handle!==node||drag.pointer!==e.pointerId||drag.scope!==key)return;preferred[side]=clamp(drag.width+(e.clientX-drag.x)*(side==="left"?1:-1),side==="left"?180:220,max[side]);apply();});
  node.addEventListener("pointerup",e=>{if(drag?.pointer===e.pointerId&&drag.handle===node){if(Math.abs(e.clientX-drag.x)>1){preferred[side]=clamp(drag.width+(e.clientX-drag.x)*(side==="left"?1:-1),side==="left"?180:220,max[side]);apply();stop(true);}else stop(false);}});node.addEventListener("pointercancel",e=>{if(drag?.pointer===e.pointerId&&drag.handle===node)stop(false);});node.addEventListener("lostpointercapture",()=>{if(drag?.handle===node)stop(false);});
  node.addEventListener("keydown",e=>{if(e.key==="Escape"&&drag){e.preventDefault();stop(false);return;}if(!key||node.hidden||drag||!["ArrowLeft","ArrowRight","Home","End"].includes(e.key))return;e.preventDefault();const min=side==="left"?180:220;const direction=(e.key==="ArrowRight"?1:-1)*(side==="left"?1:-1);preferred[side]=clamp(e.key==="Home"?min:e.key==="End"?max[side]:actual[side]+direction*(e.shiftKey?48:16),min,max[side]);apply();save();});
 }
 bind(left,"left");bind(rightInfo,"right");bind(rightThread,"right");
 const observer=new ResizeObserver(update);observer.observe(shell);const visibility=new MutationObserver(update);for(const node of [shell,info,thread,body])visibility.observe(node,{attributes:true,attributeFilter:["hidden","data-voice","data-voice-chat","data-direct-presence-chrome"]});for(const mq of [desktop,infoDesktop,threadDesktop])mq.addEventListener("change",update);
 window.addEventListener("keydown",e=>{if(e.key==="Escape"&&drag){e.preventDefault();stop(false);}},true);
 window.addEventListener("storage",e=>{if(key&&e.key===key&&!drag){preferred=read();apply();}});
 return {canReset(identity?:Session){return !!key&&key===widthKey(identity);},portableSnapshot(identity?:Session){if(drag)return;try{return readPanelLayout(localStorage,"messenger",key,widthKey(identity));}catch{}},applyPortable(identity:Session|undefined,before:PanelLayoutSnapshot,desired:PanelLayout){if(drag)return "stale" as const;try{const error=applyPanelLayout(localStorage,"messenger",key,widthKey(identity),before,desired);if(error)return error;if(desired.module!=="messenger")return "invalid" as const;preferred={...desired.values};apply();}catch{return "storage" as const;}},reset(identity?:Session){return resetLayoutKey(key,widthKey(identity),k=>localStorage.removeItem(k),()=>{stop(false);preferred={...DEFAULTS};apply();});},setScope(identity?:Session){const next=widthKey(identity);if(next===key)return;stop(false);key=next;preferred=read();apply();}};
}
