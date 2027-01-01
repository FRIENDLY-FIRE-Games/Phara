// Browser-side isolated media test fixture. It is not a production asset.
import {Room,RoomEvent,Track,setLogLevel,LogLevel,PublishTrackError} from "livekit-client";
import {MessengerAPI} from "../../web/src/messenger/api.ts";
import {failure} from "./messenger-media-diagnostics.mjs";
import {selectedPairEvidence} from "./messenger-media-metrics.mjs";
import {sdkMicPermission,typedMicDenial} from "./messenger-media-moderation.mjs";
import {installProbeCapture,expectedProbeOutcome} from "./messenger-media-probe-capture.mjs";
setLogLevel(LogLevel.silent);
const api=new MessengerAPI(), room=new Room({adaptiveStream:false,dynacast:false,publishDefaults:{dtx:false,simulcast:false},reconnectPolicy:{nextRetryDelayInMs:()=>null}});
const clientId=Array.from(crypto.getRandomValues(new Uint8Array(16)),b=>b.toString(16).padStart(2,"0")).join("");
const localTracks=new Map(), remote=new Map(), oscillators=[], timers=[], syntheticTracks=new Set(),detachFailures=[];
let session,grant,ac,heartbeatTimer,heartbeatError=false,disconnected=false,probe,closePromise;
const rtc=window.__fixtureRTC||[];
let localMicEvents=0;const remoteMicEvents=new Map();
room.on(RoomEvent.LocalTrackPublished,pub=>{if(pub.source===Track.Source.Microphone)localMicEvents++;});
room.on(RoomEvent.TrackPublished,(pub,participant)=>{if(pub.source===Track.Source.Microphone)remoteMicEvents.set(participant.identity,(remoteMicEvents.get(participant.identity)||0)+1);});
let joinDiagnostic={phase:"idle"};
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
function check(v,label){if(!v)throw Error(label);}
async function audioContext(){if(!ac)ac=new AudioContext();if(ac.state!=="running")await ac.resume();check(ac.state==="running","synthetic-audio-context");return ac;}
function cleanRemote(track){const x=remote.get(track.sid);if(!x)return;try{if(x.element)track.detach(x.element);}catch(error){if(detachFailures.length<16)detachFailures.push({step:"detach-remote",...failure(error)});}finally{if(x.element){x.element.pause();x.element.srcObject=null;x.element.remove();}remote.delete(track.sid);}}
room.on(RoomEvent.TrackSubscribed,(track,pub,participant)=>{
 const entry={track,pub,participant:participant.identity};
 if(track.kind===Track.Kind.Video||track.kind===Track.Kind.Audio){
  const element=track.attach();entry.element=element;element.autoplay=true;element.playsInline=true;
  if(track.kind===Track.Kind.Video){element.muted=true;element.style.cssText="width:100px;height:60px;display:inline-block";}
  // The actual hosted-only browser is launched with --mute-audio. Keep the
  // synthetic audio element playing (not muted/volume-zero) so Chromium has
  // a playout consumer and actually decodes incoming RTP. The separate zero
  // gain analyser cannot by itself be relied on to start remote playout.
  else{element.muted=false;element.volume=1;entry.playback="pending";}
  document.body.append(element);
  void element.play().then(()=>{if(track.kind===Track.Kind.Audio)entry.playback="playing";},()=>{if(track.kind===Track.Kind.Audio)entry.playback="failed";});
 }
 remote.set(track.sid,entry);
});
room.on(RoomEvent.TrackUnsubscribed,cleanRemote);
room.on(RoomEvent.Disconnected,()=>{disconnected=true;});
room.on(RoomEvent.SignalConnected,()=>{joinDiagnostic.signalConnected=true;});
async function init(){session=await api.session();const status=await api.requestJSON("/voice/status");check(status.enabled===true,"voice-disabled");return {accountId:session.accountId};}
async function beat(muted){if(!grant)return;try{await api.requestJSON("/voice/"+grant.session.id+"/state","PUT",{clientId,muted,deafened:false});}catch(error){heartbeatError=true;joinDiagnostic.heartbeat=failure(error);}}
async function prepareJoin(channel){
 joinDiagnostic={phase:"join-request",signalConnected:false};
 grant=await api.requestJSON("/channels/"+channel+"/voice/join","POST",{clientId});joinDiagnostic.phase="grant-validation";
 // Fixed boolean evidence only. No raw bearer, session/participant/channel
 // identifiers, URL, query value, or user information in diagnostics.
 joinDiagnostic.grantShape={channelMatch:grant?.session?.channelId===channel,accountMatch:grant?.session?.accountId===session.accountId,muted:grant?.session?.muted===true,tokenString:typeof grant?.token==="string",ordinaryAudioPolicy:grant?.mediaPolicy==="direct-audio-only"};
 check(grant.session.channelId===channel&&grant.session.accountId===session.accountId&&grant.session.muted===true&&typeof grant.token==="string","invalid-voice-grant");
 joinDiagnostic.phase="signal-origin";
 const signal=new URL(grant.signalUrl),here=new URL(location.origin);joinDiagnostic.signalShape={expectedProtocol:(signal.protocol==="ws:"&&here.origin==="http://127.0.0.1:19081")||(signal.protocol==="wss:"&&here.origin==="https://127.0.0.1:19443"),hostMatch:signal.host===here.host,pathMatch:signal.pathname==="/api/messenger/v1/voice/signal",noUserInfo:!signal.username&&!signal.password,noFragment:!signal.hash,noQuery:!signal.search};
 check(((signal.protocol==="ws:"&&here.origin==="http://127.0.0.1:19081")||(signal.protocol==="wss:"&&here.origin==="https://127.0.0.1:19443"))&&signal.host===here.host&&signal.pathname==="/api/messenger/v1/voice/signal"&&!signal.username&&!signal.password&&!signal.hash&&!signal.search,"unexpected-signal-origin");
 signal.searchParams.set("phara_client_id",clientId);joinDiagnostic.phase="sdk-connect";
 return signal;
}
// The ordinary HTTPS fixture isolates both browsers inside the SFU namespace
// and must never contact server-advertised external discovery endpoints.
// LiveKit SDK v2.26.3 RoomConnectOptions.rtcConfig overrides the JoinResponse
// ICE server list when explicitly supplied. Use only direct literal host
// candidates in this fixture; the existing ICE guard remains strict and
// rejects any non-loopback candidate or unexpected discovery server.
function fixtureConnectOptions(){
 if(location.origin==="https://127.0.0.1:19443"){
  check(grant?.mediaPolicy==="direct-audio-only","ordinary-media-policy");
  return{autoSubscribe:true,rtcConfig:{iceServers:[],iceTransportPolicy:"all"}};
 }
 return{autoSubscribe:true}; // unchanged legacy HTTP synthetic media fixture
}

