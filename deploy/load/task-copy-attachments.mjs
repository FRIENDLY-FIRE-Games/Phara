import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") {
  throw new Error("Task copy acceptance requires isolated CI");
}
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const author = fixture.users.find(user => user.role === "editor" && user.space === 1);
const reader = fixture.users.find(user => user.role === "reader" && user.space === 1);
assert.ok(author && reader);
const browser = await chromium.launch({ executablePath: process.env.PHARA_LOAD_BROWSER, headless: true });
const base = origin + "/api/spaces/1/tasks";
const sourceTitle = "CI Copy Source";
const targetTitle = "CI Copy Target";
const image = { name: "copy-image.png", mimeType: "image/png", buffer: Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9HQAAAABJRU5ErkJggg==", "base64") };
const other = { name: "not-selected.txt", mimeType: "text/plain", buffer: Buffer.from("Source-only attachment") };
const commentFile = { name: "comment-only.txt", mimeType: "text/plain", buffer: Buffer.from("Source-only comment attachment") };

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
async function actions(page) {
  if (!await page.locator("#task-card-actions").evaluate(node => node.open)) await page.locator("#task-card-actions > summary").click();
}
async function history(page) {
  if (!await page.locator("#task-history-panel").evaluate(node => node.open)) await page.locator("#task-history-panel > summary").click();
}
async function attach(container, file) {
  await container.locator("input[type=file]").setInputFiles(file);
  await container.getByRole("button", { name: "Прикрепить файл" }).click();
  await container.getByRole("link", { name: file.name, exact: true }).waitFor();
}
async function open(page, number, title) {
  if (await page.locator("#task-card").isVisible()) await page.locator("#task-card-back").click();
  await page.locator('[data-task-layout="table"]').click();
  await page.locator("#task-filter-search input").fill(number);
  await page.locator("#task-filter-search button[type=submit]").click();
  await page.locator('#task-list tr[data-task-number="' + number + '"] button[aria-label]').click();
  await page.locator("#task-title").filter({ hasText: title }).waitFor();
}
async function download(page, link, expected) {
  const [file] = await Promise.all([page.waitForEvent("download"), link.click()]);
  assert.deepEqual(await readFile(await file.path()), expected);
}

try {
  const a = await session(author);
  const r = await session(reader);
  await a.page.locator("#task-create-open").click();
  await a.page.locator("#task-create input[name=title]").fill(sourceTitle);
  await a.page.locator("#task-create textarea[name=description]").fill("Original copy description.");
  await a.page.locator("#task-create-fields").getByLabel("Релиз", { exact:true }).fill("CI mapped release");
  const [created] = await Promise.all([
    a.page.waitForResponse(response => response.url() === base && response.request().method() === "POST"),
    a.page.locator("#task-create button[type=submit]").click(),
  ]);
  assert.ok(created.ok());
  const source = await created.json();
  await a.page.locator("#task-title").filter({ hasText: sourceTitle }).waitFor();
  await a.page.locator("#task-document-search input").fill("Документ нагрузки 00005");
  await a.page.locator("#task-document-search button[type=submit]").click();
  await a.page.locator("#task-document-results").getByRole("button", { name:"Связать с документом «Документ нагрузки 00005»" }).click();
  await a.page.locator("#task-document-list").filter({ hasText: "Документ нагрузки 00005" }).waitFor();
  const attachments = a.page.locator("#task-attachment-content");
  await attach(attachments, image);
  await attach(attachments, other);
  const sourceImage = attachments.locator("li").filter({ hasText: image.name });
  await sourceImage.getByText("Предпросмотр изображения").click();
  await sourceImage.locator("img").evaluate(img => img.decode());
  assert.equal(await sourceImage.locator("img").evaluate(img => img.naturalWidth), 1);
  await a.page.locator("#task-comment-form textarea").fill("Only on original card");
  await a.page.locator("#task-comment-form button[type=submit]").click();
  const comment = a.page.locator("#task-comment-list > li").filter({ hasText: "Only on original card" });
  await comment.waitFor();
  await attach(comment, commentFile);
  console.log("PASS image preview and comment attachment through the real browser");

  await actions(a.page);
  await a.page.locator("#task-copy-button").click();
  const dialog = a.page.locator("#task-copy-dialog");
  await dialog.locator('select[name="space"] option[value="4"]').waitFor({ state:"attached" });
  assert.equal(await dialog.locator('select[name="space"] option[value="5"]').count(), 0, "no target without edit access");
  await dialog.locator('select[name="space"]').selectOption("4");
  await dialog.locator("#task-copy-target-settings").waitFor();
  await dialog.locator('input[name="title"]').fill(targetTitle);
  await dialog.locator('textarea[name="description"]').fill("Checked replacement description.");
  await dialog.getByLabel("Источник для поля «Релиз»").selectOption({ label: "Релиз" });
  assert.equal(await dialog.getByLabel("Релиз", { exact:true }).inputValue(), "CI mapped release");
  await dialog.locator("#task-copy-attachments").getByLabel(image.name, {exact:true}).check();
  assert.equal(await dialog.locator("#task-copy-attachments").getByLabel(other.name, {exact:true}).isChecked(), false);
  assert.equal(await dialog.locator("#task-copy-attachments").getByLabel(commentFile.name, {exact:true}).count(), 0);
  const [copyResponse] = await Promise.all([
    a.page.waitForResponse(response => response.url() === base + "/" + source.id + "/copy" && response.request().method() === "POST"),
    dialog.locator('button[type="submit"]').click(),
  ]);
  assert.ok(copyResponse.ok());
  const copy = await copyResponse.json();
  assert.equal(copy.spaceId, 4);
  assert.ok(copy.number.startsWith("LOAD4-"));
  await dialog.locator("#task-copy-open").click();
  await a.page.locator("#task-title").filter({hasText:targetTitle}).waitFor();
  await a.page.locator("#task-meta").filter({ hasText: "Новая" }).waitFor();
  await a.page.locator("#task-field-values").filter({ hasText: "CI mapped release" }).waitFor();
  await a.page.locator("#task-attachment-content").getByRole("link",{name:image.name,exact:true}).waitFor();
  assert.equal(await a.page.locator("#task-attachment-content").getByRole("link",{name:other.name}).count(), 0);
  assert.equal(await a.page.locator("#task-document-list li").count(), 0);
  await a.page.locator("#task-discussion-empty").waitFor();
  assert.equal(await a.page.locator("#task-comment-list li").count(), 0);
  const copyLink = a.page.locator("#task-attachment-content").getByRole("link",{name:image.name,exact:true});
  await download(a.page, copyLink, image.buffer);
  await history(a.page);
  await a.page.locator("#task-history > li").filter({ hasText:"Карточка создана копированием" }).getByRole("button",{name:new RegExp(source.number)}).waitFor();
  console.log("PASS task copy remaps fields, has a new number, chosen attachment bytes, no original links or comments");

  // Removing the copy's image must not remove the original bytes.
  const copyFileURL = await copyLink.getAttribute("href");
  a.page.once("dialog", dialog => dialog.accept());
  await a.page.locator("#task-attachment-content").getByRole("button",{name:"Снять вложение " + image.name}).click();
  await copyLink.waitFor({state:"detached"});
  assert.equal((await a.page.request.get(origin + copyFileURL)).status(), 404);
  await history(a.page);
  await a.page.locator("#task-history > li").filter({ hasText:"Вложение снято · " + image.name }).waitFor();
  await a.page.locator("#task-history > li").filter({ hasText:"Карточка создана копированием" }).getByRole("button",{name:new RegExp(source.number)}).click();
  await a.page.locator("#task-title").filter({hasText:sourceTitle}).waitFor();
  await download(a.page, a.page.locator("#task-attachment-content").getByRole("link",{name:image.name,exact:true}), image.buffer);
  await a.page.locator("#task-attachment-content").getByRole("link",{name:other.name,exact:true}).waitFor();
  await a.page.locator("#task-comment-list").getByRole("link",{name:commentFile.name,exact:true}).waitFor();

  // A reader of the source cannot open or see the target's title/number in history.
  await open(r.page, source.number, sourceTitle);
  await history(r.page);
  const event = r.page.locator("#task-history > li").filter({ hasText:"Создана копия карточки" });
  await event.waitFor();
  assert.ok(!(await event.innerText()).includes(targetTitle));
  assert.ok(!(await event.innerText()).includes(copy.number));
  assert.equal(await event.getByRole("button",{name:new RegExp(copy.number)}).count(),0);
  assert.equal((await r.page.request.get(origin + "/api/spaces/4/tasks/" + copy.id)).status(), 404);
  console.log("PASS attachment removal is local; source survives; copy history redacts inaccessible target");
  // Subtask copy requires a different, valid parent from the chosen destination.
  await a.page.locator("#task-create-child").click();
  assert.equal(await a.page.locator('#task-create select[name="kind"]').inputValue(),"subtask");
  assert.equal(await a.page.locator('#task-create select[name="parent"]').inputValue(),String(source.id));
  const childTitle = "CI Source Subtask";
  await a.page.locator('#task-create input[name="title"]').fill(childTitle);
  const [childResponse] = await Promise.all([
    a.page.waitForResponse(response => response.url() === base && response.request().method() === "POST"),
    a.page.locator("#task-create button[type=submit]").click(),
  ]);
  assert.ok(childResponse.ok());
  const child = await childResponse.json();
  assert.equal(child.parentId,source.id);
  await a.page.locator("#task-title").filter({hasText:childTitle}).waitFor();
  await actions(a.page);
  await a.page.locator("#task-copy-button").click();
  await dialog.locator('select[name="space"] option[value="4"]').waitFor({state:"attached"});
  await dialog.locator('select[name="space"]').selectOption("4");
  await dialog.locator("#task-copy-target-settings").waitFor();
  const picker = dialog.locator(".task-picker");
  const parent = picker.locator('select[name="parent"]');
  await parent.waitFor();
  assert.equal(await parent.inputValue(),"");
  assert.ok(await parent.evaluate(node => node.required && !node.validity.valid));
  await picker.locator('input[type="search"]').fill(source.number);
  await picker.getByRole("button",{name:"Найти родителя"}).click();
  await picker.locator('[role="status"]').filter({hasText:"Подходящих карточек нет."}).waitFor();
  assert.equal(await parent.locator('option[value="' + source.id + '"]').count(),0);
  await picker.locator('input[type="search"]').fill(copy.number);
  await picker.getByRole("button",{name:"Найти родителя"}).click();
  await parent.locator('option[value="' + copy.id + '"]').waitFor({state:"attached"});
  await parent.selectOption(String(copy.id));
  assert.ok(await parent.evaluate(node => node.validity.valid));
  const subcopyTitle = "CI Target Subtask";
  await dialog.locator('input[name="title"]').fill(subcopyTitle);
  const [subResponse] = await Promise.all([
    a.page.waitForResponse(response => response.url() === base + "/" + child.id + "/copy" && response.request().method() === "POST"),
    dialog.locator('button[type="submit"]').click(),
  ]);
  assert.ok(subResponse.ok());
  const subcopy = await subResponse.json();
  assert.equal(subcopy.spaceId,4);
  assert.notEqual(subcopy.id,child.id);
  await dialog.locator("#task-copy-open").click();
  await a.page.locator("#task-title").filter({hasText:subcopyTitle}).waitFor();
  await a.page.locator("#task-parent button").filter({hasText:copy.number}).waitFor();
  const readTask = async (space,id) => {
    const response = await a.page.request.get(origin + "/api/spaces/" + space + "/tasks/" + id);
    assert.ok(response.ok());
    return await response.json();
  };
  assert.equal((await readTask(4,subcopy.id)).parentId,copy.id);
  assert.equal((await readTask(4,subcopy.id)).kind,"subtask");
  assert.equal((await readTask(1,child.id)).parentId,source.id);
  assert.deepEqual((await readTask(1,source.id)).children.map(item => item.id),[child.id]);
  assert.deepEqual((await readTask(4,copy.id)).children.map(item => item.id),[subcopy.id]);
  console.log("PASS subtask copy requires destination parent; source-parent search is rejected, selected target receives exactly one child and original remains unchanged");
  await a.context.close();
  await r.context.close();
} finally {
  await browser.close();
}
