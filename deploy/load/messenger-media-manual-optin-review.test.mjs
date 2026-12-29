import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import {spawnSync} from "node:child_process";
import {fileURLToPath} from "node:url";
import {templateReceipt,checkAllocation,checkWAN,checkManualReview,reviewCanaryDecision,digest,reviewedBase,guardProof,executorProof,routerIntent,rollbackPlan} from "./messenger-media-manual-optin-review.mjs";
const now=1800000000000,min=60000,day=86400000;
const read=p=>fs.readFileSync(new URL(p,import.meta.url),"utf8").replace(/\r\n/g,"\n");
const template=name=>read("../review/voice-manual-optin/"+name);
const scope="00000000-0000-4000-8000-000000000001",channel="00000000-0000-4000-8000-000000000002";
const topology=()=>({
 control:{cidr:"10.253.10.0/29",gateway:"10.253.10.1",messenger:"10.253.10.2",livekit:"10.253.10.3"},
 media:{cidr:"10.253.10.8/29",gateway:"10.253.10.9",livekit:"10.253.10.10",mux:"10.253.10.11"},
 caddyTLS:{cidr:"10.253.10.16/29",gateway:"10.253.10.17",caddy:"10.253.10.18",mux:"10.253.10.19"},
 edge:{cidr:"10.253.10.24/29",gateway:"10.253.10.25",mux:"10.253.10.26"}
});
const existing=["192.168.10.0/24","172.20.0.0/16"];
const wan=(at=now,active=false)=>({observedAt:at,routerWAN:"8.8.8.8",externalIPv4:"8.8.8.8",
 siteDNS:["fixture-a","fixture-b"].map(resolver=>({resolver,host:"phara.friendlyfire.games",observedAt:at,A:["8.8.8.8"],AAAA:[]})),
 turnDNS:active?["fixture-a","fixture-b"].map(resolver=>({resolver,host:"turn.phara.friendlyfire.games",observedAt:at,A:["8.8.8.8"],AAAA:[]})):null,runningNodeIP:active?"8.8.8.8":null});
