import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") {
  throw new Error("Task hierarchy acceptance requires isolated CI");
}
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const author = fixture.users.find(user => user.role === "editor" && user.space === 1);
const reader = fixture.users.find(user => user.role === "reader" && user.space === 1);
assert.ok(author && reader);
const browser = await chromium.launch({ executablePath: process.env.PHARA_LOAD_BROWSER, headless: true });
const base = origin + "/api/spaces/1/tasks";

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
async function create(page, title, kind = "task", parent) {
  if (parent) await page.locator("#task-create-child").click();
  else {
    if (await page.locator("#task-card").isVisible()) await page.locator("#task-card-back").click();
    await page.locator("#task-create-open").click();
    await page.locator('#task-create select[name="kind"]').selectOption(kind);
  }
  assert.equal(await page.locator('#task-create select[name="kind"]').inputValue(), kind);
  if (parent) assert.equal(await page.locator('#task-create select[name="parent"]').inputValue(), String(parent.id));
  await page.locator('#task-create input[name="title"]').fill(title);
  const [response] = await Promise.all([
    page.waitForResponse(r => r.url() === base && r.request().method() === "POST"),
    page.locator("#task-create button[type=submit]").click(),
  ]);
  assert.ok(response.ok());
  const card = await response.json();
  await page.locator("#task-title").filter({ hasText: title }).waitFor();
  assert.equal(card.kind, kind);
  assert.equal(card.parentId, parent?.id ?? null);
  return card;
}
async function open(page, card) {
  if (await page.locator("#task-card").isVisible()) await page.locator("#task-card-back").click();
  await page.locator('[data-task-layout="table"]').click();
  await page.locator("#task-filter-search input").fill(card.number);
  await page.locator("#task-filter-search button[type=submit]").click();
  await page.locator('#task-list tr[data-task-number="' + card.number + '"] button[aria-label]').click();
  await page.locator("#task-title").filter({ hasText: card.title }).waitFor();
}
async function detail(page, card) {
  const response = await page.request.get(base + "/" + card.id);
  assert.ok(response.ok());
  return await response.json();
}
async function dependency(page, target) {
  const form = page.locator("#task-dependency-form");
  if (!await form.locator(".task-picker").evaluate(node => node.open)) await form.locator(".task-picker > summary").click();
  await form.locator('[name="direction"]').selectOption("blockedBy");
  await form.locator('input[type="search"]').fill(target.number);
  await form.locator('button[type="button"]').click();
  await form.locator('select[name="target"]').selectOption(String(target.id));
  await form.locator('button[type="submit"]').click();
}
async function actions(page) {
  if (!await page.locator("#task-card-actions").evaluate(node => node.open)) await page.locator("#task-card-actions > summary").click();
}

try {
  const a = await session(author);
  const r = await session(reader);
  const epic = await create(a.page, "CI hierarchy epic", "epic");
  const child = await create(a.page, "CI hierarchy task", "task", epic);
  const sub = await create(a.page, "CI hierarchy subtask", "subtask", child);
  await a.page.locator("#task-parent button").filter({ hasText: child.number }).click();
  await a.page.locator("#task-title").filter({ hasText: child.title }).waitFor();
  await a.page.locator("#task-child-progress").filter({ hasText: "Завершено 0 из 1" }).waitFor();
  await a.page.locator("#task-children button").filter({ hasText: sub.number }).waitFor();
  await a.page.locator("#task-parent button").filter({ hasText: epic.number }).click();
  await a.page.locator("#task-title").filter({ hasText: epic.title }).waitFor();
  await a.page.locator("#task-children button").filter({ hasText: child.number }).waitFor();
  await a.page.locator("#task-child-progress").filter({ hasText: "Завершено 0 из 1" }).waitFor();
  console.log("PASS actual epic, child and subtask creation, linked ancestry and initial progress");

  const blocker = await create(a.page, "CI hierarchy blocker");
  await open(a.page, child);
  await dependency(a.page, blocker);
  await a.page.locator("#task-blocker-warning").filter({ hasText: blocker.number }).waitFor();
  await a.page.locator("#task-blockers li").filter({ hasText: blocker.number }).waitFor();
  await a.page.locator("#task-edit-open").click();
  await a.page.locator('#task-edit select[name="status"]').selectOption({ label: "Готова" });
  await a.page.locator("#task-edit button[type=submit]").click();
  await a.page.locator("#task-meta").filter({ hasText: "Готова" }).waitFor();
  assert.equal((await detail(a.page, child)).completed, true);
  assert.equal((await detail(a.page, blocker)).completed, false);
  // Blockers are warnings, not changes to the status policy.
  await a.page.locator("#task-blockers li button").filter({ hasText: blocker.number }).click();
  await a.page.locator("#task-title").filter({ hasText: blocker.title }).waitFor();
  await a.page.locator("#task-dependents li").filter({ hasText: child.number }).waitFor();
  await dependency(a.page, child);
  await a.page.locator("#task-dependency-message").filter({ hasText: "цикл зависимостей" }).waitFor();
  assert.equal((await detail(a.page, blocker)).blockers.length, 0);
  await open(a.page, epic);
  await a.page.locator("#task-child-progress").filter({ hasText: "Завершено 1 из 1" }).waitFor();
  assert.equal((await detail(a.page, epic)).completed, false, "parent status must not advance automatically");
  console.log("PASS open blocker warns without blocking allowed status change, cycle rejected, parent progress does not change parent status");

  // Archiving a parent never cascades to children or erases relationships.
  await actions(a.page);
  await a.page.locator("#task-archive-button").click();
  await a.page.locator("#task-edit-message").filter({ hasText: "Задача перемещена в архив." }).waitFor();
  assert.equal((await detail(a.page, epic)).archived, true);
  assert.equal((await detail(a.page, child)).archived, false);
  assert.equal((await detail(a.page, sub)).archived, false);
  await open(r.page, child);
  await r.page.locator("#task-parent button").filter({ hasText: "В архиве" }).waitFor();
  assert.equal(await r.page.locator("#task-create-child").isVisible(), false);
  await r.page.locator("#task-parent button").click();
  await r.page.locator("#task-title").filter({ hasText: epic.title }).waitFor();
  await r.page.locator("#task-children button").filter({ hasText: child.number }).waitFor();
  await actions(a.page);
  await a.page.locator("#task-archive-button").click();
  await a.page.locator("#task-edit-message").filter({ hasText: "Задача возвращена в рабочий список." }).waitFor();
  assert.equal((await detail(a.page, epic)).archived, false);
  assert.equal((await detail(a.page, child)).parentId, epic.id);
  assert.equal((await detail(a.page, sub)).parentId, child.id);
  console.log("PASS archive and restore parent only, reader follows archived parent and children preserve relationships");
  await a.context.close();
  await r.context.close();
} finally {
  await browser.close();
}
