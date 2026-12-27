import test from "node:test";
import assert from "node:assert/strict";
import {anonymousAllocate,allocationResult,samplesDelta,summarize,onsetEvidence,selectedPairEvidence,natSelectedTransportMatches} from "./messenger-media-metrics.mjs";
test("nearest rank latency, empty and invalid samples",()=>{assert.deepEqual(summarize([5,1,3,NaN]),{count:3,p50:3,p95:5,p99:5,max:5});assert.equal(summarize([]).p95,null);});
test("RTP counter deltas, units, reset/new track detection",()=>{
 const before={streams:[{key:"a",direction:"in",kind:"audio",bytesReceived:10,packetsReceived:3,packetsLost:2}],pairs:[]};
 const after={streams:[{key:"a",direction:"in",kind:"audio",bytesReceived:410,packetsReceived:13,packetsLost:1,jitter:.02},{key:"b",direction:"out",kind:"video",bytesSent:999}],pairs:[{rttMs:15}]};
 const r=samplesDelta(before,after,1000);assert.equal(r.audioInBytes,400);assert.equal(r.audioPackets,10);assert.equal(r.lostPackets,0);assert.equal(r.counterResets,1);assert.equal(r.newStreams,1);assert.deepEqual(r.jitterMs,[20]);assert.deepEqual(r.rttMs,[15]);
});
test("TURN allocate packet, transaction match, denial vs anonymous success",()=>{
 const tx=Buffer.alloc(12,1),req=anonymousAllocate(tx);assert.equal(req.length,28);assert.equal(req.readUInt16BE(0),3);assert.equal(req.readUInt16BE(20),0x19);assert.equal(req[24],17);
 const deny=Buffer.alloc(28);deny.writeUInt16BE(0x0113,0);deny.writeUInt16BE(8,2);deny.writeUInt32BE(0x2112a442,4);tx.copy(deny,8);deny.writeUInt16BE(9,20);deny.writeUInt16BE(4,22);deny[26]=4;deny[27]=1;
 assert.deepEqual(allocationResult(deny,tx),{accepted:false,code:401});assert.equal(allocationResult(deny,Buffer.alloc(12,2)),undefined);
 assert.equal(allocationResult(deny.subarray(0,25),tx),undefined);
 deny.writeUInt16BE(0x0103,0);assert.deepEqual(allocationResult(deny,tx),{accepted:true});
});

test("onset evidence contains bounded aggregate RMS and relative timing only",()=>{
 const clock={wallMs:3000,audioMs:2999,running:true,track:{live:true,enabled:true,muted:false}};
 const publisher={...clock,marks:[1000,1860,2720],offs:[1160,2020,2880]};
 const receiver={...clock,hits:[1100,1960],levels:[[900,.001],[1100,.08],[1200,.004],[1800,.003],[1960,.08],[2820,.001]],before:{totalAudioEnergy:1,ignored:"secret"},after:{totalAudioEnergy:2,ignored:"secret"}};
 const result=onsetEvidence(publisher,receiver);assert.equal(result.windows.length,3);assert.deepEqual(result.windows.map(x=>x.onsetOffsetsMs),[[100],[100],[]]);assert.equal(result.samples.above,2);assert.equal(result.samples.below,4);assert.deepEqual(result.receivedAudioDelta,{totalAudioEnergy:1});assert.equal(result.beforeFirst.count,1);assert.equal(result.windows[0].pulseMs,160);assert.equal(result.windows[0].quiet.count,1);assert.ok(!JSON.stringify(result).includes("secret"));assert.equal(result.timerGapsMs.max,860);
});

test("RTP packets without decoded audio fail decoded-stream evidence",()=>{
 const stream={key:"audio",direction:"in",kind:"audio",bytesReceived:100,packetsReceived:10,totalSamplesReceived:0,totalSamplesDuration:0,totalAudioEnergy:0};
 const before={streams:[stream],pairs:[]};
 const silent=samplesDelta(before,{streams:[{...stream,bytesReceived:200,packetsReceived:20}],pairs:[]},1000);
 assert.equal(silent.audioPackets,10);assert.equal(silent.decodedAudioStreams,0);
 const played=samplesDelta(before,{streams:[{...stream,bytesReceived:200,packetsReceived:20,totalSamplesReceived:48000,totalSamplesDuration:1,totalAudioEnergy:.002}],pairs:[]},1000);
 assert.equal(played.decodedAudioStreams,1);assert.equal(played.decodedAudioSamples,48000);assert.equal(played.decodedAudioSeconds,1);assert.equal(played.decodedAudioEnergy,.002);
});

