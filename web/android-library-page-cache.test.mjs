import {test} from "node:test";
import assert from "node:assert/strict";
import {readAndroidLibraryPage} from "./src/android-library-page-cache.ts";
const scope="11111111-1111-4111-8111-111111111111";
function port(){return {onmessage:null,sent:[],postMessage(message){this.sent.push(JSON.parse(message));},respond(value){this.onmessage?.({data:JSON.stringify(value)});}};}
test("closed read lanes carry only random correlation ID, no account, route, or body",async()=>{
 for(const [action,route,page] of [["read","/api/spaces/7/library?folder=2",{folder:{id:2}}],["readTree","/api/spaces/7/library/tree?kind=root",{nodes:[]}],["readEditable","/api/spaces/7/documents/3",{id:3}],["readBoard","/api/spaces/7/board/cache-snapshot",{snapshot:{},labels:{},lines:{}}]]){
  const p=port(), promise=readAndroidLibraryPage(p,action),req=p.sent[0];assert.deepEqual(Object.keys(req).sort(),["action","id"]);assert.equal(req.action,action);
  p.respond({id:"old",action:"libraryPageResult",page:{private:"wrong"},route,reused:true,serverScope:scope});
  p.respond({id:req.id,action:"libraryPageResult",page,route,reused:true,serverScope:scope});assert.deepEqual(await promise,{page,route,source:"live-304",serverScope:scope});assert.equal(p.onmessage,null);
 }
 const p=port();assert.equal(await readAndroidLibraryPage(p,"/api/arbitrary"),undefined);assert.equal(p.sent.length,0);
});
test("abort, timeout, concurrent and wrong lane/route/scope cannot satisfy pending read",async()=>{
 const p=port(),abort=new AbortController(),first=readAndroidLibraryPage(p,"read",abort.signal);abort.abort();assert.equal(await first,undefined);
 const second=readAndroidLibraryPage(p,"readTree",undefined,10);assert.equal(await readAndroidLibraryPage(p,"readEditable"),undefined);
 p.respond({id:p.sent[0].id,action:"libraryPageResult",page:{nodes:["old"]},route:"/api/spaces/7/library/tree?kind=root",reused:true,serverScope:scope});assert.equal(await second,undefined);
 for(const [route,serverScope] of [["/api/spaces/7/documents/3",scope],["/api/spaces/7/library/tree?kind=root","bad"],["https://evil.invalid/api/spaces/7/library/tree?kind=root",scope]]){const promise=readAndroidLibraryPage(p,"readTree");p.respond({id:p.sent.at(-1).id,action:"libraryPageResult",page:{nodes:[]},route,reused:true,serverScope});assert.equal(await promise,undefined);}
 assert.equal(p.onmessage,null);
});