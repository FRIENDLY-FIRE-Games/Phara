// Run after npm ci in clients/desktop and deploy/load. Only synthetic local TLS peers and a temporary Electron profile.
const assert=require("node:assert/strict"),fs=require("node:fs/promises"),path=require("node:path"),os=require("node:os"),https=require("node:https");
const {execFileSync}=require("node:child_process"),{X509Certificate}=require("node:crypto");
const { _electron }=require(process.env.PHARA_SMOKE_PLAYWRIGHT_PATH||"../../deploy/load/node_modules/playwright-core");
const electronPath=require("electron");
const mainPath=path.join(__dirname,"main.cjs");
const tokenA="A".repeat(43),tokenB="B".repeat(43),caps=["native-tabs-v1","native-prepare-leave-v1","native-session-v1"];
async function waitFor(fn,timeout=10000){const deadline=Date.now()+timeout;while(Date.now()<deadline){const result=await fn();if(result)return result;await new Promise(r=>setTimeout(r,80));}throw new Error("smoke timeout");}
async function run(){
 const temp=await fs.mkdtemp(path.join(os.tmpdir(),"phara-electron-smoke-"));let app;const servers=[];const traffic=[];
 const hardDeadline=setTimeout(()=>{console.error("Electron smoke exceeded 95s hard timeout");try{app?.process().kill();}catch{};process.exit(1);},95000);
 try{
  const openssl=process.env.PHARA_SMOKE_OPENSSL||(process.platform==="win32"?"C:/Program Files/Git/usr/bin/openssl.exe":"openssl");
  const cert=path.join(temp,"cert.pem"),key=path.join(temp,"key.pem");
  execFileSync(openssl,["req","-x509","-newkey","rsa:2048","-nodes","-days","1","-keyout",key,"-out",cert,"-subj","/CN=localhost","-addext","subjectAltName=DNS:localhost,IP:127.0.0.1"],{stdio:"ignore",windowsHide:true});
  const certBytes=await fs.readFile(cert),fingerprint=new X509Certificate(certBytes).fingerprint256.replaceAll(":","").toLowerCase();
  async function fixture(name,token){
   const service=https.createServer({key:await fs.readFile(key),cert:certBytes},(req,res)=>{
    const url=new URL(req.url,"https://127.0.0.1");traffic.push({name,path:url.pathname,cookie:req.headers.cookie||""});
    if(url.pathname==="/api/client-info"){res.setHeader("Content-Type","application/json");res.end(JSON.stringify({product:"phara",protocolVersion:1,serverName:name,capabilities:caps}));return;}
    if(url.pathname==="/logout"){res.setHeader("Set-Cookie","__Host-phara_session=; Path=/; Secure; HttpOnly; SameSite=Strict; Max-Age=0");res.end("ok");return;}
    res.setHeader("Set-Cookie",`__Host-phara_session=${token}; Path=/; Secure; HttpOnly; SameSite=Strict; Max-Age=600`);
    res.setHeader("Content-Type","text/html; charset=utf-8");res.end(`<!doctype html><meta charset=utf-8><title>${name}</title><h1>${name}</h1><script>
      window.__dirty=false;window.__prepared=0;window.__invalidated=0;window.__checked=0;window.__bridge=Boolean(window.pharaShell&&window.pharaNative);
      if(window.__bridge){window.pharaShell.onPrepareLeave(()=>{window.__prepared++;return !window.__dirty;});window.pharaShell.onSessionInvalidated(()=>window.__invalidated++);window.pharaShell.onCheckUpdates(()=>window.__checked++);
      window.pharaShell.reportContext({signedIn:true,spaceId:9,title:${JSON.stringify(name+" Space")},emoji:"📁"});}
      if(!localStorage.getItem('canary'))localStorage.setItem('canary',${JSON.stringify(name)});
    </script>`);
   });servers.push(service);await new Promise(resolve=>service.listen(0,"127.0.0.1",resolve));return `https://127.0.0.1:${service.address().port}`;
  }
  const a=await fixture("Alpha",tokenA),b=await fixture("Beta",tokenB),profile=path.join(temp,"profile");await fs.mkdir(profile);
  const harness=path.join(temp,"fixture-main.cjs");
  await fs.writeFile(harness,`const {app,dialog}=require('electron');app.setPath('userData',${JSON.stringify(profile)});app.setPath('sessionData',${JSON.stringify(profile)});app.on('browser-window-created',(_e,w)=>w.hide());app.on('certificate-error',(event,_contents,url,_error,certificate,callback)=>{let expected=false;try{expected=${JSON.stringify([a,b])}.includes(new URL(url).origin)&&new (require('node:crypto').X509Certificate)(certificate.data).fingerprint256.replaceAll(':','').toLowerCase()===${JSON.stringify(fingerprint)};}catch(error){console.error('test certificate parse',error.message);}if(expected){event.preventDefault();callback(true);}else callback(false);});const oldDialog=dialog.showMessageBox;dialog.showMessageBox=(win,opts)=>opts?.title==='Удалить сервер?'?Promise.resolve({response:0}):oldDialog(win,opts);require(${JSON.stringify(mainPath)});`);
  const launch=()=>_electron.launch({executablePath:electronPath,args:[harness],env:{...process.env,NODE_EXTRA_CA_CERTS:cert},timeout:20000});
  console.log("Launching isolated Electron shell",a,b);app=await launch();console.log("Electron launched");let shell=await app.firstWindow({timeout:15000});shell.setDefaultTimeout(8000);console.log("Shell ready",shell.url());
  shell.on("pageerror",error=>console.error("SHELL ERROR",error.message));
  await shell.locator("#server-panel:not([hidden])").waitFor();assert.equal(await shell.locator("#server-list .server-row").count(),0,"clean chooser must not connect automatically");
  const readState=()=>shell.evaluate(()=>window.pharaDesktop.getState());
  // Shell IPC updates are asynchronous. A selected DOM row can still be stale
  // while activate() persists the new tab or an earlier command is busy.
  const waitActive=(serverId,tabId)=>waitFor(async()=>{
    const state=await readState(),current=state.servers.find(s=>s.id===serverId);
    return !state.busy&&current?.ready&&state.activeServerId===serverId&&current.activeTabId===tabId?state:null;
  });
  async function add(origin){
    if(!await shell.locator("#server-panel").isVisible())await shell.locator("#server-menu").click();
    await shell.locator("#show-add").click();await shell.locator("#address").fill(origin);await shell.locator("#probe").click();
    await shell.locator("#confirm-form:not([hidden])").waitFor();assert.equal(await shell.locator("#confirmed-origin").textContent(),origin);
    await shell.locator("#confirm").click();await waitFor(async()=>{const state=await readState();return !state.busy&&state.servers.find(s=>s.origin===origin&&s.id===state.activeServerId&&s.ready&&s.tabs[0].title.endsWith(" Space"));});
  }
  const guests=()=>app.evaluate(({webContents})=>webContents.getAllWebContents().filter(c=>c.getURL().startsWith("https://127.0.0.1:")).map(c=>({id:c.id,url:c.getURL()})));
  async function guestEval(id,script){return app.evaluate(async({webContents},{id,script})=>webContents.fromId(id).executeJavaScript(script),{id,script});}
  async function guestFor(origin,count){return waitFor(async()=>{const list=(await guests()).filter(c=>c.url.startsWith(origin));return list.length===count?list:null;});}
  console.log("Adding Alpha");await add(a);console.log("Alpha opened");const first=(await guestFor(a,1))[0];assert.equal(await guestEval(first.id,"window.__bridge"),true);assert.equal(await guestEval(first.id,"localStorage.getItem('canary')"),"Alpha");assert.equal(await guestEval(first.id,"typeof window.pharaDesktop"),"undefined");
  await shell.locator("#add-tab").click();const alpha=await guestFor(a,2);const second=alpha.find(g=>g.id!==first.id);await waitFor(()=>guestEval(second.id,"window.__bridge"));assert.equal(await guestEval(second.id,"localStorage.getItem('canary')"),"Alpha");
  console.log("Adding Beta");await add(b);console.log("Beta opened");const beta=(await guestFor(b,1))[0];assert.equal(await guestEval(beta.id,"localStorage.getItem('canary')"),"Beta");
  assert.equal(await shell.locator("#tab-strip .tab").count(),1,"foreign tabs are not mixed into current server");
  assert.ok(traffic.filter(r=>r.path==="/api/client-info").every(r=>!r.cookie),"probes never send cookies");
  assert.ok(traffic.filter(r=>r.name==="Alpha").every(r=>!r.cookie.includes(tokenB)));assert.ok(traffic.filter(r=>r.name==="Beta").every(r=>!r.cookie.includes(tokenA)));
  const blocked=await guestEval(beta.id,`fetch(${JSON.stringify(a+"/?cross=1")}).then(()=>false,()=>true)`);assert.equal(blocked,true);
  const alphaState=(await readState()).servers.find(s=>s.origin===a),[firstTab,secondTab]=alphaState.tabs;
  await shell.locator("#server-menu").click();await shell.locator(".server-select").filter({hasText:"Alpha"}).click();
  await waitActive(alphaState.id,secondTab.id);assert.equal(await shell.locator("#tab-strip .tab").count(),2);
  // Active second tab tries to log out; the other tab's dirty editor denies the operation.
  const prepared=await guestEval(first.id,"window.__prepared");await guestEval(first.id,"window.__dirty=true");
  assert.equal(await guestEval(second.id,"window.pharaShell.prepareSessionEnd()"),false);
  const denied=await waitActive(alphaState.id,firstTab.id);assert.equal(denied.error,"leave-denied");
  assert.equal(await guestEval(first.id,"window.__prepared"),prepared+1,"denial must come from the dirty peer, not a stale/hidden caller");
  await guestEval(first.id,"window.__dirty=false");
  // Denial intentionally reveals the dirty first tab. Select second again, then broadcast successful logout.
  await shell.locator("#tab-strip .tab-select").nth(1).click();await waitActive(alphaState.id,secondTab.id);
  assert.equal(await guestEval(second.id,"window.pharaShell.prepareSessionEnd()"),true);
  assert.equal(await guestEval(first.id,"window.__prepared"),prepared+2,"clean peer must actually be checked");
  await guestEval(second.id,"window.pharaShell.sessionEnded()");await waitFor(()=>guestEval(first.id,"window.__invalidated===1"));assert.equal(await guestEval(beta.id,"window.__invalidated"),0);
  await shell.locator("#app-menu").click();await shell.locator("#check-updates").click();await waitFor(()=>guestEval(second.id,"window.__checked===1"));
  // Refused close must retain two tabs. Afterwards close clean tab.
  await guestEval(first.id,"window.__dirty=true");await shell.locator("#tab-strip .tab-close").first().click();const refused=await waitActive(alphaState.id,firstTab.id);
  assert.equal(refused.error,"leave-denied");assert.equal(await shell.locator("#tab-strip .tab").count(),2);await guestEval(first.id,"window.__dirty=false");
  await shell.locator("#tab-strip .tab-close").first().click();await waitActive(alphaState.id,secondTab.id);assert.equal(await shell.locator("#tab-strip .tab").count(),1);
  // The actual Electron profile must keep different host:port cookie jars.
  const jar=await app.evaluate(async({webContents},ids)=>{const out=[];for(const id of ids){const c=webContents.fromId(id);out.push((await c.session.cookies.get({name:"__Host-phara_session"})).map(x=>x.value));}return out;},[second.id,beta.id]);assert.deepEqual(jar,[[tokenA],[tokenB]]);
  const betaState=(await readState()).servers.find(s=>s.origin===b);await shell.locator("#server-menu").click();await shell.locator(".server-select").filter({hasText:"Beta"}).click();await waitActive(betaState.id,betaState.activeTabId);
  // Restart using only safe workspace routes and retained independent profiles.
  console.log("Restarting isolated Electron");await app.close();app=await launch();shell=await app.firstWindow({timeout:15000});shell.setDefaultTimeout(8000);await waitFor(async()=>await shell.locator("#server-name").textContent()==="Beta");const restoredBeta=(await guestFor(b,1))[0];await waitFor(()=>guestEval(restoredBeta.id,"window.__bridge"));const restored=await readState();assert.equal(restored.servers.length,2);assert.equal(restored.servers.find(s=>s.origin===a).tabs.length,1);
  await shell.locator("#server-menu").click();await shell.locator('button[aria-label="Удалить Alpha"]').click();await waitFor(async()=>!(await readState()).servers.some(s=>s.origin===a));assert.equal((await readState()).servers.length,1);
  assert.ok((await guests()).every(g=>!g.url.startsWith(a)));
  console.log("PASS real Electron chooser, exact-origin TLS probes, same-host/different-port profiles, tab restore/close guards, scoped session invalidation, update action, local removal");
 }catch(error){console.error("Failed Electron smoke",error);if(app)try{app.process().kill();}catch{};throw error;}
 finally{if(app)await Promise.race([app.close().catch(()=>{}),new Promise(resolve=>setTimeout(()=>{try{app.process().kill();}catch{};resolve();},4000))]);for(const server of servers){server.closeAllConnections();await new Promise(resolve=>server.close(resolve));}await fs.rm(temp,{recursive:true,force:true}).catch(()=>{});clearTimeout(hardDeadline);}
}
run().then(()=>process.exit(0),error=>{console.error(error);process.exit(1);});
