// Browser component regression for actual discussions controller and styles.
// The real thread renderer is mounted by the application; here its existing
// host is represented by a minimal panel to prove no extra/duplicated renderer.
import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";
const {chromium}=await import(pathToFileURL(process.argv[2]).href);
const src=new URL("./src/",import.meta.url),read=name=>readFile(new URL(name,src),"utf8");
const {outputFiles}=await build({stdin:{contents:'export {setupDiscussions} from "./messenger/discussions.ts"; export {setupMessageActions} from "./messenger/message-actions.ts";',resolveDir:fileURLToPath(src)},bundle:true,format:"iife",globalName:"DiscussionFixture",platform:"browser",write:false});
const browser=await chromium.launch({executablePath:process.argv[3],headless:true});
try{
 const page=await browser.newPage({viewport:{width:1440,height:850}});
 const html=(await read("messenger/index.html")).replace(/<script\b[^>]*>[\s\S]*?<\/script>/gi,"").replace(/<link\b[^>]*>/gi,"");
 await page.setContent(html);
 for(const name of ["app.css","messenger/messenger.css","messenger/message-actions.css","messenger/discussions.css"])await page.addStyleTag({content:await read(name)});
 await page.addScriptTag({content:outputFiles[0].text});
 await page.evaluate(()=>{
  const $=id=>document.getElementById(id),id=n=>"10000000-0000-4000-8000-"+String(n).padStart(12,"0"),chan={id:id(2),member:true,version:3,kind:"text",visibility:"public",name:"Team"},other={...chan,id:id(3),name:"Second channel"},root=id(4),root2=id(5);
  $("messenger-unavailable").hidden=true;$("messenger-shell").hidden=false;$("messenger-no-channel").hidden=true;
  const chat=$("messenger-chat-host");chat.innerHTML='<section class="messenger-chat-main">channel content</section><aside class="messenger-thread-panel" hidden><header class="messenger-thread-header">Real thread host</header></aside>';
  const people=[{accountId:1,displayName:"Roman",handle:"roman"},{accountId:2,displayName:"Alice",handle:"alice"}],row={channelId:chan.id,rootId:root,rootDeleted:false,authorId:1,rootAt:"2026-12-30T12:00:00Z",text:"Discuss the design",replyCount:2,lastAt:"2026-12-31T12:00:00Z",participantIds:[2,1],unread:1,channelVersion:3},row2={...row,channelId:other.id,rootId:root2,text:"Second discussion",unread:0},rows=[row,row2];
  let session={serverScope:id(90),accountId:1,capabilities:[]},opened="",requests=[];
  const request=async(route,method="GET")=>{requests.push([route,method]);if(route.includes("/follow")){const target=route.split("/")[4];const index=rows.findIndex(r=>r.rootId===target);if(method==="DELETE"&&index>=0)rows.splice(index,1);return{followed:method==="PUT"};}return{rows:rows.filter(r=>!route.includes("unread=1")||r.unread),people,more:false};};
  const controller=DiscussionFixture.setupDiscussions({sidebar:$("messenger-sidebar"),body:$("messenger-channel-body"),chatHost:chat,session:()=>session,channel:i=>i===chan.id?chan:i===other.id?other:undefined,request,onEnter(){ $("messenger-channel-detail").hidden=false;},onOpen(row){opened=row.rootId;chat.querySelector(".messenger-thread-panel").hidden=false;},onCloseSelection(){opened="";chat.querySelector(".messenger-thread-panel").hidden=true;},onAuthLost(){}});
  window.fixture={controller,chan,root,root2,rows,requests,enable(){session={...session,capabilities:["discussions-review-v1"]};controller.sync();},opened:()=>opened};
  controller.sync();
 });
 assert.equal(await page.locator("#messenger-discussions-nav").isVisible(),false);
 await page.evaluate(()=>window.fixture.enable());
 await page.locator("#messenger-discussions-nav").click();
 await page.locator(".messenger-discussion-preview").first().waitFor();
 assert.equal(await page.locator(".messenger-discussion-preview").count(),2);
 assert.equal(await page.locator(".messenger-discussion-preview").first().locator(".messenger-thread-avatar").count(),2);
 assert.equal(await page.locator(".messenger-discussions-detail-empty").isVisible(),true);
 assert.equal(await page.locator(".messenger-chat-main").isVisible(),false);
 const list=await page.locator("#messenger-discussions-list").boundingBox(),detail=await page.locator("#messenger-chat-host").boundingBox();
 assert.ok(list.x+list.width<=detail.x+.5&&list.width>250&&detail.width>350);
 await page.getByRole("button",{name:"Непрочитанное",exact:true}).click();
 await page.waitForFunction(()=>document.querySelectorAll(".messenger-discussion-preview").length===1);
 await page.locator(".messenger-discussion-preview").click();
 assert.equal(await page.evaluate(()=>window.fixture.opened()),await page.evaluate(()=>window.fixture.root));
 assert.equal(await page.locator(".messenger-thread-panel").isVisible(),true);
 assert.equal(await page.locator(".messenger-discussions-detail-empty").isVisible(),false);
 await page.setViewportSize({width:390,height:780});
 await page.evaluate(()=>{document.querySelector("#messenger-shell").dataset.mobileChannel="true";});
 assert.equal(await page.locator("#messenger-discussions-list").isVisible(),false);
 assert.equal(await page.locator(".messenger-thread-panel").isVisible(),true);
 await page.evaluate(()=>window.fixture.controller.closeSelection());
 assert.equal(await page.locator("#messenger-discussions-list").isVisible(),true);
 assert.equal(await page.locator("#messenger-chat-host").isVisible(),false);
 await page.setViewportSize({width:1440,height:850});
 await page.locator(".messenger-discussion-preview-wrapper").hover();
 await page.getByRole("button",{name:"Перестать отслеживать обсуждение"}).click();
 await page.waitForFunction(()=>document.querySelectorAll(".messenger-discussion-preview").length===0);
 assert.ok(await page.evaluate(()=>window.fixture.requests.some(([route,method])=>route.includes("/follow")&&method==="DELETE")));
 await page.evaluate(()=>window.fixture.controller.close());
 assert.equal(await page.locator("#messenger-discussions-list").isVisible(),false);
 await page.evaluate(()=>{
  const id=n=>"10000000-0000-4000-8000-"+String(n).padStart(12,"0"),channel={id:id(2),member:true,kind:"text",version:1},session={serverScope:id(90),accountId:1,capabilities:["message-actions-v1","discussions-review-v1"]},message={id:id(7),channelId:channel.id,version:1,authorId:1,plainText:"Follow"};
  let followed=false,changes=0,mutations=[];
  const request=async(route,method="GET")=>{
   if(route.includes("message-contexts"))return{revision:1,contexts:[{messageId:message.id,threadCount:2,threadFollowed:followed}]};
   if(route.endsWith("/follow")){mutations.push(method);followed=method==="PUT";return{followed};}return[];
  };
  const actions=DiscussionFixture.setupMessageActions({request,channel:()=>channel,channels:()=>[channel],session:()=>session,people:()=>new Map(),quoteRange:()=>undefined,onReference(){},onForward(){},onThread(){},onJump(){},onMutation(){},onDiscussionChanged(){changes++},onError(){return false;},note(){}});
  const row=document.createElement("article");row.className="messenger-message-row";row.innerHTML='<div class="messenger-message-body">Follow</div><div class="messenger-message-footer"><div class="messenger-message-activity"></div></div>';document.body.append(row);
  actions.attachRow(row,message,row.firstElementChild);actions.syncVisible([message.id],true);
  window.followFixture={actions,changes:()=>changes,mutations:()=>mutations};
 });
 await page.locator(".messenger-thread-follow").waitFor();
 const follow=page.locator(".messenger-thread-follow");
 assert.equal(await follow.getAttribute("aria-pressed"),"false");
 await follow.focus();
 assert.equal(await follow.evaluate(e=>getComputedStyle(e).opacity),"1");
 await follow.click();
 await page.waitForFunction(()=>document.querySelector(".messenger-thread-follow")?.getAttribute("aria-pressed")==="true");
 await follow.click();
 await page.waitForFunction(()=>document.querySelector(".messenger-thread-follow")?.getAttribute("aria-pressed")==="false");
 assert.deepEqual(await page.evaluate(()=>window.followFixture.mutations()),["PUT","DELETE"]);
 assert.equal(await page.evaluate(()=>window.followFixture.changes()),2);
 await page.evaluate(()=>window.followFixture.actions.destroy());
 console.log("discussion navigation: capability gate, desktop split, actual preview authors, unread filter, mobile detail/back, explicit unfollow and confirmed message toggle passed");
}finally{await browser.close();}
