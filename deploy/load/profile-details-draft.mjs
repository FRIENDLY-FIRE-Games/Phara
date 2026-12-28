// Hosted-only browser acceptance of the explicit draft integration. It bundles
// the existing live account/profile overlay and the gated profile module.
// This is an isolated synthetic HTTP contract, not a production or DB browser.
import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {createRequire} from "node:module";
import {resolve} from "node:path";
import {fileURLToPath} from "node:url";
import {chromium} from "playwright-core";
if(process.env.GITHUB_ACTIONS!=="true"||process.env.PHARA_LOCAL_SYNTHETIC!=="1")throw Error("profile draft requires explicit isolated hosted synthetic fixture");
if(process.env.PHARA_SETTINGS_BUNDLE_ONLY!=="1"&&process.env.RUNNER_ENVIRONMENT!=="github-hosted")throw Error("profile draft browser requires GitHub-hosted runner");
const root=fileURLToPath(new URL("../../",import.meta.url));
const {build}=createRequire(new URL("../../web/package.json",import.meta.url))("esbuild");
const appCSS=await readFile(resolve(root,"web/src/app.css"),"utf8");
const bootstrap=`
import {installLiveAccountPanels,paintAccountPanelDetails} from "./live-account-panels.ts";
import {mountLiveAccountOverlay} from "./live-account-overlay.ts";
import {setupProfileIdentity} from "./profile-identity.ts";
import {boundProfileRequest} from "./bound-profile-request.ts";
import {makeProfileDetailsDraftAPI} from "./profile-details-draft-api.ts";
import {mountProfileDetailsDraft} from "./profile-details-draft.ts";
let scope,epoch=0,ready=Promise.resolve();
const responses=[];
async function profileFetch(input,init){const response=await fetch(input,init);responses.push({path:new URL(response.url||input,location.origin).pathname,method:init.method,status:response.status});return response;}
const panels=installLiveAccountPanels(),gear=document.getElementById("gear");
const base=setupProfileIdentity(boundProfileRequest(()=>scope,lose),lose);
const draft=mountProfileDetailsDraft(panels.profile,document.getElementById("member-details"),makeProfileDetailsDraftAPI(()=>scope,lose,profileFetch));
const overlay=mountLiveAccountOverlay({panels,allowed:()=>!!scope,onSelect:panel=>{if(panel==="profile"){base.open();ready=draft.open();}},onClose:()=>draft.close()});
function lose(){scope=undefined;epoch++;overlay.clear();draft.clear();base.clear();paintAccountPanelDetails("",false);gear.disabled=true;}
async function verify(){lose();const current=epoch;const response=await fetch("/api/auth/session",{credentials:"same-origin",cache:"no-store",redirect:"error"});if(!response.ok||epoch!==current)return;const s=await response.json();if(epoch!==current||!Number.isSafeInteger(s.accountId)||s.accountId<=0||s.profile?.id!==s.accountId||typeof s.email!=="string")return;scope={accountId:s.accountId,serverScope:"12345678-9abc-4def-8123-456789abcdef",epoch:current,origin:location.origin};paintAccountPanelDetails(s.email,s.admin);base.show(s.email,s.accountId,s.profile);gear.disabled=false;}
gear.addEventListener("click",()=>overlay.open("profile",gear));
document.getElementById("member-open").addEventListener("click",()=>void draft.openMember(7));
document.getElementById("member-other").addEventListener("click",()=>void draft.openMember(9));
window.__profileDraftFixture={verify,lose,ready:()=>ready,responses,initialVerification:verify()};
`;
const compiled=await build({stdin:{contents:bootstrap,resolveDir:resolve(root,"web/src"),loader:"ts"},bundle:true,format:"esm",write:false});
if(process.env.PHARA_SETTINGS_BUNDLE_ONLY==="1"){console.log("PASS draft profile synthetic integration bundle");process.exit(0);}
const origin="https://profile-draft-fixture.test",pageHTML=`<!doctype html><html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><link rel="stylesheet" href="/fixture.css"></head><body><main><header><span id="account-avatar"></span><span id="account-display-name"></span><span id="account-email" hidden></span><span id="account-handle"></span><button id="gear" disabled>Личные настройки</button></header><textarea id="underlying-draft">Несохранённая задача</textarea><div id="existing-member-card">Карточка участника</div><button id="member-open">Открыть участника 7</button><button id="member-other">Открыть участника 9</button><div id="member-details" hidden></div></main><div data-client-update-notice-slot></div><script type="module" src="/fixture.js"></script></body></html>`;
const defaults={version:0,title:"",team:"",bio:"",timezone:"",status:"",availability:"",workEmail:"",workPhone:"",workMessenger:"",workEmailVisible:false,workPhoneVisible:false,workMessengerVisible:false};
const workKeys=["title","team","bio","timezone","status","availability"],contactKeys=["workEmail","workPhone","workMessenger"];
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER||undefined,headless:true});
const ctx=await browser.newContext({viewport:{width:1280,height:850},serviceWorkers:"block"});let actor=7,mode="old",writes=0,memberGate,memberStarted,memberFinished;const errors=[],requests=[],unexpected=[];
const profiles=new Map([7,8,9].map(id=>[id,{id,email:`login-${id}@example.invalid`,displayName:`Fixture ${id}`,handle:`fixture-${id}`,avatarRevision:0,version:1}]));
const details=new Map([7,8,9].map(id=>[id,{accountId:id,...defaults}]));
function projection(id){const value=details.get(id);if(!value)return;const result={accountId:id};for(const key of workKeys)result[key]=value[key];for(const key of contactKeys)if(value[key+"Visible"])result[key]=value[key];return result;}
try{
 await ctx.route("**/*",async route=>{const req=route.request(),u=new URL(req.url()),path=u.pathname;if(u.origin!==origin){unexpected.push(u.origin);return route.abort();}const reply=(json,status=200)=>route.fulfill({status,json,headers:{"Cache-Control":"no-store"}});
  if(path==="/")return route.fulfill({body:pageHTML,contentType:"text/html"});if(path==="/fixture.js")return route.fulfill({body:compiled.outputFiles[0].text,contentType:"text/javascript"});if(path==="/fixture.css")return route.fulfill({body:appCSS,contentType:"text/css"});
  if(path==="/api/auth/session")return profiles.has(actor)?reply({accountId:actor,email:profiles.get(actor).email,admin:actor===7,profile:profiles.get(actor)}):reply({error:"credentials"},401);
  if(path==="/api/auth/profile"){assert.equal(req.headers()["x-phara-account"],String(actor));return reply(profiles.get(actor));}
  if(path==="/api/auth/profile-details"||path.startsWith("/api/auth/profile-details/")){
   const viewer=actor,method=req.method(),entry={path,viewer,method};requests.push(entry);assert.equal(req.headers()["x-phara-account"],String(viewer));assert.equal(req.headers()["x-phara-profile-scope"],"12345678-9abc-4def-8123-456789abcdef");
   // Record actual intercepted requests and their fulfillment, not just a
   // page response event: rejected profile reads abort their own controller
   // when clearing the UI and Chromium may drop the response event.
   const send=(json,status=200)=>{entry.status=status;return entry.completed=reply(json,status);};
   if(!profiles.has(viewer))return send({error:"credentials"},401);
   if(path!=="/api/auth/profile-details"){const target=Number(path.split("/").at(-1));assert.equal(method,"GET");if(memberGate&&target===7){const wait=memberGate;memberStarted();await wait;try{return await send(projection(target));}catch{return;}finally{memberFinished?.();}}const projected=projection(target);return projected?send(projected):send({error:"profile-unavailable"},404);}
   if(mode==="old")return send({error:"not-found"},404);if(mode==="malformed")return send({...details.get(viewer),accountId:viewer+1});if(mode==="offline")return send({error:"temporary"},503);
   if(method==="GET")return send(details.get(viewer));assert.equal(method,"PUT");assert.equal(req.headers().origin,origin);const data=req.postDataJSON();assert.equal(Object.keys(data).length,13);assert.ok(!("accountId" in data));assert.ok(contactKeys.every(k=>typeof data[k+"Visible"]==="boolean"));
   const current=details.get(viewer);if(mode==="conflict"){mode="normal";details.set(viewer,{...current,version:current.version+1,title:"Changed elsewhere"});return send({error:"profile-conflict"},409);}if(data.version!==current.version)return send({error:"profile-conflict"},409);const saved={accountId:viewer,...data,version:current.version+1};details.set(viewer,saved);writes++;return send(saved);
  }
  return route.fulfill({status:404});
 });
 const page=await ctx.newPage();page.on("pageerror",e=>errors.push(e.message));page.setDefaultTimeout(15000);await page.goto(origin+"/");
 // The real panel installer expects the production notice slot. Assert the
 // module actually initialized before any clicks, then await session proof.
 assert.ok(await page.evaluate(()=>!!window.__profileDraftFixture),`profile fixture bootstrap failed: ${JSON.stringify(errors)}`);
 await page.evaluate(()=>window.__profileDraftFixture.initialVerification);assert.deepEqual(errors,[]);
 assert.equal(await page.locator("#client-update-notice").count(),1);assert.equal(await page.locator("#gear").isEnabled(),true,"synthetic verified session must enable settings");
 const gear=page.locator("#gear"),overlay=page.locator("#live-personal-settings"),profile=overlay.locator("#profile-view"),panel=profile.locator("#draft-profile-details"),close=()=>overlay.locator(".personal-settings-back").click();const field=name=>panel.locator(`[name="${name}"]`),status=panel.locator("#draft-profile-status"),save=panel.getByRole("button",{name:"Сохранить рабочий профиль",exact:true});
 async function open(st){const before=requests.length,beforeResponses=await page.evaluate(()=>window.__profileDraftFixture.responses.length);await gear.click();await overlay.waitFor();const seen=await page.evaluate(async before=>{await window.__profileDraftFixture.ready();return window.__profileDraftFixture.responses.slice(before);},beforeResponses);const entered=requests.slice(before).filter(r=>r.path==="/api/auth/profile-details");assert.equal(entered.length,1,`expected one intercepted own read after opening profile; observed ${JSON.stringify(requests.slice(before))}; page errors ${JSON.stringify(errors)}`);const [read]=entered;assert.equal(read.viewer,actor);assert.equal(read.method,"GET");assert.equal(read.status,st);await read.completed;assert.deepEqual(seen,[{path:"/api/auth/profile-details",method:"GET",status:st}],"actual API fetch observed the expected HTTP status before UI cleanup");await profile.locator("#profile-identity-form").waitFor();}
 await open(404);assert.equal(await panel.count(),0);assert.equal(await profile.locator('[name="handle"]').inputValue(),"fixture-7");await close();await overlay.waitFor({state:"hidden"});
 mode="malformed";await open(200);await page.waitForFunction(()=>!document.querySelector("#draft-profile-details"));assert.equal(await panel.count(),0);await close();await overlay.waitFor({state:"hidden"});
 mode="normal";await open(200);await panel.waitFor();assert.equal(await field("workEmailVisible").isChecked(),false);assert.equal(await field("workPhoneVisible").isChecked(),false);assert.equal(await field("workMessengerVisible").isChecked(),false);
 await field("title").fill("Engineer");await field("team").fill("Studio");await field("bio").fill("<img src=\"https://outside.invalid/x\"> plain text");await field("timezone").fill("Europe/Amsterdam");await field("status").fill("Working");await field("availability").selectOption("busy");await field("workEmail").fill("WORK@example.invalid");await field("workPhone").fill("+31 123 456");await field("workMessenger").fill("Telegram: @work");await save.click();await status.filter({hasText:"Рабочий профиль сохранён."}).waitFor();assert.equal(writes,1);assert.equal(details.get(7).workEmailVisible,false);assert.equal(await field("workEmail").inputValue(),"work@example.invalid");
 await field("workEmailVisible").check();await save.click();await panel.getByRole("group",{name:"Подтверждение видимости контактов"}).waitFor();assert.equal(writes,1);await panel.getByRole("button",{name:"Отмена",exact:true}).click();assert.equal(writes,1);await save.click();await panel.getByRole("group",{name:"Подтверждение видимости контактов"}).waitFor();await close();await overlay.waitFor({state:"hidden"});assert.equal(writes,1);await gear.click();await panel.waitFor();await save.click();await panel.getByRole("button",{name:"Подтвердить публикацию",exact:true}).click();await status.filter({hasText:"Рабочий профиль сохранён."}).waitFor();assert.equal(writes,2);assert.equal(details.get(7).workEmailVisible,true);assert.equal(details.get(7).workPhoneVisible,false);
 mode="conflict";await field("title").fill("Unsaved local draft");await save.click();await status.filter({hasText:"Профиль изменился"}).waitFor();assert.equal(await field("title").inputValue(),"Unsaved local draft");assert.equal(await save.isDisabled(),true);await panel.getByRole("button",{name:"Загрузить с сервера вместо правок",exact:true}).click();await page.waitForFunction(()=>document.querySelector('#draft-profile-details [name="title"]')?.value==="Changed elsewhere");
 mode="offline";await field("title").fill("Retry title");await save.click();await status.filter({hasText:"Не удалось подтвердить"}).waitFor();assert.equal(await field("title").inputValue(),"Retry title");mode="normal";await save.click();await status.filter({hasText:"Рабочий профиль сохранён."}).waitFor();assert.equal(writes,3);assert.equal(await profile.locator('[name="displayName"]').inputValue(),"Fixture 7");await close();await overlay.waitFor({state:"hidden"});assert.equal(await page.locator("#underlying-draft").inputValue(),"Несохранённая задача");
 actor=8;await page.evaluate(()=>window.__profileDraftFixture.verify());await open(200);await panel.waitFor();assert.equal(await field("workEmail").inputValue(),"");await close();await overlay.waitFor({state:"hidden"});await page.locator("#member-open").click();const card=page.locator("#member-details .draft-member-profile");await card.waitFor();assert.equal(await card.locator('[data-member-field="workEmail"]').textContent(),"work@example.invalid");assert.equal(await card.locator('[data-member-field="workPhone"]').count(),0);assert.equal(await card.locator('[data-member-field="workMessenger"]').count(),0);assert.equal(await card.locator('[data-member-field="bio"]').textContent(),'<img src="https://outside.invalid/x"> plain text');assert.equal(await card.locator("img,a").count(),0);assert.equal(await page.locator("#existing-member-card").textContent(),"Карточка участника");
 let release;memberGate=new Promise(r=>release=r);const started=new Promise(r=>memberStarted=r),finished=new Promise(r=>memberFinished=r);await page.locator("#member-open").click();await started;await page.locator("#member-other").click();await card.getByText("Участник не указал рабочие данные.").waitFor();memberGate=undefined;release();await finished;await page.waitForFunction(()=>document.getElementById("member-details").textContent.includes("Участник не указал"));assert.equal(await card.locator('[data-member-field="workEmail"]').count(),0);
 await page.setViewportSize({width:390,height:844});await open(200);await panel.waitFor();assert.ok(await overlay.evaluate(e=>e.scrollWidth<=390+2));await field("bio").fill("Мобильный профиль");await save.click();await status.filter({hasText:"Рабочий профиль сохранён."}).waitFor();assert.equal(details.get(8).bio,"Мобильный профиль");await close();await overlay.getByRole("combobox",{name:"Поиск настроек"}).waitFor();await close();await overlay.waitFor({state:"hidden"});
 await page.evaluate(()=>window.__profileDraftFixture.lose());assert.equal(await page.locator("#draft-profile-details").count(),0);assert.equal(await page.locator("#member-details").isVisible(),false);assert.equal(await gear.isDisabled(),true);assert.deepEqual(errors,[]);assert.deepEqual(unexpected,[]);console.log("PASS compiled draft profile: capability/old server, confirmation, CAS/offline retry, independent account, private member projection, safe plain text, stale response, 390px, logout");
} finally {await ctx.close();await browser.close();}
