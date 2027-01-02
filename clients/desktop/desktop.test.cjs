const test=require("node:test"),assert=require("node:assert/strict");
const fs=require("node:fs/promises"),path=require("node:path"),os=require("node:os"),vm=require("node:vm");
const {randomUUID,webcrypto}=require("node:crypto");const {EventEmitter}=require("node:events");
const {OFFICIAL_ORIGIN,canonicalOrigin,sameOrigin,requestAllowed,probeServer,externalHttpURL}=require("./server-url.cjs");
const {Registry,partition,restoreUrl,sanitizeState}=require("./registry.cjs");
const {SHELL_URL,verifyShell,verifyGuest,tabContext,validEmojiPNG}=require("./ipc-security.cjs");
const {authenticatedFetcher,getSessionCookie}=require("./update-source.cjs");
const caps=["native-tabs-v1","native-prepare-leave-v1","native-session-v1"];
const compatible={product:"phara",protocolVersion:1,serverName:"Test Phara",capabilities:caps};
function json(value,options={}){return new Response(JSON.stringify(value),{headers:{"Content-Type":"application/json"},...options});}
async function isolated(t){const root=await fs.mkdtemp(path.join(os.tmpdir(),"phara-shell-test-"));t.after(()=>fs.rm(root,{recursive:true,force:true}));return root;}

