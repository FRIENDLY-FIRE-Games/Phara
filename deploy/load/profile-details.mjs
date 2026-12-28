// Actual hosted browser against the migrated workspace, NOT synthetic routes.
import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {chromium} from "playwright-core";
const origin=process.env.PHARA_LOAD_URL;
if(origin!=="http://127.0.0.1:8081"||process.env.GITHUB_ACTIONS!=="true"||process.env.RUNNER_ENVIRONMENT!=="github-hosted")throw Error("Only the isolated hosted workspace fixture");
const fixture=JSON.parse(await readFile(process.env.PHARA_LOAD_FIXTURE,"utf8"));
const author=fixture.users.find(u=>u.role==="editor"&&u.space===1),peer=fixture.users.find(u=>u.role==="reader"&&u.space===1);assert.ok(author&&peer);
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
async function session(user){const context=await browser.newContext({viewport:{width:1280,height:850}});await context.addCookies([{url:origin,name:"phara_session",value:user.token,httpOnly:true,sameSite:"Strict"}]);const page=await context.newPage();await page.goto(origin+"/?space=1");await page.locator("#account:not([hidden])").waitFor();const res=await context.request.get(origin+"/api/auth/session");assert.equal(res.status(),200);const identity=await res.json();assert.match(identity.profileDetailsScope,/^[0-9a-f-]{36}$/);return {context,page,identity,headers:{"X-Phara-Account":String(identity.accountId),"X-Phara-Profile-Scope":identity.profileDetailsScope,Origin:origin}};}
const path=origin+"/api/auth/profile-details";
async function own(s){const r=await s.context.request.get(path,{headers:s.headers});assert.equal(r.status(),200);assert.equal(r.headers()["cache-control"],"no-store");return r.json();}
async function projection(s,target){const r=await s.context.request.get(path+"/"+target,{headers:s.headers});assert.equal(r.status(),200);assert.equal(r.headers()["cache-control"],"no-store");return r.json();}
async function open(page){await page.locator("#personal-settings-button").click();await page.locator("#live-personal-settings[open]").waitFor();const panel=page.locator("#draft-profile-details");await panel.waitFor();return panel;}
async function close(page){const overlay=page.locator("#live-personal-settings");await overlay.locator(".personal-settings-back").click();if(await overlay.isVisible())await overlay.locator(".personal-settings-back").click();await overlay.waitFor({state:"hidden"});}
const field=(p,n)=>p.locator(`[name="${n}"]`);
const submit=p=>p.locator('button[type="submit"]');
async function save(p){await submit(p).click();await p.locator("#draft-profile-status").filter({hasText:"Рабочий профиль сохранён."}).waitFor();}
try{
 const a=await session(author),b=await session(peer),base=await own(a);assert.equal(base.version,0);assert.equal(base.workEmail,"");assert.equal(base.workEmailVisible,false);
 const panel=await open(a.page);assert.equal(await field(panel,"workEmailVisible").isChecked(),false);await field(panel,"title").fill("CI профиль");await field(panel,"workEmail").fill("ci-work@example.test");await field(panel,"workPhone").fill("+31 123 456");await field(panel,"bio").fill("<img src=x> текст");await save(panel);
 let member=await projection(b,a.identity.accountId);assert.equal(member.title,"CI профиль");assert.equal(member.bio,"<img src=x> текст");assert.equal(member.workEmail,undefined);assert.equal(member.workPhone,undefined);assert.equal(member.version,undefined);
 await field(panel,"workEmailVisible").check();await submit(panel).click();const confirm=panel.getByRole("group",{name:"Подтверждение видимости контактов"});await confirm.waitFor();assert.equal((await own(a)).workEmailVisible,false);await confirm.getByRole("button",{name:"Отмена"}).click();assert.equal((await own(a)).workEmailVisible,false);await submit(panel).click();await panel.getByRole("button",{name:"Подтвердить публикацию"}).click();await panel.locator("#draft-profile-status").filter({hasText:"Рабочий профиль сохранён."}).waitFor();member=await projection(b,a.identity.accountId);assert.equal(member.workEmail,"ci-work@example.test");assert.equal(member.workPhone,undefined);
 // The ordinary identity/session is intentionally independent of the new row.
 const ordinary=await (await a.context.request.get(origin+"/api/auth/session")).json();assert.equal(ordinary.email,a.identity.email);assert.deepEqual(ordinary.profile,a.identity.profile);assert.equal(JSON.stringify(ordinary).includes("ci-work@example.test"),false);
 await close(a.page);await a.page.reload();await a.page.locator("#account:not([hidden])").waitFor();const again=await open(a.page);assert.equal(await field(again,"workEmail").inputValue(),"ci-work@example.test");assert.equal(await field(again,"workEmailVisible").isChecked(),true);
 await a.page.setViewportSize({width:390,height:844});assert.ok(await a.page.locator("#live-personal-settings").evaluate(el=>el.scrollWidth<=392));await field(again,"workEmailVisible").uncheck();await save(again);assert.equal((await projection(b,a.identity.accountId)).workEmail,undefined);
 // Same actor, current version changed from another authorized request. No stale overwrite.
 const latest=await own(a),{accountId,...payload}=latest;const remote=await a.context.request.put(path,{headers:a.headers,data:{...payload,title:"Другой клиент"}});assert.equal(remote.status(),200);await field(again,"title").fill("Устаревший текст");await submit(again).click();await again.locator("#draft-profile-status").filter({hasText:"Профиль изменился на другом устройстве"}).waitFor();assert.equal((await own(a)).title,"Другой клиент");await again.getByRole("button",{name:"Загрузить с сервера вместо правок"}).click();await a.page.waitForFunction(()=>document.querySelector('#draft-profile-details [name="title"]')?.value==='Другой клиент');
 // Actual missing cookie, not an intercepted/fake response. Existing fixture token is not revoked.
 await a.context.clearCookies();await close(a.page);await a.page.reload();await a.page.locator("#login:not([hidden])").waitFor();assert.equal(await a.page.locator("#draft-profile-details").count(),0);assert.equal(await a.page.locator('[name="workEmail"]').count(),0);
 await a.context.close();await b.context.close();console.log("PASS actual migrated 067 workspace browser: scoped own profile, independent private contacts, explicit confirmation, persistence, mobile, stale CAS and session loss");
}finally{await browser.close();}
