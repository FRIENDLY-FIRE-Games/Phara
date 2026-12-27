"use strict";
const test=require("node:test"),assert=require("node:assert/strict");
const fs=require("node:fs/promises"),os=require("node:os"),path=require("node:path"),https=require("node:https"),tls=require("node:tls");
const {createHash,generateKeyPairSync,sign}=require("node:crypto"),{execFileSync}=require("node:child_process"),{Readable}=require("node:stream");
const {signedPayload,ORIGIN}=require("./release.cjs"),{restoreInstallerCache,parseSeedCatalog,readSeedCatalog,downloadWithDelta,planBlocks,cleanCacheStaging,verifyInstaller,assertInstallerIdentity,prepareInstallerHandoff,cleanInstallerHandoff}=require("./delta-update.cjs");
const {scanBlocks,encodeBlocks,decodeBlocks,deltaPayload,verifiedBlocks,MIN,MAX,MAX_RECORDS}=require("./delta-blockmap.cjs");
const {authenticatedFetcher}=require("./update-source.cjs");
const {privateKey,publicKey}=generateKeyPairSync("rsa",{modulusLength:2048}),key=publicKey.export({format:"der",type:"spki"});
const hash=bytes=>createHash("sha256").update(bytes).digest("hex"), MiB=1024*1024;
function seeded(size){const data=Buffer.alloc(size);let x=0x5ca1ab1e;for(let i=0;i<size;i++){x^=x<<13;x^=x>>>17;x^=x<<5;data[i]=x&255;}return data;}
async function release(data,build,delta=true){const value={platform:"windows",version:`1.0.${build}`,build,size:data.length,sha256:hash(data),downloadPath:`/api/client-releases/windows/1.0.${build}/download`};value.signature=sign("sha256",Buffer.from(signedPayload(value)),privateKey).toString("base64");if(delta){const {blocks,sha256}=await scanBlocks(Readable.from([data]),data.length);assert.equal(sha256,value.sha256);const map=encodeBlocks(blocks);value.delta={version:1,map,signature:sign("sha256",Buffer.from(deltaPayload(value,map)),privateKey).toString("base64")};}return value;}
async function fixture(t){const root=await fs.mkdtemp(path.join(os.tmpdir(),"phara-delta-test-"));t.after(()=>fs.rm(root,{recursive:true,force:true}));const cache=path.join(root,"cache");let n=0;return {root,cache,output:async()=>fs.mkdtemp(path.join(root,`candidate-${++n}-`))};}
function response(data,offset=0,end){if(end===undefined)return new Response(data.subarray(offset),{status:offset?206:200,headers:{...(offset?{"content-range":`bytes ${offset}-${data.length-1}/${data.length}`}:{ }),"content-length":String(data.length-offset)}});return new Response(data.subarray(offset,end+1),{status:206,headers:{"content-range":`bytes ${offset}-${end}/${data.length}`,"content-length":String(end-offset+1)}});}
const opts={idleMs:500,totalMs:20000,backoffMs:0,attempts:2};
async function verifyFile(file,data){assert.equal((await fs.stat(file)).size,data.length);assert.equal(hash(await fs.readFile(file)),hash(data));}
async function seedCache(fixture,data,r){const calls=[];const file=await downloadWithDelta(async(_,{offset,end})=>{calls.push({offset,end});return response(data,offset,end);},r,await fixture.output(),fixture.cache,key,()=>{},ORIGIN,opts);await verifyFile(file,data);assert.deepEqual(calls,[{offset:0,end:undefined}]);}
const base=seeded(24*MiB);
const changed=Buffer.concat([base.subarray(0,8*MiB),Buffer.from("small insertion in a synthetic installer"),base.subarray(8*MiB)]);changed.fill(42,8*MiB+100,8*MiB+200);

