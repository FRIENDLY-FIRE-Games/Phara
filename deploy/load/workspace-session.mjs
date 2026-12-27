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
async function triggerWarm(page,started){
 // Focus and visibility can coalesce a session check. Bound the deliberate
 // focus trigger and stop as soon as the real authority request is observed.
 let seen=false;started.then(()=>{seen=true;});for(let i=0;i<30&&!seen;i++){await page.evaluate(()=>window.dispatchEvent(new Event("focus")));await Promise.race([started,new Promise(r=>setTimeout(r,150))]);}assert.equal(seen,true,"warm authority request observed");
}
try{
 const ctx=await context(editor),page=await ctx.newPage();page.setDefaultTimeout(20000);
 await open(page);await page.locator('button[data-view="tasks"]').click();await page.locator('[data-task-layout="board"]').click();await page.locator("#task-board").waitFor();await saved(page,"board");
 // Deliberately delay a real same-space authority GET. The mounted task board
 // remains usable and no cold skeleton/reset is shown while the refresh waits.
 const detailURL=origin+"/api/spaces/1";let releaseWarm,enterWarm;const heldWarm=new Promise(r=>releaseWarm=r),warmStarted=new Promise(r=>enterWarm=r);
 await page.route(detailURL,async route=>{enterWarm();await heldWarm;await route.continue().catch(()=>{});});
 await page.evaluate(()=>{window.__warmBoard=document.querySelector("#task-board");});await triggerWarm(page,warmStarted);
 assert.equal(await page.locator("#account").isVisible(),true);assert.equal(await page.locator("#task-board").isVisible(),true);assert.equal(await page.locator("#boot-shell").isVisible(),false);assert.equal(await page.evaluate(()=>window.__warmBoard===document.querySelector("#task-board")),true);
 const warmed=page.waitForResponse(r=>r.url()===detailURL&&r.status()===200),freshTasks=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/spaces/1/tasks"&&r.status()===200);releaseWarm();await warmed;await freshTasks;await page.unroute(detailURL);await page.locator("#task-board").waitFor();await saved(page,"board");
 console.log("PASS warm workspace keeps mounted board during actual delayed authority request");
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
 // The old authority response can be in flight when another tab changes
 // the cookie. Capture the real old response before swapping, then deliver
 // it after a single new focus event; that event must not be discarded.
 const sessionURL=origin+"/api/auth/session";
 let holdOld,oldCaptured,firstOld=true;const oldHoldSession=new Promise(r=>holdOld=r),oldSessionCaptured=new Promise(r=>oldCaptured=r);
 await page.route(sessionURL,async route=>{
  if(!firstOld){await route.continue().catch(()=>{});return;}
  firstOld=false;const response=await route.fetch();assert.equal(response.status(),200);assert.equal((await response.json()).email,editor.email);
  oldCaptured();await oldHoldSession;await route.fulfill({response}).catch(()=>{});
 });
 await triggerWarm(page,oldSessionCaptured);
 await ctx.addCookies([{name:"phara_session",value:reader.token,url:origin,httpOnly:true,sameSite:"Strict"}]);await page.evaluate(()=>window.dispatchEvent(new Event("focus")));holdOld();
 await page.waitForFunction(email=>document.querySelector("#account-email").textContent===email&&!document.querySelector("#account").hidden,reader.email);await page.unroute(sessionURL);
 assert.notEqual(await page.locator("#task-area").getAttribute("data-layout"),"board");
 await page.route(sessionURL,r=>r.fulfill({status:401,contentType:"application/json",body:'{"error":"auth"}'}));
 const confirmedRevoked=page.waitForResponse(r=>r.url()===sessionURL&&r.status()===401);await triggerWarm(page,confirmedRevoked);
 await page.locator("#login").waitFor();assert.equal(await page.locator("#account").isVisible(),false);assert.equal(await page.locator("#account-email").textContent(),"");await ctx.close();
 console.log("PASS queued focus processes changed cookie after held old authority; real session denial clears scope");

 // Independently force an authenticated request with the previous account
 // binding after the cookie changed. The real server rejects the mismatch.
 // Hold the new unbound session proof: the previous private DOM must already
 // be gone, and only the verified different actor may re-enter.
 const boundCtx=await context(editor),boundPage=await boundCtx.newPage();await open(boundPage);await boundPage.locator('button[data-view="tasks"]').click();await boundPage.locator("#task-refresh").waitFor();
 let releaseBefore,oldProof,releaseAfter,newProof,sessionAttempts=0,oldAccount;
 const beforeHeld=new Promise(r=>releaseBefore=r),beforeSeen=new Promise(r=>oldProof=r),afterHeld=new Promise(r=>releaseAfter=r),afterSeen=new Promise(r=>newProof=r);
 await boundPage.route(sessionURL,async route=>{
  const attempt=++sessionAttempts;if(attempt>2){await route.continue().catch(()=>{});return;}
  const response=await route.fetch();assert.equal(response.status(),200);const actor=await response.json();
  if(attempt===1){assert.equal(actor.email,editor.email);oldAccount=actor.accountId;oldProof();await beforeHeld;}
  else{assert.equal(actor.email,reader.email);assert.notEqual(actor.accountId,oldAccount);newProof();await afterHeld;}
  await route.fulfill({response}).catch(()=>{});
 });
 await triggerWarm(boundPage,beforeSeen);
 await boundCtx.addCookies([{name:"phara_session",value:reader.token,url:origin,httpOnly:true,sameSite:"Strict"}]);
 const boundDenied=boundPage.waitForResponse(r=>new URL(r.url()).pathname==="/api/spaces/1/tasks"&&r.status()===401&&r.request().headers()["x-phara-account"]===String(oldAccount));
 await boundPage.locator("#task-refresh").click();await boundDenied;await afterSeen;
 await boundPage.locator("#login").waitFor();assert.equal(await boundPage.locator("#account").isVisible(),false);assert.equal(await boundPage.locator("#account-email").textContent(),"");
 releaseBefore();releaseAfter();
 await boundPage.waitForFunction(email=>document.querySelector("#account-email").textContent===email&&!document.querySelector("#account").hidden,reader.email);
 await boundCtx.close();console.log("PASS real previous-account binding denial scrubs old DOM before new session proof");
 // Real fixture document view: same-account refresh must keep the actual
 // editor node. Explicit space denial must clear it before secondary reads.
 const warmDoc=await context(editor),doc=await warmDoc.newPage();await open(doc,origin+"/?space=1&document=5");
 await doc.locator("#document-editor .tiptap").waitFor();await doc.locator("#library-documents [data-tree-open]").first().waitFor();await doc.evaluate(()=>{window.__warmEditor=document.querySelector("#document-editor .tiptap");});
 let releaseDoc,enterDoc;const waitDoc=new Promise(r=>releaseDoc=r),startedDoc=new Promise(r=>enterDoc=r);
 await doc.route(detailURL,async route=>{enterDoc();await waitDoc;await route.continue().catch(()=>{});});await triggerWarm(doc,startedDoc);
 assert.equal(await doc.evaluate(()=>window.__warmEditor===document.querySelector("#document-editor .tiptap")),true);
 const realDoc=doc.waitForResponse(r=>r.url()===detailURL&&r.status()===200),freshTree=doc.waitForResponse(r=>new URL(r.url()).pathname==="/api/spaces/1/library/tree"&&r.status()===200);releaseDoc();await realDoc;await freshTree;await doc.unroute(detailURL);
 await doc.waitForFunction(()=>window.__warmEditor===document.querySelector("#document-editor .tiptap"));
 await doc.route(detailURL,r=>r.fulfill({status:403,contentType:"application/json",body:'{"error":"space"}'}));
 const denied=doc.waitForResponse(r=>r.url()===detailURL&&r.status()===403);await triggerWarm(doc,denied);await doc.locator("#spaces-directory:not([hidden])").waitFor();assert.equal(await doc.locator("#account").isVisible(),true);assert.equal(await doc.locator("#document-editor .tiptap").count(),0);assert.equal(await doc.locator("#space-select").inputValue(),"");await warmDoc.close();
 // Session revoked while an old authorized-space response is still pending.
 const pendingCtx=await context(editor),pendingPage=await pendingCtx.newPage();await open(pendingPage);await pendingPage.locator('button[data-view="tasks"]').click();await pendingPage.locator('[data-task-layout="table"]').click();await pendingPage.locator("#task-table").waitFor();await saved(pendingPage,"table");
 let releaseOld,enterOld,finishOld;const oldHold=new Promise(r=>releaseOld=r),oldStarted=new Promise(r=>enterOld=r),oldDone=new Promise(r=>finishOld=r);await pendingPage.route(detailURL,async r=>{enterOld();await oldHold;await r.continue().catch(()=>{});finishOld();});
 await triggerWarm(pendingPage,oldStarted);await pendingPage.route(origin+"/api/auth/session",r=>r.fulfill({status:401,contentType:"application/json",body:'{"error":"auth"}'}));const sessionDenied=pendingPage.waitForResponse(r=>r.url()===origin+"/api/auth/session"&&r.status()===401);await triggerWarm(pendingPage,sessionDenied);
 await pendingPage.locator("#login").waitFor();assert.equal(await pendingPage.locator("#account").isVisible(),false);releaseOld();await oldDone;await pendingPage.waitForFunction(()=>document.querySelector("#account").hidden&&document.querySelector("#account-email").textContent==="");await pendingCtx.close();
 console.log("PASS warm document editor identity, space denial and session revoke during pending refresh");
 const native=await context(editor);await native.addInitScript(()=>{window.pharaShell={reportContext(){},onPrepareLeave(){},onSessionInvalidated(){},onCheckUpdates(){},prepareSessionEnd:async()=>true,sessionEnded(){}};});
 const first=await native.newPage(),second=await native.newPage(),one="11111111-1111-4111-8111-111111111111",two="22222222-2222-4222-8222-222222222222";
 await open(first,origin+`/?space=1&nativeInstance=${one}`);await first.locator('button[data-view="tasks"]').click();await first.locator('[data-task-layout="board"]').click();await first.locator("#task-board").waitFor();await saved(first,"board");
 await open(second,origin+`/?space=1&nativeInstance=${two}`);await second.locator('button[data-view="documents"]').click();await second.locator("#spaces").waitFor();await second.waitForFunction(id=>Object.keys(localStorage).some(k=>k.includes(id)&&localStorage.getItem(k)?.includes('"view":"documents"')),two);
 await first.reload();await first.locator("#task-board").waitFor();await second.reload();await second.locator("#spaces").waitFor();await native.close();
 console.log("PASS workspace boot neutral shell, restore, public-only cache, offline, resource 403, account change, session revocation and native tab isolation");
} finally { await browser.close(); }
