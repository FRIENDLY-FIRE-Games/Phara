// Actual compiled workspace + messenger, entirely synthetic/no external URLs.
import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {join,resolve,extname} from "node:path";
import {chromium} from "playwright-core";
const dist=process.env.PHARA_ACCOUNT_MENU_DIST;
if(!dist)throw Error("Explicit synthetic compiled bundle required");
const origin="https://account-menu-fixture.test",tab="aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",scope="00000000-0000-4000-8000-000000000010";
const profile={id:7,email:"fixture@example.invalid",displayName:"Synthetic long display name",handle:"fixture-account",avatarRevision:0,version:1};
const services=[{id:"workspace",route:"/",enabled:true,availability:"available",capabilities:["workspace-v1"]},{id:"messenger",route:"/messenger/",enabled:true,availability:"available",capabilities:["platform-session-v1","webhook-v1"]}];
const browser=await chromium.launch({headless:true});
try {
 const context=await browser.newContext({viewport:{width:1250,height:850},serviceWorkers:"block"});let authorizationWrites=0,logoutWrites=0;
 await context.addInitScript(()=>{window.__external=[];window.pharaShell={reportContext(){},onPrepareLeave(){},onSessionInvalidated(){},onCheckUpdates(){},prepareSessionEnd:async()=>true,sessionEnded(){},openExternal:async url=>{window.__external.push(url);return true;}};});
 await context.route("**/*",async route=>{
  const request=route.request(),u=new URL(request.url()),path=u.pathname;if(u.origin!==origin)return route.abort();const reply=(json,status=200)=>route.fulfill({status,json});
  if(path==="/api/auth/session")return reply({email:profile.email,accountId:7,admin:false,tasksEnabled:true,profile});
  if(path==="/api/auth/profile")return reply(profile);
  if(path==="/api/platform/services")return reply({services});
  if(path==="/api/auth/navigation")return reply({visibleTabs:["overview","documents","tasks"],recentSpaces:[]});
  if(path==="/api/spaces"||path==="/api/auth/teams")return reply([]);
  if(path==="/api/auth/cli/connections")return reply([]);
  if(path==="/api/auth/cli/authorize"){authorizationWrites++;return reply({error:"synthetic-denied"},403);}
  if(path==="/api/auth/logout"){logoutWrites++;return reply({error:"synthetic-denied"},403);}
  if(path==="/api/auth/personal/current-session")return reply({accountId:7,asOf:"2027-01-01T00:00:00Z",expiresAt:"2027-01-02T00:00:00Z"});
  if(path==="/api/messenger/v1/session")return reply({accountId:7,serverScope:scope,platformAdmin:false,capabilities:["durable-chat-v1"]});
  if(path==="/api/messenger/v1/channels")return reply({channels:[]});
  if(path==="/api/messenger/v1/navigation/preferences")return reply({version:1,categories:[],directOrder:[]});
  if(path.startsWith("/api/"))return reply({error:"fixture-not-implemented"},404);
  const file=path==="/"?"index.html":path==="/messenger/"?"messenger/index.html":path.slice(1);
  if(!/^(?:messenger\/)?[\w.-]+$/.test(file))return route.abort();const types={".html":"text/html; charset=utf-8",".css":"text/css; charset=utf-8",".js":"text/javascript; charset=utf-8",".svg":"image/svg+xml",".json":"application/json"};
  try{return route.fulfill({body:await readFile(join(resolve(dist),file)),contentType:types[extname(file)]||"application/octet-stream"});}catch{return route.fulfill({status:404});}
 });
 const page=await context.newPage();page.setDefaultTimeout(10000);const errors=[];page.on("pageerror",e=>errors.push(e.message));
 async function menu(messenger=false){
  await page.locator("#profile-toggle").click();const menu=page.locator("#profile-menu");await menu.waitFor();
  assert.deepEqual(await menu.locator("button").evaluateAll(buttons=>buttons.map(b=>b.dataset.accountView??b.dataset.openView??b.id)),["profile","switch-account","logout"]);
  assert.equal(await menu.locator("#account-display-name").textContent(),profile.displayName);assert.equal(await menu.locator("#account-handle").textContent(),"@"+profile.handle);assert.equal(await menu.locator("#account-menu-avatar").textContent(),await page.locator("#account-avatar").textContent());
  const avatar=await menu.locator("#account-menu-avatar").boundingBox(),name=await menu.locator("#account-display-name").boundingBox();assert.ok(avatar&&name&&avatar.x+avatar.width<=name.x);
  await page.keyboard.press("Escape");await menu.waitFor({state:"hidden"});await page.waitForFunction(()=>document.activeElement?.id==="profile-toggle");
  await page.locator("#profile-toggle").click();await menu.locator(messenger?'[data-account-view="profile"]':'[data-open-view="profile"]').click();
  const modal=page.locator("#live-personal-settings");await modal.waitFor();await modal.locator("#profile-view:not([hidden])").waitFor();await modal.locator(".personal-settings-back").click();if(await modal.isVisible())await modal.locator(".personal-settings-back").click();await modal.waitFor({state:"hidden"});
 }
 async function section(id){await page.locator("#personal-settings-button").click();const modal=page.locator("#live-personal-settings"),control=modal.locator(`[data-section="${id}"]`);await modal.waitFor();if(!await control.isVisible())await modal.locator(".personal-settings-back").click();await control.click();return modal;}
 async function close(modal){await modal.locator(".personal-settings-back").click();if(await modal.isVisible())await modal.locator(".personal-settings-back").click();await modal.waitFor({state:"hidden"});}
 await page.goto(origin+`/?service=launcher&nativeInstance=${tab}`);await page.locator("#account:not([hidden])").waitFor();await menu();
 const original=page.url();let modal=await section("appearance");await modal.locator('input[name="theme"][value="light"]').check();await close(modal);assert.equal(page.url(),original);await page.waitForFunction(()=>document.documentElement.dataset.theme==="light");
 modal=await section("security");await modal.locator("#legacy-cli-entry").click();await page.locator("#account-settings-view:not([hidden])").waitFor();await page.locator("#cli-native-link").waitFor();assert.equal(await page.locator("#legacy-cli-entry").isVisible(),false);
 // The old native manual approval remains reachable; pasting a link alone
 // never authorizes or opens a callback. No real approval is submitted.
 const q=new URLSearchParams({cli:"1",redirect_uri:"http://127.0.0.1:12345/callback",challenge:"a".repeat(43),state:"b".repeat(43)});
 await page.locator("#cli-native-link input").fill(origin+"/?"+q);await page.locator("#cli-native-link button").click();await page.locator("#cli-approval:not([hidden]) #cli-approve").waitFor();assert.equal(authorizationWrites,0);assert.deepEqual(await page.evaluate(()=>window.__external),[]);await page.locator("#cli-decline").click();
 await page.goto(origin+`/messenger/?nativeInstance=${tab}`);await page.locator("#messenger-shell:not([hidden])").waitFor();await menu(true);await page.waitForFunction(()=>document.documentElement.dataset.theme==="light");
 const messenger=page.url();modal=await section("security");await modal.locator("#legacy-cli-entry").click();await page.waitForURL(u=>u.pathname==="/"&&u.searchParams.get("accountView")==="account-settings"&&u.searchParams.get("returnService")==="messenger"&&u.searchParams.get("nativeInstance")===tab);await page.locator("#account-settings-view:not([hidden])").waitFor();await page.locator("#return-messenger").click();await page.waitForURL(messenger);await page.locator("#messenger-shell:not([hidden])").waitFor();
 await page.setViewportSize({width:390,height:844});await menu(true);assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));
 assert.equal(logoutWrites,0);assert.equal(authorizationWrites,0);assert.deepEqual(errors,[]);await context.close();console.log("PASS actual synthetic workspace/messenger account menu, left avatar, keyboard/focus, shared settings, legacy CLI manual approval untouched and native same-tab return");
} finally {await browser.close();}
