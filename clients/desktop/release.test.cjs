const test = require("node:test");
const assert = require("node:assert/strict");
const { generateKeyPairSync, sign, createHash } = require("node:crypto");
const fs = require("node:fs/promises");
const os = require("node:os");
const path = require("node:path");
const { ORIGIN, signedPayload, validateRelease, jsonResponse, downloadVerified } = require("./release.cjs");

const { privateKey, publicKey } = generateKeyPairSync("rsa",{modulusLength:2048});
const pub = publicKey.export({format:"der",type:"spki"});
const data = Buffer.from("synthetic signed installer");
const release = { platform:"windows", version:"1.0.7", build:7, size:data.length,
  sha256:createHash("sha256").update(data).digest("hex"),
  downloadPath:"/api/client-releases/windows/1.0.7/download" };
release.signature = sign("sha256",Buffer.from(signedPayload(release)),privateKey).toString("base64");

test("checks version, signed bytes, platform, fixed path and rollback", () => {
  assert.equal(validateRelease(release,"1.0.7",6,pub),release);
  for (const patch of [{size:1},{sha256:"a".repeat(64)},{platform:"android"},{version:"1.0.8"},{build:8},
    {downloadPath:"https://other.invalid/setup.exe"},{signature:"wrong"}]) {
      assert.throws(() => validateRelease({...release,...patch},"1.0.7",6,pub));
  }
  assert.throws(() => validateRelease(release,"1.0.7",7,pub));
  assert.throws(() => validateRelease(release,"1.0.8",6,pub));
});

test("bounds metadata and refuses unavailable releases",async () => {
  assert.deepEqual(await jsonResponse(new Response(JSON.stringify(release))),release);
  await assert.rejects(jsonResponse(new Response("unauthorized",{status:401})));
  await assert.rejects(jsonResponse(new Response("x".repeat(16385))));
});

test("streams exact authenticated installer and removes invalid package",async () => {
  const root = await fs.mkdtemp(path.join(os.tmpdir(),"phara-desktop-test-"));
  try {
    const fetcher = async url => {
      assert.equal(url,ORIGIN+release.downloadPath);
      return new Response(data,{headers:{"content-length":String(data.length)}});
    };
    const reports = [];
    const file = await downloadVerified(fetcher,release,root,value => reports.push(value));
    assert.deepEqual(reports,[{stage:"downloading",received:0,total:data.length},
      {stage:"downloading",received:data.length,total:data.length},{stage:"verifying"}]);
    assert.deepEqual(await fs.readFile(file),data);
    await fs.rm(file);
    // The signed size remains authoritative even without Content-Length.
    const chunks = [data.subarray(0,4),data.subarray(4,11),data.subarray(11)];
    const chunked = async () => new Response(new ReadableStream({pull(controller) {
      if (chunks.length) controller.enqueue(chunks.shift()); else controller.close();
    }}));
    reports.length=0;
    const streamed = await downloadVerified(chunked,release,root,value=>reports.push(value));
    assert.deepEqual(reports,[{stage:"downloading",received:0,total:data.length},
      ...[4,11,data.length].map(received => ({stage:"downloading",received,total:data.length})),{stage:"verifying"}]);
    assert.deepEqual(await fs.readFile(streamed),data);
    await fs.rm(streamed);
    await assert.rejects(downloadVerified(async () => new Response(Buffer.alloc(data.length)),release,root));
    await assert.rejects(fs.stat(file));
    await assert.rejects(downloadVerified(async () => new Response(Buffer.alloc(data.length+1)),release,root));
    await assert.rejects(fs.stat(file));
    await assert.rejects(downloadVerified(async () => new Response("",{status:401}),release,root));
  } finally { await fs.rm(root,{recursive:true,force:true}); }
});


test("preload reports progress only to the requesting renderer callback and removes listeners",async () => {
  const { EventEmitter } = require("node:events");
  const { webcrypto } = require("node:crypto");
  const vm = require("node:vm");
  const ipcRenderer = new EventEmitter();
  let api, request, finish, fail;
  ipcRenderer.invoke = (...args) => {
    request=args;
    return new Promise((resolve,reject) => { finish=resolve; fail=reject; });
  };
  const source = await fs.readFile(path.join(__dirname,"preload.cjs"),"utf8");
  vm.runInNewContext(source,{location:{origin:ORIGIN,protocol:"https:"},process:{isMainFrame:true,argv:[`--phara-guest-origin=${ORIGIN}`]},crypto:webcrypto,
    require:name => { assert.equal(name,"electron"); return {ipcRenderer,contextBridge:{exposeInMainWorld(name,value) {
      if(name==="pharaNative")api=value;else if(name==="pharaMedia"){assert.equal(value.mediaAvailable,false);assert.equal(value.screenAvailable,false);}else if(name!=="pharaCalendar")assert.equal(name,"pharaShell");
    }}}; }});
  const reports=[];
  const install=api.install("1.0.7",value => reports.push(value));
  assert.deepEqual(request.slice(0,2),["phara:install","1.0.7"]);
  const requestId=request[2];
  assert.match(requestId,/^[0-9a-f-]{36}$/);
  ipcRenderer.emit("phara:install-progress",{},"previous-request",{stage:"downloading"});
  ipcRenderer.emit("phara:install-progress",{},requestId,{stage:"downloading",received:2,total:5});
  assert.deepEqual(reports,[{stage:"downloading",received:2,total:5}]);
  finish({status:"cancelled"});
  await install;
  assert.equal(ipcRenderer.listenerCount("phara:install-progress"),0);
  const failed=api.install("1.0.7",value=>reports.push(value));
  fail(new Error("download-failed"));
  await assert.rejects(failed);
  assert.equal(ipcRenderer.listenerCount("phara:install-progress"),0);
  const legacy=api.install("1.0.7");
  assert.deepEqual(request,["phara:install","1.0.7"]);
  finish({status:"cancelled"});
  await legacy;
  assert.equal(ipcRenderer.listenerCount("phara:install-progress"),0);
});
