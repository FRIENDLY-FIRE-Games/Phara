import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

const origin=process.env.PHARA_LOAD_URL;
if(origin!=="http://127.0.0.1:8081"||process.env.GITHUB_ACTIONS!=="true")throw Error("native-shell protocol acceptance requires isolated CI");
const fixture=JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE,"utf8"));
const users=fixture.users.filter(u=>u.role==="editor");
const editor=users.at(-1), other=users.find(u=>u.email!==editor.email);
assert.ok(editor&&other);
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
async function context(user){
  const ctx=await browser.newContext({viewport:{width:1280,height:850}});
  await ctx.addCookies([{name:"phara_session",value:user.token,url:origin,httpOnly:true,sameSite:"Strict"}]);
  return ctx;
}
// The native Check Updates command opens the current webview overlay, not a
// legacy account page. It must leave the selected workspace view mounted.
async function checkUpdatesOverlay(page,trigger,mobile=false){
  const before=await page.evaluate(()=>({view:document.querySelector("#account")?.dataset.activeView,space:document.querySelector("#space-select")?.value,url:location.href}));
  const mounted=await page.locator("#account").elementHandle(),taskArea=before.view==="tasks"?await page.locator("#task-area").elementHandle():undefined;
  await trigger();const overlay=page.locator("#live-personal-settings");await overlay.waitFor();await overlay.locator("#updates-view:not([hidden]) #client-updates:not([hidden])").waitFor();
  assert.equal(await page.locator("#account-settings-view").isVisible(),false);assert.equal(await overlay.locator('[data-section="updates"]').getAttribute("aria-current"),"page");
  assert.deepEqual(await page.evaluate(()=>({view:document.querySelector("#account")?.dataset.activeView,space:document.querySelector("#space-select")?.value,url:location.href})),before);
  assert.ok(await mounted.evaluate(node=>node.isConnected));if(taskArea)assert.ok(await taskArea.evaluate(node=>node.isConnected));assert.equal(await overlay.locator("#client-install-update").isVisible(),false,"shell-only fixture has no native updater bridge");
  await overlay.locator(".personal-settings-back").click();if(mobile)await overlay.locator(".personal-settings-back").click();await overlay.waitFor({state:"hidden"});
  assert.deepEqual(await page.evaluate(()=>({view:document.querySelector("#account")?.dataset.activeView,space:document.querySelector("#space-select")?.value,url:location.href})),before);assert.ok(await mounted.evaluate(node=>node.isConnected));if(taskArea){assert.ok(await taskArea.evaluate(node=>node.isConnected));await taskArea.dispose();}await mounted.dispose();
}
try {
  const ctx=await context(editor);
  await ctx.addInitScript(()=>{
    const test=window.__shellTest={contexts:[],prepareEnd:false,ended:0};
    window.pharaShell={
      reportContext(value){test.contexts.push(value)},
      onPrepareLeave(fn){test.leave=fn},
      prepareSessionEnd(){return Promise.resolve(test.prepareEnd)},
      sessionEnded(){test.ended++},
      onSessionInvalidated(fn){test.invalidated=fn},
      onCheckUpdates(fn){test.updates=fn},
    };
  });
  const page=await ctx.newPage();
  const info=await (await page.request.get(origin+"/api/client-info")).json();
  assert.equal(info.product,"phara");assert.equal(info.protocolVersion,1);
  assert.ok(info.serverName&&info.capabilities.includes("native-tabs-v1"));
  const session=await(await page.request.get(origin+"/api/auth/session")).json();
  assert.ok(Number.isSafeInteger(session.accountId));
  const registryResponse=page.waitForResponse(r=>r.url()===origin+"/api/platform/services"&&r.ok());
  await page.goto(origin+"/?nativeTab=new&service=launcher");
  await page.locator("#service-launcher:not([hidden])").waitFor();
  assert.equal(await page.locator("#app-rail").isVisible(),false);
  const registry=await registryResponse;assert.equal(registry.request().headers()["x-phara-account"],String(session.accountId));
  assert.equal((await registry.json()).services.find(s=>s.id==="messenger").availability,"disabled");
  assert.equal(await page.locator('[data-service="messenger"]').isDisabled(),true);
  assert.equal(await page.locator('[data-service="workspace"]').isEnabled(),true);
  await page.waitForFunction(()=>window.__shellTest.contexts.at(-1)?.service==="launcher");
  assert.equal(await page.evaluate(()=>window.__shellTest.contexts.at(-1).spaceId),undefined);
  await page.reload();await page.locator("#service-launcher:not([hidden])").waitFor();
  await page.locator('[data-service="workspace"]').click();
  await page.locator("#spaces-directory:not([hidden])").waitFor();
  await page.locator('[data-directory-space]').first().waitFor();
  assert.equal(await page.locator("#space-select").inputValue(),"");
  assert.equal(await page.evaluate(()=>window.__shellTest.contexts.at(-1).spaceId),undefined,"new tab cannot silently select a recent space");
  const spaces=await(await page.request.get(origin+'/api/spaces')).json();
  const legacy=await ctx.newPage();await legacy.goto(origin+"/?nativeTab=new");
  await legacy.locator("#spaces-directory:not([hidden])").waitFor();await legacy.close();
  const id=spaces.find(space=>space.role==='editor').id;
  const first=page.locator(`[data-directory-space="${id}"]`);
  await first.click();
  await page.waitForFunction(id=>window.__shellTest.contexts.at(-1)?.spaceId===id,id);
  assert.ok(await page.evaluate(()=>window.__shellTest.contexts.at(-1).title));
  assert.ok(await page.evaluate(()=>window.__shellTest.contexts.at(-1).emoji));
  assert.equal(new URL(page.url()).searchParams.get("space"),String(id));
  assert.equal(new URL(page.url()).searchParams.has("nativeTab"),false);
  assert.equal(await page.evaluate(()=>window.__shellTest.leave()),true);
  await page.locator('button[data-view="tasks"]').click();
  await page.locator("#task-create-open").click();
  assert.equal(await page.evaluate(()=>window.__shellTest.leave()),false,"open task creation cannot be silently closed");
  await page.evaluate(()=>window.__shellTest.updates());assert.equal(await page.locator("#task-create-dialog").evaluate(dialog=>dialog.open),true);assert.equal(await page.locator("#live-personal-settings").isVisible(),false,"native update menu must not replace an active task creation dialog");assert.equal(await page.evaluate(()=>window.__shellTest.leave()),false);
  await page.keyboard.press("Escape");
  await page.locator("#task-create-dialog").waitFor({state:"hidden"});
  await checkUpdatesOverlay(page,()=>page.evaluate(()=>window.__shellTest.updates()));
  assert.equal(await page.evaluate(()=>window.__shellTest.contexts.at(-1)?.spaceId),id);
  await page.locator("#profile-toggle").click();
  await page.locator("#switch-account").click();
  await page.waitForFunction(()=>document.querySelector("#auth-message").textContent.includes("Не удалось сохранить все вкладки"));
  assert.equal(await page.evaluate(()=>window.__shellTest.ended),0);
  assert.ok((await page.request.get(origin+"/api/auth/session")).ok());
  // Use the wrong account ID on an authenticated session. Even logout must not
  // mutate the real fixture session under a stale tab's identity.
  const wrong=String(session.accountId+10000000);
  assert.equal((await page.request.get(origin+"/api/spaces",{headers:{"X-Phara-Account":wrong}})).status(),401);
  assert.equal((await page.request.post(origin+"/api/auth/logout",{headers:{Origin:origin,"X-Phara-Account":wrong},data:{}})).status(),401);
  assert.ok((await page.request.get(origin+"/api/auth/session")).ok());
  // Simulate another same-server tab obtaining a different account cookie.
  await ctx.addCookies([{name:"phara_session",value:other.token,url:origin,httpOnly:true,sameSite:"Strict"}]);
  await page.evaluate(()=>window.__shellTest.invalidated());
  await page.waitForFunction(email=>document.querySelector('#profile-menu')?.textContent.includes(email),other.email);
  assert.equal(await page.evaluate(()=>window.__shellTest.contexts.at(-1)?.signedIn),true);
  await ctx.close();
  const android=await context(editor);
  await android.addInitScript(()=>{
    const test=window.__shellTest={messages:[]};
    window.pharaShellAndroid={postMessage(text){const req=JSON.parse(text);test.messages.push(req);if(req.action==='prepareSessionEnd')queueMicrotask(()=>this.onmessage({data:JSON.stringify({action:'prepareSessionEndResult',id:req.id,allowed:false})}));}};
  });
  const mobile=await android.newPage();
  await mobile.setViewportSize({width:390,height:844});
  await mobile.goto(origin+"/?nativeTab=new&service=launcher");
  await mobile.locator("#service-launcher:not([hidden])").waitFor();
  assert.equal(await mobile.locator("#app-rail").isVisible(),false);
  assert.equal(await mobile.locator('[data-service="messenger"]').isDisabled(),true);
  assert.equal(await mobile.evaluate(()=>document.documentElement.scrollWidth),390);
  await mobile.waitForFunction(()=>window.__shellTest.messages.some(m=>m.action==='context'&&m.context.service==='launcher'&&!m.context.spaceId));
  await mobile.locator('[data-service="workspace"]').click();
  await mobile.locator("#spaces-directory:not([hidden])").waitFor();
  await mobile.locator('[data-directory-space]').first().click();
  await mobile.waitForFunction(()=>window.__shellTest.messages.some(m=>m.action==='context'&&m.context.spaceId));
  await mobile.evaluate(()=>window.pharaShellAndroid.onmessage({data:JSON.stringify({action:"prepareLeave",id:"ci-request"})}));
  await mobile.waitForFunction(()=>window.__shellTest.messages.some(m=>m.action==='prepareLeaveResult'&&m.id==='ci-request'&&m.allowed===true));
  await checkUpdatesOverlay(mobile,()=>mobile.evaluate(()=>window.pharaShellAndroid.onmessage({data:JSON.stringify({action:"checkUpdates"})})),true);
  await mobile.locator("#profile-toggle").click();
  await mobile.locator("#switch-account").click();
  await mobile.waitForFunction(()=>document.querySelector("#auth-message").textContent.includes("Не удалось сохранить все вкладки"));
  assert.ok((await mobile.request.get(origin+"/api/auth/session")).ok());
  await android.close();
  // Ordinary browsers have the same launcher, but no native bridge or implicit
  // native recent-space behaviour. Its URL must yield to explicit deep links.
  const web=await context(editor);const publicPage=await web.newPage();
  await publicPage.goto(origin+"/?service=launcher");
  await publicPage.locator("#service-launcher:not([hidden])").waitFor();
  assert.equal(await publicPage.locator("#app-rail").isVisible(),false);
  await publicPage.locator('[data-service="workspace"]').click();
  await publicPage.locator('[data-directory-space]').first().waitFor();
  await publicPage.locator('#services-launcher-button').click();
  await publicPage.locator("#service-launcher:not([hidden])").waitFor();
  await publicPage.waitForURL(/service=launcher/);
  await publicPage.goto(origin+`/?space=${id}&service=launcher`);
  await publicPage.locator("#account:not([hidden])").waitFor();
  await publicPage.waitForFunction(value=>document.querySelector('#space-select').value===String(value)&&!document.querySelector('#active-space-name').hidden,id);
  assert.equal(await publicPage.locator("#service-launcher").isVisible(),false);
  await web.close();
  const loggedOut=await browser.newContext();const guest=await loggedOut.newPage();
  await guest.goto(origin+"/?service=launcher");await guest.locator('#login:not([hidden])').waitFor();
  assert.equal(await guest.locator('#service-launcher').isVisible(),false);
  await loggedOut.close();
  console.log("PASS native shell discovery, tab context, new-tab catalogue, safe leave and logout, identity guard and Android bridge");
} finally { await browser.close(); }
