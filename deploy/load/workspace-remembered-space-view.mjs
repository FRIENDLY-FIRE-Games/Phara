import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {chromium} from "playwright-core";

const origin=process.env.PHARA_LOAD_URL;
if(origin!=="http://127.0.0.1:8081"||process.env.GITHUB_ACTIONS!=="true")throw Error("isolated CI required");
const fixture=JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE,"utf8"));
const user=fixture.users.filter(u=>u.role==="editor"&&u.first%5!==0).at(-1);assert.ok(user);
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
const context=await browser.newContext({viewport:{width:1280,height:850}});
let prior;
try{
 await context.addCookies([{name:"phara_session",value:user.token,url:origin,httpOnly:true,sameSite:"Strict"}]);
 const priorResponse=await context.request.get(origin+"/api/auth/navigation");assert.ok(priorResponse.ok());prior=(await priorResponse.json()).recentSpaces?.[0];
 const catalog=await context.request.get(origin+"/api/spaces");assert.ok(catalog.ok());const spaces=await catalog.json();
 const a=spaces.find(s=>s.id===user.space&&s.role),b=spaces.find(s=>s.id!==a?.id&&s.role);assert.ok(a&&b);
 const docPath=`/api/spaces/${a.id}/documents/${user.first}`;
 const detail=await context.request.get(origin+docPath);assert.ok(detail.ok());const doc=await detail.json();assert.equal(doc.mode,"manual");assert.ok(doc.published?.title);
 const title=doc.draft?.title??doc.published.title;
 const page=await context.newPage();page.setDefaultTimeout(20000);
 const nav=page.locator("#space-switcher-toggle");
 const waitSpace=async space=>page.waitForFunction(name=>document.querySelector("#current-space-label").textContent===name,space.name);
 const waitDoc=async()=>page.waitForFunction(expected=>{const heading=document.querySelector("#document-display-title"),input=document.querySelector("#document-title"),body=document.querySelector("#document-editor .tiptap");return !document.querySelector("#spaces").hidden&&(heading.hidden?input.value:heading.textContent)===expected&&!!body?.getClientRects().length;},title);
 async function directory(){await nav.click();await page.locator("#all-spaces").click();await page.locator("#spaces-directory:not([hidden])").waitFor();await page.locator("#space-directory-filter").fill("");}
 async function select(space){await directory();await page.locator(`[data-directory-space="${space.id}"]`).click();await waitSpace(space);}
 await page.goto(origin+`/?space=${a.id}&document=${user.first}`);await waitSpace(a);await waitDoc();
 await select(b);await page.locator("#overview-view:not([hidden])").waitFor();
 await page.locator('button[data-view="tasks"]').click();
 await page.locator('[data-task-layout="board"]').click();
 await page.locator('#task-area[data-layout="board"]').waitFor();await page.locator("#task-board:not([hidden])").waitFor();
 // The real current detail request is deliberately held back. The remembered
 // document must not be fetched/rendered until the target authority arrives.
 let enter,release;const entered=new Promise(r=>enter=r),gate=new Promise(r=>release=r);let docReads=0;
 const seen=request=>{if(request.method()==="GET"&&new URL(request.url()).pathname===docPath)docReads++;};
 page.on("request",seen);
 const detailURL=origin+`/api/spaces/${a.id}`;
 const hold=async route=>{enter();await gate;await route.continue();};
 await page.route(detailURL,hold);
 let enterDoc,releaseDoc;const docEntered=new Promise(r=>enterDoc=r),docGate=new Promise(r=>releaseDoc=r);
 const holdDoc=async route=>{enterDoc();await docGate;await route.continue();};
 await page.route(origin+docPath,holdDoc);
 const bounded=(promise,label)=>Promise.race([promise,new Promise((_,reject)=>setTimeout(()=>reject(Error(label)),15000).unref())]);
 try{
  await directory();await page.locator(`[data-directory-space="${a.id}"]`).click();await bounded(entered,"space detail not requested");
  assert.equal(docReads,0,"no remembered object fetch before fresh space authority");
  assert.equal(await page.locator("#document-editor .tiptap").isVisible(),false);
  release();await bounded(docEntered,"document not requested after authorization");await waitSpace(a);
  // Re-clicking the already-authorized current space while its remembered
  // document is still loading keeps that one restore rather than cancel it.
  await nav.click();await page.locator(`[data-recent-space="${a.id}"]`).click();assert.equal(docReads,1);
 }finally{release();releaseDoc();}
 await waitSpace(a);await waitDoc();assert.ok(docReads>=1,"document loaded from the actual authorized object endpoint");
 await page.unroute(detailURL,hold);await page.unroute(origin+docPath,holdDoc);page.off("request",seen);
 // Re-selecting the same space keeps the already mounted editor instead of
 // replacing or reopening it. Background session/data refresh remains allowed.
 const mounted=await page.locator("#document-editor .tiptap").evaluateHandle(node=>node);
 await nav.click();await page.locator(`[data-recent-space="${a.id}"]`).click();await waitDoc();
 assert.ok(await mounted.evaluate(node=>node.isConnected&&node===document.querySelector("#document-editor .tiptap")),"same-space selection preserves mounted editor");await mounted.dispose();
 // Same warm behavior on a mobile-sized viewport, with actual task state.
 await page.setViewportSize({width:390,height:844});
 await select(b);await page.locator("#tasks-view:not([hidden])").waitFor();await page.locator('#task-area[data-layout="board"]').waitFor();await page.locator("#task-board:not([hidden])").waitFor();
 await select(a);await waitDoc();
 // Actual Personal Settings clear only the inactive navigation hint. Mobile
 // overlay and current mounted document (including its text) remain intact.
 const stable=await page.locator("#document-editor .tiptap").evaluateHandle(node=>({node,text:node.textContent}));await page.waitForFunction(({space,document})=>{const url=new URL(location.href);return url.searchParams.get("space")===String(space)&&url.searchParams.get("document")===String(document);},{space:a.id,document:user.first});const savedURL=page.url();const sentinel="fixture-navigation-cache-untouched";await page.evaluate(key=>localStorage.setItem(key,"keep"),sentinel);
 await page.locator("#personal-settings-button").click();const modal=page.locator("#live-personal-settings");await modal.waitFor();await modal.locator(".personal-settings-back").click();const search=modal.getByRole("combobox",{name:"Поиск настроек"});await search.fill("файлы кэш");await modal.getByRole("option").filter({has:page.locator("strong",{hasText:/^Файлы и кэш$/})}).click();await modal.locator("#cache-view:not([hidden])").waitFor();
 await modal.locator("#navigation-cache-refresh").click();const cacheCount=modal.locator("#navigation-cache-count");await cacheCount.filter({hasText:/^1$/}).waitFor();await modal.locator("#navigation-cache-clear").click();await modal.locator("#navigation-cache-status").filter({hasText:"Временные маршруты очищены: 1"}).waitFor();assert.equal(await cacheCount.textContent(),"0");assert.equal(await modal.locator("#navigation-cache-clear").isDisabled(),true);assert.ok(await modal.evaluate(el=>el.scrollWidth<=390+2));
 await modal.locator(".personal-settings-back").click();await search.waitFor();await modal.locator(".personal-settings-back").click();await modal.waitFor({state:"hidden"});await waitDoc();assert.equal(page.url(),savedURL);assert.ok(await stable.evaluate(value=>value.node.isConnected&&value.node===document.querySelector("#document-editor .tiptap")&&value.node.textContent===value.text));await stable.dispose();assert.equal(await page.evaluate(key=>localStorage.getItem(key),sentinel),"keep");await page.evaluate(key=>localStorage.removeItem(key),sentinel);
 // Re-entering the cleared space must open its overview, not the remembered
 // board. A genuine subsequent visit builds a new remembered route normally.
 await page.setViewportSize({width:1280,height:850});await select(b);await page.locator("#overview-view:not([hidden])").waitFor();await page.locator('button[data-view="tasks"]').click();await page.locator('[data-task-layout="board"]').click();await page.locator('#task-area[data-layout="board"]').waitFor();await page.locator("#task-board:not([hidden])").waitFor();await select(a);await waitDoc();await page.setViewportSize({width:390,height:844});
 // Simulated explicitly denied detail over the real compiled UI/real normal API
 // path. The earlier space route cannot grant access or trigger task reads.
 const deniedURL=origin+`/api/spaces/${b.id}`;let denied=0,taskReads=0;
 const count=request=>{if(request.method()==="GET"&&new URL(request.url()).pathname.startsWith(`/api/spaces/${b.id}/tasks`))taskReads++;};page.on("request",count);
 await page.route(deniedURL,route=>{denied++;return route.fulfill({status:403,contentType:"application/json",body:JSON.stringify({error:"library-access"})});});
 await directory();await page.locator(`[data-directory-space="${b.id}"]`).click();
 await page.locator(`[data-directory-space="${b.id}"]`).waitFor({state:"detached"});
 await page.locator("#spaces-directory:not([hidden])").waitFor();
 assert.equal(denied,1);assert.equal(taskReads,0);assert.equal(await page.locator("#tasks-view").isVisible(),false);
 console.log("PASS warm per-space remembered documents/tasks, fresh detail fence, mounted same-space reuse, scoped cache clearing, mobile and access denial");
}finally{
 if(prior)await context.request.post(origin+`/api/spaces/${prior}/visit`,{headers:{Origin:origin},data:{}});
 await browser.close();
}
