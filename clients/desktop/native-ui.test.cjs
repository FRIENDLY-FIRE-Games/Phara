const {test}=require("node:test");
const assert=require("node:assert/strict");
const {nativeHandler,allowRequest,bundledPartition,canNavigate}=require("./native-ui.cjs");
const origin="https://phara.example:8443", assets=new Map([["/",{mime:"text/html",bytes:Buffer.from("<main>bundled</main>")}],["/app.js",{mime:"text/javascript",bytes:Buffer.from("fixture")}],["/messenger/",{mime:"text/html",bytes:Buffer.from("<main>chat</main>")}] ]);
test("bundled UI stays local; only API traffic reaches the exact selected origin",async()=>{
  const calls=[],session={fetch:async(req,opts)=>{calls.push({req,opts});return new Response("API fixture");}};
  const handler=nativeHandler(session,origin,assets);
  let response=await handler(new Request(origin+"/?space=1"));
  assert.equal(await response.text(),"<main>bundled</main>");
  assert.match(response.headers.get("content-security-policy"),/worker-src 'none'/);
  assert.match(response.headers.get("content-security-policy"),/script-src https:\/\/phara\.example:8443\/app\.js/);
  assert.equal((await handler(new Request(origin+"/app.js?v=1"))).status,200);
  assert.equal((await handler(new Request(origin+"/messenger/"))).status,200);
  assert.equal((await handler(new Request(origin+"/app.js",{method:"POST"}))).status,404);
  for(const url of [origin+"/workspace-shell-worker.js",origin+"/evil.js",origin+"/api/a%2fb","https://phara.example/api/auth/session","https://different.example/api/auth/session"]){assert.equal((await handler(new Request(url))).status,404);}
  assert.equal(calls.length,0);
  response=await handler(new Request(origin+"/api/auth/session",{credentials:"include"}));assert.equal(await response.text(),"API fixture");
  assert.equal(calls.length,1);assert.deepEqual(calls[0].opts,{bypassCustomProtocolHandlers:true,redirect:"error",credentials:"include"});
  const failing=nativeHandler({fetch:async()=>{throw Error("redirect");}},origin,assets);assert.equal((await failing(new Request(origin+"/api/auth/session"))).status,502);
});
test("no arbitrary same-origin executable/API navigation or cross-port cookies",()=>{
  assert.equal(canNavigate(origin+"/?native=1",origin),true);
  assert.equal(canNavigate(origin+"/api/auth/session",origin),false);
  assert.equal(allowRequest(origin+"/api/document-images/x",origin,"image",assets),true);
  assert.equal(allowRequest(origin+"/api/auth/session",origin,"xhr",assets),true);
  for(const type of ["script","stylesheet","mainFrame","subFrame"])assert.equal(allowRequest(origin+"/api/auth/session",origin,type,assets),false);
  assert.equal(allowRequest("wss://phara.example:8443/api/messenger/v1/ws",origin,"webSocket",assets),true);
  assert.equal(allowRequest("wss://phara.example:8443/other",origin,"webSocket",assets),false);
  assert.equal(allowRequest("https://phara.example/api/auth/session",origin,"xhr",assets),false);
  const server={origin,profileId:"12345678-1234-1234-1234-123456789abc"};assert.match(bundledPartition(server),/^persist:phara-bundled-v1-/);
  assert.notEqual(bundledPartition(server),require("./registry.cjs").partition(server));
});

test("unsafe bundled API calls preserve only browser-owned exact origin",async()=>{
  const calls=[],session={fetch:async(req,opts)=>{calls.push({req,opts});return new Response("API fixture");}};
  const handler=nativeHandler(session,origin,assets);
  function post(initiator, supplied, mode="cors", url=origin+"/api/auth/login"){
    const request=new Request(url,{method:"POST",body:"{}",mode,headers:supplied===undefined?{}:{Origin:supplied}});
    if(initiator!==undefined)Object.defineProperty(request,"initiatorOrigin",{value:initiator});
    return request;
  }
  for(const request of [post(undefined),post("null"),post("https://other.example"),post(origin,"https://other.example"),post(origin,"null"),post(origin,undefined,"no-cors"),post(origin,undefined,"cors","https://other.example/api/auth/login")])assert.equal((await handler(request)).status,404);
  assert.equal(calls.length,0);
  for(const supplied of [undefined,origin])assert.equal((await handler(post(origin,supplied))).status,200);
  assert.equal(calls.length,2);
  for(const {opts} of calls){assert.equal(opts.headers.get("origin"),origin);assert.equal(opts.redirect,"error");assert.equal(opts.bypassCustomProtocolHandlers,true);}
});

test("loaded native manifest validates every asset digest and fails closed on tampering",async t=>{
  const fs=require("node:fs/promises"),path=require("node:path"),os=require("node:os");
  const {assets:routes,stageNativeUI}=await import("../../web/stage-native-ui.mjs");
  const temp=await fs.mkdtemp(path.join(os.tmpdir(),"phara-native-integrity-")),owned=await fs.realpath(temp),root=await fs.realpath(os.tmpdir());
  t.after(async()=>{if(path.dirname(owned)===root&&path.basename(owned).startsWith("phara-native-integrity-")&&await fs.realpath(temp)===owned)await fs.rm(owned,{recursive:true});});
  const source=path.join(temp,"dist"),dest=path.join(temp,"native-ui");await fs.mkdir(source);
  for(const [,name] of routes){await fs.mkdir(path.dirname(path.join(source,name)),{recursive:true});await fs.writeFile(path.join(source,name),name);}
  await stageNativeUI(source,dest);const {readBundle}=require("./native-ui.cjs");assert.equal((await readBundle(dest)).size,routes.length);
  await fs.writeFile(path.join(dest,"app.js"),"tampered asset");await assert.rejects(readBundle(dest),/native-ui-integrity/);
});
