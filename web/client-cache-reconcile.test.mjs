import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const compiled=await build({entryPoints:["src/client-cache-reconcile.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {CacheReconciliation,MAX_AUTOMATIC_RETRIES,MAX_RETRY_DELAY}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const scope={origin:"https://reconcile-fixture.invalid:8443",serverInstance:id(1),profile:{platform:"windows",id:id(2)},accountId:7,authGeneration:3};
const k={scope,tabId:id(3),subject:{kind:"workspace-ui",spaceId:11}},other={...k,subject:{kind:"workspace-ui",spaceId:12}};
const chat={scope,tabId:id(3),subject:{kind:"messenger-ui",channelId:id(4)}};
const history={scope,tabId:id(3),subject:{kind:"message-history",channelId:id(4),limit:50,membershipGeneration:2}};
const view=(cardId=123,spaceId=11)=>({schema:1,type:"workspace",view:"tasks",spaceId,tasks:{layout:"board",cardId}});
const msg={schema:1,type:"messenger",channelId:id(4),messageId:id(5)};
const revision=value=>({kind:"version",value}),cursor=value=>({kind:"cursor",value});
const candidate=(value=view(),key=k,evidence)=>({key,permissionGeneration:9,view:value,...(evidence?{revision:evidence}:{})});
const snap=(value=view(),key=k,evidence)=>({kind:"snapshot",key,permissionGeneration:9,coverage:"complete",...(value?{view:value}:{}),...(evidence?{revision:evidence}:{})});
const outcome=(kind,key=k,extra={})=>({kind,key,permissionGeneration:9,...extra});
function fixture(key=k,cached=candidate()){const r=new CacheReconciliation(),b=r.bindVerifiedScope(scope);assert.ok(b);assert.ok(r.open(b,key,9,cached));return {r,b};}
const complete=(f,op,value,now=100)=>f.r.complete(f.b,op,value,now);
const projection=f=>f.r.projection(f.b);
test("admitted exact cached metadata remains visible while refreshing; unversioned complete snapshot only",()=>{
 const f=fixture();assert.equal(projection(f).phase,"stale");const copy=projection(f).view;copy.tasks.cardId=999;assert.equal(projection(f).view.tasks.cardId,123);
 const op=f.r.begin(f.b,10);assert.ok(op);assert.equal(projection(f).phase,"refreshing");assert.equal(projection(f).view.tasks.cardId,123);assert.equal(complete(f,op,snap(view(124))),"applied");assert.equal(projection(f).phase,"fresh");assert.equal(projection(f).view.tasks.cardId,124);assert.equal(projection(f).observedRevision,undefined);assert.equal(projection(f).needsSnapshot,true);
 const cold=fixture(k,{...candidate(),permissionGeneration:8});assert.equal(projection(cold).phase,"neutral");assert.equal(projection(cold).view,undefined);assert.equal(cold.r.begin(cold.b,10).requireSnapshot,true);
 const wrong=fixture(k,candidate(view(123,12),other));assert.equal(projection(wrong).view,undefined);
 const partial=f.r.begin(f.b,101);assert.equal(complete(f,partial,{...snap(view(125)),coverage:"partial"},102),"error");assert.equal(projection(f).view.tasks.cardId,124);
});
test("out-of-order refresh, supersession, canceled operations and stale query/account tokens cannot apply",()=>{
 const f=fixture();const old=f.r.begin(f.b,10),newer=f.r.begin(f.b,11);assert.ok(old.signal.aborted);assert.equal(complete(f,old,outcome("removed")),"ignored");assert.equal(complete(f,{...newer},snap(view(555))),"ignored");assert.equal(complete(f,newer,snap(view(222))),"applied");assert.equal(projection(f).view.tasks.cardId,222);
 const cancelled=f.r.begin(f.b,101);assert.ok(f.r.cancel(f.b,cancelled));assert.ok(cancelled.signal.aborted);assert.equal(complete(f,cancelled,snap(view(1)),102),"ignored");
 const stale=f.r.begin(f.b,103);assert.ok(f.r.open(f.b,other,9,candidate(view(333,12),other)));assert.ok(stale.signal.aborted);assert.equal(complete(f,stale,{kind:"session-expired",key:k},104),"ignored");assert.equal(projection(f).view.spaceId,12);
 const pending=f.r.begin(f.b,105),newScope={...scope,origin:"https://reconcile-fixture.invalid:9443",accountId:8},foreign={...other,scope:newScope};const next=f.r.bindVerifiedScope(newScope);assert.ok(pending.signal.aborted);assert.ok(f.r.open(next,foreign,9,candidate(view(444,12),foreign)));assert.equal(f.r.complete(f.b,pending,snap(view(1,12),other),106),"ignored");assert.equal(f.r.revoke(f.b),false);assert.equal(f.r.projection(next).view.tasks.cardId,444);assert.equal(f.r.projection(f.b).view,undefined);assert.equal(f.r.open({...next},foreign,9),false);
});
test("server version regression waits bounded retry, exact unchanged proof only, no invented version",()=>{
 const f=fixture(k,candidate(view(),k,revision(5)));let op=f.r.begin(f.b,10);assert.equal(complete(f,op,snap(view(1),k,revision(4)),11),"retry");assert.equal(projection(f).view.tasks.cardId,123);assert.equal(projection(f).observedRevision.value,5);assert.equal(projection(f).retryAt,261);assert.equal(f.r.begin(f.b,260),undefined);op=f.r.begin(f.b,261);assert.equal(op.requireSnapshot,true);assert.equal(complete(f,op,snap(view(124),k,revision(6)),262),"applied");assert.equal(projection(f).observedRevision.value,6);
 op=f.r.begin(f.b,263);assert.equal(complete(f,op,outcome("unchanged",k,{revision:revision(6)}),264),"unchanged");assert.equal(projection(f).phase,"fresh");
 op=f.r.begin(f.b,265);assert.equal(complete(f,op,snap(view(1)),266),"retry");assert.equal(projection(f).view,undefined);assert.equal(projection(f).observedRevision,undefined);assert.equal(projection(f).needsSnapshot,true);
 const unversioned=fixture();op=unversioned.r.begin(unversioned.b,10);assert.equal(complete(unversioned,op,outcome("unchanged",k,{revision:revision(1)})),"retry");assert.equal(projection(unversioned).view,undefined);
});
test("local view edit fences old snapshot/unchanged without advancing its revision; removal still wins",()=>{
 const f=fixture(k,candidate(view(),k,revision(5)));let op=f.r.begin(f.b,10);assert.ok(f.r.updateLocalView(f.b,view(777)));assert.equal(complete(f,op,snap(view(124),k,revision(6))),"local-edit-kept");assert.equal(projection(f).view.tasks.cardId,777);assert.equal(projection(f).observedRevision.value,5);assert.equal(projection(f).needsSnapshot,true);assert.equal(projection(f).phase,"stale");
 op=f.r.begin(f.b,101);assert.equal(op.requireSnapshot,true);assert.equal(complete(f,op,snap(view(777),k,revision(6)),102),"applied");op=f.r.begin(f.b,103);assert.ok(f.r.updateLocalView(f.b,view(888)));assert.equal(complete(f,op,outcome("unchanged",k,{revision:revision(6)}),104),"local-edit-kept");assert.equal(projection(f).view.tasks.cardId,888);assert.equal(projection(f).needsSnapshot,true);
 op=f.r.begin(f.b,105);assert.ok(f.r.updateLocalView(f.b,view(999)));assert.equal(complete(f,op,outcome("removed"),106),"invalidated");assert.equal(projection(f).view,undefined);assert.equal(f.r.begin(f.b,107),undefined);assert.equal(f.r.updateLocalView(f.b,view()),false);assert.ok(f.r.open(f.b,k,9,candidate(view(1),k,revision(5))));assert.equal(projection(f).view,undefined);op=f.r.begin(f.b,107);assert.equal(op.requireSnapshot,true);assert.equal(complete(f,op,snap(view(1),k,revision(5)),108),"retry");assert.equal(projection(f).view,undefined);
});
test("permission generation, context removal and logout immediately clear projection and abort pending",()=>{
 const f=fixture();let op=f.r.begin(f.b,10);assert.equal(complete(f,op,{...snap(),permissionGeneration:10}),"locked");assert.equal(projection(f).view,undefined);assert.equal(f.r.restart(f.b),false);
 assert.ok(f.r.open(f.b,chat,9,candidate(msg,chat)));op=f.r.begin(f.b,20);assert.equal(f.r.invalidateContext(f.b,{kind:"channel",id:id(99)}),false);assert.ok(f.r.invalidateContext(f.b,{kind:"channel",id:id(4)}));assert.ok(op.signal.aborted);assert.equal(complete(f,op,snap(msg,chat)),"ignored");assert.equal(projection(f).view,undefined);
 assert.ok(f.r.open(f.b,k,9,candidate()));op=f.r.begin(f.b,30);assert.ok(f.r.invalidateKey(f.b,k));assert.ok(op.signal.aborted);assert.equal(complete(f,op,snap()),"ignored");
 assert.ok(f.r.open(f.b,k,9,candidate()));op=f.r.begin(f.b,31);assert.equal(complete(f,op,outcome("permission-denied")),"locked");assert.equal(projection(f).view,undefined);
 assert.ok(f.r.open(f.b,k,9,candidate()));op=f.r.begin(f.b,32);assert.ok(f.r.revoke(f.b));assert.ok(op.signal.aborted);const rebound=f.r.bindVerifiedScope(scope);assert.notEqual(rebound,f.b);assert.equal(complete(f,op,snap()),"ignored");assert.equal(f.r.projection(rebound).view,undefined);
 assert.ok(f.r.open(rebound,k,9,candidate()));op=f.r.begin(rebound,33);assert.equal(f.r.complete(rebound,op,{kind:"session-expired",key:k},34),"locked");assert.equal(f.r.projection(rebound).view,undefined);assert.equal(f.r.begin(rebound,35),undefined);
});
test("bounded retry deadlines, no retry storm, explicit restart and monotonic rollback fail closed",()=>{
 const f=fixture();let op=f.r.begin(f.b,1);assert.equal(complete(f,op,outcome("transient",k,{retryAfterMs:1500}),10),"retry");assert.equal(projection(f).retryAt,1510);assert.equal(f.r.begin(f.b,1509),undefined);op=f.r.begin(f.b,1510);assert.equal(op.attempt,2);assert.equal(complete(f,op,outcome("transient"),1511),"retry");assert.equal(projection(f).retryAt,2511);op=f.r.begin(f.b,2511);assert.equal(op.attempt,MAX_AUTOMATIC_RETRIES+1);assert.equal(complete(f,op,outcome("transient"),2512),"error");assert.equal(f.r.begin(f.b,99999),undefined);assert.equal(projection(f).view.tasks.cardId,123);assert.ok(f.r.restart(f.b));op=f.r.begin(f.b,100000);assert.equal(op.attempt,1);assert.equal(complete(f,op,outcome("transient",k,{retryAfterMs:MAX_RETRY_DELAY+1}),100001),"error");assert.equal(f.r.begin(f.b,200000),undefined);
 assert.ok(f.r.restart(f.b));op=f.r.begin(f.b,200001);assert.equal(complete(f,op,snap(),200000),"locked");assert.equal(projection(f).view,undefined);
});
test("gap requires one complete replacement and never advances cursor without accepted coverage",()=>{
 const f=fixture(k,candidate(view(),k,cursor(8)));let op=f.r.begin(f.b,10);assert.equal(complete(f,op,outcome("gap"),11),"retry");assert.equal(projection(f).view,undefined);assert.equal(projection(f).observedRevision,undefined);op=f.r.begin(f.b,261);assert.equal(op.requireSnapshot,true);assert.equal(complete(f,op,outcome("gap"),262),"error");assert.equal(projection(f).needsSnapshot,true);assert.equal(f.r.begin(f.b,1000),undefined);
 assert.ok(f.r.restart(f.b));op=f.r.begin(f.b,1001);assert.equal(complete(f,op,snap(view(3),k,cursor(7)),1002),"retry");assert.equal(projection(f).view,undefined);op=f.r.begin(f.b,1252);assert.equal(complete(f,op,snap(view(3),k,cursor(10)),1253),"applied");assert.equal(projection(f).observedRevision.value,10);
});
test("scoped content keys carry no private payload or receipt/ACK/mutation; query change fences old response",()=>{
 const f=fixture(history,candidate(msg,chat));assert.equal(projection(f).view,undefined);let op=f.r.begin(f.b,10);assert.equal(complete(f,op,snap(null,history,cursor(50)),11),"applied");assert.equal(projection(f).observedRevision.value,50);assert.equal(projection(f).view,undefined);
 op=f.r.begin(f.b,12);assert.equal(complete(f,op,{...snap(null,history,cursor(51)),messages:["private"],receiptToken:"x",ack:51},13),"error");assert.equal(projection(f).observedRevision.value,50);assert.equal(projection(f).view,undefined);assert.ok(!("messages" in projection(f)));assert.ok(!("ack" in projection(f)));assert.ok(!("mutation" in projection(f)));
 assert.ok(f.r.restart(f.b));op=f.r.begin(f.b,14);const otherPage={...history,subject:{...history.subject,before:50}};assert.ok(f.r.open(f.b,otherPage,9));assert.ok(op.signal.aborted);assert.equal(complete(f,op,snap(null,history,cursor(51)),15),"ignored");assert.equal(projection(f).observedRevision,undefined);
 op=f.r.begin(f.b,16);assert.equal(complete(f,op,snap(msg,otherPage,cursor(51)),17),"error");assert.equal(projection(f).observedRevision,undefined);
});
