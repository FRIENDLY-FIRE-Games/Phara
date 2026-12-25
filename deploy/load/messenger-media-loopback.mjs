// Standalone actual Chromium loopback pair with generated media. No SFU,
// gateway, mic/camera/display device, STUN/TURN or non-loopback candidates.
import {chromium} from "playwright-core";
if(process.env.PHARA_LOCAL_SYNTHETIC!=="1"&&!(process.env.GITHUB_ACTIONS==="true"&&process.env.PHARA_MEDIA_COMPOSE_FIXTURE==="1"))throw Error("explicit isolated synthetic browser fixture required");
const origin="http://127.0.0.1:19081",browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true,args:["--mute-audio","--autoplay-policy=no-user-gesture-required","--allow-loopback-in-peer-connection"]});
try{
 const ctx=await browser.newContext({serviceWorkers:"block",permissions:[],viewport:{width:640,height:480}}),page=await ctx.newPage();
 await ctx.route("**/*",route=>route.request().url()===origin+"/__loopback"?route.fulfill({contentType:"text/html",body:"<!doctype html><meta charset=utf-8><title>Synthetic loopback</title>"}):route.abort());
 await page.goto(origin+"/__loopback");
 const report=await page.evaluate(async()=>{
  const sleep=ms=>new Promise(r=>setTimeout(r,ms)),check=(v,label)=>{if(!v)throw Error(label);},local=x=>x==="127.0.0.1"||x==="::1";
  let captureAttempts=0;
  if(navigator.mediaDevices)for(const k of ["getUserMedia","getDisplayMedia"])if(typeof navigator.mediaDevices[k]==="function")Object.defineProperty(navigator.mediaDevices,k,{configurable:true,value:()=>{captureAttempts++;return Promise.reject(Error("real-capture-denied"));}});
  const a=new RTCPeerConnection({iceServers:[]}),b=new RTCPeerConnection({iceServers:[]});
  const ac=new AudioContext(),osc=ac.createOscillator(),gain=ac.createGain(),dst=ac.createMediaStreamDestination();osc.frequency.value=500;gain.gain.value=.035;osc.connect(gain);gain.connect(dst);osc.start();await ac.resume();
  const audio=dst.stream.getAudioTracks()[0],canvas=document.createElement("canvas");canvas.width=320;canvas.height=180;const c=canvas.getContext("2d");let frame=0;const draw=()=>{frame++;c.fillStyle="hsl("+((frame*11)%360)+" 70% 40%)";c.fillRect(0,0,320,180);c.fillStyle="white";c.fillRect(frame%280,20,40,40);};draw();const frameTimer=setInterval(draw,1000/15),video=canvas.captureStream(15).getVideoTracks()[0];
  const pendingA=[],pendingB=[];let addError=false,allowed=0,discarded=0,receivedAudio,receivedVideo,videoElement,source,an,silence,probeTimer;
  function candidateAddress(text){return text.trim().split(/\s+/)[4];}
  function allowedCandidate(value){return local(value.address||candidateAddress(value.candidate));}
  function filterSDP(desc){return{type:desc.type,sdp:desc.sdp.split("\r\n").filter(line=>!line.startsWith("a=candidate:")||local(candidateAddress(line))).join("\r\n")};}
  // Never send a non-loopback candidate to the other peer. No ICE servers.
  async function add(pc,candidate,queue){if(!allowedCandidate(candidate)){discarded++;return;}allowed++;if(!pc.remoteDescription){queue.push(candidate);return;}try{await pc.addIceCandidate(candidate);}catch{addError=true;}}
  a.onicecandidate=e=>{if(e.candidate)void add(b,e.candidate,pendingB);};b.onicecandidate=e=>{if(e.candidate)void add(a,e.candidate,pendingA);};
  b.ontrack=e=>{if(e.track.kind==="audio")receivedAudio=e.track;else{receivedVideo=e.track;videoElement=document.createElement("video");videoElement.srcObject=new MediaStream([e.track]);videoElement.muted=true;videoElement.autoplay=true;videoElement.playsInline=true;videoElement.width=160;videoElement.height=90;document.body.append(videoElement);void videoElement.play().catch(()=>{});}};
  try{
   a.addTrack(audio,dst.stream);a.addTrack(video,new MediaStream([video]));await a.setLocalDescription(await a.createOffer());await b.setRemoteDescription(filterSDP(a.localDescription));for(const x of pendingB)try{await b.addIceCandidate(x);}catch{addError=true;}
   await b.setLocalDescription(await b.createAnswer());await a.setRemoteDescription(filterSDP(b.localDescription));for(const x of pendingA)try{await a.addIceCandidate(x);}catch{addError=true;}
   let end=Date.now()+10000;while(Date.now()<end&&(a.connectionState!=="connected"||b.connectionState!=="connected"||!receivedAudio||!receivedVideo))await sleep(100);
   check(a.connectionState==="connected"&&b.connectionState==="connected"&&receivedAudio&&receivedVideo,"loopback candidates unavailable or media did not connect (no privacy relaxation)");
   check(allowed>0&&!addError,"loopback ICE candidate validation");
   async function inbound(){const r=await b.getStats();let audioPackets=0,videoFrames=0,audioBytes=0,videoBytes=0,selected=[];
    const pairs=new Set();for(const s of r.values())if(s.type==="transport"&&s.selectedCandidatePairId)pairs.add(s.selectedCandidatePairId);
    for(const id of pairs){const p=r.get(id),l=r.get(p?.localCandidateId),h=r.get(p?.remoteCandidateId);check(local(l?.address||l?.ip)&&local(h?.address||h?.ip),"selected address is not literal loopback");selected.push({protocol:l.protocol,local:l.candidateType,remote:h.candidateType,rttMs:(p.currentRoundTripTime||0)*1000});}
    for(const s of r.values())if(s.type==="inbound-rtp"){if(s.kind==="audio"){audioPackets+=s.packetsReceived||0;audioBytes+=s.bytesReceived||0;}if(s.kind==="video"){videoFrames+=s.framesDecoded||0;videoBytes+=s.bytesReceived||0;}}
    return{audioPackets,videoFrames,audioBytes,videoBytes,selected};
   }
   await sleep(1000);const first=await inbound();await sleep(1500);const last=await inbound();
   check(last.audioPackets>first.audioPackets&&last.videoFrames>first.videoFrames&&last.audioBytes>first.audioBytes&&last.videoBytes>first.videoBytes&&last.selected.length,"actual inbound audio/video counters");
   source=ac.createMediaStreamSource(new MediaStream([receivedAudio]));an=ac.createAnalyser();an.fftSize=512;silence=ac.createGain();silence.gain.value=0;source.connect(an);an.connect(silence);silence.connect(ac.destination);
   const hits=[],samples=new Float32Array(an.fftSize);let active=false;probeTimer=setInterval(()=>{an.getFloatTimeDomainData(samples);let energy=0;for(const x of samples)energy+=x*x;const rms=Math.sqrt(energy/samples.length);if(rms>.018&&!active){hits.push(Date.now());active=true;}else if(rms<.009)active=false;},10);
   gain.gain.value=0;await sleep(450);const marks=[];for(let i=0;i<3;i++){marks.push(Date.now());gain.gain.value=.12;await sleep(160);gain.gain.value=0;await sleep(700);}await sleep(350);
   const onset=marks.map(m=>{const h=hits.find(x=>x>=m&&x<m+700);return h===undefined?null:h-m;}).filter(Number.isFinite);check(onset.length===3,"tone onset markers absent");
   check(captureAttempts===0,"real device API attempted");
   return{audioPackets:last.audioPackets-first.audioPackets,audioBytes:last.audioBytes-first.audioBytes,videoDecodedFrames:last.videoFrames-first.videoFrames,videoBytes:last.videoBytes-first.videoBytes,selectedPairs:last.selected,syntheticToneOnsetMs:onset,allowedLoopbackCandidates:allowed,discardedNonLoopbackCandidates:discarded,deviceCaptureAttempts:captureAttempts,scope:"same-page two browser peer connections, literal loopback media only; no gateway/SFU/TURN/device or deployment claim"};
  }finally{clearInterval(frameTimer);clearInterval(probeTimer);try{source?.disconnect();an?.disconnect();silence?.disconnect();}catch{}audio.stop();video.stop();receivedAudio?.stop();receivedVideo?.stop();try{osc.stop();}catch{}a.close();b.close();videoElement?.remove();await ac.close();}
 });
 console.log("MESSENGER_LOOPBACK_REPORT "+JSON.stringify(report));
}finally{await browser.close();}
