"use strict";
const assert=require("node:assert/strict");
const URL="phara-context://menu/context-menu.html";
function contextFixture(app,shell,waitFor){
 const native=()=>shell.evaluate(async()=>Boolean((await window.pharaDesktop.getState()).contextMenus));
 const inspect=async(selector,text)=>app.evaluate(async({BrowserWindow},{selector,text,url})=>{const w=BrowserWindow.getAllWindows().find(w=>w.webContents.getURL()==="phara-shell://app/shell.html"),v=w?.contentView.children.find(v=>v.webContents?.getURL()===url);if(!v?.getVisible())return null;const p=await v.webContents.executeJavaScript(`(()=>{const e=[...document.querySelectorAll(${JSON.stringify(selector)})].find(e=>!${JSON.stringify(text||"")}||e.textContent.includes(${JSON.stringify(text||"")}));if(!e||!e.getClientRects().length||e.closest('[hidden]')||e.disabled)return null;const r=e.getBoundingClientRect(),x=Math.round(r.left+r.width/2),y=Math.round(r.top+r.height/2);return {x,y,text:e.textContent,hit:e.contains(document.elementFromPoint(x,y))};})()`);return p&&{...p,webContents:v.webContents.id,bounds:v.getBounds()};},{selector,text,url:URL});
 async function visible(selector,text){if(!await native()){let l=shell.locator(selector);if(text)l=l.filter({hasText:text});return l.first().isVisible();}return Boolean(await inspect(selector,text));}
 async function click(selector,text){if(!await native()){let l=shell.locator(selector);if(text)l=l.filter({hasText:text});await l.first().click();return;}const p=await waitFor(()=>inspect(selector,text));assert.ok(p.hit,"actual menu control hit-test");await app.evaluate(({webContents},p)=>{const c=webContents.fromId(p.webContents);for(const type of ["mouseDown","mouseUp"])c.sendInputEvent({type,x:p.x,y:p.y,button:"left",clickCount:1});},p);}
 async function escape(){if(!await native()){await shell.keyboard.press("Escape");return;}const p=await waitFor(()=>inspect("#context-popup"));await app.evaluate(({webContents},id)=>webContents.fromId(id).sendInputEvent({type:"keyDown",keyCode:"Escape"}),p.webContents);await waitFor(async()=>!await visible("#context-popup"));}
 async function screenshot(file){if(!await native()){await shell.screenshot({path:file});return;}const p=await waitFor(()=>inspect("#context-popup"));const data=await app.evaluate(async({webContents},id)=>(await webContents.fromId(id).capturePage()).toPNG().toString("base64"),p.webContents);await require("node:fs/promises").writeFile(file,Buffer.from(data,"base64"));}
 return {native,inspect,visible,click,escape,screenshot};
}
module.exports={contextFixture};
