import assert from "node:assert/strict";
import {createRequire} from "node:module";
import {readFile} from "node:fs/promises";
import {fileURLToPath} from "node:url";
if(process.env.PHARA_LOCAL_SYNTHETIC!=="1"&&process.env.GITHUB_ACTIONS!=="true")throw Error("Isolated synthetic document tree required");
const root=new URL("../../",import.meta.url),require=createRequire(import.meta.url),webRequire=createRequire(new URL("web/package.json",root));
const {build}=process.env.PHARA_DND_ESBUILD?require(process.env.PHARA_DND_ESBUILD):webRequire("esbuild");
const {chromium}=process.env.PHARA_DND_PLAYWRIGHT?require(process.env.PHARA_DND_PLAYWRIGHT):require("playwright-core");
const entry=fileURLToPath(new URL("web/src/document-tree.ts",root));
const {outputFiles}=await build({stdin:{contents:`
import {setupDocumentTree} from ${JSON.stringify(entry.replaceAll("\\","/"))};
const root={kind:"root",id:0},folder=id=>({kind:"folder",id}),doc=id=>({kind:"document",id});
const node=(ref,title,parent=root)=>({...ref,title,parentKind:parent.kind,parentId:parent.id,published:true,hasChildren:false});
const key=r=>r.kind+":"+r.id,same=(a,b)=>key(a)===key(b),parent=n=>({kind:n.parentKind,id:n.parentId});
const branches={1:[node(folder(1),"Source"),node(folder(2),"Target"),node(doc(1),"Moving document"),node(doc(5),"Other document"),node(doc(3),"Source child",folder(1)),node(doc(4),"Destination child",folder(2))],2:[node(folder(9),"Separate scope")]};
window.calls=[];window.moves=[];window.opened=[];window.rejectMove="";window.holdMove=false;
const api=async(path,body,method="GET")=>{
 const url=new URL(path,location.origin),space=Number(path.split("/")[3]),all=branches[space];
 if(!all)throw Error("library-access");
 const find=ref=>all.find(n=>same(n,ref)),children=ref=>all.filter(n=>same(parent(n),ref)).sort((a,b)=>a.kind===b.kind?a.title.localeCompare(b.title)||a.id-b.id:a.kind==="folder"?-1:1);
 const clone=n=>structuredClone({...n,hasChildren:all.some(child=>same(parent(child),n))});
 if(method==="PUT"){
  window.calls.push({space,body:structuredClone(body)});
  if(window.holdMove)await new Promise(resolve=>window.releaseMove=resolve);
  if(window.rejectMove)throw Error(window.rejectMove);
  const current=find(body.node);if(!current||body.parent.kind!=="root"&&!find(body.parent))throw Error("library-access");
  if(!same(parent(current),body.expectedParent))throw Error("tree-conflict");
  let ref=body.parent;
  while(ref.kind!=="root"){if(same(ref,current))throw Error("tree-cycle");ref=parent(find(ref));}
  current.parentKind=body.parent.kind;current.parentId=body.parent.id;return clone(current);
 }
 const ref={kind:url.searchParams.get("kind"),id:Number(url.searchParams.get("id")||0)};
 if(url.pathname.endsWith("/path")){
  const chain=[];let current=find(ref);while(current){chain.unshift(clone(current));current=find(parent(current));}return chain;
 }
 return {nodes:children(ref).map(clone),next:null};
};
const tree=setupDocumentTree(api,{open:n=>window.opened.push(key(n)),create:()=>{},renameDocument:()=>{},moved:n=>window.moves.push(key(n))});
window.mountTree=(space=1,writable=true)=>{window.activeSpace=space;tree.setScope({space:String(space),writable,accountId:7});};
window.mountTree();
`,resolveDir:fileURLToPath(root)},bundle:true,format:"iife",write:false});
const css=await readFile(new URL("web/src/app.css",root),"utf8");
const fixture=`<!doctype html><meta charset="utf-8"><style>${css}
body{display:block;width:100%;margin:0;min-height:100vh;background:white;} #library{width:360px;max-width:95vw;margin:20px;box-sizing:border-box;} #library-documents{max-height:300px;overflow:auto;} :root{--accent:#007bff;--surface:white;--ink:#222;--muted:#444;--edge:#aaa;--accent-soft:#def;}
</style><section id="library"><button id="library-tree-toggle">Tree</button><div id="library-tree-body"><div id="library-tree-root-drop" hidden>Root</div><ul id="library-documents" role="tree"></ul><p id="library-empty" hidden></p><p id="library-tree-feedback" role="status" hidden></p></div></section>`;
const browser=await chromium.launch({executablePath:process.env.PHARA_DND_BROWSER||process.env.PHARA_LOAD_BROWSER,headless:true});
const context=await browser.newContext({viewport:{width:1100,height:800},serviceWorkers:"block"});await context.route("**/*",route=>route.request().url()==="https://tree-drag-fixture.invalid/"?route.fulfill({contentType:"text/html",body:fixture}):route.abort());
const page=await context.newPage();page.setDefaultTimeout(5000);const errors=[];page.on("pageerror",error=>errors.push(error.message));
const item=(kind,id)=>page.locator(`#library-documents li[data-tree-kind="${kind}"][data-tree-id="${id}"]`);
const row=(kind,id)=>item(kind,id).locator(":scope > .document-tree-row");
const open=(kind,id)=>row(kind,id).locator(".tree-node-name");
const box=async locator=>{const r=await locator.boundingBox();assert.ok(r);return r;};
const begin=async(kind,id)=>{const r=await box(open(kind,id));await page.mouse.move(r.x+16,r.y+r.height/2);await page.mouse.down();return r;};
const moveTo=async locator=>{const r=await box(locator);await page.mouse.move(r.x+r.width/2,r.y+r.height/2,{steps:10});};
const settled=()=>page.waitForFunction(()=>!document.querySelector("[data-drag-preview],[data-drag-committing]"));
const calls=()=>page.evaluate(()=>window.calls);
const count=async()=> (await calls()).length;
try {
 await page.goto("https://tree-drag-fixture.invalid/");await page.addScriptTag({content:outputFiles[0].text});await row("folder",1).waitFor();
 await open("folder",1).click();await row("document",3).waitFor();
 assert.equal(await page.evaluate(()=>window.opened.at(-1)),"folder:1","simple click retains existing open behavior");
 // A move into itself, its descendants or its existing parent is never valid.
 const descendant=await box(row("document",3));let initial=await count();await begin("folder",1);
 await page.mouse.move(descendant.x+descendant.width/2,descendant.y+descendant.height/2,{steps:10});
 await page.locator("[data-drag-preview]").waitFor();assert.equal(await page.locator("[data-drag-indicator]:not([hidden])").count(),0);
 await page.mouse.up();await settled();assert.equal(await count(),initial);
 await begin("document",3);await moveTo(row("folder",1));assert.equal(await page.locator("[data-drag-indicator]:not([hidden])").count(),0);await page.mouse.up();await settled();assert.equal(await count(),initial);
 // Full-row visuals, stable source identity, no sibling/layout mutation before release.
 const sourceBox=await box(row("document",1)),otherBox=await box(row("document",5));const sourceHandle=await row("document",1).elementHandle();
 await begin("document",1);await moveTo(row("folder",2));await page.locator('[data-drag-indicator="container"]').waitFor();assert.deepEqual(await box(row("document",1)),sourceBox);assert.deepEqual(await box(row("document",5)),otherBox);
 assert.equal(await page.locator("#library-documents [data-drag-placeholder]").count(),1);
 assert.equal(await page.locator("[data-drag-preview]").count(),1);assert.equal(await count(),initial);
 await row("document",4).waitFor();assert.equal(await item("folder",2).getAttribute("aria-expanded"),"true");
 assert.equal(await sourceHandle.evaluate(el=>el.isConnected),true,"hover opens destination without replacing the active source");
 await moveTo(row("document",4));await page.locator('[data-drag-indicator="container"]').waitFor();await page.evaluate(()=>{window.holdMove=true;window.releaseMove=undefined;});await page.mouse.up();await page.waitForFunction(()=>typeof window.releaseMove==="function");assert.equal(await item("document",4).locator('li[data-tree-kind="document"][data-tree-id="1"]').count(),1);assert.equal(await sourceHandle.evaluate(el=>el.isConnected),true);assert.equal(await page.evaluate(()=>window.moves.length),0);assert.equal(await page.locator("[data-drag-preview],[data-drag-placeholder],[data-drag-indicator],html[data-universal-dragging]").count(),0);await page.evaluate(()=>{window.holdMove=false;window.releaseMove();});await settled();
 assert.equal(await item("document",4).locator('li[data-tree-kind="document"][data-tree-id="1"]').count(),1);
 assert.deepEqual((await calls()).at(-1),{space:1,body:{node:{kind:"document",id:1},parent:{kind:"document",id:4},expectedParent:{kind:"root",id:0}}});
 assert.equal(await page.evaluate(()=>window.moves.at(-1)),"document:1");
 // Reject server write, restore exact original branch; no callback on failure.
 initial=await count();await page.evaluate(()=>{window.rejectMove="library-read-only";window.holdMove=true;window.releaseMove=undefined;});
 await begin("document",1);await moveTo(page.locator("#library-tree-root-drop"));await page.locator('[data-drag-indicator="container"]').waitFor();await page.mouse.up();await page.waitForFunction(()=>typeof window.releaseMove==="function");assert.equal(await page.locator('#library-documents > li[data-tree-kind="document"][data-tree-id="1"]').count(),1);assert.equal(await page.locator("[data-drag-preview],[data-drag-placeholder]").count(),0);await page.evaluate(()=>{window.holdMove=false;window.releaseMove();});await settled();
 assert.equal(await count(),initial+1);assert.equal(await page.evaluate(()=>window.moves.length),1);
 assert.equal(await item("document",4).locator('li[data-tree-id="1"][data-tree-kind="document"]').count(),1);
 assert.equal(await page.locator("#library-tree-feedback").isVisible(),true);await page.evaluate(()=>window.rejectMove="tree-conflict");
 initial=await count();await begin("document",1);await moveTo(page.locator("#library-tree-root-drop"));await page.mouse.up();await settled();assert.equal(await count(),initial+1);assert.equal(await page.evaluate(()=>window.moves.length),1);assert.equal(await page.locator("#library-tree-feedback").isVisible(),true);await page.evaluate(()=>window.rejectMove="");
 await row("document",1).waitFor();
 // Escape returns to original, preserving hierarchy and request count.
 initial=await count();await begin("document",1);await moveTo(page.locator("#library-tree-root-drop"));await page.keyboard.press("Escape");await page.mouse.up();await settled();assert.equal(await count(),initial);
 await begin("document",1);await moveTo(page.locator("#library-tree-root-drop"));await page.mouse.up();await settled();
 assert.equal(await page.locator('#library-documents > li[data-tree-kind="document"][data-tree-id="1"]').count(),1);
 // Moving a folder preserves typed identity and its child branch; no descendants
 // receive separate writes, and the original subtree footprint remains reserved.
 await row("document",3).waitFor();
 const childBefore=await box(row("document",3));initial=await count();
 await begin("folder",1);await moveTo(row("document",5));assert.deepEqual(await box(row("document",3)),childBefore);assert.equal(await item("folder",1).getAttribute("data-tree-drag-subtree"),"");
 await page.evaluate(()=>{window.holdMove=true;window.releaseMove=undefined;});await page.mouse.up();await page.waitForFunction(()=>typeof window.releaseMove==="function");assert.equal(await item("document",5).locator('li[data-tree-kind="folder"][data-tree-id="1"] li[data-tree-kind="document"][data-tree-id="3"]').count(),1);assert.equal(await page.locator("[data-drag-preview],[data-drag-placeholder]").count(),0);await page.evaluate(()=>{window.holdMove=false;window.releaseMove();});await settled();assert.equal(await count(),initial+1);
 assert.equal(await item("document",5).locator('li[data-tree-kind="folder"][data-tree-id="1"] li[data-tree-kind="document"][data-tree-id="3"]').count(),1);
 assert.deepEqual((await calls()).at(-1).body,{node:{kind:"folder",id:1},parent:{kind:"document",id:5},expectedParent:{kind:"root",id:0}});
 // Reader never gets a drag source or compatible root zone.
 await page.evaluate(()=>window.mountTree(1,false));await row("document",1).waitFor();initial=await count();
 assert.equal(await page.locator("#library-tree-root-drop").isVisible(),false);await begin("document",1);await moveTo(row("folder",2));assert.equal(await page.locator("[data-drag-preview]").count(),0);await page.mouse.up();assert.equal(await count(),initial);
 await page.evaluate(()=>window.mountTree(1,true));await row("document",1).waitFor();
 // Actual CDP touchscreen events: swipe is not a drag; long press transfers.
 const cdp=await context.newCDPSession(page);await cdp.send("Emulation.setTouchEmulationEnabled",{enabled:true,maxTouchPoints:1});
 const tap=(type,touchPoints)=>cdp.send("Input.dispatchTouchEvent",{type,touchPoints});
 const touch=await box(open("document",1)),t={x:Math.round(touch.x+16),y:Math.round(touch.y+touch.height/2)};
 await tap("touchStart",[t]);await tap("touchMove",[{x:t.x,y:t.y+20}]);await page.waitForTimeout(600);assert.equal(await page.locator("[data-drag-preview]").count(),0);await tap("touchEnd",[]);assert.equal(await count(),initial);
 await tap("touchStart",[t]);await page.locator("[data-drag-preview]").waitFor();const destination=await box(row("folder",2));await tap("touchMove",[{x:Math.round(destination.x+destination.width/2),y:Math.round(destination.y+destination.height/2)}]);await page.locator('[data-drag-indicator="container"]').waitFor();await page.evaluate(()=>{window.holdMove=true;window.releaseMove=undefined;});await tap("touchEnd",[]);await page.waitForFunction(()=>typeof window.releaseMove==="function");assert.equal(await item("folder",2).locator('li[data-tree-id="1"][data-tree-kind="document"]').count(),1);assert.equal(await page.locator("[data-drag-preview],[data-drag-placeholder]").count(),0);await page.evaluate(()=>{window.holdMove=false;window.releaseMove();});await settled();
 assert.equal(await item("folder",2).locator('li[data-tree-id="1"][data-tree-kind="document"]').count(),1);
 await cdp.send("Emulation.setTouchEmulationEnabled",{enabled:false});await cdp.detach();
 // A scope switch while the server is processing must not publish the old response.
 await page.evaluate(()=>{window.holdMove=true;window.releaseMove=undefined;});await begin("document",1);await moveTo(page.locator("#library-tree-root-drop"));await page.mouse.up();await page.waitForFunction(()=>typeof window.releaseMove==="function");
 const movedBefore=await page.evaluate(()=>window.moves.length);await page.evaluate(()=>window.mountTree(2,true));await row("folder",9).waitFor();await page.evaluate(()=>window.releaseMove());await page.waitForTimeout(150);assert.equal(await page.evaluate(()=>window.moves.length),movedBefore);assert.equal(await item("document",1).count(),0);assert.equal(await page.locator("[data-drag-preview],[data-drag-pending],[data-drag-committing]").count(),0);
 assert.deepEqual(errors,[]);
 console.log("PASS document tree: typed CAS payload, click, cycle/current-parent prevention, hover expansion, stable source/layout, server denial/conflict, Escape, root and subtree moves, reader, emulated touch and stale scope response");
}finally{await browser.close();}
