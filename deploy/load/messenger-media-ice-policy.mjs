// Test-only ICE guard for the explicit loopback LiveKit fixture. No production
// transport settings, DNS, ICE policy or browser privacy flags are changed.
export function installFixtureICEGuard(forceRelay){
 const Native=window.RTCPeerConnection;
 const peers=[];
 const diagnostics={peers:0,serverRejects:0,candidateRejects:0,addressMismatch:0};
 window.__fixtureICEDiagnostics=diagnostics;
 const loopback=value=>value==="127.0.0.1"||value==="::1";
 // The fixture only publishes TURN/UDP on 3478; never allow DNS, credentials
 // in URLs, external STUN, TURN/TLS or alternative destinations.
 const allowedServer=value=>typeof value==="string"&&/^(?:stun:127\.0\.0\.1:3478|turn:127\.0\.0\.1:3478(?:\?transport=udp)?)$/.test(value);
 const checkConfig=config=>{
  for(const entry of config?.iceServers||[]){
   const urls=typeof entry.urls==="string"?[entry.urls]:entry.urls;
   if(!Array.isArray(urls)||!urls.length||urls.some(url=>!allowedServer(url))){diagnostics.serverRejects++;throw Error("fixture-ice-server-outside-loopback");}
  }
  return forceRelay?{...(config||{}),iceTransportPolicy:"relay"}:config||{};
 };
 const candidate=value=>{
  if(!value)return;
  const raw=typeof value==="string"?value:value.candidate;
  if(!raw)return;
  const fields=raw.trim().split(/\s+/);
  if(!loopback(typeof value==="object"&&value.address||fields[4])){diagnostics.candidateRejects++;throw Error("fixture-remote-ice-outside-loopback");}
  if(!loopback(fields[4])){diagnostics.addressMismatch++;throw Error("fixture-remote-ice-address-mismatch");}
 };
 window.__fixtureRTC=peers;
 window.RTCPeerConnection=new Proxy(Native,{construct(target,args){
  const pc=Reflect.construct(target,[checkConfig(args[0])]);
  peers.push(pc);diagnostics.peers++;
  const setConfig=pc.setConfiguration.bind(pc);
  pc.setConfiguration=value=>setConfig(checkConfig(value));
  const add=pc.addIceCandidate.bind(pc);
  pc.addIceCandidate=value=>{candidate(value);return add(value);};
  const description=pc.setRemoteDescription.bind(pc);
  pc.setRemoteDescription=value=>{
   for(const line of String(value?.sdp||"").split(/\r?\n/))if(line.startsWith("a=candidate:"))candidate(line.slice(2));
   return description(value);
  };
  return pc;
 }});
}
