import {test} from "node:test";
import assert from "node:assert/strict";
import {installFixtureICEGuard} from "./messenger-media-ice-policy.mjs";
const literal="candidate:1 1 udp 123 127.0.0.1 7882 typ host";
function fixture(forceRelay=false){
 class Peer{constructor(config){this.config=config;}setConfiguration(config){this.config=config;}addIceCandidate(value){this.candidate=value;}setRemoteDescription(value){this.description=value;}}
 globalThis.window={RTCPeerConnection:Peer};
 installFixtureICEGuard(forceRelay);
 return window.RTCPeerConnection;
}
test("exact loopback UDP ICE server and remote candidate accepted",async()=>{
 const Peer=fixture(true),pc=new Peer({iceServers:[{urls:"turn:127.0.0.1:3478?transport=udp",username:"synthetic",credential:"synthetic"}]});
 assert.equal(pc.config.iceTransportPolicy,"relay");
 pc.setConfiguration({iceServers:[]});assert.equal(pc.config.iceTransportPolicy,"relay");
 await pc.addIceCandidate({candidate:literal,address:"127.0.0.1"});
 await pc.setRemoteDescription({sdp:"v=0\r\na="+literal+"\r\n"});
 assert.equal(window.__fixtureRTC.length,1);
 const d=window.__fixtureICEDiagnostics;assert.equal(d.peers,1);assert.equal(d.serverRejects,0);assert.equal(d.remoteCandidates,2);assert.equal(d.addRemoteOK,1);assert.equal(d.remoteDescriptionOK,1);assert.equal(d.turnURLs,1);
});
test("reject DNS/private/public ICE destinations and wrong protocol/port",()=>{
 const Peer=fixture();
 for(const url of ["stun:google.com:19302","turn:localhost:3478","turn:10.0.0.1:3478","turn:127.0.0.1:3478?transport=tcp","turns:127.0.0.1:5349","turn:127.0.0.1:5349","turn:127.0.0.1.evil:3478"]){
  assert.throws(()=>new Peer({iceServers:[{urls:url}]}),/outside-loopback/);
  const pc=new Peer({});assert.throws(()=>pc.setConfiguration({iceServers:[{urls:[url]}]}),/outside-loopback/);
 }
 const pc=new Peer({});
 for(const address of ["192.168.1.1","172.17.0.2","8.8.8.8","host.local"]){
  const candidate=literal.replace("127.0.0.1",address);
  assert.throws(()=>pc.addIceCandidate({candidate}),/outside-loopback/);
  assert.throws(()=>pc.setRemoteDescription({sdp:"a="+candidate}),/outside-loopback/);
 }
 assert.throws(()=>pc.addIceCandidate({candidate:literal.replace("127.0.0.1","10.0.0.1"),address:"127.0.0.1"}),/mismatch/);
 const d=window.__fixtureICEDiagnostics;assert.equal(d.peers,8);assert.equal(d.serverRejects,14);assert.equal(d.candidateRejects,8);assert.equal(d.addressMismatch,1);assert.equal(d.remoteCandidates,0);
});
