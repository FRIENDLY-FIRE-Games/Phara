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
  await page.goto(origin+"/?nativeTab=new");
  await page.locator("#spaces-directory:not([hidden])").waitFor();
  await page.locator('[data-directory-space]').first().waitFor();
  assert.equal(await page.locator("#space-select").inputValue(),"");
  assert.equal(await page.evaluate(()=>window.__shellTest.contexts.at(-1).spaceId),undefined,"new tab cannot silently select a recent space");
  const spaces=await(await page.request.get(origin+'/api/spaces')).json();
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
  await page.keyboard.press("Escape");
  await page.locator("#task-create-dialog").waitFor({state:"hidden"});
  await page.evaluate(()=>window.__shellTest.updates());
  await page.locator("#account-settings-view:not([hidden])").waitFor();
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
  await mobile.goto(origin+"/?nativeTab=new");
  await mobile.locator("#spaces-directory:not([hidden])").waitFor();
  await mobile.locator('[data-directory-space]').first().click();
  await mobile.waitForFunction(()=>window.__shellTest.messages.some(m=>m.action==='context'&&m.context.spaceId));
  await mobile.evaluate(()=>window.pharaShellAndroid.onmessage({data:JSON.stringify({action:"prepareLeave",id:"ci-request"})}));
  await mobile.waitForFunction(()=>window.__shellTest.messages.some(m=>m.action==='prepareLeaveResult'&&m.id==='ci-request'&&m.allowed===true));
  await mobile.evaluate(()=>window.pharaShellAndroid.onmessage({data:JSON.stringify({action:"checkUpdates"})}));
  await mobile.locator("#account-settings-view:not([hidden])").waitFor();
  await mobile.locator("#profile-toggle").click();
  await mobile.locator("#switch-account").click();
  await mobile.waitForFunction(()=>document.querySelector("#auth-message").textContent.includes("Не удалось сохранить все вкладки"));
  assert.ok((await mobile.request.get(origin+"/api/auth/session")).ok());
  await android.close();
  console.log("PASS native shell discovery, tab context, new-tab catalogue, safe leave and logout, identity guard and Android bridge");
} finally { await browser.close(); }