async function sampleTransport(){
 const summary={pairs:0,succeeded:0,requests:0,responses:0,selected:0};let open=false;
 for(const pc of rtc){if(pc.connectionState==="closed")continue;try{
  const report=await pc.getStats();open=true;
  for(const row of report.values()){
   if(row.type==="candidate-pair"){summary.pairs++;if(row.state==="succeeded")summary.succeeded++;
    if(Number.isFinite(row.requestsSent))summary.requests+=row.requestsSent;if(Number.isFinite(row.responsesReceived))summary.responses+=row.responsesReceived;}
   if(row.type==="transport"&&row.selectedCandidatePairId)summary.selected++;
  }
 }catch{/* No raw statistics or errors are retained. */}}
 if(open)joinDiagnostic.transport=summary;
}
async function join(channel){
 let timer,sampling=false;
 try{
  const signal=await prepareJoin(channel);
  timer=setInterval(()=>{if(!sampling){sampling=true;void sampleTransport().finally(()=>{sampling=false;});}},750);
  const at=performance.now();await room.connect(signal.toString(),grant.token,fixtureConnectOptions());const joinMs=performance.now()-at;
  joinDiagnostic.phase="initial-heartbeat";disconnected=false;heartbeatTimer=setInterval(()=>void beat(!localTracks.has("microphone")),10000);await beat(true);
  joinDiagnostic.phase="joined";return {joinMs,participantId:grant.session.participantId,accountId:session.accountId};
 }catch(error){joinDiagnostic.failure=failure(error);throw Error("fixture-join-failed");}
 finally{clearInterval(timer);}
}
// Independent synthetic diagnostic actor only. Capture the literal SDK URL
// without a native socket, and require the expected handled pre-open failure.
async function captureProbeURL(channel){
 let signal;try{signal=await prepareJoin(channel);}catch(error){joinDiagnostic.failure=failure(error);throw Error("fixture-raw-probe-grant-failed");}
 const capture=installProbeCapture(window);
 const outcome=room.connect(signal.toString(),grant.token,fixtureConnectOptions()).then(()=>({connected:true}),error=>({connected:false,...failure(error)}));
 const result=await Promise.race([Promise.all([capture.captured,outcome]),sleep(10000).then(()=>null)]);
 const [url,status]=result||[];joinDiagnostic.failure=status;
 check(typeof url==="string"&&expectedProbeOutcome(status,capture.state,room.state==="disconnected"),"fixture-raw-probe-unexpected-outcome");
 return url;
}
async function closeProbe(){
 const old=grant;grant=undefined;
 try{if(old)await api.requestJSON("/voice/"+old.session.id+"/leave","POST",{clientId});}
 finally{await room.disconnect(true);}
}
async function publishAudio(){
 const context=await audioContext();const oscillator=context.createOscillator(),gain=context.createGain(),dest=context.createMediaStreamDestination();oscillator.type="sine";oscillator.frequency.value=440+session.accountId%40;gain.gain.value=.035;oscillator.connect(gain);gain.connect(dest);oscillator.start();oscillators.push({oscillator,gain,dest});
 const track=dest.stream.getAudioTracks()[0];check(track&&track.readyState==="live","synthetic-audio-track");syntheticTracks.add(track);
 try{const p=await room.localParticipant.publishTrack(track,{source:Track.Source.Microphone,dtx:false,red:false});check(p?.track,"audio-publish");localTracks.set("microphone",{track,p,gain});await beat(false);}catch(e){try{oscillator.stop();track.stop();}catch{}throw e;}
}
async function publishAudioOnce(){try{await publishAudio();return{published:true};}catch(error){return{published:false,failure:failure(error)};}}
function localMicState(){const p=room.localParticipant;return{connected:room.state==="connected"&&!disconnected&&!heartbeatError,permission:sdkMicPermission(p.permissions),published:Boolean(p.getTrackPublication(Track.Source.Microphone)||localTracks.has("microphone")),events:localMicEvents};}
function remoteMicState(participant){const p=room.remoteParticipants.get(participant);return{connected:room.state==="connected"&&!disconnected&&!heartbeatError,present:Boolean(p),published:Boolean(p?.getTrackPublication(Track.Source.Microphone)||Array.from(remote.values()).some(x=>x.participant===participant&&x.pub.source===Track.Source.Microphone)),events:remoteMicEvents.get(participant)||0};}
async function publishVideo(kind){
 const canvas=document.createElement("canvas");canvas.width=640;canvas.height=360;const c=canvas.getContext("2d");check(c,"canvas-unavailable");let n=0;
 const draw=()=>{n++;c.fillStyle="hsl("+((session.accountId*17+n*3)%360)+" 70% 40%)";c.fillRect(0,0,640,360);c.fillStyle="white";c.fillRect(n%600,20,40,40);c.font="20px sans-serif";c.fillText("Synthetic "+kind+" "+n,15,330);};
 draw();const timer=setInterval(draw,1000/15);timers.push(timer);
 const stream=canvas.captureStream(15),track=stream.getVideoTracks()[0];check(track,"canvas-track-unavailable");syntheticTracks.add(track);
 try{const p=await room.localParticipant.publishTrack(track,{source:kind==="screen"?Track.Source.ScreenShare:Track.Source.Camera,simulcast:false,videoEncoding:{maxBitrate:300000,maxFramerate:15}});check(p?.track,"video-publish");localTracks.set(kind,{track,p});}catch(e){track.stop();clearInterval(timer);throw e;}
}
function remoteState(){return Array.from(remote.values()).map(x=>({participant:x.participant,source:x.pub.source,kind:x.track.kind,muted:x.pub.isMuted,playbackReady:x.track.kind===Track.Kind.Audio&&x.playback==="playing"&&x.element?.paused===false&&x.element.readyState>=2,playbackFailed:x.playback==="failed"}));}
async function presence(channel){return api.requestJSON("/channels/"+channel+"/voice/presence");}
async function stopSource(kind,sendHeartbeat=true){const item=localTracks.get(kind);if(!item)return;try{await room.localParticipant.unpublishTrack(item.track,true);}finally{item.track.stop();localTracks.delete(kind);}if(kind==="microphone"&&sendHeartbeat)await beat(true);}
async function moderate(channel,account,muted){try{await api.requestJSON("/channels/"+channel+"/voice/members/"+account+"/moderation","PUT",{muted});return 204;}catch(e){return e.status||0;}}
async function validateWithNonce(nonce){check(grant,"missing-grant");let u=new URL(grant.signalUrl);u.protocol=location.protocol;u.pathname+="/rtc/validate";u.searchParams.set("access_token",grant.token);u.searchParams.set("phara_client_id",nonce);const r=await fetch(u,{credentials:"same-origin",cache:"no-store",redirect:"error"});return r.status;}
async function rogueMicrophone(){let p;const context=await audioContext(),osc=context.createOscillator(),gain=context.createGain(),dest=context.createMediaStreamDestination();gain.gain.value=.03;osc.connect(gain);gain.connect(dest);osc.start();const track=dest.stream.getAudioTracks()[0];syntheticTracks.add(track);
 try{p=await room.localParticipant.publishTrack(track,{source:Track.Source.Microphone,dtx:false});return {published:!!p?.track,denied:false};}catch(error){const denied=typedMicDenial(error,PublishTrackError);return {published:false,denied,...(denied?{sdkCode:15,sdkStatus:403}:{}),failure:failure(error)};}finally{try{if(p)await room.localParticipant.unpublishTrack(track,true);}catch{}track.stop();osc.stop();}}