test("content-derived map survives stream chunk boundaries; signed lengths bound metadata",async()=>{
 const r=await release(base,7),a=verifiedBlocks(r,key),b=await scanBlocks(Readable.from([base.subarray(0,12345),base.subarray(12345,3333333),base.subarray(3333333)]),base.length);
 assert.deepEqual(a,b.blocks);assert.ok(a.every((x,i)=>x.length<=MAX&&(x.length>=MIN||i===a.length-1)));assert.equal(b.sha256,r.sha256);
 const maximum=Buffer.alloc(MAX_RECORDS*36);for(let i=0;i<MAX_RECORDS;i++)maximum.writeUInt32BE(MIN,i*36);
 assert.equal(decodeBlocks(maximum.toString("base64"),512*MiB).length,MAX_RECORDS);
 assert.throws(()=>decodeBlocks(maximum.toString("base64"),511*MiB));assert.throws(()=>decodeBlocks(r.delta.map+"=",r.size));
 assert.throws(()=>verifiedBlocks({...r,delta:{...r.delta,map:r.delta.map.replace(/^./,r.delta.map[0]==="A"?"B":"A")}},key));
 assert.throws(()=>verifiedBlocks({...r,build:8,version:"1.0.8"},key));
 const newer=await release(changed,8),plan=planBlocks(verifiedBlocks(newer,key),a);assert.ok(plan.missing>0&&plan.missing<newer.size*.5,`content insertion must reuse substantial bytes: ${plan.missing}/${newer.size}`);
});
// Actual TLS loopback, actual Fetch, pinned cookie and exact inclusive Range.
// This measures network bytes (not inferred from map lengths), then verifies
// the reconstructed exact signed target and the one-file persistent cache.
test("real authenticated TLS delta reconstructs changed installer with reduced bytes",{timeout:45000},async t=>{
 const f=await fixture(t),first=await release(base,7),next=await release(changed,8);
 const openssl=process.env.PHARA_SMOKE_OPENSSL||(process.platform==="win32"?"C:/Program Files/Git/usr/bin/openssl.exe":"openssl"),pem=path.join(f.root,"key.pem"),cert=path.join(f.root,"cert.pem");
 execFileSync(openssl,["req","-x509","-newkey","rsa:2048","-nodes","-days","1","-keyout",pem,"-out",cert,"-subj","/CN=localhost","-addext","subjectAltName=DNS:localhost,IP:127.0.0.1"],{stdio:"ignore",windowsHide:true});
 const ca=await fs.readFile(cert,"utf8"),previous=tls.getCACertificates("default");tls.setDefaultCACertificates([ca]);t.after(()=>tls.setDefaultCACertificates(previous));
 let current=base,r=first,network=0;const ranges=[],cookie={secure:true,httpOnly:true,hostOnly:true,path:"/",value:"A".repeat(43)};let invalid=false;
 const server=https.createServer({key:await fs.readFile(pem),cert:ca},(req,res)=>{
  if(req.url!==r.downloadPath||req.headers.cookie!==`__Host-phara_session=${cookie.value}`||req.headers["accept-encoding"]?.split(",").some(s=>s.trim()!=="identity")){invalid=true;res.writeHead(401).end();return;}
  const match=/^bytes=(\d+)-(\d*)$/.exec(req.headers.range||""),start=match?Number(match[1]):0,end=match&&match[2]?Number(match[2]):current.length-1;
  if(start<0||end<start||end>=current.length){invalid=true;res.writeHead(416).end();return;}
  const bytes=current.subarray(start,end+1);ranges.push({start,end,range:req.headers.range});network+=bytes.length;
  res.writeHead(match?206:200,{"content-length":String(bytes.length),...(match?{"content-range":`bytes ${start}-${end}/${current.length}`}:{})});res.end(bytes);
 });await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));t.after(()=>{server.closeAllConnections();server.close();});
 const origin=`https://127.0.0.1:${server.address().port}`,fetcher=authenticatedFetcher({session:{cookies:{get:async()=>[cookie]}},origin,assertSource:()=>{}});
 const progress=[];let file=await downloadWithDelta(fetcher,first,await f.output(),f.cache,key,p=>progress.push(p),origin,{...opts,idleMs:2000});await verifyFile(file,base);assert.equal(network,base.length);assert.equal(ranges[0].range,undefined);assert.ok(progress.some(p=>p.stage==="downloading"&&p.mode==="full"&&p.fallback==="cache-missing"&&p.total===base.length));assert.equal(progress.at(-1).cache,"saved");
 current=changed;r=next;network=0;ranges.length=0;progress.length=0;file=await downloadWithDelta(fetcher,next,await f.output(),f.cache,key,p=>progress.push(p),origin,{...opts,idleMs:2000});await verifyFile(file,changed);
 assert.equal(invalid,false);assert.ok(ranges.length>0&&ranges.every(q=>/^bytes=\d+-\d+$/.test(q.range)));assert.ok(network<changed.length*.5,`${network}/${changed.length}`);assert.equal(progress.filter(p=>p.stage==="downloading").at(-1).received,network);assert.equal(progress.filter(p=>p.stage==="downloading").at(-1).total,network);assert.equal(progress.at(-1).stage,"verifying");assert.equal(progress.at(-1).mode,"delta");assert.equal(progress.at(-1).cache,"saved");assert.equal(progress.at(-1).fallback,undefined);assert.deepEqual(await fs.readdir(f.cache),["installer.cache"]);
 console.log(`Real TLS synthetic delta: ${network}/${changed.length} bytes (${(100*network/changed.length).toFixed(2)}%), ${ranges.length} ranges`);
 network=0;ranges.length=0;file=await downloadWithDelta(fetcher,next,await f.output(),f.cache,key,()=>{},origin,{...opts,idleMs:2000});await verifyFile(file,changed);assert.equal(network,0,"retry of already verified same signed build reuses exact cache");
});

