// Test-only adapter: exercises the pure cache domain/grant/reconcile together.
// This models a mounted shell as an object, not a DOM or native app. No I/O.
import test from "node:test";
import assert from "node:assert/strict";
import {generateKeyPairSync,sign,verify} from "node:crypto";
import {build} from "esbuild";
const compiled=await build({stdin:{contents:'export * from "./src/client-cache-domain.ts";export * from "./src/client-cache-grant.ts";export * from "./src/client-cache-reconcile.ts";',resolveDir:process.cwd(),loader:"ts"},bundle:true,format:"esm",platform:"node",write:false});
const {UIRestorationCache,CacheReconciliation,cacheKeyID,cacheScopeID,decideCacheRead,canonicalGrantBytes,GRANT_MAX_MS}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const scopeA={origin:"https://cache-integration.invalid:8443",serverInstance:id(1),profile:{platform:"windows",id:id(2)},accountId:7,authGeneration:3};
// Identical object/account IDs are deliberate. Exact port and native profile differ.
const scopeB={...scopeA,origin:"https://cache-integration.invalid:9443",serverInstance:id(10),profile:{platform:"windows",id:id(20)}};
const scopeC={...scopeA,accountId:8,authGeneration:4};
const key=(scope=scopeA,spaceId=11)=>({scope,tabId:id(3),subject:{kind:"workspace-ui",spaceId}});
const view=(cardId,spaceId=11)=>({schema:1,type:"workspace",view:"tasks",spaceId,tasks:{layout:"board",cardId},scroll:{anchorId:cardId,offset:12}});
const now=1_800_000_000_000,boot=id(50),point=(delta=0)=>({bootId:boot,wallMs:now+delta,monoMs:100_000+delta});
const deferred=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {promise,resolve};};
const result=(k,v,permissionGeneration=9)=>({kind:"snapshot",coverage:"complete",key:k,permissionGeneration,view:v});
const {privateKey,publicKey}=generateKeyPairSync("ed25519"); // ephemeral synthetic key only
function trustedFixture(k,{live=true,receipt=false,n=1,permissionGeneration=9}={}){
 const p={schema:1,purpose:"phara-cache-read-v1",grantId:id(100+n),keyId:id(200),scope:k.scope,sessionBinding:id(300+n),revocationGeneration:1,issuedAt:now,expiresAt:now+GRANT_MAX_MS,sessionExpiresAt:now+3_600_000,records:[{key:k,permissionGeneration}]};
 const state={scope:k.scope,bindingId:id(400+n),sessionBinding:p.sessionBinding,sessionExpiresAt:p.sessionExpiresAt,revocationGeneration:p.revocationGeneration,revoked:false,record:{key:k,permissionGeneration,previouslyAuthorized:true},clock:point(5000),...(live?{liveAuthorization:point(4000)}:{}),...(receipt?{grantReceipt:{grantId:p.grantId,received:point(1000),highWater:point(3000)},pinnedKeyId:p.keyId}:{})};
 const grant={algorithm:"ed25519-v1",payload:p,signature:sign(null,canonicalGrantBytes(p),privateKey).toString("base64url")};
 const source={snapshot:()=>state,verifySignature:async input=>input.expectedKeyId===p.keyId&&cacheScopeID(input.scope)===cacheScopeID(k.scope)&&verify(null,input.message,publicKey,Buffer.from(input.signature,"base64url"))};
 return {state,source,grant};
}
function priorRecord(k,v,permissionGeneration=9){const cache=new UIRestorationCache();cache.bindVerifiedScope(k.scope);assert.ok(cache.commit(cache.begin(k),v));return {cache,key:k,permissionGeneration};}
class SyntheticShell {
 constructor(){this.model=new CacheReconciliation();this.selection=undefined;this.frame=undefined;this.trace=[];this.cacheReads=0;this.requests=[];}
 select(k,trust,prior,{allowGrant=false}={}){
  if(this.selection?.binding)this.model.revoke(this.selection.binding);
  else this.model.unbind();
  this.selection={k,trust,prior,allowGrant,binding:undefined,permissionGeneration:undefined};
  // New context has a new neutral frame. A refresh within the context will not replace it.
  this.frame={identity:{},phase:"neutral",view:undefined,focus:"editor",scroll:12};this.trace=[];this.paint("neutral",undefined);return this.selection;
 }
 paint(phase,metadata){this.frame.phase=phase;this.frame.view=metadata;this.trace.push({phase,card:metadata?.tasks?.cardId,space:metadata?.spaceId,identity:this.frame.identity});}
 lock(s){if(this.selection!==s)return;if(s.binding)this.model.revoke(s.binding);s.binding=undefined;s.permissionGeneration=undefined;this.paint("neutral",undefined);}
 async authorization(s){const fingerprint=()=>{const t=s.trust.state;return JSON.stringify([cacheScopeID(t.scope),t.bindingId,t.sessionBinding,t.sessionExpiresAt,t.revocationGeneration,t.revoked,cacheKeyID(t.record.key),t.record.permissionGeneration,t.record.previouslyAuthorized,t.clock]);};const before=fingerprint(),decision=await decideCacheRead(s.k,s.trust.source,s.trust.grant,s.allowGrant);if(this.selection!==s)return;if(before!==fingerprint()){this.lock(s);return;}
  if(decision.status!=="read-live"&&decision.status!=="read-granted"){this.lock(s);return;}
  const state=s.trust.state;
  if(s.permissionGeneration!==undefined&&state.record.permissionGeneration!==s.permissionGeneration){this.lock(s);return;}
  // Synthetic broker would atomically advance a protected high-water before releasing any grant data.
  if(decision.status==="read-granted")state.grantReceipt.highWater=decision.observedClock;
  return {status:decision.status,permissionGeneration:state.record.permissionGeneration,monoMs:decision.observedClock.monoMs};
 }
 async hydrate(){const s=this.selection,auth=await this.authorization(s);if(!auth||this.selection!==s)return false;
  // Only after admitted exact record access, never on a remembered hint alone.
  const prior=s.prior;let candidate;
  if(prior&&cacheKeyID(prior.key)===cacheKeyID(s.k)&&prior.permissionGeneration===auth.permissionGeneration){this.cacheReads++;const metadata=prior.cache.read(s.k);if(metadata)candidate={key:s.k,permissionGeneration:auth.permissionGeneration,view:metadata};}
  s.binding=this.model.bindVerifiedScope(s.k.scope);s.permissionGeneration=auth.permissionGeneration;
  if(!s.binding||!this.model.open(s.binding,s.k,s.permissionGeneration,candidate)){this.lock(s);return false;}
  const p=this.model.projection(s.binding);this.paint(p.phase,p.view);return true;
 }
 async refresh(response){const s=this.selection,auth=await this.authorization(s);if(!auth||this.selection!==s||!s.binding)return "ignored";
  // Local read grant is not authority for data fetch. Fast live auth must complete first.
  if(auth.status!=="read-live"){this.requests.push("auth-check");return "auth-check-required";}
  const operation=this.model.begin(s.binding,auth.monoMs);if(!operation)return "ignored";
  s.operation=operation;this.requests.push("metadata-refresh");const before=this.model.projection(s.binding);this.paint(before.phase,before.view);
  const received=await response;if(this.selection!==s||operation.signal.aborted)return "ignored";
  const current=await this.authorization(s);if(!current||this.selection!==s||!s.binding||operation.signal.aborted)return "ignored";if(current.status!=="read-live"){this.model.cancel(s.binding,operation);s.operation=undefined;const stale=this.model.projection(s.binding);this.paint(stale.phase,stale.view);return "auth-check-required";}
  const outcome=this.model.complete(s.binding,operation,received,current.monoMs);s.operation=undefined;const after=this.model.projection(s.binding);this.paint(after.phase,after.view);return outcome;
 }
 async recheck(){const s=this.selection,auth=await this.authorization(s);if(auth?.status==="read-granted"&&this.selection===s&&s.binding&&s.operation){this.model.cancel(s.binding,s.operation);s.operation=undefined;const stale=this.model.projection(s.binding);this.paint(stale.phase,stale.view);}return !!auth;}
}
const tick=()=>new Promise(resolve=>setImmediate(resolve));
test("warm exact view is shown before deferred refresh; same synthetic mounted frame/focus/scroll, no neutral flash",async()=>{
 const s=new SyntheticShell(),k=key(),trust=trustedFixture(k),cached=priorRecord(k,view(111));s.select(k,trust,cached);assert.ok(await s.hydrate());assert.equal(s.frame.view.tasks.cardId,111);const frame=s.frame,identity=frame.identity;
 const response=deferred(),refresh=s.refresh(response.promise);await tick();assert.equal(s.frame.phase,"refreshing");assert.equal(s.frame.view.tasks.cardId,111);assert.equal(s.frame,frame);assert.equal(s.frame.focus,"editor");assert.equal(s.frame.scroll,12);
 response.resolve(result(k,view(112)));assert.equal(await refresh,"applied");assert.equal(s.frame,frame);assert.equal(s.frame.view.tasks.cardId,112);assert.ok(s.trace.slice(1).every(t=>t.identity===identity&&t.card!==undefined));assert.deepEqual(s.requests,["metadata-refresh"]);assert.equal(s.cacheReads,1);
});
test("cold without grant waits only for verified auth, then prior view before full response; no guessed permission",async()=>{
 const s=new SyntheticShell(),k=key(),trust=trustedFixture(k,{live:false,receipt:true}),cached=priorRecord(k,view(211));s.select(k,trust,cached);assert.equal(await s.hydrate(),false);assert.equal(s.cacheReads,0);assert.equal(s.frame.view,undefined);assert.deepEqual(s.requests,[]);
 trust.state.liveAuthorization=point(5000);assert.ok(await s.hydrate());assert.equal(s.frame.view.tasks.cardId,211);const response=deferred(),refresh=s.refresh(response.promise);await tick();assert.equal(s.frame.view.tasks.cardId,211);response.resolve(result(k,view(212)));assert.equal(await refresh,"applied");assert.equal(s.frame.view.tasks.cardId,212);
 // Explicit deep-link target is a different space: stale prior route cannot win.
 const explicit=key(scopeA,12),otherTrust=trustedFixture(explicit,{n:2});s.select(explicit,otherTrust,cached);assert.ok(await s.hydrate());assert.equal(s.frame.view,undefined);const next=deferred(),p=s.refresh(next.promise);await tick();next.resolve(result(explicit,view(220,12)));assert.equal(await p,"applied");assert.equal(s.frame.view.spaceId,12);
});
test("two exact origins/ports and different accounts with equal object IDs cannot flash or apply old replies",async()=>{
 const s=new SyntheticShell(),a=key(scopeA),b=key(scopeB),c=key(scopeC),cacheA=priorRecord(a,view(311)),cacheB=priorRecord(b,view(321)),cacheC=priorRecord(c,view(331));
 s.select(a,trustedFixture(a,{n:1}),cacheA);assert.ok(await s.hydrate());const old=deferred(),pendingA=s.refresh(old.promise);await tick();assert.equal(s.frame.view.tasks.cardId,311);
 s.select(b,trustedFixture(b,{n:2}),cacheA);assert.equal(s.frame.view,undefined);assert.ok(await s.hydrate());assert.equal(s.frame.view,undefined); // exact key mismatch cannot read A
 s.select(b,trustedFixture(b,{n:3}),cacheB);assert.ok(await s.hydrate());assert.equal(s.frame.view.tasks.cardId,321);const wrong=deferred(),pendingB=s.refresh(wrong.promise);await tick();old.resolve(result(a,view(399)));assert.equal(await pendingA,"ignored");assert.equal(s.frame.view.tasks.cardId,321);
 s.select(c,trustedFixture(c,{n:4}),cacheC);assert.equal(s.frame.view,undefined);assert.ok(await s.hydrate());assert.equal(s.frame.view.tasks.cardId,331);wrong.resolve(result(b,view(398)));assert.equal(await pendingB,"ignored");assert.equal(s.frame.view.tasks.cardId,331);assert.ok(s.trace.every(t=>t.card===undefined||t.card===331));
});
test("synthetic valid local grant only shows stale metadata; expired grant/revoke closes before delayed data",async()=>{
 const s=new SyntheticShell(),k=key(),trust=trustedFixture(k,{live:false,receipt:true,n:5}),cached=priorRecord(k,view(411));s.select(k,trust,cached,{allowGrant:true});assert.ok(await s.hydrate());assert.equal(s.frame.view.tasks.cardId,411);assert.equal(await s.refresh(Promise.resolve(result(k,view(412)))),"auth-check-required");assert.deepEqual(s.requests,["auth-check"]);assert.equal(s.frame.view.tasks.cardId,411);
 trust.state.liveAuthorization=point(5000);const background=deferred(),warm=s.refresh(background.promise);await tick();assert.equal(s.frame.view.tasks.cardId,411);const sameFrame=s.frame;trust.state.clock=point(40_000);assert.ok(await s.recheck());assert.equal(s.frame.phase,"stale");assert.equal(s.frame,sameFrame);background.resolve(result(k,view(413)));assert.equal(await warm,"ignored");assert.equal(s.frame.view.tasks.cardId,411);trust.state.clock=point(GRANT_MAX_MS);assert.equal(await s.recheck(),false);assert.equal(s.frame.view,undefined);
 const live=trustedFixture(k,{n:6});s.select(k,live,cached);assert.ok(await s.hydrate());const response=deferred(),p=s.refresh(response.promise);await tick();assert.equal(s.frame.view.tasks.cardId,411);live.state.revoked=true;assert.equal(await s.recheck(),false);assert.equal(s.frame.view,undefined);response.resolve(result(k,view(499)));assert.equal(await p,"ignored");assert.equal(s.frame.view,undefined);
});
test("permission-generation change and expired live check clear state; no ACK, content or mutation on cached read",async()=>{
 const s=new SyntheticShell(),k=key(),trust=trustedFixture(k,{n:7}),cached=priorRecord(k,view(511));s.select(k,trust,cached);assert.ok(await s.hydrate());const response=deferred(),p=s.refresh(response.promise);await tick();trust.state.record.permissionGeneration++;response.resolve(result(k,view(599)));assert.equal(await p,"ignored");assert.equal(s.frame.view,undefined);
 const stale=trustedFixture(k,{n:8});s.select(k,stale,cached);assert.ok(await s.hydrate());stale.state.clock=point(60_000);assert.equal(await s.recheck(),false);assert.equal(s.frame.view,undefined);
 const denied=trustedFixture(k,{n:9});denied.state.record.previouslyAuthorized=false;s.select(k,denied,cached);const reads=s.cacheReads;assert.equal(await s.hydrate(),false);assert.equal(s.cacheReads,reads);assert.equal(s.frame.view,undefined);
 assert.ok(s.requests.every(r=>r==="auth-check"||r==="metadata-refresh"));for(const frame of s.trace){assert.ok(!("ack" in frame));assert.ok(!("message" in frame));assert.ok(!("mutation" in frame));}
});
