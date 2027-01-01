import {refreshMessengerUI} from "./messenger-add-menu-fixture.mjs";
// Actual optional Compose gateway: no mocked network/API, scoped fixture cookies.
import assert from "node:assert/strict";
import { chromium } from "playwright-core";
const origin=process.env.PHARA_MESSENGER_TEST_URL;
if(process.env.GITHUB_ACTIONS!=="true"||process.env.PHARA_PLATFORM_COMPOSE_FIXTURE!=="1"||origin!=="http://127.0.0.1:19081")throw Error("messenger gateway test requires disposable Compose fixture");
const tokens=[process.env.PHARA_MESSENGER_OWNER_TOKEN,process.env.PHARA_MESSENGER_PEER_TOKEN,process.env.PHARA_MESSENGER_THIRD_TOKEN];assert.ok(tokens.every(token=>typeof token==="string"&&/^[A-Za-z0-9_-]{43}$/.test(token)));
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
const errors=[];
async function open(token,viewport={width:1280,height:850},launcher=false){
 const ctx=await browser.newContext({viewport,serviceWorkers:"block"});await ctx.addCookies([{name:"phara_session",value:token,url:origin,httpOnly:true,sameSite:"Strict"}]);
 const page=await ctx.newPage();page.on("pageerror",e=>errors.push(e.message));const identity=await page.request.get(origin+"/api/messenger/v1/session");assert.equal(identity.status(),200);const session=await identity.json();assert.ok(Number.isSafeInteger(session.accountId));
 if(launcher){
  // Handle the response waiter immediately. If navigation/visibility fails
  // first, browser cleanup must not mask that original failure with a late
  // unhandled "target closed" rejection.
  const observed=[],paths=new Set(["/","/api/auth/session","/api/platform/services","/api/messenger/v1/session"]);
  const observe=response=>{const url=new URL(response.url());if(url.origin===origin&&paths.has(url.pathname))observed.push({path:url.pathname,status:response.status(),bound:response.request().headers()["x-phara-account"]===String(session.accountId)});};
  page.on("response",observe);
  const checked=page.waitForResponse(r=>r.url()===origin+"/api/platform/services"&&r.ok()).then(response=>({response}),error=>({error}));
  let phase="navigate launcher";
  try{
   await page.goto(origin+"/?service=launcher");phase="visible launcher";await page.locator("#service-launcher:not([hidden])").waitFor();
   phase="successful registry response";const result=await checked;if(result.error)throw result.error;
   assert.equal(result.response.request().headers()["x-phara-account"],String(session.accountId));
   phase="launcher layout";assert.equal(await page.locator("#app-rail").isVisible(),false);
   phase="enabled messenger tile";await page.waitForFunction(()=>!document.querySelector('[data-service="messenger"]').disabled);
   phase="navigate messenger";await page.locator('[data-service="messenger"]').click();await page.waitForURL(origin+"/messenger/");
  }catch(error){
   // Diagnostics contain only fixed fixture paths/statuses and visibility
   // booleans. Never print cookies, account values, response bodies or tokens.
   let diagnostic,deadline;
   if(!page.isClosed())try{diagnostic=await Promise.race([page.evaluate(()=>{const shown=id=>{const node=document.getElementById(id);return !!node&&!node.hidden;};return {ready:document.readyState,account:shown("account"),launcher:shown("service-launcher"),boot:shown("boot-shell"),retry:shown("boot-retry"),login:shown("login"),messengerDisabled:document.querySelector('[data-service="messenger"]')?.disabled??null};}),new Promise(resolve=>deadline=setTimeout(()=>resolve({unavailable:true}),1000))]);}catch{diagnostic={unavailable:true};}finally{clearTimeout(deadline);}
   console.error("Compose launcher failure",{phase,observed:observed.slice(-20),diagnostic:diagnostic??{closed:true}});
   throw error;
  }finally{page.off("response",observe);}
 }else await page.goto(origin+"/messenger/");
 await page.locator("#messenger-shell:not([hidden]):not([aria-busy])").waitFor();return {ctx,page,session};
}
const route="/api/messenger/v1";
const row=(page,id)=>page.locator(`[data-channel-id="${id}"]`);
async function api(actor,path,method="GET",data){return actor.page.request.fetch(origin+route+path,{method,headers:{Origin:origin,"X-Phara-Account":String(actor.session.accountId)},data});}
async function get(actor,path){const response=await api(actor,path);assert.equal(response.status(),200,path);return response.json();}
async function channelByName(actor,name){const list=await get(actor,"/channels");return list.channels.find(c=>c.name===name);}
async function create(actor,name,visibility,kind="text",emoji){
 const page=actor.page;await page.locator("#messenger-channel-add").click();await page.locator("#messenger-create").click();const form=page.locator("#messenger-channel-form");await form.locator('[name="name"]').fill(name);await form.locator('[name="kind"]').selectOption(kind);await form.locator('[name="visibility"]').selectOption(visibility);
 if(emoji){await page.locator("#messenger-emoji-pick").click();const picker=page.locator(".phara-emoji-picker");await picker.locator(".emoji-search").fill("rocket");await picker.locator('[data-emoji-value="🚀"]').click();}
 await form.getByRole("button",{name:"Сохранить"}).click();await page.locator("#messenger-channel-name").filter({hasText:name}).waitFor();await page.locator("#messenger-shell:not([aria-busy])").waitFor();const c=await channelByName(actor,name);assert.ok(c);assert.equal(c.visibility,visibility);assert.equal(c.kind,kind);assert.equal(c.emoji,emoji||"");return c;
}
async function refresh(actor,id){const p=actor.page;await refreshMessengerUI(p);if(id)await row(p,id).waitFor();await p.locator("#messenger-shell:not([aria-busy])").waitFor();}
try{
 const owner=await open(tokens[0],undefined,true),peer=await open(tokens[1]),third=await open(tokens[2]);assert.equal(new Set([owner.session.accountId,peer.session.accountId,third.session.accountId]).size,3);
 const pub=await create(owner,"Gateway public","public","text","🚀");const voice=await create(owner,"Gateway voice","public","voice");const secret=await create(owner,"Gateway private","private");await owner.page.locator("#messenger-lookup-dialog[open]").waitFor();
 // Neither directory nor membership API may expose the private channel before invite.
 const catalog=await get(peer,"/channels?directory=public&q=Gateway");assert.ok(catalog.channels.some(c=>c.id===pub.id));assert.ok(catalog.channels.some(c=>c.id===voice.id));assert.ok(!catalog.channels.some(c=>c.id===secret.id));assert.equal((await api(peer,`/channels/${secret.id}/members`)).status(),404);
 await peer.page.locator("#messenger-channel-add").click();await peer.page.locator("#messenger-directory").click();await peer.page.locator("#messenger-lookup-query").fill("Gateway public");await peer.page.locator("#messenger-lookup-results").getByRole("button",{name:"Вступить в Gateway public",exact:true}).click();await row(peer.page,pub.id).waitFor();await peer.page.locator("#messenger-shell:not([aria-busy])").waitFor();assert.equal((await channelByName(peer,"Gateway public")).member,true);
 // Owner explicitly adds the selected employee; separate third remains excluded.
 await owner.page.locator("#messenger-lookup-query").fill("Compose Peer");await owner.page.locator("#messenger-lookup-results").getByRole("button",{name:"Добавить Compose Peer",exact:true}).click();await owner.page.locator("#messenger-member-list").getByText("Compose Peer",{exact:true}).waitFor();await owner.page.locator("#messenger-lookup-dialog [data-cancel]").click();
 await refresh(peer,secret.id);assert.equal((await channelByName(peer,"Gateway private")).member,true);assert.equal((await api(third,`/channels/${secret.id}/members`)).status(),404);assert.ok(!(await get(third,"/channels")).channels.some(c=>c.id===secret.id));assert.equal((await api(peer,`/channels/${secret.id}/members/${third.session.accountId}`,"PUT",{})).status(),403);
 // Persist category customization against real PostgreSQL, including a new
 // membership's version increment. No stale preference writes or mock state.
 await owner.page.locator("#messenger-channel-add").click();await owner.page.locator("#messenger-category-create").click();await owner.page.locator('#messenger-category-form [name="name"]').fill("Gateway project");await Promise.all([owner.page.waitForResponse(r=>r.url().endsWith("/navigation/preferences")&&r.request().method()==="PUT"&&r.ok()),owner.page.locator('#messenger-category-form button[type="submit"]').click()]);await owner.page.locator('.messenger-category-toggle').filter({hasText:"Gateway project"}).waitFor();await owner.page.locator("#messenger-shell:not([aria-busy])").waitFor();
 const categories=await get(owner,"/navigation/preferences");const category=categories.categories.find(c=>c.name==="Gateway project");assert.ok(category);await row(owner.page,secret.id).locator(".messenger-row-actions").click();await Promise.all([owner.page.waitForResponse(r=>r.url().endsWith("/navigation/preferences")&&r.request().method()==="PUT"&&r.ok()),owner.page.locator("#messenger-order-actions select").selectOption(category.id)]);await owner.page.locator(`[data-category-id="${category.id}"] [data-channel-id="${secret.id}"]`).waitFor();await owner.page.locator("#messenger-shell:not([aria-busy])").waitFor();
 await owner.page.reload();await owner.page.locator(`[data-category-id="${category.id}"] [data-channel-id="${secret.id}"]`).waitFor();await owner.page.locator("#messenger-shell:not([aria-busy])").waitFor();assert.ok((await get(owner,"/navigation/preferences")).categories.find(c=>c.id===category.id).channelIds.includes(secret.id));
 // Stable two-person DM; no third-person access and no category mixing.
 await peer.page.locator("#messenger-direct-create").click();await peer.page.locator("#messenger-lookup-query").fill("Compose Owner");await peer.page.locator("#messenger-lookup-results").getByRole("button",{name:"Открыть диалог с Compose Owner",exact:true}).click();await peer.page.locator('#messenger-direct-list [data-channel-id]').first().waitFor();await peer.page.locator("#messenger-shell:not([aria-busy])").waitFor();const dm=(await get(peer,"/channels")).channels.find(c=>c.kind==="direct"&&c.peer?.accountId===owner.session.accountId);assert.ok(dm);
 const duplicate=await api(owner,`/direct/${peer.session.accountId}`,"POST",{});assert.equal(duplicate.status(),200);assert.equal((await duplicate.json()).id,dm.id);await refresh(owner,dm.id);assert.equal(await owner.page.locator(`#messenger-categories [data-channel-id="${dm.id}"]`).count(),0);assert.equal((await api(third,`/channels/${dm.id}/members`)).status(),404);
 await peer.page.setViewportSize({width:390,height:844});await peer.page.locator("#messenger-back").click();assert.equal(await peer.page.evaluate(()=>document.documentElement.scrollWidth),390);await row(peer.page,secret.id).locator(".messenger-row-select").click();assert.equal(await peer.page.locator("#messenger-sidebar").isVisible(),false);await peer.page.locator("#messenger-back").click();assert.equal(await peer.page.locator("#messenger-sidebar").isVisible(),true);
 // Touch drag uses the same pointer-capture model as desktop. Emulate an
 // actual touchscreen, not synthetic DOM event dispatch.
 const cdp=await peer.ctx.newCDPSession(peer.page);await cdp.send("Emulation.setTouchEmulationEnabled",{enabled:true,maxTouchPoints:1});
 const voiceGrip=row(peer.page,secret.id).locator(".messenger-row-select"),textHead=row(peer.page,pub.id).locator(".messenger-row-select");await voiceGrip.scrollIntoViewIfNeeded();const gripBox=await voiceGrip.boundingBox(),headBox=await textHead.boundingBox();assert.ok(gripBox&&headBox);
 const start={x:gripBox.x+gripBox.width/2,y:gripBox.y+gripBox.height/2},end={x:headBox.x+headBox.width/2,y:headBox.y+headBox.height/4};
 await cdp.send("Input.dispatchTouchEvent",{type:"touchStart",touchPoints:[start]});await peer.page.locator("[data-drag-preview]").waitFor();for(let i=1;i<=8;i++)await cdp.send("Input.dispatchTouchEvent",{type:"touchMove",touchPoints:[{x:start.x+(end.x-start.x)*i/8,y:start.y+(end.y-start.y)*i/8}]});await peer.page.locator('[data-drag-indicator="line"]').waitFor();await cdp.send("Input.dispatchTouchEvent",{type:"touchEnd",touchPoints:[]});
 await peer.page.waitForFunction(({a,b})=>{const ids=[...document.querySelectorAll("#messenger-categories [data-channel-id]")].map(x=>x.dataset.channelId);return ids.indexOf(a)<ids.indexOf(b);},{a:secret.id,b:pub.id});await peer.page.locator("#messenger-shell:not([aria-busy])").waitFor();assert.ok((await get(peer,"/navigation/preferences")).categories.find(c=>c.id==="default-text").channelIds.indexOf(secret.id)<(await get(peer,"/navigation/preferences")).categories.find(c=>c.id==="default-text").channelIds.indexOf(pub.id));await cdp.detach();
 // Revoke peer from private channel, then refresh visible UI. A stale browser
 // cannot preserve the channel, membership list, or read its member endpoint.
 assert.equal((await api(owner,`/channels/${secret.id}/members/${peer.session.accountId}`,"DELETE")).status(),204);await refreshMessengerUI(peer.page);await row(peer.page,secret.id).waitFor({state:"detached"});assert.equal((await api(peer,`/channels/${secret.id}/members`)).status(),404);
 // Swapping the cookie in another tab cannot issue mutations as a new actor.
 await owner.ctx.addCookies([{name:"phara_session",value:tokens[1],url:origin,httpOnly:true,sameSite:"Strict"}]);assert.equal((await api(owner,"/channels")).status(),401);await refreshMessengerUI(owner.page);await owner.page.locator("#messenger-signin:not([hidden])").waitFor();assert.equal(await owner.page.locator("[data-channel-id]").count(),0);assert.deepEqual(errors,[]);
 console.log("PASS real Compose gateway + identity/provisioned database: public join, private ACL/invite/revoke, emoji, categories persistence, stable DM, mobile and account swap");
}finally{await browser.close();}
