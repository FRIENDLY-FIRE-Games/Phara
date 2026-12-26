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