const cert=(host,at=now)=>({host,observedAt:at,notAfter:at+40*day,publicFingerprintSHA:"f".repeat(64),trusted:true,hostnameVerified:true,renewalStatusVerified:true});
function fixture(at=now){
 const baseline={project:"phara",root:"/opt/phara",appImageID:"a".repeat(64),messengerImageID:"a".repeat(64),platformImageID:"a".repeat(64),caddyImageID:"b".repeat(64),
 caddyConfigSource:"/opt/phara/deploy/Caddyfile.messenger",caddyConfigSHA:"a8568e97b5ed5583a0f0a7d1ba842bc32bc6e3091e099f777b48171eeb353530",
 caddyPorts:["0.0.0.0:80:80/tcp","0.0.0.0:443:443/tcp"],volumeFingerprints:Object.fromEntries(["phara_app-data","phara_postgres-data","phara_messenger-postgres-data","phara_caddy-data","phara_caddy-config"].map((x,i)=>[x,String(i+1).repeat(64)]))};
 const manifest={version:"phara-manual-voice-review-v1",scope:"manual-review-only",reviewedBase,targetRelease:"c".repeat(64),guardProof,executorProof,templateBundleSHA:templateReceipt().bundleSHA,
 baseline,topology:topology(),lanIPv4:"192.168.10.42",routerPorts:[...routerIntent],dns:{site:"phara.friendlyfire.games",turn:"turn.phara.friendlyfire.games",recordType:"CNAME",target:"phara.friendlyfire.games",certificateMethod:"http-01"},
 canary:{scope,channel,accounts:[11,22],outsider:33,maxRooms:1,maxParticipants:2,media:"audio-only"},recovery:{workspacePointSHA:"d".repeat(64),messengerPointSHA:"e".repeat(64)},rollbackPlanSHA:"9".repeat(64),
 policy:{execute:false,voiceFlag:false,nativeCapture:false,dnsWrite:false,portWrite:false,certificateIssue:false}};
 const observation={observedAt:at,currentMain:manifest.targetRelease,deployedRelease:manifest.targetRelease,baseline:structuredClone(baseline),guardInstalled:true,textMarker:"text-v1",transitionsAbsent:true,deployLockAvailable:true,
 voiceFlag:"absent",nativeFlag:"false",desktopFlag:"false",voiceServicesAbsent:true,voicePortsAbsent:true,httpsReady:true,aclHealthy:true,memoryMiB:7035,diskMiB:78000,existingCIDRs:[...existing],collisionInventoryVerified:true,routerLANIPv4:manifest.lanIPv4,routerLANCIDR:existing[0],currentVoiceForwardingAbsent:true,wan:wan(at),
 backup:{checkedAt:at,workspaceAt:at-2*min,messengerAt:at-2*min,workspaceSHA:manifest.recovery.workspacePointSHA,messengerSHA:manifest.recovery.messengerPointSHA,restoreAt:at-min,
 restoreWorkspaceSHA:manifest.recovery.workspacePointSHA,restoreMessengerSHA:manifest.recovery.messengerPointSHA,verified:true,restoreVerified:true,scopeSchemaMatch:true},
 siteCertificate:cert("phara.friendlyfire.games",at),rollback:{planSHA:manifest.rollbackPlanSHA,fixtureTestSHA:executorProof,originalCaddyAndVolumesVerified:true,operatorReview:true},
 devices:{desktopConsent:true,secondDeviceConsent:true,independentWAN:true,testAccountMembershipVerified:true,outsiderNonmemberVerified:true},
 activation:{canaryGateInstalled:true,audioOnlyGrantsVerified:true,oneRoomTwoAccountsVerified:true,wan:wan(at,true),turnCertificate:cert("turn.phara.friendlyfire.games",at),stagingRenewalVerified:true,drainRestartReviewed:true,actualRouterPorts:[...routerIntent],publicSignalingClosed:true,externalMediaVerified:true,turnPermissionEnforced:true,monitoringVerified:true}};
 return {manifest,observation,ownerReview:{scope:"manual-review-only",manifestSHA:digest(manifest),approvedAt:at-5*min,windowStart:at-min,windowEnd:at+30*min,recordRef:"fixture-owner-review"}};
}
test("template artifacts never runnable or in normal production archive; preserve actual Caddy route/log and exact future port policy",()=>{
 const compose=template("compose.voice-pilot.review-template.txt"),caddy=template("Caddyfile.review-template.txt"),haproxy=template("haproxy.review-template.txt"),livekit=template("livekit.review-template.txt");
 for(const data of [compose,caddy,haproxy,livekit])assert.match(data,/^REVIEW_ONLY_NOT_A_/);
 assert.match(compose,/PHARA_VOICE_ENABLED: "false"/);assert.doesNotMatch(compose,/PHARA_VOICE_ENABLED: "true"|network_mode: host|privileged: true/);
 const maps=[...compose.matchAll(/- "(@@[^"]+:\d+:\d+\/(tcp|udp))"/g)].map(x=>x[1]);
 assert.deepEqual(maps,["@@ORIGINAL_HTTPS_BIND@@:443:443/tcp","@@APPROVED_LAN_IPV4@@:7881:7881/tcp","@@APPROVED_LAN_IPV4@@:7882:7882/udp","@@APPROVED_LAN_IPV4@@:3478:3478/udp"]);
 assert.match(compose,/ORIGINAL_HTTP_BIND@@:@@ORIGINAL_HTTP_PORT@@:80\/tcp/);
 assert.match(compose,/voice-control:[\s\S]*?internal: true/);assert.match(compose,/voice-media:\n    internal: false/);assert.match(compose,/gw_priority: 200/);
 assert.match(compose,/mem_limit: 512m\n    cpus: 2\.0/);assert.match(compose,/haproxy:3\.2\.31-alpine@sha256:8599e41b8a250dbec0e12c70f3a824cd3e447354aacc0083c27cfbec8cd0bcf5/);
 assert.match(compose,/livekit\/livekit-server:v1\.14\.1@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c/);
 assert.match(haproxy,/https_sni req.ssl_sni -i phara\.friendlyfire\.games/);assert.match(haproxy,/turn_sni req.ssl_sni -i turn\.phara\.friendlyfire\.games/);
 assert.match(haproxy,/tcp-request content reject if hello !https_sni !turn_sni/);assert.match(haproxy,/tcp-request content reject if WAIT_END/);assert.doesNotMatch(haproxy,/default_backend/);
 assert.match(haproxy,/@@LIVEKIT_MEDIA_IP@@:5349 send-proxy-v2/);
 assert.match(livekit,/port: 7880\nbind_addresses: \["@@LIVEKIT_CONTROL_IP@@"\]/);assert.match(livekit,/tcp_port: 7881\n  udp_port: 7882\n  use_external_ip: false/);assert.match(livekit,/node_ip: "@@VERIFIED_CURRENT_WAN_IPV4@@"/);
 assert.match(livekit,/proxy_protocol_trusted_cidrs: \["@@MUX_MEDIA_IP@@\/32"\]/);assert.match(livekit,/allow_restricted_peer_cidrs: \[\]/);assert.match(livekit,/auto_create: false\n  max_participants: 2/);assert.match(livekit,/key_file: \/run\/phara-voice\/keys.yaml/);assert.doesNotMatch(livekit,/^keys:/m);
 const original=read("../Caddyfile.messenger"),route=original.slice(original.indexOf("    route {")).trimEnd();
 assert.ok(caddy.includes(route));assert.match(caddy,/bind @@CADDY_TLS_IP@@/);assert.match(caddy,/allow @@MUX_CADDY_IP@@\/32/);assert.match(caddy,/protocols h1 h2/);
 const log=original.slice(original.indexOf("    log {"),original.indexOf("\n\n{$PHARA_SITE}")).trimEnd();assert.ok(caddy.includes(log));
 for(const name of ["../../compose.yaml","../../compose.messenger.yaml","../../.github/workflows/deploy-vps.yml","../messenger-vps.sh","../vps.sh"]){const source=read(name);assert.doesNotMatch(source,/voice-manual-optin|review-template\.txt|messenger-media-manual-optin-review/);}
 assert.deepEqual(templateReceipt(),templateReceipt());
});
test("private allocation exactly four distinct /29s, two-member media/control and no overlap with actual route inventory",()=>{
 assert.equal(checkAllocation(topology(),existing),true);
 for(const patch of [
  n=>n.media.cidr=n.control.cidr,n=>n.media.livekit=n.media.mux,n=>n.edge.mux="10.253.10.31",n=>n.edge.gateway="10.253.10.26",
  n=>n.control.cidr="10.253.10.0/24",n=>n.control.cidr="8.8.8.0/29",n=>n.caddyTLS.mux="192.168.10.42",n=>n.edge.extra="10.253.10.27"
 ]){const n=topology();patch(n);assert.equal(checkAllocation(n,existing),false);}
 assert.equal(checkAllocation(topology(),[...existing,"10.253.10.0/24"]),false);assert.equal(checkAllocation(topology(),["0.0.0.0/0"]),false);assert.equal(checkAllocation(topology(),[]),false);
});
test("dynamic current global WAN must be independently observed and both names converge before hypothetical live admission",()=>{
 assert.equal(checkWAN(wan(),now,false),true);assert.equal(checkWAN(wan(now,true),now,true),true);assert.equal(checkWAN(wan(),now,true),false);
 for(const patch of [w=>w.routerWAN="10.10.206.105",w=>w.routerWAN="100.64.0.1",w=>w.externalIPv4="1.1.1.1",w=>w.runningNodeIP="1.1.1.1",w=>w.turnDNS[1].A=["1.1.1.1"],w=>w.turnDNS[1].resolver=w.turnDNS[0].resolver,w=>w.turnDNS[1].AAAA=["2001:4860:4860::8888"],w=>w.observedAt=now-min-1]){
  const w=wan(now,true);patch(w);assert.equal(checkWAN(w,now,true),false);
 }
});
test("complete disabled synthetic review never authorizes or activates; missing live evidence explicit",()=>{
 const f=fixture(),ok=checkManualReview(f,now);assert.equal(ok.preparationReviewReady,true);assert.equal(ok.activationReviewReady,false);assert.equal(ok.executionAuthorized,false);
 f.observation.activation.canaryGateInstalled=false;f.observation.activation.turnCertificate.trusted=false;
 const out=checkManualReview(f,now);assert.ok(out.activationBlockers.includes("production-canary-not-installed"));assert.ok(out.activationBlockers.includes("turn-cert-renewal-not-ready"));
});
test("manual review fails closed on stale owner/release/guard/recovery/port/cert/device or allocation evidence",()=>{
 const cases=[
 ["owner-window-or-scope-unverified",f=>f.ownerReview.manifestSHA="0".repeat(64)],
 ["stale-or-drifted-original-deploy",f=>f.observation.deployedRelease="0".repeat(64)],
 ["stale-or-drifted-original-deploy",f=>f.observation.baseline.volumeFingerprints["phara_caddy-data"]="0".repeat(64)],
 ["guard-lock-or-marker-not-ready",f=>f.observation.guardInstalled=false],["guard-lock-or-marker-not-ready",f=>f.observation.deployLockAvailable=false],
 ["voice-not-confirmed-off",f=>f.observation.voiceFlag="true"],["voice-not-confirmed-off",f=>f.observation.currentVoiceForwardingAbsent=false],
 ["existing-site-or-reserve-not-ready",f=>f.observation.memoryMiB=700],
 ["private-allocation-or-lan-unverified",f=>f.observation.existingCIDRs.push("10.253.10.0/24")],
 ["private-allocation-or-lan-unverified",f=>f.observation.routerLANCIDR="192.168.99.0/24"],
 ["exact-fresh-recovery-not-verified",f=>f.observation.backup.restoreWorkspaceSHA="0".repeat(64)],
 ["existing-site-cert-not-ready",f=>f.observation.siteCertificate.notAfter=now+7*day],
 ["rollback-receipt-not-ready",f=>f.observation.rollback.originalCaddyAndVolumesVerified=false],
 ["device-or-test-role-consent-not-ready",f=>f.observation.devices.independentWAN=false]
 ];
 for(const [reason,patch] of cases){const f=fixture();patch(f);const out=checkManualReview(f,now);assert.equal(out.preparationReviewReady,false);assert.ok(out.blockers.includes(reason),reason);assert.equal(out.executionAuthorized,false);}
 for(const patch of [f=>f.manifest.policy.voiceFlag=true,f=>f.manifest.routerPorts.push("7880/tcp"),f=>f.manifest.canary.outsider=11,f=>f.manifest.templateBundleSHA="0".repeat(64)]){const f=fixture();patch(f);assert.deepEqual(checkManualReview(f,now).blockers,["invalid-reviewed-manifest"]);}
});
test("hypothetical audio-only canary gate denies outsider, wrong scope/room, stale WAN, cap, window and revoke failure",()=>{
 const policy=fixture().manifest.canary,request={scope,channel,account:11,member:true,validCapability:true,listenOnlyOrMicrophone:true,activeCount:1,sameExistingParticipant:false};
 const evidence={wan:wan(now,true),windowEnd:now+min,admissionOpen:true,certificateHealthy:true,revokeHealthy:true,runtimeIdentityVerified:true};
 assert.deepEqual(reviewCanaryDecision(policy,request,evidence,now),{reviewDecision:"eligible-in-hypothetical-gate",executionAuthorized:false});
 for(const patch of [{account:33},{account:44},{scope:"00000000-0000-4000-8000-000000000099"},{member:false},{validCapability:false},{listenOnlyOrMicrophone:false},{activeCount:2}]){
  assert.deepEqual(reviewCanaryDecision(policy,{...request,...patch},evidence,now),{reviewDecision:"deny",executionAuthorized:false});
 }
 for(const patch of [{admissionOpen:false},{certificateHealthy:false},{revokeHealthy:false},{runtimeIdentityVerified:false},{windowEnd:now},{wan:{...wan(now,true),runningNodeIP:"1.1.1.1"}}])assert.equal(reviewCanaryDecision(policy,request,{...evidence,...patch},now).reviewDecision,"deny");
 assert.equal(reviewCanaryDecision(policy,{...request,activeCount:2,sameExistingParticipant:true},evidence,now).reviewDecision,"eligible-in-hypothetical-gate");
});
test("only non-mutating commands; no input secrets echoed; rollback ordering exact",()=>{
 const script=fileURLToPath(new URL("./messenger-media-manual-optin-review.mjs",import.meta.url));
 const call=(args,input)=>spawnSync(process.execPath,[script,...args],{encoding:"utf8",input,timeout:4000});
 let r=call(["--check"],JSON.stringify(fixture(Date.now())));assert.equal(r.status,0);assert.equal(JSON.parse(r.stdout).executionAuthorized,false);
 r=call(["--rollback-plan"]);assert.equal(r.status,0);assert.deepEqual(JSON.parse(r.stdout).steps,rollbackPlan);
 for(const flag of ["--apply","--activate","--rollback"])assert.equal(call([flag]).status,2);
 r=call(["--check"],JSON.stringify({secret:"do-not-render"}));assert.equal(r.status,2);assert.ok(!r.stdout.includes("do-not-render"));
});
