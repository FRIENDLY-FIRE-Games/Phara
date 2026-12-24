import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") {
  throw new Error("Document folder and search acceptance requires isolated CI");
}
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const author = fixture.users.find(user => user.role === "editor" && user.space === 1);
const reader = fixture.users.find(user => user.role === "reader" && user.space === 1);
assert.ok(author && reader);
const browser = await chromium.launch({ executablePath: process.env.PHARA_LOAD_BROWSER, headless: true });
const content = "#document-editor .tiptap";
const folder = "CI private publication folder";
const title = "CI private publication document";
const phrase = "CI Private Visibility Marker";
const url = id => origin + "/?space=1&document=" + id;
async function session(user) {
  const context = await browser.newContext();
  await context.addCookies([{ url: origin, name:"phara_session", value:user.token, httpOnly:true, sameSite:"Strict" }]);
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  return { context, page };
}
async function open(page, id, writable) {
  await page.goto(url(id));
  await page.locator(content + '[contenteditable="' + writable + '"]').waitFor();
}
async function closeDocument(page) {
  await page.locator("#close-document").click();
  await page.locator("#document-panel").waitFor({state:"hidden"});
}
async function parentFolder(page, writable) {
  await open(page, 9, writable);
  await closeDocument(page);
}
async function enterFolder(page) {
  await page.locator("#workspace-documents button").filter({hasText:folder}).click();
  await page.locator("#workspace-folder-name").filter({hasText:folder}).waitFor();
}
async function search(page, query) {
  await page.getByRole("button",{name:"Поиск",exact:true}).click();
  const form = page.locator("#document-search");
  const options = form.locator("details");
  if (!await options.evaluate(node => node.open)) await options.locator("summary").click();
  if (!await form.locator('[name="exact"]').isChecked()) await form.locator('[name="exact"]').check();
  await form.locator('input[name="query"]').fill(query);
  await form.locator('button[type="submit"]').click();
}
try {
  const a = await session(author);
  const r = await session(reader);
  // Broad body and title searches must retain descending order, page boundaries,
  // title priority and access filtering even when many documents match.
  for (const term of ["Процедура дежурства", "Документ нагрузки"]) {
    const searchPath = origin + "/api/documents/search?q=" + encodeURIComponent(term);
    const first = await (await r.page.request.get(searchPath)).json();
    assert.equal(first.results.length, 20);
    assert.equal(first.nextOffset, 20);
    const second = await (await r.page.request.get(searchPath + "&offset=20")).json();
    assert.equal(second.results.length, 20);
    const hits = [...first.results, ...second.results];
    assert.equal(new Set(hits.map(hit => hit.documentId)).size, 40);
    assert.ok(hits.every(hit => hit.spaceId <= 3));
    const titleMatch = hit => hit.title.toLocaleLowerCase("ru").includes(term.toLocaleLowerCase("ru"));
    const ordered = [...hits].sort((a,b) => Number(titleMatch(b))-Number(titleMatch(a)) || b.documentId-a.documentId);
    assert.deepEqual(hits.map(hit => hit.documentId), ordered.map(hit => hit.documentId));
  }
  console.log("PASS broad title/body search retains authorization and non-overlapping ordered pages");
  await parentFolder(a.page, true);
  await a.page.locator('button[data-library-create="folder"]').click();
  await a.page.locator('#create-folder input[name="name"]').fill(folder);
  const [folderResponse] = await Promise.all([
    a.page.waitForResponse(response => response.url() === origin + "/api/spaces/1/folders" && response.request().method() === "POST"),
    a.page.locator('#create-folder button[type="submit"]').click(),
  ]);
  assert.ok(folderResponse.ok());
  const createdFolder = await folderResponse.json();
  assert.ok(createdFolder.id > 0);
  await enterFolder(a.page);
  await a.page.locator('button[data-library-create="document"]').click();
  await a.page.locator('#create-document input[name="title"]').fill(title);
  await a.page.locator('#create-document select[name="mode"]').selectOption("manual");
  const [docResponse] = await Promise.all([
    a.page.waitForResponse(response => response.url() === origin + "/api/spaces/1/documents" && response.request().method() === "POST"),
    a.page.locator('#create-document button[type="submit"]').click(),
  ]);
  assert.ok(docResponse.ok());
  const doc = await docResponse.json();
  assert.equal(doc.folderId, createdFolder.id);
  await a.page.locator(content + '[contenteditable="true"]').click();
  await a.page.keyboard.insertText(phrase + " ");
  await a.page.keyboard.type("[[");
  await a.page.locator("#document-link-picker").waitFor();
  await a.page.locator("#document-link-query").fill("Документ нагрузки 00009");
  await a.page.locator("#document-link-results button").filter({hasText:"Документ нагрузки 00009"}).click();
  await a.page.locator(content + ' a[href="/?space=1&document=9"]').waitFor();
  await a.page.locator("#document-status").filter({hasText:"Личный черновик сохранён."}).waitFor();

  // A reader sees the folder, but not the draft, its search hit or its outgoing mention.
  await parentFolder(r.page, false);
  await enterFolder(r.page);
  await r.page.locator("#workspace-folder-empty").waitFor();
  assert.equal(await r.page.locator("#workspace-documents button").filter({hasText:title}).count(),0);
  assert.equal((await r.page.request.get(origin + "/api/spaces/1/documents/" + doc.id)).status(),404);
  await open(r.page, 9, false);
  await r.page.locator("#document-mention-list a").first().waitFor();
  assert.equal(await r.page.locator("#document-mention-list li").filter({hasText:title}).count(), 0);
  await search(r.page, phrase);
  await r.page.locator("#document-search-status").filter({hasText:"Совпадений в доступных документах нет."}).waitFor();
  assert.equal(await r.page.locator("#document-search-results li").count(),0);
  console.log("PASS reader can browse folder but not unpublished draft, search result or backlink");

  await a.page.locator("#publish-document:not([disabled])").click();
  await a.page.locator("#document-status").filter({hasText:"Документ опубликован."}).waitFor();
  await search(r.page, phrase);
  const hit = r.page.locator("#document-search-results li").filter({hasText:title});
  await hit.locator("mark").filter({hasText:phrase}).waitFor();
  await hit.locator("a").click();
  await r.page.locator(content + '[contenteditable="false"]').filter({hasText:phrase}).waitFor();
  // Published document can now be found through the actual folder navigation.
  await parentFolder(r.page, false);
  await enterFolder(r.page);
  await r.page.locator("#workspace-documents button").filter({hasText:title}).click();
  await r.page.locator(content + '[contenteditable="false"]').filter({hasText:phrase}).waitFor();
  await open(r.page, 9, false);
  const mention = r.page.locator("#document-mention-list li").filter({hasText:title});
  await mention.waitFor();
  assert.ok((await mention.innerText()).includes(phrase));
  await mention.locator("a").click();
  await r.page.locator(content + " [data-highlighted-mention]").waitFor();
  console.log("PASS publication exposes folder entry, search snippet and exact backlink to reader");

  // Create a synthetic matching task and verify unified search groups and type filter.
  await a.page.locator('button[data-view="tasks"]').click();
  await a.page.locator("#task-create-open").click();
  await a.page.locator('#task-create input[name="title"]').fill(phrase + " Task");
  const [taskResponse] = await Promise.all([
    a.page.waitForResponse(response => response.url() === origin + "/api/spaces/1/tasks" && response.request().method() === "POST"),
    a.page.locator("#task-create button[type=submit]").click(),
  ]);
  assert.ok(taskResponse.ok());
  const task = await taskResponse.json();
  await a.page.locator("#task-title").filter({hasText:phrase + " Task"}).waitFor();
  await search(r.page, phrase);
  await r.page.locator("#document-search-results li").filter({hasText:title}).waitFor();
  await r.page.locator("#task-search-results li").filter({hasText:task.number}).waitFor();
  const kind = r.page.locator('#document-search select[name="type"]');
  await kind.selectOption("documents");
  await r.page.locator("#task-search-group").waitFor({state:"hidden"});
  await r.page.locator("#document-search-results li").filter({hasText:title}).waitFor();
  await kind.selectOption("tasks");
  await r.page.locator("#document-search-group").waitFor({state:"hidden"});
  await r.page.locator("#task-search-results li").filter({hasText:task.number}).locator("button").click();
  await r.page.locator("#task-title").filter({hasText:phrase + " Task"}).waitFor();
  assert.equal(await r.page.locator("#task-edit-open").isVisible(),false);
  console.log("PASS unified document/task search and type filters; reader opens only authorized result");
  await a.context.close();
  await r.context.close();
} finally {
  await browser.close();
}
