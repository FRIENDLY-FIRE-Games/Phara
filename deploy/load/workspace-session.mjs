import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";
const origin=process.env.PHARA_LOAD_URL;
if(origin!=="http://127.0.0.1:8081"||process.env.GITHUB_ACTIONS!=="true")throw Error("Session restore acceptance requires isolated CI");
const fixture=JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE,"utf8"));
const editor=fixture.users.find(user=>user.role==="editor"&&user.space===1),reader=fixture.users.find(user=>user.role==="reader"&&user.space===1);
assert.ok(editor&&reader);
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
async function context(user){const ctx=await browser.newContext();await ctx.addCookies([{name:"phara_session",value:user.token,url:origin,httpOnly:true,sameSite:"Strict"}]);return ctx;}
async function open(page,url=origin+"/?space=1"){await page.goto(url);await page.locator("#account:not([hidden])").waitFor();await page.waitForFunction(()=>document.querySelector("#space-select").value!=="");}
async function saved(page,layout){await page.waitForFunction(layout=>Object.keys(localStorage).some(k=>k.includes("workspace:v1")&&localStorage.getItem(k)?.includes(`"layout":"${layout}"`)),layout);}
try{
 const ctx=await context(editor),page=await ctx.newPage();page.setDefaultTimeout(20000);
 await open(page);await page.locator('button[data-view="tasks"]').click();await page.locator('[data-task-layout="board"]').click();await page.locator("#task-board").waitFor();await saved(page,"board");
 await page.evaluate(()=>navigator.serviceWorker.ready);
 let permit;const pending=new Promise(resolve=>permit=resolve), seen=[];
 page.on("request",r=>{if(r.url().includes("/api/"))seen.push(r.url());});
 await page.route(origin+"/api/auth/session",async route=>{await pending;await route.continue();});
 await page.reload({waitUntil:"domcontentloaded"});await page.locator("#boot-shell").waitFor();
 assert.equal(await page.locator("#account").isVisible(),false);assert.equal(await page.locator("#login").isVisible(),false);assert.equal(await page.locator("#boot-title").innerText(),"Задачи");
 assert.ok(seen.every(url=>url.endsWith("/api/auth/session")),JSON.stringify(seen));permit();await page.locator("#task-board").waitFor();await page.unroute(origin+"/api/auth/session");
 await page.waitForFunction(()=>!!navigator.serviceWorker.controller);
 const publicEntries=await page.evaluate(async()=>{const result=[];for(const name of await caches.keys())for(const req of await(await caches.open(name)).keys())result.push(new URL(req.url).pathname);return result;});
 assert.deepEqual([...new Set(publicEntries)].sort(),["/","/app.css","/app.js","/phara-icon.svg"].sort());
 const metadata=await page.evaluate(()=>Object.fromEntries(Object.keys(localStorage).filter(k=>k.startsWith("phara:workspace:v1:")).map(k=>[k,localStorage.getItem(k)])));
 assert.ok(!JSON.stringify(metadata).includes(editor.email)&&!JSON.stringify(metadata).includes(editor.token));
 await ctx.setOffline(true);await page.reload({waitUntil:"domcontentloaded"});await page.locator("#boot-retry").waitFor();assert.equal(await page.locator("#account").isVisible(),false);assert.equal(await page.locator("#login").isVisible(),false);
 await ctx.setOffline(false);await page.locator("#task-board").waitFor();
 const timelineRoute=url=>url.pathname==="/api/spaces/1/tasks/timeline";
 await page.route(timelineRoute,r=>r.fulfill({status:403,contentType:"application/json",body:'{"error":"library-access"}'}));
 const forbidden=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/spaces/1/tasks/timeline"&&r.status()===403);
 await page.locator('[data-task-layout="timeline"]').click();await forbidden;await page.locator("#task-timeline").waitFor();assert.ok(await page.locator("#account").isVisible());await page.unroute(timelineRoute);
 await ctx.addCookies([{name:"phara_session",value:reader.token,url:origin,httpOnly:true,sameSite:"Strict"}]);await page.evaluate(()=>window.dispatchEvent(new Event("focus")));
 await page.waitForFunction(email=>document.querySelector("#account-email").textContent===email&&!document.querySelector("#account").hidden,reader.email);
 assert.notEqual(await page.locator("#task-area").getAttribute("data-layout"),"board");
 await page.route(origin+"/api/auth/session",r=>r.fulfill({status:401,contentType:"application/json",body:'{"error":"auth"}'}));await page.evaluate(()=>window.dispatchEvent(new Event("focus")));await page.locator("#login").waitFor();assert.equal(await page.locator("#account").isVisible(),false);assert.equal(await page.locator("#account-email").textContent(),"");await ctx.close();
 const native=await context(editor);await native.addInitScript(()=>{window.pharaShell={reportContext(){},onPrepareLeave(){},onSessionInvalidated(){},onCheckUpdates(){},prepareSessionEnd:async()=>true,sessionEnded(){}};});
 const first=await native.newPage(),second=await native.newPage(),one="11111111-1111-4111-8111-111111111111",two="22222222-2222-4222-8222-222222222222";
 await open(first,origin+`/?space=1&nativeInstance=${one}`);await first.locator('button[data-view="tasks"]').click();await first.locator('[data-task-layout="board"]').click();await first.locator("#task-board").waitFor();await saved(first,"board");
 await open(second,origin+`/?space=1&nativeInstance=${two}`);await second.locator('button[data-view="documents"]').click();await second.locator("#spaces").waitFor();await second.waitForFunction(id=>Object.keys(localStorage).some(k=>k.includes(id)&&localStorage.getItem(k)?.includes('"view":"documents"')),two);
 await first.reload();await first.locator("#task-board").waitFor();await second.reload();await second.locator("#spaces").waitFor();await native.close();
 console.log("PASS workspace boot neutral shell, restore, public-only cache, offline, resource 403, account change, session revocation and native tab isolation");
} finally { await browser.close(); }
