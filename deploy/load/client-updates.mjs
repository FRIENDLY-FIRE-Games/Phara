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
      install: async version => { window.__pharaTestInstall = version; return {status:"cancelled"}; },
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
    await page.locator("#profile-toggle").click();
    await page.locator('#profile-menu [data-open-view="account-settings"]').click();
  }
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
  await accountSettings();
  await page.locator('#client-install-update:not([hidden])').waitFor();
  await page.locator('#client-install-update').click();
  await page.waitForFunction(() => window.__pharaTestInstall === "1.0.3");
  await page.reload();
  await page.locator('#account:not([hidden])').waitFor();
  await accountSettings();
  await page.locator('#client-install-update:not([hidden])').waitFor();
  assert.equal(await notice.isVisible(),false,"later must persist across reload while settings remain usable");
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
  }
  await context.clearCookies();
  await page.reload();
  await page.locator('#login:not([hidden])').waitFor();
  assert.equal(await notice.isVisible(),false);
  const oldChecks = checks;
  await page.waitForTimeout(100);
  assert.equal(checks,oldChecks);
  console.log("PASS authenticated native update notice, mobile bounds, later persistence, settings update and logout");
} finally {
  await browser.close();
}
