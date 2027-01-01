/** Explicit review-only foreground lifecycle for optional alert socket.
 * Mounted by the explicit authenticated Workspace capability only. The existing presence chrome
 * keeps the opaque handle in memory and independently reports confirmed
 * lease refreshes (including unchanged status). No alert polling, no
 * automatic retry or source selection in browser.
 */
import type {OwnPresenceIdentity} from "./own-presence-menu-review.js";
import {mountWorkspaceAlertSocketReview} from "./workspace-alert-socket-review.js";
type Presence={
 currentHandle:(identity:OwnPresenceIdentity)=>string|undefined;
 subscribeLeaseConfirmation:(listener:()=>void)=>()=>void;
};
type Config={scope:string;key:CryptoKey;incarnation?:string;deliveryEpoch?:string};
type Options={
 host:HTMLElement;presence:Presence;identity:()=>OwnPresenceIdentity|undefined;
 trustedConfig:()=>Config|undefined;signal:AbortSignal;
};
// Fixed optional path. No URL/contact accepted from external data; the
// server factory is unregistered by default.
const route="/api/auth/personal/workspace-alert-review/ws";
const same=(a:OwnPresenceIdentity|undefined,b:OwnPresenceIdentity|undefined)=>!!a&&!!b&&a.serverScope===b.serverScope&&a.accountId===b.accountId&&a.epoch===b.epoch;
type Active={identity:OwnPresenceIdentity;handle:string;key:CryptoKey;incarnation?:string;deliveryEpoch?:string;stop:AbortController};
export function mountWorkspaceAlertLifecycleReview(o:Options){
 let active:Active|undefined,disposed=false,lastStart=0;
 function clear(){const old=active;active=undefined;old?.stop.abort();}
 function current(a:Active){
   const config=o.trustedConfig();return !disposed&&!o.signal.aborted&&!document.hidden&&o.host.isConnected&&active===a&&same(a.identity,o.identity())&&o.presence.currentHandle(a.identity)===a.handle&&config?.scope===a.identity.serverScope&&config.key===a.key&&config.incarnation===a.incarnation&&config.deliveryEpoch===a.deliveryEpoch;
 }
 function sync(){
   const i=o.identity(),config=o.trustedConfig();
   if(disposed||o.signal.aborted||document.hidden||!o.host.isConnected||!i||!config||config.scope!==i.serverScope){clear();return;}
   const handle=o.presence.currentHandle(i);if(!handle){clear();return;}
   // Every real lease confirmation invalidates the previously pinned expiry
   // even when handle and status are unchanged. Abort stale sockets/DOM.
   clear();
   // This is a conservative floor, not a reconnect/retry timer. Rapid
   // identity/visibility flaps do not generate another socket.
   if(lastStart&&performance.now()-lastStart<500){return;}
   lastStart=performance.now();
   const a:Active={identity:{...i},handle,key:config.key,incarnation:config.incarnation,deliveryEpoch:config.deliveryEpoch,stop:new AbortController()};active=a;
   try{
      const url=new URL(route,location.origin);url.protocol=url.protocol==="https:"?"wss:":"ws:";
      const socket=new WebSocket(url);
      mountWorkspaceAlertSocketReview({socket,host:o.host,key:a.key,scope:a.identity.serverScope,accountId:a.identity.accountId,handle:a.handle,incarnation:a.incarnation,deliveryEpoch:a.deliveryEpoch,signal:a.stop.signal,current:()=>current(a)});
   }catch{clear();}
 }
 function visibility(){if(document.hidden)clear();else sync();}
 const unsubscribe=o.presence.subscribeLeaseConfirmation(sync);
 document.addEventListener("visibilitychange",visibility);
 function dispose(){if(disposed)return;disposed=true;clear();unsubscribe();document.removeEventListener("visibilitychange",visibility);o.signal.removeEventListener("abort",dispose);}
 o.signal.addEventListener("abort",dispose,{once:true});
 if(o.signal.aborted)dispose();else sync();
 return {sync,dispose};
}
