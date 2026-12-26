import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") throw Error("Person mentions acceptance requires an isolated CI release");
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const editors = fixture.users.filter(user => user.role === "editor" && user.space === 1).slice(0, 2);
const reader = fixture.users.find(user => user.role === "reader" && user.space === 1);
assert.equal(editors.length, 2); assert.ok(reader);
const browser = await chromium.launch({executablePath: process.env.PHARA_LOAD_BROWSER, headless: true});
const headers = {origin, "X-Phara-Document-People":"1"};
const content = "#document-editor .tiptap";
const atom = content + " .document-person-mention";
async function session(user) {
  const context = await browser.newContext();
  await context.addCookies([{url:origin,name:"phara_session",value:user.token,httpOnly:true,sameSite:"Strict"}]);
  const page = await context.newPage(); page.setDefaultTimeout(20000);
  return {context,page};
}
async function json(responsePromise) {
  const response = await responsePromise;
  assert.ok(response.ok(), `${response.status()} ${await response.text()}`);
  return response.json();
}
function path(doc) { return `${origin}/api/spaces/1/documents/${doc}`; }
async function open(page,doc,writable) {
  await page.goto(`${origin}/?space=1&document=${doc}`);
  await page.locator(`${content}[contenteditable="${writable}"]`).waitFor();
}
async function pick(page,profile,touch=false) {
  await page.locator(content).click();
  await page.keyboard.press("Control+End");
  await page.keyboard.insertText("@"+profile.handle);
  const candidate = page.locator(".document-person-picker:not([hidden]) button").filter({has:page.locator("small").and(page.getByText("@"+profile.handle,{exact:true}))});
  await candidate.waitFor();
  if (touch) await candidate.click(); else { assert.equal(await candidate.getAttribute("aria-selected"),"true"); await page.keyboard.press("Enter"); }
  await page.locator(atom).filter({hasText:profile.displayName}).waitFor();
}
async function inbox(page,doc) {
  const data = await json(page.request.get(origin+"/api/content-notifications"));
  return (data.notifications ?? []).filter(note => note.source === "document" && note.documentId === doc);
}
const a=await session(editors[0]);
const b=await session(editors[1]);
const r=await session(reader);
let original, renamed;
try {
  original=await json(r.page.request.get(origin+"/api/auth/profile"));
  const title="CI Document Person Mention "+crypto.randomUUID().slice(0,8);
  const manual=await json(a.page.request.post(origin+"/api/spaces/1/documents",{headers,data:{title,mode:"manual"}}));
  await open(a.page,manual.id,true);
  // Exact typing + space converts without choosing the similarly named account.
  await a.page.locator(content).click();await a.page.keyboard.press("Control+End");
  await a.page.keyboard.insertText("@"+original.handle);await a.page.keyboard.press("Space");
  await a.page.locator(atom).filter({hasText:original.displayName}).waitFor();
  await a.page.keyboard.press("Backspace");await a.page.locator(atom).waitFor({state:"detached"});
  assert.ok((await a.page.locator(content).innerText()).includes("@"+original.handle));
  await a.page.keyboard.press("Space");await a.page.locator(atom).filter({hasText:original.displayName}).waitFor();
  await a.page.keyboard.press("Backspace");await a.page.locator(atom).waitFor({state:"detached"});
  await a.page.keyboard.press("Backspace");assert.ok(!(await a.page.locator(content).innerText()).includes("@"+original.handle));
  await pick(a.page,original);
  await a.page.locator("#document-status").filter({hasText:"Личный черновик сохранён."}).waitFor();
  const draft=await json(a.page.request.get(path(manual.id)));
  const saved=draft.draft.body.content[0].content.find(n=>n.type==="userMention");
  assert.equal(saved.attrs.accountId,original.id);assert.equal(saved.attrs.handleSnapshot,original.handle);assert.match(saved.attrs.serverScope,/^[0-9a-f-]{36}$/);
  assert.equal((await inbox(r.page,manual.id)).length,0,"private draft must not mention reader");
  await a.page.locator("#publish-document:not([disabled])").click();
  await a.page.locator("#document-status").filter({hasText:"Документ опубликован."}).waitFor();
  assert.equal((await inbox(r.page,manual.id)).length,1);
  await open(r.page,manual.id,false); await r.page.locator(atom).filter({hasText:original.displayName}).waitFor();
  await r.page.locator("#task-notification-toggle").click();
  const note=r.page.locator("#task-notification-popover-list button").filter({hasText:title});
  await note.waitFor();await note.click();await r.page.locator("#task-notification-popover").waitFor({state:"hidden"});
  await r.page.locator(atom).filter({hasText:original.displayName}).waitFor();
  assert.ok((await inbox(r.page,manual.id))[0].readAt,"document note must mark read upon opening");
  renamed=await json(r.page.request.put(origin+"/api/auth/profile",{headers,data:{handle:"ci-doc-reader-"+original.id,displayName:"CI Renamed Reader",version:original.version}}));
  await open(a.page,manual.id,true); await a.page.locator(atom).filter({hasText:renamed.displayName}).waitFor();
  assert.equal((await json(a.page.request.get(path(manual.id)))).version,1,"rename is not a document publication");  await a.page.locator(content).click();await a.page.keyboard.press("Control+End");
  await a.page.keyboard.press("Backspace");await a.page.locator(atom).waitFor({state:"detached"});
  assert.ok((await a.page.locator(content).innerText()).includes("@"+original.handle));
  await a.page.keyboard.press("Space");await a.page.locator(atom).filter({hasText:renamed.displayName}).waitFor();
  assert.equal((await json(a.page.request.get(path(manual.id)))).published.body.content[0].content.find(n=>n.type==="userMention").attrs.accountId,original.id);
  console.log("PASS structured draft atom, private/public distinction, aggregate inbox, stable ID after rename");

  const shared=await json(a.page.request.post(origin+"/api/spaces/1/documents",{headers,data:{title:"CI Shared Person Mention",mode:"collaborative"}}));
  await open(a.page,shared.id,true);await open(b.page,shared.id,true);
  await pick(a.page,renamed,true);
  await a.page.locator("#document-status").filter({hasText:"Изменения сохранены."}).waitFor();
  await b.page.locator(atom).filter({hasText:renamed.displayName}).waitFor();
  assert.equal((await inbox(r.page,shared.id)).length,1,"collaborative mention delivered once");
  await b.page.locator(content).press("Control+End");await b.page.keyboard.insertText(" collaborative edit");
  await b.page.locator("#document-status").filter({hasText:"Изменения сохранены."}).waitFor();
  await a.page.locator(content).filter({hasText:"collaborative edit"}).waitFor();
  assert.equal((await inbox(r.page,shared.id)).length,1,"coalesced edits must not duplicate mentions");
  console.log("PASS two collaborative editors preserve a structured user mention");
} finally {
  if(renamed && original) await r.page.request.put(origin+"/api/auth/profile",{headers,data:{handle:original.handle,displayName:original.displayName,version:renamed.version}});
  await Promise.all([a.context.close(),b.context.close(),r.context.close()]); await browser.close();
}
