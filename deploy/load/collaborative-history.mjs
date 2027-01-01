import { assertFixedWorkspaceRecovery } from "./fixed-workspace-sql.mjs";
assertFixedWorkspaceRecovery();
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { spawnSync } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import { setTimeout as sleep } from "node:timers/promises";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") {
  throw new Error("Collaborative history acceptance requires isolated CI");
}
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const peer = fixture.users.find(user => user.role === "editor" && user.space === 1);
const observer = fixture.users.find(user => user.role === "reader" && user.space === 1);
assert.ok(peer && observer);
const browser = await chromium.launch({ executablePath: process.env.PHARA_LOAD_BROWSER, headless: true });
const id = 1995;
const url = origin + "/api/spaces/1/documents/" + id;
const text = "#document-editor .tiptap";
const token = randomBytes(32).toString("base64url");
const digest = createHash("sha256").update(token).digest("hex");
function sql(statement) {
  const result = spawnSync("docker", ["run","--rm","-i","--network","host","-e","PGPASSWORD=fixture",
    "postgres:17.12","psql","-XAtq","-h", "127.0.0.1", "-p", "55432", "-U", "phara", "-d", "phara","--set=ON_ERROR_STOP=1"],
    {input:statement, encoding:"utf8", timeout:15000});
  assert.equal(result.status, 0, "fixture DB operation failed");
  return result.stdout.trim();
}
async function session(value, editable = true) {
  const context = await browser.newContext();
  await context.addCookies([{url:origin,name:"phara_session",value,httpOnly:true,sameSite:"Strict"}]);
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  await page.goto(origin + "/?space=1&document=" + id);
  await page.locator(text + '[contenteditable="' + editable + '"]').waitFor();
  if (editable) await saved(page);
  return {context,page};
}
async function saved(page) {
  await page.locator("#document-status").filter({hasText:"Изменения сохранены."}).waitFor();
}
async function has(page, marker) {
  await page.locator(text).filter({hasText:marker}).waitFor();
}
async function lacks(page, ...markers) {
  const body = await page.locator(text).innerText();
  for (const marker of markers) assert.ok(!body.includes(marker), "unexpected edit: " + marker);
}
async function append(page, marker) {
  await page.locator(text).press("Control+End");
  await page.locator(text).press("Enter");
  await page.keyboard.insertText(marker);
  await has(page,marker);
}
async function read(page, suffix) {
  const response = await page.request.get(url + suffix);
  assert.ok(response.ok());
  return await response.json();
}
async function restore(page, source, state, client, error) {
  const response = await page.request.post(url + "/versions/" + source + "/restore", {
    headers:{Origin:origin},
    data:{expectedVersion:state.currentVersion, expectedGeneration:state.generation,
      expectedRevision:state.currentRevision,client}
  });
  assert.equal(response.status(),409);
  assert.equal((await response.json()).error,error);
}
async function selectVersion(page, version) {
  if (!await page.locator("#document-actions-menu").evaluate(node => node.open)) {
    await page.locator("#document-actions-menu > summary").click();
  }
  await page.locator("#document-history-open").click();
  await page.locator("#document-history-list button").filter({hasText:new RegExp("^Версия " + version + " ·")}).click();
  await page.locator("#document-history-preview").waitFor();
}
let seeded = false;
try {
  assert.equal(sql("SELECT count(*) FROM phara_team_members WHERE team_id=1 AND account_id=1"),"0");
  sql("INSERT INTO phara_team_members(team_id,account_id) VALUES(1,1); " +
    "INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES(decode('" + digest + "','hex'),1,now()+interval '1 hour',true)");
  seeded = true;
  const a = await session(token);
  const b = await session(peer.token);
  const r = await session(observer.token,false);
  const initial = await read(a.page,"/versions");
  assert.ok(initial.canRestore);
  assert.equal((await read(b.page,"/versions")).canRestore,false);
  assert.equal((await read(r.page,"/versions")).canRestore,false);
  // Keep the two author edits within the same actual UTC five-minute interval.
  const remaining = 300000 - Date.now() % 300000;
  if (remaining < 12000) await sleep(remaining + 100);
  await append(a.page,"HistoryOwnerMarker");
  await has(b.page,"HistoryOwnerMarker");
  await saved(a.page);
  const first = await read(a.page,"/versions");
  assert.equal(first.currentVersion,initial.currentVersion+1);
  await append(b.page,"HistoryPeerMarker");
  await has(a.page,"HistoryPeerMarker");
  await saved(b.page);
  const grouped = await read(a.page,"/versions");
  assert.equal(grouped.currentVersion,first.currentVersion);
  assert.ok(grouped.currentRevision > first.currentRevision);
  const combined = JSON.stringify((await read(a.page,"/versions/" + grouped.currentVersion)).body);
  assert.ok(combined.includes("HistoryOwnerMarker") && combined.includes("HistoryPeerMarker"));
  console.log("PASS two Chromium authors create one five-minute restore point, both accepted edits retained");

  // Both active editor and disconnected peer block an otherwise valid restore.
  const clientResponse = await a.page.waitForResponse(response => response.url().startsWith(url + "/sync?") && response.ok());
  const client = new URL(clientResponse.url()).searchParams.get("client");
  assert.ok(client);
  await restore(a.page,initial.currentVersion,first,client,"restore-conflict");
  await restore(a.page,initial.currentVersion,grouped,client,"collaboration-active-editors");
  await selectVersion(a.page,initial.currentVersion);
  const button = a.page.locator("#document-history-restore");
  await button.waitFor();
  assert.equal(await button.isEnabled(),false);
  await b.context.setOffline(true);
  await b.page.locator("#document-status").filter({hasText:"Связь потеряна"}).waitFor();
  await append(b.page,"HistoryRecoverThis");
  await append(b.page,"HistoryLeaveThis");
  await b.page.locator("#document-status").filter({hasText:"Правки сохранены на этом устройстве."}).waitFor();
  await a.page.locator("#document-editors").filter({hasText:"потеряна связь"}).waitFor();
  const presence = await a.page.waitForResponse(response => response.url().startsWith(url + "/editors?"));
  const disconnected = (await presence.json()).find(item => item.email === peer.email);
  assert.ok(disconnected?.waitUntil);
  const deadline = Date.parse(disconnected.waitUntil);
  const before = deadline - Date.now() - 1500;
  assert.ok(before > 0);
  await sleep(before);
  assert.equal(await button.isEnabled(),false);
  await restore(a.page,initial.currentVersion,grouped,client,"collaboration-active-editors");
  await a.page.locator("#document-history-restore:not([disabled])").waitFor({state:"attached",timeout:15000});
  assert.ok(Date.now() >= deadline);
  a.page.once("dialog", dialog => dialog.accept());
  await button.click();
  await a.page.locator("#document-transition-status").filter({hasText:"восстановлена как версия"}).waitFor();
  await lacks(a.page,"HistoryOwnerMarker","HistoryPeerMarker","HistoryRecoverThis","HistoryLeaveThis");
  const restored = await read(a.page,"/versions");
  assert.equal(restored.currentVersion,grouped.currentVersion+1);
  assert.equal(restored.versions[0].restoredFrom,initial.currentVersion);
  assert.equal(JSON.stringify((await read(a.page,"/versions/" + grouped.currentVersion)).body),combined);
  console.log("PASS stale and active restore rejected, real 30-second disconnect grace, previous text retained in history");

  // The disconnected coauthor explicitly transfers one fragment into the new generation.
  await b.context.setOffline(false);
  await b.page.locator("#document-recovery-open").waitFor();
  await lacks(b.page,"HistoryRecoverThis","HistoryLeaveThis");
  await b.page.locator("#document-recovery-open").click();
  const copy = b.page.locator("#document-recovery-editor .tiptap");
  await copy.filter({hasText:"HistoryRecoverThis"}).waitFor();
  await copy.filter({hasText:"HistoryLeaveThis"}).waitFor();
  await b.page.locator(text).press("Control+End");
  await b.page.locator(text).press("Enter");
  const fragment = copy.locator("p").filter({hasText:"HistoryRecoverThis"});
  await fragment.click();
  await fragment.evaluate(node => {
    const range = document.createRange();
    range.selectNodeContents(node);
    const selection = window.getSelection();
    selection.removeAllRanges();
    selection.addRange(range);
  });
  await b.page.waitForFunction(() => window.getSelection()?.toString() === "HistoryRecoverThis");
  await b.page.locator("#document-recovery-insert").click();
  await b.page.locator("#document-recovery-status").filter({hasText:"Фрагмент перенесён."}).waitFor();
  await saved(b.page);
  await has(a.page,"HistoryRecoverThis");
  await lacks(a.page,"HistoryLeaveThis","HistoryOwnerMarker","HistoryPeerMarker");
  await r.page.reload();
  await has(r.page,"HistoryRecoverThis");
  await lacks(r.page,"HistoryLeaveThis");
  const audit = await a.page.request.get(origin + "/api/spaces/1/audit");
  assert.ok(audit.ok());
  assert.ok((await audit.json()).events.some(event => event.action === "document.restore" && event.objectId === id));
  console.log("PASS coauthor selectively recovers local changes after collaborative rollback; reader sees accepted fragment and owner audit records restore");

  // Reuse the reader already mounted in this protected fixture. Both selected
  // saved versions predate the current live generation, so current edits
  // cannot modify their immutable saved body. No new browser or database.
  const versionHeader="x-phara-document-version-cache";
  if(!await r.page.locator("#document-actions-menu").evaluate(node=>node.open))await r.page.locator("#document-actions-menu > summary").click();
  await r.page.locator("#document-history-open").click();
  const pickSaved=async(version,expected,prior)=>{
    const seen=r.page.waitForResponse(response=>response.url()===url+"/versions/"+version&&response.request().method()==="GET"&&response.request().headers()[versionHeader]==="1");
    await r.page.locator("#document-history-list button").filter({hasText:new RegExp("^Версия "+version+" ·")}).click();
    const response=await seen;
    assert.equal(response.status(),expected);
    assert.equal(response.request().headers()["if-none-match"],prior);
    assert.equal(response.headers()["cache-control"],"no-store");
    const tag=response.headers().etag;assert.match(tag,/^"phara-document-version-v1-[0-9a-f]{64}"$/);
    await r.page.locator("#document-history-preview").waitFor();
    await r.page.locator("#document-history-title").filter({hasText:new RegExp("^Версия "+version+" ·")}).waitFor();
    return tag;
  };
  const initialTag=await pickSaved(initial.currentVersion,200,undefined);
  assert.equal(await pickSaved(initial.currentVersion,304,initialTag),initialTag);
  const groupedTag=await pickSaved(grouped.currentVersion,200,undefined);
  assert.notEqual(groupedTag,initialTag);
  const previewBody=r.page.locator("#document-history-editor .tiptap");
  await previewBody.filter({hasText:"HistoryOwnerMarker"}).waitFor();
  await previewBody.filter({hasText:"HistoryPeerMarker"}).waitFor();
  assert.equal(await pickSaved(initial.currentVersion,304,initialTag),initialTag);
  assert.ok(!(await previewBody.innerText()).includes("HistoryOwnerMarker"));
  console.log("PASS protected compiled saved-version reader repeated empty 304 and exact version separation");

  await r.context.close();
  await b.context.close();
  await a.context.close();
} finally {
  if (seeded) sql("DELETE FROM phara_web_sessions WHERE token_hash=decode('" + digest + "','hex'); DELETE FROM phara_team_members WHERE team_id=1 AND account_id=1;");
  await browser.close();
}