test("strict canonical HTTPS address and exact port-aware guest policy",()=>{
  assert.equal(canonicalOrigin("HTTPS://Example.COM:443/"),"https://example.com");
  assert.equal(canonicalOrigin("https://[2001:db8::1]:8443"),"https://[2001:db8::1]:8443");
  assert.equal(canonicalOrigin("https://bücher.example"),"https://xn--bcher-kva.example");
  for(const raw of ["http://localhost","https://user@a.test","https://a.test/p","https://a.test?","https://a.test#","https://a.test//","https://a.test:","https://a.test:65536","https://a.test\\@b.test","https://%61.test"," https://a.test","https://a.test\n","https://a.test:abc","https://","file:///test","javascript:alert(1)","https://a.test/..","https://a.test:123:456"])assert.throws(()=>canonicalOrigin(raw),undefined,raw);
  const origin="https://a.test:8443";
  assert.equal(sameOrigin(`${origin}/reset#secret`,origin),true);
  for(const bad of ["https://a.test","https://a.test:8444","https://evil.test","https://u@a.test:8443","http://a.test:8443","data:text/html,test"])assert.equal(sameOrigin(bad,origin),false);
  assert.equal(requestAllowed("wss://a.test:8443/ws",origin,"webSocket"),true);
  assert.equal(requestAllowed("wss://a.test:8444/ws",origin,"webSocket"),false);
  assert.equal(requestAllowed("data:image/png;base64,abc",origin,"image"),true);
  assert.equal(requestAllowed("data:text/html,abc",origin,"mainFrame"),false);
  assert.equal(requestAllowed("blob:https://a.test:8443/id",origin,"image"),true);
  assert.equal(requestAllowed("blob:https://a.test:8443/id",origin,"mainFrame"),false);
  assert.equal(requestAllowed("file:///x",origin,"image"),false);
});
test("discovery omits credentials, rejects incompatible and oversized metadata",async()=>{
  let requested;
  assert.deepEqual(await probeServer("HTTPS://EXAMPLE.COM:443/",{fetcher:async(url,options)=>{requested={url,options};return json(compatible);}}),{origin:"https://example.com",name:"Test Phara"});
  assert.equal(requested.url,"https://example.com/api/client-info");assert.equal(requested.options.redirect,"error");assert.equal(requested.options.credentials,"omit");assert.deepEqual(requested.options.headers,{Accept:"application/json"});
  for(const bad of [{...compatible,product:"not-phara"},{...compatible,protocolVersion:2},{...compatible,capabilities:[]},{...compatible,serverName:"x".repeat(20000)}])await assert.rejects(probeServer("https://example.com",{fetcher:async()=>json(bad)}));
  await assert.rejects(probeServer("https://example.com",{fetcher:async()=>new Response("<h1>Phara</h1>")}),/server-unsupported/);
  await assert.rejects(probeServer("https://example.com",{fetcher:async()=>new Response(null,{status:302,headers:{Location:"https://other.invalid"}})}));
  await assert.rejects(probeServer("https://example.com",{fetcher:async()=>new Response(null,{status:404})}),/server-protocol-missing/);
  await assert.rejects(probeServer("https://example.com",{fetcher:async()=>{throw new Error("TLS invalid");}}),/server-unreachable/);
});
test("registry clean chooser, independent profiles/ports/tabs, atomic restore and safe persisted route",async t=>{
  const root=await isolated(t),r=new Registry(root);await r.load();assert.deepEqual(r.state.servers,[]);
  const a=r.add({origin:"https://localhost:8443",name:"A"}),b=r.add({origin:"https://localhost:8444",name:"B"});
  assert.notEqual(partition(a),partition(b));assert.equal(r.add({origin:a.origin,name:"duplicate"}),a);
  const tab=r.addTab(a);
  assert.equal(restoreUrl(a,tab),`https://localhost:8443/?nativeTab=new&service=launcher&nativeInstance=${tab.id}`);
  await r.save();
  const launcherRestore=new Registry(root);await launcherRestore.load();
  assert.equal(launcherRestore.tab(launcherRestore.get(a.id),tab.id).service,"launcher");
  Object.assign(tab,{service:undefined,spaceId:42,title:"Дизайн",emoji:"📁",url:"https://localhost:8443/reset#SECRET",token:"SECRET"});r.activate(a,tab);await r.save();
  const saved=await fs.readFile(r.file,"utf8");assert.ok(!saved.includes("SECRET"));
  const restored=new Registry(root);await restored.load();assert.equal(restored.state.activeServerId,a.id);assert.equal(restored.get(a.id).activeTabId,tab.id);
  assert.equal(restoreUrl(restored.get(a.id),restored.tab(restored.get(a.id),tab.id)),`https://localhost:8443/?space=42&nativeInstance=${tab.id}`);
  assert.equal(restoreUrl(restored.get(b.id),restored.get(b.id).tabs[0]),`https://localhost:8444/?nativeTab=new&nativeInstance=${restored.get(b.id).tabs[0].id}`);
  assert.notEqual(restored.get(a.id).tabs[0].id,restored.get(a.id).tabs[1].id);
  assert.throws(()=>sanitizeState({...restored.state,servers:[restored.get(a.id),{...restored.get(b.id),profileId:a.profileId}]}));
});
test("legacy migration exclusively official and removed profile never resurrects",async t=>{
  const root=await isolated(t);await fs.mkdir(path.join(root,"Partitions","phara"),{recursive:true});
  const r=new Registry(root);await r.load();const legacy=r.state.servers[0];assert.equal(legacy.origin,OFFICIAL_ORIGIN);assert.equal(partition(legacy),"persist:phara");
  assert.throws(()=>partition({...legacy,origin:"https://evil.example"}));
  r.removeServer(legacy);await r.save();const restored=new Registry(root);await restored.load();assert.equal(restored.state.servers.length,0);assert.equal(restored.state.retiredProfiles[0].profileId,"legacy");
  const newOfficial=restored.add({origin:OFFICIAL_ORIGIN,name:"Official"});assert.notEqual(partition(newOfficial),"persist:phara");restored.cleaned("legacy");await restored.save();
  await fs.writeFile(restored.file,"{broken");const broken=new Registry(root);await broken.load();assert.equal(broken.recoveryError,true);assert.equal(broken.state.servers.length,0);
});
test("exact sender and frame, stale tab and context validation",async t=>{
  const root=await isolated(t),r=new Registry(root);await r.load();const server=r.add({origin:"https://a.test:8443",name:"A"}),tab=server.tabs[0];
  const frame={processId:12,routingId:34,url:server.origin+"/?space=1"},contents={mainFrame:frame,isDestroyed:()=>false};
  const entry={server,tab,view:{webContents:contents}};
  const event={sender:contents,senderFrame:frame};assert.equal(verifyGuest(event,entry,r),entry);
  for(const bad of [{...event,sender:{}},{...event,senderFrame:{...frame,routingId:35}},{...event,senderFrame:{...frame,url:"https://a.test:8444/"}},{...event,senderFrame:null}])assert.throws(()=>verifyGuest(bad,entry,r));
  assert.throws(()=>verifyShell(event,contents));const shellFrame={processId:22,routingId:1,url:SHELL_URL},shell={mainFrame:shellFrame,isDestroyed:()=>false};verifyShell({sender:shell,senderFrame:shellFrame},shell);assert.throws(()=>verifyShell({sender:shell,senderFrame:{...shellFrame,url:SHELL_URL+"#other"}},shell));
  r.removeTab(server,tab);assert.throws(()=>verifyGuest(event,entry,r));
  assert.deepEqual(tabContext({signedIn:true,spaceId:7,title:"Name\u202e",emoji:"📁"}),{signedIn:true,spaceId:7,title:"Name",emoji:"📁"});
  assert.deepEqual(tabContext({signedIn:true,service:"launcher",spaceId:7,title:"private",emoji:"📁",emojiPNG:"private"}),{signedIn:true,service:"launcher",spaceId:null,title:"Приложения",emoji:""});
  assert.deepEqual(tabContext({signedIn:false,service:"launcher",spaceId:7,title:"private"}),{signedIn:false,spaceId:null,title:"",emoji:""});
  assert.equal(tabContext({signedIn:true,service:"https://attacker.invalid",spaceId:7}).service,undefined);
  assert.deepEqual(tabContext({signedIn:false,spaceId:7,title:"private",emoji:"📁"}),{signedIn:false,spaceId:null,title:"",emoji:""});assert.throws(()=>tabContext({signedIn:"true"}));
});
test("native emoji thumbnail must be a bounded static PNG and is never carried for a logged-out tab",()=>{
  const png="iVBORw0KGgoAAAANSUhEUgAAACAAAAAgCAYAAABzenr0AAAALklEQVR4nO3OIQEAAAgDsBckHIlPDMzE/NKdfoqAgICAgICAgICAgICAgMB34AD/pHCmmOyDPAAAAABJRU5ErkJggg==";
  assert.equal(validEmojiPNG(png),true);
  assert.equal(tabContext({signedIn:true,spaceId:7,title:"Space",emoji:"🖼️",emojiPNG:png}).emojiPNG,png);
  assert.equal(tabContext({signedIn:false,spaceId:7,emojiPNG:png}).emojiPNG,undefined);
  assert.equal(tabContext({signedIn:true,emojiPNG:png}).emojiPNG,undefined);
  for(const bad of ["https://example.test/emoji.png","data:image/svg+xml;base64,"+png,png+"junk","A".repeat(9000)])assert.equal(validEmojiPNG(bad),false);
  const bytes=Buffer.from(png,"base64");bytes.writeUInt32BE(64,16);assert.equal(validEmojiPNG(bytes.toString("base64")),false);
});
test("update fetch pinned to original profile, strict cookie/path and no redirect",async()=>{
  const cookieA={secure:true,httpOnly:true,hostOnly:true,path:"/",value:"A".repeat(43)},cookieB={...cookieA,value:"B".repeat(43)};
  let active=true,rotated=false;const urls=[],requests=[];
  const ses={cookies:{get:async query=>{requests.push(query);return [rotated?cookieB:cookieA];}}},other={cookies:{get:async()=>[cookieB]}};
  const origin="https://same.example:8443";
  const fetcher=authenticatedFetcher({session:ses,origin,assertSource:()=>{if(!active)throw new Error("session-expired");},fetcher:async(url,options)=>{urls.push({url,options});return json({});}});
  await fetcher(origin+"/api/client-releases/windows");
  assert.equal(requests[0].url,origin);assert.equal(urls[0].options.headers.Cookie,`__Host-phara_session=${cookieA.value}`);assert.equal(urls[0].options.redirect,"error");assert.equal(urls[0].options.credentials,"omit");
  for(const invalid of ["https://same.example:8444/api/client-releases/windows",origin+"/api/client-releases/windows?x=1",origin+"/api/other",origin+"/api/client-releases/android"])await assert.rejects(fetcher(invalid));assert.equal(urls.length,1);
  const fetchOther=authenticatedFetcher({session:other,origin:"https://same.example:8444",assertSource:()=>{},fetcher:async(url,options)=>{assert.match(options.headers.Cookie,/B{43}$/);return json({});}});await fetchOther("https://same.example:8444/api/auth/session");
  rotated=true;await assert.rejects(fetcher(origin+"/api/auth/session"),/session-expired/);assert.equal(urls.length,1);rotated=false;
  active=false;await assert.rejects(fetcher(origin+"/api/auth/session"),/session-expired/);
  const invalid=authenticatedFetcher({session:{cookies:{get:async()=>[{...cookieA,hostOnly:false}]}},origin,assertSource:()=>{},fetcher:async()=>{throw new Error("must not fetch");}});await assert.rejects(invalid(origin+"/api/auth/session"),/session-expired/);
});
test("guest bridge lifecycle is narrowly scoped and never exposed to a mismatched origin or subframe",async()=>{
  const source=await fs.readFile(path.join(__dirname,"preload.cjs"),"utf8"),origin="https://a.test:8443";
  const navigator={userActivation:{isActive:false}};let exposeCount=0; const ipcRenderer=new EventEmitter(),sent=[];ipcRenderer.send=(...args)=>sent.push(args);ipcRenderer.invoke=(...args)=>{sent.push(args);return Promise.resolve(true);};const apis={};
  const sandbox=(actual,main)=>({location:{origin:actual,protocol:"https:"},process:{isMainFrame:main,argv:[`--phara-guest-origin=${origin}`]},crypto:webcrypto,navigator,require:()=>({ipcRenderer,contextBridge:{exposeInMainWorld(name,value){exposeCount++;apis[name]=value;}}})});
  vm.runInNewContext(source,sandbox("https://a.test:8444",true));vm.runInNewContext(source,sandbox(origin,false));assert.equal(exposeCount,0);
  vm.runInNewContext(source,sandbox(origin,true));assert.equal(exposeCount,3);assert.deepEqual(Object.keys(apis).sort(),["pharaMedia","pharaNative","pharaShell"]);assert.equal(apis.pharaCalendar,undefined);assert.equal(apis.pharaMedia.mediaAvailable,false);assert.equal(apis.pharaMedia.screenAvailable,false);assert.equal(await apis.pharaMedia.arm("microphone",{}),false);await assert.rejects(apis.pharaMedia.startScreen({}));
  assert.equal((await apis.pharaNative.restoreCache("C:/untrusted.exe")).status,"cancelled");assert.equal(sent.length,0);
  const shell=apis.pharaShell;assert.equal(shell.addServer,undefined);shell.onPrepareLeave(()=>false);assert.equal(sent[0][0],"phara:prepare-leave-ready");
  const id=randomUUID();ipcRenderer.emit("phara:prepare-leave",{},id);await new Promise(resolve=>setImmediate(resolve));assert.deepEqual(sent.at(-1),["phara:prepare-leave-result",id,false]);
  shell.onPrepareLeave(()=>true);ipcRenderer.emit("phara:prepare-leave",{},id);await new Promise(resolve=>setImmediate(resolve));assert.deepEqual(sent.at(-1),["phara:prepare-leave-result",id,true]);
  assert.equal(await shell.prepareSessionEnd(),true);shell.sessionEnded();assert.deepEqual(sent.at(-1),["phara:session-ended"]);
  assert.equal(await shell.openExternal("https://example.test/"),false);
  navigator.userActivation.isActive=true;assert.equal(await shell.openExternal("https://example.test/"),true);
  assert.deepEqual(sent.at(-1),["phara:open-external","https://example.test/"]);
  assert.equal(await apis.pharaNative.restoreCache("C:/untrusted.exe"),true);assert.deepEqual(sent.at(-1),["phara:restore-cache"]);
  let invalidated=0;let checks=0;shell.onSessionInvalidated(()=>invalidated++);shell.onCheckUpdates(()=>checks++);ipcRenderer.emit("phara:session-invalidated",{});ipcRenderer.emit("phara:check-updates",{});assert.equal(invalidated,1);assert.equal(checks,1);
});

