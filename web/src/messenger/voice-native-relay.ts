/** Secure candidate for packaged Electron's separately trusted screen picker.
 * Remote guest receives only an actual selected video MediaStreamTrack over a
 * local-only browser peer. No desktop source IDs, screenshots or native token.
 * Normal release flag disabled until packaged multi-monitor acceptance. */
export type NativeVoiceProof={sessionId:string;clientId:string;channelId:string;accountId:number};
export type RelayMessage={type:"offer"|"answer";sdp:string}|{type:"ice";candidate:RTCIceCandidateInit|null};
export interface NativeMediaBridge{
 mediaAvailable:boolean;screenAvailable:boolean;microphoneAvailable?:boolean;
 arm:(kind:"microphone"|"camera",proof:NativeVoiceProof)=>Promise<boolean>;
 startScreen:(proof:NativeVoiceProof)=>Promise<string>;
 sendScreenSignal:(id:string,message:RelayMessage)=>Promise<boolean>;
 stopScreen:(id:string)=>Promise<boolean>;
 onScreenSignal:(fn:(id:string,message:RelayMessage)=>void)=>void;
 onScreenEnded:(fn:(id:string,reason:string)=>void)=>void;
 onRevoked?:(fn:()=>void)=>void;
}
export function nativeMediaBridge(){return (window as Window&{pharaMedia?:NativeMediaBridge}).pharaMedia;}
export interface NativeVideoRelay {track:MediaStreamTrack;stop:()=>void}
const candidateMessage=(candidate:RTCIceCandidate|null):RelayMessage|undefined=>{if(!candidate)return {type:"ice",candidate:null};if(!/^candidate:\S+ 1 (udp|tcp) \d+ ((?:\d+\.){3}\d+) \d+ typ host(?:\s|$)/i.test(candidate.candidate))return undefined;return {type:"ice",candidate:candidate.toJSON()};};
const description=(sdp:string)=>sdp.split(/\r?\n/).filter(line=>!line.startsWith("a=candidate:")&&line!=="a=end-of-candidates").join("\r\n");
/** The native main broker additionally checks exact local interface candidates
 * and a single sendonly/recvonly video SDP. mDNS/external addresses fail
 * closed; never weaken browser privacy to make a local relay connect. */
export function startNativeVideoRelay(bridge:NativeMediaBridge,proof:NativeVoiceProof,signal:AbortSignal,onEnded:()=>void,makePeer=()=>new RTCPeerConnection({iceServers:[],bundlePolicy:"max-bundle"})):Promise<NativeVideoRelay>{
 return new Promise((resolve,reject)=>{
  let id:string|undefined,peer:RTCPeerConnection|undefined,track:MediaStreamTrack|undefined,closed=false,ready=false,answered=false,offered=false;let timeout:ReturnType<typeof setTimeout>;const outgoing:RelayMessage[]=[],incoming:(RTCIceCandidateInit|null)[]=[];
  const stop=()=>{if(closed)return;closed=true;clearTimeout(timeout);signal.removeEventListener("abort",stop);track?.stop();peer?.close();bridge.onScreenSignal(()=>{});bridge.onScreenEnded(()=>{});if(id)void bridge.stopScreen(id).catch(()=>{});if(ready)onEnded();else reject(new Error("voice-native-screen-unavailable"));};
  const send=async(message:RelayMessage)=>{if(!id||closed||!await bridge.sendScreenSignal(id,message))stop();};
  function complete(){if(!closed&&!ready&&track&&track.readyState==="live"&&peer?.connectionState==="connected"){ready=true;clearTimeout(timeout);resolve({track,stop});}}
  signal.addEventListener("abort",stop,{once:true});if(signal.aborted){stop();return;}
  bridge.onScreenEnded((request)=>{if(request===id)stop();});
  bridge.onScreenSignal((request,message)=>{if(request!==id||closed)return;void(async()=>{try{
   if(message.type==="offer"&&!offered&&typeof message.sdp==="string"&&message.sdp.length<=32768){offered=true;peer=makePeer();peer.ontrack=event=>{if(track||event.track.kind!=="video"){event.track.stop();stop();return;}track=event.track;track.addEventListener("ended",stop,{once:true});complete();};peer.onconnectionstatechange=()=>{if(peer?.connectionState==="connected")complete();else if(["failed","closed","disconnected"].includes(peer?.connectionState??""))stop();};peer.onicecandidate=event=>{const msg=candidateMessage(event.candidate);if(!msg)return;if(answered)void send(msg);else outgoing.push(msg);};
    await peer.setRemoteDescription({type:"offer",sdp:message.sdp});for(const c of incoming.splice(0))await peer.addIceCandidate(c??undefined);const answer=await peer.createAnswer();await peer.setLocalDescription(answer);await send({type:"answer",sdp:description(answer.sdp||"")});answered=true;for(const c of outgoing.splice(0))await send(c);
   }else if(message.type==="ice"&&offered){if(peer?.remoteDescription)await peer.addIceCandidate(message.candidate??undefined);else incoming.push(message.candidate);}else stop();
  }catch{stop();}})();});
  timeout=setTimeout(stop,95000);
  // Called directly from the user's screen-share click. Native side performs
  // active voice proof and a separate explicit local source choice.
  void bridge.startScreen(proof).then(request=>{id=request;if(closed)void bridge.stopScreen(request).catch(()=>{});}).catch(()=>stop());
 });
}
