import { assertFixedWorkspaceRecovery } from "./fixed-workspace-sql.mjs";
assertFixedWorkspaceRecovery();
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { spawnSync } from "node:child_process";
import { createHash, randomBytes, randomUUID } from "node:crypto";
import { setTimeout as sleep } from "node:timers/promises";
import { chromium } from "playwright-core";

const origin = process.env.PHARA_LOAD_URL;
if (origin !== "http://127.0.0.1:8081" || process.env.GITHUB_ACTIONS !== "true") {
  throw new Error("Collaboration recovery acceptance requires isolated CI");
}
const fixture = JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE, "utf8"));
const editors = fixture.users.filter(user => user.role === "editor" && user.space === 1).slice(0, 2);
const reader = fixture.users.find(user => user.role === "reader" && user.space === 1);
assert.equal(editors.length, 2);
assert.ok(reader);
const browser = await chromium.launch({ executablePath: process.env.PHARA_LOAD_BROWSER, headless: true });
const content = "#document-editor .tiptap";
const route = id => origin + "/api/spaces/1/documents/" + id;
const account = user => Number(/^load-(\d+)@example\.test$/.exec(user.email)[1]) + 1;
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
  const text = await page.locator(content).innerText();
  for (const marker of markers) assert.ok(!text.includes(marker), "unexpected unaccepted edit " + marker);
}
async function append(page, marker) {
  const editor = page.locator(content);
  await editor.press("Control+End");
  await editor.press("Enter");
  await page.keyboard.insertText(marker);
  await has(page, marker);
}
async function saved(page) {
  await page.locator("#document-status").filter({ hasText: "Изменения сохранены." }).waitFor();
}
function sql(statement) {
  const result = spawnSync("docker", ["run", "--rm", "-i", "--network", "host", "-e", "PGPASSWORD=fixture",
    "postgres:17.12", "psql", "-XAtq", "-h", "127.0.0.1", "-p", "55432", "-U", "phara", "-d", "phara", "--set=ON_ERROR_STOP=1"],
    { input: statement, encoding: "utf8", timeout: 15000 });
  assert.equal(result.status, 0, "fixture DB operation failed");
  return result.stdout.trim();
}
function cli(token, status, args, input) {
  const result = spawnSync("docker", ["exec", "-i", "-e", "PHARA_TOKEN", "-e", "PHARA_URL=" + origin,
    "phara-workspace-ci", "/usr/local/bin/phara", ...args],
    { input, env: { ...process.env, PHARA_TOKEN: token }, encoding: "utf8", timeout: 20000 });
  assert.equal(result.status, status, "real CLI " + args[1] + " exit status");
  return result.stdout.trim() ? JSON.parse(result.stdout) : undefined;
}
async function manager(page, method, path, data) {
  const response = await page.request.fetch(origin + path, { method, headers: { Origin: origin }, data });
  assert.equal(response.status(), 200, "team membership change must succeed");
}

async function verifyGenerationRaces(a, b) {
  // Use untouched collaborative documents well outside the smoke-test folder.
  for (const [id, order] of [[1805, "connect-first"], [1810, "switch-first"], [1815, "concurrent"]]) {
    const path = route(id);
    const original = await (await a.page.request.get(path)).json();
    assert.equal(original.mode, "collaborative");
    const oldGeneration = original.generation;
    const aClient = randomUUID(), bClient = randomUUID();
    const aSync = path + `/sync?client=${aClient}&generation=${oldGeneration}`;
    const bSync = path + `/sync?client=${bClient}&generation=${oldGeneration}`;
    const start = await a.page.request.get(aSync);
    assert.equal(start.status(), 200);
    const state = await start.json();
    const transition = () => a.page.request.post(path + "/mode", {
      headers: { Origin: origin }, data: { mode: "manual", client: aClient,
        expectedVersion: state.version, expectedGeneration: state.generation,
        expectedRevision: state.revision, expectedDraftRevision: 0 },
    });
    const connect = () => b.page.request.get(bSync);
    let connected, switched;
    if (order === "connect-first") { connected = await connect(); switched = await transition(); }
    else if (order === "switch-first") { switched = await transition(); connected = await connect(); }
    else [connected, switched] = await Promise.all([connect(), transition()]);
    if (connected.status() === 200) {
      assert.equal(switched.status(), 409);
      assert.equal((await switched.json()).error, "collaboration-active-editors");
      assert.equal(order === "switch-first", false);
      assert.equal((await b.page.request.delete(bSync, { headers: { Origin: origin } })).status(), 204);
      switched = await transition();
    } else {
      assert.equal(order === "connect-first", false);
      assert.equal(connected.status(), 409);
      assert.equal((await connected.json()).error, "collaboration-reset");
    }
    assert.equal(switched.status(), 200);
    const next = await switched.json();
    assert.equal(next.mode, "manual");
    assert.ok(next.generation > oldGeneration);
    assert.equal(next.version, original.version);
    assert.deepEqual(next.published, original.published);
    const late = await b.page.request.get(bSync);
    assert.equal(late.status(), 409);
    assert.equal((await late.json()).error, "collaboration-reset");
    assert.equal(sql(`SELECT count(*) FROM phara_collaboration_sessions WHERE document_id=${id}`), "0");
  }
  console.log("PASS both ordered and concurrent connection/transition races serialize; stale generation cannot reconnect");
}

