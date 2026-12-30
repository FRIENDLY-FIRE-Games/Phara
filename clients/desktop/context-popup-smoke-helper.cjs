"use strict";
const assert=require("node:assert/strict");
const POPUP_URL="phara-shell://context/popup.html";
async function contextEval(app,script){return app.evaluate(async({BrowserWindow},{script,url})=>{const window=BrowserWindow.getAllWindows().find(w=>w.webContents.getURL()==="phara-shell://app/shell.html"),view=window?.contentView.children.find(v=>v.webContents?.getURL()===url&&v.getVisible());if(!view)return null;return {bounds:view.getBounds(),value:await view.webContents.executeJavaScript(script)};},{script,url:POPUP_URL});}
const wait=async(fn,label)=>{const end=Date.now()+10000;while(Date.now()<end){const result=await fn();if(result)return result;await new Promise(r=>setTimeout(r,60));}throw Error("context popup fixture timeout: "+label);};
function contextPopupFixture(app,nativeMouse=()=>null){
 function findScript(selector,text){return `(()=>{const e=[...document.querySelectorAll(${JSON.stringify(selector)})].find(n=>(${JSON.stringify(text??"")}===""||n.textContent.includes(${JSON.stringify(text??"")}))&&n.getClientRects().length&&!n.disabled);if(!e)return null;const r=e.getBoundingClientRect();return {x:r.x+r.width/2,y:r.y+r.height/2,text:e.textContent};})()`;}
 async function visible(selector,text){return Boolean((await contextEval(app,findScript(selector,text)))?.value);}
 async function locate(selector,text){return wait(async()=>{const result=await contextEval(app,findScript(selector,text));return result?.value?result:null;},selector);}
 async function click(selector,text){const {bounds,value}=await locate(selector,text),mouse=nativeMouse();assert.ok(value.x>=0&&value.x<bounds.width&&value.y>=0&&value.y<bounds.height);if(mouse){await mouse.move(bounds.x+value.x,bounds.y+value.y);await mouse.down();await mouse.up();return;}
  // Hidden/non-hosted fixture uses an explicit synthetic activation in the
  // exact local popup renderer, not OS hit-testing or a production guest.
  await app.evaluate(async({BrowserWindow},{url,selector,text})=>{const view=BrowserWindow.getAllWindows().find(w=>w.webContents.getURL()==="phara-shell://app/shell.html")?.contentView.children.find(v=>v.webContents?.getURL()===url&&v.getVisible());if(!view)throw Error("popup disappeared");return view.webContents.executeJavaScript(`(()=>{const e=[...document.querySelectorAll(${JSON.stringify(selector)})].find(n=>(!${JSON.stringify(text??"")}||n.textContent.includes(${JSON.stringify(text??"")}))&&n.getClientRects().length&&!n.disabled);if(!e)throw Error("popup control disappeared");e.click();return true;})()`,true);},{url:POPUP_URL,selector,text});}
 async function fill(selector,value){await locate(selector);await contextEval(app,`(()=>{const e=document.querySelector(${JSON.stringify(selector)});if(!e||!e.getClientRects().length||e.disabled)throw Error("input missing");e.focus();e.value=${JSON.stringify(value)};e.dispatchEvent(new Event("input",{bubbles:true}));return true;})()`);}
 async function text(selector,filter){return (await locate(selector,filter)).value.text;}
 async function escape(){await contextEval(app,`(()=>{window.dispatchEvent(new KeyboardEvent("keydown",{key:"Escape",bubbles:true,cancelable:true}));return true;})()`);await wait(async()=>!(await contextEval(app,"true")),"dismissed");}
 async function outside(){const result=await contextEval(app,`(()=>{const r=document.querySelector("#context-dialog").getBoundingClientRect();const x=innerWidth-2,y=innerHeight-2;return x>r.right||y>r.bottom?{x,y}:null;})()`);if(!result?.value)throw Error("no outside backdrop");const mouse=nativeMouse();if(mouse){await mouse.move(result.bounds.x+result.value.x,result.bounds.y+result.value.y);await mouse.down();await mouse.up();}else await contextEval(app,`(()=>{document.querySelector("#backdrop").click();return true;})()`);await wait(async()=>!(await contextEval(app,"true")),"outside dismissed");}
 return {visible,wait:locate,click,fill,text,escape,outside};
}
module.exports={contextPopupFixture};
