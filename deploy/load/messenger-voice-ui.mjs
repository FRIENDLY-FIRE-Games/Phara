// G: actual compiled messenger app + real VoiceClient/VoicePanel lifecycle.
// Only the transport and HTTP/WS contracts are synthetic. Never captures a device.
import assert from "node:assert/strict";
import {createRequire} from "node:module";
import {readFile} from "node:fs/promises";
import {resolve,extname} from "node:path";
import {fileURLToPath} from "node:url";
import {chromium} from "playwright-core";
const staticDist=process.env.PHARA_MESSENGER_STATIC_DIST,origin=staticDist?"https://voice-fixture.test":process.env.PHARA_LOAD_URL;
if(process.env.GITHUB_ACTIONS!=="true"||(!staticDist&&origin!=="http://127.0.0.1:8081"))throw Error("voice UI requires isolated fixture");
const requireWeb=createRequire(new URL("../../web/package.json",import.meta.url)),{build}=requireWeb("esbuild");
const directory=fileURLToPath(new URL("../../web/src/messenger/",import.meta.url));
const source=await readFile(resolve(directory,"voice-shell.ts"),"utf8");
const anchor="cb=>makeLiveKitVoiceTransport(audioHost,cb)";
assert.ok(source.includes(anchor),"test must substitute only transport factory");
const replacement=`async cb=>{const test=window.__voiceTest;test.factories++;return {connect:async(url,token)=>{test.connects++;test.urls.push(url);await new Promise(r=>test.resolve=r);},disconnect:async()=>{test.disconnects++;test.resolve?.();},microphone:async enabled=>{test.mics.push(enabled);},deafen:value=>test.deaf.push(value),enableAudio:async()=>{},switchDevice:async()=>true};}`;
const synthetic=(await build({stdin:{contents:source.replace(anchor,replacement),resolveDir:directory,sourcefile:"voice-shell.ts",loader:"ts"},bundle:true,format:"esm",write:false,platform:"browser"})).outputFiles[0].text;
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const voice1=id(710),voice2=id(711),text=id(712),scope=id(713),room=id(714),account=7;
const names=new Map([[voice1,"Voice A"],[voice2,"Voice B"],[text,"Text room"]]),people=[{accountId:7,displayName:"Owner",handle:"owner"}];
let available=true,cap=true,accessible=new Set(names.keys()),active,joins=[],leaves=[],socketList=[],moduleLoads=0;const lists=new Map([...names.keys()].map(cid=>[cid,[]])),streams=new Map([...names.keys()].map(cid=>[cid,[]]));
const message=(cid,seq,text,clientMessageId)=>({id:crypto.randomUUID(),channelId:cid,messageSeq:seq,authorId:account,createdAt:new Date().toISOString(),version:1,schemaVersion:1,body:{type:"doc",content:[{type:"paragraph",content:[{type:"text",text}]}]},plainText:text,clientMessageId});
const first=message(voice1,1,"Voice room history",undefined);lists.get(voice1).push(first);streams.get(voice1).push({eventSeq:1,type:"message.created",message:first});
const channels=()=>[...accessible].map(cid=>({id:cid,name:names.get(cid),kind:cid===text?"text":"voice",visibility:"public",description:"",emoji:"",creatorId:account,version:1,canManage:true,member:true}));
function broadcast(cid){for(const s of socketList.filter(s=>s.id===cid&&!s.closed)){const stream=streams.get(cid),events=stream.filter(e=>e.eventSeq>s.after);s.after=stream.at(-1)?.eventSeq??0;s.ws.send(JSON.stringify({type:"events",channelId:cid,cursor:s.after,more:false,events}));}}
async function until(fn){for(let i=0;i<200;i++){if(await fn())return;await new Promise(r=>setTimeout(r,25));}throw Error("fixture condition not met");}
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
try{
 const ctx=await browser.newContext({viewport:{width:1280,height:850},serviceWorkers:"block"}),page=await ctx.newPage(),errors=[];
 await ctx.addInitScript(()=>{window.__voiceTest={factories:0,connects:0,disconnects:0,mics:[],deaf:[],urls:[],resolve:null,prepare:null,invalidate:null};window.pharaShell={onPrepareLeave(fn){window.__voiceTest.prepare=fn;},onSessionInvalidated(fn){window.__voiceTest.invalidate=fn;},onCheckUpdates(){},reportContext(){throw Error("messenger must not report workspace as service");}};});
 page.on("pageerror",e=>errors.push(e.message));
 await ctx.routeWebSocket("**/api/messenger/v1/ws",ws=>{const s={ws,id:"",after:0,closed:false};socketList.push(s);ws.onClose(()=>s.closed=true);ws.onMessage(raw=>{const cmd=JSON.parse(String(raw));if(cmd.type==="subscribe"){s.id=cmd.channelId;s.after=cmd.after;broadcast(s.id);}else if(cmd.type==="ack")assert.ok(cmd.cursor<=s.after);});});
 await ctx.route("**/*",async route=>{
  const u=new URL(route.request().url()),path=u.pathname,method=route.request().method();if(u.origin!==origin)return route.abort();
  if(path==="/messenger/voice-shell.js"){moduleLoads++;return route.fulfill({body:synthetic,contentType:"text/javascript"});}
  if(path==="/api/emojis")return route.fulfill({json:{custom:[],categories:[],recent:[],tone:0}});
  if(path.startsWith("/api/messenger/v1/")){
   const rest=path.slice("/api/messenger/v1".length),reply=(json,status=200)=>route.fulfill({json,status});if(rest==="/session")return reply({accountId:account,serverScope:scope,platformAdmin:false,capabilities:["durable-chat-v1","message-actions-v1",...(cap?["voice-v1"]:[])]});assert.equal(route.request().headers()["x-phara-account"],String(account));
   if(rest==="/channels")return reply({channels:channels()});if(rest==="/navigation/preferences")return reply({version:1,categories:[{id:"default-text",name:"Текстовые",collapsed:false,channelIds:accessible.has(text)?[text]:[]},{id:"default-voice",name:"Голосовые",collapsed:false,channelIds:[voice1,voice2].filter(x=>accessible.has(x))}],directOrder:[]});
   if(rest==="/voice/status")return reply({enabled:available});
   const join=/^\/channels\/([^/]+)\/voice\/join$/.exec(rest);if(join){const cid=join[1],data=route.request().postDataJSON();assert.match(data.clientId,/^[a-f0-9]{32}$/);joins.push({cid,clientId:data.clientId});if(!accessible.has(cid))return reply({error:"not-found"},404);if(active&&active.clientId!==data.clientId)return reply({error:"conflict"},409);if(!available)return reply({error:"unavailable"},503);active={clientId:data.clientId,session:{id:room,channelId:cid,accountId:account,participantId:"participant",muted:true,deafened:false,connected:false}};return reply({session:active.session,token:"synthetic-token",tokenExpiresAt:new Date(Date.now()+60000).toISOString(),signalUrl:origin.replace(/^http/,"ws")+"/api/messenger/v1/voice/signal"},201);}
   if(rest===`/voice/${room}/state`){const data=route.request().postDataJSON();if(!active||active.clientId!==data.clientId||!accessible.has(active.session.channelId))return reply({error:"not-found"},404);active.session={...active.session,muted:data.muted,deafened:data.deafened,connected:true};return reply(active.session);}
   if(rest===`/voice/${room}/leave`){const data=route.request().postDataJSON();leaves.push(data.clientId);if(active?.clientId===data.clientId)active=undefined;return route.fulfill({status:204});}
   const presence=/^\/channels\/([^/]+)\/voice\/presence$/.exec(rest);if(presence)return reply({participants:active?.session.channelId===presence[1]?[active.session]:[]});
   const selected=/^\/channels\/([^/]+)\/(messages|members|events|message-contexts|pins)$/.exec(rest);
   if(selected){const cid=selected[1],kind=selected[2];if(!accessible.has(cid))return reply({error:"not-found"},404);const list=lists.get(cid),stream=streams.get(cid);
    if(kind==="members")return reply({people});if(kind==="message-contexts")return reply({contexts:[],revision:1});if(kind==="pins")return reply({pins:[]});if(kind==="events")return reply({events:stream.filter(e=>e.eventSeq>Number(u.searchParams.get("after")||0)),cursor:stream.at(-1)?.eventSeq??0,more:false});
    if(method==="POST"){const data=route.request().postDataJSON(),plain=data.body.content.flatMap(n=>n.content??[]).map(n=>n.text??"").join("");const m=message(cid,list.length+1,plain,data.clientMessageId);list.push(m);stream.push({eventSeq:stream.length+1,type:"message.created",message:m});broadcast(cid);return reply({message:m,eventSeq:stream.length,duplicate:false},201);}
    return reply({messages:list,serverCursor:stream.at(-1)?.eventSeq??0,more:false});
   }
   throw Error(`Unexpected ${method} ${rest}`);
  }
  if(!staticDist)return route.continue();const name=path==="/messenger/"?"messenger/index.html":/^\/emoji-font\/\d+$/.test(path)?path.slice(1).replace("/","-")+".woff2":path.slice(1);if(!/^(?:messenger\/)?[\w.-]+$/.test(name))return route.abort();const types={".html":"text/html; charset=utf-8",".css":"text/css; charset=utf-8",".js":"text/javascript; charset=utf-8",".json":"application/json",".woff2":"font/woff2",".svg":"image/svg+xml"};try{return await route.fulfill({body:await readFile(resolve(staticDist,name)),contentType:types[extname(name)]||"application/octet-stream"});}catch{return route.fulfill({status:404,body:""});}
 });
 await page.goto(origin+`/messenger/?channel=${voice1}`);const panel=page.locator(".messenger-voice-panel"),strip=page.locator("#messenger-active-voice");await panel.waitFor();await page.getByText("Voice room history",{exact:true}).waitFor();await panel.getByRole("button",{name:"Подключиться",exact:true}).waitFor();assert.equal(joins.length,0,"direct link never autojoins");assert.equal(moduleLoads,1);
 await page.locator(`[data-channel-id="${voice1}"] .messenger-row-select`).click();await until(()=>page.evaluate(()=>__voiceTest.connects===1));assert.equal(await panel.locator(".messenger-voice-status").textContent(),"Подключение…");assert.equal(await page.evaluate(()=>__voiceTest.mics.length),0);assert.equal(await strip.getAttribute("data-phase"),"connecting");
 await page.evaluate(()=>__voiceTest.resolve());await panel.getByText("Подключено",{exact:true}).waitFor();assert.equal(await strip.getAttribute("data-phase"),"connected");assert.equal(await page.evaluate(()=>__voiceTest.mics.length),0);assert.equal(await page.evaluate(()=>__voiceTest.prepare()),false);
 await panel.getByRole("button",{name:"Включить микрофон",exact:true}).click();await until(()=>page.evaluate(()=>__voiceTest.mics.includes(true)));await panel.getByRole("button",{name:"Выключить микрофон",exact:true}).click();await until(()=>page.evaluate(()=>__voiceTest.mics.includes(false)));
 const toggle=page.locator("#messenger-voice-chat-toggle"),chat=page.locator("#messenger-chat-host"),editor=chat.locator(".messenger-message-editor");await toggle.click();await chat.waitFor({state:"hidden"});assert.equal(await strip.getAttribute("data-phase"),"connected");await toggle.click();await editor.waitFor();await editor.fill("Sent in voice chat");await editor.press("Control+Enter");await chat.getByText("Sent in voice chat",{exact:true}).waitFor();
 await page.locator(`[data-channel-id="${text}"] .messenger-row-select`).click();await panel.waitFor({state:"detached"});assert.equal(await strip.getAttribute("data-phase"),"connected");assert.equal(leaves.length,0);await strip.getByRole("button",{name:"Открыть активный голосовой канал"}).click();await panel.getByText("Подключено",{exact:true}).waitFor();assert.equal(joins.length,1);await chat.getByText("Sent in voice chat",{exact:true}).waitFor();
 const second=await ctx.newPage();await second.goto(origin+`/messenger/?channel=${voice1}`);await second.locator(".messenger-voice-panel").getByRole("button",{name:"Подключиться",exact:true}).click();await second.getByText("Подключение завершилось",{exact:true}).waitFor();assert.equal(await second.evaluate(()=>__voiceTest.factories),0);assert.equal(new Set(joins.map(j=>j.clientId)).size,2);await second.close();
 await page.locator(`[data-channel-id="${voice2}"] .messenger-row-select`).click();await until(()=>page.evaluate(()=>__voiceTest.connects===2));assert.equal(leaves.length,1);await page.evaluate(()=>__voiceTest.resolve());await panel.getByText("Подключено",{exact:true}).waitFor();
 await page.setViewportSize({width:390,height:844});assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth),390);const show=await toggle.getAttribute("aria-expanded");if(show==="true")await toggle.click();await panel.waitFor();await toggle.click();await chat.waitFor();await toggle.click();await panel.waitFor();await page.setViewportSize({width:1280,height:850});
 accessible.delete(voice2);await page.locator("#messenger-refresh").click();await strip.waitFor({state:"hidden"});await until(()=>page.evaluate(()=>__voiceTest.disconnects>=2));assert.equal(await page.locator(`[data-channel-id="${voice2}"]`).count(),0);
 await page.locator(`[data-channel-id="${voice1}"] .messenger-row-select`).click();await until(()=>page.evaluate(()=>__voiceTest.connects===3));await page.evaluate(()=>__voiceTest.resolve());await panel.getByText("Подключено",{exact:true}).waitFor();await page.evaluate(()=>__voiceTest.invalidate());await strip.waitFor({state:"hidden"});await page.locator("#messenger-unavailable").waitFor();assert.equal(await chat.locator(".messenger-message-row").count(),0);await until(()=>page.evaluate(()=>__voiceTest.disconnects>=3));
 // New scope with disabled service must not load SDK or initiate a join.
 cap=false;available=false;active=undefined;const beforeLoads=moduleLoads,beforeJoins=joins.length;await page.goto(origin+`/messenger/?channel=${voice1}`);await chat.getByText("Voice room history",{exact:true}).waitFor();await page.locator(`[data-channel-id="${voice1}"] .messenger-row-select`).click();assert.equal(moduleLoads,beforeLoads);assert.equal(joins.length,beforeJoins);assert.equal(await panel.count(),0);assert.deepEqual(errors,[]);
 console.log("PASS G actual compiled messenger: explicit muted join and real state boundary, synthetic mic, persistent text chat, no duplicate tab, switch/leave, mobile, revoke/native logout, disabled lazy gate (no actual media)");
}finally{await browser.close();}
