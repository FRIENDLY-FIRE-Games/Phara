// Explicit prospective version-2 receiver. Same socket, one pending
// challenge; ACK only after the actual app accepted the delivered ring.
// No persistence or background events. Never claim physical sound.
const uuid=(v:unknown):v is string=>typeof v==="string"&&/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(v)&&v!=="00000000-0000-0000-0000-000000000000";
const obj=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==="object"&&!Array.isArray(v);
const exact=(v:Record<string,unknown>,keys:string[])=>Object.keys(v).length===keys.length&&keys.every(k=>Object.hasOwn(v,k));
export const validRingReceiverHandle=(h:unknown):h is string=>typeof h==="string"&&/^[A-Za-z0-9_-]{43}$/.test(h);
export function createRingReceiverV2(handle:string,now:()=>number,currentHandle:()=>string|undefined,send:(frame:Record<string,unknown>)=>void,accept:(event:unknown,dispatch:string)=>boolean){
 let connection:string|undefined,lastChallenge:string|undefined,pending:{connection:string;challenge:string;expiresAt:number}|undefined,dead=false;
 function fail(){dead=true;pending=undefined;return false;}
 function receive(raw:unknown):boolean{
  if(dead||!validRingReceiverHandle(handle)||currentHandle()!==handle||!obj(raw))return fail();
  if(raw.type==="ring.receiver.challenge.v2"){
   if(!exact(raw,["type","connection","challenge","expiresAt"])||!uuid(raw.connection)||!uuid(raw.challenge)||raw.connection===raw.challenge||!Number.isSafeInteger(raw.expiresAt)||typeof raw.expiresAt!=="number"||raw.expiresAt<=now()||raw.expiresAt-now()>2000||connection!==undefined&&connection!==raw.connection||lastChallenge===raw.challenge)return fail();
   connection=raw.connection;lastChallenge=raw.challenge;pending={connection,challenge:raw.challenge,expiresAt:raw.expiresAt};
   try{send({type:"ring.receiver.echo.v2",connection,challenge:pending.challenge});return true;}catch{return fail();}
  }
  if(raw.type==="ring.receiver.delivery.v2"){
   const expected=pending;pending=undefined;
   if(!expected||expected.expiresAt<=now()||!exact(raw,["type","connection","challenge","dispatch","nonce","event"])||raw.connection!==expected.connection||raw.challenge!==expected.challenge||!uuid(raw.dispatch)||!uuid(raw.nonce)||!obj(raw.event)||raw.event.type!=="voice.ring"||raw.event.ringId!==raw.dispatch)return fail();
   try{
    if(!accept(raw.event,raw.dispatch))return true; // no ACK if UI declined
    if(dead||currentHandle()!==handle||expected.expiresAt<=now())return fail();
    send({type:"ring.receiver.ack.v2",connection:expected.connection,challenge:expected.challenge,dispatch:raw.dispatch,nonce:raw.nonce});return true;
   }catch{return fail();}
  }
  return fail();
 }
 return {receive,close:()=>{dead=true;pending=undefined;}};
}
