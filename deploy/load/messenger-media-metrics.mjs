// Pure statistics/fixture protocol helpers: no browser or network.
export const summarize=values=>{const a=values.filter(Number.isFinite).sort((a,b)=>a-b),p=n=>a.length?a[Math.max(0,Math.ceil(a.length*n/100)-1)]:null;return{count:a.length,p50:p(50),p95:p(95),p99:p(99),max:p(100)};};
export function samplesDelta(before,after,elapsed){
 if(!Number.isFinite(elapsed)||elapsed<=0)throw Error("invalid sample interval");
 const prev=new Map(before.streams.map(s=>[s.key,s])),rates={audioInBytes:0,audioOutBytes:0,videoInBytes:0,videoOutBytes:0,audioPackets:0,decodedAudioStreams:0,decodedAudioSamples:0,decodedAudioEnergy:0,decodedAudioSeconds:0,videoFrames:0,droppedFrames:0,lostPackets:0,receivedPackets:0,jitterMs:[],rttMs:[],counterResets:0,newStreams:0};
 for(const s of after.streams){
  const p=prev.get(s.key);if(!p){rates.newStreams++;continue;}
  const d=k=>{const value=(s[k]||0)-(p[k]||0);if(value<0)rates.counterResets++;return Math.max(0,value);};
  if(s.direction==="in"){rates[s.kind+"InBytes"]+=d("bytesReceived");rates.receivedPackets+=d("packetsReceived");rates.lostPackets+=d("packetsLost");if(s.kind==="audio"){rates.audioPackets+=d("packetsReceived");const samples=d("totalSamplesReceived"),duration=d("totalSamplesDuration"),energy=d("totalAudioEnergy");rates.decodedAudioSamples+=samples;rates.decodedAudioSeconds+=duration;rates.decodedAudioEnergy+=energy;if(samples>0&&duration>0&&energy>0)rates.decodedAudioStreams++;}else{rates.videoFrames+=d("framesDecoded");rates.droppedFrames+=d("framesDropped");}if(Number.isFinite(s.jitter))rates.jitterMs.push(s.jitter*1000);}
  else rates[s.kind+"OutBytes"]+=d("bytesSent");
 }
 for(const p of after.pairs)if(Number.isFinite(p.rttMs))rates.rttMs.push(p.rttMs);
 return{...rates,elapsedMs:elapsed};
}
// Chromium may represent a selected TURN-backed connection as a local prflx
// candidate after a hairpin NAT changes its mapped address. libwebrtc retains
// the relay protocol and URL on that candidate and exposes both in RTC stats.
// A plain prflx type is NEVER proof of relay; exact selected-candidate TURN
// metadata is required. Only categorical/boolean evidence crosses the browser.
export function selectedPairEvidence(local,remote,natMode,explicitSelected){
 const type=value=>["host","srflx","prflx","relay"].includes(value)?value:"unknown";
 const protocol=value=>["udp","tcp"].includes(value)?value:"unknown";
 const relayProtocol=local?.relayProtocol===undefined?undefined:["udp","tls","tcp"].includes(local.relayProtocol)?local.relayProtocol:"unknown";
 const address=remote?.address||remote?.ip;
 const relayURL=typeof local?.url==="string"?local.url:"";
 return {local:type(local?.candidateType),remote:type(remote?.candidateType),protocol:protocol(natMode?local?.protocol:local?.protocol||remote?.protocol),remoteProtocol:protocol(remote?.protocol),relayProtocol,
  explicitSelected:explicitSelected===true,remoteLoopback:(natMode?["198.18.0.1"]:["127.0.0.1","::1"]).includes(address),
  remotePortMatch:natMode?((remote?.protocol==="udp"&&remote.port===7882)||(natMode==="direct"&&remote?.protocol==="tcp"&&remote.port===7881)):undefined,
  relayURLPresent:/^turns?:/i.test(relayURL),relayURLMatch:natMode==="udp"?/^turn:198\.18\.0\.1:3478(?:\?transport=udp)?$/.test(relayURL):natMode==="tls"?/^turns:turn\.fixture\.invalid:443\?transport=tcp$/.test(relayURL):undefined};
}
export function natSelectedTransportMatches(pair,mode){
 if(pair.explicitSelected!==true||pair.remoteLoopback!==true||pair.remotePortMatch!==true||pair.remote==="unknown"||pair.protocol!==pair.remoteProtocol)return false;
 if(mode==="direct")return ["host","srflx","prflx"].includes(pair.local)&&["udp","tcp"].includes(pair.protocol)&&pair.relayProtocol===undefined&&pair.relayURLPresent===false;
 return ["udp","tls"].includes(mode)&&["relay","prflx"].includes(pair.local)&&pair.protocol==="udp"&&pair.relayProtocol===mode&&pair.relayURLMatch===true;
}

