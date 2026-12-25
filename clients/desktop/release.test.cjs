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
    const file = await downloadVerified(fetcher,release,root);
    assert.deepEqual(await fs.readFile(file),data);
    await fs.rm(file);
    await assert.rejects(downloadVerified(async () => new Response(Buffer.alloc(data.length)),release,root));
    await assert.rejects(fs.stat(file));
    await assert.rejects(downloadVerified(async () => new Response(Buffer.alloc(data.length+1)),release,root));
    await assert.rejects(fs.stat(file));
    await assert.rejects(downloadVerified(async () => new Response("",{status:401}),release,root));
  } finally { await fs.rm(root,{recursive:true,force:true}); }
});
