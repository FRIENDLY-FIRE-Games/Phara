// Browser contract test for the actual standalone messenger bundle. The CI app
// server serves real assets while messenger endpoints use a deterministic fixture;
// backend M002 integration independently verifies PostgreSQL, capability and ACL.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { resolve, extname } from "node:path";
import { chromium } from "playwright-core";
const staticDist=process.env.PHARA_MESSENGER_STATIC_DIST;
const origin=staticDist?"https://messenger-fixture.test":process.env.PHARA_LOAD_URL;
if(process.env.GITHUB_ACTIONS!=="true"||(!staticDist&&origin!=="http://127.0.0.1:8081"))throw Error("messenger navigation requires isolated fixture");
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
const people=[{accountId:7,displayName:"Owner",handle:"owner"},{accountId:8,displayName:"Colleague",handle:"colleague"},{accountId:9,displayName:"Third",handle:"third"}];
const fixed={public:"00000000-0000-4000-8000-000000000001",voice:"00000000-0000-4000-8000-000000000002",private:"00000000-0000-4000-8000-000000000003",joinable:"00000000-0000-4000-8000-000000000004",remote:"00000000-0000-4000-8000-000000000005","dm-9":"00000000-0000-4000-8000-000000000009"};
const idFor=id=>fixed[id]??id;
const make=(id,name,kind="text",visibility="public",member=true)=>({id:idFor(id),name,description:"",emoji:"",kind,visibility,member,canManage:id!=="joinable",creatorId:id==="joinable"?8:7,version:1});
let channels=[make("public","General"),make("voice","Voice","voice"),make("private","Private","text","private"),make("joinable","Joinable", "text","public",false)];
let preferences={version:1,categories:[{id:"default-text",name:"Каналы",collapsed:false,channelIds:[fixed.public,fixed.private]},{id:"default-voice",name:"Голосовые",collapsed:false,channelIds:[fixed.voice]}],directOrder:[]};
let members=new Map([[fixed.private,[people[0]]]]),conflict=false,signedIn=true,next=1;
const requests=[];
const copy=value=>structuredClone(value);
function channel(id){return channels.find(c=>c.id===idFor(id));}
function addMembership(c){preferences.version++;if(c.kind==="direct")preferences.directOrder.push(c.id);else preferences.categories.find(cat=>cat.id===(c.kind==="voice"?"default-voice":"default-text")).channelIds.push(c.id);}
async function setup(context){
 await context.routeWebSocket("**/api/messenger/v1/ws",ws=>ws.onMessage(raw=>{const command=JSON.parse(String(raw));if(command.type==="subscribe")ws.send(JSON.stringify({type:"events",channelId:command.channelId,cursor:command.after,more:false,events:[]}));}));
 await context.route("**/*",async route=>{
  const u=new URL(route.request().url()),path=u.pathname,method=route.request().method();
  if(u.origin!==origin)return route.abort();
  if(path==="/api/emojis")return route.fulfill({json:{custom:[],categories:[],recent:[],tone:0}});
  if(path.startsWith("/api/messenger/v1/")){
   const rest=path.slice("/api/messenger/v1".length);const data=route.request().postDataJSON();requests.push({rest,method,account:route.request().headers()["x-phara-account"],data});
   const reply=(json,status=200)=>route.fulfill({status,json});
   if(!signedIn)return reply({error:"messenger-session"},401);
   if(rest==="/session")return reply({accountId:7,serverScope:"00000000-0000-4000-8000-000000000010",platformAdmin:false,capabilities:[]});
   assert.equal(route.request().headers()["x-phara-account"],"7");
   if(rest==="/channels"&&method==="GET")return reply({channels:copy(channels.filter(c=>u.searchParams.get("directory")==="public"?c.visibility==="public"&&c.name.toLowerCase().includes((u.searchParams.get("q")||"").toLowerCase()):c.member))});
   if(rest==="/channels"&&method==="POST"){const c={...make(crypto.randomUUID(),data.name,data.kind,data.visibility),...data};channels.push(c);members.set(c.id,[people[0]]);addMembership(c);return reply(c,201);}
   if(rest==="/navigation/preferences"&&method==="GET")return reply(copy(preferences));
   if(rest==="/navigation/preferences"&&method==="PUT"){
    if(conflict){conflict=false;channels.push(make("remote","Remote Added"));preferences.version++;preferences.categories[0].channelIds.push(fixed.remote);return reply({error:"version"},409);}
    assert.equal(data.version,preferences.version);preferences={...copy(data),version:data.version+1};return reply(preferences);
   }
   if(rest==="/people")return reply({people:people.filter(p=>(p.displayName+" "+p.handle).toLowerCase().includes((u.searchParams.get("q")||"").toLowerCase()))});
   const dm=/^\/direct\/(\d+)$/.exec(rest);if(dm&&method==="POST"){const peer=people.find(p=>p.accountId===Number(dm[1]));let c=channel("dm-"+peer.accountId);if(!c){c={...make("dm-"+peer.accountId,peer.displayName,"direct","direct"),peer,canManage:false};channels.push(c);addMembership(c);}return reply(c);}
   const join=/^\/channels\/([^/]+)\/join$/.exec(rest);if(join&&method==="POST"){const c=channel(join[1]);assert.equal(c.visibility,"public");if(!c.member){c.member=true;addMembership(c);}return reply(c);}
   const edit=/^\/channels\/([^/]+)$/.exec(rest);if(edit&&method==="PUT"){const c=channel(edit[1]);assert.equal(data.version,c.version);Object.assign(c,data,{version:c.version+1});return reply(c);}
      if(/^\/channels\/[^/]+\/messages$/.test(rest)&&method==="GET")return reply({messages:[],serverCursor:0,more:false});
   if(/^\/channels\/[^/]+\/events$/.test(rest)&&method==="GET")return reply({events:[],cursor:Number(u.searchParams.get("after")||0),more:false});
   const list=/^\/channels\/([^/]+)\/members$/.exec(rest);if(list&&method==="GET")return reply({people:members.get(list[1])??[people[0]]});
   const member=/^\/channels\/([^/]+)\/members\/(\d+)$/.exec(rest);if(member){const existing=members.get(member[1])??[],person=people.find(p=>p.accountId===Number(member[2]));if(method==="PUT"){assert.equal(channel(member[1]).visibility,"private");members.set(member[1],[...existing,person]);}else if(method==="DELETE")members.set(member[1],existing.filter(p=>p.accountId!==person.accountId));return route.fulfill({status:204});}
   throw Error(`Unexpected fixture request ${method} ${rest}`);
  }
  if(!staticDist)return route.continue();
  const name=path==="/messenger/"?"messenger/index.html":/^\/emoji-font\/\d+$/.test(path)?path.slice(1).replace("/","-")+".woff2":path.slice(1);
  if(!/^(?:messenger\/)?[\w.-]+$/.test(name))return route.abort();
  const types={".html":"text/html; charset=utf-8",".css":"text/css; charset=utf-8",".js":"text/javascript; charset=utf-8",".json":"application/json",".woff2":"font/woff2",".svg":"image/svg+xml"};
  try{return await route.fulfill({body:await readFile(resolve(staticDist,name)),contentType:types[extname(name)]||"application/octet-stream"});}catch{return route.fulfill({status:404,body:""});}
 });
}
const cat=(page,id)=>page.locator(`[data-category-id="${id}"]`);
const row=(page,id)=>page.locator(`[data-channel-id="${idFor(id)}"]`);
try{
 const ctx=await browser.newContext({viewport:{width:1280,height:850},serviceWorkers:"block"});await setup(ctx);const page=await ctx.newPage();const errors=[];page.on("pageerror",e=>errors.push(e.message));
 await page.goto(origin+"/messenger/");await page.locator("#messenger-shell:not([hidden])").waitFor({timeout:8000}).catch(async e=>{console.error("fixture launch status",await page.locator("#messenger-unavailable").textContent(),"pageerrors",errors,"requests",requests.map(r=>r.rest));throw e;});await row(page,"private").waitFor();assert.equal(await page.locator("#app-rail").count(),0);
 await page.locator("#messenger-directory").click();await page.locator("#messenger-lookup-query").fill("Joinable");await page.locator("#messenger-lookup-results").getByRole("button",{name:"Вступить в Joinable",exact:true}).click();await row(page,"joinable").waitFor();await page.locator("#messenger-shell:not([aria-busy])").waitFor();assert.equal(requests.filter(r=>r.rest===`/channels/${fixed.joinable}/join`).length,1);
 await page.locator("#messenger-create").click();const form=page.locator("#messenger-channel-form");await form.locator('[name="name"]').fill("Secret Project");await form.locator('[name="visibility"]').selectOption("private");await page.locator("#messenger-emoji-pick").click();const picker=page.locator(".phara-emoji-picker");await picker.locator(".emoji-search").fill("rocket");await picker.locator('[data-emoji-value="🚀"]').click();await form.getByRole("button",{name:"Сохранить"}).click();
 await page.locator(".messenger-row-select").filter({hasText:"Secret Project"}).waitFor();const created=channels.find(c=>c.name==="Secret Project");assert.ok(created);assert.equal(created.emoji,"🚀");await row(page,created.id).waitFor();
 await page.locator("#messenger-lookup-dialog[open]").waitFor();await page.locator("#messenger-lookup-query").fill("colleague");await page.locator("#messenger-lookup-results").getByRole("button",{name:"Добавить Colleague",exact:true}).click();await page.locator("#messenger-member-list").getByText("Colleague",{exact:true}).waitFor();assert.equal(members.get(created.id).length,2);await page.locator("#messenger-lookup-dialog [data-cancel]").click();
 await page.locator("#messenger-channel-edit").click();await form.locator('[name="name"]').fill("Secret Renamed");await form.getByRole("button",{name:"Сохранить"}).click();await page.locator("#messenger-channel-name").filter({hasText:"Secret Renamed"}).waitFor();
 await page.locator("#messenger-category-create").click();await page.locator('#messenger-category-form [name="name"]').fill("Проект");await page.locator('#messenger-category-form button[type="submit"]').click();await page.locator(".messenger-category-toggle").filter({hasText:"Проект"}).waitFor();await page.locator("#messenger-shell:not([aria-busy])").waitFor();
 for(let i=0;i<50&&!preferences.categories.some(c=>c.name==="Проект");i++)await new Promise(r=>setTimeout(r,20));const custom=preferences.categories.find(c=>c.name==="Проект").id;await row(page,created.id).locator(".messenger-row-actions").click();await page.locator("#messenger-order-actions select").selectOption(custom);await cat(page,custom).locator(`[data-channel-id="${created.id}"]`).waitFor();await page.locator("#messenger-shell:not([aria-busy])").waitFor();
 // Actual pointer drag: move channel back to another category via heading.
 const handle=row(page,created.id).locator(".messenger-drag"),target=cat(page,"default-text").locator(".messenger-category-heading");const a=await handle.boundingBox(),b=await target.boundingBox();await page.mouse.move(a.x+a.width/2,a.y+a.height/2);await page.mouse.down();await page.mouse.move(b.x+b.width/2,b.y+b.height/2,{steps:10});await page.mouse.up();await cat(page,"default-text").locator(`[data-channel-id="${created.id}"]`).waitFor();await page.locator("#messenger-shell:not([aria-busy])").waitFor();
 // Category keyboard reorder and collapse survive reload.
 await cat(page,custom).locator(".messenger-row-actions").click();await page.getByRole("button",{name:"Переместить выше",exact:true}).press("Enter");await page.waitForFunction(()=>document.querySelectorAll('#messenger-categories [data-category-id]')[1]?.textContent.includes('Проект'));await page.locator("#messenger-shell:not([aria-busy])").waitFor();
 await cat(page,custom).locator(".messenger-category-toggle").click();await page.waitForFunction(id=>document.querySelector(`[data-category-id="${id}"] .messenger-category-toggle`).getAttribute("aria-expanded")==="false",custom);await page.locator("#messenger-shell:not([aria-busy])").waitFor();
 await page.locator("#messenger-direct-create").click();await page.locator("#messenger-lookup-query").fill("third");await page.locator("#messenger-lookup-results").getByRole("button",{name:"Открыть диалог с Third",exact:true}).click();await page.locator(`#messenger-direct-list [data-channel-id="${fixed["dm-9"]}"]`).waitFor();assert.equal(await page.locator(`#messenger-categories [data-channel-id="${fixed["dm-9"]}"]`).count(),0);
 await page.reload();await page.locator(`#messenger-direct-list [data-channel-id="${fixed["dm-9"]}"]`).waitFor();assert.equal(await cat(page,custom).locator(".messenger-category-toggle").getAttribute("aria-expanded"),"false");
 conflict=true;await cat(page,custom).locator(".messenger-category-toggle").click();await row(page,"remote").waitFor();assert.equal(await page.locator("#messenger-feedback").textContent(),"Данные изменились на другом устройстве. Список обновлён.");
 await page.setViewportSize({width:390,height:844});await page.locator("#messenger-back").click();assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth),390);assert.equal(await page.locator("#messenger-sidebar").isVisible(),true);await row(page,"public").locator(".messenger-row-select").click();assert.equal(await page.locator("#messenger-sidebar").isVisible(),false);await page.locator("#messenger-back").click();assert.equal(await page.locator("#messenger-sidebar").isVisible(),true);
 signedIn=false;await page.locator("#messenger-refresh").click();await page.locator("#messenger-signin:not([hidden])").waitFor();assert.equal(await page.locator("#messenger-shell").isVisible(),false);assert.equal(await page.locator('[data-channel-id]').count(),0);assert.deepEqual(errors,[]);
 await ctx.close();console.log("PASS messenger actual browser assets: directory, private invite/emoji/edit, drag and keyboard category reorder, persisted DM, version conflict, 390px mobile, revoked session");
}finally{await browser.close();}
