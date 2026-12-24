import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") {
  throw new Error("Document publication acceptance requires isolated CI");
}
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const editors = fixture.users.filter(user => user.role === "editor" && user.space === 1).slice(0, 2);
const reader = fixture.users.find(user => user.role === "reader" && user.space === 1);
assert.equal(editors.length, 2);
assert.ok(reader);
const browser = await chromium.launch({ executablePath: process.env.PHARA_LOAD_BROWSER, headless: true });
const content = "#document-editor .tiptap";

async function session(user) {
  const context = await browser.newContext();
  await context.addCookies([{ url: origin, name: "phara_session", value: user.token, httpOnly: true, sameSite: "Strict" }]);
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  return { context, page };
}
async function open(page, id, writable = true) {
  await page.goto(origin + "/?space=1&document=" + id);
  await page.locator(content + '[contenteditable="' + writable + '"]').waitFor();
}
async function has(page, ...markers) {
  for (const marker of markers) await page.locator(content).filter({ hasText: marker }).waitFor();
}
async function lacks(page, ...markers) {
  const current = await page.locator(content).innerText();
  for (const marker of markers) assert.ok(!current.includes(marker), "unexpected unpublished marker " + marker);
}
async function saved(page) {
  await page.locator("#document-status").filter({ hasText: "Личный черновик сохранён." }).waitFor();
}
async function place(page, index, marker) {
  const paragraph = page.locator(content + " > p").nth(index);
  await paragraph.click();
  await page.keyboard.press("Home");
  await page.keyboard.insertText(marker + " ");
  await saved(page);
}
async function append(page, marker) {
  const editor = page.locator(content);
  await editor.press("Control+End");
  await editor.press("Enter");
  await page.keyboard.insertText(marker);
  await saved(page);
}
async function replaceCommand(page, text) {
  const code = page.locator(content + " pre code");
  await code.click();
  const original = await code.innerText();
  // Select the interior parameter name, not the structural boundaries of the code node.
  const needle = "fixture-id";
  assert.ok(original.includes(needle));
  await code.evaluate((node, value) => {
    const textNode = node.firstChild;
    const start = textNode.textContent.indexOf(value);
    const range = document.createRange();
    range.setStart(textNode, start);
    range.setEnd(textNode, start + value.length);
    const selected = window.getSelection();
    selected.removeAllRanges();
    selected.addRange(range);
  }, needle);
  await page.waitForFunction(value => window.getSelection()?.toString() === value, needle);
  await page.keyboard.type(text);
  await code.filter({ hasText: original.replace(needle, text) }).waitFor();
  await saved(page);
}
async function publish(page) {
  await page.locator("#publish-document:not([disabled])").click();
  await page.locator("#document-status").filter({ hasText: "Документ опубликован." }).waitFor();
}
async function mode(page, accept) {
  await page.locator("#document-actions-menu > summary").click();
  const question = page.waitForEvent("dialog");
  const click = page.locator("#document-mode").click();
  const dialog = await question;
  assert.ok(dialog.message().includes("черновик"), "switch must acknowledge the saved draft");
  if (accept) await dialog.accept();
  else await dialog.dismiss();
  await click;
}

