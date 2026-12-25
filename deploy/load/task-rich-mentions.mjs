import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {chromium} from "playwright-core";
const origin=process.env.PHARA_LOAD_URL;
if(origin!=="http://127.0.0.1:8081"||process.env.GITHUB_ACTIONS!=="true")throw Error("Rich task acceptance requires isolated CI");
const fixture=JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE,"utf8"));
const editor=fixture.users.find(u=>u.role==="editor"&&u.space===1),reader=fixture.users.find(u=>u.role==="reader"&&u.space===1);assert.ok(editor&&reader);
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
const base=origin+"/api/spaces/1/tasks", suffix=crypto.randomUUID().slice(0,8), title="CI rich target "+suffix;
async function session(u){const c=await browser.newContext({viewport:{width:1280,height:850}});await c.addCookies([{url:origin,name:"phara_session",value:u.token,httpOnly:true,sameSite:"Strict"}]);const page=await c.newPage();page.setDefaultTimeout(20000);return {c,page};}
async function json(response,status=200){const res=await response;assert.equal(res.status(),status,`${res.url()} ${await res.text()}`);return res.json();}
async function post(page,path,data,status=201){return json(page.request.post(path,{headers:{Origin:origin},data}),status);}
async function put(page,path,data,status=200){return json(page.request.put(path,{headers:{Origin:origin},data}),status);}
async function typeExact(page,field,literal,chip,name){await field.press("End");await page.keyboard.insertText(literal);await page.keyboard.press("Space");await field.locator(chip).filter({hasText:name}).waitFor();}
async function cycle(page,field,literal,chip,name){await page.keyboard.press("Backspace");await field.locator(chip).waitFor({state:"detached"});assert.ok((await field.innerText()).includes(literal));await page.keyboard.press("Space");await field.locator(chip).filter({hasText:name}).waitFor();}
function nodes(body,type){let result=[];if(body?.type===type)result.push(body);for(const n of body?.content??[])result=result.concat(nodes(n,type));return result;}
const a=await session(editor),r=await session(reader);
try{
 const profile=await json(r.page.request.get(origin+"/api/auth/profile"));
 const first=await post(a.page,base,{title}),second=await post(a.page,base,{title});assert.notEqual(first.id,second.id);
 await a.page.goto(origin+"/?space=1");await a.page.locator("#account:not([hidden])").waitFor();await a.page.locator('button[data-view="tasks"]').click();await a.page.locator('[data-task-layout="table"]').click();await a.page.locator("#task-create-open").click();
 const form=a.page.locator("#task-create"),field=form.locator(".compact-prosemirror");await form.locator('input[name="title"]').fill("CI rich source "+suffix);
 await field.fill("Important text");await field.press("Control+a");await form.locator('[data-format="bold"]').click();await field.press("End");
 await a.page.keyboard.press("ArrowRight");await a.page.keyboard.insertText(" ");
 await typeExact(a.page,field,"@"+profile.handle,".document-person-mention",profile.displayName);
 await cycle(a.page,field,"@"+profile.handle,".document-person-mention",profile.displayName);
 await typeExact(a.page,field,"#"+first.number,".rich-task-mention",title);
 await cycle(a.page,field,"#"+first.number,".rich-task-mention",title);
 await a.page.keyboard.press("Backspace");await field.locator(".rich-task-mention").waitFor({state:"detached"});await a.page.keyboard.press("Backspace");assert.ok(!(await field.innerText()).includes("#"+first.number));
 // Search duplicate titles, explicitly select the second task by its exact key.
 await a.page.keyboard.insertText("#"+title);
 const choice=a.page.locator(".task-mention-picker:not([hidden]) [role=option]").filter({has:a.page.locator("small").and(a.page.getByText("#"+second.number,{exact:true}))});
 await choice.click();await field.locator(".rich-task-reference").filter({hasText:title}).waitFor();assert.equal(await field.locator(".rich-task-reference").getAttribute("title"),"#"+second.number); await a.page.setViewportSize({width:390,height:844});assert.ok(await a.page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));const modalBounds=await a.page.locator("#task-create-dialog").boundingBox();assert.ok(modalBounds&&modalBounds.x>=0&&modalBounds.x+modalBounds.width<=392,"compact dialog must fit a phone viewport");await a.page.setViewportSize({width:1280,height:850});
 const saved=a.page.waitForResponse(res=>res.url()===base&&res.request().method()==="POST");await form.locator("button[type=submit]").click();const source=await json(saved,201);
 const route=base+"/"+source.id;const detail=await json(a.page.request.get(route));
 assert.ok(nodes(detail.descriptionBody,"text").some(n=>n.text.includes("Important text")&&n.marks?.some(m=>m.type==="bold")));
 assert.equal(nodes(detail.descriptionBody,"userMention")[0].attrs.accountId,profile.id);assert.equal(nodes(detail.descriptionBody,"taskMention")[0].attrs.taskId,second.id);assert.equal(detail.descriptionMentions[0].accountId,profile.id);
 assert.ok(detail.description.includes("@"+profile.handle)&&detail.description.includes("#"+second.number));
 await put(a.page,route,{version:detail.version,description:"changed by old client"},409);
 await post(a.page,base,{title:"Rejected projection",description:"not the real text",descriptionMentions:detail.descriptionMentions,descriptionBody:detail.descriptionBody},400);
 assert.equal((await json(r.page.request.get(route))).descriptionBody.content.length,detail.descriptionBody.content.length);
 await a.page.locator("#task-title").filter({hasText:"CI rich source "+suffix}).waitFor();await a.page.locator("#task-description strong").filter({hasText:"Important text"}).waitFor();await a.page.locator("#task-description .rich-task-reference").filter({hasText:title}).waitFor();
 // Comments use exactly the same engine and stable person/task atoms.
 const comment=a.page.locator("#task-comment-form .compact-prosemirror");await comment.fill("Discuss ");await typeExact(a.page,comment,"@"+profile.handle,".document-person-mention",profile.displayName);await typeExact(a.page,comment,"#"+second.number,".rich-task-mention",title);
 // Pasted content uses the same media extension, without loading third-party pixels.
 const external="https://example.test/compact-clip.mp4",externalRequests=[];a.page.on("request",req=>{if(req.url().startsWith("https://example.test/"))externalRequests.push(req.url());});
 await comment.evaluate((element,url)=>{const data=new DataTransfer();data.setData("text/plain",url);element.dispatchEvent(new ClipboardEvent("paste",{clipboardData:data,bubbles:true,cancelable:true}));},external);
 await comment.locator(`a[href="${external}"]`).waitFor();await a.page.locator('#task-comment-form .editor-media-tools button[data-media-kind="video"]').click();
 const sent=a.page.waitForResponse(res=>res.url()===route+"/comments"&&res.request().method()==="POST");await a.page.locator("#task-comment-form button[type=submit]").click();const note=await json(sent);assert.equal(nodes(note.bodyRich,"taskMention")[0].attrs.taskId,second.id);assert.equal(note.bodyMentions[0].accountId,profile.id);assert.ok(nodes(note.bodyRich,"text").some(n=>n.marks?.some(m=>m.type==="link"&&m.attrs.href===external&&m.attrs.preview==="video")));assert.equal(externalRequests.length,0);
 await a.page.locator(`[data-comment-id="${note.id}"] .rich-task-reference`).filter({hasText:title}).waitFor();
 const commentRow=a.page.locator(`[data-comment-id="${note.id}"]`);await commentRow.getByRole("button",{name:"Изменить комментарий",exact:true}).click();const editComment=commentRow.locator(".compact-prosemirror");await editComment.click();await editComment.press("Control+Home");await a.page.keyboard.insertText("Updated ");const edited=a.page.waitForResponse(res=>res.url()===route+`/comments/${note.id}`&&res.request().method()==="PUT");await commentRow.getByRole("button",{name:"Сохранить комментарий",exact:true}).click();const changed=await json(edited);assert.equal(nodes(changed.bodyRich,"taskMention")[0].attrs.taskId,second.id);assert.equal(changed.bodyMentions[0].accountId,profile.id);assert.ok(changed.body.startsWith("Updated "));
 const notices=await json(r.page.request.get(origin+"/api/task-notifications"));assert.ok(notices.notifications.some(n=>n.taskId===source.id&&n.commentId===note.id&&n.kind==="mention"));
 await a.page.setViewportSize({width:390,height:844});assert.ok(await a.page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));
 // Rename the target: stored key and ID stay the same but its live title changes.
 const renamed="CI renamed task "+suffix;await put(a.page,base+"/"+second.id,{version:second.version,title:renamed});
 await a.page.setViewportSize({width:1280,height:850});await a.page.reload();await a.page.locator("#task-description .rich-task-reference").filter({hasText:renamed}).waitFor();await a.page.locator("#task-description .rich-task-reference").click();await a.page.locator("#task-title").filter({hasText:renamed}).waitFor();
 console.log("PASS compact description/comment formatting, exact and reversible mentions, duplicate task titles, projection guard, notifications, mobile and live task navigation");
 // Document task reference uses the same key syntax, reversible behavior and link.
 const doc=await post(a.page,origin+"/api/spaces/1/documents",{title:"CI rich task document "+suffix,mode:"manual"});await a.page.goto(origin+`/?space=1&document=${doc.id}`);const text=a.page.locator("#document-editor .tiptap[contenteditable=true]");await text.waitFor();await text.click();await typeExact(a.page,text,"#"+second.number,".rich-task-mention",renamed);await cycle(a.page,text,"#"+second.number,".rich-task-mention",renamed);await a.page.locator("#document-status").filter({hasText:"Черновик сохранён."}).waitFor();
 await a.page.locator("#publish-document:not([disabled])").click();await a.page.locator("#document-status").filter({hasText:"Документ опубликован."}).waitFor();
 const published=await json(a.page.request.get(origin+`/api/spaces/1/documents/${doc.id}`));assert.equal(nodes(published.published.body,"taskMention")[0].attrs.taskId,second.id);
 await r.page.goto(origin+`/?space=1&document=${doc.id}`);await r.page.locator("#document-editor .rich-task-reference").filter({hasText:renamed}).click();await r.page.locator("#task-title").filter({hasText:renamed}).waitFor();assert.equal(await r.page.locator("#task-edit-open").isVisible(),false);
 console.log("PASS document task stable atom, publication, read-only authorized navigation");
}finally{await Promise.all([a.c.close(),r.c.close()]);await browser.close();}