import { assertFixedWorkspaceRecovery } from "./fixed-workspace-sql.mjs";
assertFixedWorkspaceRecovery();

import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { spawnSync } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import { chromium } from "playwright-core";

const origin=process.env.PHARA_LOAD_URL;
if(origin!=="http://127.0.0.1:8081"||process.env.GITHUB_ACTIONS!=="true")throw new Error("Emoji acceptance requires isolated CI");
const fixture=JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE,"utf8"));
const editor=fixture.users.find(user=>user.role==="editor"&&user.space===2);
assert.ok(editor);
const ownerToken=randomBytes(32).toString("base64url"), digest=createHash("sha256").update(ownerToken).digest("hex");
function sql(statement){
  const result=spawnSync("docker",["run","--rm","-i","--network","host","-e","PGPASSWORD=fixture","postgres:17.12","psql","-XAtq","-h", "127.0.0.1", "-p", "55432", "-U", "phara", "-d", "phara","--set=ON_ERROR_STOP=1"],{input:statement,encoding:"utf8",timeout:15000});
  assert.equal(result.status,0,"fixture owner session setup failed");
  return result.stdout.trim();
}
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
async function session(token,viewport={width:1280,height:850},bridge){
  const context=await browser.newContext({viewport});
  await context.addCookies([{name:"phara_session",value:token,url:origin,httpOnly:true,sameSite:"Strict"}]);
  if(bridge)await context.addInitScript(kind=>{
    const test=window.__emojiNative={contexts:[]};
    if(kind==="desktop")window.pharaShell={reportContext(value){test.contexts.push(value);},onPrepareLeave(){},onSessionInvalidated(callback){test.invalidate=callback;},onCheckUpdates(){},prepareSessionEnd(){return Promise.resolve(true);},sessionEnded(){}};
    else window.pharaShellAndroid={postMessage(text){const request=JSON.parse(text);if(request.action==="context")test.contexts.push(request.context);}};
  },bridge);
  const page=await context.newPage();page.setDefaultTimeout(15000);
  await page.goto(origin+"/?space=2");await page.locator("#account:not([hidden])").waitFor();
  return {context,page};
}
async function request(page,method,path,data){
  const response=await page.request.fetch(origin+path,{method,headers:{Origin:origin},...(data===undefined?{}:{data})});
  assert.ok(response.ok(),method+" "+path+" "+response.status()+" "+await response.text());return response.json();
}
async function directory(page){
  await page.locator("#space-switcher-toggle").click();await page.locator("#all-spaces").click();
  await page.locator("#spaces-directory:not([hidden])").waitFor();
}
async function open(page){
  await page.locator('[data-space-emoji="2"]').click();
  await page.locator("#space-emoji-picker-button").click();
  const picker=page.getByRole("dialog",{name:"Выбор эмодзи",exact:true});
  await picker.waitFor();
  await picker.getByRole("button",{name:"Лица",exact:true}).waitFor();
  return picker;
}
async function save(page){
  await page.locator("#space-emoji-form button[type=submit]").click();
  await page.locator("#space-emoji-dialog").waitFor({state:"hidden"});
}

