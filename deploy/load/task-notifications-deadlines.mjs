import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { spawnSync } from "node:child_process";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") {
  throw new Error("Task notification acceptance requires isolated CI");
}
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const editors = fixture.users.filter(user => user.role === "editor" && user.space === 1).slice(0, 2);
const reader = fixture.users.find(user => user.role === "reader" && user.space === 1);
assert.equal(editors.length, 2);
assert.ok(reader);
const browser = await chromium.launch({ executablePath: process.env.PHARA_LOAD_BROWSER, headless: true });
const base = origin + "/api/spaces/1/tasks";
const title = "CI Notification Rules";
function sql(statement) {
  const result = spawnSync("docker", ["run", "--rm", "-i", "--network", "host", "-e", "PGPASSWORD=fixture",
    "postgres:17.12", "psql", "-XAtq", "-h", "127.0.0.1", "-U", "phara", "-d", "phara_load_fixture", "--set=ON_ERROR_STOP=1"],
    { input: statement, encoding:"utf8", timeout:15000 });
  assert.equal(result.status, 0, "fixture DB operation failed");
  return result.stdout.trim();
}
async function session(user) {
  const context = await browser.newContext();
  await context.addCookies([{ url: origin, name:"phara_session", value:user.token, httpOnly:true, sameSite:"Strict" }]);
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  await page.goto(origin + "/?space=1");
  await page.locator("#account").waitFor();
  await page.locator('button[data-view="tasks"]').click();
  await page.locator("#task-area").waitFor();
  // Another acceptance case saves a personal view for this same fixture editor.
  // Start this independent scenario from the standard view without a saved field filter.
  const view = page.locator("#task-view-select");
  await view.waitFor();
  await page.locator("#task-view-select:enabled").waitFor();
  if (await view.inputValue() !== "0") {
    const [selected] = await Promise.all([
      page.waitForResponse(response => response.url().endsWith("/task-views/current") && response.request().method() === "PUT"),
      view.selectOption("0"),
    ]);
    assert.ok(selected.ok());
    assert.equal((await selected.json()).selectedId, 0);
    await page.locator("#task-view-select:enabled").waitFor();
  }
  await page.locator('[data-task-layout="table"]').click();
  return { context, page };
}
async function open(page, card) {
  if (await page.locator("#task-card").isVisible()) await page.locator("#task-card-back").click();
  await page.locator('button[data-view="tasks"]').click();
  await page.locator('[data-task-layout="table"]').click();
  await page.locator("#task-filter-search input").fill(card.number);
  await page.locator("#task-filter-search button[type=submit]").click();
  await page.locator('#task-list tr[data-task-number="' + card.number + '"] button[aria-label]').click();
  await page.locator("#task-title").filter({hasText:title}).waitFor();
}
async function actions(page) {
  if (!await page.locator("#task-card-actions").evaluate(node => node.open)) await page.locator("#task-card-actions > summary").click();
}
async function notes(page, card) {
  const response = await page.request.get(origin + "/api/task-notifications");
  assert.ok(response.ok());
  return ((await response.json()).notifications ?? []).filter(note => note.taskId === card.id);
}
async function clickNote(page, label, card, comment) {
  await page.getByRole("button",{name:"Уведомления",exact:false}).click();
  const note = page.locator("#task-notification-list button").filter({hasText:card.number}).filter({hasText:label}).first();
  await note.waitFor();
  assert.ok((await note.innerText()).includes("Непрочитано"));
  await note.click();
  await page.locator("#task-title").filter({ hasText:title }).waitFor();
  if (comment) {
    await page.locator('#task-comment-list [data-comment-id="' + comment + '"]').waitFor();
    await page.waitForFunction(value => document.activeElement?.getAttribute("data-comment-id") === String(value), comment);
  }
  assert.ok((await notes(page, card)).some(item => item.readAt && (!comment || item.commentId === comment)));
}
async function comment(page, text, person) {
  await page.locator("#task-comment-form textarea").fill(text);
  if (person) {
    const picker = page.locator("#task-comment-mentions");
    await picker.locator("summary").click();
    await picker.locator('input[type="search"]').fill(person.email);
    await picker.getByRole("button",{name:"Найти сотрудника"}).click();
    await picker.getByRole("button",{name:"Упомянуть " + person.email}).click();
  }
  const [response] = await Promise.all([
    page.waitForResponse(response => response.url().endsWith("/comments") && response.request().method() === "POST"),
    page.locator("#task-comment-form button[type=submit]").click(),
  ]);
  assert.ok(response.ok());
  const item = await response.json();
  await page.locator("#task-comment-list").filter({hasText:text}).waitFor();
  return item.id;
}
async function mute(page, card, state) {
  await actions(page);
  const updated = page.waitForResponse(response => response.url() === base + "/" + card.id + "/notifications" && response.request().method() === "PUT");
  await page.locator("#task-notification-mute").setChecked(state);
  assert.ok((await updated).ok());
}
async function watch(page, card, state) {
  await actions(page);
  const updated = page.waitForResponse(response => response.url() === base + "/" + card.id + "/watch" && response.request().method() === "PUT");
  await page.locator("#task-watch").click();
  assert.ok((await updated).ok());
  await page.locator('#task-watch[aria-pressed="' + state + '"]').waitFor();
}

