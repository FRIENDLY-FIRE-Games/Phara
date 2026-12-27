import {test} from "node:test";
import assert from "node:assert/strict";
import {failure,wireRoute,browserDiagnostic} from "./messenger-media-diagnostics.mjs";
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
 assert.deepEqual(failure({name:"MessengerError",status:503,code:"voice-unavailable",message:secret,stack:secret}),{kind:"MessengerError",status:503,code:"voice-unavailable",reason:undefined});
 const value=browserDiagnostic({join:{phase:secret,failure:{name:secret,status:secret,code:secret,reason:secret},heartbeat:{name:"ConnectionError",status:404,code:secret,reason:3}},ice:{peers:2,serverRejects:1,candidateRejects:secret,addressMismatch:0},token:secret});
 assert.equal(JSON.stringify(value).includes(secret),false);
 assert.equal(value.join.phase,"unknown");assert.equal(value.ice.candidateRejects,undefined);assert.equal(value.join.heartbeat.status,404);assert.equal(value.join.heartbeat.kind,"ConnectionError");assert.equal(browserDiagnostic(value).join.heartbeat.kind,"ConnectionError");
});
