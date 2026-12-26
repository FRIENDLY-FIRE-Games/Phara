import {ReceiptQueue,validReceiptToken,type ReceiptProof} from "./receipt-model.js";
import type {Message} from "./message-model.js";
import {MessengerError} from "./api.js";
type Request=<T>(path:string,method?:string,body?:unknown,signal?:AbortSignal)=>Promise<T>;
const proof=(m:Message):ReceiptProof|undefined=>validReceiptToken(m.receiptToken)?{messageId:m.id,token:m.receiptToken}:undefined;
// Data delivery is queued only from accepted message DTOs. Read is separate:
// an issued message must remain actually visible in the selected foreground
// timeline for a dwell interval, not merely be downloaded or lie below a cursor.
export function createReceiptController(options:{viewport:HTMLElement;channelId:string;accountId:number;request:Request;active:()=>boolean;message:(id:string)=>Message|undefined;onRead:()=>void;onError:(error:unknown)=>boolean;onProofExpired:()=>void}){
  const queue=new ReceiptQueue(),controller=new AbortController();let dead=false,flushing=false,timer=0,retries=0;
  const observed=new Set<HTMLElement>(),dwell=new Map<HTMLElement,number>();
  function isVisible(node:HTMLElement){
    if(dead||!options.active()||document.visibilityState!=="visible"||!document.hasFocus()||!!document.querySelector("dialog[open]")||!node.isConnected||!options.viewport.getClientRects().length)return false;
    const view=options.viewport.getBoundingClientRect(),rect=node.getBoundingClientRect();const height=Math.max(0,Math.min(view.bottom,rect.bottom)-Math.max(view.top,rect.top));const width=Math.max(0,Math.min(view.right,rect.right)-Math.max(view.left,rect.left));return width>0&&rect.height>0&&height>=Math.min(view.height*.7,rect.height*.6);
  }
  function cancel(node:HTMLElement){const handle=dwell.get(node);if(handle)window.clearTimeout(handle);dwell.delete(node);}
  function consider(node:HTMLElement){
    const id=node.closest<HTMLElement>("[data-message-id]")?.dataset.messageId;const m=id?options.message(id):undefined;if(!m||m.authorId===options.accountId||queue.hasRead(m.id)||!proof(m)||!isVisible(node)){cancel(node);return;}
    if(dwell.has(node))return;dwell.set(node,window.setTimeout(()=>{
      dwell.delete(node);if(!isVisible(node))return;const current=options.message(m.id);const p=current&&proof(current);if(!p||current.authorId===options.accountId||queue.hasRead(current.id))return;queue.visible(p);schedule(0);
    },350));
  }
  const intersection=new IntersectionObserver(entries=>{for(const entry of entries){const node=entry.target as HTMLElement;if(entry.isIntersecting)consider(node);else cancel(node);}}, {root:options.viewport,threshold:[0,.25,.5,.75,1]});
  function sync(){if(dead)return;const next=new Set(Array.from(options.viewport.querySelectorAll<HTMLElement>('.messenger-message-row:not([data-pending]) .messenger-message-content')));for(const node of observed){if(!next.has(node)){intersection.unobserve(node);observed.delete(node);cancel(node);}}for(const node of next)if(!observed.has(node)){observed.add(node);intersection.observe(node);}for(const node of observed)consider(node);}
  const mutations=new MutationObserver(sync);mutations.observe(options.viewport,{childList:true,subtree:true});
  const focus=()=>{for(const node of observed)consider(node);};const blur=()=>{for(const node of observed)cancel(node);};
  document.addEventListener("visibilitychange",focus);document.addEventListener("focusin",focus);window.addEventListener("focus",focus);window.addEventListener("blur",blur);window.addEventListener("online",online);
  function online(){schedule(0);focus();}
  function schedule(delay=160){if(dead||flushing||timer||!queue.pending||!navigator.onLine)return;timer=window.setTimeout(()=>{timer=0;void flush();},delay);}
  async function flush(){
    if(dead||flushing||!navigator.onLine||!options.active())return;flushing=true;let failed=false;
    try{for(const kind of ["read","delivery"] as const){const batch=queue.next(kind);if(!batch.length)continue;
      try{await options.request<void>(`/channels/${options.channelId}/${kind}`,"POST",{receipts:batch},controller.signal);if(dead)return;queue.confirmed(kind,batch);retries=0;if(kind==="read")options.onRead();}
      catch(e){if(dead)return;if(options.onError(e))return;if(e instanceof MessengerError&&e.status===400){queue.discard(kind,batch);options.onProofExpired();}else{failed=true;retries++;break;}}
    }}finally{flushing=false;if(!dead)schedule(failed?Math.min(8000,500*2**Math.min(retries,4)):160);}
  }
  return {forget(ids:readonly string[]){queue.forget(ids);for(const node of observed){const id=node.closest<HTMLElement>("[data-message-id]")?.dataset.messageId;if(id&&ids.includes(id))cancel(node);}},received(messages:readonly Message[]){for(const m of messages){const p=proof(m);if(p&&m.authorId!==options.accountId)queue.received(p);}schedule();focus();},sync,clear(){dead=true;controller.abort();window.clearTimeout(timer);mutations.disconnect();intersection.disconnect();for(const node of observed)cancel(node);observed.clear();queue.clear();document.removeEventListener("visibilitychange",focus);document.removeEventListener("focusin",focus);window.removeEventListener("focus",focus);window.removeEventListener("blur",blur);window.removeEventListener("online",online);}};
}
