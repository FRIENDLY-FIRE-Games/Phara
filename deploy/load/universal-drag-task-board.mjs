import assert from "node:assert/strict";
import {createRequire} from "node:module";
import {readFile} from "node:fs/promises";
import {fileURLToPath} from "node:url";
if(process.env.PHARA_LOCAL_SYNTHETIC!=="1"&&process.env.GITHUB_ACTIONS!=="true")throw Error("Isolated synthetic task board required");
const root=new URL("../../",import.meta.url),require=createRequire(import.meta.url),webRequire=createRequire(new URL("web/package.json",root));
const {build}=process.env.PHARA_DND_ESBUILD?require(process.env.PHARA_DND_ESBUILD):webRequire("esbuild");
const {chromium}=process.env.PHARA_DND_PLAYWRIGHT?require(process.env.PHARA_DND_PLAYWRIGHT):require("playwright-core");
const entry=fileURLToPath(new URL("web/src/task-board.ts",root));
const {outputFiles}=await build({stdin:{contents:`
import {setupTaskBoard} from ${JSON.stringify(entry.replaceAll("\\","/"))};
const statuses=[{id:1,name:"Todo",completed:false,start:true},{id:2,name:"Doing",completed:false},{id:3,name:"Done",completed:true}],workflow={version:1,restricted:true,statuses,transitions:[{from:1,to:2},{from:2,to:1},{from:2,to:3},{from:3,to:1}]};
const card=(id,statusId,version=1,archived=false)=>({id,number:"FIX-"+id,title:"Card "+id,statusId,status:statuses.find(s=>s.id===statusId).name,version,archived,completed:false});
let cards=[card(14,1,1,true),card(13,2),card(12,1),card(11,1,7)],server=structuredClone(cards),writable=true,guard=true,busy=false,scope=0;
window.calls=[];window.opened=[];window.chips=[];window.pause=false;window.reject=false;window.confirmedStatus=id=>server.find(card=>card.id===id)?.statusId;
let board;
function render(){board.render(workflow,cards,undefined,writable);}
async function move(source,statusId){
 const ticket=scope;
 window.calls.push({id:source.id,version:source.version,statusId});
 busy=true;board.setBusy(true);
 if(window.pause)await new Promise(resolve=>window.release=resolve);
 if(ticket!==scope)return false;
 const current=server.find(card=>card.id===source.id);
 const allowed=writable&&!window.reject&&current&&!current.archived&&current.version===source.version&&workflow.transitions.some(rule=>rule.from===current.statusId&&rule.to===statusId);
 if(allowed){current.statusId=statusId;current.status=statuses.find(s=>s.id===statusId).name;current.version++;cards=structuredClone(server);}
 else board.showMessage("Server denied or version conflict");
 render();busy=false;board.setBusy(false);return Boolean(allowed);
}
board=setupTaskBoard(id=>window.opened.push(id),move,(row,card)=>{
 const chip=document.createElement("button");chip.className="task-board-field-chip";chip.textContent="Field";chip.addEventListener("click",()=>window.chips.push(card.id));row.append(chip);
},()=>guard&&writable&&!busy,render);
window.setWritable=w=>{writable=w;render();};window.setGuard=value=>guard=value;window.refreshUnrelated=()=>{cards=cards.map(card=>card.id===12?{...card,title:"Updated card"}:card);render();};
window.remoteVersion=()=>{server.find(card=>card.id===11).version++;};
window.changeScope=()=>{scope++;board.resetDrag();busy=false;board.setBusy(false);cards=[card(99,1)];server=structuredClone(cards);render();};
window.board=board;render();
`,resolveDir:fileURLToPath(root)},bundle:true,format:"iife",write:false});
const css=await readFile(new URL("web/src/app.css",root),"utf8");
const fixture=`<!doctype html><meta charset="utf-8"><style>${css}
body{display:block;width:100%;margin:0;min-height:100vh;background:white;} #task-board{width:calc(100vw - 40px);margin:20px;box-sizing:border-box;} #task-board-message{margin:0;} :root{--accent:#007bff;--surface:white;--ink:#222;--muted:#444;--edge:#aaa;--accent-soft:#def;}
</style><p id="task-board-message" hidden></p><div id="task-board"></div>`;
const browser=await chromium.launch({executablePath:process.env.PHARA_DND_BROWSER||process.env.PHARA_LOAD_BROWSER,headless:true});
const context=await browser.newContext({viewport:{width:1100,height:840},serviceWorkers:"block"});await context.route("**/*",route=>route.request().url()==="https://board-drag-fixture.invalid/"?route.fulfill({contentType:"text/html",body:fixture}):route.abort());
const page=await context.newPage();page.setDefaultTimeout(5000);const errors=[];page.on("pageerror",error=>errors.push(error.message));
const card=id=>page.locator(`#task-board .task-board-card[data-task-id="${id}"]`);
const col=id=>page.locator(`#task-board .task-board-column[data-status-id="${id}"]`);
const statusOf=id=>card(id).evaluate(el=>Number(el.closest("[data-status-id]").dataset.statusId));
const box=async locator=>{const r=await locator.boundingBox();assert.ok(r);return r;};
const begin=async(id,control=":scope > button:first-child")=>{const r=await box(card(id).locator(control));await page.mouse.move(r.x+Math.min(15,r.width/2),r.y+r.height/2);await page.mouse.down();return r;};
const target=async status=>{const r=await box(col(status));await page.mouse.move(r.x+r.width/2,Math.min(r.y+100,r.y+r.height/2),{steps:10});};
const settled=()=>page.waitForFunction(()=>!document.querySelector("[data-drag-preview],[data-drag-committing]"));
const calls=()=>page.evaluate(()=>window.calls);
const count=async()=> (await calls()).length;
try {
 await page.goto("https://board-drag-fixture.invalid/");await page.addScriptTag({content:outputFiles[0].text});await card(11).waitFor();
 await card(11).locator(":scope > button:first-child").click();assert.equal(await page.evaluate(()=>window.opened.at(-1)),11);
 await card(11).locator(".task-board-field-chip").click();assert.equal(await page.evaluate(()=>window.chips.at(-1)),11);
 await begin(11,".task-board-field-chip");await target(2);assert.equal(await page.locator("[data-drag-preview]").count(),0);await page.mouse.up();
 await begin(14);await target(2);assert.equal(await page.locator("[data-drag-preview]").count(),0);await page.mouse.up();assert.equal(await count(),0);
 await begin(11);await target(1);await page.locator("[data-drag-preview]").waitFor();assert.equal(await page.locator("[data-drag-indicator]:not([hidden])").count(),0);await page.mouse.up();await settled();assert.equal(await count(),0);
 await begin(11);await target(3);assert.equal(await page.locator("[data-drag-indicator]:not([hidden])").count(),0);await page.mouse.up();await settled();assert.equal(await count(),0);assert.equal(await page.locator("#task-board-message").isVisible(),true);
 const initial=await box(card(11)),other=await box(card(12)),source=await card(11).elementHandle();
 await begin(11);await target(2);await page.locator('[data-drag-indicator="container"]').waitFor();assert.equal(await page.locator('[data-drag-indicator="line"]').count(),0);
 assert.deepEqual(await box(card(11)),initial);assert.deepEqual(await box(card(12)),other);assert.equal(await count(),0);
 await page.evaluate(()=>window.refreshUnrelated());assert.equal(await source.evaluate(el=>el.isConnected),true);assert.deepEqual(await box(card(11)),initial);
 await page.keyboard.press("Escape");await page.mouse.up();await settled();assert.equal(await count(),0);assert.equal(await statusOf(11),1);
 // Held ACK: stable keyed DOM moves immediately; confirmed server data has not.
 const pendingHandle=await card(11).elementHandle();await page.evaluate(()=>{window.pause=true;window.release=undefined;});await begin(11);await target(2);await page.mouse.up();await page.waitForFunction(()=>typeof window.release==="function");
 assert.equal(await statusOf(11),2);assert.equal(await page.evaluate(()=>window.confirmedStatus(11)),1);assert.equal(await pendingHandle.evaluate(el=>el.isConnected&&el.hasAttribute("data-drag-pending")&&el.inert),true);assert.equal(await page.locator("[data-drag-placeholder],[data-drag-preview],[data-drag-indicator],html[data-universal-dragging]").count(),0);assert.deepEqual((await calls()).at(-1),{id:11,version:7,statusId:2});
 await page.evaluate(()=>{window.pause=false;window.release();});await settled();assert.equal(await statusOf(11),2);
 // Held denied CAS: pending visual then exactly one rollback, no confirmed move.
 await page.evaluate(()=>{window.remoteVersion();window.pause=true;window.release=undefined;});await begin(11);await target(1);await page.mouse.up();await page.waitForFunction(()=>typeof window.release==="function");assert.equal(await statusOf(11),1);assert.equal(await page.evaluate(()=>window.confirmedStatus(11)),2);await page.evaluate(()=>{window.pause=false;window.release();});await settled();assert.equal(await statusOf(11),2);
 assert.deepEqual((await calls()).at(-1),{id:11,version:8,statusId:1});
 assert.equal(await page.locator("#task-board-message").isVisible(),true);
 await page.evaluate(()=>window.setGuard(false));let n=await count();await begin(12);await target(2);assert.equal(await page.locator("[data-drag-preview]").count(),0);await page.mouse.up();assert.equal(await count(),n);await page.evaluate(()=>window.setGuard(true));
 // Reader conversion cancels an already-held card and never sends its move.
 await begin(12);await target(2);await page.locator("[data-drag-preview]").waitFor();await page.evaluate(()=>window.setWritable(false));await settled();await page.mouse.up();assert.equal(await count(),n);
 assert.equal(await card(12).getAttribute("data-movable"),null);await begin(12);await target(2);assert.equal(await page.locator("[data-drag-preview]").count(),0);await page.mouse.up();await page.evaluate(()=>window.setWritable(true));
 // Existing keyboard status form remains lazy and works while card drag is separate.
 assert.equal(await page.locator("#task-board .task-board-move form").count(),0);
 await card(12).locator(".task-board-move > summary").press("Enter");await card(12).locator("select").selectOption("2");await card(12).locator("button[type=submit]").click();
 await page.waitForFunction(()=>document.querySelector('[data-status-id="2"] [data-task-id="12"]'));assert.equal(await statusOf(12),2);
 // Native swipe is left alone; only a deliberate hold moves the current card.
 const cdp=await context.newCDPSession(page);await cdp.send("Emulation.setTouchEmulationEnabled",{enabled:true,maxTouchPoints:1});
 const tap=(type,touchPoints)=>cdp.send("Input.dispatchTouchEvent",{type,touchPoints});
 const touch=await box(card(12).locator(":scope > button:first-child")),t={x:Math.round(touch.x+15),y:Math.round(touch.y+touch.height/2)};
 n=await count();await tap("touchStart",[t]);await tap("touchMove",[{x:t.x,y:t.y+20}]);await page.waitForTimeout(600);assert.equal(await page.locator("[data-drag-preview]").count(),0);await tap("touchEnd",[]);assert.equal(await count(),n);
 await tap("touchStart",[t]);await page.locator("[data-drag-preview]").waitFor();const destination=await box(col(3));await tap("touchMove",[{x:Math.round(destination.x+destination.width/2),y:Math.round(destination.y+80)}]);await page.locator('[data-drag-indicator="container"]').waitFor();await page.evaluate(()=>{window.pause=true;window.release=undefined;});await tap("touchEnd",[]);await page.waitForFunction(()=>typeof window.release==="function");assert.equal(await statusOf(12),3);assert.equal(await page.evaluate(()=>window.confirmedStatus(12)),2);assert.equal(await page.locator("[data-drag-preview],[data-drag-placeholder]").count(),0);await page.evaluate(()=>{window.pause=false;window.release();});await settled();assert.equal(await statusOf(12),3);
 await cdp.send("Emulation.setTouchEmulationEnabled",{enabled:false});await cdp.detach();
 // Real horizontal board scroll during drag, without changing task status.
 await page.setViewportSize({width:470,height:840});
 await page.locator("#task-board").evaluate(el=>el.scrollLeft=0);const board=await box(page.locator("#task-board"));n=await count();await begin(11);
 await page.mouse.move(board.x+board.width-5,board.y+80,{steps:10});await page.waitForFunction(()=>document.querySelector("#task-board").scrollLeft>20);
 await page.keyboard.press("Escape");await page.mouse.up();await settled();assert.equal(await count(),n);
 await page.setViewportSize({width:1100,height:840});
 // Scope reset during pending backend acknowledgement must not apply old data.
 await page.evaluate(()=>{window.pause=true;window.release=undefined;});await begin(12);await target(1);await page.mouse.up();await page.waitForFunction(()=>typeof window.release==="function");await page.evaluate(()=>window.changeScope());await card(99).waitFor();await page.evaluate(()=>{window.pause=false;window.release();});await page.waitForTimeout(100);assert.equal(await card(12).count(),0);assert.equal(await page.locator("[data-drag-preview],[data-drag-pending],[data-drag-committing]").count(),0);
 assert.deepEqual(errors,[]);
 console.log("PASS actual Kanban board: controls, allowed/forbidden/current status targets, stable preview and source, pending ACK/CAS denial, permission revoke, keyboard move, long press/swipe, horizontal scroll and scope reset");
}finally{await browser.close();}