test("old catalog, invalid signature/map, changed or absent cached installer and invalid Range fall back to complete signed bytes",{timeout:45000},async t=>{
 const f=await fixture(t),first=await release(base,7),next=await release(changed,8);await seedCache(f,base,first);
 async function fallback(r,make,expectedRanges=0){const out=await f.output(),calls=[];const file=await downloadWithDelta(async(_,{offset,end})=>{calls.push({offset,end});return end===undefined?response(changed,offset,end):make(offset,end);},r,out,f.cache,key,()=>{},ORIGIN,opts);await verifyFile(file,changed);assert.equal(calls.filter(x=>x.end!==undefined).length,expectedRanges);assert.deepEqual(calls.at(-1),{offset:0,end:undefined});await seedCache(f,base,first);}
 const oldCatalog={...next};delete oldCatalog.delta;await fallback(oldCatalog,()=>{throw Error("should not range");});
 await fallback({...next,delta:{...next.delta,signature:"AAAA"}},()=>{throw Error("should not range");});
 await fallback({...next,delta:{...next.delta,map:"AAAA"}},()=>{throw Error("should not range");});
 const badCache=await fs.open(path.join(f.cache,"installer.cache"),"r+");try{await badCache.write(Buffer.from([0xaa,0xbb]),0,2,MiB);}finally{await badCache.close();}await fallback(next,()=>{throw Error("should not range");});
 await fallback(next,()=>new Response(changed),1); // old proxy ignores Range
 await fallback(next,(start,end)=>new Response(changed.subarray(start,end+1),{status:206,headers:{"content-range":`bytes ${start}-${end+1}/${changed.length}`}}),1);
 await fallback(next,(start,end)=>new Response(changed.subarray(start,end),{status:206,headers:{"content-range":`bytes ${start}-${end}/${changed.length}`}}),1);
 await fallback(next,(start,end)=>new Response(changed.subarray(start,end+1),{status:206,headers:{"content-range":`bytes ${start}-${end}/${changed.length}`,"content-encoding":"gzip"}}),1);
 await fallback(next,(start,end)=>new Response(Buffer.alloc(end-start+1),{status:206,headers:{"content-range":`bytes ${start}-${end}/${changed.length}`}}),planBlocks(verifiedBlocks(next,key),verifiedBlocks(first,key)).ranges);
 const unrelated=Buffer.alloc(base.length,0x33),unrelatedRelease=await release(unrelated,9);const noSavings=[];const full=await downloadWithDelta(async(_,{offset,end})=>{noSavings.push({offset,end});return response(unrelated,offset,end);},unrelatedRelease,await f.output(),f.cache,key,()=>{},ORIGIN,opts);await verifyFile(full,unrelated);assert.deepEqual(noSavings,[{offset:0,end:undefined}]);
 const stage=path.join(f.cache,"installer.next");await fs.writeFile(stage,"interrupted owned staging");await cleanCacheStaging(f.cache);assert.deepEqual(await fs.readdir(f.cache),["installer.cache"]);
});

