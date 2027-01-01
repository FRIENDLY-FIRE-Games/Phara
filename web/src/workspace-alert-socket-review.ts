/** Review-only browser side of the private one-shot Workspace alert socket.
 * Does not open sockets or poll inbox; the separately gated lifecycle owns startup.
 * The caller pins a reviewed owner public key and active account/scope and
 * passes its own private presence handle over the same-origin socket only. */
import {mountWorkspaceAlertReceiverReview,type WorkspaceAlertReceiver} from "./workspace-alert-receiver-review.js";
const enc=new TextEncoder(),dec=new TextDecoder("utf-8",{fatal:true});
const uuid=(x:unknown):x is string=>typeof x==="string"&&/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(x)&&x!=="00000000-0000-0000-0000-000000000000";
const pos=(x:unknown):x is number=>typeof x==="number"&&Number.isSafeInteger(x)&&x>0;
const digest=(x:unknown):x is string=>typeof x==="string"&&/^[0-9a-f]{64}$/.test(x)&&!/^0+$/.test(x);
const object=(x:unknown):x is Record<string,unknown>=>!!x&&typeof x==="object"&&!Array.isArray(x);
const exact=(v:Record<string,unknown>,names:string[])=>Object.keys(v).join(",")===names.join(",");
const hex=(bytes:Uint8Array)=>Array.from(bytes,x=>x.toString(16).padStart(2,"0")).join("");
function b64(x:unknown,max:number):Uint8Array<ArrayBuffer>{
 if(typeof x!=="string"||!x.length||x.length>max||!/^[A-Za-z0-9+/]+={0,2}$/.test(x))throw Error("wire");
 const raw=atob(x);if(btoa(raw)!==x)throw Error("wire");return Uint8Array.from(raw,c=>c.charCodeAt(0));
}
function body(raw:Uint8Array,domain:string):Record<string,unknown>{
 const data=dec.decode(raw);if(!data.startsWith(domain))throw Error("domain");
 const json=data.slice(domain.length),value:unknown=JSON.parse(json);
 if(!object(value)||JSON.stringify(value)!==json)throw Error("canonical");return value;
}
type SocketOptions={
 socket:WebSocket;host:HTMLElement;key:CryptoKey;scope:string;accountId:number;
 handle:string;signal:AbortSignal;current:()=>boolean;incarnation?:string;deliveryEpoch?:string;
};
type Challenge={socketId:string;challenge:string;expiresAt:number};
type Attempt={SocketID:string;Challenge:string;Nonce:string;DispatchID:string;PermitDigest:string;ReceiverDigest:string;ExpiresAt:number};
export function mountWorkspaceAlertSocketReview(o:SocketOptions){
 const socket=o.socket,endpoint=new URL(socket.url),same=endpoint.origin.replace(/^ws/,"http")===location.origin;
 if(!same||endpoint.search||endpoint.hash||!uuid(o.scope)||!pos(o.accountId)||!/^[-_A-Za-z0-9]{43}$/.test(o.handle)||o.key.type!=="public"||o.key.algorithm.name!=="Ed25519"||!o.key.usages.includes("verify")||(o.incarnation!==undefined||o.deliveryEpoch!==undefined)&&(!uuid(o.incarnation)||!uuid(o.deliveryEpoch)||o.incarnation===o.deliveryEpoch))throw Error("admission");
 let challenge:Challenge|undefined,receiver:WorkspaceAlertReceiver|undefined,attempt:Attempt|undefined,admissionExpiry=0;
 let renderer:ReturnType<typeof mountWorkspaceAlertReceiverReview>|undefined,done=false,successful=false,queue=Promise.resolve();
 const life=new AbortController();
 const current=()=>!done&&!o.signal.aborted&&o.current()&&!document.hidden&&socket.readyState===WebSocket.OPEN;
 function dispose(){done=true;life.abort();renderer?.dispose();socket.removeEventListener("message",message);socket.removeEventListener("close",closed);socket.removeEventListener("error",failed);o.signal.removeEventListener("abort",dispose);if(socket.readyState<=WebSocket.OPEN)socket.close();}
 function closed(){
  // Normal one-shot socket shutdown after this actual insertion must not
  // erase the alert immediately: it remains ephemeral under the outer
  // account lifecycle. Any other shutdown fails closed.
  if(!successful)dispose();
  else {done=true;socket.removeEventListener("message",message);socket.removeEventListener("close",closed);socket.removeEventListener("error",failed);}
 }
 function failed(){dispose();}
 async function signed(v:Record<string,unknown>,domain:string){
  const raw=b64(v.proof,4096),signature=b64(v.signature,88);
  if(signature.length!==64||!await crypto.subtle.verify("Ed25519",o.key,signature,raw))throw Error("signature");
  return body(raw,domain);
 }
 async function receive(data:unknown){
  if(!current()||typeof data!=="string"||data.length>8192)throw Error("socket");
  const v:unknown=JSON.parse(data);
  // Server's canonical JSON prevents ambiguous fields in unsigned challenge
  // and framing; all authority still comes from separately signed proofs.
  if(!object(v)||JSON.stringify(v)!==data.trimEnd())throw Error("frame");
  if(!challenge){
   if(!exact(v,["type","socketId","challenge","expiresAt"])||v.type!=="workspace.alert.challenge.v1"||!uuid(v.socketId)||!uuid(v.challenge)||v.socketId===v.challenge||!pos(v.expiresAt)||v.expiresAt<=Date.now()||v.expiresAt>Date.now()+2000)throw Error("challenge");
   challenge={socketId:v.socketId,challenge:v.challenge,expiresAt:v.expiresAt};
   socket.send(JSON.stringify({type:"workspace.alert.echo.v1",socketId:challenge.socketId,challenge:challenge.challenge,scope:o.scope,accountId:o.accountId,handle:o.handle}));return;
  }
  if(!receiver){
   if(!exact(v,["type","proof","signature"])||v.type!=="workspace.alert.admitted.v1")throw Error("admission");
   const p=await signed(v,"phara-workspace-alert-socket-admission-v1\0");
   if(!current()||!exact(p,["SocketID","Challenge","Receiver","ExpiresAt"])||p.SocketID!==challenge.socketId||p.Challenge!==challenge.challenge||!pos(p.ExpiresAt)||challenge.expiresAt<=Date.now()||p.ExpiresAt>Date.now()+15000||p.ExpiresAt<=Date.now()||!object(p.Receiver))throw Error("admission");
   const r=p.Receiver;
   if(!exact(r,["Scope","Incarnation","DeliveryEpoch","Recipient","SessionID","SessionEpoch","LeaseID","ConnectionID","ExpiresAt"])||r.Scope!==o.scope||r.Recipient!==o.accountId||![r.Incarnation,r.DeliveryEpoch,r.SessionID,r.LeaseID,r.ConnectionID].every(uuid)||r.Incarnation===r.DeliveryEpoch||o.incarnation!==undefined&&r.Incarnation!==o.incarnation||o.deliveryEpoch!==undefined&&r.DeliveryEpoch!==o.deliveryEpoch||!pos(r.SessionEpoch)||!pos(r.ExpiresAt)||r.ExpiresAt<p.ExpiresAt)throw Error("receiver");
   receiver=r as unknown as WorkspaceAlertReceiver;admissionExpiry=p.ExpiresAt;
   renderer=mountWorkspaceAlertReceiverReview(o.host,{receiver,key:o.key,signal:life.signal,current,acknowledge:receipt=>{
      const a=attempt,conn=receiver;
      if(!current()||!a||!conn||Date.now()>=a.ExpiresAt||receipt.dispatchId!==a.DispatchID||receipt.permitDigest!==a.PermitDigest||receipt.connectionId!==conn.ConnectionID)throw Error("ack");
      socket.send(JSON.stringify({type:"workspace.alert.dom-inserted.v1",socketId:a.SocketID,challenge:a.Challenge,nonce:a.Nonce,dispatchId:a.DispatchID,permitDigest:a.PermitDigest,connectionId:conn.ConnectionID}));successful=true;
   }});return;
  }
  if(attempt||!renderer||!exact(v,["type","proof","signature","envelope"])||v.type!=="workspace.alert.attempt.v1"||!object(v.envelope)||!exact(v.envelope,["permit","signature"]))throw Error("attempt");
  const p=await signed(v,"phara-workspace-alert-socket-attempt-v1\0");
  if(!current()||!exact(p,["SocketID","Challenge","Nonce","DispatchID","PermitDigest","ReceiverDigest","ExpiresAt"])||p.SocketID!==challenge.socketId||p.Challenge!==challenge.challenge||!uuid(p.Nonce)||!uuid(p.DispatchID)||!digest(p.PermitDigest)||!digest(p.ReceiverDigest)||!pos(p.ExpiresAt)||p.ExpiresAt>admissionExpiry||p.ExpiresAt<=Date.now())throw Error("attempt");
  const bytes=b64(v.envelope.permit,4096),permit=body(bytes,"phara-prospective-workspace-in-app-permit-v1\0");
  if(hex(new Uint8Array(await crypto.subtle.digest("SHA-256",bytes)))!==p.PermitDigest||permit.DispatchID!==p.DispatchID||permit.ReceiverDigest!==p.ReceiverDigest||permit.ExpiresAt!==p.ExpiresAt||!current())throw Error("binding");
  attempt=p as unknown as Attempt;
  if(!await renderer.receive(v.envelope)||!successful)throw Error("not inserted");
 }
 function message(event:MessageEvent){queue=queue.then(()=>receive(event.data)).catch(()=>dispose());}
 socket.addEventListener("message",message);socket.addEventListener("close",closed);socket.addEventListener("error",failed);o.signal.addEventListener("abort",dispose,{once:true});
 if(o.signal.aborted)dispose();
 return {dispose};
}
