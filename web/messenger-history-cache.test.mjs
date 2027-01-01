import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const compiled=await build({entryPoints:["src/messenger/api.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {MessengerAPI,MessengerError}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const session={accountId:7,serverScope:id(1),platformAdmin:false,capabilities:["durable-chat-v1","receipts-v1"]};
const channel={id:id(2),kind:"text",visibility:"private",name:"Fixture",description:"",emoji:"",creatorId:7,version:1,canManage:true,member:true};
const tag=n=>`"phara-history-v1-${String(n).padStart(64,"0")}"`;
const page=(c=channel,seq=1,text="private fixture")=>({messages:[{id:id(100+seq),channelId:c.id,messageSeq:seq,authorId:7,createdAt:"2026-01-01T10:00:00Z",version:1,schemaVersion:1,body:{type:"doc",content:[{type:"paragraph",content:[{type:"text",text}]}]},plainText:text}],serverCursor:seq,more:false});
const response=(body,validator=tag(1),status=200)=>new Response(body===undefined?null:JSON.stringify(body),{status,headers:{...(validator?{ETag:validator}:{}),"Cache-Control":"no-store","Content-Type":"application/json"}});
const deferred=()=>{let resolve,reject;const promise=new Promise((a,b)=>{resolve=a;reject=b});return {promise,resolve,reject};};
const tick=()=>new Promise(resolve=>setImmediate(resolve));
function fixture(){const calls=[],answers=[];let identity=session;const api=new MessengerAPI(async(route,init)=>{if(route.endsWith("/session"))return response(identity,undefined);calls.push({route,init});assert.equal(init.cache,"no-store");assert.equal(init.credentials,"same-origin");assert.equal(init.redirect,"error");assert.equal(init.headers.get("X-Phara-Account"),String(identity.accountId));const next=answers.shift();assert.ok(next,"unexpected history fetch");return await next;});return {api,calls,answers,setSession:s=>identity=s};}
test("same page still waits for live exact 304; no detached/pre-auth body, no mutation leakage",async()=>{const f=fixture();await assert.rejects(f.api.history(channel),e=>e.status===401);await f.api.session();f.answers.push(response(page()));const first=await f.api.history(channel);first.messages[0].plainText="mutated UI";assert.equal(f.calls[0].init.headers.get("If-None-Match"),null);const slow=deferred();f.answers.push(slow.promise);let settled=false;const pending=f.api.history(channel).then(p=>{settled=true;return p;});await tick();assert.equal(settled,false);assert.equal(f.calls[1].init.headers.get("If-None-Match"),tag(1));slow.resolve(response(undefined,tag(1),304));assert.equal((await pending).messages[0].plainText,"private fixture");assert.equal(settled,true);});
test("query/channel/version/account/server separation and replacement after changed live result",async()=>{const f=fixture();await f.api.session();f.answers.push(response(page()));await f.api.history(channel);f.answers.push(response(page(channel,2,"new history"),tag(2)));assert.equal((await f.api.history(channel)).messages[0].plainText,"new history");const c2={...channel,id:id(3)};for(const [c,b] of [[channel,10],[c2,undefined],[{...channel,version:2},undefined]]){f.answers.push(response(page(c)));await f.api.history(c,b);assert.equal(f.calls.at(-1).init.headers.get("If-None-Match"),null);}
 await f.api.session();f.setSession({...session,platformAdmin:true});await f.api.session();f.answers.push(response(page()));await f.api.history(channel);assert.equal(f.calls.at(-1).init.headers.get("If-None-Match"),null);f.setSession({...session,serverScope:id(4)});await assert.rejects(f.api.session(),e=>e.status===401);await assert.rejects(f.api.history(channel),e=>e.status===401);});
test("revocation, hide/delete invalidation, failed request and foreign/forged 304 fail closed",async()=>{const f=fixture();await f.api.session();for(const invalidate of [()=>f.api.invalidateHistory(channel.id),()=>f.api.pruneHistory([]),()=>f.api.pruneHistory([{...channel,version:2}])]){f.answers.push(response(page()));await f.api.history(channel);invalidate();f.answers.push(response(undefined,tag(1),304));await assert.rejects(f.api.history(channel),/invalid-history-validator/);assert.equal(f.calls.at(-1).init.headers.get("If-None-Match"),null);}
 for(const r of [response(undefined,tag(2),304),response({error:"channel"},null,404),response({error:"network"},null,503)]){f.answers.push(response(page()));await f.api.history(channel);f.answers.push(r);await assert.rejects(f.api.history(channel));f.answers.push(response(page()));await f.api.history(channel);assert.equal(f.calls.at(-1).init.headers.get("If-None-Match"),null);}});
test("in-flight old page cannot repopulate after scope clear, invalidation or aborted channel selection",async()=>{const f=fixture();await f.api.session();f.answers.push(response(page()));await f.api.history(channel);for(const invalidate of [()=>f.api.invalidateHistory(channel.id),()=>f.api.clear()]){const slow=deferred();f.answers.push(slow.promise);const pending=f.api.history(channel);await tick();invalidate();slow.resolve(response(undefined,tag(1),304));await assert.rejects(pending,e=>e.name==="AbortError");await f.api.session();f.answers.push(response(page()));await f.api.history(channel);assert.equal(f.calls.at(-1).init.headers.get("If-None-Match"),null);}
 const controller=new AbortController(),slow=deferred();f.answers.push(slow.promise);const pending=f.api.history(channel,undefined,controller.signal);await tick();controller.abort();slow.resolve(response(page(channel,2),tag(2)));await assert.rejects(pending,e=>e.name==="AbortError");f.answers.push(response(undefined,tag(1),304));assert.equal((await f.api.history(channel)).messages[0].messageSeq,1);});
test("bounded memory evicts oldest pages; old server ordinary 200 is not retained",async()=>{const f=fixture();await f.api.session();for(let n=10;n<20;n++){f.answers.push(response(page(),tag(n)));await f.api.history(channel,n);}f.answers.push(response(page(),null));await f.api.history(channel,10);assert.equal(f.calls.at(-1).init.headers.get("If-None-Match"),null);f.answers.push(response(page(),null));await f.api.history(channel,10);assert.equal(f.calls.at(-1).init.headers.get("If-None-Match"),null);});


test("invalidation in one channel never aborts an independently authorized in-flight history",async()=>{
 const f=fixture(),other={...channel,id:id(3)};await f.api.session();
 f.answers.push(response(page(channel),tag(1)),response(page(other),tag(2)));
 await f.api.history(channel);await f.api.history(other);
 const a=deferred(),b=deferred();f.answers.push(a.promise,b.promise);
 const pendingA=f.api.history(channel),pendingB=f.api.history(other);
 const rejectedB=assert.rejects(pendingB,e=>e.name==="AbortError");
 await tick();f.api.invalidateHistory(other.id);
 b.resolve(response(page(other,2),tag(3)));a.resolve(response(undefined,tag(1),304));
 assert.equal((await pendingA).messages[0].channelId,channel.id);await rejectedB;
 f.answers.push(response(undefined,tag(1),304),response(page(other,3),tag(4)));
 await f.api.history(channel);await f.api.history(other);
 assert.equal(f.calls.at(-2).init.headers.get("If-None-Match"),tag(1));
 assert.equal(f.calls.at(-1).init.headers.get("If-None-Match"),null);
});
test("membership pruning invalidates cold in-flight history before it can populate memory",async()=>{
 const f=fixture(),other={...channel,id:id(3)};await f.api.session();
 const a=deferred(),b=deferred();f.answers.push(a.promise,b.promise);
 const pendingA=f.api.history(channel),pendingB=f.api.history(other);
 const rejectedB=assert.rejects(pendingB,e=>e.name==="AbortError");
 await tick();f.api.pruneHistory([channel]);b.resolve(response(page(other),tag(2)));a.resolve(response(page(channel),tag(1)));
 assert.equal((await pendingA).messages[0].channelId,channel.id);await rejectedB;
 f.answers.push(response(undefined,tag(1),304),response({error:"channel"},null,403));
 await f.api.history(channel);await assert.rejects(f.api.history(other),e=>e.status===403);
 assert.equal(f.calls.at(-2).init.headers.get("If-None-Match"),tag(1));
 assert.equal(f.calls.at(-1).init.headers.get("If-None-Match"),null);
});
test("whole-account invalidation still rejects all unsettled channel histories",async()=>{
 const f=fixture(),other={...channel,id:id(3)};await f.api.session();
 const a=deferred(),b=deferred();f.answers.push(a.promise,b.promise);
 const pendingA=f.api.history(channel),pendingB=f.api.history(other);
 const checks=[assert.rejects(pendingA,e=>e.name==="AbortError"),assert.rejects(pendingB,e=>e.name==="AbortError")];
 await tick();f.api.clear();a.resolve(response(page(channel),tag(1)));b.resolve(response(page(other),tag(2)));
 await Promise.all(checks);
 await assert.rejects(f.api.history(channel),e=>e.status===401);
});

test("clear inactive history exposes only same-session counts and preserves active cache and requests",async()=>{
 const f=fixture(),other={...channel,id:id(3)};await f.api.session();
 f.answers.push(response(page(channel),tag(1)),response(page(other),tag(2)));
 await f.api.history(channel);await f.api.history(other);
 assert.equal(f.api.inactiveHistoryCount(session,channel.id),1);
 assert.equal(f.api.inactiveHistoryCount({...session,accountId:8},channel.id),undefined);
 assert.equal(f.api.clearInactiveHistory({...session,platformAdmin:true},channel.id),undefined);
 assert.equal(f.api.inactiveHistoryCount(session,channel.id),1);
 const a=deferred(),b=deferred();f.answers.push(a.promise,b.promise);
 const pendingA=f.api.history(channel),pendingB=f.api.history(other);
 const rejectedB=assert.rejects(pendingB,e=>e.name==="AbortError");
 await tick();assert.equal(f.api.clearInactiveHistory(session,channel.id),1);
 assert.equal(f.api.inactiveHistoryCount(session,channel.id),0);
 a.resolve(response(undefined,tag(1),304));b.resolve(response(page(other,2),tag(3)));
 assert.equal((await pendingA).messages[0].channelId,channel.id);await rejectedB;
 f.answers.push(response(page(other,3),tag(4)));await f.api.history(other);
 assert.equal(f.calls.at(-1).init.headers.get("If-None-Match"),null);
 assert.equal(f.api.clearInactiveHistory(session),2);
 f.api.clear();assert.equal(f.api.inactiveHistoryCount(session),undefined);
});
test("shared cache settings show specific message-history wording and only invoke the authorized controller",async()=>{
 const compiledPanel=await build({entryPoints:["src/navigation-cache-settings.ts"],bundle:true,format:"esm",platform:"node",write:false});
 const {setupNavigationCacheSettings}=await import("data:text/javascript;base64,"+Buffer.from(compiledPanel.outputFiles[0].text).toString("base64"));
 const ids=["actions","count","clear","refresh","unavailable","status","title","description","label"],values=new Map(ids.map(id=>["#navigation-cache-"+id,{textContent:"",hidden:true,disabled:true,dataset:{}}]));
 const host={querySelector:key=>values.get(key)};let count=2,cleared=0,available=true;
 const cache={count:()=>available?count:undefined,clearInactive:()=>{if(!available)return undefined;cleared++;const previous=count;count=0;return previous;}};
 const settings=setupNavigationCacheSettings(host,cache,"messenger-history");
 const get=id=>values.get("#navigation-cache-"+id);
 assert.equal(get("title").textContent,"Кэш истории сообщений");
 assert.match(get("description").textContent,/сервер подтверждает доступ/);
 assert.equal(get("clear").textContent,"Очистить кэш других каналов");
 get("clear").onclick();assert.equal(cleared,0);
 settings.open();assert.equal(get("count").textContent,"2");assert.equal(get("clear").disabled,false);
 get("clear").onclick();assert.equal(cleared,1);assert.equal(get("count").textContent,"0");assert.equal(get("clear").disabled,true);assert.match(get("status").textContent,/Страницы истории очищены: 2/);
 available=false;get("refresh").onclick();assert.equal(get("clear").disabled,true);
 settings.clear();assert.equal(get("actions").hidden,true);assert.equal(get("count").textContent,"");
});


test("same-page replacement prevents late response from overwriting newer confirmed history",async()=>{
 const f=fixture();await f.api.session();const slow=deferred();f.answers.push(slow.promise,response(page(channel,2,"newer"),tag(2)));
 const previous=f.api.history(channel),rejected=assert.rejects(previous,e=>e.name==="AbortError");await tick();
 assert.equal((await f.api.history(channel)).messages[0].plainText,"newer");slow.resolve(response(page(channel,1,"older"),tag(1)));await rejected;
 f.answers.push(response(undefined,tag(2),304));assert.equal((await f.api.history(channel)).messages[0].plainText,"newer");
 assert.equal(f.calls.at(-1).init.headers.get("If-None-Match"),tag(2));
});
test("channel authority changes retire all old pages and flights, but same-authority pages are independent",async()=>{
 const f=fixture();await f.api.session();f.answers.push(response(page(),tag(1)));await f.api.history(channel,10);
 const a=deferred(),b=deferred();f.answers.push(a.promise,b.promise);const older=f.api.history(channel,20),latest=f.api.history(channel);
 a.resolve(response(page(channel,1),tag(2)));b.resolve(response(page(channel,2),tag(3)));await Promise.all([older,latest]);
 const stale=deferred(),revised={...channel,version:2};f.answers.push(stale.promise,response(page(revised,3),tag(4)));const old=f.api.history(channel,20),rejected=assert.rejects(old,e=>e.name==="AbortError");await tick();
 await f.api.history(revised);stale.resolve(response(page(channel,2),tag(5)));await rejected;
 f.answers.push(response(page(revised,1),tag(6)));await f.api.history(revised,10);assert.equal(f.calls.at(-1).init.headers.get("If-None-Match"),null);
 f.answers.push(response(undefined,tag(4),304));assert.equal((await f.api.history(revised)).messages[0].messageSeq,3);
});
