// REVIEW ONLY: no normal VoiceSocialClient import, route negotiation, or
// activity playback. Explicit future versioned same-origin socket owns one
// instance and passes the actual UI stop callback before sending a fence ACK.
export type QuietFenceAck={type:"fence.ack";eventId:string;nonce:string};
export type QuietGeneration={global:number;own:number};
type QuietFenceFrame={type:"fence";eventId:string;nonce:string;kind:"global"|"recipient";generation:number};
const uuid=(v:unknown):v is string=>typeof v==="string"&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(v)&&v!=="00000000-0000-0000-0000-000000000000";
const gen=(n:unknown,min:number):n is number=>typeof n==="number"&&Number.isSafeInteger(n)&&n>=min;
function frame(raw:unknown):QuietFenceFrame|undefined{
 if(!raw||typeof raw!=="object"||Array.isArray(raw))return;
 const v=raw as Record<string,unknown>,keys=Object.keys(v).sort().join(",");
 if(keys!=="eventId,generation,kind,nonce,type"||v.type!=="fence"||!uuid(v.eventId)||!uuid(v.nonce)||(v.kind!=="global"&&v.kind!=="recipient")||!gen(v.generation,1))return;
 return {type:"fence",eventId:v.eventId,nonce:v.nonce,kind:v.kind,generation:v.generation};
}
export class ReviewQuietReceiverStopFence{
 private blocked=false;
 private readonly scope:string;
 private readonly baseline:QuietGeneration;
 constructor(scope:string,baseline:QuietGeneration){this.scope=scope;this.baseline={...baseline};if(!scope||!gen(baseline.global,1)||!gen(baseline.own,0))this.blocked=true;}
 permitsOptionalRing(scope:string,generation:QuietGeneration):boolean{return !this.blocked&&scope===this.scope&&generation.global===this.baseline.global&&generation.own===this.baseline.own;}
 // The old instance is permanently sealed before touching audio. A new
 // authenticated current-generation socket must construct its own instance.
 // ACK only after the actual synchronous local UI/tone stop returned success.
 // Neither this protocol nor the callback attests physical device silence.
 accept(scope:string,raw:unknown,stop:(scope:string)=>boolean,send:(ack:QuietFenceAck)=>void):boolean{
  if(this.blocked||scope!==this.scope)return false;
  this.blocked=true;
  const parsed=frame(raw);
  try{if(!stop(scope))return false;}catch{return false;}
  if(!parsed||parsed.generation!==(parsed.kind==="global"?this.baseline.global:this.baseline.own)+1)return false;
  try{send({type:"fence.ack",eventId:parsed.eventId,nonce:parsed.nonce});return true;}catch{return false;}
 }
 close(scope:string,stop:(scope:string)=>boolean):void{if(scope!==this.scope)return;this.blocked=true;try{stop(scope);}catch{/* closed means deny, never ACK */}}
}
