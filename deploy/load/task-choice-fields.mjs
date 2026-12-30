import { assertFixedWorkspaceRecovery } from "./fixed-workspace-sql.mjs";
assertFixedWorkspaceRecovery();
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { spawnSync } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") {
  throw new Error("Choice field acceptance requires isolated CI");
}
await import("./task-field-settings-race.mjs");
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE,"utf8"));
const [author, peer] = fixture.users.filter(user => user.role === "editor" && user.space === 1);
const observer = fixture.users.find(user => user.role === "reader" && user.space === 1);
assert.ok(author && peer && observer);
const browser = await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
const base = origin + "/api/spaces/1/tasks";
const token = randomBytes(32).toString("base64url");
const digest = createHash("sha256").update(token).digest("hex");
const formSelector = "#task-field-form";
const listName = "CI Choice tags";
const employeeName = "CI Reviewing employee";
const flagName = "CI Approved flag";
const textName = "CI Field note";
function sql(statement) {
  const result = spawnSync("docker",["run","--rm","-i","--network","host","-e","PGPASSWORD=fixture",
    "postgres:17.12","psql","-XAtq","-h", "127.0.0.1", "-p", "55432", "-U", "phara", "-d", "phara","--set=ON_ERROR_STOP=1"],
    {input:statement,encoding:"utf8",timeout:15000});
  assert.equal(result.status,0,"fixture DB operation failed");
  return result.stdout.trim();
}
async function tasks(page) {
  await page.goto(origin + "/?space=1");
  await page.locator("#account").waitFor();
  await page.locator('button[data-view="tasks"]').click();
  await page.locator("#task-area").waitFor();
  await page.locator("#task-filters-panel > summary").click();
  const view = page.locator("#task-view-select");
  await page.locator("#task-view-select:enabled").waitFor();
  if (await view.inputValue() !== "0") {
    const [response] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith("/task-views/current") && r.request().method() === "PUT"),
      view.selectOption("0"),
    ]);
    assert.ok(response.ok());
    await page.locator("#task-view-select:enabled").waitFor();
  }
  await page.locator('[data-task-layout="table"]').click();
}
async function session(value) {
  const context = await browser.newContext();
  await context.addCookies([{url:origin,name:"phara_session",value,httpOnly:true,sameSite:"Strict"}]);
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  await tasks(page);
  return {context,page};
}
async function openFields(page) {
  if (!await page.locator("#task-admin").isVisible()) await page.locator("#task-admin-tab").click();
  for (const id of ["#task-field-settings"]) {
    if (!await page.locator(id).evaluate(node => node.open)) await page.locator(id + " > summary").click();
  }
  await page.locator(formSelector).waitFor();
}
async function saveField(page) {
  const form = page.locator(formSelector), select = page.locator("#task-field-select");
  const prior = await select.inputValue();
  const expected = {name:(await form.locator('[name="name"]').inputValue()).trim(),type:await form.locator('[name="type"]').inputValue()};
  const route=origin+"/api/spaces/1/task-fields"+(prior?"/"+prior:"");
  const [response]=await Promise.all([
    page.waitForResponse(r=>r.url()===route&&r.request().method()===(prior?"PUT":"POST")),
    form.locator('button[type="submit"]').click(),
  ]);
  assert.equal(response.status(),prior?200:201);
  const saved=await response.json(), id=saved.id;
  assert.ok(Number.isSafeInteger(id)&&id>0);
  assert.ok(Number.isSafeInteger(saved.version)&&saved.version>0);
  assert.equal(saved.name,expected.name);
  assert.equal(saved.type,expected.type);
  if(prior)assert.equal(id,Number(prior));
  await page.locator("#task-field-settings-message").filter({hasText:"Поле сохранено."}).waitFor();
  // The success message is set before the asynchronous task-page refresh has
  // finished. Wait for the real workspace operation, not a timing threshold.
  await page.locator("#task-admin-tab:enabled").waitFor();
  await form.locator('button[type="submit"]:enabled').waitFor();
  assert.equal(await select.inputValue(),String(id));
  const catalog=await page.request.get(base);
  assert.ok(catalog.ok());
  const definitions=await catalog.json();
  assert.equal(definitions.canManage,true);
  const persisted=definitions[saved.type+"Fields"].find(field=>field.id===id);
  assert.deepEqual(persisted,saved,"successful UI save must match the persisted field definition");
  return id;
}
async function createField(page,type,name,position,configure) {
  await openFields(page);
  const form = page.locator(formSelector);
  await page.locator("#task-field-select").selectOption("");
  await form.locator('[name="type"]').selectOption(type);
  await form.locator('[name="name"]').fill(name);
  await form.locator('[name="position"]').fill(String(position));
  if (configure) await configure(form);
  return await saveField(page);
}
function input(page,panel,id) {
  return page.locator("#task-" + panel + '-fields [data-field-id="' + id + '"]');
}
async function openCard(page,card) {
  await tasks(page);
  await page.locator("#task-filter-search input").fill(card.number);
  await page.locator("#task-filter-search button[type=submit]").click();
  await page.locator('#task-list tr[data-task-number="' + card.number + '"] button[aria-label]').click();
  await page.locator("#task-title").filter({hasText:card.title}).waitFor();
}
async function detail(page,card) {
  const response = await page.request.get(base + "/" + card.id);
  assert.ok(response.ok());
  return await response.json();
}
async function edit(page,card,status = 200,error) {
  const [response] = await Promise.all([
    page.waitForResponse(r => r.url() === base + "/" + card.id && r.request().method() === "PUT"),
    page.locator("#task-edit button[type=submit]").click(),
  ]);
  assert.equal(response.status(),status);
  if (error) assert.equal((await response.json()).error,error);
  if (status === 200) await page.locator("#task-edit-message").filter({hasText:"Карточка сохранена."}).waitFor();
}
async function grant(page,role) {
  const response = await page.request.put(origin + "/api/spaces/1/teams/1",{headers:{Origin:origin},data:{role}});
  assert.ok(response.ok());
}
function value(details,property,id) {
  return details[property].find(field => field.id === id)?.value;
}
let seeded = false, lowered = false, owner;
try {
  assert.equal(sql("SELECT count(*) FROM phara_team_members WHERE team_id=1 AND account_id=1"),"0");
  sql("INSERT INTO phara_team_members(team_id,account_id) VALUES(1,1); " +
    "INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES(decode('" + digest + "','hex'),1,now()+interval '1 hour',true)");
  seeded = true;
  owner = await session(token);
  const a = await session(author.token);
  const b = await session(peer.token);
  const list = await createField(owner.page,"list",listName,91,async form => {
    await form.locator('[name="multiple"]').check();
    const options = form.locator("#task-list-option-settings");
    for (const name of ["CI Alpha","CI Beta","CI Gamma"]) {
      await options.getByRole("button",{name:"Добавить вариант"}).click();
      await options.locator('[data-option-id] input').last().fill(name);
    }
  });
  const employee = await createField(owner.page,"employee",employeeName,92,async form => {
    await form.locator('[name="watch"]').check();
  });
  const flag = await createField(owner.page,"checkbox",flagName,93);
  const note = await createField(owner.page,"text",textName,94);
  await tasks(a.page);
  await a.page.locator("#task-create-open").click();
  await a.page.locator('#task-create input[name="title"]').fill("CI Choice field card");
  const createList = input(a.page,"create",list);
  await createList.selectOption([{label:"CI Alpha"},{label:"CI Beta"}]);
  const createEmployee = input(a.page,"create",employee);
  assert.equal(await createEmployee.locator("option").filter({hasText:observer.email.split("@")[0]}).count(),0);
  await createEmployee.selectOption({label:peer.email.split("@")[0]+" (@"+peer.email.split("@")[0]+")"});
  await input(a.page,"create",flag).selectOption("false");
  await input(a.page,"create",note).fill("  CI text field value  ");
  const [created] = await Promise.all([
    a.page.waitForResponse(r => r.url() === base && r.request().method() === "POST"),
    a.page.locator("#task-create button[type=submit]").click(),
  ]);
  assert.ok(created.ok());
  const card = await created.json();
  await a.page.locator("#task-title").filter({hasText:card.title}).waitFor();
  const original = await detail(a.page,card);
  assert.equal(value(original,"listValues",list).length,2);
  assert.equal(value(original,"employeeValues",employee).length,1);
  assert.equal(value(original,"checkboxValues",flag),"false");
  assert.equal(value(original,"textValues",note),"CI text field value");
  await a.page.locator("#task-field-values").filter({hasText:"CI Alpha, CI Beta"}).waitFor();
  await a.page.locator("#task-field-values").filter({hasText:peer.email.split("@")[0]}).waitFor();
  await openCard(b.page,card);
  await b.page.locator("#task-card-actions > summary").click();
  await b.page.locator("#task-watch").filter({hasText:"Наблюдаю через поле"}).waitFor();
  const followed = await detail(b.page,card);
  assert.ok(followed.watching && !followed.watchingManually);
  console.log("PASS owner creates list, employee, checkbox and text fields; browser keeps false and text values; only editors selectable and employee auto-watches");

  await owner.page.locator("#task-field-select").selectOption(String(list));
  const form = owner.page.locator(formSelector);
  await form.locator('[name="multiple"]').uncheck();
  // Select the option using its actual retained input value, not array order.
  const rows = form.locator("#task-list-option-settings [data-option-id]");
  const alphaId = await rows.evaluateAll(nodes => nodes.find(row => row.querySelector('input:not([type="checkbox"])').value === "CI Alpha")?.getAttribute("data-option-id"));
  assert.ok(alphaId);
  await form.locator('[data-option-id="' + alphaId + '"] input[type="checkbox"]').check();
  await saveField(owner.page);
  await openCard(a.page,card);
  await a.page.locator("#task-field-values").filter({hasText:"CI Alpha (исключён, замените)"}).waitFor();
  await a.page.locator("#task-edit-open").click();
  const listEdit = input(a.page,"edit",list);
  assert.ok(await listEdit.evaluate(node => node.multiple && node.selectedOptions.length === 2));
  await a.page.locator('#task-edit input[name="title"]').fill("CI Choice repair");
  await edit(a.page,card,400,"task-list-limit");
  assert.equal((await detail(a.page,card)).title,card.title);
  await listEdit.selectOption({label:"CI Alpha · Исключён"});
  await edit(a.page,card,400,"task-list-value");
  await listEdit.selectOption({label:"CI Beta"});
  assert.equal(await listEdit.locator("option").filter({hasText:"CI Alpha"}).count(),0);
  await a.page.locator('#task-edit select[name="assignee"]').selectOption({label:peer.email.split("@")[0]+" (@"+peer.email.split("@")[0]+")"});
  await edit(a.page,card);
  card.title = "CI Choice repair";
  await a.page.locator("#task-title").filter({hasText:card.title}).waitFor();
  const repaired = await detail(a.page,card);
  assert.equal(value(repaired,"listValues",list).length,1);
  assert.equal(repaired.assigneeId,value(repaired,"employeeValues",employee)[0]);
  console.log("PASS legacy multiple/excluded options remain visible, invalid saves rejected, user can select active replacement");

  lowered = true;
  await grant(owner.page,"reader");
  await openCard(b.page,card);
  await b.page.locator("#task-card-actions > summary").click();
  await b.page.locator("#task-watch").filter({hasText:"Наблюдать"}).waitFor();
  const revoked = await detail(b.page,card);
  assert.equal(value(revoked,"employeeValues",employee).length,0);
  assert.ok(!revoked.assigneeId && !revoked.watching && !revoked.watchingManually);
  assert.equal(await b.page.locator("#task-edit-open").isVisible(),false);
  assert.ok(revoked.history.some(entry => entry.employeeChanges?.some(change => change.reason === "edit-access-revoked")));
  await grant(owner.page,"editor");
  lowered = false;
  console.log("PASS role downgrade removes assignee, employee value and automatic observation, with change history and read-only browser");
  await owner.context.close();
  await a.context.close();
  await b.context.close();
} finally {
  if (lowered) await grant(owner.page,"editor");
  if (seeded) sql("DELETE FROM phara_web_sessions WHERE token_hash=decode('" + digest + "','hex'); DELETE FROM phara_team_members WHERE team_id=1 AND account_id=1;");
  await browser.close();
}
