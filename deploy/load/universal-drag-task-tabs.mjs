import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { readFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
const allowed=process.env.GITHUB_ACTIONS==="true"||process.env.PHARA_LOCAL_SYNTHETIC==="1";
if(!allowed)throw Error("Only synthetic task drag fixture is supported");
const root=new URL("../../",import.meta.url),require=createRequire(import.meta.url),webRequire=createRequire(new URL("web/package.json",root));
const {build}=process.env.PHARA_DND_ESBUILD?require(process.env.PHARA_DND_ESBUILD):webRequire("esbuild");
const {chromium}=process.env.PHARA_DND_PLAYWRIGHT?require(process.env.PHARA_DND_PLAYWRIGHT):require("playwright-core");
const entry=fileURLToPath(new URL("web/src/task-workspace-tabs.ts",root));
const {outputFiles}=await build({stdin:{contents:`
import {setupTaskWorkspaceTabs} from ${JSON.stringify(entry.replaceAll("\\","/"))};
let active="table", controller;
const render=()=>controller.render({scopeKey:"synthetic",activeId:active,visible:true,disabled:false,ready:true});
controller=setupTaskWorkspaceTabs(id=>{active=id;render()},render,()=>!window.denyMove);
controller.register({id:"links",label:"Links",icon:"icon-list",defaultVisible:true});
controller.register({id:"timeline",label:"Timeline",icon:"icon-list",defaultVisible:true});
window.renderTabs=render;render();
`,resolveDir:fileURLToPath(root)},bundle:true,format:"iife",write:false});
const css=await readFile(new URL("web/src/app.css",root),"utf8");
const fixture=`<!DOCTYPE html><meta charset="utf-8"><style>${css}
body{display:block;width:100%;margin:0;min-height:100vh;background:white;} #task-list-panel{display:block;padding:20px;width:calc(100vw - 40px);box-sizing:border-box;} #task-layout-field{width:100%;} #task-dock-canvas{height:400px;min-height:400px;} #task-tab-row{display:flex;} .task-dock-group{min-height:400px;} :root{--accent:#007bff;--surface:white;--ink:#222;--muted:#444;--edge:#aaa;--accent-soft:#def;}
</style><main id="task-list-panel"><div id="task-layout-field" class="task-layout-tabs"><div id="task-tab-row"><div id="task-tab-strip"></div><button id="task-tab-add">+</button></div><div id="task-tab-menu" hidden></div></div><div id="task-table">Table</div><div id="task-board">Board</div><div id="task-links">Links</div><div id="task-timeline">Timeline</div><div id="task-more"></div></main>`;
const browser=await chromium.launch({executablePath:process.env.PHARA_DND_BROWSER||process.env.PHARA_LOAD_BROWSER,headless:true});
const context=await browser.newContext({viewport:{width:1100,height:800},serviceWorkers:"block"});
await context.route("**/*",route=>route.request().url()==="https://drag-fixture.invalid/"?route.fulfill({contentType:"text/html",body:fixture}):route.abort());
const page=await context.newPage();page.setDefaultTimeout(5000);const errors=[];page.on("pageerror",error=>errors.push(error.message));
const order=()=>page.locator("#task-tab-strip > .task-workspace-tab").evaluateAll(items=>items.map(x=>x.dataset.tabId));
const boxes=()=>page.locator("#task-tab-strip > .task-workspace-tab").evaluateAll(items=>items.map(x=>{const r=x.getBoundingClientRect();return [r.x,r.y,r.width,r.height]}));
const tab=id=>page.locator(".task-workspace-tab[data-tab-id="+id+"]");
const start=async id=>{const r=await tab(id).boundingBox();await page.mouse.move(r.x+15,r.y+r.height/2);await page.mouse.down();return r;};
const setup=async()=>{await page.goto("https://drag-fixture.invalid/");await page.addScriptTag({content:outputFiles[0].text});await page.locator("#task-tab-strip .task-workspace-tab").first().waitFor();};
try{
 await setup();const original=await order(), initial=await boxes();assert.deepEqual(original,["table","board","links","timeline"]);
 let r=await start("table"),target=await tab("links").boundingBox();
 await page.mouse.move(target.x+target.width-3,target.y+r.height/2,{steps:10});
 await page.locator("[data-drag-preview]").waitFor();
 assert.deepEqual(await boxes(),initial,"source and other tabs retain their original bounding boxes");
 assert.deepEqual(await order(),original);
 assert.equal(await page.locator("[data-drag-placeholder]").getAttribute("data-tab-id"),"table");
 await page.locator('[data-drag-indicator="slot"]').waitFor();
 const preview=await page.locator("[data-drag-preview]").boundingBox();assert.ok(Math.abs(preview.x-(target.x+target.width-18))<2,"preview follows pointer with original grip offset");
 await page.keyboard.press("Escape");await page.mouse.up();await page.locator("[data-drag-preview]").waitFor({state:"detached"});
 assert.deepEqual(await order(),original);
 assert.deepEqual(await boxes(),initial);
 r=await start("table");await page.mouse.move(900,760,{steps:8});await page.mouse.up();await page.locator("[data-drag-preview]").waitFor({state:"detached"});assert.deepEqual(await order(),original);
 r=await start("table");await page.mouse.move(target.x+target.width-3,target.y+r.height/2,{steps:8});await page.mouse.up();
 await page.locator("[data-drag-preview]").waitFor({state:"detached"});assert.deepEqual(await order(),["board","links","table","timeline"]);
 await setup();assert.deepEqual(await order(),["board","links","table","timeline"],"scoped persistence survives reload");
 const preceding=await order();r=await start("board");await page.mouse.move(r.x+17,r.y+r.height/2);assert.equal(await page.locator("[data-drag-preview]").count(),0,"small movement remains a click");await page.mouse.up();
 r=await start("board");const deniedTarget=await tab("timeline").boundingBox();await page.mouse.move(deniedTarget.x+deniedTarget.width-4,deniedTarget.y+15,{steps:10});await page.locator('[data-drag-indicator="slot"]').waitFor();await page.evaluate(()=>window.denyMove=true);await page.mouse.up();await page.locator("[data-drag-preview]").waitFor({state:"detached"});assert.deepEqual(await order(),preceding,"permission revoked before release prevents commit");await page.evaluate(()=>window.denyMove=false);
 await tab("table").locator("button[data-task-layout]").click();assert.equal(await tab("table").locator("button[data-task-layout]").getAttribute("aria-pressed"),"true");
 r=await start("links");const pane=await page.locator("#task-dock-canvas .task-dock-group").boundingBox();
 await page.mouse.move(pane.x+pane.width-15,pane.y+100,{steps:12});
 await page.locator('[data-drag-indicator="container"]').waitFor();
 assert.equal(await page.locator("#task-dock-canvas .task-dock-group").count(),1);
 await page.mouse.up();await page.locator('#task-dock-canvas[data-split="true"]').waitFor();
 assert.equal(await page.locator("#task-dock-canvas .task-dock-group").count(),2);
 await tab("links").locator(".task-tab-undock").click();await page.locator('#task-dock-canvas[data-split="false"]').waitFor();
 // Actual CDP touchscreen events in an isolated Chromium context, not native Android certification.
 const cdp=await context.newCDPSession(page);await cdp.send("Emulation.setTouchEmulationEnabled",{enabled:true,maxTouchPoints:1});
 const tap=async(type,touchPoints)=>cdp.send("Input.dispatchTouchEvent",{type,touchPoints});
 const touchPoint={x:Math.round((await tab("board").boundingBox()).x+15),y:Math.round((await tab("board").boundingBox()).y+15)};
 await tap("touchStart",[touchPoint]);await tap("touchMove",[{x:touchPoint.x+22,y:touchPoint.y+2}]);await page.waitForTimeout(600);assert.equal(await page.locator("[data-drag-preview]").count(),0,"swipe does not start drag");await tap("touchEnd",[]);
 await tap("touchStart",[touchPoint]);await page.locator("[data-drag-preview]").waitFor();const destination=await tab("table").boundingBox();await tap("touchMove",[{x:Math.round(destination.x+destination.width-3),y:Math.round(destination.y+15)}]);await page.locator('[data-drag-indicator="slot"]').waitFor();await tap("touchEnd",[]);await page.locator("[data-drag-preview]").waitFor({state:"detached"});assert.ok((await order()).indexOf("board")>(await order()).indexOf("table"));
 assert.deepEqual(errors,[]);
 console.log("PASS actual task tabs: pointer threshold, stable layout & preview, slot & dock overlays, Escape, invalid return, reorder, persist, select, dock/undock, touch swipe and hold");
}finally{await browser.close();}