async function chooseCustom(page,name){
  const picker=page.getByRole("dialog",{name:"Выбор эмодзи",exact:true});
  await picker.getByRole("button",{name:"Свои эмодзи",exact:true}).click();
  await picker.getByRole("button",{name:":"+name+":",exact:true}).click();
  await picker.waitFor({state:"detached"});
}
async function verifyEditors(page,slug,value,id){
  const imageSelector='img[src="/api/emojis/'+id+'/image"]';
  const docRoute="/api/spaces/2/documents";
  const created=await request(page,"POST",docRoute,{title:"CI emoji document",mode:"manual"});
  await page.goto(origin+"/?space=2&document="+created.id);
  const editor=page.locator("#document-editor .tiptap[contenteditable=true]");await editor.waitFor();
  await editor.click();await page.keyboard.insertText("Emoji text ");
  await page.locator('#document-toolbar [data-format="emoji"]').click();await chooseCustom(page,slug);
  await editor.locator(".emoji-token-widget "+imageSelector).waitFor();
  await editor.press("Backspace");
  await editor.locator(".emoji-token-widget "+imageSelector).waitFor({state:"detached"});
  assert.ok(!(await editor.textContent()).includes(value),"Backspace deletes the entire custom token");
  await page.keyboard.insertText("/emoji");
  await page.locator('.rich-slash-menu [data-command="emoji"]').click();
  await chooseCustom(page,slug);await editor.locator(".emoji-token-widget "+imageSelector).waitFor();
  const titleField=page.locator("#document-title");await titleField.fill("CI emoji document ");
  await titleField.press("End");
  await page.locator("#document-title-field .emoji-input-button").click();await chooseCustom(page,slug);
  assert.ok((await titleField.inputValue()).includes(value),"emoji available in ordinary document title field");
  await page.locator("#document-status").filter({hasText:"Черновик сохранён."}).waitFor();
  const draft=await request(page,"GET",docRoute+"/"+created.id);
  assert.ok(JSON.stringify(draft.draft.body).includes(value));assert.ok(draft.draft.title.includes(value));
  await page.locator("#publish-document:not([disabled])").click();
  await page.locator("#document-status").filter({hasText:"Документ опубликован."}).waitFor();
  await page.reload();await editor.waitFor();await editor.locator(".emoji-token-widget "+imageSelector).waitFor();
  await page.locator('[data-tree-id="'+created.id+'"] '+imageSelector).waitFor();
  const peer=fixture.users.find(user=>user.role==="editor"&&user.space===2&&user.token!==editorUserToken);
  assert.ok(peer,"second editor for Yjs");
  const shared=await request(page,"POST",docRoute,{title:"CI shared emoji",mode:"collaborative"});
  const colleague=await session(peer.token);
  try{
    await Promise.all([page.goto(origin+"/?space=2&document="+shared.id),colleague.page.goto(origin+"/?space=2&document="+shared.id)]);
    const left=page.locator("#document-editor .tiptap[contenteditable=true]"),right=colleague.page.locator("#document-editor .tiptap[contenteditable=true]");
    await Promise.all([left.waitFor(),right.waitFor()]);await left.click();await page.keyboard.insertText("Collaborative ");
    await page.locator('#document-toolbar [data-format="emoji"]').click();await chooseCustom(page,slug);
    await left.locator(".emoji-token-widget "+imageSelector).waitFor();await right.locator(".emoji-token-widget "+imageSelector).waitFor();
    await page.locator("#document-status").filter({hasText:"Изменения сохранены."}).waitFor();
  }finally{await colleague.context.close();}
  await page.goto(origin+"/?space=2");
  await page.locator('button[data-view="tasks"]').click();await page.locator('[data-task-layout="table"]').click();
  await page.locator("#task-create-open").click();
  const form=page.locator("#task-create"),taskTitle=form.locator('input[name="title"]'),description=form.locator(".compact-prosemirror");
  await taskTitle.fill("CI emoji task ");await taskTitle.press("End");
  await form.locator("label:has(input[name=title]) .emoji-input-button").click();await chooseCustom(page,slug);
  await description.fill("Compact emoji ");await description.press("End");
  await form.locator('[data-format="bold"]').click();
  await form.locator('[data-format="emoji"]').click();await chooseCustom(page,slug);
  await description.locator(".emoji-token-widget "+imageSelector).waitFor();
  const tasks="/api/spaces/2/tasks";
  const createdTask=page.waitForResponse(res=>res.url()===origin+tasks&&res.request().method()==="POST");
  await form.locator("button[type=submit]").click();
  const response=await createdTask;assert.equal(response.status(),201,await response.text());const task=await response.json();
  const detail=await request(page,"GET",tasks+"/"+task.id);assert.ok(detail.title.includes(value)&&detail.description.includes(value));assert.ok(JSON.stringify(detail.descriptionBody).includes(value),"formatted compact JSON retains shortcode");
  await page.locator("#task-title "+imageSelector).waitFor();await page.locator("#task-description "+imageSelector).waitFor();
  const comment=page.locator("#task-comment-form .compact-prosemirror");await comment.fill("Plain comment ");await comment.press("End");
  await page.locator('#task-comment-form [data-format="emoji"]').click();await chooseCustom(page,slug);
  await comment.locator(".emoji-token-widget "+imageSelector).waitFor();
  const posted=page.waitForResponse(res=>res.url()===origin+tasks+"/"+task.id+"/comments"&&res.request().method()==="POST");
  await page.locator("#task-comment-form button[type=submit]").click();
  const noteResponse=await posted;assert.ok(noteResponse.ok());const note=await noteResponse.json();assert.ok(note.body.includes(value));
  await page.locator('[data-comment-id="'+note.id+'"] '+imageSelector).waitFor();
  await page.reload();await page.locator("#task-description "+imageSelector).waitFor();
  await page.locator('[data-comment-id="'+note.id+'"] '+imageSelector).waitFor();
  console.log("PASS reusable picker in document/slash/Yjs, custom title, atomic Backspace, compact rich description and plain comment; raw stable token persists");
}
const editorUserToken=editor.token;
let owner,member,original,uploaded,category;
try{
  sql("INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES(decode('"+digest+"','hex'),1,now()+interval '1 hour',true)");
  owner=await session(ownerToken);member=await session(editor.token);
  const page=owner.page,other=member.page;
  original=(await request(page,"GET","/api/spaces/2")).emoji;
  await directory(page);
  let picker=await open(page);
  let search=picker.getByRole("searchbox",{name:"Поиск эмодзи"});
  await search.fill("ракета");
  await picker.locator('[data-emoji-value="🚀"]').waitFor();
  await search.fill("rocket");
  await picker.locator('[data-emoji-value="🚀"]').waitFor();
  await search.press("ArrowDown");
  assert.ok(await picker.locator("[data-emoji-value]:focus").count(),"keyboard enters emoji grid");
  await picker.locator('[data-emoji-value="🚀"]').click();
  assert.equal(await page.locator("#space-emoji-input").inputValue(),"🚀");
  await save(page);
  assert.equal((await request(other,"GET","/api/spaces/2")).emoji,"🚀");
  picker=await open(page);
  await picker.getByRole("combobox",{name:"Оттенок кожи"}).selectOption("3");
  search=picker.getByRole("searchbox",{name:"Поиск эмодзи"});
  await search.fill("waving hand");
  await picker.locator('[data-emoji-value="👋🏽"]').click();
  assert.equal(await page.locator("#space-emoji-input").inputValue(),"👋🏽");
  await save(page);
  let own=await request(page,"GET","/api/emojis");
  assert.equal(own.tone,3);assert.ok(own.recent.some(entry=>entry.value==="🚀"));
  picker=await open(page);
  await picker.getByRole("button",{name:"+ Категория",exact:true}).click();
  await picker.getByLabel("Название",{exact:true}).fill("Быстрые тесты");
  await picker.getByRole("button",{name:"Сохранить",exact:true}).click();
  await picker.getByRole("button",{name:"+ Добавить",exact:true}).waitFor();
  category=(await request(page,"GET","/api/emojis")).categories.find(c=>c.name==="Быстрые тесты").id;
  await picker.getByRole("button",{name:"+ Добавить",exact:true}).click();
  search=picker.getByRole("searchbox",{name:"Поиск эмодзи"});
  await search.fill("rocket");await picker.locator('[data-emoji-value="🚀"]').click();
  await page.waitForFunction(()=>document.querySelector('[data-emoji-value="🚀"]')?.getAttribute("aria-pressed")==="true");
  await picker.getByRole("button",{name:"Готово",exact:true}).click();
  own=await request(page,"GET","/api/emojis");
  assert.deepEqual(own.categories.find(c=>c.id===category).items,["🚀"]);
  assert.ok(!(await request(other,"GET","/api/emojis")).categories.some(c=>c.id===category));
  await picker.getByRole("button",{name:"Свои эмодзи",exact:true}).click();
  await picker.getByRole("button",{name:"Добавить эмодзи",exact:true}).click();
  const slug="ci_emoji_"+randomBytes(4).toString("hex");
  await picker.getByLabel("Название (буквы, цифры, _ или -)",{exact:true}).fill(slug);
  const png=await page.evaluate(()=>{const canvas=document.createElement("canvas");canvas.width=96;canvas.height=48;const ctx=canvas.getContext("2d");ctx.fillStyle="#fe9150";ctx.fillRect(0,0,96,48);return canvas.toDataURL("image/png").split(",")[1];});
  await picker.getByLabel("Изображение",{exact:true}).setInputFiles({name:"synthetic.png",mimeType:"image/png",buffer:Buffer.from(png,"base64")});
  await picker.getByLabel("Моя категория",{exact:true}).selectOption(category);
  await picker.getByRole("button",{name:"Загрузить",exact:true}).click();
  const uploadedButton=picker.getByRole("button",{name:":"+slug+":",exact:true});
  await uploadedButton.waitFor();
  uploaded=(await request(page,"GET","/api/emojis")).custom.find(c=>c.name===slug).id;
  assert.ok(/^[A-Za-z0-9_-]{22}$/.test(uploaded));
  const value=":emoji:"+uploaded+":";
  await uploadedButton.click();assert.equal(await page.locator("#space-emoji-input").inputValue(),value);
  await save(page);assert.equal((await request(other,"GET","/api/spaces/2")).emoji,value);
  await page.locator('[data-space-emoji="2"] img.phara-custom-emoji').waitFor();
  await other.reload();await other.locator("#account:not([hidden])").waitFor();
  await other.waitForFunction(id=>{const img=document.querySelector("#current-space-emoji img");return img?.src.endsWith("/api/emojis/"+id+"/image")&&img.complete&&img.naturalWidth===128;},uploaded);
  for(const kind of ["desktop","android"]){
    const native=await session(editor.token,{width:800,height:650},kind);
    try{
      await native.page.waitForFunction(()=>window.__emojiNative.contexts.at(-1)?.emojiPNG);
      const data=await native.page.evaluate(()=>window.__emojiNative.contexts.at(-1).emojiPNG);
      const png=Buffer.from(data,"base64");assert.ok(data.length<=8192);assert.equal(png.readUInt32BE(16),32);assert.equal(png.readUInt32BE(20),32);
      await native.context.clearCookies({name:"phara_session"});
      await native.page.evaluate(kind=>{if(kind==="desktop")window.__emojiNative.invalidate();else window.pharaShellAndroid.onmessage({data:JSON.stringify({action:"sessionInvalidated"})});},kind);
      await native.page.waitForFunction(()=>window.__emojiNative.contexts.at(-1)?.signedIn===false&&!window.__emojiNative.contexts.at(-1)?.emojiPNG);
    }finally{await native.context.close();}
  }
  await verifyEditors(other,slug,value,uploaded);
  picker=await open(page);await picker.getByRole("button",{name:"Свои эмодзи",exact:true}).click();
  await picker.getByRole("button",{name:"Управление эмодзи",exact:true}).click();
  await picker.getByLabel("Имя "+slug,{exact:true}).fill(slug+"_new");
  await picker.getByRole("button",{name:"Сохранить имя "+slug,exact:true}).click();
  await picker.getByRole("button",{name:"Архивировать "+slug+"_new",exact:true}).click();
  await picker.getByRole("button",{name:"Вернуть "+slug+"_new",exact:true}).waitFor();
  assert.ok(!(await request(other,"GET","/api/emojis")).custom.some(c=>c.id===uploaded));
  assert.equal((await request(other,"GET","/api/spaces/2")).emoji,value);
  assert.ok((await other.request.get(origin+"/api/emojis/"+uploaded+"/image")).ok(),"archived icon is retained for existing content");
  await picker.getByRole("button",{name:"Закрыть эмодзи",exact:true}).click();
  await page.locator("#space-emoji-cancel").click();
  const phone=await session(ownerToken,{width:390,height:844});
  try {
    await directory(phone.page);
    const small=await open(phone.page);
    const rect=await small.boundingBox(); assert.ok(rect.x>=0&&rect.x+rect.width<=391&&rect.y>=0&&rect.y+rect.height<=845,"mobile popover fits");
    await small.getByRole("searchbox",{name:"Поиск эмодзи"}).press("Escape");
    await small.waitFor({state:"detached"});
    await phone.page.locator("#space-emoji-dialog").waitFor();
  }finally{await phone.context.close();}
  console.log("PASS bilingual emoji picker, skin tones, recents, keyboard and mobile; custom upload, private categories, shared persistent icon, rename and archive across browser sessions, memory-only native thumbnail and logout cleanup");
} finally {
  if(owner){
    if(original!==undefined)await request(owner.page,"PUT","/api/spaces/2/emoji",{emoji:original});
    if(category)await request(owner.page,"DELETE","/api/emojis/categories/"+category);
    if(uploaded)await request(owner.page,"PUT","/api/emojis/"+uploaded,{archived:true});
    await owner.context.close();
  }
  await member?.context.close();
  sql("DELETE FROM phara_web_sessions WHERE token_hash=decode('"+digest+"','hex'); DELETE FROM phara_emoji_usage WHERE account_id=1; DELETE FROM phara_emoji_preferences WHERE account_id=1");
  await browser.close();
}
