import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {fileURLToPath} from "node:url";
async function load(path){const b=await build({entryPoints:[fileURLToPath(new URL(path,import.meta.url))],bundle:true,format:"esm",platform:"node",write:false});return import("data:text/javascript;base64,"+Buffer.from(b.outputFiles[0].text).toString("base64"));}
const {parseMembersPresenceReview,createMembersPresenceReviewModel}=await load("./src/presence-members-review.ts");
const {formatDirectPresenceLastSeen,parsePresenceReviewCapabilities}=await load("./src/presence-composition-review.ts");
const selection={serverScope:"10000000-0000-4000-8000-000000000001",accountId:7,epoch:1,channel:"10000000-0000-4000-8000-000000000002",channelVersion:3,visibleAccounts:[7,9]};
const envelope={serverScope:selection.serverScope,viewer:7,channel:selection.channel,channelVersion:3,expiresAtMs:1800000002000,entries:[{accountId:7,status:"online"},{accountId:9,label:{id:"10000000-0000-4000-8000-000000000003",name:"Working",emoji:"x"}}]};
test("member capability requires its own current authenticated owner proof",()=>{
 const cap={version:1,scope:selection.serverScope,self:true,direct:true};assert.equal(parsePresenceReviewCapabilities(cap,selection.serverScope).members,undefined);assert.equal(parsePresenceReviewCapabilities({...cap,members:true},selection.serverScope).members,true);assert.equal(parsePresenceReviewCapabilities({...cap,members:false},selection.serverScope),undefined);assert.equal(parsePresenceReviewCapabilities({...cap,members:true},selection.channel),undefined);
});
test("selected member projection exact scope/version/visible roster, unknown has no dot or timestamp",()=>{
 assert.deepEqual(parseMembersPresenceReview(envelope,selection,1800000000000),{entries:envelope.entries,expiresAtMs:envelope.expiresAtMs});
 for(const bad of [{...envelope,channelVersion:4},{...envelope,expiresAtMs:1800000000000},{...envelope,expiresAtMs:1800000002001},{...envelope,viewer:8},{...envelope,entries:[{accountId:8,status:"offline"}]},{...envelope,entries:[{accountId:7,status:"dnd"}]},{...envelope,entries:[{accountId:7,status:"offline",lastConfirmedOnline:"2026-01-01T00:00:00Z"}]},{...envelope,entries:[{accountId:7,status:"online"},{accountId:7,status:"away"}]}])assert.throws(()=>parseMembersPresenceReview(bad,selection,1800000000000));
});
test("group observation expires and changed current roster suppresses late response",async()=>{
 let current=selection,now=0,published=[],pending;
 const clock={now:()=>now,wall:()=>1800000000000+now,set:()=>1,clear:()=>{}};
 const model=createMembersPresenceReviewModel(()=>current,()=>new Promise(r=>pending=r),v=>published=v,clock);
 const first=model.refresh();pending(envelope);assert.equal(await first,true);assert.equal(published.length,2);
 now=2000;assert.deepEqual(model.snapshot(),[]);assert.deepEqual(published,[]);
 now=3500;const second=model.refresh();current={...selection,channelVersion:4};pending(envelope);assert.equal(await second,false);assert.deepEqual(published,[]);
});
test("known selected-DM last seen formats local yesterday and rejects future",()=>{
 const now=new Date(2026,11,31,10,0);assert.equal(formatDirectPresenceLastSeen(new Date(2026,11,30,18,20).toISOString(),now),"\u0411\u044b\u043b(\u0430) \u0432 \u0441\u0435\u0442\u0438 \u0432\u0447\u0435\u0440\u0430 \u0432 18:20");assert.equal(formatDirectPresenceLastSeen(new Date(2026,11,31,11,0).toISOString(),now),undefined);
});
