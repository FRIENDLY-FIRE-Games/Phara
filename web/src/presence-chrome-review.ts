// Actual shared #211 profile chrome, gated by current verified self capability.
// Construction is inert; absent capability makes no DOM/style/network request.
import {parsePresenceReviewCapabilities} from "./presence-composition-review.js";
import {mountOwnPresenceReview,ownPresenceReviewTransport,type OwnPresenceIdentity,type OwnPresenceStatus,type OwnPresenceSnapshot} from "./own-presence-menu-review.js";
import {mountPresenceConnectionReview,presenceConnectionReviewTransport} from "./presence-connection-review.js";
type Verified={accountId:number|undefined;epoch:number;serverScope?:string};
const same=(a:OwnPresenceIdentity|undefined,b:OwnPresenceIdentity|undefined)=>!!a&&!!b&&a.accountId===b.accountId&&a.epoch===b.epoch&&a.serverScope===b.serverScope;
export function createPresenceChromeReview(root:EventTarget){
 const leaseListeners=new Set<()=>void>();const leaseChanged=()=>{for(const receive of leaseListeners)try{receive();}catch{/* optional review observer */}};
 let connectionChanged:(()=>void)|undefined,snapshotChanged:((snapshot:OwnPresenceSnapshot|undefined)=>void)|undefined;
 let owner:OwnPresenceIdentity|undefined,menu:ReturnType<typeof mountOwnPresenceReview>|undefined,bridge:ReturnType<typeof mountPresenceConnectionReview>|undefined,slot:HTMLElement|undefined,toggle:HTMLElement|undefined,confirmed:OwnPresenceStatus|undefined;
 const identity=()=>owner;
 const refresh=()=>{if(owner&&confirmed!==undefined)void menu?.refreshIfIdle();};
 function clear(closeCurrent=false){const old=bridge;bridge=undefined;confirmed=undefined;if(!closeCurrent)owner=undefined;void old?.dispose();owner=undefined;toggle?.removeEventListener("click",refresh);toggle=undefined;menu?.dispose();menu=undefined;slot?.remove();slot=undefined;connectionChanged?.();leaseChanged();}
 function sync(raw:unknown,verified:Verified){const cap=parsePresenceReviewCapabilities(raw,verified.serverScope);if(!cap||!Number.isSafeInteger(verified.accountId)||!verified.accountId||verified.accountId<1||!Number.isSafeInteger(verified.epoch)||verified.epoch<0){clear();return;}
 const next={serverScope:cap.scope,accountId:verified.accountId,epoch:verified.epoch};if(same(owner,next)){if(confirmed===undefined)void bridge?.start();return;}clear();
 const header=document.querySelector<HTMLElement>("#header-profile"),anchor=header?.querySelector<HTMLElement>("#profile-toggle"),menuRoot=header?.querySelector<HTMLElement>("#profile-menu"),identityRow=menuRoot?.querySelector<HTMLElement>(".profile-menu-identity");if(!anchor||!menuRoot||!identityRow||identityRow.parentElement!==menuRoot||!anchor.querySelector("#account-avatar"))return;
 owner=next;slot=document.createElement("div");identityRow.after(slot);toggle=anchor;
 menu=mountOwnPresenceReview({menuSlot:slot,avatarAnchor:anchor,identity,transport:ownPresenceReviewTransport(),onSnapshot:snapshot=>snapshotChanged?.(snapshot)});toggle.addEventListener("click",refresh);
 bridge=mountPresenceConnectionReview({identity,transport:presenceConnectionReviewTransport(),confirmed:value=>{confirmed=value;if(value===undefined)menu?.clear();else refresh();connectionChanged?.();},leaseConfirmed:leaseChanged},root);void bridge.start();
 }
 return {sync,clear,setSnapshotListener(listener:((snapshot:OwnPresenceSnapshot|undefined)=>void)|undefined){snapshotChanged=listener;},currentHandle:(candidate:OwnPresenceIdentity)=>same(owner,candidate)?bridge?.currentHandle(candidate):undefined,setConnectionListener:(listener:(()=>void)|undefined)=>{connectionChanged=listener;},subscribeLeaseConfirmation(listener:()=>void){leaseListeners.add(listener);return()=>leaseListeners.delete(listener);}};
}
