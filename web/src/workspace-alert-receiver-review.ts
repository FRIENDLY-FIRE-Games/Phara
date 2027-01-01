/** Dormant, foreground-only optional alert receiver. No ordinary caller,
 * route, unread polling, notifications API or native alert integration.
 * The authenticated owner connection must pin identity/key independently.
 * A receipt proves this DOM receiver inserted a visible candidate; it is
 * neither human attention nor durable receipt nor inbox read. */
export type WorkspaceAlertReceiver = {
  Scope: string; Incarnation: string; DeliveryEpoch: string; Recipient: number;
  SessionID: string; SessionEpoch: number; LeaseID: string; ConnectionID: string; ExpiresAt: number;
};
export type WorkspaceAlertDOMReceipt = {
  kind: "workspace-in-app-dom-inserted-v1"; dispatchId: string; permitDigest: string;
  connectionId: string;
};
type Connection = {
  receiver: WorkspaceAlertReceiver;
  key: CryptoKey;
  signal: AbortSignal;
  current: () => boolean;
  // Must send over the same independently authenticated connection;
  // this local callback is deliberately NOT a persistent server ACK.
  acknowledge: (receipt: WorkspaceAlertDOMReceipt) => void | Promise<void>;
};
type Event = {Scope: string; Recipient: number; Source: "task"|"document"; NotificationID: number; CreatedAtMicros: number};
type Permit = {
  Event: Event; DispatchID: string; Incarnation: string; DeliveryEpoch: string;
  SessionID: string; SessionEpoch: number; ReceiverDigest: string; GlobalDigest: string; RecipientDigest: string;
  GlobalGeneration: number; RecipientGeneration: number; ObservedAt: number; ExpiresAt: number;
};
const enc=new TextEncoder(), dec=new TextDecoder("utf-8",{fatal:true});
const domain="phara-prospective-workspace-in-app-permit-v1\0";
const receiverDomain="phara-prospective-workspace-alert-receiver-v1\0";
const dispatchDomain="phara-prospective-workspace-alert-dispatch-v1\0";
const uuid=(x:unknown):x is string=>typeof x==="string"&&/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(x)&&x!=="00000000-0000-0000-0000-000000000000";
const pos=(x:unknown):x is number=>typeof x==="number"&&Number.isSafeInteger(x)&&x>0;
const digest=(x:unknown)=>typeof x==="string"&&/^[0-9a-f]{64}$/.test(x)&&!/^[0]+$/.test(x);
const object=(x:unknown):x is Record<string,unknown>=>!!x&&typeof x==="object"&&!Array.isArray(x);
const keys=(v:Record<string,unknown>,names:string[])=>Object.keys(v).join(",")===names.join(",");
const hex=(bytes:Uint8Array)=>Array.from(bytes,x=>x.toString(16).padStart(2,"0")).join("");
const hash=async(bytes:Uint8Array<ArrayBuffer>)=>new Uint8Array(await crypto.subtle.digest("SHA-256",bytes));
function decode(x:unknown,max:number):Uint8Array<ArrayBuffer>{
  if(typeof x!=="string"||!x.length||x.length>max||!/^[A-Za-z0-9+/]+={0,2}$/.test(x))throw Error("wire");
  const raw=atob(x);if(btoa(raw)!==x)throw Error("wire");
  return Uint8Array.from(raw,c=>c.charCodeAt(0));
}
function canonicalReceiver(r:WorkspaceAlertReceiver):WorkspaceAlertReceiver {
  const {Scope,Incarnation,DeliveryEpoch,Recipient,SessionID,SessionEpoch,LeaseID,ConnectionID,ExpiresAt}=r;
  if(![Scope,Incarnation,DeliveryEpoch,SessionID,LeaseID,ConnectionID].every(uuid)||DeliveryEpoch===Incarnation||!pos(Recipient)||!pos(SessionEpoch)||!pos(ExpiresAt))throw Error("receiver");
  return {Scope,Incarnation,DeliveryEpoch,Recipient,SessionID,SessionEpoch,LeaseID,ConnectionID,ExpiresAt};
}
function parse(raw:Uint8Array):Permit {
  const data=dec.decode(raw);
  if(!data.startsWith(domain))throw Error("domain");
  const json=data.slice(domain.length),v:unknown=JSON.parse(json);
  if(!object(v)||!keys(v,["Event","DispatchID","Incarnation","DeliveryEpoch","SessionID","SessionEpoch","ReceiverDigest","GlobalDigest","RecipientDigest","GlobalGeneration","RecipientGeneration","ObservedAt","ExpiresAt"])||
    !object(v.Event)||!keys(v.Event,["Scope","Recipient","Source","NotificationID","CreatedAtMicros"])||JSON.stringify(v)!==json)throw Error("canonical");
  const e=v.Event;
  if(!uuid(e.Scope)||!pos(e.Recipient)||e.Source!=="task"&&e.Source!=="document"||!pos(e.NotificationID)||!pos(e.CreatedAtMicros)||
    ![v.DispatchID,v.Incarnation,v.DeliveryEpoch,v.SessionID].every(uuid)||!pos(v.SessionEpoch)||!digest(v.ReceiverDigest)||!digest(v.GlobalDigest)||!digest(v.RecipientDigest)||
    !pos(v.GlobalGeneration)||!pos(v.RecipientGeneration)||!pos(v.ObservedAt)||!pos(v.ExpiresAt))throw Error("permit");
  return v as unknown as Permit;
}
function fresh(p:Permit,r:WorkspaceAlertReceiver,now:number) {
  return p.Event.Scope===r.Scope&&p.Event.Recipient===r.Recipient&&p.Incarnation===r.Incarnation&&p.DeliveryEpoch===r.DeliveryEpoch&&p.SessionID===r.SessionID&&p.SessionEpoch===r.SessionEpoch&&
    p.ObservedAt<=now&&now<p.ExpiresAt&&p.ExpiresAt-p.ObservedAt<=1000&&p.ExpiresAt<=r.ExpiresAt&&Math.floor(p.Event.CreatedAtMicros/1000)<=p.ObservedAt&&p.ExpiresAt<=Math.floor(p.Event.CreatedAtMicros/1000)+2000;
}
async function eventID(e:Event) {
  const raw=await hash(enc.encode(dispatchDomain+JSON.stringify({Scope:e.Scope,Recipient:e.Recipient,Source:e.Source,NotificationID:e.NotificationID})));
  raw[6]=(raw[6]&15)|128;raw[8]=(raw[8]&63)|128;
  const h=hex(raw.subarray(0,16));return [h.slice(0,8),h.slice(8,12),h.slice(12,16),h.slice(16,20),h.slice(20)].join("-");
}

