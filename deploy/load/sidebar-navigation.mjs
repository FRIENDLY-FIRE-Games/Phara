import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

const origin=process.env.PHARA_LOAD_URL;
if(origin!=="http://127.0.0.1:8081"||process.env.GITHUB_ACTIONS!=="true") throw new Error("sidebar UI requires isolated CI");
const fixture=JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE,"utf8"));
const user=fixture.users.filter(user=>user.role==="editor").at(-1);
assert.ok(user);
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
const context=await browser.newContext({viewport:{width:1280,height:850}});
let initial;
try {
  await context.addCookies([{name:"phara_session",value:user.token,url:origin,httpOnly:true,sameSite:"Strict"}]);
  const page=await context.newPage();
  await page.goto(origin);
  await page.locator("#account:not([hidden])").waitFor();
  const response=await page.request.get(origin+"/api/spaces");
  assert.ok(response.ok());
  const spaces=await response.json();
  assert.ok(spaces.filter(s=>s.role).length>=2);
  const a=spaces.find(s=>s.role), b=spaces.find(s=>s.role&&s.id!==a.id);
  const current=page.locator("#current-space-label");
  await page.waitForFunction(()=>document.querySelector("#space-select").value!=="");
  initial=Number(await page.locator("#space-select").inputValue());
  const nav=page.locator("#space-switcher-toggle"), config=page.locator("#sidebar-settings-toggle");
  assert.ok((await nav.boundingBox()).y < (await page.locator('button[data-view="overview"]').boundingBox()).y);
  assert.ok((await config.boundingBox()).y>600,"sidebar settings should stay at the bottom of desktop rail");
  assert.equal(await page.locator("#create-space").isVisible(),false);
  async function directory() {
    await nav.click();
    await page.locator("#all-spaces").click();
    await page.locator("#spaces-directory:not([hidden])").waitFor();
  }
  await directory();
  assert.equal(await page.locator("[data-directory-space]").count(),spaces.length);
  assert.equal(await page.locator("#space-create-surface").isVisible(),false,"regular editor cannot create spaces");
  assert.equal(await page.locator("[data-space-emoji]").count(),0,"regular editor cannot edit emoji");
  const filter=page.locator("#space-directory-filter");
  await filter.fill(b.name);
  await page.locator(`[data-directory-space="${b.id}"]`).waitFor();
  const matching=spaces.filter(s=>s.name.toLocaleLowerCase("ru").includes(b.name.toLocaleLowerCase("ru"))).length;
  assert.equal(await page.locator("[data-directory-space]").count(),matching);
  await page.locator(`[data-directory-space="${b.id}"]`).click();
  await page.waitForFunction(name=>document.querySelector("#current-space-label").textContent===name,b.name);
  await nav.click();
  const first=page.locator("[data-recent-space]").first();
  assert.equal(await first.getAttribute("data-recent-space"),String(b.id));
  assert.equal(await page.locator("[data-space-child-view], .space-tree-children").count(),0,"recent spaces contain no workspace tabs");
  await first.click();
  await page.locator("#overview-view:not([hidden])").waitFor();
  await page.locator('button[data-view="documents"]').click();
  await page.locator("#spaces:not([hidden])").waitFor();
  await directory();
  await filter.fill("");
  await page.locator(`[data-directory-space="${a.id}"]`).click();
  await page.waitForFunction(name=>document.querySelector("#current-space-label").textContent===name,a.name);
  await nav.click();
  assert.deepEqual(await page.locator("[data-recent-space]").evaluateAll(rows=>rows.map(row=>Number(row.dataset.recentSpace))).then(ids=>ids.slice(0,2)),[a.id,b.id]);
  assert.ok(await page.locator("[data-recent-space]").count()<=5);
  await page.keyboard.press("Escape");
  assert.equal(await page.locator("#space-switcher-menu").isVisible(),false);

  await config.click();
  await page.locator('input[name="sidebar-tab"][value="documents"]').uncheck();
  await page.locator('input[name="sidebar-tab"][value="search"]').check();
  await page.waitForFunction(() => document.querySelector("#sidebar-settings-status").textContent === "Сохранено.");
  assert.equal(await page.locator('[data-sidebar-tab="documents"]').isVisible(),false);
  assert.equal(await page.locator('[data-sidebar-tab="search"]').isVisible(),true);
  await page.waitForFunction(async ids => {
    const response=await fetch("/api/auth/navigation");
    const data=await response.json();
    return JSON.stringify(data.recentSpaces.slice(0,2))===JSON.stringify(ids);
  },[a.id,b.id]);
  const stored=await (await page.request.get(origin+"/api/auth/navigation")).json();
  assert.ok(!stored.visibleTabs.includes("documents")&&stored.visibleTabs.includes("search"));
  assert.deepEqual(stored.recentSpaces.slice(0,2),[a.id,b.id]);
  // New browser context simulates another signed-in client, not local storage.
  const second=await browser.newContext({viewport:{width:390,height:844}});
  await second.addCookies([{name:"phara_session",value:user.token,url:origin,httpOnly:true,sameSite:"Strict"}]);
  const mobile=await second.newPage();
  await mobile.goto(origin);
  await mobile.locator('[data-sidebar-tab="search"]:not([hidden])').waitFor();
  assert.equal(await mobile.locator('[data-sidebar-tab="documents"]').isVisible(),false);
  await mobile.waitForFunction(name=>document.querySelector("#current-space-label").textContent===name,a.name);
  await mobile.locator("#space-switcher-toggle").click();
  assert.equal(await mobile.locator("[data-recent-space]").first().getAttribute("data-recent-space"),String(a.id));
  await mobile.locator("#all-spaces").click();
  await mobile.locator("#spaces-directory:not([hidden])").waitFor();
  assert.ok(await mobile.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2),"directory must fit mobile viewport");
  // An explicit space link must override the last visited space.
  await mobile.goto(origin+`/?space=${b.id}`);
  await mobile.waitForFunction(name=>document.querySelector("#current-space-label").textContent===name,b.name);
  await second.close();
  console.log("PASS sidebar settings persisted across clients, recent spaces order, directory filter and mobile width");
} finally {
  // Restore fixture navigation so independent browser tests do not inherit custom tabs.
  await context.request.put(origin+"/api/auth/navigation/tabs",{headers:{Origin:origin},data:{visibleTabs:["overview","documents","tasks"]}});
  if(initial) await context.request.post(origin+`/api/spaces/${initial}/visit`,{headers:{Origin:origin},data:{}});
  await browser.close();
}
