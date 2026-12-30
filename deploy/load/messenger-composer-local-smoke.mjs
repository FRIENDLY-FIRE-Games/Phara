// Actual compiled Messenger with only synthetic API/WS, no host ports or user data.
import assert from "node:assert/strict";
import {readFile,mkdir,writeFile} from "node:fs/promises";
import {resolve,extname,join} from "node:path";
import {createHash,randomUUID} from "node:crypto";
import {chromium} from "playwright-core";
const dist=process.env.PHARA_COMPOSER_STATIC_DIST;
if(!dist)throw Error("Explicit synthetic static bundle required");
const origin="https://composer-fixture.test",id=n=>"00000000-0000-4000-8000-"+String(n).padStart(12,"0"),channel=id(701),scope=id(702),account=7;
const profile={id:account,email:"fixture@example.invalid",handle:"owner",displayName:"Owner",avatarRevision:0,version:1};
const people=[{accountId:7,displayName:"Owner",handle:"owner"},{accountId:8,displayName:"Colleague",handle:"colleague"}],channels=[{id:channel,name:"Synthetic composer",kind:"text",visibility:"public",description:"",emoji:"",creatorId:account,version:1,canManage:true,member:true,unread:0}];
let uploads=true;const messages=[],events=[],posts=[],sockets=[];
const textOf=node=>node.type==="text"?node.text:node.type==="userMention"?"@"+node.attrs.handleSnapshot:node.type==="hardBreak"?"\n":(node.content??[]).map(textOf).join(node.type==="doc"?"\n":"");
function broadcast(){for(const s of sockets.filter(s=>s.subscribed&&!s.closed)){const batch=events.filter(e=>e.eventSeq>s.after);s.after=events.length;s.ws.send(JSON.stringify({type:"events",channelId:channel,cursor:s.after,more:false,events:batch}));}}
const browser=await chromium.launch({headless:true});
try {
 const context=await browser.newContext({viewport:{width:1280,height:850},serviceWorkers:"block"});
 // Docker network-none reports offline even after CDP online. Emulate only the synthetic app signal; no network is enabled.
 await context.addInitScript(()=>Object.defineProperty(navigator,"onLine",{configurable:true,get:()=>true}));
 const page=await context.newPage(),errors=[];page.setDefaultTimeout(10000);page.on("pageerror",e=>errors.push(e.message));
 await context.routeWebSocket("**/api/messenger/v1/ws",ws=>{const s={ws,after:0,subscribed:false,closed:false};sockets.push(s);ws.onClose(()=>s.closed=true);ws.onMessage(raw=>{const msg=JSON.parse(String(raw));if(msg.type==="subscribe"){assert.equal(msg.accountId,account);assert.equal(msg.channelId,channel);s.subscribed=true;s.after=msg.after;broadcast();}else if(msg.type==="ack")assert.ok(msg.cursor<=s.after);});});
 await context.route("**/*",async route=>{
  const request=route.request(),u=new URL(request.url()),path=u.pathname,method=request.method();if(u.origin!==origin)return route.abort();const reply=(json,status=200)=>route.fulfill({json,status});
  if(path==="/api/auth/session")return reply({accountId:account,email:profile.email,admin:false,profile});
  if(path==="/api/auth/profile")return reply(profile);
  if(path==="/api/emojis")return reply({custom:[],categories:[],recent:[],tone:0});
  if(path.startsWith("/api/messenger/v1/")){
    const rest=path.slice("/api/messenger/v1".length);
    if(rest==="/session")return reply({accountId:account,serverScope:scope,platformAdmin:false,capabilities:["durable-chat-v1",...(uploads?["message-attachments-v1"]:[])]});
    assert.equal(request.headers()["x-phara-account"],String(account));
    if(rest==="/channels")return reply({channels});
    if(rest==="/navigation/preferences")return reply({version:1,categories:[{id:"default-text",name:"Channels",collapsed:false,channelIds:[channel]},{id:"default-voice",name:"Voice",collapsed:false,channelIds:[]}],directOrder:[]});
    if(rest==="/unread")return reply({unread:0,channels:[{channelId:channel,unread:0}]});
    if(rest===`/channels/${channel}/members`)return reply({people});
    if(rest===`/channels/${channel}/events`)return reply({events:events.filter(e=>e.eventSeq>Number(u.searchParams.get("after")||0)),cursor:events.length,more:false});
    if(rest===`/channels/${channel}/messages`){
      if(method==="GET")return reply({messages,serverCursor:events.length,more:false});
      const ct=request.headers()["content-type"]??"";let data,parts=[];
      if(ct.startsWith("multipart/form-data; boundary=")){assert.ok(uploads);assert.equal(request.headers()["x-phara-channel-version"],"1");const form=await new Request("https://fixture.invalid/",{method:"POST",headers:{"Content-Type":ct},body:request.postDataBuffer()}).formData(),entries=[...form.entries()];assert.equal(entries[0][0],"message");data=JSON.parse(entries[0][1]);for(const [field,file] of entries.slice(1))parts.push({field,name:file.name,bytes:Buffer.from(await file.arrayBuffer())});}
      else{assert.ok(ct.startsWith("application/json"));data=request.postDataJSON();}
      assert.equal(data.schemaVersion,1);posts.push({data,parts});const message={id:randomUUID(),channelId:channel,messageSeq:messages.length+1,authorId:account,clientMessageId:data.clientMessageId,createdAt:new Date().toISOString(),version:1,schemaVersion:1,body:data.body,plainText:textOf(data.body)};
      if(parts.length)message.attachments=parts.map(part=>({id:randomUUID(),filename:part.name,size:part.bytes.length,contentType:"application/octet-stream"}));messages.push(message);events.push({eventSeq:events.length+1,type:"message.created",message});broadcast();return reply({message,eventSeq:events.length,duplicate:false},201);
    }
    return reply({error:"fixture-not-implemented"},404);
  }
  if(path.startsWith("/api/"))return reply({error:"fixture-not-implemented"},404);
  const file=path==="/messenger/"?"messenger/index.html":/^\/emoji-font\/\d+$/.test(path)?path.slice(1).replace("/","-")+".woff2":path.slice(1);if(!/^(?:messenger\/)?[\w.-]+$/.test(file))return route.abort();const types={".html":"text/html; charset=utf-8",".css":"text/css; charset=utf-8",".js":"text/javascript; charset=utf-8",".json":"application/json",".woff2":"font/woff2",".svg":"image/svg+xml"};try{return route.fulfill({body:await readFile(resolve(dist,file)),contentType:types[extname(file)]||"application/octet-stream"});}catch{return route.fulfill({status:404});}
 });
 await page.goto(origin+`/messenger/?channel=${channel}`);assert.equal(await page.evaluate(()=>navigator.onLine),true,"synthetic online signal");const main=page.locator(".messenger-chat-main"),composer=main.locator(".messenger-composer"),editor=main.locator(".messenger-message-editor"),send=main.locator(".messenger-send"),clip=main.locator(".messenger-paperclip"),emoji=main.locator('.messenger-compose-emoji [data-format="emoji"]');
 await page.waitForFunction(()=>document.querySelector(".messenger-message-editor")?.getAttribute("contenteditable")==="true");await clip.waitFor();
 async function geometry(label,maxHeight){
  assert.equal(await composer.locator('input[type="checkbox"],.messenger-compose-actions,[data-format="mentionPerson"]').count(),0);assert.equal(await composer.locator(".messenger-compose-send-actions .messenger-compose-count").count(),1);assert.equal(await clip.evaluate(el=>el.nextElementSibling?.classList.contains("messenger-compose-emoji")),true);
  const size=await composer.boundingBox(),a=await clip.boundingBox(),b=await emoji.boundingBox(),c=await send.boundingBox(),footer=await composer.locator(".messenger-compose-footer").boundingBox();const screenshot=await composer.screenshot();if(process.env.PHARA_COMPOSER_SCREENSHOT_DIR){await mkdir(process.env.PHARA_COMPOSER_SCREENSHOT_DIR,{recursive:true});await writeFile(join(process.env.PHARA_COMPOSER_SCREENSHOT_DIR,label+".png"),screenshot);}console.log(`${label}: composer ${size?.width}x${size?.height}, footer ${footer?.height}, sha256 ${createHash("sha256").update(screenshot).digest("hex")}`);
  assert.ok(size&&a&&b&&c&&size.height<=maxHeight,`${label} composer height ${size?.height}`);assert.ok(a.x+a.width<=b.x&&b.x+b.width<=c.x&&Math.abs(a.y+a.height/2-b.y-b.height/2)<3);assert.ok(a.x>=size.x&&c.x+c.width<=size.x+size.width+1);assert.ok(await composer.evaluate(el=>el.scrollWidth<=el.clientWidth+2));assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+2));assert.ok(footer&&footer.y+footer.height<=size.y+size.height+1);
 }
 await geometry("desktop",105);
 async function receipt(count){try{await page.waitForFunction(n=>!document.querySelector("[data-pending]")&&document.querySelectorAll("[data-own=true]").length>=n,count);}catch(error){console.log("Synthetic receipt timeout",{expected:count,posts:posts.length,messages:messages.length,events:events.length,...await page.evaluate(()=>({online:navigator.onLine,pending:document.querySelectorAll("[data-pending]").length,own:document.querySelectorAll("[data-own=true]").length}))});throw error;}}
 const settingModal=page.locator("#live-personal-settings");async function settings(){await page.locator("#personal-settings-button").click();await settingModal.waitFor();const chat=settingModal.locator('[data-section="chat"]');if(!await chat.isVisible())await settingModal.locator(".personal-settings-back").click();await chat.click();await settingModal.locator("#chat-enter-send").waitFor();return settingModal.locator("#chat-enter-send");}
 async function closeSettings(){await settingModal.locator(".personal-settings-back").click();if(await settingModal.isVisible())await settingModal.locator(".personal-settings-back").click();await settingModal.waitFor({state:"hidden"});}
 const mounted=await editor.elementHandle();await editor.fill("Setting draft");let setting=await settings();assert.equal(await setting.isChecked(),true);await setting.uncheck();await closeSettings();assert.ok(await mounted.evaluate(el=>el.isConnected));assert.equal(await editor.textContent(),"Setting draft");await editor.press("End");await editor.press("Enter");assert.equal(posts.length,0);assert.ok(await editor.locator("p").count()>=2);await editor.press("Control+Enter");await receipt(1);assert.equal(posts.length,1);
 setting=await settings();assert.equal(await setting.isChecked(),false);await settingModal.locator("#chat-enter-reset").click();assert.equal(await setting.isChecked(),true);await closeSettings();assert.ok(await mounted.evaluate(el=>el.isConnected));
 await editor.click();await editor.pressSequentially("**Bold** @colleague");await page.locator('.document-person-picker:not([hidden]) [role="option"]').filter({hasText:"@colleague"}).waitFor();await editor.press("Enter");await editor.locator(".document-person-mention").waitFor();assert.equal(posts.length,1);await emoji.click();const picker=page.locator(".phara-emoji-picker");await picker.waitFor();await picker.locator(".emoji-search").fill("rocket");await picker.locator('[data-emoji-value="🚀"]').click();await editor.press("Enter");await receipt(2);assert.equal(posts.length,2);assert.ok(posts[1].data.body.content[0].content.some(n=>n.type==="userMention"&&n.attrs.accountId===8));assert.ok(textOf(posts[1].data.body).includes("🚀"));
 await editor.fill("x".repeat(4001));assert.equal(await send.isDisabled(),true);assert.equal(await composer.locator(".messenger-compose-count").textContent(),"4001 / 4000");await composer.locator(".messenger-compose-warning:not(:empty)").waitFor();await editor.fill("");assert.equal(await composer.locator(".messenger-compose-warning").textContent(),"");assert.equal(await composer.locator(".messenger-compose-warning").evaluate(el=>getComputedStyle(el).position),"absolute");
 const [chooser]=await Promise.all([page.waitForEvent("filechooser"),clip.click()]);const bytes=Buffer.from("synthetic exact bytes");await chooser.setFiles({name:"synthetic.txt",mimeType:"text/plain",buffer:bytes});const dialog=page.locator(".messenger-attachment-dialog");await dialog.waitFor();assert.equal(posts.length,2);await dialog.getByRole("textbox",{name:"Подпись"}).fill("Attachment caption");await dialog.getByRole("button",{name:"Отправить",exact:true}).click();await receipt(3);assert.equal(posts.length,3);assert.equal(posts[2].parts[0].field,"files");assert.equal(posts[2].parts[0].name,"synthetic.txt");assert.deepEqual(posts[2].parts[0].bytes,bytes);
 await page.setViewportSize({width:390,height:844});await geometry("mobile",145);
 uploads=false;await page.reload();await page.waitForFunction(()=>document.querySelector(".messenger-message-editor")?.getAttribute("contenteditable")==="true");assert.equal(await clip.isVisible(),false);await editor.evaluate(el=>{const data=new DataTransfer();data.items.add(new File(["denied"],"denied.txt"));el.dispatchEvent(new ClipboardEvent("paste",{clipboardData:data,bubbles:true,cancelable:true}));});assert.equal(await dialog.count(),0);assert.equal(posts.length,3);
 assert.deepEqual(errors,[]);await context.close();console.log("PASS actual synthetic composer compact desktop/mobile, typed mention/emoji, live personal Enter behavior, length guard, attachment chooser/preview/multipart/permission");
} finally {await browser.close();}
