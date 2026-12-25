import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") throw new Error("Timeline acceptance requires isolated CI");
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const writer = fixture.users.find(user => user.role === "editor" && user.space === 1);
const reader = fixture.users.find(user => user.role === "reader" && user.space === 1);
assert.ok(writer && reader);
const browser = await chromium.launch({ executablePath: process.env.PHARA_LOAD_BROWSER, headless: true });
const base = origin + "/api/spaces/1/tasks";
async function context(user) {
  const ctx = await browser.newContext({ viewport: { width: 1550, height: 980 } });
  await ctx.addCookies([{ url: origin, name: "phara_session", value: user.token, httpOnly: true, sameSite: "Strict" }]);
  return ctx;
}
async function api(ctx, method, suffix, data, status = 200) {
  const response = await ctx.request.fetch(base + suffix, { method, headers: { Origin: origin }, data });
  assert.equal(response.status(), status, `${method} ${suffix}: ${await response.text()}`);
  return response.json();
}
async function open(ctx) {
  const page = await ctx.newPage(); page.setDefaultTimeout(20000);
  await page.goto(origin + "/?space=1");
  await page.locator("#account").waitFor(); await page.locator('button[data-view="tasks"]').click();
  await page.locator('[data-task-layout="timeline"]').click(); await page.locator("#task-timeline").waitFor();
  return page;
}
function addDays(date, n) { const d = new Date(date + "T00:00:00Z"); d.setUTCDate(d.getUTCDate() + n); return d.toISOString().slice(0, 10); }
async function drag(page, source, delta, target) {
  await source.scrollIntoViewIfNeeded();
  const from = await source.boundingBox(), to = target ? await target.boundingBox() : undefined;
  assert.ok(from && (!target || to));
  await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2); await page.mouse.down();
  await page.mouse.move(to ? to.x + to.width / 2 : from.x + from.width / 2 + delta, to ? to.y + to.height / 2 : from.y + from.height / 2, { steps: 12 });
  await page.mouse.up();
}
try {
  const a = await context(writer), b = await context(reader);
  const today = (await api(a, "GET", "/timeline")).today;
  async function create(title, kind, parentId, start, end) {
    const card = await api(a, "POST", "", { title, kind, parentId }, 201);
    if (start !== undefined) await api(a, "PUT", `/${card.id}/timeline`, { version: card.version, start: addDays(today,start), end: addDays(today,end) });
    return card;
  }
  const epic = await create("CI timeline epic", "epic", null, 0, 4), child = await create("CI timeline task", "task", epic.id, 1, 3), sub = await create("CI timeline subtask", "subtask", child.id, 3, 5), child2 = await create("CI timeline task 2", "task", epic.id, 4, 6);
  await create("W".repeat(90), "task", null); // Long dependency options must not widen the page.
  const page = await open(a);
  const row = id => page.locator(`[data-timeline-row="${id}"]`), bar = id => page.locator(`.timeline-bar[data-task-id="${id}"]`);
  await row(epic.id).waitFor(); assert.equal(await row(child.id).count(),0);
  await row(epic.id).locator(".timeline-disclosure").click(); await row(child.id).waitFor(); assert.equal(await row(sub.id).count(),0);
  await row(child.id).locator(".timeline-disclosure").click(); await row(sub.id).waitFor(); assert.equal(await row(sub.id).getAttribute("data-depth"),"2");
  await page.getByRole("button", { name: "Свернуть все", exact: true }).click(); assert.equal(await row(child.id).count(),0);
  await page.getByRole("button", { name: "Развернуть все", exact: true }).click(); await row(sub.id).waitFor();
  await page.getByRole("button", { name: "Сегодня", exact: true }).click();
  const route = id => `${base}/${id}`;
  async function range(source, delta, expectedStart, expectedEnd) {
    const waiting = page.waitForResponse(r => r.url() === route(child.id) + "/timeline" && r.request().method() === "PUT");
    await drag(page,source,delta); assert.ok((await waiting).ok());
    await page.waitForFunction(({id,s,e}) => {const node=document.querySelector(`.timeline-bar[data-task-id="${id}"]`);return node?.dataset.start===s && node?.dataset.end===e && !node.querySelector(".timeline-port:disabled");}, {id:child.id,s:addDays(today,expectedStart),e:addDays(today,expectedEnd)});
  }
  await range(bar(child.id).locator(".timeline-bar-label"),32,2,4);
  await range(bar(child.id).locator('[data-timeline-resize="start"]'),-32,1,4);
  await range(bar(child.id).locator('[data-timeline-resize="end"]'),32,1,5);
  for(const target of [sub,child2]) {
    const waiting=page.waitForResponse(r=>r.url()===route(child.id)+"/dependencies"&&r.request().method()==="PUT");
    await drag(page,bar(child.id).locator(".timeline-port"),0,bar(target.id).locator(".timeline-bar-label"));assert.ok((await waiting).ok());
    await page.locator(`[data-timeline-edge="${child.id}:${target.id}"]`).waitFor({state:"attached"});
    await page.waitForFunction(id=>!document.querySelector(`.timeline-bar[data-task-id="${id}"] .timeline-port:disabled`),child.id);
  }
  await row(child.id).locator('[title="Связи задачи"]').click();
  const waiting=page.waitForResponse(r=>r.url()===route(child.id)+"/dependencies"&&r.request().method()==="PUT");
  await page.getByRole("button", {name:`Убрать связь ${child.number} → ${sub.number}`}).click();assert.ok((await waiting).ok());
  await page.locator(`[data-timeline-edge="${child.id}:${sub.id}"]`).waitFor({state:"detached"});
  const details=await api(a,"GET",`/${child.id}`); assert.equal(details.dueDate,addDays(today,5));
  const readonly=await open(b); await readonly.locator(`[data-timeline-row="${epic.id}"]`).waitFor(); assert.equal(await readonly.locator(".timeline-resize,.timeline-port,.timeline-plan").count(),0);
  await api(b,"PUT",`/${child.id}/timeline`,{version:details.version,start:today,end:today},403);
  await page.setViewportSize({width:390,height:844});assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));
  assert.ok(await page.locator(".timeline-viewport").evaluate(node=>node.scrollWidth>node.clientWidth), "Only the calendar should overflow horizontally");
  await a.close();await b.close();console.log("PASS Timeline hierarchy, move/resize, many directed links/removal, permission and mobile width");
} finally { await browser.close(); }
