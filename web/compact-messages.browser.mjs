// Actual message chrome helper and message-actions controller in Edge, with a
// synthetic, authorized context response. Production auth is tested separately.
// node compact-messages.browser.mjs <playwright-core/index.mjs> <browser-exe>
import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";
const {chromium}=await import(pathToFileURL(process.argv[2]).href);
const src=new URL("./src/",import.meta.url),read=name=>readFile(new URL(name,src),"utf8");
const {outputFiles}=await build({stdin:{contents:'export {setupMessageActions} from "./messenger/message-actions.ts"; export {messageAvatar,paintMessagePresence} from "./messenger/message-chrome.ts"; export {createMembersPresenceChromeReview} from "./messenger/members-presence-chrome-review.ts";',resolveDir:fileURLToPath(src)},bundle:true,format:"iife",globalName:"CompactFixture",platform:"browser",write:false});
const browser=await chromium.launch({executablePath:process.argv[3],headless:true});
try{
 const page=await browser.newPage({viewport:{width:1080,height:700}});
 await page.setContent('<main id="messages"></main><section hidden><div id="member-list"></div><div id="member-host"></div></section>');
 for(const name of ["app.css","messenger/messenger.css","messenger/message-actions.css"])await page.addStyleTag({content:await read(name)});
 await page.addScriptTag({content:outputFiles[0].text});
 await page.evaluate(()=>{
  const id=n=>"10000000-0000-4000-8000-"+String(n).padStart(12,"0"),scope=id(90),channel={id:id(2),member:true,kind:"text",visibility:"public",version:1,canManage:true},identity={serverScope:scope,accountId:1,capabilities:["message-actions-v1"]},people=new Map([[1,{accountId:1,displayName:"Roman",handle:"roman"}],[2,{accountId:2,displayName:"Alice",handle:"alice"}],[3,{accountId:3,displayName:"Peter",handle:"peter"}]]),message={id:id(1),channelId:channel.id,version:1,authorId:1,plainText:"Hello"};
  let selected=channel,opened="",ctx={messageId:message.id,threadCount:4,threadParticipantIds:[2,1,3],threadLastAt:"2026-12-30T12:05:00Z"};
  const request=async route=>route.includes("message-contexts")?{revision:1,contexts:[ctx]}:[];
  const actions=CompactFixture.setupMessageActions({request,channel:()=>selected,channels:()=>[selected],session:()=>identity,people:()=>people,quoteRange:()=>undefined,onReference(){},onForward(){},onThread:root=>opened=root,onJump(){},onMutation(){},onError(){return false;},note(){}});
  function row(index,grouped=false){
   const root=document.createElement("article");root.className="messenger-message-row";root.tabIndex=0;
   const line=document.createElement("div");line.className="messenger-message-line";
   const avatar=CompactFixture.messageAvatar(people.get(1),"Roman");
   if(grouped)avatar.classList.add("messenger-avatar-placeholder");
   const content=document.createElement("div");content.className="messenger-message-content";
   content.innerHTML='<div class="messenger-message-meta"><strong>Roman</strong><time>12:34</time></div><div class="messenger-message-body"><p>Hello</p></div><div class="messenger-message-footer"><div class="messenger-message-activity"></div><div class="messenger-message-stamp"><button class="messenger-receipt-indicator">✓✓</button></div></div>';
   const meta=content.firstElementChild;
   if(grouped){meta.classList.add("messenger-message-grouped");meta.querySelector("strong").classList.add("visually-hidden");}
   else CompactFixture.paintMessagePresence(avatar,meta,{status:"online",label:{id:id(4),name:"Working",emoji:"🛠"}});
   if(index===1)content.querySelector(".messenger-message-activity").innerHTML='<div class="messenger-reactions"><button class="messenger-reaction-chip">👍 2</button></div>';
   line.append(avatar,content);root.append(line);document.querySelector("#messages").append(root);
   if(index===1)actions.attachRow(root,message,content.querySelector(".messenger-message-body"));
   return root;
  }
  window.fixture={actions,row:row(1),group:row(2,true),opened:()=>opened,clear:()=>{ctx={messageId:message.id,threadCount:0};actions.clear();}};
  actions.syncVisible([message.id],true);
 });
 await page.locator(".messenger-thread-count").waitFor();
 const geometry=()=>page.evaluate(()=>{
  const root=window.fixture.row,box=s=>{const el=root.querySelector(s),r=el.getBoundingClientRect();return {x:r.x,y:r.y,right:r.right,bottom:r.bottom,width:r.width};};
  return {avatar:box(".messenger-message-avatar"),dot:box(".messenger-message-presence"),author:box(".messenger-message-meta strong"),custom:box(".messenger-message-custom-status"),time:box("time"),body:box(".messenger-message-body"),reactions:box(".messenger-reactions"),thread:box(".messenger-thread-count"),stamp:box(".messenger-message-stamp"),footer:box(".messenger-message-footer"),avatarCount:root.querySelectorAll(".messenger-thread-avatar").length,groupHeight:window.fixture.group.getBoundingClientRect().height};
 });
 for(const width of [1080,390]){
  await page.setViewportSize({width,height:700});const g=await geometry();
  assert.ok(g.dot.x>=g.avatar.x&&g.dot.y>=g.avatar.y&&g.dot.right<=g.avatar.right+2);
  assert.ok(g.author.right<=g.custom.x&&g.custom.right<=g.time.x&&g.time.y<g.body.y);
  assert.ok(g.reactions.bottom<=g.thread.y+1&&g.stamp.right<=g.footer.right+1&&g.stamp.bottom>=g.thread.bottom-1);
  assert.equal(g.avatarCount,3);assert.ok(g.groupHeight<=36,"grouped compact row has no extra footer line");
 }
 // Appearance compact mode must be an additional reduction from the shared
 // compact-looking default, while touch/narrow and reset preserve normal spacing.
 const spacing=()=>page.evaluate(()=>{const row=window.fixture.row,line=row.querySelector('.messenger-message-line');return{row:parseFloat(getComputedStyle(row).paddingBlockStart),line:parseFloat(getComputedStyle(line).paddingBlockStart),height:row.getBoundingClientRect().height};});
 await page.setViewportSize({width:1080,height:700});
 const normal=await spacing();
 await page.evaluate(()=>document.documentElement.dataset.listDensity='compact');
 const compact=await spacing();
 assert.ok(compact.row<normal.row&&compact.line<normal.line&&compact.height<normal.height,'desktop compact preference removes additional vertical whitespace');
 await page.setViewportSize({width:390,height:700});
 const mobileCompact=await spacing();
 await page.evaluate(()=>delete document.documentElement.dataset.listDensity);
 const mobileNormal=await spacing();
 assert.deepEqual(mobileCompact,mobileNormal,'narrow layout ignores desktop compact preference');
 await page.setViewportSize({width:1080,height:700});
 assert.deepEqual(await spacing(),normal,'reset restores normal desktop spacing');
 console.log('appearance density geometry',JSON.stringify({normal,compact,mobile:mobileNormal}));
 assert.match(await page.locator(".messenger-thread-count").getAttribute("title"),/30\.12\.2026/);
 await page.locator(".messenger-thread-count").click();
 assert.equal(await page.evaluate(()=>window.fixture.opened()),"10000000-0000-4000-8000-000000000001");
 await page.evaluate(()=>{const row=window.fixture.row;CompactFixture.paintMessagePresence(row.querySelector(".messenger-message-avatar"),row.querySelector(".messenger-message-meta"),undefined);window.fixture.clear();});
 assert.equal(await page.locator(".messenger-message-presence,.messenger-message-custom-status,.messenger-thread-count").count(),0);
 await page.evaluate(()=>{
  const scope="10000000-0000-4000-8000-000000000090",channel="10000000-0000-4000-8000-000000000002",selection={serverScope:scope,accountId:1,epoch:1,channel,channelVersion:3,visibleAccounts:[1,2]},cap={version:1,scope,self:true,direct:true,members:true};
  let calls=0,painted=[];
  const model=CompactFixture.createMembersPresenceChromeReview(document.querySelector("#member-list"),document.querySelector("#member-host"),async s=>{calls++;return {serverScope:scope,viewer:1,channel:s.channel,channelVersion:s.channelVersion,expiresAtMs:Date.now()+1500,entries:[{accountId:2,status:"online"}]};});
  model.setSnapshotListener((s,rows)=>painted=[...rows]);model.sync(cap,true,selection);
  window.presenceFixture={model,selection,cap,read:()=>({calls,painted})};
 });
 await page.waitForFunction(()=>window.presenceFixture.read().painted.length===1);
 assert.equal(await page.evaluate(()=>window.presenceFixture.read().calls),1);
 assert.equal(await page.evaluate(()=>window.presenceFixture.model.snapshot()[0].accountId),2);
 assert.equal(await page.locator("#member-list [data-members-presence]").count(),0);
 await page.evaluate(()=>{const f=window.presenceFixture;f.model.sync(f.cap,true,{...f.selection,channelVersion:4},true);});
 assert.equal(await page.evaluate(()=>window.presenceFixture.model.snapshot().length),0);
 assert.equal(await page.evaluate(()=>window.presenceFixture.read().calls),1,"same rolling budget");
 console.log("compact messages: desktop/mobile geometry, real action icon and 3 avatars, timestamp, click, scoped presence and clear passed");
}finally{await browser.close();}