// Real Chromium/Electron HTTPS transport smoke, synthetic loopback only.
const assert=require("node:assert/strict"),fs=require("node:fs/promises"),path=require("node:path"),os=require("node:os"),https=require("node:https");
const {execFileSync}=require("node:child_process"),{X509Certificate,createHash}=require("node:crypto");
const {_electron}=require(process.env.PHARA_SMOKE_PLAYWRIGHT_PATH||"../../deploy/load/node_modules/playwright-core");
const electronPath=process.env.PHARA_SMOKE_ELECTRON_PATH||require("electron");
const tokenA="A".repeat(43),tokenB="B".repeat(43);
async function run(){
 const temp=await fs.mkdtemp(path.join(os.tmpdir(),"phara-native-ui-transport-"));let app;const servers=[],traffic=[];
 const deadline=setTimeout(()=>{try{app?.process().kill();}catch{};process.exit(1);},55000);
 try{
 const openssl=process.env.PHARA_SMOKE_OPENSSL||(process.platform==="win32"?"C:/Program Files/Git/usr/bin/openssl.exe":"openssl");
 const cert=path.join(temp,"cert.pem"),key=path.join(temp,"key.pem");
 execFileSync(openssl,["req","-x509","-newkey","rsa:2048","-nodes","-days","1","-keyout",key,"-out",cert,"-subj","/CN=localhost","-addext","subjectAltName=DNS:localhost,IP:127.0.0.1"],{stdio:"ignore",windowsHide:true});
 const certBytes=await fs.readFile(cert),keyBytes=await fs.readFile(key),fingerprint=new X509Certificate(certBytes).fingerprint256.replaceAll(":","").toLowerCase();
 async function fixture(name,token,account){
  let origin;
  const server=https.createServer({key:keyBytes,cert:certBytes},(req,res)=>{
   const route=new URL(req.url,origin).pathname;
   traffic.push({name,route,cookie:req.headers.cookie||"",origin:req.headers.origin||""});
   res.setHeader("Content-Type","application/json");
   if(route==="/api/login"&&req.method==="POST"){
    const parts=[];req.on("data",chunk=>parts.push(chunk));req.on("end",()=>{
      if(req.headers.origin!==origin||Buffer.concat(parts).toString()!==JSON.stringify({name})){res.statusCode=403;res.end(JSON.stringify({receivedOrigin:req.headers.origin||null,expectedOrigin:origin,receivedBody:Buffer.concat(parts).toString()}));return;}
      res.setHeader("Set-Cookie",`__Host-phara_session=${token}; Path=/; Secure; HttpOnly; SameSite=Strict; Max-Age=600`);res.end('{"ok":true}');
    });return;
   }
   if(route==="/api/redirect"){res.statusCode=302;res.setHeader("Location",servers[1].origin+"/api/auth/session");res.end();return;}
   if(req.headers.cookie!==`__Host-phara_session=${token}`){res.statusCode=401;res.end('{}');return;}
   if(route==="/api/auth/session"){res.end(JSON.stringify({account}));return;}
   if(route==="/api/messenger/v1/messages"&&req.method==="POST"){
    const parts=[];req.on("data",chunk=>parts.push(chunk));req.on("end",()=>{
      if(req.headers.origin!==origin||req.headers["x-phara-account"]!==String(account)){res.statusCode=403;res.end('{}');return;}
      res.end(JSON.stringify({text:JSON.parse(Buffer.concat(parts)).text}));
    });return;
   }
   if(route==="/api/media"&&req.method==="POST"){
    const parts=[];req.on("data",chunk=>parts.push(chunk));req.on("end",()=>res.end(JSON.stringify({size:Buffer.concat(parts).length,origin:req.headers.origin})));return;
   }
   if(route==="/api/download"&&req.headers.range==="bytes=2-4"){res.statusCode=206;res.setHeader("Content-Range","bytes 2-4/5");res.setHeader("Content-Type","application/octet-stream");res.end("cde");return;}
   res.statusCode=404;res.end('{}');
  });
  server.on("upgrade",(req,socket)=>{
   traffic.push({name,route:req.url,cookie:req.headers.cookie||"",origin:req.headers.origin||""});
   if(req.url!=="/api/messenger/v1/ws"||req.headers.cookie!==`__Host-phara_session=${token}`||req.headers.origin!==origin){socket.end("HTTP/1.1 403 Forbidden\r\n\r\n");return;}
   const accept=createHash("sha1").update(req.headers["sec-websocket-key"]+"258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest("base64");
   socket.write(`HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: ${accept}\r\n\r\n`);socket.write(Buffer.from([0x81,2,111,107]));socket.on("data",()=>socket.end());socket.on("error",()=>{});
  });
  await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));origin=`https://127.0.0.1:${server.address().port}`;servers.push({server,origin});return origin;
 }
 const a=await fixture("Alpha",tokenA,7),b=await fixture("Beta",tokenB,8);
 const profile=path.join(temp,"profile");await fs.mkdir(profile);
 const harness=path.join(temp,"main.cjs"),native=path.join(__dirname,"native-ui.cjs");
 await fs.writeFile(harness,`const {app,BrowserWindow,session}=require('electron');const {X509Certificate}=require('node:crypto');const UI=require(${JSON.stringify(native)});app.setPath('userData',${JSON.stringify(profile)});app.setPath('sessionData',${JSON.stringify(profile)});app.enableSandbox();const assets=new Map([['/',{mime:'text/html',bytes:Buffer.from('<!doctype html><h1>Signed local workspace</h1><script src="/app.js"></script>')}],['/app.js',{mime:'text/javascript',bytes:Buffer.from('window.localUI=true')}],['/messenger/',{mime:'text/html',bytes:Buffer.from('<!doctype html><h1>Signed local messenger</h1><script src="/messenger/app.js"></script>')}],['/messenger/app.js',{mime:'text/javascript',bytes:Buffer.from('window.localMessenger=true')}] ]);globalThis.windows=[];globalThis.requestMeta=[];app.whenReady().then(async()=>{for(const [i,origin] of ${JSON.stringify([a,b])}.entries()){const ses=session.fromPartition(UI.bundledPartition({origin,profileId:'12345678-1234-1234-1234-123456789ab'+i}));ses.setCertificateVerifyProc((request,done)=>{let ok=false;try{ok=request.hostname==='127.0.0.1'&&new X509Certificate(request.certificate.data).fingerprint256.replaceAll(':','').toLowerCase()===${JSON.stringify(fingerprint)};}catch{}done(ok?0:-2);});ses.webRequest.onBeforeRequest({urls:['<all_urls>']},(details,cb)=>cb({cancel:!UI.allowRequest(details.url,origin,details.resourceType,assets)}));const handler=UI.nativeHandler(ses,origin,assets);ses.protocol.handle('https',request=>{globalThis.requestMeta.push({path:new URL(request.url).pathname,origin:request.headers.get('origin'),initiator:request.initiatorOrigin,mode:request.mode,credentials:request.credentials,referrer:request.referrer});return handler(request);});const w=new BrowserWindow({show:false,webPreferences:{session:ses,sandbox:true,contextIsolation:true,nodeIntegration:false,webSecurity:true}});globalThis.windows.push(w);await w.loadURL(origin+'/');}});`);
 app=await _electron.launch({executablePath:electronPath,args:[harness],env:{...process.env,NODE_EXTRA_CA_CERTS:cert},timeout:15000});
 const first=await app.firstWindow({timeout:15000});assert.equal(await first.locator('h1').textContent(),'Signed local workspace');await first.waitForFunction(()=>window.localUI===true,{},{timeout:10000});assert.equal(await first.evaluate(()=>window.localUI),true);
 async function login(page,name,account){
  const result=await page.evaluate(async name=>{const r=await fetch('/api/login',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({name}),credentials:'same-origin',redirect:'error'});return {status:r.status,body:await r.text()};},name);if(result.status!==200)console.error(JSON.stringify(await app.evaluate(()=>globalThis.requestMeta)));assert.equal(result.status,200,JSON.stringify(result));
  assert.deepEqual(await page.evaluate(async()=>await (await fetch('/api/auth/session')).json()),{account});assert.equal(await page.evaluate(()=>document.cookie),'');
 }
 await login(first,'Alpha',7);
 const second=app.windows().find(w=>w.url().startsWith(b));assert.ok(second);assert.equal(await second.evaluate(async()=> (await fetch('/api/auth/session')).status),401);await login(second,'Beta',8);
 assert.deepEqual(await first.evaluate(async()=>await (await fetch('/api/auth/session')).json()),{account:7});
 assert.equal(await first.evaluate(async b=>{try{await fetch(b+'/api/auth/session');return false;}catch{return true;}},b),true);
 assert.ok([502,404].includes(await first.evaluate(async()=>{try{return (await fetch('/api/redirect')).status;}catch{return 502;}})));
 await first.evaluate(()=>location.assign('/messenger/'));await first.locator('h1').filter({hasText:'Signed local messenger'}).waitFor();await first.waitForFunction(()=>window.localMessenger===true,{},{timeout:10000});assert.equal(await first.evaluate(()=>window.localMessenger),true);
 assert.deepEqual(await first.evaluate(async()=>await (await fetch('/api/messenger/v1/messages',{method:'POST',headers:{'Content-Type':'application/json','X-Phara-Account':'7'},body:JSON.stringify({text:'fixture'}),redirect:'error'})).json()),{text:'fixture'});
 assert.deepEqual(await first.evaluate(async()=>{const r=await fetch('/api/download',{headers:{Range:'bytes=2-4'}});return {status:r.status,text:await r.text()};}),{status:206,text:'cde'});
 const upload=await first.evaluate(async()=>{const f=new FormData();f.append('file',new Blob(['fixture']),'fixture.txt');return await (await fetch('/api/media',{method:'POST',body:f})).json();});assert.ok(upload.size>7);assert.equal(upload.origin,a);
 assert.equal(await first.evaluate(()=>new Promise((resolve,reject)=>{const w=new WebSocket(location.origin.replace('https:','wss:')+'/api/messenger/v1/ws');w.onmessage=e=>{resolve(e.data);w.close();};w.onerror=()=>reject(Error('WebSocket failed'));setTimeout(()=>reject(Error('WebSocket timeout')),5000);})),'ok');
 assert.equal(traffic.some(t=>t.route==='/'||t.route==='/app.js'||t.route==='/messenger/'||t.route==='/messenger/app.js'),false);
 assert.equal(traffic.some(t=>t.name==='Beta'&&t.cookie.includes(tokenA)||t.name==='Alpha'&&t.cookie.includes(tokenB)),false);
 console.log('PASS real Electron local workspace+messenger UI, exact TLS Origin/HttpOnly cookie/session separation, API redirects, upload/Range and WebSocket');
 }finally{clearTimeout(deadline);if(app)await app.close();for(const {server} of servers){server.closeAllConnections();server.close();}const resolved=await fs.realpath(temp);if(path.dirname(resolved)===await fs.realpath(os.tmpdir())&&path.basename(resolved).startsWith('phara-native-ui-transport-'))await fs.rm(resolved,{recursive:true,force:true});}
}
run().catch(error=>{console.error(error.stack||error.message);process.exitCode=1;});
