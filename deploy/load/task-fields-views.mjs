import { assertFixedWorkspaceRecovery } from "./fixed-workspace-sql.mjs";
assertFixedWorkspaceRecovery();
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { spawnSync } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") {
  throw new Error("Task fields and views acceptance requires isolated CI");
}
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const author = fixture.users.find(user => user.role === "editor" && user.space === 1);
const reader = fixture.users.filter(user => user.role === "reader" && user.space === 1)[1];
assert.ok(author && reader);
const browser = await chromium.launch({ executablePath: process.env.PHARA_LOAD_BROWSER, headless: true });
const base = origin + "/api/spaces/1/tasks";
const fieldName = "CI Risk Score";
const personalName = "CI filtered personal view";
const sharedName = "CI default shared board";
const token = randomBytes(32).toString("base64url");
const digest = createHash("sha256").update(token).digest("hex");
function sql(statement) {
  const result = spawnSync("docker", ["run", "--rm", "-i", "--network", "host", "-e", "PGPASSWORD=fixture",
    "postgres:17.12", "psql", "-XAtq", "-h", "127.0.0.1", "-p", "55432", "-U", "phara", "-d", "phara", "--set=ON_ERROR_STOP=1"],
    { input: statement, encoding: "utf8", timeout: 15000 });
  assert.equal(result.status, 0, "fixture DB operation failed");
  return result.stdout.trim();
}
async function session(user) {
  const context = await browser.newContext();
  await context.addCookies([{ url: origin, name: "phara_session", value: user.token, httpOnly: true, sameSite: "Strict" }]);
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  await tasks(page);
  return { context, page };
}
async function tasks(page) {
  await page.goto(origin + "/?space=1");
  await page.locator("#account").waitFor();
  await page.locator('button[data-view="tasks"]').click();
  await page.locator("#task-area").waitFor();
}
async function openFields(page) {
  if (!await page.locator("#task-admin").isVisible()) await page.locator("#task-admin-tab").click();
  if (!await page.locator("#task-field-settings").evaluate(node => node.open)) await page.locator("#task-field-settings > summary").click();
  await page.locator("#task-field-form").waitFor();
}
async function saveField(page) {
  await page.locator("#task-field-form button[type=submit]").click();
  await page.locator("#task-field-settings-message").filter({ hasText: "Поле сохранено." }).waitFor();
}
async function create(page, title, value) {
  await page.locator("#task-create-open").click();
  await page.locator("#task-create input[name=title]").fill(title);
  if (value !== undefined) await page.locator("#task-create-fields").getByLabel(fieldName, { exact:false }).fill(value);
  const [response] = await Promise.all([
    page.waitForResponse(r => r.url() === base && r.request().method() === "POST"),
    page.locator("#task-create button[type=submit]").click(),
  ]);
  assert.ok(response.ok());
  const card = await response.json();
  await page.locator("#task-title").filter({ hasText: title }).waitFor();
  await page.locator("#task-card-back").click();
  return card;
}
async function openCard(page, card) {
  await page.locator('[data-task-layout="table"]').click();
  await page.locator("#task-filter-search input").fill(card.number);
  await page.locator("#task-filter-search button[type=submit]").click();
  await page.locator('#task-list tr[data-task-number="' + card.number + '"] button[aria-label]').click();
  await page.locator("#task-title").filter({ hasText: card.title }).waitFor();
}
async function openViewSettings(page) {
  if (!await page.locator("#task-filters-panel").evaluate(node => node.open)) await page.locator("#task-filters-panel > summary").click();
  if (!await page.locator("#task-view-settings").evaluate(node => node.open)) await page.locator("#task-view-settings > summary").click();
}
async function saveView(page, name, shared) {
  await openViewSettings(page);
  await page.locator("#task-view-create input[name=name]").fill(name);
  if (shared) await page.locator("#task-view-create select[name=scope]").selectOption("shared");
  await page.locator("#task-view-create button[type=submit]").click();
  await page.locator("#task-view-message").filter({ hasText: "Вид сохранён." }).waitFor();
  const id = await page.locator("#task-view-select").inputValue();
  assert.notEqual(id, "0");
  return id;
}
async function openFilters(page) {
  if (!await page.locator("#task-filters-panel").evaluate(node => node.open)) await page.locator("#task-filters-panel > summary").click();
  if (!await page.locator("#task-field-filters").evaluate(node => node.open)) await page.locator("#task-field-filters > summary").click();
}
async function selectedView(page, id) {
  await page.waitForFunction(value => document.querySelector("#task-view-select")?.value === String(value), id);
}
function row(page, card) { return page.locator('#task-list tr[data-task-number="' + card.number + '"]'); }
async function cachedTaskLayout(page,viewId,viewVersion,layout){
  await page.waitForFunction(({viewId,viewVersion,layout})=>Object.keys(sessionStorage).some(key=>{
    if(!key.startsWith("phara:workspace:v1:")||!key.includes(":account:"))return false;
    try{const task=JSON.parse(sessionStorage.getItem(key))?.tasks;return task?.viewId===viewId&&task?.viewVersion===viewVersion&&task?.layout===layout;}catch{return false;}
  }),{viewId:Number(viewId),viewVersion,layout});
}