export function mountWorkspaceAlertReceiverReview(host:HTMLElement,connection:Connection) {
  const receiver=canonicalReceiver(connection.receiver),key=connection.key;
  if(key.type!=="public"||key.algorithm.name!=="Ed25519"||!key.usages.includes("verify"))throw Error("key");
  let disposed=false, busy=false;
  const consumed=new Map<string,number>(),shown=new Set<HTMLElement>();
  function clear(){for(const el of shown)el.remove();shown.clear();}
  const current=()=>!disposed&&!connection.signal.aborted&&connection.current()&&host.isConnected&&!document.hidden;
  function dispose(){disposed=true;clear();document.removeEventListener("visibilitychange",visibility);connection.signal.removeEventListener("abort",dispose);}
  function visibility(){if(!current())clear();}
  document.addEventListener("visibilitychange",visibility);connection.signal.addEventListener("abort",dispose,{once:true});
  async function receive(envelope:unknown):Promise<boolean>{
    if(!current()||busy)return false;
    busy=true;
    try{
      if(!object(envelope)||!keys(envelope,["permit","signature"]))return false;
      const bytes=decode(envelope.permit,4096),signature=decode(envelope.signature,88);
      if(signature.length!==64)return false;
      const p=parse(bytes),now=Date.now();
      if(!fresh(p,receiver,now))return false;
      for(const [id,expires] of consumed)if(expires<=now)consumed.delete(id);
      // Bounded foreground receiver; fail closed on overload. Owner already
      // reserves at most once across sessions; this protects same tab replay.
      if(consumed.has(p.DispatchID)||consumed.size>=64)return false;
      if(!await crypto.subtle.verify("Ed25519",key,signature,bytes))return false;
      if(hex(await hash(enc.encode(receiverDomain+JSON.stringify(receiver))))!==p.ReceiverDigest||await eventID(p.Event)!==p.DispatchID)return false;
      const permitDigest=hex(await hash(bytes));
      if(!current()||!fresh(p,receiver,Date.now())||consumed.has(p.DispatchID))return false;
      consumed.set(p.DispatchID,p.ExpiresAt);
      const el=document.createElement("div");
      el.setAttribute("role","status");el.dataset.workspaceAlertDispatch=p.DispatchID;
      el.textContent=p.Event.Source==="task"?"Новое уведомление в задачах":"Новое уведомление в документах";
      // No source title/content, read-state mutation, link, navigation or OS alert.
      host.append(el);shown.add(el);
      const styles=getComputedStyle(el),rect=el.getBoundingClientRect();
      if(!current()||!fresh(p,receiver,Date.now())||styles.visibility!=="visible"||styles.display==="none"||Number(styles.opacity)===0||rect.width<=0||rect.height<=0||typeof el.checkVisibility==="function"&&!el.checkVisibility({checkOpacity:true,checkVisibilityCSS:true})){el.remove();shown.delete(el);return false;}
      setTimeout(()=>{el.remove();shown.delete(el);},4000);
      // Insertion observed (not paint/read). No retry, even if ACK outcome is
      // unknown; the optional alert may be lost, inbox still authoritative.
      try{await connection.acknowledge({kind:"workspace-in-app-dom-inserted-v1",dispatchId:p.DispatchID,permitDigest,connectionId:receiver.ConnectionID});}catch{/* unknown transport outcome */}
      return true;
    }catch{return false;}finally{busy=false;}
  }
  return {receive,dispose};
}
