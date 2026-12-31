import assert from "node:assert/strict";
import {test} from "node:test";
import {build} from "esbuild";
const compiled=await build({entryPoints:["src/task-page-cache.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {createTaskPageCache,taskPageRoute,createFolderPageCache,folderPageRoute}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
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
