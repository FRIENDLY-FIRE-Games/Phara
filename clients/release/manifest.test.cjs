const test=require("node:test");
const assert=require("node:assert/strict");
const fs=require("node:fs/promises");
const os=require("node:os");
const path=require("node:path");
const {generateKeyPairSync,verify,createHash}=require("node:crypto");
const {prepare,signedPayload}=require("./manifest.cjs");
const {validateRelease}=require("../desktop/release.cjs");
const {verifiedBlocks}=require("../desktop/delta-blockmap.cjs");
test("signs each platform's exact bytes, version and key",async()=>{
  const root=await fs.mkdtemp(path.join(os.tmpdir(),"phara-release-test-"));
  try {
    await fs.writeFile(path.join(root,"Phara-Setup.exe"),"windows");
    await fs.writeFile(path.join(root,"Phara.apk"),"android");
    const {publicKey,privateKey}=generateKeyPairSync("rsa",{modulusLength:2048});
    const pub=publicKey.export({format:"der",type:"spki"}).toString("base64");
    const priv=privateKey.export({format:"pem",type:"pkcs8"});
    const catalog=await prepare(root,7,priv,pub);
    for(const [platform,r] of Object.entries(catalog)){
      assert.equal(r.version,"1.0.7");
      assert.equal(r.sha256,createHash("sha256").update(platform).digest("hex"));
      assert.ok(verify("sha256",Buffer.from(signedPayload(r)),publicKey,Buffer.from(r.signature,"base64")));
      assert.equal(verify("sha256",Buffer.from(signedPayload({...r,build:8})),publicKey,Buffer.from(r.signature,"base64")),false);
    }
    const windows = {...catalog.windows,downloadPath:"/api/client-releases/windows/1.0.7/download"};
    assert.equal(validateRelease(windows,"1.0.7",6,Buffer.from(pub,"base64")),windows);
    assert.deepEqual(verifiedBlocks(windows,Buffer.from(pub,"base64")),[{offset:0,length:7,sha256:windows.sha256}]);
    assert.equal(catalog.android.delta,undefined);
    assert.ok((await fs.stat(path.join(root,"latest.json"))).size<=16384);
    const legacy={...windows};delete legacy.delta;assert.equal(validateRelease(legacy,"1.0.7",6,Buffer.from(pub,"base64")),legacy);
    await assert.rejects(prepare(root,8,priv,"wrong-key"));
  }finally{await fs.rm(root,{recursive:true,force:true});}
});
