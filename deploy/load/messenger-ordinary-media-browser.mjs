// Hosted isolated HTTPS ordinary audio; no ignored certificate errors, real
// devices, fake API, public endpoints or broad fixture-only voice provider.
import fs from "node:fs";import net from "node:net";import https from "node:https";import path from "node:path";import os from "node:os";
import {spawnSync} from "node:child_process";import {createRequire} from "node:module";import {fileURLToPath} from "node:url";
import {chromium} from "playwright-core";
import {verifyNamespace} from "./messenger-media-netns.mjs";
import {privateIPv4} from "./messenger-media-topology.mjs";
import {installFixtureICEGuard} from "./messenger-media-ice-policy.mjs";
import {failure,httpStatus,socketFailure,browserDiagnostic,wireRoute,handshakeEvidence} from "./messenger-media-diagnostics.mjs";
import {samplesDelta,onsetEvidence} from "./messenger-media-metrics.mjs";
const ok=(v,label)=>{if(!v)throw Error(label);};const origin="https://127.0.0.1:19443",sleep=ms=>new Promise(r=>setTimeout(r,ms));
function routes(v){const r=spawnSync("ip",["-j",v,"route","show","default"],{encoding:"utf8",timeout:2000,maxBuffer:16384});ok(r.status===0,"routes");return JSON.parse(r.stdout);}
async function waitFor(fn,tag){for(let i=0;i<150;i++){if(await fn())return;await sleep(150);}throw Error(tag);}
const untrusted=new Set(["SELF_SIGNED_CERT_IN_CHAIN","UNABLE_TO_VERIFY_LEAF_SIGNATURE","UNABLE_TO_GET_ISSUER_CERT_LOCALLY","DEPTH_ZERO_SELF_SIGNED_CERT","CERT_UNTRUSTED"]);
const netCategories=new Set(["ERR_CERT_AUTHORITY_INVALID","ERR_CERT_COMMON_NAME_INVALID","ERR_CERT_DATE_INVALID","ERR_SSL_PROTOCOL_ERROR","ERR_SSL_UNRECOGNIZED_NAME_ALERT","ERR_CONNECTION_RESET","ERR_CONNECTION_REFUSED","ERR_CONNECTION_CLOSED","ERR_EMPTY_RESPONSE","ERR_FAILED","ERR_BLOCKED_BY_CLIENT","ERR_TIMED_OUT","ERR_HTTP2_PROTOCOL_ERROR"]);
const fixedAuthLabels=new Set(["gateway-trusted-https","secure-loopback-origin","synthetic-cookie-shape","bundle-initialized","distinct-users","voice-disabled","tls-untrusted-denied","tls-trusted-ready","fixture-ca-boundary","legacy-cookie-denied"]);
function tlsReady(ca){return new Promise(resolve=>{let done=false;const finish=value=>{if(done)return;done=true;clearTimeout(timer);request.destroy();resolve(value);};const request=https.get({hostname:"127.0.0.1",port:19443,path:"/readyz",rejectUnauthorized:true,agent:false,...(ca?{ca}: {})},res=>{const authorized=res.socket?.authorized===true;let bytes=0,text="";res.on("data",chunk=>{bytes+=chunk.length;if(bytes>64){finish({category:"body-bound"});return;}text+=chunk;});res.on("end",()=>finish({category:!authorized?"unauthorized-tls":res.statusCode===200&&text==="ready\n"?"ready":"http-response",status:httpStatus(res.statusCode)}));res.on("error",()=>finish({category:"response-error"}));});const timer=setTimeout(()=>finish({category:"timeout"}),3000);request.on("error",e=>finish({category:untrusted.has(e.code)?"untrusted-ca-denied":netCategories.has(e.code)?e.code:["ECONNRESET","ECONNREFUSED","ERR_TLS_CERT_ALTNAME_INVALID","ERR_SSL_TLSV1_ALERT_INTERNAL_ERROR","ERR_SSL_TLSV1_UNRECOGNIZED_NAME"].includes(e.code)?e.code:"tls-error"}));});}
function classify(error){const message=typeof error?.message==="string"?error.message.slice(0,2000):"";if(fixedAuthLabels.has(message))return message;for(const m of message.matchAll(/(?:net::)?(ERR_[A-Z0-9_]+)/g)){if(netCategories.has(m[1]))return m[1];}if(message.includes("voice-disabled"))return "voice-disabled";return failure(error).kind;}
function safeBoolShape(value,keys){return Object.fromEntries(keys.map(k=>[k,typeof value?.[k]==="boolean"?value[k]:undefined]));}
function safeJoinEvidence(value){return{...browserDiagnostic(value),grantShape:safeBoolShape(value?.join?.grantShape,["channelMatch","accountMatch","muted","tokenString","ordinaryAudioPolicy"]),signalShape:safeBoolShape(value?.join?.signalShape,["expectedProtocol","hostMatch","pathMatch","noUserInfo","noFragment","noQuery"])};}
let stage="boundary",server,browser,actors=[],sockets=new Set(),actorOrdinal=0,auth={},legacyCookieDenied=false,joinActor;
try{
 ok(process.platform==="linux"&&process.env.GITHUB_ACTIONS==="true"&&process.env.RUNNER_ENVIRONMENT==="github-hosted"&&process.env.PHARA_ORDINARY_MEDIA_SYNTHETIC==="1","hosted-only");
 const addresses=(process.env.PHARA_MEDIA_NETNS_IPS||"").split(" "),target=process.env.PHARA_MEDIA_CADDY_IP;
 verifyNamespace({uid:process.getuid(),gid:process.getgid(),expectedUid:Number(process.env.PHARA_MEDIA_NETNS_UID),expectedGid:Number(process.env.PHARA_MEDIA_NETNS_GID),namespace:fs.readlinkSync("/proc/self/ns/net"),hostNamespace:process.env.PHARA_MEDIA_HOST_NETNS,expectedNamespace:process.env.PHARA_MEDIA_EXPECTED_NETNS,status:fs.readFileSync("/proc/self/status","utf8"),interfaces:os.networkInterfaces(),expectedAddresses:addresses,routes4:routes("-4"),routes6:routes("-6")});
 ok(privateIPv4(target)&&!addresses.includes(target),"gateway-boundary");
 const home=process.env.PHARA_ORDINARY_MEDIA_HOME;ok(/^\/tmp\/phara-ordinary-media\.[A-Za-z0-9]{8}\/browser-home$/.test(home)&&fs.statSync(home).uid===process.getuid(),"synthetic-home");process.env.HOME=home;process.env.XDG_CONFIG_HOME=home+"/.config";process.env.XDG_DATA_HOME=home+"/.local/share";
 const tokens=JSON.parse(process.env.PHARA_MEDIA_TOKENS_JSON||"[]");ok(Array.isArray(tokens)&&tokens.length===3&&new Set(tokens).size===3&&tokens.every(x=>typeof x==="string"&&/^[A-Za-z0-9_-]{43}$/.test(x)),"synthetic-sessions");delete process.env.PHARA_MEDIA_TOKENS_JSON;
 // Exact namespace-local TLS byte bridge only. Caddy terminates with the
 // fixture CA trusted only inside isolated browser NSS, not host trust.
 server=net.createServer(client=>{const upstream=net.createConnection({host:target,port:19443,family:4});sockets.add(client);sockets.add(upstream);const close=()=>{client.destroy();upstream.destroy();sockets.delete(client);sockets.delete(upstream);};client.on("error",close);upstream.on("error",close);client.on("close",close);upstream.on("close",close);client.pipe(upstream);upstream.pipe(client);});await new Promise((resolve,reject)=>{server.once("error",reject);server.listen(19443,"127.0.0.1",resolve);});
 stage="tls-untrusted-negative";const caPath=path.join(path.dirname(home),"ca.crt");ok(fs.realpathSync(caPath)===caPath&&fs.lstatSync(caPath).isFile()&&fs.statSync(caPath).size>0&&fs.statSync(caPath).size<=16384,"fixture-ca-boundary");const ca=fs.readFileSync(caPath);
 const negative=await tlsReady();auth.untrustedTLS=negative.category;ok(negative.category==="untrusted-ca-denied","tls-untrusted-denied");
 stage="tls-trusted-ready";const positive=await tlsReady(ca);auth.trustedTLS=positive.category;auth.trustedTLSStatus=positive.status;ok(positive.category==="ready","tls-trusted-ready");console.log("PASS actual loopback HTTPS certificate trust and untrusted CA rejection");
 stage="bundle";const requireWeb=createRequire(new URL("../../web/package.json",import.meta.url));const bundle=await requireWeb("esbuild").build({entryPoints:[fileURLToPath(new URL("./messenger-media-peer.mjs",import.meta.url))],nodePaths:[fileURLToPath(new URL("../../web/node_modules/",import.meta.url))],bundle:true,format:"iife",write:false,platform:"browser"});
 stage="browser-launch";browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true,args:["--no-proxy-server","--mute-audio","--autoplay-policy=no-user-gesture-required","--disable-background-timer-throttling","--disable-renderer-backgrounding"]});
 for(const token of tokens){
  actorOrdinal++;const evidence={};auth=evidence;stage="auth-context";const ctx=await browser.newContext({serviceWorkers:"block",permissions:[],ignoreHTTPSErrors:false});const page=await ctx.newPage();const wire=[];const actor={ctx,page,evidence,wire,ordinal:actorOrdinal};actors.push(actor);
  const record=event=>{if(wire.length<48)wire.push(event);};
  page.on("response",response=>{try{const route=wireRoute(response.url(),origin),code=httpStatus(response.status());if(route)record({kind:"http",...route,status:code});const u=new URL(response.url());if(u.origin!==origin)return;if(u.pathname==="/readyz")evidence.readyStatus=code;else if(u.pathname==="/api/messenger/v1/session")evidence.sessionStatus=code;else if(u.pathname==="/api/messenger/v1/voice/status")evidence.voiceStatus=code;}catch{}});
  page.on("requestfailed",request=>{const route=wireRoute(request.url(),origin),safe=socketFailure(request.failure()?.errorText,true);if(safe&&safe.category!=="other")evidence.networkCategory=safe.category;if(route)record({kind:"request-failed",...route,...safe});});
  page.on("websocket",socket=>{const route=wireRoute(socket.url(),origin);if(route){record({kind:"socket-created",...route});socket.on("socketerror",error=>record({kind:"socket-error",...route,...socketFailure(error,true)}));}});
  try{const cdp=await ctx.newCDPSession(page),pending=new Map();await cdp.send("Network.enable");evidence.cdpReady=true;
   cdp.on("Network.webSocketCreated",e=>{const route=wireRoute(e.url,origin);if(route&&pending.size<16)pending.set(e.requestId,route);});
   cdp.on("Network.webSocketWillSendHandshakeRequest",e=>{const route=pending.get(e.requestId);if(route)record({kind:"handshake-sent",...route,...handshakeEvidence(e.request?.headers,origin)});});
   cdp.on("Network.webSocketHandshakeResponseReceived",e=>{const route=pending.get(e.requestId);if(route)record({kind:"handshake-response",...route,status:httpStatus(e.response?.status)});});
   cdp.on("Network.webSocketFrameError",e=>{const route=pending.get(e.requestId);if(route)record({kind:"socket-frame-error",...route,...socketFailure(e.errorMessage,true)});});
  }catch{evidence.cdpReady=false;}
  stage="auth-cookie";
  // Ordinary HTTPS auth uses the exact __Host- cookie; the old HTTP
  // fixture's unprefixed cookie is intentionally rejected by the product.
  const cookie=name=>({name,value:token,url:origin,httpOnly:true,secure:true,sameSite:"Strict"});
  const installSecureCookie=async()=>{await ctx.addCookies([cookie("__Host-phara_session")]);const jar=await ctx.cookies(origin);auth.cookieShape=jar.filter(c=>c.name==="__Host-phara_session"&&c.value===token&&c.domain==="127.0.0.1"&&c.path==="/"&&c.secure&&c.httpOnly&&c.sameSite==="Strict").length===1&&!jar.some(c=>c.name==="phara_session");ok(auth.cookieShape,"synthetic-cookie-shape");};
  await installSecureCookie();
  stage="auth-browser-guards";await page.addInitScript(installFixtureICEGuard,false);await page.addInitScript(()=>{window.__fixtureCaptureAttempts=0;for(const k of ["getUserMedia","getDisplayMedia"])if(typeof navigator.mediaDevices?.[k]==="function")Object.defineProperty(navigator.mediaDevices,k,{configurable:true,value:()=>{window.__fixtureCaptureAttempts++;return Promise.reject(Error("real-device-forbidden"));}});});await ctx.route("**/*",route=>new URL(route.request().url()).origin===origin?route.continue():route.abort());
  stage="auth-https-document";const doc=await page.goto(origin+"/readyz");auth.readyStatus=httpStatus(doc?.status());ok(doc?.status()===200&&page.url()===origin+"/readyz"&&(await doc.text())==="ready\n","gateway-trusted-https");auth.secureOrigin=await page.evaluate(()=>window.isSecureContext===true&&location.origin==="https://127.0.0.1:19443");ok(auth.secureOrigin,"secure-loopback-origin");
  if(actorOrdinal===1){
   stage="auth-legacy-cookie-negative";await ctx.clearCookies();await ctx.addCookies([cookie("phara_session")]);
   const denied=await page.evaluate(async()=>{const r=await fetch("/api/messenger/v1/session",{credentials:"same-origin",cache:"no-store",redirect:"error"});return r.status;});
   auth.legacyCookieStatus=httpStatus(denied);ok(denied===401,"legacy-cookie-denied");legacyCookieDenied=true;
   await ctx.clearCookies();await installSecureCookie();
  }
  stage="auth-bundle";await page.evaluate(bundle.outputFiles[0].text);await page.waitForFunction(()=>!!window.mediaFixture);ok(await page.evaluate(()=>typeof mediaFixture.init==="function"),"bundle-initialized");
  stage="auth-real-session-voice-status";actors.at(-1).accountId=(await page.evaluate(()=>mediaFixture.init())).accountId;ok(Number.isSafeInteger(actors.at(-1).accountId)&&actors.at(-1).accountId>0,"distinct-users");
 }
 stage="auth-distinct-accounts";ok(new Set(actors.map(x=>x.accountId)).size===3&&legacyCookieDenied,"distinct-users");console.log("PASS actual ordinary authenticated HTTPS sessions and voice status");const [a,b,x]=actors,base="/api/messenger/v1";
 // Browser-native authenticated requests retain the exact HTTPS trust
 // and host-only session. Playwright's separate Node API HTTP client does
 // not share the isolated Chromium NSS trust database.
 const req=(u,route,method="GET",data)=>u.page.evaluate(async({route,method,data,accountId})=>{const headers={Accept:"application/json","X-Phara-Account":String(accountId)};if(data!==undefined)headers["Content-Type"]="application/json";const r=await fetch(route,{method,headers,credentials:"same-origin",cache:"no-store",redirect:"error",body:data===undefined?undefined:JSON.stringify(data)});return{status:r.status,...(r.status===201?{body:await r.json()}:{})};},{route:base+route,method,data,accountId:u.accountId});
 stage="ordinary-membership";const side=process.env.PHARA_PAIRED_MEDIA_STAGE||"";ok(!side||["old","target"].includes(side),"fixture-side");const created=await req(a,"/channels","POST",{name:"Synthetic ordinary audio"+(side?" "+side:""),kind:"voice",visibility:"private",description:"",emoji:""});ok(created.status===201,"create");const channel=created.body?.id;ok(typeof channel==="string"&&/^[a-f0-9-]{36}$/.test(channel),"channel-id");ok((await req(a,"/channels/"+channel+"/members/"+b.accountId,"PUT",{})).status===204,"member");ok((await req(x,"/channels/"+channel+"/voice/join","POST",{clientId:"a".repeat(32)})).status===404,"outsider-denied");
 stage="ordinary-owner-join";joinActor=a;actorOrdinal=a.ordinal;auth=a.evidence;const one=await a.page.evaluate(c=>mediaFixture.join(c),channel);
 stage="ordinary-peer-join";joinActor=b;actorOrdinal=b.ordinal;auth=b.evidence;const two=await b.page.evaluate(c=>mediaFixture.join(c),channel);
 stage="ordinary-connected-presence";joinActor=a;actorOrdinal=a.ordinal;auth=a.evidence;ok(one.participantId!==two.participantId,"distinct-sfu-ids");await waitFor(async()=>((await a.page.evaluate(c=>mediaFixture.presence(c),channel)).participants||[]).filter(p=>p.connected).length===2,"connected-presence");
 stage="ordinary-wrong-nonce";ok(await a.page.evaluate(()=>mediaFixture.validateWithNonce("d".repeat(32)))===404,"wrong-nonce-denied");joinActor=undefined;
 console.log("PASS ordinary real owner/peer SFU joins, connected presence and wrong nonce denial");
 stage="generated-audio";await Promise.all([a,b].map(u=>u.page.evaluate(()=>mediaFixture.publishAudio())));await waitFor(async()=>{const v=await Promise.all([a,b].map(u=>u.page.evaluate(()=>mediaFixture.remoteState())));return v.every(s=>s.some(t=>t.source==="microphone"&&t.playbackReady===true));},"remote-playback");
 stage="actual-rtp-and-decode";await sleep(2000);const first=await Promise.all([a,b].map(u=>u.page.evaluate(()=>mediaFixture.stats()))),start=performance.now();await sleep(5000);const last=await Promise.all([a,b].map(u=>u.page.evaluate(()=>mediaFixture.stats()))),d=last.map((s,i)=>samplesDelta(first[i],s,performance.now()-start));ok(last.every(s=>!s.heartbeatError&&!s.disconnected&&s.captureAttempts===0&&s.pairs.length>0&&s.pairs.every(p=>p.remoteLoopback===true)),"selected-literal-loopback");ok(d.every(k=>k.audioPackets>0&&k.audioOutBytes>0&&k.decodedAudioStreams>=1&&k.decodedAudioSamples>0&&k.decodedAudioEnergy>0),"actual-audio-decode");
 stage="actual-tone-onsets";await b.page.evaluate(id=>mediaFixture.armProbe(id),one.participantId);const sent=await a.page.evaluate(()=>mediaFixture.pulse()),received=await b.page.evaluate(()=>mediaFixture.endProbe());await a.page.evaluate(()=>mediaFixture.restoreTone());const onset=onsetEvidence(sent,received);ok(onset.windows.length===3&&onset.windows.every(w=>w.onsetOffsetsMs.length>0),"three-tone-onsets");
 stage="no-turn-no-devices";const ice=await Promise.all([a,b].map(u=>u.page.evaluate(()=>mediaFixture.diagnostic().ice)));ok(ice.every(i=>i&&i.turnURLs===0&&i.stunURLs===0&&i.serverRejects===0&&i.candidateRejects===0),"direct-only-ice");
 stage="cleanup";await Promise.all([a,b].map(u=>u.page.evaluate(()=>mediaFixture.close())));await waitFor(async()=>((await a.page.evaluate(c=>mediaFixture.presence(c),channel)).participants||[]).length===0,"session-cleanup");
 console.log(JSON.stringify({ordinary:true,https:true,authenticatedDistinctAccounts:3,legacyCookieDenied,outsiderDenied:true,wrongNonceDenied:true,audioPackets:d.map(x=>x.audioPackets),decodedAudioSamples:d.map(x=>x.decodedAudioSamples),toneOnsets:3,deviceCaptureAttempts:0}));
}catch(error){
 // Diagnostic-only: fixed, bounded route/status/shape evidence from the
 // actual actor(s), not last-authenticated outsider or arbitrary SDK text.
 const selected=joinActor?[joinActor]:actors.slice(0,2);const join=[];
 for(const a of selected){let value;try{value=await Promise.race([a.page.evaluate(()=>window.mediaFixture?.diagnostic()),sleep(1000).then(()=>undefined)]);}catch{}join.push({actor:a.ordinal,wire:a.wire.slice(-24),diagnostic:value?safeJoinEvidence(value):undefined});}
 console.error("Ordinary synthetic audio failed "+JSON.stringify({stage,actor:joinActor?.ordinal??actorOrdinal,category:classify(error),...auth,join}));process.exitCode=1;
}
finally{for(const a of actors)try{await a.ctx.close();}catch{}if(browser)await browser.close();for(const s of sockets)s.destroy();if(server)await new Promise(r=>server.close(r));}
