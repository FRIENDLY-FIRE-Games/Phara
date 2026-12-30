import { assertFixedWorkspaceRecovery } from "./fixed-workspace-sql.mjs";
assertFixedWorkspaceRecovery();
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
    "postgres:17.12", "psql", "-XAtq", "-h", "127.0.0.1", "-p", "55432", "-U", "phara", "-d", "phara", "--set=ON_ERROR_STOP=1"],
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
async function openServiceAccounts(page) {
  if(!await page.locator("#system-console-view").isVisible()){await page.locator("#services-launcher-button").click();await page.locator('[data-service="system-console"]').click();}await page.locator("#system-console-view:not([hidden])").waitFor();
  await page.locator('[data-console-section="service-accounts"]').click();
  await page.locator("#service-accounts[open]").waitFor();
}
async function openSpaceSettings(page) {
  if (await page.locator("#system-console-view").isVisible()) {
    await page.locator(".console-back").click();
    await page.locator('[data-service="workspace"]').click();await page.locator('[data-directory-space="2"]').click();await page.waitForFunction(()=>document.querySelector("#space-select").value==="2");
  } else {
    await page.locator('button[data-view="overview"]').click();
  }
  await page.locator('#overview-view [data-open-view="settings"]').click();
  await page.locator("#space-settings").waitFor();
  if (!await page.locator("#space-service-access").evaluate(details => details.open)) {
    await page.locator("#space-service-access > summary").click();
  }
}
async function issue(page, row) {
  await openServiceAccounts(page);
  await row.getByRole("button",{name:"Выпустить токен",exact:true}).click();
  const field = page.locator("#service-token code");
  await field.waitFor();
  await page.waitForFunction(() => /^[A-Za-z0-9_-]{43}$/.test(document.querySelector("#service-token code")?.textContent ?? ""));
  return await field.innerText();
}
async function grant(page, role) {
  await openSpaceSettings(page);
  const row = page.locator("#space-service-list li").filter({hasText:name});
  await row.waitFor();
  await row.locator("select").selectOption(role);
  await row.getByRole("button",{name:"Сохранить доступ"}).click();
  await page.locator("#space-service-status").filter({hasText:"Доступ сохранён."}).waitFor();
}
async function revoke(page, row) {
  await openServiceAccounts(page);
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
  await page.locator("#space-switcher-toggle").click();
  await page.locator("#all-spaces").click();
  await page.locator("#space-create-surface:not([hidden]) #create-space:not([hidden])").waitFor();
  // The actual admin browser can choose a preset or enter one custom emoji. Readers see the same icon.
  const emojiEdit=page.locator('[data-space-emoji="2"]');
  const originalEmoji=(await read(page,"/api/spaces/2")).emoji;
  try {
    await emojiEdit.click();
    await page.locator('#space-emoji-presets button').filter({hasText:"🚀"}).click();
    await page.locator('#space-emoji-form button[type=submit]').click();
    await page.locator('#space-emoji-dialog').waitFor({state:"hidden"});
    assert.equal((await read(a.page,"/api/spaces/2")).emoji,"🚀");
    await emojiEdit.click();
    await page.locator('#space-emoji-input').fill("🦊");
    await page.locator('#space-emoji-form button[type=submit]').click();
    await page.locator('#space-emoji-dialog').waitFor({state:"hidden"});
    assert.equal(await emojiEdit.innerText(),"🦊");
    assert.equal((await read(a.page,"/api/spaces/2")).emoji,"🦊");
    await page.locator('[data-directory-space="2"]').click();
    await page.locator('#current-space-emoji').filter({hasText:"🦊"}).waitFor();
    await page.locator('#space-switcher-toggle').click();
    assert.equal(await page.locator('[data-recent-space="2"] .space-emoji').innerText(),"🦊");
    await page.locator('#all-spaces').click();
    await emojiEdit.click();
    await page.locator('#space-emoji-reset').click();
    await page.locator('#space-emoji-form button[type=submit]').click();
    await page.locator('#space-emoji-dialog').waitFor({state:"hidden"});
    assert.equal((await read(a.page,"/api/spaces/2")).emoji,"");
    console.log("PASS preset and custom space emoji persist and display in recent switcher; reset works");
  } finally {
    await page.request.put(origin+"/api/spaces/2/emoji",{headers:{Origin:origin},data:{emoji:originalEmoji}});
  }
  await page.locator('[data-directory-space="2"]').click();
  await page.waitForFunction(() => document.querySelector("#space-select").value === "2");
  await openServiceAccounts(page);
  await page.locator("#admin-settings").waitFor();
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
  await grant(page, "reader");
  const baseline = cli(token, 0, ["doc","get","2002","--json"]);
  assert.equal(baseline.id, 2002);
  cli(token, 4, ["doc","save","2002","--draft","--version",baseline.version,"--file","-","--json"], baseline.markdown);
  cli(token, 4, ["doc","get","2","--json"]);
  assert.equal(cli(token,0,["task","get","2002","--json"]).id,2002);
  cli(token,4,["task","get","2","--json"]);
  cli(token,4,["task","create","--space","2","--file","-","--key","ci-forbidden-reader"],JSON.stringify({title:"CI forbidden reader create"}));
  console.log("PASS real browser credential issue, no implicit access, per-space reader grant and write denial");

  await grant(page, "editor");
  const draft = cli(token, 0, ["doc","get","2002","--draft","--json"]);
  const marker = "CIServicePublishedMarker";
  const saved = cli(token, 0, ["doc","save","2002","--draft","--version",draft.version,"--file","-","--json"],
    draft.markdown + "\n\n" + marker + "\n");
  cli(token, 0, ["doc","publish","2002","--version",saved.version,"--json"]);
  await a.page.goto(origin + "/?space=2&document=2002");
  await a.page.locator("#document-editor .tiptap").filter({hasText:marker}).waitFor();
  // Service credentials use the same actual task commands that external agents run.
  const taskTitle = "CI external service task";
  const request = JSON.stringify({title:taskTitle,description:"Initial service task"});
  const createArgs = ["task","create","--space","2","--file","-","--key","ci-service-task-create"];
  const task = cli(token,0,createArgs,request);
  assert.equal(cli(token,0,createArgs,request).id,task.id,"retrying the same key must not create another task");
  const taskID = String(task.id);
  assert.ok(task.number.startsWith("LOAD2-"));
  const search = cli(token,0,["task","search",task.number,"--space","2","--json"]);
  assert.ok(search.results.some(hit => hit.taskId === task.id));
  const updated = cli(token,0,["task","update",taskID,"--version",String(task.version),"--file","-"],
    JSON.stringify({description:"Updated from real external CLI"}));
  cli(token,5,["task","update",taskID,"--version",String(task.version),"--file","-"],
    JSON.stringify({description:"Stale change must not persist"}));
  const nextStatus = sql("SELECT id FROM phara_task_statuses WHERE space_id=2 AND position=2");
  const transitioned = cli(token,0,["task","transition",taskID,"--version",String(updated.version),"--to",nextStatus]);
  assert.equal(String(transitioned.statusId),nextStatus);
  cli(token,0,["task","link",taskID,"--version",String(transitioned.version),"--document","2002"]);
  const taskDetail = cli(token,0,["task","get",taskID,"--json"]);
  assert.equal(taskDetail.description,"Updated from real external CLI");
  await a.page.locator('button[data-view="tasks"]').click();
  await a.page.locator("#task-area").waitFor();
  await a.page.locator('[data-task-layout="table"]').click();
  await a.page.locator("#task-filter-search input").fill(task.number);
  await a.page.locator("#task-filter-search button[type=submit]").click();
  await a.page.locator('#task-list tr[data-task-number="' + task.number + '"] button[aria-label]').click();
  await a.page.locator("#task-title").filter({hasText:taskTitle}).waitFor();
  await a.page.locator("#task-description").filter({hasText:"Updated from real external CLI"}).waitFor();
  await a.page.locator("#task-meta").filter({hasText:"В работе"}).waitFor();
  await a.page.locator("#task-document-list").filter({hasText:"Документ нагрузки 02002"}).waitFor();
  console.log("PASS real service task CLI read/search/create/idempotent retry/update/stale rejection/transition/link visible in Chromium");
  await revoke(page,row);
  cli(token,3,["doc","get","2002","--json"]);
  cli(token,3,["task","get",taskID,"--json"]);
  await grant(page,"");
  const replacement = await issue(page,row);
  cli(replacement,4,["doc","get","2002","--json"]);
  cli(replacement,4,["task","get",taskID,"--json"]);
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