// RFC 8489 STUN / RFC 8656 TURN Allocate, no authentication, UDP transport.
// This is used only against the explicit loopback synthetic fixture.
export function anonymousAllocate(transaction){
 if(!Buffer.isBuffer(transaction)||transaction.length!==12)throw Error("invalid STUN transaction");
 const out=Buffer.alloc(28);out.writeUInt16BE(0x0003,0);out.writeUInt16BE(8,2);out.writeUInt32BE(0x2112a442,4);transaction.copy(out,8);
 out.writeUInt16BE(0x0019,20);out.writeUInt16BE(4,22);out[24]=17;return out;
}
export function allocationResult(packet,transaction){
 if(!Buffer.isBuffer(packet)||packet.length<20||packet.readUInt32BE(4)!==0x2112a442||!packet.subarray(8,20).equals(transaction))return undefined;
 const length=packet.readUInt16BE(2);if(length%4||20+length>packet.length)return undefined;
 const type=packet.readUInt16BE(0);if(type===0x0103)return{accepted:true};
 if(type!==0x0113)return undefined;
 for(let pos=20;pos+4<=20+length;){
  const tag=packet.readUInt16BE(pos),size=packet.readUInt16BE(pos+2),end=pos+4+size;if(end>20+length)return undefined;
  if(tag===0x0009&&size>=4)return{accepted:false,code:(packet[pos+6]&7)*100+packet[pos+7]};
  pos=end+((4-size%4)%4);
 }
 return undefined;
}

// Aggregate synthetic RMS only; do not emit absolute clock times or raw samples.
export function onsetEvidence(publisher,receiver){
 const {marks,offs}=publisher,{hits,levels}=receiver;
 const levelSummary=(from,to)=>{const a=levels.filter(([t])=>t>=from&&t<to).map(([,v])=>v).filter(Number.isFinite);return{...summarize(a),below:a.filter(x=>x<.009).length,above:a.filter(x=>x>.018).length};};
 const clock=x=>({wallMs:x.wallMs,audioMs:x.audioMs,running:x.running,track:x.track});
 const delta={};for(const k of ["totalAudioEnergy","totalSamplesDuration","concealedSamples","silentConcealedSamples"])if(Number.isFinite(receiver.before[k])&&Number.isFinite(receiver.after[k]))delta[k]=receiver.after[k]-receiver.before[k];
 const gaps=levels.slice(1).map(([t],i)=>t-levels[i][0]);
 return{publisher:clock(publisher),receiver:clock(receiver),receivedAudioDelta:delta,timerGapsMs:summarize(gaps),samples:levelSummary(-Infinity,Infinity),beforeFirst:levelSummary(-Infinity,marks[0]),windows:marks.map((m,i)=>({pulseMs:offs[i]-m,onsetOffsetsMs:hits.filter(t=>t>=m&&t<m+700).map(t=>t-m).slice(0,16),levels:levelSummary(m,m+700),quiet:levelSummary(m+700,marks[i+1]??Infinity)})),hits:Math.min(hits.length,1024)};
}
