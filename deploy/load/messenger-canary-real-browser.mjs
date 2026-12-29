// Hosted private SDK fixture; no production route, actual credentials, devices,
// host ports or external network. Go drives exact stale WAN controller revoke.
import fs from "node:fs";
import os from "node:os";
import http from "node:http";
import {createRequire} from "node:module";
import {spawnSync} from "node:child_process";
import {verifyNamespace} from "./messenger-media-netns.mjs";
import {createInterface} from "node:readline";
import {fileURLToPath} from "node:url";
import {chromium} from "playwright-core";
import {installFixtureICEGuard} from "./messenger-media-ice-policy.mjs";
const check=(v)=>{if(!v)throw Error("fixture-check")};
let stage="preflight",browser,server;const pages=[];
const lines=createInterface({input:process.stdin,crlfDelay:Infinity})[Symbol.asyncIterator]();
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
try{
 check(process.env.PHARA_CANARY_REAL_FIXTURE==="1"&&process.env.GITHUB_ACTIONS==="true"&&process.env.RUNNER_ENVIRONMENT==="github-hosted"&&process.getuid()>0);
 const ipBin=process.env.PHARA_CANARY_IP_BIN;
 check(/^\/usr\/(s?bin)\/ip$/.test(ipBin||""));
 const routes=version=>{const x=spawnSync(ipBin,["-j",version,"route","show","default"],{encoding:"utf8",timeout:2000,maxBuffer:16384});check(x.status===0);return JSON.parse(x.stdout);};
 verifyNamespace({uid:process.getuid(),gid:process.getgid(),expectedUid:Number(process.env.PHARA_CANARY_UID),expectedGid:Number(process.env.PHARA_CANARY_GID),namespace:fs.readlinkSync("/proc/self/ns/net"),hostNamespace:process.env.PHARA_CANARY_HOST_NS,expectedNamespace:process.env.PHARA_CANARY_EXPECTED_NS,status:fs.readFileSync("/proc/self/status","utf8"),interfaces:os.networkInterfaces(),expectedAddresses:(process.env.PHARA_CANARY_BRIDGE_IPS||"").split(" "),routes4:routes("-4"),routes6:routes("-6")});
 const input=await lines.next(),tokens=JSON.parse(input.value);check(tokens.length===2&&new Set(tokens).size===2&&tokens.every(x=>typeof x==="string"&&/^[\w-]+\.[\w-]+\.[\w-]+$/.test(x)&&x.length<4096));
 const requireWeb=createRequire(new URL("../../web/package.json",import.meta.url)),{build}=requireWeb("esbuild");
 const bundle=await build({stdin:{contents:'import * as LK from "livekit-client"; window.LK=LK;',resolveDir:fileURLToPath(new URL("../../web/",import.meta.url))},nodePaths:[fileURLToPath(new URL("../../web/node_modules/",import.meta.url))],bundle:true,format:"iife",write:false,platform:"browser"});
 server=http.createServer((req,res)=>{if(req.url!=="/fixture"){res.writeHead(404);res.end();return;}res.setHeader("Content-Type","text/html");res.setHeader("Cache-Control","no-store");res.end("<!doctype html><meta charset=utf-8><title>Synthetic canary</title>");});
 await new Promise((ok,fail)=>{server.once("error",fail);server.listen(0,"127.0.0.1",ok);});
 const origin=`http://127.0.0.1:${server.address().port}`;
 browser=await chromium.launch({headless:true,args:["--mute-audio","--autoplay-policy=no-user-gesture-required","--allow-loopback-in-peer-connection"]});
 stage="connect-two";
 await Promise.all(tokens.map(async(token,i)=>{
  const context=await browser.newContext({serviceWorkers:"block",permissions:[],viewport:{width:640,height:480}}),page=await context.newPage();pages[i]={page,context};
  await page.addInitScript(installFixtureICEGuard,false);
  await page.goto(origin+"/fixture");await page.addScriptTag({content:bundle.outputFiles[0].text});
  await page.evaluate(async({token,i})=>{
   const {Room,RoomEvent,Track,setLogLevel,LogLevel}=window.LK;setLogLevel(LogLevel.silent);
   let capture=0,disconnected=false;for(const k of ["getUserMedia","getDisplayMedia"])if(navigator.mediaDevices&&typeof navigator.mediaDevices[k]==="function")Object.defineProperty(navigator.mediaDevices,k,{configurable:true,value:()=>{capture++;return Promise.reject(Error("real-capture-denied"));}});
   const room=new Room({adaptiveStream:false,dynacast:false,publishDefaults:{dtx:false,simulcast:false},reconnectPolicy:{nextRetryDelayInMs:()=>null}}),elements=[];
   room.on(RoomEvent.Disconnected,()=>{disconnected=true;});
   room.on(RoomEvent.TrackSubscribed,(track,pub)=>{if(pub.source!==Track.Source.Microphone)return;const element=track.attach();element.autoplay=true;element.playsInline=true;element.muted=false;document.body.append(element);elements.push(element);void element.play().catch(()=>{});});
   await room.connect("ws://127.0.0.1:7880",token,{autoSubscribe:true});
   const ac=new AudioContext(),osc=ac.createOscillator(),gain=ac.createGain(),dest=ac.createMediaStreamDestination();osc.frequency.value=440+i*37;gain.gain.value=.035;osc.connect(gain);gain.connect(dest);osc.start();await ac.resume();
   const track=dest.stream.getAudioTracks()[0];await room.localParticipant.publishTrack(track,{source:Track.Source.Microphone,dtx:false,red:false});
   window.canary={room,Track,ac,osc,track,elements,capture:()=>capture,disconnected:()=>disconnected};
  },{token,i});
 }));
 stage="deny-video";
 const denials=await pages[0].page.evaluate(async()=>{
  const {room,Track}=window.canary;const out=[];
  for(const source of [Track.Source.Camera,Track.Source.ScreenShare]){
   const canvas=document.createElement("canvas");canvas.width=32;canvas.height=32;canvas.getContext("2d").fillRect(0,0,32,32);const track=canvas.captureStream(2).getVideoTracks()[0];
   try{await room.localParticipant.publishTrack(track,{source,simulcast:false});out.push(false);await room.localParticipant.unpublishTrack(track);}catch{out.push(true);}finally{track.stop();}
  }return out;
 });check(denials.every(Boolean)&&denials.length===2);
 stage="bidirectional-generated-audio";
 const sample=async({page})=>page.evaluate(async()=>{
  const {room,Track,elements,capture}=window.canary;let packets=0,samples=0,energy=0,selected=0,badPair=false;
  for(const pc of window.__fixtureRTC){const report=await pc.getStats();const pairs=new Set();for(const row of report.values()){if(row.type==="inbound-rtp"&&row.kind==="audio"){packets+=row.packetsReceived||0;samples+=row.totalSamplesReceived||0;energy+=row.totalAudioEnergy||0;}if(row.type==="transport"&&row.selectedCandidatePairId)pairs.add(row.selectedCandidatePairId);}
   for(const id of pairs){const p=report.get(id),l=report.get(p?.localCandidateId),h=report.get(p?.remoteCandidateId),loop=v=>v==="127.0.0.1"||v==="::1";if(p?.state!=="succeeded"||!loop(l?.address||l?.ip)||!loop(h?.address||h?.ip))badPair=true;else selected++;}}
  const remote=Array.from(room.remoteParticipants.values());return{packets,samples,energy,selected,badPair,connected:room.state==="connected",remote:remote.length,remoteAudio:remote.length===1&&!!remote[0].getTrackPublication(Track.Source.Microphone),playback:elements.some(x=>!x.paused&&x.readyState>=2),capture:capture(),rejects:window.__fixtureICEDiagnostics.serverRejects+window.__fixtureICEDiagnostics.candidateRejects+window.__fixtureICEDiagnostics.addressMismatch};
 });
 let media,end=Date.now()+15000;do{media=await Promise.all(pages.map(sample));if(media.every(x=>x.packets>=50&&x.samples>=10000&&x.energy>0&&x.selected>0&&x.connected&&x.remote===1&&x.remoteAudio&&x.playback&&!x.badPair&&x.capture===0&&x.rejects===0))break;await sleep(250);}while(Date.now()<end);
 check(media.every(x=>x.packets>=50&&x.samples>=10000&&x.energy>0&&x.selected>0&&x.connected&&x.remote===1&&x.remoteAudio&&x.playback&&!x.badPair&&x.capture===0&&x.rejects===0));
 console.log("MEDIA_OK "+JSON.stringify({Packets:media.map(x=>Math.floor(x.packets)),Samples:media.map(x=>Math.floor(x.samples)),Selected:media.map(x=>x.selected),CameraDenied:true,ScreenDenied:true,ZeroCapture:true}));
 stage="stale-wan-revoke";const command=await lines.next();check(command.value==="REVOKED");end=Date.now()+8000;let revoked;
 do{revoked=await Promise.all(pages.map(({page})=>page.evaluate(()=>{const x=window.canary;return x.disconnected()&&x.room.state==="disconnected";})));if(revoked.every(Boolean))break;await sleep(100);}while(Date.now()<end);check(revoked.every(Boolean));
 console.log("DISCONNECTED_BOTH");
}catch{console.error("Synthetic canary media failed: "+stage);process.exitCode=1;}
finally{for(const x of pages){if(!x)continue;try{await x.page.evaluate(async()=>{const v=window.canary;if(!v)return;v.track.stop();v.osc.stop();await v.room.disconnect(true);await v.ac.close();});}catch{}await x.context.close().catch(()=>{});}if(browser)await browser.close();if(server)await new Promise(r=>server.close(r));await lines.return?.();}
