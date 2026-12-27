import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const compiled=await build({entryPoints:["src/client-cache-domain.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {canonicalCacheOrigin,cacheScopeID,cacheKeyID,validateCacheKey,validateUIRestoration,encodeUIRestoration,decodeUIRestoration,UIRestorationCache,UI_RECORD_MAX}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const scope={origin:"https://cache-fixture.invalid:8443",serverInstance:id(1),profile:{platform:"windows",id:id(2)},accountId:7,authGeneration:3};
const workspace=(spaceId=11,tabId=id(20),s=scope)=>({scope:s,tabId,subject:{kind:"workspace-ui",spaceId}});
const messenger=(channelId=id(30),tabId=id(20),s=scope)=>({scope:s,tabId,subject:{kind:"messenger-ui",channelId}});
const ui=(spaceId=11)=>({schema:1,type:"workspace",view:"tasks",spaceId,tasks:{layout:"board",cardId:123,viewId:0,viewVersion:0}});
const msg=(channelId=id(30))=>({schema:1,type:"messenger",channelId,messageId:id(31),panel:"thread",threadRootId:id(32),scroll:{anchorId:id(33),offset:-8},panes:{leftWidth:240,rightWidth:360,leftCollapsed:false},collapsedCategories:["default-text",id(34)]});
const digest="a".repeat(64);
test("canonical HTTPS origin is exact with port; no credentials, path, fragments or aliases",()=>{
 for(const valid of [scope.origin,"https://cache-fixture.invalid","https://[::1]:8443"])assert.equal(canonicalCacheOrigin(valid),valid);
 for(const bad of ["http://cache-fixture.invalid","https://cache-fixture.invalid:443","https://CACHE-fixture.invalid","https://cache-fixture.invalid/","https://cache-fixture.invalid.","https://a@cache-fixture.invalid","https://cache-fixture.invalid?x=1","https://cache-fixture.invalid#x","https://cache-fixture.invalid/a","https://cache-fixture.invalid:0","https://cache-fixture.invalid:65536","https://cache-fixture.invalid\\a"," https://cache-fixture.invalid","file:///x",null])assert.equal(canonicalCacheOrigin(bad),undefined,String(bad));
});
test("same host different port, instance, profile, platform, account, auth generation and tab never collide",()=>{
 const variants=[scope,{...scope,origin:"https://cache-fixture.invalid:9443"},{...scope,origin:"https://cache-fixture.invalid"},{...scope,serverInstance:id(4)},{...scope,profile:{...scope.profile,id:id(5)}},{...scope,profile:{...scope.profile,platform:"android"}},{...scope,profile:{...scope.profile,platform:"browser-memory"}},{...scope,accountId:8},{...scope,authGeneration:4}];
 assert.equal(new Set(variants.map(cacheScopeID)).size,variants.length);assert.equal(new Set(variants.map(s=>cacheKeyID(workspace(11,id(20),s)))).size,variants.length);
 assert.notEqual(cacheKeyID(workspace()),cacheKeyID(workspace(11,id(21))));assert.notEqual(cacheKeyID(workspace()),cacheKeyID(workspace(12)));assert.notEqual(cacheKeyID(messenger()),cacheKeyID(messenger(id(35))));
 const first=cacheKeyID(workspace());assert.equal(first,cacheKeyID({subject:{spaceId:11,kind:"workspace-ui"},tabId:id(20),scope:{authGeneration:3,accountId:7,profile:{id:id(2),platform:"windows"},serverInstance:id(1),origin:scope.origin}}));
});
test("query and membership generations are exact, never mixed across filters, history or thread",()=>{
 const k={scope,tabId:id(20),subject:{kind:"task-page",spaceId:11,layout:"board",viewId:0,viewVersion:1,filterDigest:digest,offset:0,limit:50}};
 const ids=[k,...[{layout:"table"},{viewId:1},{viewVersion:2},{filterDigest:"b".repeat(64)},{offset:50},{limit:25},{spaceId:12}].map(s=>({...k,subject:{...k.subject,...s}}))].map(cacheKeyID);assert.ok(ids.every(Boolean));assert.equal(new Set(ids).size,ids.length);
 const h={scope,tabId:id(20),subject:{kind:"message-history",channelId:id(30),limit:50,membershipGeneration:1}};
 const threads=[h,{...h,subject:{...h.subject,membershipGeneration:2}},{...h,subject:{...h.subject,before:99}},{...h,subject:{...h.subject,kind:"message-thread",rootId:id(32)}},{...h,subject:{...h.subject,channelId:id(35)}}].map(cacheKeyID);assert.ok(threads.every(Boolean));assert.equal(new Set(threads).size,threads.length);
 assert.equal(cacheKeyID({...h,subject:{...h.subject,limit:51}}),undefined);assert.equal(cacheKeyID({...h,subject:{...h.subject,receiptToken:"secret"}}),undefined);assert.equal(cacheKeyID({...k,subject:{...k.subject,filterDigest:"/etc/path"}}),undefined);
});
test("hostile scope/IDs, unknown properties, getter, prototype and unsupported legacy profile fail closed",()=>{
 for(const bad of [{...scope,accountId:"7"},{...scope,accountId:0},{...scope,authGeneration:-1},{...scope,authGeneration:Infinity},{...scope,serverInstance:"../other"},{...scope,profile:{platform:"android",id:"legacy"}},{...scope,profile:{platform:"android",id:"phara-"+id(2)}},{...scope,profile:{...scope.profile,path:"C:/secret"}},{...scope,origin:"https://evil.invalid/path"},Object.assign(Object.create(scope),{}),{...scope,cookie:"x"}])assert.equal(cacheScopeID(bad),undefined);
 let called=false;const getter={...scope};Object.defineProperty(getter,"origin",{enumerable:true,get(){called=true;return scope.origin;}});assert.equal(cacheScopeID(getter),undefined);assert.equal(called,false);
 for(const bad of [{...workspace(),tabId:"../../x"},{...workspace(),tabId:"00000000-0000-0000-0000-000000000000"},{...workspace(),subject:{kind:"workspace-ui",spaceId:NaN}},{...messenger(),subject:{kind:"messenger-ui",channelId:"https://evil.invalid"}},{...workspace(),subject:{kind:"workspace-ui",spaceId:1,channelId:id(30)}}])assert.equal(validateCacheKey(bad),undefined);
});
test("restoration schema only known scoped IDs, panes, bounded dock and scroll; never arbitrary URLs/data",()=>{
 const v=ui();v.tasks.dock={primaryGroupId:id(50),root:{kind:"split",id:id(51),axis:"x",ratio:.5,first:{kind:"group",id:id(50),tabs:["board"],activeTabId:"board"},second:{kind:"group",id:id(52),tabs:["timeline"],activeTabId:"timeline"}}};v.tasks.timeline={expanded:[1,2],origin:100,scale:2};v.panes={leftWidth:240,leftCollapsed:false};v.scroll={anchorId:123,offset:4};
 const safe=decodeUIRestoration(encodeUIRestoration(v));assert.equal(safe.tasks.dock.root.second.activeTabId,"timeline");assert.equal(safe.tasks.timeline.origin,100);assert.equal(decodeUIRestoration(encodeUIRestoration(msg())).threadRootId,id(32));
 const malformed=[{...v,view:"https://evil.invalid"},{...v,schema:2},{...v,html:"<script>"},{...v,documentId:5},{...v,spaceId:undefined},{...v,panes:{leftWidth:999999,leftCollapsed:false}},{...v,scroll:{anchorId:1,offset:Infinity}},{...v,tasks:{...v.tasks,receiptToken:"private"}},{...v,tasks:{...v.tasks,timeline:{expanded:Array.from({length:513},(_,i)=>i+1),origin:0,scale:0}}},{...v,tasks:{...v.tasks,timeline:{expanded:[1,1],origin:0,scale:0}}},{...v,tasks:{...v.tasks,dock:{...v.tasks.dock,root:{...v.tasks.dock.root,second:{kind:"group",id:id(52),tabs:["board"],activeTabId:"board"}}}}},{...msg(),channelId:undefined},{...msg(),voice:true},{...msg(),panel:"thread",threadRootId:undefined},{...msg(),collapsedCategories:["<script>"]},{...msg(),receiptToken:"secret"}];
 for(const bad of malformed)assert.equal(validateUIRestoration(bad),undefined);
 const cyclic={kind:"split",id:id(53),axis:"x",ratio:.5};cyclic.first=cyclic;cyclic.second=cyclic;assert.equal(validateUIRestoration({...v,tasks:{...v.tasks,dock:{primaryGroupId:id(53),root:cyclic}}}),undefined);
 assert.equal(decodeUIRestoration("x".repeat(UI_RECORD_MAX+1)),undefined);assert.equal(decodeUIRestoration("{"),undefined);
});
test("pending generation rejects superseded, forged, consumed, cross-account and post-logout results",()=>{
 const c=new UIRestorationCache();assert.equal(c.begin(workspace()),undefined);assert.equal(c.read(workspace()),undefined);assert.equal(c.bindVerifiedScope(scope),true);
 const old=c.begin(workspace()),latest=c.begin(workspace());assert.equal(c.commit(old,ui()),false);assert.equal(c.commit({...latest},ui()),false);assert.equal(c.commit(latest,ui()),true);assert.equal(c.commit(latest,ui()),false);
 const first=c.read(workspace());first.tasks.cardId=999;assert.equal(c.read(workspace()).tasks.cardId,123);
 const token=c.begin(workspace()),foreign={...scope,origin:"https://cache-fixture.invalid:9443"};assert.equal(c.bindVerifiedScope(foreign),true);assert.equal(c.read(workspace()),undefined);assert.equal(c.commit(token,ui()),false);assert.equal(c.begin(workspace()),undefined);
 c.bindVerifiedScope(scope);const logout=c.begin(workspace());c.unbind();c.bindVerifiedScope(scope);assert.equal(c.commit(logout,ui()),false);assert.equal(c.read(workspace()),undefined);
 const valid=c.begin(workspace());assert.equal(c.commit(valid,ui(12)),false);assert.equal(c.commit(valid,ui()),false);assert.equal(c.commit(c.begin(workspace()),msg()),false);
 const pending=c.begin(workspace());assert.equal(c.bindVerifiedScope({...scope,accountId:0}),false);assert.equal(c.commit(pending,ui()),false);assert.deepEqual(c.stats(),{entries:0,bytes:0,pending:0});
});
test("LRU bounded by entries, UTF8 byte budget and pending cap, scope invalidation wins over reply",()=>{
 const c=new UIRestorationCache(8192,2,2);c.bindVerifiedScope(scope);const a=workspace(11),b=workspace(12),d=workspace(13);assert.ok(c.commit(c.begin(a),ui(11)));assert.ok(c.commit(c.begin(b),ui(12)));assert.ok(c.read(a));assert.ok(c.commit(c.begin(d),ui(13)));assert.equal(c.read(b),undefined);assert.ok(c.read(a));assert.ok(c.read(d));assert.equal(c.stats().entries,2);
 const waiting=c.begin(a),other=c.begin(d);assert.equal(c.begin(b),undefined);assert.equal(c.invalidateContext({...scope,accountId:8},{kind:"space",id:11}),false);assert.equal(c.invalidateContext(scope,{kind:"space",id:11}),true);assert.equal(c.read(a),undefined);assert.equal(c.commit(waiting,ui(11)),false);assert.ok(c.cancel(other));assert.equal(c.commit(other,ui(13)),false);
 const channel=c.begin(messenger());assert.ok(c.commit(channel,msg()));const lost=c.begin(messenger());assert.ok(c.invalidateContext(scope,{kind:"channel",id:id(30)}));assert.equal(c.read(messenger()),undefined);assert.equal(c.commit(lost,msg()),false);
 assert.ok(c.invalidateContext(scope,{kind:"tab",id:id(20)}));assert.deepEqual(c.stats(),{entries:0,bytes:0,pending:0});
 const one=new UIRestorationCache(1);one.bindVerifiedScope(scope);assert.equal(one.commit(one.begin(a),ui(11)),false);assert.equal(one.stats().bytes,0);assert.throws(()=>new UIRestorationCache(2**30));assert.throws(()=>new UIRestorationCache(100,9));
 const measured=new UIRestorationCache();measured.bindVerifiedScope(scope);measured.commit(measured.begin(a),ui(11));const limit=measured.stats().bytes;const limited=new UIRestorationCache(limit,8);limited.bindVerifiedScope(scope);assert.ok(limited.commit(limited.begin(a),ui(11)));assert.ok(limited.commit(limited.begin(b),ui(12)));assert.equal(limited.stats().bytes,limit);assert.equal(limited.read(a),undefined);assert.equal(limited.read(b).spaceId,12);
});
