/** Dedicated prospective optional mention receiver, not chat replay or call.
 * No ordinary mount. Actual DOM insertion only, same-connection ACK only,
 * no read/unread mutation, no notification while hidden/stale.
 */
const obj=(x:unknown):x is Record<string,unknown>=>!!x&&typeof x==="object"&&!Array.isArray(x);
const exact=(x:Record<string,unknown>,keys:string[])=>Object.keys(x).length===keys.length&&keys.every(k=>Object.hasOwn(x,k));
const uuid=(x:unknown):x is string=>typeof x==="string"&&/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(x)&&x!=="00000000-0000-0000-0000-000000000000";
export function mountMentionReceiverReview(socket:WebSocket,host:HTMLElement,current:()=>boolean,admission?:{accountId:number;presenceHandle:string}){
 let pending:{connection:string;challenge:string;expiresAt:number}|undefined,notice:HTMLElement|undefined,done=false,accepted=false,ready=!admission,pinnedConnection:string|undefined,lastChallenge:string|undefined;
 const live=()=>!done&&current()&&host.isConnected&&!document.hidden&&socket.readyState===WebSocket.OPEN;
 function clear(){done=true;pending=undefined;notice?.remove();notice=undefined;socket.removeEventListener("open",opened);socket.removeEventListener("message",read);socket.removeEventListener("error",clear);socket.removeEventListener("close",closed);document.removeEventListener("visibilitychange",visibility);if(socket.readyState<=WebSocket.OPEN)socket.close();}
 function closed(){if(!accepted)clear();else{done=true;pending=undefined;socket.removeEventListener("message",read);}}
 function visibility(){if(document.hidden)clear();}
 function opened(){if(!admission)return;if(!live()||!Number.isSafeInteger(admission.accountId)||admission.accountId<=0||!/^[-_A-Za-z0-9]{43}$/.test(admission.presenceHandle)){clear();return;}socket.send(JSON.stringify({type:"mention.subscribe.v2",accountId:admission.accountId,presenceHandle:admission.presenceHandle}));}
 function read(event:MessageEvent){
  if(!live()||typeof event.data!=="string"||event.data.length>2048){clear();return;}
  try{
   const v:unknown=JSON.parse(event.data);if(!obj(v))throw Error("frame");
   if(v.type==="ring.receiver.challenge.v2"){
    if(pending||accepted||v.challenge===lastChallenge||pinnedConnection!==undefined&&v.connection!==pinnedConnection||!exact(v,["type","connection","challenge","expiresAt"])||!uuid(v.connection)||!uuid(v.challenge)||v.connection===v.challenge||typeof v.expiresAt!=="number"||!Number.isSafeInteger(v.expiresAt)||v.expiresAt<=Date.now()||v.expiresAt-Date.now()>2000)throw Error("challenge");
    pinnedConnection=v.connection;lastChallenge=v.challenge;pending={connection:v.connection,challenge:v.challenge,expiresAt:v.expiresAt};socket.send(JSON.stringify({type:"ring.receiver.echo.v2",connection:v.connection,challenge:v.challenge}));return;
   }
   if(v.type==="mention.receiver.ready.v2"){if(!admission||ready||!pending||!exact(v,["type","connection"])||v.connection!==pending.connection||Date.now()>=pending.expiresAt)throw Error("admission");pending=undefined;ready=true;return;}
   const ch=pending;pending=undefined;
   if(!ready||accepted||!ch||Date.now()>=ch.expiresAt||v.type!=="mention.receiver.delivery.v2"||!exact(v,["type","connection","challenge","dispatch","nonce","channel","message","reasons"])||v.connection!==ch.connection||v.challenge!==ch.challenge||!uuid(v.dispatch)||!uuid(v.nonce)||!uuid(v.channel)||!uuid(v.message)||typeof v.reasons!=="number"||!Number.isInteger(v.reasons)||v.reasons<1||v.reasons>7||(v.reasons&3)===0)throw Error("delivery");
   const el=document.createElement("div");el.dataset.mentionDispatch=v.dispatch;el.setAttribute("role","status");el.textContent="Новое упоминание в канале";
   host.append(el);notice=el;
   if(!live()||!el.isConnected||Date.now()>=ch.expiresAt)throw Error("stale");
   socket.send(JSON.stringify({type:"mention.receiver.ack.v2",connection:ch.connection,challenge:ch.challenge,dispatch:v.dispatch,nonce:v.nonce}));accepted=true;
  }catch{clear();}
 }
 socket.addEventListener("open",opened);socket.addEventListener("message",read);socket.addEventListener("error",clear);socket.addEventListener("close",closed);document.addEventListener("visibilitychange",visibility);
 return {dispose:clear};
}
