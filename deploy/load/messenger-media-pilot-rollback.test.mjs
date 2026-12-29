import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import {nextPilotRollback} from "./messenger-media-pilot-rollback.mjs";
const anchor={project:"phara",textMarker:"text-v1",caddyConfigSource:"/opt/phara/deploy/Caddyfile.messenger",
 caddyConfigSHA:"a".repeat(64),caddyImageID:"b".repeat(64),pilotCaddyConfigSHA:"c".repeat(64),pilotCaddyImageID:"b".repeat(64),pilotCaddyPublishedPorts:["0.0.0.0:80:80/tcp"],caddyPublishedPorts:["0.0.0.0:80:80/tcp","0.0.0.0:443:443/tcp"],
 volumeFingerprints:Object.fromEntries(["phara_postgres-data","phara_app-data","phara_messenger-postgres-data","phara_caddy-data","phara_caddy-config"].map((k,i)=>[k,String(i+1).repeat(64)]))};
const snapshot=()=>({...anchor,pilotTransition:true,lockHeld:true,textTransition:false,
 voiceAdmissionOff:true,sfuStopped:true,muxStopped:true,httpsReady:true,textAclHealthy:true,
 voiceCapabilityAbsent:true,backupStatusHealthy:true});
test("rollback order is limited to voice admission, exact pilot services, original Caddy and verified finish",()=>{
 const s=snapshot();s.voiceAdmissionOff=false;s.sfuStopped=false;s.muxStopped=false;s.caddyPublishedPorts=anchor.pilotCaddyPublishedPorts;
 for(const [key,expected] of [["voiceAdmissionOff","disable-test-voice-admission"],["sfuStopped","stop-only-pilot-sfu"],["muxStopped","stop-only-pilot-mux"]]){
  assert.deepEqual(nextPilotRollback(anchor,s),{allowed:true,step:expected});s[key]=true;
 }
 assert.equal(nextPilotRollback(anchor,s).step,"restore-exact-original-caddy-only");
 s.caddyPublishedPorts=anchor.caddyPublishedPorts;
 assert.equal(nextPilotRollback(anchor,s).step,"mark-pilot-rollback-complete");
});
test("lock, markers, scope, volume, baseline and unknown state drift fail closed",()=>{
 for(const patch of [{lockHeld:false},{pilotTransition:false},{textTransition:true},{project:"other"},{textMarker:"wrong"},
 {volumeFingerprints:{...anchor.volumeFingerprints,"phara_caddy-data":"9".repeat(64)}},
 {volumeFingerprints:{...anchor.volumeFingerprints,phara_unexpected:"9".repeat(64)}},{sfuStopped:null}])
  assert.equal(nextPilotRollback(anchor,{...snapshot(),...patch}).allowed,false);
 assert.equal(nextPilotRollback({...anchor,caddyConfigSource:"/tmp/other"},snapshot()).allowed,false);
});
test("only reviewed original/pilot Caddy identity may recover; unknown drift and health failures deny completion",()=>{
 for(const patch of [{caddyConfigSHA:anchor.pilotCaddyConfigSHA},{caddyPublishedPorts:anchor.pilotCaddyPublishedPorts}])
  assert.equal(nextPilotRollback(anchor,{...snapshot(),...patch}).step,"restore-exact-original-caddy-only");
 for(const patch of [{caddyConfigSource:"/tmp/shadow"},{caddyConfigSHA:"d".repeat(64)},{caddyImageID:"c".repeat(64)},{caddyPublishedPorts:["0.0.0.0:443:443/tcp"]}])
  assert.equal(nextPilotRollback(anchor,{...snapshot(),...patch}).allowed,false);
 for(const key of ["httpsReady","textAclHealthy","voiceCapabilityAbsent","backupStatusHealthy"])
  assert.equal(nextPilotRollback(anchor,{...snapshot(),[key]:false}).allowed,false);
});

test("guard is an explicit staged/installed artifact; fixture voice overlay is never a normal deployment input",()=>{
 const deploy=fs.readFileSync(new URL("../../.github/workflows/deploy-vps.yml",import.meta.url),"utf8");
 const messenger=fs.readFileSync(new URL("../messenger-vps.sh",import.meta.url),"utf8");
 const vps=fs.readFileSync(new URL("../vps.sh",import.meta.url),"utf8");
 assert.match(deploy,/tar -cf - compose\.yaml[\s\S]*?deploy\/voice-pilot-guard\.sh/);
 assert.match(messenger,/messenger_files=\([^\n]*deploy\/voice-pilot-guard\.sh/);
 assert.match(messenger,/voice_pilot_require_inactive \|\| exit 1/);
 assert.match(vps,/flock -n 9[\s\S]*?voice_pilot_require_inactive \|\| exit 1/);
 for(const source of [deploy,messenger,vps])assert.doesNotMatch(source,/files?[^\n]*compose\.voice-spike\.yaml/);
});