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
 const context=await browser.newContext({viewport:{width:1250,height:850},serviceWorkers:"block"});let authorizationWrites=0,logoutWrites=0,browserCallbacks=0,authMode="valid",releaseHold;const token="A".repeat(43),state="B".repeat(43),redirectURI="http://127.0.0.1:12345/callback",callbackURL=redirectURI+"?code="+token+"&state="+state;
 await context.addInitScript(()=>{window.__external=[];window.pharaShell={reportContext(){},onPrepareLeave(){},onSessionInvalidated(){},onCheckUpdates(){},prepareSessionEnd:async()=>true,sessionEnded(){},openExternal:async url=>{window.__external.push(url);return true;}};});
 const fixtureRoute=async route=>{
  const request=route.request(),u=new URL(request.url()),path=u.pathname;
  if(u.origin!==origin){if(u.href===callbackURL){browserCallbacks++;return route.fulfill({status:200,contentType:"text/html",body:"<!doctype html><title>Synthetic callback</title>"});}return route.abort();}const reply=(json,status=200)=>route.fulfill({status,json});
  if(path==="/api/auth/session")return reply({email:profile.email,accountId:7,admin:false,tasksEnabled:true,profile});
  if(path==="/api/auth/profile")return reply(profile);
  if(path==="/api/platform/services")return reply({services});
  if(path==="/api/auth/navigation")return reply({visibleTabs:["overview","documents","tasks"],recentSpaces:[]});
  if(path==="/api/spaces"||path==="/api/auth/teams")return reply([]);
  if(path==="/api/auth/cli/connections")return reply([]);
  if(path==="/api/auth/cli/authorize"){
    assert.equal(request.headers()["x-phara-account"],"7");assert.equal(request.method(),"POST");assert.deepEqual(request.postDataJSON(),{redirectURI,challenge:token,state});authorizationWrites++;
    if(authMode==="hold"){await new Promise(resolve=>releaseHold=resolve);try{return await reply({redirect:callbackURL});}catch{return;}}
    return reply({redirect:authMode==="wrong"?redirectURI+"?code="+token+"&state="+token:callbackURL});
  }
  if(path==="/api/auth/logout"){logoutWrites++;return reply({error:"synthetic-denied"},403);}
  if(path==="/api/auth/personal/current-session")return reply({accountId:7,asOf:"2027-01-01T00:00:00Z",expiresAt:"2027-01-02T00:00:00Z"});
  if(path==="/api/messenger/v1/session")return reply({accountId:7,serverScope:scope,platformAdmin:false,capabilities:["durable-chat-v1"]});
  if(path==="/api/messenger/v1/channels")return reply({channels:[]});
  if(path==="/api/messenger/v1/navigation/preferences")return reply({version:1,categories:[],directOrder:[]});
  if(path.startsWith("/api/"))return reply({error:"fixture-not-implemented"},404);
  const file=path==="/"?"index.html":path==="/messenger/"?"messenger/index.html":path.slice(1);
  if(!/^(?:messenger\/)?[\w.-]+$/.test(file))return route.abort();const types={".html":"text/html; charset=utf-8",".css":"text/css; charset=utf-8",".js":"text/javascript; charset=utf-8",".svg":"image/svg+xml",".json":"application/json"};
  try{return route.fulfill({body:await readFile(join(resolve(dist),file)),contentType:types[extname(file)]||"application/octet-stream"});}catch{return route.fulfill({status:404});}
 };await context.route("**/*",fixtureRoute);
 const page=await context.newPage();page.setDefaultTimeout(10000);const errors=[];page.on("pageerror",e=>errors.push(e.message));
 async function menu(messenger=false){
  await page.locator("#profile-toggle").click();const menu=page.locator("#profile-menu");await menu.waitFor();
  assert.deepEqual(await menu.locator("button").evaluateAll(buttons=>buttons.map(b=>b.dataset.accountView??b.dataset.openView??b.id)),["profile","switch-account","logout"]);
  assert.equal(await menu.locator("#account-display-name").textContent(),profile.displayName);assert.equal(await menu.locator("#account-handle").textContent(),"@"+profile.handle);assert.equal(await menu.locator("#account-menu-avatar").textContent(),await page.locator("#account-avatar").textContent());
  const avatar=await menu.locator("#account-menu-avatar").boundingBox(),name=await menu.locator("#account-display-name").boundingBox();assert.ok(avatar&&name&&avatar.x+avatar.width<=name.x);
  assert.equal(await menu.evaluate(el=>el.matches(":modal")),true);const before=page.url(),gear=await page.locator("#personal-settings-button").boundingBox(),popup=await menu.boundingBox();assert.ok(gear&&popup&&popup.x>=0&&popup.y>=0&&popup.x+popup.width<=await page.evaluate(()=>innerWidth)+1);await page.mouse.click(gear.x+gear.width/2,gear.y+gear.height/2);await menu.waitFor({state:"hidden"});assert.equal(await page.locator("#live-personal-settings").isVisible(),false);assert.equal(page.url(),before);await page.waitForFunction(()=>document.activeElement?.id==="profile-toggle");await page.locator("#profile-toggle").click();await menu.waitFor();await page.keyboard.press("Escape");await menu.waitFor({state:"hidden"});await page.waitForFunction(()=>document.activeElement?.id==="profile-toggle");
  await page.locator("#profile-toggle").click();await menu.locator(messenger?'[data-account-view="profile"]':'[data-open-view="profile"]').click();
  const modal=page.locator("#live-personal-settings");await modal.waitFor();await modal.locator("#profile-view:not([hidden])").waitFor();await modal.locator(".personal-settings-back").click();if(await modal.isVisible())await modal.locator(".personal-settings-back").click();await modal.waitFor({state:"hidden"});
 }
 async function section(id){await page.locator("#personal-settings-button").click();const modal=page.locator("#live-personal-settings"),control=modal.locator(`[data-section="${id}"]`);await modal.waitFor();if(!await control.isVisible())await modal.locator(".personal-settings-back").click();await control.click();return modal;}
 async function close(modal){await modal.locator(".personal-settings-back").click();if(await modal.isVisible())await modal.locator(".personal-settings-back").click();await modal.waitFor({state:"hidden"});}
 await page.goto(origin+`/?service=launcher&nativeInstance=${tab}`);await page.locator("#account:not([hidden])").waitFor();await menu();
 const original=page.url();let modal=await section("appearance");await modal.locator('input[name="theme"][value="light"]').check();await close(modal);assert.equal(page.url(),original);await page.waitForFunction(()=>document.documentElement.dataset.theme==="light");
 modal=await section("security");await modal.locator("#cli-native-link").waitFor();assert.equal(page.url(),original);
 // Both apps own the same in-place Security controls; paste never writes.
 const q=new URLSearchParams({cli:"1",redirect_uri:redirectURI,challenge:token,state});
 async function paste(current){await current.locator("#cli-native-link input").fill(origin+"/?"+q);await current.locator("#cli-native-link button").click();await current.locator("#cli-approval:not([hidden]) #cli-approve").waitFor();}
 await paste(modal);assert.equal(authorizationWrites,0);assert.deepEqual(await page.evaluate(()=>window.__external),[]);
 await modal.locator("#cli-approve").click();await modal.locator("#cli-native-callback:not([hidden])").waitFor();assert.equal(authorizationWrites,1);assert.deepEqual(await page.evaluate(()=>window.__external),[]);
 await modal.locator("#cli-native-callback").click();await modal.locator("#cli-approval").waitFor({state:"hidden"});assert.deepEqual(await page.evaluate(()=>window.__external),[callbackURL]);assert.equal(page.url(),original);
 authMode="wrong";await paste(modal);await modal.locator("#cli-approve").click();await modal.locator("#cli-approval-status").filter({hasText:"Не удалось подтвердить"}).waitFor();assert.equal(await modal.locator("#cli-native-callback").isVisible(),false);assert.equal(authorizationWrites,2);await modal.locator("#cli-decline").click();
 authMode="hold";await paste(modal);await modal.locator("#cli-approve").click();await page.waitForFunction(()=>document.querySelector("#cli-approve").disabled);for(let i=0;i<200&&!releaseHold;i++)await new Promise(resolve=>setTimeout(resolve,10));assert.ok(releaseHold,"synthetic held approval request reached transport");await close(modal);releaseHold();authMode="valid";modal=await section("security");assert.equal(await modal.locator("#cli-native-callback").isVisible(),false);assert.deepEqual(await page.evaluate(()=>window.__external),[callbackURL]);await modal.locator("#cli-decline").click();await close(modal);assert.equal(authorizationWrites,3);
 await page.goto(origin+`/messenger/?nativeInstance=${tab}`);await page.locator("#messenger-shell:not([hidden])").waitFor();await menu(true);await page.waitForFunction(()=>document.documentElement.dataset.theme==="light");
 const messenger=page.url();modal=await section("security");await paste(modal);assert.equal(authorizationWrites,3);await modal.locator("#cli-approve").click();await modal.locator("#cli-native-callback:not([hidden])").waitFor();assert.equal(authorizationWrites,4);assert.deepEqual(await page.evaluate(()=>window.__external),[]);await modal.locator("#cli-native-callback").click();await modal.locator("#cli-approval").waitFor({state:"hidden"});assert.deepEqual(await page.evaluate(()=>window.__external),[callbackURL]);assert.equal(page.url(),messenger);await close(modal);
 // Compatibility shell for the old direct deep link opens the shared panel
 // automatically and retains the exact existing native same-tab return.
 await page.goto(origin+`/?accountView=account-settings&returnService=messenger&nativeInstance=${tab}`);modal=page.locator("#live-personal-settings");await modal.locator("#security-view:not([hidden])").waitFor();await close(modal);await page.locator("#return-messenger").click();await page.waitForURL(messenger);await page.locator("#messenger-shell:not([hidden])").waitFor();
 await page.setViewportSize({width:390,height:844});await menu(true);assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));
 // Actual browser CLI direct link auto-opens only the approved UI, never the
 // authorization itself. The synthetic callback is intercepted, no host port.
 const browserContext=await browser.newContext({viewport:{width:1250,height:850},serviceWorkers:"block"});await browserContext.route("**/*",fixtureRoute);const web=await browserContext.newPage();web.setDefaultTimeout(10000);web.on("pageerror",e=>errors.push(e.message));
 await web.goto(origin+"/?cli=1");const webModal=web.locator("#live-personal-settings");await webModal.locator("#cli-approval:not([hidden])").waitFor();assert.equal(await webModal.locator("#cli-approve").isVisible(),false);assert.equal(authorizationWrites,4);await webModal.locator("#cli-decline").click();assert.equal(new URL(web.url()).searchParams.has("cli"),false);
 await web.goto(origin+"/?"+q);await webModal.locator("#cli-approve").waitFor();assert.equal(authorizationWrites,4);assert.equal(browserCallbacks,0);await webModal.locator("#cli-approve").click();await web.waitForURL(callbackURL);assert.equal(authorizationWrites,5);assert.equal(browserCallbacks,1);await browserContext.close();
 assert.equal(logoutWrites,0);assert.deepEqual(errors,[]);await context.close();console.log("PASS actual synthetic workspace/messenger shared CLI explicit native/browser approval, mismatch/abort, guarded legacy return, menu/avatar/appearance/mobile; no real callback or account");
} finally {await browser.close();}
