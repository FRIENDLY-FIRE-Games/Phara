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
async function boundedStart(promise){let timer;try{await Promise.race([promise,new Promise((_,reject)=>timer=setTimeout(()=>reject(Error("warm task held request did not start")),20000))]);}finally{clearTimeout(timer);}}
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
 const warmed=page.waitForResponse(r=>r.url()===detailURL&&r.status()===200),freshTasks=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/spaces/1/tasks"&&[200,304].includes(r.status()));releaseWarm();await warmed;await freshTasks;await page.unroute(detailURL);await page.locator("#task-board").waitFor();await saved(page,"board");
 console.log("PASS warm workspace keeps mounted board during actual delayed authority request");
 // Two actual bound task list refreshes with stable query. The second may
 // reuse detached memory only after the actual authorized server validator.
 await page.waitForFunction(()=>!document.querySelector("#task-refresh").disabled);
 const taskPageResponse=r=>new URL(r.url()).pathname==="/api/spaces/1/tasks"&&r.request().headers()["x-phara-task-page-cache"]==="1"&&[200,304].includes(r.status());
 let taskPage=page.waitForResponse(taskPageResponse);await page.locator("#task-refresh").click();const exactPage=await taskPage;
 const validator=(await exactPage.allHeaders()).etag;assert.match(validator,/^"phara-task-page-v1-[0-9a-f]{64}"$/);
 await page.waitForFunction(()=>!document.querySelector("#task-refresh").disabled);
 // Observe the actual next scoped task response before asserting its exact
 // 304 instead of waiting only for a success predicate (which hides misses).
 taskPage=page.waitForResponse(r=>new URL(r.url()).pathname==="/api/spaces/1/tasks");
 await page.locator("#task-refresh").click();const matched=await taskPage;
 const matchedHeaders=await matched.allHeaders(),requestHeaders=matched.request().headers();
 const sameQuery=new URL(matched.url()).search===new URL(exactPage.url()).search;
 console.log(`task-page conditional observation first=${exactPage.status()} next=${matched.status()} sameQuery=${sameQuery} optIn=${requestHeaders["x-phara-task-page-cache"]==="1"} sentValidator=${Boolean(requestHeaders["if-none-match"])} sameRequestTag=${requestHeaders["if-none-match"]===validator} sameResponseTag=${matchedHeaders.etag===validator}`);
 assert.equal(sameQuery,true,"manual task refresh changed query");
 assert.equal(requestHeaders["x-phara-task-page-cache"],"1","manual task refresh omitted opt-in");
 assert.equal(requestHeaders["if-none-match"],validator,"manual task refresh did not send exact live validator");
 assert.equal(matched.status(),304,"manual task refresh did not return exact authorized 304");
 assert.equal(matchedHeaders.etag,validator);assert.equal(matchedHeaders["cache-control"],"no-store");
 await page.waitForFunction(()=>!document.querySelector("#task-refresh").disabled);
 assert.equal(await page.locator("#task-board [data-task-id]").first().isVisible(),true);
 console.log("PASS actual scoped task list conditional validator/no-store, retained view");
 // Warm return to an already loaded same-space board. The actual old eager
 // refresh disabled all controls while waiting for this real catalog response.
 // Capture the real board row and selected task, leave, then return without
 // remounting either while fresh session/space/page and detail reconcile.
 const row=page.locator("#task-board [data-task-id]").first();await row.waitFor();const selectedTask=Number(await row.getAttribute("data-task-id"));assert.ok(Number.isSafeInteger(selectedTask)&&selectedTask>0);
 await row.locator(":scope > button").click();await page.locator("#task-card:not([hidden])").waitFor();await page.waitForFunction(()=>!document.querySelector("#task-refresh").disabled);
 const rowSelector=`#task-board [data-task-id="${selectedTask}"]`,taskDetailURL=origin+`/api/spaces/1/tasks/${selectedTask}`,catalogURL=origin+"/api/spaces/1/task-views";
 await page.evaluate(rowSelector=>{window.__warmTaskReturn={row:document.querySelector(rowSelector),panel:document.querySelector("#task-card"),title:document.querySelector("#task-title").textContent};},rowSelector);
 await page.locator('button[data-view="overview"]').click();
 let catalogStart,catalogRelease;const catalogStarted=new Promise(r=>catalogStart=r),catalogHold=new Promise(r=>catalogRelease=r);
 await page.route(catalogURL,async route=>{try{const response=await route.fetch();assert.equal(response.status(),200);catalogStart();await catalogHold;await route.fulfill({response});}catch{await route.abort().catch(()=>{});}});
 const freshCard=page.waitForResponse(r=>r.url()===taskDetailURL&&r.status()===200);
 await page.locator('button[data-view="tasks"]').click();await boundedStart(catalogStarted);await freshCard;
 assert.equal(await page.evaluate(()=>!document.querySelector("#task-refresh").disabled&&!document.querySelector("#task-card").hidden&&window.__warmTaskReturn.panel===document.querySelector("#task-card")&&window.__warmTaskReturn.title===document.querySelector("#task-title").textContent&&window.__warmTaskReturn.row.isConnected),true,"warm return stays usable with actual fresh catalog held");
 const freshCatalog=page.waitForResponse(r=>r.url()===catalogURL&&r.status()===200);catalogRelease();await freshCatalog;await page.unroute(catalogURL);await page.waitForFunction(()=>!document.querySelector("#task-refresh").disabled);
 // New object-level denial while slower actual catalog still held. Route denial
 // is synthetic, intentionally exact 404; the catalog is real authorized GET.
 await page.locator('button[data-view="overview"]').click();
 let deniedCatalogStart,deniedCatalogRelease;const deniedCatalogStarted=new Promise(r=>deniedCatalogStart=r),deniedCatalogHold=new Promise(r=>deniedCatalogRelease=r);
 await page.route(catalogURL,async route=>{try{const response=await route.fetch();assert.equal(response.status(),200);deniedCatalogStart();await deniedCatalogHold;await route.fulfill({response});}catch{await route.abort().catch(()=>{});}});
 await page.route(taskDetailURL,r=>r.fulfill({status:404,contentType:"application/json",body:'{"error":"task"}'}));
 const cardDenied=page.waitForResponse(r=>r.url()===taskDetailURL&&r.status()===404);await page.locator('button[data-view="tasks"]').click();await boundedStart(deniedCatalogStarted);await cardDenied;
 await page.waitForFunction(()=>document.querySelector("#task-card").hidden&&document.querySelector("#task-title").textContent===""&&document.querySelector("#task-description").textContent==="");assert.equal(await page.locator(rowSelector).count(),0,"denied selected row purged before catalog release");
 const oldCatalog=page.waitForResponse(r=>r.url()===catalogURL&&r.status()===200);deniedCatalogRelease();await oldCatalog;await page.unroute(catalogURL);await page.unroute(taskDetailURL);assert.equal(await page.locator("#task-card").isVisible(),false);assert.equal(await page.locator("#account").isVisible(),true);
 console.log("PASS mounted task warm return nonblocking real catalog/detail reconciliation, selected 404 scrubs before delayed catalog");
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
 const boundCtx=await context(editor),boundPage=await boundCtx.newPage();boundPage.setDefaultTimeout(20000);
 // A mounted task-refresh button proves the task read is ready, not that
 // the independent session coalescer has drained a previous focus/boot read.
 // Observe real network lifecycle from before navigation, without changing
 // the worker, session transport or application's authority policy.
 const taskReads=new Set(["/api/spaces/1/tasks","/api/spaces/1/task-views"]),pendingSessions=new Set(),requestEvidence=[];
 let drainSession;
 const report=(kind,r,status)=>{const u=new URL(r.url());if(u.origin!==origin||(!taskReads.has(u.pathname)&&u.pathname!=="/api/auth/session"))return;requestEvidence.push([kind,u.pathname,status]);if(requestEvidence.length>40)requestEvidence.shift();};
 boundPage.on("request",r=>{if(r.url()===sessionURL)pendingSessions.add(r);report("request",r);});
 const settled=(kind,r)=>{if(r.url()===sessionURL){pendingSessions.delete(r);if(!pendingSessions.size)drainSession?.();}report(kind,r);};
 boundPage.on("requestfinished",r=>settled("finished",r));boundPage.on("requestfailed",r=>settled("failed",r));boundPage.on("response",r=>report("response",r,r.status()));
 async function observed(promise,phase){
  let timer;const deadline=new Promise((_,reject)=>{timer=setTimeout(()=>reject(Error(phase()+": "+JSON.stringify(requestEvidence.slice(-20)))),20000);});
  try{return await Promise.race([promise,deadline]);}finally{clearTimeout(timer);}
 }
 let releaseBefore,oldProof,releaseAfter,newProof,enterBefore,sessionAttempts=0,oldAccount,sessionArmed=false;
 const beforeHeld=new Promise(r=>releaseBefore=r),beforeSeen=new Promise(r=>oldProof=r),beforeEntered=new Promise(r=>enterBefore=r),afterHeld=new Promise(r=>releaseAfter=r),afterSeen=new Promise(r=>newProof=r);
 await boundPage.route(sessionURL,async route=>{
  if(!sessionArmed){await route.continue().catch(()=>{});return;}
  const attempt=++sessionAttempts;if(attempt>2){await route.continue().catch(()=>{});return;}
  const captured=attempt===1?oldProof:newProof;
  if(attempt===1)enterBefore();
  let stage="unbound request";
  try{
   assert.equal(route.request().method(),"GET");
   assert.equal(route.request().headers()["x-phara-account"],undefined);
   stage="real upstream session";
   const response=await route.fetch({maxRedirects:0});
   assert.equal(response.status(),200);
   stage="verified session actor";
   const actor=await response.json();
   if(attempt===1){assert.equal(actor.email,editor.email);assert.ok(Number.isSafeInteger(actor.accountId)&&actor.accountId>0);oldAccount=actor.accountId;captured({ok:true});await beforeHeld;}
   else{assert.equal(actor.email,reader.email);assert.ok(Number.isSafeInteger(actor.accountId)&&actor.accountId>0);assert.notEqual(actor.accountId,oldAccount);captured({ok:true});await afterHeld;}
   await route.fulfill({response}).catch(()=>{});
  }catch{captured({ok:false,stage});await route.abort().catch(()=>{});}
 });
 await open(boundPage);await boundPage.locator('button[data-view="tasks"]').click();await boundPage.locator("#task-area:not([hidden])").waitFor();
 await boundPage.bringToFront();
 await boundPage.waitForFunction(()=>{const refresh=document.querySelector("#task-refresh");return document.visibilityState==="visible"&&document.hasFocus()&&refresh&&!refresh.disabled&&!refresh.hidden&&document.querySelector("#space-select")?.value==="1";});
 assert.equal(await boundPage.locator("#account-email").textContent(),editor.email,"mounted editor identity before old-session capture");
 // Drain any real session traffic already sent by boot/focusing/navigation.
 // A trailing coalesced request appearing just after drain is also valid: it
 // can be captured after arming, with the original editor cookie still live.
 let beforePhase="previous session did not settle";
 const before=await observed((async()=>{
  while(pendingSessions.size)await new Promise(r=>drainSession=r);
  drainSession=undefined;sessionArmed=true;beforePhase="no actual session route entered";
  await boundPage.evaluate(()=>window.dispatchEvent(new Event("focus")));
  await beforeEntered;beforePhase="entered session route did not capture upstream response";
  return beforeSeen;
 })(),()=>beforePhase);
 assert.equal(before.ok,true,"actual old session capture failed: "+(before.stage??""));
 // refreshTasks requests the task page and view catalog concurrently. Either
 // exact GET may be rejected first and scrub the UI before the other response.
 // Forward a real request and preserve its actual server response; never
 // manufacture a 401 or supply a replacement cookie/account header.
 const taskRead=url=>url.origin===origin&&taskReads.has(url.pathname);
 let resolveDenied,rejectDenied,armed=false,claimed=false;
 const boundDenied=new Promise((resolve,reject)=>{resolveDenied=resolve;rejectDenied=reject;});
 await boundPage.route(taskRead,async route=>{
  if(!armed||claimed){await route.continue().catch(()=>{});return;}
  claimed=true;
  try{
   const request=route.request(),headers=await request.allHeaders();
   assert.equal(request.method(),"GET");assert.equal(headers["x-phara-account"],String(oldAccount),"actual mounted request keeps previous account binding");
   const cookie=(headers.cookie??"").split(";").map(value=>value.trim());
   assert.ok(cookie.includes("phara_session="+reader.token)&&!cookie.includes("phara_session="+editor.token),"actual mounted request carries the reader cookie, not editor cookie");
   const response=await route.fetch({maxRedirects:0});
   assert.equal(response.status(),401,"real server rejects mismatched account binding");
   console.log("PASS real bound read rejected",new URL(request.url()).pathname);
   // The other concurrent read may race, but the verified response reaches
   // the actual application when its request remains live.
   await route.fulfill({response}).catch(()=>{});
   resolveDenied();
  }catch(error){rejectDenied(error);await route.abort().catch(()=>{});}
 });
 await boundCtx.addCookies([{name:"phara_session",value:reader.token,url:origin,httpOnly:true,sameSite:"Strict"}]);armed=true;
 let deadline;
 const bounded=new Promise((_,reject)=>{deadline=setTimeout(()=>reject(Error("bound read/proof timeout: "+JSON.stringify(requestEvidence.slice(-20)))),20000);});
 try{
  // Dispatch the same actual refresh control after confirming it is enabled;
  // no auto-action wait that allows an unrelated late refresh to race the click.
  const clicked=await boundPage.evaluate(()=>{const refresh=document.querySelector("#task-refresh");if(!refresh||refresh.disabled||refresh.hidden)return false;refresh.click();return true;});
  assert.equal(clicked,true,"mounted task refresh remained enabled");
  await Promise.race([boundDenied,bounded]);const after=await Promise.race([afterSeen,bounded]);assert.equal(after.ok,true,"actual new session capture failed: "+(after.stage??""));
 }finally{clearTimeout(deadline);}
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
 // Published manual reader: seeded document 4 is manual/current version;
 // the existing editor test above deliberately uses collaborative document 5.
 const readerDocCtx=await context(reader),readerDoc=await readerDocCtx.newPage();readerDoc.setDefaultTimeout(20000);
 const publishedURL=origin+"/api/spaces/1/documents/4";
 const readerFirst=readerDoc.waitForResponse(r=>r.url()===publishedURL&&r.status()===200&&r.request().headers()["x-phara-document-page-cache"]==="1");
 await open(readerDoc,origin+"/?space=1&document=4");const publishedFirst=await readerFirst;
 const publishedTag=(await publishedFirst.allHeaders()).etag;assert.match(publishedTag,/^"phara-document-page-v1-[0-9a-f]{64}"$/);
 await readerDoc.locator("#document-editor .tiptap").waitFor();await readerDoc.evaluate(()=>{window.__publishedReaderView=document.querySelector("#document-editor .tiptap");});
 const readerMatch=readerDoc.waitForResponse(r=>r.url()===publishedURL&&r.status()===304&&r.request().headers()["if-none-match"]===publishedTag);
 await triggerWarm(readerDoc,readerMatch);const publishedMatch=await readerMatch;assert.equal((await publishedMatch.allHeaders()).etag,publishedTag);assert.equal((await publishedMatch.allHeaders())["cache-control"],"no-store");
 assert.equal(await readerDoc.evaluate(()=>window.__publishedReaderView===document.querySelector("#document-editor .tiptap")),true);
 await readerDocCtx.close();console.log("PASS actual published manual reader conditional body, unchanged mounted view");
 // Session revoked while an old authorized-space response is still pending.
 const pendingCtx=await context(editor),pendingPage=await pendingCtx.newPage();await open(pendingPage);await pendingPage.locator('button[data-view="tasks"]').click();await pendingPage.locator('[data-task-layout="table"]').click();await pendingPage.locator("#task-table").waitFor();await saved(pendingPage,"table");
 let releaseOld,enterOld,finishOld;const oldHold=new Promise(r=>releaseOld=r),oldStarted=new Promise(r=>enterOld=r),oldDone=new Promise(r=>finishOld=r);await pendingPage.route(detailURL,async r=>{enterOld();await oldHold;await r.continue().catch(()=>{});finishOld();});
 await triggerWarm(pendingPage,oldStarted);await pendingPage.route(origin+"/api/auth/session",r=>r.fulfill({status:401,contentType:"application/json",body:'{"error":"auth"}'}));const sessionDenied=pendingPage.waitForResponse(r=>r.url()===origin+"/api/auth/session"&&r.status()===401);await triggerWarm(pendingPage,sessionDenied);
 await pendingPage.locator("#login").waitFor();assert.equal(await pendingPage.locator("#account").isVisible(),false);releaseOld();await oldDone;await pendingPage.waitForFunction(()=>document.querySelector("#account").hidden&&document.querySelector("#account-email").textContent==="");await pendingCtx.close();
 console.log("PASS warm document editor identity, space denial and session revoke during pending refresh");
 // Actual same-folder warm list: retain the exact focused, already authorized
 // rows while a live response is pending AND after unchanged data arrives.
 const folderCtx=await context(editor),folderPage=await folderCtx.newPage();folderPage.setDefaultTimeout(20000);
 const folderURL=origin+"/api/spaces/1/library?folder=1",folderTreePath="/api/spaces/1/library/tree";
 const createdFolder=await folderCtx.request.post(origin+"/api/spaces/1/folders",{headers:{Origin:origin},data:{name:"ZZZ CI warm list synthetic",parentId:1}});
 assert.equal(createdFolder.status(),201);const temporaryFolder=(await createdFolder.json()).id;assert.ok(Number.isSafeInteger(temporaryFolder));
 const tempSelector=`#workspace-documents button[data-folder-id="${temporaryFolder}"]`;
 async function openFixtureFolder(){
  await open(folderPage,origin+"/?space=1");await folderPage.locator('button[data-view="documents"]').click();
  // Re-entry may restore this exact folder from the existing account-scoped
  // location hint, but the live API must have populated the current list.
  const rootFolder=folderPage.locator('#workspace-documents button[data-folder-id="1"]'),seedDoc=folderPage.locator('#workspace-documents button[data-document-id="1"]');
  await folderPage.waitForFunction(()=>!!document.querySelector('#workspace-documents button[data-folder-id="1"],#workspace-documents button[data-document-id="1"]'));
  if(await rootFolder.isVisible())await rootFolder.click();await seedDoc.waitFor();await folderPage.locator('#library-documents [data-tree-open]').first().waitFor();
 }
 await openFixtureFolder();await folderPage.locator(tempSelector).waitFor();
 const stableID=await folderPage.locator('#workspace-documents button[data-document-id]').first().getAttribute('data-document-id'),stableSelector=`#workspace-documents button[data-document-id="${stableID}"]`;
 await folderPage.locator(stableSelector).focus();await folderPage.evaluate(({stableSelector,stableID,tempSelector})=>{
  const row=document.querySelector(stableSelector),quick=document.querySelector(`#overview-entries button[data-document-id="${stableID}"]`);if(!row||!quick)throw Error("fixture rows missing");
  let scroll=row.parentElement;while(scroll&&!(scroll.scrollHeight>scroll.clientHeight&&/auto|scroll/.test(getComputedStyle(scroll).overflowY)))scroll=scroll.parentElement;
  window.__warmList={row,quick,removed:document.querySelector(tempSelector),scroll,scrollTop:scroll?.scrollTop??0};
 },{stableSelector,stableID,tempSelector});
 let enterFolder,releaseFolder;const folderStarted=new Promise(r=>enterFolder=r),folderHold=new Promise(r=>releaseFolder=r);
 await folderPage.route(folderURL,async route=>{enterFolder();try{const response=await route.fetch();await folderHold;await route.fulfill({response});}catch{await route.abort().catch(()=>{});}});
 await triggerWarm(folderPage,folderStarted);
 const stable=()=>folderPage.evaluate(({stableSelector,stableID})=>{const f=window.__warmList;return f.row===document.querySelector(stableSelector)&&f.quick===document.querySelector(`#overview-entries button[data-document-id="${stableID}"]`)&&document.activeElement===f.row&&(f.scroll?.scrollTop??0)===f.scrollTop;},{stableSelector,stableID});
 assert.equal(await stable(),true,"already authorized focused row stays mounted while delayed response is pending");
 const folderResponse=folderPage.waitForResponse(r=>r.url()===folderURL&&r.status()===304&&r.request().headers()["x-phara-folder-page-cache"]==="1"),treeAfterFolder=folderPage.waitForResponse(r=>new URL(r.url()).pathname===folderTreePath&&new URL(r.url()).searchParams.get("kind")==="root"&&r.status()===200);releaseFolder();const sameFolder=await folderResponse;assert.match((await sameFolder.allHeaders()).etag,/^"phara-folder-page-v1-[0-9a-f]{64}"$/);assert.equal((await sameFolder.allHeaders())["cache-control"],"no-store");assert.equal(sameFolder.request().headers()["if-none-match"],(await sameFolder.allHeaders()).etag);await treeAfterFolder;await folderPage.unroute(folderURL);assert.equal(await stable(),true,"unchanged fresh folder response keeps DOM/focus/scroll");
 // Move only the newly created synthetic child, not seeded data. The real
 // authorized folder response must remove the old row, while retained rows stay.
 const moved=await folderCtx.request.put(origin+folderTreePath+"/move",{headers:{Origin:origin},data:{node:{kind:"folder",id:temporaryFolder},parent:{kind:"root",id:0},expectedParent:{kind:"folder",id:1}}});assert.equal(moved.status(),200);
 const freshFolder=folderPage.waitForResponse(r=>r.url()===folderURL&&r.status()===200);await triggerWarm(folderPage,freshFolder);await folderPage.locator(tempSelector).waitFor({state:"detached"});
 assert.equal(await folderPage.evaluate(()=>!window.__warmList.removed.isConnected&&window.__warmList.row.isConnected&&window.__warmList.quick.isConnected&&document.activeElement===window.__warmList.row),true,"authoritative removal without replacing retained focused row");
 // An explicit folder 403 is authoritative; clear the entire revoked mounted
 // scope before another result can reuse any private row.
 await folderPage.route(folderURL,r=>r.fulfill({status:403,contentType:"application/json",body:'{"error":"library-access"}'}));const folderDenied=folderPage.waitForResponse(r=>r.url()===folderURL&&r.status()===403);await triggerWarm(folderPage,folderDenied);await folderPage.locator("#spaces-directory:not([hidden])").waitFor();assert.equal(await folderPage.locator("#workspace-documents button,#overview-entries button").count(),0);await folderPage.unroute(folderURL);
 // Re-enter only via a fresh verified route, then deliver an old folder proof
 // after a newer revoked-space response clears private UI. It cannot remount.
 await openFixtureFolder();let lateStart,lateCapture,lateFail,lateRelease,lateFinish;const lateStarted=new Promise(r=>lateStart=r),lateCaptured=new Promise((r,j)=>{lateCapture=r;lateFail=j;}),lateHold=new Promise(r=>lateRelease=r),lateDone=new Promise(r=>lateFinish=r);
 await folderPage.route(folderURL,async route=>{lateStart();try{const response=await route.fetch({timeout:15000});assert.ok([200,304].includes(response.status()));lateCapture();await lateHold;await route.fulfill({response});}catch{lateFail(Error("old authorized folder fixture capture failed"));await lateHold;await route.abort().catch(()=>{});}finally{lateFinish();}});
 await triggerWarm(folderPage,lateStarted);await lateCaptured;await folderPage.route(detailURL,r=>r.fulfill({status:403,contentType:"application/json",body:'{"error":"space"}'}));const newerDenial=folderPage.waitForResponse(r=>r.url()===detailURL&&r.status()===403);await triggerWarm(folderPage,newerDenial);await folderPage.locator("#spaces-directory:not([hidden])").waitFor();lateRelease();await lateDone;assert.equal(await folderPage.locator("#workspace-documents button,#overview-entries button").count(),0);await folderCtx.close();
 console.log("PASS warm mounted folder retains focused DOM/scroll, real moved row removed, 403 and stale response clear scope");

 const native=await context(editor);await native.addInitScript(()=>{window.pharaShell={reportContext(){},onPrepareLeave(){},onSessionInvalidated(){},onCheckUpdates(){},prepareSessionEnd:async()=>true,sessionEnded(){}};});
 const first=await native.newPage(),second=await native.newPage(),one="11111111-1111-4111-8111-111111111111",two="22222222-2222-4222-8222-222222222222";
 await open(first,origin+`/?space=1&nativeInstance=${one}`);await first.locator('button[data-view="tasks"]').click();await first.locator('[data-task-layout="board"]').click();await first.locator("#task-board").waitFor();await saved(first,"board");
 await open(second,origin+`/?space=1&nativeInstance=${two}`);await second.locator('button[data-view="documents"]').click();await second.locator("#spaces").waitFor();await second.waitForFunction(id=>Object.keys(localStorage).some(k=>k.includes(id)&&localStorage.getItem(k)?.includes('"view":"documents"')),two);
 await first.reload();await first.locator("#task-board").waitFor();await second.reload();await second.locator("#spaces").waitFor();await native.close();
 console.log("PASS workspace boot neutral shell, restore, public-only cache, offline, resource 403, account change, session revocation and native tab isolation");
} finally { await browser.close(); }
