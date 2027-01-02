// Actual opt-in Electron using local packaged assets and isolated TLS API peers only.
const assert=require('node:assert/strict'),fs=require('node:fs/promises'),os=require('node:os'),path=require('node:path'),https=require('node:https');
const {execFileSync}=require('node:child_process'),{X509Certificate,createHash,createDecipheriv}=require('node:crypto');
const packagedPath=process.env.PHARA_SMOKE_PACKAGED_PATH;
if(packagedPath&&(process.platform!=='win32'||process.env.RUNNER_ENVIRONMENT!=='github-hosted'||process.env.CI!=='true'||process.env.GITHUB_ACTIONS!=='true'))throw Error('packaged acceptance is hosted Windows only');
const {_electron}=require(process.env.PHARA_SMOKE_PLAYWRIGHT_PATH||'../../deploy/load/node_modules/playwright-core');
const electronPath=packagedPath||process.env.PHARA_SMOKE_ELECTRON_PATH||require('electron'),mainPath=path.join(__dirname,'main.cjs');
const caps=['native-tabs-v1','native-prepare-leave-v1','native-session-v1'],cookieName='__Host-phara_session',channelID='00000000-0000-4000-8000-000000000022',messageID='00000000-0000-4000-8000-000000000023',scopeID='00000000-0000-4000-8000-000000000024';
async function waitFor(fn,description){const until=Date.now()+15000;while(Date.now()<until){const result=await fn();if(result)return result;await new Promise(r=>setTimeout(r,80));}throw Error('timeout: '+description);}
async function run(){
 const tempRoot=await fs.realpath(os.tmpdir()),temp=await fs.mkdtemp(path.join(tempRoot,'phara-api-only-smoke-'));let app;const servers=[],records=[],sockets=new Set();let phase='setup';
 const hardDeadline=setTimeout(()=>{console.error('API-only smoke timeout: '+phase);try{app?.process().kill();}catch{};process.exit(1);},packagedPath?180000:100000);
 try{
  const cert=path.join(temp,'cert.pem'),key=path.join(temp,'key.pem'),openssl=process.env.PHARA_SMOKE_OPENSSL||'C:/Program Files/Git/usr/bin/openssl.exe';
  const generated=packagedPath?require('./fixture-windows-trust.cjs').createFixtureCertificates(temp,openssl):undefined;
  if(!generated)execFileSync(openssl,['req','-x509','-newkey','rsa:2048','-nodes','-days','1','-keyout',key,'-out',cert,'-subj','/CN=localhost','-addext','subjectAltName=DNS:localhost,IP:127.0.0.1'],{stdio:'ignore',windowsHide:true,timeout:15000});
  const certBytes=await fs.readFile(cert),keyBytes=await fs.readFile(key),certificate=new X509Certificate(certBytes),fingerprint=certificate.fingerprint256.replaceAll(':','').toLowerCase();
  const rootPath=generated?.root,rootCertificate=rootPath?new X509Certificate(await fs.readFile(rootPath)):undefined;
  const bodyBytes=Buffer.alloc(2*1024*1024,0x71);
  let otherOrigin='',cachePhase=false,cacheDenied=false,historyPhase=false,historyDenied=false,historyRestarted=false,libraryDenied=false,listDenied=false,personalDenied=false,discussionDenied=false,discussionChanged=false;
  const peerID='00000000-0000-4000-8000-000000000025',newPeerID='00000000-0000-4000-8000-000000000026',membershipProof='M'.repeat(43),receiptBefore='T'.repeat(43),receiptAfter='U'.repeat(43);
  const peerMessage=(id,seq,text)=>({id,channelId:channelID,messageSeq:seq,authorId:99,createdAt:'2026-01-01T00:00:00Z',version:1,schemaVersion:1,body:{type:'doc',content:[{type:'paragraph',content:[{type:'text',text}]}]},plainText:text});
  const peer=peerMessage(peerID,2,'Synthetic cached peer message'),newPeer=peerMessage(newPeerID,3,'Synthetic new delta message');
  const {cacheSpace,cachePage,cacheRoute,cacheTag,cacheDetail,detailRoute,detailTag,libraryFolder,libraryTree,libraryDoc,libraryBoard,libraryPages,personalNavigation,personalInbox,personalPages,discussionFixture}=require('./api-only-smoke-cache-fixture.cjs');const discussionPage=discussionFixture(channelID,peerID);
  async function fixture(name,token,accountId){
   let origin='',message;const email=name.toLowerCase()+'@fixture.example.test';const server=https.createServer({key:keyBytes,cert:certBytes},async(req,res)=>{
    const requestURL=new URL(req.url,origin),p=requestURL.pathname;const record={name,path:p,query:requestURL.search,method:req.method,origin:req.headers.origin??'',cookie:req.headers.cookie??''};records.push(record);
    function json(body,status=200){res.writeHead(status,{'Content-Type':'application/json','Cache-Control':'no-store'}).end(JSON.stringify(body));}
    const authenticated=record.cookie===`${cookieName}=${token}`;
    if(p==='/'){if(name==='Beta')res.writeHead(200,{'Content-Type':'text/html'}).end('<script>window.__remoteExecuted=true</script>');else res.writeHead(204).end();return;}
    if(p==='/api/client-info'){json({product:'phara',protocolVersion:1,serverName:name,capabilities:caps});return;}
    if(p==='/api/auth/registration'){json({enabled:false});return;}
    if(p==='/api/auth/login'&&req.method==='POST'){
     let body='';for await(const chunk of req){body+=chunk;if(body.length>4096){res.writeHead(413).end();return;}}
     record.body=JSON.parse(body);if(record.origin!==origin||record.body.email!==email||record.body.password!=='synthetic-fixture-only-password'){json({error:'auth'},403);return;}
     res.setHeader('Set-Cookie',`${cookieName}=${token}; Path=/; Secure; HttpOnly; SameSite=Strict; Max-Age=600`);json({totpRequired:false});return;
    }
    if(p==='/api/auth/session'){json(authenticated?{accountId,email,admin:false,tasksEnabled:cachePhase&&name==='Alpha',...(cachePhase&&name==='Alpha'?{serverScope:scopeID}:{})}:{error:'auth'},authenticated?200:401);return;}
    if(p==='/api/auth/activation'){let body='';for await(const chunk of req)body+=chunk;record.body=JSON.parse(body);json({email,totpRequired:false});return;}
    if(p==='/api/fixture/echo'&&authenticated){let body='';for await(const chunk of req)body+=chunk;record.body=body;json({accountId,body,origin:record.origin});return;}
    if(p==='/api/fixture/stream'&&authenticated){const offset=req.headers.range?1024:0;const headers={'Content-Type':'application/octet-stream','Content-Length':String(bodyBytes.length-offset)};if(offset)headers['Content-Range']=`bytes ${offset}-${bodyBytes.length-1}/${bodyBytes.length}`;res.writeHead(offset?206:200,headers);res.end(bodyBytes.subarray(offset));return;}
    if(p==='/api/fixture/redirect'){res.writeHead(302,{Location:otherOrigin+'/api/fixture/target'}).end();return;}
    if(p==='/api/fixture/target'){json({unexpected:true});return;}
    if(p.startsWith('/api/messenger/v1/')){
     if(!authenticated){json({error:'auth'},401);return;}
     if(p==='/api/messenger/v1/session'){json({accountId,serverScope:scopeID,platformAdmin:false,capabilities:historyPhase&&name==='Alpha'?['discussions-review-v1']:[]});return;}
     if(req.headers['x-phara-account']!==String(accountId)){json({error:'account'},403);return;}
     if(historyPhase&&name==='Alpha'&&p==='/api/messenger/v1/discussions'&&['?unread=0&offset=0','?unread=1&offset=0'].includes(requestURL.search)){
      if(discussionDenied){json({error:'discussion-forbidden'},403);return;}const value=discussionChanged?{rows:[],people:[],more:false}:discussionPage;
      if(req.headers['x-phara-discussion-page-cache']==='1'){const tag='"phara-discussion-page-v1-'+createHash('sha256').update(requestURL.search+JSON.stringify(value)).digest('hex')+'"',headers={'Content-Type':'application/json','Cache-Control':'no-store',ETag:tag};record.discussionResponse=req.headers['if-none-match']===tag?304:200;res.writeHead(record.discussionResponse,headers).end(record.discussionResponse===304?undefined:JSON.stringify(value)+'\n');return;}json(value);return;
     }
     if(p==='/api/messenger/v1/channels'){
      const value={channels:[{id:channelID,kind:'text',visibility:'public',name:'Fixture channel',description:'Synthetic',emoji:'',creatorId:accountId,version:1,canManage:true,member:true,unread:0}]};
      if(historyPhase&&name==='Alpha'){
       if(listDenied){json({error:'channel-forbidden'},403);return;}
       const tag='"phara-member-list-v1-'+createHash('sha256').update(JSON.stringify(value)).digest('hex')+'"',headers={'Content-Type':'application/json','Cache-Control':'no-store',ETag:tag};
       record.listResponse=req.headers['if-none-match']===tag?304:200;res.writeHead(record.listResponse,headers).end(record.listResponse===304?undefined:JSON.stringify(value)+'\n');return;
      }
      json(value);return;
     }
     if(p==='/api/messenger/v1/navigation/preferences'){json({version:1,categories:[{id:'default-text',name:'Text',collapsed:false,channelIds:[channelID]}],directOrder:[]});return;}
     if(p==='/api/messenger/v1/unread'){json({unread:0,channels:[{channelId:channelID,unread:0}]});return;}
     if(p==='/api/messenger/v1/unread/summary'){json({accountId,serverScope:scopeID,serviceId:'messenger',unread:0});return;}
     if(p===`/api/messenger/v1/channels/${channelID}/members`){json({people:[{accountId,displayName:name,handle:name.toLowerCase()}]});return;}
     if(historyPhase&&name==='Alpha'&&p===`/api/messenger/v1/channels/${channelID}/cache-access`){
      if(historyDenied){json({error:'channel-not-found'},404);return;}
      const ids=requestURL.searchParams.get('ids')?.split(',')??[];
      const visible=historyRestarted?[peer,newPeer]:[message,peer];if(ids.some(id=>!visible.some(row=>row?.id===id))){json({error:'channel-not-found'},404);return;}
      json({accountId,serverScope:scopeID,channelId:channelID,membershipProof,statuses:ids.map(messageId=>({messageId,receiptSummary:{expectedRecipientCount:1,deliveredCount:0,readCount:0,reactions:[]},...(messageId===messageID?{}:{receiptToken:historyRestarted?receiptAfter:receiptBefore})}))});return;
     }
     if(p===`/api/messenger/v1/channels/${channelID}/events`){
      const after=Number(requestURL.searchParams.get('after')??0);
      if(historyPhase&&name==='Alpha'){
       if(historyDenied){json({error:'channel-not-found'},404);return;}
       const events=historyRestarted?[{eventSeq:3,type:'message.deleted',messageIds:[messageID]},{eventSeq:4,type:'message.created',message:{...newPeer,receiptToken:receiptAfter}}]:[{eventSeq:2,type:'message.created',message:{...peer,receiptToken:receiptBefore}}];
       json({events:events.filter(e=>e.eventSeq>after),cursor:historyRestarted?4:2,more:false});return;
      }
      json({events:[],cursor:message?1:0,more:false});return;
     }
     if(p===`/api/messenger/v1/channels/${channelID}/messages`){
      if(req.method==='GET'){if(historyPhase&&name==='Alpha'){if(historyDenied){json({error:'channel-not-found'},404);return;}record.historyFull=true;json({messages:historyRestarted?[peer,newPeer]:[message,{...peer,receiptToken:receiptBefore}],serverCursor:historyRestarted?4:2,more:false});return;}json({messages:message?[message]:[],serverCursor:message?1:0,more:false});return;}
      if(req.method==='POST'){
       let body='';for await(const chunk of req)body+=chunk;record.body=JSON.parse(body);
       if(record.origin!==origin||record.body.schemaVersion!==1||!record.body.clientMessageId){json({error:'origin'},403);return;}
       const text=record.body.body?.content?.[0]?.content?.[0]?.text;
       message={id:messageID,channelId:channelID,messageSeq:1,authorId:accountId,clientMessageId:record.body.clientMessageId,createdAt:new Date().toISOString(),version:1,schemaVersion:1,body:record.body.body,plainText:text};
       json({message,eventSeq:1,duplicate:false});return;
      }
     }
    }
    if(cachePhase&&name==='Alpha'&&authenticated){
     if(personalPages.has(req.url)&&req.method==='GET'){
      const value=personalPages.get(req.url);
      if(personalDenied){json({error:'personal-forbidden'},403);return;}
      if(req.headers['x-phara-personal-page-cache']==='1'){
       if(req.headers['x-phara-account']!==String(accountId)){json({error:'account'},403);return;}
       const tag='"phara-personal-page-v1-'+createHash('sha256').update(['phara-personal-page-v1','7',requestURL.pathname,requestURL.search.slice(1),''].join('\0')).update(JSON.stringify(value)).digest('hex')+'"';
       const headers={'Content-Type':'application/json','Cache-Control':'no-store',ETag:tag};record.personalResponse=req.headers['if-none-match']===tag?304:200;res.writeHead(record.personalResponse,headers).end(record.personalResponse===304?undefined:JSON.stringify(value)+'\n');return;
      }
      json(value);return;
     }
     if(p==='/api/auth/navigation'){json({visibleTabs:['overview','documents','tasks'],recentSpaces:[7]});return;}
     if(p==='/api/spaces'){json([cacheSpace]);return;}
     if(p==='/api/spaces/7'){json({...cacheSpace,timeZone:'UTC'});return;}
     if(libraryPages.has(req.url)&&req.method==='GET'){
      const {ns,header,page}=libraryPages.get(req.url);
      if(libraryDenied){json({error:'library-forbidden'},403);return;}
      if(req.headers[header]==='1'){
       if(req.headers['x-phara-account']!==String(accountId)){json({error:'account'},403);return;}
       const tag='"'+ns+'-'+createHash('sha256').update([ns,'7','7','reader',requestURL.pathname,requestURL.search.slice(1),''].join('\0')).update(JSON.stringify(page)).digest('hex')+'"';
       const headers={'Content-Type':'application/json','Cache-Control':'no-store',ETag:tag};record.libraryResponse=req.headers['if-none-match']===tag?304:200;res.writeHead(record.libraryResponse,headers).end(record.libraryResponse===304?undefined:JSON.stringify(page)+'\n');return;
      }
      json(page);return;
     }
     if((req.url===cacheRoute||req.url===detailRoute)&&req.method==='GET'){
      const isDetail=req.url===detailRoute,expectedTag=isDetail?detailTag:cacheTag,expectedPage=isDetail?cacheDetail:cachePage;record.cacheDetail=isDetail;
      record.cacheTag=req.headers['if-none-match']??'';record.cacheOpt=req.headers[isDetail?'x-phara-task-detail-cache':'x-phara-task-page-cache']??'';
      if(cacheDenied){res.writeHead(403,{'Cache-Control':'no-store'}).end('{}');return;}
      if(req.headers['x-phara-account']!==String(accountId)){json({error:'account'},403);return;}
      if(record.cacheOpt==='1'){const headers={'Content-Type':'application/json','Cache-Control':'no-store',ETag:expectedTag};if(record.cacheTag===expectedTag){record.cacheResponse=304;res.writeHead(304,headers).end();return;}record.cacheResponse=200;res.writeHead(200,headers).end(JSON.stringify(expectedPage)+'\n');return;}
      json(expectedPage);return;
     }
    }
    if(p==='/api/spaces'||p==='/api/teams'){json([]);return;}
    if(p==='/api/content-notifications'){json({unread:0});return;}
    if(p==='/api/platform/services'){json({services:[]});return;}
    if(p.startsWith('/api/')){json({error:'fixture-unhandled'},404);return;}
    res.writeHead(404,{'Content-Type':'text/javascript'}).end('globalThis.__remoteExecuted=true');
   });
   server.on('upgrade',(req,socket)=>{
    sockets.add(socket);socket.on('close',()=>sockets.delete(socket));socket.on('error',()=>socket.destroy());const p=new URL(req.url,origin).pathname;records.push({name,path:p,method:'UPGRADE',origin:req.headers.origin??'',cookie:req.headers.cookie??''});
    if(p!=='/api/messenger/v1/ws'||req.headers.origin!==origin||req.headers.cookie!==`${cookieName}=${token}`||!req.headers['sec-websocket-key']){socket.end('HTTP/1.1 403 Forbidden\r\n\r\n');return;}
    const accept=createHash('sha1').update(req.headers['sec-websocket-key']+'258EAFA5-E914-47DA-95CA-C5AB0DC85B11').digest('base64');
    socket.write('HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: '+accept+'\r\n\r\n');const msg=Buffer.from('fixture-'+name);socket.write(Buffer.concat([Buffer.from([0x81,msg.length]),msg]));socket.on('data',()=>socket.end(Buffer.from([0x88,0x00])));
   });
   servers.push(server);await new Promise(resolve=>server.listen(0,'127.0.0.1',resolve));origin=`https://127.0.0.1:${server.address().port}`;return origin;
  }
  const a=await fixture('Alpha','A'.repeat(43),7),b=await fixture('Beta','B'.repeat(43),8);otherOrigin=b;
  const profile=path.join(temp,'profile');await fs.mkdir(profile);const harness=path.join(temp,'main.cjs');
  const fixtureLaunch=packagedPath?require('./fixture-windows-trust.cjs').createFixtureLaunch(cert,key,certificate,{profile,origins:[a,b],rootPath,rootCertificate}):undefined;
  const launchEnv={...(fixtureLaunch?.env??process.env),PHARA_BUNDLED_UI:'1',NODE_EXTRA_CA_CERTS:rootPath??cert};
  let negativeOrigin='',negativeRequests=0;
  if(packagedPath){
   // Different ephemeral loopback leaf: never authorized by the launch pin or
   // Node extra CA. The actual packaged process must reject it on both stacks.
   const badCert=path.join(temp,'negative-cert.pem'),badKey=path.join(temp,'negative-key.pem');
   execFileSync(process.env.PHARA_SMOKE_OPENSSL||'C:/Program Files/Git/usr/bin/openssl.exe',['req','-x509','-newkey','rsa:2048','-nodes','-days','1','-keyout',badKey,'-out',badCert,'-subj','/CN=localhost','-addext','subjectAltName=DNS:localhost,IP:127.0.0.1','-addext','basicConstraints=critical,CA:FALSE','-addext','keyUsage=critical,digitalSignature,keyEncipherment','-addext','extendedKeyUsage=serverAuth'],{stdio:'ignore',windowsHide:true,timeout:15000});
   const badBytes=await fs.readFile(badCert),badCertificate=new X509Certificate(badBytes);
   assert.notEqual(createHash('sha256').update(badCertificate.publicKey.export({type:'spki',format:'der'})).digest('base64'),fixtureLaunch.pin);
   const negative=https.createServer({key:await fs.readFile(badKey),cert:badBytes},(_req,res)=>{negativeRequests++;res.writeHead(200).end('unexpected');});
   servers.push(negative);await new Promise(resolve=>negative.listen(0,'127.0.0.1',resolve));negativeOrigin='https://127.0.0.1:'+negative.address().port;
  }

  await fs.writeFile(harness,`const {app,dialog}=require('electron');app.setPath('userData',${JSON.stringify(profile)});app.setPath('sessionData',${JSON.stringify(profile)});app.on('browser-window-created',(_e,w)=>w.hide());app.on('session-created',ses=>{ses.setCertificateVerifyProc((request,callback)=>{const expected=request.hostname==='127.0.0.1'&&new (require('node:crypto').X509Certificate)(request.certificate.data).fingerprint256.replaceAll(':','').toLowerCase()===${JSON.stringify(fingerprint)};callback(expected?0:-3);});});app.on('certificate-error',(event,_contents,url,_error,certificate,callback)=>{const expected=${JSON.stringify([a,b])}.includes(new URL(url).origin)&&new (require('node:crypto').X509Certificate)(certificate.data).fingerprint256.replaceAll(':','').toLowerCase()===${JSON.stringify(fingerprint)};if(expected){event.preventDefault();callback(true);}else callback(false);});const oldDialog=dialog.showMessageBox;dialog.showMessageBox=(win,opts)=>opts?.title==='Р вЂќР С•Р В±Р В°Р Р†Р С‘РЎвЂљРЎРЉ РЎРѓР ВµРЎР‚Р Р†Р ВµРЎР‚?'?Promise.resolve({response:0}):oldDialog(win,opts);require(${JSON.stringify(mainPath)});`);
  phase='launch';app=await _electron.launch({executablePath:electronPath,args:fixtureLaunch?[...fixtureLaunch.args]:[harness],env:launchEnv,timeout:20000});
  if(packagedPath){const identity=await app.evaluate(({app})=>({packaged:app.isPackaged,exe:app.getPath('exe'),userData:app.getPath('userData')}));assert.equal(identity.packaged,true);assert.equal(path.relative(path.resolve(packagedPath),path.resolve(identity.exe)),'');assert.equal(path.relative(path.resolve(profile),path.resolve(identity.userData)),'','packaged app must use disposable profile');}
  const verifyPackagedTLS=async()=>{
   phase='exact process-local TLS fixture admission';
   const nodeAdmission=await app.evaluate(require('./fixture-windows-trust.cjs').admitFixtureNodeCA,{pem:certificate.toString(),rootPem:rootCertificate.toString(),pin:fixtureLaunch.pin,profile,exe:packagedPath,fingerprint:certificate.fingerprint256,rootFingerprint:rootCertificate.fingerprint256});
   assert.equal(nodeAdmission.verified,true,'exact packaged Node CA admission unavailable');
   console.log('Verified exact thread-local Node fixture root ('+nodeAdmission.version+').');
   const checks=await app.evaluate(async({app,session},{allowed,denied,pin})=>{
    const cli=app.commandLine,isolated=session.fromPartition('phara-synthetic-tls-admission');
    const check=async(fetcher,url,expectDenied=false)=>{try{const r=await fetcher(url,{credentials:'omit',redirect:'error',signal:AbortSignal.timeout(6000)});await r.body?.cancel();return {ok:!expectDenied&&r.ok,status:r.status};}catch(e){const raw=String(e?.cause?.code??e?.code??e?.message??''),code=(raw.match(/[A-Z][A-Z_]{4,80}/)||[])[0]??'UNCLASSIFIED';return {ok:expectDenied&&/CERT_AUTHORITY_INVALID|DEPTH_ZERO_SELF_SIGNED_CERT|SELF_SIGNED_CERT_IN_CHAIN|UNABLE_TO_VERIFY_LEAF_SIGNATURE|UNABLE_TO_GET_ISSUER_CERT_LOCALLY/.test(raw),code};}};
    const diagnostics={chromiumAllowed:await check((url,o)=>isolated.fetch(url,o),allowed),chromiumDenied:await check((url,o)=>isolated.fetch(url,o),denied,true),nodeAllowed:await check(fetch,allowed),nodeDenied:await check(fetch,denied,true)};return {pin:cli.getSwitchValue('ignore-certificate-errors-spki-list')===pin,broad:cli.hasSwitch('ignore-certificate-errors'),...Object.fromEntries(Object.entries(diagnostics).map(([k,v])=>[k,v.ok])),diagnostics};
   },{allowed:a+'/api/client-info',denied:negativeOrigin+'/api/probe',pin:fixtureLaunch.pin});
   const {diagnostics,...receipt}=checks;assert.deepEqual(receipt,{pin:true,broad:false,chromiumAllowed:true,chromiumDenied:true,nodeAllowed:true,nodeDenied:true},'exact packaged process-local TLS fixture admission failed: '+JSON.stringify(diagnostics));
   assert.equal(negativeRequests,0,'unmatched certificate reached HTTP handler');
   console.log('PASS exact ephemeral SPKI accepted in isolated packaged Chromium and matching Node leaf; unrelated certificate denied');
  };
  if(packagedPath)await verifyPackagedTLS();
  let shell=await app.firstWindow();shell.setDefaultTimeout(10000);
  const guests=()=>app.evaluate(({webContents})=>webContents.getAllWebContents().filter(c=>c.getURL().startsWith('https://127.0.0.1:')).map(c=>({id:c.id,url:c.getURL()})));
  const evalGuest=(id,script)=>app.evaluate(({webContents},{id,script})=>webContents.fromId(id).executeJavaScript(script),{id,script});
  let menu=require('./context-menu-fixture.cjs').contextFixture(app,shell,waitFor);
  async function add(origin){if(!await shell.locator('#server-panel').isVisible()){await shell.locator('#server-menu').click();if(await menu.native()){await menu.click('#show-add');await shell.locator('#server-panel:not([hidden])').waitFor();}}await shell.locator('#show-add').click();await shell.locator('#address').fill(origin);await shell.locator('#probe').click();await shell.locator('#confirm-form:not([hidden])').waitFor();await shell.locator('#confirm').click();return (await waitFor(async()=> (await guests()).find(g=>g.url.startsWith(origin)), 'guest for '+origin)).id;}
  async function login(id,name){await waitFor(()=>evalGuest(id,`!!document.querySelector('#login:not([hidden])')&&!!window.pharaShell`),'local login');await evalGuest(id,`(()=>{const form=document.querySelector('#login');form.elements.email.value=${JSON.stringify(name.toLowerCase()+'@fixture.example.test')};form.elements.password.value='synthetic-fixture-only-password';form.requestSubmit();return true})()`);try{await waitFor(()=>evalGuest(id,`!!document.querySelector('#account:not([hidden])')`),'authenticated account '+name)}catch(e){console.error('login diagnostic',await evalGuest(id,`({valid:document.querySelector('#login').checkValidity(),message:document.querySelector('#message')?.textContent,invalid:Array.from(document.querySelectorAll('#login :invalid'),el=>el.name)})`),records.map(r=>({name:r.name,path:r.path,method:r.method,origin:r.origin,cookiePresent:!!r.cookie,bodyPresent:!!r.body})));throw e}}
  phase='alpha boot';let aid=await add(a);try{await waitFor(()=>evalGuest(aid,`!!document.querySelector('#native-account-link:not([hidden])')`),'local native link form');}catch(e){console.error('guest diagnostic fetch',await evalGuest(aid,`fetch('/api/auth/session').then(async r=>({status:r.status,text:await r.text()})).catch(e=>({err:e.message}))`));console.error('guest diagnostic',await evalGuest(aid,`({url:location.href,title:document.title,ready:document.readyState,login:!!document.querySelector('#login'),loginHidden:document.querySelector('#login')?.hidden,link:!!document.querySelector('#native-account-link'),linkHidden:document.querySelector('#native-account-link')?.hidden,bridge:!!window.pharaShell,body:document.body?.textContent?.slice(0,200),scripts:Array.from(document.scripts,s=>s.src)})`),records.map(r=>({name:r.name,path:r.path,method:r.method})));throw e}assert.equal(records.filter(r=>!r.path.startsWith('/api/')).length,0,'local UI must never request remote assets');console.log('PASS actual built local login boot; remote root/HTML/JS/CSS not requested');
  phase='activation link';const activationToken='R'.repeat(43);const pasteLink=value=>evalGuest(aid,`(()=>{const form=document.querySelector('#native-account-link');form.elements.link.value=${JSON.stringify(value)};form.requestSubmit();return form.elements.link.value})()`);
  assert.equal(await pasteLink(b+'/#activate='+activationToken),'');assert.equal(records.filter(r=>r.path==='/api/auth/activation').length,0);
  assert.equal(await pasteLink(a+'/#activate='+activationToken),'');await waitFor(()=>evalGuest(aid,`!!document.querySelector('#activation:not([hidden])')`),'activation form');const activations=records.filter(r=>r.path==='/api/auth/activation');assert.equal(activations.length,1);assert.equal(activations[0].name,'Alpha');assert.equal(activations[0].origin,a);assert.equal(activations[0].body.token,activationToken);assert.equal(await evalGuest(aid,`location.href.includes(${JSON.stringify(activationToken)})||[...Object.values(localStorage),...Object.values(sessionStorage)].some(v=>v.includes(${JSON.stringify(activationToken)}))`),false);
  await evalGuest(aid,`location.reload();true`);await waitFor(()=>evalGuest(aid,`!!document.querySelector('#login:not([hidden])')`),'login after cancelled/reloaded activation');console.log('PASS actual pasted activation link origin binding and no token persistence/navigation');
  phase='alpha login';await login(aid,'Alpha');assert.ok(records.some(r=>r.path==='/api/auth/login'&&r.origin===a&&r.name==='Alpha'));assert.ok(records.some(r=>r.path==='/api/auth/session'&&r.name==='Alpha'&&r.cookie===`${cookieName}=${'A'.repeat(43)}`));console.log('PASS actual same-origin login Origin, Set-Cookie and authenticated session');
  phase='API stream';const echo=await evalGuest(aid,`fetch('/api/fixture/echo',{method:'POST',headers:{'Content-Type':'application/json'},body:'{"synthetic":true}'}).then(r=>r.json())`);assert.deepEqual(echo,{accountId:7,body:'{"synthetic":true}',origin:a});
  const bytes=await evalGuest(aid,`fetch('/api/fixture/stream',{headers:{Range:'bytes=1024-'}}).then(async r=>{const b=await r.arrayBuffer();return {status:r.status,size:b.byteLength,range:r.headers.get('Content-Range'),hash:Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',b)),v=>v.toString(16).padStart(2,'0')).join('')}})`);assert.deepEqual(bytes,{status:206,size:bodyBytes.length-1024,range:`bytes 1024-${bodyBytes.length-1}/${bodyBytes.length}`,hash:createHash('sha256').update(bodyBytes.subarray(1024)).digest('hex')});assert.equal(await evalGuest(aid,`fetch('/api/fixture/redirect').then(r=>r.status)`),502);assert.ok(!records.some(r=>r.path==='/api/fixture/target'));console.log('PASS same-origin API POST/Origin, authenticated range bytes and strict redirect rejection');
  phase='WSS';const wss=await evalGuest(aid,`new Promise((resolve,reject)=>{const ws=new WebSocket(location.origin.replace('https:','wss:')+'/api/messenger/v1/ws');ws.onmessage=e=>{ws.close();resolve(e.data)};ws.onerror=()=>reject(Error('WebSocket failed'));setTimeout(()=>reject(Error('WebSocket timed out')),5000)})`);assert.equal(wss,'fixture-Alpha');console.log('PASS actual TLS WebSocket cookie and Origin');
  const foreign=await evalGuest(aid,`Promise.all([fetch(${JSON.stringify(b+'/api/fixture/echo')},{method:'POST',body:'foreign'}).then(()=>false,()=>true),new Promise(resolve=>{const ws=new WebSocket(${JSON.stringify(b.replace('https:','wss:')+'/api/messenger/v1/ws')});ws.onopen=()=>{ws.close();resolve(false)};ws.onerror=()=>resolve(true);setTimeout(()=>resolve(false),5000)})])`);assert.deepEqual(foreign,[true,true]);assert.equal(records.filter(r=>r.name==='Beta').length,0);console.log('PASS actual foreign-port API and WebSocket requests blocked');
  phase='actual messenger';await evalGuest(aid,`location.assign('/?service=launcher');true`);
  await waitFor(()=>evalGuest(aid,`!!document.querySelector('#service-launcher:not([hidden]) #native-workspace-link:not([hidden])')`),'native launcher link form');
  const openLink=value=>evalGuest(aid,`(()=>{const form=document.querySelector('#native-workspace-link');form.elements.link.value=${JSON.stringify(value)};form.requestSubmit();return true})()`);
  await openLink(b+'/messenger/?channel='+channelID);assert.equal(await evalGuest(aid,'location.origin'),a);
  await openLink(a+'/messenger/?channel='+channelID);
  await waitFor(()=>evalGuest(aid,`document.querySelector('#messenger-channel-name')?.textContent==='Fixture channel'&&!!document.querySelector('.messenger-message-editor[contenteditable="true"]')`),'actual text channel composer');
  await evalGuest(aid,`(()=>{document.querySelector('.messenger-message-editor[contenteditable="true"]').focus();return true})()`);
  await app.evaluate(({webContents},id)=>webContents.fromId(id).insertText('Synthetic local message'),aid);
  try{await waitFor(()=>evalGuest(aid,`!document.querySelector('.messenger-send').disabled&&document.querySelector('.messenger-message-editor').textContent.includes('Synthetic local message')`),'composer enabled');await evalGuest(aid,`document.querySelector('.messenger-send').click();true`);await waitFor(()=>records.some(r=>r.path===`/api/messenger/v1/channels/${channelID}/messages`&&r.method==='POST'&&r.origin===a),'actual text send');}catch(error){console.error('synthetic messenger diagnostic',await evalGuest(aid,`({editor:document.querySelector('.messenger-message-editor')?.textContent,disabled:document.querySelector('.messenger-send')?.disabled,note:document.querySelector('.messenger-chat-note')?.textContent,connection:document.querySelector('.messenger-chat-connection')?.textContent})`),records.filter(r=>r.path.startsWith('/api/messenger/')).map(r=>({path:r.path,method:r.method,origin:r.origin})));throw error}
  await waitFor(()=>evalGuest(aid,`!!document.querySelector('[data-message-id="${messageID}"]')&&document.querySelector('#messenger-chat-host').textContent.includes('Synthetic local message')`),'confirmed text render');
  await evalGuest(aid,`location.assign('/');true`);await waitFor(()=>evalGuest(aid,`document.querySelector('#account')&&!document.querySelector('#account').hidden`),'workspace return');
  console.log('PASS actual bundled text messenger channel login and confirmed message send/render (synthetic API server)');
  if(packagedPath){
   // Ordinary signed-package-shaped app, actual main/preload/account and current
   // route. No mocked eligibility, context, cookie, storage or IPC handler.
   phase='packaged native durable cache';cachePhase=true;
   const selectCacheSpace=async id=>{await evalGuest(id,`location.assign('/?space=7');true`);await waitFor(()=>evalGuest(id,`!!window.pharaTaskPageCache&&!!document.querySelector('[data-directory-space="7"]')`),'authorized space directory and ordinary packaged cache bridge');await evalGuest(id,`(()=>{if(document.querySelector('#space-access')?.hidden)document.querySelector('[data-directory-space="7"]')?.click();return true;})()`);await waitFor(()=>evalGuest(id,`location.search.includes('space=7')&&!!document.querySelector('#space-access:not([hidden])')`),'actual selected authorized space');};
   await selectCacheSpace(aid);
   const readCache=id=>evalGuest(id,'window.pharaTaskPageCache.read()');
   const initial=await waitFor(()=>readCache(aid),'initial authorized cache IPC');assert.deepEqual(initial.page,cachePage);assert.equal(initial.serverScope,scopeID);assert.equal(records.filter(r=>r.cacheResponse===200).length,1);
   const readDetail=id=>evalGuest(id,'window.pharaTaskPageCache.readDetail(7)');
   const initialDetail=await waitFor(()=>readDetail(aid),'initial authorized task detail IPC');assert.deepEqual(initialDetail,{page:cacheDetail,source:'live-200',serverScope:scopeID,admittedRole:'reader'});
   const dir=path.join(profile,'task-page-private-v1','task-page-representation-v1'),names=await fs.readdir(dir);assert.equal(names.length,2);for(const n of names){const disk=await fs.readFile(path.join(dir,n));for(const word of ['Synthetic durable cache task','Synthetic detail description','CACHE-7','__Host-phara_session','A'.repeat(43),a])assert.equal(disk.includes(Buffer.from(word)),false);}
   const personalDir=path.join(profile,'task-page-private-v1','workspace-personal-page-v1'),readPersonal=(id,lane)=>evalGuest(id,'window.pharaPersonalPageCache.'+lane+'()');
   for(const [lane,value] of [['readNavigation',personalNavigation],['readInbox',personalInbox],['readUnreadInbox',personalInbox]]){
    const first=await waitFor(()=>readPersonal(aid,lane),'initial authorized personal '+lane);assert.deepEqual(first.page,value);
   }
   const personalNames=await fs.readdir(personalDir);assert.equal(personalNames.length,3);for(const n of personalNames)assert.equal((await fs.readFile(path.join(personalDir,n))).includes(Buffer.from('Synthetic private inbox')),false);
   const libraryDir=path.join(profile,'task-page-private-v1','library-page-representation-v1');
   const readLibrary=id=>evalGuest(id,'window.pharaLibraryPageCache.read()'),readTree=id=>evalGuest(id,'window.pharaLibraryPageCache.readTree()'),readBoard=id=>evalGuest(id,'window.pharaLibraryPageCache.readBoard()');
   const initialLibrary=await waitFor(()=>readLibrary(aid),'initial authorized library folder IPC');assert.deepEqual(initialLibrary.page,libraryFolder);
   const initialTree=await waitFor(()=>readTree(aid),'initial authorized library root tree IPC');assert.deepEqual(initialTree.page,libraryTree);
   const initialBoard=await waitFor(()=>readBoard(aid),'initial authorized complete Board IPC');assert.deepEqual(initialBoard.page,libraryBoard);assert.equal(initialBoard.source,'live-200');
   const selectLibraryDoc=async id=>{await evalGuest(id,"location.assign('/?space=7&document=3');true");await waitFor(()=>evalGuest(id,"!!window.pharaLibraryPageCache&&new URLSearchParams(location.search).get('space')==='7'&&new URLSearchParams(location.search).get('document')==='3'&&!!document.querySelector('#space-access:not([hidden])')"),'actual selected library document route');};
   await selectLibraryDoc(aid);const docBefore=await waitFor(()=>readLibrary(aid),'initial selected document native cache');assert.deepEqual(docBefore.page,libraryDoc);
   const libraryNames=await fs.readdir(libraryDir);assert.ok(libraryNames.length>=4);for(const n of libraryNames){const bytes=await fs.readFile(path.join(libraryDir,n));assert.equal(bytes.includes(Buffer.from('Synthetic saved document')),false);assert.equal(bytes.includes(Buffer.from('Synthetic folder')),false);assert.equal(bytes.includes(Buffer.from('Synthetic private board')),false);}
   phase='packaged Messenger durable history';historyPhase=true;
   const historyPath='/messenger/?channel='+channelID,historyEndpoint='/api/messenger/v1/channels/'+channelID,historyDir=path.join(profile,'task-page-private-v1','messenger-history-v1');
   const selectHistory=async id=>{if(!await evalGuest(id,`location.pathname==='/messenger/'&&location.search.includes('channel='+${JSON.stringify(channelID)})`))await evalGuest(id,`location.assign(${JSON.stringify(historyPath)});true`);await waitFor(()=>evalGuest(id,`!!window.pharaMessengerHistoryCache&&document.querySelector('#messenger-channel-name')?.textContent==='Fixture channel'&&location.search.includes('channel='+${JSON.stringify(channelID)})`),'actual selected authorized Messenger channel');};
   await selectHistory(aid);
   await waitFor(()=>evalGuest(aid,`!!document.querySelector('[data-message-id="${peerID}"]')&&document.querySelector('#messenger-chat-host')?.textContent.includes('Synthetic cached peer message')`),'actual initial Messenger body rendered');
   await waitFor(async()=>{try{return (await fs.readdir(historyDir)).length===1;}catch{return false;}},'actual packaged Messenger cache disk write');
   assert.equal(records.filter(r=>r.historyFull).length,1);
   const listDir=path.join(profile,'task-page-private-v1','messenger-member-list-v1');
   const list=await waitFor(()=>evalGuest(aid,'window.pharaMessengerMemberListCache.read()'),'actual packaged member list IPC');assert.equal(list.channels[0].name,'Fixture channel');
   const listNames=await fs.readdir(listDir);assert.equal(listNames.length,1);assert.equal((await fs.readFile(path.join(listDir,listNames[0]))).includes(Buffer.from('Fixture channel')),false);assert.equal(records.filter(r=>r.listResponse===200).length,1);
   const historyNames=await fs.readdir(historyDir),historyDisk=await fs.readFile(path.join(historyDir,historyNames[0]));for(const word of ['Synthetic cached peer message','Synthetic local message',receiptBefore,membershipProof,'__Host-phara_session','A'.repeat(43),a])assert.equal(historyDisk.includes(Buffer.from(word)),false);
   // Inspect only this disposable fixture's own encrypted file. The actual
   // packaged Electron safeStorage must unwrap the key; test-only plaintext
   // asserts receipt capabilities were excluded, not merely encrypted.
   const fixtureProfile=await waitFor(async()=>{try{return JSON.parse(await fs.readFile(path.join(profile,'multi-server-v1.json'),'utf8')).servers.find(s=>s.origin===a)?.profileId;}catch{return undefined;}},'exact disposable Alpha registry identity');
   assert.equal(historyDisk.subarray(0,4).toString(),'PMH1');const wrappedLen=historyDisk.readUInt16BE(4);
   const wrapped=historyDisk.subarray(6,6+wrappedLen).toString('base64');
   const keyText=await app.evaluate(({safeStorage},value)=>{if(!safeStorage.isEncryptionAvailable())throw Error('real Windows DPAPI unavailable');return safeStorage.decryptString(Buffer.from(value,'base64'));},wrapped);
   const fixtureKey=Buffer.from(keyText,'base64url');assert.equal(fixtureKey.length,32);
   const fixtureDecipher=createDecipheriv('aes-256-gcm',fixtureKey,historyDisk.subarray(6+wrappedLen,18+wrappedLen));
   fixtureDecipher.setAAD(Buffer.from('phara-messenger-history-v1\n'+JSON.stringify([1,a,scopeID,fixtureProfile,7,channelID])+'\n'+membershipProof));fixtureDecipher.setAuthTag(historyDisk.subarray(18+wrappedLen,34+wrappedLen));
   const fixturePlain=Buffer.concat([fixtureDecipher.update(historyDisk.subarray(34+wrappedLen)),fixtureDecipher.final()]);
   try{const parsed=JSON.parse(fixturePlain.toString('utf8'));assert.deepEqual(parsed.messages.map(m=>m.id),[messageID,peerID]);assert.ok(parsed.messages.every(m=>!Object.hasOwn(m,'receiptToken')&&!Object.hasOwn(m,'receiptSummary')));assert.ok(!fixturePlain.includes(Buffer.from(receiptBefore))&&!fixturePlain.includes(Buffer.from(membershipProof)));}finally{fixtureKey.fill(0);fixturePlain.fill(0);}
   const discussionDir=path.join(profile,'task-page-private-v1','messenger-discussion-page-v1'),readDiscussion=(id,filter)=>evalGuest(id,'window.pharaMessengerDiscussionCache.read('+filter+')');
   for(const filter of [false,true]){const first=await waitFor(()=>readDiscussion(aid,filter),'actual packaged discussion page '+filter);assert.deepEqual(first,{page:discussionPage,accountId:7,serverScope:scopeID,unreadOnly:filter,source:'live-200'});}
   const discussionNames=await fs.readdir(discussionDir);assert.equal(discussionNames.length,2);for(const n of discussionNames){const bytes=await fs.readFile(path.join(discussionDir,n));for(const word of ['Synthetic followed discussion','Synthetic participant','A'.repeat(43),a])assert.equal(bytes.includes(Buffer.from(word)),false);}
   // Persist an idle launcher route across the process restart so no Messenger
   // broker runs before the exact new process's Node CA fixture is admitted.
   await evalGuest(aid,`location.assign('/?service=launcher');true`);
   await waitFor(()=>evalGuest(aid,`!!document.querySelector('#service-launcher:not([hidden])')`),'idle launcher before actual process restart');
   await waitFor(async()=>{try{return JSON.parse(await fs.readFile(path.join(profile,'multi-server-v1.json'),'utf8')).servers.find(s=>s.origin===a)?.tabs.some(t=>t.service==='launcher');}catch{return false;}},'durable idle launcher route');
   const beforeHistoryRestart=records.length;
   phase='packaged native cache restart';await app.close();app=undefined;historyRestarted=true;
   app=await _electron.launch({executablePath:electronPath,args:[...fixtureLaunch.args],env:launchEnv,timeout:20000});
   await verifyPackagedTLS();
   shell=await app.firstWindow();shell.setDefaultTimeout(10000);menu=require('./context-menu-fixture.cjs').contextFixture(app,shell,waitFor);
   aid=(await waitFor(async()=> (await guests()).find(g=>g.url.startsWith(a+'/')),'restored Alpha native tab')).id;
   await selectHistory(aid);
   await waitFor(()=>evalGuest(aid,`!!document.querySelector('[data-message-id="${newPeerID}"]')&&!!document.querySelector('[data-message-id="${peerID}"]')&&!document.querySelector('[data-message-id="${messageID}"]')`),'actual restored history with delta-only deletion and new message');
   const replayRecords=records.slice(beforeHistoryRestart);
   assert.equal(records.filter(r=>r.historyFull).length,1,'restarting actual packaged Messenger must not fetch whole bodies again');
   assert.ok(replayRecords.some(r=>r.path===historyEndpoint+'/events'&&r.query.includes('after=2')),'actual delta replay from durable cursor');
   assert.ok(replayRecords.some(r=>r.path===historyEndpoint+'/cache-access'&&r.query.includes(peerID)&&r.query.includes(newPeerID)),'fresh membership-bound receipt metadata');
   const historyRead=await evalGuest(aid,'window.pharaMessengerHistoryCache.read()');assert.equal(historyRead.source,'replay');assert.deepEqual(historyRead.page.messages.map(m=>m.id),[peerID,newPeerID]);assert.ok(historyRead.page.messages.every(m=>m.receiptToken===receiptAfter));
   const listAfter=await waitFor(()=>evalGuest(aid,'window.pharaMessengerMemberListCache.read()'),'actual member list cache after restart');assert.equal(listAfter.source,'live-304');assert.equal(records.filter(r=>r.listResponse===200).length,1);
   for(const filter of [false,true]){const again=await waitFor(()=>readDiscussion(aid,filter),'actual packaged discussion restart '+filter);assert.deepEqual(again,{page:discussionPage,accountId:7,serverScope:scopeID,unreadOnly:filter,source:'live-304'});}
   assert.equal(records.filter(r=>r.discussionResponse===200).length,2,'unchanged tracked/unread discussion first pages are not redownloaded after actual restart');
   discussionChanged=true;assert.deepEqual((await readDiscussion(aid,false)).page,{rows:[],people:[],more:false});discussionDenied=true;assert.equal(await readDiscussion(aid,true),undefined);assert.deepEqual(await fs.readdir(discussionDir),[]);discussionDenied=false;
   console.log('PASS ordinary packaged main+preload authorized tracked and unread discussion encrypted restart 304, current changed projection and revoke purge');
   historyDenied=true;assert.equal(await evalGuest(aid,'window.pharaMessengerHistoryCache.read()'),undefined);assert.deepEqual(await fs.readdir(historyDir),[]);historyDenied=false;
   listDenied=true;assert.equal(await evalGuest(aid,'window.pharaMessengerMemberListCache.read()'),undefined);assert.deepEqual(await fs.readdir(listDir),[]);listDenied=false;historyPhase=false;
   console.log('PASS ordinary packaged main+preload local encrypted Messenger history, actual restart delta-only, deletion, fresh receipt tokens and membership revocation purge');
   await selectCacheSpace(aid);const restart=await waitFor(()=>readCache(aid),'authorized cache IPC after actual process restart');assert.deepEqual(restart,{page:cachePage,source:'live-304',serverScope:scopeID});
   const restartedDetail=await waitFor(()=>readDetail(aid),'task detail IPC after actual process restart');assert.deepEqual(restartedDetail,{page:cacheDetail,source:'live-304',serverScope:scopeID,admittedRole:'reader'});
   assert.equal(records.filter(r=>r.cacheResponse===200).length,2);assert.ok(records.some(r=>r.cacheResponse===304&&r.cacheTag===cacheTag));assert.ok(records.some(r=>r.cacheResponse===304&&r.cacheTag===detailTag));
   for(const [lane,value] of [['readNavigation',personalNavigation],['readInbox',personalInbox],['readUnreadInbox',personalInbox]]){
    const back=await waitFor(()=>readPersonal(aid,lane),'actual personal cache after restart '+lane);assert.equal(back.source,'live-304');assert.deepEqual(back.page,value);
   }
   personalDenied=true;for(const lane of ['readNavigation','readInbox','readUnreadInbox'])assert.equal(await readPersonal(aid,lane),undefined);assert.deepEqual(await fs.readdir(personalDir),[]);personalDenied=false;
   console.log('PASS ordinary packaged main+preload authorized navigation and inbox/unread inbox encrypted restart 304, denial purge');
   const libraryAfter=await waitFor(()=>readLibrary(aid),'folder cache after restart'),treeAfter=await waitFor(()=>readTree(aid),'tree cache after restart');
   assert.equal(libraryAfter.source,'live-304');assert.deepEqual(libraryAfter.page,libraryFolder);assert.equal(treeAfter.source,'live-304');assert.deepEqual(treeAfter.page,libraryTree);
   const boardAfter=await waitFor(()=>readBoard(aid),'complete Board cache after restart');assert.equal(boardAfter.source,'live-304');assert.deepEqual(boardAfter.page,libraryBoard);
   await selectLibraryDoc(aid);const docAfter=await waitFor(()=>readLibrary(aid),'selected document cache after restart');assert.equal(docAfter.source,'live-304');assert.deepEqual(docAfter.page,libraryDoc);
   libraryDenied=true;assert.equal(await readLibrary(aid),undefined);await selectCacheSpace(aid);assert.equal(await readLibrary(aid),undefined);assert.equal(await readTree(aid),undefined);assert.equal(await readBoard(aid),undefined);assert.deepEqual(await fs.readdir(libraryDir),[]);libraryDenied=false;
   console.log('PASS ordinary packaged main+preload authorized channel list, library folder and root tree encrypted restart 304, denial purge');
   console.log('PASS ordinary packaged main+preload complete Board encrypted restart 304, denial purge');
   cacheDenied=true;assert.equal(await readCache(aid),undefined);assert.equal(await readDetail(aid),undefined);assert.deepEqual(await fs.readdir(dir),[]);cacheDenied=false;cachePhase=false;
   console.log('PASS ordinary packaged main+preload authorized task cache, encrypted local file, process restart 304 without redownload, revoked representation purge');
  }
  phase='beta isolation';const bid=await add(b);await login(bid,'Beta');assert.ok(records.some(r=>r.name==='Beta'&&r.path==='/api/auth/session'&&r.cookie===`${cookieName}=${'B'.repeat(43)}`));assert.ok(!records.some(r=>(r.name==='Alpha'&&r.cookie.includes('B'.repeat(43)))||(r.name==='Beta'&&r.cookie.includes('A'.repeat(43)))));assert.equal(await evalGuest(bid,`fetch('/api/auth/session').then(r=>r.json()).then(j=>j.accountId)`),8);assert.equal(await evalGuest(aid,`fetch('/api/auth/session').then(r=>r.json()).then(j=>j.accountId)`),7);
  await evalGuest(bid,`(()=>{const script=document.createElement('script');script.src='/evil.js';document.head.append(script);return true})()`);await new Promise(r=>setTimeout(r,300));assert.equal(await evalGuest(bid,'Boolean(window.__remoteExecuted)'),false);assert.equal(records.filter(r=>!r.path.startsWith('/api/')).length,0);console.log('PASS distinct port profiles/cookies and blocked remote executable fallback');
  phase='done';console.log(packagedPath?'PASS installed rehearsal Windows runtime (synthetic HTTPS peers)':'PASS API-only opt-in runtime (not packaged or real server/device)');
 }finally{if(app)await Promise.race([app.close().catch(()=>{}),new Promise(resolve=>setTimeout(()=>{try{app.process().kill()}catch{}resolve()},4000))]);for(const socket of sockets)socket.destroy();for(const server of servers){server.closeAllConnections();await new Promise(resolve=>server.close(resolve));}const resolved=await fs.realpath(temp);if(path.dirname(resolved)===tempRoot&&path.basename(resolved).startsWith('phara-api-only-smoke-'))await fs.rm(resolved,{recursive:true,force:true}).catch(()=>{});clearTimeout(hardDeadline);}
}
run().then(()=>process.exit(0),e=>{console.error(e);process.exit(1)});
