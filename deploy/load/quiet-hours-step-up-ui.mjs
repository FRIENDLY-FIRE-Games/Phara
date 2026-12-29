// Real DOM + shared overlay, synthetic HTTP transport ONLY. Actual auth/PG
// provider remains independently tested in internal/auth; this test never
// asserts that a mocked 204 is credential authentication or live integration.
import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {createRequire} from "node:module";
import {resolve} from "node:path";
import {fileURLToPath} from "node:url";
const hosted=process.env.GITHUB_ACTIONS==="true"&&process.env.RUNNER_ENVIRONMENT==="github-hosted";
const local=process.env.PHARA_QUIET_UI_LOCAL==="1"&&!!process.env.PHARA_LOAD_BROWSER;
if(process.env.PHARA_LOCAL_SYNTHETIC!=="1"||(!hosted&&!local))throw Error("explicit isolated synthetic browser required");
const root=fileURLToPath(new URL("../../",import.meta.url));
const {build}=createRequire(new URL("../../web/package.json",import.meta.url))("esbuild");
const {chromium}=createRequire(import.meta.url)("playwright-core");
const appCSS=await readFile(resolve(root,"web/src/app.css"),"utf8");
const origin="https://quiet-step-up-fixture.invalid";
const intent={expectedVersion:7,expectedMandatory:false,mandatory:true,schedule:{enabled:true,zone:"Asia/Vladivostok",startMinute:1320,endMinute:420}};
const bootstrap=`
import {installLiveAccountPanels,paintAccountPanelDetails} from "../src/live-account-panels.ts";
import {mountLiveAccountOverlay} from "../src/live-account-overlay.ts";
import {mountDraftQuietStepUp,makeDraftQuietFixtureTransport} from "./quiet-hours-step-up.ts";
if(location.origin!==${JSON.stringify(origin)})throw Error("isolated fixture only");
if(navigator.mediaDevices)for(const method of ["getUserMedia","getDisplayMedia"])Object.defineProperty(navigator.mediaDevices,method,{value:()=>{throw Error("media capture forbidden")}});
const panels=installLiveAccountPanels(),gear=document.getElementById("gear");let allowed=true,confirmed=0,refreshes=0,ticks=0;
let proposed=${JSON.stringify(intent)};
paintAccountPanelDetails("fixture@example.invalid",true);
const draft=mountDraftQuietStepUp(panels.security,{allowed:()=>allowed,intent:()=>proposed,transport:makeDraftQuietFixtureTransport(7),onConfirmed:()=>{confirmed++},onRefreshRequired:()=>{refreshes++}});
const overlay=mountLiveAccountOverlay({panels,allowed:()=>true,onSelect:id=>{if(id!=="security")draft.cancel(false)},onClose:()=>draft.cancel(false),onLeaveSection:id=>{if(id==="security")draft.cancel(false)}});
gear.addEventListener("click",()=>overlay.open("security",gear));
setInterval(()=>document.getElementById("ticks").textContent=String(++ticks),30);
window.__quietUI={setAllowed(v){allowed=v;draft.roleChanged()},refresh(){draft.authoritativeRefresh()},counts:()=>({confirmed,refreshes,ticks}),changeIntent(){proposed={...proposed,schedule:{...proposed.schedule,endMinute:421}}},resetIntent(){proposed=${JSON.stringify(intent)}}};
`;
const compiled=await build({stdin:{contents:bootstrap,resolveDir:resolve(root,"web/drafts"),loader:"ts"},bundle:true,format:"esm",write:false});
const html=`<!doctype html><html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><link rel="stylesheet" href="/fixture.css"></head><body><main><button id="gear">Личные настройки</button><textarea id="underlying-draft">Несохранённая задача</textarea><div id="ticks">0</div></main><div data-client-update-notice-slot></div><script type="module" src="/fixture.js"></script></body></html>`;
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER||undefined,headless:true});const context=await browser.newContext({viewport:{width:1280,height:850},serviceWorkers:"block"});
try{
 let mode="normal",prepares=0,applies=0,syntheticWrites=0,hold,started;
 const errors=[],unexpected=[];const handle="A".repeat(43),credential="fixture-password-only",otp="987654";
 function block(){let release,mark;const gate=new Promise(r=>release=r),entered=new Promise(r=>mark=r);hold=gate;started=mark;return{release,entered};}
 await context.route("**/*",async route=>{const req=route.request(),u=new URL(req.url()),path=u.pathname;if(u.origin!==origin){unexpected.push(u.origin);return route.abort();}
  if(path==="/")return route.fulfill({body:html,contentType:"text/html"});if(path==="/fixture.css")return route.fulfill({body:appCSS,contentType:"text/css"});if(path==="/fixture.js")return route.fulfill({body:compiled.outputFiles[0].text,contentType:"text/javascript"});if(path==="/favicon.ico")return route.fulfill({status:404});
  const reply=(status,json)=>route.fulfill({status,...(json===undefined?{}:{json}),headers:{"Cache-Control":"no-store"}});
  if(path!=="/api/auth/admin/draft/quiet-hours-mandatory/prepare"&&path!=="/api/auth/admin/draft/quiet-hours-mandatory/apply"){unexpected.push(path);return route.abort();}
  assert.equal(req.method(),"POST");assert.equal(req.headers().origin,origin);assert.equal(req.headers()["x-phara-account"],"7");
  // Synthetic values only; intentionally do not retain request payloads or log
  // credential fields. The browser test is transport/UX, not auth proof.
  const body=req.postDataJSON();const currentMode=mode;
  if(path.endsWith("/prepare")){prepares++;assert.deepEqual(Object.keys(body).sort(),["expectedMandatory","expectedVersion","mandatory","schedule"]);assert.equal(body.expectedVersion,7);
   if(currentMode==="prepareHold"){started();await hold;try{return await reply(200,{handle,expiresAt:new Date(Date.now()+90000).toISOString(),intent:body});}catch{return;}}
   if(currentMode==="expired")return reply(200,{handle,expiresAt:new Date(Date.now()-1000).toISOString(),intent:body});
   if(currentMode==="wrongIntent")return reply(200,{handle,expiresAt:new Date(Date.now()+90000).toISOString(),intent:{...body,expectedVersion:8}});if(currentMode==="oversized")return reply(200,{handle,expiresAt:new Date(Date.now()+90000).toISOString(),intent:body,extra:"x".repeat(5000)});
   if(currentMode==="role")return reply(403,{error:"admin"});
   return reply(200,{handle,expiresAt:new Date(Date.now()+(currentMode==="short"?700:90000)).toISOString(),intent:body});
  }
  applies++;assert.deepEqual(Object.keys(body).sort(),["code","handle","intent","password"]);assert.equal(body.handle,handle);assert.equal(body.password===credential,true,"fixture password field bound");assert.equal(body.code===otp,true,"fixture TOTP field bound");assert.deepEqual(body.intent,intent);body.password="";body.code="";
  if(currentMode==="applyHoldDenied"||currentMode==="applyHoldUnknown"){started();await hold;try{if(currentMode==="applyHoldDenied")return await reply(401,{error:"credentials"});syntheticWrites++;return await reply(204);}catch{return;}}
  if(currentMode==="redirect")return route.fulfill({status:307,headers:{Location:"https://outside.invalid/blocked","Cache-Control":"no-store"}});if(currentMode==="role")return reply(403,{error:"admin"});if(currentMode==="stale")return reply(409,{error:"quiet-step-up-obsolete"});if(currentMode==="offline")return reply(503,{error:"server"});if(currentMode==="rate")return reply(429,{error:"rate"});
  syntheticWrites++;return reply(204);
 });
 const page=await context.newPage();page.on("pageerror",e=>errors.push(e.name));page.on("console",m=>{if(m.text().includes(credential)||m.text().includes(otp))errors.push("credential logged");if(m.type()==="error"&&!m.text().includes("Failed to load resource"))errors.push(m.type());});page.setDefaultTimeout(10000);await page.goto(origin+"/");await page.waitForFunction(()=>!!window.__quietUI);
 const gear=page.locator("#gear"),overlay=page.locator("#live-personal-settings"),panel=overlay.locator("#draft-quiet-step-up"),open=panel.getByRole("button",{name:"Проверить и подтвердить изменение"}),apply=panel.getByRole("button",{name:"Применить подтверждённое изменение"}),cancel=panel.getByRole("button",{name:"Отмена",exact:true}),password=panel.locator('[name="password"]'),code=panel.locator('[name="code"]'),status=panel.locator("#draft-quiet-status"),preview=panel.locator("#draft-quiet-preview");
 function message(text){return status.filter({hasText:text}).waitFor();}
 async function clearSecrets(){assert.equal(await password.inputValue(),"");assert.equal(await code.inputValue(),"");const clean=await page.evaluate(()=>({local:localStorage.length,session:sessionStorage.length,cookies:document.cookie,markup:document.body.innerText.includes("fixture-password-only")||document.body.innerHTML.includes("fixture-password-only")||document.body.innerText.includes("987654")||document.body.innerHTML.includes("987654")}));assert.deepEqual(clean,{local:0,session:0,cookies:"",markup:false});}
 async function fill(){await password.fill(credential);await code.fill(otp);}
 async function prepare(){mode="normal";await open.click();await password.waitFor();assert.equal(await password.evaluate(e=>document.activeElement===e),true);assert.ok((await preview.textContent()).includes("22:00–07:00 (Asia/Vladivostok)"));}
 async function refresh(){await page.evaluate(()=>window.__quietUI.refresh());assert.equal(await open.isEnabled(),true);}
 await gear.click();await overlay.waitFor();assert.equal(await panel.isVisible(),true);assert.equal(await overlay.evaluate(e=>{const r=e.getBoundingClientRect();return Math.abs(r.width-innerWidth)<2&&Math.abs(r.height-innerHeight)<2}),true);const initialTick=await page.evaluate(()=>window.__quietUI.counts().ticks);
 mode="prepareHold";let pending=block();await open.click();await pending.entered;await message("Проверяем актуальную политику");assert.equal(await password.isVisible(),false);await cancel.click();pending.release();await message("Изменение отменено");assert.equal(applies,0);assert.equal(await open.evaluate(e=>document.activeElement===e),true);await clearSecrets();
 await prepare();await fill();await password.press("Escape");await message("Изменение отменено");assert.equal(await overlay.isVisible(),true);assert.equal(applies,0);await clearSecrets();
 await prepare();await fill();await overlay.locator('[data-section="profile"]').click();await overlay.locator('[data-section="security"]').click();assert.equal(applies,0);await clearSecrets();
 mode="wrongIntent";await open.click();await message("Ответ подтверждения некорректен");assert.equal(await password.isVisible(),false);
 mode="oversized";await open.click();await message("Подтверждение недоступно");assert.equal(await password.isVisible(),false);
 mode="expired";await open.click();await message("Срок подтверждения истёк");mode="short";await open.click();await password.waitFor();await message("Срок подтверждения истёк");assert.equal(applies,0);await clearSecrets();
 await prepare();await fill();await page.evaluate(()=>window.__quietUI.changeIntent());await apply.click();await message("Выбранное изменение изменилось");assert.equal(applies,0);await clearSecrets();await page.evaluate(()=>window.__quietUI.resetIntent());
 mode="prepareHold";pending=block();await open.click();await pending.entered;await page.evaluate(()=>window.__quietUI.setAllowed(false));pending.release();await message("Право администратора недоступно");assert.equal(await open.isDisabled(),true);await clearSecrets();await page.evaluate(()=>{window.__quietUI.setAllowed(true);window.__quietUI.refresh()});
 await prepare();await fill();mode="applyHoldDenied";pending=block();await apply.click();await pending.entered;await message("Подтверждаем изменение");assert.equal(await apply.isDisabled(),true);await clearSecrets();pending.release();await message("Подтверждение не принято");assert.equal(syntheticWrites,0);await clearSecrets();await refresh();
 await prepare();await fill();mode="role";await apply.click();await message("Подтверждение не принято");assert.equal(syntheticWrites,0);await clearSecrets();await refresh();
 await prepare();await fill();mode="stale";await apply.click();await message("Подтверждение устарело");assert.equal(await open.isDisabled(),true);assert.equal(syntheticWrites,0);await clearSecrets();await refresh();
 await prepare();await fill();mode="offline";await apply.click();await message("Результат изменения не подтверждён");assert.equal(await open.isDisabled(),true);assert.equal(syntheticWrites,0);await clearSecrets();await refresh();
 await prepare();await fill();mode="redirect";await apply.click();await message("Результат изменения не подтверждён");assert.equal(syntheticWrites,0);await clearSecrets();await refresh();
 await prepare();await fill();mode="rate";await apply.click();await message("Слишком много попыток");assert.equal(syntheticWrites,0);await clearSecrets();
 await prepare();await fill();mode="normal";await apply.click();await message("Изменение подтверждено");assert.equal(syntheticWrites,1);assert.equal((await page.evaluate(()=>window.__quietUI.counts())).confirmed,1);await clearSecrets();
 await prepare();await fill();mode="applyHoldUnknown";pending=block();await apply.click();await pending.entered;await cancel.click();await message("Результат изменения не подтверждён");assert.equal(await open.isDisabled(),true);pending.release();await clearSecrets();assert.equal((await page.evaluate(()=>window.__quietUI.counts())).confirmed,1);await refresh();
 await overlay.locator(".personal-settings-back").click();await overlay.waitFor({state:"hidden"});assert.equal(await gear.evaluate(e=>document.activeElement===e),true);assert.equal(await page.locator("#underlying-draft").inputValue(),"Несохранённая задача");assert.ok(await page.evaluate(()=>window.__quietUI.counts().ticks)>initialTick);
 await page.setViewportSize({width:390,height:844});await gear.click();await overlay.waitFor();await prepare();assert.ok(await overlay.evaluate(e=>e.scrollWidth<=392));await fill();await cancel.click();await clearSecrets();await overlay.locator(".personal-settings-back").click();await overlay.getByRole("combobox",{name:"Поиск настроек"}).waitFor();await overlay.locator(".personal-settings-back").click();await overlay.waitFor({state:"hidden"});
 assert.ok(prepares>7&&applies===8);assert.deepEqual(errors,[]);assert.deepEqual(unexpected,[]);console.log("PASS real draft confirmation DOM/shared overlay: preview, loading/deny/expired/role revoke, focus/cancel, in-flight unknown, secrets cleared, 390px, underlying state preserved (synthetic transport only)");
}finally{await context.close();await browser.close();}