async function verifyFinalSaveGate(a, r) {
  const id = 1806, path = route(id);
  await open(a.page, id);
  const initial = await (await a.page.request.get(path)).json();
  assert.equal(initial.mode, "manual");
  let release, intercepted;
  const held = new Promise(resolve => { release = resolve; });
  const draftStarted = new Promise(resolve => { intercepted = resolve; });
  let modeRequests = 0;
  const observeMode = request => { if (request.url() === path + "/mode" && request.method() === "POST") modeRequests++; };
  const blockDraft = async route => {
    if (route.request().method() !== "PUT") return route.continue();
    intercepted();
    await held;
    await route.fulfill({ status: 503, contentType: "application/json", body: '{"error":"server"}' });
  };
  a.page.on("request", observeMode);
  await a.page.route(path + "/draft", blockDraft);
  try {
    await append(a.page, "PendingFinalSaveMarker");
    await a.page.locator("#document-actions-menu > summary").click();
    await a.page.locator("#document-mode").click();
    await Promise.race([draftStarted, sleep(10000).then(() => { throw new Error("Final draft save did not start"); })]);
    assert.equal(await a.page.locator("#document-mode").isEnabled(), false);
    assert.equal(modeRequests, 0);
    assert.equal((await (await a.page.request.get(path)).json()).draft, null);
  } finally { release(); }
  await a.page.locator("#document-transition-status").filter({ hasText: "Дождитесь сохранения правок перед сменой режима." }).waitFor();
  await a.page.unroute(path + "/draft", blockDraft);
  const afterFailure = await (await a.page.request.get(path)).json();
  assert.equal(afterFailure.mode, "manual");
  assert.equal(afterFailure.generation, initial.generation);
  assert.equal(modeRequests, 0);
  await has(a.page, "PendingFinalSaveMarker");
  if (!await a.page.locator("#document-actions-menu").evaluate(node => node.open)) await a.page.locator("#document-actions-menu > summary").click();
  a.page.once("dialog", dialog => dialog.accept());
  await a.page.locator("#document-mode").click();
  await a.page.locator("#document-transition-status").filter({ hasText: "Совместное редактирование включено." }).waitFor();
  assert.equal(modeRequests, 1);
  a.page.off("request", observeMode);
  await open(r.page, id, false);
  await has(r.page, "PendingFinalSaveMarker");
  console.log("PASS delayed and failed final draft save prevents transition; retry saves the marker before switching mode");
}

