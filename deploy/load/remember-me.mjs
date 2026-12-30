import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import { chromium } from "playwright-core";

if (process.env.GITHUB_ACTIONS !== "true") throw new Error("remember-me requires isolated CI accounts");
let input = "";
process.stdin.setEncoding("utf8");
for await (const chunk of process.stdin) input += chunk;
const fixture = JSON.parse(input);
const origin = "http://127.0.0.1:8082";
const browser = await chromium.launch({ executablePath: fixture.executablePath ?? undefined, headless: true });
try {
  const admin = await browser.newContext({acceptDownloads:true});
  await admin.addCookies([{ name: "phara_session", value: fixture.adminToken, url: origin, httpOnly: true, sameSite: "Strict" }]);
  const settings = await admin.newPage();
  await settings.goto(origin);
  await settings.locator('#account:not([hidden])').waitFor();
  if(!await settings.locator("#system-console-view").isVisible()){await settings.locator("#services-launcher-button").click();await settings.locator('[data-service="system-console"]').click();}await settings.locator("#system-console-view:not([hidden])").waitFor();
  await settings.locator("#console-overview:not([hidden])").waitFor();
  const actualPolicy=()=>settings.locator('[data-console-metric="rememberDays"]:not([hidden]) dd');
  await actualPolicy().waitFor();assert.equal(await actualPolicy().textContent(),"30");
  const humans=settings.locator('[data-console-aggregate="accounts"]:not([hidden]) dd'),activated=settings.locator('[data-console-aggregate="activeAccounts"]:not([hidden]) dd');await humans.waitFor();await activated.waitFor();const count=text=>Number(text.replace(/\s/g,""));assert.ok(count(await humans.textContent())>=count(await activated.textContent())&&count(await activated.textContent())>=1);
  await settings.locator('[data-console-service="workspace"]:not([hidden]) dd[data-availability="available"]').waitFor();
  await settings.locator('[data-console-section="sessions"]').click();
  const field = settings.locator('#session-settings input');
  await settings.locator('#session-settings button:not([disabled])').waitFor();
  assert.equal(await field.inputValue(), "30");
  await field.fill("7");
  await settings.locator('#session-settings button').click();
  await settings.getByText("Срок сохранения входа обновлён.", {exact: true}).waitFor();
  await settings.locator('[data-console-section="overview"]').click();await actualPolicy().waitFor();assert.equal(await actualPolicy().textContent(),"7","the real saved policy must update the overview");
  await settings.locator('[data-console-section="sessions"]').click();
  await settings.reload();
  await settings.locator('#account:not([hidden])').waitFor();
  if(!await settings.locator("#system-console-view").isVisible()){await settings.locator("#services-launcher-button").click();await settings.locator('[data-service="system-console"]').click();}await settings.locator("#system-console-view:not([hidden])").waitFor();
  await settings.locator("#console-sessions:not([hidden])").waitFor(); // Remember the actual last authorized section.
  await settings.locator('[data-console-section="sessions"]').click();
  await settings.locator('#session-settings button:not([disabled])').waitFor();
  assert.equal(await field.inputValue(), "7");
  // Every system console navigation entry shows its own real settings surface.
  for (const [section, selector] of [["domains", "#registration-domains"], ["users", "#admin-users"], ["invite", "#invite"], ["teams", "#create-team"],
    ["service-accounts", "#create-service-account"], ["audit", "#server-audit"], ["sessions", "#session-settings"]]) {
    await settings.locator(`[data-console-section="${section}"]`).click();
    await settings.locator(selector).waitFor();
    assert.equal(await settings.locator('[data-console-panel]:not([hidden])').count(), 1);
    assert.equal(await settings.locator(`[data-console-section="${section}"]`).getAttribute("aria-current"), "page");
  }
  // Actual local Phara runtime and readiness snapshot, not invented host metrics.
  const diagnosticLoaded=settings.waitForResponse(r=>r.url()===origin+"/api/auth/admin/diagnostics"&&r.ok());await settings.locator('[data-console-section="diagnostics"]').click();const diagnostic=settings.locator("#admin-diagnostics"),diagnosticData=await (await diagnosticLoaded).json();assert.equal(diagnosticData.process.state,"responding");assert.equal(diagnosticData.readiness,"ready");assert.ok(Number.isSafeInteger(diagnosticData.process.uptimeSeconds)&&diagnosticData.process.uptimeSeconds>=0&&diagnosticData.process.goroutines>0&&diagnosticData.process.heapBytes>0);assert.ok(diagnosticData.pool.max>0&&diagnosticData.pool.total===diagnosticData.pool.acquired+diagnosticData.pool.idle+diagnosticData.pool.constructing);
  await diagnostic.locator('[data-diagnostic="process"]').filter({hasText:"Отвечает"}).waitFor();assert.equal(await diagnostic.locator('[data-diagnostic="readiness"]').textContent(),"Готов");assert.equal(Number((await diagnostic.locator('[data-diagnostic="pool-max"]').textContent()).replace(/\s/g,"")),diagnosticData.pool.max);await diagnostic.locator('[data-diagnostic="service-workspace"][data-availability="available"]').waitFor();
  const diagnosticRefresh=settings.waitForResponse(r=>r.url()===origin+"/api/auth/admin/diagnostics"&&r.ok());await diagnostic.locator("#diagnostics-refresh").click();const nextDiagnostic=await (await diagnosticRefresh).json();assert.ok(nextDiagnostic.process.uptimeSeconds>=diagnosticData.process.uptimeSeconds&&nextDiagnostic.pool.acquireCount>=diagnosticData.pool.acquireCount);await diagnostic.locator("#diagnostics-runtime-status").filter({hasText:"Снимок API на"}).waitFor();await settings.setViewportSize({width:390,height:844});assert.ok(await settings.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));await settings.setViewportSize({width:1280,height:850});
  // Actual authorized admin directory: search the current human account by ID.
  const adminSession=await settings.evaluate(async()=>{const r=await fetch("/api/auth/session",{credentials:"same-origin",cache:"no-store"});if(!r.ok)throw Error("session");return r.json();});
  await settings.locator('[data-console-section="users"]').click();const users=settings.locator("#admin-users");await users.locator("tbody tr").first().waitFor();await users.locator('[name="q"]').fill(String(adminSession.accountId));await users.locator('[name="role"]').selectOption("admin");await users.locator('[name="status"]').selectOption("active");const userLoaded=settings.waitForResponse(r=>r.url().includes("/api/auth/admin/users?")&&new URL(r.url()).searchParams.get("id")===String(adminSession.accountId)&&r.ok());await users.getByRole("button",{name:"Найти",exact:true}).click();await userLoaded;await users.locator("#admin-users-status").filter({hasText:"Пользователей на странице: 1"}).waitFor();const own=users.locator(`[data-user-id="${adminSession.accountId}"]`);assert.equal(await users.locator("tbody tr").count(),1);assert.ok((await own.textContent()).includes(adminSession.email));assert.ok((await own.textContent()).includes("Администратор сервера"));assert.ok((await own.textContent()).includes("Активна"));assert.equal(await users.getByRole("button",{name:/Деактивировать|Реактивировать|Сменить роль/}).count(),0);
  await settings.setViewportSize({width:390,height:844});assert.ok(await settings.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));await settings.setViewportSize({width:1280,height:850});await users.getByRole("button",{name:"Пригласить пользователя",exact:true}).click();await settings.locator("#console-invite:not([hidden]) #invite").waitFor();
  // Actual server audit records the just-saved policy, filtered on the server.
  await settings.locator('[data-console-section="audit"]').click();const audit=settings.locator("#server-audit");if(!await audit.evaluate(e=>e.open))await audit.locator("summary").click();
  await audit.locator('[name="days"]').selectOption("1");await audit.locator('[name="module"]').selectOption("security");await audit.locator('[name="action"]').fill("settings.remember-me");await audit.locator('[name="actor"]').fill(String(adminSession.accountId));
  const auditLoaded=settings.waitForResponse(r=>r.url().includes("/api/auth/admin/audit?")&&new URL(r.url()).searchParams.get("action")==="settings.remember-me"&&r.ok());await audit.getByRole("button",{name:"Применить фильтры",exact:true}).click();await auditLoaded;await audit.locator("tbody tr").first().waitFor();assert.ok((await audit.locator("tbody tr").allTextContents()).every(t=>t.includes("Настройка срока сохранения входа")));assert.ok(!(await audit.locator("tbody").textContent()).includes(adminSession.email));
  const exactAuditExport=request=>{const url=new URL(request.url()),q=url.searchParams;return url.origin===origin&&url.pathname==="/api/auth/admin/audit"&&q.get("export")==="1"&&q.get("days")==="1"&&q.get("module")==="security"&&q.get("action")==="settings.remember-me"&&q.get("actorId")===String(adminSession.accountId)&&!q.has("before");};
  const verifyExportRequest=request=>{assert.equal(request.method(),"GET");assert.equal(request.headers()["x-phara-account"],String(adminSession.accountId));};
  const [jsonRequest,jsonFile]=await Promise.all([settings.waitForRequest(exactAuditExport),settings.waitForEvent("download"),audit.getByRole("button",{name:"Экспорт JSON",exact:true}).click()]);verifyExportRequest(jsonRequest);
  const exported=JSON.parse(await readFile(await jsonFile.path(),"utf8"));assert.equal(exported.schemaVersion,1);assert.equal(exported.scope,"filter");assert.deepEqual(exported.filters,{days:1,module:"security",actionFiltered:true,actorFilter:"id"});assert.ok(!Object.hasOwn(exported.filters,"action")&&!Object.hasOwn(exported.filters,"actor"));assert.equal(exported.completeFilter,true);assert.equal(exported.truncated,false);assert.equal(exported.eventCount,exported.events.length);assert.equal(exported.limit,1000);assert.equal(exported.scanLimit,10000);assert.match(exported.redaction,/metadata-only/);assert.ok(exported.events.length>=1&&exported.events.every(e=>e.action==="settings.remember-me"&&e.actorId===adminSession.accountId&&e.module==="security"));assert.ok(!JSON.stringify(exported).includes(adminSession.email));await jsonFile.delete();
  const [csvRequest,csvFile]=await Promise.all([settings.waitForRequest(exactAuditExport),settings.waitForEvent("download"),audit.getByRole("button",{name:"Экспорт CSV",exact:true}).click()]);verifyExportRequest(csvRequest);
  const csvText=await readFile(await csvFile.path(),"utf8"),[header,manifest]=csvText.replace(/^\uFEFF/,"").split("\r\n",2),cells=line=>line.slice(1,-1).split('","'),manifestRow=Object.fromEntries(cells(header).map((key,i)=>[key,cells(manifest)[i]]));assert.equal(manifestRow.recordType,"manifest");assert.equal(manifestRow.schemaVersion,"1");assert.equal(manifestRow.scope,"filter");assert.equal(manifestRow.completeFilter,"true");assert.equal(manifestRow.truncated,"false");assert.equal(manifestRow.days,"1");assert.equal(manifestRow.moduleFilter,"security");assert.equal(manifestRow.actionFiltered,"true");assert.equal(manifestRow.actorFilter,"id");assert.ok(Number(manifestRow.eventCount)>=1);assert.match(manifestRow.redaction,/metadata-only/);assert.ok(csvText.includes('"event"'));assert.ok(csvText.includes('"settings.remember-me"'));assert.ok(!manifest.includes("settings.remember-me"));assert.ok(!csvText.includes(adminSession.email));await csvFile.delete();
  await settings.setViewportSize({width:390,height:844});assert.ok(await settings.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));await settings.setViewportSize({width:1280,height:850});await settings.locator('[data-console-section="sessions"]').click();
  assert.equal(await settings.locator(".app-rail").isVisible(), false);
  const [navBounds, panelBounds] = await Promise.all([settings.locator(".console-navigation").boundingBox(), settings.locator("#console-sessions").boundingBox()]);
  assert.ok(navBounds.x + navBounds.width <= panelBounds.x + 1, "system navigation must sit left of the active settings panel");
  await settings.setViewportSize({width:390,height:844});
  assert.ok(await settings.evaluate(() => document.documentElement.scrollWidth <= innerWidth+2),"system console must fit mobile viewport");
  await settings.locator(".console-back").click();
  await settings.locator("#service-launcher:not([hidden])").waitFor();

  const user = await browser.newContext();
  const page = await user.newPage();
  await page.goto(origin);
  await page.locator('#login:not([hidden])').waitFor();
  const remember = page.locator('#login input[name=rememberMe]');
  assert.equal(await remember.isChecked(), false);
  await page.locator('#login input[name=email]').fill(fixture.email);
  await page.locator('#login input[name=password]').fill(fixture.password);
  await remember.check();
  await page.locator('#login button[type=submit]').click();
  await page.locator('#account:not([hidden])').waitFor();
  const cookie = (await user.cookies()).find(c => c.name === "phara_session");
  assert.ok(cookie?.httpOnly);
  assert.ok(Math.abs(cookie.expires - Date.now() / 1000 - 7 * 86400) < 15);
  const reopened = await browser.newContext({ storageState: await user.storageState() });
  const resumed = await reopened.newPage();
  await resumed.goto(origin);
  await resumed.locator('#account:not([hidden])').waitFor();
  assert.equal(await resumed.locator('#account-email').textContent(), fixture.email);
  const deniedAudit=await resumed.evaluate(async()=>{const s=await (await fetch("/api/auth/session",{credentials:"same-origin"})).json();return (await fetch("/api/auth/admin/audit?export=1",{headers:{"X-Phara-Account":String(s.accountId)},credentials:"same-origin"})).status;});assert.equal(deniedAudit,403);
  await resumed.goto(origin+"/?service=system-console");await resumed.locator("#service-launcher:not([hidden])").waitFor();assert.equal(await resumed.locator('[data-service="system-console"]').isVisible(),false,"non-administrator must not have a system console");await resumed.locator('[data-service="workspace"]').click();
  assert.equal(await resumed.locator("#admin-settings").isVisible(),false);
  async function closePersonalSettings() {
    const modal=resumed.locator("#live-personal-settings");
    if(!await modal.isVisible())return;
    await modal.locator(".personal-settings-back").click();
    // At mobile width the first Back returns to the section list.
    if(await modal.isVisible())await modal.locator(".personal-settings-back").click();
    await modal.waitFor({state:"hidden"});
  }
  async function accountPage(view) {
    await closePersonalSettings();
    if(view==="profile"){await resumed.locator("#profile-toggle").click();await resumed.locator('#profile-menu [data-open-view="profile"]').click();}
    else {await resumed.locator("#personal-settings-button").click();const modal=resumed.locator("#live-personal-settings"),section=modal.locator(`[data-section="${view==="account-settings"?"security":"appearance"}"]`);if(!await section.isVisible())await modal.locator(".personal-settings-back").click();await section.click();}
    await resumed.locator(`#${view==="account-settings"?"security":view}-view:not([hidden])`).waitFor();
    if(view==="profile"||view==="appearance")await resumed.locator(`#live-personal-settings #${view}-view:not([hidden])`).waitFor();
  }
  await accountPage("profile");
  assert.equal(await resumed.locator("#profile-email").textContent(),fixture.email);
  assert.equal(await resumed.locator("#profile-role").textContent(),"Пользователь");
  await accountPage("account-settings");
  await resumed.locator("#cli-connections > summary").waitFor();
  const accountModal=resumed.locator("#live-personal-settings"),updatesSection=accountModal.locator('[data-section="updates"]');if(!await updatesSection.isVisible())await accountModal.locator(".personal-settings-back").click();await updatesSection.click();await accountModal.locator("#client-updates").waitFor();
  assert.equal(await resumed.locator("#space-settings").isVisible(),false);
  assert.equal(await resumed.locator("#admin-settings").isVisible(),false);
  await closePersonalSettings();
  const metadataResponse=resumed.waitForResponse(r=>new URL(r.url()).pathname==="/api/auth/personal/current-session"&&r.status()===200);
  await resumed.locator("#personal-settings-button").click();const sessionModal=resumed.locator("#live-personal-settings");await sessionModal.locator('[data-section="security"]').click();
  const metadata=await metadataResponse;assert.equal(metadata.headers()["cache-control"],"no-store");const currentSession=await metadata.json();assert.deepEqual(Object.keys(currentSession).sort(),["accountId","asOf","expiresAt"]);assert.equal(metadata.request().headers()["x-phara-account"],String(currentSession.accountId));assert.ok(Date.parse(currentSession.expiresAt)>Date.parse(currentSession.asOf));
  await sessionModal.locator("#current-session-details").waitFor();assert.equal(await sessionModal.locator("#current-session-expiry").getAttribute("datetime"),currentSession.expiresAt);assert.equal(await sessionModal.locator("#current-session-asof").getAttribute("datetime"),currentSession.asOf);await closePersonalSettings();assert.equal(await resumed.locator("#current-session-expiry").textContent(),"");
  await accountPage("appearance");
  await resumed.locator('input[name="theme"][value="light"]').check();
  assert.equal(await resumed.locator("html").getAttribute("data-theme"),"light");
  await resumed.reload();
  await resumed.locator("#account:not([hidden])").waitFor();
  await accountPage("appearance");
  assert.equal(await resumed.locator('input[name="theme"][value="light"]').isChecked(),true,"appearance must persist after reload");
  await resumed.emulateMedia({colorScheme:"dark"});
  await resumed.locator('input[name="theme"][value="system"]').check();
  assert.equal(await resumed.locator("html").getAttribute("data-theme"),"dark");
  await resumed.emulateMedia({colorScheme:"light"});
  await resumed.waitForFunction(() => document.documentElement.dataset.theme === "light");
  await resumed.setViewportSize({width:390,height:844});
  assert.ok(await resumed.evaluate(() => document.documentElement.scrollWidth <= innerWidth+2),"appearance must fit mobile viewport");
  await resumed.locator("#motion-reduced").check();assert.equal(await resumed.locator("html").getAttribute("data-motion"),"reduced");await resumed.locator("#content-text-size").selectOption("extra-large");assert.equal(await resumed.locator("html").getAttribute("data-content-text-size"),"extra-large");await resumed.locator("#accent-color").selectOption("teal");assert.equal(await resumed.locator("html").getAttribute("data-accent-color"),"teal");await resumed.locator("#list-density").selectOption("compact");assert.equal(await resumed.locator("html").getAttribute("data-list-density"),"compact");assert.ok(await resumed.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));
  await closePersonalSettings();
  await resumed.locator("#profile-toggle").click();
  await resumed.locator("#switch-account").click();
  await resumed.locator("#login:not([hidden])").waitFor();
  assert.equal(await resumed.locator("html").getAttribute("data-theme"),null,"signed-out view must not retain the former account theme");
  assert.equal(await resumed.locator("html").getAttribute("data-motion"),null,"signed-out view must not retain the former account motion override");
  assert.equal(await resumed.locator("html").getAttribute("data-content-text-size"),null,"signed-out view must not retain former account content size");
  assert.equal(await resumed.locator("html").getAttribute("data-accent-color"),null,"signed-out view must not retain former account accent");
  assert.equal(await resumed.locator("html").getAttribute("data-list-density"),null,"signed-out view must not retain former account density");
  assert.equal(await resumed.locator('#login input[name="email"]').inputValue(),"");
  assert.equal(await resumed.locator('#login input[name="password"]').inputValue(),"");
  assert.equal((await resumed.request.get(origin+"/api/auth/session")).status(),401);
  assert.equal((await page.request.get(origin+"/api/auth/session")).status(),401,"switch must revoke the old shared session, not merely hide the account");
  await resumed.locator('#login input[name="email"]').fill(fixture.email);
  await resumed.locator('#login input[name="password"]').fill(fixture.password);
  await resumed.locator('#login button[type="submit"]').click();
  await resumed.locator("#account:not([hidden])").waitFor();
  await resumed.locator("#profile-toggle").click();
  await resumed.locator("#logout").click();
  await resumed.locator("#login:not([hidden])").waitFor();
  assert.equal((await resumed.request.get(origin+"/api/auth/session")).status(),401);
  console.log("PASS separate personal pages, role-protected system console, live theme and secure account switching/logout");
} finally {
  await browser.close();
}
