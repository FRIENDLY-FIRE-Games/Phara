import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { spawnSync } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") {
  throw new Error("Service credential acceptance requires isolated CI");
}
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const editor = fixture.users.find(user => user.role === "editor" && user.space === 2);
assert.ok(editor);
const name = "CI external service account";
const adminToken = randomBytes(32).toString("base64url");
const digest = createHash("sha256").update(adminToken).digest("hex");
const browser = await chromium.launch({ executablePath: process.env.PHARA_LOAD_BROWSER, headless: true });
function sql(statement) {
  const result = spawnSync("docker", ["run", "--rm", "-i", "--network", "host", "-e", "PGPASSWORD=fixture",
    "postgres:17.12", "psql", "-XAtq", "-h", "127.0.0.1", "-U", "phara", "-d", "phara_load_fixture", "--set=ON_ERROR_STOP=1"],
    { input:statement, encoding:"utf8", timeout:15000 });
  assert.equal(result.status, 0, "fixture DB operation failed");
  return result.stdout.trim();
}
function cli(token, status, args, input) {
  const result = spawnSync("docker", ["exec", "-i", "-e", "PHARA_TOKEN", "-e", "PHARA_URL=" + origin,
    "phara-workspace-ci", "/usr/local/bin/phara", ...args],
    { input, env:{...process.env, PHARA_TOKEN:token}, encoding:"utf8", timeout:20000 });
  assert.equal(result.status, status, "real CLI " + args[1] + " exit status");
  return result.stdout.trim() ? JSON.parse(result.stdout) : undefined;
}
async function session(token) {
  const context = await browser.newContext();
  await context.addCookies([{ url:origin, name:"phara_session", value:token, httpOnly:true, sameSite:"Strict" }]);
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  return { context, page };
}
async function issue(page, row) {
  await row.getByRole("button",{name:"Выпустить токен",exact:true}).click();
  const field = page.locator("#service-token code");
  await field.waitFor();
  await page.waitForFunction(() => /^[A-Za-z0-9_-]{43}$/.test(document.querySelector("#service-token code")?.textContent ?? ""));
  return await field.innerText();
}
async function grant(page, role) {
  const row = page.locator("#space-service-list li").filter({hasText:name});
  await row.waitFor();
  await row.locator("select").selectOption(role);
  await row.getByRole("button",{name:"Сохранить доступ"}).click();
  await page.locator("#space-service-status").filter({hasText:"Доступ сохранён."}).waitFor();
}
async function revoke(page, row) {
  await row.getByRole("button",{name:/Отозвать токен №/}).click();
  await page.locator("#service-token").waitFor({state:"hidden"});
  await row.getByRole("button",{name:/Отозвать токен №/}).waitFor({state:"detached"});
}
async function read(page, path) {
  const response = await page.request.get(origin + path);
  assert.ok(response.ok());
  return await response.json();
}
let seeded = false;
try {
  assert.equal(sql("SELECT is_first_admin FROM phara_accounts WHERE id=1"), "f");
  sql("UPDATE phara_accounts SET is_first_admin=true WHERE id=1; INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES(decode('" + digest + "','hex'),1,now()+interval '1 hour',true)");
  seeded = true;
  const admin = await session(adminToken);
  const a = await session(editor.token);
  const page = admin.page;
  await page.goto(origin + "/");
  await page.locator("#account").waitFor();
  await page.locator("#space-select").selectOption("2");
  await page.getByRole("button",{name:"Настройки",exact:true}).click();
  await page.locator("#admin-settings").waitFor();
  await page.locator("#service-accounts > summary").click();
  await page.locator('#create-service-account input[name="name"]').fill(name);
  const [created] = await Promise.all([
    page.waitForResponse(response => response.url() === origin + "/api/auth/service-accounts" && response.request().method() === "POST"),
    page.locator("#create-service-account button[type=submit]").click(),
  ]);
  assert.ok(created.ok());
  const account = await created.json();
  const row = page.locator("#service-account-list li").filter({hasText:name});
  await row.waitFor();
  const token = await issue(page, row);
  cli(token, 4, ["doc","get","2002","--json"]);
  await page.locator("#space-service-access > summary").click();
  await grant(page, "reader");
  const baseline = cli(token, 0, ["doc","get","2002","--json"]);
  assert.equal(baseline.id, 2002);
  cli(token, 4, ["doc","save","2002","--draft","--version",baseline.version,"--file","-","--json"], baseline.markdown);
  cli(token, 4, ["doc","get","2","--json"]);
  console.log("PASS real browser credential issue, no implicit access, per-space reader grant and write denial");

  await grant(page, "editor");
  const draft = cli(token, 0, ["doc","get","2002","--draft","--json"]);
  const marker = "CIServicePublishedMarker";
  const saved = cli(token, 0, ["doc","save","2002","--draft","--version",draft.version,"--file","-","--json"],
    draft.markdown + "\n\n" + marker + "\n");
  cli(token, 0, ["doc","publish","2002","--version",saved.version,"--json"]);
  await a.page.goto(origin + "/?space=2&document=2002");
  await a.page.locator("#document-editor .tiptap").filter({hasText:marker}).waitFor();
  await revoke(page,row);
  cli(token,3,["doc","get","2002","--json"]);
  await grant(page,"");
  const replacement = await issue(page,row);
  cli(replacement,4,["doc","get","2002","--json"]);
  await revoke(page,row);
  const server = await read(page,"/api/audit");
  for (const action of ["service.create","service.credential.issue","service.credential.revoke"]) {
    assert.ok(server.events.some(event => event.action === action && event.objectId === account.id), action);
  }
  const space = await read(page,"/api/spaces/2/audit");
  for (const action of ["space.service.grant","space.service.revoke"]) {
    assert.ok(space.events.some(event => event.action === action), action);
  }
  console.log("PASS editor service publishes actual document, browser token revocation, replacement token cannot bypass grant, audit records service actions");
  await a.context.close();
  await admin.context.close();
} finally {
  if (seeded) sql("DELETE FROM phara_web_sessions WHERE token_hash=decode('" + digest + "','hex'); UPDATE phara_accounts SET is_first_admin=false WHERE id=1;");
  await browser.close();
}
