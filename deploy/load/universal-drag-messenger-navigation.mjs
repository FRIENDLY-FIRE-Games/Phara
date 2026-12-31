import assert from "node:assert/strict";
import {createRequire} from "node:module";
import {readFile} from "node:fs/promises";
import {fileURLToPath} from "node:url";
if(process.env.PHARA_LOCAL_SYNTHETIC!=="1"&&process.env.GITHUB_ACTIONS!=="true")throw Error("Isolated navigation drag fixture required");
const root=new URL("../../",import.meta.url),require=createRequire(import.meta.url),webRequire=createRequire(new URL("web/package.json",root));
const {build}=process.env.PHARA_DND_ESBUILD?require(process.env.PHARA_DND_ESBUILD):webRequire("esbuild");
const {chromium}=process.env.PHARA_DND_PLAYWRIGHT?require(process.env.PHARA_DND_PLAYWRIGHT):require("playwright-core");
const entry=fileURLToPath(new URL("web/src/messenger/navigation-drag.ts",root)),model=fileURLToPath(new URL("web/src/messenger/model.ts",root));
const {outputFiles}=await build({stdin:{contents:`
import {setupMessengerNavigationDrag} from ${JSON.stringify(entry.replaceAll("\\","/"))};
import {isUngrouped,reconcile} from ${JSON.stringify(model.replaceAll("\\","/"))};
const make=(id,kind="text")=>({id,kind,visibility:kind==="direct"?"direct":"public",name:id,description:"",emoji:"",creatorId:7,version:1,canManage:true,member:true});
let channels=[make("a"),make("b"),make("c"),make("d"),make("voice","voice"),make("dm1","direct"),make("dm2","direct")],prefs={version:8,categories:[{id:"default-text",name:"Каналы",collapsed:false,channelIds:["a","b"]},{id:"cat1",name:"First",collapsed:false,channelIds:["c"]},{id:"cat2",name:"Second",collapsed:true,channelIds:["d"]},{id:"default-voice",name:"Голосовые",collapsed:false,channelIds:["voice"]}],directOrder:["dm1","dm2"]},epoch=1,ready=true;
const side=document.querySelector("#messenger-sidebar"),categories=document.querySelector("#messenger-categories"),direct=document.querySelector("#messenger-direct-list");
window.calls=[];window.clicks=[];window.pause=false;window.reject=false;
let drag;function row(id,group){const r=document.createElement("div");r.className="messenger-row";r.dataset.channelId=id;r.dataset.group=group;r.innerHTML='<button class="messenger-row-select" data-drag-handle>Open '+id+'</button><button class="messenger-row-actions">...</button>';r.firstElementChild.dataset.focusKey="channel:"+id;r.firstElementChild.onclick=()=>window.clicks.push(id);return r;}
function render(){categories.replaceChildren(...prefs.categories.flatMap(c=>{if(isUngrouped(c))return c.channelIds.map(id=>row(id,c.id));const el=document.createElement("section");el.className="messenger-category";el.dataset.categoryId=c.id;el.innerHTML='<div class="messenger-category-heading" data-category-head="'+c.id+'"><button class="messenger-category-toggle" data-drag-handle aria-expanded="'+!c.collapsed+'">'+c.name+'</button><button class="messenger-row-actions">...</button></div>';el.querySelector("button").dataset.focusKey="category:"+c.id;if(!c.collapsed)el.append(...c.channelIds.map(id=>row(id,c.id)));return [el];}));direct.replaceChildren(...prefs.directOrder.map(id=>row(id,"direct")));}
function changed(){if(drag.beforeRender())render();}
window.refreshUnread=()=>{channels=channels.map(c=>({...c,unread:1}));changed();};
window.revoke=id=>{channels=channels.filter(c=>c.id!==id);prefs=reconcile({...prefs,version:prefs.version+1},channels);changed();};
window.ready=value=>{ready=value;};window.prefs=()=>structuredClone(prefs);
window.changeScope=()=>{epoch++;drag.reset();channels=[make("new")];prefs=reconcile({version:1,categories:[],directOrder:[]},channels);render();};
drag=setupMessengerNavigationDrag({sidebar:side,categories,direct,snapshot:()=>({epoch,ready,prefs,channels}),render,expand:(cat,section)=>{section.querySelector("button").setAttribute("aria-expanded","true");section.append(...cat.channelIds.map(id=>row(id,cat.id)));},save:async next=>{
 const ticket=epoch;window.calls.push(structuredClone(next));ready=false;if(window.pause)await new Promise(resolve=>window.release=resolve);if(ticket!==epoch)return false;
 ready=true;if(window.reject)return false;prefs={...next,version:next.version+1};changed();return true;
}});render();
`,resolveDir:fileURLToPath(root)},bundle:true,format:"iife",write:false});
const css=await readFile(new URL("web/src/app.css",root),"utf8")+await readFile(new URL("web/src/messenger/messenger.css",root),"utf8");
const fixture=`<!doctype html><meta charset="utf-8"><style>${css}
body{display:block;width:100%;margin:0;min-height:100vh;background:white;} #messenger-sidebar{width:300px;height:740px;margin:20px;box-sizing:border-box;} #messenger-categories{flex:1;min-height:0;overflow:auto;} #messenger-direct-list{min-height:0;overflow:auto;} :root{--accent:#007bff;--surface:white;--ink:#222;--muted:#444;--edge:#aaa;--accent-soft:#def;}
</style><aside id="messenger-sidebar"><div id="messenger-categories" class="messenger-category-list"></div><div class="messenger-direct"><div id="messenger-direct-list" class="messenger-direct-list"></div></div></aside>`;
const browser=await chromium.launch({executablePath:process.env.PHARA_DND_BROWSER||process.env.PHARA_LOAD_BROWSER,headless:true});
const context=await browser.newContext({viewport:{width:1100,height:840},serviceWorkers:"block"});await context.route("**/*",route=>route.request().url()==="https://messenger-drag-fixture.invalid/"?route.fulfill({contentType:"text/html",body:fixture}):route.abort());
const page=await context.newPage();page.setDefaultTimeout(5000);const errors=[];page.on("pageerror",error=>errors.push(error.message));
const row=id=>page.locator(`#messenger-sidebar [data-channel-id="${id}"]`),head=id=>page.locator(`#messenger-sidebar [data-category-head="${id}"]`),group=id=>page.locator(`#messenger-sidebar [data-category-id="${id}"]`);
const box=async loc=>{const r=await loc.boundingBox();assert.ok(r);return r;};
const begin=async loc=>{const r=await box(loc.locator("button:first-child"));await page.mouse.move(r.x+15,r.y+r.height/2);await page.mouse.down();};
const target=async(loc,fraction=.5)=>{const r=await box(loc);await page.mouse.move(r.x+r.width/2,r.y+r.height*fraction,{steps:10});};
const count=()=>page.evaluate(()=>window.calls.length),prefs=()=>page.evaluate(()=>window.prefs()),settled=()=>page.waitForFunction(()=>!document.querySelector("[data-drag-preview],[data-drag-committing]"));
try{
 await page.goto("https://messenger-drag-fixture.invalid/");await page.addScriptTag({content:outputFiles[0].text});await row("a").waitFor();
 await row("a").locator(".messenger-row-select").click();assert.equal(await page.evaluate(()=>window.clicks.at(-1)),"a");
 let initial=await box(row("b")),other=await box(row("a")),handle=await row("b").elementHandle();
 await begin(row("b"));await target(row("a"),.2);await page.locator('[data-drag-indicator="line"]').waitFor();assert.deepEqual(await box(row("b")),initial);assert.deepEqual(await box(row("a")),other);assert.equal(await count(),0);
 await page.evaluate(()=>window.refreshUnread());assert.equal(await handle.evaluate(el=>el.isConnected),true);
 await page.keyboard.press("Escape");await page.mouse.up();await settled();assert.equal(await count(),0);
 await page.evaluate(()=>window.pause=true);await begin(row("b"));await target(row("a"),.2);await page.mouse.up();await page.waitForFunction(()=>typeof window.release==="function");assert.deepEqual((await prefs()).categories[0].channelIds,["a","b"]);
 assert.ok((await box(row("b"))).y<(await box(row("a"))).y);assert.equal(await row("b").getAttribute("data-drag-pending"),"");assert.equal(await page.locator("[data-drag-preview],[data-drag-placeholder],[data-drag-indicator],html[data-universal-dragging]").count(),0);await page.evaluate(()=>{window.pause=false;window.release();});await settled();assert.deepEqual((await prefs()).categories[0].channelIds,["b","a"]);assert.equal((await prefs()).version,9);
 assert.equal(await page.evaluate(()=>window.calls[0].version),8);
 // Direct and channel groups never exchange types.
 let n=await count();await begin(row("dm1"));await target(row("a"));assert.equal(await page.locator("[data-drag-indicator]:not([hidden])").count(),0);await page.mouse.up();await settled();assert.equal(await count(),n);
 await begin(row("a"));await target(row("dm1"));assert.equal(await page.locator("[data-drag-indicator]:not([hidden])").count(),0);await page.mouse.up();await settled();assert.equal(await count(),n);
 await begin(row("dm2"));await target(row("dm1"),.2);await page.locator('[data-drag-indicator="line"]').waitFor();await page.mouse.up();await settled();assert.deepEqual((await prefs()).directOrder,["dm2","dm1"]);
 // Closed category hover reveals rows without writing; cancellation restores it.
 n=await count();await begin(row("b"));await target(head("cat2"));await page.locator('[data-drag-indicator="container"]').waitFor();await row("d").waitFor();assert.equal(await count(),n);assert.equal((await prefs()).categories.find(c=>c.id==="cat2").collapsed,true);await page.keyboard.press("Escape");await page.mouse.up();await settled();assert.equal(await row("d").count(),0);
 await begin(row("b"));await target(head("cat2"));await row("d").waitFor();await target(row("d"),.2);await page.mouse.up();await settled();assert.deepEqual((await prefs()).categories.find(c=>c.id==="cat2").channelIds,["b","d"]);assert.equal((await prefs()).categories.find(c=>c.id==="cat2").collapsed,false);
 // Reorder complete user category; its children keep their existing placement.
 await begin(head("cat2"));await target(head("cat1"),.2);await page.locator('[data-drag-indicator="line"]').waitFor();await page.mouse.up();await settled();
 assert.ok((await prefs()).categories.findIndex(c=>c.id==="cat2")<(await prefs()).categories.findIndex(c=>c.id==="cat1"));
 assert.deepEqual((await prefs()).categories.find(c=>c.id==="cat2").channelIds,["b","d"]);
 // Held rejection rolls back the pending visual; account membership revocation
 // during a gesture scrubs the old row and preview immediately.
 await page.evaluate(()=>{window.reject=true;window.pause=true;window.release=undefined;});n=await count();await begin(row("a"));await target(row("c"),.2);await page.mouse.up();await page.waitForFunction(()=>typeof window.release==="function");assert.equal(await group("cat1").locator('[data-channel-id="a"]').count(),1);assert.equal(await row("a").getAttribute("data-group"),"default-text");await page.evaluate(()=>{window.pause=false;window.release();});await settled();assert.equal(await count(),n+1);assert.equal(await row("a").getAttribute("data-group"),"default-text");await page.evaluate(()=>window.reject=false);
 n=await count();await begin(row("a"));await target(row("c"),.2);await page.locator("[data-drag-preview]").waitFor();await page.evaluate(()=>window.revoke("a"));await settled();await page.mouse.up();assert.equal(await row("a").count(),0);assert.equal(await count(),n);
 // Deliberate touch hold versus swipe; same persisted line semantics.
 const cdp=await context.newCDPSession(page);await cdp.send("Emulation.setTouchEmulationEnabled",{enabled:true,maxTouchPoints:1});const tap=(type,touchPoints)=>cdp.send("Input.dispatchTouchEvent",{type,touchPoints});
 const r=await box(row("b").locator("button:first-child")),t={x:Math.round(r.x+15),y:Math.round(r.y+r.height/2)};
 await tap("touchStart",[t]);await tap("touchMove",[{x:t.x,y:t.y+20}]);await page.waitForTimeout(600);assert.equal(await page.locator("[data-drag-preview]").count(),0);await tap("touchEnd",[]);assert.equal(await count(),n);
 await tap("touchStart",[t]);await page.locator("[data-drag-preview]").waitFor();const destination=await box(row("c"));await tap("touchMove",[{x:Math.round(destination.x+destination.width/2),y:Math.round(destination.y+destination.height*.2)}]);await page.locator('[data-drag-indicator="line"]').waitFor();await page.evaluate(()=>{window.pause=true;window.release=undefined;});await tap("touchEnd",[]);await page.waitForFunction(()=>typeof window.release==="function");assert.equal(await group("cat1").locator('[data-channel-id="b"]').count(),1);assert.equal(await page.locator("[data-drag-preview],[data-drag-placeholder]").count(),0);await page.evaluate(()=>{window.pause=false;window.release();});await settled();assert.equal(await row("b").getAttribute("data-group"),"cat1");
 await cdp.send("Emulation.setTouchEmulationEnabled",{enabled:false});await cdp.detach();
 await page.evaluate(()=>{window.pause=true;window.release=undefined;});await begin(row("c"));await target(row("d"),.2);await page.mouse.up();await page.waitForFunction(()=>typeof window.release==="function");await page.evaluate(()=>window.changeScope());await row("new").waitFor();await page.evaluate(()=>window.release());await page.waitForTimeout(100);assert.equal(await row("c").count(),0);assert.equal(await page.locator("[data-drag-preview],[data-drag-pending],[data-drag-committing]").count(),0);
 assert.deepEqual(errors,[]);
 console.log("PASS actual messenger navigation adapter: line/container targets, stable source/ACK, channel & DM separation, category reorder/hover, denial, revoke, touch and stale scope");
}finally{await browser.close();}
