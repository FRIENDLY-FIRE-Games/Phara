/** Stage G voice audio only. This module has no side effects on import; the
 * messenger shell must explicitly create/dispose it for its current account
 * and server. No automatic camera/microphone permission or device capture. */
import type { Room as LKRoom, RemoteTrack, RemoteTrackPublication } from "livekit-client";
export type VoicePhase="idle"|"connecting"|"connected"|"error";
export type VoiceSession={id:string;channelId:string;accountId:number;participantId:string;muted:boolean;deafened:boolean;connected:boolean};
export type VoicePresence=Omit<VoiceSession,"id">;
export type VoiceJoin={session:VoiceSession;token:string;tokenExpiresAt:string;signalUrl:string};
export type VoiceState={phase:VoicePhase;channelId?:string;session?:VoiceSession;muted:boolean;deafened:boolean;error?:string;participants:VoicePresence[]};
export interface VoiceAPI { requestJSON<T>(route:string,method?:string,body?:unknown,signal?:AbortSignal):Promise<T> }
export interface VoiceTransport {
 connect(url:string,token:string):Promise<void>;
 disconnect():Promise<void>;
 microphone(enabled:boolean,deviceId?:string):Promise<void>;
 deafen(value:boolean):void;
 enableAudio():Promise<void>;
 switchDevice(kind:"audioinput"|"audiooutput",id:string):Promise<boolean>;
}
export type VoiceTransportFactory=(onDisconnect:()=>void)=>Promise<VoiceTransport>;
const safeID=(id:string)=>{if(!/^[a-zA-Z0-9_-]{1,80}$/.test(id))throw new Error("voice-id");return id;};
function sameOriginSignal(raw:string,origin:string){const url=new URL(raw);const base=new URL(origin);const protocol=base.protocol==="https:"?"wss:":"ws:";if(url.protocol!==protocol||url.host!==base.host||url.username||url.password||url.search||url.hash||url.pathname!=="/api/messenger/v1/voice/signal")throw new Error("voice-origin");if(protocol==="ws:"&&base.hostname!=="localhost"&&base.hostname!=="127.0.0.1")throw new Error("voice-insecure");return url.toString();}

/** LiveKit pinned open-source adapter. Creating Room alone never captures a
 * device. Only explicit microphone(true) calls enable a local audio track. */
export async function makeLiveKitVoiceTransport(audioHost:HTMLElement,onDisconnect:()=>void):Promise<VoiceTransport>{
 const {Room,RoomEvent,Track,setLogLevel,LogLevel}=await import("livekit-client");setLogLevel(LogLevel.silent);
 const room:LKRoom=new Room({audioCaptureDefaults:{echoCancellation:true,noiseSuppression:true,autoGainControl:true},publishDefaults:{dtx:true},reconnectPolicy:{nextRetryDelayInMs:()=>null}});
 const audio=new Map<RemoteTrack,HTMLMediaElement>();let deafened=false,closing=false;
 const attach=(track:RemoteTrack,publication:RemoteTrackPublication)=>{if(closing||track.kind!==Track.Kind.Audio||publication.source!==Track.Source.Microphone||audio.has(track))return;const el=track.attach();el.autoplay=true;el.muted=deafened;audio.set(track,el);audioHost.append(el);};
 const detach=(track:RemoteTrack)=>{const el=audio.get(track);if(el){track.detach(el);el.remove();audio.delete(track);}};
 room.on(RoomEvent.TrackSubscribed,attach);room.on(RoomEvent.TrackUnsubscribed,detach);room.on(RoomEvent.Disconnected,()=>{if(!closing)onDisconnect();});
 async function stopMic(){const pub=room.localParticipant.getTrackPublication(Track.Source.Microphone);if(pub?.track){const track=pub.track;track.stop();await room.localParticipant.unpublishTrack(track,true);}}
 return {
  connect:async(url,token)=>{await room.connect(url,token,{autoSubscribe:true});},
  disconnect:async()=>{if(closing)return;closing=true;try{await stopMic();}catch{}try{await room.disconnect(true);}finally{for(const t of [...audio.keys()])detach(t);await room.dispose();}},
  microphone:async(enabled,deviceId)=>{if(!enabled){await stopMic();return;}if(closing)throw new Error("voice-closed");const pub=await room.localParticipant.setMicrophoneEnabled(true,deviceId?{deviceId}:undefined);if(closing){if(pub?.track)pub.track.stop();await stopMic();throw new Error("voice-closed");}if(!pub?.track||pub.isMuted)throw new Error("voice-mic-unavailable");},
  deafen:value=>{deafened=value;for(const el of audio.values())el.muted=value;},
  enableAudio:()=>room.startAudio(),
  switchDevice:async(kind,id)=>{if(closing)return false;if(kind==="audiooutput"&&!("setSinkId" in HTMLMediaElement.prototype))return false;return room.switchActiveDevice(kind,id);}
 };
}

