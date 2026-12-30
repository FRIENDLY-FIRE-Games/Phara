import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright-core";

const origin=process.env.PHARA_LOAD_URL;
if(origin!=="http://127.0.0.1:8081"||process.env.GITHUB_ACTIONS!=="true")throw new Error("Profile acceptance requires isolated CI");
const fixture=JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE,"utf8"));
const author=fixture.users.find(user=>user.role==="editor"&&user.space===1);
const reader=fixture.users.find(user=>user.role==="reader"&&user.space===1);
assert.ok(author&&reader);
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
const profilePath=origin+"/api/auth/profile";
async function profile(page){const result=await page.request.get(profilePath);assert.ok(result.ok());return result.json();}
async function session(user){
  const context=await browser.newContext({viewport:{width:1280,height:850}});
  await context.addCookies([{url:origin,name:"phara_session",value:user.token,httpOnly:true,sameSite:"Strict"}]);
  const page=await context.newPage();await page.goto(origin+"/?space=1");await page.locator("#account:not([hidden])").waitFor();
  return {context,page};
}
async function openProfile(page){
  const active=await page.locator("#account").getAttribute("data-active-view");
  await page.locator("#profile-toggle").click();const menu=page.locator("#profile-menu");await menu.waitFor();assert.equal(await menu.locator("button").count(),3);assert.equal(await menu.locator("#switch-account,#logout").count(),2);const avatar=await menu.locator("#account-menu-avatar").boundingBox(),label=await menu.locator("#account-display-name").boundingBox();assert.ok(avatar&&label&&avatar.x+avatar.width<=label.x);await menu.locator('[data-open-view="profile"]').click();
  await page.locator("#profile-editing:not([hidden])").waitFor();await page.locator("#live-personal-settings[open]").waitFor();assert.equal(await page.locator("#account").getAttribute("data-active-view"),active);
}
async function closeProfile(page){const overlay=page.locator("#live-personal-settings");await overlay.locator(".personal-settings-back").click();if(await overlay.isVisible())await overlay.locator(".personal-settings-back").click();await overlay.waitFor({state:"hidden"});}
async function saveProfile(page,name,handle){
  await page.locator("#profile-identity-form [name=displayName]").fill(name);
  await page.locator("#profile-identity-form [name=handle]").fill(handle);
  await page.locator("#profile-identity-form button[type=submit]").click();
  await page.locator("#profile-edit-status").filter({hasText:"Профиль сохранён."}).waitFor();
}
async function restore(page,original){
  const now=await profile(page);
  if(now.avatarUrl&&!original.avatarUrl){const removed=await page.request.delete(profilePath+"/avatar?version="+now.version,{headers:{Origin:origin}});assert.ok(removed.ok());}
  const current=await profile(page);
  if(current.handle!==original.handle||current.displayName!==original.displayName){
    const res=await page.request.put(profilePath,{headers:{Origin:origin},data:{handle:original.handle,displayName:original.displayName,version:current.version}});assert.ok(res.ok());
  }
}
let a,r,initialA,initialR;
try{
  a=await session(author);r=await session(reader);initialA=await profile(a.page);initialR=await profile(r.page);
  assert.equal(initialA.email,author.email);assert.equal(initialA.handle,author.email.split("@")[0]);
  const same=await a.context.newPage();await same.goto(origin);await same.locator("#account:not([hidden])").waitFor();
  await openProfile(a.page);
  await a.page.locator("#profile-identity-form [name=handle]").fill(initialR.handle.toUpperCase());
  await a.page.locator("#profile-identity-form button[type=submit]").click();
  await a.page.locator("#profile-edit-status").filter({hasText:"Этот тег уже занят."}).waitFor();
  await saveProfile(a.page,"CI Автор профиля","@ci.profile-author");
  await a.page.locator("#profile-display-name").filter({hasText:"CI Автор профиля"}).waitFor();
  await same.locator("#account-display-name").filter({hasText:"CI Автор профиля"}).waitFor({state:"attached"});
  assert.equal(await a.page.locator("#profile-handle").textContent(),"@ci.profile-author");
  const png=await a.page.evaluate(()=>{const canvas=document.createElement("canvas");canvas.width=90;canvas.height=70;const ctx=canvas.getContext("2d");ctx.fillStyle="#f09045";ctx.fillRect(0,0,90,70);return canvas.toDataURL("image/png").split(",")[1];});
  await a.page.locator("#profile-avatar-form input").setInputFiles({name:"synthetic.png",mimeType:"image/png",buffer:Buffer.from(png,"base64")});
  await a.page.locator("#profile-avatar-preview").waitFor();
  await a.page.locator("#profile-avatar-form button[type=submit]").click();
  await a.page.locator("#profile-avatar img").waitFor();
  await a.page.locator("#profile-avatar img").evaluate(img=>img.decode());
  assert.equal(await a.page.locator("#profile-avatar img").evaluate(img=>img.naturalWidth),256);
  await same.locator("#account-avatar img").waitFor();
  await same.locator("#account-menu-avatar img").waitFor({state:"attached"});
  assert.equal(await same.locator("#account-menu-avatar img").getAttribute("src"),await same.locator("#account-avatar img").getAttribute("src"));
  const updated=await profile(a.page);assert.ok(updated.avatarUrl);
  const scoped=await r.page.request.get(origin+"/api/spaces/1/people/"+updated.id+"/avatar?rev="+updated.avatarRevision);
  assert.ok(scoped.ok(),`scoped avatar: ${scoped.status()} ${scoped.statusText()}`);assert.equal(scoped.headers()["cache-control"],"private, no-store");
  await a.page.reload();await a.page.locator("#account-avatar img").waitFor();await openProfile(a.page);
  assert.equal(await a.page.locator("#profile-handle").textContent(),"@ci.profile-author");
  // The actual card uses the same scoped user profile, not an email-derived initial.
  const cardResponse=await a.page.request.post(origin+"/api/spaces/1/tasks",{headers:{Origin:origin},data:{title:"CI profile avatar card",assigneeId:updated.id}});
  assert.equal(cardResponse.status(),201);
  const avatarCard=await cardResponse.json();
  await closeProfile(a.page);await a.page.locator('button[data-view="tasks"]').click();
  await a.page.locator('[data-task-layout="board"]').click();
  const assignee=a.page.locator(`#task-board [data-task-id="${avatarCard.id}"] .task-person`);
  await assignee.locator("img").waitFor();
  await assignee.locator("img").evaluate(img=>img.decode());
  assert.equal(await assignee.locator("img").evaluate(img=>img.naturalWidth),256);
  assert.match(await assignee.getAttribute("title"),/CI Автор профиля/);
  await a.page.setViewportSize({width:390,height:844});
  assert.ok(await a.page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));
  await a.page.locator("#task-board").evaluate(board=>{board.scrollLeft=board.scrollWidth;});
  assert.ok(await a.page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));
  await a.page.setViewportSize({width:1280,height:850});
  await openProfile(a.page);
  await a.page.locator("#profile-avatar-delete").click();
  await a.page.locator("#profile-avatar img").waitFor({state:"detached"});
  await same.locator("#account-avatar img").waitFor({state:"detached"});await same.locator("#account-menu-avatar img").waitFor({state:"detached"});
  await same.close();
  console.log("PASS profile tag uniqueness, name, avatar preview/save/delete, same-account cross-tab refresh and persisted reload");

  await closeProfile(a.page);await a.page.locator('button[data-view="tasks"]').click();
  await a.page.locator('[data-task-layout="table"]').click();
  await a.page.locator("#task-create-open").click();
  await a.page.locator("#task-create input[name=title]").fill("CI profile identity mention");
  await a.page.locator("#task-create button[type=submit]").click();
  await a.page.locator("#task-title").filter({hasText:"CI profile identity mention"}).waitFor();
  const comment=a.page.locator("#task-comment-form .compact-prosemirror");
  await comment.fill("CI unsent context");const activeBefore=await a.page.locator("#account").getAttribute("data-active-view");const scrollBefore=await a.page.evaluate(()=>document.scrollingElement.scrollTop);await a.page.locator("#personal-settings-button").click();await a.page.locator("#live-personal-settings[open]").waitFor();assert.equal(await comment.textContent(),"CI unsent context");assert.equal(await a.page.locator("#account").getAttribute("data-active-view"),activeBefore);await closeProfile(a.page);assert.equal(await comment.textContent(),"CI unsent context");assert.equal(await a.page.evaluate(()=>document.scrollingElement.scrollTop),scrollBefore);await a.page.waitForFunction(()=>document.activeElement?.id==="personal-settings-button");
  await comment.fill("😀 @"+initialR.handle);await a.page.locator(".person-mention-picker:not([hidden]) [role=option][aria-selected=true]").filter({has:a.page.locator("small").and(a.page.getByText("@"+initialR.handle,{exact:true}))}).waitFor();
  await a.page.keyboard.press("Enter");
  await a.page.locator("#task-comment-form button[type=submit]").click();
  await a.page.locator(".person-mention-chip").filter({hasText:initialR.displayName}).waitFor();
  await openProfile(r.page);await saveProfile(r.page,"CI Новое имя адресата","@ci.profile-target");
  await a.page.locator("#task-discussion-refresh").click();
  await a.page.locator(".person-mention-chip").filter({hasText:"CI Новое имя адресата"}).waitFor();
  assert.equal(await a.page.locator(".person-mention-chip").getAttribute("title"),"@ci.profile-target");
  console.log("PASS inline task comment uses stable account ID after rename, including emoji prefix");
}finally{
  if(a&&initialA)await restore(a.page,initialA);
  if(r&&initialR)await restore(r.page,initialR);
  await browser.close();
}
