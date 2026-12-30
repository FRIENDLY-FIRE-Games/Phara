import { assertFixedWorkspaceRecovery } from "./fixed-workspace-sql.mjs";
assertFixedWorkspaceRecovery();
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { spawnSync } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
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
const ownerToken = randomBytes(32).toString("base64url");
const ownerDigest = createHash("sha256").update(ownerToken).digest("hex");
let ownerSeeded = false;
function sql(statement) {
  const result = spawnSync("docker",["run","--rm","-i","--network","host","-e","PGPASSWORD=fixture",
    "postgres:17.12","psql","-XAtq","-h", "127.0.0.1", "-p", "55432", "-U", "phara", "-d", "phara","--set=ON_ERROR_STOP=1"],
    {input:statement,encoding:"utf8",timeout:15000});
  assert.equal(result.status,0,"fixture DB operation failed");
  return result.stdout.trim();
}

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
  const tabOrder = page => page.locator("#task-tab-strip [data-task-layout]").evaluateAll(buttons => buttons.map(button => button.dataset.taskLayout));
  await a.locator('[data-task-layout="table"]').click();
  assert.deepEqual((await tabOrder(a)).slice(0, 2), ["table", "board"]);
  const tabSource=await a.locator('[data-tab-id="board"] [data-task-layout]').boundingBox(),tabTarget=await a.locator('[data-tab-id="table"]').boundingBox();
  await a.mouse.move(tabSource.x+tabSource.width/2,tabSource.y+tabSource.height/2);await a.mouse.down();await a.mouse.move(tabTarget.x+tabTarget.width/4,tabTarget.y+tabTarget.height/2,{steps:10});
  const tabLine=a.locator('[data-drag-indicator="line"]');await tabLine.waitFor();const tabLineBounds=await tabLine.boundingBox();
  assert.ok(tabLineBounds && tabLineBounds.width<=4.1 && tabLineBounds.height>tabLineBounds.width*3,"ordinary tab reorder shows a thin line");
  assert.ok(Math.abs(tabLineBounds.x+tabLineBounds.width/2-tabTarget.x)<1.5,"line is centered at the left insertion edge");
  assert.equal(await a.locator('[data-drag-indicator="container"]').count(),0);await a.mouse.up();
  assert.deepEqual((await tabOrder(a)).slice(0, 2), ["board", "table"]);
  await a.locator('[data-task-layout="table"]').focus();
  await a.keyboard.press("Alt+ArrowLeft");
  assert.deepEqual((await tabOrder(a)).slice(0, 2), ["table", "board"]);
  // The documented non-remappable Delete command hides a focused tab; restore it via the actual picker.
  await a.locator('[data-task-layout="board"]').focus();await a.keyboard.press("Delete");assert.equal(await a.locator('[data-task-layout="board"]').count(),0);
  await a.locator("#task-tab-add").click();await a.locator('[data-task-tab-open="board"]').click();await a.locator('[data-task-layout="board"]').waitFor();
  await a.locator('[data-task-layout="board"]').click();
  await a.locator("#task-board").waitFor();
  await a.locator('[data-tab-id="board"] .task-tab-close').click();
  assert.equal(await a.locator('[data-task-layout="board"]').count(), 0);
  assert.equal(await a.locator('#task-tab-strip [aria-pressed="true"]').count(), 1);
  await a.reload();
  await a.locator('button[data-view="tasks"]').click();
  await a.locator('[data-task-layout="table"]').waitFor();
  assert.equal(await a.locator('[data-task-layout="board"]').count(), 0, "closed tabs remain closed after reload");
  await a.locator("#task-tab-add").click();
  await a.locator('[data-task-tab-open="board"]').click();
  await a.locator("#task-board").waitFor();
  assert.equal(await a.locator('[data-task-layout="board"]').getAttribute("aria-pressed"), "true");
  await a.locator("#task-tab-add").click();
  await a.keyboard.press("Escape");
  assert.equal(await a.locator("#task-tab-menu").isVisible(), false);
  await a.locator('[data-task-layout="table"]').click();
  await a.setViewportSize({width:390,height:844});
  assert.ok(await a.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 2));
  await a.locator("#task-tab-add").click();
  await a.locator("#task-tab-menu").waitFor();
  await a.keyboard.press("Escape");
  await a.setViewportSize({width:1280,height:850});
  console.log("PASS modular task tab order, drag, keyboard, closing/restoring, reload and mobile");
  await a.locator('[data-task-layout="board"]').click();
  const workflow = (await (await a.request.get(origin + "/api/spaces/1/tasks")).json()).workflow;
  const start = workflow.statuses.find(status => status.start);
  assert.ok(start);
  assert.equal(await a.locator(`#task-board [data-status-id="${start.id}"] #task-create-open`).count(), 1);
  assert.equal(await a.locator("#task-list-create-slot").isVisible(), false);
  assert.equal(await a.locator("#task-mine-filter").isVisible(), false);
  await a.locator("#task-filters-panel > summary").click();
  await a.locator("#task-mine-filter").waitFor();
  await a.locator("#task-view-select").waitFor();
  await a.keyboard.press("Escape");
  assert.equal(await a.locator("#task-mine-filter").isVisible(), false);
  await a.locator("#task-create-open").click();
  await a.locator("#task-inline-create #task-create").waitFor();
  assert.equal(await a.locator("#task-create-dialog").evaluate(dialog=>dialog.open),false);
  await a.locator("#task-inline-create button").filter({hasText:"Все поля"}).click();
  await a.locator('#task-create input[name="title"]').fill(title);
  await a.locator('#task-create .compact-prosemirror').fill("A task created in the actual browser.");
  await a.locator("#task-create button[type=submit]").click();
  await a.locator("#task-board .task-board-card").filter({hasText:title}).locator(":scope > button").click();
  await a.locator("#task-title").filter({hasText:title}).waitFor();
  const number = (await a.locator("#task-number").innerText()).match(/LOAD1-\d+/)?.[0];
  assert.ok(number);

  await a.locator("#task-edit-open").click();
  await a.locator("#task-edit").waitFor();
  await a.locator('#task-edit select[name="status"]').selectOption({index:1});
  await a.locator('#task-edit select[name="assignee"]').selectOption({label:editors[1].email.split("@")[0]+" (@"+editors[1].email.split("@")[0]+")"});
  await a.locator("#task-edit-fields").getByLabel("Legacy estimate", {exact:false}).fill("42.5");
  await a.locator("#task-edit button[type=submit]").click();
  await a.locator("#task-meta").filter({hasText:editors[1].email.split("@")[0]}).waitFor();
  await a.locator("#task-field-values").filter({hasText:"42.5"}).waitFor();
  console.log("PASS task creation, status transition, assignee and numeric custom field");

  // Closed board cards must stay lightweight; status selection remains keyboard accessible.
  await a.locator("#task-card-back").click();
  await a.locator('[data-task-layout="board"]').click();
  const boardCard = a.locator("#task-board .task-board-card").filter({hasText:number});
  await boardCard.waitFor();
  assert.ok(await a.locator("#task-board .task-board-card").count() > 1);
  assert.equal(await a.locator("#task-board .task-board-move form").count(), 0);
  assert.equal(await boardCard.getAttribute("data-movable"), "");
  assert.equal(await boardCard.locator(":scope > button:first-child").getAttribute("data-drag-handle"), "");
  await boardCard.locator(".task-board-move > summary").press("Enter");
  const boardStatus = boardCard.locator(".task-board-move select");
  await boardStatus.waitFor();
  await boardStatus.selectOption({index:1});
  const targetStatus = await boardStatus.inputValue();
  await boardCard.locator(".task-board-move button[type=submit]").click();
  await a.locator(`#task-board [data-status-id="${targetStatus}"] .task-board-card`).filter({hasText:number}).waitFor();
  await a.locator('#task-board[aria-busy="false"]').waitFor();
  const boardId=Number(await boardCard.getAttribute("data-task-id")),boardURL=origin+"/api/spaces/1/tasks/"+boardId;
  const beforeDrag=await (await a.request.get(boardURL)).json();
  const dragStatus=workflow.statuses.find(status=>status.id!==beforeDrag.statusId&&(!workflow.restricted||workflow.transitions.some(rule=>rule.from===beforeDrag.statusId&&rule.to===status.id)));
  assert.ok(dragStatus,"fixture must expose an actual allowed status transition");
  const targetColumn=a.locator(`#task-board [data-status-id="${dragStatus.id}"]`);
  await boardCard.scrollIntoViewIfNeeded();await targetColumn.scrollIntoViewIfNeeded();
  const dragSource=await boardCard.locator(":scope > button:first-child").boundingBox(),dragTarget=await targetColumn.boundingBox();
  await a.mouse.move(dragSource.x+Math.min(16,dragSource.width/2),dragSource.y+dragSource.height/2);await a.mouse.down();await a.mouse.move(dragTarget.x+dragTarget.width/2,dragTarget.y+Math.min(90,dragTarget.height/2),{steps:10});
  await a.locator('[data-drag-indicator="container"]').waitFor();
  assert.equal((await (await a.request.get(boardURL)).json()).version,beforeDrag.version,"server version remains unchanged before pointerup");
  assert.equal(await a.locator(`#task-board [data-status-id="${beforeDrag.statusId}"] [data-task-id="${boardId}"]`).count(),1);
  const responsePromise=a.waitForResponse(response=>response.url()===boardURL&&response.request().method()==="PUT");
  await a.mouse.up();const dragResponse=await responsePromise;assert.ok(dragResponse.ok(),await dragResponse.text());
  assert.deepEqual(dragResponse.request().postDataJSON(),{version:beforeDrag.version,statusId:dragStatus.id});
  const afterDrag=await dragResponse.json();assert.equal(afterDrag.statusId,dragStatus.id);assert.equal(afterDrag.version,beforeDrag.version+1);
  await targetColumn.locator(`[data-task-id="${boardId}"]`).waitFor();
  const stale=await a.request.put(boardURL,{headers:{Origin:origin},data:{version:beforeDrag.version,statusId:beforeDrag.statusId}});
  assert.equal(stale.status(),409);assert.equal((await stale.json()).error,"task-version-conflict");
  assert.equal((await (await a.request.get(boardURL)).json()).statusId,dragStatus.id);
  await boardCard.locator(":scope > button").click();
  await a.locator("#task-title").filter({hasText:title}).waitFor();
  console.log("PASS lazy board status control, keyboard move, actual pointer status/CAS and stale rejection");

  await a.locator("#task-document-search input").fill(docTitle);
  await a.locator("#task-document-search button[type=submit]").click();
  await a.locator("#task-document-results").getByRole("button",{name:`Связать с документом «${docTitle}»`}).click();
  await a.locator("#task-document-list").filter({hasText:docTitle}).waitFor();
  await a.locator("#task-attachment-content input[type=file]").setInputFiles({
    name:filename, mimeType:"text/plain", buffer:Buffer.from("This is an isolated CI attachment.\n"),
  });
  await a.locator("#task-attachment-content").getByRole("button",{name:"Прикрепить файл"}).click();
  await a.locator("#task-attachment-content").getByRole("link",{name:filename}).waitFor();
  await a.locator("#task-comment-form .compact-prosemirror").fill(note);
  await a.locator("#task-comment-form button[type=submit]").click();
  await a.locator("#task-comment-list").filter({hasText:note}).waitFor();
  console.log("PASS linked document, attachment and discussion");

  const b = await session(editors[1]);
  await b.locator("#task-notification-toggle").click();
  await b.locator("#task-notification-popover").waitFor();
  const notification = b.locator("#task-notification-popover-list button").filter({hasText:title}).first();
  await notification.waitFor();
  await notification.click();
  await b.locator("#task-notification-popover").waitFor({state:"hidden"});
  await b.locator("#task-title").filter({hasText:title}).waitFor();
  await b.locator("#task-comment-list").filter({hasText:note}).waitFor();
  console.log("PASS assigned user receives and opens a real notification");

  const r = await session(reader);
  const denied=await r.request.put(boardURL,{headers:{Origin:origin},data:{version:afterDrag.version,statusId:beforeDrag.statusId}});assert.equal(denied.status(),403);
  await searchCard(r, number);
  await r.locator("#task-document-list").filter({hasText:docTitle}).waitFor();
  await r.locator("#task-comment-list").filter({hasText:note}).waitFor();
  await r.locator("#task-attachment-content").getByRole("link",{name:filename}).waitFor();
  assert.equal(await r.locator("#task-edit-open").isVisible(), false);
  assert.equal(await r.locator("#task-comment-form").isVisible(), false);
  assert.equal(await r.locator("#task-attachment-content input[type=file]").count(), 0);

  // Author can edit their own comment; reader and another editor cannot edit or hide it.
  const sourceRow = a.locator("#task-comment-list > li").filter({hasText:note});
  const sourceComment = await sourceRow.getAttribute("data-comment-id");
  assert.ok(sourceComment);
  const own = a.locator('[data-comment-id="' + sourceComment + '"]');
  const other = b.locator('[data-comment-id="' + sourceComment + '"]');
  assert.equal(await other.getByRole("button",{name:"Изменить комментарий"}).count(),0);
  assert.equal(await other.getByRole("button",{name:"Скрыть комментарий"}).count(),0);
  assert.equal(await r.locator('[data-comment-id="' + sourceComment + '"] button').count(),0);
  await own.getByRole("button",{name:"Изменить комментарий"}).click();
  const updatedNote = "CI author edited discussion";
  await own.getByRole("textbox",{name:"Редактировать комментарий"}).fill(updatedNote);
  await own.getByRole("button",{name:"Сохранить комментарий"}).click();
  await own.locator(".task-comment-body").filter({hasText:updatedNote}).waitFor();
  await own.locator("time").filter({hasText:"Изменён"}).waitFor();
  await r.locator("#task-discussion-refresh").click();
  await r.locator('[data-comment-id="' + sourceComment + '"] .task-comment-body').filter({hasText:updatedNote}).waitFor();

  // Owner moderation uses the actual MFA owner role in the disposable fixture.
  assert.equal(sql("SELECT count(*) FROM phara_team_members WHERE team_id=1 AND account_id=1"),"0");
  sql("INSERT INTO phara_team_members(team_id,account_id) VALUES(1,1); " +
    "INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES(decode('" + ownerDigest + "','hex'),1,now()+interval '1 hour',true)");
  ownerSeeded = true;
  const peerNote = "CI peer comment to moderate";
  await b.locator("#task-comment-form .compact-prosemirror").fill(peerNote);
  await b.locator("#task-comment-form button[type=submit]").click();
  const peerRow = b.locator("#task-comment-list > li").filter({hasText:peerNote});
  await peerRow.waitFor();
  const peerComment = await peerRow.getAttribute("data-comment-id");
  assert.ok(peerComment);
  const owner = await session({token:ownerToken});
  await searchCard(owner,number);
  const moderation = owner.locator('[data-comment-id="' + peerComment + '"]');
  await moderation.filter({hasText:peerNote}).waitFor();
  assert.equal(await moderation.getByRole("button",{name:"Изменить комментарий"}).count(),0);
  owner.once("dialog", dialog => dialog.accept());
  await moderation.getByRole("button",{name:"Скрыть комментарий"}).click();
  await moderation.filter({hasText:"Комментарий скрыт владельцем."}).waitFor();

  a.once("dialog", dialog => dialog.accept());
  await own.getByRole("button",{name:"Удалить комментарий"}).click();
  await own.filter({hasText:"Комментарий удалён автором."}).waitFor();
  const [refreshed] = await Promise.all([
    r.waitForResponse(response => response.url().endsWith("/comments") && response.request().method() === "GET"),
    r.locator("#task-discussion-refresh").click(),
  ]);
  assert.ok(refreshed.ok());
  const discussion = (await refreshed.json()).comments;
  const removed = discussion.find(comment => String(comment.id) === sourceComment);
  const hidden = discussion.find(comment => String(comment.id) === peerComment);
  assert.equal(removed.state,"removed");
  assert.equal(hidden.state,"hidden");
  assert.ok(!removed.body && !hidden.body, "removed or hidden body must not leak to reader");
  await r.locator('[data-comment-id="' + sourceComment + '"]').filter({hasText:"Комментарий удалён автором."}).waitFor();
  await r.locator('[data-comment-id="' + peerComment + '"]').filter({hasText:"Комментарий скрыт владельцем."}).waitFor();
  const audit = await owner.request.get(origin + "/api/spaces/1/audit");
  assert.ok(audit.ok());
  const events = (await audit.json()).events;
  assert.ok(events.some(e => e.action === "task.comment.remove" && String(e.objectId) === sourceComment));
  assert.ok(events.some(e => e.action === "task.comment.hide" && String(e.objectId) === peerComment));
  console.log("PASS author edit/remove and owner hide in real browser; other users cannot edit; hidden content not returned and moderation audit retained");


  await a.locator("#task-card-actions summary").click();
  await a.locator("#task-archive-button").click();
  await a.locator("#task-archive-button").filter({hasText:"Восстановить"}).waitFor();
  assert.equal(await a.locator("#task-edit-open").isVisible(), false);
  await a.locator("#task-archive-button").click();
  await a.locator("#task-archive-button").filter({hasText:"Архивировать"}).waitFor();
  await a.locator("#task-history-panel > summary").click();
  await a.locator("#task-history").filter({hasText:filename}).waitFor();
  console.log("PASS reader permissions, archive/restore and attachment history");
  // Workspace manager configures the same card fields for every member; editor changes
  // a custom numeric value directly on the board, no card details navigation.
  const layoutRoute=origin+"/api/spaces/1/task-board-fields";
  const originalLayout=await (await owner.request.get(layoutRoute)).json();
  const taskPage=await (await owner.request.get(origin+"/api/spaces/1/tasks")).json();
  const estimate=taskPage.numberFields.find(field=>field.name==="Legacy estimate");assert.ok(estimate);
  await owner.locator("#task-admin-tab").click();
  // Reorder only the unsaved workflow draft; the actual policy changes solely
  // on the existing explicit versioned whole-policy Save.
  const policyURL=origin+"/api/spaces/1/tasks/transitions";
  const originalPolicy=await (await owner.request.get(policyURL)).json();
  assert.ok(originalPolicy.statuses.length>=2);
  await owner.locator("#task-workflow > summary").click();
  const statusRows=owner.locator("#task-status-order > li"),statusIDs=()=>statusRows.evaluateAll(rows=>rows.map(row=>Number(row.dataset.id)));
  await statusRows.first().waitFor();await owner.locator("#task-workflow-form button[type=submit]").waitFor();
  const originalIDs=originalPolicy.statuses.map(status=>status.id);assert.deepEqual(await statusIDs(),originalIDs);
  const firstStatus=owner.locator(`#task-status-order > li[data-id="${originalIDs[0]}"]`),secondStatus=owner.locator(`#task-status-order > li[data-id="${originalIDs[1]}"]`);
  await firstStatus.scrollIntoViewIfNeeded();const firstBox=await firstStatus.boundingBox(),secondBox=await secondStatus.boundingBox(),labelBox=await firstStatus.locator(".status-order-number").boundingBox();assert.ok(firstBox&&secondBox&&labelBox);
  let policyWrites=0;owner.on("request",r=>{if(r.url()===policyURL&&r.method()==="PUT")policyWrites++;});
  async function draftDrag(){await owner.mouse.move(labelBox.x+labelBox.width/2,labelBox.y+labelBox.height/2);await owner.mouse.down();await owner.mouse.move(secondBox.x+secondBox.width/2,secondBox.y+secondBox.height-2,{steps:10});await owner.locator("[data-drag-preview].status-order-row").waitFor();await owner.locator('[data-drag-indicator="line"]:not([hidden])').waitFor();}
  await draftDrag();const line=await owner.locator('[data-drag-indicator="line"]').boundingBox();assert.ok(line&&line.height<=2.1&&line.width>20);assert.equal(await owner.locator('[data-drag-indicator="container"]').count(),0);
  assert.deepEqual(await firstStatus.evaluate(el=>{const r=el.getBoundingClientRect();return {x:r.x,y:r.y,width:r.width,height:r.height};}),firstBox);assert.deepEqual(await secondStatus.boundingBox(),secondBox);assert.deepEqual(await statusIDs(),originalIDs);
  await owner.keyboard.press("Escape");await owner.mouse.up();await owner.locator("[data-drag-preview].status-order-row").waitFor({state:"detached"});assert.deepEqual(await statusIDs(),originalIDs);assert.equal(policyWrites,0);
  await draftDrag();await owner.mouse.up();await owner.locator("[data-drag-preview].status-order-row").waitFor({state:"detached"});const reordered=[originalIDs[1],originalIDs[0],...originalIDs.slice(2)];assert.deepEqual(await statusIDs(),reordered);assert.equal(policyWrites,0);
  const notSaved=await (await owner.request.get(policyURL)).json();assert.equal(notSaved.version,originalPolicy.version);assert.deepEqual(notSaved.statuses,originalPolicy.statuses);
  const [policySaved]=await Promise.all([owner.waitForResponse(r=>r.url()===policyURL&&r.request().method()==="PUT"),owner.locator("#task-workflow-form button[type=submit]").click()]);assert.ok(policySaved.ok());assert.deepEqual((await policySaved.json()).statuses.map(status=>status.id),reordered);
  await owner.waitForFunction(()=>!document.querySelector("#task-admin-tab").disabled);assert.deepEqual((await (await owner.request.get(policyURL)).json()).statuses.map(status=>status.id),reordered);assert.equal(policyWrites,1);
  // Restore fixture order through its existing accessible up button and Save.
  await firstStatus.locator("button").first().focus();await owner.keyboard.press("Enter");assert.deepEqual(await statusIDs(),originalIDs);assert.equal(policyWrites,1);
  const [policyRestored]=await Promise.all([owner.waitForResponse(r=>r.url()===policyURL&&r.request().method()==="PUT"),owner.locator("#task-workflow-form button[type=submit]").click()]);assert.ok(policyRestored.ok());assert.deepEqual((await policyRestored.json()).statuses.map(status=>status.id),originalIDs);
  await owner.waitForFunction(()=>!document.querySelector("#task-admin-tab").disabled);assert.equal(policyWrites,2);assert.equal(await r.locator("#task-workflow").isVisible(),false);
  await owner.locator("#task-workflow > summary").click();
  console.log("PASS workflow status draft drag, thin insertion line, cancellation, explicit versioned Save and keyboard fallback");
  await owner.locator("#task-board-field-settings summary").click();
  await owner.locator('#task-board-field-settings input[value="field:'+estimate.id+'"]').check();
  await owner.locator('#task-board-field-settings input[value="status"]').check();
  const [layoutSaved]=await Promise.all([owner.waitForResponse(response=>response.url()===layoutRoute&&response.request().method()==="PUT"),owner.locator("#task-board-field-settings button[type=submit]").click()]);
  assert.ok(layoutSaved.ok());const newLayout=await layoutSaved.json();assert.ok(newLayout.fields.includes("field:"+estimate.id));
  await owner.waitForFunction(()=>!document.querySelector("#task-admin-tab").disabled);
  assert.ok(await owner.locator('#task-board-field-settings input[value="field:'+estimate.id+'"]').isEnabled(),"confirmed settings save must re-enable dynamic fields after the busy render");
  assert.ok(await owner.locator("#task-board-field-settings button[type=submit]").isEnabled());
  await a.locator("#task-card-back").click();
  await a.locator("#task-refresh").click();
  await a.locator('[data-task-layout="board"]').click();
  const editableCard=a.locator(".task-board-card").filter({hasText:number});
  const chip=editableCard.locator('[data-board-field="field:'+estimate.id+'"]');
  await chip.filter({hasText:"42.5"}).waitFor();await chip.click();
  await editableCard.locator('[data-edit-field="field:'+estimate.id+'"] [data-field-id="'+estimate.id+'"]').fill("43.5");
  await editableCard.locator('[data-edit-field="field:'+estimate.id+'"] button[type=submit]').click();
  await chip.filter({hasText:"43.5"}).waitFor();
  assert.equal(await a.locator("#task-card").isVisible(),false);
  await r.reload();await r.locator('button[data-view="tasks"]').click();await r.locator('[data-task-layout="board"]').click();
  const readOnlyCard=r.locator(".task-board-card").filter({hasText:number});
  // Reload clears the search and newest cards remain in the first page.
  await readOnlyCard.locator('[data-board-field="field:'+estimate.id+'"]').filter({hasText:"43.5"}).waitFor();
  assert.equal(await readOnlyCard.locator('button[data-board-field="field:'+estimate.id+'"]').count(),0);
  // The board itself may scroll horizontally; accessible avatar labels inside
  // its offscreen columns must never expand the entire mobile document.
  const mobileWidth = async page => {
    const dimensions = await page.evaluate(() => ({width:innerWidth, scroll:document.documentElement.scrollWidth}));
    assert.ok(dimensions.scroll <= dimensions.width + 2, `mobile document overflow: ${JSON.stringify(dimensions)}`);
  };
  await a.setViewportSize({width:390,height:844});await mobileWidth(a);
  const board = a.locator("#task-board");
  assert.ok(await board.evaluate(el => el.scrollWidth > el.clientWidth));
  assert.ok(await board.locator(".task-person .visually-hidden").count() > 0);
  assert.ok(await board.locator(".task-person .visually-hidden").evaluateAll(labels => labels.every(label => label.offsetParent && label.closest("#task-board").contains(label.offsetParent))));
  await board.evaluate(el => {el.scrollLeft=el.scrollWidth;});
  assert.ok(await board.evaluate(el=>el.scrollLeft>0));await mobileWidth(a);
  await r.setViewportSize({width:390,height:844});await mobileWidth(r);
  await r.locator("#task-board").evaluate(el=>{el.scrollLeft=el.scrollWidth;});await mobileWidth(r);
  // Long unbroken titles, inline editing, and the quick-create form must fit
  // their board column without introducing a second document scrollbar.
  const longTitle = "W".repeat(100);
  async function editBoardTitle(value) {
    await editableCard.locator('[data-board-field="title"]').click();
    await editableCard.locator('[data-edit-field="title"] input').fill(value);
    await mobileWidth(a);
    await editableCard.locator('[data-edit-field="title"] button[type=submit]').click();
    await editableCard.locator(".task-board-title").filter({hasText:value}).waitFor();
    await mobileWidth(a);
  }
  await editBoardTitle(longTitle);
  assert.ok(await editableCard.evaluate(el => el.scrollWidth <= el.clientWidth+2),"long title must wrap inside its card");
  await editBoardTitle(title);
  await a.locator("#task-create-open").click();
  const quickCreate = a.locator("#task-inline-create");
  await quickCreate.locator('input[name="title"]').fill(longTitle);
  await quickCreate.locator('[data-quick-field="assignee"]').click();
  await quickCreate.locator('select[name="assignee"]').selectOption({label:editors[1].email.split("@")[0]+" (@"+editors[1].email.split("@")[0]+")"});
  await quickCreate.locator('[data-quick-field="field:'+estimate.id+'"]').click();
  await quickCreate.locator('[data-field-id="'+estimate.id+'"]').fill("123456789.5");
  await mobileWidth(a);
  assert.ok(await quickCreate.evaluate(el=>el.scrollWidth<=el.clientWidth+2),"mobile quick-create fields must fit the column");
  await quickCreate.locator('input[name="title"]').press("Escape");
  await quickCreate.waitFor({state:"hidden"});await mobileWidth(a);
  await a.locator('[data-task-layout="table"]').click();await mobileWidth(a);
  await a.setViewportSize({width:1280,height:850});
  const restored=await owner.request.put(layoutRoute,{headers:{Origin:origin},data:{fields:originalLayout.fields,version:newLayout.version}});assert.ok(restored.ok());
  await owner.context().close();
  console.log("PASS shared board field settings, inline custom field edit, read-only view and mobile");
} finally {
  if (ownerSeeded) sql("DELETE FROM phara_web_sessions WHERE token_hash=decode('" + ownerDigest + "','hex'); DELETE FROM phara_team_members WHERE team_id=1 AND account_id=1;");
  await browser.close();
}
