import assert from "node:assert/strict";
const width=locator=>locator.boundingBox().then(box=>{assert.ok(box);return box.width;});
async function dragLive(page,handle,pane,delta,other){
 await handle.waitFor();const before=await width(pane),beforeOther=await width(other),box=await handle.boundingBox();assert.ok(box);const x=box.x+box.width/2,y=box.y+Math.min(50,box.height/2);
 await page.locator(".messenger-chat-main .messenger-message-editor").focus();const stable=await page.evaluateHandle(()=>({focused:document.activeElement,main:document.querySelector(".messenger-chat-main"),editor:document.querySelector(".messenger-chat-main .messenger-message-editor"),timeline:document.querySelector(".messenger-chat-main .messenger-timeline"),thread:document.querySelector(".messenger-thread-panel .messenger-message-editor")}));
 await page.mouse.move(x,y);await page.mouse.down();try{await page.mouse.move(x+delta,y,{steps:5});await page.waitForFunction(()=>document.body.dataset.paneResizing==="true");
  const during=await width(pane),duringOther=await width(other);assert.ok(Math.abs(during-before)>=30,`live pane width ${before} -> ${during}`);assert.ok(Math.abs(duringOther-beforeOther)>=30,`live other width ${beforeOther} -> ${duringOther}`);
  assert.ok(await stable.evaluate(nodes=>nodes.focused===document.activeElement&&nodes.main?.isConnected&&nodes.editor?.isConnected&&(!nodes.thread||nodes.thread.isConnected)&&(!nodes.timeline||nodes.timeline.isConnected)),"mounted editors/timeline and active input focus remain while mouse is still down");
  assert.equal(await other.isVisible(),true);assert.equal(await pane.isVisible(),true);assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth===innerWidth));console.log(`live pointer held: ${before} -> ${during}, adjacent ${beforeOther} -> ${duringOther}`);
 }finally{await page.mouse.up();await stable.dispose();}return width(pane);
}
export async function verifyPaneResize(page,scope,owner){
 const left=page.locator(".messenger-pane-resize-left"),sidebar=page.locator("#messenger-sidebar"),main=page.locator(".messenger-chat-main"),info=page.locator("#messenger-channel-panel"),right=page.locator(".messenger-channel-workspace>.messenger-pane-resize-right");
 const key=`phara:messenger:panes:${scope}:${owner}`,otherKey=`phara:messenger:panes:${scope}:${owner+1}`;
 await page.evaluate(({key,otherKey})=>{localStorage.removeItem(key);localStorage.setItem(otherKey,JSON.stringify({left:196,right:222}));},{key,otherKey});
 assert.ok(await width(sidebar)>=230);const changedLeft=await dragLive(page,left,sidebar,96,main);assert.ok(changedLeft>=320);
 await page.locator("#messenger-channel-info").click();await info.waitFor();const changedRight=await dragLive(page,right,info,-72,main);assert.ok(changedRight>=420);
 const prior=await width(info);await right.focus();await right.press("ArrowRight");assert.ok(await width(info)<prior);await right.press("End");const max=Number(await right.getAttribute("aria-valuemax"));assert.equal(Math.round(await width(info)),max);assert.ok(await width(main)>=295);await right.press("Home");assert.equal(Math.round(await width(info)),220);
 await right.press("ArrowLeft");const savedRight=await width(info);await page.locator("#messenger-channel-panel-close").click();await info.waitFor({state:"hidden"});
 const storage=await page.evaluate(({key,otherKey})=>({ours:JSON.parse(localStorage.getItem(key)),other:JSON.parse(localStorage.getItem(otherKey))}),{key,otherKey});assert.deepEqual(storage.ours,{left:Math.round(changedLeft),right:Math.round(savedRight)});assert.deepEqual(storage.other,{left:196,right:222});
 await page.reload();await main.locator('.messenger-message-editor[contenteditable="true"]').waitFor();assert.equal(Math.round(await width(sidebar)),Math.round(changedLeft));await page.locator("#messenger-channel-info").click();await info.waitFor();assert.equal(Math.round(await width(info)),Math.round(savedRight));await page.locator("#messenger-channel-panel-close").click();
}
export async function verifyThreadResize(page){const thread=page.locator(".messenger-thread-panel"),main=page.locator(".messenger-chat-main"),handle=page.locator(".messenger-chat-host>.messenger-pane-resize-right");await thread.locator('.messenger-message-editor[contenteditable="true"]').waitFor();const changed=await dragLive(page,handle,thread,-90,main);assert.ok(changed>290);}
