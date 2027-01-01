// Selected genuine DM only. Distinct owner + Messenger capability required,
// no global status/Person enrichment or fake local on-line value. Existing
// ordinary servers advertise neither direct feature, so no request/mount.
import {createSelectedDirectPresenceRefresh,parsePresenceReviewCapabilities,formatDirectPresenceLastSeen,type DirectPresenceSelection,type DirectPresenceReviewSnapshot} from "../presence-composition-review.js";
type Transport=(selection:DirectPresenceSelection,signal:AbortSignal)=>Promise<unknown>;
const same=(a:DirectPresenceSelection|undefined,b:DirectPresenceSelection|undefined)=>!!a&&!!b&&a.serverScope===b.serverScope&&a.accountId===b.accountId&&a.epoch===b.epoch&&a.channel===b.channel&&a.peer===b.peer;
const text={online:"Онлайн",away:"Нет на месте",dnd:"Не беспокоить",offline:"Офлайн"};
export function createDirectPresenceChromeReview(transport:Transport){
 let snapshotChanged:((selection:DirectPresenceSelection|undefined,snapshot:DirectPresenceReviewSnapshot|undefined)=>void)|undefined;let selection:DirectPresenceSelection|undefined,marker:HTMLElement|undefined,badge:HTMLElement|undefined,description:HTMLElement|undefined,refreshButton:HTMLButtonElement|undefined;
 const visible=()=>document.visibilityState==="visible";
 function paint(snapshot:DirectPresenceReviewSnapshot|undefined){snapshotChanged?.(selection,visible()?snapshot:undefined);if(!snapshot||!selection||!marker||!description||!visible()){badge?.remove();badge=undefined;if(description)description.textContent="";if(description)description.hidden=true;return;}if(!badge)badge=document.createElement("span");badge.className="own-presence-review-badge";badge.dataset.status=snapshot.status;badge.setAttribute("aria-hidden","true");if(badge.parentElement!==marker)marker.append(badge);description.hidden=false;description.textContent=((snapshot.status==="offline"&&snapshot.lastConfirmedOnline?formatDirectPresenceLastSeen(snapshot.lastConfirmedOnline):undefined)??text[snapshot.status])+(snapshot.label?" · "+snapshot.label.name:"");}
 const model=createSelectedDirectPresenceRefresh(()=>visible()?selection:undefined,transport,paint);
 function clear(){selection=undefined;model.clear();marker?.classList.remove("own-presence-review-anchor");marker=undefined;description?.remove();description=undefined;refreshButton?.remove();refreshButton=undefined;}
 function sync(ownerCapability:unknown,messengerDirect:boolean,next:DirectPresenceSelection|undefined,refresh=false){const cap=next&&parsePresenceReviewCapabilities(ownerCapability,next.serverScope);if(!cap?.direct||!messengerDirect||!next){clear();return;}if(same(selection,next)){paint(model.snapshot());if(refresh)void model.refresh();return;}
 clear();const mark=document.querySelector<HTMLElement>("#messenger-channel-icon"),title=document.querySelector<HTMLElement>("#messenger-channel-name");if(!mark||!title||mark.parentElement!==title.parentElement||mark.hidden)return;selection={...next};marker=mark;marker.classList.add("own-presence-review-anchor");description=document.createElement("span");description.className="direct-presence-review-description";description.hidden=true;description.setAttribute("role","status");title.after(description);refreshButton=document.createElement("button");refreshButton.type="button";refreshButton.className="header-icon-button direct-presence-review-refresh";refreshButton.textContent="↻";refreshButton.title="Проверить статус";refreshButton.setAttribute("aria-label","Проверить статус");refreshButton.addEventListener("click",()=>void model.refresh());description.after(refreshButton);void model.refresh();}
 // A current selected channel authorization-change event only invalidates;
 // actual status is always fetched from the signed scoped HTTP projection.
 function invalidate(channel:string){if(selection?.channel===channel)void model.invalidateChannel(channel);}
 function lost(channel:string){if(selection?.channel===channel)model.clear();}
 function visibility(){if(!visible()){model.clear();return;}if(selection)void model.refresh();}
 return {sync,clear,invalidate,lost,visibility,snapshot:model.snapshot,setSnapshotListener(listener:typeof snapshotChanged){snapshotChanged=listener;}};
}
