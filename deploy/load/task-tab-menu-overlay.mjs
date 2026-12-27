// Real task tabs/dock/timeline components, compiled CSS and synthetic data only.
// After npm ci and npm run build in web, npm ci in deploy/load, run with
// PHARA_LOCAL_SYNTHETIC=1 and PHARA_LOAD_BROWSER set to a Chromium executable.
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { readFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright-core";

if (process.env.PHARA_LOCAL_SYNTHETIC !== "1") throw Error("Explicit isolated fixture required");
const requireWeb = createRequire(new URL("../../web/package.json", import.meta.url));
const { build } = requireWeb("esbuild");
const css = await readFile(new URL("../../web/dist/app.css", import.meta.url), "utf8");
const fixture = await build({ stdin: { contents: `
import {setupTaskWorkspaceTabs} from "./task-workspace-tabs.js";
import {setupTaskTimeline} from "./task-timeline.js";
const data = {today:"2026-12-27", writable:true, next:null, edges:[], tasks:Array.from({length:24},(_,i)=>({id:i+1,number:"FIX-"+(i+1),title:"Task "+(i+1),kind:"task",parentId:null,version:1,status:"todo",completed:false,archived:false,start:"2026-12-26",end:"2026-12-30",context:false}))};
const timeline=setupTaskTimeline(async()=>data,()=>{},async()=>{});
let active="timeline";
const tabs=setupTaskWorkspaceTabs(id=>{active=id;render()},()=>render(),()=>true);
tabs.register({id:"links",label:"Links",icon:"icon-links"});
tabs.register({id:"timeline",label:"Timeline",icon:"icon-list"});
function render(){
 tabs.render({scopeKey:"fixture",activeId:active,visible:true,disabled:false,ready:true});
 for(const id of ["table","board","links"]) document.querySelector("#task-"+id).hidden=!tabs.shown().includes(id);
 timeline.render(tabs.shown().includes("timeline")?{route:"/fixture",search:"",revision:"1"}:undefined);
}
render();`, resolveDir: fileURLToPath(new URL("../../web/src/", import.meta.url)), sourcefile:"overlay-fixture.ts", loader:"ts" }, bundle:true, format:"iife", write:false, platform:"browser" });
const html=`<!doctype html><meta charset="utf-8"><style>${css}</style><main><section id="tasks-view" class="standalone-view"><h1>Tasks</h1><div id="task-area" class="task-layout"><section id="task-list-panel" class="surface"><div id="task-layout-field" class="task-layout-tabs"><div id="task-tab-row"><div id="task-tab-strip"></div><button id="task-tab-add" aria-expanded="false">+</button></div><div id="task-tab-menu" class="task-tab-menu" hidden></div></div><div id="task-table">List</div><div id="task-board">Board</div><div id="task-links">Links</div><div id="task-timeline"></div><div id="task-more" hidden></div></section></div></section></main><script src="/fixture.js"></script>`;
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
try {
 const context=await browser.newContext({viewport:{width:1250,height:840},serviceWorkers:"block"});
 await context.route("**/*",route=>{const u=new URL(route.request().url());if(u.origin!=="https://task-menu-fixture.test")return route.abort();return u.pathname==="/fixture.js"?route.fulfill({contentType:"text/javascript",body:fixture.outputFiles[0].text}):route.fulfill({contentType:"text/html",body:html})});
 const page=await context.newPage();page.setDefaultTimeout(5000);
 const errors=[];page.on("pageerror",e=>errors.push(e.message));
 await page.goto("https://task-menu-fixture.test");
 const menu=page.locator("#task-tab-menu"),add=page.locator("#task-tab-add"),grid=page.locator(".timeline-grid-header");
 async function openAndCheck(label, requireOverlap=false){
  await add.click();await menu.waitFor();
  const result=await menu.evaluate(el=>{
   const m=el.getBoundingClientRect(),h=document.querySelector(".timeline-grid-header")?.getBoundingClientRect();
   const left=Math.max(m.left,h?.left??Infinity),right=Math.min(m.right,h?.right??-Infinity),top=Math.max(m.top,h?.top??Infinity),bottom=Math.min(m.bottom,h?.bottom??-Infinity);
   const overlap=right-left>4&&bottom-top>4;
   const points=[...el.querySelectorAll(".task-tab-option")].map(row=>{const b=row.getBoundingClientRect();return [b.left+8,b.top+b.height/2]});
   if(overlap)points.push([(left+right)/2,(top+bottom)/2]);
   const covered=points.filter(([x,y])=>!el.contains(document.elementFromPoint(x,y)));
   return {overlap,covered};
  });
  if(requireOverlap)assert.ok(result.overlap,`${label}: fixture must exercise overlap`);
  assert.deepEqual(result.covered,[],`${label}: menu must receive hit tests above overlapping content`);
  await page.keyboard.press("Escape");await menu.waitFor({state:"hidden"});
 }
 await grid.waitFor();await page.locator(".timeline-row").first().waitFor();
 await openAndCheck("timeline",true);
 await page.locator(".timeline-viewport").evaluate(el=>{el.scrollTop=180;el.scrollLeft=320});
 assert.ok(await grid.evaluate(header=>{const viewport=header.closest(".timeline-viewport"),label=header.firstElementChild;return viewport.scrollTop>0&&viewport.scrollLeft>0&&Math.abs(header.getBoundingClientRect().top-viewport.getBoundingClientRect().top)<3&&Math.abs(label.getBoundingClientRect().left-viewport.getBoundingClientRect().left)<3}),"timeline header and left label remain sticky after scrolling");
 await openAndCheck("scrolled timeline",true);
 for(const id of ["table","board","links"]){await page.locator(`[data-task-layout="${id}"]`).click();await openAndCheck(id)}
 await page.locator('[data-task-layout="timeline"]').click();
 await add.click();await menu.locator('.task-tab-option:has-text("Links") [data-task-dock-placement="right"]').click();
 await page.locator('#task-dock-canvas[data-split="true"]').waitFor();await grid.waitFor();
 await openAndCheck("docked timeline",true);
 await page.setViewportSize({width:390,height:844});await page.locator('#task-dock-canvas[data-collapsed="true"]').waitFor();
 await page.locator('[data-task-layout="timeline"]').click();await grid.waitFor();
 await openAndCheck("compact timeline");
 assert.deepEqual(errors,[]);console.log("PASS task tab menu above sticky timeline, scrolled calendar, other views, dock and compact layout");
} finally { await browser.close(); }