test("revoked session aborts delta without full fallback or replacing cache; final signature required",{timeout:20000},async t=>{
 const f=await fixture(t),first=await release(base,7),next=await release(changed,8);await seedCache(f,base,first);const before=hash(await fs.readFile(path.join(f.cache,"installer.cache"))),dir=await f.output();
 const controller=new AbortController();let calls=0;await assert.rejects(downloadWithDelta(async(_,{end})=>{assert.notEqual(end,undefined);calls++;controller.abort();return new Response("",{status:401});},next,dir,f.cache,key,()=>{},ORIGIN,{...opts,signal:controller.signal}),/session-expired/);assert.equal(calls,1);assert.deepEqual(await fs.readdir(dir),[]);assert.equal(hash(await fs.readFile(path.join(f.cache,"installer.cache"))),before);
 await assert.rejects(downloadWithDelta(async()=>{throw Error("no network");},{...next,signature:"AAAA"},dir,f.cache,key,()=>{},ORIGIN,opts),/invalid-signature/);
 const cookie={secure:true,httpOnly:true,hostOnly:true,path:"/",value:"A".repeat(43)};let selected=cookie,network=0;const fch=authenticatedFetcher({session:{cookies:{get:async()=>[selected]}},origin:ORIGIN,assertSource:()=>{},fetcher:async(_,{headers})=>{network++;assert.match(headers.Range,/^bytes=\d+-\d+$/);selected={...cookie,value:"B".repeat(43)};return response(changed,0,1);}});
 await assert.rejects(downloadWithDelta(fch,next,dir,f.cache,key,()=>{},ORIGIN,opts),/session-expired/);assert.equal(network,1);assert.equal(hash(await fs.readFile(path.join(f.cache,"installer.cache"))),before);
 const verified=await f.output(),filename=path.join(verified,"Phara-Setup.exe");await fs.writeFile(filename,changed);await verifyInstaller(filename,next,key);const file=await fs.open(filename,"r+");try{await file.write(Buffer.from([0xaa,0xbb]),0,2,100);}finally{await file.close();}await assert.rejects(verifyInstaller(filename,next,key),/invalid-package/);
});