// A real selected peer-reflexive candidate can be TURN-backed after a hairpin
// address rewrite, but only its own exact relayProtocol + URL prove this.
test("routed TURN selected relay or relay-derived prflx requires exact mode and endpoint",()=>{
 const remote={candidateType:"host",address:"198.18.0.1",protocol:"udp",port:7882};
 const urls={udp:"turn:198.18.0.1:3478?transport=udp",tls:"turns:turn.fixture.invalid:443?transport=tcp"};
 for(const mode of ["udp","tls"]){
  const local={candidateType:"relay",protocol:"udp",relayProtocol:mode,url:urls[mode],address:"DO_NOT_PRINT"};
  const evidence=(l=local,r=remote,selected=true)=>selectedPairEvidence(l,r,mode,selected);
  assert.equal(natSelectedTransportMatches(evidence(),mode),true);
  assert.equal(natSelectedTransportMatches(evidence({...local,candidateType:"prflx"}),mode),true);
  for(const invalid of [
   evidence({...local,candidateType:"host"}),evidence({...local,candidateType:"srflx"}),
   evidence({...local,candidateType:"prflx",relayProtocol:undefined}),evidence({...local,candidateType:"prflx",url:undefined}),
   evidence({...local,relayProtocol:mode==="udp"?"tls":"udp"}),evidence({...local,url:urls[mode==="udp"?"tls":"udp"]}),
   evidence({...local,url:urls[mode]+"&secret=DO_NOT_PRINT"}),evidence({...local,url:"turns:evil.invalid:443?transport=tcp"}),
   evidence({...local,protocol:"tcp"}),evidence({...local,protocol:undefined}),evidence(local,{...remote,candidateType:undefined}),evidence(local,{...remote,address:"10.77.88.2"}),evidence(local,{...remote,port:3478}),
   evidence(local,{...remote,port:undefined}),evidence(local,{...remote,protocol:"tcp",port:7881}),evidence(local,remote,false),evidence(null,remote,true)
  ])assert.equal(natSelectedTransportMatches(invalid,mode),false);
  assert.equal(JSON.stringify(evidence()).includes("198.18.0.1"),false);assert.equal(JSON.stringify(evidence()).includes(urls[mode]),false);assert.equal(JSON.stringify(evidence()).includes("DO_NOT_PRINT"),false);
 }
});
test("direct NAT forbids relay metadata including relay-derived prflx; diagnostics do not expose raw values",()=>{
 const local={candidateType:"prflx",protocol:"udp"},remote={candidateType:"host",address:"198.18.0.1",protocol:"udp",port:7882};
 const evidence=(l=local,r=remote)=>selectedPairEvidence(l,r,"direct",true);
 for(const type of ["host","srflx","prflx"])assert.equal(natSelectedTransportMatches(evidence({...local,candidateType:type}),"direct"),true);
 for(const invalid of [evidence({...local,candidateType:"relay"}),evidence({...local,relayProtocol:"udp"}),evidence({...local,url:"TURN:198.18.0.1:3478"}),evidence(local,{...remote,port:40000}),evidence({candidateType:"DO_NOT_PRINT",protocol:"DO_NOT_PRINT",relayProtocol:"DO_NOT_PRINT",url:"DO_NOT_PRINT"})]){
  assert.equal(natSelectedTransportMatches(invalid,"direct"),false);assert.equal(JSON.stringify(invalid).includes("DO_NOT_PRINT"),false);
 }
 const loopback=selectedPairEvidence({...local,candidateType:"relay",relayProtocol:"udp"},{...remote,address:"127.0.0.1"},undefined,true);
 assert.equal(loopback.remoteLoopback,true);assert.equal(loopback.local,"relay");assert.equal(loopback.remotePortMatch,undefined);
});
