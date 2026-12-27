import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
async function compiled(entry){const result=await build({entryPoints:[entry],bundle:true,format:"esm",platform:"node",write:false});return import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));}
const model=await compiled("src/messenger/attachment-model.ts"),dialog=await compiled("src/messenger/attachment-dialog.ts"),{MessengerAPI,MessengerError}=await compiled("src/messenger/api.ts");
const id=n=>"00000000-0000-4000-8000-"+String(n).padStart(12,"0"),empty={type:"doc",content:[{type:"paragraph"}]};
const file=(name,text="abc",type="application/octet-stream")=>new File([text],name,{type});
test("file constraints, UTF8 names, Windows basenames and grouped totals",()=>{
 for(const bad of ["../evil","CON.txt","nul","LPT².log","name. ","a\u202eb","a\0b","a:b","bad/xx","a".repeat(193),"\ud800"])assert.equal(model.validAttachmentFilename(bad),false,bad);
 assert.equal(model.validAttachmentFilename("пример 🦑.txt"),true);
 const big=new File([new Uint8Array(5*1024*1024)],"five.dat");assert.equal(model.attachmentFilesError([big]),undefined);
 assert.ok(model.attachmentFilesError([big,big]));assert.equal(model.attachmentFilesError([big,big],false),undefined);
 assert.ok(model.attachmentFilesError([new File([],"empty")]));
 assert.ok(model.attachmentFilesError(Array.from({length:5},(_,i)=>file(i+".txt"))));
});
test("multipart stable order, original metadata/bytes and canonical images part; no inline raw presentation",async()=>{
 const raw=file("a.txt","raw"),original=file("photo.png","source","image/png"),image=model.markCanonicalImage(file("photo.png","encoded","image/png"),original);
 const payload={clientMessageId:id(1),schemaVersion:1,body:empty};
 const one=model.attachmentForm(payload,[raw,image]),two=model.attachmentForm(payload,[raw,image]);
 assert.deepEqual([...one.keys()],["message","files","images"]);assert.equal(one.get("message"),two.get("message"));
 assert.equal(await one.get("files").text(),"raw");assert.equal(await two.get("images").text(),"encoded");assert.equal(model.originalAttachment(image),original);
 const a={id:id(2),filename:"p.png",size:9,contentType:"image/png"};
 assert.equal(model.validAttachments([a]),true);assert.equal(model.validAttachments([{...a,presentation:"image"}]),true);
 assert.equal(model.validAttachments([{...a,presentation:"image",contentType:"image/svg+xml"}]),false);assert.equal(model.validAttachments([a,a]),false);
});
test("bounded PNG/JPEG header dimensions before decoding; unsupported content never an image",()=>{
 const png=new Uint8Array(24);png.set([137,80,78,71,13,10,26,10]);const v=new DataView(png.buffer);v.setUint32(8,13);v.setUint32(12,0x49484452);v.setUint32(16,4000);v.setUint32(20,3000);
 assert.deepEqual(dialog.imageHeader(png),{type:"image/png",width:4000,height:3000});assert.deepEqual(dialog.imageDimensions(dialog.imageHeader(png)),{width:2048,height:1536});
 v.setUint32(16,100000);assert.equal(dialog.imageDimensions(dialog.imageHeader(png)),undefined);
 assert.equal(dialog.imageHeader(new TextEncoder().encode("<svg>")),undefined);
 const jpeg=Uint8Array.from([255,216,255,192,0,8,8,0,32,0,64,3]);assert.deepEqual(dialog.imageHeader(jpeg),{type:"image/jpeg",width:64,height:32});
});
test("MessengerAPI sends FormData without overriding boundary; explicit bounded binary download",async()=>{
 const calls=[];let capabilities=["message-attachments-v1","message-images-v1"];let downloadResponse;
 const api=new MessengerAPI(async(path,options)=>{calls.push({path,options});if(path.endsWith("/session"))return Response.json({accountId:7,serverScope:id(9),capabilities,platformAdmin:false});if(path.includes("/attachments/"))return downloadResponse??new Response(new Uint8Array([1,2,3]),{headers:{"Content-Type":"application/octet-stream","Content-Length":"3"}});return Response.json({ok:true});});
 await api.session();
 const form=model.attachmentForm({clientMessageId:id(3),schemaVersion:1,body:empty},[file("x.bin")]);await api.requestJSON("/channels/"+id(1)+"/messages","POST",form,undefined,12);
 const request=calls.at(-1);assert.equal(request.options.body,form);assert.equal(request.options.headers.get("Content-Type"),null);assert.equal(request.options.headers.get("X-Phara-Account"),"7");assert.equal(request.options.headers.get("X-Phara-Channel-Version"),"12");assert.equal(request.options.credentials,"same-origin");
 await api.requestJSON("/channels/"+id(1)+"/messages","POST",{body:empty});assert.equal(calls.at(-1).options.headers.get("Content-Type"),"application/json");assert.equal(calls.at(-1).options.headers.get("X-Phara-Channel-Version"),null);
 const blocked=calls.length;for(const invalid of [undefined,0,-1,1.5,NaN,Number.MAX_SAFE_INTEGER+1])await assert.rejects(api.requestJSON("/channels/"+id(1)+"/messages","POST",form,undefined,invalid));assert.equal(calls.length,blocked);
 const blob=await api.downloadAttachment(id(1),id(2),id(3),3);assert.equal(blob.type,"application/octet-stream");assert.deepEqual([...new Uint8Array(await blob.arrayBuffer())],[1,2,3]);assert.equal(calls.at(-1).options.headers["X-Phara-Account"],"7");assert.equal(calls.at(-1).options.redirect,"error");
 downloadResponse=new Response(new Uint8Array([1,2,3,4]),{headers:{"Content-Type":"application/octet-stream"}});await assert.rejects(api.downloadAttachment(id(1),id(2),id(3),3));
 downloadResponse=new Response("bad",{status:429,headers:{"Retry-After":"3"}});await assert.rejects(api.downloadAttachment(id(1),id(2),id(3),3),e=>e.status===429&&e.retryAfterSeconds===3);
 capabilities=[];await api.session();const before=calls.length;await assert.rejects(api.requestJSON("/channels/"+id(1)+"/messages","POST",form),e=>e.status===503);assert.equal(calls.length,before);
});

