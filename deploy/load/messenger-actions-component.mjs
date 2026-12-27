// Standalone F action component browser acceptance, mocked API via real bound
// MessengerAPI. This is not the integrated chat/thread test or a live server.
import assert from "node:assert/strict";
import {createRequire} from "node:module";
import {readFile} from "node:fs/promises";
import {fileURLToPath} from "node:url";
import {chromium} from "playwright-core";
if(process.env.GITHUB_ACTIONS!=="true"&&process.env.PHARA_LOCAL_SYNTHETIC!=="1")throw Error("explicit isolated fixture required");
const requireWeb=createRequire(new URL("../../web/package.json",import.meta.url));
const {build}=requireWeb("esbuild");
const css=await readFile(new URL("../../web/src/messenger/message-actions.css",import.meta.url),"utf8");
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const channel=id(1),target=id(2),target2=id(3),denied=id(4),scope=id(5),mid=id(6),source=id(7);
const origin="https://messenger-action-fixture.test";
const fixture=`
import {setupMessageActions} from "./message-actions.ts";
import {MessengerAPI} from "./api.ts";
(async()=>{
 const api=new MessengerAPI(),session=await api.session(),c=${JSON.stringify(channel)},mid=${JSON.stringify(mid)};
 const channels=[{id:c,name:"Main"},{id:${JSON.stringify(target)},name:"Destination A"},{id:${JSON.stringify(target2)},name:"Destination B"},{id:${JSON.stringify(denied)},name:"Forbidden",member:false}].map(x=>({kind:"text",visibility:"public",description:"",emoji:"",creatorId:7,version:1,canManage:true,member:true,...x}));
 const message={id:mid,channelId:c,messageSeq:2,authorId:8,createdAt:"2026-01-01T10:00:00Z",version:3,schemaVersion:1,body:{type:"doc",content:[{type:"paragraph",content:[{type:"text",text:"A🦑B"}]}]},plainText:"A🦑B"};
 const log=[];const row=document.querySelector("article"),body=document.querySelector(".messenger-message-body");
 const a=setupMessageActions({request:(...args)=>api.requestJSON(...args),channel:()=>channels[0],channels:()=>channels,session:()=>session,people:()=>new Map([[8,{accountId:8,displayName:"Colleague",handle:"colleague"}]]),
 quoteRange:(_,range,text)=>({start:[...text.slice(0,range.startOffset)].length,end:[...text.slice(0,range.endOffset)].length}),
 onReference:(ref,dst)=>log.push({type:"reference",ref,dst}),onForward:(ref,dsts)=>log.push({type:"forward",ref,dsts}),onThread:root=>log.push({type:"thread",root}),onJump:(c,m)=>log.push({type:"jump",c,m}),onMutation:(ids,action)=>log.push({type:"mutation",ids,action}),onContextInvalidated:()=>log.push({type:"invalidation"}),onError:e=>{log.push({type:"error",status:e?.status});return false},note:text=>log.push({type:"note",text})});
 document.querySelector("main").prepend(a.pinsElement);a.attachRow(row,message,body);a.syncVisible([mid],true);
 window.fixture={a,session,log,mid,body,select(){const n=body.firstChild,r=document.createRange();r.setStart(n,1);r.setEnd(n,3);const s=getSelection();s.removeAllRanges();s.addRange(r);},revoke(rev){a.contextChanged(rev);},offline(){a.syncVisible([mid],false);}};
})();
`;
const bundle=await build({stdin:{contents:fixture,resolveDir:fileURLToPath(new URL("../../web/src/messenger/",import.meta.url)),sourcefile:"fixture.ts",loader:"ts"},bundle:true,format:"iife",write:false,platform:"browser"});
const js=bundle.outputFiles[0].text;
let revision=1,visible=true,pinned=true,hold=false;const requests=[];
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
try{
 const ctx=await browser.newContext({viewport:{width:1000,height:700},serviceWorkers:"block"}),page=await ctx.newPage(),errors=[];
 page.on("pageerror",e=>errors.push(e.message));
 await ctx.route("**/*",async route=>{
  const u=new URL(route.request().url()),method=route.request().method();
  if(u.origin!==origin)return route.abort();
  if(u.pathname==="/")return route.fulfill({contentType:"text/html",body:`<!doctype html><meta charset="utf-8"><style>:root{--surface:#202328;--raised:#34383e;--edge:#454950;--ink:#f4f1ed;--muted:#a3a6ac;--accent:#ff8c43;--accent-hover:#ffa466;--accent-soft:#382d26;--action-ink:#111}body{background:#17191d;color:var(--ink);font:16px sans-serif}main{max-width:720px;margin:auto}article{padding:10px;position:relative}.messenger-message-body{padding:10px;user-select:text}button{font:inherit;color:inherit} ${css}</style><main><article tabindex="0"><div><div class="messenger-message-body">A🦑B</div></div></article></main><script src="/fixture.js"></script>`});
  if(u.pathname==="/fixture.js")return route.fulfill({contentType:"text/javascript",body:js});
  const rest=u.pathname.replace("/api/messenger/v1","");
  if(rest==="/session")return route.fulfill({json:{accountId:7,serverScope:scope,platformAdmin:false,capabilities:[]}});
  assert.equal(route.request().headers()["x-phara-account"],"7");
  requests.push({rest,method,query:u.search});
  if(rest===`/channels/${channel}/message-contexts`){
   assert.equal(u.searchParams.get("ids"),mid);const response={revision,contexts:[{messageId:mid,threadCount:2,reference:visible?{kind:"quote",messageId:source,channelId:target,channelName:"Source channel",authorId:8,version:1,text:"Protected squid"}:{unavailable:true}}]};
   if(hold)await new Promise(r=>setTimeout(r,350));try{return await route.fulfill({json:response});}catch{return;}
  }
  if(rest===`/channels/${channel}/pins`)return route.fulfill({json:{pins:pinned?[{message:{id:mid,channelId:channel,plainText:"Pinned message",body:null},pinnedAt:"2026-01-01T10:00:00Z",pinnedBy:7}]:[]}});
  if(rest===`/channels/${channel}/pins/${mid}`){pinned=method==="PUT";return route.fulfill({status:204});}
  if(rest===`/channels/${channel}/messages/${mid}/hide`&&method==="POST")return route.fulfill({status:204});
  if(rest===`/channels/${channel}/messages/${mid}`&&method==="DELETE"){assert.equal(u.searchParams.get("version"),"3");return route.fulfill({status:204});}
  return route.fulfill({status:404,json:{error:"not-found"}});
 });
 await page.goto(origin);await page.waitForFunction(()=>window.fixture);
 const row=page.locator("article"),body=page.locator(".messenger-message-body"),menu=page.getByRole("menu");
 await page.getByText("Protected squid",{exact:true}).waitFor();await page.getByText("Pinned message",{exact:true}).waitFor();await page.getByRole("button",{name:"Обсуждение (2)"}).click();
 assert.ok(await page.evaluate(()=>fixture.log.some(x=>x.type==="thread")));
 await body.click({button:"right"});await menu.waitFor();assert.equal(await menu.getByRole("menuitem",{name:"Удалить для всех"}).count(),0);
 await page.keyboard.press("ArrowDown");await page.keyboard.press("Escape");await menu.waitFor({state:"detached"});
 await row.focus();await page.evaluate(()=>fixture.select());await page.keyboard.press("Shift+F10");await menu.getByRole("menuitem",{name:"Ответить с цитатой"}).click();
 const quoted=await page.evaluate(()=>fixture.log.findLast(x=>x.type==="reference"));assert.deepEqual(quoted.ref.quote,{start:1,end:2});assert.equal(quoted.ref.version,3);
 await body.click({button:"right"});await menu.getByRole("menuitem",{name:"Ответить в другом канале"}).click();let dialog=page.getByRole("dialog");await dialog.getByText("Destination A").waitFor();assert.equal(await dialog.getByText("Forbidden").count(),0);await dialog.getByText("Destination A").click();await dialog.getByRole("button",{name:"Ответить",exact:true}).click();
 assert.equal(await page.evaluate(()=>fixture.log.findLast(x=>x.type==="reference").dst),target);
 await body.click({button:"right"});await menu.getByRole("menuitem",{name:"Переслать"}).click();dialog=page.getByRole("dialog");await dialog.getByText("Destination A").click();await dialog.getByText("Destination B").click();await dialog.getByRole("button",{name:"Переслать",exact:true}).click();
 assert.deepEqual(await page.evaluate(()=>fixture.log.findLast(x=>x.type==="forward").dsts),[target,target2]);
 await body.click({button:"right"});await menu.getByRole("menuitem",{name:"Снять закрепление"}).click();await page.locator(".messenger-pins-strip").waitFor({state:"hidden"});assert.ok(requests.some(r=>r.method==="DELETE"&&r.rest.includes("/pins/")));
 await body.click({button:"right"});await menu.getByRole("menuitem",{name:"Закрепить",exact:true}).click();await page.getByText("Pinned message",{exact:true}).waitFor();
 // Simulate a delayed source-context refresh, then a revocation. Scoped
 // clear must happen synchronously, even while the response is delayed.
 hold=true;await page.evaluate(()=>fixture.a.refreshContext([fixture.mid]));await page.waitForTimeout(70);
 revision=2;visible=false;await page.evaluate(()=>fixture.revoke(2));assert.equal(await page.getByText("Protected squid",{exact:true}).count(),0);
 await page.getByText("Исходное сообщение недоступно",{exact:true}).waitFor();await page.waitForTimeout(400);assert.equal(await page.getByText("Protected squid",{exact:true}).count(),0);
 hold=false;await page.evaluate(()=>fixture.session.platformAdmin=true);
 await body.click({button:"right"});await menu.getByRole("menuitem",{name:"Удалить для всех"}).click();dialog=page.getByRole("dialog");await dialog.getByRole("button",{name:"Отмена"}).click();assert.equal(requests.filter(r=>r.method==="DELETE"&&r.rest.includes("/messages/")).length,0);
 await body.click({button:"right"});await menu.getByRole("menuitem",{name:"Удалить для всех"}).click();await page.getByRole("dialog").getByRole("button",{name:"Удалить для всех"}).click();await page.waitForFunction(()=>fixture.log.some(x=>x.type==="mutation"&&x.action==="delete"));
 await body.click({button:"right"});await menu.getByRole("menuitem",{name:"Скрыть для себя"}).click();await page.getByRole("dialog").getByRole("button",{name:"Скрыть",exact:true}).click();await page.waitForFunction(()=>fixture.log.some(x=>x.type==="mutation"&&x.action==="hide"));
 await page.setViewportSize({width:390,height:844});await body.dispatchEvent("pointerdown",{pointerType:"touch",clientX:80,clientY:120});await menu.waitFor();assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth),390);await body.dispatchEvent("pointerup",{pointerType:"touch"});
 await page.evaluate(()=>fixture.offline());assert.equal(await menu.count(),0);assert.equal(await page.getByText("Исходное сообщение недоступно",{exact:true}).count(),0);
 assert.deepEqual(errors,[]);console.log("PASS F component: right click, keyboard Unicode quote, member-only cross-channel targets, explicit forward targets, pins, immediate source revocation and stale response discard, admin confirm/cancel, personal hide, touch long press/clear");
}finally{await browser.close();}
