import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const r=await build({entryPoints:["src/call-device-model.ts"],bundle:true,format:"esm",platform:"node",write:false});const {callDeviceList,canSelectCallDevice,supportsCallOutput}=await import("data:text/javascript;base64,"+Buffer.from(r.outputFiles[0].text).toString("base64"));
const d=(kind,deviceId,label="Fixture")=>({kind,deviceId,label});
test("enumerated microphones and outputs only, bounded opaque IDs, no camera or duplicate controls",()=>{
 assert.deepEqual(callDeviceList([d("videoinput","camera"),d("audioinput","default"),d("audioinput","mic"),d("audioinput","mic"),d("audiooutput","speaker"),d("audiooutput","\u0000"),d("audiooutput","x".repeat(513))]),[d("audioinput","mic"),d("audiooutput","speaker")]);
 assert.equal(callDeviceList(Array.from({length:200},(_,i)=>d("audioinput",String(i)))).length,100);
});
test("muted microphone and actual supported output only; idle and unsupported never select",()=>{
 const s={input:true,output:true,muted:true,microphone:"default",speaker:"default"};assert.equal(canSelectCallDevice(s,"audioinput"),true);assert.equal(canSelectCallDevice({...s,muted:false},"audioinput"),false);assert.equal(canSelectCallDevice({...s,input:false},"audioinput"),false);assert.equal(canSelectCallDevice(s,"audiooutput"),true);assert.equal(canSelectCallDevice({...s,output:false},"audiooutput"),false);assert.equal(canSelectCallDevice(undefined,"audioinput"),false);
 assert.equal(supportsCallOutput(true,true,false),false);assert.equal(supportsCallOutput(true,false,true),false);assert.equal(supportsCallOutput(true,true,true),true);assert.equal(supportsCallOutput(false,true,false),true);
});
