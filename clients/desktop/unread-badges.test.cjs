const test=require("node:test"),assert=require("node:assert/strict");
const {UnreadBadges,badgeKey,serviceOf,fetchUnread,parseCount}=require("./unread-badges.cjs");
const {tabContext}=require("./ipc-security.cjs");
const scope="00000000-0000-4000-8000-000000000010";
const summary=(accountId,unread)=>({accountId,serviceId:"messenger",serverScope:scope,unread});
test("numeric scope, exact route and current signed-in identity",()=>{
 assert.equal(serviceOf({signedIn:true,accountId:7}),"workspace");assert.equal(serviceOf({signedIn:true,accountId:7,service:"messenger"}),"messenger");
 for(const c of [{signedIn:false,accountId:7},{signedIn:true,accountId:"7"},{signedIn:true,accountId:7,service:"launcher"},{signedIn:true,accountId:7,service:"system-console"}])assert.equal(serviceOf(c),null);
 assert.equal(tabContext({signedIn:true,accountId:7,service:"messenger"},"https://site.test/messenger/").accountId,7);
 assert.equal(tabContext({signedIn:false,accountId:7},"https://site.test/").accountId,undefined);
 assert.equal(parseCount(summary(7,123),"messenger",7),123);assert.equal(parseCount(summary(8,123),"messenger",7),null);
 for(const n of [-1,1.3,"123",Infinity,Number.MAX_SAFE_INTEGER+1])assert.equal(parseCount({unread:n},"workspace",7),null);
 assert.equal(parseCount({unread:0},"workspace",7),0);
 assert.notEqual(badgeKey("A",1,7,"workspace"),badgeKey("A",1,7,"messenger"));assert.notEqual(badgeKey("A",1,7,"workspace"),badgeKey("B",1,7,"workspace"));assert.notEqual(badgeKey("A",1,7,"workspace"),badgeKey("A",1,8,"workspace"));
});
test("fetch uses only exact service paths, pinned cookie, bound account, no redirects",async()=>{
 let cookie="A".repeat(43),calls=[];
 const session={cookies:{get:async()=>[{value:cookie,secure:true,httpOnly:true,hostOnly:true,path:"/"}]}};
 const source={session,origin:"https://site.test",accountId:7,service:"workspace"};
 const fetcher=async(url,opts)=>{calls.push({url,opts});return new Response(JSON.stringify({unread:12}));};
 assert.equal(await fetchUnread(source,fetcher),12);assert.equal(calls[0].url,"https://site.test/api/content-notifications?summary=1");assert.equal(calls[0].opts.headers["X-Phara-Account"],"7");assert.equal(calls[0].opts.redirect,"error");
 assert.equal(await fetchUnread({...source,service:"messenger"},async(url,opts)=>{assert.equal(url,"https://site.test/api/messenger/v1/unread/summary");return new Response(JSON.stringify(summary(7,102)));}),102);
 assert.equal(await fetchUnread({...source,origin:"http://site.test"},fetcher),null);assert.equal(await fetchUnread({...source,service:"https://other.invalid"},fetcher),null);assert.equal(calls.length,1);
 assert.equal(await fetchUnread(source,async()=>new Response("{}",{status:401})),-1);
 assert.equal(await fetchUnread(source,async()=>{cookie="B".repeat(43);return new Response('{"unread":12}');}),-1);
});
test("one query per scope, no sum, independent reads, stale switching and failure hide",async()=>{
 let time=1,updates=0;const work=[];const model=new UnreadBadges(s=>new Promise(resolve=>work.push({s,resolve})),()=>updates++,()=>time);
 const a={key:"A/workspace"},m={key:"A/messenger"},b={key:"B/workspace"};const tick=()=>new Promise(r=>setImmediate(r));
 model.sync([a,a,m]);await tick();assert.equal(work.length,2);model.sync([a,m]);await model.poll();assert.equal(work.length,2);
 work.splice(0).forEach(({s,resolve})=>resolve(s.key===a.key?7:105));await tick();assert.equal(model.count(a.key),7);assert.equal(model.count(m.key),105);
 void model.poll();await tick();work.splice(0).forEach(({s,resolve})=>resolve(s.key===a.key?0:105));await tick();assert.equal(model.count(a.key),0);assert.equal(model.count(m.key),105);
 void model.poll();await tick();const old=work.splice(0);model.sync([b]);assert.equal(model.count(m.key),0);old.forEach(({resolve})=>resolve(99));await tick();assert.equal(work.length,1);work.shift().resolve(12);await tick();assert.equal(model.count(b.key),12);assert.equal(model.count(a.key),0);
 time+=36000;assert.equal(model.count(b.key),0);void model.poll();await tick();work.shift().resolve(null);await tick();assert.equal(model.count(b.key),0);assert.ok(updates>=3);
});

test("same authorized scope keeps count and timestamp; service add/remove does not erase another",async()=>{
 let now=0,updates=0;const work=[];const model=new UnreadBadges(s=>new Promise(resolve=>work.push({s,resolve})),()=>updates++,()=>now);
 const a={key:badgeKey("A/profile",1,7,"workspace")},m={key:badgeKey("A/profile",1,7,"messenger")};const tick=()=>new Promise(r=>setImmediate(r));
 model.sync([a]);await tick();work.shift().resolve(9);await tick();assert.equal(model.count(a.key),9);const firstUpdates=updates;
 for(let i=0;i<5;i++)model.sync([{...a}]);await tick();assert.equal(work.length,0);assert.equal(model.count(a.key),9);assert.equal(updates,firstUpdates);
 model.sync([a,m]);await tick();assert.deepEqual(work.map(x=>x.s.key),[m.key]);assert.equal(model.count(a.key),9);work.shift().resolve(120);await tick();
 now=34000;void model.poll();await tick();work.splice(0).forEach(({resolve})=>resolve(null));await tick();assert.equal(model.count(a.key),9);assert.equal(model.count(m.key),120);
 model.sync([a]);assert.equal(model.count(m.key),0);assert.equal(model.count(a.key),9);now=35001;assert.equal(model.count(a.key),0);
});
test("same-key ABA and cookie invalidation reject late receipts; auth denial clears all scoped counts",async()=>{
 let now=1;const work=[];const model=new UnreadBadges(s=>new Promise(resolve=>work.push({s,resolve})),()=>{},()=>now);
 const a={key:"A/workspace"},m={key:"A/messenger"};const tick=()=>new Promise(r=>setImmediate(r));
 model.sync([a,m]);await tick();work.splice(0).forEach(({resolve})=>resolve(6));await tick();
 void model.poll();await tick();const old=work.splice(0);model.sync([]);model.sync([a,m]);assert.equal(model.count(a.key),0);old.forEach(({resolve})=>resolve(99));await tick();assert.equal(model.count(a.key),0);assert.equal(work.length,2);
 work.splice(0).forEach(({resolve})=>resolve(7));await tick();assert.equal(model.count(a.key),7);assert.equal(model.count(m.key),7);
 void model.poll();await tick();const denial=work.splice(0);denial.find(x=>x.s.key===a.key).resolve(-1);await tick();assert.equal(model.count(a.key),0);assert.equal(model.count(m.key),0);denial.find(x=>x.s.key===m.key).resolve(999);await tick();assert.equal(model.count(m.key),0);assert.equal(work.length,0);
 model.invalidate();await tick();assert.equal(work.length,2);work.splice(0).forEach(({resolve})=>resolve(3));await tick();assert.equal(model.count(m.key),3);
});