export class VoiceClient{
 private readonly clientId=Array.from(crypto.getRandomValues(new Uint8Array(16)),b=>b.toString(16).padStart(2,"0")).join("");
 private state:VoiceState={phase:"idle",muted:true,deafened:false,participants:[]};
 private transport?:VoiceTransport;private generation=0;private heartbeat?:ReturnType<typeof setInterval>;private busy=false;private micBusy=false;private deviceId?:string;
 private readonly listeners=new Set<(state:VoiceState)=>void>();
 constructor(private readonly api:VoiceAPI,private readonly factory:VoiceTransportFactory,private readonly origin:string,private readonly heartbeatMs=15_000){}
 snapshot():VoiceState{return {...this.state,session:this.state.session?{...this.state.session}:undefined,participants:this.state.participants.map(p=>({...p}))};}
 subscribe(fn:(state:VoiceState)=>void){this.listeners.add(fn);fn(this.snapshot());return()=>this.listeners.delete(fn);}
 private set(change:Partial<VoiceState>){this.state={...this.state,...change};for(const fn of this.listeners)fn(this.snapshot());}
 async availability(){try{return (await this.api.requestJSON<{enabled:boolean}>("/voice/status")).enabled===true;}catch{return false;}}
 async join(channelId:string){
  safeID(channelId);if(this.state.phase==="connecting"||this.state.phase==="connected"){if(this.state.channelId===channelId)return;throw new Error("voice-explicit-leave");}
  const generation=++this.generation;this.set({phase:"connecting",channelId,session:undefined,muted:true,deafened:false,error:undefined,participants:[]});let joined:VoiceJoin|undefined,transport:VoiceTransport|undefined;
  try{
   joined=await this.api.requestJSON<VoiceJoin>(`/channels/${channelId}/voice/join`,"POST",{clientId:this.clientId});const id=safeID(joined.session.id);if(joined.session.channelId!==channelId||!joined.session.muted||typeof joined.token!=="string"||!joined.token||!joined.signalUrl||generation!==this.generation)throw new Error("voice-obsolete");
   const signal=new URL(sameOriginSignal(joined.signalUrl,this.origin));signal.searchParams.set("phara_client_id",this.clientId);const url=signal.toString();transport=await this.factory(()=>{if(generation===this.generation)void this.fail("voice-disconnected");});if(generation!==this.generation)throw new Error("voice-obsolete");this.transport=transport;this.set({session:joined.session});
   // Only the explicit join action initiates signalling; no microphone enable.
   await transport.connect(url,joined.token);if(generation!==this.generation)throw new Error("voice-obsolete");
   this.set({phase:"connected",muted:true,deafened:false});this.heartbeat=setInterval(()=>void this.tick(generation,id),this.heartbeatMs);void this.tick(generation,id);
  }catch{if(generation===this.generation){const orphan=joined?.session.id&&!this.state.session?joined.session.id:undefined;await this.fail("voice-connection-failed");if(orphan)await this.sendLeave(orphan);}else{if(transport)try{await transport.disconnect();}catch{}if(joined?.session.id)await this.sendLeave(joined.session.id);} }
 }
 private async tick(generation:number,id:string){if(this.busy||generation!==this.generation||this.state.phase!=="connected")return;this.busy=true;try{await this.api.requestJSON<VoiceSession>(`/voice/${safeID(id)}/state`,"PUT",{clientId:this.clientId,muted:this.state.muted,deafened:this.state.deafened});if(generation!==this.generation)return;const channel=this.state.channelId!;try{const result=await this.api.requestJSON<{participants:VoicePresence[]}>(`/channels/${safeID(channel)}/voice/presence`);if(generation===this.generation)this.set({participants:result.participants});}catch{if(generation===this.generation)this.set({participants:[]});}}catch{if(generation===this.generation)void this.fail("voice-session-unavailable");}finally{this.busy=false;}}
 async setMuted(muted:boolean){const transport=this.transport;if(!transport||this.state.phase!=="connected"||this.micBusy)return;if(!muted&&this.state.deafened)return;const generation=this.generation;this.micBusy=true;try{await transport.microphone(!muted,this.deviceId);if(generation!==this.generation){await transport.microphone(false);return;}this.set({muted,error:undefined});if(this.state.session)void this.tick(generation,this.state.session.id);}catch{if(generation===this.generation){try{await transport.microphone(false);if(generation===this.generation)this.set({muted:true,error:"voice-microphone-unavailable"});}catch{if(generation===this.generation)await this.fail("voice-microphone-unavailable");}}}finally{this.micBusy=false;}}
 async setDeafened(deafened:boolean){const transport=this.transport;if(!transport||this.state.phase!=="connected"||this.micBusy)return;if(deafened){await this.setMuted(true);if(this.transport!==transport)return;}transport.deafen(deafened);this.set({deafened,muted:deafened?true:this.state.muted});if(this.state.session)void this.tick(this.generation,this.state.session.id);}
 async enableAudio(){const transport=this.transport;if(!transport||this.state.phase!=="connected")return;try{await transport.enableAudio();this.set({error:undefined});}catch{this.set({error:"voice-audio-unavailable"});}}
 /** Explicit device menu action. enumerateDevices doesn't request media. */
 async devices(){if(!navigator.mediaDevices?.enumerateDevices)return [];return (await navigator.mediaDevices.enumerateDevices()).filter(d=>d.kind==="audioinput"||d.kind==="audiooutput");}
 async selectDevice(kind:"audioinput"|"audiooutput",id:string){if(!id||id.length>512)return false;const transport=this.transport;if(!transport||this.state.phase!=="connected")return false;if(kind==="audioinput"&&this.state.muted){this.deviceId=id;return true;}try{const ok=await transport.switchDevice(kind,id);if(ok&&kind==="audioinput")this.deviceId=id;if(!ok)this.set({error:"voice-device-unavailable"});return ok;}catch{this.set({error:"voice-device-unavailable"});return false;}}
 private async sendLeave(id:string){try{await this.api.requestJSON<void>(`/voice/${safeID(id)}/leave`,"POST",{clientId:this.clientId});}catch{/* Server expiry/revoke reconciler remains authoritative; no local media. */}}
 private async stop(phase:VoicePhase,error?:string){++this.generation;clearInterval(this.heartbeat);this.heartbeat=undefined;const transport=this.transport,id=this.state.session?.id;this.transport=undefined;this.set({phase,error,channelId:undefined,session:undefined,muted:true,deafened:false,participants:[]});if(transport)try{await transport.disconnect();}catch{}if(id)await this.sendLeave(id);}
 private fail(error:string){return this.stop("error",error);}
 leave(){return this.stop("idle");}
 /** Call on logout/account/server change, page unload and shell disposal. */
 dispose(){return this.leave();}
}