test("external URL opening allows only absolute HTTP(S) without credentials or control characters",()=>{
  assert.equal(externalHttpURL("https://example.test/a?q=1#x"),"https://example.test/a?q=1#x");
  assert.equal(externalHttpURL("http://localhost:3000/"),"http://localhost:3000/");
  for(const url of ["https:///","//example.test","javascript:alert(1)","data:text/html,test","file:///c:/","custom://x","https://user:pass@example.test","https://example.test/\n","https://a\\b.test","https://a.test:65536"])assert.equal(externalHttpURL(url),null,url);
});
test("messenger native context is exact current route, strips workspace metadata and restores messenger",()=>{const origin="https://phara.example",id="aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee";const context=tabContext({signedIn:true,service:"messenger",spaceId:7,title:"private task",emoji:"X",emojiPNG:"private"},origin+"/messenger/");assert.equal(context.service,"messenger");assert.equal(context.spaceId,null);assert.equal(context.emoji,"");assert.equal(context.emojiPNG,undefined);assert.throws(()=>tabContext({signedIn:true,service:"messenger"},origin+"/"));assert.throws(()=>tabContext({signedIn:true,service:"workspace"},origin+"/messenger/"));assert.equal(restoreUrl({origin},{id,service:"messenger",spaceId:7}),origin+"/messenger/?nativeInstance="+id);});