try {
  let a = await session(editors[0]);
  const b = await session(editors[1]);
  const r = await session(reader);

  // Independent changes: browser A's draft must survive a new context and not leak.
  await open(a.page, 11);
  await open(b.page, 11);
  await place(a.page, 0, "ManualAIndependent");
  await open(r.page, 11, false);
  await lacks(r.page, "ManualAIndependent");
  await lacks(b.page, "ManualAIndependent");
  await a.context.close();
  a = await session(editors[0]);
  await open(a.page, 11);
  await has(a.page, "ManualAIndependent");
  await place(b.page, 1, "ManualBIndependent");
  await publish(b.page);
  await open(r.page, 11, false);
  await has(r.page, "ManualBIndependent");
  await lacks(r.page, "ManualAIndependent");
  await publish(a.page);
  await open(r.page, 11, false);
  await has(r.page, "ManualAIndependent", "ManualBIndependent");
  console.log("PASS private server draft resumes in another context and independent changes merge on publication");

  // Overlap in one real code block; independent edits from both authors must survive resolution.
  await open(a.page, 12);
  await open(b.page, 12);
  await place(a.page, 0, "ManualASeparate");
  await replaceCommand(a.page, "command-author-A");
  await place(b.page, 1, "ManualBSeparate");
  await replaceCommand(b.page, "command-author-B");
  await publish(b.page);
  await a.page.locator("#publish-document:not([disabled])").click();
  const review = a.page.locator("#publication-review");
  await review.waitFor();
  await review.filter({ hasText: "command-author-A" }).waitFor();
  await review.filter({ hasText: "command-author-B" }).waitFor();
  await open(r.page, 12, false);
  await has(r.page, "ManualBSeparate", "command-author-B");
  await lacks(r.page, "ManualASeparate", "command-author-A");
  const choices = review.locator('input[value="draft"]');
  for (const choice of await choices.all()) await choice.check();
  await review.locator("#publication-review-publish").click();
  await a.page.locator("#document-status").filter({ hasText: "Документ опубликован." }).waitFor();
  await open(r.page, 12, false);
  await has(r.page, "ManualASeparate", "ManualBSeparate", "command-author-A");
  await lacks(r.page, "command-author-B");
  console.log("PASS overlap offers both code commands; selected resolution preserves independent edits");

  // Manual to collaborative: cancellation does not publish; acceptance retains the peer's draft.
  await open(a.page, 13);
  await open(b.page, 13);
  await append(a.page, "ManualModeAuthorDraft");
  await append(b.page, "ManualModePeerDraft");
  await mode(a.page, false);
  await a.page.locator("#document-mode").filter({ hasText: "Включить совместное редактирование" }).waitFor({ state: "attached" });
  await has(a.page, "ManualModeAuthorDraft");
  await open(r.page, 13, false);
  await lacks(r.page, "ManualModeAuthorDraft", "ManualModePeerDraft");
  await mode(a.page, true);
  await a.page.locator("#document-transition-status").filter({ hasText: "Совместное редактирование включено." }).waitFor();
  await a.page.locator(content + '[contenteditable="true"]').waitFor();
  await has(a.page, "ManualModeAuthorDraft");
  await open(b.page, 13);
  await has(b.page, "ManualModeAuthorDraft");
  await lacks(b.page, "ManualModePeerDraft");
  await b.page.locator("#document-recovery-open").click();
  await b.page.locator("#document-recovery-editor .tiptap").filter({ hasText: "ManualModePeerDraft" }).waitFor();
  const target = b.page.locator(content);
  await target.press("Control+End");
  await target.press("Enter");
  const savedParagraph = b.page.locator("#document-recovery-editor .tiptap p").filter({ hasText: "ManualModePeerDraft" });
  await savedParagraph.click();
  // Use the actual browser selection, independent of line wrapping/focus in the read-only editor.
  await savedParagraph.evaluate(node => {
    const range = document.createRange();
    range.selectNodeContents(node);
    const selected = window.getSelection();
    selected.removeAllRanges();
    selected.addRange(range);
  });
  await b.page.waitForFunction(() => window.getSelection()?.toString() === "ManualModePeerDraft");
  await b.page.locator("#document-recovery-insert").click();
  await b.page.locator("#document-recovery-status").filter({ hasText: "Фрагмент перенесён." }).waitFor();
  await has(a.page, "ManualModePeerDraft", "ManualModeAuthorDraft");
  await has(b.page, "ManualModePeerDraft", "ManualModeAuthorDraft");
  await b.page.locator("#document-status").filter({ hasText: "Изменения сохранены." }).waitFor();
  await open(r.page, 13, false);
  await has(r.page, "ManualModePeerDraft", "ManualModeAuthorDraft");
  console.log("PASS cancel retains private draft; enable collaboration publishes author and retains peer draft for selective transfer");
  await a.context.close();
  await b.context.close();
  await r.context.close();
} finally {
  await browser.close();
}