test("queued attachment scope and byte bounds do not silently reuse a changed audience",()=>{
 const channel={id:id(1),kind:"text",visibility:"private",name:"synthetic",description:"",emoji:"",creatorId:7,version:4,canManage:true,member:true};
 assert.ok(model.attachmentAudienceCurrent(channel,{...channel}));
 for(const c of [undefined,{...channel,version:5},{...channel,member:false},{...channel,visibility:"public"},{...channel,id:id(2)}])assert.equal(model.attachmentAudienceCurrent(channel,c),false);
 const big=new File([new Uint8Array(5*1024*1024)],"five.dat"),items=[[{files:[big,big]}],[{files:[big]}]];
 assert.equal(model.pendingAttachmentFits(items,[new File([new Uint8Array(1024*1024)],"one.dat")]),true);assert.equal(model.pendingAttachmentFits(items,[big]),false);
});

test("animated PNG or truncated pre-pixel header is not a still preview",()=>{
 const p=new Uint8Array(8+25+8+12);const v=new DataView(p.buffer);v.setUint32(8,13);v.setUint32(12,0x49484452);v.setUint32(33,8);v.setUint32(37,0x6163544c);assert.equal(dialog.staticPNGBeforePixels(p),false);v.setUint32(37,0x49444154);assert.equal(dialog.staticPNGBeforePixels(p),true);assert.equal(dialog.staticPNGBeforePixels(p.slice(0,38)),false);
});
