// Visual smoke on the existing disposable hosted-CI workspace fixture.
import assert from "node:assert/strict";
import {readFile,mkdir} from "node:fs/promises";
import {resolve,join,relative,isAbsolute} from "node:path";
import {spawnSync} from "node:child_process";
import {createHash,randomBytes} from "node:crypto";
import {chromium} from "playwright-core";
const origin=process.env.PHARA_LOAD_URL,output=process.env.PHARA_UI_SCREENSHOTS;
if(process.env.GITHUB_ACTIONS!=="true"||process.env.PHARA_LOCAL_SYNTHETIC!=="1"||origin!=="http://127.0.0.1:8081"||!output||!process.env.RUNNER_TEMP)throw Error("explicit isolated hosted-CI fixture required");
const relativeOutput=relative(resolve(process.env.RUNNER_TEMP),resolve(output));
assert.ok(relativeOutput&&!relativeOutput.startsWith("..")&&!isAbsolute(relativeOutput),"screenshots must stay in the runner temporary directory");
const fixture=JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE,"utf8"));
const writer=fixture.users.find(u=>u.role==="editor"&&u.space===1);
assert.ok(writer&&fixture.documents>0&&fixture.tasks>0);
const token=randomBytes(32).toString("base64url"),digest=createHash("sha256").update(token).digest("hex");
function sql(statement){
 const result=spawnSync("docker",["run","--rm","-i","--network","host","-e","PGPASSWORD=fixture","postgres:17.12","psql","-XAtq","-h","127.0.0.1","-U","phara","-d","phara_load_fixture","--set=ON_ERROR_STOP=1"],{input:statement,encoding:"utf8",timeout:15000});
 assert.equal(result.status,0,"isolated fixture DB operation failed");return result.stdout.trim();
}
let browser,seeded=false;
const errors=[],checks=[];
async function mark(page,name,selector,screenshot=true){
 await page.locator(selector).first().waitFor({state:"visible"});await page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))));
 const width=await page.evaluate(()=>({w:innerWidth,s:document.documentElement.scrollWidth}));
 assert.ok(width.s<=width.w+2,`${name}: horizontal overflow ${width.s}/${width.w}`);
 checks.push(name);if(screenshot)await page.screenshot({path:join(output,name+".png"),animations:"disabled"});console.log("PASS UI screen",name);
}
async function accountMenu(page,view,selector){if(view==="profile"){await page.locator("#profile-toggle").click();await page.locator('#profile-menu [data-open-view="profile"]').click();}else{await page.locator("#personal-settings-button").click();const modal=page.locator("#live-personal-settings"),section=modal.locator(`[data-section="${view==="account-settings"?"security":"appearance"}"]`);if(!await section.isVisible())await modal.locator(".personal-settings-back").click();await section.click();}await page.locator(selector).waitFor();}
let lastTasksStatus;
async function openTasks(page){
 await page.goto(origin+"/?space=1");await page.locator("#account:not([hidden])").waitFor();await page.waitForFunction(()=>document.querySelector("#space-select")?.value==="1");
 const response=await page.request.get(origin+"/api/spaces/1/tasks");lastTasksStatus=response.status();
 assert.equal(lastTasksStatus,200,"synthetic editor tasks API");const taskPage=await response.json();
 assert.equal(taskPage.role,"editor");assert.ok(taskPage.code&&taskPage.workflow&&taskPage.tasks.length>0,"fixture editor must have a configured task workflow and cards");
 await page.locator('button[data-view="tasks"]').click();await page.locator('#task-area:not([hidden])').waitFor();
}
async function taskTab(page,id,selector){
 try{
  await page.locator("#task-area:not([data-task-tabs-unavailable]) [data-task-layout]:visible").first().waitFor();
  const tab=page.locator(`[data-task-layout="${id}"]:visible`),view=page.locator(selector);
  if(!await view.isVisible()){
   if(!await tab.count()){await page.locator("#task-tab-add").click();await page.locator(`[data-task-tab-open="${id}"]`).click();}
   else await tab.click();
  }
  await view.waitFor();await page.waitForFunction(id=>document.querySelector(`[data-task-layout="${id}"][aria-pressed="true"]`)!==null,id);
 }catch(error){
  const state=await page.evaluate(()=>{
   const area=document.getElementById("task-area"),dock=document.getElementById("task-dock-canvas");
   return {areaHidden:area?.hidden,layout:area?.dataset.layout,tabsUnavailable:area?.hasAttribute("data-task-tabs-unavailable"),dockSplit:dock?.dataset.split,dockCollapsed:dock?.dataset.collapsed,views:["task-table","task-board","task-timeline","task-links"].map(id=>({id,hidden:document.getElementById(id)?.hidden})),tabs:[...document.querySelectorAll("[data-task-layout]")].map(tab=>({id:tab.dataset.taskLayout,visible:tab.getClientRects().length>0,pressed:tab.getAttribute("aria-pressed"),disabled:tab.disabled})),rows:document.querySelectorAll("#task-list tr").length};
  }).catch(()=>({unavailable:true}));
  console.error("UI task view timeout",{requested:id,lastTasksStatus,state});throw error;
 }
}
try{
 assert.equal(sql("SELECT is_first_admin FROM phara_accounts WHERE id=1 AND email='owner-load@example.test'"),"f","expected synthetic owner, not an existing admin");
 sql("BEGIN; UPDATE phara_accounts SET is_first_admin=true WHERE id=1 AND email='owner-load@example.test'; INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES(decode('"+digest+"','hex'),1,now()+interval '20 minutes',true); COMMIT;");
 seeded=true;
 await mkdir(output,{recursive:true});browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
 const guest=await browser.newContext({viewport:{width:1280,height:850}}),login=await guest.newPage();login.on("pageerror",e=>errors.push(e.message));
 await login.goto(origin);await mark(login,"login-desktop","#login:not([hidden])");assert.equal(await login.locator(".auth-card .wordmark:visible").count(),1);assert.equal(await login.locator("#login button[type=submit]:visible").count(),1);await login.setViewportSize({width:390,height:844});await mark(login,"login-narrow","#login:not([hidden])");await guest.close();
 const ctx=await browser.newContext({viewport:{width:1440,height:900}});await ctx.addCookies([{url:origin,name:"phara_session",value:token,httpOnly:true,sameSite:"Strict"}]);let page=await ctx.newPage();const adminPage=page;page.on("pageerror",e=>errors.push(e.message));page.setDefaultTimeout(20000);
 await page.goto(origin+"/?space=1");await page.locator('button[data-view="overview"]').click();await mark(page,"overview-dark","#overview-view:not([hidden])");assert.equal(await page.locator(".overview-heading").evaluate(el=>getComputedStyle(el).backgroundImage),"none");
 await page.locator("#sidebar-collapse-toggle").click();await mark(page,"sidebar-compact","#app-rail");assert.equal(await page.locator("#sidebar-collapse-toggle").getAttribute("aria-expanded"),"false");await page.locator("#sidebar-collapse-toggle").click();
 await page.locator("#space-switcher-toggle").click();await mark(page,"spaces-popover","#space-switcher-menu:not([hidden])");await page.locator("#all-spaces").click();await mark(page,"spaces-directory","#spaces-directory:not([hidden])");await page.locator('[data-space-emoji="1"]').click();await page.locator("#space-emoji-picker-button").click();await mark(page,"emoji-picker",".phara-emoji-picker");await page.keyboard.press("Escape");if(await page.locator("#space-emoji-dialog").evaluate(d=>d.open))await page.locator("#space-emoji-cancel").click();await page.locator('[data-directory-space="1"]').click();await page.waitForFunction(()=>document.querySelector("#space-select")?.value==="1");
 const editorContext=await browser.newContext({viewport:{width:1440,height:900}});await editorContext.addCookies([{url:origin,name:"phara_session",value:writer.token,httpOnly:true,sameSite:"Strict"}]);page=await editorContext.newPage();const editorPage=page;page.on("pageerror",e=>errors.push(e.message));page.setDefaultTimeout(20000);
 await openTasks(page);
 await taskTab(page,"table","#task-table");await page.locator("#task-list tr").first().waitFor();await mark(page,"task-table-dark","#task-table");
 await taskTab(page,"board","#task-board");await page.locator(".task-board-card").first().waitFor();await mark(page,"task-board-dark","#task-board");await page.locator(".task-board-card > button").first().click();await mark(page,"task-card","#task-card:not([hidden])");await page.locator("#task-card-back").click();await page.locator("#task-card").waitFor({state:"hidden"});
 await taskTab(page,"timeline","#task-timeline");await page.locator(".timeline-row").first().waitFor();await mark(page,"task-timeline","#task-timeline");
 await taskTab(page,"links","#task-links");await mark(page,"task-links","#task-links");await page.locator("#space-links-add").click();await mark(page,"link-form","#space-link-dialog[open]");await page.locator("#space-link-cancel").click();
 await page.locator('button[data-view="documents"]').click();await mark(page,"documents-tree","#workspace-home");await page.goto(origin+"/?space=1&document=5");await page.waitForFunction(()=>Boolean(document.querySelector("#document-editor .tiptap")?.textContent?.trim()));await mark(page,"document-editor","#document-editor .tiptap");
 await page.locator("#task-notification-toggle").click();await mark(page,"notifications-popover","#task-notification-popover:not([hidden])");await page.locator("#task-notification-open-page").click();await mark(page,"notifications-page","#task-notifications-view:not([hidden])");
 page=adminPage;await accountMenu(page,"profile","#profile-view:not([hidden])");await mark(page,"profile","#profile-view");assert.equal(await page.locator("#profile-role:visible").count(),1);assert.equal(await page.locator("#profile-role").textContent(),"Администратор сервера");await page.locator("#live-personal-settings .personal-settings-back").click();if(await page.locator("#live-personal-settings").isVisible())await page.locator("#live-personal-settings .personal-settings-back").click();await accountMenu(page,"account-settings","#security-view:not([hidden])");await mark(page,"account-settings","#live-personal-settings");await page.locator("#live-personal-settings .personal-settings-back").click();if(await page.locator("#live-personal-settings").isVisible())await page.locator("#live-personal-settings .personal-settings-back").click();
 await accountMenu(page,"appearance","#appearance-view:not([hidden])");await mark(page,"appearance-dark","#appearance-view");await page.locator('input[name=theme][value=light]').check();await page.waitForFunction(()=>document.documentElement.dataset.theme==="light");await mark(page,"appearance-light","#appearance-view");
 await page.locator("#live-personal-settings .personal-settings-back").click();if(await page.locator("#live-personal-settings").isVisible())await page.locator("#live-personal-settings .personal-settings-back").click();await page.locator("#services-launcher-button").click();await page.locator('[data-service="system-console"]').click();await page.locator("#system-console-view:not([hidden])").waitFor();for(const [id,selector] of [["sessions","#session-settings"],["domains","#registration-domains"],["invite","#invite"],["teams","#create-team"],["service-accounts","#create-service-account"],["audit","#server-audit"]]){await page.locator(`[data-console-section="${id}"]`).click();await mark(page,"console-"+id,selector,id==="sessions");assert.equal(await page.locator("[data-console-panel]:not([hidden])").count(),1);}
 await page.locator(".console-back").click();await page.locator("#service-launcher:not([hidden])").waitFor();
 assert.equal(new URL(page.url()).searchParams.get("service"),"launcher");assert.equal(await page.locator("#system-console-view").isVisible(),false);assert.equal(await page.locator("#app-rail").isVisible(),false);
 await page.locator('[data-service="workspace"]').click();await page.locator("#spaces-directory:not([hidden])").waitFor();assert.equal(new URL(page.url()).searchParams.has("service"),false);
 // The synthetic admin owns space 1 but has no member grant (the seed
 // assigns teams only to accounts 2–51). Directory navigation must respect
 // this management-only authority instead of silently granting content.
 const spacesResponse=await page.request.get(origin+"/api/spaces");assert.equal(spacesResponse.status(),200);
 const managedSpace=(await spacesResponse.json()).find(space=>space.id===1);
 assert.equal(managedSpace?.role,"");assert.equal(managedSpace?.canManage,true);
 await page.locator('[data-directory-space="1"]').click();await page.waitForFunction(()=>document.querySelector("#space-select")?.value==="1");
 await page.locator("#settings-view:not([hidden]) #space-settings:not([hidden])").waitFor();
 assert.equal(await page.locator("#space-access").textContent(),"Доступ к документам отсутствует.");
 // Overview is the static workspace shell; explicitly choose it from the
 // sidebar, as at the beginning of this visual smoke.
 await page.locator('button[data-view="overview"]').click();
 await mark(page,"overview-light","#overview-view:not([hidden])");await page.locator('.module-card[data-open-view="settings"]').click();await mark(page,"space-settings","#space-settings:not([hidden])");await page.locator('button[data-view="search"]').click();await mark(page,"global-search","#search-view:not([hidden])");
 await page.locator('#services-launcher-button').click();await mark(page,"launcher","#service-launcher:not([hidden])");assert.equal(await page.locator("#app-rail").isVisible(),false);await page.locator('[data-service="workspace"]').click();
 await page.goto(origin+"/?space=1");await page.setViewportSize({width:390,height:844});await page.locator('button[data-view="overview"]').click();await mark(page,"overview-narrow","#overview-view:not([hidden])");
 page=editorPage;await page.setViewportSize({width:390,height:844});await openTasks(page);await taskTab(page,"table","#task-table");await page.locator("#task-list tr").first().waitFor();await mark(page,"task-table-narrow","#task-table");await taskTab(page,"board","#task-board");await page.locator(".task-board-card").first().waitFor();await mark(page,"task-board-narrow","#task-board");await taskTab(page,"timeline","#task-timeline");await page.locator(".timeline-row").first().waitFor();await mark(page,"timeline-narrow","#task-timeline");await taskTab(page,"links","#task-links");await mark(page,"links-narrow","#task-links");
 await page.goto(origin+"/?space=1&document=5");await page.waitForFunction(()=>Boolean(document.querySelector("#document-editor .tiptap")?.textContent?.trim()));await mark(page,"editor-narrow","#document-editor .tiptap");await editorContext.close();page=adminPage;await accountMenu(page,"profile","#profile-view:not([hidden])");await mark(page,"profile-narrow","#profile-view");await page.locator("#live-personal-settings .personal-settings-back").click();if(await page.locator("#live-personal-settings").isVisible())await page.locator("#live-personal-settings .personal-settings-back").click();await page.locator("#services-launcher-button").click();await page.locator('[data-service="system-console"]').click();await page.locator("#system-console-view:not([hidden])").waitFor();const sessions=page.locator('[data-console-section="sessions"]');if(!await sessions.isVisible())await page.locator(".console-nav-group").filter({has:sessions}).locator("summary").click();await sessions.click();await mark(page,"console-narrow","#console-sessions:not([hidden])");await ctx.close();
 // Real native shell HTML/CSS/JS with fixed synthetic bridge state, no Electron/OS control.
 const nativeOrigin="https://native-shell-fixture.test",native=await browser.newContext({viewport:{width:1280,height:780}});
 await native.addInitScript(()=>{const id="server",tab="space",state={activeServerId:id,theme:"dark",busy:false,servers:[{id,label:"Friendly Fire Games",origin:"https://example.invalid",ready:true,activeTabId:tab,tabs:[{id:tab,title:"Проект",emoji:"",unread:0},{id:"messenger",title:"Мессенджер",emoji:"",unread:5}],geometry:{groups:[{id:"primary",primary:true,activeTabId:tab,tabs:[tab,"messenger"]}],panes:[],splitters:[],primaryGroupId:"primary",collapsed:false}}]};window.pharaDesktop={getState:async()=>state,onState(){},onDragInput(){},setPanelOpen:async()=>{}};});
 await native.route("**/*",async route=>{const url=new URL(route.request().url());if(url.origin!==nativeOrigin)return route.abort();const map={"/":"shell.html","/shell.css":"shell.css","/shell.js":"shell.js"};if(!map[url.pathname])return route.abort();return route.fulfill({body:await readFile(resolve("clients/desktop",map[url.pathname])),contentType:url.pathname.endsWith(".js")?"text/javascript":url.pathname.endsWith(".css")?"text/css":"text/html"});});const n=await native.newPage();n.on("pageerror",e=>errors.push(e.message));await n.goto(nativeOrigin);await mark(n,"native-toolbar","#tab-strip .tab");assert.equal(await n.locator(".native-tab-unread:visible").textContent(),"5");await n.locator("#app-menu").click();await mark(n,"native-menu","#app-panel:not([hidden])");await n.locator("#server-menu").click();await mark(n,"native-server","#server-panel:not([hidden])");await n.setViewportSize({width:620,height:680});await mark(n,"native-narrow","#server-panel:not([hidden])");await native.close();
 assert.deepEqual(errors,[]);console.log("PASS UI visual smoke:",checks.join(", "));
}finally{try{await browser?.close();}finally{if(seeded)sql("BEGIN; DELETE FROM phara_web_sessions WHERE token_hash=decode('"+digest+"','hex') AND account_id=1; UPDATE phara_accounts SET is_first_admin=false WHERE id=1 AND email='owner-load@example.test'; COMMIT;");}}
