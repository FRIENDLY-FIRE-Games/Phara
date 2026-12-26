import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") {
  throw new Error("Bulk task acceptance requires isolated CI");
}
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const author = fixture.users.find(user => user.role === "editor" && user.space === 1);
const reader = fixture.users.find(user => user.role === "reader" && user.space === 1);
assert.ok(author && reader);
const browser = await chromium.launch({ executablePath: process.env.PHARA_LOAD_BROWSER, headless: true });
const base = origin + "/api/spaces/1/tasks";
const title = "BulkResumeAcceptance";

async function session(user) {
  const context = await browser.newContext();
  await context.addCookies([{ url: origin, name: "phara_session", value: user.token, httpOnly: true, sameSite: "Strict" }]);
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  await page.goto(origin + "/?space=1");
  await page.locator("#account").waitFor();
  await page.locator('button[data-view="tasks"]').click();
  await page.locator("#task-area").waitFor();
  await page.locator('[data-task-layout="table"]').click();
  return { context, page };
}
async function create(page, name) {
  await page.locator("#task-create-open").click();
  await page.locator("#task-create input[name=title]").fill(name);
  const [response] = await Promise.all([
    page.waitForResponse(r => r.url() === base && r.request().method() === "POST"),
    page.locator("#task-create button[type=submit]").click(),
  ]);
  assert.ok(response.ok());
  const card = await response.json();
  await page.locator("#task-title").filter({ hasText: name }).waitFor();
  const number = (await page.locator("#task-number").innerText()).match(/LOAD1-\d+/)?.[0];
  assert.ok(number);
  await page.locator("#task-card-back").click();
  return { id: card.id, number };
}
async function search(page, query) {
  await page.locator("#task-filter-search input").fill(query);
  await page.locator("#task-filter-search button[type=submit]").click();
}
async function get(page, path) {
  const response = await page.request.get(base + path);
  assert.ok(response.ok());
  return await response.json();
}
async function openBulk(page) {
  await page.locator("#task-bulk").waitFor();
  if (!await page.locator("#task-bulk").evaluate(node => node.open)) await page.locator("#task-bulk > summary").click();
}
async function status(page, id) {
  return (await get(page, "/" + id)).statusId;
}
async function preview(page) {
  await page.locator("#task-bulk-form button[type=submit]").click();
  await page.locator("#task-bulk-preview").waitFor();
}

