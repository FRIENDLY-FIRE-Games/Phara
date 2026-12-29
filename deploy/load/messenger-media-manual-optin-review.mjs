// Manual voice rollout reviewer. No command execution, networking, state
// writes, secret loading or production toggle. Inputs are reviewed evidence,
// not authenticated authority; all output always executionAuthorized:false.
import fs from "node:fs";
import {createHash} from "node:crypto";
import {fileURLToPath} from "node:url";
const root=new URL("../review/voice-manual-optin/",import.meta.url);
const templateFiles=["compose.voice-pilot.review-template.txt","Caddyfile.review-template.txt","haproxy.review-template.txt","livekit.review-template.txt"];
export const reviewedBase="e79f7b75c0ab3efd36c6a2ad94a1590da6b518bae6016bdafe67cd3befc6d100";
export const guardProof="ada5612ef22f4c9d34be728197b79b4f93520004a11ad7d7081264a4af131007";
export const executorProof="4b136835ce8eaf1df64c1fe6b47adb3d0cd8dbef3e9d9efa553870aaaa7fe5e4";
const sha=x=>typeof x==="string"&&/^[a-f0-9]{64}$/.test(x);
const object=x=>x!==null&&typeof x==="object"&&!Array.isArray(x)&&Object.getPrototypeOf(x)===Object.prototype;
const exactKeys=(x,k)=>object(x)&&Object.keys(x).length===k.length&&k.every(key=>Object.hasOwn(x,key));
const canon=x=>Array.isArray(x)?x.map(canon):object(x)?Object.fromEntries(Object.keys(x).sort().map(k=>[k,canon(x[k])])):x;
export const digest=x=>createHash("sha256").update(JSON.stringify(canon(x))).digest("hex");
export function templateReceipt(){
 const out={};
 for(const file of templateFiles){const data=fs.readFileSync(new URL(file,root),"utf8").replace(/\r\n/g,"\n");if(!data.startsWith("REVIEW_ONLY_NOT_A_")||!data.includes("@@")||data.length>32768)throw Error("invalid-template");out[file]=createHash("sha256").update(data).digest("hex");}
 return {files:out,bundleSHA:digest(out)};
}
const utc=x=>Number.isSafeInteger(x)&&x>0,minute=60000,day=86400000;
const fresh=(x,now,max)=>utc(x)&&x<=now&&now-x<=max;
const sameList=(a,b)=>Array.isArray(a)&&a.length===b.length&&[...a].sort().every((v,i)=>v===[...b].sort()[i]);
const uuid=x=>typeof x==="string"&&/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(x);
function ip4(value){
 if(typeof value!=="string"||! /^(0|[1-9]\d{0,2})(\.(0|[1-9]\d{0,2})){3}$/.test(value))return null;
 const parts=value.split(".").map(Number);if(parts.some(x=>x>255))return null;
 return parts.reduce((a,b)=>a*256+b,0);
}
function range(cidr){
 if(typeof cidr!=="string")return null;
 const match=/^([^/]+)\/(0|[1-9]|[12][0-9]|3[012])$/.exec(cidr);if(!match)return null;
 const base=ip4(match[1]),size=2**(32-Number(match[2]));
 if(base===null||base%size!==0)return null;return {lo:base,hi:base+size-1,size};
}
const overlaps=(a,b)=>a.lo<=b.hi&&b.lo<=a.hi;
const contains=(a,b)=>a.lo<=b&&b<=a.hi;
const privateRanges=["10.0.0.0/8","172.16.0.0/12","192.168.0.0/16"].map(range);
const denyGlobal=["0.0.0.0/8","10.0.0.0/8","100.64.0.0/10","127.0.0.0/8","169.254.0.0/16","172.16.0.0/12","192.0.0.0/24","192.0.2.0/24","192.88.99.0/24","192.168.0.0/16","198.18.0.0/15","198.51.100.0/24","203.0.113.0/24","224.0.0.0/3"].map(range);
const publicIPv4=value=>{const x=ip4(value);return x!==null&&!denyGlobal.some(r=>contains(r,x));};
const roles={control:["messenger","livekit"],media:["livekit","mux"],caddyTLS:["caddy","mux"],edge:["mux"]};
export function checkAllocation(topology,existingCIDRs){
 if(!exactKeys(topology,Object.keys(roles))||!Array.isArray(existingCIDRs)||existingCIDRs.length<1||existingCIDRs.length>128)return false;
 const existing=existingCIDRs.map(range);if(existing.some(r=>!r||r.size===2**32))return false;
 const chosen=[];
 for(const [name,members] of Object.entries(roles)){
  const n=topology[name];if(!exactKeys(n,["cidr","gateway",...members]))return false;
  const r=range(n.cidr);if(!r||r.size!==8||!privateRanges.some(p=>contains(p,r.lo)&&contains(p,r.hi))||existing.some(x=>overlaps(r,x))||chosen.some(x=>overlaps(r,x)))return false;
  chosen.push(r);const addresses=[n.gateway,...members.map(k=>n[k])].map(ip4);
  if(addresses.some(x=>x===null||x<=r.lo||x>=r.hi)||new Set(addresses).size!==addresses.length||addresses[0]!==r.lo+1)return false;
 }
 return true;
}
const site="phara.friendlyfire.games",turn="turn.phara.friendlyfire.games";
function matchingDNS(rows,host,ip,now){
 if(!Array.isArray(rows)||rows.length!==2)return false;const seen=new Set();
 for(const x of rows){if(!exactKeys(x,["resolver","host","observedAt","A","AAAA"])||typeof x.resolver!=="string"||!x.resolver||x.resolver.length>128||seen.has(x.resolver)
  ||x.host!==host||!fresh(x.observedAt,now,minute)||!sameList(x.A,[ip])||!sameList(x.AAAA,[]))return false;seen.add(x.resolver);}
 return true;
}
export function checkWAN(w,now,requireTurn=false){
 if(!exactKeys(w,["observedAt","routerWAN","externalIPv4","siteDNS","turnDNS","runningNodeIP"])||!fresh(w.observedAt,now,minute)||!publicIPv4(w.routerWAN)||w.externalIPv4!==w.routerWAN||!matchingDNS(w.siteDNS,site,w.routerWAN,now))return false;
 if(requireTurn)return w.runningNodeIP===w.routerWAN&&matchingDNS(w.turnDNS,turn,w.routerWAN,now);
 return w.runningNodeIP===null&&(w.turnDNS===null||matchingDNS(w.turnDNS,turn,w.routerWAN,now)); // disabled; no live SFU assumed
}
const originalPorts=["0.0.0.0:80:80/tcp","0.0.0.0:443:443/tcp"];
const requiredVolumes=["phara_app-data","phara_postgres-data","phara_messenger-postgres-data","phara_caddy-data","phara_caddy-config"];
const caddySHA="a8568e97b5ed5583a0f0a7d1ba842bc32bc6e3091e099f777b48171eeb353530";
function baselineOK(b){
 return exactKeys(b,["project","root","appImageID","messengerImageID","platformImageID","caddyImageID","caddyConfigSource","caddyConfigSHA","caddyPorts","volumeFingerprints"])
  &&b.project==="phara"&&b.root==="/opt/phara"&&sha(b.appImageID)&&b.appImageID===b.messengerImageID&&b.appImageID===b.platformImageID&&sha(b.caddyImageID)&&b.caddyConfigSource==="/opt/phara/deploy/Caddyfile.messenger"&&b.caddyConfigSHA===caddySHA&&sameList(b.caddyPorts,originalPorts)
  &&object(b.volumeFingerprints)&&requiredVolumes.every(k=>sha(b.volumeFingerprints[k]))&&Object.entries(b.volumeFingerprints).every(([k,v])=>/^phara_[a-z0-9_-]+$/.test(k)&&sha(v));
}
function canaryOK(c){
 return exactKeys(c,["scope","channel","accounts","outsider","maxRooms","maxParticipants","media"])&&uuid(c.scope)&&uuid(c.channel)&&Array.isArray(c.accounts)&&c.accounts.length===2
  &&c.accounts.every(x=>Number.isSafeInteger(x)&&x>0)&&Number.isSafeInteger(c.outsider)&&c.outsider>0&&new Set([...c.accounts,c.outsider]).size===3&&c.maxRooms===1&&c.maxParticipants===2&&c.media==="audio-only";
}
export const routerIntent=Object.freeze(["7881/tcp","7882/udp","3478/udp"]);
const safePrivateLAN=x=>{const n=ip4(x);return n!==null&&privateRanges.some(r=>contains(r,n));};
function planOK(m,receipt){
 return exactKeys(m,["version","scope","reviewedBase","targetRelease","guardProof","executorProof","templateBundleSHA","baseline","topology","lanIPv4","routerPorts","dns","canary","recovery","rollbackPlanSHA","policy"])
  &&m.version==="phara-manual-voice-review-v1"&&m.scope==="manual-review-only"&&m.reviewedBase===reviewedBase&&sha(m.targetRelease)&&m.guardProof===guardProof&&m.executorProof===executorProof&&m.templateBundleSHA===receipt.bundleSHA&&baselineOK(m.baseline)
  &&safePrivateLAN(m.lanIPv4)&&sameList(m.routerPorts,routerIntent)&&exactKeys(m.dns,["site","turn","recordType","target","certificateMethod"])
  &&m.dns.site===site&&m.dns.turn===turn&&m.dns.recordType==="CNAME"&&m.dns.target===site&&m.dns.certificateMethod==="http-01"
  &&canaryOK(m.canary)&&exactKeys(m.recovery,["workspacePointSHA","messengerPointSHA"])&&sha(m.recovery.workspacePointSHA)&&sha(m.recovery.messengerPointSHA)&&sha(m.rollbackPlanSHA)
  &&exactKeys(m.policy,["execute","voiceFlag","nativeCapture","dnsWrite","portWrite","certificateIssue"])&&Object.values(m.policy).every(x=>x===false);
}
function recoverOK(b,m,now){
 return exactKeys(b,["checkedAt","workspaceAt","messengerAt","workspaceSHA","messengerSHA","restoreAt","restoreWorkspaceSHA","restoreMessengerSHA","verified","restoreVerified","scopeSchemaMatch"])
  &&fresh(b.checkedAt,now,5*minute)&&fresh(b.workspaceAt,now,day-1)&&fresh(b.messengerAt,now,day-1)&&fresh(b.restoreAt,now,7*day)&&b.restoreAt>=Math.max(b.workspaceAt,b.messengerAt)
  &&b.workspaceSHA===m.recovery.workspacePointSHA&&b.messengerSHA===m.recovery.messengerPointSHA&&b.restoreWorkspaceSHA===b.workspaceSHA&&b.restoreMessengerSHA===b.messengerSHA&&b.verified===true&&b.restoreVerified===true&&b.scopeSchemaMatch===true;
}
function certOK(c,host,now){
 return exactKeys(c,["host","observedAt","notAfter","publicFingerprintSHA","trusted","hostnameVerified","renewalStatusVerified"])&&c.host===host&&fresh(c.observedAt,now,5*minute)&&utc(c.notAfter)&&c.notAfter-now>=14*day&&sha(c.publicFingerprintSHA)&&c.trusted===true&&c.hostnameVerified===true&&c.renewalStatusVerified===true;
}
const stateKeys=["observedAt","currentMain","deployedRelease","baseline","guardInstalled","textMarker","transitionsAbsent","deployLockAvailable","voiceFlag","nativeFlag","desktopFlag","voiceServicesAbsent","voicePortsAbsent","httpsReady","aclHealthy","memoryMiB","diskMiB","existingCIDRs","collisionInventoryVerified","routerLANIPv4","routerLANCIDR","currentVoiceForwardingAbsent","wan","backup","siteCertificate","rollback","devices","activation"];
export function checkManualReview(input,now=Date.now(),receipt=templateReceipt()){
 const blockers=[],later=["separate-post-cutover-authorization-and-state-review-required"];
 const result=()=>({preparationReviewReady:blockers.length===0,activationReviewReady:false,executionAuthorized:false,blockers,activationBlockers:later});
 if(!utc(now)||!exactKeys(input,["manifest","observation","ownerReview"])||!planOK(input.manifest,receipt)){blockers.push("invalid-reviewed-manifest");return result();}
 const {manifest:m,observation:o,ownerReview:a}=input;
 if(!exactKeys(a,["scope","manifestSHA","approvedAt","windowStart","windowEnd","recordRef"])||a.scope!=="manual-review-only"||a.manifestSHA!==digest(m)||!fresh(a.approvedAt,now,day)||!utc(a.windowStart)||!utc(a.windowEnd)||a.approvedAt>a.windowStart||a.windowStart>now||a.windowEnd<=now||a.windowEnd-a.windowStart>60*minute||typeof a.recordRef!=="string"||!/^[A-Za-z0-9_-]{8,128}$/.test(a.recordRef))blockers.push("owner-window-or-scope-unverified");
 if(!exactKeys(o,stateKeys)){blockers.push("invalid-observation");return result();}
 if(!fresh(o.observedAt,now,2*minute)||o.currentMain!==m.targetRelease||o.deployedRelease!==m.targetRelease||!baselineOK(o.baseline)||digest(o.baseline)!==digest(m.baseline))blockers.push("stale-or-drifted-original-deploy");
 if(o.guardInstalled!==true||o.textMarker!=="text-v1"||o.transitionsAbsent!==true||o.deployLockAvailable!==true)blockers.push("guard-lock-or-marker-not-ready");
 if(!["absent","false"].includes(o.voiceFlag)||!["absent","false"].includes(o.nativeFlag)||!["absent","false"].includes(o.desktopFlag)||o.voiceServicesAbsent!==true||o.voicePortsAbsent!==true||o.currentVoiceForwardingAbsent!==true)blockers.push("voice-not-confirmed-off");
 if(o.httpsReady!==true||o.aclHealthy!==true||!Number.isSafeInteger(o.memoryMiB)||o.memoryMiB<1792||!Number.isSafeInteger(o.diskMiB)||o.diskMiB<10240)blockers.push("existing-site-or-reserve-not-ready");
 if(o.collisionInventoryVerified!==true||!checkAllocation(m.topology,o.existingCIDRs)||o.routerLANIPv4!==m.lanIPv4||!o.existingCIDRs.includes(o.routerLANCIDR)||!range(o.routerLANCIDR)||!contains(range(o.routerLANCIDR),ip4(o.routerLANIPv4)))blockers.push("private-allocation-or-lan-unverified");
 if(!checkWAN(o.wan,now,false))blockers.push("disabled-wan-site-ddns-not-ready");
 if(!recoverOK(o.backup,m,now))blockers.push("exact-fresh-recovery-not-verified");
 if(!certOK(o.siteCertificate,site,now))blockers.push("existing-site-cert-not-ready");
 const r=o.rollback;
 if(!exactKeys(r,["planSHA","fixtureTestSHA","originalCaddyAndVolumesVerified","operatorReview"])||r.planSHA!==m.rollbackPlanSHA||r.fixtureTestSHA!==executorProof||r.originalCaddyAndVolumesVerified!==true||r.operatorReview!==true)blockers.push("rollback-receipt-not-ready");
 const devices=o.devices;
 if(!exactKeys(devices,["desktopConsent","secondDeviceConsent","independentWAN","testAccountMembershipVerified","outsiderNonmemberVerified"])||Object.values(devices).some(x=>x!==true))blockers.push("device-or-test-role-consent-not-ready");
 // Activation evidence is a separate hypothetical post-cutover review. It
 // does not change disabled preparation or authorize the cutover itself.
 const v=o.activation;
 if(!exactKeys(v,["canaryGateInstalled","audioOnlyGrantsVerified","oneRoomTwoAccountsVerified","wan","turnCertificate","stagingRenewalVerified","drainRestartReviewed","actualRouterPorts","publicSignalingClosed","externalMediaVerified","turnPermissionEnforced","monitoringVerified"])){later.push("production-activation-evidence-missing");return result();}
 if(v.canaryGateInstalled!==true||v.audioOnlyGrantsVerified!==true||v.oneRoomTwoAccountsVerified!==true)later.push("production-canary-not-installed");
 if(!checkWAN(v.wan,now,true))later.push("live-node-ddns-wan-not-converged");
 if(!certOK(v.turnCertificate,turn,now)||v.stagingRenewalVerified!==true||v.drainRestartReviewed!==true)later.push("turn-cert-renewal-not-ready");
 if(!sameList(v.actualRouterPorts,routerIntent)||v.publicSignalingClosed!==true||v.externalMediaVerified!==true||v.turnPermissionEnforced!==true||v.monitoringVerified!==true)later.push("actual-ingress-and-media-not-verified");
 return result();
}
// Pure design exercise for the future existing VoiceController.check seam.
// It is not wired into the server and cannot create/authorize a session.
export function reviewCanaryDecision(policy,request,evidence,now=Date.now()){
 if(!canaryOK(policy)||!exactKeys(request,["scope","channel","account","member","validCapability","listenOnlyOrMicrophone","activeCount","sameExistingParticipant"])||
  request.scope!==policy.scope||request.channel!==policy.channel||!policy.accounts.includes(request.account)||request.member!==true||request.validCapability!==true||request.listenOnlyOrMicrophone!==true||
  !Number.isSafeInteger(request.activeCount)||request.activeCount<0||request.activeCount>2||typeof request.sameExistingParticipant!=="boolean"||request.activeCount===2&&!request.sameExistingParticipant)return {reviewDecision:"deny",executionAuthorized:false};
 if(!exactKeys(evidence,["wan","windowEnd","admissionOpen","certificateHealthy","revokeHealthy","runtimeIdentityVerified"])||
  !utc(evidence.windowEnd)||evidence.windowEnd<=now||evidence.admissionOpen!==true||evidence.certificateHealthy!==true||evidence.revokeHealthy!==true||evidence.runtimeIdentityVerified!==true||!checkWAN(evidence.wan,now,true))return {reviewDecision:"deny",executionAuthorized:false};
 return {reviewDecision:"eligible-in-hypothetical-gate",executionAuthorized:false};
}
export const operatorPlan=Object.freeze(["review-current-release-and-guard","verify-original-receipt-under-owner-approved-window","verify-fresh-exact-backup-and-restore","review-private-allocations-and-router-wan",
 "stage-disabled-template-review-only","no-executable-activate-mode"]);
