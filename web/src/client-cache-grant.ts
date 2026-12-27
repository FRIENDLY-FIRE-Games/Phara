/** Pure auth/read-grant decision prototype, never an application entry point. */
import {cacheKeyID,cacheScopeID,validateCacheKey,validateCacheScope,strictCacheObject as shape,validCacheUUID as uuid,validCacheInteger as int,type CacheKey,type CacheScope} from "./client-cache-domain.js";
export const GRANT_MAX_MS=5*60_000,GRANT_MAX_RECORDS=16,GRANT_MAX_BYTES=32*1024;
const FRESH_AUTH_MS=30_000,MAX_CLOCK_DRIFT_MS=1000,MAX_ISSUE_RECEIVE_MS=30_000;
const PURPOSE="phara-cache-read-v1" as const,ALGORITHM="ed25519-v1" as const;
const encoder=new TextEncoder();
const signaturePattern=/^[A-Za-z0-9_-]{85}[AQgw]$/; // canonical base64url for 64 bytes
export type CacheGrantRecord={key:CacheKey;permissionGeneration:number};
export type CacheGrant={schema:1;purpose:typeof PURPOSE;grantId:string;keyId:string;scope:CacheScope;sessionBinding:string;revocationGeneration:number;issuedAt:number;expiresAt:number;sessionExpiresAt:number;records:CacheGrantRecord[]};
export type CacheGrantEnvelope={algorithm:typeof ALGORITHM;payload:CacheGrant;signature:string};
const wall=(v:unknown):v is number=>int(v,1,8_640_000_000_000_000);
const mono=(v:unknown):v is number=>int(v,0,8_640_000_000_000_000);
function grantRecord(value:unknown):CacheGrantRecord|undefined{const x=shape(value,["key","permissionGeneration"]);if(!x||!int(x.permissionGeneration))return;const key=validateCacheKey(x.key);if(key)return {key,permissionGeneration:x.permissionGeneration};}
function payload(value:unknown):CacheGrant|undefined{
 const p=shape(value,["schema","purpose","grantId","keyId","scope","sessionBinding","revocationGeneration","issuedAt","expiresAt","sessionExpiresAt","records"]);
 if(!p||p.schema!==1||p.purpose!==PURPOSE||!uuid(p.grantId)||!uuid(p.keyId)||!uuid(p.sessionBinding)||!int(p.revocationGeneration)||!wall(p.issuedAt)||!wall(p.expiresAt)||!wall(p.sessionExpiresAt)||p.expiresAt<=p.issuedAt||p.expiresAt-p.issuedAt>GRANT_MAX_MS||p.expiresAt>p.sessionExpiresAt||!Array.isArray(p.records)||p.records.length<1||p.records.length>GRANT_MAX_RECORDS)return;
 const scope=validateCacheScope(p.scope);if(!scope||scope.profile.platform==="browser-memory")return;
 const records:CacheGrantRecord[]=[],seen=new Set<string>();const scopeId=cacheScopeID(scope);
 for(let i=0;i<p.records.length;i++){
  const descriptor=Object.getOwnPropertyDescriptor(p.records,String(i));if(!descriptor||!("value" in descriptor))return;
  const r=grantRecord(descriptor.value),id=r&&cacheKeyID(r.key);if(!r||!id||seen.has(id)||cacheScopeID(r.key.scope)!==scopeId)return;seen.add(id);records.push(r);
 }
 if(Reflect.ownKeys(p.records).length!==records.length+1)return;
 records.sort((a,b)=>{const x=cacheKeyID(a.key)!,y=cacheKeyID(b.key)!;return x<y?-1:x>y?1:0;});
 return {schema:1,purpose:PURPOSE,grantId:p.grantId,keyId:p.keyId,scope,sessionBinding:p.sessionBinding,revocationGeneration:p.revocationGeneration,issuedAt:p.issuedAt,expiresAt:p.expiresAt,sessionExpiresAt:p.sessionExpiresAt,records};
}
function signedBytes(p:CacheGrant){return encoder.encode(PURPOSE+"\n"+JSON.stringify(p));}
export function validateCacheGrant(value:unknown):CacheGrantEnvelope|undefined{try{
 const e=shape(value,["algorithm","payload","signature"]);if(!e||e.algorithm!==ALGORITHM||typeof e.signature!=="string"||!signaturePattern.test(e.signature))return;
 const p=payload(e.payload);if(!p||signedBytes(p).length>GRANT_MAX_BYTES)return;return {algorithm:ALGORITHM,payload:p,signature:e.signature};
}catch{return;}}
export function decodeCacheGrant(raw:unknown):CacheGrantEnvelope|undefined{if(typeof raw!=="string"||raw.length>GRANT_MAX_BYTES||encoder.encode(raw).length>GRANT_MAX_BYTES)return;try{return validateCacheGrant(JSON.parse(raw));}catch{return;}}
/** Exact canonical bytes; only a pinned, independently trusted verifier may authenticate them. */
export function canonicalGrantBytes(value:unknown):Uint8Array|undefined{try{const p=payload(value);if(!p)return;const bytes=signedBytes(p);if(bytes.length<=GRANT_MAX_BYTES)return bytes;}catch{return;}}
export type ClockPoint={bootId:string;wallMs:number;monoMs:number};
function clock(value:unknown):ClockPoint|undefined{const t=shape(value,["bootId","wallMs","monoMs"]);if(t&&uuid(t.bootId)&&wall(t.wallMs)&&mono(t.monoMs))return {bootId:t.bootId,wallMs:t.wallMs,monoMs:t.monoMs};}
/** No rollback, boot change or uncertain clock. Monotonic elapsed cannot extend a lease. */
function elapsed(from:ClockPoint,to:ClockPoint):number|undefined{
 if(from.bootId!==to.bootId||to.wallMs<from.wallMs||to.monoMs<from.monoMs)return;
 const monotonic=to.monoMs-from.monoMs,calendar=to.wallMs-from.wallMs;if(Math.abs(calendar-monotonic)>MAX_CLOCK_DRIFT_MS)return;return Math.max(monotonic,calendar);
}
function clockEqual(a:ClockPoint,b:ClockPoint){return a.bootId===b.bootId&&a.wallMs===b.wallMs&&a.monoMs===b.monoMs;}
export type TrustedCacheReadSnapshot={
 scope:CacheScope;bindingId:string;sessionBinding:string;sessionExpiresAt:number;revocationGeneration:number;revoked:boolean;
 record:CacheGrantRecord&{previouslyAuthorized:boolean};clock:ClockPoint;
 /** Fresh verified server session AND exact record access, not remembered account or URL. */
 liveAuthorization?:ClockPoint;
 /** Protected anchor/high-water from authenticated grant receipt; never renderer supplied. */
 grantReceipt?:{grantId:string;received:ClockPoint;highWater:ClockPoint};pinnedKeyId?:string;
};
export type TrustedCacheGrantSource={
 snapshot():TrustedCacheReadSnapshot|undefined;
 /** Implementation belongs to a reviewed native broker with pre-established key pin. No key/URL from the grant. */
 verifySignature(input:{algorithm:typeof ALGORITHM;scope:CacheScope;expectedKeyId:string;message:Uint8Array;signature:string}):Promise<boolean>;
};
function snapshot(value:unknown):TrustedCacheReadSnapshot|undefined{try{
 const s=shape(value,["scope","bindingId","sessionBinding","sessionExpiresAt","revocationGeneration","revoked","record","clock"],["liveAuthorization","grantReceipt","pinnedKeyId"]);if(!s||!uuid(s.bindingId)||!uuid(s.sessionBinding)||!wall(s.sessionExpiresAt)||!int(s.revocationGeneration)||typeof s.revoked!=="boolean"||s.pinnedKeyId!==undefined&&!uuid(s.pinnedKeyId))return;
 const scope=validateCacheScope(s.scope),now=clock(s.clock),r=shape(s.record,["key","permissionGeneration","previouslyAuthorized"]);if(!scope||!now||!r||!int(r.permissionGeneration)||typeof r.previouslyAuthorized!=="boolean")return;
 const key=validateCacheKey(r.key);if(!key||cacheScopeID(key.scope)!==cacheScopeID(scope))return;
 const live=s.liveAuthorization===undefined?undefined:clock(s.liveAuthorization);if(s.liveAuthorization!==undefined&&!live)return;
 let grantReceipt:TrustedCacheReadSnapshot["grantReceipt"];
 if(s.grantReceipt!==undefined){const g=shape(s.grantReceipt,["grantId","received","highWater"]);if(!g||!uuid(g.grantId))return;const received=clock(g.received),highWater=clock(g.highWater);if(!received||!highWater)return;grantReceipt={grantId:g.grantId,received,highWater};}
 return {scope,bindingId:s.bindingId,sessionBinding:s.sessionBinding,sessionExpiresAt:s.sessionExpiresAt,revocationGeneration:s.revocationGeneration,revoked:s.revoked,record:{key,permissionGeneration:r.permissionGeneration,previouslyAuthorized:r.previouslyAuthorized},clock:now,liveAuthorization:live,grantReceipt,pinnedKeyId:s.pinnedKeyId as string|undefined};
}catch{return;}}
function current(source:TrustedCacheGrantSource){try{return snapshot(source.snapshot());}catch{return;}}
function sameCurrent(a:TrustedCacheReadSnapshot,b:TrustedCacheReadSnapshot){return cacheScopeID(a.scope)===cacheScopeID(b.scope)&&a.bindingId===b.bindingId&&a.sessionBinding===b.sessionBinding&&a.sessionExpiresAt===b.sessionExpiresAt&&a.revocationGeneration===b.revocationGeneration&&a.pinnedKeyId===b.pinnedKeyId&&cacheKeyID(a.record.key)===cacheKeyID(b.record.key)&&a.record.permissionGeneration===b.record.permissionGeneration&&a.record.previouslyAuthorized===b.record.previouslyAuthorized&&elapsed(a.clock,b.clock)!==undefined;}
function currentRecord(s:TrustedCacheReadSnapshot,keyId:string){return !s.revoked&&s.record.previouslyAuthorized&&cacheKeyID(s.record.key)===keyId&&s.clock.wallMs<s.sessionExpiresAt;}
function liveReady(s:TrustedCacheReadSnapshot){const t=s.liveAuthorization;if(!t)return false;const age=elapsed(t,s.clock);return age!==undefined&&age<=FRESH_AUTH_MS&&t.wallMs+age<s.sessionExpiresAt;}
function grantReady(p:CacheGrant,s:TrustedCacheReadSnapshot,keyId:string){
 const g=s.grantReceipt;if(!g||s.pinnedKeyId!==p.keyId||g.grantId!==p.grantId||cacheScopeID(p.scope)!==cacheScopeID(s.scope)||s.sessionBinding!==p.sessionBinding||s.sessionExpiresAt!==p.sessionExpiresAt||s.revocationGeneration!==p.revocationGeneration||!p.records.some(r=>cacheKeyID(r.key)===keyId&&r.permissionGeneration===s.record.permissionGeneration))return false;
 const passed=elapsed(g.received,s.clock);if(passed===undefined||elapsed(g.received,g.highWater)===undefined||elapsed(g.highWater,s.clock)===undefined||g.received.wallMs<p.issuedAt||g.received.wallMs-p.issuedAt>MAX_ISSUE_RECEIVE_MS||g.received.wallMs>=p.expiresAt)return false;
 return Math.max(s.clock.wallMs,g.received.wallMs+passed)<p.expiresAt;
}
export type CacheReadDecision={status:"auth-check-required"|"locked"}|{status:"read-live"|"read-granted";observedClock:ClockPoint};
const authRequired=():CacheReadDecision=>({status:"auth-check-required"});
const locked=():CacheReadDecision=>({status:"locked"});
/**
 * Structural prototype ONLY. Trusted source must be a host-owned interface,
 * never exposed for a renderer to provide. Default grant gate OFF. No mutation,
 * network API or receipt privilege is returned by any decision. Before releasing
 * data a real broker must recheck and atomically advance the protected high-water.
 */
