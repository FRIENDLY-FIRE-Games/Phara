import assert from "node:assert/strict";
import {test} from "node:test";
import {build} from "esbuild";
const compiled=await build({entryPoints:["src/task-page-cache.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {createTaskPageCache,taskPageRoute,createFolderPageCache,folderPageRoute,createDocumentPageCache,createEditableDocumentPageCache,documentPageRoute}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const route="/api/spaces/1/tasks?board=1", other="/api/spaces/2/tasks?board=1", filter=route+"&query=x";
const tag='"phara-task-page-v1-'+"a".repeat(64)+'"', newer='"phara-task-page-v1-'+"b".repeat(64)+'"';
const data=()=>({role:"reader",tasks:[{id:1,title:"fixture"}]});
const take=()=>true;
const full=(expect,tagValue=tag,value=data())=>e=>{assert.equal(e.tag,expect);e.full(tagValue,value);return Promise.resolve(value);};

test("detached snapshot requires new exact live validator, clones edited DTO",async()=>{
 const c=createTaskPageCache();const page=await c.read("actor1",route,take,full(undefined));page.tasks[0].title="mutated";
 let release;const held=new Promise(r=>release=r);let resolved=false;
 const result=c.read("actor1",route,take,async e=>{assert.equal(e.tag,tag);await held;return e.notModified(tag);}).then(v=>{resolved=true;return v;});
 await Promise.resolve();assert.equal(resolved,false);release();assert.equal((await result).tasks[0].title,"fixture");
 await c.read("actor1",route,take,full(tag,newer,{role:"reader",tasks:[]}));
 assert.deepEqual((await c.read("actor1",route,take,e=>Promise.resolve(e.notModified(newer)))).tasks,[]);
});
test("exact queries, spaces, scope and failed/missing validators do not reuse",async()=>{
 const c=createTaskPageCache();await c.read("scope1",route,take,full(undefined));await c.read("scope1",filter,take,full(undefined));await c.read("scope1",other,take,full(undefined));
 await assert.rejects(c.read("scope1",route,take,e=>Promise.resolve(e.notModified(newer))),/task-page-validator/);
 await c.read("scope1",route,take,full(undefined));await c.read("scope2",route,take,full(undefined));
 await assert.rejects(c.read("scope2",route,take,async()=>{throw new Error("denied");}),/denied/);
 await c.read("scope2",route,take,full(undefined));c.forgetSpace("1");await c.read("scope2",route,take,full(undefined));
 c.prune(new Set(["2"]));await c.read("scope2",route,take,full(undefined));
 assert.equal(taskPageRoute("/api/spaces/1/tasks/1?board=1"),false);assert.equal(taskPageRoute("https://other.invalid"+route),false);
});
test("old response after same-query supersession, revoke or changed mounted scope is rejected",async()=>{
 const c=createTaskPageCache();await c.read("scope",route,take,full(undefined));
 let release;const held=new Promise(r=>release=r);let active=true;
 const late=c.read("scope",route,()=>active,async e=>{await held;return e.notModified(tag);});
 await c.read("scope",route,take,full(tag,newer));release();await assert.rejects(late,{name:"AbortError"});
 let release2;const held2=new Promise(r=>release2=r);const revoked=c.read("scope",route,take,async e=>{await held2;return e.notModified(newer);});c.forgetSpace("1");release2();await assert.rejects(revoked,{name:"AbortError"});
 let release3;const held3=new Promise(r=>release3=r);const switched=c.read("scope",route,()=>active,async e=>{await held3;const v=data();e.full(tag,v);return v;});active=false;release3();await assert.rejects(switched,{name:"AbortError"});
 await c.read("scope",route,take,full(undefined));c.clear();await c.read("scope",route,take,full(undefined));
});
test("bounded memory evicts old pages and rejects manager-only and overlarge snapshots",async()=>{
 const c=createTaskPageCache();for(let i=1;i<=9;i++)await c.read("scope",`/api/spaces/${i}/tasks?board=1`,take,full(undefined));await c.read("scope",route,take,full(undefined));
 await c.read("manager",route,take,full(undefined,tag,{role:"",tasks:[]}));await c.read("manager",route,take,full(undefined,tag,{role:"reader",tasks:[{title:"a".repeat(1100000)}]}));await c.read("manager",route,take,full(undefined));
});
test("folder list tags and exact root/folder selectors never reuse task or wrong folder DTO",async()=>{
 const c=createFolderPageCache(),root="/api/spaces/1/library",folder=root+"?folder=2",next=root+"?folder=3";
 const ftag='"phara-folder-page-v1-'+"a".repeat(64)+'"',data={folder:{id:2,parentId:null,name:"Fixture"},folders:[],documents:[{id:7,title:"Published",published:true}]};
 const fullFolder=(expect,t=ftag,v=data)=>e=>{assert.equal(e.kind,"folder");assert.equal(e.tag,expect);e.full(t,v);return Promise.resolve(v);};
 assert.ok(folderPageRoute(root)&&folderPageRoute(folder));for(const bad of [route,root+"?folder=2&extra=1",root+"?folder=02",root+"?folder=0",root+"/tree",root+"#draft"])assert.equal(folderPageRoute(bad),false);
 await c.read("scope",folder,take,fullFolder(undefined,tag));await c.read("scope",folder,take,fullFolder(undefined));
 const matched=await c.read("scope",folder,take,e=>Promise.resolve(e.notModified(ftag)));matched.documents[0].title="mutated";
 assert.equal((await c.read("scope",folder,take,e=>Promise.resolve(e.notModified(ftag)))).documents[0].title,"Published");
 await c.read("scope",next,take,fullFolder(undefined));await c.read("scope",next,take,fullFolder(undefined)); // mismatched folder never stored
 await c.read("scope",root,take,fullFolder(undefined,ftag,{folder:null,folders:[],documents:[]}));
 c.forgetSpace("1");await c.read("scope",folder,take,fullFolder(undefined));
 let release;const held=new Promise(r=>release=r);const late=c.read("scope",folder,take,async e=>{await held;return e.notModified(ftag);});c.forgetSpace("1");release();await assert.rejects(late,{name:"AbortError"});
});
test("published manual reader detail only, exact document/version and current auth before body reuse",async()=>{
 const c=createDocumentPageCache(),path="/api/spaces/1/documents/4",other="/api/spaces/1/documents/5",dtag='"phara-document-page-v1-'+"a".repeat(64)+'"',dnew='"phara-document-page-v1-'+"b".repeat(64)+'"';
 const value=()=>({id:4,version:1,generation:1,folderId:null,mode:"manual",canEdit:false,published:{title:"Published",body:{type:"doc",content:[]}},draft:null});
 const receive=(expect,tagValue=dtag,data=value())=>e=>{assert.equal(e.kind,"document");assert.equal(e.tag,expect);e.full(tagValue,data);return Promise.resolve(data);};
 assert.ok(documentPageRoute(path));for(const bad of [path+"?draft=1",path+"/versions/1",path+"/draft","/api/spaces/1/documents/04",route])assert.equal(documentPageRoute(bad),false);
 for(const invalid of [{...value(),canEdit:true},{...value(),mode:"collaborative"},{...value(),draft:{title:"private"}},{...value(),retainedDrafts:[1]},{...value(),syncRevision:2},{...value(),published:null},{...value(),version:0},{...value(),id:5},{...value(),extra:"unknown"}])await c.read("scope",path,take,receive(undefined,dtag,invalid));
 let page=await c.read("scope",path,take,receive(undefined));page.published.title="mutated";
 let release;const held=new Promise(r=>release=r);let done=false;const pending=c.read("scope",path,take,async e=>{await held;return e.notModified(dtag);}).then(v=>{done=true;return v;});await Promise.resolve();assert.equal(done,false);release();assert.equal((await pending).published.title,"Published");
 await c.read("scope",other,take,receive(undefined));await c.read("scope",other,take,receive(undefined)); // mismatched id not retained
 await c.read("scope",path,take,receive(dtag,dnew,{...value(),version:2}));assert.equal((await c.read("scope",path,take,e=>Promise.resolve(e.notModified(dnew)))).version,2);
 c.forgetSpace("1");await c.read("scope",path,take,receive(undefined));await c.read("other-scope",path,take,receive(undefined));
});

test("detached editor memory only accepts exact server-saved own manual draft, not conflicting or mounted edits",async()=>{
 const c=createEditableDocumentPageCache(),path="/api/spaces/1/documents/4",etag='"phara-editable-document-page-v1-'+"a".repeat(64)+'"',newer='"phara-editable-document-page-v1-'+"b".repeat(64)+'"';
 const value=()=>({id:4,version:1,generation:1,folderId:null,mode:"manual",canEdit:true,published:{title:"Published",body:{type:"doc",content:[]}},draft:{title:"Own saved draft",body:{type:"doc",content:[]},baseVersion:1,revision:2}});
 const receive=(expect,tagValue=etag,data=value())=>e=>{assert.equal(e.kind,"editableDocument");assert.equal(e.tag,expect);e.full(tagValue,data);return Promise.resolve(data);};
 for(const invalid of [{...value(),canEdit:false},{...value(),mode:"collaborative"},{...value(),retainedDrafts:[1]},{...value(),draft:{...value().draft,baseVersion:0}},{...value(),draft:{...value().draft,revision:0}},{...value(),draft:{...value().draft,authorId:3}},{...value(),published:null},{...value(),id:5}])await c.read("actor1",path,take,receive(undefined,etag,invalid));
 let page=await c.read("actor1",path,take,receive(undefined));page.draft.title="unsaved editor mutation";
 let release;let done=false;const held=new Promise(r=>release=r);const waiting=c.read("actor1",path,take,async e=>{await held;return e.notModified(etag);}).then(v=>{done=true;return v;});await Promise.resolve();assert.equal(done,false);release();assert.equal((await waiting).draft.title,"Own saved draft");
 await c.read("actor1",path,take,receive(etag,newer,{...value(),draft:{...value().draft,revision:3}}));assert.equal((await c.read("actor1",path,take,e=>Promise.resolve(e.notModified(newer)))).draft.revision,3);
 c.prune(new Set());await c.read("actor1",path,take,receive(undefined));await c.read("actor2",path,take,receive(undefined));c.forgetSpace("1");
 const unpublished={...value(),version:0,published:null,draft:{...value().draft,baseVersion:0}};await c.read("actor2",path,take,receive(undefined,etag,unpublished));assert.equal((await c.read("actor2",path,take,e=>Promise.resolve(e.notModified(etag)))).version,0);
});
test("saved version preview uses a distinct bounded live scope; false 304 and document/version mismatch cannot hydrate",async()=>{
 const {createDocumentVersionCache,versionPageRoute}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
 const c=createDocumentVersionCache(),route="/api/spaces/1/documents/7/versions/2",other="/api/spaces/1/documents/7/versions/3";
 const tag='"phara-document-version-v1-'+"a".repeat(64)+'"',dto={version:2,title:"Published v2",author:"fixture",authorPerson:null,publishedAt:"2026-12-30T00:00:00Z",body:{type:"doc",content:[]}};
 const put=(expected,value=dto,t=tag)=>e=>{assert.equal(e.kind,"version");assert.equal(e.tag,expected);e.full(t,value);return Promise.resolve(value);};
 assert.equal(versionPageRoute(route),true);assert.equal(versionPageRoute(route+"?x=1"),false);assert.equal(versionPageRoute("/api/spaces/1/documents/7/versions"),false);
 const first=await c.read("actor",route,take,put(undefined));first.title="mutated";
 let complete;const pending=new Promise(r=>complete=r);let finished=false;const cached=c.read("actor",route,take,async e=>{assert.equal(e.tag,tag);await pending;return e.notModified(tag);}).then(v=>{finished=true;return v;});
 await Promise.resolve();assert.equal(finished,false);complete();assert.equal((await cached).title,"Published v2");
 await assert.rejects(c.read("actor",other,take,async e=>e.notModified(tag)),/validator/);
 await c.read("actor",other,take,put(undefined));await c.read("actor",other,take,put(undefined,{...dto,version:3}));
 await c.read("actor",route,take,put(tag,{...dto,secret:"unexpected"}));await c.read("actor",route,take,put(undefined));
 let release;const delayed=new Promise(r=>release=r);const revoked=c.read("actor",route,take,async e=>{await delayed;return e.notModified(tag);});
 c.forgetSpace("1");release();await assert.rejects(revoked,{name:"AbortError"});
 await c.read("actor",route,take,put(undefined));await c.read("different account",route,take,put(undefined));
});

test("detached task card cache isolates exact task, live full projection and role/session; never stores attachment bytes",async()=>{
 const {createTaskDetailCache,taskDetailPageRoute}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
 const c=createTaskDetailCache(),route="/api/spaces/1/tasks/7",other="/api/spaces/1/tasks/8";
 const tag='"phara-task-detail-v1-'+"a".repeat(64)+'"',newTag='"phara-task-detail-v1-'+"b".repeat(64)+'"';
 const detail={id:7,version:4,statusId:1,kind:"task",number:"T-7",title:"Fixture",status:"New",description:"body",descriptionBody:{type:"doc",content:[]},
 completed:false,archived:false,assignedToMe:true,createdByMe:false,watching:true,watchingManually:false,overdue:false,notificationsMuted:false,
 assigneeId:null,assigneeEmail:null,assigneePerson:null,parentId:null,parent:null,dueDate:null,
 documents:[],children:[],blockers:[],dependents:[],dateValues:[],textValues:[],numberValues:[],checkboxValues:[],listValues:[],employeeValues:[],statuses:[],history:[],assignees:[],descriptionMentions:null,attachments:[{id:2,name:"fixture.txt",size:5,preview:false}],attachmentMaxBytes:1024};
 const put=(expected,value=detail,t=tag)=>e=>{assert.equal(e.kind,"taskDetail");assert.equal(e.tag,expected);e.full(t,value);return Promise.resolve(value);};
 assert.equal(taskDetailPageRoute(route),true);assert.equal(taskDetailPageRoute(route+"?board=1"),false);assert.equal(taskDetailPageRoute(route+"/attachments"),false);
 const first=await c.read("actor-reader",route,take,put(undefined));first.title="mutated";
 let complete;const pending=new Promise(r=>complete=r);let finished=false;
 const cached=c.read("actor-reader",route,take,async e=>{assert.equal(e.tag,tag);await pending;return e.notModified(tag);}).then(v=>{finished=true;return v;});
 await Promise.resolve();assert.equal(finished,false);complete();assert.equal((await cached).title,"Fixture");
 await assert.rejects(c.read("actor-reader",other,take,async e=>e.notModified(tag)),/validator/);
 await c.read("actor-reader",other,take,put(undefined));await c.read("actor-reader",other,take,put(undefined,{...detail,id:8}));
 // A same version with different current user projection receives a new tag.
 await c.read("actor-reader",route,take,put(tag,{...detail,notificationsMuted:true},newTag));
 assert.equal((await c.read("actor-reader",route,take,async e=>e.notModified(newTag))).notificationsMuted,true);
 await c.read("actor-reader",route,take,put(newTag,{...detail,attachments:[{...detail.attachments[0],bytes:"forbidden"}]}));await c.read("actor-reader",route,take,put(undefined));
 let release;const delayed=new Promise(r=>release=r);const revoked=c.read("actor-reader",route,take,async e=>{await delayed;return e.notModified(tag);});c.forgetSpace("1");release();await assert.rejects(revoked,{name:"AbortError"});
 await c.read("actor-reader",route,take,put(undefined));await c.read("actor-editor",route,take,put(undefined));await c.read("other account",route,take,put(undefined));
});

test("exact no-store 304 accepts an empty Chromium stream, refuses bytes or open stream, and reads only once",async()=>{
 const {assertEmptyScoped304}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
 const headers=new Headers({"Cache-Control":"no-store"}),empty=new ReadableStream({start(c){c.close();}});
 await assertEmptyScoped304({status:304,headers,body:null});
 await assertEmptyScoped304({status:304,headers,body:empty});
 await assert.rejects(assertEmptyScoped304({status:200,headers,body:null}),/validator/);
 await assert.rejects(assertEmptyScoped304({status:304,headers:new Headers(),body:null}),/validator/);
 let reads=0,cancels=0,releases=0;
 const body={getReader(){return {async read(){reads++;return {done:false,value:new Uint8Array([1])}},async cancel(){cancels++},releaseLock(){releases++}}}};
 await assert.rejects(assertEmptyScoped304({status:304,headers,body}),/validator/);
 assert.equal(reads,1);assert.equal(cancels,1);assert.equal(releases,1);
 await assert.rejects(assertEmptyScoped304({status:304,headers,body:{getReader:()=>({read:async()=>({done:false,value:new Uint8Array(0)}),cancel:async()=>{},releaseLock(){}})}}),/validator/);
});
