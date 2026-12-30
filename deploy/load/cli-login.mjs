import assert from "node:assert/strict";
import { randomBytes } from "node:crypto";
import { spawn, spawnSync } from "node:child_process";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

// Use the real release binary and a temporary Linux Secret Service in CI only.
const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true" || !process.env.PHARA_CLI_BIN) {
  throw new Error("CLI login acceptance requires the isolated CI release and keyring");
}
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const editor = fixture.users.find(user => user.role === "editor" && user.space === 1);
assert.ok(editor);
const env = { ...process.env };
delete env.PHARA_TOKEN;
const binary = env.PHARA_CLI_BIN;
const browser = await chromium.launch({ executablePath: env.PHARA_LOAD_BROWSER, headless: true });

function cli(expected, ...args) {
  const result = spawnSync(binary, ["--server", origin, ...args], { env, encoding: "utf8", timeout: 15000 });
  assert.equal(result.status, expected, "CLI " + args[0] + " exit status: " + result.stderr);
  return result.stdout;
}

async function login(page) {
  const child = spawn(binary, ["--server", origin, "login", "--no-browser"], { env, stdio: ["ignore", "ignore", "pipe"] });
  let stderr = "";
  let onURL;
  const url = new Promise(resolve => { onURL = resolve; });
  child.stderr.setEncoding("utf8");
  child.stderr.on("data", chunk => {
    stderr += chunk;
    const line = stderr.split("\n").find(value => value.startsWith(origin + "/?") && value.includes("state="));
    if (line && stderr.endsWith("\n")) onURL(new URL(line.trim()));
  });
  const exit = new Promise(resolve => {
    child.once("error", () => resolve(-1));
    child.once("close", resolve);
  });
  let timer;
  try {
    const approval = await Promise.race([
      url,
      exit.then(() => { throw new Error("CLI exited before opening approval"); }),
      new Promise((_, reject) => { timer = setTimeout(() => reject(new Error("Missing CLI approval URL")), 15000); }),
    ]);
    assert.equal(approval.origin, origin);
    const callback = new URL(approval.searchParams.get("redirect_uri"));
    assert.equal(callback.hostname, "127.0.0.1");
    assert.equal(callback.pathname, "/callback");
    const invalid = new URL(callback);
    invalid.searchParams.set("code", randomBytes(32).toString("base64url"));
    invalid.searchParams.set("state", randomBytes(32).toString("base64url"));
    assert.equal((await fetch(invalid)).status, 400, "callback must reject a false state");
    await page.goto(approval.href);
    await page.locator("#cli-approve").waitFor();
    await Promise.all([
      page.waitForURL(value => value.origin === callback.origin && value.pathname === callback.pathname),
      page.locator("#cli-approve").click(),
    ]);
    assert.equal(await Promise.race([
      exit,
      new Promise(resolve => setTimeout(() => resolve(-1), 15000).unref()),
    ]), 0, "CLI login must save credentials in the temporary keyring");
  } finally {
    clearTimeout(timer);
    if (child.exitCode === null) child.kill();
    await exit;
  }
}

try {
  const context = await browser.newContext();
  await context.addCookies([{ url: origin, name: "phara_session", value: editor.token, httpOnly: true, sameSite: "Strict" }]);
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  await login(page);
  assert.equal(JSON.parse(cli(0, "doc", "get", "2", "--json")).id, 2);
  cli(4, "doc", "get", "8001", "--json");
  console.log("PASS browser approval, invalid callback state, system keyring and document scope");
  cli(0, "logout");
  cli(3, "doc", "get", "2", "--json");
  console.log("PASS logout revokes access and removes stored credentials");

  // Start at the app origin so its Strict session cookie accompanies approval.
  await page.goto(origin);
  await login(page);
  await page.goto(origin);
  await page.locator("#account:not([hidden])").waitFor();
  // The authenticated shell becomes visible before loadSpaces/loadSpace finish.
  // Wait for this fixture's real mounted editor space and canonical URL before
  // recording the view that Security must preserve (not the transient boot URL).
  const expectedWorkspaceURL=origin+"/?space="+editor.space;
  await page.waitForFunction(({space,url})=>location.href===url&&document.querySelector("#space-select")?.value===String(space)&&!document.querySelector("#active-space-name")?.hidden&&Number.isSafeInteger(history.state?.pharaWorkspaceAccount)&&history.state.pharaWorkspaceAccount>0,{space:editor.space,url:expectedWorkspaceURL}).catch(async error=>{console.error("authenticated workspace readiness",await page.evaluate(()=>({url:location.href,space:document.querySelector("#space-select")?.value,view:document.querySelector("#account")?.dataset.activeView,activeSpaceHidden:document.querySelector("#active-space-name")?.hidden,routeOwnerVerified:Number.isSafeInteger(history.state?.pharaWorkspaceAccount)&&history.state.pharaWorkspaceAccount>0})));throw error;});
  const accountURL=page.url(),accountView=await page.locator("#account").getAttribute("data-active-view");
  await page.locator("#personal-settings-button").click();
  const cliSettings=page.locator("#live-personal-settings");
  if(!await cliSettings.locator('[data-section="security"]').isVisible())await cliSettings.locator(".personal-settings-back").click();
  await cliSettings.locator('[data-section="security"]').click();await cliSettings.locator("#security-view:not([hidden])").waitFor();
  if(!await cliSettings.locator("#cli-connections").evaluate(el=>el.open))await cliSettings.locator("#cli-connections > summary").click();
  const revoke = page.locator("#cli-connection-list button");
  await revoke.waitFor();
  assert.equal(await revoke.count(), 1);
  await revoke.click();
  await page.locator("#cli-connection-list").getByRole("button", {name:"Отмена",exact:true}).click();
  assert.equal(JSON.parse(cli(0, "doc", "get", "2", "--json")).id, 2);
  await cliSettings.locator(".personal-settings-back").click();if(await cliSettings.isVisible())await cliSettings.locator(".personal-settings-back").click();await cliSettings.waitFor({state:"hidden"});
  await page.locator("#personal-settings-button").click();
  const security=page.locator("#live-personal-settings");
  await security.locator('[data-section="security"]').click();
  await security.locator("#cli-connection-list").getByRole("button",{name:"Отозвать подключение",exact:true}).click();
  await security.locator("#cli-connection-list").getByRole("button",{name:"Подтвердить отзыв",exact:true}).click();
  await page.locator("#cli-connections-status").filter({ hasText: "Активных подключений нет." }).waitFor();
  cli(3, "doc", "get", "2", "--json");
  await security.locator(".personal-settings-back").click();await security.waitFor({state:"hidden"});
  await page.locator("#account:not([hidden])").waitFor();
  assert.equal(page.url(),accountURL,"Security must not navigate away from the original authenticated view");
  assert.equal(await page.locator("#account").getAttribute("data-active-view"),accountView);
  assert.equal(await page.locator("#account-settings-view").isVisible(),false);
  console.log("PASS browser revocation disables the stored credential without signing out the web user");
  await context.close();
} finally {
  await browser.close();
}
