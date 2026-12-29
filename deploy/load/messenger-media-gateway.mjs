// Real isolated gateway + pinned LiveKit SDK + generated media; no API/WS
// mocks. Navigate a real inert readiness document, then inject the fixture
// bundle through Playwright; a fulfilled navigation can block WebSocket.
import {createRequire} from "node:module";
import {randomUUID} from "node:crypto";
import {fileURLToPath} from "node:url";
import {chromium} from "playwright-core";
import {summarize,samplesDelta,onsetEvidence,natSelectedTransportMatches} from "./messenger-media-metrics.mjs";
import {installFixtureICEGuard} from "./messenger-media-ice-policy.mjs";
import {browserDiagnostic,wireRoute,httpStatus,socketFailure,handshakeEvidence,pageErrorEvidence,failure,mediaMeasurementEvidence} from "./messenger-media-diagnostics.mjs";
import {quietMicPair} from "./messenger-media-moderation.mjs";
import {rawUpgrade} from "./messenger-media-raw-probe.mjs";
import {browserSocketPreflight} from "./messenger-media-browser-preflight.mjs";

const origin=process.env.PHARA_MEDIA_TEST_URL;
if(process.env.GITHUB_ACTIONS!=="true"||process.env.PHARA_MEDIA_COMPOSE_FIXTURE!=="1"||origin!=="http://127.0.0.1:19081")throw Error("explicit isolated Compose media fixture required");
const count=Number(process.env.PHARA_MEDIA_PEERS||2),mode=process.env.PHARA_MEDIA_MODE||"audio",seconds=Number(process.env.PHARA_MEDIA_SECONDS||10),forceRelay=process.env.PHARA_MEDIA_FORCE_RELAY==="1";
if(!Number.isInteger(count)||count<2||count>8||!["audio","av"].includes(mode)||!Number.isInteger(seconds)||seconds<1||seconds>60)throw Error("invalid bounded media fixture settings");
const natMode=process.env.PHARA_MEDIA_NAT_MODE||"";if(natMode&&(!["direct","udp","tls"].includes(natMode)||count!==2||mode!=="audio"||seconds!==10||forceRelay!==(natMode!=="direct")))throw Error("invalid isolated NAT fixture");
let tokens=[];try{tokens=JSON.parse(process.env.PHARA_MEDIA_TOKENS_JSON||"[]");}catch{throw Error("invalid fixture credential set");}
if(!Array.isArray(tokens)||tokens.length!==count+1||!tokens.every(t=>typeof t==="string"&&/^[A-Za-z0-9_-]{43}$/.test(t))||new Set(tokens).size!==tokens.length)throw Error("unique synthetic fixture tokens required");
const requireWeb=createRequire(new URL("../../web/package.json",import.meta.url));
const {build}=requireWeb("esbuild");
const bundle=await build({entryPoints:[fileURLToPath(new URL("./messenger-media-peer.mjs",import.meta.url))],nodePaths:[fileURLToPath(new URL("../../web/node_modules/",import.meta.url))],bundle:true,format:"iife",write:false,platform:"browser"});
const script=bundle.outputFiles[0].text;
const requireOK=(condition,label)=>{if(!condition)throw Error(label);};
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
async function waitFor(fn,label,ms=20000){const end=Date.now()+ms;while(Date.now()<end){if(await fn())return;await sleep(150);}throw Error(label);}
let stage="browser launch",browser,actors=[],errors=0,report={},joinActor,expectedStatus,actualStatus,presenceCount,onsetStep,onsetDiagnostic,playbackDiagnostic,decodeDiagnostic,cleanupDiagnostic,cleanupStep,finalPresenceDiagnostic,moderationStep,natTransportDiagnostic,measurementStep,measurementDiagnostic;const moderationEvidence={};const pageErrors=[];
function assertStatus(actual,expected){expectedStatus=expected;actualStatus=httpStatus(actual);requireOK(actual===expected,"fixture HTTP status");}
function recordWire(list,event){if(list.length<32)list.push(event);}

