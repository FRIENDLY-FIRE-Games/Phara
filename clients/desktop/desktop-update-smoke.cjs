// Actual guest IPC update using isolated TLS, temporary profile and a signed
// synthetic package. The dirty-document guard must deny installation.
const assert=require("node:assert/strict"),fs=require("node:fs/promises"),path=require("node:path"),os=require("node:os"),https=require("node:https");
const {execFileSync}=require("node:child_process"),{X509Certificate,generateKeyPairSync,sign,createHash}=require("node:crypto");
const {signedPayload}=require("./release.cjs"),{_electron}=require(process.env.PHARA_SMOKE_PLAYWRIGHT_PATH||"../../deploy/load/node_modules/playwright-core");
const {Readable}=require("node:stream"),{scanBlocks,encodeBlocks,deltaPayload}=require("./delta-blockmap.cjs");
const electronPath=require("electron"),mainPath=path.join(__dirname,"main.cjs"),cookie="S".repeat(43);
async function waitFor(fn){const deadline=Date.now()+10000;while(Date.now()<deadline){const result=await fn();if(result)return result;await new Promise(r=>setTimeout(r,80));}throw Error("native update smoke timeout");}
async function run(){
  const temp=await fs.mkdtemp(path.join(os.tmpdir(),"phara-native-update-smoke-"));let app,server;
  const deadline=setTimeout(()=>{console.error("Native update smoke exceeded 60s");try{app?.process().kill();}catch{};process.exit(1);},60000);
  try{
    const openssl=process.env.PHARA_SMOKE_OPENSSL||(process.platform==="win32"?"C:/Program Files/Git/usr/bin/openssl.exe":"openssl");
    const cert=path.join(temp,"cert.pem"),key=path.join(temp,"key.pem");
    execFileSync(openssl,["req","-x509","-newkey","rsa:2048","-nodes","-days","1","-keyout",key,"-out",cert,"-subj","/CN=localhost","-addext","subjectAltName=DNS:localhost,IP:127.0.0.1"],{stdio:"ignore",windowsHide:true});
    const certBytes=await fs.readFile(cert),fingerprint=new X509Certificate(certBytes).fingerprint256.replaceAll(":","").toLowerCase();
    const {privateKey,publicKey}=generateKeyPairSync("rsa",{modulusLength:2048}),testPublic=publicKey.export({format:"der",type:"spki"});
    let testPackage=Buffer.alloc(12*1024*1024,0x53),second=false,deltaBytes=0;const offsets=[],deltaRanges=[];
    let release={platform:"windows",version:"1.0.999999",build:999999,size:testPackage.length,sha256:createHash("sha256").update(testPackage).digest("hex"),downloadPath:"/api/client-releases/windows/1.0.999999/download"};
    release.signature=sign("sha256",Buffer.from(signedPayload(release)),privateKey).toString("base64");
    let unauthorized=0;
    server=https.createServer({key:await fs.readFile(key),cert:certBytes},(req,res)=>{
      const p=new URL(req.url,"https://127.0.0.1").pathname;
      if(p==="/api/client-info"){res.setHeader("Content-Type","application/json");res.end(JSON.stringify({product:"phara",protocolVersion:1,serverName:"Updater fixture",capabilities:["native-tabs-v1","native-prepare-leave-v1","native-session-v1"]}));return;}
      if(p==="/api/client-releases/windows"||p===release.downloadPath||p==="/api/auth/session"){
        if(req.headers.cookie!==`__Host-phara_session=${cookie}`){unauthorized++;res.writeHead(401).end();return;}
        if(p==="/api/auth/session"){res.setHeader("Content-Type","application/json");res.end(JSON.stringify({email:"fixture@example.test"}));return;}
        if(p==="/api/client-releases/windows"){res.setHeader("Content-Type","application/json");res.end(JSON.stringify(release));return;}
        if(second){
          const range=req.headers.range||"",match=/^bytes=(\d+)-(\d+)$/.exec(range),start=match?Number(match[1]):0,end=match?Number(match[2]):testPackage.length-1;
          if(start<0||end<start||end>=testPackage.length){res.writeHead(416).end();return;}
          const bytes=testPackage.subarray(start,end+1);deltaRanges.push(range);deltaBytes+=bytes.length;
          res.writeHead(match?206:200,{"Content-Type":"application/octet-stream","Content-Length":String(bytes.length),...(match?{"Content-Range":`bytes ${start}-${end}/${testPackage.length}`}:{})});res.end(bytes);return;
        }
        const offset=req.headers.range?Number(/^bytes=(\d+)-$/.exec(req.headers.range)?.[1]):0;
        if(!Number.isSafeInteger(offset)||offset<0||offset>=testPackage.length){res.writeHead(416).end();return;}
        offsets.push(offset);const headers={"Content-Type":"application/octet-stream","Content-Length":String(testPackage.length-offset)};
        if(offset)headers["Content-Range"]=`bytes ${offset}-${testPackage.length-1}/${testPackage.length}`;
        res.writeHead(offset?206:200,headers);
        if(!offset){res.write(testPackage.subarray(0,testPackage.length/2),()=>setTimeout(()=>res.destroy(),40));return;}
        res.end(testPackage.subarray(offset));return;
      }
      res.setHeader("Set-Cookie",`__Host-phara_session=${cookie}; Path=/; Secure; HttpOnly; SameSite=Strict; Max-Age=600`);
      res.end(`<!doctype html><meta charset=utf-8><title>Updater fixture</title><script>window.__dirty=true;window.__progress=[];window.pharaShell.onPrepareLeave(()=>!window.__dirty);window.pharaShell.reportContext({signedIn:true,spaceId:1,title:"Updater fixture"});window.__ready=true;</script>`);
    });await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));
    const origin=`https://127.0.0.1:${server.address().port}`,profile=path.join(temp,"profile"),updates=path.join(temp,"updates");await fs.mkdir(profile);await fs.mkdir(updates);
    const harness=path.join(temp,"main.cjs");
    await fs.writeFile(harness,`const {app,dialog}=require('electron');app.setPath('userData',${JSON.stringify(profile)});app.setPath('sessionData',${JSON.stringify(profile)});app.setPath('temp',${JSON.stringify(updates)});app.on('browser-window-created',(_e,w)=>w.hide());app.on('certificate-error',(event,_contents,url,_error,certificate,callback)=>{const expected=new URL(url).origin===${JSON.stringify(origin)}&&new (require('node:crypto').X509Certificate)(certificate.data).fingerprint256.replaceAll(':','').toLowerCase()===${JSON.stringify(fingerprint)};if(expected){event.preventDefault();callback(true);}else callback(false);});const oldDialog=dialog.showMessageBox;dialog.showMessageBox=(win,opts)=>opts?.title==="Обновление Phara"?Promise.resolve({response:0}):oldDialog(win,opts);const fsp=require("node:fs/promises"),read=fsp.readFile.bind(fsp);fsp.readFile=(file,...args)=>String(file)===${JSON.stringify(path.join(__dirname,"build","release-key.spki"))}?Promise.resolve(Buffer.from(${JSON.stringify(testPublic.toString("base64"))},"base64")):read(file,...args);const cp=require("node:child_process"),spawn=cp.spawn;cp.spawn=(file,...args)=>{if(String(file).endsWith("Phara-Setup.exe")){globalThis.__installerLaunchAttempt=true;throw Error("smoke installer cannot launch");}return spawn(file,...args);};require(${JSON.stringify(mainPath)});`);
    app=await _electron.launch({executablePath:electronPath,args:[harness],env:{...process.env,NODE_EXTRA_CA_CERTS:cert},timeout:20000});
    const shell=await app.firstWindow();shell.setDefaultTimeout(10000);
    await shell.locator("#server-panel:not([hidden])").waitFor();await shell.locator("#show-add").click();await shell.locator("#address").fill(origin);await shell.locator("#probe").click();await shell.locator("#confirm-form:not([hidden])").waitFor();await shell.locator("#confirm").click();
    const id=await waitFor(async()=>app.evaluate(({webContents},origin)=>webContents.getAllWebContents().find(c=>c.getURL().startsWith(origin))?.id,origin));
    const guest=script=>app.evaluate(async({webContents},{id,script})=>webContents.fromId(id).executeJavaScript(script),{id,script});
    await waitFor(()=>guest("window.__ready===true"));
    await waitFor(async()=>{const s=await shell.evaluate(()=>window.pharaDesktop.getState());return !s.busy&&s.servers[0]?.ready;});
    const outcome=await guest(`window.pharaNative.install(${JSON.stringify(release.version)},p=>window.__progress.push(p)).then(()=>"unexpected-success",e=>String(e.message))`);
    assert.match(outcome,/leave-denied/);assert.equal(unauthorized,0);assert.equal(offsets.length,2);assert.equal(offsets[0],0);assert.ok(offsets[1]>0&&offsets[1]<testPackage.length);
    const reports=await guest("window.__progress");assert.ok(reports.some(p=>p.stage==="retrying"&&p.received===offsets[1]));assert.ok(reports.some(p=>p.stage==="downloading"&&p.received===testPackage.length));assert.ok(reports.some(p=>p.stage==="verifying"&&p.mode==="full"&&p.cache==="saved"));assert.ok(!reports.some(p=>p.stage==="installing"));
    assert.equal(await app.evaluate(()=>Boolean(globalThis.__installerLaunchAttempt)),false);assert.deepEqual(await fs.readdir(updates),[]);
    // The dirty guard left an independently verified cache but no executable
    // handoff. A second signed release with a small change must be received
    // through the actual Electron IPC using bounded ranges, then denied again.
    testPackage=Buffer.from(testPackage);testPackage[1024*1024+123]=0x54;
    release={platform:"windows",version:"1.0.1000000",build:1000000,size:testPackage.length,sha256:createHash("sha256").update(testPackage).digest("hex"),downloadPath:"/api/client-releases/windows/1.0.1000000/download"};
    release.signature=sign("sha256",Buffer.from(signedPayload(release)),privateKey).toString("base64");const {blocks}=await scanBlocks(Readable.from([testPackage]),testPackage.length),map=encodeBlocks(blocks);
    release.delta={version:1,map,signature:sign("sha256",Buffer.from(deltaPayload(release,map)),privateKey).toString("base64")};second=true;
    await guest("window.__progress=[]");const deltaOutcome=await guest(`window.pharaNative.install(${JSON.stringify(release.version)},p=>window.__progress.push(p)).then(()=>"unexpected-success",e=>String(e.message))`);
    assert.match(deltaOutcome,/leave-denied/);assert.equal(unauthorized,0);assert.ok(deltaRanges.length&&deltaRanges.every(r=>/^bytes=\d+-\d+$/.test(r)));assert.ok(deltaBytes>0&&deltaBytes<testPackage.length/2,`actual delta bytes ${deltaBytes}/${testPackage.length}`);
    const deltaReports=await guest("window.__progress");assert.ok(deltaReports.some(p=>p.stage==="downloading"&&p.received===deltaBytes&&p.total===deltaBytes));assert.ok(deltaReports.some(p=>p.stage==="verifying"&&p.mode==="delta"&&p.cache==="saved"));assert.ok(!deltaReports.some(p=>p.stage==="installing"));
    const cached=path.join(profile,"verified-installer-v1");assert.deepEqual(await fs.readdir(cached),["installer.cache"]);const envelope=await fs.readFile(path.join(cached,"installer.cache")),header=envelope.readUInt32BE();assert.equal(createHash("sha256").update(envelope.subarray(4+header)).digest("hex"),release.sha256);
    assert.equal(await app.evaluate(()=>Boolean(globalThis.__installerLaunchAttempt)),false);assert.deepEqual(await fs.readdir(updates),[]);await guest("window.__dirty=false");
    console.log(`PASS real Electron delta guest IPC: ${deltaBytes}/${testPackage.length} bytes, exact cache, dirty guard, no installer launch`);
    console.log("PASS real Electron guest IPC, authenticated signed update download resumed, final verification, dirty guard, no installer launch");
  }finally{if(app)await Promise.race([app.close().catch(()=>{}),new Promise(resolve=>setTimeout(()=>{try{app.process().kill();}catch{};resolve();},4000))]);if(server){server.closeAllConnections();await new Promise(resolve=>server.close(resolve));}await fs.rm(temp,{recursive:true,force:true}).catch(()=>{});clearTimeout(deadline);}
}
run().then(()=>process.exit(0),error=>{console.error(error);process.exit(1);});