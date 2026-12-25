const test=require("node:test"),assert=require("node:assert/strict");
const fs=require("node:fs/promises"),os=require("node:os"),path=require("node:path"),https=require("node:https"),tls=require("node:tls");
const {execFileSync}=require("node:child_process"),{createHash,generateKeyPairSync,sign}=require("node:crypto"),{setTimeout:pause}=require("node:timers/promises");
const {ORIGIN,signedPayload,validateRelease,downloadVerified}=require("./release.cjs");
const {authenticatedFetcher}=require("./update-source.cjs");
const COOKIE="A".repeat(43),cookie={secure:true,httpOnly:true,hostOnly:true,path:"/",value:COOKIE};
const opts={idleMs:250,totalMs:10000,backoffMs:0,attempts:4};
const urlPath="/api/client-releases/windows/1.0.7/download";
const makeRelease=data=>({platform:"windows",version:"1.0.7",build:7,size:data.length,sha256:createHash("sha256").update(data).digest("hex"),downloadPath:urlPath});
const small=Buffer.from("verified fixture with different bytes at every offset"),r=makeRelease(small);
const partial=(bytes,offset,total,range=`bytes ${offset}-${total-1}/${total}`)=>new Response(bytes,{status:206,headers:{"content-range":range,"content-length":String(bytes.length)}});
async function usingTemp(action){const dir=await fs.mkdtemp(path.join(os.tmpdir(),"phara-download-test-"));try{return await action(dir);}finally{await fs.rm(dir,{recursive:true,force:true});}}
async function missing(dir){await assert.rejects(fs.stat(path.join(dir,"Phara-Setup.exe")),{code:"ENOENT"});}

// A real TLS transport, real Fetch, and the same authenticated downloader used
// by Electron. Use this isolated process's CA list only; never disable TLS.
test("120 MB signed download survives scaled legacy total deadline, disconnect and inactivity while preserving real progress",{timeout:45000},async t=>usingTemp(async dir=>{
  const size=120571656,chunkSize=1024*1024,block=Buffer.alloc(chunkSize);
  for(let i=0;i<block.length;i++)block[i]=(i*31+Math.floor(i/1024))%251;
  const piece=(offset,count)=>{
    const out=Buffer.allocUnsafe(count);let written=0;
    while(written<count){const start=(offset+written)%block.length,n=Math.min(count-written,block.length-start);block.copy(out,written,start,start+n);written+=n;}
    return out;
  };
  const digest=createHash("sha256");for(let offset=0;offset<size;offset+=chunkSize)digest.update(piece(offset,Math.min(chunkSize,size-offset)));
  const {privateKey,publicKey}=generateKeyPairSync("rsa",{modulusLength:2048});
  const release={...r,size,sha256:digest.digest("hex")};release.signature=sign("sha256",Buffer.from(signedPayload(release)),privateKey).toString("base64");
  validateRelease(release,"1.0.7",6,publicKey.export({format:"der",type:"spki"}));
  const openssl=process.env.PHARA_SMOKE_OPENSSL||(process.platform==="win32"?"C:/Program Files/Git/usr/bin/openssl.exe":"openssl");
  const key=path.join(dir,"tls-key.pem"),cert=path.join(dir,"tls-cert.pem");
  execFileSync(openssl,["req","-x509","-newkey","rsa:2048","-nodes","-days","1","-keyout",key,"-out",cert,"-subj","/CN=localhost","-addext","subjectAltName=DNS:localhost,IP:127.0.0.1"],{stdio:"ignore",windowsHide:true});
  const ca=await fs.readFile(cert,"utf8"),previous=tls.getCACertificates("default");tls.setDefaultCACertificates([ca]);
  const ranges=[];let foreign=false;
  const server=https.createServer({key:await fs.readFile(key),cert:ca},async(req,res)=>{
    if(req.url!==urlPath||req.headers.cookie!==`__Host-phara_session=${COOKIE}`){foreign=true;res.writeHead(401).end();return;}
    if(req.headers["accept-encoding"]?.split(",").some(value=>value.trim()!=="identity")){console.error("Unexpected encoding",req.headers["accept-encoding"]);foreign=true;res.writeHead(400).end();return;}
    const match=/^bytes=(\d+)-$/.exec(req.headers.range||""),offset=match?Number(match[1]):0;
    ranges.push(offset);const attempt=ranges.length;
    const headers={"Content-Type":"application/octet-stream","Content-Length":String(size-offset)};
    if(offset)headers["Content-Range"]=`bytes ${offset}-${size-1}/${size}`;
    res.writeHead(offset?206:200,headers);
    try{
      for(let pos=offset;pos<size;){
        if(res.destroyed)return;
        const n=Math.min(chunkSize,size-pos);if(!res.write(piece(pos,n)))await new Promise(resolve=>{const done=()=>{res.off("drain",done);res.off("close",done);resolve();};res.once("drain",done);res.once("close",done);});
        pos+=n;
        if(attempt===1&&pos>=Math.floor(size/2)){res.destroy();return;}
        if(attempt===2&&pos>=offset+2*chunkSize){await pause(1500);if(!res.destroyed)res.destroy();return;}
        await pause(5); // Continuous progress, well beyond scaled old timeout.
      }
      res.end();
    }catch{res.destroy();}
  });
  await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));
  const origin=`https://127.0.0.1:${server.address().port}`,source=new AbortController();
  const fetcher=authenticatedFetcher({session:{cookies:{get:async()=>[cookie]}},origin,assertSource:()=>assert.ok(!source.signal.aborted),signal:source.signal});
  const actualTimeout=AbortSignal.timeout.bind(AbortSignal);
  // Scale just the obsolete 600-second deadline to 50 ms; continuous traffic
  // lasts far longer. This fails against the old total-timeout implementation.
  t.mock.method(AbortSignal,"timeout",ms=>actualTimeout(ms===600000?50:ms));
  const progress=[],start=Date.now();
  try{
    const installer=await downloadVerified(fetcher,release,dir,msg=>progress.push(msg),origin,{signal:source.signal,idleMs:800,totalMs:30000,backoffMs:0});
    assert.ok(Date.now()-start>50);assert.equal(foreign,false);assert.equal(ranges.length,3);assert.equal(ranges[0],0);assert.ok(ranges[1]>40*1024*1024&&ranges[1]<size);assert.ok(ranges[2]>ranges[1]);
    assert.equal((await fs.stat(installer)).size,size);
    const actual=createHash("sha256");for await(const bytes of require("node:fs").createReadStream(installer))actual.update(bytes);assert.equal(actual.digest("hex"),release.sha256);
    const retries=progress.filter(p=>p.stage==="retrying");assert.deepEqual(retries.map(x=>x.received),ranges.slice(1));assert.equal(progress.at(-1).stage,"verifying");
    const amounts=progress.filter(p=>p.stage==="downloading").map(p=>p.received);assert.ok(amounts.every((value,i)=>!i||value>=amounts[i-1]));assert.equal(amounts.at(-1),size);
  }finally{source.abort();server.closeAllConnections();await new Promise(resolve=>server.close(resolve));tls.setDefaultCACertificates(previous);}
}));

