// Run after npm ci in clients/desktop and deploy/load. Only synthetic local TLS peers and a temporary Electron profile.
const assert=require("node:assert/strict"),fs=require("node:fs/promises"),path=require("node:path"),os=require("node:os"),https=require("node:https");
const {execFileSync}=require("node:child_process"),{X509Certificate}=require("node:crypto");
const { _electron }=require(process.env.PHARA_SMOKE_PLAYWRIGHT_PATH||"../../deploy/load/node_modules/playwright-core");
const electronPath=require("electron");
const {createFixtureMouse}=require("./windows-smoke-mouse.cjs");
const mainPath=path.join(__dirname,"main.cjs");
const tokenA="A".repeat(43),tokenB="B".repeat(43),caps=["native-tabs-v1","native-prepare-leave-v1","native-session-v1"];
async function waitFor(fn,timeout=10000){const deadline=Date.now()+timeout;while(Date.now()<deadline){const result=await fn();if(result)return result;await new Promise(r=>setTimeout(r,80));}throw new Error("smoke timeout");}
async function run(){
 const temp=await fs.mkdtemp(path.join(os.tmpdir(),"phara-electron-smoke-"));let app,fixtureMouse;const servers=[];const traffic=[];const counts={Alpha:{workspace:3,messenger:123},Beta:{workspace:5,messenger:9}};
 const hardDeadline=setTimeout(async()=>{console.error("Electron smoke exceeded 115s hard timeout");try{await fixtureMouse?.close();}catch{};try{app?.process().kill();}catch{};process.exit(1);},115000);
 try{
  const openssl=process.env.PHARA_SMOKE_OPENSSL||(process.platform==="win32"?"C:/Program Files/Git/usr/bin/openssl.exe":"openssl");
  const cert=path.join(temp,"cert.pem"),key=path.join(temp,"key.pem");
  execFileSync(openssl,["req","-x509","-newkey","rsa:2048","-nodes","-days","1","-keyout",key,"-out",cert,"-subj","/CN=localhost","-addext","subjectAltName=DNS:localhost,IP:127.0.0.1"],{stdio:"ignore",windowsHide:true});
  const certBytes=await fs.readFile(cert),fingerprint=new X509Certificate(certBytes).fingerprint256.replaceAll(":","").toLowerCase();
  async function fixture(name,token){
   const service=https.createServer({key:await fs.readFile(key),cert:certBytes},(req,res)=>{
    const url=new URL(req.url,"https://127.0.0.1");traffic.push({name,path:url.pathname,cookie:req.headers.cookie||""});
    if(url.pathname==="/api/client-info"){res.setHeader("Content-Type","application/json");res.end(JSON.stringify({product:"phara",protocolVersion:1,serverName:name,capabilities:caps}));return;}
    if(url.pathname==="/api/content-notifications"||url.pathname==="/api/messenger/v1/unread/summary"){
      const accountId=name==="Alpha"?7:8;
      if(req.headers.cookie!==`__Host-phara_session=${token}`||req.headers["x-phara-account"]!==String(accountId)){res.statusCode=401;res.end("{}");return;}
      res.setHeader("Content-Type","application/json");res.end(JSON.stringify(url.pathname.endsWith("/summary")?{accountId,serviceId:"messenger",serverScope:"00000000-0000-4000-8000-000000000010",unread:counts[name].messenger}:{unread:counts[name].workspace}));return;
    }
    if(url.pathname==="/logout"){res.setHeader("Set-Cookie","__Host-phara_session=; Path=/; Secure; HttpOnly; SameSite=Strict; Max-Age=0");res.end("ok");return;}
    res.setHeader("Set-Cookie",`__Host-phara_session=${token}; Path=/; Secure; HttpOnly; SameSite=Strict; Max-Age=600`);
    res.setHeader("Content-Type","text/html; charset=utf-8");res.end(`<!doctype html><meta charset=utf-8><title>${name}</title><h1>${name}</h1><script>
      window.__dirty=false;window.__prepared=0;window.__invalidated=0;window.__checked=0;window.__bridge=Boolean(window.pharaShell&&window.pharaNative);
      if(window.__bridge){window.pharaShell.onPrepareLeave(()=>{window.__prepared++;return !window.__dirty;});window.pharaShell.onSessionInvalidated(()=>window.__invalidated++);window.pharaShell.onCheckUpdates(()=>window.__checked++);
      window.pharaShell.reportContext({signedIn:true,accountId:${name==="Alpha"?7:8},service:${JSON.stringify(url.pathname==="/messenger/"?"messenger":"workspace")},spaceId:9,title:${JSON.stringify(name+" Space")},emoji:"📁"});}
      if(!localStorage.getItem('canary'))localStorage.setItem('canary',${JSON.stringify(name)});
    </script>`);
   });servers.push(service);await new Promise(resolve=>service.listen(0,"127.0.0.1",resolve));return `https://127.0.0.1:${service.address().port}`;
  }
  const a=await fixture("Alpha",tokenA),b=await fixture("Beta",tokenB),profile=path.join(temp,"profile");await fs.mkdir(profile);
  const harness=path.join(temp,"fixture-main.cjs");
  await fs.writeFile(harness,`const {app,dialog}=require('electron');app.setPath('userData',${JSON.stringify(profile)});app.setPath('sessionData',${JSON.stringify(profile)});app.on('browser-window-created',(_e,w)=>{if(process.env.CI!=='true'&&process.env.PHARA_SMOKE_VISIBLE!=='1')w.hide();});app.on('certificate-error',(event,_contents,url,_error,certificate,callback)=>{let expected=false;try{expected=${JSON.stringify([a,b])}.includes(new URL(url).origin)&&new (require('node:crypto').X509Certificate)(certificate.data).fingerprint256.replaceAll(':','').toLowerCase()===${JSON.stringify(fingerprint)};}catch(error){console.error('test certificate parse',error.message);}if(expected){event.preventDefault();callback(true);}else callback(false);});const oldDialog=dialog.showMessageBox;dialog.showMessageBox=(win,opts)=>opts?.title==='Удалить сервер?'?Promise.resolve({response:0}):oldDialog(win,opts);globalThis.__externalOpened=[];globalThis.__externalApproved=false;const oldExternalDialog=dialog.showMessageBox;dialog.showMessageBox=(win,opts)=>opts?.title==="Открыть внешнюю ссылку?"?Promise.resolve({response:globalThis.__externalApproved?0:1}):oldExternalDialog(win,opts);require("electron").shell.openExternal=async url=>{globalThis.__externalOpened.push(url);};require(${JSON.stringify(mainPath)});`);
  const launch=()=>_electron.launch({executablePath:electronPath,args:[harness],env:{...process.env,NODE_EXTRA_CA_CERTS:cert},timeout:20000});
  console.log("Launching isolated Electron shell",a,b);app=await launch();console.log("Electron launched");let shell=await app.firstWindow({timeout:15000});shell.setDefaultTimeout(8000);console.log("Shell ready",shell.url());
  shell.on("pageerror",error=>console.error("SHELL ERROR",error.message));
  await shell.locator("#server-panel:not([hidden])").waitFor();assert.equal(await shell.locator("#server-list .server-row").count(),0,"clean chooser must not connect automatically");
  const readState=()=>shell.evaluate(()=>window.pharaDesktop.getState());
  // Shell IPC updates are asynchronous. A selected DOM row can still be stale
  // while activate() persists the new tab or an earlier command is busy.
  const waitActive=(serverId,tabId)=>waitFor(async()=>{
    const state=await readState(),current=state.servers.find(s=>s.id===serverId);
    return !state.busy&&!state.dragging&&await shell.evaluate(()=>document.body.dataset.shellBusy!=="true")&&current?.ready&&state.activeServerId===serverId&&current.activeTabId===tabId?state:null;
  });
  let menu=require("./context-menu-fixture.cjs").contextFixture(app,shell,waitFor);
  async function add(origin){
    if(!await shell.locator("#server-panel").isVisible()){await shell.locator("#server-menu").click();if(await menu.native()){await menu.click("#show-add");await shell.locator("#server-panel:not([hidden])").waitFor();}}
    await shell.locator("#show-add").click();await shell.locator("#address").fill(origin);await shell.locator("#probe").click();
    await shell.locator("#confirm-form:not([hidden])").waitFor();assert.equal(await shell.locator("#confirmed-origin").textContent(),origin);
    await shell.locator("#confirm").click();await waitFor(async()=>{const state=await readState();return !state.busy&&await shell.evaluate(()=>document.body.dataset.shellBusy!=="true")&&state.servers.find(s=>s.origin===origin&&s.id===state.activeServerId&&s.ready&&s.tabs[0].title.endsWith(" Space"));});
  }
  const guests=()=>app.evaluate(({webContents})=>webContents.getAllWebContents().filter(c=>c.getURL().startsWith("https://127.0.0.1:")).map(c=>({id:c.id,url:c.getURL()})));
  async function guestEval(id,script){return app.evaluate(async({webContents},{id,script})=>webContents.fromId(id).executeJavaScript(script),{id,script});}
  async function guestFor(origin,count){return waitFor(async()=>{const list=(await guests()).filter(c=>c.url.startsWith(origin));return list.length===count?list:null;});}
  console.log("Adding Alpha");await add(a);console.log("Alpha opened");const first=(await guestFor(a,1))[0];assert.equal(await guestEval(first.id,"window.__bridge"),true);assert.equal(await guestEval(first.id,"localStorage.getItem('canary')"),"Alpha");assert.equal(await guestEval(first.id,"typeof window.pharaDesktop"),"undefined");assert.equal(await shell.locator("#server-panel").isVisible(),false,"startup chooser closes on explicit successful add ACK");assert.equal(await app.evaluate(({BrowserWindow},id)=>BrowserWindow.getAllWindows().find(w=>w.webContents.getURL()==="phara-shell://app/shell.html").contentView.children.find(v=>v.webContents?.id===id).getVisible(),first.id),true,"first actual guest visible after add ACK");
  await waitFor(async()=> (await readState()).servers.find(s=>s.origin===a).tabs[0].unread===3);
  assert.equal(await shell.locator(".native-tab-unread:visible").textContent(),"3");
  const png=await guestEval(first.id,"(()=>{const canvas=document.createElement('canvas');canvas.width=canvas.height=32;const ctx=canvas.getContext('2d');ctx.fillStyle='#ff914d';ctx.fillRect(0,0,32,32);return canvas.toDataURL('image/png').split(',')[1]})()");
  await guestEval(first.id,"window.pharaShell.reportContext({signedIn:true,accountId:7,spaceId:9,title:'Alpha Space',emoji:'🖼️',emojiPNG:"+JSON.stringify(png)+"})");
  await waitFor(()=>shell.locator(".native-tab-emoji").evaluateAll(images=>images.some(img=>img.complete&&img.naturalWidth===32)));
  assert.equal((await readState()).servers.find(s=>s.origin===a).tabs[0].emojiPNG,png);
  await guestEval(first.id,"window.pharaShell.reportContext({signedIn:true,accountId:7,spaceId:9,title:'Alpha Space',emoji:'📁'})");
  await waitFor(()=>shell.locator(".native-tab-emoji").count().then(n=>n===0));
  console.log("PASS real Electron native custom emoji thumbnail and Unicode fallback");
  await shell.locator("#add-tab").click();const alpha=await guestFor(a,2);const second=alpha.find(g=>g.id!==first.id);await waitFor(()=>guestEval(second.id,"window.__bridge"));assert.equal(await guestEval(second.id,"localStorage.getItem('canary')"),"Alpha");
  assert.equal(await guestEval(second.id,"new URL(location.href).searchParams.get('service')"),"launcher","native + opens the launcher route, legacy guest may still open its directory");
  await guestEval(second.id,"window.pharaShell.reportContext({signedIn:true,service:'launcher',spaceId:9,title:'Private',emoji:'📁'})");
  await waitFor(async()=>{const state=await readState();const tab=state.servers.find(s=>s.origin===a).tabs[1];return tab.title==="Приложения"&&tab.spaceId===null&&!tab.emojiPNG;});
  await guestEval(second.id,"window.pharaShell.reportContext({signedIn:true,accountId:7,service:'workspace',spaceId:9,title:'Alpha Space',emoji:'📁'})");
  await waitFor(async()=> (await readState()).servers.find(s=>s.origin===a).tabs.every(t=>t.unread===3));
  await guestEval(second.id,"location.assign('/messenger/')");
  await waitFor(async()=>{const tabs=(await readState()).servers.find(s=>s.origin===a).tabs;return tabs[0].unread===3&&tabs[1].unread===123;});
  assert.ok((await shell.locator(".native-tab-unread:visible").allTextContents()).includes("99+"));
  // Two already-authorized tabs, distinct service counts. Keep actual row/slot
  // identity through selection and busy notifications; no transient zero badge.
  const badgeTabs=(await readState()).servers.find(s=>s.origin===a),badgeIDs=badgeTabs.tabs.map(tab=>tab.id);
  await shell.waitForFunction(()=>[...document.querySelectorAll("#tab-strip .native-tab-unread")].map(el=>el.hidden?"":el.textContent).join(",")==="3,99+");
  await shell.evaluate(()=>{const rows=[...document.querySelectorAll("#tab-strip .tab")],expected=["3","99+"],widths=rows.map(row=>row.querySelector(".native-tab-unread-slot").getBoundingClientRect().width);let invalid=false;const check=()=>{invalid||=rows.some((row,i)=>!row.isConnected||row.querySelector(".native-tab-unread").hidden||row.querySelector(".native-tab-unread").textContent!==expected[i]||row.querySelector(".native-tab-unread-slot").getBoundingClientRect().width!==widths[i]);};const observer=new MutationObserver(check);observer.observe(document.querySelector("#tab-strip"),{subtree:true,childList:true,attributes:true,characterData:true});window.__badgeStability=()=>{check();observer.disconnect();return invalid;};});
  for(const id of badgeIDs){await shell.locator(`#tab-strip [data-tab-id="${id}"] .tab-select`).click();await waitActive(badgeTabs.id,id);await shell.waitForFunction(id=>document.querySelector(`#tab-strip [data-tab-id="${id}"] .tab-select`)?.getAttribute("aria-selected")==="true",id);}
  assert.equal(await shell.evaluate(()=>window.__badgeStability()),false,"same-account switching did not detach or blink badge rows");

  counts.Alpha.messenger=122;await guestEval(second.id,"window.pharaShell.refreshUnread()");
  await waitFor(async()=>{const tabs=(await readState()).servers.find(s=>s.origin===a).tabs;return tabs[0].unread===3&&tabs[1].unread===122;});
  await guestEval(second.id,"location.assign('/')");
  await waitFor(async()=> (await readState()).servers.find(s=>s.origin===a).tabs.every(t=>t.unread===3));
  const badgeGeometry=()=>shell.locator("#tab-strip>.tab").evaluateAll(rows=>rows.map(row=>({width:row.getBoundingClientRect().width,close:row.querySelector(".tab-close").getBoundingClientRect().x,title:row.querySelector(".top-tab-title").getBoundingClientRect().width,slot:row.querySelector(".native-tab-unread-slot").getBoundingClientRect().width})));const slotsBefore=await badgeGeometry();assert.ok(slotsBefore.every(r=>r.slot===29));
  counts.Alpha.workspace=0;await guestEval(second.id,"window.pharaShell.refreshUnread()");
  await waitFor(async()=> (await readState()).servers.find(s=>s.origin===a).tabs.every(t=>t.unread===0));
  await shell.waitForFunction(()=>[...document.querySelectorAll("#tab-strip .native-tab-unread")].every(node=>node.hidden));
  assert.equal(await shell.locator(".native-tab-unread:visible").count(),0);const slotsAfter=await badgeGeometry();assert.deepEqual(slotsAfter,slotsBefore.map(r=>({...r,title:r.title+29,slot:0})));
  console.log("PASS native scoped workspace/messenger badges, read wake, fixed service routes and shared workspace total");
  console.log("Adding Beta");await add(b);console.log("Beta opened");const beta=(await guestFor(b,1))[0];assert.equal(await guestEval(beta.id,"localStorage.getItem('canary')"),"Beta");
  assert.equal(await shell.locator("#tab-strip .tab").count(),1,"foreign tabs are not mixed into current server");
  await waitFor(async()=> (await readState()).servers.find(s=>s.origin===b).tabs[0].unread===5);
  assert.ok((await readState()).servers.find(s=>s.origin===a).tabs.every(t=>t.unread===0));
  assert.ok(traffic.filter(r=>r.path==="/api/client-info").every(r=>!r.cookie),"probes never send cookies");
  assert.ok(traffic.filter(r=>r.name==="Alpha").every(r=>!r.cookie.includes(tokenB)));assert.ok(traffic.filter(r=>r.name==="Beta").every(r=>!r.cookie.includes(tokenA)));
  const blocked=await guestEval(beta.id,`fetch(${JSON.stringify(a+"/?cross=1")}).then(()=>false,()=>true)`);assert.equal(blocked,true);
  const alphaState=(await readState()).servers.find(s=>s.origin===a),[firstTab,secondTab]=alphaState.tabs;
  await shell.locator("#server-menu").click();await waitFor(()=>menu.visible(".server-select small",a));await menu.click(".server-select","Alpha");
  await waitActive(alphaState.id,secondTab.id);assert.equal(await shell.locator("#tab-strip .tab").count(),2);
  // Drive the real exact-frame IPC with a synthetic user activation, but intercept
  // the OS browser handoff/confirmation in the isolated test harness only.
  const external=(id,url,gesture=true)=>app.evaluate(({webContents},{id,url,gesture})=>
    webContents.fromId(id).executeJavaScript("window.pharaShell.openExternal("+JSON.stringify(url)+")",gesture),{id,url,gesture});
  assert.equal(await external(second.id,"file:///C:/test"),false);
  assert.equal(await external(second.id,"javascript:alert(1)"),false);
  assert.equal(await external(beta.id,"https://example.test/"),false,"hidden other-server guest cannot launch a browser");
  assert.equal(await external(second.id,"https://example.test/declined"),false,"native cancellation denies handoff");
  await app.evaluate(()=>{globalThis.__externalApproved=true;});
  assert.equal(await external(second.id,"https://example.test/wiki?q=1#anchor"),true);
  assert.deepEqual(await app.evaluate(()=>globalThis.__externalOpened),["https://example.test/wiki?q=1#anchor"]);
  await app.evaluate(()=>{globalThis.__externalApproved=false;});
  console.log("PASS native external URL confirmation, active exact-origin guest, schemes and OS browser handoff");
  async function titlebarCheck(){
    const result=await shell.evaluate(()=>{
      const toolbar=document.querySelector("#toolbar"),plus=document.querySelector("#add-tab"),last=toolbar.querySelector("#tab-strip > .tab:last-of-type"),overlay=navigator.windowControlsOverlay;
      const bar=toolbar.getBoundingClientRect(),native=overlay?.getTitlebarAreaRect(),add=plus.getBoundingClientRect(),tab=last?.getBoundingClientRect();
      return {duplicateTitle:!!document.querySelector("#app-title"),standaloneLayout:!!toolbar.querySelector("#layout-menu"),serverName:toolbar.querySelector("#server-name").textContent,serverOrigin:!!toolbar.querySelector("#server-origin"),title:document.title,plusLast:plus===document.querySelector("#top-tabs").lastElementChild&&plus.parentElement!==document.querySelector("#tab-strip"),
        overlayVisible:overlay?.visible,overlayWidth:native?.width||0,overlayRight:native?native.x+native.width:0,barRight:bar.right,
        plusGap:tab?add.left-tab.right:0,sameLine:!tab||Math.abs(add.top-tab.top)<4,
        controlsClear:[...toolbar.querySelectorAll("button")].every(button=>{const r=button.getBoundingClientRect();return r.width===0||r.right<=bar.right+1||button.closest("#tab-strip")!==null;}),
        divider:getComputedStyle(toolbar).borderBottom,captionDivider:getComputedStyle(document.body,"::before").borderBottom,accent:getComputedStyle(document.documentElement).getPropertyValue("--accent").trim()};
    });
    assert.equal(result.divider,result.captionDivider);assert.ok(parseFloat(result.divider)>0&&parseFloat(result.divider)<=1);assert.match(result.divider,/px solid /);assert.equal(result.title,"Phara");assert.equal(result.duplicateTitle,false);assert.equal(result.standaloneLayout,false);assert.equal(result.serverOrigin,false);assert.equal(result.serverName,"Alpha");assert.equal(result.plusLast,true);assert.ok(result.plusGap>=0&&result.plusGap<=8);assert.ok(result.sameLine);assert.ok(result.controlsClear);
    if(process.platform==="win32"){assert.equal(result.overlayVisible,true,"real native window-controls overlay must be present");assert.ok(result.overlayWidth>0&&result.barRight<=result.overlayRight+1,"tab bar must clear native caption buttons");}
    return result;
  }
  assert.equal((await titlebarCheck()).accent,"#ff914d");
  await guestEval(second.id,"window.pharaShell.setPreferredTabWidth(7,180)");await waitFor(async()=> (await readState()).preferredTopTabWidth===180);
  await shell.waitForFunction(()=>[...document.querySelectorAll("#tab-strip>.tab")].every(node=>Math.abs(node.getBoundingClientRect().width-180)<1));
  await guestEval(second.id,"window.pharaShell.setPreferredTabWidth(8,230)");await guestEval(first.id,"window.pharaShell.setPreferredTabWidth(7,230)");await guestEval(second.id,"window.pharaShell.setPreferredTabWidth(7,241)");assert.equal((await readState()).preferredTopTabWidth,180,"wrong account, background and out-of-bounds preferences denied");
  await guestEval(second.id,"window.pharaShell.setPreferredTabWidth(7,120)");await waitFor(async()=> (await readState()).preferredTopTabWidth===120);await shell.waitForFunction(()=>[...document.querySelectorAll("#tab-strip>.tab")].every(node=>Math.abs(node.getBoundingClientRect().width-120)<1));await titlebarCheck();

  const screenshotDir=process.env.PHARA_SMOKE_SCREENSHOT_DIR;
  if(screenshotDir)await shell.screenshot({path:path.join(screenshotDir,"compact-native-header-dark.png")});
  await guestEval(second.id,"document.documentElement.dataset.theme='light'");await waitFor(()=>shell.evaluate(()=>document.documentElement.dataset.theme==="light"));assert.equal((await titlebarCheck()).accent,"#b94a0a");
  if(screenshotDir)await shell.screenshot({path:path.join(screenshotDir,"compact-native-header-light.png")});
  await guestEval(second.id,"document.documentElement.dataset.theme='dark'");await waitFor(()=>shell.evaluate(()=>document.documentElement.dataset.theme==="dark"));
  console.log("PASS compact native titlebar, server name only, Phara theme and plus adjacent to tabs");
  if(screenshotDir){
    await shell.locator("#app-menu").click();
    await waitFor(()=>menu.visible("#app-panel"));
    await menu.screenshot(path.join(screenshotDir,"compact-native-header-menu.png"));
    await menu.escape();
  }
  console.log("Docking, reordering and resizing live views");
  // A hosted Windows runner may have a much smaller display than a developer's PC.
  // Keep the actual native content within its display when testing pointer capture.
  const fullSize=await app.evaluate(({BrowserWindow,screen})=>{
    const win=BrowserWindow.getAllWindows().find(w=>w.webContents.getURL()==="phara-shell://app/shell.html"),work=screen.getDisplayMatching(win.getBounds()).workAreaSize;
    const size=[Math.min(984,work.width-40),Math.min(640,work.height-80)];win.setContentSize(...size);win.center();return size;
  });
  console.log("Native viewport",fullSize,await shell.evaluate(()=>[innerWidth,innerHeight]));
  await waitFor(()=>shell.evaluate(([width,height])=>Math.abs(innerWidth-width)<=2&&Math.abs(innerHeight-height)<=2,fullSize));
  fixtureMouse=await createFixtureMouse(app,profile,electronPath);const mouse=fixtureMouse||shell.mouse;
  if(await menu.native()){
    const initialState=await readState(),activeBefore=initialState.servers.find(s=>s.id===initialState.activeServerId);
    const liveBefore=await app.evaluate(({BrowserWindow})=>BrowserWindow.getAllWindows().find(w=>w.webContents.getURL()==="phara-shell://app/shell.html").contentView.children.filter(v=>v.getVisible()&&v.webContents?.getURL().startsWith("https://")).map(v=>({id:v.webContents.id,bounds:v.getBounds()})));
    assert.ok(liveBefore.length>0);await guestEval(liveBefore[0].id,"window.__contextLive=0;window.__contextClicks=0;addEventListener('click',()=>window.__contextClicks++);window.__contextTimer=setInterval(()=>window.__contextLive++,30);true");
    await shell.locator("#app-menu").click();await waitFor(()=>menu.visible("#app-panel"));
    const liveDuring=await app.evaluate(({BrowserWindow})=>BrowserWindow.getAllWindows().find(w=>w.webContents.getURL()==="phara-shell://app/shell.html").contentView.children.filter(v=>v.getVisible()&&v.webContents?.getURL().startsWith("https://")).map(v=>({id:v.webContents.id,bounds:v.getBounds()})));
    assert.deepEqual(liveDuring,liveBefore,"context overlay retains live guests and exact bounds");await waitFor(()=>guestEval(liveBefore[0].id,"window.__contextLive>2"));assert.equal(await shell.locator("#app-panel").isVisible(),false);
    const p=await menu.inspect("#app-panel");assert.ok(p&&p.bounds.y===46&&p.bounds.width===fullSize[0],"context covers guest area, not caption");
    if(fixtureMouse){await mouse.move(fullSize[0]-15,fullSize[1]-15);await mouse.down();await mouse.up();await waitFor(async()=>!await menu.visible("#app-panel"));assert.equal(await guestEval(liveBefore[0].id,"window.__contextClicks"),0,"outside native click dismisses without guest click-through");}
    else await menu.escape();
    await waitFor(()=>shell.evaluate(()=>document.activeElement?.id==="app-menu"));assert.equal((await readState()).activeServerId,activeBefore.id);
    await shell.locator("#server-menu").click();await waitFor(()=>menu.visible("#server-panel"));await menu.escape();await waitFor(()=>shell.evaluate(()=>document.activeElement?.id==="server-menu"));
    await guestEval(liveBefore[0].id,"clearInterval(window.__contextTimer)");console.log("PASS native trusted context overlay: live guest unchanged, Escape/focus, no click-through on actual hosted input");
  }
  const waitGeometry=predicate=>waitFor(async()=>{const state=await readState(),server=state.servers.find(s=>s.id===alphaState.id);return !state.busy&&!state.dragging&&await shell.evaluate(()=>document.body.dataset.shellBusy!=="true")&&state.activeServerId===alphaState.id&&server?.geometry&&predicate(server.geometry)?server.geometry:null;});
  const waitLiveGeometry=predicate=>waitFor(async()=>{const state=await readState(),server=state.servers.find(s=>s.id===alphaState.id);return state.dragging&&!state.busy&&state.activeServerId===alphaState.id&&server?.geometry&&predicate(server.geometry)?server.geometry:null;});
  async function overlayProof(kind,screenPixels=false){
    const info=await waitFor(()=>app.evaluate(async({BrowserWindow})=>{
      const parent=BrowserWindow.getAllWindows().find(w=>w.webContents.getURL()==="phara-shell://app/shell.html");
      const display=BrowserWindow.getAllWindows().find(w=>w.webContents.getURL()==="phara-shell://app/drag-overlay.html");
      if(!display?.isVisible())return null;
      const visual=await display.webContents.executeJavaScript(`(()=>{const ghost=document.getElementById("ghost"),target=document.getElementById("target");return {visible:!ghost.hidden,rect:ghost.getBoundingClientRect().toJSON(),target:target.hidden?null:{kind:target.dataset.kind,rect:target.getBoundingClientRect().toJSON()},bridge:Object.keys(window.pharaDragDisplay||{}),shell:typeof window.pharaDesktop};})()`);
      if(!visual.visible)return null;
      return {bounds:display.getBounds(),parentBounds:parent.getContentBounds(),parent:display.getParentWindow()===parent,focusable:display.isFocusable(),focused:display.isFocused(),...visual};
    }));
    assert.deepEqual(info.bounds,info.parentBounds);assert.equal(info.parent,true);assert.equal(info.focusable,false);assert.equal(info.focused,false);assert.deepEqual(info.bridge,["onPreview"]);assert.equal(info.shell,"undefined");
    if(kind){
      if(info.target?.kind!==kind)return await waitFor(async()=>{const result=await app.evaluate(async({BrowserWindow})=>{const w=BrowserWindow.getAllWindows().find(w=>w.webContents.getURL()==="phara-shell://app/drag-overlay.html");if(!w?.isVisible())return null;return w.webContents.executeJavaScript("(()=>{const t=document.getElementById('target');return t.hidden?null:{kind:t.dataset.kind,rect:t.getBoundingClientRect().toJSON()};})()");});return result?.kind===kind?result:null;}).then(async()=>overlayProof(kind,screenPixels));
      if(kind==="insert"){assert.ok(info.target.rect.width<=6&&info.target.rect.height>=18&&info.target.rect.height<=64,"ordinary reorder is only a thin vertical line between siblings, not a tab rectangle");}
      else {assert.ok(info.target.rect.width>50&&info.target.rect.height>50,"only an actual dock/container conflict may display its occupied region");}
    }
    assert.equal(await shell.locator(".tab[data-drag-placeholder]").count(),1,"source slot remains in DOM as an empty placeholder");
    if(screenPixels&&process.env.GITHUB_ACTIONS==="true"&&process.env.RUNNER_ENVIRONMENT==="github-hosted"&&process.platform==="win32"){
      const painted=await app.evaluate(async({BrowserWindow,desktopCapturer,screen})=>{
        const w=BrowserWindow.getAllWindows().find(w=>w.webContents.getURL()==="phara-shell://app/drag-overlay.html"),bounds=w.getBounds();
        const r=await w.webContents.executeJavaScript("document.getElementById('ghost').getBoundingClientRect().toJSON()");
        const d=screen.getDisplayMatching(bounds),sources=await desktopCapturer.getSources({types:["screen"],thumbnailSize:{width:Math.round(d.size.width*d.scaleFactor),height:Math.round(d.size.height*d.scaleFactor)},fetchWindowIcons:false});
        const s=sources.find(x=>x.display_id===String(d.id))||sources[0];if(!s||s.thumbnail.isEmpty())return false;
        const size=s.thumbnail.getSize(),pixels=s.thumbnail.toBitmap();
        // Inspect only a few pixels of the synthetic fixture's ghost border,
        // never upload or retain a screen image.
        const x=(bounds.x+r.x-d.bounds.x)*size.width/d.bounds.width,y=(bounds.y+r.y+r.height/2-d.bounds.y)*size.height/d.bounds.height;
        for(let dy=-6;dy<=6;dy++)for(let dx=-5;dx<=5;dx++){const px=Math.round(x+dx),py=Math.round(y+dy);if(px<0||py<0||px>=size.width||py>=size.height)continue;const i=(py*size.width+px)*4;const b=pixels[i],g=pixels[i+1],red=pixels[i+2];if(red>190&&g>85&&g<190&&b<125&&red>g+40)return true;}
        return false;
      });
      assert.ok(painted,"actual hosted Windows compositor must paint the orange ghost border over guest pixels");
      console.log("PASS actual Windows compositor shows passive ghost above native guest");
    }
    return info;
  }
  async function overlayHidden(){await waitFor(()=>app.evaluate(({BrowserWindow})=>!BrowserWindow.getAllWindows().find(w=>w.webContents.getURL()==="phara-shell://app/drag-overlay.html")?.isVisible()));await waitFor(()=>shell.locator(".tab[data-drag-placeholder]").count().then(n=>n===0));}
  const topOrder=geometry=>geometry.groups.find(group=>group.primary).tabs;
  const orderIs=(geometry,order)=>JSON.stringify(topOrder(geometry))===JSON.stringify(order);
  // Wait for the real control to be stable and hit-testable after native resize /
  // overlay geometry updates. Hosted CI must exercise a visible native window.
  const pointerDiagnostics=()=>shell.evaluate(()=>({capture:document.body.dataset.dockCapture,cancelReason:document.body.dataset.dockCancelReason,token:document.body.dataset.dockToken,trace:document.body.dataset.dockTrace,startIgnored:document.body.dataset.dockStartIgnored,input:window.__smokeInput,classes:document.body.className,viewport:[innerWidth,innerHeight],focused:document.hasFocus(),visibility:document.visibilityState}));
  await shell.evaluate(()=>{
    const events=[];window.__smokeInput=events;window.__smokeBusyTransitions=0;let previousBusy=false;window.pharaDesktop.onState(state=>{if(state.busy&&!previousBusy)window.__smokeBusyTransitions++;previousBusy=state.busy;});
    for(const type of ["pointerdown","pointermove","pointerup","pointercancel","gotpointercapture","lostpointercapture"])document.addEventListener(type,event=>{
      events.push({type,x:event.clientX,y:event.clientY,buttons:event.buttons,trusted:event.isTrusted,target:event.target.className,tab:event.target.closest?.("[data-dock-tab]")?.dataset.dockTab});if(events.length>32)events.shift();
    },true);
  });
  async function pressGrip(from,moveHeld=true){
    await from.hover(); // Playwright waits for a stable, exposed DOM hit target.
    const origin=await from.elementHandle(),box=await origin.boundingBox();assert.ok(box,"drag control is visible");
    const x=box.x+box.width/2,y=box.y+box.height/2;
    assert.ok(await origin.evaluate((element,{x,y})=>element.isConnected&&!element.disabled&&element.contains(document.elementFromPoint(x,y)),{x,y}),"pointer origin must hit the enabled grip");
    await mouse.move(x,y);await mouse.down();
    // Real held movement inside the grip establishes capture without crossing the
    // guest surface before native acknowledgement. Not a fake pointer event.
    if(moveHeld)await mouse.move(x+8,y,{steps:3});
    return {origin,box};
  }
  async function waitGesture(){return waitFor(async()=>{const state=await readState(),capture=await shell.evaluate(()=>({ready:document.body.dataset.dockNativeReady,token:document.body.dataset.dockToken,held:document.body.dataset.dockHeld==="true",capture:document.body.dataset.dockCapture}));return state.dragging&&capture.ready==="true"&&capture.held&&capture.capture==="ready"&&state.dragToken===capture.token?capture.token:null;});}
  const durableLayout=async()=>JSON.parse(await fs.readFile(path.join(profile,"multi-server-v1.json"),"utf8")).servers.find(s=>s.id===alphaState.id).layout;
  let staleReleaseChecked=false;
  async function drag(from,x,y,preview,viaCaption=false,guestRelease){
    if(viaCaption)await shell.evaluate(()=>document.addEventListener("pointerdown",event=>{window.__smokePointerId=event.pointerId;},{once:true,capture:true}));
    const beforeDurable=await durableLayout();
    const {origin,box}=await pressGrip(from);
    try{
      const token=await waitGesture();
      if(!staleReleaseChecked){
        // A delayed release from the prior operation cannot cancel this real pointer gesture.
        await shell.evaluate(()=>window.pharaDesktop.setDrag(false,"11111111-1111-4111-8111-111111111111"));
        assert.equal((await readState()).dragToken,token);
        assert.equal((await readState()).dragging,true);
        const initial=(await readState()).servers.find(s=>s.id===alphaState.id).geometry;
        await shell.evaluate(({group,tab,server})=>window.pharaDesktop.previewTab("11111111-1111-4111-8111-111111111111",group,"left",0),{group:initial.primaryGroupId,tab:secondTab.id,server:alphaState.id});
        await assert.rejects(shell.evaluate(({group,tab,server})=>window.pharaDesktop.moveTab(server,tab,group,"left",0,"11111111-1111-4111-8111-111111111111"),{group:initial.primaryGroupId,tab:secondTab.id,server:alphaState.id}),/invalid-dock/);
        assert.deepEqual((await readState()).servers.find(s=>s.id===alphaState.id).geometry,initial);
        staleReleaseChecked=true;console.log("PASS stale native drag release cannot cancel a different captured gesture");
      }
      assert.ok(await origin.evaluate(element=>element.isConnected),"native state notification must not detach the captured grip");
      assert.ok(await shell.evaluate(({x,y})=>x>=0&&y>=0&&x<innerWidth&&y<innerHeight,{x,y}),`drop coordinates ${x},${y} must be inside native content`);
      if(viaCaption){
        // A held native pointer crosses the real draggable window chrome
        // before docking at the top. Only the tab gesture may own this path.
        const title=await shell.locator("#title-drag-space").boundingBox();assert.ok(title&&title.width>10);
        assert.equal(await shell.locator("#title-drag-space").evaluate(element=>getComputedStyle(element).getPropertyValue("-webkit-app-region")),"no-drag");
        // Force actual Chromium pointer-capture release during the real held
        // mouse gesture, reproducing the Windows lostpointercapture event.
        // No synthetic pointer events or alternate drop path are injected.
        await mouse.move(box.x+box.width/2+2,box.y+box.height/2,{steps:2});
        await shell.evaluate(()=>{const id=window.__smokePointerId;if(!document.body.hasPointerCapture(id))throw Error("expected initial pointer capture");document.body.releasePointerCapture(id);});
        await mouse.move(title.x+title.width/2,title.y+title.height/2,{steps:5});
        const trace=await shell.evaluate(()=>JSON.parse(document.body.dataset.dockTrace||"[]"));
        assert.ok(trace.some(item=>item.event==="capture-lost"&&item.reason==="lostpointercapture"),"browser emitted real lostpointercapture");
        assert.ok(trace.some(item=>item.event==="capture-recovered"),"real held pointermove recovered capture");
        assert.equal((await readState()).dragToken,token,"crossing title bar must retain the same native drag");console.log("PASS real pointer capture release/recovery across temporarily non-draggable native caption");
      }
      await mouse.move(x,y,{steps:7});
      if(preview)await preview();
      assert.deepEqual(await durableLayout(),beforeDurable,"provisional drag must not persist layout before release");
      if(guestRelease){
        const busyBefore=await shell.evaluate(()=>window.__smokeBusyTransitions);
        // Reproduce native release delivered to an actual visible WebContentsView
        // while the shell owns a held gesture. Electron's real input API, not
        // renderer dispatchEvent or a direct test-only docking IPC.
        const live=(await readState()).servers.find(s=>s.id===alphaState.id).geometry,pane=live.panes.find(p=>p.activeTabId===guestRelease.tabId);
        assert.ok(pane&&x>=pane.content.x&&y>=pane.content.y&&x<pane.content.x+pane.content.width&&y<pane.content.y+pane.content.height);
        await guestEval(guestRelease.guestId,"window.__mouseUpCount=0;document.addEventListener('mouseup',()=>window.__mouseUpCount++);document.dispatchEvent(new MouseEvent('mouseup',{bubbles:true,button:0}));");
        assert.equal((await readState()).dragToken,token,"untrusted guest DOM event cannot finish native drag");
        const nativeRelease=()=>app.evaluate(async({webContents},{id,x,y})=>{await webContents.fromId(id).sendInputEvent({type:"mouseUp",button:"left",clickCount:1,x,y});},{id:guestRelease.guestId,x:x-pane.content.x,y:y-pane.content.y});
        await nativeRelease();
        await waitFor(()=>shell.evaluate(()=>JSON.parse(document.body.dataset.dockTrace||"[]").some(item=>item.event==="native-guest-input"&&item.type==="up")));
        await waitGeometry(g=>g.groups.length===2);const committed=await durableLayout();
        assert.equal(await guestEval(guestRelease.guestId,"window.__mouseUpCount"),1,"native release is consumed during drag; only our DOM fixture ran");
        await nativeRelease();await waitFor(()=>guestEval(guestRelease.guestId,"window.__mouseUpCount===2"));
        assert.deepEqual(await durableLayout(),committed,"duplicate native release must not re-commit");
        assert.equal(await shell.evaluate(()=>window.__smokeBusyTransitions),busyBefore+1);
        console.log("PASS native guest receives release and commits original shell drag exactly once without hiding content");
      }
    }catch(error){console.error("Drag failure",{from:box,target:{x,y},state:(await readState()).dragging,renderer:JSON.stringify(await pointerDiagnostics())});throw error;}finally{await mouse.up();await origin.dispose();}
  }
  const topGrip=id=>shell.locator(`#tab-strip [data-tab-id="${id}"] .tab-select[data-dock-tab]`);
  // Idle press and tiny movement must not create native drag or hide views.
  const initial=await waitGeometry(g=>g.groups.length===1);await assertBounds(initial);const busyBeforeClick=await shell.evaluate(()=>window.__smokeBusyTransitions);
  const pending=await pressGrip(topGrip(firstTab.id),false);
  try{
    await waitFor(()=>shell.evaluate(()=>document.body.dataset.dockCapture==="pending"));
    await mouse.move(pending.box.x+pending.box.width/2+2,pending.box.y+pending.box.height/2,{steps:2});
    await new Promise(resolve=>setTimeout(resolve,850));
    assert.equal((await readState()).dragging,false);assert.equal(await shell.locator("#drop-preview").isVisible(),false);await assertBounds(initial);
  }finally{await mouse.up();await pending.origin.dispose();}
  try{await waitActive(alphaState.id,firstTab.id);assert.equal(await shell.evaluate(()=>window.__smokeBusyTransitions),busyBeforeClick+1);await topGrip(secondTab.id).click();await waitActive(alphaState.id,secondTab.id);assert.equal(await shell.evaluate(()=>window.__smokeBusyTransitions),busyBeforeClick+2);}catch(error){console.error("Pending click failure",JSON.stringify(await pointerDiagnostics()),JSON.stringify({active:(await readState()).servers.find(s=>s.id===alphaState.id).activeTabId,expectedFirst:firstTab.id,expectedSecond:secondTab.id}));throw error;}
  console.log("PASS stationary hold and 2px movement keep real guest visible; short click switches only");
  // Reproduce a queued native hover after pointerdown through Chromium input,
  // not dispatchEvent. The real held move must revive the same startup token;
  // with no held move it must time out, with no tab/layout mutation.
  const cdp=await shell.context().newCDPSession(shell);
  async function unheldStartup(recover){
    const {origin,box}=await pressGrip(topGrip(secondTab.id),false);
    const x=box.x+box.width/2,y=box.y+box.height/2;
    try{
      await waitFor(()=>shell.evaluate(()=>document.body.dataset.dockCapture==="pending"));
      assert.equal((await readState()).dragging,false);
      await cdp.send("Input.dispatchMouseEvent",{type:"mouseMoved",button:"none",buttons:0,x:x+1,y});
      await waitFor(()=>shell.evaluate(()=>JSON.parse(document.body.dataset.dockTrace||"[]").some(item=>item.event==="unheld-move"&&!item.held)));
      assert.equal(await shell.locator("#drop-preview").isVisible(),false);
      if(recover){
        await mouse.move(x+8,y,{steps:3});await waitGesture();
        assert.ok(await shell.evaluate(()=>JSON.parse(document.body.dataset.dockTrace||"[]").some(item=>item.event==="capture-recovered")));
        await shell.keyboard.press("Escape");
      }else{
        await waitFor(()=>shell.evaluate(()=>document.body.dataset.dockCancelReason==="capture-timeout"));
        await waitGeometry(g=>orderIs(g,[firstTab.id,secondTab.id]));
      }
    }catch(error){console.error("Unheld startup failure",JSON.stringify(await pointerDiagnostics()));throw error;}finally{await mouse.up();await origin.dispose();}
    await waitGeometry(g=>orderIs(g,[firstTab.id,secondTab.id]));
    assert.equal(await shell.locator("#layout-panel").isVisible(),false,"cancelled pointer release must not open layout menu");
    assert.equal(await shell.locator("#title-drag-space").evaluate(element=>getComputedStyle(element).getPropertyValue("-webkit-app-region")),"drag");
  }
  await unheldStartup(true);await unheldStartup(false);
  // With a real held preview already visible, an unheld native hover must clear
  // it. Releasing in that ambiguous state cannot commit the earlier preview.
  const {origin:ambiguousOrigin,box:ambiguousGrip}=await pressGrip(topGrip(secondTab.id));
  try{
    await waitGesture();
    const x=ambiguousGrip.x+ambiguousGrip.width/2+20,y=ambiguousGrip.y+ambiguousGrip.height/2+45;
    await mouse.move(x,y,{steps:5});await waitLiveGeometry(g=>g.groups.length===1);await overlayProof("pane");
    await cdp.send("Input.dispatchMouseEvent",{type:"mouseMoved",button:"none",buttons:0,x:x+2,y});
    await waitFor(()=>shell.evaluate(()=>document.body.dataset.dockCapture==="recovering"));
    assert.equal(await shell.locator("#drop-preview").isVisible(),false);
    await mouse.up();
    await waitGeometry(g=>orderIs(g,[firstTab.id,secondTab.id]));
    assert.equal(await shell.evaluate(()=>document.body.dataset.dockCancelReason),"unheld-release");
    assert.equal(await shell.locator("#layout-panel").isVisible(),false);
  }catch(error){console.error("Ambiguous release failure",JSON.stringify(await pointerDiagnostics()));throw error;}finally{await ambiguousOrigin.dispose();}
  await cdp.detach();
  // A normal click still opens the layout menu, without moving or closing a tab.
  await topGrip(secondTab.id).click();await waitActive(alphaState.id,secondTab.id);assert.equal(await shell.locator("#layout-panel").isVisible(),false);await shell.locator("#app-menu").click();await menu.click("#layout-menu");await waitFor(()=>menu.visible("#layout-panel"));await menu.escape();
  await waitGeometry(g=>orderIs(g,[firstTab.id,secondTab.id]));
  console.log("PASS native queued unheld startup recovery/timeout and normal grip click");
  // Escape cancels a real held gesture and restores guests/window movement.
  const beforeEscape=await durableLayout();
  const {origin:cancelOrigin,box:cancelGrip}=await pressGrip(topGrip(secondTab.id));
  try{
    await waitGesture();
    await mouse.move(cancelGrip.x+cancelGrip.width/2+20,cancelGrip.y+cancelGrip.height/2+45,{steps:5});
    await waitLiveGeometry(g=>g.groups.length===1);await overlayProof("pane");
    await shell.keyboard.press("Escape");
    assert.equal(await shell.evaluate(()=>document.body.dataset.dockCancelReason),"escape");
  }catch(error){console.error("Escape gesture failure",{box:cancelGrip,state:(await readState()).dragging,renderer:JSON.stringify(await pointerDiagnostics())});throw error;}finally{await mouse.up();await cancelOrigin.dispose();}
  await waitGeometry(g=>orderIs(g,[firstTab.id,secondTab.id]));
  assert.equal(await shell.locator("#drop-preview").isVisible(),false);
  assert.equal(await shell.locator("#title-drag-space").evaluate(element=>getComputedStyle(element).getPropertyValue("-webkit-app-region")),"drag");
  await overlayHidden();assert.deepEqual(await durableLayout(),beforeEscape);
  console.log("PASS Escape cancels a real held tab gesture without moving or persisting its layout");
  const firstBox=await shell.locator(`#tab-strip [data-tab-id="${firstTab.id}"]`).boundingBox();
  await drag(topGrip(secondTab.id),firstBox.x+2,firstBox.y+firstBox.height/2,async()=>{const live=await waitLiveGeometry(g=>orderIs(g,[firstTab.id,secondTab.id]));await assertBounds(live);await overlayProof("insert");assert.ok(await shell.locator("#drop-preview.insert").isVisible());});
  await waitGeometry(g=>orderIs(g,[secondTab.id,firstTab.id]));
  // The keyboard/menu reorder path is equally real and must preserve both live pages.
  await shell.locator("#app-menu").click();await menu.click("#layout-menu");await menu.click("#layout-later");await waitGeometry(g=>orderIs(g,[firstTab.id,secondTab.id]));
  async function assertBounds(geometry,pairs=[[firstTab,first],[secondTab,second]]){
    const viewData=await app.evaluate(({BrowserWindow})=>BrowserWindow.getAllWindows().find(w=>w.webContents.getURL()==="phara-shell://app/shell.html").contentView.children.filter(v=>v.webContents).map(v=>({id:v.webContents.id,bounds:v.getBounds(),visible:v.getVisible()})));
    for(const [tab,guest] of pairs){const pane=geometry.panes.find(item=>item.activeTabId===tab.id);const view=viewData.find(item=>item.id===guest.id);assert.ok(view,"existing guest view retained");if(pane){assert.deepEqual(view.bounds,pane.content);assert.equal(view.visible,true);}else assert.equal(view.visible,false);}
  }
  async function dockEdge(edge,tabId=secondTab.id,pairs,releaseToGuest=false){
    const before=await waitGeometry(g=>g.groups.length===1),r=before.panes[0].rect;
    const x=edge==="left"?r.x+12:edge==="right"?r.x+r.width-12:r.x+r.width/2;
    const y=edge==="top"?r.y+12:edge==="bottom"?r.y+r.height-12:r.y+r.height/2;
    await drag(topGrip(tabId),x,y,async()=>{const live=await waitLiveGeometry(g=>g.groups.length===1&&g.panes.length===1);assert.deepEqual(live,before);await assertBounds(live,pairs);await overlayProof("pane",edge==="left"&&!releaseToGuest);assert.equal(await shell.locator("#drop-preview").isVisible(),false);},edge==="top",releaseToGuest?{tabId,guestId:second.id}:undefined);
    let after;try{after=await waitGeometry(g=>g.groups.length===2&&g.panes.length===2&&g.panes.every(p=>p.loaded));}catch(error){const observed=await readState();console.error("Dock commit failure",{edge,dragging:observed.dragging,groups:observed.servers.find(s=>s.id===alphaState.id).geometry.groups.length,error:observed.error,renderer:JSON.stringify(await pointerDiagnostics())});throw error;}
    await overlayHidden();const pane=after.panes.find(p=>p.activeTabId===tabId),other=after.panes.find(p=>p!==pane);
    assert.equal(await shell.locator("#title-drag-space").evaluate(element=>getComputedStyle(element).getPropertyValue("-webkit-app-region")),"drag","native window drag must be restored after tab drop");
    assert.equal(after.splitters[0].ratio,.5);assert.equal(after.splitters[0].axis,edge==="left"||edge==="right"?"x":"y");
    if(edge==="left")assert.ok(pane.rect.x<other.rect.x);if(edge==="right")assert.ok(pane.rect.x>other.rect.x);
    if(edge==="top")assert.ok(pane.rect.y<other.rect.y);if(edge==="bottom")assert.ok(pane.rect.y>other.rect.y);
    return after;
  }
  await guestEval(second.id,"window.__dirty=true");
  let docked=await dockEdge("left");await assertBounds(docked);
  assert.equal(await guestEval(second.id,"window.__dirty"),true,"docking must not recreate or discard the live document");
  // Closing a dirty docked pane must not collapse its area or lose its WebContents.
  await shell.locator(`.dock-pane [data-tab-id="${secondTab.id}"] .tab-close`).click();
  const refusedDock=await waitActive(alphaState.id,secondTab.id);assert.equal(refusedDock.error,"leave-denied");
  assert.equal((await waitGeometry(g=>g.groups.length===2)).panes.length,2);assert.equal(await guestEval(second.id,"window.__dirty"),true);
  // Account logout must guard the *other* live pane on the same origin as well.
  await guestEval(first.id,"window.__dirty=true");assert.equal(await guestEval(second.id,"window.pharaShell.prepareSessionEnd()"),false);
  assert.equal((await waitActive(alphaState.id,firstTab.id)).error,"leave-denied");await guestEval(first.id,"window.__dirty=false");
  await shell.locator(`.dock-pane [data-tab-id="${secondTab.id}"] .tab-select`).click();await waitActive(alphaState.id,secondTab.id);
  assert.equal(await guestEval(second.id,"window.pharaShell.prepareSessionEnd()"),true);await waitActive(alphaState.id,secondTab.id);
  // A real native splitter changes both guest view bounds while preserving the original views.
  const split=docked.splitters[0],resize=shell.locator(`[data-split-id="${split.id}"]`);
  const targetX=split.rect.x+100;
  const targetRatio=Math.max(split.minRatio,Math.min(split.maxRatio,(targetX-split.container.x-docked.gap/2)/(split.container.width-docked.gap)));
  await drag(resize,targetX,split.rect.y+split.rect.height/2,async()=>{
    const live=await waitLiveGeometry(g=>Math.abs(g.splitters[0]?.ratio-targetRatio)<.003);
    assert.equal((await readState()).dragging,true,"live view bounds must change before pointerup");
    await assertBounds(live);
    assert.ok(!(await shell.locator("#drop-preview").isVisible()),"live resize must not replace real views with a ghost preview");
    if(process.env.PHARA_DOCK_SMOKE_SCREENSHOT)await shell.screenshot({path:process.env.PHARA_DOCK_SMOKE_SCREENSHOT});
  });
  const resized=await waitGeometry(g=>g.splitters[0]?.ratio>.55);await assertBounds(resized);
  const cancelResize=await pressGrip(shell.locator(`[data-split-id="${split.id}"]`));
  try{
    const target=cancelResize.box.x-60,current=resized.splitters[0];
    const expected=Math.max(current.minRatio,Math.min(current.maxRatio,(target-current.container.x-resized.gap/2)/(current.container.width-resized.gap)));
    await waitGesture();await mouse.move(target,cancelResize.box.y+cancelResize.box.height/2,{steps:6});
    const preview=await waitLiveGeometry(g=>Math.abs(g.splitters[0]?.ratio-expected)<.003);await assertBounds(preview);
    await shell.keyboard.press("Escape");
  }finally{await mouse.up();await cancelResize.origin.dispose();}
  const reverted=await waitGeometry(g=>Math.abs(g.splitters[0]?.ratio-resized.splitters[0].ratio)<.001);await assertBounds(reverted);
  await shell.locator(`[data-split-id="${split.id}"]`).focus();await shell.keyboard.press("ArrowLeft");
  const keyboardResized=await waitGeometry(g=>g.splitters[0]?.ratio<resized.splitters[0].ratio);await assertBounds(keyboardResized);
  // The layout is not destroyed at a narrow window; it displays just the focused area until there is room again.
  await app.evaluate(({BrowserWindow})=>BrowserWindow.getAllWindows().find(w=>w.webContents.getURL()==="phara-shell://app/shell.html").setContentSize(430,540));
  const compact=await waitGeometry(g=>g.collapsed&&g.groups.length===2&&g.panes.length===1);await assertBounds(compact);
  const narrowChrome=await shell.evaluate(()=>{const r=navigator.windowControlsOverlay?.getTitlebarAreaRect();return {bar:document.querySelector("#toolbar").getBoundingClientRect().right,right:r?r.x+r.width:innerWidth};});assert.ok(narrowChrome.bar<=narrowChrome.right+1,"narrow titlebar must avoid caption controls");
  await app.evaluate(({BrowserWindow},size)=>BrowserWindow.getAllWindows().find(w=>w.webContents.getURL()==="phara-shell://app/shell.html").setContentSize(...size),fullSize);
  const expanded=await waitGeometry(g=>!g.collapsed&&g.panes.length===2);await assertBounds(expanded);
  // A tab can be returned with its visible handle, or with a drag to the top strip.
  await shell.locator(`.dock-pane [data-tab-id="${secondTab.id}"] .tab-undock`).click();await waitGeometry(g=>g.groups.length===1&&orderIs(g,[firstTab.id,secondTab.id]));
  assert.equal(await guestEval(second.id,"window.__dirty"),true);await guestEval(second.id,"window.__dirty=false");
  docked=await dockEdge("right");await assertBounds(docked);
  const topBox=await shell.locator("#tab-strip").boundingBox();await drag(shell.locator(`.dock-pane [data-tab-id="${secondTab.id}"] .tab-select[data-dock-tab]`),topBox.x+topBox.width-10,topBox.y+topBox.height/2);
  await waitGeometry(g=>g.groups.length===1&&orderIs(g,[firstTab.id,secondTab.id]));
  for(const edge of ["top","bottom"]){
    console.log(`Docking ${edge} and dragging back to the primary pane`);
    docked=await dockEdge(edge);await assertBounds(docked);
    const targetPane=docked.panes.find(p=>p.primary),rect=targetPane.content;
    // Drop in the centre of the primary pane to merge the groups (not close either document).
    await drag(shell.locator(`.dock-pane [data-tab-id="${secondTab.id}"] .tab-select[data-dock-tab]`),rect.x+rect.width/2,rect.y+rect.height/2,async()=>{const stable=await waitLiveGeometry(g=>g.groups.length===2);await assertBounds(stable);await overlayProof("pane");assert.equal(await shell.locator("#drop-preview").isVisible(),false); });
    await waitGeometry(g=>g.groups.length===1&&orderIs(g,[firstTab.id,secondTab.id]));
  }
  // Keep the ordinary left-edge release test above. This extra gesture
  // explicitly exercises the native child-view release route too.
  await dockEdge("left",secondTab.id,undefined,true);
  await shell.locator(`.dock-pane [data-tab-id="${secondTab.id}"] .tab-undock`).click();await waitGeometry(g=>g.groups.length===1&&orderIs(g,[firstTab.id,secondTab.id]));
  await shell.locator("#app-menu").click();await menu.click("#layout-menu");await menu.click('[data-dock-placement="right"]');
  const keyboardDock=await waitGeometry(g=>g.groups.length===2&&g.splitters[0]?.axis==="x");await assertBounds(keyboardDock);
  await shell.locator("#app-menu").click();await menu.click("#layout-menu");await menu.click("#layout-undock");await waitGeometry(g=>g.groups.length===1&&orderIs(g,[firstTab.id,secondTab.id]));
  assert.deepEqual((await guestFor(a,2)).map(g=>g.id).sort(),[first.id,second.id].sort(),"all docking operations keep original WebContents alive");
  console.log("PASS native drag reorder, four docking edges, real view bounds, min-size resize, keyboard resize, undock, merge and responsive restoration");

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
  await shell.locator("#app-menu").click();await menu.click("#check-updates");await waitFor(()=>guestEval(second.id,"window.__checked===1"));
  // Refused close must retain two tabs. Afterwards close clean tab.
  await guestEval(first.id,"window.__dirty=true");await shell.locator("#tab-strip .tab-close").first().click();const refused=await waitActive(alphaState.id,firstTab.id);
  assert.equal(refused.error,"leave-denied");assert.equal(await shell.locator("#tab-strip .tab").count(),2);await guestEval(first.id,"window.__dirty=false");
  await shell.locator("#tab-strip .tab-close").first().click();await waitActive(alphaState.id,secondTab.id);assert.equal(await shell.locator("#tab-strip .tab").count(),1);
  // The actual Electron profile must keep different host:port cookie jars.
  const jar=await app.evaluate(async({webContents},ids)=>{const out=[];for(const id of ids){const c=webContents.fromId(id);out.push((await c.session.cookies.get({name:"__Host-phara_session"})).map(x=>x.value));}return out;},[second.id,beta.id]);assert.deepEqual(jar,[[tokenA],[tokenB]]);
  await shell.locator("#add-tab").click();const withThird=await waitGeometry(g=>g.groups.length===1&&topOrder(g).length===2);const thirdTab=topOrder(withThird)[1];
  const third=(await guestFor(a,2)).find(g=>g.id!==second.id);await waitFor(()=>guestEval(third.id,"window.__bridge"));
  const retainedLayout=await dockEdge("bottom",thirdTab,[[secondTab,second],[{id:thirdTab},third]]);assert.equal(retainedLayout.groups.length,2);
  const betaState=(await readState()).servers.find(s=>s.origin===b);await shell.locator("#server-menu").click();await menu.click(".server-select","Beta");await waitActive(betaState.id,betaState.activeTabId);
  // Restart using only safe workspace routes and retained independent profiles.
  console.log("Restarting isolated Electron");await app.close();app=await launch();shell=await app.firstWindow({timeout:15000});shell.setDefaultTimeout(8000);menu=require("./context-menu-fixture.cjs").contextFixture(app,shell,waitFor);await waitFor(async()=>await shell.locator("#server-name").textContent()==="Beta");const restoredBeta=(await guestFor(b,1))[0];await waitFor(()=>guestEval(restoredBeta.id,"window.__bridge"));const restored=await readState();assert.equal(restored.servers.length,2);assert.equal(restored.servers.find(s=>s.origin===a).tabs.length,2);
  await shell.locator("#server-menu").click();await menu.click(".server-select","Alpha");
  const restoredLayout=await waitGeometry(g=>g.groups.length===2&&g.panes.length===2&&g.panes.every(p=>p.loaded));
  assert.equal(restoredLayout.splitters[0].axis,"y");assert.equal(restoredLayout.splitters[0].ratio,.5);assert.equal(restoredLayout.primaryGroupId,retainedLayout.primaryGroupId);
  const restoredAlpha=await guestFor(a,2);for(const g of restoredAlpha)await waitFor(()=>guestEval(g.id,"window.__bridge"));
  await shell.locator("#server-menu").click();await menu.click(".server-select","Beta");await waitActive(betaState.id,betaState.activeTabId);
  await shell.locator("#server-menu").click();await menu.click('button[aria-label="Удалить Alpha"]');
  // Registry removal/tombstone precede asynchronous native closure and profile cleanup.
  // Do not mistake this transient state for completion of the exclusive remove request.
  const removed=await waitFor(async()=>{
    const state=await readState();return !state.busy&&!state.dragging&&state.servers.length===1&&state.activeServerId===betaState.id&&state.servers[0].activeTabId===betaState.activeTabId&&state.servers[0].ready&&await shell.evaluate(()=>document.body.dataset.shellBusy!=="true")?state:null;
  });
  assert.equal(removed.error,"");assert.equal(removed.servers.length,1);assert.equal(removed.servers[0].origin,b);
  const closed=await app.evaluate(({webContents},ids)=>ids.every(id=>!webContents.fromId(id)||webContents.fromId(id).isDestroyed()),restoredAlpha.map(g=>g.id));
  assert.equal(closed,true,"remove must complete only after every retired guest is destroyed");
  assert.ok((await guests()).every(g=>!g.url.startsWith(a)));
  assert.equal((await guestFor(b,1))[0].id,restoredBeta.id,"removal must keep the other server guest alive");
  const persisted=JSON.parse(await fs.readFile(path.join(profile,"multi-server-v1.json"),"utf8"));
  assert.deepEqual(persisted.servers.map(server=>server.origin),[b]);assert.equal(persisted.activeServerId,betaState.id);assert.deepEqual(persisted.retiredProfiles,[],"completed remove must include durable profile cleanup");
  console.log("PASS real Electron chooser, exact-origin TLS probes, same-host/different-port profiles, tab and dock-layout restore/close guards, scoped session invalidation, update action, local removal");
 }catch(error){console.error("Failed Electron smoke",error);if(fixtureMouse){await fixtureMouse.close().catch(()=>{});fixtureMouse=null;}if(app)try{app.process().kill();}catch{};throw error;}
 finally{if(fixtureMouse)await fixtureMouse.close().catch(error=>console.error("Native fixture mouse cleanup",error.message));if(app)await Promise.race([app.close().catch(()=>{}),new Promise(resolve=>setTimeout(()=>{try{app.process().kill();}catch{};resolve();},4000))]);for(const server of servers){server.closeAllConnections();await new Promise(resolve=>server.close(resolve));}await fs.rm(temp,{recursive:true,force:true}).catch(()=>{});clearTimeout(hardDeadline);}
}
run().then(()=>process.exit(0),error=>{console.error(error);process.exit(1);});