try {
  let a = await session(author);
  const r = await session(reader);
  const cards = [];
  for (const suffix of ["One", "Two", "Three"]) cards.push(await create(a.page, title + " " + suffix));
  const other = await create(a.page, "UnrelatedBulkControl");
  const original = await status(a.page, cards[0].id);
  assert.equal(await status(a.page, other.id), original);
  // The new cards are already visible before the search response. Hold that
  // response to ensure the old filter cannot be selected for a bulk operation.
  let releaseFilter, filterStarted;
  const filterGate = new Promise(resolve => { releaseFilter = resolve; });
  const filterPending = new Promise(resolve => { filterStarted = resolve; });
  const filterRoute = url => url.pathname === "/api/spaces/1/tasks" && url.searchParams.get("q") === title;
  await a.page.route(filterRoute, async intercepted => {
    filterStarted();
    await filterGate;
    await intercepted.continue();
  });
  await search(a.page, title);
  try {
    await Promise.race([filterPending, new Promise((_,reject)=>setTimeout(()=>reject(new Error("task filter request not started")),10000).unref())]);
    assert.ok(await a.page.locator("#task-bulk-select-all").isDisabled(), "bulk selection must be disabled until the new filter is applied");
  } finally { releaseFilter(); }
  await a.page.locator("#task-bulk-select-all:enabled").waitFor();
  await a.page.unroute(filterRoute);
  assert.equal(await a.page.locator("#task-list tr[data-task-number]").count(),3);
  for (const card of cards) await a.page.locator('#task-list tr[data-task-number="' + card.number + '"]').waitFor();
  assert.equal(await a.page.locator("#task-bulk").isVisible(), false);
  await a.page.locator("#task-bulk-select-all").check();
  await openBulk(a.page);
  assert.ok(await a.page.locator('#task-bulk-form [name="all"]').isChecked());
  await a.page.locator('#task-bulk-form [name="action"]').selectOption("status");
  const statuses = a.page.locator('#task-bulk-form [name="target"]');
  await statuses.selectOption({ label: "В работе" });
  const target = Number(await statuses.inputValue());
  assert.notEqual(target, original);
  await preview(a.page);
  await a.page.locator("#task-bulk-preview p").filter({ hasText: "Выбрано 3 · Можно изменить 3" }).waitFor();
  for (const card of cards) assert.equal(await status(a.page, card.id), original, "preview cannot change a task");

  const pattern = value => new RegExp("^/api/spaces/1/tasks/bulk/\\d+/next$").test(value.pathname);
  let count = 0;
  let hold;
  const secondRequest = new Promise(resolve => { hold = resolve; });
  await a.page.route(pattern, async intercepted => {
    if (++count === 1) return intercepted.continue();
    // Do not deliver a new step to the server once the initiating tab is about to close.
    hold();
  });
  await a.page.locator("#task-bulk-confirm").click();
  await Promise.race([secondRequest, new Promise((_, reject) => setTimeout(() => reject(new Error("second bulk step never started")), 15000).unref())]);
  await a.page.close();
  await a.context.close();

  // An authenticated new context reloads the durable partial result and asks for a fresh preview.
  a = await session(author);
  await search(a.page, title);
  for (const card of cards) await a.page.locator('#task-list tr[data-task-number="' + card.number + '"]').waitFor();
  const partial = (await get(a.page, "/bulk")).run;
  assert.equal(partial.items.filter(item => item.outcome === "changed").length, 1);
  assert.equal(partial.items.filter(item => item.outcome === null).length, 2);
  assert.equal(await status(a.page, other.id), original);
  await openBulk(a.page);
  await a.page.locator("#task-bulk-resume").click();
  await a.page.locator("#task-bulk-preview p").filter({ hasText: "Можно изменить 2" }).waitFor();
  const before = (await get(a.page, "/bulk")).run;
  assert.equal(before.items.filter(item => item.outcome === null).length, 2, "resume preview must not save");
  await a.page.locator("#task-bulk-confirm").click();
  await a.page.locator("#task-bulk-result > summary").filter({ hasText: "Изменено 3" }).waitFor();
  for (const card of cards) assert.equal(await status(a.page, card.id), target);
  assert.equal(await status(a.page, other.id), original);
  console.log("PASS full filter preview, one saved step survives closed tab, fresh preview resumes two remaining cards");

  // A second operation changes only the checked subset, not the third filtered card.
  await a.page.locator('#task-list [data-task-bulk-choice][value="' + cards[0].id + '"]').check();
  await a.page.locator('#task-list [data-task-bulk-choice][value="' + cards[1].id + '"]').check();
  await a.page.locator("#task-bulk-selection").filter({ hasText: "Отмечено: 2" }).waitFor();
  const resumedStatuses = a.page.locator('#task-bulk-form [name="target"]');
  await resumedStatuses.selectOption({ label: "На проверке" });
  const review = Number(await resumedStatuses.inputValue());
  assert.notEqual(review, target);
  await preview(a.page);
  await a.page.locator("#task-bulk-preview p").filter({ hasText: "Выбрано 2 · Можно изменить 2" }).waitFor();
  await a.page.locator("#task-bulk-confirm").click();
  await a.page.locator("#task-bulk-result > summary").filter({ hasText: "Изменено 2" }).waitFor();
  assert.equal(await status(a.page, cards[0].id), review);
  assert.equal(await status(a.page, cards[1].id), review);
  assert.equal(await status(a.page, cards[2].id), target);
  assert.equal(await status(a.page, other.id), original);

  await search(r.page, title);
  for (const card of cards) await r.page.locator('#task-list tr[data-task-number="' + card.number + '"]').waitFor();
  assert.equal(await r.page.locator("#task-bulk-form").isVisible(), false);
  assert.equal(await r.page.locator("#task-list [data-task-bulk-choice]").count(), 0);
  console.log("PASS checked subset only, unaffected control card, reader cannot initiate bulk operations");
  await a.context.close();
  await r.context.close();
} finally {
  await browser.close();
}