test("only exact authorized Windows download accepts a bounded inclusive end, including offset zero",async()=>{
 const cookie={secure:true,httpOnly:true,hostOnly:true,path:"/",value:"A".repeat(43)},calls=[];
 const f=authenticatedFetcher({session:{cookies:{get:async()=>[cookie]}},origin:ORIGIN,assertSource:()=>{},fetcher:async(url,options)=>{calls.push({url,headers:options.headers,redirect:options.redirect});return new Response("bytes");}}),url=ORIGIN+"/api/client-releases/windows/1.0.7/download";
 await f(url,{offset:0,end:3});assert.equal(calls[0].headers.Range,"bytes=0-3");assert.equal(calls[0].redirect,"error");
 for(const [target,options] of [[url,{offset:4,end:3}],[url,{offset:0,end:512*MiB}],[url,{offset:1,end:1.5}],[ORIGIN+"/api/auth/session",{end:3}],["https://other.invalid/api/client-releases/windows/1.0.7/download",{end:3}]])await assert.rejects(f(target,options));assert.equal(calls.length,1);
});
test("only own known temporary handoff is cleaned; extra files and hardlinks fail closed",async t=>{
 const f=await fixture(t),profile=path.join(f.root,"profile"),other=path.join(f.root,"other"),dir=await prepareInstallerHandoff(f.root,profile),otherDir=await prepareInstallerHandoff(f.root,other);assert.notEqual(dir,otherDir);
 await fs.writeFile(path.join(dir,"Phara-Setup.exe"),"own bytes");await fs.writeFile(path.join(otherDir,"Phara-Setup.exe"),"other profile");await cleanInstallerHandoff(f.root,profile);await assert.rejects(fs.stat(dir),{code:"ENOENT"});assert.equal(await fs.readFile(path.join(otherDir,"Phara-Setup.exe"),"utf8"),"other profile");
 assert.equal(await prepareInstallerHandoff(f.root,profile),dir);const foreign=path.join(f.root,"foreign");await fs.writeFile(foreign,"do not touch");await fs.link(foreign,path.join(dir,"Phara-Setup.exe"));await assert.rejects(prepareInstallerHandoff(f.root,profile),/download-storage-failed/);assert.equal(await fs.readFile(foreign,"utf8"),"do not touch");await fs.unlink(path.join(dir,"Phara-Setup.exe"));await fs.writeFile(path.join(dir,"unknown.txt"),"keep");await cleanInstallerHandoff(f.root,profile);assert.equal(await fs.readFile(path.join(dir,"unknown.txt"),"utf8"),"keep");
});
test("parent junction does not redirect cache writes, full download, or handoff cleanup",async t=>{
 const f=await fixture(t),outside=path.join(f.root,"outside"),junction=path.join(f.root,"junction");await fs.mkdir(outside);await fs.mkdir(path.join(outside,"cache"));await fs.mkdir(path.join(outside,"output"));await fs.mkdir(path.join(outside,"temp"));await fs.symlink(outside,junction,process.platform==="win32"?"junction":"dir");
 const stale=path.join(outside,"cache","installer.next");await fs.writeFile(stale,"not our staging file");await cleanCacheStaging(path.join(junction,"cache"));assert.equal(await fs.readFile(stale,"utf8"),"not our staging file");
 const small=Buffer.from("small signed installer"),r=await release(small,11),safe=await f.output();let calls=0;
 const reports=[];const file=await downloadWithDelta(async(_,{offset,end})=>{calls++;return response(small,offset,end);},r,safe,path.join(junction,"cache"),key,p=>reports.push(p),ORIGIN,opts);assert.ok(reports.some(p=>p.mode==="full"&&p.fallback==="cache-unavailable"));assert.equal(reports.at(-1).cache,"unavailable");assert.deepEqual(Object.keys(reports.at(-1)).sort(),["cache","fallback","mode","stage"]);await verifyFile(file,small);assert.equal(calls,1);assert.deepEqual(await fs.readdir(path.join(outside,"cache")),["installer.next"]);
 await assert.rejects(downloadWithDelta(async()=>{calls++;throw Error("no network");},r,path.join(junction,"output"),f.cache,key,()=>{},ORIGIN,opts),/unsafe-update-path/);assert.equal(calls,1);assert.deepEqual(await fs.readdir(path.join(outside,"output")),[]);
 await assert.rejects(prepareInstallerHandoff(path.join(junction,"temp"),f.root),/unsafe-update-path/);await cleanInstallerHandoff(path.join(junction,"temp"),f.root);assert.deepEqual(await fs.readdir(path.join(outside,"temp")),[]);
});

