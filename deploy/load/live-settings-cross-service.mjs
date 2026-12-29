// Real shared production settings renderer + actual service CSS, synthetic only.
import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {createRequire} from "node:module";
import {resolve} from "node:path";
import {fileURLToPath} from "node:url";
import {chromium} from "playwright-core";
if(process.env.PHARA_LOCAL_SYNTHETIC!=="1")throw Error("requires explicit synthetic fixture");
const hosted=process.env.GITHUB_ACTIONS==="true"&&process.env.RUNNER_ENVIRONMENT==="github-hosted";
const local=process.env.PHARA_SETTINGS_LOCAL_BROWSER;
if(!hosted&&!local)throw Error("requires hosted isolated runner or explicit local headless browser");
const root=fileURLToPath(new URL("../../",import.meta.url));
const requireWeb=createRequire(new URL("../../web/package.json",import.meta.url)),{build}=requireWeb("esbuild");
const appCSS=await readFile(resolve(root,"web/src/app.css"),"utf8"),messengerCSS=await readFile(resolve(root,"web/src/messenger/messenger.css"),"utf8");
const bootstrap =
  'import {installLiveAccountPanels} from "./live-account-panels.ts"; import {mountLiveAccountOverlay} from "./live-account-overlay.ts";'+
  'const panels=installLiveAccountPanels();const parent=panels.profile.parentNode;const beforeHidden=panels.profile.hidden;'+
  'const settings=mountLiveAccountOverlay({panels,allowed:()=>true,onSelect:()=>{},onClose:()=>{}});'+
  'document.querySelector("#gear").addEventListener("click",e=>settings.open("profile",e.currentTarget));'+
  'document.querySelector("#menu").addEventListener("click",e=>settings.open("appearance",e.currentTarget));'+
  'document.querySelector("#compact-opener").addEventListener("click",()=>document.querySelector("#compact").showModal());'+
  'window.fixture={settings,panels,restored:()=>panels.profile.parentNode===parent&&panels.profile.hidden===beforeHidden};';
const bundle=(await build({stdin:{contents:bootstrap,resolveDir:resolve(root,"web/src"),sourcefile:"synthetic-live-settings.ts",loader:"ts"},bundle:true,format:"esm",write:false,platform:"browser"})).outputFiles[0].text;
const origin="https://live-settings-fixture.invalid";
const html=messenger=>'<!doctype html><html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><link rel="stylesheet" href="/app.css">'+(messenger?'<link rel="stylesheet" href="/messenger/messenger.css">':'')+'</head><body'+(messenger?' class="messenger-body"':'')+'><main id="account"><button id="gear">Settings</button><button id="menu">Account menu</button><button id="compact-opener">Compact dialog</button><textarea id="draft">Undelivered draft</textarea>'+(messenger?'':'<div data-account-panel-slot="profile" hidden></div><div data-account-panel-slot="appearance" hidden></div><div data-account-panel-slot="security"></div><div data-account-panel-slot="updates"></div>')+'</main><div data-client-update-notice-slot></div><dialog id="compact"><form method="dialog"><label>Input <input></label><button>Close</button></form></dialog><script type="module" src="/fixture.js"></script></body></html>';
const browser=await chromium.launch({headless:true,...(!hosted?{executablePath:local}:{}),args:["--disable-background-networking"]});
try {
  for(const messenger of [false,true])for(const viewport of [{width:1280,height:850},{width:390,height:844}]){
    const context=await browser.newContext({viewport,serviceWorkers:"block"}),page=await context.newPage(),errors=[],blocked=[];
    try{
      page.on("pageerror",error=>errors.push(error.message));
      await context.routeWebSocket("**/*",socket=>{blocked.push("websocket");socket.close();});
      await context.route("**/*",route=>{const u=new URL(route.request().url());if(u.origin!==origin||route.request().method()!=="GET"||u.search){blocked.push("network");return route.abort();}const assets={"/":[html(messenger),"text/html; charset=utf-8"],"/app.css":[appCSS,"text/css"],"/messenger/messenger.css":[messengerCSS,"text/css"],"/fixture.js":[bundle,"text/javascript"]},asset=assets[u.pathname];return asset?route.fulfill({body:asset[0],contentType:asset[1]}):route.fulfill({status:404,body:""});});
      await page.goto(origin+"/");await page.waitForFunction(()=>window.fixture);
      const overlay=page.locator("#live-personal-settings");
      const assertFullScreen=async()=>{await overlay.waitFor();const bounds=await overlay.boundingBox();assert.ok(bounds&&Math.abs(bounds.x)<1&&Math.abs(bounds.y)<1&&Math.abs(bounds.width-viewport.width)<1&&Math.abs(bounds.height-viewport.height)<1,JSON.stringify({messenger,viewport,bounds}));assert.deepEqual(await overlay.evaluate(el=>{const s=getComputedStyle(el);return [s.position,s.maxWidth,s.maxHeight,s.paddingTop,s.borderTopWidth,s.overflow];}),["fixed","none","none","0px","0px","hidden"]);};
      for(const [opener,section] of [["#gear","profile"],["#menu","appearance"]]){
        await page.locator(opener).click();await assertFullScreen();assert.equal(await overlay.locator('[data-section="'+section+'"]').getAttribute("aria-current"),"page");
        const nav=overlay.locator(".personal-settings-nav"),content=overlay.locator(".personal-settings-content");
        if(viewport.width>740){assert.equal(await nav.isVisible(),true);assert.equal(await content.isVisible(),true);}
        else{assert.equal(await nav.isVisible(),false);assert.equal(await content.isVisible(),true);await overlay.locator(".personal-settings-back").click();assert.equal(await nav.isVisible(),true);assert.equal(await content.isVisible(),false);await nav.locator('[data-section="chat"]').click();await assertFullScreen();assert.equal(await content.isVisible(),true);await overlay.locator(".personal-settings-back").click();}
        await overlay.locator(".personal-settings-back").click();await overlay.waitFor({state:"hidden"});
        assert.equal(await page.evaluate(()=>window.fixture.restored()),true);assert.equal(await page.locator("#draft").inputValue(),"Undelivered draft");assert.equal(await page.locator(opener).evaluate(el=>document.activeElement===el),true);
      }
      if(messenger){await page.locator("#compact-opener").click();const compact=page.locator("#compact");await compact.waitFor();const b=await compact.boundingBox();assert.ok(b&&b.width<=Math.min(576,viewport.width-24)+1&&b.width<viewport.width);assert.equal(await compact.evaluate(el=>getComputedStyle(el).paddingTop),"16px");await compact.locator("button").click();await compact.waitFor({state:"hidden"});}
      assert.deepEqual(errors,[]);assert.deepEqual(blocked,[]);console.log("PASS actual shared settings",messenger?"messenger":"workspace/tasks",viewport.width,viewport.height);
    }finally{await context.close();}
  }
}finally{await browser.close();}