test("ambiguous native cookie and rotation while awaiting headers fail closed",async()=>{
 const origin="https://fixture.invalid",cookie={secure:true,httpOnly:true,hostOnly:true,path:"/",value:"A".repeat(43)},other={...cookie,value:"B".repeat(43)};
 for(const list of [[cookie,other],[cookie,{...cookie,value:"bad"}],[{...cookie,path:"/else"}]])assert.equal(await getSessionCookie({cookies:{get:async()=>list}},origin),undefined);
 let selected=cookie,cancelled=false;
 const f=authenticatedFetcher({session:{cookies:{get:async()=>[selected]}},origin,assertSource:()=>{},fetcher:async()=>{selected=other;return new Response(new ReadableStream({cancel(){cancelled=true;}}));}});
 await assert.rejects(f(origin+"/api/client-releases/windows"),/session-expired/);assert.equal(cancelled,true);
});


test("final native installer handoff rejects cookie changed while parsing response body",async()=>{
 const origin="https://fixture.invalid",cookie={secure:true,httpOnly:true,hostOnly:true,path:"/",value:"A".repeat(43)},other={...cookie,value:"B".repeat(43)};let selected=cookie;
 const f=authenticatedFetcher({session:{cookies:{get:async()=>[selected]}},origin,assertSource:()=>{},fetcher:async()=>json({email:"fixture@example.invalid"})});
 const response=await f(origin+"/api/auth/session");assert.ok(await response.json());await f.assertSession();selected=other;await assert.rejects(f.assertSession(),/session-expired/);
});


