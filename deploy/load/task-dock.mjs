import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

const origin=process.env.PHARA_LOAD_URL;
if(origin!=="http://127.0.0.1:8081"||process.env.GITHUB_ACTIONS!=="true")throw Error("Task docking requires isolated CI release");
const fixture=JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE,"utf8"));
const users=fixture.users.filter(user=>user.role==="editor"&&user.space===2).slice(0,2);
assert.equal(users.length,2);
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
async function open(user,width=1500,height=980){
  const context=await browser.newContext({viewport:{width,height}});
  await context.addCookies([{url:origin,name:"phara_session",value:user.token,httpOnly:true,sameSite:"Strict"}]);
  const page=await context.newPage();page.setDefaultTimeout(20000);
  await page.goto(origin+"/?space=2");await page.locator("#account:not([hidden])").waitFor();
  await page.locator('button[data-view="tasks"]').click();await page.locator('#task-area:not([hidden])').waitFor();
  return {page,context};
}
const tab=id=>'[data-tab-id="'+id+'"]';
const pane=id=>'[data-task-view-pane="'+id+'"]';
const canvas="#task-dock-canvas";
try{
  const {page,context}=await open(users[0]);await page.locator('[data-task-layout="table"]').click();
  // Change actual table spacing while retaining selected card and row/control nodes.
  const row=page.locator("#task-table tbody tr").first();await row.waitFor();await row.locator("button[data-task-id]").click();await page.locator("#task-card:not([hidden])").waitFor();
  const selected=page.locator("#task-table tbody tr[data-selected]");await selected.waitFor();const selectedNode=await selected.elementHandle(),cell=selected.locator(".task-summary-cell"),button=cell.locator("button[data-task-id]");
  const dimensions=()=>cell.evaluate(el=>({padding:parseFloat(getComputedStyle(el).paddingBlockStart),height:el.parentElement.getBoundingClientRect().height,buttonHeight:el.querySelector("button").getBoundingClientRect().height,id:el.parentElement.dataset.taskNumber}));
  const defaultSpacing=await dimensions();
  await page.locator("#personal-settings-button").click();const densityModal=page.locator("#live-personal-settings"),appearanceNav=densityModal.locator('[data-section="appearance"]'),settingsBack=densityModal.locator(".personal-settings-back");await densityModal.waitFor();await densityModal.locator("#profile-view:not([hidden])").waitFor();await appearanceNav.waitFor({state:"visible"});await appearanceNav.click();await densityModal.locator("#appearance-view:not([hidden])").waitFor();await densityModal.locator("#list-density").selectOption("compact");await settingsBack.click();await densityModal.waitFor({state:"hidden"});
  const compactSpacing=await dimensions();assert.ok(compactSpacing.padding<defaultSpacing.padding&&compactSpacing.height<defaultSpacing.height);assert.equal(compactSpacing.buttonHeight,defaultSpacing.buttonHeight);assert.equal(compactSpacing.id,defaultSpacing.id);assert.ok(await selectedNode.evaluate(el=>el.isConnected));assert.equal(await button.getAttribute("aria-current"),"true");
  await page.locator("#task-card-back").click();await page.locator("#task-card").waitFor({state:"hidden"});
  const touch=await context.newCDPSession(page);await touch.send("Emulation.setTouchEmulationEnabled",{enabled:true,maxTouchPoints:1});await page.waitForFunction(()=>matchMedia("(any-pointer: coarse)").matches);assert.equal(await row.locator(".task-summary-cell").evaluate(el=>parseFloat(getComputedStyle(el).paddingBlockStart)),defaultSpacing.padding);await touch.send("Emulation.setTouchEmulationEnabled",{enabled:false});await touch.detach();await page.waitForFunction(()=>!matchMedia("(any-pointer: coarse)").matches);
  await page.setViewportSize({width:390,height:844});assert.equal(await row.locator(".task-summary-cell").evaluate(el=>getComputedStyle(el).paddingBlockStart),"0px");assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));
  // Narrow settings open in Profile; first Back opens the section list,
  // selecting Appearance returns to a panel and Back follows the two-step path.
  await page.locator("#personal-settings-button").click();await densityModal.waitFor();await densityModal.locator("#profile-view:not([hidden])").waitFor();assert.equal(await densityModal.getAttribute("data-mobile-section"),"true");assert.equal(await appearanceNav.isVisible(),false);
  await settingsBack.click();await appearanceNav.waitFor({state:"visible"});assert.equal(await densityModal.getAttribute("data-mobile-section"),"false");await appearanceNav.click();await densityModal.locator("#appearance-view:not([hidden])").waitFor();assert.equal(await densityModal.getAttribute("data-mobile-section"),"true");
  await densityModal.locator("#density-reset").click();assert.equal(await densityModal.locator("#list-density").inputValue(),"comfortable");assert.equal(await page.locator("html").getAttribute("data-list-density"),null);
  await settingsBack.click();await appearanceNav.waitFor({state:"visible"});assert.equal(await densityModal.getAttribute("data-mobile-section"),"false");assert.equal(await densityModal.isVisible(),true);await settingsBack.click();await densityModal.waitFor({state:"hidden"});
  await page.setViewportSize({width:1500,height:980});assert.equal(await row.locator(".task-summary-cell").evaluate(el=>parseFloat(getComputedStyle(el).paddingBlockStart)),defaultSpacing.padding);await selectedNode.dispose();
  const original=await page.locator("#task-table").evaluate(el=>({width:el.getBoundingClientRect().width,rows:el.querySelectorAll("tbody tr").length}));
  assert.ok(original.rows>0);
  // Drag the board to the right of the list. Both panes must be usable and visible.
  const dragSource=await page.locator(tab("board")+' button[data-task-layout]').boundingBox(),dragTarget=await page.locator(canvas+" .task-dock-group").boundingBox();
  await page.mouse.move(dragSource.x+dragSource.width/2,dragSource.y+dragSource.height/2);
  await page.mouse.down();await page.mouse.move(dragTarget.x+dragTarget.width-12,dragTarget.y+100,{steps:10});
  await page.locator('[data-drag-indicator="container"]').waitFor();await page.mouse.up();
  await page.locator("#task-table").waitFor();await page.locator("#task-board").waitFor();await page.locator(canvas+'[data-split="true"]').waitFor();
  assert.equal(await page.locator(canvas+" .task-dock-group").count(),2);
  let split=page.locator(canvas+' [role="separator"]');assert.equal(await split.count(),1);
  // Keep the real pointer down. Inspect real view DOM, layout, and selection before up.
  await page.evaluate(()=>{window.__dockNodes={table:document.querySelector("#task-table"),board:document.querySelector("#task-board"),row:document.querySelector("#task-list tr"),split:document.querySelector("#task-dock-canvas [role=separator]")};});
  const widths=async()=>await page.evaluate(()=>({table:document.querySelector('[data-task-view-pane="table"]').getBoundingClientRect().width,board:document.querySelector('[data-task-view-pane="board"]').getBoundingClientRect().width}));
  const before=await widths(),box=await split.boundingBox(),x=box.x+box.width/2,y=box.y+box.height/2;
  await page.mouse.move(x,y);await page.mouse.down();
  try{
    await page.mouse.move(x+110,y,{steps:10});
    await page.waitForFunction(initial=>document.querySelector('[data-task-view-pane="table"]').getBoundingClientRect().width>initial+50,before.table);
    const live=await widths();assert.ok(live.board<before.board-50);
    assert.ok(await page.locator("#task-table").isVisible()&&await page.locator("#task-board").isVisible());
    assert.ok(await page.evaluate(()=>{const n=window.__dockNodes;return n.table===document.querySelector("#task-table")&&n.board===document.querySelector("#task-board")&&n.row===document.querySelector("#task-list tr")&&n.split===document.querySelector("#task-dock-canvas [role=separator]")&&document.documentElement.dataset.taskDockResizing==="x";}),"no remount or hide during pointerdown");
    if(process.env.PHARA_TASK_DOCK_SCREENSHOT)await page.screenshot({path:process.env.PHARA_TASK_DOCK_SCREENSHOT});
  }finally{await page.mouse.up();}
  assert.ok((await widths()).table>before.table+50);
  const committed=await widths(),cancelBox=await split.boundingBox(),cx=cancelBox.x+cancelBox.width/2,cy=cancelBox.y+cancelBox.height/2;
  await page.mouse.move(cx,cy);await page.mouse.down();
  try{
    await page.mouse.move(cx-70,cy,{steps:5});
    await page.waitForFunction(initial=>document.querySelector('[data-task-view-pane="table"]').getBoundingClientRect().width<initial-40,committed.table);
    await page.keyboard.press("Escape");
    assert.ok(Math.abs((await widths()).table-committed.table)<3,"cancel restores original track while retaining DOM");
  }finally{await page.mouse.up();}
  await split.focus();await page.keyboard.press("ArrowLeft");
  const saved=await widths();
  await page.reload();await page.locator(canvas+'[data-split="true"]').waitFor();await page.locator("#task-table").waitFor();await page.locator("#task-board").waitFor();
  assert.ok(Math.abs((await widths()).table-saved.table)<3,"persist resize and split arrangement");
  // Compact fallback displays one view, but preserves split, opens either view and restores desktop layout.
  await page.setViewportSize({width:470,height:820});await page.locator(canvas+'[data-collapsed="true"]').waitFor();
  await page.locator('[data-task-layout="table"]').click();await page.locator("#task-table").waitFor();
  assert.equal(await page.locator("#task-board").isVisible(),false);
  await page.locator('[data-task-layout="board"]').click();await page.locator("#task-board").waitFor();
  await page.setViewportSize({width:1500,height:980});await page.locator(canvas+'[data-split="true"]').waitFor();await page.locator("#task-table").waitFor();
  // Undock the board and reopen from plus menu. Nested docking across both axes.
  await page.locator(tab("board")+" .task-tab-undock").click();await page.locator(canvas+'[data-split="false"]').waitFor();
  await page.locator('[data-task-layout="table"]').click();
  await page.locator("#task-tab-add").click();await page.locator('.task-tab-option:has-text("Таймлайн") [data-task-dock-placement="bottom"]').click();
  await page.locator("#task-timeline").waitFor();await page.locator("#task-table").waitFor();
  assert.equal(await page.locator(canvas+' .task-dock-split[data-axis="y"]').count(),1);
  await page.locator(tab("timeline")+" .task-tab-close").click();
  await page.locator(canvas+'[data-split="false"]').waitFor();
  await page.locator("#task-tab-add").click();await page.locator('[data-task-tab-open="timeline"]').click();await page.locator("#task-timeline").waitFor();
  // Restore a split and sign into a different fixture account in the SAME profile;
  // localStorage must not leak the first account's arrangement.
  await page.locator('[data-task-layout="table"]').click();
  await page.locator("#task-tab-add").click();await page.locator('.task-tab-option:has-text("Доска") [data-task-dock-placement="left"]').click();
  await page.locator(canvas+'[data-split="true"]').waitFor();await page.locator("#task-board").waitFor();
  await context.addCookies([{url:origin,name:"phara_session",value:users[1].token,httpOnly:true,sameSite:"Strict"}]);
  await page.goto(origin+"/?space=2");await page.locator("#account:not([hidden])").waitFor();
  await page.locator("#account-email").filter({hasText:users[1].email}).waitFor({state:"attached"});
  await page.locator('button[data-view="tasks"]').click();await page.locator('[data-task-layout="table"]').click();
  await page.locator(canvas+'[data-split="false"]').waitFor();assert.equal(await page.locator(canvas+" .task-dock-group").count(),1);
  await context.addCookies([{url:origin,name:"phara_session",value:users[0].token,httpOnly:true,sameSite:"Strict"}]);
  await page.goto(origin+"/?space=2");await page.locator("#account:not([hidden])").waitFor();
  await page.locator("#account-email").filter({hasText:users[0].email}).waitFor({state:"attached"});
  await page.locator('button[data-view="tasks"]').click();await page.locator(canvas+'[data-split="true"]').waitFor();
  await page.locator("#task-board").waitFor();await context.close();
  console.log("PASS task docking drag + keyboard menu, simultaneous views, live resize before mouseup with stable DOM, persisted ratio, mobile collapse/restore, undock/close/reopen, user isolation");
}finally{await browser.close();}
