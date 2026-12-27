import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";
const origin=process.env.PHARA_LOAD_URL;
if(origin!=="http://127.0.0.1:8081"||process.env.GITHUB_ACTIONS!=="true")throw Error("Task description mentions require isolated CI");
const fixture=JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE,"utf8"));
const editor=fixture.users.find(user=>user.role==="editor"&&user.space===1),reader=fixture.users.find(user=>user.role==="reader"&&user.space===1);assert.ok(editor&&reader);
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
async function context(user){const ctx=await browser.newContext();await ctx.addCookies([{name:"phara_session",value:user.token,url:origin,httpOnly:true,sameSite:"Strict"}]);return ctx;}
async function request(ctx,method,path,data,status=200){const response=await ctx.request.fetch(origin+path,{method,headers:{Origin:origin},data});assert.equal(response.status(),status,`${method} ${path}: ${await response.text()}`);return response.json();}
let target,renamed=false;const a=await context(editor),b=await context(reader);
try{
 target=await request(b,"GET","/api/auth/profile");assert.ok(target.id&&target.handle);
 const people=await request(a,"GET","/api/spaces/1/people/mention-targets?q="+encodeURIComponent(target.handle));assert.ok(people.some(p=>p.id===target.id));
 await request(b,"GET","/api/spaces/1/people/mention-targets?q="+encodeURIComponent(target.handle),undefined,403);
 const page=await a.newPage();page.setDefaultTimeout(20000);await page.goto(origin+"/?space=1");await page.locator("#account:not([hidden])").waitFor();await page.locator('button[data-view="tasks"]').click();await page.locator('[data-task-layout="table"]').click();
 await page.locator("#task-create-open").click();await page.locator('#task-create input[name="title"]').fill("CI description person");const text=page.locator('#task-create .compact-prosemirror');
 await text.fill("К🙂 @"+target.handle);await page.locator(".person-mention-picker:not([hidden]) [role=option]").filter({has:page.locator("small").and(page.getByText("@"+target.handle,{exact:true}))}).click();
 const created=page.waitForResponse(r=>r.url()===origin+"/api/spaces/1/tasks"&&r.request().method()==="POST");await page.locator("#task-create button[type=submit]").click();const response=await created;assert.ok(response.ok());const card=await response.json();
 const anchors=[{start:3,end:4+[...target.handle].length,accountId:target.id,handleSnapshot:target.handle}];assert.deepEqual(response.request().postDataJSON().descriptionMentions,anchors);
 const base=`/api/spaces/1/tasks/${card.id}`;await page.locator("#task-description .task-description-person").filter({hasText:target.displayName}).waitFor();
 const descriptionContent=page.locator("#task-description"),descriptionSize=await descriptionContent.evaluate(el=>({font:parseFloat(getComputedStyle(el).fontSize),text:el.textContent})),descriptionNode=await descriptionContent.elementHandle();await page.locator("#personal-settings-button").click();const sizeSettings=page.locator("#live-personal-settings");await sizeSettings.locator('[data-section="appearance"]').click();await sizeSettings.locator("#content-text-size").selectOption("extra-large");await sizeSettings.locator(".personal-settings-back").click();await sizeSettings.waitFor({state:"hidden"});assert.ok(await descriptionNode.evaluate(el=>el.isConnected));assert.ok(await page.locator("#task-card").isVisible());assert.ok(Math.abs((await descriptionContent.evaluate(el=>parseFloat(getComputedStyle(el).fontSize)))/descriptionSize.font-1.3)<.03);assert.equal(await descriptionContent.textContent(),descriptionSize.text);await page.locator("#personal-settings-button").click();await sizeSettings.locator('[data-section="appearance"]').click();await sizeSettings.locator("#content-text-reset").click();await sizeSettings.locator(".personal-settings-back").click();await sizeSettings.waitFor({state:"hidden"});await descriptionNode.dispose();

 const detail=await request(a,"GET",base);assert.deepEqual(detail.descriptionMentions,anchors);assert.equal(detail.descriptionPeople[String(target.id)].displayName,target.displayName);
 const inbox=await request(b,"GET","/api/task-notifications");assert.ok(inbox.notifications.some(n=>n.taskId===card.id&&n.kind==="description-mention"));
 await request(a,"PUT",base,{version:detail.version,description:detail.description+" old-client"},409);
 await page.locator("#task-edit-open").click();const edit=page.locator('#task-edit .compact-prosemirror');await edit.click();await page.keyboard.press("Control+Home");await page.keyboard.insertText("X ");
 const saving=page.waitForResponse(r=>r.url()===origin+base&&r.request().method()==="PUT");await page.locator("#task-edit button[type=submit]").click();const saved=await saving;assert.ok(saved.ok());assert.deepEqual(saved.request().postDataJSON().descriptionMentions,anchors.map(a=>({...a,start:a.start+2,end:a.end+2})));
 const changed=await request(b,"PUT","/api/auth/profile",{version:target.version,handle:"ci-desc-"+target.id,displayName:"CI renamed display"});renamed=true;
 const after=await request(a,"GET",base);assert.equal(after.descriptionMentions[0].accountId,target.id);assert.equal(after.descriptionMentions[0].handleSnapshot,target.handle);assert.equal(after.descriptionPeople[String(target.id)].displayName,changed.displayName);assert.equal(after.version,detail.version+1);
 await page.locator("#task-description").filter({hasText:"X К🙂"}).waitFor();await page.waitForFunction(id=>Object.keys(localStorage).some(k=>k.includes("workspace:v1")&&localStorage.getItem(k)?.includes(`"card":${id}`)),card.id);
 await page.reload();await page.locator("#task-description .task-description-person").filter({hasText:changed.displayName}).waitFor();
 const notes=await request(b,"GET","/api/task-notifications");assert.equal(notes.notifications.filter(n=>n.taskId===card.id&&n.kind==="description-mention").length,1);
 console.log("PASS real task description picker, Unicode anchors, legacy edit guard, rename, notification dedupe and reader access");
} finally {try{if(renamed&&target){const current=await request(b,"GET","/api/auth/profile");await request(b,"PUT","/api/auth/profile",{version:current.version,handle:target.handle,displayName:target.displayName});}}finally{await a.close();await b.close();await browser.close();}}
