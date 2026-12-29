// Strict static review: data is not Compose/config and is never executed.
import fs from "node:fs";
import {fileURLToPath} from "node:url";
const policy={
 schema:"phara-voice-topology-review-v1",
 reviewOnly:{executable:false,archiveAllowed:false,normalComposeRegistration:false,activationAllowed:false,realSecrets:false},
 evidence:{
  routedMedia:"7fd78ccc630ca1d892fc51ee1f37554844c75f43f582770a735b8bf462894890",
  guard:"ada5612ef22f4c9d34be728197b79b4f93520004a11ad7d7081264a4af131007",
  fixtureExecutor:"4b136835ce8eaf1df64c1fe6b47adb3d0cd8dbef3e9d9efa553870aaaa7fe5e4"
 },
 verifiedFixtureImages:{
  haproxy:"haproxy:3.2.31-alpine@sha256:8599e41b8a250dbec0e12c70f3a824cd3e447354aacc0083c27cfbec8cd0bcf5",
  caddy:"caddy:2.11.9-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0",
  livekit:"livekit/livekit-server:v1.14.1@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c"
 },
 names:{existingSite:"phara.friendlyfire.games",proposedTurn:"turn.phara.friendlyfire.games",dnsChangesAuthorized:false},
 publicIngressIntent:{
  existing:["80/tcp","443/tcp"],futureOnlyAfterOwnerApproval:["7881/tcp","7882/udp","3478/udp"],
  neverPublished:["7880/tcp","5349/tcp","40000-40063/udp","443/udp","2019/tcp"],
  publicIPAddress:"unallocated-current-owner-reviewed-wan",routerRulesAuthorized:false
 },
 privateTopology:{
  allocation:"unallocated-collision-check-required",controlNetwork:"internal-exact-messenger-and-livekit",tlsBackendNetwork:"private-exact-mux-caddy-livekit",
  proxyProtocolVersion:2,trustedProxyCIDR:"unallocated-exact-mux-ipv4-32",unknownSNI:"reject",noSNI:"reject",plaintext:"reject",defaultBackend:"none",signalingPublic:false,relayRangePublic:false
 },
 caddyIntent:{
  originalCurrentImageTag:"caddy:2.11.9-alpine",originalSource:"/opt/phara/deploy/Caddyfile.messenger",
  preserveVolumes:["phara_caddy-data","phara_caddy-config"],existingHTTP:80,privateTLS:443,appSNI:"phara.friendlyfire.games",
  tlsMode:"passthrough-terminated-by-caddy",listenerWrapperOrder:["proxy_protocol","tls"],h3Enabled:false,preserveExistingRoutingAndACL:true,acmeRenewalPreserved:true
 },
 livekitIntent:{
  privateSignaling:7880,rtcTCP:7881,rtcUDPMux:7882,useExternalIP:false,nodeIP:"unallocated-current-verified-wan-ipv4",
  turnDomain:"turn.phara.friendlyfire.games",turnUDP:3478,turnTLSPrivate:5349,advertisedTurnTLSPublic:443,externalTLS:false,
  trustedProxyCIDR:"unallocated-exact-mux-ipv4-32",certFile:"/run/phara-voice/turn/tls.crt",keyFile:"/run/phara-voice/turn/tls.key",
  certMountReadOnly:true,certificateIssuanceAuthorized:false,allowedRestrictedPeerCIDRs:[],relayRange:[40000,40063],
  autoCreateRooms:false,maxParticipantsPerTestRoom:2,cpuLimit:2,memoryLimitMiB:512
 },
 registration:{
  committedVoiceFlag:"absent-or-false",nativeMediaFlag:"absent-or-false",desktopCaptureFlag:"absent-or-false",
  requiresVerifiedGuardRelease:true,requiresDeployLock:true,requiresReviewedMarkerTransition:true,ordinaryDeployIncludesVoice:false,
  actualCanaryAdmissionImplemented:false,plannedCanary:"one-explicit-test-room-two-explicit-test-accounts",productionExecutorImplemented:false
 }
};
function exact(a,b){
 if(b===null||typeof b!=="object")return a===b;
 if(Array.isArray(b))return Array.isArray(a)&&a.length===b.length&&b.every((v,i)=>exact(a[i],v));
 return a!==null&&typeof a==="object"&&!Array.isArray(a)&&Object.getPrototypeOf(a)===Object.prototype
  &&Object.keys(a).length===Object.keys(b).length&&Object.keys(b).every(k=>Object.hasOwn(a,k)&&exact(a[k],b[k]));
}
export function checkStaticTopology(value){
 if(exact(value,policy))return {reviewMatches:true,executionAuthorized:false,blockers:[]};
 const blockers=Object.keys(policy).filter(field=>!exact(value?.[field],policy[field]));
 if(value===null||typeof value!=="object"||Array.isArray(value)||Object.keys(value).some(key=>!Object.hasOwn(policy,key)))blockers.push("unknown-or-invalid-fields");
 return {reviewMatches:false,executionAuthorized:false,blockers};
}
export function loadReviewedTopology(){
 const file=new URL("../review/voice-topology.review.json",import.meta.url);
 const raw=fs.readFileSync(file,"utf8");if(Buffer.byteLength(raw)>16384)throw Error("oversized static review");
 return JSON.parse(raw);
}
if(process.argv[1]===fileURLToPath(import.meta.url)){
 if(process.argv.length!==3||process.argv[2]!=="--check"){console.error("Static review only; --check is the only mode.");process.exitCode=2;}
 else {
   try{const verdict=checkStaticTopology(loadReviewedTopology());console.log(JSON.stringify(verdict));if(!verdict.reviewMatches)process.exitCode=2;}
   catch{console.log(JSON.stringify({reviewMatches:false,executionAuthorized:false,blockers:["invalid-review-artifact"]}));process.exitCode=2;}
 }
}
