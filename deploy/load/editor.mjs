import { assertFixedWorkspaceRecovery } from "./fixed-workspace-sql.mjs";
assertFixedWorkspaceRecovery();
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { spawnSync } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") {
  throw new Error("Editor acceptance requires the isolated CI release");
}
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const author = fixture.users.find(user => user.role === "editor" && user.space === 1);
const reader = fixture.users.find(user => user.role === "reader" && user.space === 1);
assert.ok(author && reader);
const browser = await chromium.launch({ executablePath: process.env.PHARA_LOAD_BROWSER, headless: true });
const content = "#document-editor .tiptap";
const url = id => origin + "/?space=1&document=" + id;
function sql(statement) {
  const result = spawnSync("docker",["run","--rm","-i","--network","host","-e","PGPASSWORD=fixture",
    "postgres:17.12","psql","-XAtq","-h", "127.0.0.1", "-p", "55432", "-U", "phara", "-d", "phara","--set=ON_ERROR_STOP=1"],
    {input:statement,encoding:"utf8",timeout:15000});
  assert.equal(result.status,0,"fixture DB operation failed");
  return result.stdout.trim();
}
function cli(token,args,input) {
  const result = spawnSync("docker",["exec","-i","-e","PHARA_TOKEN","-e","PHARA_URL=" + origin,
    "phara-workspace-ci","/usr/local/bin/phara",...args],
    {input,env:{...process.env,PHARA_TOKEN:token},encoding:"utf8",timeout:20000});
  assert.equal(result.status,0,"real CLI " + args[1] + " failed");
  return JSON.parse(result.stdout);
}
async function session(user) {
  const context = await browser.newContext();
  await context.addCookies([{ url: origin, name: "phara_session", value: user.token, httpOnly: true, sameSite: "Strict" }]);
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  return { context, page };
}
async function open(page, id, writable) {
  await page.goto(url(id));
  await page.locator(content + '[contenteditable="' + writable + '"]').waitFor();
}
async function newDocument(page, title, mode) {
  if (await page.locator("#document-panel").isVisible()) {
    await page.locator("#close-document").click();
    await page.locator("#document-panel").waitFor({ state: "hidden" });
  }
  await page.locator('button[data-library-create="document"]').click();
  const form = page.locator("#create-document");
  await form.locator('[name="title"]').fill(title);
  await form.locator('[name="mode"]').selectOption(mode);
  const [response] = await Promise.all([
    page.waitForResponse(r => r.url() === origin + "/api/spaces/1/documents" && r.request().method() === "POST"),
    form.locator('button[type="submit"]').click(),
  ]);
  assert.ok(response.ok(), "document creation failed");
  const { id } = await response.json();
  assert.ok(id > fixture.documents);
  await page.locator(content + '[contenteditable="true"]').waitFor();
  return id;
}
async function persist(page, mode) {
  if (mode === "manual") {
    await page.locator("#publish-document:not([disabled])").click();
    await page.locator("#document-status").filter({ hasText: "Документ опубликован." }).waitFor();
  } else {
    await page.locator("#document-status").filter({ hasText: "Изменения сохранены." }).waitFor();
  }
}
async function type(page, text) {
  await page.keyboard.insertText(text);
}
async function toolbar(page, name) {
  await page.locator('#document-toolbar [data-format="' + name + '"]').click();
}
async function appendLine(page, text = "") {
  const editor = page.locator(content);
  await editor.press("Control+End");
  await editor.press("Enter");
  if (text) await type(page, text);
}
async function pasteImage(page) {
  // A deliberately synthetic image, written into this isolated context's real clipboard.
  await page.evaluate(async () => {
    const canvas = document.createElement("canvas");
    canvas.width = canvas.height = 16;
    const context = canvas.getContext("2d");
    context.fillStyle = "#13579b";
    context.fillRect(0, 0, 16, 16);
    const png = await new Promise(resolve => canvas.toBlob(resolve, "image/png"));
    await navigator.clipboard.write([new ClipboardItem({ "image/png": png })]);
  });
  await page.keyboard.press("Control+V");
  const image = page.locator(content + ' img[alt="Скриншот"]');
  await image.waitFor();
  await image.evaluate(img => img.decode());
  assert.equal(await image.evaluate(img => img.naturalWidth), 16);
}
async function structure(page, marker) {
  const editor = page.locator(content);
  await editor.click();
  await page.keyboard.type("## ");
  await type(page, marker + " Heading");
  await editor.locator("h2").filter({ hasText: marker + " Heading" }).waitFor();
  await page.keyboard.press("Enter");
  await type(page, marker + " instruction sentence ");
  await page.keyboard.type("[[");
  await page.locator("#document-link-picker").waitFor();
  await page.locator("#document-link-query").fill("Документ нагрузки 00009");
  await page.locator("#document-link-results button").filter({ hasText: "Документ нагрузки 00009" }).click();
  const link = editor.locator('a[href="/?space=1&document=9"]');
  await link.waitFor();
  await page.keyboard.press("End");
  await type(page, " after link");
  assert.equal(await link.innerText(), "Документ нагрузки 00009");
  await appendLine(page);
  await toolbar(page, "bulletList");
  await type(page, marker + " first step");
  await editor.locator("ul li").filter({ hasText: marker + " first step" }).waitFor();
  await page.keyboard.press("Enter");
  await type(page, marker + " second step");
  await page.keyboard.press("Enter");
  await page.keyboard.press("Enter");
  await toolbar(page, "codeBlock");
  await type(page, "phara-check --" + marker + "-code");
  await editor.locator("pre").filter({ hasText: marker + "-code" }).waitFor();
  // Toggle code off at a new line; preserve the command in the previous block.
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("End");
  await page.keyboard.press("Enter");
  await page.keyboard.press("Enter");
  await page.keyboard.press("Enter");
  await toolbar(page, "checklist");
  await type(page, marker + " checklist");
  await editor.locator('ul[data-type="taskList"] li').filter({ hasText: marker + " checklist" }).waitFor();
  await page.keyboard.press("Enter");
  await page.keyboard.press("Enter");
  await pasteImage(page);
  await appendLine(page);
  await toolbar(page, "table");
  const table = editor.locator("table");
  await table.waitFor();
  await table.locator("tr").first().locator("th").first().click();
  await type(page, marker + "_parameter");
  await table.locator("tr").nth(1).locator("td").first().click();
  await type(page, "42");
  await table.filter({ hasText: marker + "_parameter" }).waitFor();
}
async function checkStructure(page, marker) {
  const editor = page.locator(content);
  await editor.locator("h2").filter({ hasText: marker + " Heading" }).waitFor();
  await editor.locator("pre").filter({ hasText: marker + "-code" }).waitFor();
  await editor.locator("li").filter({ hasText: marker + " second step" }).waitFor();
  await editor.locator('a[href="/?space=1&document=9"]').waitFor();
  await editor.locator("table").filter({ hasText: marker + "_parameter" }).waitFor();
  await editor.locator('ul[data-type="taskList"] li').filter({ hasText: marker + " checklist" }).waitFor();
  await editor.locator("img").evaluate(img => img.decode());
}

