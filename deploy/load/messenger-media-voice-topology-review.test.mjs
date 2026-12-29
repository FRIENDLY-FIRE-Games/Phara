import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import {spawnSync} from "node:child_process";
import {fileURLToPath} from "node:url";
import {checkStaticTopology,loadReviewedTopology} from "./messenger-media-voice-topology-review.mjs";
const clone=()=>loadReviewedTopology();
test("sealed declarative topology exactly matches reviewed pins and remains non-executable",()=>{
 const value=clone();
 assert.deepEqual(checkStaticTopology(value),{reviewMatches:true,executionAuthorized:false,blockers:[]});
 assert.ok(Object.values(value.reviewOnly).every(x=>x===false));
 assert.equal(value.privateTopology.trustedProxyCIDR,"unallocated-exact-mux-ipv4-32");
 assert.equal(value.livekitIntent.nodeIP,"unallocated-current-verified-wan-ipv4");
});
test("deny activation, registration, DNS/port exposure, image or trust-policy drift",()=>{
 for(const patch of [
  x=>x.reviewOnly.executable=true,x=>x.reviewOnly.archiveAllowed=true,x=>x.reviewOnly.activationAllowed=true,
  x=>x.registration.ordinaryDeployIncludesVoice=true,x=>x.registration.committedVoiceFlag="true",
  x=>x.registration.productionExecutorImplemented=true,x=>x.names.dnsChangesAuthorized=true,
  x=>x.publicIngressIntent.routerRulesAuthorized=true,x=>x.publicIngressIntent.futureOnlyAfterOwnerApproval.push("7880/tcp"),
  x=>x.publicIngressIntent.neverPublished.pop(),x=>x.privateTopology.trustedProxyCIDR="0.0.0.0/0",
  x=>x.privateTopology.defaultBackend="caddy",x=>x.privateTopology.unknownSNI="accept",
  x=>x.verifiedFixtureImages.livekit="livekit/livekit-server:latest",x=>x.evidence.guard="0".repeat(64)
 ]){const x=clone();patch(x);assert.equal(checkStaticTopology(x).reviewMatches,false);assert.equal(checkStaticTopology(x).executionAuthorized,false);}
});
test("deny unsafe TLS, control/relay exposure, resource/room cap, unallocated address or unknown command/key",()=>{
 for(const patch of [
  x=>x.caddyIntent.listenerWrapperOrder.reverse(),x=>x.caddyIntent.preserveExistingRoutingAndACL=false,
  x=>x.livekitIntent.externalTLS=true,x=>x.livekitIntent.certMountReadOnly=false,x=>x.livekitIntent.keyFile="/private/key",
  x=>x.livekitIntent.allowedRestrictedPeerCIDRs.push("0.0.0.0/0"),x=>x.livekitIntent.nodeIP="5.100.77.144",
  x=>x.livekitIntent.memoryLimitMiB=2048,x=>x.livekitIntent.maxParticipantsPerTestRoom=8,x=>x.livekitIntent.autoCreateRooms=true,
  x=>x.services={livekit:{image:"latest"}},x=>x.command="do-not-render",x=>x.livekitIntent.apiSecret="do-not-render"
 ]){const x=clone();patch(x);const result=checkStaticTopology(x);assert.equal(result.reviewMatches,false);assert.ok(!JSON.stringify(result).includes("do-not-render"));}
});
test("normal deployment allowlist/Compose/route does not register topology artifact or SFU service",()=>{
 const read=p=>fs.readFileSync(new URL("../"+p,import.meta.url),"utf8");
 const production=["../../compose.yaml","../../compose.messenger.yaml","../../.github/workflows/deploy-vps.yml","../messenger-vps.sh","../vps.sh"]
  .map(p=>fs.readFileSync(new URL(p,import.meta.url),"utf8"));
 for(const source of production)assert.doesNotMatch(source,/deploy\/review|voice-topology\.review\.json|messenger-media-voice-topology-review|compose\.voice-spike\.yaml/);
 for(const source of production.slice(0,2))assert.doesNotMatch(source,/PHARA_VOICE_ENABLED|^  (livekit|haproxy|mux):/m);
 const caddy=read("Caddyfile.messenger");assert.match(caddy,/@internal path \/internal \/internal\/\*/);assert.match(caddy,/respond @internal 404/);
});
test("only fixed --check exists; no apply or arbitrary path input",()=>{
 const script=fileURLToPath(new URL("./messenger-media-voice-topology-review.mjs",import.meta.url));
 const checked=spawnSync(process.execPath,[script,"--check"],{encoding:"utf8"});assert.equal(checked.status,0);assert.equal(JSON.parse(checked.stdout).executionAuthorized,false);
 const apply=spawnSync(process.execPath,[script,"--apply"],{encoding:"utf8"});assert.equal(apply.status,2);
});
