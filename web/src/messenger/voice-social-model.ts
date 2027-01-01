// Voice social events are private live signals, never durable messages or media.
export type VoiceSocialIdentity={serverScope:string;accountId:number};
export type VoiceSocialScope=VoiceSocialIdentity&{sessionId:string;clientId:string;channelId:string;participantId:string};
export type VoiceSocialParticipant={participantId:string;accountId:number;connected:boolean;muted?:boolean;deafened?:boolean};
export type VoiceSocialPreferences={version:number;ringEnabled:boolean;doNotDisturb:boolean;ignoredAccountIds:number[]};
export type VoiceReaction={type:"voice.reaction";channelId:string;participantId:string;accountId:number;emoji:string;sequence:number;expiresAt:number};
export type VoiceRing={type:"voice.ring";channelId:string;participantId:string;accountId:number;sequence:number;expiresAt:number;ringId:string;policyVersion:number};
export type VoiceSocialEvent=VoiceReaction|VoiceRing;
export const MAX_SEQUENCE=Number.MAX_SAFE_INTEGER;
export const uuid=(v:unknown):v is string=>typeof v==="string"&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(v);
export const opaque=(v:unknown):v is string=>typeof v==="string"&&/^[A-Za-z0-9_-]{1,80}$/.test(v);
export const integer=(n:unknown,min=1):n is number=>typeof n==="number"&&Number.isSafeInteger(n)&&n>=min;
export const identityKey=(s?:VoiceSocialIdentity)=>s&&uuid(s.serverScope)&&integer(s.accountId)?s.serverScope+":"+s.accountId:"";
export const scopeKey=(s?:VoiceSocialScope)=>s&&identityKey(s)&&opaque(s.sessionId)&&uuid(s.channelId)&&opaque(s.participantId)&&/^[a-f0-9]{32}$/.test(s.clientId)?identityKey(s)+":"+s.sessionId+":"+s.channelId+":"+s.participantId+":"+s.clientId:"";
const custom=/^:emoji:[A-Za-z0-9_-]{22}:$/;
const flags=/^\p{Regional_Indicator}{2}$/u,keycap=/^[#*0-9]\uFE0F?\u20E3$/u,pictographic=/^\p{Extended_Pictographic}(?:\uFE0F|\uFE0E)?\p{Emoji_Modifier}?(?:\u200D\p{Extended_Pictographic}(?:\uFE0F|\uFE0E)?\p{Emoji_Modifier}?)*$/u;
/** Accept existing custom tokens and a single Unicode emoji cluster, not text or URLs. Server still validates the current catalog. */
export function validVoiceEmoji(v:unknown):v is string{
  if(typeof v!=="string"||!v||v.length>128)return false;if(custom.test(v)||flags.test(v)||keycap.test(v)||pictographic.test(v))return true;
  // Unicode tag-sequence subdivision flags (black flag + tag letters + terminator).
  return /^\u{1f3f4}[\u{e0061}-\u{e007a}]{2,6}\u{e007f}$/u.test(v);
}
export function normalizePreferences(raw:unknown,own:number):VoiceSocialPreferences|undefined{
  const v=raw as Partial<VoiceSocialPreferences>|undefined;
  if(!v||!integer(v.version,0)||typeof v.ringEnabled!=="boolean"||typeof v.doNotDisturb!=="boolean"||!Array.isArray(v.ignoredAccountIds)||v.ignoredAccountIds.length>100||v.ignoredAccountIds.some(id=>!integer(id)||id===own)||new Set(v.ignoredAccountIds).size!==v.ignoredAccountIds.length)return;
  return {version:v.version,ringEnabled:v.ringEnabled,doNotDisturb:v.doNotDisturb,ignoredAccountIds:[...v.ignoredAccountIds]};
}
export function permitsRing(prefs:VoiceSocialPreferences|undefined,accountId:number){return !!prefs?.ringEnabled&&!prefs.doNotDisturb&&!prefs.ignoredAccountIds.includes(accountId);}
export function readySequence(raw:unknown,scope:VoiceSocialScope):number|undefined{
  const v=raw as {type?:unknown;channelId?:unknown;nextReactionSequence?:unknown}|undefined;
  if(v?.type==="ready"&&v.channelId===scope.channelId&&integer(v.nextReactionSequence)&&v.nextReactionSequence<MAX_SEQUENCE)return v.nextReactionSequence;
}
export function decodeEvent(raw:unknown,scope:VoiceSocialScope,participants:ReadonlyMap<string,VoiceSocialParticipant>,now:number):VoiceSocialEvent|undefined{
  const v=raw as Record<string,unknown>|undefined;if(!v||v.channelId!==scope.channelId||!opaque(v.participantId)||!integer(v.accountId)||!integer(v.sequence)||typeof v.expiresAt!=="string"||v.expiresAt.length>40)return;
  const actual=v.participantId===scope.participantId?{participantId:scope.participantId,accountId:scope.accountId,connected:true}:participants.get(v.participantId);
  if(!actual?.connected||actual.accountId!==v.accountId)return;
  const expiry=Date.parse(v.expiresAt);if(!Number.isFinite(expiry)||expiry<=now)return;
  // Server's absolute expiry is authoritative; cap remaining display time if local clock lags.
  const base={channelId:scope.channelId,participantId:v.participantId,accountId:v.accountId,sequence:v.sequence};
  if(v.type==="voice.reaction"&&validVoiceEmoji(v.emoji))return {...base,type:v.type,emoji:v.emoji,expiresAt:Math.min(expiry,now+1000)};
  if(v.type==="voice.ring"&&v.accountId!==scope.accountId&&uuid(v.ringId)&&integer(v.policyVersion,0))return {...base,type:v.type,ringId:v.ringId,policyVersion:v.policyVersion,expiresAt:Math.min(expiry,now+5000)};
}
export type TimerPort={now:()=>number;set:(fn:()=>void,delay:number)=>unknown;clear:(id:unknown)=>void};
/** One current overlay per participant. No replay or persisted state. Separate room/private sequences. */
export class VoiceSocialProjection{
  private lastReaction=0;private lastRing=0;private ringIDs=new Set<string>();private active=new Map<string,{event:VoiceReaction;timer:unknown}>();
  constructor(private readonly clock:TimerPort,private readonly changed:(participantId:string,event?:VoiceReaction)=>void,private readonly onRing:(event:VoiceRing)=>boolean|void){}
  get(participantId:string){const v=this.active.get(participantId)?.event;return v&&v.expiresAt>this.clock.now()?v:undefined;}
  resetStream(){this.lastReaction=this.lastRing=0;this.clearReactions();}
  resetScope(){this.resetStream();this.ringIDs.clear();}
  accept(event:VoiceSocialEvent,requireUIAck=false){
    const now=this.clock.now();if(event.expiresAt<=now)return false;
    if(event.type==="voice.ring"){
      if(event.sequence<=this.lastRing||this.ringIDs.has(event.ringId))return false;this.lastRing=event.sequence;this.ringIDs.add(event.ringId);while(this.ringIDs.size>100)this.ringIDs.delete(this.ringIDs.values().next().value!);const accepted=this.onRing(event);return requireUIAck?accepted===true:true;
    }
    if(event.sequence<=this.lastReaction)return false;this.lastReaction=event.sequence;
    const before=this.active.get(event.participantId);if(before)this.clock.clear(before.timer);
    const timer=this.clock.set(()=>{if(this.active.get(event.participantId)?.event!==event)return;this.active.delete(event.participantId);this.changed(event.participantId);},Math.max(0,event.expiresAt-now));
    this.active.set(event.participantId,{event,timer});this.changed(event.participantId,event);return true;
  }
  prune(participants:ReadonlyMap<string,VoiceSocialParticipant>,own?:VoiceSocialScope){
    for(const [id,value] of this.active){const p=id===own?.participantId?own:participants.get(id);if(!p||p.accountId!==value.event.accountId||id!==own?.participantId&&!(p as VoiceSocialParticipant).connected){this.clock.clear(value.timer);this.active.delete(id);this.changed(id);}}
  }
  private clearReactions(){const old=[...this.active];this.active.clear();for(const [id,value] of old){this.clock.clear(value.timer);this.changed(id);}}
}
