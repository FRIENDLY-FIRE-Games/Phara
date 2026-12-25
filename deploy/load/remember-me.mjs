import assert from "node:assert/strict";
import { chromium } from "playwright-core";

if (process.env.GITHUB_ACTIONS !== "true") throw new Error("remember-me requires isolated CI accounts");
let input = "";
process.stdin.setEncoding("utf8");
for await (const chunk of process.stdin) input += chunk;
const fixture = JSON.parse(input);
const origin = "http://127.0.0.1:8082";
const browser = await chromium.launch({ executablePath: fixture.executablePath ?? undefined, headless: true });
try {
  const admin = await browser.newContext();
  await admin.addCookies([{ name: "phara_session", value: fixture.adminToken, url: origin, httpOnly: true, sameSite: "Strict" }]);
  const settings = await admin.newPage();
  await settings.goto(origin);
  await settings.locator('#account:not([hidden])').waitFor();
  await settings.locator('button[data-view="settings"]').click();
  await settings.getByText("Вход и сеансы", { exact: true }).click();
  const field = settings.locator('#session-settings input');
  await settings.locator('#session-settings button:not([disabled])').waitFor();
  assert.equal(await field.inputValue(), "30");
  await field.fill("7");
  await settings.locator('#session-settings button').click();
  await settings.getByText("Срок сохранения входа обновлён.", {exact: true}).waitFor();
  await settings.reload();
  await settings.locator('#account:not([hidden])').waitFor();
  await settings.locator('button[data-view="settings"]').click();
  await settings.getByText("Вход и сеансы", { exact: true }).click();
  await settings.locator('#session-settings button:not([disabled])').waitFor();
  assert.equal(await field.inputValue(), "7");

  const user = await browser.newContext();
  const page = await user.newPage();
  await page.goto(origin);
  await page.locator('#login:not([hidden])').waitFor();
  const remember = page.locator('#login input[name=rememberMe]');
  assert.equal(await remember.isChecked(), false);
  await page.locator('#login input[name=email]').fill(fixture.email);
  await page.locator('#login input[name=password]').fill(fixture.password);
  await remember.check();
  await page.locator('#login button[type=submit]').click();
  await page.locator('#account:not([hidden])').waitFor();
  const cookie = (await user.cookies()).find(c => c.name === "phara_session");
  assert.ok(cookie?.httpOnly);
  assert.ok(Math.abs(cookie.expires - Date.now() / 1000 - 7 * 86400) < 15);
  const reopened = await browser.newContext({ storageState: await user.storageState() });
  const resumed = await reopened.newPage();
  await resumed.goto(origin);
  await resumed.locator('#account:not([hidden])').waitFor();
  assert.equal(await resumed.locator('#account-email').textContent(), fixture.email);
} finally {
  await browser.close();
}
