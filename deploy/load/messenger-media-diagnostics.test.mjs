import {test} from "node:test";
import assert from "node:assert/strict";
import {failure,wireRoute,browserDiagnostic,socketFailure,handshakeEvidence,pageErrorEvidence,mediaMeasurementEvidence} from "./messenger-media-diagnostics.mjs";
const origin="http://127.0.0.1:19081",secret="DO_NOT_PRINT_CREDENTIAL";
test("signalling classification counts only approved categories, not names or values",()=>{
 const value=wireRoute("ws://127.0.0.1:19081/api/messenger/v1/voice/signal/rtc/v1?access_token="+secret+"&access_token="+secret+"&"+secret+"=x&capabilities="+secret,origin);
 assert.deepEqual(value,{route:"rtc-v1",unknown:2,duplicate:1,capabilities:true,accessToken:true,clientNonce:false});
 assert.equal(JSON.stringify(value).includes(secret),false);
 assert.equal(wireRoute("ws://192.168.0.1:19081/api/messenger/v1/voice/signal/rtc",origin),undefined);
 assert.deepEqual(wireRoute(origin+"/api/messenger/v1/channels/"+secret+"/voice/join",origin),{route:"join"});
 assert.deepEqual(wireRoute(origin+"/api/messenger/v1/voice/signal/"+secret,origin),{route:"signal-other",unknown:0,duplicate:0,capabilities:false,accessToken:false,clientNonce:false});
});
test("error and browser diagnostics never carry raw or unfamiliar properties",()=>{
 assert.deepEqual(failure({name:"MessengerError",status:503,code:"voice-unavailable",message:secret,stack:secret}),{kind:"MessengerError",status:503,code:"voice-unavailable",reason:undefined,detail:undefined});
 const value=browserDiagnostic({join:{phase:secret,failure:{name:secret,status:secret,code:secret,reason:secret},heartbeat:{name:"ConnectionError",status:404,code:secret,reason:3}},ice:{peers:2,serverRejects:1,candidateRejects:secret,addressMismatch:0},token:secret});
 assert.equal(JSON.stringify(value).includes(secret),false);
 assert.equal(value.join.phase,"unknown");assert.equal(value.ice.candidateRejects,undefined);assert.equal(value.join.heartbeat.status,404);assert.equal(value.join.heartbeat.kind,"ConnectionError");assert.equal(browserDiagnostic(value).join.heartbeat.kind,"ConnectionError");
});


test("socket errors retain fixed categories only, never URL, token or upstream detail",()=>{
 const text="WebSocket connection to 'ws://127.0.0.1:19081/api/messenger/v1/voice/signal/rtc/v1?access_token="+secret+"' failed: ";
 assert.deepEqual(socketFailure(text+"Error during WebSocket handshake: Unexpected response code: 403"),{category:"handshake-http",status:403});
 assert.deepEqual(socketFailure(text+"Error in connection establishment: net::ERR_CONNECTION_RESET"),{category:"ERR_CONNECTION_RESET"});
 assert.deepEqual(socketFailure("net::ERR_EMPTY_RESPONSE",true),{category:"ERR_EMPTY_RESPONSE"});
 assert.deepEqual(socketFailure(text+secret),{category:"other"});
 assert.equal(socketFailure(secret),undefined);
 assert.equal(JSON.stringify(socketFailure(text+"Unexpected response code: 401 "+secret)).includes(secret),false);
});
test("handshake evidence is boolean/categorical, not header contents",()=>{
 const value=handshakeEvidence({Origin:origin,Cookie:"phara_session="+secret,Upgrade:"websocket",Connection:"keep-alive, Upgrade","Sec-WebSocket-Key":secret,"Sec-WebSocket-Version":"13",Authorization:secret},origin);
 assert.deepEqual(value,{origin:"match",cookie:true,upgrade:true,connectionUpgrade:true,websocketKey:true,version13:true});
 assert.equal(handshakeEvidence({origin:secret},origin).origin,"other");
 assert.equal(handshakeEvidence({},origin).origin,"missing");
 assert.equal(JSON.stringify(value).includes(secret),false);
});


test("negotiation summary preserves only fixed failure/state categories and numeric counters",()=>{
 const value=browserDiagnostic({join:{phase:"sdk-connect",signalConnected:true,failure:{name:"ConnectionError",reason:2,message:"could not establish PC connection, "+secret},transport:{pairs:2,requests:12,responses:0,selected:0,address:secret}},
  ice:{peers:1,turnURLs:1,localCandidates:2,localLoopback:0,remoteCandidates:1,states:[{connection:"failed",ice:"checking",gathering:secret,signaling:"stable",candidate:secret}]}});
 assert.equal(value.join.failure.detail,"pc-connection");assert.equal(value.join.signalConnected,true);assert.equal(value.join.transport.requests,12);
 assert.equal(value.ice.localLoopback,0);assert.equal(value.ice.states[0].connection,"failed");assert.equal(value.ice.states[0].gathering,undefined);
 assert.equal(JSON.stringify(value).includes(secret),false);
 assert.equal(browserDiagnostic(value).join.failure.detail,"pc-connection");
});

test("page errors retain only fixed category and no raw SDK/URL details",()=>{
 assert.equal(pageErrorEvidence({name:"PublishTrackError",message:"failed to publish track, insufficient permissions",stack:secret}).category,"publish-permission-denied");
 assert.equal(pageErrorEvidence({name:"Error",message:"fixture-raw-upgrade-probe-only"}).category,"raw-probe-constructor");
 const result=pageErrorEvidence({name:"TypeError",message:"Cannot read properties of undefined "+secret,stack:secret});assert.equal(result.category,"undefined-property");assert.ok(!JSON.stringify(result).includes(secret));
});

test("measurement failure evidence shows predicate booleans but never candidate or raw SDK values",()=>{
 const value=mediaMeasurementEvidence([{heartbeatError:{secret},disconnected:false,captureAttempts:0,pairs:[{remoteLoopback:false,address:secret,uri:secret}],cookie:secret}], [{audioPackets:1,audioOutBytes:0,decodedAudioStreams:2,decodedAudioSamples:1,decodedAudioSeconds:1,decodedAudioEnergy:1,videoFrames:0,videoInBytes:10,videoOutBytes:20,secret}],{errors:1,secret});
 assert.deepEqual(value,{textErrors:1,peers:[{heartbeatError:true,disconnected:false,captureAttempts:0,pairCount:1,allRemoteExpected:false,audioPacketsPositive:true,audioOutPositive:false,decodedAudioStreams:2,decodedSamplesPositive:true,decodedSecondsPositive:true,decodedEnergyPositive:true,videoFramesPositive:false,videoInPositive:true,videoOutPositive:true}]});
 assert.equal(JSON.stringify(value).includes(secret),false);
 assert.equal(mediaMeasurementEvidence(Array(15).fill({pairs:[]}),[],{}).peers.length,8);
});