try {
  const a = await session(editors[0]);
  const b = await session(editors[1]);
  const r = await session(reader);
  await open(a.page, 15);
  await open(b.page, 15);
  await saved(a.page);
  await saved(b.page);

  // The server accepts the write, but the client never receives its acknowledgement.
  let attempts = 0;
  let accepted = false;
  const pattern = url => url.pathname === "/api/spaces/1/documents/15/sync";
  const dropFirst = async intercepted => {
    if (intercepted.request().method() !== "POST") return intercepted.continue();
    attempts++;
    if (attempts === 1) {
      const response = await intercepted.fetch();
      accepted = response.ok();
      return intercepted.abort("connectionreset");
    }
    await intercepted.continue();
  };
  await b.page.route(pattern, dropFirst);
  await append(b.page, "AcceptedButAckLost");
  await has(a.page, "AcceptedButAckLost");
  await saved(b.page);
  assert.ok(accepted && attempts >= 2, "server accepted a retry of the unacknowledged operation");
  assert.equal((await a.page.locator(content).innerText()).split("AcceptedButAckLost").length - 1, 1);
  await b.page.unroute(pattern, dropFirst);
  console.log("PASS lost acknowledgement causes idempotent retry without duplicate content");

  // Wait for the real server's detection deadline and test the transition gate.
  await a.page.locator("#document-editors").filter({ hasText: editors[1].email.split("@")[0] }).waitFor();
  await b.context.setOffline(true);
  await b.page.locator("#document-status").filter({ hasText: "Связь потеряна" }).waitFor();
  await append(b.page, "OfflineChooseThis");
  await append(b.page, "OfflineLeaveThis");
  await b.page.locator("#document-status").filter({ hasText: "Правки сохранены на этом устройстве." }).waitFor();
  await lacks(a.page, "OfflineChooseThis", "OfflineLeaveThis");
  await a.page.locator("#document-editors").filter({ hasText: "потеряна связь" }).waitFor();
  const presence = await a.page.waitForResponse(response => response.url().startsWith(route(15) + "/editors?"));
  const peer = (await presence.json()).find(item => item.email === editors[1].email);
  assert.ok(peer?.waitUntil);
  const deadline = Date.parse(peer.waitUntil);
  const stateResponse = await a.page.waitForResponse(response => response.url().startsWith(route(15) + "/sync?") && response.ok());
  const state = await stateResponse.json();
  const client = new URL(stateResponse.url()).searchParams.get("client");
  assert.ok(client);
  const delay = deadline - Date.now() - 1500;
  assert.ok(delay > 0, "capture server deadline before expiry");
  await sleep(delay);
  assert.equal(await a.page.locator("#document-mode").isEnabled(), false);
  const premature = await a.page.request.post(route(15) + "/mode", {
    headers: { Origin: origin },
    data: { mode: "manual", client, expectedVersion: state.version, expectedGeneration: state.generation,
      expectedRevision: state.revision, expectedDraftRevision: 0 },
  });
  assert.equal(premature.status(), 409);
  assert.equal((await premature.json()).error, "collaboration-active-editors");
  await a.page.locator("#document-mode:not([disabled])").waitFor({ state: "attached", timeout: 15000 });
  assert.ok(Date.now() >= deadline);
  await a.page.locator("#document-actions-menu > summary").click();
  a.page.once("dialog", dialog => dialog.accept());
  await a.page.locator("#document-mode").click();
  await a.page.locator("#document-transition-status").filter({ hasText: "Включена ручная публикация." }).waitFor();
  await b.context.setOffline(false);
  await b.page.locator("#document-recovery-open").waitFor();
  await lacks(b.page, "OfflineChooseThis", "OfflineLeaveThis");
  await b.page.locator("#document-recovery-open").click();
  const copy = b.page.locator("#document-recovery-editor .tiptap");
  await copy.filter({ hasText: "OfflineChooseThis" }).waitFor();
  await copy.filter({ hasText: "OfflineLeaveThis" }).waitFor();
  await b.page.locator(content).press("Control+End");
  await b.page.locator(content).press("Enter");
  const fragment = copy.locator("p").filter({ hasText: "OfflineChooseThis" });
  await fragment.click();
  await fragment.evaluate(node => {
    const range = document.createRange();
    range.selectNodeContents(node);
    const selected = window.getSelection();
    selected.removeAllRanges();
    selected.addRange(range);
  });
  await b.page.waitForFunction(() => window.getSelection()?.toString() === "OfflineChooseThis");
  await b.page.locator("#document-recovery-insert").click();
  await b.page.locator("#document-recovery-status").filter({ hasText: "Фрагмент перенесён." }).waitFor();
  await has(b.page, "OfflineChooseThis");
  await lacks(b.page, "OfflineLeaveThis");
  await open(r.page, 15, false);
  await lacks(r.page, "OfflineChooseThis", "OfflineLeaveThis");
  await b.page.locator("#publish-document:not([disabled])").click();
  await b.page.locator("#document-status").filter({ hasText: "Документ опубликован." }).waitFor();
  await open(r.page, 15, false);
  await has(r.page, "OfflineChooseThis");
  await lacks(r.page, "OfflineLeaveThis");
  console.log("PASS server grace deadline blocks premature transition; selected offline fragment remains recoverable and publishes alone");

  // On a fresh collaborative fixture, revoke only editor B, then restore the grant.
  await open(a.page, 20);
  await open(b.page, 20);
  await saved(a.page);
  await saved(b.page);
  const aID = account(editors[0]), bID = account(editors[1]);
  const initialLeader = sql("SELECT is_leader FROM phara_team_members WHERE team_id=1 AND account_id=" + aID);
  assert.ok(initialLeader === "t" || initialLeader === "f");
  sql("UPDATE phara_team_members SET is_leader=true WHERE team_id=1 AND account_id=" + aID);
  let removed = false;
  const memberRoute = "/api/auth/teams/1/members";
  try {
    await b.context.setOffline(true);
    await append(b.page, "RevokedLocalMarker");
    await b.page.locator("#document-status").filter({ hasText: "Правки сохранены на этом устройстве." }).waitFor();
    await manager(a.page, "DELETE", memberRoute + "/" + bID);
    removed = true;
    await b.context.setOffline(false);
    // Removing the only team grant removes reading as well as writing. The
    // mounted private document must disappear, even if the scope authority
    // response arrives before the collaboration sync sees its denial.
    await b.page.locator("#spaces-directory:not([hidden])").waitFor();
    assert.equal(await b.page.locator(content).count(),0);
    assert.equal((await b.page.request.get(origin+"/api/spaces/1")).status(),404);
    const retained=await b.page.evaluate(prefix=>Object.keys(localStorage).filter(key=>key.startsWith(prefix)).map(key=>{const value=JSON.parse(localStorage.getItem(key));return {confirmed:value.confirm===true,hasUpdate:typeof value.update==="string"&&value.update.length>0};}),"phara-collaboration:"+encodeURIComponent(editors[1].email)+":/api/spaces/1/documents/20:");
    assert.ok(retained.some(copy=>copy.confirmed&&copy.hasUpdate),"revoked device update must require explicit confirmation");
    await lacks(a.page, "RevokedLocalMarker");
    await manager(a.page, "PUT", memberRoute, { email: editors[1].email });
    removed = false;
    const authority=await b.page.request.get(origin+"/api/spaces/1");assert.equal(authority.status(),200);assert.equal((await authority.json()).role,"editor");
    const detail=await b.page.request.get(route(20));assert.equal(detail.status(),200);assert.equal((await detail.json()).canEdit,true);
    await open(b.page,20,false);
    await b.page.locator("#recover-collaboration").waitFor();
    await lacks(a.page, "RevokedLocalMarker");await lacks(b.page,"RevokedLocalMarker");
    assert.equal(await b.page.locator(content).getAttribute("contenteditable"), "false");
    await b.page.locator("#recover-collaboration").click();
    await saved(b.page);
    await has(a.page, "RevokedLocalMarker");
    console.log("PASS revoked local edits remain private until permission returns and the author explicitly confirms");
  } finally {
    if (removed) await manager(a.page, "PUT", memberRoute, { email: editors[1].email });
    sql("UPDATE phara_team_members SET is_leader=" + (initialLeader === "t" ? "true" : "false") + " WHERE team_id=1 AND account_id=" + aID);
  }

  // Direct CLI save must update an active browser and reject the stale version.
  const token = randomBytes(32).toString("base64url");
  const digest = createHash("sha256").update(token).digest("hex");
  sql("INSERT INTO phara_cli_connections(account_id,token_hash,expires_at) VALUES (" + aID +
    ",decode('" + digest + "','hex'),now()+interval '1 hour')");
  try {
    const doc = cli(token, 0, ["doc", "get", "20", "--json"]);
    const changed = doc.markdown + "\n\nDirectCLIMarker\n";
    cli(token, 0, ["doc", "save", "20", "--version", doc.version, "--file", "-", "--json"], changed);
    await has(a.page, "DirectCLIMarker");
    await has(b.page, "DirectCLIMarker");
    cli(token, 5, ["doc", "save", "20", "--version", doc.version, "--file", "-", "--json"], changed + "StaleCLIMarker");
    await open(r.page, 20, false);
    await has(r.page, "DirectCLIMarker", "RevokedLocalMarker");
    await lacks(r.page, "StaleCLIMarker");
    console.log("PASS direct CLI update reaches active collaborators and stale version is rejected");
  } finally {
    sql("DELETE FROM phara_cli_connections WHERE token_hash=decode('" + digest + "','hex')");
  }
  await verifyGenerationRaces(a, b);
  await verifyFinalSaveGate(a, r);
  await a.context.close();
  await b.context.close();
  await r.context.close();
} finally {
  await browser.close();
}
