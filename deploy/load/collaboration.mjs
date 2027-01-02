import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

// Run only against the isolated restored release; this deliberately writes a synthetic document.
const origin = process.env.PHARA_LOAD_URL ?? "http://127.0.0.1:8081";
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") {
  throw new Error("Collaboration acceptance requires the CI loopback release");
}
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const editors = fixture.users.filter(user => user.role === "editor" && user.space === 1).slice(0, 2);
const reader = fixture.users.find(user => user.role === "reader" && user.space === 1);
assert.equal(editors.length, 2);
assert.ok(reader);
const browser = await chromium.launch({ executablePath: process.env.PHARA_LOAD_BROWSER, headless: true });
const content = "#document-editor .tiptap";
const documentURL = origin + "/?space=1&document=5"; // collaborative synthetic document

async function session(user, writable) {
  const context = await browser.newContext();
  await context.addCookies([{ url: origin, name: "phara_session", value: user.token, httpOnly: true, sameSite: "Strict" }]);
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  await page.goto(documentURL);
  await page.locator(`${content}[contenteditable="${writable}"]`).waitFor();
  return { context, page };
}

async function append(page, marker) {
  const editor = page.locator(content);
  await editor.press("Control+End");
  await editor.press("Enter");
  await page.keyboard.insertText(marker);
  await editor.filter({ hasText: marker }).waitFor();
}

async function saved(page) {
  await page.locator("#document-status").filter({ hasText: "Изменения сохранены." }).waitFor();
}

async function contains(page, ...markers) {
  for (const marker of markers) await page.locator(content).filter({ hasText: marker }).waitFor();
}

try {
  // Hold the detail response and require the mentions request to start independently.
  const probeContext = await browser.newContext();
  await probeContext.addCookies([{ url: origin, name: "phara_session", value: reader.token, httpOnly: true, sameSite: "Strict" }]);
  const probe = await probeContext.newPage();
  const detailURL = origin + "/api/spaces/1/documents/5";
  let releaseDetail;
  const detailStarted = probe.waitForRequest(request => request.url() === detailURL, {timeout: 15000});
  const gate = new Promise(resolve => { releaseDetail = resolve; });
  await probe.route(detailURL, async route => {
    await gate;
    await route.continue();
  });
  const mentionStarted = probe.waitForRequest(request => request.url() === detailURL + "/mentions", {timeout: 15000});
  const navigation = probe.goto(documentURL);
  try {
    // Either request can start first (the persistent detail cache lookup is asynchronous).
    // Both must start while the detail response is withheld.
    await Promise.all([mentionStarted, detailStarted]);
  } finally {
    releaseDetail();
  }
  await navigation;
  await probe.locator("#document-mention-list a").first().waitFor();
  await probe.locator(`${content}[contenteditable="false"]`).waitFor();
  await probeContext.close();
  console.log("PASS mentions are requested before the document response and displayed after mount");

  const a = await session(editors[0], true);
  const b = await session(editors[1], true);
  const first = "Phara online shared marker";
  const offline = "Phara disconnected author marker";
  const parallel = "Phara parallel online marker";
  await append(a.page, first);
  await saved(a.page);
  await contains(b.page, first);
  await a.page.locator("#document-editors").filter({ hasText: editors[1].email.split("@")[0] }).waitFor();
  assert.equal(await a.page.locator("#document-mode").isEnabled(), false);
  console.log("PASS two editors share insertions; active peer prevents mode change");

  await b.context.setOffline(true);
  await b.page.locator("#document-status").filter({ hasText: "Связь потеряна" }).waitFor();
  await append(b.page, offline);
  assert.ok(!(await a.page.locator(content).innerText()).includes(offline));
  await append(a.page, parallel);
  await saved(a.page);
  await b.context.setOffline(false);
  await contains(a.page, first, offline, parallel);
  await contains(b.page, first, offline, parallel);
  await saved(b.page);
  console.log("PASS offline and online edits converge without losing either author's text");

  const r = await session(reader, false);
  await contains(r.page, first, offline, parallel);
  await b.page.locator("#close-document").click();
  await b.page.locator("#document-panel").waitFor({state:"hidden"});
  await a.page.locator("#document-mode:not([disabled])").waitFor({ state: "attached", timeout: 40000 });
  await a.page.locator("#document-actions-menu summary").click();
  a.page.once("dialog", dialog => dialog.accept());
  await a.page.locator("#document-mode").click();
  await a.page.locator("#document-transition-status").filter({hasText:"Включена ручная публикация."}).waitFor();
  await contains(a.page, first, offline, parallel);
  await a.page.locator("#document-actions-menu summary").click();
  a.page.once("dialog", dialog => dialog.accept());
  await a.page.locator("#document-mode").click();
  await a.page.locator("#document-transition-status").filter({hasText:"Совместное редактирование включено."}).waitFor();
  await saved(a.page);
  await a.page.reload();
  await a.page.locator(`${content}[contenteditable="true"]`).waitFor();
  await contains(a.page, first, offline, parallel);
  console.log("PASS published reader view, both mode transitions and persisted content after reload");
} finally {
  await browser.close();
}
