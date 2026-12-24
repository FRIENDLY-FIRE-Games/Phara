import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL ?? "http://127.0.0.1:8081";
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") {
  throw new Error("Task acceptance requires the CI loopback release");
}
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const editors = fixture.users.filter(user => user.role === "editor" && user.space === 1).slice(0, 2);
const reader = fixture.users.find(user => user.role === "reader" && user.space === 1);
assert.equal(editors.length, 2);
assert.ok(reader);
const browser = await chromium.launch({ executablePath: process.env.PHARA_LOAD_BROWSER, headless: true });
const title = "Synthetic task browser acceptance";
const note = "Synthetic discussion from the browser";
const docTitle = "Документ нагрузки 00005";
const filename = "synthetic-acceptance.txt";

async function session(user) {
  const context = await browser.newContext();
  await context.addCookies([{ url: origin, name: "phara_session", value: user.token, httpOnly: true, sameSite: "Strict" }]);
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  await page.goto(origin + "/?space=1");
  await page.locator("#account").waitFor();
  await page.locator('button[data-view="tasks"]').click();
  await page.locator("#task-area").waitFor();
  return page;
}

async function searchCard(page, number) {
  await page.locator('[data-task-layout="table"]').click();
  await page.locator("#task-filter-search input").fill(number);
  await page.locator("#task-filter-search button[type=submit]").click();
  await page.locator(`#task-list tr[data-task-number="${number}"] button[aria-label]`).click();
  await page.locator("#task-title").filter({hasText:title}).waitFor();
}

try {
  const a = await session(editors[0]);
  await a.locator("#task-create-open").click();
  await a.locator("#task-create").waitFor();
  await a.locator('#task-create input[name="title"]').fill(title);
  await a.locator('#task-create textarea[name="description"]').fill("A task created in the actual browser.");
  await a.locator("#task-create button[type=submit]").click();
  await a.locator("#task-title").filter({hasText:title}).waitFor();
  const number = (await a.locator("#task-number").innerText()).match(/LOAD1-\d+/)?.[0];
  assert.ok(number);

  await a.locator("#task-edit-open").click();
  await a.locator("#task-edit").waitFor();
  await a.locator('#task-edit select[name="status"]').selectOption({index:1});
  await a.locator('#task-edit select[name="assignee"]').selectOption({label:editors[1].email});
  await a.locator("#task-edit-fields").getByLabel("Legacy estimate", {exact:false}).fill("42.5");
  await a.locator("#task-edit button[type=submit]").click();
  await a.locator("#task-meta").filter({hasText:editors[1].email}).waitFor();
  await a.locator("#task-field-values").filter({hasText:"42.5"}).waitFor();
  console.log("PASS task creation, status transition, assignee and numeric custom field");

  // Closed board cards must stay lightweight; status selection remains keyboard accessible.
  await a.locator("#task-card-back").click();
  await a.locator('[data-task-layout="board"]').click();
  const boardCard = a.locator("#task-board .task-board-card").filter({hasText:number});
  await boardCard.waitFor();
  assert.ok(await a.locator("#task-board .task-board-card").count() > 1);
  assert.equal(await a.locator("#task-board .task-board-move form").count(), 0);
  assert.equal(await boardCard.getAttribute("draggable"), "true");
  await boardCard.locator(".task-board-move > summary").press("Enter");
  const boardStatus = boardCard.locator(".task-board-move select");
  await boardStatus.waitFor();
  await boardStatus.selectOption({index:1});
  const targetStatus = await boardStatus.inputValue();
  await boardCard.locator(".task-board-move button[type=submit]").click();
  await a.locator(`#task-board [data-status-id="${targetStatus}"] .task-board-card`).filter({hasText:number}).waitFor();
  await boardCard.locator(":scope > button").click();
  await a.locator("#task-title").filter({hasText:title}).waitFor();
  console.log("PASS lazy board status control, keyboard move and draggable card");

  await a.locator("#task-document-search input").fill(docTitle);
  await a.locator("#task-document-search button[type=submit]").click();
  await a.locator("#task-document-results").getByRole("button",{name:`Связать с документом «${docTitle}»`}).click();
  await a.locator("#task-document-list").filter({hasText:docTitle}).waitFor();
  await a.locator("#task-attachment-content input[type=file]").setInputFiles({
    name:filename, mimeType:"text/plain", buffer:Buffer.from("This is an isolated CI attachment.\n"),
  });
  await a.locator("#task-attachment-content").getByRole("button",{name:"Прикрепить файл"}).click();
  await a.locator("#task-attachment-content").getByRole("link",{name:filename}).waitFor();
  await a.locator("#task-comment-form textarea").fill(note);
  await a.locator("#task-comment-form button[type=submit]").click();
  await a.locator("#task-comment-list").filter({hasText:note}).waitFor();
  console.log("PASS linked document, attachment and discussion");

  const b = await session(editors[1]);
  await b.getByRole("button",{name:"Уведомления",exact:false}).click();
  const notification = b.locator("#task-notification-list button").filter({hasText:title}).first();
  await notification.waitFor();
  await notification.click();
  await b.locator("#task-title").filter({hasText:title}).waitFor();
  await b.locator("#task-comment-list").filter({hasText:note}).waitFor();
  console.log("PASS assigned user receives and opens a real notification");

  const r = await session(reader);
  await searchCard(r, number);
  await r.locator("#task-document-list").filter({hasText:docTitle}).waitFor();
  await r.locator("#task-comment-list").filter({hasText:note}).waitFor();
  await r.locator("#task-attachment-content").getByRole("link",{name:filename}).waitFor();
  assert.equal(await r.locator("#task-edit-open").isVisible(), false);
  assert.equal(await r.locator("#task-comment-form").isVisible(), false);
  assert.equal(await r.locator("#task-attachment-content input[type=file]").count(), 0);

  await a.locator("#task-card-actions summary").click();
  await a.locator("#task-archive-button").click();
  await a.locator("#task-archive-button").filter({hasText:"Восстановить"}).waitFor();
  assert.equal(await a.locator("#task-edit-open").isVisible(), false);
  await a.locator("#task-archive-button").click();
  await a.locator("#task-archive-button").filter({hasText:"Архивировать"}).waitFor();
  await a.locator("#task-history-panel > summary").click();
  await a.locator("#task-history").filter({hasText:filename}).waitFor();
  console.log("PASS reader permissions, archive/restore and attachment history");
} finally {
  await browser.close();
}