try {
  const a = await session(editors[0]);
  const b = await session(editors[1]);
  const r = await session(reader);
  await a.page.locator("#task-create-open").click();
  await a.page.locator('#task-create input[name="title"]').fill(title);
  const [response] = await Promise.all([
    a.page.waitForResponse(result => result.url() === base && result.request().method() === "POST"),
    a.page.locator("#task-create button[type=submit]").click(),
  ]);
  assert.ok(response.ok());
  const card = await response.json();
  await a.page.locator("#task-title").filter({hasText:title}).waitFor();
  await a.page.locator("#task-edit-open").click();
  await a.page.locator('#task-edit select[name="assignee"]').selectOption({label:editors[1].email});
  await a.page.locator("#task-edit button[type=submit]").click();
  await a.page.locator("#task-meta").filter({hasText:editors[1].email}).waitFor();
  await clickNote(b.page, "Вас назначили исполнителем", card);
  await mute(b.page, card, true);
  await open(r.page, card);
  await watch(r.page, card, true);

  const plain = await comment(a.page, "CI ordinary comment for the watcher");
  const bMuted = await notes(b.page, card);
  assert.equal(bMuted.filter(item => item.commentId === plain).length, 0);
  await clickNote(r.page, "Новый комментарий", card, plain);
  const mention = await comment(a.page, "CI direct mention despite muted comments", editors[1]);
  await clickNote(b.page, "Вас упомянули в комментарии", card, mention);
  await a.page.locator("#task-edit-open").click();
  await a.page.locator('#task-edit select[name="status"]').selectOption({label:"В работе"});
  await a.page.locator("#task-edit button[type=submit]").click();
  await a.page.locator("#task-meta").filter({hasText:"В работе"}).waitFor();
  assert.ok((await notes(r.page, card)).some(item => item.kind === "status"));
  assert.equal((await notes(b.page, card)).filter(item => item.kind === "status").length, 0);
  console.log("PASS watcher gets comment and status, muted assignee gets direct mention and opens exact comment; read state persists");

  // Test actual overdue UI and delivery despite mute using a deterministic fixture-local check at 09:01.
  const due = sql("SELECT ((now() AT TIME ZONE time_zone)::date - 1)::text FROM phara_spaces WHERE id=1");
  assert.match(due, /^\d{4}-\d{2}-\d{2}$/);
  await a.page.locator("#task-edit-open").click();
  await a.page.locator("#task-edit-fields").getByLabel("Срок",{exact:true}).fill(due);
  await a.page.locator("#task-edit button[type=submit]").click();
  await a.page.locator("#task-due-date").filter({hasText:"Просрочено"}).waitFor();
  sql("SELECT phara_emit_task_deadline_notifications(((now() AT TIME ZONE time_zone)::date + time '09:01') AT TIME ZONE time_zone) FROM phara_spaces WHERE id=1;");
  const deadlines = await notes(b.page, card);
  assert.ok(deadlines.some(note => note.kind === "deadline-overdue" && note.deadlineDate === due));
  await clickNote(b.page, "Срок просрочен", card);
  await mute(b.page, card, false);
  const restored = await comment(a.page, "CI ordinary comment after unmute");
  await clickNote(b.page, "Новый комментарий", card, restored);
  console.log("PASS overdue appears and notifies muted assignee, ordinary delivery resumes after unmute");

  // Real personal filter choice in both layouts for all three relationships.
  for (const [participant, filter] of [[a, "created"],[b, "assigned"],[r, "watching"]]) {
    const page = participant.page;
    await page.locator("#task-title").filter({hasText:title}).waitFor();
    await page.locator("#task-card-back").click();
    await page.locator('[data-task-layout="table"]').click();
    await page.locator("#task-filter-search input").fill(card.number);
    await page.locator("#task-filter-search button[type=submit]").click();
    await page.locator('#task-list tr[data-task-number="' + card.number + '"]').waitFor();
    await page.locator("#task-mine-filter").selectOption(filter);
    await page.locator('#task-list tr[data-task-number="' + card.number + '"]').waitFor();
    await page.locator('[data-task-layout="board"]').click();
    await page.locator("#task-board .task-board-card").filter({hasText:card.number}).waitFor();
  }
  await r.page.locator("#task-board .task-board-card").filter({hasText:card.number}).locator(":scope > button").click();
  await r.page.locator("#task-title").filter({hasText:title}).waitFor();
  await watch(r.page, card, false);
  await a.page.locator("#task-board .task-board-card").filter({hasText:card.number}).locator(":scope > button").click();
  await a.page.locator("#task-title").filter({hasText:title}).waitFor();
  const last = await comment(a.page, "CI comment after watcher unsubscribes");
  assert.equal((await notes(r.page, card)).filter(item => item.commentId === last).length, 0);
  console.log("PASS assigned/created/watching filters work in table and board; unwatch stops ordinary delivery");
  await a.context.close();
  await b.context.close();
  await r.context.close();
} finally {
  await browser.close();
}
