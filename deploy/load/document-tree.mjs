import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

const origin=process.env.PHARA_LOAD_URL;
if(origin!=="http://127.0.0.1:8081"||process.env.GITHUB_ACTIONS!=="true")throw new Error("Isolated tree acceptance only");
const fixture=JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE,"utf8"));
const users=fixture.users.filter(u=>u.space===1),editor=users.find(u=>u.role==="editor"),other=users.filter(u=>u.role==="editor")[1],reader=users.find(u=>u.role==="reader");
const root={kind:"root",id:0},folder=id=>({kind:"folder",id}),doc=id=>({kind:"document",id});
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
const prefix="/api/spaces/1", tree=prefix+"/library/tree";
async function session(user,mobile=false){const context=await browser.newContext(mobile?{viewport:{width:390,height:844},hasTouch:true,isMobile:true}:{});await context.addCookies([{url:origin,name:"phara_session",value:user.token,httpOnly:true,sameSite:"Strict"}]);const page=await context.newPage();page.setDefaultTimeout(20000);return {context,page};}
async function request(s,path,method="GET",data,status=200){const response=await s.context.request.fetch(origin+path,{method,headers:{Origin:origin},data});assert.equal(response.status(),status,method+" "+path+" "+await response.text());return response.json();}
const path=(ref)=>tree+"/path?kind="+ref.kind+"&id="+ref.id;
const children=ref=>tree+"?kind="+ref.kind+(ref.id?"&id="+ref.id:"");
const createFolder=(s,name,ref=root)=>request(s,prefix+"/folders","POST",{name,parentId:ref.kind==="folder"?ref.id:null,parentDocumentId:ref.kind==="document"?ref.id:null},201);
const createDoc=(s,title,ref=root,mode="collaborative")=>request(s,prefix+"/documents","POST",{title,mode,folderId:ref.kind==="folder"?ref.id:null,parentDocumentId:ref.kind==="document"?ref.id:null},201);
const move=(s,node,parent,expectedParent,status=200)=>request(s,tree+"/move","PUT",{node,parent,expectedParent},status);
const row=(p,ref)=>p.locator(`#library-documents li[data-tree-kind="${ref.kind}"][data-tree-id="${ref.id}"] > .document-tree-row`);
const item=(p,ref)=>p.locator(`#library-documents li[data-tree-kind="${ref.kind}"][data-tree-id="${ref.id}"]`);
const open=(p,ref)=>row(p,ref).locator(".tree-node-name");
try{
 const a=await session(editor),b=await session(other),r=await session(reader),mobile=await session(editor,true);
 const f=folder((await createFolder(a,"CI duplicate tree folder")).id),f2=folder((await createFolder(a,"CI duplicate tree folder")).id);assert.notEqual(f.id,f2.id);
 const d=doc((await createDoc(a,"CI duplicate tree document",f)).id),d2=doc((await createDoc(a,"CI duplicate tree document",f)).id);assert.notEqual(d.id,d2.id);
 const child=folder((await createFolder(a,"CI nested tree folder",d)).id),leaf=doc((await createDoc(a,"CI nested tree leaf",child)).id);
 assert.deepEqual((await request(a,path(leaf))).map(x=>[x.kind,x.id]),[[f.kind,f.id],[d.kind,d.id],[child.kind,child.id],[leaf.kind,leaf.id]]);
 assert.equal((await move(a,f,leaf,root,400)).error,"tree-cycle");
 assert.equal((await move(a,d,d,f,400)).error,"tree-cycle");
 assert.equal((await move(r,f,f2,root,403)).error,"library-read-only");
 const wrongSpace=fixture.users.find(u=>u.role==="editor"&&u.space!==1);const cross=await session(wrongSpace); const foreign=await request(cross,"/api/spaces/"+wrongSpace.space+"/documents","POST",{title:"CI foreign tree document",mode:"collaborative"},201); assert.equal((await move(a,f,doc(foreign.id),root,404)).error,"library-access");assert.equal((await cross.context.request.get(origin+path(leaf).replace("/spaces/1/","/spaces/"+wrongSpace.space+"/"))).status(),404);
 await move(a,f,f2,root);
 assert.equal((await move(a,f,root,root,409)).error,"tree-conflict");
 assert.deepEqual((await request(a,path(leaf))).map(x=>x.id),[f2.id,f.id,d.id,child.id,leaf.id]);
 await move(a,f,root,f2);
 const priv=doc((await createDoc(a,"CI private tree parent",root,"manual")).id);
 const visible=doc((await createDoc(a,"CI published child of private parent",priv)).id);
 const hidden=doc((await createDoc(a,"CI private hidden child",priv,"manual")).id);
 const under=folder((await createFolder(a,"CI folder under private parent",priv)).id);
 for(const viewer of [r,b]){
   assert.equal((await viewer.context.request.get(origin+path(priv))).status(),404);
   assert.equal((await viewer.context.request.get(origin+path(hidden))).status(),404);
   for(const node of [visible,under]){
     const p=await request(viewer,path(node));assert.equal(p.length,1);assert.equal(p[0].parentKind,"root");assert.equal(p[0].parentId,0);
   }
   const detail=await request(viewer,prefix+"/documents/"+visible.id);assert.ok(!detail.parentDocumentId);
 }
 console.log("PASS duplicate sibling IDs, mixed ancestry, cycle, stale CAS, RBAC and hidden-parent redaction");
 await a.page.goto(origin+"/?space=1&document="+leaf.id);
 await open(a.page,leaf).waitFor();
 await a.page.locator("#document-editor .tiptap").waitFor();
 assert.equal(await item(a.page,f).getAttribute("aria-expanded"),"true");
 assert.equal(await item(a.page,child).getAttribute("aria-expanded"),"true");
 assert.ok(await a.page.locator("#library-documents").evaluate(el=>Boolean(el.compareDocumentPosition(document.querySelector('[data-library-create="document"]')) & Node.DOCUMENT_POSITION_FOLLOWING)));
 await row(a.page,child).hover();
 await row(a.page,child).locator(".tree-add").click();
 await a.page.locator("#create-document input[name=title]").fill("CI browser nested draft");
 await a.page.locator("#create-document select[name=mode]").selectOption("manual");
 const [response]=await Promise.all([a.page.waitForResponse(r=>r.url()===origin+prefix+"/documents"&&r.request().method()==="POST"),a.page.locator("#create-document button[type=submit]").click()]);
 assert.ok(response.ok(),await response.text());const created=doc((await response.json()).id);
 await open(a.page,created).waitFor();
 assert.ok(await row(a.page,created).evaluate(el=>el.classList.contains("tree-draft")));
 await a.page.locator("#library-tree-feedback").waitFor({state:"hidden"});
 // Wait for the newly created child and parent pages to settle before pointer drag.
 await a.page.waitForFunction(()=>!document.querySelector("#library-documents .tree-note"));
 await row(a.page,created).scrollIntoViewIfNeeded();
 await row(a.page,d2).scrollIntoViewIfNeeded();
 const dragSource=await open(a.page,created).boundingBox(),dragTarget=await row(a.page,d2).boundingBox(),originalParent=(await request(a,path(created))).at(-1).parentId;
 await a.page.mouse.move(dragSource.x+Math.min(16,dragSource.width/2),dragSource.y+dragSource.height/2);
 await a.page.mouse.down();await a.page.mouse.move(dragTarget.x+dragTarget.width/2,dragTarget.y+dragTarget.height/2,{steps:10});
 await a.page.locator('[data-drag-preview]').waitFor();await a.page.locator('[data-drag-indicator="container"]').waitFor();
 assert.equal((await request(a,path(created))).at(-1).parentId,originalParent,"server hierarchy unchanged before release");
 await a.page.mouse.up();
 await a.page.waitForFunction(({target,id})=>Boolean(document.querySelector(`li[data-tree-kind="document"][data-tree-id="${target}"] li[data-tree-kind="document"][data-tree-id="${id}"]`)),{target:d2.id,id:created.id});
 assert.equal((await request(a,path(created))).at(-1).parentId,d2.id);
 await row(a.page,created).hover();await row(a.page,created).locator(".tree-more").click();
 await a.page.getByRole("button",{name:"Переместить…",exact:true}).click();
 await a.page.getByRole("button",{name:"Переместить в выбранное место",exact:true}).click();
 await a.page.waitForFunction(id=>document.querySelector(`#library-documents > li[data-tree-id="${id}"][data-tree-kind="document"]`),created.id);
 assert.equal((await request(a,path(created))).length,1);
 await open(a.page,f).focus();await a.page.keyboard.press("ArrowLeft");
 assert.equal(await item(a.page,f).getAttribute("aria-expanded"),"false");
 await a.page.goto(origin+"/?space=1&document="+created.id);
 await open(a.page,created).waitFor();assert.equal(await item(a.page,f).getAttribute("aria-expanded"),"false");
 await mobile.page.goto(origin+"/?space=1&document="+created.id);
 await open(mobile.page,created).waitFor();
 const mobileMore=row(mobile.page,created).locator(".tree-more");await mobileMore.waitFor({state:"visible"});
 assert.ok(await mobile.page.evaluate(()=>matchMedia("(hover:none),(pointer:coarse)").matches),"touch tree CSS must be active");
 // The tree replaces branch children on async load/reveal/refresh. A locator
 // evaluate can capture a now-detached button between visibility and computed
 // style reads (Chromium then returns the empty opacity string). Sample the
 // actual connected visible current row and its CSS together in one DOM task.
 const sample=await mobile.page.waitForFunction(id=>{const el=document.querySelector(`#library-documents li[data-tree-kind="document"][data-tree-id="${id}"] > .document-tree-row > .tree-more`);if(!el?.isConnected)return false;const style=getComputedStyle(el),bounds=el.getBoundingClientRect();return bounds.width>0&&bounds.height>0&&style.visibility==="visible"&&style.opacity==="1"&&style.pointerEvents==="auto"?{opacity:style.opacity,pointerEvents:style.pointerEvents}:false;},created.id);
 assert.deepEqual(await sample.jsonValue(),{opacity:"1",pointerEvents:"auto"});await sample.dispose();
 assert.ok(await mobile.page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));
 console.log("PASS sidebar create, nested draft, actual drag, accessible move, keyboard collapse, reload and touch");
}finally{await browser.close();}
