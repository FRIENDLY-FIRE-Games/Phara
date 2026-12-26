// Real isolated gateway + pinned LiveKit SDK + generated media; no API/WS
// mocks. Only the harness document/script are intercepted.
import {createRequire} from "node:module";
import {randomUUID} from "node:crypto";
import {fileURLToPath} from "node:url";
import {chromium} from "playwright-core";
import {summarize,samplesDelta} from "./messenger-media-metrics.mjs";

const origin=process.env.PHARA_MEDIA_TEST_URL;
if(process.env.GITHUB_ACTIONS!=="true"||process.env.PHARA_MEDIA_COMPOSE_FIXTURE!=="1"||origin!=="http://127.0.0.1:19081")throw Error("explicit isolated Compose media fixture required");
const count=Number(process.env.PHARA_MEDIA_PEERS||2),mode=process.env.PHARA_MEDIA_MODE||"audio",seconds=Number(process.env.PHARA_MEDIA_SECONDS||10),forceRelay=process.env.PHARA_MEDIA_FORCE_RELAY==="1";
if(!Number.isInteger(count)||count<2||count>8||!["audio","av"].includes(mode)||!Number.isInteger(seconds)||seconds<1||seconds>60)throw Error("invalid bounded media fixture settings");
let tokens=[];try{tokens=JSON.parse(process.env.PHARA_MEDIA_TOKENS_JSON||"[]");}catch{throw Error("invalid fixture credential set");}
if(!Array.isArray(tokens)||tokens.length!==count+1||!tokens.every(t=>typeof t==="string"&&/^[A-Za-z0-9_-]{43}$/.test(t))||new Set(tokens).size!==tokens.length)throw Error("unique synthetic fixture tokens required");
const requireWeb=createRequire(new URL("../../web/package.json",import.meta.url));
const {build}=requireWeb("esbuild");
const bundle=await build({entryPoints:[fileURLToPath(new URL("./messenger-media-peer.mjs",import.meta.url))],nodePaths:[fileURLToPath(new URL("../../web/node_modules/",import.meta.url))],bundle:true,format:"iife",write:false,platform:"browser"});
const script=bundle.outputFiles[0].text;
const requireOK=(condition,label)=>{if(!condition)throw Error(label);};
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
async function waitFor(fn,label,ms=20000){const end=Date.now()+ms;while(Date.now()<end){if(await fn())return;await sleep(150);}throw Error(label);}
let stage="browser launch",browser,actors=[],errors=0,report={};
try{
 browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true,args:["--mute-audio","--autoplay-policy=no-user-gesture-required","--disable-background-timer-throttling","--disable-renderer-backgrounding","--disable-backgrounding-occluded-windows"]});
 async function actor(token){
  const ctx=await browser.newContext({viewport:{width:640,height:480},serviceWorkers:"block",permissions:[]});await ctx.addCookies([{name:"phara_session",value:token,url:origin,httpOnly:true,sameSite:"Strict"}]);
  const page=await ctx.newPage();page.on("pageerror",()=>errors++);page.setDefaultTimeout(20000);
  await page.addInitScript(({forceRelay})=>{
   window.__fixtureCaptureAttempts=0;const media=navigator.mediaDevices;if(media){for(const k of ["getUserMedia","getDisplayMedia"])if(typeof media[k]==="function")Object.defineProperty(media,k,{configurable:true,value:()=>{window.__fixtureCaptureAttempts++;return Promise.reject(new Error("real-device-capture-forbidden"));}});}
   const Native=window.RTCPeerConnection;window.__fixtureRTC=[];
   window.RTCPeerConnection=new Proxy(Native,{construct(target,args){const config=args[0]||{};const pc=Reflect.construct(target,[forceRelay?{...config,iceTransportPolicy:"relay"}:config]);window.__fixtureRTC.push(pc);
    if(forceRelay){const original=pc.setConfiguration.bind(pc);pc.setConfiguration=c=>original({...c,iceTransportPolicy:"relay"});}return pc;}});
  },{forceRelay});
  await ctx.route("**/*",route=>{const url=new URL(route.request().url());if(url.origin!==origin)return route.abort();if(url.pathname==="/__media_fixture__")return route.fulfill({contentType:"text/html",body:'<!doctype html><meta charset="utf-8"><title>Synthetic fixture</title><script src="/__media_fixture__.js"></script>'});if(url.pathname==="/__media_fixture__.js")return route.fulfill({contentType:"text/javascript",body:script});return route.continue();});
  await page.goto(origin+"/__media_fixture__");await page.waitForFunction(()=>!!window.mediaFixture);
  const identity=await page.evaluate(()=>mediaFixture.init());return{ctx,page,accountId:identity.accountId};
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
 stage="join via actual gateway/signalling";
 const joins=[await owner.page.evaluate(channel=>mediaFixture.join(channel),channel)];
 const ownerID=joins[0].participantId;
 requireOK((await req(owner,"/channels/"+channel+"/voice/join","POST",{clientId:"c".repeat(32)})).status()===409,"another tab must not hijack");
 requireOK(await owner.page.evaluate(()=>mediaFixture.validateWithNonce("d".repeat(32)))===404,"bad tab nonce");
 // Cross-account signed grant attempt; secret exists only in temporary test
 // process memory and no URL/credential/error detail is printed.
 const stolen=await owner.page.evaluate(()=>mediaFixture.grantForNegative());
 const probeURL=new URL(origin+base+"/voice/signal/rtc/validate");probeURL.searchParams.set("access_token",stolen.token);probeURL.searchParams.set("phara_client_id",stolen.clientId);
 requireOK((await outsider.page.request.get(probeURL.toString())).status()===404,"wrong account voice grant");
 stolen.token="";stolen.clientId="";probeURL.search="";
 for(const a of participants.slice(1))joins.push(await a.page.evaluate(channel=>mediaFixture.join(channel),channel));const peerID=joins[1].participantId;
 if(count===8){requireOK((await req(owner,"/channels/"+channel+"/members/"+outsider.accountId,"PUT",{})).status()===204,"invite capacity check");requireOK((await req(outsider,"/channels/"+channel+"/voice/join","POST",{clientId:"e".repeat(32)})).status()===429,"room cap rejects ninth participant");requireOK((await req(owner,"/channels/"+channel+"/members/"+outsider.accountId,"DELETE")).status()===204,"remove capacity fixture member");}
 await waitFor(async()=>{const p=await owner.page.evaluate(c=>mediaFixture.presence(c),channel);return p.participants?.filter(x=>x.connected).length===count;},"actual SFU active presence");
 stage="publish synthetic audio/video";
 await Promise.all(participants.map(a=>a.page.evaluate(()=>mediaFixture.publishAudio())));
 if(mode==="av"){await Promise.all(participants.map(a=>a.page.evaluate(()=>mediaFixture.publishVideo("camera"))));await owner.page.evaluate(()=>mediaFixture.publishVideo("screen"));}
 await waitFor(async()=>{
  const all=await Promise.all(participants.map(a=>a.page.evaluate(()=>mediaFixture.remoteState())));
  return all.every((list,i)=>list.filter(x=>x.source==="microphone").length===count-1&&(mode!=="av"||list.filter(x=>x.source==="camera").length===count-1&&(i===0||list.some(x=>x.source==="screen_share"))));
 },"all remote tracks subscribed",25000);
 stage="measure actual RTP and selected ICE transport";
 await sleep(2000);const first=await Promise.all(participants.map(a=>a.page.evaluate(()=>mediaFixture.stats())));const at=performance.now();const [activeText]=await Promise.all([textProbe("media"),sleep(seconds*1000)]);requireOK(activeText.errors===0,"text probe during media failed");
 const last=await Promise.all(participants.map(a=>a.page.evaluate(()=>mediaFixture.stats()))),elapsed=performance.now()-at,deltas=last.map((x,i)=>samplesDelta(first[i],x,elapsed));
 requireOK(last.every(x=>!x.heartbeatError&&!x.disconnected&&x.captureAttempts===0&&x.pairs.length>0),"actual connection/state/no device access");
 requireOK(deltas.every(x=>x.audioPackets>0&&x.audioOutBytes>0),"actual flowing audio RTP both directions");
 if(mode==="av")requireOK(deltas.every(x=>x.videoFrames>0&&x.videoInBytes>0&&x.videoOutBytes>0),"actual flowing video decoded");
 if(forceRelay)requireOK(last.every(x=>x.pairs.every(p=>p.local==="relay")),"forced relay selected candidate required");
 const sum=k=>deltas.reduce((n,x)=>n+x[k],0),kbps=k=>sum(k)*8/elapsed;
 const selected={};for(const x of last)for(const p of x.pairs){const key=p.local+"/"+p.remote+"/"+p.protocol;selected[key]=(selected[key]||0)+1;}
 report={peers:count,mode,forcedRelay:forceRelay,measurementSeconds:elapsed/1000,textProbeBaseline:baselineText,textProbeDuringMedia:activeText,joinMs:summarize(joins.map(x=>x.joinMs)),audioInKbps:kbps("audioInBytes"),audioOutKbps:kbps("audioOutBytes"),videoInKbps:kbps("videoInBytes"),videoOutKbps:kbps("videoOutBytes"),audioReceivedPackets:sum("audioPackets"),videoDecodedFrames:sum("videoFrames"),videoDroppedFrames:sum("droppedFrames"),receivedPackets:sum("receivedPackets"),lostPackets:sum("lostPackets"),counterResets:sum("counterResets"),newStreams:sum("newStreams"),packetLossPercent:(sum("lostPackets")/(sum("receivedPackets")+sum("lostPackets")))*100,jitterMs:summarize(deltas.flatMap(x=>x.jitterMs)),selectedPairRttMs:summarize(deltas.flatMap(x=>x.rttMs)),selectedPairs:selected};
 stage="synthetic onset latency (not real microphone-to-speaker)";
 await peer.page.evaluate(id=>mediaFixture.armProbe(id),ownerID);
 const markers=await owner.page.evaluate(()=>mediaFixture.pulse()),hits=await peer.page.evaluate(()=>mediaFixture.endProbe());
 await owner.page.evaluate(()=>mediaFixture.restoreTone());
 const latency=markers.map(m=>{const h=hits.find(x=>x>=m&&x<m+700);return h===undefined?null:h-m;}).filter(Number.isFinite);
 requireOK(latency.length===3&&latency.every(x=>x>=0),"synthetic tone onset observations");report.syntheticToneOnsetMs=summarize(latency);
 stage="actual admin moderation and revocation";
 requireOK(await peer.page.evaluate(({channel,account})=>mediaFixture.moderate(channel,account,true),{channel,account:owner.accountId})===404,"nonmanager moderation denied");
 requireOK(await owner.page.evaluate(({channel,account})=>mediaFixture.moderate(channel,account,true),{channel,account:peer.accountId})===204,"moderation accepted");
 // A malicious/modified target does not comply with a local mute button.
 // Assert actual server-side mute is visible to the other SDK participant.
 await waitFor(async()=>{const list=await owner.page.evaluate(()=>mediaFixture.remoteState());const m=list.find(x=>x.participant===peerID&&x.source==="microphone");return !m||m.muted;},"remote microphone administratively muted");
 await peer.page.evaluate(()=>mediaFixture.stopSource("microphone"));
 requireOK(!await peer.page.evaluate(()=>mediaFixture.rogueMicrophone()),"server denied re-publish of administratively muted microphone");
 if(mode==="av")requireOK((await owner.page.evaluate(()=>mediaFixture.remoteState())).some(x=>x.participant===peerID&&x.source==="camera"&&!x.muted),"camera independent of microphone moderation");
 requireOK(await owner.page.evaluate(({channel,account})=>mediaFixture.moderate(channel,account,false),{channel,account:peer.accountId})===204,"release moderation without auto-unmute");await peer.page.evaluate(()=>mediaFixture.publishAudio());await waitFor(async()=>{const list=await owner.page.evaluate(()=>mediaFixture.remoteState());return list.some(x=>x.participant===peerID&&x.source==="microphone"&&!x.muted);},"explicit republish after moderation release");
 const revokedAt=performance.now();requireOK((await req(owner,"/channels/"+channel+"/members/"+peer.accountId,"DELETE")).status()===204,"membership revoke");
 await waitFor(async()=>{const a=await peer.page.evaluate(()=>mediaFixture.status());const list=await owner.page.evaluate(()=>mediaFixture.remoteState());return (a.disconnected||a.heartbeatError)&&!list.some(x=>x.participant===peerID);},"real media revoke",15000);
 report.revocationObservedMs=performance.now()-revokedAt;
 requireOK((await req(peer,"/channels/"+channel+"/voice/presence")).status()===404,"revoked presence");
 stage="release all synthetic tracks and voice sessions";await Promise.all(participants.map(a=>a.page.evaluate(()=>mediaFixture.close())));
 const finalPresence=await owner.page.evaluate(c=>mediaFixture.presence(c),channel);requireOK(!finalPresence.participants?.some(x=>x.connected),"all media sessions released");
 requireOK(errors===0,"browser page errors");report.errors=0;report.scope="real isolated gateway and pinned SFU/SDK with generated Web Audio oscillator and canvas tracks; not real mic/camera/display, not native or VPS acceptance";
 console.log("MESSENGER_MEDIA_REPORT "+JSON.stringify(report));
}catch{
 // Fail with a fixed stage label only; exception stack or browser Call Log
 // can include ephemeral JWT/signal URLs, so never print raw error.
 console.error("FAIL isolated synthetic media stage: "+stage);process.exitCode=1;
}finally{
 for(const a of actors){try{await a.page.evaluate(()=>mediaFixture.close());}catch{}try{await a.ctx.close();}catch{}}
 if(browser)await browser.close();
}
