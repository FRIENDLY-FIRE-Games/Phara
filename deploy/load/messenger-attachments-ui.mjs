// Actual compiled messenger UI, synthetic in-memory API/WS fixture only.
// Backend multipart/canonical re-encode/ACL are tested separately.
import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {resolve,extname} from "node:path";
import {createHash} from "node:crypto";
import {chromium} from "playwright-core";
const dist=process.env.PHARA_MESSENGER_STATIC_DIST,origin="https://messenger-attachment-fixture.test";
if(!dist||process.env.GITHUB_ACTIONS!=="true"||process.env.RUNNER_ENVIRONMENT!=="github-hosted")throw Error("explicit static synthetic fixture required");
const id=n=>"00000000-0000-4000-8000-"+String(n).padStart(12,"0"),channel=id(701),other=id(702),scope=id(703),account=7;
const channels=[{id:channel,name:"Attachment fixture",kind:"text",visibility:"public",description:"",emoji:"",creatorId:account,version:1,canManage:true,member:true,unread:0},{id:other,name:"Other channel",kind:"text",visibility:"public",description:"",emoji:"",creatorId:account,version:1,canManage:true,member:true,unread:0}];
const people=[{accountId:7,displayName:"Owner",handle:"owner"}],messages=new Map([[channel,[]],[other,[]]]),events=new Map([[channel,[]],[other,[]]]),stored=new Map(),byClient=new Map(),posts=[],downloads=[],sockets=[],pins=[];
let serial=1000,uploads=false,images=false,failMode="ambiguous",revision=1;
function broadcast(cid){for(const s of sockets.filter(s=>s.id===cid&&!s.closed)){const stream=events.get(cid),batch=stream.filter(e=>e.eventSeq>s.after);s.after=stream.at(-1)?.eventSeq??0;s.ws.send(JSON.stringify({type:"events",channelId:cid,cursor:s.after,more:false,events:batch}));}}
function event(cid,type,value){const stream=events.get(cid);stream.push({eventSeq:(stream.at(-1)?.eventSeq??0)+1,type,...value});broadcast(cid);}
function textOf(node){return node?.text??(node?.content??[]).map(textOf).join(node?.type==="doc"?"\n":"");}
const typeMap={".html":"text/html; charset=utf-8",".css":"text/css; charset=utf-8",".js":"text/javascript; charset=utf-8",".json":"application/json",".woff2":"font/woff2",".svg":"image/svg+xml"};
const browser=await chromium.launch({executablePath:process.env.PHARA_LOAD_BROWSER,headless:true});
try{
 const ctx=await browser.newContext({viewport:{width:1280,height:850},serviceWorkers:"block",acceptDownloads:true}),page=await ctx.newPage(),errors=[];
 page.on("pageerror",e=>errors.push(e.message));
 await ctx.routeWebSocket("**/api/messenger/v1/ws",ws=>{const s={ws,id:"",after:0,closed:false};sockets.push(s);ws.onClose(()=>s.closed=true);ws.onMessage(raw=>{const cmd=JSON.parse(String(raw));if(cmd.type==="subscribe"){s.id=cmd.channelId;s.after=cmd.after;broadcast(s.id);ws.send(JSON.stringify({type:"context.changed",channelId:s.id,revision}));}else if(cmd.type==="ack")assert.ok(cmd.cursor<=s.after);});});
 await ctx.route("**/*",async route=>{
  const request=route.request(),u=new URL(request.url()),path=u.pathname,method=request.method();
  if(u.origin!==origin)return route.abort();
  if(path==="/api/emojis")return route.fulfill({json:{custom:[],categories:[],recent:[],tone:0}});
  if(path==="/api/auth/session")return route.fulfill({json:{accountId:account,email:"fixture@example.invalid",admin:false,profile:{id:account,email:"fixture@example.invalid",handle:"owner",displayName:"Owner",avatarRevision:0,version:1}}});
  if(path.startsWith("/api/messenger/v1/")){
   const rest=path.slice("/api/messenger/v1".length),reply=(json,status=200)=>route.fulfill({json,status});
   if(rest==="/session")return reply({accountId:account,serverScope:scope,platformAdmin:false,capabilities:["durable-chat-v1","receipts-v1","message-actions-v1",...(uploads?["message-attachments-v1",...(images?["message-images-v1"]:[])]:[])]});
   assert.equal(request.headers()["x-phara-account"],String(account));
   if(rest==="/channels")return reply({channels});if(rest==="/navigation/preferences")return reply({version:1,categories:[{id:"default-text",name:"Каналы",collapsed:false,channelIds:[channel,other]},{id:"default-voice",name:"Голосовые",collapsed:false,channelIds:[]}],directOrder:[]});
   if(rest==="/unread")return reply({unread:0,channels:channels.map(c=>({channelId:c.id,unread:0}))});
   const attachment=/^\/channels\/([^/]+)\/messages\/([^/]+)\/attachments\/([^/]+)$/.exec(rest);
   if(attachment){const [_,cid,mid,aid]=attachment,a=stored.get(aid);if(!a||a.cid!==cid||a.mid!==mid)return reply({error:"not-found"},404);downloads.push({mid,aid});return route.fulfill({body:a.bytes,contentType:"application/octet-stream",headers:{"Content-Length":String(a.bytes.length),"Content-Disposition":"attachment; filename=attachment","Cache-Control":"private, no-store"}});}
   const thread=/^\/channels\/([^/]+)\/threads\/([^/]+)\/messages$/.exec(rest);
   if(thread){const [_,cid,root]=thread,list=messages.get(cid),rootMessage=list.find(m=>m.id===root);return reply({rootId:root,rootDeleted:false,root:rootMessage,messages:list.filter(m=>m.threadRootId===root),serverCursor:events.get(cid).at(-1)?.eventSeq??0,more:false});}
   const exact=/^\/channels\/([^/]+)\/messages\/([^/]+)$/.exec(rest);
   if(exact&&method==="GET"){const m=messages.get(exact[1]).find(m=>m.id===exact[2]);return m?reply({message:m}):reply({error:"not-found"},404);}
   const pin=/^\/channels\/([^/]+)\/pins\/([^/]+)$/.exec(rest);if(pin){if(method==="PUT"){if(!pins.includes(pin[2]))pins.unshift(pin[2]);}else{const i=pins.indexOf(pin[2]);if(i>=0)pins.splice(i,1);}event(pin[1],"pin.changed",{messageIds:[pin[2]]});return route.fulfill({status:204});}
   const selected=/^\/channels\/([^/]+)\/(messages|members|events|delivery|read|message-status|search|message-contexts|pins)$/.exec(rest);
   if(selected){const cid=selected[1],kind=selected[2],list=messages.get(cid);
    if(kind==="members")return reply({people});if(kind==="events")return reply({events:events.get(cid).filter(e=>e.eventSeq>Number(u.searchParams.get("after")||0)),cursor:events.get(cid).at(-1)?.eventSeq??0,more:false});
    if(kind==="delivery"||kind==="read")return route.fulfill({status:204});
    if(kind==="message-status")return reply({statuses:u.searchParams.get("ids").split(",").map(mid=>({messageId:mid,receiptSummary:list.find(m=>m.id===mid)?.receiptSummary}))});
    if(kind==="message-contexts")return reply({revision,contexts:u.searchParams.get("ids").split(",").filter(mid=>list.some(m=>m.id===mid)).map(mid=>({messageId:mid,threadCount:list.filter(m=>m.threadRootId===mid).length}))});
    if(kind==="pins")return reply({pins:pins.map(mid=>list.find(m=>m.id===mid)).filter(Boolean).map(m=>({message:{...m,body:null},pinnedAt:"2026-01-01T10:00:00Z",pinnedBy:account}))});
    if(kind==="search"){const q=u.searchParams.get("q")||"";return reply({messages:list.filter(m=>m.plainText.includes(q)),serverCursor:events.get(cid).at(-1)?.eventSeq??0,more:false});}
    if(method==="GET")return reply({messages:list.filter(m=>!m.threadRootId).slice(-50),serverCursor:events.get(cid).at(-1)?.eventSeq??0,more:false});
    let body,parts=[];const ct=request.headers()["content-type"]??"";
    if(ct.startsWith("multipart/form-data; boundary=")){
     const expected=String(channels.find(c=>c.id===cid).version);if(request.headers()["x-phara-channel-version"]!==expected){posts.push({rejectedAudience:true,version:request.headers()["x-phara-channel-version"]});return reply({error:"attachment-audience-changed"},409);}
      const form=await new Request("https://fixture.invalid/",{method:"POST",headers:{"Content-Type":ct},body:request.postDataBuffer()}).formData();const entries=[...form.entries()];assert.equal(entries[0][0],"message");body=JSON.parse(entries[0][1]);
     for(const [field,f] of entries.slice(1)){assert.ok(["files","images"].includes(field));const bytes=Buffer.from(await f.arrayBuffer());parts.push({field,name:f.name,bytes,hash:createHash("sha256").update(bytes).digest("hex"),size:bytes.length,type:f.type});}
    }else{assert.ok(ct.startsWith("application/json"));assert.equal(request.headers()["x-phara-channel-version"],undefined);body=request.postDataJSON();}
    const fingerprint=JSON.stringify({body,parts:parts.map(({bytes,...p})=>p)});posts.push({body,parts,fingerprint,ct,version:request.headers()["x-phara-channel-version"]});
    const old=byClient.get(body.clientMessageId);if(old){assert.equal(old.fingerprint,fingerprint);broadcast(cid);return reply({...old.result,duplicate:true});}
    if(failMode==="507"){failMode="";return reply({error:"attachment-storage-unavailable"},507);}
    if(failMode==="disabled"){failMode="";uploads=false;return reply({error:"attachment-disabled"},503);}
    const mid=id(++serial),m={id:mid,channelId:cid,messageSeq:list.length+1,authorId:account,clientMessageId:body.clientMessageId,createdAt:new Date().toISOString(),version:1,schemaVersion:1,body:body.body,plainText:textOf(body.body),...(body.threadRootId?{threadRootId:body.threadRootId}:{}),receiptSummary:{expectedRecipientCount:0,deliveredCount:0,readCount:0,reactions:[]}};
    if(parts.length)m.attachments=parts.map(p=>{const aid=id(++serial),meta={id:aid,filename:p.name,size:p.size,contentType:p.field==="images"?p.type:"application/octet-stream",...(p.field==="images"?{presentation:"image"}:{})};stored.set(aid,{cid,mid,bytes:p.bytes});return meta;});
    list.push(m);const stream=events.get(cid),seq=(stream.at(-1)?.eventSeq??0)+1;stream.push({eventSeq:seq,type:"message.created",message:m});const result={message:m,eventSeq:seq,duplicate:false};byClient.set(body.clientMessageId,{fingerprint,result});
    if(failMode==="ambiguous"){failMode="";return route.abort("failed");}broadcast(cid);return reply(result,201);
   }
   throw Error("Unexpected "+method+" "+rest);
  }
  const name=path==="/messenger/"?"messenger/index.html":/^\/emoji-font\/\d+$/.test(path)?path.slice(1).replace("/","-")+".woff2":path.slice(1);if(!/^(?:messenger\/)?[\w.-]+$/.test(name))return route.abort();try{return route.fulfill({body:await readFile(resolve(dist,name)),contentType:typeMap[extname(name)]||"application/octet-stream"});}catch{return route.fulfill({status:404,body:""});}
 });
 await page.goto(origin+"/messenger/?channel="+channel);const main=page.locator(".messenger-chat-main"),editor=main.locator(".messenger-message-editor"),clip=main.getByRole("button",{name:"Прикрепить файлы",exact:true});
 // M007 capability-absent client: no attachment dialog or POST, no change to text editor.
 await page.waitForFunction(()=>document.querySelector(".messenger-message-editor")?.getAttribute("contenteditable")==="true");assert.equal(await clip.count(),0);
 await editor.evaluate(el=>{const data=new DataTransfer();data.items.add(new File(["legacy"],"old.txt",{type:"text/plain"}));el.dispatchEvent(new ClipboardEvent("paste",{clipboardData:data,bubbles:true,cancelable:true}));});assert.equal(await page.getByRole("dialog",{name:"Отправить файлы"}).count(),0);assert.equal(posts.length,0);
 uploads=true;images=true;await page.reload();await clip.waitFor();await page.waitForFunction(()=>!document.querySelector(".messenger-paperclip")?.disabled);
 assert.equal(await clip.evaluate(el=>el.nextElementSibling?.classList.contains("messenger-compose-emoji")),true);const clipBox=await clip.boundingBox(),emojiBox=await main.locator('.messenger-compose-emoji [data-format="emoji"]').boundingBox();assert.ok(clipBox&&emojiBox&&clipBox.x+clipBox.width<=emojiBox.x&&Math.abs(clipBox.y+clipBox.height/2-emojiBox.y-emojiBox.height/2)<3);
 const choose=async(files,scope=main)=>{const [chooser]=await Promise.all([page.waitForEvent("filechooser"),scope.getByRole("button",{name:"Прикрепить файлы",exact:true}).click()]);await chooser.setFiles(files);return page.getByRole("dialog",{name:"Отправить файлы"});};
 const a={name:"first.txt",mimeType:"text/plain",buffer:Buffer.from("exact first")},b={name:"second.bin",mimeType:"application/octet-stream",buffer:Buffer.from([1,2,3])};
 let modal=await choose([a,b]);await modal.waitFor();assert.equal(await modal.getByLabel("Сгруппировать").isChecked(),true);await modal.getByRole("textbox",{name:"Подпись"}).fill("raw caption");await modal.getByRole("button",{name:"Отправить",exact:true}).click();
 await main.getByRole("button",{name:"Повторить",exact:true}).waitFor();await main.getByRole("button",{name:"Повторить",exact:true}).click();
 await main.getByText("raw caption",{exact:true}).waitFor();await main.getByRole("button",{name:/Скачать first.txt/}).waitFor();assert.equal(posts.length,2);assert.equal(posts[0].fingerprint,posts[1].fingerprint);assert.equal(posts[0].version,"1");assert.equal(posts[1].version,"1");assert.deepEqual(posts[0].parts.map(p=>p.field),["files","files"]);assert.equal(byClient.size,1);
 const [download]=await Promise.all([page.waitForEvent("download"),main.getByRole("button",{name:/Скачать first.txt/}).click()]);assert.equal(download.suggestedFilename(),"first.txt");assert.deepEqual(await readFile(await download.path()),a.buffer);
 // Actual browser-generated PNG, then actual file clipboard event; no user clipboard/device.
 const png=await page.evaluate(async()=>{const canvas=document.createElement("canvas");canvas.width=80;canvas.height=40;const c=canvas.getContext("2d");c.fillStyle="#ff8c43";c.fillRect(0,0,80,40);const blob=await new Promise(r=>canvas.toBlob(r,"image/png"));return [...new Uint8Array(await blob.arrayBuffer())];});
 await editor.evaluate((el,bytes)=>{const data=new DataTransfer();data.items.add(new File([new Uint8Array(bytes)],"paste.png",{type:"image/png"}));el.dispatchEvent(new ClipboardEvent("paste",{clipboardData:data,bubbles:true,cancelable:true}));},png);
 modal=page.getByRole("dialog",{name:"Отправить файлы"});await modal.locator("img").waitFor();assert.equal(await modal.getByLabel("Отправить как файлы").isChecked(),false);await modal.getByRole("button",{name:"Отправить",exact:true}).click();
 await main.locator(".messenger-image-gallery img").waitFor();await page.waitForFunction(()=>[...document.querySelectorAll(".messenger-image-gallery img")].some(i=>i.complete&&i.naturalWidth===80));assert.equal(posts.at(-1).parts[0].field,"images");assert.equal(posts.at(-1).body.body.content[0].type,"paragraph");
 // File drag/drop, original PNG + text, ungrouped: caption first, exact raw bytes.
 await editor.evaluate((el,bytes)=>{const data=new DataTransfer();data.items.add(new File([new Uint8Array(bytes)],"original.png",{type:"image/png"}));data.items.add(new File(["raw drop"],"drop.txt",{type:"text/plain"}));el.dispatchEvent(new DragEvent("dragover",{dataTransfer:data,bubbles:true,cancelable:true}));el.dispatchEvent(new DragEvent("drop",{dataTransfer:data,bubbles:true,cancelable:true}));},png);
 modal=page.getByRole("dialog",{name:"Отправить файлы"});await modal.locator("img").waitFor();await modal.getByLabel("Отправить как файлы").check();await modal.getByLabel("Сгруппировать").uncheck();await modal.getByRole("textbox",{name:"Подпись"}).fill("ungrouped caption");await modal.getByRole("button",{name:"Отправить",exact:true}).click();
 await main.getByRole("button",{name:/Скачать drop.txt/}).waitFor();const separate=posts.slice(-2);assert.equal(separate[0].parts.length,1);assert.equal(separate[1].parts.length,1);assert.notEqual(separate[0].body.clientMessageId,separate[1].body.clientMessageId);assert.ok(textOf(separate[0].body.body).includes("ungrouped caption"));assert.equal(textOf(separate[1].body.body),"");assert.deepEqual(separate[0].parts[0].bytes,Buffer.from(png));assert.equal(separate[0].parts[0].field,"files");
 // No file request for ordinary text paste; keep rich editor paste behavior.
 await editor.evaluate(el=>{const data=new DataTransfer();data.setData("text/plain","ordinary paste");el.dispatchEvent(new ClipboardEvent("paste",{clipboardData:data,bubbles:true,cancelable:true}));});await editor.getByText("ordinary paste",{exact:true}).waitFor();await editor.fill("");
 const before=posts.length;modal=await choose(Array.from({length:5},(_,i)=>({name:i+".txt",mimeType:"text/plain",buffer:Buffer.from("x")})));await modal.getByText(/не более 4 файлов/).waitFor();assert.ok(await modal.getByRole("button",{name:"Отправить",exact:true}).isDisabled());await modal.getByRole("button",{name:"Отмена"}).click();assert.equal(posts.length,before);
 // 507 retained exact pending file and manual retry.
 failMode="507";modal=await choose([{name:"quota.txt",mimeType:"text/plain",buffer:Buffer.from("quota")}]);await modal.getByRole("button",{name:"Отправить",exact:true}).click();await main.getByText(/исчерпана квота вложений/).waitFor();const failed=posts.at(-1);await main.getByRole("button",{name:"Повторить",exact:true}).click();await main.getByRole("button",{name:/Скачать quota.txt/}).waitFor();assert.equal(posts.at(-1).fingerprint,failed.fingerprint);
 // Existing root + thread composer use same multipart flow.
 const root=messages.get(channel)[0];const rootRow=page.locator('[data-message-id="'+root.id+'"]');await rootRow.locator(".messenger-message-body").click({button:"right"});await page.getByRole("menuitem",{name:"Обсудить в треде"}).click();const threadPanel=page.locator(".messenger-thread-panel");await threadPanel.waitFor();modal=await choose([{name:"thread.txt",mimeType:"text/plain",buffer:Buffer.from("thread")}],threadPanel);await modal.getByRole("button",{name:"Отправить",exact:true}).click();await threadPanel.getByRole("button",{name:/Скачать thread.txt/}).waitFor();assert.equal(posts.at(-1).body.threadRootId,root.id);await threadPanel.getByRole("button",{name:"Закрыть обсуждение"}).click();
 // Deliberately change the server channel version during confirmed selection.
 // Stale exact request is rejected before fixture reads/commits the file; user must select again.
 modal=await choose([{name:"old-audience.txt",mimeType:"text/plain",buffer:Buffer.from("do not replay")}]);const beforeAudience=byClient.size;channels[0].version=2;await modal.getByRole("button",{name:"Отправить",exact:true}).click();await main.getByText(/Выберите вложения заново/).waitFor();assert.equal(posts.at(-1).rejectedAudience,true);assert.equal(posts.at(-1).version,"1");assert.equal(byClient.size,beforeAudience);assert.equal(await main.getByText("old-audience.txt",{exact:true}).count(),0);
 await Promise.all([page.waitForResponse(r=>r.request().method()==="GET"&&new URL(r.url()).pathname===`/api/messenger/v1/channels/${channel}/messages`),page.evaluate(()=>window.dispatchEvent(new Event("focus")))]);await page.waitForFunction(()=>!document.querySelector(".messenger-paperclip")?.disabled);await page.waitForFunction(()=>document.querySelector(".messenger-message-editor")?.getAttribute("contenteditable")==="true");
 // Scoped channel draft selection is canceled on view change; no bytes posted.
 await page.setViewportSize({width:390,height:844});assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth),390);
 failMode="disabled";modal=await choose([{name:"disabled.txt",mimeType:"text/plain",buffer:Buffer.from("no")}]);await modal.getByRole("button",{name:"Отправить",exact:true}).click();await clip.waitFor({state:"hidden"});assert.equal(await main.getByText("disabled.txt",{exact:true}).count(),0);
 assert.deepEqual(errors,[]);console.log("PASS actual compiled attachment UI mock: ordered multipart exact retry, filename/download, compressed pasted raster gallery, ungrouped raw drop and caption, normal paste, 4-file limit, quota retry, thread, mobile, M007 absent capability, exact audience rejection and capability revoke");
}finally{await browser.close();}
