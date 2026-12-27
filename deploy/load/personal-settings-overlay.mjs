// Opt-in hosted browser acceptance fixture for the isolated settings vertical
// slice. All state, roles, save responses, split panes and call are synthetic.
// Never start with a real server/account; no actual browser run is required for
// deterministic model tests. This script is intentionally not wired to CI yet.
import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {createRequire} from "node:module";
import {resolve} from "node:path";
import {fileURLToPath} from "node:url";
import {chromium} from "playwright-core";
if(process.env.GITHUB_ACTIONS!=="true"||process.env.PHARA_LOCAL_SYNTHETIC!=="1")throw Error("personal settings requires explicit isolated hosted synthetic fixture");
if(process.env.PHARA_SETTINGS_BUNDLE_ONLY!=="1"&&process.env.RUNNER_ENVIRONMENT!=="github-hosted")throw Error("personal settings browser fixture requires GitHub-hosted runner");
const root=fileURLToPath(new URL("../../",import.meta.url));
const requireWeb=createRequire(new URL("../../web/package.json",import.meta.url)),{build}=requireWeb("esbuild");
const fixture=JSON.parse(await readFile(resolve(root,"web/personal-settings-fixture.json"),"utf8"));
const appCSS=await readFile(resolve(root,"web/src/app.css"),"utf8");
const bootstrap=`
import {createSettingsModel,validateValue} from "./personal-settings-model.ts";
import {mountPersonalSettingsOverlay,makeConsoleLauncherTile} from "./personal-settings-overlay.ts";
import {setupAppearanceSettings} from "./appearance-settings.ts";
import {themeStorageKey} from "./appearance-model.ts";
const fixture=${JSON.stringify(fixture)},state=structuredClone(fixture);
// Bind the actual theme controller to the fixture's exact verified actor and
// isolated origin. The typed synthetic overlay drives its real radio controls;
// it does not duplicate theme resolution, persistence, or logout behavior.
const expectedOrigin="https://settings-overlay-fixture.invalid",themeKey=themeStorageKey(expectedOrigin,fixture.accountId);
if(location.origin!==expectedOrigin||fixture.accountId!==7||!themeKey)throw Error("invalid synthetic theme actor");
localStorage.removeItem(themeKey);const themeHost=document.createElement("section");themeHost.hidden=true;
for(const value of ["dark","light","system"]){const radio=document.createElement("input");radio.type="radio";radio.name="theme";radio.value=value;themeHost.append(radio);}
const themeStatus=document.createElement("p");themeStatus.id="appearance-status";const themeReset=document.createElement("button");themeReset.type="button";themeReset.id="appearance-reset";themeHost.append(themeStatus,themeReset);document.body.append(themeHost);
const themeController=setupAppearanceSettings(themeHost);themeController.show(fixture.accountId);
function setFixtureTheme(value){const control=[...themeHost.querySelectorAll('input[name="theme"]')].find(input=>input.value===value);if(!control||control.disabled)throw Error("invalid synthetic theme selection");control.checked=true;control.dispatchEvent(new Event("change"));}

const test=window.__settingsFixture={mode:"normal",requests:[],ticks:0,openedConsole:0};
const call=document.querySelector("#call-ticks");
const timer=setInterval(()=>call.textContent=String(++test.ticks),35);
if(navigator.mediaDevices)for(const method of ["getUserMedia","getDisplayMedia"])Object.defineProperty(navigator.mediaDevices,method,{value:()=>{throw Error("actual capture forbidden in settings fixture")}});
const draft=document.querySelector("#work-draft");draft.value="Несохранённый черновик";draft.setSelectionRange(2,7);
document.querySelector("#work-scroll").scrollTop=160;
function reply(req,signal){
 test.requests.push(structuredClone(req));
 return new Promise((resolve,reject)=>{
  setTimeout(()=>{
   if(signal.aborted){reject(Error("aborted"));return;}
   if(req.accountId!==fixture.accountId||req.serverScope!==fixture.serverScope)throw Error("wrong actor");
   const owner={accountId:fixture.accountId,serverScope:fixture.serverScope},section=state.sections.find(s=>s.id===req.section);
   if(test.mode==="offline"){resolve({ok:false,...owner,code:"offline"});return;}
   if(test.mode==="conflict"){section.version++;test.mode="normal";resolve({ok:false,...owner,code:"conflict",current:structuredClone(section)});return;}
   if(req.expectedVersion!==section.version||req.expectedPolicyVersion!==section.policyVersion){resolve({ok:false,...owner,code:"conflict",current:structuredClone(section)});return;}
   for(const [id,value] of Object.entries(req.values)){
    const row=section.fields.find(f=>f.descriptor.id===id);
    if(!row||row.effective.locked||!validateValue(row.descriptor,value)||id==="profile.handle"&&!/^[a-z0-9][a-z0-9._-]{0,31}$/.test(value)){resolve({ok:false,...owner,code:"invalid"});return;}
   }
   for(const [id,value] of Object.entries(req.values)){const row=section.fields.find(f=>f.descriptor.id===id);row.effective={...row.effective,value:id==="profile.display-name"?value.trim():value,source:"explicit"};}
   section.version++;resolve({ok:true,...owner,section:structuredClone(section)});
  },90);
 });
}
const model=createSettingsModel(state,reply,70),overlay=mountPersonalSettingsOverlay({model,onTheme:setFixtureTheme});
test.cleanup=()=>{clearInterval(timer);overlay.destroy();themeController.clear();localStorage.removeItem(themeKey);themeHost.remove();};
const gear=document.querySelector("#settings-gear");gear.onclick=()=>overlay.open(gear);
const tiles=document.querySelector("#service-tiles");
test.setRole=(role)=>{tiles.querySelector("[data-service=system-console]")?.remove();const verified=role!=="signed-out";if(!verified)themeController.clear();const serverAdmin=role==="admin"?fixture.adminConsole:role==="space"?fixture.spaceConsole:fixture.memberConsole;const tile=makeConsoleLauncherTile({verified,serverAdmin,service:{id:"system-console",route:"/console/",enabled:true,availability:"available"}},()=>{test.openedConsole++;const tab=document.createElement("button");tab.textContent="Системная консоль";tab.id="synthetic-console-tab";document.querySelector("#synthetic-tabs").append(tab);});if(tile)tiles.append(tile);};
test.setRole("member");
`;
const bundle=(await build({stdin:{contents:bootstrap,resolveDir:resolve(root,"web/src"),sourcefile:"synthetic-settings-fixture.ts",loader:"ts"},bundle:true,format:"esm",write:false,platform:"browser"})).outputFiles[0].text;
const html=`<!doctype html><html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><link rel="stylesheet" href="/app.css"><style>
body{display:flex;flex-direction:column;min-height:100vh;}#synthetic-header{display:flex;gap:.5rem;align-items:center;padding:.5rem;border-bottom:1px solid var(--edge);}#synthetic-tabs{display:flex;gap:.4rem;}#split{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));height:330px;gap:.75rem;padding:.75rem;}#work-scroll{overflow:auto;min-width:0;height:290px;border:1px solid var(--edge);}#work-scroll textarea{display:block;width:100%;height:100px;}#call-panel{background:var(--raised);border-radius:.5rem;padding:1rem;}#service-tiles{display:flex;gap:.5rem;padding:.75rem;flex-wrap:wrap;}@media(max-width:640px){#split{grid-template-columns:minmax(0,1fr);}#synthetic-header{flex-wrap:wrap;}#synthetic-tabs{flex-wrap:wrap;}}
</style></head><body><header id="synthetic-header"><strong>Phara</strong><div id="synthetic-tabs"><button type="button">Рабочее пространство</button><button type="button">Мессенджер</button></div><button id="settings-gear" type="button">Личные настройки</button></header><main id="split"><section id="work-scroll"><div style="height:160px">Документы</div><textarea id="work-draft" aria-label="Черновик"></textarea><div style="height:330px">Задачи</div></section><section id="call-panel"><h2>Синтетический звонок · подключено</h2><p id="call-ticks">0</p></section></main><div id="service-tiles"><button type="button" class="service-tile" data-service="workspace">Команда</button><button type="button" class="service-tile" data-service="messenger">Мессенджер</button></div><script type="module" src="/fixture.js"></script></body></html>`;
const origin="https://settings-overlay-fixture.invalid";
if(process.env.PHARA_SETTINGS_BUNDLE_ONLY==="1"){console.log("PASS isolated compiled fixture bundle (browser not launched)");process.exit(0);}
const browser=await chromium.launch({headless:true});
try{
 const ctx=await browser.newContext({viewport:{width:1280,height:850},serviceWorkers:"block"}),errors=[],blocked={http:0,ws:0};
 await ctx.routeWebSocket("**/*",socket=>{blocked.ws++;socket.close({code:1008,reason:"Synthetic fixture: no sockets permitted"});});
 const page=await ctx.newPage();page.setDefaultTimeout(15000);
 page.on("pageerror",error=>errors.push(error.message));
 await ctx.route("**/*",route=>{const url=new URL(route.request().url());if(url.origin!==origin||route.request().method()!=="GET"||url.search){blocked.http++;return route.abort();}const assets={"/":[html,"text/html; charset=utf-8"],"/app.css":[appCSS,"text/css"],"/fixture.js":[bundle,"text/javascript"]};const value=assets[url.pathname];return value?route.fulfill({body:value[0],contentType:value[1]}):route.fulfill({status:404,body:""});});
 await page.goto(origin+"/");await page.waitForFunction(()=>window.__settingsFixture?.ticks>1);
 const denied=await page.evaluate(async()=>{const http=await fetch("https://outside-settings-fixture.invalid/blocked",{mode:"no-cors"}).then(()=>false,()=>true);const ws=await new Promise(resolve=>{const s=new WebSocket("wss://outside-settings-fixture.invalid/blocked");const timer=setTimeout(()=>{s.close();resolve(false);},2000);s.onopen=()=>{clearTimeout(timer);s.close();resolve(false);};s.onclose=()=>{clearTimeout(timer);resolve(true);};s.onerror=()=>{clearTimeout(timer);resolve(true);};});return {http,ws};});assert.deepEqual(denied,{http:true,ws:true});assert.ok(blocked.http>=1&&blocked.ws>=1,"fixture must intercept all external HTTP and WebSocket attempts");
 const baseline=await page.evaluate(()=>({draft:document.querySelector("#work-draft").value,start:document.querySelector("#work-draft").selectionStart,end:document.querySelector("#work-draft").selectionEnd,scroll:document.querySelector("#work-scroll").scrollTop,ticks:window.__settingsFixture.ticks,split:document.querySelector("#split").getBoundingClientRect().width,tabs:document.querySelector("#synthetic-tabs").children.length}));
 const gear=page.locator("#settings-gear"),overlay=page.locator(".personal-settings-overlay");await gear.click();await overlay.waitFor();
 const box=await overlay.boundingBox();assert.ok(box&&box.x===0&&box.y===0&&box.width>=1279&&box.height>=849);assert.equal(await overlay.getByRole("heading",{name:"Профиль",exact:true}).isVisible(),true);assert.equal(await overlay.locator('[data-field="profile.handle"] input').inputValue(),"fixture");
 assert.equal(await page.locator("#synthetic-tabs > button").count(),baseline.tabs);await page.waitForFunction(t=>__settingsFixture.ticks>t,baseline.ticks+2);
 await overlay.locator('[data-section="appearance"]').click();const theme=overlay.locator('[data-field="appearance.theme"] select');await theme.selectOption("light");await overlay.locator(".personal-settings-save [role=status]").filter({hasText:"Сохранено."}).waitFor();await page.waitForFunction(()=>document.documentElement.dataset.theme==="light");assert.equal(await page.evaluate(()=>localStorage.getItem("phara:appearance:v2:"+location.origin+":7")),"light");
 const search=overlay.getByRole("combobox",{name:"Поиск настроек"});await search.fill("плотность");await search.press("ArrowDown");await search.press("Enter");const density=overlay.locator('[data-field="appearance.density"] select');assert.ok(await density.evaluate(node=>document.activeElement===node));assert.ok(await overlay.locator('[data-field="appearance.density"]').evaluate(node=>node.classList.contains("personal-settings-highlight")));
 await search.fill("звук");await overlay.getByRole("option").filter({hasText:"Звук"}).first().click();const sound=overlay.locator('[data-field="notifications.sound"]');assert.equal(await sound.getByRole("switch").isDisabled(),true);await sound.getByText("Установлено администратором сервера.",{exact:true}).waitFor();
 const badge=overlay.locator('[data-field="notifications.badges"]').getByRole("switch");await page.evaluate(()=>__settingsFixture.mode="offline");await badge.uncheck();await overlay.locator(".personal-settings-save [role=status]").filter({hasText:"Не удалось сохранить. Правки остались здесь."}).waitFor();assert.equal(await badge.isChecked(),false);await page.evaluate(()=>__settingsFixture.mode="normal");await overlay.getByRole("button",{name:"Повторить",exact:true}).click();await overlay.locator(".personal-settings-save [role=status]").filter({hasText:"Сохранено."}).waitFor();
 await page.evaluate(()=>__settingsFixture.mode="conflict");await badge.check();await overlay.locator(".personal-settings-save [role=status]").filter({hasText:/Настройки изменились/}).waitFor();await overlay.getByRole("button",{name:"Повторить",exact:true}).click();await overlay.locator(".personal-settings-save [role=status]").filter({hasText:"Сохранено."}).waitFor();
 await overlay.locator('[data-section="profile"]').click();const name=overlay.locator('[data-field="profile.display-name"] input');await name.fill("");await overlay.locator('[data-field="profile.display-name"]').getByText("Проверьте значение.").waitFor();await overlay.getByRole("button",{name:"Отменить правки",exact:true}).click();assert.equal(await name.inputValue(),"Ирина Пример");
 await overlay.getByRole("button",{name:"← Назад",exact:true}).click();await overlay.waitFor({state:"hidden"});await page.waitForFunction(()=>document.activeElement?.id==="settings-gear");
 const after=await page.evaluate(()=>({draft:document.querySelector("#work-draft").value,start:document.querySelector("#work-draft").selectionStart,end:document.querySelector("#work-draft").selectionEnd,scroll:document.querySelector("#work-scroll").scrollTop,ticks:window.__settingsFixture.ticks,split:document.querySelector("#split").getBoundingClientRect().width,tabs:document.querySelector("#synthetic-tabs").children.length}));
 assert.deepEqual({...after,ticks:baseline.ticks},baseline);assert.ok(after.ticks>baseline.ticks);
 await page.setViewportSize({width:390,height:844});await gear.click();await overlay.waitFor();assert.equal(await overlay.getByRole("heading",{name:"Профиль",exact:true}).isVisible(),true);await overlay.getByRole("button",{name:"← Назад",exact:true}).click();await search.waitFor();const account=overlay.getByRole("button",{name:/Аккаунт/});await account.click();assert.equal(await overlay.locator('[data-section="profile"]').isVisible(),false);await account.click();assert.equal(await overlay.locator('[data-section="profile"]').isVisible(),true);await search.fill("счётчики");await search.press("Enter");await overlay.locator('[data-field="notifications.badges"]').waitFor();assert.equal(await overlay.evaluate(e=>e.scrollWidth),390);await overlay.getByRole("button",{name:"← Назад",exact:true}).click();await search.waitFor();await overlay.getByRole("button",{name:"← Назад",exact:true}).click();await overlay.waitFor({state:"hidden"});
 assert.equal(await page.locator('[data-service="system-console"]').count(),0);await page.evaluate(()=>__settingsFixture.setRole("space"));assert.equal(await page.locator('[data-service="system-console"]').count(),0);await page.evaluate(()=>__settingsFixture.setRole("admin"));assert.equal(await page.locator("#service-tiles > button").last().getAttribute("data-service"),"system-console");await page.locator('[data-service="system-console"]').click();await page.locator("#synthetic-console-tab").waitFor();assert.equal(await overlay.isVisible(),false);assert.equal(await page.evaluate(()=>__settingsFixture.openedConsole),1);
 await page.evaluate(()=>__settingsFixture.cleanup());assert.equal(await page.locator("html").getAttribute("data-theme"),null);assert.equal(await page.evaluate(()=>localStorage.getItem("phara:appearance:v2:"+location.origin+":7")),null);assert.deepEqual(errors,[]);await ctx.close();console.log("PASS isolated compiled personal settings overlay: split, draft, scroll and simulated call, search/jump/keyboard, autosave/error/conflict, policy lock, 390px Back, separate admin console tile");
}finally{await browser.close();}
