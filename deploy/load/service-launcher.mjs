// Real compiled workspace and messenger in an isolated browser, with only synthetic APIs.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { join, extname, resolve } from "node:path";
import { chromium } from "playwright-core";
const dist=process.env.PHARA_MESSENGER_STATIC_DIST;
if(!dist || process.env.PHARA_LOCAL_SYNTHETIC!=="1")throw Error("launcher browser test requires explicit static synthetic fixture");
const origin="https://launcher-fixture.test",tab="aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee";
const workspaceService={id:"workspace",route:"/",enabled:true,availability:"available",capabilities:["workspace-v1"]};const service={id:"messenger",route:"/messenger/",enabled:true,availability:"available",capabilities:["platform-session-v1","webhook-v1"]};
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
async function open(accountId,viewport={width:1280,height:850},native=false,updates=false){
  let mode="disabled",signedIn=true,platformMode="verified",aggregateMode="verified",diagnosticsMode="verified",currentProfile={id:accountId,email:`fixture${accountId}@example.invalid`,displayName:"Fixture",handle:"fixture",avatarRevision:0,version:1};const observed=[],errors=[];let cliRows=[{id:accountId*10,createdAt:"2026-01-01T00:00:00Z",expiresAt:"2027-01-01T00:00:00Z"}],cliDeletions=0;let voiceMode="available",voicePrefs={version:0,ringEnabled:true,doNotDisturb:false,ignoredAccountIds:accountId===7?[99]:[]};
  const ctx=await browser.newContext({viewport,serviceWorkers:"block"});
  if(native)await ctx.addInitScript(()=>{window.__contexts=[];window.pharaShell={reportContext(x){window.__contexts.push(x)},onPrepareLeave(){},onSessionInvalidated(){},onCheckUpdates(){},prepareSessionEnd:async()=>true,sessionEnded(){}};});
  if(updates)await ctx.addInitScript(()=>{window.__testUpdateCalls=0;window.pharaNative={getInfo:async()=>({platform:"windows",version:"1.0.2",build:2}),install:async(version,progress)=>{window.__testUpdateCalls++;window.__testUpdateVersion=version;window.__testUpdateProgress=progress;return new Promise(resolve=>window.__testUpdateFinished=resolve);}};});
  await ctx.route("**/*",async route=>{
    const request=route.request(),u=new URL(request.url()),path=u.pathname;
    if(u.origin!==origin)return route.abort();
    const reply=(json,status=200)=>route.fulfill({status,json});
    if(path==="/api/auth/cli/connections"||path.startsWith("/api/auth/cli/connections/")){
      assert.equal(request.headers()["x-phara-account"],String(accountId));if(!signedIn)return reply({error:"auth"},401);
      if(request.method()==="DELETE"){const id=Number(path.split("/").at(-1));assert.ok(cliRows.some(row=>row.id===id));cliRows=cliRows.filter(row=>row.id!==id);cliDeletions++;return reply({revoked:true});}
      assert.equal(request.method(),"GET");return reply(cliRows);
    }
    if(updates&&path==="/api/client-releases/windows"){assert.equal(request.headers()["x-phara-account"],String(accountId));assert.equal(request.method(),"GET");return reply({platform:"windows",version:"1.0.3",build:3,downloadPath:"/api/client-releases/windows/1.0.3/download"});}
    if(path==="/api/auth/logout"){assert.equal(request.headers()["x-phara-account"],String(accountId));assert.equal(request.method(),"POST");signedIn=false;return route.fulfill({status:204});}
    if(path==="/api/auth/session"){if(platformMode==="offline")return reply({error:"temporary"},503);return signedIn?reply({email:`fixture${accountId}@example.invalid`,accountId:platformMode==="wrong-account"?accountId+1:accountId,admin:platformMode==="wrong-role"?accountId!==7:accountId===7,tasksEnabled:true,profile:currentProfile}):reply({error:"auth"},401);}
    if(path==="/api/platform/services"){
      observed.push(request.headers()["x-phara-account"]);
      assert.equal(observed.at(-1),String(accountId));
      if(!signedIn||mode==="auth")return reply({error:"platform-session"},401);
      if(mode==="offline")return reply({error:"platform-unavailable"},503);
      if(mode==="malformed")return reply({services:[workspaceService,{...service,route:"https://other.invalid/messenger/"}]});
      return reply({services:[workspaceService,{...service,enabled:mode!=="disabled",availability:mode}]});
    }
    if(path==="/api/auth/profile"){assert.equal(request.headers()["x-phara-account"],String(accountId));if(!signedIn)return reply({error:"auth"},401);if(request.method()==="PUT"){const data=request.postDataJSON();assert.equal(data.version,currentProfile.version);assert.equal(typeof data.displayName,"string");currentProfile={...currentProfile,displayName:data.displayName,handle:data.handle,version:currentProfile.version+1};}return reply(currentProfile);}
    if(path==="/api/auth/navigation")return reply({visibleTabs:["overview","documents","tasks"],recentSpaces:[]});
    if(path==="/api/spaces")return reply(accountId===8?[{id:2,name:"Fixture owned space",role:"owner"}]:[{id:1,name:"Fixture workspace",role:"owner"},{id:2,name:"Fixture workspace two",role:"owner"}]);
    if(path==="/api/auth/teams")return reply(accountId===7?[{id:1,name:"Fixture team",canManage:false}]:[]);
    if(path==="/api/auth/admin/registration-domains")return accountId===7?reply({domains:["fixture.invalid"]}):reply({error:"forbidden"},403);
    if(path==="/api/auth/admin/session-settings")return accountId===7?reply({rememberDays:30}):reply({error:"forbidden"},403);
    if(path==="/api/auth/admin/diagnostics"){
      assert.equal(request.headers()["x-phara-account"],String(accountId));assert.equal(request.method(),"GET");if(accountId!==7||platformMode!=="verified")return reply({error:"admin"},403);if(diagnosticsMode==="offline")return reply({error:"unavailable"},503);
      if(diagnosticsMode==="unknown")return reply({asOf:"2027-01-01T00:00:00Z",process:{state:"responding"},readiness:"unavailable"});
      return reply({asOf:"2027-01-01T00:00:00Z",process:{state:"responding",uptimeSeconds:90061,goVersion:"go-fixture",goroutines:12,heapBytes:1048576,runtimeBytes:8388608},readiness:"ready",pool:{max:4,total:diagnosticsMode==="malformed"?99:3,acquired:1,idle:1,constructing:1,acquireCount:7,canceledAcquireCount:2}});
    }
    if(path==="/api/auth/admin/users"){
      assert.equal(request.headers()["x-phara-account"],String(accountId));assert.equal(request.method(),"GET");if(accountId!==7||platformMode!=="verified")return reply({error:"admin"},403);
      const all=[...Array.from({length:53},(_,index)=>({id:100-index,email:`member-${index}@example.invalid`,role:"member",status:index===0?"invited":index===1?"inactive":"active",...(index<2?{}:{displayName:`Member ${index}`,handle:`member-${index}`,activatedAt:"2026-01-01T00:00:00Z"})})),{id:7,email:"fixture7@example.invalid",displayName:"Fixture",handle:"fixture",role:"admin",status:"active",activatedAt:"2026-01-01T00:00:00Z"}];
      const before=Number(u.searchParams.get("before")||0),id=Number(u.searchParams.get("id")||0),q=u.searchParams.get("q"),status=u.searchParams.get("status"),role=u.searchParams.get("role"),matching=all.filter(row=>(!before||row.id<before)&&(!id||row.id===id)&&(!q||[row.email,row.displayName,row.handle].some(v=>v?.toLowerCase().includes(q.toLowerCase())))&&(!status||row.status===status)&&(!role||row.role===role)),users=matching.slice(0,50);return reply({users,asOf:"2027-01-01T00:00:00Z",limit:50,scanLimit:10000,scanLimited:false,...(matching.length>50?{nextBefore:users.at(-1).id}:{})});
    }
    if(path==="/api/auth/admin/audit"){
      assert.equal(request.headers()["x-phara-account"],String(accountId));if(accountId!==7||platformMode!=="verified")return reply({error:"admin"},403);
      const pageDays=Number(u.searchParams.get("days")),exporting=u.searchParams.get("export")==="1",limit=exporting?1000:50,before=Number(u.searchParams.get("before")||0),filterAction=u.searchParams.get("action"),filterModule=u.searchParams.get("module"),filterActor=Number(u.searchParams.get("actorId")||0);
      const all=[...Array.from({length:53},(_,index)=>({id:100-index,at:"2027-01-01T00:00:00Z",action:"task.read",module:"tasks",actorId:7,actor:"=2+2",origin:"web",outcome:"success",objectKind:"task",objectId:index+1})),{id:1,at:"2027-01-01T00:00:00Z",action:"login",module:"security",actorId:8,actor:"Other",origin:"web",outcome:"denied"}];
      const matching=all.filter(e=>(!before||e.id<before)&&(!filterAction||e.action===filterAction)&&(!filterModule||e.module===filterModule)&&(!filterActor||e.actorId===filterActor)),events=matching.slice(0,limit);return reply({events,asOf:"2027-01-01T00:00:00Z",days:pageDays,limit,scanLimit:10000,scanLimited:exporting,truncated:exporting,...(!exporting&&matching.length>limit?{nextBefore:events.at(-1).id}:{})});
    }
    if(path==="/api/auth/admin/overview"){
      assert.equal(request.headers()["x-phara-account"],String(accountId));if(accountId!==7||platformMode!=="verified")return reply({error:"admin"},403);
      if(aggregateMode==="offline")return reply({error:"overview-unavailable"},503);
      const exact=value=>({state:"exact",value});return reply({asOf:"2027-01-01T00:00:00Z",rowLimit:50000,historyLimit:10000,metrics:{accounts:exact(3),activeAccounts:exact(2),tasks:exact(3),documents:{state:"limit"},attachmentBytes:aggregateMode==="malformed"?exact(-1):exact(323)},retainedTaskCreations:{state:"exact",days7:1,days30:2,days90:3}});
    }
    if(path==="/api/auth/registration")return reply({enabled:false});
    if(path==="/api/content-notifications")return reply({unread:0,notifications:[],items:[]});
    if(path==="/api/messenger/v1/session")return signedIn?reply({accountId,serverScope:"00000000-0000-4000-8000-000000000010",platformAdmin:accountId===7,capabilities:[]}):reply({error:"messenger-session"},401);
    if(path==="/api/messenger/v1/voice/preferences"){
      assert.equal(request.headers()["x-phara-account"],String(accountId));if(!signedIn)return reply({error:"auth"},401);
      if(voiceMode==="offline")return reply({error:"unavailable"},503);
      if(request.method()==="PUT"){const data=request.postDataJSON();if(voiceMode==="conflict"){voiceMode="available";voicePrefs={...voicePrefs,version:voicePrefs.version+1,ringEnabled:false};return reply({error:"conflict"},409);}assert.equal(data.version,voicePrefs.version);assert.equal(typeof data.ringEnabled,"boolean");assert.equal(typeof data.doNotDisturb,"boolean");assert.deepEqual(data.ignoredAccountIds,voicePrefs.ignoredAccountIds);voicePrefs={...data,version:voicePrefs.version+1};}
      return reply(voicePrefs);
    }
    if(path==="/api/messenger/v1/channels")return reply({channels:[]});
    if(path==="/api/messenger/v1/navigation/preferences")return reply({version:1,categories:[],directOrder:[]});
    if(path.startsWith("/api/"))return reply({error:"fixture-not-implemented"},404);
    const file=path==="/"?"index.html":path==="/messenger/"?"messenger/index.html":path.slice(1);
    if(!/^(?:messenger\/)?[\w.-]+$/.test(file))return route.abort();
    const types={".html":"text/html; charset=utf-8",".css":"text/css; charset=utf-8",".js":"text/javascript; charset=utf-8",".svg":"image/svg+xml",".json":"application/json"};
    try{return route.fulfill({body:await readFile(join(resolve(dist),file)),contentType:types[extname(file)]||"application/octet-stream"});}catch{return route.fulfill({status:404});}
  });
  const page=await ctx.newPage();page.on("pageerror",e=>errors.push(e.message));
  const tile=page.locator('[data-service="messenger"]');
  async function ready(enabled){await page.waitForFunction(value=>{const el=document.querySelector('[data-service="messenger"]');return el&&el.disabled!==value&&!el.querySelector('small')?.textContent?.includes('…');},enabled);}
  async function refresh(next,enabled){mode=next;const completed=page.waitForResponse(r=>r.url()===origin+"/api/platform/services");await page.evaluate(()=>window.dispatchEvent(new Event("online")));await completed;await ready(enabled);}
  const url=origin+"/?service=launcher"+(native?`&nativeInstance=${tab}`:"");
  await page.goto(url);await page.locator("#service-launcher:not([hidden])").waitFor();await ready(false);
  assert.equal(await page.locator("#app-rail").isVisible(),false);
  assert.equal(await page.locator('[data-service="workspace"]').isEnabled(),true);
  assert.equal(await page.locator("#service-tiles > button:last-child").getAttribute("data-service"),"system-console");assert.equal(await page.locator('[data-service="system-console"]').isVisible(),accountId===7);
  return {ctx,page,tile,errors,observed,refresh,ready,mode:next=>{mode=next;},platformMode:next=>{platformMode=next;},aggregateMode:next=>{aggregateMode=next;},diagnosticsMode:next=>{diagnosticsMode=next;},voiceMode:next=>{voiceMode=next;},cliDeletions:()=>cliDeletions,signOut:()=>{signedIn=false;}};
}
try{
  const updateFixture=await open(7,undefined,true,true);await updateFixture.refresh("available",true);await updateFixture.tile.click();await updateFixture.page.locator("#messenger-shell:not([hidden])").waitFor();
  const updatePage=updateFixture.page,updateURL=updatePage.url(),updateModal=updatePage.locator("#live-personal-settings");await updatePage.locator("#client-update-notice:not([hidden])").waitFor();assert.equal(await updatePage.evaluate(()=>window.__testUpdateCalls),0);await updatePage.locator("#client-update-later").click();
  await updatePage.locator("#personal-settings-button").click();await updateModal.locator('[data-section="updates"]').click();await updateModal.locator("#client-install-update:not([hidden]):not([disabled])").click();await updatePage.waitForFunction(()=>window.__testUpdateVersion==="1.0.3");
  await updatePage.evaluate(()=>window.__testUpdateProgress({stage:"downloading",received:500,total:2000}));await updateModal.locator("#client-update-progress span").filter({hasText:"25%"}).waitFor();assert.equal(await updateModal.locator("#client-install-update").isDisabled(),true);
  await updateModal.locator(".personal-settings-back").click();await updateModal.waitFor({state:"hidden"});assert.equal(updatePage.url(),updateURL);await updatePage.locator("#client-update-notice-progress span").filter({hasText:"25%"}).waitFor();
  await updatePage.evaluate(()=>window.__testUpdateFinished({status:"cancelled"}));await updatePage.locator("#client-update-notice-progress").waitFor({state:"hidden"});await updatePage.locator("#personal-settings-button").click();await updateModal.locator('[data-section="updates"]').click();await updateModal.locator("#client-install-update:not([disabled])").waitFor();assert.equal(await updatePage.evaluate(()=>window.__testUpdateCalls),1);assert.equal(updatePage.url(),updateURL);assert.deepEqual(updateFixture.errors,[]);await updateFixture.ctx.close();
  const first=await open(7,undefined,true),second=await open(8,{width:390,height:844});
  await first.refresh("available",true);
  await second.refresh("offline",false);assert.equal(await second.page.evaluate(()=>document.documentElement.scrollWidth),390);
  await first.refresh("malformed",false);await first.refresh("available",true);
  // The checked service can disappear before selection. Fresh verification must fail closed.
  first.mode("unavailable");await first.tile.click();await first.ready(false);assert.equal(new URL(first.page.url()).pathname,"/");
  await first.refresh("available",true);
  await first.tile.click();await first.page.waitForURL(origin+`/messenger/?nativeInstance=${tab}`);
  await first.page.locator("#messenger-shell:not([hidden])").waitFor();
  await first.page.waitForFunction(()=>window.__contexts.at(-1)?.service==="messenger"&&window.__contexts.at(-1)?.signedIn);
  assert.equal(await first.page.evaluate(()=>window.__contexts.at(-1).spaceId),undefined);
  await first.page.reload();await first.page.locator("#messenger-shell:not([hidden])").waitFor();
  assert.equal(new URL(first.page.url()).pathname,"/messenger/");
  const messengerURL=first.page.url();await first.page.locator("#personal-settings-button").click();const live=first.page.locator("#live-personal-settings");await live.waitFor();await first.page.locator("#profile-editing:not([hidden])").waitFor();assert.equal(first.page.url(),messengerURL);await first.page.locator("#profile-identity-form [name=displayName]").fill("Fixture renamed");await first.page.locator("#profile-identity-form button[type=submit]").click();await first.page.locator("#profile-edit-status").filter({hasText:"Профиль сохранён."}).waitFor();assert.equal(await first.page.locator("#account-display-name").textContent(),"Fixture renamed");await live.locator(".personal-settings-back").click();await live.waitFor({state:"hidden"});assert.equal(first.page.url(),messengerURL);assert.equal(new URL(first.page.url()).searchParams.get("nativeInstance"),tab);await first.page.waitForFunction(()=>document.activeElement?.id==="personal-settings-button");
  await first.page.locator("#profile-toggle").click();await first.page.locator('[data-account-view="appearance"]').click();await live.locator("#appearance-view:not([hidden])").waitFor();await first.page.locator('input[name="theme"][value="light"]').check();await live.locator(".personal-settings-back").click();await live.waitFor({state:"hidden"});assert.equal(first.page.url(),messengerURL);await first.page.waitForFunction(()=>document.documentElement.dataset.theme==="light");
  // Shared theme uses one real scoped device preference, never a legacy email.
  const themeKey=`phara:appearance:v2:${origin}:7`;
  assert.equal(await first.page.evaluate(key=>localStorage.getItem(key),themeKey),"light");
  const themePeer=await first.ctx.newPage();await themePeer.goto(origin+"/?service=launcher");await themePeer.locator('[data-service="workspace"]').click();await themePeer.locator("#spaces-directory:not([hidden])").waitFor();await themePeer.waitForFunction(()=>document.documentElement.dataset.theme==="light");
  await themePeer.locator("#personal-settings-button").click();const themeModal=themePeer.locator("#live-personal-settings");await themeModal.locator('[data-section="appearance"]').click();
  await themePeer.emulateMedia({colorScheme:"dark"});await themeModal.locator('input[name="theme"][value="system"]').check();await themePeer.waitForFunction(()=>document.documentElement.dataset.theme==="dark");
  await themePeer.emulateMedia({colorScheme:"light"});await themePeer.waitForFunction(()=>document.documentElement.dataset.theme==="light");assert.equal(await themePeer.evaluate(key=>localStorage.getItem(key),themeKey),"system");
  await themeModal.locator('input[name="theme"][value="dark"]').check();await first.page.waitForFunction(()=>document.documentElement.dataset.theme==="dark");
  await themeModal.locator('input[name="theme"][value="light"]').check();await first.page.waitForFunction(()=>document.documentElement.dataset.theme==="light");
  await themeModal.locator("#appearance-reset").click();await first.page.waitForFunction(()=>document.documentElement.dataset.theme==="dark");assert.equal(await themePeer.evaluate(key=>localStorage.getItem(key),themeKey),null);
  await themePeer.evaluate(()=>{localStorage.setItem("phara:appearance:fixture7@example.invalid","light");localStorage.setItem(`phara:appearance:v2:${location.origin}:8`,"light");});await themePeer.reload();await themePeer.locator("#personal-settings-button").waitFor();await themePeer.waitForFunction(()=>document.documentElement.dataset.theme==="dark");
  assert.equal(await second.page.evaluate(()=>document.documentElement.dataset.theme),"dark");await themePeer.close();
  // No native updater bridge: only the existing manual installer listing; no fabricated install action.
  await first.page.locator("#personal-settings-button").click();await live.locator('[data-section="updates"]').click();await live.locator("#client-update-status").filter({hasText:"Установщики пока не опубликованы"}).waitFor();assert.equal(await live.locator("#client-install-update").isVisible(),false);assert.equal(await live.locator("#client-check-updates").isVisible(),false);await live.locator(".personal-settings-back").click();await live.waitFor({state:"hidden"});assert.equal(first.page.url(),messengerURL);
  // Own CLI connections are available without navigating away or exposing tokens.
  await first.page.locator("#personal-settings-button").click();await live.locator('[data-section="security"]').click();
  const connections=live.locator("#cli-connection-list");await connections.locator('[data-connection-id="70"]').waitFor();
  await connections.getByRole("button",{name:"Отозвать подключение",exact:true}).click();await connections.getByRole("button",{name:"Отмена",exact:true}).click();assert.equal(first.cliDeletions(),0);
  await connections.getByRole("button",{name:"Отозвать подключение",exact:true}).click();await live.locator(".personal-settings-back").click();await live.waitFor({state:"hidden"});assert.equal(first.cliDeletions(),0);assert.equal(first.page.url(),messengerURL);
  await first.page.locator("#personal-settings-button").click();await live.locator('[data-section="security"]').click();await connections.getByRole("button",{name:"Отозвать подключение",exact:true}).click();await connections.getByRole("button",{name:"Подтвердить отзыв",exact:true}).click();await live.locator("#cli-connections-status").filter({hasText:"Активных подключений нет."}).waitFor();assert.equal(first.cliDeletions(),1);await live.locator(".personal-settings-back").click();await live.waitFor({state:"hidden"});assert.equal(first.page.url(),messengerURL);
  // Voice preferences are real versioned server values, shared across surfaces.
  await first.page.locator("#personal-settings-button").click();await live.locator('[data-section="voice"]').click();
  const ring=live.locator("#voice-ring-enabled"),dnd=live.locator("#voice-ring-dnd"),voiceStatus=live.locator("#voice-preferences-status");
  await live.locator("#voice-ring-enabled:not([disabled])").waitFor();assert.equal(await ring.isChecked(),true);assert.equal(await dnd.isChecked(),false);
  await dnd.check();await voiceStatus.filter({hasText:"Сохранено на сервере."}).waitFor();assert.equal(await dnd.isChecked(),true);
  await live.locator(".personal-settings-back").click();await live.waitFor({state:"hidden"});assert.equal(first.page.url(),messengerURL);
  const voiceWorkspace=await first.ctx.newPage();await voiceWorkspace.goto(origin+"/?service=launcher");await voiceWorkspace.locator('[data-service="workspace"]').click();await voiceWorkspace.locator("#spaces-directory:not([hidden])").waitFor();await voiceWorkspace.locator("#personal-settings-button").click();const voiceModal=voiceWorkspace.locator("#live-personal-settings");await voiceModal.locator('[data-section="voice"]').click();await voiceModal.locator("#voice-ring-dnd:not([disabled])").waitFor();assert.equal(await voiceModal.locator("#voice-ring-dnd").isChecked(),true);
  first.voiceMode("conflict");await voiceModal.locator("#voice-ring-dnd").uncheck();await voiceModal.locator("#voice-preferences-status").filter({hasText:"Настройки изменились"}).waitFor();assert.equal(await voiceModal.locator("#voice-ring-dnd").isDisabled(),true);
  await voiceModal.locator("#voice-preferences-reload").click();await voiceModal.locator("#voice-ring-enabled:not([disabled])").waitFor();assert.equal(await voiceModal.locator("#voice-ring-enabled").isChecked(),false);assert.equal(await voiceModal.locator("#voice-ring-dnd").isChecked(),true);
  await voiceModal.locator("#voice-preferences-reset").click();await voiceModal.locator("#voice-preferences-status").filter({hasText:"Сохранено на сервере."}).waitFor();assert.equal(await voiceModal.locator("#voice-ring-enabled").isChecked(),true);assert.equal(await voiceModal.locator("#voice-ring-dnd").isChecked(),false);
  first.voiceMode("offline");await voiceModal.locator("#voice-preferences-reload").click();await voiceModal.locator("#voice-preferences-status").filter({hasText:"недоступны"}).waitFor();assert.equal(await voiceModal.locator("#voice-ring-enabled").isDisabled(),true);first.voiceMode("available");await voiceWorkspace.close();
  // The actual overlay writes device-local shortcuts; another workspace tab of
  // the same verified account sees the new binding and can reset it live.
  await first.page.locator("#personal-settings-button").click();const keySearch=live.getByRole("combobox",{name:"Поиск настроек"});await keySearch.fill("поиск пространства");await keySearch.press("Enter");
  const sourceKey=live.locator('[data-shortcut-command="shortcuts.workspace.search"]');await sourceKey.waitFor();await sourceKey.selectOption("Mod+Alt+M");
  const other=await first.ctx.newPage();other.on("pageerror",e=>first.errors.push(e.message));await other.goto(origin+"/?service=launcher");await other.locator('[data-service="workspace"]').click();await other.locator("#spaces-directory:not([hidden])").waitFor();
  await other.locator('.search-shortcut[title*="Ctrl+Alt+M"]').waitFor();await other.reload();await other.locator('.search-shortcut[title*="Ctrl+Alt+M"]').waitFor();
  await other.keyboard.press("Control+Alt+m");await other.locator("#search-view:not([hidden])").waitFor();
  await other.locator("#personal-settings-button").click();const otherModal=other.locator("#live-personal-settings");await otherModal.locator('[data-section="shortcuts"]').click();await otherModal.locator("#device-shortcut-reset").click();await otherModal.locator(".personal-settings-back").click();await otherModal.waitFor({state:"hidden"});await other.locator('.search-shortcut[title*="Ctrl+K"]').waitFor();
  await first.page.waitForFunction(()=>document.querySelector('[data-shortcut-command="shortcuts.workspace.search"]')?.value==="Mod+K");await other.close();
  await live.locator(".personal-settings-back").click();await live.waitFor({state:"hidden"});assert.equal(first.page.url(),messengerURL);
  assert.equal(await first.page.locator("#system-console-button").count(),0);
  await first.page.locator("#services-launcher-button").click();await first.page.locator("#service-launcher:not([hidden])").waitFor();
  await first.page.locator('[data-service="system-console"]').click();await first.page.locator("#system-console-view:not([hidden])").waitFor();
  assert.equal(await first.page.locator("#app-rail").isVisible(),false);assert.equal(new URL(first.page.url()).searchParams.get("service"),"system-console");
  assert.equal(new URL(first.page.url()).searchParams.get("nativeInstance"),tab);
  await first.page.waitForFunction(()=>window.__contexts.at(-1)?.service==="system-console"&&window.__contexts.at(-1)?.signedIn&&!window.__contexts.at(-1)?.spaceId);
  await first.page.locator("#console-overview:not([hidden])").waitFor();
  assert.equal(await first.page.locator("[data-console-panel]:not([hidden])").count(),1);
  for(const [metric,value] of [["spaces","2"],["teams","1"],["domains","1"],["rememberDays","30"]]){const observed=first.page.locator(`[data-console-metric="${metric}"]:not([hidden]) dd`);await observed.waitFor();assert.equal(await observed.textContent(),value);}
  for(const [metric,value] of [["accounts","3"],["activeAccounts","2"],["tasks","3"],["attachmentBytes","323"]]){const observed=first.page.locator(`[data-console-aggregate="${metric}"]:not([hidden]) dd`);await observed.waitFor();assert.equal(await observed.textContent(),value);}
  const limited=first.page.locator('[data-console-aggregate="documents"]:not([hidden]) dd');await limited.waitFor();assert.equal(await limited.textContent(),"Предел подсчёта");
  await first.page.locator("#console-task-history:not([hidden])").waitFor();assert.deepEqual(await first.page.locator("#console-task-history strong").allTextContents(),["1","2","3"]);
  await first.page.locator('[data-console-service="messenger"]:not([hidden]) dd[data-availability="available"]').waitFor();
  first.aggregateMode("malformed");await first.page.locator("#console-overview-refresh").click();await first.page.locator("#console-overview-refresh:not([disabled])").waitFor();assert.equal(await first.page.locator("[data-console-aggregate]:not([hidden])").count(),0);assert.equal(await first.page.locator("#console-task-history").isVisible(),false);first.aggregateMode("verified");
  first.mode("malformed");await first.page.locator("#console-overview-refresh").click();await first.page.locator("#console-overview-refresh:not([disabled])").waitFor();assert.equal(await first.page.locator('[data-console-service="messenger"]').isVisible(),false);assert.equal(await first.page.locator('[data-console-service="workspace"]').isVisible(),true);first.mode("available");
  await first.page.locator('[data-console-section="diagnostics"]').click();const diagnostic=first.page.locator("#admin-diagnostics");await diagnostic.locator('[data-diagnostic="process"]').filter({hasText:"Отвечает"}).waitFor();assert.equal(await diagnostic.locator('[data-diagnostic="uptime"]').textContent(),"1 д 1 ч 1 мин 1 с");assert.equal(await diagnostic.locator('[data-diagnostic="heap"]').textContent(),"1 МиБ");assert.equal(await diagnostic.locator('[data-diagnostic="pool-max"]').textContent(),"4");await diagnostic.locator('[data-diagnostic="service-workspace"][data-availability="available"]').waitFor();
  first.diagnosticsMode("unknown");await diagnostic.locator("#diagnostics-refresh").click();await diagnostic.locator('[data-diagnostic="readiness"]').filter({hasText:"Проверка не прошла"}).waitFor();assert.equal(await diagnostic.locator('[data-diagnostic="heap"]').textContent(),"Нет данных");assert.equal(await diagnostic.locator('[data-diagnostic="pool-total"]').textContent(),"Нет данных");
  first.diagnosticsMode("malformed");first.mode("malformed");await diagnostic.locator("#diagnostics-refresh").click();await diagnostic.locator("#diagnostics-runtime-status").filter({hasText:"Не удалось получить"}).waitFor();await diagnostic.locator('[data-diagnostic="service-workspace"][data-availability="available"]').waitFor();assert.equal(await diagnostic.locator('[data-diagnostic="service-messenger"]').textContent(),"Нет данных");
  first.diagnosticsMode("offline");first.mode("offline");await diagnostic.locator("#diagnostics-refresh").click();await diagnostic.locator("#diagnostics-services-status").filter({hasText:"Не удалось получить"}).waitFor();assert.equal(await diagnostic.locator('[data-diagnostic="process"]').textContent(),"Нет данных");assert.equal(await diagnostic.locator('[data-diagnostic="service-workspace"]').textContent(),"Нет данных");first.diagnosticsMode("verified");first.mode("available");await diagnostic.locator("#diagnostics-refresh").click();await diagnostic.locator('[data-diagnostic="process"]').filter({hasText:"Отвечает"}).waitFor();
  await first.page.locator('[data-console-section="users"]').click();const directory=first.page.locator("#admin-users");await directory.locator("tbody tr").first().waitFor();assert.equal(await directory.locator("tbody tr").count(),50);await directory.getByRole("button",{name:"Ранее по ID",exact:true}).click();await directory.locator("#admin-users-status").filter({hasText:"Пользователей на странице: 4"}).waitFor();await directory.getByRole("button",{name:"Позже по ID",exact:true}).click();await directory.locator("#admin-users-status").filter({hasText:"Пользователей на странице: 50"}).waitFor();
  await directory.locator('[name="q"]').fill("7");await directory.locator('[name="role"]').selectOption("admin");await directory.locator('[name="status"]').selectOption("active");await directory.getByRole("button",{name:"Найти",exact:true}).click();await directory.locator("#admin-users-status").filter({hasText:"Пользователей на странице: 1"}).waitFor();assert.ok((await directory.locator('[data-user-id="7"]').textContent()).includes("Администратор сервера"));assert.equal(await directory.getByRole("button",{name:/Деактивировать|Реактивировать|Сменить роль/}).count(),0);await directory.getByRole("button",{name:"Пригласить пользователя",exact:true}).click();await first.page.locator("#console-invite:not([hidden]) #invite").waitFor();
  await first.page.locator('[data-console-section="audit"]').click();const audit=first.page.locator("#server-audit");if(!await audit.evaluate(e=>e.open))await audit.locator("summary").click();await audit.locator("tbody tr").first().waitFor();assert.equal(await audit.locator("tbody tr").count(),50);
  await audit.locator('[name="days"]').selectOption("7");await audit.locator('[name="module"]').selectOption("tasks");await audit.locator('[name="action"]').fill("task.read");await audit.locator('[name="actor"]').fill("7");await audit.getByRole("button",{name:"Применить фильтры",exact:true}).click();await audit.locator("#admin-audit-status").filter({hasText:"Событий на странице: 50"}).waitFor();
  await audit.getByRole("button",{name:"Ранее",exact:true}).click();await audit.locator("#admin-audit-status").filter({hasText:"Событий на странице: 3"}).waitFor();assert.equal(await audit.locator("tbody tr").count(),3);await audit.getByRole("button",{name:"Позже",exact:true}).click();await audit.locator("#admin-audit-status").filter({hasText:"Событий на странице: 50"}).waitFor();
  const auditDownload=first.page.waitForEvent("download");await audit.getByRole("button",{name:"Экспорт CSV",exact:true}).click();const auditFile=await auditDownload;assert.match(auditFile.suggestedFilename(),/-partial\.csv$/);const auditText=await readFile(await auditFile.path(),"utf8");assert.ok(auditText.includes(`"'=2+2"`));await audit.locator("#admin-audit-status").filter({hasText:"Экспорт неполный"}).waitFor();
  const sessions=first.page.locator('[data-console-section="sessions"]'),group=first.page.locator(".console-nav-group").filter({has:sessions});
  await group.locator("summary").click();assert.equal(await sessions.isVisible(),false);
  const search=first.page.locator("#console-search");await search.fill("запомнить дни");await search.press("Enter");
  await first.page.locator("#console-sessions:not([hidden])").waitFor();await first.page.waitForFunction(()=>document.activeElement?.getAttribute("name")==="rememberDays"&&document.activeElement?.closest("label")?.classList.contains("console-jump-highlight"));
  assert.equal(await sessions.getAttribute("aria-current"),"page");assert.equal(await sessions.isVisible(),true);
  await first.page.reload();await first.page.locator("#console-sessions:not([hidden])").waitFor();assert.equal(new URL(first.page.url()).searchParams.get("service"),"system-console");
  await first.page.setViewportSize({width:390,height:844});await first.page.locator('[data-console-section="overview"]').click();await first.page.locator("#console-overview:not([hidden])").waitFor();assert.ok(await first.page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));
  await search.fill("несуществующий параметр");await first.page.locator("#console-search-empty:not([hidden])").waitFor();await search.press("Escape");assert.equal(await first.page.locator("#console-search-results").isVisible(),false);
  await first.page.setViewportSize({width:1280,height:850});
  await first.page.locator(".console-back").click();await first.page.locator("#service-launcher:not([hidden])").waitFor();await first.ready(true);
  await first.tile.click();await first.page.locator("#messenger-shell:not([hidden])").waitFor();
  // Optional platform lookup failure must never expose an unverified console
  // or settings identity. A role disagreement in either direction is fatal.
  for(const id of [7,8]){
    const f=await open(id);
    f.platformMode("offline");await f.page.goto(origin+"/messenger/");await f.page.locator("#messenger-shell:not([hidden])").waitFor();
    assert.equal(await f.page.locator("#system-console-button").count(),0);assert.equal(await f.page.locator("#personal-settings-button").isVisible(),false);
    f.platformMode("verified");await f.page.reload();await f.page.locator("#messenger-shell:not([hidden])").waitFor();
    assert.equal(await f.page.locator("#system-console-button").count(),0);assert.equal(await f.page.locator("#personal-settings-button").isVisible(),true);
    f.platformMode("offline");const refresh=f.page.waitForResponse(r=>r.url()===origin+"/api/auth/session"&&r.status()===503);await f.page.evaluate(()=>window.dispatchEvent(new Event("online")));await refresh;await f.page.waitForFunction(()=>!document.getElementById("messenger-shell").hasAttribute("aria-busy")&&!document.getElementById("system-console-button"));
    assert.equal(await f.page.locator("#system-console-button").count(),0);
    f.platformMode("wrong-role");await f.page.reload();await f.page.locator("#messenger-unavailable:not([hidden]) #messenger-signin:not([hidden])").waitFor();assert.equal(await f.page.locator("#messenger-shell").isVisible(),false);
    f.platformMode("wrong-account");await f.page.reload();await f.page.locator("#messenger-unavailable:not([hidden]) #messenger-signin:not([hidden])").waitFor();assert.equal(await f.page.locator("#personal-settings-button").isVisible(),false);
    assert.deepEqual(f.errors,[]);await f.ctx.close();
  }
  const revoked=await open(7);revoked.platformMode("wrong-role");await revoked.page.locator('[data-service="system-console"]').click();await revoked.page.waitForFunction(()=>!document.getElementById("account").hidden&&!document.getElementById("service-launcher").hidden&&document.querySelector('[data-service="system-console"]').hidden);
  assert.equal(await revoked.page.locator("#admin-settings").isVisible(),false);assert.notEqual(new URL(revoked.page.url()).searchParams.get("service"),"system-console");assert.deepEqual(revoked.errors,[]);await revoked.ctx.close();
  const revokedOverview=await open(7);await revokedOverview.page.locator('[data-service="system-console"]').click();await revokedOverview.page.locator('[data-console-aggregate="accounts"]:not([hidden])').waitFor();revokedOverview.platformMode("wrong-role");await revokedOverview.page.locator("#console-overview-refresh").click();await revokedOverview.page.locator("#service-launcher:not([hidden])").waitFor();assert.equal(await revokedOverview.page.locator('[data-service="system-console"]').isVisible(),false);assert.equal(await revokedOverview.page.locator("#admin-settings").isVisible(),false);assert.equal(await revokedOverview.page.locator("[data-console-aggregate]:not([hidden])").count(),0);assert.deepEqual(revokedOverview.errors,[]);await revokedOverview.ctx.close();
  const revokedAudit=await open(7);await revokedAudit.page.locator('[data-service="system-console"]').click();await revokedAudit.page.locator('[data-console-section="audit"]').click();const staleAudit=revokedAudit.page.locator("#server-audit");if(!await staleAudit.evaluate(e=>e.open))await staleAudit.locator("summary").click();await staleAudit.locator("tbody tr").first().waitFor();revokedAudit.platformMode("wrong-role");await staleAudit.getByRole("button",{name:"Обновить журнал",exact:true}).click();await revokedAudit.page.locator("#service-launcher:not([hidden])").waitFor();assert.equal(await staleAudit.locator("tbody tr").count(),0);assert.equal(await revokedAudit.page.locator('[data-service="system-console"]').isVisible(),false);assert.deepEqual(revokedAudit.errors,[]);await revokedAudit.ctx.close();
  // Separate browser/account remains on launcher, workspace is independently usable.
  assert.equal(await second.tile.isDisabled(),true);await second.page.goto(origin+"/?service=system-console");await second.page.locator("#service-launcher:not([hidden])").waitFor();assert.equal(await second.page.locator('[data-service="system-console"]').isVisible(),false);assert.equal(await second.page.locator("#admin-settings").isVisible(),false);await second.page.locator('[data-service="workspace"]').click();await second.page.locator("#spaces-directory:not([hidden])").waitFor();assert.equal(await second.page.locator("#system-console-button").isVisible(),false);await second.page.locator("#personal-settings-button").click();const mobile=second.page.locator("#live-personal-settings");await mobile.waitFor();assert.equal(await mobile.locator("#profile-view").isVisible(),true);assert.equal(await second.page.locator("#account").getAttribute("data-active-view"),"spaces-directory");await mobile.locator(".personal-settings-back").click();await mobile.getByRole("combobox",{name:"Поиск настроек"}).waitFor();await mobile.locator('[data-section="shortcuts"]').click();const mobileKey=mobile.locator('[data-shortcut-command="shortcuts.workspace.search"]');assert.equal(await mobileKey.inputValue(),"Mod+K");await mobileKey.selectOption("Mod+Alt+H");assert.equal(await mobileKey.inputValue(),"Mod+Alt+H");assert.ok(await second.page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));await mobile.locator("#device-shortcut-reset").click();await mobile.locator(".personal-settings-back").click();await mobile.getByRole("combobox",{name:"Поиск настроек"}).waitFor();await mobile.locator('[data-section="security"]').click();await mobile.locator('[data-connection-id="80"]').waitFor();assert.equal(await mobile.locator("#cli-connection-list li").count(),1);assert.equal(second.cliDeletions(),0);assert.ok(await second.page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));await mobile.locator(".personal-settings-back").click();await mobile.getByRole("combobox",{name:"Поиск настроек"}).waitFor();await mobile.locator('[data-section="voice"]').click();await mobile.locator("#voice-ring-enabled:not([disabled])").waitFor();assert.equal(await mobile.locator("#voice-ring-dnd").isChecked(),false);assert.equal(await mobile.locator("#voice-ring-enabled").isChecked(),true);assert.ok(await second.page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));await mobile.locator(".personal-settings-back").click();await mobile.getByRole("combobox",{name:"Поиск настроек"}).waitFor();await mobile.locator(".personal-settings-back").click();await mobile.waitFor({state:"hidden"});assert.equal(await second.page.locator("#spaces-directory").isVisible(),true);
  await second.page.locator('#services-launcher-button').click();await second.page.locator("#service-launcher:not([hidden])").waitFor();await second.ready(false);
  await second.refresh("available",true);second.signOut();await second.tile.click();await second.page.locator("#login:not([hidden])").waitFor();assert.equal(new URL(second.page.url()).pathname,"/");
  await first.page.locator("#profile-toggle").click();await first.page.locator("#logout").click();await first.page.locator("#login:not([hidden])").waitFor();assert.equal(new URL(first.page.url()).pathname,"/");
  assert.deepEqual([...first.errors,...second.errors],[]);await first.ctx.close();await second.ctx.close();
  console.log("PASS compiled launcher capability/recheck/offline/malformed/expired, fixed native restore, independent account/mobile workspace");
} finally {await browser.close();}
