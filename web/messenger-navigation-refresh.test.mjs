import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const compiled=await build({stdin:{contents:'export * from "./src/messenger/navigation-refresh.ts";export * from "./src/messenger/api.ts";export * from "./src/messenger/model.ts";',resolveDir:process.cwd(),loader:"ts"},bundle:true,format:"esm",platform:"node",write:false});
const {refreshMessengerNavigation,sameNavigationContent,sameChannelAuthority,validChannelAuthority,MessengerAPI,MessengerError,emptyPreferences,reconcile}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const identity={accountId:7,serverScope:id(1),platformAdmin:false,capabilities:["durable-chat-v1","receipts-v1"]};
const channel={id:id(2),kind:"text",visibility:"private",name:"Fixture channel",description:"",emoji:"",creatorId:7,version:1,canManage:true,member:true};
const prefs=reconcile({...emptyPreferences(),version:1},[channel]);
const deferred=()=>{let resolve,reject;const promise=new Promise((a,b)=>{resolve=a;reject=b});return {promise,resolve,reject};};
const tick=()=>new Promise(resolve=>setImmediate(resolve));
function fixture(overrides={}){const events=[],controller=new AbortController(),state={active:true};const o={previous:identity,warm:true,signal:controller.signal,active:()=>state.active,session:async()=>{events.push("session");return identity;},channels:async()=>{events.push("channels");return [channel];},platform:async()=>{events.push("platform");return {accountId:7};},preferences:async()=>{events.push("preferences");return prefs;},onAuthorityChanged:()=>events.push("authority-changed"),onCold:(x,p)=>events.push(["cold",x.channels,p]),onWarmAuthorized:x=>events.push(["authorized",x.channels]),onWarmPreferences:p=>events.push(["updated-prefs",p]),onWarmPreferenceFailure:()=>events.push("partial-failure"),...overrides};return {o,events,state,controller};}
test("actual warm orchestrator applies fresh exact membership before slow ancillary preferences; cold remains gated",async()=>{
 const slow=deferred(),f=fixture({preferences:()=>{f.events.push("preferences");return slow.promise;}});const p=refreshMessengerNavigation(f.o);await tick();assert.deepEqual(f.events,["session","channels","platform",["authorized",[channel]],"preferences"]);
 slow.resolve({...prefs,version:2});await p;assert.deepEqual(f.events.at(-1),["updated-prefs",{...prefs,version:2}]);
 const coldPrefs=deferred(),cold=fixture({previous:undefined,warm:false,preferences:()=>coldPrefs.promise});const c=refreshMessengerNavigation(cold.o);await tick();assert.equal(cold.events.some(x=>Array.isArray(x)&&x[0]==="cold"),false);coldPrefs.resolve(prefs);await c;assert.deepEqual(cold.events.at(-1),["cold",[channel],prefs]);
});
test("authoritative removed membership is excluded before pending preferences and verified list cannot be bypassed",async()=>{
 const slow=deferred(),f=fixture({channels:async()=>[{...channel,member:false}],preferences:()=>slow.promise});const p=refreshMessengerNavigation(f.o);await tick();assert.deepEqual(f.events.at(-1),["authorized",[]]);slow.resolve(prefs);await p;assert.deepEqual(f.events.at(-1),["updated-prefs",prefs]);
 for(const bad of [[channel,channel],[{...channel,member:"true"}],[{...channel,id:"../other"}],Array.from({length:1001},(_,i)=>({...channel,id:id(100+i)})),undefined]){const x=fixture({channels:async()=>bad});await assert.rejects(refreshMessengerNavigation(x.o));assert.equal(x.events.some(e=>Array.isArray(e)&&e[0]==="authorized"),false);assert.equal(x.events.includes("preferences"),false);}
});
test("optional platform profile absence is not additional authority; current gateway member check still required",async()=>{
 let observed;const f=fixture({platform:async()=>undefined,onWarmAuthorized:x=>{observed=x;}});await refreshMessengerNavigation(f.o);assert.deepEqual(observed.channels,[channel]);assert.equal(observed.platform,undefined);assert.equal(observed.identity,identity);
 const mismatch=fixture({platform:async()=>{throw new MessengerError(401,"account-session-changed");}});await assert.rejects(refreshMessengerNavigation(mismatch.o),e=>e.status===401);assert.equal(mismatch.events.some(e=>Array.isArray(e)&&e[0]==="authorized"),false);assert.equal(mismatch.events.includes("preferences"),false);
});
test("account, server, role or capabilities transition cannot reuse old mounted view",async()=>{
 for(const other of [{...identity,accountId:8},{...identity,serverScope:id(3)},{...identity,platformAdmin:true},{...identity,capabilities:["durable-chat-v1"]}]){const f=fixture({session:async()=>other});await refreshMessengerNavigation(f.o);assert.deepEqual(f.events,["authority-changed"]);}
 const f=fixture({session:async()=>({...identity,capabilities:[...identity.capabilities].reverse()})});await refreshMessengerNavigation(f.o);assert.ok(f.events.some(e=>Array.isArray(e)&&e[0]==="authorized"));
});
test("only transient ancillary failure after live membership reuses view; auth/access failures stay authoritative",async()=>{
 for(const error of [new MessengerError(429,"rate"),new MessengerError(503,"temporary"),new TypeError("network")]){const f=fixture({preferences:async()=>{throw error;}});await refreshMessengerNavigation(f.o);assert.deepEqual(f.events.slice(-2),[["authorized",[channel]],"partial-failure"]);}
 for(const error of [new MessengerError(401,"auth"),new MessengerError(403,"access"),new MessengerError(404,"not-found"),new Error("invalid-prefs")]){const f=fixture({preferences:async()=>{throw error;}});await assert.rejects(refreshMessengerNavigation(f.o),e=>e===error);assert.equal(f.events.includes("partial-failure"),false);}
 const f=fixture({channels:async()=>{throw new MessengerError(403,"access");}});await assert.rejects(refreshMessengerNavigation(f.o),e=>e.status===403);assert.equal(f.events.some(e=>Array.isArray(e)&&e[0]==="authorized"),false);assert.equal(f.events.includes("preferences"),false);
 const cold=fixture({previous:undefined,warm:false,preferences:async()=>{throw new MessengerError(503,"temporary");}});await assert.rejects(refreshMessengerNavigation(cold.o));assert.equal(cold.events.includes("partial-failure"),false);
});
test("revoke/navigation generation aborts pending list or prefs even when server ignores signal",async()=>{
 const list=deferred(),f=fixture({channels:()=>list.promise});const p=refreshMessengerNavigation(f.o);await tick();f.controller.abort();list.resolve([channel]);await p;assert.equal(f.events.some(e=>Array.isArray(e)&&e[0]==="authorized"),false);assert.equal(f.events.includes("preferences"),false);
 const slow=deferred(),x=fixture({preferences:()=>slow.promise});const q=refreshMessengerNavigation(x.o);await tick();assert.deepEqual(x.events.at(-1),["authorized",[channel]]);x.state.active=false;slow.resolve({...prefs,version:9});await q;assert.equal(x.events.some(e=>Array.isArray(e)&&e[0]==="updated-prefs"),false);
});
test("same visible navigation comparison ignores only preference version; member/metadata changes need render",()=>{
 assert.equal(sameNavigationContent([channel],prefs,[{...channel}],{...prefs,version:2}),true);assert.equal(sameNavigationContent([channel],prefs,[],prefs),false);assert.equal(sameNavigationContent([channel],prefs,[{...channel,canManage:false}],prefs),false);assert.equal(sameNavigationContent([channel],prefs,[channel],{...prefs,categories:prefs.categories.map(c=>({...c,collapsed:!c.collapsed}))}),false);
});
test("actual MessengerAPI stale session cannot rebind after clear or aborted ignored fetch",async()=>{
 const delayed=deferred(),calls=[];let first=true;const api=new MessengerAPI(async(url,init)=>{calls.push({url,init});if(url.endsWith("/session")){if(first){first=false;return delayed.promise;}return Response.json({...identity,accountId:8});}return Response.json({channels:[]});});
 const old=api.session();api.clear();const fresh=await api.session();assert.equal(fresh.accountId,8);delayed.resolve(Response.json(identity));await assert.rejects(old,e=>e.name==="AbortError");await api.channels();assert.equal(calls.at(-1).init.headers.get("X-Phara-Account"),"8");
 const slow=deferred(),abort=new AbortController(),another=new MessengerAPI(async()=>slow.promise);const request=another.session(abort.signal);abort.abort();slow.resolve(Response.json(identity));await assert.rejects(request,e=>e.name==="AbortError");await assert.rejects(()=>another.channels(),e=>e.status===401);
});

test("mounted channel authority requires exact positive version and current membership, not navigation identity alone",()=>{
 assert.equal(sameChannelAuthority(channel,{...channel,name:"rename",unread:7}),true);
 for(const c of [{...channel,version:2},{...channel,version:1.5},{...channel,member:false},{...channel,visibility:"public"},{...channel,canManage:false},{...channel,creatorId:8},{...channel,kind:"voice"}])assert.equal(sameChannelAuthority(channel,c),false);
 assert.equal(validChannelAuthority({...channel,version:0}),false);assert.equal(validChannelAuthority({...channel,kind:"direct"}),false);
});
test("malformed channel authority is not treated as an unchanged warm member list",async()=>{const f=fixture({channels:async()=>[{...channel,version:0}]});await assert.rejects(refreshMessengerNavigation(f.o),/messenger-channel-list/);assert.equal(f.events.some(e=>Array.isArray(e)&&e[0]==="authorized"),false);});
