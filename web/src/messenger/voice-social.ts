import {MessengerError} from "./api.js";
import type {VoiceAPI} from "./voice-client.js";
import {ReviewQuietReceiverStopFence} from "./quiet-receiver-review.js";
import {VoiceSocialProjection,identityKey,scopeKey,normalizePreferences,readySequence,decodeEvent,validVoiceEmoji,permitsRing,MAX_SEQUENCE,type VoiceSocialIdentity,type VoiceSocialScope,type VoiceSocialParticipant,type VoiceSocialPreferences,type VoiceReaction,type VoiceRing,type TimerPort} from "./voice-social-model.js";
type Socket=Pick<WebSocket,"readyState"|"onopen"|"onmessage"|"onclose"|"onerror"|"send"|"close">;
export type VoiceSocialOptions={
 api:VoiceAPI;origin:string;participants:()=>ReadonlyMap<string,VoiceSocialParticipant>;
 onReaction:(participantId:string,event?:VoiceReaction)=>void;onRing:(event:VoiceRing)=>void;
 onReady?:(ready:boolean)=>void;onPreferences?:(value?:VoiceSocialPreferences)=>void;onAuthLost:()=>void;note:(message:string)=>void;
 clock?:TimerPort;socket?: (url:string)=>Socket;randomID?:()=>string;online?:()=>boolean;
 /** Explicit isolated v2 negotiation only; ordinary UI never supplies this. */
 reviewQuiet?:{stop:(scope:string)=>boolean};
};
const defaultClock:TimerPort={now:()=>Date.now(),set:(fn,delay)=>window.setTimeout(fn,delay),clear:id=>window.clearTimeout(id as number)};
function socketURL(origin:string){const url=new URL("/api/messenger/v1/voice/events",origin);if(url.protocol==="https:")url.protocol="wss:";else if(url.protocol==="http:"&&["localhost","127.0.0.1"].includes(url.hostname))url.protocol="ws:";else throw Error("voice-social-insecure");return url.toString();}
function sameIdentity(a?:VoiceSocialIdentity,b?:VoiceSocialIdentity){return !!identityKey(a)&&identityKey(a)===identityKey(b);}
export class VoiceSocialClient{
 private quietFence?:ReviewQuietReceiverStopFence;
 private identity?:VoiceSocialIdentity;private scope?:VoiceSocialScope;private ws?:Socket;private generation=0;private ownerGeneration=0;private onlineReady=false;private blocked=false;private retries=0;private reconnectTimer?:unknown;private handshakeTimer?:unknown;private requestAbort=new AbortController();private preferenceAbort?:AbortController;private preferenceRefreshPending=false;private nextClientSequence=1;private latestClientSequence=0;private prefs?:VoiceSocialPreferences;
 private readonly clock:TimerPort;private readonly createSocket:(url:string)=>Socket;private readonly randomID:()=>string;private readonly isOnline:()=>boolean;private readonly projection:VoiceSocialProjection;private readonly ringsPending=new Set<string>();
 constructor(private readonly options:VoiceSocialOptions){
  this.clock=options.clock??defaultClock;this.createSocket=options.socket??(url=>new WebSocket(url));this.randomID=options.randomID??(()=>crypto.randomUUID());this.isOnline=options.online??(()=>navigator.onLine);
  this.projection=new VoiceSocialProjection(this.clock,options.onReaction,event=>{if(permitsRing(this.prefs,event.accountId))options.onRing(event);});
 }
 get ready(){return this.onlineReady;}
 currentScope(){return this.scope?{...this.scope}:undefined;}
 preferences(){return this.prefs?{...this.prefs,ignoredAccountIds:[...this.prefs.ignoredAccountIds]}:undefined;}
 reactionFor(participantId:string){return this.projection.get(participantId);}
 private setReady(value:boolean){if(value===this.onlineReady)return;this.onlineReady=value;this.options.onReady?.(value);}
 private clearTimer(kind:"handshakeTimer"|"reconnectTimer"){const value=this[kind];if(value!==undefined)this.clock.clear(value);this[kind]=undefined;}
 private closeSocket(){this.clearTimer("handshakeTimer");if(this.quietFence&&this.options.reviewQuiet)this.quietFence.close(scopeKey(this.scope)??"",this.options.reviewQuiet.stop);this.quietFence=undefined;const ws=this.ws;this.ws=undefined;if(ws){ws.onopen=ws.onmessage=ws.onclose=ws.onerror=null;try{ws.close(1000,"scope");}catch{}}this.setReady(false);this.projection.resetStream();}
 private clearScope(){this.generation++;this.clearTimer("reconnectTimer");this.requestAbort.abort();this.requestAbort=new AbortController();this.closeSocket();this.projection.resetScope();this.ringsPending.clear();this.scope=undefined;this.nextClientSequence=1;this.latestClientSequence=0;this.blocked=false;this.retries=0;}
 setIdentity(value?:VoiceSocialIdentity){
  const next=identityKey(value);if(next===identityKey(this.identity))return;this.ownerGeneration++;this.preferenceAbort?.abort();this.preferenceAbort=undefined;this.preferenceRefreshPending=false;this.clearScope();this.identity=next&&value?{...value}:undefined;this.prefs=undefined;this.options.onPreferences?.();if(this.identity)void this.loadPreferences();
 }
 setScope(value?:VoiceSocialScope){
  const accepted=value&&scopeKey(value)&&sameIdentity(value,this.identity)?value:undefined;if(scopeKey(accepted)===scopeKey(this.scope)){this.syncParticipants();return;}
  this.clearScope();if(accepted){this.scope={...accepted};this.connect();}
 }
 syncParticipants(){this.projection.prune(this.options.participants(),this.scope);}
 private live(g:number){return g===this.generation&&!!this.scope&&sameIdentity(this.scope,this.identity);}
 private connect(){
  const scope=this.scope;if(!scope||this.blocked||this.ws||!this.isOnline())return;this.clearTimer("reconnectTimer");const g=this.generation;let ws:Socket;
  try{ws=this.createSocket(socketURL(this.options.origin));this.ws=ws;}catch{this.scheduleReconnect();return;}
  this.handshakeTimer=this.clock.set(()=>{if(this.ws===ws&&!this.onlineReady){try{ws.close(4000,"timeout");}catch{this.closeSocket();this.scheduleReconnect();}}},8000);
  ws.onopen=()=>{if(!this.live(g)||this.ws!==ws)return;try{ws.send(JSON.stringify({type:"subscribe",version:this.options.reviewQuiet?2:1,sessionId:scope.sessionId,clientId:scope.clientId,accountId:scope.accountId}));}catch{this.closeSocket();this.scheduleReconnect();}};
  ws.onmessage=event=>{
   if(!this.live(g)||this.ws!==ws)return;let frame:unknown;try{if(typeof event.data!=="string"||event.data.length>8192)throw Error();frame=JSON.parse(event.data);}catch{try{ws.close(4000,"invalid");}catch{this.closeSocket();this.scheduleReconnect();}return;}
   const review=this.options.reviewQuiet,wire=frame as Record<string,unknown>|null,scopeID=scopeKey(scope)??"";
   const invalidate=()=>{try{ws.close(4000,"invalid");}catch{this.closeSocket();this.scheduleReconnect();}};
   // Explicit v2 only, no silent fallback. Exact canonical server control/ring
   // JSON also rejects duplicate properties erased by JSON.parse.
   const canonical=()=>typeof event.data==="string"&&event.data.trim()===JSON.stringify(frame);
   if(!this.onlineReady){
    const next=readySequence(frame,scope);if(next===undefined){invalidate();return;}
    if(review){if(!wire||!canonical()||Object.keys(wire).sort().join(",")!=="channelId,globalGeneration,nextReactionSequence,ownGeneration,quietProtocol,type"||wire.quietProtocol!=="quiet-v2"||typeof wire.globalGeneration!=="number"||!Number.isSafeInteger(wire.globalGeneration)||wire.globalGeneration<1||typeof wire.ownGeneration!=="number"||!Number.isSafeInteger(wire.ownGeneration)||wire.ownGeneration<0){invalidate();return;}
     this.quietFence=new ReviewQuietReceiverStopFence(scopeID,{global:wire.globalGeneration,own:wire.ownGeneration});
    }else if(wire&&(wire.quietProtocol!==undefined||wire.globalGeneration!==undefined||wire.ownGeneration!==undefined)){invalidate();return;}
    this.clearTimer("handshakeTimer");this.projection.resetStream();this.nextClientSequence=Math.max(this.nextClientSequence,next);this.retries=0;this.setReady(true);if(!this.preferenceAbort)void this.loadPreferences();return;
   }
   if(wire?.type==="fence"){
    if(!review||!this.quietFence){invalidate();return;}
    if(!canonical()){this.quietFence.close(scopeID,review.stop);invalidate();return;}
    if(!this.quietFence.accept(scopeID,frame,review.stop,ack=>{if(!this.live(g)||this.ws!==ws||ws.readyState!==1)throw Error("closed");ws.send(JSON.stringify(ack));})){invalidate();return;}
    // The old instance is sealed before ACK and remains sealed until a fresh
    // authenticated ready handshake; reactions may still be received normally.
    return;
   }
   const decoded=decodeEvent(frame,scope,this.options.participants(),this.clock.now());
   if(decoded?.type==="voice.ring"){
    if(review){if(!wire||!canonical()||typeof wire.quietGlobalGeneration!=="number"||typeof wire.quietOwnGeneration!=="number"||!this.quietFence?.permitsOptionalRing(scopeID,{global:wire.quietGlobalGeneration,own:wire.quietOwnGeneration}))return;}
    else if(wire&&(wire.quietGlobalGeneration!==undefined||wire.quietOwnGeneration!==undefined))return;
   }
   if(decoded)this.projection.accept(decoded);
  };
  ws.onerror=()=>{if(this.ws===ws)try{ws.close();}catch{this.closeSocket();this.scheduleReconnect();}};
  ws.onclose=event=>{if(!this.live(g)||this.ws!==ws)return;this.closeSocket();if(event.code===4003){this.blocked=true;this.options.onAuthLost();return;}if(event.code===4004||event.code===1008){this.blocked=true;return;}this.scheduleReconnect(event.code===4001?100:undefined);};
 }
 private scheduleReconnect(delay?:number){if(this.reconnectTimer!==undefined||this.blocked||!this.scope||!this.isOnline())return;const g=this.generation;this.reconnectTimer=this.clock.set(()=>{this.reconnectTimer=undefined;if(this.live(g))this.connect();},delay??Math.min(15000,600*2**Math.min(this.retries++,5)));}
 networkOffline(){this.clearTimer("reconnectTimer");this.closeSocket();}
 networkOnline(){if(this.scope&&!this.blocked)this.connect();}
 refreshPreferences(){if(!this.identity)return;if(this.preferenceAbort){this.preferenceRefreshPending=true;return;}void this.loadPreferences();}
 private finishPreferences(abort:AbortController){if(this.preferenceAbort!==abort)return;this.preferenceAbort=undefined;if(this.preferenceRefreshPending){this.preferenceRefreshPending=false;this.refreshPreferences();}}
 async loadPreferences():Promise<VoiceSocialPreferences|undefined>{
  const identity=this.identity;if(!identity)return;const g=this.ownerGeneration;this.preferenceAbort?.abort();const abort=new AbortController();this.preferenceAbort=abort;
  try{const raw=await this.options.api.requestJSON<unknown>("/voice/preferences","GET",undefined,abort.signal);if(abort.signal.aborted||g!==this.ownerGeneration)return;const prefs=normalizePreferences(raw,identity.accountId);if(!prefs)throw Error("voice-preferences");this.prefs=prefs;this.options.onPreferences?.(this.preferences());return this.preferences();}
  catch(e){if(!abort.signal.aborted&&g===this.ownerGeneration){this.prefs=undefined;this.options.onPreferences?.();if(e instanceof MessengerError&&e.status===401)this.options.onAuthLost();}return undefined;}
  finally{this.finishPreferences(abort);}
 }
 async savePreferences(input:VoiceSocialPreferences):Promise<boolean>{
  const identity=this.identity;if(!identity||!this.prefs||input.version!==this.prefs.version)return false;const prefs=normalizePreferences(input,identity.accountId);if(!prefs)return false;const g=this.ownerGeneration;this.preferenceAbort?.abort();const abort=new AbortController();this.preferenceAbort=abort;
  try{const raw=await this.options.api.requestJSON<unknown>("/voice/preferences","PUT",prefs,abort.signal);if(abort.signal.aborted||g!==this.ownerGeneration)return false;const saved=normalizePreferences(raw,identity.accountId);if(!saved)throw Error("voice-preferences");this.prefs=saved;this.options.onPreferences?.(this.preferences());return true;}
  catch(e){if(abort.signal.aborted||g!==this.ownerGeneration)return false;if(e instanceof MessengerError&&e.status===401){this.options.onAuthLost();return false;}if(e instanceof MessengerError&&e.status===409){await this.loadPreferences();this.options.note("Настройки изменились. Проверьте обновлённые значения.");}else this.options.note("Не удалось сохранить настройки вызовов.");return false;}
  finally{this.finishPreferences(abort);}
 }
 private reportError(error:unknown){if(error instanceof MessengerError&&error.status===401){this.options.onAuthLost();return;}if(error instanceof MessengerError&&error.status===429)this.options.note("Слишком много сигналов. Повторите позже.");else if(error instanceof MessengerError&&[403,404].includes(error.status))this.options.note("Участник или голосовой сеанс недоступен.");else this.options.note("Не удалось отправить сигнал.");}
 async ring(accountId:number,participantId:string){
  const s=this.scope,p=this.options.participants().get(participantId);if(!s||!this.onlineReady||!p?.connected||p.accountId!==accountId||accountId===s.accountId||this.ringsPending.has(participantId))return false;
  const g=this.generation,signal=this.requestAbort.signal,body={clientId:s.clientId,requestId:this.randomID(),participantId};this.ringsPending.add(participantId);
  try{const result=await this.options.api.requestJSON<{accepted:boolean}>(`/voice/${s.sessionId}/ring/${accountId}`,"POST",body,signal);if(!this.live(g)||signal.aborted)return false;if(result?.accepted!==true)throw Error("voice-ring");this.options.note("Запрос вызова принят.");return true;}
  catch(e){if(this.live(g)&&!signal.aborted)this.reportError(e);return false;}
  finally{if(this.live(g))this.ringsPending.delete(participantId);}
 }
 async react(emoji:string){
  const s=this.scope;if(!s||!this.onlineReady||!validVoiceEmoji(emoji)||this.nextClientSequence>=MAX_SEQUENCE)return false;
  const g=this.generation,signal=this.requestAbort.signal,clientSequence=this.nextClientSequence++,body={clientId:s.clientId,requestId:this.randomID(),clientSequence,emoji},began=this.clock.now();this.latestClientSequence=clientSequence;
  const send=()=>this.options.api.requestJSON<void>(`/voice/${s.sessionId}/reaction`,"POST",body,signal);
  try{await send();return this.live(g)&&!signal.aborted;}
  catch(e){
   if(!this.live(g)||signal.aborted)return false;
   // At most one quick retry of the SAME ID/sequence, never resurrect an expired or superseded emoji.
   if(this.onlineReady&&this.latestClientSequence===clientSequence&&this.clock.now()-began<500&&(!(e instanceof MessengerError)||e.status>=500)){try{await send();return this.live(g)&&!signal.aborted;}catch(retry){e=retry;}}
   if(this.live(g)&&!signal.aborted)this.reportError(e);return false;
  }
 }
 dispose(){this.setIdentity(undefined);}
}