export const rollbackPlan=Object.freeze(["close-test-admission","stop-only-verified-pilot-sfu","stop-only-verified-pilot-mux","restore-exact-original-caddy-file-and-image","restore-original-tcp80-443-mapping-with-existing-compose","verify-original-volume-fingerprints-https-acl-backup-and-voice-off","clear-only-reviewed-pilot-markers-after-verified-restoration"]);
if(process.argv[1]===fileURLToPath(import.meta.url)){
 const args=process.argv.slice(2);
 if(args.length===1&&args[0]==="--plan")console.log(JSON.stringify({executionAuthorized:false,steps:operatorPlan,templateReceipt:templateReceipt()}));
 else if(args.length===1&&args[0]==="--rollback-plan")console.log(JSON.stringify({executionAuthorized:false,steps:rollbackPlan}));
 else if(args.length===1&&args[0]==="--check"){
  try{let input="";for await(const chunk of process.stdin){input+=chunk;if(Buffer.byteLength(input)>65536)throw Error();}
   const out=checkManualReview(JSON.parse(input));console.log(JSON.stringify(out));if(!out.preparationReviewReady)process.exitCode=2;
  }catch{console.log(JSON.stringify({preparationReviewReady:false,activationReviewReady:false,executionAuthorized:false,blockers:["invalid-input"],activationBlockers:[]}));process.exitCode=2;}
 } else {console.error("Review only: --plan, --check, --rollback-plan. No apply/activate/rollback execution mode.");process.exitCode=2;}
}
