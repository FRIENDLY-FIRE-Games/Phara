// Optional diagnostic on the exact downloaded Electron runtime (not a packaged
// acceptance substitute). No application profile, OS trust or packaged code.
// node fixture-electron-tls-probe.cjs <verified electron.exe>
const assert=require('node:assert/strict'),fs=require('node:fs'),path=require('node:path'),os=require('node:os');
const expectedElectron=require('./package.json').devDependencies.electron;
if(process.versions.electron){
 const {app}=require('electron'),tls=require('node:tls'),crypto=require('node:crypto');
 const input=JSON.parse(fs.readFileSync(process.argv[2]));
 assert.equal(process.versions.electron,expectedElectron);assert.equal(path.basename(input.profile),'profile');
 app.setPath('userData',input.profile);app.setPath('sessionData',input.profile);
 const check=async url=>{try{const r=await fetch(url,{credentials:'omit',redirect:'error',signal:AbortSignal.timeout(6000)});await r.body?.cancel();return {status:r.status};}catch(e){return {code:e.cause?.code??e.code??'UNCLASSIFIED'};}};
 app.whenReady().then(async()=>{
  const root=fs.readFileSync(input.root,'utf8'),fingerprint=new crypto.X509Certificate(root).fingerprint256;
  const before=await check(input.allowed);assert.equal(before.code,'UNABLE_TO_VERIFY_LEAF_SIGNATURE');
  const list=tls.getCACertificates('default');assert.ok(!list.some(x=>new crypto.X509Certificate(x).fingerprint256===fingerprint));
  tls.setDefaultCACertificates([...list,root]);
  const allowed=await check(input.allowed),denied=await check(input.denied);
  fs.writeFileSync(input.result,JSON.stringify({electron:process.versions.electron,node:process.versions.node,before,allowed,denied}));
  app.quit();
 }).catch(e=>{fs.writeFileSync(input.result,JSON.stringify({error:e.code??e.name}));app.exit(1);});
}else{
 const https=require('node:https'),{spawn}=require('node:child_process'),{createFixtureCertificates}=require('./fixture-windows-trust.cjs');
 async function run(){
  const exe=path.resolve(process.argv[2]??'');assert.ok(fs.statSync(exe).isFile());
  const temp=fs.mkdtempSync(path.join(fs.realpathSync.native(os.tmpdir()),'phara-electron-tls-probe-')),servers=[];
  try{
   const openssl=process.env.PHARA_SMOKE_OPENSSL||'C:/Program Files/Git/usr/bin/openssl.exe',other=path.join(temp,'unrelated');fs.mkdirSync(other);
   const pair=createFixtureCertificates(temp,openssl),bad=createFixtureCertificates(other,openssl);let negativeRequests=0;
   const serve=async (p,denied)=>{const s=https.createServer({cert:fs.readFileSync(p.cert),key:fs.readFileSync(p.key)},(_q,r)=>{if(denied)negativeRequests++;r.end('synthetic');});servers.push(s);await new Promise(r=>s.listen(0,'127.0.0.1',r));return `https://127.0.0.1:${s.address().port}`;};
   const allowed=await serve(pair,false),denied=await serve(bad,true),profile=path.join(temp,'profile'),result=path.join(temp,'result.json'),input=path.join(temp,'input.json');fs.mkdirSync(profile);fs.writeFileSync(input,JSON.stringify({allowed,denied,profile,result,root:pair.root}));
   const env={...process.env};delete env.NODE_EXTRA_CA_CERTS;delete env.NODE_TLS_REJECT_UNAUTHORIZED;delete env.ELECTRON_RUN_AS_NODE;
   const child=spawn(exe,[__filename,input,`--user-data-dir=${profile}`],{windowsHide:true,stdio:'ignore',env});
   const timeout=setTimeout(()=>child.kill(),25000);let status;try{status=await new Promise((resolve,reject)=>{child.once('exit',resolve);child.once('error',reject);});}finally{clearTimeout(timeout);}
   const proof=JSON.parse(fs.readFileSync(result));console.log(JSON.stringify(proof));assert.equal(status,0);assert.equal(proof.electron,expectedElectron);assert.equal(proof.allowed.status,200);assert.equal(proof.denied.code,'UNABLE_TO_VERIFY_LEAF_SIGNATURE');assert.equal(negativeRequests,0);
  }finally{for(const s of servers){s.closeAllConnections();await new Promise(r=>s.close(r));}fs.rmSync(temp,{recursive:true,force:true});}
 }
 run().catch(e=>{console.error(e);process.exit(1);});
}
