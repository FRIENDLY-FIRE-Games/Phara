import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") throw new Error("Space links acceptance requires isolated CI");
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const author = fixture.users.find(user => user.role === "editor" && user.space === 1);
const reader = fixture.users.find(user => user.role === "reader" && user.space === 1);
assert.ok(author && reader);
const route = origin + "/api/spaces/1/links";
const label = "<img src=x onerror=alert(1)> CI project wiki";
const browser = await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
async function open(user, width=1280) {
  const context = await browser.newContext({viewport:{width,height:844}});
  await context.addCookies([{url:origin,name:"phara_session",value:user.token,httpOnly:true,sameSite:"Strict"}]);
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  await page.goto(origin+"/?space=1");
  await page.locator('button[data-view="tasks"]').click();
  await page.locator('#task-links-toggle').click();
  await page.locator("#task-links").waitFor();
  return {context,page};
}
let authorContext,createdID;
try {
  const a=await open(author); authorContext=a.context; const page=a.page;
  await page.locator("#space-links-add").waitFor();
  assert.equal(await page.locator("#task-table").isVisible(),true,"the links menu opens over the current view");
  assert.equal(await page.locator("#task-links-toggle").getAttribute("aria-expanded"),"true");
  await page.locator("#space-links-add").click();
  await page.locator("#space-link-dialog input[name=name]").fill(label);
  await page.locator("#space-link-dialog input[name=url]").fill("https://example.test/wiki?priority=1");
  const [created]=await Promise.all([page.waitForResponse(r=>r.url()===route&&r.request().method()==="POST"),page.locator("#space-link-dialog button[type=submit]").click()]);
  assert.equal(created.status(),201);
  const added=(await created.json()).links.find(link=>link.name===label); assert.ok(added);createdID=added.id;
  const item=page.locator('[data-link-id="'+createdID+'"]');
  await item.waitFor();assert.equal(await item.locator("a").textContent(),label);assert.equal(await item.locator("img").count(),0);
  assert.equal(await item.locator("a").getAttribute("target"),"_blank");
  assert.equal(await item.locator("a").getAttribute("rel"),"noopener noreferrer");
  const r=await open(reader,390);
  await r.page.locator('[data-link-id="'+createdID+'"]').waitFor();assert.equal(await r.page.locator("#space-links-add").isVisible(),false);
  assert.equal(await r.page.locator('[data-link-id="'+createdID+'"] button').count(),0);
  assert.ok(await r.page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));
  assert.equal((await r.context.request.put(route+"/"+createdID,{headers:{Origin:origin},data:{name:"forbidden",url:"https://example.test",version:added.version}})).status(),403);
  // Real click opens a new browser page. Intercept the external request; no network to a third party.
  await r.context.route("https://example.test/**",request=>request.fulfill({body:"Synthetic external destination",contentType:"text/plain"}));
  const [popup]=await Promise.all([r.page.waitForEvent("popup"),r.page.locator('[data-link-id="'+createdID+'"] a').click()]);
  await popup.waitForLoadState();assert.match(popup.url(),/^https:\/\/example\.test\/wiki/);
  assert.equal(await popup.evaluate(()=>window.opener),null);
  await popup.close();
  await item.getByRole("button",{name:"Изменить ссылку: "+label}).click();
  await page.locator("#space-link-dialog input[name=name]").fill("Updated CI wiki");
  await page.locator("#space-link-dialog input[name=url]").fill("http://example.test/updated");
  const [updated]=await Promise.all([page.waitForResponse(r=>r.url()===route+"/"+createdID&&r.request().method()==="PUT"),page.locator("#space-link-dialog button[type=submit]").click()]);
  assert.equal(updated.status(),200);
  await item.locator("a").filter({hasText:"Updated CI wiki"}).waitFor();
  await page.reload();await page.locator('button[data-view="tasks"]').click();await page.locator('#task-links-toggle').click();
  await item.locator("a").filter({hasText:"Updated CI wiki"}).waitFor();
  await item.getByRole("button",{name:"Удалить ссылку: Updated CI wiki"}).click();
  const [removed]=await Promise.all([page.waitForResponse(r=>r.url()===route+"/"+createdID&&r.request().method()==="DELETE"),page.locator("#space-link-dialog button[type=submit]").click()]);
  assert.equal(removed.status(),200);await item.waitFor({state:"detached"});
  await r.page.locator("#space-links-refresh").click();
  await r.page.locator('[data-link-id="'+createdID+'"]').waitFor({state:"detached"});
  createdID=undefined;
  console.log("PASS workspace links: real API create/read/update/delete, escaped label, RBAC, external popup isolation, reload and mobile");
} finally {
  if(createdID&&authorContext){
    const res=await authorContext.request.get(route);
    const link=(await res.json()).links?.find(item=>item.id===createdID);
    if(link)await authorContext.request.delete(route+"/"+createdID,{headers:{Origin:origin},data:{version:link.version}});
  }
  await browser.close();
}