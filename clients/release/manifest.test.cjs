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

test("public benchmark is exact hosted PR-only with pinned immutable releases and bounded redirects",async()=>{
 const {PAIR,hosted,permitted,confirmMetadata,summarize,request}=require("./measure-public-delta.cjs"),env={GITHUB_ACTIONS:"true",RUNNER_ENVIRONMENT:"github-hosted",GITHUB_REPOSITORY:"FRIENDLY-FIRE-Games/Phara",GITHUB_EVENT_NAME:"pull_request",GITHUB_HEAD_REF:"feat/windows-delta-updates",GITHUB_RUN_ATTEMPT:"1",PHARA_MEASURE_PUBLIC_DELTA:"1",PHARA_BENCHMARK_EVENT_ACTION:"opened"};
 assert.ok(hosted(env));for(const [field,value] of [["RUNNER_ENVIRONMENT","self-hosted"],["GITHUB_HEAD_REF","other"],["GITHUB_RUN_ATTEMPT","2"],["PHARA_BENCHMARK_EVENT_ACTION","synchronize"],["GITHUB_EVENT_NAME","workflow_dispatch"],["GITHUB_REPOSITORY","foreign/repo"]])assert.equal(hosted({...env,[field]:value}),false);assert.equal(hosted({}),false);
 const pin=PAIR[0],assets=[["latest.json",pin.catalog],["Phara-Setup.exe",pin.installer]].map(([name,a])=>({name,id:a.id,size:a.size,digest:`sha256:${a.sha256}`,browser_download_url:`https://github.com/FRIENDLY-FIRE-Games/Phara/releases/download/v${pin.version}/${name}`}));const metadata={id:pin.releaseID,tag_name:`v${pin.version}`,immutable:true,draft:false,prerelease:false,assets};confirmMetadata(pin,metadata);
 assert.throws(()=>confirmMetadata(pin,{...metadata,immutable:false}));assert.throws(()=>confirmMetadata(pin,{...metadata,assets:[{...assets[0],size:assets[0].size+1},assets[1]]}));assert.throws(()=>confirmMetadata(pin,{...metadata,assets:[...assets,assets[0]]}));
 assert.equal(permitted(new URL("https://objects.githubusercontent.com/asset?temporary=1"),false),true);assert.equal(permitted(new URL("https://evil.invalid/asset"),false),false);assert.equal(permitted(new URL("https://user@github.com/asset"),false),false);
 let calls=0;await assert.rejects(request("https://github.com/pinned",false,async(_url,opts)=>{calls++;assert.equal(opts.credentials,"omit");assert.equal(opts.redirect,"manual");assert.equal(opts.headers.Authorization,undefined);return new Response(null,{status:302,headers:{location:"https://evil.invalid/asset"}});}),/untrusted public asset redirect/);assert.equal(calls,1);
 const tiny={version:"1.0.1",installer:{size:100}},next={version:"1.0.2",installer:{size:100}},old=[{offset:0,length:100,sha256:"old"}],target=[{offset:0,length:100,sha256:"new"}];assert.deepEqual(summarize(tiny,next,old,target),{from:"1.0.1",to:"1.0.2",oldBytes:100,targetBytes:100,reusedBytes:0,missingBytes:100,rangeRequests:1,eligible:false,estimatedTransferBytes:100,estimatedSavingsPercent:0});
});