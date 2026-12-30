import { assertFixedWorkspaceRecovery } from "./fixed-workspace-sql.mjs";
assertFixedWorkspaceRecovery();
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
    "postgres:17.12", "psql", "-XAtq", "-h", "127.0.0.1", "-p", "55432", "-U", "phara", "-d", "phara", "--set=ON_ERROR_STOP=1"],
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
  await page.locator("#task-filters-panel > summary").click();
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
  await page.locator("#task-notification-toggle").click();
  await page.locator("#task-notification-popover").waitFor();
  const note = page.locator("#task-notification-popover-list button").filter({hasText:card.number}).filter({hasText:label}).first();
  await note.waitFor();
  assert.ok((await note.innerText()).includes("Непрочитано"));
  await note.click();
  await page.locator("#task-notification-popover").waitFor({state:"hidden"});
  await page.locator("#task-title").filter({ hasText:title }).waitFor();
  if (comment) {
    await page.locator('#task-comment-list [data-comment-id="' + comment + '"]').waitFor();
    await page.waitForFunction(value => document.activeElement?.getAttribute("data-comment-id") === String(value), comment);
  }
  assert.ok((await notes(page, card)).some(item => item.readAt && (!comment || item.commentId === comment)));
}
async function comment(page, text, person) {
  await page.locator("#task-comment-form .compact-prosemirror").fill(text);
  if (person) {
    const picker = page.locator("#task-comment-mentions");
    await picker.locator("summary").click();
    await picker.locator('input[type="search"]').fill(person.email.split("@")[0]);
    await picker.getByRole("button",{name:"Найти сотрудника"}).click();
    await picker.getByRole("button",{name:"Упомянуть @" + person.email.split("@")[0],exact:true}).click();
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
  await a.page.locator('#task-edit select[name="assignee"]').selectOption({label:editors[1].email.split("@")[0]+" (@"+editors[1].email.split("@")[0]+")"});
  await a.page.locator("#task-edit button[type=submit]").click();
  await a.page.locator("#task-meta").filter({hasText:editors[1].email.split("@")[0]}).waitFor();
  await clickNote(b.page, "Вас назначили исполнителем", card);
  // The compact inbox stays over the current task; read rows can be filtered on
  // the server and the same filter follows the user into the full notification page.
  const toggle = b.page.locator("#task-notification-toggle");
  const popup = b.page.locator("#task-notification-popover");
  const assignedNote = b.page.locator("#task-notification-popover-list button").filter({hasText:card.number}).filter({hasText:"Вас назначили исполнителем"});
  // Explicit personal default only changes the next authorized inbox opening.
  const settingId="#workspace-inbox-unread-default",resetId="#workspace-inbox-default-reset",modal=b.page.locator("#live-personal-settings");
  async function openInboxSettings(page){const m=page.locator("#live-personal-settings");await page.locator("#personal-settings-button").click();await m.locator('[data-section="voice"]:visible').click();await m.locator(settingId+":enabled").waitFor();return m;}
  async function closeSettings(modal){await modal.locator(".personal-settings-back").click();await modal.waitFor({state:"hidden"});}
  const identity=await (await b.page.request.get(origin+"/api/auth/session")).json(),key=`phara:workspace-inbox-default:v1:${origin}:${identity.accountId}`;
  await openInboxSettings(b.page);assert.equal(await modal.locator(settingId).isChecked(),false);await modal.locator(settingId).check();assert.equal(await b.page.evaluate(key=>localStorage.getItem(key),key),"unread");await closeSettings(modal);
  // A new same-account tab cannot issue any inbox request before the actual session response.
  const peer=await b.context.newPage();peer.setDefaultTimeout(20000);const inboxRequests=[];
  peer.on("request",request=>{if(new URL(request.url()).pathname==="/api/content-notifications")inboxRequests.push(request.url());});
  let releaseSession;const sessionGate=new Promise(resolve=>releaseSession=resolve);await peer.route("**/api/auth/session",async route=>{await sessionGate;await route.continue();},{times:1});
  try{const entered=peer.waitForRequest(request=>new URL(request.url()).pathname==="/api/auth/session");await peer.goto(origin+"/?space=1",{waitUntil:"domcontentloaded"});await entered;assert.equal(await peer.locator("#account").isVisible(),false);assert.equal(inboxRequests.length,0);}finally{releaseSession();}
  await peer.locator("#account:not([hidden])").waitFor();const filteredResponse=peer.waitForResponse(item=>item.url().endsWith("/api/content-notifications?unread=1"));await peer.locator("#task-notification-toggle").click();assert.ok((await filteredResponse).ok());assert.equal(await peer.locator("#task-notification-popup-filter").isChecked(),true);
  await peer.locator("#task-notification-open-page").click();await peer.locator("#task-notifications-view:not([hidden])").waitFor();assert.equal(await peer.locator("#task-notification-filter").isChecked(),true);
  const peerAll=peer.waitForResponse(item=>item.url().endsWith("/api/content-notifications"));await peer.locator("#task-notification-filter").uncheck();assert.ok((await peerAll).ok());await peer.locator("#task-notification-list button").filter({hasText:card.number}).filter({hasText:"Вас назначили исполнителем"}).waitFor();assert.equal(await peer.evaluate(key=>localStorage.getItem(key),key),"unread","manual override must not rewrite preference");
  await peer.locator('button[data-view="tasks"]').click();const reopened=peer.waitForResponse(item=>item.url().endsWith("/api/content-notifications?unread=1"));await peer.locator("#task-notification-toggle").click();assert.ok((await reopened).ok());assert.equal(await peer.locator("#task-notification-popup-filter").isChecked(),true);await peer.keyboard.press("Escape");await peer.locator("#task-notification-popover").waitFor({state:"hidden"});
  await toggle.click();await b.page.locator("#task-notification-open-page").click();await b.page.locator("#task-notifications-view:not([hidden])").waitFor();assert.equal(await b.page.locator("#task-notification-filter").isChecked(),true);
  const peerModal=await openInboxSettings(peer);assert.equal(await peerModal.locator(settingId).isChecked(),true);await peerModal.locator(resetId).click();assert.equal(await peer.evaluate(key=>localStorage.getItem(key),key),null);
  await closeSettings(peerModal);await b.page.waitForFunction(()=>!document.querySelector("#workspace-inbox-unread-default").checked);assert.equal(await b.page.locator("#task-notification-filter").isChecked(),true,"reset elsewhere must not alter visible manual filter");await b.page.locator('button[data-view="tasks"]').click();
  const afterReset=b.page.waitForResponse(item=>item.url().endsWith("/api/content-notifications"));await toggle.click();assert.ok((await afterReset).ok());assert.equal(await b.page.locator("#task-notification-popup-filter").isChecked(),false);await assignedNote.waitFor();await b.page.keyboard.press("Escape");await popup.waitFor({state:"hidden"});await peer.close();
  // Inject only another actor's local key in the reader's separate synthetic context.
  await r.page.evaluate(key=>localStorage.setItem(key,"unread"),key);const readerModal=await openInboxSettings(r.page);assert.equal(await readerModal.locator(settingId).isChecked(),false);await closeSettings(readerModal);await r.page.evaluate(key=>localStorage.removeItem(key),key);
  console.log("PASS account-local default for popup/full inbox, next-open filter, cross-tab reset, verified session and another actor");
  await toggle.click();
  await assignedNote.waitFor();
  assert.equal(await b.page.locator("#task-notifications-view").isVisible(),false);
  assert.ok(!(await assignedNote.innerText()).includes("Непрочитано"));
  await b.page.keyboard.press("Escape");
  await popup.waitFor({state:"hidden"});
  assert.equal(await toggle.getAttribute("aria-expanded"),"false");
  assert.ok(await toggle.evaluate(node => document.activeElement === node));
  await toggle.click();
  await popup.waitFor();
  await b.page.locator("#active-view-name").click();
  await popup.waitFor({state:"hidden"});
  await b.page.setViewportSize({width:390,height:844});
  await toggle.click();
  await popup.waitFor();
  const bounds = await popup.boundingBox();
  assert.ok(bounds && bounds.x>=0 && bounds.x+bounds.width<=390 && bounds.y+bounds.height<=844,"popup must fit mobile viewport");
  const [unreadResponse] = await Promise.all([
    b.page.waitForResponse(item => item.url().includes("/api/content-notifications?unread=1")),
    b.page.locator("#task-notification-popup-filter").check(),
  ]);
  assert.ok(unreadResponse.ok());
  assert.equal(await assignedNote.count(),0);
  await b.page.locator("#task-notification-open-page").click();
  await b.page.locator("#task-notifications-view:not([hidden])").waitFor();
  assert.ok(await b.page.locator("#task-notification-filter").isChecked(),"filter must be shared between popup and full page");
  await b.page.locator("#task-notification-filter").uncheck();
  const fullAssigned = b.page.locator("#task-notification-list button").filter({hasText:card.number}).filter({hasText:"Вас назначили исполнителем"});
  await fullAssigned.waitFor();
  await fullAssigned.click();
  await b.page.locator("#task-title").filter({hasText:title}).waitFor();
  await b.page.setViewportSize({width:1280,height:850});
  console.log("PASS notification dropdown, Escape/outside dismissal, mobile bounds, unread filter and full-page navigation");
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
    if (!await page.locator("#task-filters-panel").evaluate(node => node.open)) await page.locator("#task-filters-panel > summary").click();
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
  // Mark-all acts on the authenticated user's whole inbox, not just the visible rows.
  const summary = async page => {
    const result = await page.request.get(origin + "/api/task-notifications?summary=1");
    assert.ok(result.ok());
    return (await result.json()).unread;
  };
  const readerUnread = await summary(r.page);
  assert.ok(await summary(b.page)>0);
  await b.page.locator("#task-notification-toggle").click();
  await b.page.locator("#task-notification-popup-filter").check();
  await b.page.locator("#task-notification-popover-list .unread button").filter({hasText:card.number}).first().waitFor();
  const [bulkRead] = await Promise.all([
    b.page.waitForResponse(result => result.url() === origin+"/api/content-notifications/read-all" && result.request().method()==="PUT"),
    b.page.locator("#task-notification-popup-read-all").click(),
  ]);
  assert.ok(bulkRead.ok());
  assert.ok((await bulkRead.json()).read>0);
  await b.page.locator("#task-notification-popup-empty").filter({hasText:"Непрочитанных уведомлений нет."}).waitFor();
  assert.equal(await summary(b.page),0);
  assert.equal(await summary(r.page),readerUnread,"mark-all must not affect another user");
  await b.page.locator("#task-notification-count").waitFor({state:"hidden"});
  await b.page.locator("#task-notification-open-page").click();
  await b.page.locator("#task-notification-empty").filter({hasText:"Непрочитанных уведомлений нет."}).waitFor();
  await b.page.locator("#task-notification-filter").uncheck();
  await b.page.locator("#task-notification-list button").filter({hasText:card.number}).first().waitFor();
  assert.equal(await b.page.locator("#task-notification-list .unread").count(),0,"read notifications still appear without unread filter");
  console.log("PASS mark-all clears current user's unread badge and filtered list, preserves other account and read history");
  console.log("PASS assigned/created/watching filters work in table and board; unwatch stops ordinary delivery");
  await a.context.close();
  await b.context.close();
  await r.context.close();
} finally {
  await browser.close();
}