test("post-verification identity check rejects a replaced installer after session check",async t=>{
 const f=await fixture(t),r=await release(Buffer.from("signed installer content"),9),dir=await f.output(),file=path.join(dir,"Phara-Setup.exe");await fs.writeFile(file,"signed installer content");const proof=await verifyInstaller(file,r,key);await assertInstallerIdentity(file,proof);
 const replace=path.join(dir,"replacement");await fs.writeFile(replace,"signed installer contenX");await fs.rename(replace,file);await assert.rejects(assertInstallerIdentity(file,proof),/invalid-package/);
});
test("explicit manual installer seed verifies local catalog, exact current version and small next range", {timeout:30000}, async t=>{
 const f=await fixture(t),first=await release(base,7),next=await release(changed,8),source=path.join(f.root,"Phara-Setup.exe"),catalog=path.join(f.root,"latest.json");
 const {downloadPath,...stored}=first,raw=JSON.stringify({windows:stored,android:{}});
 await fs.writeFile(source,base);await fs.writeFile(catalog,raw);
 const selected=await readSeedCatalog(catalog,first.version,key);
 assert.equal(selected.sha256,first.sha256);
 assert.throws(()=>parseSeedCatalog(raw,"1.0.8",key),/invalid-release/);
 assert.throws(()=>parseSeedCatalog(raw.replace('"windows":','"windows":{},"windows":'),first.version,key),/invalid-catalog/);
 assert.throws(()=>parseSeedCatalog(raw.replace('"platform":','"\\u0070latform":"windows","platform":'),first.version,key),/invalid-catalog/);
 assert.throws(()=>parseSeedCatalog(JSON.stringify({windows:{...stored,signature:"AAAA"},android:{}}),first.version,key),/invalid-signature/);
 const auth={assertScope:()=>{},assertSession:async()=>{}};
 await assert.rejects(restoreInstallerCache(f.cache,source,first,next.version,key,auth),/invalid-release/);
 await assert.rejects(restoreInstallerCache(f.cache,catalog,first,first.version,key,auth),/invalid-package/);
 const alias=path.join(await f.output(),"Phara-Setup.exe");await fs.link(source,alias);
 await assert.rejects(restoreInstallerCache(f.cache,alias,first,first.version,key,auth),/unsafe-update-path/);await fs.unlink(alias);
 await restoreInstallerCache(f.cache,source,selected,first.version,key,auth);
 await verifyFile(source,base);assert.deepEqual(await fs.readdir(f.cache),["installer.cache"]);
 let network=0;const calls=[];const out=await downloadWithDelta(async(_,{offset,end})=>{calls.push({offset,end});network+=(end===undefined?changed.length:end-offset+1);return response(changed,offset,end);},next,await f.output(),f.cache,key,()=>{},ORIGIN,opts);
 await verifyFile(out,changed);assert.ok(network>0&&network<changed.length*.5);assert.ok(calls.every(x=>x.end!==undefined));console.log("manual installer seed used",network,"of",changed.length,"network bytes");
 const previous=await fs.readFile(path.join(f.cache,"installer.cache"));
 let checks=0;await assert.rejects(restoreInstallerCache(f.cache,source,first,first.version,key,{assertScope:()=>{},assertSession:async()=>{if(++checks===2){await fs.unlink(source);await fs.writeFile(source,base);}}}),/invalid-package/);
 assert.deepEqual(await fs.readFile(path.join(f.cache,"installer.cache")),previous);assert.deepEqual(await fs.readdir(f.cache),["installer.cache"]);
 checks=0;let active=true;await assert.rejects(restoreInstallerCache(f.cache,source,first,first.version,key,{assertScope:()=>{if(!active)throw Error("session-expired");},assertSession:async()=>{if(++checks===2)active=false;}}),/session-expired/);
 assert.deepEqual(await fs.readFile(path.join(f.cache,"installer.cache")),previous);assert.deepEqual(await fs.readdir(f.cache),["installer.cache"]);
 await fs.writeFile(source,Buffer.alloc(base.length));await assert.rejects(restoreInstallerCache(f.cache,source,first,first.version,key,auth),/invalid-package/);
 await fs.writeFile(catalog,Buffer.alloc(16385));await assert.rejects(readSeedCatalog(catalog,first.version,key),/invalid-catalog/);
});