let ownerMember = false;
try {
  assert.equal(sql("SELECT count(*) FROM phara_team_members WHERE team_id=1 AND account_id=1"), "0");
  sql("INSERT INTO phara_team_members(team_id,account_id) VALUES (1,1); " +
    "INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES (decode('" + digest + "','hex'),1,now()+interval '1 hour',true)");
  ownerMember = true;
  const owner = await session({ token });
  const a = await session(author);
  await openFields(owner.page);
  assert.equal(await owner.page.locator("#task-admin-tab").getAttribute("aria-pressed"), "true");
  assert.equal(await owner.page.locator("#task-contextual-toolbar").isVisible(), false);
  assert.equal(await a.page.locator("#task-admin-tab").isVisible(), false);
  const fieldForm = owner.page.locator("#task-field-form");
  await owner.page.locator("#task-field-select").selectOption("");
  await fieldForm.locator('[name="type"]').selectOption("number");
  await fieldForm.locator('[name="name"]').fill(fieldName);
  await fieldForm.locator('[name="position"]').fill("99");
  await saveField(owner.page);
  const fieldID = await owner.page.locator("#task-field-select").inputValue();
  assert.ok(Number(fieldID) > 0);
  await tasks(a.page);
  const high = await create(a.page, "CI High Risk Task", "7");
  const blank = await create(a.page, "CI Unfilled Risk Task");
  await fieldForm.locator('[name="required"]').check();
  await saveField(owner.page);
  await fieldForm.locator('[name="hidden"]').check();
  await fieldForm.locator('button[type="submit"]').click();
  await owner.page.locator("#task-field-settings-message").filter({ hasText: "Чтобы скрыть поле, снимите обязательность" }).waitFor();
  await fieldForm.locator('[name="hidden"]').uncheck();
  await tasks(a.page);
  await openCard(a.page, blank);
  await a.page.locator("#task-edit-open").click();
  const required = a.page.locator("#task-edit-fields").getByLabel(fieldName, { exact:false });
  assert.equal(await required.inputValue(), "");
  assert.equal(await required.getAttribute("required"), "");
  await required.fill("3");
  await a.page.locator("#task-edit button[type=submit]").click();
  await a.page.locator("#task-field-values").filter({ hasText: "3" }).waitFor();
  await a.page.locator("#task-card-back").click();
  await fieldForm.locator('[name="required"]').uncheck();
  await saveField(owner.page);
  console.log("PASS owner field configuration, required legacy empty value, mandatory field cannot be hidden");

  // Save a personal filter with an exact real field and a customized layout.
  await tasks(a.page);
  await a.page.locator('[data-task-layout="table"]').click();
  await openFilters(a.page);
  const filter = a.page.locator("#task-field-filters form");
  await filter.locator('[name="field"]').selectOption(fieldID);
  await filter.locator('[name="operator"]').selectOption("gte");
  await filter.locator("[data-filter-value] input").fill("7");
  await filter.locator('button[type="submit"]').click();
  await row(a.page, high).waitFor();
  await row(a.page, blank).waitFor({ state: "detached" });
  await openViewSettings(a.page);
  await a.page.locator('#task-view-columns input[value="assignee"]').uncheck();
  const personal = await saveView(a.page, personalName, false);
  await tasks(a.page);
  await selectedView(a.page, personal);
  await row(a.page, high).waitFor();
  assert.equal(await row(a.page, blank).count(), 0);
  assert.equal(await a.page.locator('#task-table th[data-task-column="assignee"]').isVisible(), false);
  await a.page.locator('[data-task-layout="board"]').click();
  await a.page.locator("#task-board .task-board-card").filter({ hasText: high.number }).waitFor();
  assert.equal(await a.page.locator("#task-board .task-board-card").filter({ hasText: blank.number }).count(), 0);
  // Hold the catalog response until the parallel task list request has started.
  // Refresh must keep unsaved layout and the selected view's filtered cards.
  let releaseCatalog;
  const listStarted = new Promise(resolve => { releaseCatalog = resolve; });
  const waitForList = request => {
    if (new URL(request.url()).pathname === "/api/spaces/1/tasks" && request.method() === "GET") releaseCatalog();
  };
  const catalogRoute = origin + "/api/spaces/1/task-views";
  await a.page.route(catalogRoute, async route => { await listStarted; await route.continue(); });
  a.page.on("request", waitForList);
  try {
    await a.page.locator("#task-refresh").click();
    let timer;
    try {
      await Promise.race([listStarted, new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error("Task list refresh did not start in parallel")), 5000);
      })]);
    } finally { clearTimeout(timer); }
    await a.page.locator("#task-refresh:not(:disabled)").waitFor();
    await a.page.locator("#task-board .task-board-card").filter({ hasText: high.number }).waitFor();
    assert.equal(await a.page.locator("#task-board .task-board-card").filter({ hasText: blank.number }).count(), 0);
    await selectedView(a.page, personal);
  } finally {
    releaseCatalog();
    a.page.off("request", waitForList);
    await a.page.unroute(catalogRoute);
  }
  console.log("PASS personal view returns in new visit, filtered table and board use the same cards; refresh loads list and catalog concurrently");

  // Archive a field used by the saved filter: it remains in the view but suspends selection.
  await fieldForm.locator('[name="archived"]').check();
  await saveField(owner.page);
  await tasks(a.page);
  await selectedView(a.page, personal);
  await openFilters(a.page);
  await a.page.locator("#task-field-filters [data-filter-warning]").filter({ hasText: "Выборка приостановлена" }).waitFor();
  await a.page.locator("#task-field-filters ul li").filter({ hasText: fieldName + "»" }).waitFor();
  assert.equal(await a.page.locator("#task-list tr").count(), 0);
  await fieldForm.locator('[name="archived"]').uncheck();
  await saveField(owner.page);
  await tasks(a.page);
  await selectedView(a.page, personal);
  // Re-entry restores the last unsaved Board presentation, while the saved
  // personal view still owns the filter and columns.
  await a.page.locator('[data-task-layout="board"][aria-pressed="true"]').waitFor();
  await a.page.locator("#task-board .task-board-card").filter({ hasText: high.number }).waitFor();
  assert.equal(await a.page.locator("#task-board .task-board-card").filter({ hasText: blank.number }).count(),0);
  // Simulate a saved-preset edit and selection from another tab by updating
  // the server catalog without modifying the live tab's cached Board state.
  const previousCatalog = await (await a.page.request.get(catalogRoute)).json();
  const previousView = previousCatalog.views.find(view=>String(view.id)===personal);
  assert.equal(previousView.settings.layout,"table");
  await cachedTaskLayout(a.page,personal,previousView.version,"board");
  const changed = await a.page.request.put(catalogRoute+"/"+personal,{headers:{Origin:origin},data:{name:previousView.name,version:previousView.version,settings:previousView.settings}});
  assert.ok(changed.ok());
  const changedCatalog=await changed.json();
  assert.equal(changedCatalog.views.find(view=>String(view.id)===personal).version,previousView.version+1);
  await tasks(a.page);
  await selectedView(a.page,personal);
  await a.page.locator('[data-task-layout="table"][aria-pressed="true"]').waitFor();
  await row(a.page,high).waitFor();
  await row(a.page,blank).waitFor({state:"detached"});
  await cachedTaskLayout(a.page,personal,previousView.version+1,"table");
  assert.equal(await row(a.page,blank).count(),0);
  await a.page.locator('[data-task-layout="board"]').click();
  await a.page.locator("#task-board .task-board-card").filter({hasText:high.number}).waitFor();
  await cachedTaskLayout(a.page,personal,previousView.version+1,"board");
  const changedSelection=await a.page.request.put(catalogRoute+"/current",{headers:{Origin:origin},data:{id:0}});
  assert.ok(changedSelection.ok());
  await tasks(a.page);
  await selectedView(a.page,"0");
  await a.page.locator('[data-task-layout="table"][aria-pressed="true"]').waitFor();
  await cachedTaskLayout(a.page,0,0,"table");
  // An explicit choice of a saved view still applies its stored layout and filter.
  if (!await a.page.locator("#task-filters-panel").evaluate(node=>node.open)) await a.page.locator("#task-filters-panel > summary").click();
  await a.page.locator("#task-view-select:not(:disabled)").waitFor();
  await a.page.locator("#task-view-select").selectOption(personal);
  await selectedView(a.page, personal);
  await a.page.locator("#task-view-select:not(:disabled)").waitFor();
  await a.page.locator('[data-task-layout="table"][aria-pressed="true"]').waitFor();
  await row(a.page, high).waitFor();
  await row(a.page,blank).waitFor({state:"detached"});
  assert.equal(await row(a.page, blank).count(), 0);
  await openCard(a.page, high);
  await a.page.locator("#task-field-values").filter({ hasText: fieldName }).filter({ hasText: "7" }).waitFor();
  await a.page.locator("#task-card-back").click();
  console.log("PASS archived field preserves saved filter and previous values; restoration revives the view");

  // Owner chooses a shared board by default; a different reader cannot see the personal view.
  await owner.page.locator('[data-task-layout="board"]').click();
  const shared = await saveView(owner.page, sharedName, true);
  await openViewSettings(owner.page);
  await owner.page.locator("#task-view-default").click();
  await owner.page.locator("#task-view-message").filter({ hasText: "Общий вид по умолчанию выбран." }).waitFor();
  const r = await session(reader);
  await selectedView(r.page, shared);
  await r.page.locator('[data-task-layout="board"][aria-pressed="true"]').waitFor();
  assert.equal(await r.page.locator("#task-view-select option").filter({ hasText: personalName }).count(), 0);
  console.log("PASS new reader starts in shared default board and cannot see another person's private view");

  // Return isolated fixture defaults before other acceptance scripts.
  if (!await owner.page.locator("#task-filters-panel").evaluate(node => node.open)) await owner.page.locator("#task-filters-panel > summary").click();
  await owner.page.locator("#task-view-select").selectOption("0");
  await openViewSettings(owner.page);
  await owner.page.locator("#task-view-default").click();
  await owner.page.locator("#task-view-message").filter({ hasText: "Общий вид по умолчанию выбран." }).waitFor();
  await owner.page.locator("#task-view-select").selectOption(shared);
  await openViewSettings(owner.page);
  owner.page.once("dialog", dialog => dialog.accept());
  await owner.page.locator("#task-view-delete").click();
  await owner.page.locator("#task-view-message").filter({ hasText: "Вид удалён." }).waitFor();
  await a.context.close();
  await r.context.close();
  await owner.context.close();
} finally {
  if (ownerMember) sql("DELETE FROM phara_web_sessions WHERE token_hash=decode('" + digest + "','hex'); DELETE FROM phara_team_members WHERE team_id=1 AND account_id=1;");
  await browser.close();
}