try{
 browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true,args:["--mute-audio","--autoplay-policy=no-user-gesture-required","--disable-background-timer-throttling","--disable-renderer-backgrounding","--disable-backgrounding-occluded-windows",...(natMode?["--host-resolver-rules=MAP turn.fixture.invalid 198.18.0.1, EXCLUDE localhost"]:[])]});
 stage="same browser WebSocket preflight";const preflight=await browserSocketPreflight(browser);console.log("MESSENGER_MEDIA_BROWSER_PREFLIGHT "+JSON.stringify(preflight));
 requireOK(preflight.some(x=>x.fixture==="actual-ready-document"&&x.opened===true&&x.serverUpgrades===1),"actual readiness-document WebSocket preflight");
 async function actor(token){
  const ctx=await browser.newContext({viewport:{width:640,height:480},serviceWorkers:"block",permissions:[]});await ctx.addCookies([{name:"phara_session",value:token,url:origin,httpOnly:true,sameSite:"Strict"}]);
  const page=await ctx.newPage();const actorOrdinal=actors.length;page.on("pageerror",error=>{errors++;if(pageErrors.length<32)pageErrors.push({stage,actor:actorOrdinal,...pageErrorEvidence(error)});});page.setDefaultTimeout(20000);
  // Record only allowlisted route categories and integer HTTP status. CDP is
  // needed for WebSocket handshake statuses (normal response event may omit
  // them). Raw URL, headers or query values are never retained or printed.
  const wire=[],frames={sent:0,received:0,sentBinary:0,receivedBinary:0};let cdpReady=false,browserSockets=0;
  page.on("response",response=>{const route=wireRoute(response.url(),origin);if(route)recordWire(wire,{...route,kind:"http",status:httpStatus(response.status())});});
  page.on("requestfailed",request=>{const route=wireRoute(request.url(),origin);if(route)recordWire(wire,{...route,kind:"request-failed",...socketFailure(request.failure()?.errorText,true)});});
  page.on("console",message=>{if(message.type()==="error"){const detail=socketFailure(message.text());if(detail)recordWire(wire,{kind:"browser-socket-error",...detail});}});
  page.on("websocket",socket=>{browserSockets++;const route=wireRoute(socket.url(),origin);if(route)socket.on("socketerror",error=>recordWire(wire,{...route,kind:"playwright-socket-error",...socketFailure(error,true)}));});
  try{
   const cdp=await ctx.newCDPSession(page),pending=new Map();
   await cdp.send("Network.enable");cdpReady=true;
   cdp.on("Network.webSocketCreated",event=>{const route=wireRoute(event.url,origin);if(route&&pending.size<16){pending.set(event.requestId,route);recordWire(wire,{...route,kind:"socket-created"});}});
   cdp.on("Network.webSocketWillSendHandshakeRequest",event=>{const route=pending.get(event.requestId);if(route)recordWire(wire,{...route,kind:"socket-handshake-sent",...handshakeEvidence(event.request?.headers,origin)});});
   cdp.on("Network.webSocketHandshakeResponseReceived",event=>{const route=pending.get(event.requestId);if(route)recordWire(wire,{...route,kind:"socket-handshake",status:httpStatus(event.response?.status)});});
   cdp.on("Network.webSocketFrameError",event=>{const route=pending.get(event.requestId);if(route)recordWire(wire,{...route,kind:"socket-frame-error",...socketFailure(event.errorMessage,true)});});
   cdp.on("Network.loadingFailed",event=>{const route=pending.get(event.requestId);if(route)recordWire(wire,{...route,kind:"socket-network-failed",...socketFailure(event.errorText,true)});});
   cdp.on("Network.webSocketFrameSent",event=>{if(pending.has(event.requestId)){frames.sent=Math.min(10000,frames.sent+1);if(event.response?.opcode===2)frames.sentBinary=Math.min(10000,frames.sentBinary+1);}});
   cdp.on("Network.webSocketFrameReceived",event=>{if(pending.has(event.requestId)){frames.received=Math.min(10000,frames.received+1);if(event.response?.opcode===2)frames.receivedBinary=Math.min(10000,frames.receivedBinary+1);}});
   cdp.on("Network.webSocketClosed",event=>{const route=pending.get(event.requestId);if(route){recordWire(wire,{...route,kind:"socket-closed"});}});
  }catch{/* CDP is diagnostic only; lack of it is visible in the report. */}
  await page.addInitScript(installFixtureICEGuard,natMode?{forceRelay,natMode}:forceRelay);
  await page.addInitScript(()=>{
   window.__fixtureCaptureAttempts=0;const media=navigator.mediaDevices;if(media){for(const k of ["getUserMedia","getDisplayMedia"])if(typeof media[k]==="function")Object.defineProperty(media,k,{configurable:true,value:()=>{window.__fixtureCaptureAttempts++;return Promise.reject(new Error("real-device-capture-forbidden"));}});}
  });
  // Keep the original same-HTTP-origin routing boundary. The readiness
  // document is a genuine response from the gateway, not route.fulfill:
  // a synthetic fulfilled navigation prevented WebSocket even though its
  // location.origin/secureContext were correct. Only the harness bundle
  // is evaluated by the test driver; no CSP/browser flags are relaxed.
  await ctx.route("**/*",route=>{
   const url=new URL(route.request().url());if(url.origin!==origin){if(["ws:","wss:"].includes(url.protocol))recordWire(wire,{kind:"fixture-route-blocked-ws"});return route.abort();}
   return route.continue();
  });
  const doc=await page.goto(origin+"/readyz");
  requireOK(doc?.status()===200&&page.url()===origin+"/readyz"&&(await doc.text())==="ready\n","actual gateway readiness document");
  await page.evaluate(script);await page.waitForFunction(()=>!!window.mediaFixture);
  const identity=await page.evaluate(()=>mediaFixture.init());return{ctx,page,accountId:identity.accountId,wire,frames,cdpReady,browserSocketCount:()=>browserSockets};
 }
 stage="authenticate synthetic actors";
 for(const token of tokens)actors.push(await actor(token));
 requireOK(new Set(actors.map(a=>a.accountId)).size===count+1,"distinct accounts");
 const participants=actors.slice(0,count),owner=participants[0],peer=participants[1],outsider=actors[count],base="/api/messenger/v1";
 async function req(a,path,method="GET",data){return a.page.request.fetch(origin+base+path,{method,headers:{Origin:origin,"X-Phara-Account":String(a.accountId)},data});}
 const create=async(kind,name)=>{const r=await req(owner,"/channels","POST",{kind,name,description:"",emoji:"",visibility:"private"});requireOK(r.status()===201,"create fixture channel");return(await r.json()).id;};
 stage="private voice membership";
 const channel=await create("voice","Synthetic media room"),textChannel=await create("text","Synthetic media text");
 for(const a of participants.slice(1))requireOK((await req(owner,"/channels/"+channel+"/members/"+a.accountId,"PUT",{})).status()===204,"invite fixture member");
 requireOK((await req(outsider,"/channels/"+channel+"/voice/join","POST",{clientId:"a".repeat(32)})).status()===404,"outsider voice authorization");
 requireOK((await req(outsider,"/channels/"+channel+"/voice/presence")).status()===404,"outsider presence authorization");
 requireOK((await req(owner,"/channels/"+textChannel+"/voice/join","POST",{clientId:"b".repeat(32)})).status()===404,"text voice authorization");
 async function textProbe(label){const samples={send:[],history:[]};let failures=0;const included=Math.min(4,Math.max(1,seconds));await Promise.all(participants.map(async a=>{for(let i=0;i<included;i++){for(const operation of ["send","history"]){const at=performance.now();try{const r=operation==="send"?await req(a,"/channels/"+channel+"/messages","POST",{clientMessageId:randomUUID(),schemaVersion:1,body:{type:"doc",content:[{type:"paragraph",content:[{type:"text",text:"Synthetic "+label+" "+i}]}]}}):await req(a,"/channels/"+channel+"/messages?limit=20");if(r.status()!==(operation==="send"?201:200))failures++;else samples[operation].push(performance.now()-at);await r.dispose();}catch{failures++;}}await sleep(250);}}));return{attempted:participants.length*included*2,errors:failures,sendMs:summarize(samples.send),historyMs:summarize(samples.history)};}
 stage="baseline voice-channel text probe";const baselineText=await textProbe("baseline");requireOK(baselineText.errors===0,"baseline text probe failures");
 // Independent fresh browser context for the already synthetic nonmember.
 // It owns a different private channel/grant; never reuse an owner/peer token
 // or connect it to the real media fixture room. Close it before testing owner.
 stage="independent raw upgrade setup";
 const probe=await actor(tokens[count]);actors.push(probe);joinActor=probe;
 const probeCreated=await req(probe,"/channels","POST",{kind:"voice",name:"Synthetic raw upgrade room",description:"",emoji:"",visibility:"private"});
 assertStatus(probeCreated.status(),201);
 const probeChannel=(await probeCreated.json()).id;await probeCreated.dispose();
 stage="independent exact SDK raw upgrade";expectedStatus=actualStatus=undefined;
 let rawURL,rawResult;
 try{
  rawURL=await probe.page.evaluate(channel=>mediaFixture.captureProbeURL(channel),probeChannel);
  rawResult=typeof rawURL==="string"?await rawUpgrade(rawURL,origin,tokens[count]):{category:"sdk-url-capture-missing"};
 }catch{rawResult={category:"sdk-url-capture-failed"};}
 finally{rawURL=undefined;}
 console.log("MESSENGER_MEDIA_RAW_UPGRADE "+JSON.stringify({...rawResult,browserSockets:probe.browserSocketCount()}));
 requireOK(rawResult.category==="upgrade-accepted"&&rawResult.status===101&&probe.browserSocketCount()===0,"exact independent raw upgrade and no browser socket");
 stage="independent raw upgrade cleanup";
 await probe.page.evaluate(()=>mediaFixture.closeProbe());
 await waitFor(async()=>{const p=await probe.page.evaluate(c=>mediaFixture.presence(c),probeChannel);return Array.isArray(p.participants)&&p.participants.length===0;},"raw probe session not released");
 await probe.ctx.close();actors.pop();joinActor=undefined;
 stage="owner voice join";joinActor=owner;
 const joins=[await owner.page.evaluate(channel=>mediaFixture.join(channel),channel)];
 const ownerID=joins[0].participantId;
 stage="duplicate tab denial";assertStatus((await req(owner,"/channels/"+channel+"/voice/join","POST",{clientId:"c".repeat(32)})).status(),409);
 stage="wrong tab nonce denial";expectedStatus=actualStatus=undefined;assertStatus(await owner.page.evaluate(()=>mediaFixture.validateWithNonce("d".repeat(32))),404);
 // Cross-account signed grant attempt; secret exists only in temporary test
 // process memory and no URL/credential/error detail is printed.
 stage="cross-account grant denial";joinActor=outsider;expectedStatus=actualStatus=undefined;
 const stolen=await owner.page.evaluate(()=>mediaFixture.grantForNegative());
 const probeURL=new URL(origin+base+"/voice/signal/rtc/validate");probeURL.searchParams.set("access_token",stolen.token);probeURL.searchParams.set("phara_client_id",stolen.clientId);
 assertStatus((await outsider.page.request.get(probeURL.toString())).status(),404);
 stolen.token="";stolen.clientId="";probeURL.search="";
 stage="additional participant join";expectedStatus=actualStatus=undefined;
 for(const a of participants.slice(1)){joinActor=a;joins.push(await a.page.evaluate(channel=>mediaFixture.join(channel),channel));}const peerID=joins[1].participantId;
 if(count===8){stage="capacity invite";joinActor=owner;expectedStatus=actualStatus=undefined;assertStatus((await req(owner,"/channels/"+channel+"/members/"+outsider.accountId,"PUT",{})).status(),204);
  stage="capacity denial";joinActor=outsider;expectedStatus=actualStatus=undefined;assertStatus((await req(outsider,"/channels/"+channel+"/voice/join","POST",{clientId:"e".repeat(32)})).status(),429);
  stage="capacity removal";joinActor=owner;expectedStatus=actualStatus=undefined;assertStatus((await req(owner,"/channels/"+channel+"/members/"+outsider.accountId,"DELETE")).status(),204);}
 stage="actual SFU active presence";joinActor=owner;expectedStatus=actualStatus=undefined;
 await waitFor(async()=>{const p=await owner.page.evaluate(c=>mediaFixture.presence(c),channel);presenceCount=p.participants?.filter(x=>x.connected).length;return presenceCount===count;},"actual SFU active presence");
 joinActor=undefined;
 stage="publish synthetic audio/video";
 await Promise.all(participants.map(a=>a.page.evaluate(()=>mediaFixture.publishAudio())));
 if(mode==="av"){await Promise.all(participants.map(a=>a.page.evaluate(()=>mediaFixture.publishVideo("camera"))));await owner.page.evaluate(()=>mediaFixture.publishVideo("screen"));}
 await waitFor(async()=>{
  const all=await Promise.all(participants.map(a=>a.page.evaluate(()=>mediaFixture.remoteState())));
  return all.every((list,i)=>list.filter(x=>x.source==="microphone").length===count-1&&(mode!=="av"||list.filter(x=>x.source==="camera").length===count-1&&(i===0||list.some(x=>x.source==="screen_share"))));
 },"all remote tracks subscribed",25000);
 stage="actual SDK remote audio playback consumers";
 await waitFor(async()=>{
  const all=await Promise.all(participants.map(a=>a.page.evaluate(()=>mediaFixture.remoteState())));
  playbackDiagnostic=all.map(list=>{const microphones=list.filter(x=>x.source==="microphone");return{subscribed:microphones.length,playing:microphones.filter(x=>x.playbackReady===true).length,failed:microphones.filter(x=>x.playbackFailed===true).length};});
  requireOK(playbackDiagnostic.every(x=>x.failed===0),"SDK audio playback rejected");
  return playbackDiagnostic.every(x=>x.subscribed===count-1&&x.playing===count-1&&x.failed===0);
 },"all SDK audio playback consumers playing",25000);
 console.log("MESSENGER_MEDIA_AUDIO_CONSUMERS "+JSON.stringify(playbackDiagnostic));
 stage="measure actual RTP and selected ICE transport";
 measurementStep="initial-stats";
 await sleep(2000);const first=await Promise.all(participants.map(a=>a.page.evaluate(()=>mediaFixture.stats())));
 measurementStep="text-probe";const at=performance.now();const [activeText]=await Promise.all([textProbe("media"),sleep(seconds*1000)]);
 measurementDiagnostic=mediaMeasurementEvidence([],[],activeText);
 requireOK(activeText.errors===0,"text probe during media failed");
 measurementStep="final-stats";const last=await Promise.all(participants.map(a=>a.page.evaluate(()=>mediaFixture.stats()))),elapsed=performance.now()-at,deltas=last.map((x,i)=>samplesDelta(first[i],x,elapsed));
 measurementDiagnostic=mediaMeasurementEvidence(last,deltas,activeText);
 if(natMode)natTransportDiagnostic=last.map(x=>({pairCount:Math.min(x.pairs.length,1024),pairs:x.pairs.slice(0,8).map(p=>({local:p.local,remote:p.remote,protocol:p.protocol,remoteProtocol:p.remoteProtocol,relayProtocol:p.relayProtocol,relayURLMatch:p.relayURLMatch,relayURLPresent:p.relayURLPresent,remoteAddressMatch:p.remoteLoopback,remotePortMatch:p.remotePortMatch,explicitSelected:p.explicitSelected}))}));
 measurementStep="state-transport";requireOK(last.every(x=>!x.heartbeatError&&!x.disconnected&&x.captureAttempts===0&&x.pairs.length>0&&x.pairs.every(p=>p.remoteLoopback===true)),"actual connection/state/no device access/literal SFU remote address");
 measurementStep="audio-rtp";requireOK(deltas.every(x=>x.audioPackets>0&&x.audioOutBytes>0),"actual flowing audio RTP both directions");
 decodeDiagnostic=deltas.map(x=>({streams:x.decodedAudioStreams,samples:x.decodedAudioSamples,seconds:x.decodedAudioSeconds,energy:x.decodedAudioEnergy,packets:x.audioPackets}));
 measurementStep="audio-decode";requireOK(deltas.every(x=>x.decodedAudioStreams>=count-1&&x.decodedAudioSamples>0&&x.decodedAudioSeconds>0&&x.decodedAudioEnergy>0),"actual nonzero audio decode for each subscribed stream");
 console.log("MESSENGER_MEDIA_AUDIO_DECODE "+JSON.stringify(decodeDiagnostic));
 measurementStep="video-decode";if(mode==="av")requireOK(deltas.every(x=>x.videoFrames>0&&x.videoInBytes>0&&x.videoOutBytes>0),"actual flowing video decoded");
 measurementStep="relay-transport";if(forceRelay&&!natMode)requireOK(last.every(x=>x.pairs.every(p=>p.local==="relay")),"forced relay selected candidate required");
 measurementStep="nat-transport";if(natMode){requireOK(last.every(x=>x.pairs.every(p=>natSelectedTransportMatches(p,natMode))),"exact NAT selected media transport required");console.log("MESSENGER_MEDIA_NAT_TRANSPORT "+JSON.stringify(natTransportDiagnostic));}
 const sum=k=>deltas.reduce((n,x)=>n+x[k],0),kbps=k=>sum(k)*8/elapsed;
 const selected={};for(const x of last)for(const p of x.pairs){const key=p.local+"/"+p.remote+"/"+p.protocol;selected[key]=(selected[key]||0)+1;}
 report={peers:count,mode,forcedRelay:forceRelay,natMode:natMode||undefined,measurementSeconds:elapsed/1000,textProbeBaseline:baselineText,textProbeDuringMedia:activeText,joinMs:summarize(joins.map(x=>x.joinMs)),audioInKbps:kbps("audioInBytes"),audioOutKbps:kbps("audioOutBytes"),videoInKbps:kbps("videoInBytes"),videoOutKbps:kbps("videoOutBytes"),audioReceivedPackets:sum("audioPackets"),decodedAudioStreams:sum("decodedAudioStreams"),decodedAudioSamples:sum("decodedAudioSamples"),decodedAudioSeconds:sum("decodedAudioSeconds"),decodedAudioEnergy:sum("decodedAudioEnergy"),videoDecodedFrames:sum("videoFrames"),videoDroppedFrames:sum("droppedFrames"),receivedPackets:sum("receivedPackets"),lostPackets:sum("lostPackets"),counterResets:sum("counterResets"),newStreams:sum("newStreams"),packetLossPercent:(sum("lostPackets")/(sum("receivedPackets")+sum("lostPackets")))*100,jitterMs:summarize(deltas.flatMap(x=>x.jitterMs)),selectedPairRttMs:summarize(deltas.flatMap(x=>x.rttMs)),selectedPairs:selected};
 measurementStep=undefined;stage="synthetic onset latency (not real microphone-to-speaker)";
 onsetStep="arm-receiver";await peer.page.evaluate(id=>mediaFixture.armProbe(id),ownerID);
 onsetStep="pulse-publisher";const publisher=await owner.page.evaluate(()=>mediaFixture.pulse());
 onsetStep="collect-receiver";const receiver=await peer.page.evaluate(()=>mediaFixture.endProbe());
 onsetStep="restore-publisher";await owner.page.evaluate(()=>mediaFixture.restoreTone());
 onsetStep="three-observations";requireOK(receiver!==null,"probe receiver missing");onsetDiagnostic=onsetEvidence(publisher,receiver);
 const latency=publisher.marks.map(m=>{const h=receiver.hits.find(x=>x>=m&&x<m+700);return h===undefined?null:h-m;}).filter(Number.isFinite);
 requireOK(latency.length===3&&latency.every(x=>x>=0),"synthetic tone onset observations");report.syntheticToneOnsetMs=summarize(latency);
 console.log("MESSENGER_MEDIA_ONSET_DIAGNOSTIC "+JSON.stringify(onsetDiagnostic));onsetStep=undefined;
 stage="actual admin moderation and revocation";
 moderationStep="nonmanager-denied";moderationEvidence.nonmanager=httpStatus(await peer.page.evaluate(({channel,account})=>mediaFixture.moderate(channel,account,true),{channel,account:owner.accountId}));requireOK(moderationEvidence.nonmanager===404,"nonmanager moderation denied");
 moderationStep="manager-mute";moderationEvidence.managerMute=httpStatus(await owner.page.evaluate(({channel,account})=>mediaFixture.moderate(channel,account,true),{channel,account:peer.accountId}));requireOK(moderationEvidence.managerMute===204,"moderation accepted");
 // A malicious/modified target does not comply with a local mute button.
 // Assert actual server-side mute is visible to the other SDK participant.
 moderationStep="remote-mute";await waitFor(async()=>{const list=await owner.page.evaluate(()=>mediaFixture.remoteState());const m=list.find(x=>x.participant===peerID&&x.source==="microphone");moderationEvidence.remoteMic=!m?"absent":m.muted?"muted":"live";return !m||m.muted;},"remote microphone administratively muted");
 moderationStep="stop-source";await peer.page.evaluate(()=>mediaFixture.stopSource("microphone"));
 // The manager's successful SFU RPC does not synchronously update the SDK
 // participant's cached permissions. Observe the actual denial first, then
 // issue exactly one rogue publication under that permission.
 async function micPair(){const [local,remote]=await Promise.all([peer.page.evaluate(()=>mediaFixture.localMicState()),owner.page.evaluate(id=>mediaFixture.remoteMicState(id),peerID)]);return {local,remote};}
 moderationStep="mute-permission-ack";let deniedBaseline;
 await waitFor(async()=>{const {local,remote}=await micPair();moderationEvidence.muteAck={local,remote};requireOK(local.connected&&remote.connected&&remote.present,"moderated participant still connected");if(local.permission!=="denied"||local.published||remote.published)return false;deniedBaseline={local:local.events,remote:remote.events};return quietMicPair(local,remote,deniedBaseline);},"actual SDK microphone permission denial and unpublish",10000);
 moderationStep="rogue-mic-denied";moderationEvidence.rogue=await peer.page.evaluate(()=>mediaFixture.rogueMicrophone());moderationEvidence.roguePublished=moderationEvidence.rogue.published;requireOK(!moderationEvidence.roguePublished&&moderationEvidence.rogue.denied===true,"SDK explicitly denied re-publish of administratively muted microphone");
 const afterRogue=await micPair();requireOK(afterRogue.local.permission==="denied"&&quietMicPair(afterRogue.local,afterRogue.remote,deniedBaseline),"rogue microphone never published");
 moderationStep="camera-independent";if(mode==="av"){moderationEvidence.cameraLive=(await owner.page.evaluate(()=>mediaFixture.remoteState())).some(x=>x.participant===peerID&&x.source==="camera"&&!x.muted);requireOK(moderationEvidence.cameraLive,"camera independent of microphone moderation");}
 moderationStep="manager-release";moderationEvidence.managerRelease=httpStatus(await owner.page.evaluate(({channel,account})=>mediaFixture.moderate(channel,account,false),{channel,account:peer.accountId}));requireOK(moderationEvidence.managerRelease===204,"release moderation without auto-unmute");
 moderationStep="release-permission-ack";
 await waitFor(async()=>{const {local,remote}=await micPair();moderationEvidence.releaseAck={local,remote};requireOK(quietMicPair(local,remote,deniedBaseline),"no unsolicited microphone during permission transition");return local.permission==="allowed";},"actual SDK microphone permission restored",10000);
 await sleep(350);const released=await micPair();moderationEvidence.releaseQuiet={local:released.local,remote:released.remote};requireOK(released.local.permission==="allowed"&&quietMicPair(released.local,released.remote,deniedBaseline),"permission release did not auto-publish microphone");
 // No retry: only after the actual permitted state, deliberately publish once.
 moderationStep="explicit-republish";moderationEvidence.explicit=await peer.page.evaluate(()=>mediaFixture.publishAudioOnce());requireOK(moderationEvidence.explicit.published===true,"explicit microphone publish succeeded once");await waitFor(async()=>{const {local,remote}=await micPair(),list=await owner.page.evaluate(()=>mediaFixture.remoteState());moderationEvidence.republished=list.some(x=>x.participant===peerID&&x.source==="microphone"&&!x.muted);moderationEvidence.localRepublish=local;return local.connected&&local.permission==="allowed"&&local.published&&local.events===deniedBaseline.local+1&&remote.connected&&remote.present&&remote.published&&remote.events>deniedBaseline.remote&&moderationEvidence.republished;},"explicit republish after moderation release");
 moderationStep="membership-revoke";const revokedAt=performance.now();moderationEvidence.revoke=httpStatus((await req(owner,"/channels/"+channel+"/members/"+peer.accountId,"DELETE")).status());requireOK(moderationEvidence.revoke===204,"membership revoke");
 moderationStep="media-revoke";await waitFor(async()=>{const a=await peer.page.evaluate(()=>mediaFixture.status());const list=await owner.page.evaluate(()=>mediaFixture.remoteState());moderationEvidence.peerStopped=Boolean(a.disconnected||a.heartbeatError);moderationEvidence.peerTracksGone=!list.some(x=>x.participant===peerID);return moderationEvidence.peerStopped&&moderationEvidence.peerTracksGone;},"real media revoke",15000);
 report.revocationObservedMs=performance.now()-revokedAt;
 moderationStep="revoked-presence";moderationEvidence.revokedPresence=httpStatus((await req(peer,"/channels/"+channel+"/voice/presence")).status());requireOK(moderationEvidence.revokedPresence===404,"revoked presence");moderationStep=undefined;
 stage="release all synthetic tracks and voice sessions";cleanupStep="close-participants";
 cleanupDiagnostic=await Promise.all(participants.map(async(a,i)=>{try{return await a.page.evaluate(()=>mediaFixture.close());}catch(error){return{evaluationFailure:failure(error)};}}));
 cleanupStep="verify-local-resources-and-leave";requireOK(cleanupDiagnostic.every((x,i)=>x.problems?.length===0&&x.leaveStatus===(i===1?404:204)&&x.localTracks===0&&x.liveSyntheticTracks===0&&x.remoteTracks===0&&x.remoteElements===0&&x.openPeerConnections===0&&x.roomDisconnected&&x.audioClosed&&x.probeClosed),"all local resources and exact leave results");
 cleanupStep="verify-final-presence";
 const finalPresence=await owner.page.evaluate(c=>mediaFixture.presence(c),channel);finalPresenceDiagnostic={valid:Array.isArray(finalPresence.participants),count:finalPresence.participants?.length,connected:finalPresence.participants?.filter(x=>x.connected).length};requireOK(finalPresenceDiagnostic.valid&&finalPresenceDiagnostic.count===0&&finalPresenceDiagnostic.connected===0,"all media sessions released");
 cleanupStep="verify-browser-errors";requireOK(errors===0,"browser page errors");cleanupStep=undefined;report.errors=0;report.scope="real isolated gateway and pinned SFU/SDK with generated Web Audio oscillator and canvas tracks; not real mic/camera/display, not native or VPS acceptance";
 console.log("MESSENGER_MEDIA_REPORT "+JSON.stringify(report));
}catch(error){
 // Fail with a fixed stage label only; exception stack or browser Call Log
 // can include ephemeral JWT/signal URLs, so never print raw error.
 console.error("FAIL isolated synthetic media stage: "+stage);
 if(measurementStep)console.error("MESSENGER_MEDIA_MEASUREMENT_FAILURE "+JSON.stringify({step:measurementStep,evidence:measurementDiagnostic,failure:failure(error)}));
 if(stage==="actual SDK remote audio playback consumers")console.error("MESSENGER_MEDIA_AUDIO_CONSUMERS "+JSON.stringify(playbackDiagnostic));
 if(stage==="measure actual RTP and selected ICE transport"&&decodeDiagnostic)console.error("MESSENGER_MEDIA_AUDIO_DECODE "+JSON.stringify(decodeDiagnostic));
 if(moderationStep)console.error("MESSENGER_MEDIA_MODERATION_FAILURE "+JSON.stringify({step:moderationStep,evidence:moderationEvidence,failure:failure(error)}));
 if(natTransportDiagnostic&&stage==="measure actual RTP and selected ICE transport")console.error("MESSENGER_MEDIA_NAT_TRANSPORT "+JSON.stringify(natTransportDiagnostic));
 if(cleanupStep)console.error("MESSENGER_MEDIA_CLEANUP "+JSON.stringify({step:cleanupStep,actors:cleanupDiagnostic,presence:finalPresenceDiagnostic,errors,pageErrors,failure:failure(error)}));
 if(onsetStep)console.error("MESSENGER_MEDIA_ONSET_FAILURE "+JSON.stringify({step:onsetStep,priorRTPEvidence:report,onset:onsetDiagnostic}));
 if(joinActor){
  // DevTools handshake events can be dispatched after the socket close.
  await sleep(250);
  let browserState;try{browserState=browserDiagnostic(await Promise.race([joinActor.page.evaluate(()=>mediaFixture.diagnostic()),sleep(1500).then(()=>null)]));}catch{/* No raw error. */}
  console.error("MESSENGER_MEDIA_JOIN_DIAGNOSTIC "+JSON.stringify({browser:browserState,wire:joinActor.wire,frames:joinActor.frames,cdpReady:joinActor.cdpReady,expectedStatus,actualStatus,presenceCount:Number.isInteger(presenceCount)&&presenceCount>=0&&presenceCount<=count?presenceCount:undefined}));
 }
 process.exitCode=1;
}finally{
 for(const a of actors){try{await a.page.evaluate(()=>mediaFixture.close());}catch{}try{await a.ctx.close();}catch{}}
 if(browser)await browser.close();
}
