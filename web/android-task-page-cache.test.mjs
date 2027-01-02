import {test} from "node:test";
import assert from "node:assert/strict";
import {readAndroidTaskPage,readAndroidTaskDetail} from "./src/android-task-page-cache.ts";
const scope="11111111-1111-4111-8111-111111111111";
function port(){
 return {onmessage:null,sent:[],postMessage(message){this.sent.push(JSON.parse(message));},
  respond(value){this.onmessage?.({data:JSON.stringify(value)});}};
}
test("fixed read only and correlated validated result",async()=>{
 const p=port(), promise=readAndroidTaskPage(p);const request=p.sent[0];
 assert.deepEqual(Object.keys(request).sort(),["action","id"]);assert.equal(request.action,"read");
 p.respond({id:"old",action:"taskPageResult",page:{private:"wrong"},reused:true,serverScope:scope});
 p.respond({id:request.id,action:"taskPageResult",page:{role:"reader",tasks:[]},reused:true,serverScope:scope});
 assert.deepEqual(await promise,{page:{role:"reader",tasks:[]},source:"live-304",serverScope:scope});
 assert.equal(p.onmessage,null);
});
test("abort or timeout late responses cannot satisfy subsequent query",async()=>{
 const p=port(), abort=new AbortController(), first=readAndroidTaskPage(p,abort.signal);abort.abort();assert.equal(await first,undefined);
 const second=readAndroidTaskPage(p,undefined,10);
 p.respond({id:p.sent[0].id,action:"taskPageResult",page:{tasks:["old"]},reused:true,serverScope:scope});
 assert.equal(await second,undefined);assert.equal(p.onmessage,null);
});
test("concurrent read and invalid current response fall back without replacing active handler",async()=>{
 const p=port(), first=readAndroidTaskPage(p);assert.equal(await readAndroidTaskPage(p),undefined);
 p.respond({id:p.sent[0].id,action:"taskPageResult",page:{tasks:[]},reused:true,serverScope:"bad"});
 assert.equal(await first,undefined);assert.equal(p.onmessage,null);
});

test("detached task detail sends only positive typed ID and exact correlated admitted role",async()=>{
 const p=port();for(const invalid of [0,-1,1.5,"3",Number.MAX_SAFE_INTEGER+1])assert.equal(await readAndroidTaskDetail(p,invalid),undefined);assert.equal(p.sent.length,0);
 const promise=readAndroidTaskDetail(p,3),request=p.sent[0];assert.deepEqual(Object.keys(request).sort(),["action","id","taskId"]);assert.equal(request.action,"readDetail");assert.equal(request.taskId,3);
 p.respond({id:request.id,action:"taskPageResult",page:{id:3,title:"current"},taskId:3,reused:true,serverScope:scope,admittedRole:"editor"});assert.deepEqual(await promise,{page:{id:3,title:"current"},source:"live-304",serverScope:scope,admittedRole:"editor"});
 for(const row of [{taskId:4,page:{id:3},admittedRole:"reader"},{taskId:3,page:{id:4},admittedRole:"reader"},{taskId:3,page:{id:3},admittedRole:"owner"}]){const next=readAndroidTaskDetail(p,3);p.respond({id:p.sent.at(-1).id,action:"taskPageResult",...row,reused:true,serverScope:scope});assert.equal(await next,undefined);}
});