try {
  const a = await session(author);
  const r = await session(reader);
  await a.context.grantPermissions(["clipboard-read", "clipboard-write"], { origin });
  await open(a.page, 9, true);
  const ids = [];
  for (const mode of ["manual", "collaborative"]) {
    const title = "CI editor " + mode;
    const marker = "Editor" + mode;
    const id = await newDocument(a.page, title, mode);
    ids.push(id);
    await structure(a.page, marker);
    await persist(a.page, mode);
    await open(r.page, id, false);
    await checkStructure(r.page, marker);
    await open(a.page, id, true);
    await checkStructure(a.page, marker);
    console.log("PASS " + mode + " heading, link, list, code, clipboard image, table and checklist survive reopening");
  }
  // Copy the manual document's checklist into two release documents via actual clipboard.
  await open(a.page, ids[0], true);
  await a.page.locator(content + ' ul[data-type="taskList"] li p').click();
  await a.page.locator("#copy-checklist").click();
  await a.page.locator("#document-status").filter({ hasText: "Чек-лист скопирован." }).waitFor();
  const copies = [];
  for (const mode of ["manual", "collaborative"]) {
    const id = await newDocument(a.page, "CI copied checklist " + mode, mode);
    copies.push(id);
    await a.page.locator(content).click();
    await a.page.keyboard.press("Control+V");
    const box = a.page.locator(content + ' ul[data-type="taskList"] input[type="checkbox"]');
    await box.waitFor();
    assert.equal(await box.isChecked(), false);
    if (mode === "manual") await box.check();
    await persist(a.page, mode);
  }
  for (const [index, id] of [ids[0], ...copies].entries()) {
    await open(r.page, id, false);
    const box = r.page.locator(content + ' ul[data-type="taskList"] input[type="checkbox"]');
    await box.waitFor();
    assert.equal(await box.isChecked(), index === 1);
  }
  console.log("PASS clipboard checklist copies are independently checked in different documents");

  await open(r.page, 9, false);
  const mention = r.page.locator("#document-mention-list li").filter({ hasText: "CI editor manual" });
  await mention.waitFor();
  assert.ok((await mention.innerText()).includes("Editormanual instruction sentence"));
  await mention.locator("a").click();
  await r.page.locator(content + ' [data-highlighted-mention]').waitFor();
  console.log("PASS backlink includes the source phrase and focuses the exact mention");

  await r.page.locator('button[data-view="search"]').click();
  await r.page.locator("#document-search details > summary").click();
  await r.page.locator('#document-search input[name="exact"]').check();
  for (const query of ["Editormanual instruction sentence", "Editormanual_parameter", "--Editormanual-code"]) {
    await r.page.locator('#document-search input[name="query"]').fill(query);
    await r.page.locator("#document-search button[type=submit]").click();
    const row = r.page.locator("#document-search-results li").filter({ hasText: "CI editor manual" });
    await row.locator("mark").filter({ hasText: query }).waitFor();
    assert.ok((await row.innerText()).includes(query));
  }
  console.log("PASS reader searches prose, table parameter and exact code");
  // Round-trip a real structured collaborative document through the release CLI.
  const structured = ids[1];
  await open(a.page, structured, true);
  const marker = "Editorcollaborative";
  await a.page.locator(content + ' ul[data-type="taskList"] input[type="checkbox"]').check();
  await persist(a.page,"collaborative");
  await open(r.page,structured,false);
  const readerBox = r.page.locator(content + ' ul[data-type="taskList"] input[type="checkbox"]');
  await r.page.waitForFunction(() => document.querySelector('#document-editor .tiptap ul[data-type="taskList"] input[type="checkbox"]')?.checked === true);
  const token = randomBytes(32).toString("base64url");
  const digest = createHash("sha256").update(token).digest("hex");
  const account = Number(/^load-(\d+)@example\.test$/.exec(author.email)[1]) + 1;
  sql("INSERT INTO phara_cli_connections(account_id,token_hash,expires_at) VALUES (" + account +
    ",decode('" + digest + "','hex'),now()+interval '1 hour')");
  try {
    const baseline = cli(token,["doc","get",String(structured),"--json"]);
    const sentence = marker + " instruction sentence";
    const updated = sentence + " verified via CLI";
    assert.equal(baseline.markdown.split(sentence).length,2);
    const changed = baseline.markdown.replace(sentence,updated);
    const saved = cli(token,["doc","save",String(structured),"--version",String(baseline.version),"--file","-","--json"],changed);
    assert.ok(saved.version > baseline.version);
    await a.page.locator(content).filter({hasText:updated}).waitFor();
    await checkStructure(a.page,marker);
    assert.ok(await a.page.locator(content + ' ul[data-type="taskList"] input[type="checkbox"]').isChecked());
    await open(r.page,structured,false);
    await r.page.locator(content).filter({hasText:updated}).waitFor();
    await checkStructure(r.page,marker);
    assert.ok(await readerBox.isChecked());
    assert.equal(await r.page.locator(content + " img").evaluate(img => img.naturalWidth),16);
    assert.equal(await r.page.locator(content + " table tr").nth(1).locator("td").first().innerText(),"42");
    const roundtrip = cli(token,["doc","get",String(structured),"--json"]);
    assert.equal(roundtrip.markdown,changed,"only the intended prose changes in the canonical Markdown");
    console.log("PASS real browser structured document survives actual release CLI edit, checked item, table, code, image and internal link retained");
  } finally {
    sql("DELETE FROM phara_cli_connections WHERE token_hash=decode('" + digest + "','hex')");
  }

  await a.context.close();
  await r.context.close();
} finally {
  await browser.close();
}