test("explicit logout scrubs same-server tab title/emoji without exposing or altering another server",async t=>{
 const root=await isolated(t),r=new Registry(root);await r.load();const a=r.add({origin:"https://a.test",name:"A"}),b=r.add({origin:"https://b.test",name:"B"});const first=a.tabs[0],hidden=r.addTab(a);Object.assign(first,{title:"Private A",emoji:"X",spaceId:7});Object.assign(hidden,{title:"Private B",emoji:"Y",service:undefined,spaceId:9});b.tabs[0].title="Other server";r.clearServerDisplay(a);await r.save();
 assert.equal(first.title,"Вход");assert.equal(hidden.title,"Вход");assert.equal(hidden.emoji,"");assert.equal(hidden.spaceId,9);assert.equal(b.tabs[0].title,"Other server");assert.ok(!(await fs.readFile(r.file,"utf8")).includes("Private"));
});
test("system console native context is a fixed root route, strips metadata, persists and restores",async t=>{
  const root=await isolated(t),r=new Registry(root);await r.load();const origin="https://phara.example",server=r.add({origin,name:"Fixture"}),tab=r.addTab(server);
  const valid=origin+"/?service=system-console";
  const context=tabContext({signedIn:true,accountId:7,service:"system-console",spaceId:8,title:"private",emoji:"private"},valid);
  assert.equal(context.spaceId,null);assert.equal(context.emoji,"");assert.notEqual(context.title,"private");assert.equal(context.service,"system-console");
  for(const url of [origin+"/",origin+"/messenger/?service=system-console",valid+"&service=workspace",valid+"&space=7"])assert.throws(()=>tabContext({signedIn:true,accountId:7,service:"system-console"},url));
  assert.throws(()=>tabContext({signedIn:true,service:"system-console"},valid));assert.throws(()=>tabContext({signedIn:true,accountId:7,service:"workspace"},valid));
  Object.assign(tab,context);await r.save();const restored=new Registry(root);await restored.load();const saved=restored.tab(restored.get(server.id),tab.id);assert.equal(saved.service,"system-console");assert.equal(saved.spaceId,null);assert.equal(saved.emoji,"");assert.equal(restoreUrl(server,saved),valid+"&nativeInstance="+tab.id);
});
