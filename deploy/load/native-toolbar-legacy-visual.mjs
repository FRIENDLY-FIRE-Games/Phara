// Real shell HTML/CSS/JS with synthetic bridge state. The independent unread
// and width package retains the old startup/live menu UX until context work is
// separately accepted. No Electron/OS control or external network.
import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {resolve} from "node:path";

export async function nativeToolbarLegacyVisual(browser,mark,errors,root=process.cwd()){
 const origin="https://native-shell-fixture.test",native=await browser.newContext({viewport:{width:1280,height:780},serviceWorkers:"block"});
 try{
  await native.routeWebSocket("**/*",ws=>ws.close());
  await native.route("**/*",async route=>{const url=new URL(route.request().url());if(url.origin!==origin)return route.abort();const map={"/":"shell.html","/shell.css":"shell.css","/shell.js":"shell.js","/tab-width.js":"tab-width.js"};if(!map[url.pathname]||url.search||url.hash)return route.abort();return route.fulfill({body:await readFile(resolve(root,"clients/desktop",map[url.pathname])),contentType:url.pathname.endsWith(".js")?"text/javascript":url.pathname.endsWith(".css")?"text/css":"text/html"});});
  await native.addInitScript(()=>{
   const id="server",tab="space",ready={activeServerId:id,preferredTopTabWidth:120,theme:"dark",busy:false,servers:[{id,label:"Friendly Fire Games",origin:"https://example.invalid",ready:true,activeTabId:tab,tabs:[{id:tab,title:"Проект",emoji:"",unread:0},{id:"messenger",title:"Мессенджер",emoji:"",unread:5}],geometry:{groups:[{id:"primary",primary:true,activeTabId:tab,tabs:[tab,"messenger"]}],panes:[],splitters:[],primaryGroupId:"primary",collapsed:false}}]};
   let state=ready,listener;window.__actions=[];window.__rejectAdd=false;
   const publish=next=>{state=next;listener(state);};
   window.__showStartup=()=>publish({...ready,activeServerId:null,servers:[]});
   window.pharaDesktop={getState:async()=>state,onState:fn=>listener=fn,onDragInput(){},setPanelOpen:async(open)=>window.__actions.push(["panel",open]),probe:async(address)=>({token:"synthetic-probe",origin:address,name:"Friendly Fire Games"}),addServer:async(token,label)=>{window.__actions.push(["add",token,label]);publish({...state,busy:true});await new Promise(resolve=>window.__finishAdd=resolve);if(window.__rejectAdd){publish({...state,busy:false,error:"probe-expired"});throw Error("probe-expired");}publish({...ready,busy:false,error:""});return true;}};
  });
  const n=await native.newPage();n.on("pageerror",e=>errors.push(e.message));await n.goto(origin);await mark(n,"native-toolbar","#tab-strip .tab");assert.equal(await n.locator(".native-tab-unread:visible").textContent(),"5");assert.deepEqual(await n.locator("#tab-strip>.tab").evaluateAll(rows=>rows.map(row=>row.getBoundingClientRect().width)),[120,120]);
  await n.locator("#app-menu").click();await mark(n,"native-menu","#app-panel:not([hidden])");assert.equal(await n.locator("#restore-cache").isVisible(),true);assert.equal(await n.locator("#check-updates").isVisible(),true);await n.locator("#server-menu").click();await mark(n,"native-server","#server-panel:not([hidden])");assert.equal(await n.locator(".server-select small").textContent(),"https://example.invalid");await n.setViewportSize({width:620,height:680});await mark(n,"native-narrow","#server-panel:not([hidden])");await n.locator("#server-menu").click();await n.locator("#server-panel").waitFor({state:"hidden"});
  await n.evaluate(()=>{window.__showStartup();window.__actions=[];window.__rejectAdd=true;});await mark(n,"native-startup","#server-panel:not([hidden])");
  async function confirm(){await n.locator("#show-add").click();await n.locator("#address").fill("https://example.invalid");await n.locator("#probe").click();await n.locator("#confirm-form:not([hidden])").waitFor();await n.locator("#confirm").click();await n.waitForFunction(()=>typeof window.__finishAdd==="function");assert.equal(await n.locator("#server-panel").isVisible(),true);assert.ok(await n.evaluate(()=>!window.__actions.some(a=>a[0]==="panel"&&a[1]===false)));}
  async function finish(){await n.evaluate(()=>{const resolve=window.__finishAdd;delete window.__finishAdd;resolve();});await n.waitForFunction(()=>document.body.dataset.shellBusy==="false");}
  // Match actual runExclusive: busy notification precedes registration, and
  // failed acknowledgement must retain the chooser; close exactly on success.
  await confirm();await finish();assert.equal(await n.locator("#server-panel").isVisible(),true);assert.ok(await n.evaluate(()=>!window.__actions.some(a=>a[0]==="panel"&&a[1]===false)));
  await n.evaluate(()=>{window.__rejectAdd=false;window.__showStartup();});await confirm();await finish();assert.equal(await n.locator("#server-panel").isVisible(),false);assert.equal(await n.locator("#dock-canvas").isVisible(),true);assert.equal(await n.evaluate(()=>window.__actions.filter(a=>a[0]==="panel"&&a[1]===false).length),1);
  console.log("PASS native legacy startup chooser retains pending/failed ACK, closes exactly once after explicit successful ACK");
 }finally{await native.close();}
}