async function stats(){
 const report={streams:[],pairs:[],state:room.state,heartbeatError,disconnected,captureAttempts:window.__fixtureCaptureAttempts||0};
 for(let index=0;index<rtc.length;index++){
  const pc=rtc[index];if(pc.connectionState==="closed")continue;let r;try{r=await pc.getStats();}catch{continue;}
  const selected=new Set(),fallback=new Set();
  for(const s of r.values()){
   if(s.type==="transport"&&s.selectedCandidatePairId)selected.add(s.selectedCandidatePairId);
   if(s.type==="candidate-pair"&&(s.selected===true||s.nominated===true&&s.state==="succeeded"))fallback.add(s.id);
   if((s.type==="inbound-rtp"||s.type==="outbound-rtp")&&["audio","video"].includes(s.kind||s.mediaType)){
    const o={key:index+":"+s.id,direction:s.type==="inbound-rtp"?"in":"out",kind:s.kind||s.mediaType};
    for(const k of ["bytesReceived","bytesSent","packetsReceived","packetsSent","packetsLost","jitter","framesDecoded","framesDropped","framesEncoded","totalAudioEnergy","totalSamplesReceived","totalSamplesDuration"])if(Number.isFinite(s[k]))o[k]=s[k];
    report.streams.push(o);
   }
  }
  for(const id of (selected.size?selected:fallback)){const p=r.get(id);if(!p||p.state!=="succeeded")continue;const l=r.get(p.localCandidateId),h=r.get(p.remoteCandidateId);report.pairs.push({...selectedPairEvidence(l,h,window.__fixtureICEDiagnostics?.natMode,selected.has(id)),key:index+":"+p.id,rttMs:Number.isFinite(p.currentRoundTripTime)?p.currentRoundTripTime*1000:undefined,bytesSent:p.bytesSent||0,bytesReceived:p.bytesReceived||0});}
 }
 return report;
}
function audioTrackState(track){return{live:track.readyState==="live",enabled:track.enabled===true,muted:track.muted===true};}
// Numeric receiver counters only, restricted to the exact synthetic source.
async function probeReceiver(track){try{const stats=await track.getReceiverStats();const out={};for(const k of ["totalAudioEnergy","totalSamplesDuration","concealedSamples","silentConcealedSamples"])if(Number.isFinite(stats?.[k])&&stats[k]>=0)out[k]=stats[k];return out;}catch{return {};}}
async function armProbe(participant){
 if(probe)clearInterval(probe.timer);const item=Array.from(remote.values()).find(x=>x.participant===participant&&x.pub.source===Track.Source.Microphone);check(item,"probe-track-unavailable");
 const stream=item.element?.srcObject;check(item.playback==="playing"&&item.element.paused===false&&stream instanceof MediaStream&&stream.getAudioTracks().length===1&&stream.getAudioTracks()[0]===item.track.mediaStreamTrack,"probe exact playing remote audio stream");
 const context=await audioContext(),src=context.createMediaStreamSource(stream),an=context.createAnalyser(),silence=context.createGain();an.fftSize=512;silence.gain.value=0;src.connect(an);an.connect(silence);silence.connect(context.destination);
 const hits=[],samples=new Float32Array(an.fftSize),levels=[];let active=false;
 const before=await probeReceiver(item.track),start=Date.now(),audioStart=context.currentTime;
 const timer=setInterval(()=>{an.getFloatTimeDomainData(samples);let energy=0;for(const x of samples)energy+=x*x;const rms=Math.sqrt(energy/samples.length),at=Date.now();if(levels.length<1024)levels.push([at,rms]);if(rms>.018&&!active){hits.push(at);active=true;}else if(rms<.009)active=false;},10);
 probe={hits,levels,timer,src,an,silence,context,item,before,start,audioStart};return true;
}
async function pulse(){const entry=localTracks.get("microphone");check(entry?.gain,"probe-publisher");const start=Date.now(),audioStart=ac.currentTime;entry.gain.gain.value=0;await sleep(450);const marks=[],offs=[];for(let i=0;i<3;i++){marks.push(Date.now());entry.gain.gain.value=.12;await sleep(160);entry.gain.gain.value=0;offs.push(Date.now());await sleep(700);}await sleep(350);return{marks,offs,wallMs:Date.now()-start,audioMs:(ac.currentTime-audioStart)*1000,running:ac.state==="running",track:audioTrackState(entry.track)};}
async function endProbe(){if(!probe)return null;const p=probe;probe=undefined;clearInterval(p.timer);const wallMs=Date.now()-p.start,audioMs=(p.context.currentTime-p.audioStart)*1000,running=p.context.state==="running",track=audioTrackState(p.item.track.mediaStreamTrack);p.src.disconnect();p.an.disconnect();p.silence.disconnect();return{hits:p.hits.slice(0,1024),levels:p.levels,wallMs,audioMs,running,track,before:p.before,after:await probeReceiver(p.item.track)};}
function restoreTone(){const entry=localTracks.get("microphone");if(entry)entry.gain.gain.value=.035;}
function close(){return closePromise??=closeResources();}
async function closeResources(){
 const problems=[];const step=async(label,fn)=>{try{return await fn();}catch(error){if(problems.length<16)problems.push({step:label,...failure(error)});}};
 clearInterval(heartbeatTimer);await step("end-probe",()=>endProbe());
 for(const kind of [...localTracks.keys()])await step("unpublish-"+kind,()=>stopSource(kind,false));
 // Always stop the generated source even when SDK teardown fails. No new
 // heartbeat is sent during close, particularly after membership revocation.
 for(const {oscillator,dest} of oscillators){await step("stop-oscillator",()=>oscillator.stop());for(const t of dest.stream.getTracks())t.stop();}
 for(const track of syntheticTracks)track.stop();for(const timer of timers)clearInterval(timer);
 await step("sdk-disconnect",()=>room.disconnect(true));
 for(const entry of [...remote.values()])await step("detach-remote",()=>cleanRemote(entry.track));
 let leaveStatus=null;if(grant){try{await api.requestJSON("/voice/"+grant.session.id+"/leave","POST",{clientId});leaveStatus=204;}catch(error){leaveStatus=failure(error).status??0;}}
 if(ac&&ac.state!=="closed")await step("close-audio-context",()=>ac.close());
 grant=undefined;
 return{problems:[...problems,...detachFailures],leaveStatus,localTracks:localTracks.size,liveSyntheticTracks:Array.from(syntheticTracks).filter(t=>t.readyState!=="ended").length,remoteTracks:remote.size,remoteElements:document.querySelectorAll("audio,video").length,openPeerConnections:rtc.filter(pc=>pc.connectionState!=="closed").length,roomDisconnected:room.state==="disconnected",audioClosed:!ac||ac.state==="closed",probeClosed:!probe};
}
window.mediaFixture={diagnostic:()=>({join:joinDiagnostic,ice:window.__fixtureICEDiagnostics}),captureProbeURL,closeProbe,init,join,publishAudio,publishAudioOnce,publishVideo,presence,remoteState,localMicState,remoteMicState,stats,moderate,validateWithNonce,rogueMicrophone,stopSource,armProbe,pulse,endProbe,restoreTone,close,grantForNegative:()=>({token:grant?.token,clientId}),status:()=>({disconnected,heartbeatError})};
