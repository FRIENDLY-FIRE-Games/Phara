// Actual compiled standalone messenger UI, deterministic synthetic API+WS fixture.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { resolve, extname } from "node:path";
import { chromium } from "playwright-core";
const staticDist=process.env.PHARA_MESSENGER_STATIC_DIST,origin=staticDist?"https://messenger-chat-fixture.test":process.env.PHARA_LOAD_URL;
if(process.env.GITHUB_ACTIONS!=="true"||(!staticDist&&origin!=="http://127.0.0.1:8081"))throw Error("chat browser requires isolated fixture");
const channel="00000000-0000-4000-8000-000000000101",other="00000000-0000-4000-8000-000000000102",scope="00000000-0000-4000-8000-000000000103";
let accessible=true;
const people=[{accountId:7,displayName:"Owner",handle:"owner"},{accountId:8,displayName:"Colleague",handle:"colleague"}];
const makeChannel=(id,name)=>({id,name,kind:"text",visibility:"public",description:"",emoji:"",creatorId:7,version:1,canManage:true,member:true});
const channels=[makeChannel(channel,"Chat fixture"),makeChannel(other,"Other fixture")];
const body=text=>({type:"doc",content:[{type:"paragraph",content:[{type:"text",text}]}]});
const stores=new Map([[channel,[]],[other,[]]]),events=new Map([[channel,[]],[other,[]]]),byClient=new Map(),posts=[],acks=[],subscriptions=[];let sockets=[],injectRace=true,ambiguity=true;
function textOf(node){return node.type==="text"?node.text:node.type==="userMention"?"@"+node.attrs.handleSnapshot:node.type==="hardBreak"?"\n":(node.content??[]).map(textOf).join("");}
function add(id,author,document,clientMessageId){const list=stores.get(id),seq=list.length+1;const message={id:crypto.randomUUID(),channelId:id,messageSeq:seq,authorId:author,...(clientMessageId?{clientMessageId}:{}),createdAt:new Date(Date.UTC(2026,0,1,10,0,seq*20)).toISOString(),version:1,schemaVersion:1,body:document,plainText:textOf(document)};list.push(message);events.get(id).push({eventSeq:seq,type:"message.created",message});return message;}
for(let i=1;i<=130;i++)add(channel,i%3===0?7:8,body(`History message ${i}`));
function broadcast(id){for(const s of sockets.filter(s=>s.id===id&&!s.closed)){const batch=events.get(id).filter(e=>e.eventSeq>s.after);s.after=stores.get(id).length;try{s.ws.send(JSON.stringify({type:"events",channelId:id,cursor:s.after,more:false,events:batch}));}catch{}}}
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
try{
 const ctx=await browser.newContext({viewport:{width:1280,height:850},serviceWorkers:"block"});const page=await ctx.newPage();const errors=[];page.on("pageerror",e=>errors.push(e.message));
 await ctx.routeWebSocket("**/api/messenger/v1/ws",ws=>{
  const state={ws,id:"",after:0,closed:false};sockets.push(state);ws.onClose(()=>state.closed=true);
  ws.onMessage(raw=>{const cmd=JSON.parse(String(raw));if(cmd.type==="subscribe"){
   assert.equal(cmd.version,1);assert.equal(cmd.accountId,7);subscriptions.push(cmd);state.id=cmd.channelId;state.after=cmd.after;
   if(injectRace&&state.id===channel){injectRace=false;add(channel,8,body("Snapshot race message"));}broadcast(state.id);
  }else if(cmd.type==="ack"){assert.equal(cmd.channelId,state.id);assert.ok(cmd.cursor<=state.after);acks.push(cmd);}});
 });
 await ctx.route("**/*",async route=>{
  const url=new URL(route.request().url()),path=url.pathname,method=route.request().method();if(url.origin!==origin)return route.abort();
  if(path==="/api/emojis")return route.fulfill({json:{custom:[],categories:[],recent:[],tone:0}});
  if(path==="/api/auth/session"){return route.fulfill({json:{accountId:7,email:"fixture@example.invalid",admin:false,profile:{id:7,email:"fixture@example.invalid",handle:"owner",displayName:"Owner",avatarRevision:0,version:1}}});}
  if(path.startsWith("/api/messenger/v1/")){
   const rest=path.slice("/api/messenger/v1".length),reply=(json,status=200)=>route.fulfill({json,status});
   if(rest==="/session")return reply({accountId:7,serverScope:scope,platformAdmin:false,capabilities:[]});assert.equal(route.request().headers()["x-phara-account"],"7");
   if(rest==="/channels")return reply({channels:accessible?channels:[channels[1]]});
   if(rest==="/navigation/preferences")return reply({version:1,categories:[{id:"default-text",name:"Каналы",collapsed:false,channelIds:accessible?[channel,other]:[other]},{id:"default-voice",name:"Голосовые",collapsed:false,channelIds:[]}],directOrder:[]});
   const m=/^\/channels\/([^/]+)\/(messages|events|members)$/.exec(rest);if(!m)throw Error(`Unexpected ${method} ${rest}`);const id=m[1];if(id===channel&&!accessible)return reply({error:"channel-not-found"},404);
   if(m[2]==="members")return reply({people});
   if(m[2]==="events")return reply({events:events.get(id).filter(e=>e.eventSeq>Number(url.searchParams.get("after")||0)),cursor:stores.get(id).length,more:false});
   if(method==="GET"){
    const before=Number(url.searchParams.get("before")||Number.MAX_SAFE_INTEGER),limit=Number(url.searchParams.get("limit")||50),all=stores.get(id).filter(m=>m.messageSeq<before),messages=all.slice(-limit),more=all.length>limit;
    return reply({messages,...(more?{before:messages[0].messageSeq}:{}),more,serverCursor:stores.get(id).length});
   }
   const data=route.request().postDataJSON();assert.equal(data.schemaVersion,1);posts.push(data);const prior=byClient.get(data.clientMessageId);
   if(prior){broadcast(id);return reply({...prior,duplicate:true});}
   const message=add(id,7,data.body,data.clientMessageId),result={message,eventSeq:message.messageSeq,duplicate:false};byClient.set(data.clientMessageId,result);
   if(message.plainText.includes("Ambiguous send")&&ambiguity){ambiguity=false;return route.abort("failed");}
   await new Promise(r=>setTimeout(r,450));broadcast(id);return reply(result,201);
  }
  if(!staticDist)return route.continue();const name=path==="/messenger/"?"messenger/index.html":/^\/emoji-font\/\d+$/.test(path)?path.slice(1).replace("/","-")+".woff2":path.slice(1);if(!/^(?:messenger\/)?[\w.-]+$/.test(name))return route.abort();const types={".html":"text/html; charset=utf-8",".css":"text/css; charset=utf-8",".js":"text/javascript; charset=utf-8",".json":"application/json",".woff2":"font/woff2",".svg":"image/svg+xml"};try{return await route.fulfill({body:await readFile(resolve(staticDist,name)),contentType:types[extname(name)]||"application/octet-stream"});}catch{return route.fulfill({status:404,body:""});}
 });
 await page.goto(origin+`/messenger/?channel=${channel}`);const timeline=page.locator(".messenger-chat-main .messenger-timeline"),editor=page.locator(".messenger-message-editor");await editor.waitFor();{const bounds=await editor.boundingBox(),tools=await page.locator(".messenger-compose-toolbar").boundingBox();assert.ok(tools.y>=bounds.y+bounds.height);await editor.click({position:{x:60,y:10}});assert.equal(await editor.textContent(),"");assert.equal(await editor.evaluate(el=>window.getSelection().anchorOffset),0);}await page.getByText("Snapshot race message",{exact:true}).waitFor();await page.waitForFunction(()=>document.querySelector('.messenger-chat-connection')?.textContent.includes('Подключено'));assert.ok(acks.some(a=>a.cursor===131));assert.equal(subscriptions[0].after,130);
 // Older cursor pages are prepended; virtualized DOM remains bounded.
 await timeline.evaluate(el=>el.scrollTop=0);await page.getByRole("button",{name:"Загрузить предыдущие",exact:true}).click();await page.waitForFunction(()=>!Array.from(document.querySelectorAll('button')).some(b=>b.textContent==='Загрузка…'));await timeline.evaluate(el=>el.scrollTop=0);await page.getByRole("button",{name:"Загрузить предыдущие",exact:true}).click();await page.getByRole("button",{name:"Загрузить предыдущие",exact:true}).waitFor({state:"hidden"});assert.ok(await page.locator(".messenger-message-row").count()<50);
 // No unsupported document inserts, and no fake delivery/read checkmarks.
 assert.equal(await page.locator('.messenger-compose-toolbar [data-format="table"],.messenger-compose-toolbar [data-format="checklist"],.messenger-compose-toolbar [data-format="textType"]').count(),0);
 await editor.click();await editor.fill("IME draft");await editor.dispatchEvent("compositionstart",{data:"文"});await editor.press("Enter");assert.equal(posts.length,0,"IME composition Enter cannot send");await editor.dispatchEvent("compositionend",{data:"文"});await page.waitForTimeout(80);await editor.fill("");await editor.pressSequentially("**Bold** ");await editor.locator("strong").filter({hasText:"Bold"}).waitFor();await editor.pressSequentially("@colleague");await page.locator(".document-person-picker:not([hidden]) [role=option]").filter({hasText:"@colleague"}).waitFor();await editor.press("Enter");await editor.locator(".document-person-mention").filter({hasText:"Colleague"}).waitFor();assert.equal(posts.length,0,"mention picker Enter must not send");
 await page.locator('.messenger-compose-emoji [data-format="emoji"]').click();const picker=page.locator(".phara-emoji-picker");await picker.locator(".emoji-search").fill("rocket");await picker.locator('[data-emoji-value="🚀"]').click();await editor.press("Control+Enter");await page.locator('[data-pending="pending"]').waitFor();await page.waitForFunction(()=>!document.querySelector('[data-pending]'));const acknowledged=byClient.get(posts[0].clientMessageId).message;const sent=page.locator(`[data-message-id="${acknowledged.id}"][data-own="true"]:not([data-pending])`);const tick=sent.locator('.messenger-message-stamp .messenger-send-state[aria-label="Отправлено"]');await tick.waitFor();assert.equal(await tick.textContent(),"✓","only the persisted sent tick without receipt capability");assert.equal(await sent.locator(".messenger-receipt-indicator").count(),0,"no inferred delivered/read tick");assert.ok(posts[0].body.content[0].content.some(n=>n.type==="userMention"&&n.attrs.accountId===8));assert.ok(textOf(posts[0].body).includes("🚀"));assert.equal(await page.getByText("Прочитано",{exact:true}).count(),0);
 // Ambiguous POST can be committed with a lost response. Retry exact UUID.
 await editor.fill("Ambiguous send");await page.locator(".messenger-send").click();const failure=page.locator('[data-pending="failed"]');await failure.waitFor();const failedID=await failure.getAttribute("data-message-id");await failure.getByRole("button",{name:"Повторить",exact:true}).click();await page.waitForFunction(()=>!document.querySelector('[data-pending]'));assert.equal(posts.filter(p=>p.clientMessageId===failedID).length,2);assert.equal(stores.get(channel).filter(m=>m.clientMessageId===failedID).length,1);
 // Offline send remains queued; online resumes same message, no duplicate.
 await ctx.setOffline(true);await editor.fill("Offline queue");await editor.press("Control+Enter");await page.locator('[data-pending="queued"]').waitFor();assert.ok(!posts.some(p=>textOf(p.body)==="Offline queue"));await ctx.setOffline(false);await page.waitForFunction(()=>!document.querySelector('[data-pending]'));assert.equal(posts.filter(p=>textOf(p.body)==="Offline queue").length,1);
 // Renewal reconnect resumes last applied event cursor, not the POST result's cursor.
 const active=sockets.findLast(s=>s.id===channel&&!s.closed);assert.ok(active);const cursor=active.after;active.closed=true;active.ws.close({code:4001,reason:"renew"});add(channel,8,body("After reconnect"));await page.getByText("After reconnect",{exact:true}).waitFor();assert.ok(subscriptions.at(-1).after>=cursor);assert.ok(acks.some(a=>a.cursor===stores.get(channel).length));
 // Scoped draft switches and mobile view preserve private editor but ACL revoke clears it.
 await editor.fill("Private unsent draft");await page.locator(`[data-channel-id="${other}"] .messenger-row-select`).click();await editor.waitFor();{const bounds=await editor.boundingBox(),tools=await page.locator(".messenger-compose-toolbar").boundingBox();assert.ok(tools.y>=bounds.y+bounds.height);await editor.click({position:{x:60,y:10}});assert.equal(await editor.textContent(),"");assert.equal(await editor.evaluate(el=>window.getSelection().anchorOffset),0);}assert.equal(await editor.textContent(),"");await page.locator(`[data-channel-id="${channel}"] .messenger-row-select`).click();await editor.getByText("Private unsent draft",{exact:true}).waitFor();await page.setViewportSize({width:390,height:844});assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth),390);
 await page.waitForFunction(()=>document.querySelector('.messenger-chat-connection')?.textContent.includes('Подключено'));const last=sockets.findLast(s=>s.id===channel&&!s.closed);assert.ok(last,"ACL revoke requires the active restored channel socket");accessible=false;last.closed=true;last.ws.close({code:4004,reason:"membership"});await page.locator(`[data-channel-id="${channel}"]`).waitFor({state:"detached"});assert.equal(await editor.count(),0);assert.equal(await page.getByText("Private unsent draft",{exact:true}).count(),0);assert.deepEqual(errors,[]);
 console.log("PASS D browser actual bundle: Markdown/mention/emoji, pending idempotency, offline queue, snapshot race and WS ACK/replay, virtualized history, scoped draft, revoke, 390px mobile");
}finally{await browser.close();}
