import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {createRequire} from "node:module";
import {fileURLToPath,pathToFileURL} from "node:url";
if(process.env.PHARA_LOCAL_SYNTHETIC!=="1")throw Error("explicit isolated synthetic browser required");
const {build}=createRequire(new URL("../../web/package.json",import.meta.url))("esbuild");
const {chromium}=await import(process.env.PHARA_LOAD_PLAYWRIGHT_MODULE?pathToFileURL(process.env.PHARA_LOAD_PLAYWRIGHT_MODULE).href:"playwright-core");
const css=await readFile(new URL("../../web/src/visual-board/canvas-prototype.css",import.meta.url),"utf8");
const {outputFiles}=await build({stdin:{contents:'export {mountWorkspaceBoardRead,completeBoardReadBundle} from "./workspace-board-read.js";',resolveDir:fileURLToPath(new URL("../../web/src/visual-board/",import.meta.url)),loader:"ts"},bundle:true,format:"iife",globalName:"BoardFixture",write:false});
const browser=await chromium.launch({headless:true,executablePath:process.env.PHARA_LOAD_BROWSER||undefined});
try{
 const ctx=await browser.newContext({viewport:{width:1000,height:800},serviceWorkers:"block"});await ctx.route("**/*",r=>r.request().url()==="https://board-cache.fixture.invalid/"?r.fulfill({contentType:"text/html",body:"<!doctype html>"}):r.abort());const p=await ctx.newPage();p.setDefaultTimeout(5000);
 await p.goto("https://board-cache.fixture.invalid/");await p.setContent('<!doctype html><style>'+css+'\n#host,.workspace-board-read-surface{width:900px;height:660px}</style><main id="host"></main>');
 await p.addScriptTag({content:outputFiles[0].text});
 await p.evaluate(async()=>{
  window.scope={server:"synthetic",accountId:7,spaceId:9};window.valid=true;window.counts={probe:0,struct:0,presentation:0,bundle:0};
  window.label="first board label";window.revision=1;window.pending=true;window.reload=undefined;window.fallback=false;
  const bid="10000000-0000-4000-8000-000000000001",oid="10000000-0000-4000-8000-000000000002";
  const make=()=>{const board={id:bid,spaceId:9,schema:1,generation:1,revision};return {snapshot:{board,access:{canComment:false,canEdit:false},objects:[{id:oid,boardId:bid,kind:"sticky",revision,geometry:{x:0,y:0,width:100,height:50,rotation:0}}]},labels:{board,kind:"labels",labels:[{objectId:oid,label,color:"sky"}],lines:[]},lines:{board,kind:"lines",labels:[],lines:[]}}};
  window.mount=BoardFixture.mountWorkspaceBoardRead(document.querySelector("#host"),async(s,q)=>{if(!valid||s.server!==scope.server||s.accountId!==scope.accountId||s.spaceId!==scope.spaceId)throw Error("deny");counts[q.limit===1?"probe":"struct"]++;return make().snapshot;},async(s,q)=>{if(!valid||s.server!==scope.server||s.accountId!==scope.accountId||s.spaceId!==scope.spaceId)throw Error("deny");counts.presentation++;return make()[q.kind];},{policy:async()=>{throw Error("unused")},comments:{read(){throw Error("unused")},apply(){throw Error("unused")}},bundle:async(s,signal)=>{if(!valid||s.server!==scope.server||s.accountId!==scope.accountId||s.spaceId!==scope.spaceId)throw Error("deny");counts.bundle++;if(pending)await new Promise(r=>window.reload=r);if(signal.aborted||!valid)return;return window.fallback?undefined:BoardFixture.completeBoardReadBundle(make());}});
  window.admission={scope,key:"exact",valid:()=>valid};
  await mount.update(admission);
 });
 await p.locator("#host>button").click();await p.waitForFunction(()=>!!window.reload);assert.equal(await p.locator(".visual-board-prototype").count(),0);
 await p.evaluate(()=>{pending=false;reload()});await p.locator(".visual-board-prototype").waitFor();
 assert.deepEqual(await p.evaluate(()=>counts),{probe:1,struct:0,presentation:0,bundle:1});
 await p.locator(".visual-board-object-panel summary").click();await p.locator(".visual-board-search input").fill("first board label");await p.locator("[data-board-search-object]").waitFor();
 await p.evaluate(async()=>{label="changed board label";revision=2;await mount.update(admission);});await p.locator(".visual-board-prototype").waitFor();
 await p.locator(".visual-board-object-panel summary").click();await p.locator(".visual-board-search input").fill("changed board label");await p.locator("[data-board-search-object]").waitFor();
 await p.evaluate(async()=>{fallback=true;await mount.update(admission)});await p.locator(".visual-board-prototype").waitFor();
 assert.deepEqual(await p.evaluate(()=>counts),{probe:1,struct:1,presentation:2,bundle:3});
 await p.evaluate(()=>{pending=true;reload=undefined;void mount.update(admission)});await p.waitForFunction(()=>!!window.reload);assert.equal(await p.locator(".visual-board-prototype").count(),0);
 await p.evaluate(()=>{valid=false;mount.clear();reload()});await p.waitForFunction(()=>!document.querySelector(".visual-board-prototype"));assert.equal(await p.locator("[data-board-search-object]").count(),0);
 await ctx.close();console.log("PASS actual compiled read-only Board mount: no pre-authority canvas, complete bundle avoids paged reads, changed label, ordinary fallback, in-flight revoke clears");
}finally{await browser.close();}
