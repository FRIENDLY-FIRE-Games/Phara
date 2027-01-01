import type {OwnPresenceIdentity} from "../own-presence-menu-review.js";
import {mountMentionReceiverReview} from "./mention-receiver-review.js";
type Presence={currentHandle:(identity:OwnPresenceIdentity)=>string|undefined;subscribeLeaseConfirmation:(listener:()=>void)=>()=>void};
const same=(a:OwnPresenceIdentity|undefined,b:OwnPresenceIdentity|undefined)=>!!a&&!!b&&a.accountId===b.accountId&&a.serverScope===b.serverScope&&a.epoch===b.epoch;
// Actual feature gate comes from authenticated Messenger capability plus
// current ordinary owner presence, never user preferences or local storage.
export function setupMentionReceiverChrome(parent:HTMLElement,presence:Presence,identity:()=>OwnPresenceIdentity|undefined){
 let selected:OwnPresenceIdentity|undefined,handle:string|undefined,host:HTMLElement|undefined,life:ReturnType<typeof mountMentionReceiverReview>|undefined,socket:WebSocket|undefined,lastStart=0;
 function clear(){life?.dispose();life=undefined;socket=undefined;host?.remove();host=undefined;selected=undefined;handle=undefined;}
 function open(){
  const id=identity(),lease=id&&presence.currentHandle(id);
  if(!id||!lease||!/^[-_A-Za-z0-9]{43}$/.test(lease)||document.hidden||!parent.isConnected){clear();return;}
  if(same(selected,id)&&handle===lease&&socket&&(socket.readyState===WebSocket.OPEN||socket.readyState===WebSocket.CONNECTING))return;
  clear();if(lastStart&&performance.now()-lastStart<500)return;lastStart=performance.now();selected={...id};handle=lease;
  const el=document.createElement("div");el.className="messenger-optional-mention-alert";host=el;parent.append(el);
  try{
   const url=new URL("/api/messenger/v1/mention-events-review",location.origin);url.protocol=url.protocol==="https:"?"wss:":"ws:";
   const currentSocket=new WebSocket(url);socket=currentSocket;
   life=mountMentionReceiverReview(currentSocket,el,()=>same(selected,identity())&&!!selected&&presence.currentHandle(selected)===lease&&socket===currentSocket,{accountId:id.accountId,presenceHandle:lease});
  }catch{clear();}
 }
 // Re-open only on genuine current owner lease confirmation, not errors or
 // historic unread data. A socket serves at most one optional notification.
 presence.subscribeLeaseConfirmation(()=>{const id=identity();if(!id||!presence.currentHandle(id)){clear();return;}if(socket){clear();}open();});
 document.addEventListener("visibilitychange",()=>{if(document.hidden)clear();else open();});
 return {sync(){const id=identity(),lease=id&&presence.currentHandle(id);if(same(selected,id)&&handle===lease)return;open();},clear};
}
