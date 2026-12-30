import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") {
  throw new Error("client-update UI acceptance requires isolated CI");
}
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const user = fixture.users.find(user => user.role === "editor");
assert.ok(user);
const browser = await chromium.launch({ executablePath: process.env.PHARA_LOAD_BROWSER, headless: true });
try {
  const context = await browser.newContext({ viewport: {width: 390, height: 844} });
  await context.addInitScript(() => {
    window.pharaNative = {
      getInfo: async () => ({platform:"android", version:"1.0.2", build:2}),
      install: async (version,onProgress) => {
        window.__pharaTestInstall = version;
        window.__pharaTestProgress = onProgress;
        return new Promise(resolve => { window.__pharaTestFinish = resolve; });
      },
    };
  });
  let checks = 0;
  await context.route("**/api/client-releases/*", async route => {
    checks++;
    const platform = new URL(route.request().url()).pathname.split("/").at(-1);
    await route.fulfill({ json:{ platform, version:"1.0.3", build:3,
      downloadPath:`/api/client-releases/${platform}/1.0.3/download` } });
  });
  const page = await context.newPage();
  async function accountSettings() {
    await page.locator("#personal-settings-button").click();
    const modal=page.locator("#live-personal-settings");
    if(!await modal.locator('[data-section="updates"]').isVisible())await modal.locator(".personal-settings-back").click();
    await modal.locator('[data-section="updates"]').click();await modal.locator("#updates-view:not([hidden])").waitFor();
  }
  async function closeSettings(){const modal=page.locator("#live-personal-settings");await modal.locator(".personal-settings-back").click();if(await modal.isVisible())await modal.locator(".personal-settings-back").click();await modal.waitFor({state:"hidden"});}
  await page.goto(origin);
  await page.locator('#login:not([hidden])').waitFor();
  assert.equal(await page.locator('#client-update-notice').isVisible(),false);
  assert.equal(checks,0,"signed-out page must not query releases");
  await context.addCookies([{ name:"phara_session",value:user.token,url:origin,httpOnly:true,sameSite:"Strict"}]);
  await page.reload();
  const notice = page.locator('#client-update-notice');
  await notice.waitFor();
  assert.equal(await page.locator('#client-update-versions').textContent(),"1.0.2 → 1.0.3");
  const box = await notice.boundingBox();
  assert.ok(box && box.x >= 0 && box.x + box.width <= 390 && box.y + box.height <= 844,"notice must fit mobile viewport");
  await page.locator('#client-update-later').click();
  assert.equal(await notice.isVisible(),false);
  await page.locator("#personal-settings-button").click();
  const overlay=page.locator("#live-personal-settings");await overlay.waitFor();await overlay.locator(".personal-settings-back").click();await overlay.locator('[data-section="updates"]').click();
  const mountedURL=page.url();assert.equal(await overlay.locator("#client-updates").isVisible(),true);
  await page.locator('#client-install-update:not([hidden])').waitFor();
  await page.locator('#client-install-update').click();
  await page.waitForFunction(() => window.__pharaTestInstall === "1.0.3");
  for (const id of ["#client-update-progress", "#client-update-notice-progress"]) {
    await page.locator(id).waitFor();
    assert.equal(await page.locator(`${id} progress`).getAttribute("value"),null,"old clients/unknown size stay indeterminate");
  }
  assert.equal(await page.locator('#client-check-updates').isDisabled(),true);
  assert.equal(await page.locator('#client-install-update').isDisabled(),true);
  await page.evaluate(() => window.__pharaTestProgress({stage:"downloading",received:500,total:2000}));
  for (const id of ["#client-update-progress", "#client-update-notice-progress"]) {
    assert.equal(await page.locator(`${id} progress`).getAttribute("value"),"500");
    assert.equal(await page.locator(`${id} progress`).getAttribute("max"),"2000");
    assert.match(await page.locator(`${id} span`).textContent(),/^25%/);
  }
  await page.evaluate(() => window.__pharaTestProgress({stage:"retrying",received:500,total:2000,attempt:2,maxAttempts:4}));
  for(const id of ["#client-update-progress","#client-update-notice-progress"]){
    assert.equal(await page.locator(`${id} progress`).getAttribute("value"),"500");
    assert.match(await page.locator(`${id} span`).textContent(),/^25%/);
  }
  assert.match(await page.locator('#client-update-status').textContent(),/Восстанавливаем загрузку/);
  await page.evaluate(() => window.__pharaTestProgress({stage:"downloading",received:1000,total:2000}));
  assert.match(await page.locator('#client-update-progress span').textContent(),/^50%/);
  await page.evaluate(() => window.__pharaTestProgress({stage:"verifying"}));
  assert.match(await page.locator('#client-update-status').textContent(),/целостность/);
  assert.equal(await page.locator('#client-update-progress progress').getAttribute("value"),null);
  await page.evaluate(() => window.__pharaTestFinish({status:"cancelled"}));
  await page.locator('#client-update-progress').waitFor({state:"hidden"});
  assert.equal(await page.locator('#client-install-update').isDisabled(),false);
  assert.equal(page.url(),mountedURL);await overlay.locator(".personal-settings-back").click();await overlay.locator(".personal-settings-back").click();await overlay.waitFor({state:"hidden"});
  await page.reload();
  await page.locator('#account:not([hidden])').waitFor();
  await accountSettings();
  await page.locator('#client-install-update:not([hidden])').waitFor();
  assert.equal(await notice.isVisible(),false,"later must persist across reload while settings remain usable");await closeSettings();
  for (const view of ["overview","documents","tasks","account-settings","settings"]) {
    if (view === "account-settings") await accountSettings();
    else if (view === "settings") {
      await page.locator('button[data-view="overview"]').click();
      await page.locator('#overview-view [data-open-view="settings"]').click();
    } else await page.locator(`button[data-view="${view}"]`).click();
    const bounds = await page.evaluate(() => ({
      width: innerWidth, scroll: document.documentElement.scrollWidth,
      overflow: [...document.querySelectorAll("body *")].filter(element => {
        const rect=element.getBoundingClientRect();
        return rect.width && rect.right>innerWidth+2 && getComputedStyle(element).display!=="none";
      }).slice(0,12).map(element=>({name:element.tagName, id:element.id, classes:element.className?.toString(), right:element.getBoundingClientRect().right}))
    }));
    assert.ok(bounds.scroll <= bounds.width+2, `viewport overflow in ${view}: ${JSON.stringify(bounds)}`);
    if(view==="account-settings")await closeSettings();
  }
  await context.clearCookies();
  await page.reload();
  await page.locator('#login:not([hidden])').waitFor();
  assert.equal(await notice.isVisible(),false);
  const oldChecks = checks;
  await page.waitForTimeout(100);
  assert.equal(checks,oldChecks);
  console.log("PASS authenticated native update notice, mobile bounds, later persistence, settings progress and logout");

  // Android uses a message bridge. Intermediate updates must not resolve the install promise.
  const android = await browser.newContext({viewport:{width:390,height:844}});
  await android.addCookies([{name:"phara_session",value:user.token,url:origin,httpOnly:true,sameSite:"Strict"}]);
  await android.route("**/api/client-releases/*", route=>route.fulfill({json:{platform:"android",version:"1.0.3",build:3,
    downloadPath:"/api/client-releases/android/1.0.3/download"}}));
  await android.addInitScript(() => {
    window.pharaAndroid = {postMessage(raw) {
      const message = JSON.parse(raw);
      if (message.action === "info") queueMicrotask(() => this.onmessage({data:JSON.stringify({id:message.id,result:{platform:"android",version:"1.0.2",build:2}})}));
      else window.__androidRequest = message;
    }};
    window.__androidReply = message => window.pharaAndroid.onmessage({data:JSON.stringify(message)});
  });
  const app = await android.newPage();
  await app.goto(origin);
  await app.locator('#client-update-now').click();
  await app.waitForFunction(()=>window.__androidRequest?.progress === true);
  const id = await app.evaluate(()=>window.__androidRequest.id);
  await app.evaluate(() => window.__androidReply({id:"stale",progress:{stage:"downloading",received:800,total:1000}}));
  assert.equal(await app.locator('#client-update-notice-progress progress').getAttribute("value"),null);
  await app.evaluate(id=>window.__androidReply({id,progress:{stage:"downloading",received:750,total:1000}}),id);
  assert.match(await app.locator('#client-update-notice-progress span').textContent(),/^75%/);
  assert.equal(await app.locator('#client-update-now').isDisabled(),true);
  await app.evaluate(id=>window.__androidReply({id,progress:{stage:"retrying",received:750,total:1000}}),id);
  assert.match(await app.locator('#client-update-notice-status').textContent(),/Восстанавливаем загрузку/);
  assert.match(await app.locator('#client-update-notice-progress span').textContent(),/^75%/);
  assert.equal(await app.locator('#client-update-now').isDisabled(),true);
  await app.evaluate(id=>window.__androidReply({id,progress:{stage:"verifying"}}),id);
  assert.match(await app.locator('#client-update-notice-status').textContent(),/целостность/);
  await app.evaluate(id=>window.__androidReply({id,error:"download-failed"}),id);
  await app.locator('#client-update-notice-progress').waitFor({state:"hidden"});
  assert.match(await app.locator('#client-update-notice-status').textContent(),/Установка не запущена/);
  assert.equal(await app.locator('#client-update-now').isDisabled(),false);
  await android.close();
  console.log("PASS Android message progress keeps request pending, rejects stale events and handles failed verification");
} finally {
  await browser.close();
}