export async function decideCacheRead(key:unknown,source:TrustedCacheGrantSource,grant?:unknown,allowGrant=false):Promise<CacheReadDecision>{
 const parsedKey=validateCacheKey(key),keyId=parsedKey&&cacheKeyID(parsedKey);if(!keyId)return locked();
 const first=current(source);if(!first)return authRequired();if(!currentRecord(first,keyId))return locked();
 if(liveReady(first))return {status:"read-live",observedClock:first.clock};
 if(!allowGrant||first.scope.profile.platform==="browser-memory")return authRequired();
 const envelope=validateCacheGrant(grant);if(!envelope||!grantReady(envelope.payload,first,keyId))return authRequired();
 let verified=false;try{verified=(await source.verifySignature({algorithm:ALGORITHM,scope:first.scope,expectedKeyId:first.pinnedKeyId!,message:signedBytes(envelope.payload),signature:envelope.signature}))===true;}catch{return authRequired();}if(!verified)return authRequired();
 const last=current(source);if(!last||!sameCurrent(first,last)||!currentRecord(last,keyId))return locked();
 const a=first.grantReceipt!,b=last.grantReceipt;if(!b||a.grantId!==b.grantId||!clockEqual(a.received,b.received)||elapsed(a.highWater,b.highWater)===undefined||!grantReady(envelope.payload,last,keyId))return authRequired();
 return {status:"read-granted",observedClock:last.clock};
}