test("retry resumes exact offset; ignored Range restarts safely; no partial file on fatal response",async()=>usingTemp(async dir=>{
  const calls=[],reports=[];let n=0;
  const file=await downloadVerified(async (_,{offset})=>{calls.push(offset);n++;if(n===1)return new Response(small.subarray(0,7));return new Response(small,{headers:{"content-length":String(small.length)}});},r,dir,p=>reports.push(p),ORIGIN,opts);
  assert.deepEqual(calls,[0,7]);assert.deepEqual(await fs.readFile(file),small);assert.ok(reports.some(p=>p.stage==="retrying"&&p.received===7));assert.equal(reports.filter(p=>p.stage==="downloading"&&p.received===0).length,2);await fs.rm(file);
  for(const factory of [
    async(_,{offset})=>offset?partial(small.subarray(offset),offset,r.size,`bytes 0-${r.size-1}/${r.size}`):new Response(small.subarray(0,7)),
    async()=>partial(small,0,r.size),
    async()=>new Response(small,{headers:{"content-length":"0"}}),
    async()=>new Response(small,{headers:{"content-encoding":"gzip"}}),
    async(_,{offset})=>offset?new Response("",{status:416}):new Response(small.subarray(0,7)),
    async(_,{offset})=>offset?new Response("",{status:404}):new Response(small.subarray(0,7)),
    async(_,{offset})=>offset?new Response("",{status:401}):new Response(small.subarray(0,7)),
    async()=>new Response(Buffer.alloc(small.length)),
  ]){await assert.rejects(downloadVerified(factory,r,dir,()=>{},ORIGIN,opts));await missing(dir);}
}));

test("bounded retries stop on cancellation, expired session, or incomplete package",async()=>usingTemp(async dir=>{
  let requests=0;await assert.rejects(downloadVerified(async()=>{requests++;return new Response("",{status:503});},r,dir,()=>{},ORIGIN,opts),/download-retries-exhausted/);assert.equal(requests,4);await missing(dir);
  const source=new AbortController();requests=0;
  await assert.rejects(downloadVerified(async()=>{requests++;return new Response(small.subarray(0,4));},r,dir,p=>{if(p.stage==="retrying")source.abort();},ORIGIN,{...opts,signal:source.signal}),/session-expired/);assert.equal(requests,1);await missing(dir);
  let rotated=false;requests=0;
  const pinned=authenticatedFetcher({session:{cookies:{get:async()=>[rotated?{...cookie,value:"B".repeat(43)}:cookie]}},origin:ORIGIN,assertSource:()=>{},fetcher:async()=>{requests++;rotated=true;return new Response(small.subarray(0,4));}});
  await assert.rejects(downloadVerified(pinned,r,dir,()=>{},ORIGIN,opts),/session-expired/);assert.equal(requests,1);await missing(dir);
  const file=path.join(dir,"Phara-Setup.exe");await fs.writeFile(file,"not owned");await assert.rejects(downloadVerified(async()=>new Response(small),r,dir,()=>{},ORIGIN,opts));assert.equal(await fs.readFile(file,"utf8"),"not owned");
}));