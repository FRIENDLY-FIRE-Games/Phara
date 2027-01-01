// Real remote mode0 shell against one exact disposable old server. No user data.
"use strict";
const assert=require("node:assert/strict"),fs=require("node:fs/promises"),os=require("node:os"),path=require("node:path");
const {_electron}=require("../../deploy/load/node_modules/playwright-core");
const {contextFixture}=require("./context-menu-fixture.cjs");
const origin=process.env.PHARA_MODE0_ORIGIN,token=process.env.PHARA_MODE0_TOKEN,account=Number(process.env.PHARA_MODE0_ACCOUNT),scope=process.env.PHARA_MODE0_SCOPE;
assert.equal(process.env.GITHUB_ACTIONS,"true");assert.equal(process.env.RUNNER_ENVIRONMENT,"github-hosted");assert.equal(process.env.PHARA_BUNDLED_UI,"0");assert.equal(process.env.PHARA_MODE0_OLD_FIXTURE,"1");
assert.equal(origin,"https://localhost:19443");assert.match(token,/^[A-Za-z0-9_-]{43}$/);assert.ok(Number.isSafeInteger(account)&&account>0);assert.match(scope,/^[a-f0-9-]{36}$/);
const assetDigests={"/app.js":process.env.PHARA_MODE0_APP_SHA256,"/messenger/app.js":process.env.PHARA_MODE0_MESSENGER_SHA256};for(const digest of Object.values(assetDigests))assert.match(digest,/^[a-f0-9]{64}$/);
async function waitFor(fn,timeout=20000){const t=Date.now()+timeout;while(Date.now()<t){let value;try{value=await fn();}catch(e){if(!/destroyed|execution context|navigation|Cannot read properties of null/i.test(String(e.message)))throw e;}if(value)return value;await new Promise(r=>setTimeout(r,100));}throw Error("old remote shell timeout");}
async function run(){
 const tmp=await fs.mkdtemp(path.join(os.tmpdir(),"phara-old-mode0-"));let app;
 try{
  const profile=path.join(tmp,"profile");await fs.mkdir(profile);const harness=path.join(tmp,"main.cjs");
  await fs.writeFile(harness,"const {app}=require('electron');app.setPath('userData',"+JSON.stringify(profile)+");app.setPath('sessionData',"+JSON.stringify(profile)+");require("+JSON.stringify(path.join(__dirname,"main.cjs"))+");");
  // No certificate-error handler, ignore-certificate-errors, or webSecurity override.
  app=await _electron.launch({executablePath:require("electron"),args:[harness],chromiumSandbox:true,env:{...process.env,PHARA_BUNDLED_UI:"0",PHARA_CONTEXT_MENU_FIXTURE:"1"},timeout:30000});
  const shell=await app.firstWindow({timeout:20000});shell.setDefaultTimeout(15000);
  const state=()=>shell.evaluate(()=>window.pharaDesktop.getState());const menu=contextFixture(app,shell,waitFor);
  assert.equal(await menu.native(),true,"exact existing native context fixture is enabled on shared Linux implementation");
  console.log("MODE0_REMOTE_STAGE real sandboxed shell and native context fixture ready");
  const guestList=()=>app.evaluate(({webContents},o)=>webContents.getAllWebContents().filter(c=>c.getURL().startsWith(o+"/")).map(c=>({id:c.id,url:c.getURL()})),origin);
  const guest=(id,code)=>app.evaluate(({webContents},{id,code})=>webContents.fromId(id).executeJavaScript(code),{id,code});
  const guestVisible=id=>app.evaluate(({BrowserWindow},id)=>Boolean(BrowserWindow.getAllWindows().find(w=>w.webContents.getURL()==="phara-shell://app/shell.html")?.contentView.children.find(v=>v.webContents?.id===id)?.getVisible()),id);
  await shell.locator("#server-panel:not([hidden])").waitFor();assert.equal((await state()).servers.length,0);
  await shell.locator("#show-add").click();await shell.locator("#address").fill(origin);await shell.locator("#probe").click();
  await shell.locator("#confirm-form:not([hidden])").waitFor();assert.equal(await shell.locator("#confirmed-origin").textContent(),origin);
  await shell.locator("#confirm").click();
  const first=(await waitFor(async()=>{const s=await state(),g=await guestList();return !s.busy&&!s.prepareFocus&&s.servers.length===1&&s.servers[0].origin===origin&&s.servers[0].ready&&g.length===1&&await guestVisible(g[0].id)?g[0]:null;}));
  await waitFor(()=>guest(first.id,"document.readyState==='complete'&&Boolean(window.pharaShell&&window.pharaNative)"));
  assert.equal(await guest(first.id,"typeof window.pharaDesktop"),"undefined");assert.equal(await guestVisible(first.id),true,"added authorized guest actually visible");
  console.log("MODE0_REMOTE_STAGE added real remote guest and private bridge");
  assert.equal(await guest(first.id,"fetch('/api/auth/session').then(r=>r.status)"),401);
  // Only the synthetic database-owned session, inserted through actual current
  // profile cookie jar. Old production code serves and authorizes everything.
  await app.evaluate(async({webContents},{id,origin,token})=>{const c=webContents.fromId(id);await c.session.cookies.set({url:origin,name:"__Host-phara_session",value:token,path:"/",secure:true,httpOnly:true,sameSite:"strict"});c.reload();},{id:first.id,origin,token});
  await waitFor(()=>guest(first.id,"Boolean(document.querySelector('#account:not([hidden])'))"));
  async function check(id,route,api){
   const report=await guest(id,"(async()=>{const a=await fetch("+JSON.stringify(api)+"),raw=await fetch("+JSON.stringify(route)+"),bytes=await raw.arrayBuffer();return {status:a.status,identity:await a.json(),asset:raw.status,digest:Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',bytes))).map(x=>x.toString(16).padStart(2,'0')).join(''),scripts:[...document.scripts].map(x=>new URL(x.src||location.href).pathname),visible:document.visibilityState,bridge:Boolean(window.pharaShell&&window.pharaNative),private:typeof window.pharaDesktop,httpOnly:!document.cookie.includes('phara_session')};})()");
   assert.equal(report.status,200);assert.equal(report.identity.accountId,account);assert.equal(report.identity.serverScope,scope);assert.equal(report.asset,200);assert.equal(report.digest,assetDigests[route]);assert.ok(report.scripts.includes(route));assert.ok(report.bridge&&report.httpOnly);assert.equal(report.private,"undefined");
  }
  await check(first.id,"/app.js","/api/auth/session");
  console.log("MODE0_REMOTE_STAGE exact old Workspace session and asset bytes proved");
  const marker=await guest(first.id,"window.__remoteMode0Marker=crypto.randomUUID()");
  for(const [button,panel] of [["#app-menu","#app-panel"],["#server-menu","#server-panel"]]){
   await shell.locator(button).click();await waitFor(()=>menu.visible(panel));
   assert.equal(await guestVisible(first.id),true,"native context leaves actual guest visible "+button);assert.equal(await guest(first.id,"window.__remoteMode0Marker"),marker,"native context does not reload actual guest "+button);
   await menu.escape();assert.equal(await guestVisible(first.id),true,"dismissed native context leaves guest visible "+button);
   assert.equal(await guest(first.id,"window.__remoteMode0Marker"),marker);
  }
  console.log("PASS actual old72 Workspace remote asset bytes, real native topbar contexts retain guest, actual secure session and private bridge boundary");
  await shell.locator("#add-tab").click();
  const second=await waitFor(async()=>{const g=await guestList();return g.length===2?g.find(x=>x.id!==first.id):null;});
  await waitFor(()=>guest(second.id,"Boolean(document.querySelector('#account:not([hidden])'))"));
  await guest(second.id,"location.assign('/messenger/');true");
  await waitFor(()=>guest(second.id,"Boolean(document.querySelector('#messenger-shell:not([hidden])'))"));
  await check(second.id,"/messenger/app.js","/api/messenger/session");
  const rows=(await state()).servers[0].tabs;assert.equal(rows.length,2);
  const firstTab=rows[0].id,secondTab=rows[1].id;
  for(const [tab,id] of [[firstTab,first.id],[secondTab,second.id]]){
   await shell.locator('#tab-strip [data-tab-id="'+tab+'"] .tab-select').click();
   await waitFor(async()=> (await state()).servers[0].activeTabId===tab&&await guestVisible(id));
  }
  assert.equal(await guest(first.id,"window.__remoteMode0Marker"),marker);
  assert.equal(await guest(second.id,"fetch('/internal/platform/ticket').then(r=>r.status)"),404);
  console.log("PASS actual old11 Messenger gateway session and remote asset bytes, same profile new tab and live tab switch");
  // Real cookie becomes invalid through the actual old logout handler. Both
  // remote guests must reject it; no synthetic server or auth response.
  assert.equal(await guest(second.id,"fetch('/api/auth/logout',{method:'POST',headers:{'Content-Type':'application/json'},body:'{}'}).then(r=>r.status)"),200);
  assert.equal(await guest(first.id,"fetch('/api/auth/session').then(r=>r.status)"),401);
  assert.equal(await guest(second.id,"fetch('/api/messenger/session').then(r=>r.status)"),401);
  console.log("PASS actual old72/11 logout revokes both remote guest sessions");
 }finally{if(app)await app.close();await fs.rm(tmp,{recursive:true,force:true});}
}
run().catch(e=>{console.error(e.stack||e.message);process.exitCode=1;});
