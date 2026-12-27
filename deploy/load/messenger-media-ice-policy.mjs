// Test-only ICE guard for the explicit loopback LiveKit fixture. No production
// transport settings, DNS, ICE policy or browser privacy flags are changed.
export function installFixtureICEGuard(input){
 const forceRelay=typeof input==="boolean"?input:input?.forceRelay,nat=typeof input==="object"?input.natMode:"";
 if(nat&&!["direct","udp","tls"].includes(nat))throw Error("invalid-fixture-transport");
 const Native=window.RTCPeerConnection;
 const peers=[];
 const diagnostics={natMode:nat||undefined,peers:0,serverRejects:0,candidateRejects:0,addressMismatch:0,configurations:0,turnURLs:0,stunURLs:0,
  localCandidates:0,localHost:0,localRelay:0,localLoopback:0,localEnd:0,remoteCandidates:0,localDescription:0,localDescriptionOK:0,
  remoteDescription:0,remoteDescriptionOK:0,addRemote:0,addRemoteOK:0,candidateErrors:0,states:[]};
 window.__fixtureICEDiagnostics=diagnostics;
 const loopback=value=>nat?value==="198.18.0.1":value==="127.0.0.1"||value==="::1";
 // The fixture only publishes TURN/UDP on 3478; never allow DNS, credentials
 // in URLs, external STUN, TURN/TLS or alternative destinations.
 const allowedServer=value=>typeof value==="string"&&(nat?/^(?:stun:198\.18\.0\.1:3478|turn:198\.18\.0\.1:3478(?:\?transport=udp)?|turns:turn\.fixture\.invalid:443\?transport=tcp)$/.test(value):/^(?:stun:127\.0\.0\.1:3478|turn:127\.0\.0\.1:3478(?:\?transport=udp)?)$/.test(value));
 const checkConfig=config=>{
  diagnostics.configurations++;
  const selected=[];for(const entry of config?.iceServers||[]){
   const urls=typeof entry.urls==="string"?[entry.urls]:entry.urls;
   if(!Array.isArray(urls)||!urls.length||urls.some(url=>!allowedServer(url))){diagnostics.serverRejects++;throw Error("fixture-ice-server-outside-loopback");}
   for(const url of urls)if(url.startsWith("turn:")||url.startsWith("turns:"))diagnostics.turnURLs++;else diagnostics.stunURLs++;
   if(nat){const kept=urls.filter(url=>nat==="direct"?url.startsWith("stun:"):nat==="udp"?url.startsWith("turn:"):url.startsWith("turns:"));if(kept.length)selected.push({...entry,urls:kept});}
  }
  return nat?{...(config||{}),iceServers:selected,iceTransportPolicy:forceRelay?"relay":"all"}:forceRelay?{...(config||{}),iceTransportPolicy:"relay"}:config||{};
 };
 const candidate=value=>{
  if(!value)return;
  const raw=typeof value==="string"?value:value.candidate;
  if(!raw)return;
  const fields=raw.trim().split(/\s+/);
  if(!loopback(typeof value==="object"&&value.address||fields[4])){diagnostics.candidateRejects++;throw Error("fixture-remote-ice-outside-loopback");}
  if(!loopback(fields[4])){diagnostics.addressMismatch++;throw Error("fixture-remote-ice-address-mismatch");}
  if(nat&&!((fields[2]?.toLowerCase()==="udp"&&fields[5]==="7882")||(fields[2]?.toLowerCase()==="tcp"&&fields[5]==="7881"))){diagnostics.candidateRejects++;throw Error("fixture-remote-ice-port-outside-contract");}
  diagnostics.remoteCandidates++;
 };
 window.__fixtureRTC=peers;
 window.RTCPeerConnection=new Proxy(Native,{construct(target,args){
  const pc=Reflect.construct(target,[checkConfig(args[0])]);
  peers.push(pc);diagnostics.peers++;
  const index=peers.length-1,recordState=()=>{if(index<8)diagnostics.states[index]={connection:pc.connectionState,ice:pc.iceConnectionState,gathering:pc.iceGatheringState,signaling:pc.signalingState};};
  recordState();
  for(const name of ["connectionstatechange","iceconnectionstatechange","icegatheringstatechange","signalingstatechange"])pc.addEventListener?.(name,recordState);
  pc.addEventListener?.("icecandidate",event=>{
   const value=event.candidate;if(!value){diagnostics.localEnd++;return;}
   diagnostics.localCandidates++;
   const fields=String(value.candidate||"").trim().split(/\s+/),kind=value.type||fields[7];
   if(kind==="host")diagnostics.localHost++;if(kind==="relay")diagnostics.localRelay++;
   if(loopback(value.address||fields[4]))diagnostics.localLoopback++;
  });
  pc.addEventListener?.("icecandidateerror",()=>{diagnostics.candidateErrors++;});
  if(typeof pc.setLocalDescription==="function"){const local=pc.setLocalDescription.bind(pc);pc.setLocalDescription=(...args)=>{diagnostics.localDescription++;return Promise.resolve(local(...args)).then(value=>{diagnostics.localDescriptionOK++;return value;});};}
  const setConfig=pc.setConfiguration.bind(pc);
  pc.setConfiguration=value=>setConfig(checkConfig(value));
  const add=pc.addIceCandidate.bind(pc);
  pc.addIceCandidate=value=>{diagnostics.addRemote++;candidate(value);return Promise.resolve(add(value)).then(result=>{diagnostics.addRemoteOK++;return result;});};
  const description=pc.setRemoteDescription.bind(pc);
  pc.setRemoteDescription=value=>{
   diagnostics.remoteDescription++;
   for(const line of String(value?.sdp||"").split(/\r?\n/))if(line.startsWith("a=candidate:"))candidate(line.slice(2));
   return Promise.resolve(description(value)).then(result=>{diagnostics.remoteDescriptionOK++;return result;});
  };
  return pc;
 }});
}
