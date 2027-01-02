"use strict";
const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto');
const {createTaskPageCacheBroker,createTaskPageGuestCapture,purgeTaskPageProfile,profileHash}=require('./task-page-cache-broker.cjs');
const FIXTURE_SCOPE='11111111-1111-4111-8111-111111111111',PROFILE='22222222-2222-4222-8222-222222222222',TAB='33333333-3333-4333-8333-333333333333';
const origin='https://fixture.invalid:8443',route='/api/spaces/7/tasks?board=1';
function wrapper(){const master=crypto.randomBytes(32);return {isEncryptionAvailable:()=>true,encryptString(text){const n=crypto.randomBytes(12),c=crypto.createCipheriv('aes-256-gcm',master,n);return Buffer.concat([n,c.update(text),c.final(),c.getAuthTag()]);},decryptString(b){const d=crypto.createDecipheriv('aes-256-gcm',master,b.subarray(0,12));d.setAuthTag(b.subarray(-16));return Buffer.concat([d.update(b.subarray(12,-16)),d.final()]).toString();}};}
function page(title='Synthetic current task',role='reader'){return {code:'CACHE',locked:true,canManage:false,role,tasks:[{id:7,number:'CACHE-7',title,statusId:1,status:'Open',completed:false,version:1,assigneeId:null,assigneeEmail:null,assigneePerson:null,archived:false,kind:'task',parentId:null,assignedToMe:false,createdByMe:true,watching:false,watchingManually:false,dueDate:null,overdue:false}],next:null,workflow:null,dateFields:[],textFields:[],numberFields:[],checkboxFields:[],listFields:[],employeeFields:[],employeeOptions:[],board:{fields:['number'],version:1,assignees:[],cards:[]}};}
// Independently pin actual Go task_page_conditional.go byte contract, not the
// broker's implementation. Synthetic body/cookie only, no network requests.
function etag(v,account=7,space=7){return '"phara-task-page-v1-'+crypto.createHash('sha256').update(Buffer.from(['phara-task-page-v1',account,space,v.role,`/api/spaces/${space}/tasks`,'board=1',''].join('\0'))).update(Buffer.from(JSON.stringify(v))).digest('hex')+'"';}
function fixture(t){const root=fs.mkdtempSync(path.join(__dirname,'task-page-fixture-'));t.after(()=>{assert.equal(path.dirname(root),__dirname);fs.rmSync(root,{recursive:true});});let cookie='A'.repeat(43),scope=FIXTURE_SCOPE,actualAccount=7,mode='normal',value=page();const calls=[];let taskHook;
 const session={cookies:{async get(opts){assert.deepEqual(opts,{url:binding.origin,name:'__Host-phara_session'});return [{secure:true,httpOnly:true,hostOnly:true,path:'/',value:cookie}];}}};
 let binding={origin,profileId:PROFILE,tabId:TAB,accountId:7,spaceId:7,documentGeneration:1,serverEpoch:1,frameURL:origin+'/?space=7',session};
 const fetcher=async(url,opts)=>{assert.equal(opts.method,'GET');assert.equal(opts.credentials,'omit');assert.equal(opts.redirect,'error');assert.equal(opts.cache,'no-store');assert.equal(opts.headers.Cookie,'__Host-phara_session='+cookie);assert.equal(opts.headers['X-Phara-Account'],String(binding.accountId));const u=new URL(url);assert.equal(u.origin,binding.origin);calls.push({path:u.pathname+u.search,tag:opts.headers['If-None-Match'],opt:opts.headers['X-Phara-Task-Page-Cache']});if(u.pathname==='/api/auth/session'){assert.equal(u.search,'');if(mode==='auth-deny')return new Response(null,{status:401});return new Response(JSON.stringify({accountId:actualAccount,tasksEnabled:true,serverScope:scope}),{status:200});}assert.equal(u.pathname+u.search,`/api/spaces/${binding.spaceId}/tasks?board=1`);if(taskHook)await taskHook();if(mode==='deny')return new Response(null,{status:403});if(mode==='network')throw Error('offline');const tag=etag(value,actualAccount,binding.spaceId);if(mode==='unsolicited304'&&opts.headers['X-Phara-Task-Page-Cache'])return new Response(null,{status:304,headers:{etag:'"phara-task-page-v1-'+'a'.repeat(64)+'"','cache-control':'no-store'}});if(opts.headers['If-None-Match']===tag){if(mode==='empty304'||mode==='body304')return {status:304,headers:new Headers({etag:tag,'cache-control':'no-store'}),body:new ReadableStream({start(c){if(mode==='body304')c.enqueue(Uint8Array.of(1));c.close();}})};return new Response(null,{status:304,headers:{etag:tag,'cache-control':'no-store'}});}return new Response(JSON.stringify(value)+'\n',{status:200,headers:opts.headers['X-Phara-Task-Page-Cache']?{etag:mode==='badtag'?'"phara-task-page-v1-'+'b'.repeat(64)+'"':tag,'cache-control':'no-store'}:{'cache-control':'no-store'}});};
 const safeStorage=wrapper();return {root,calls,open(onSessionDenied){return createTaskPageCacheBroker({privateRoot:root,safeStorage,capture:()=>binding,fetcher,onSessionDenied});},mode(v){mode=v;},value(v){value=v;},scope(v){scope=v;},account(n){actualAccount=n;},cookie(v){cookie=v;},bind(v){binding={...binding,...v};},hook(fn){taskHook=fn;},files(){const dir=path.join(root,'task-page-representation-v1');return fs.existsSync(dir)?fs.readdirSync(dir).map(n=>path.join(dir,n)):[];}};
}
test('current live 200 persisted, restart actual 304 only; no plaintext or pre-auth fallback',async t=>{const f=fixture(t),a=f.open();assert.deepEqual(await a.read(),{page:page(),source:'live-200',serverScope:FIXTURE_SCOPE});assert.equal(f.files().length,1);const disk=fs.readFileSync(f.files()[0]);for(const x of ['Synthetic current task','CACHE-7',origin,FIXTURE_SCOPE,'reader','phara-task-page-v1'])assert.equal(disk.includes(Buffer.from(x)),false);assert.deepEqual(await f.open().read(),{page:page(),source:'live-304',serverScope:FIXTURE_SCOPE});assert.deepEqual(f.calls.slice(-3).map(c=>c.path),['/api/auth/session',route,'/api/auth/session']);assert.equal(f.calls.at(-2).tag,etag(page()));f.mode('network');assert.equal(await f.open().read(),undefined);f.mode('normal');f.account(8);const before=f.calls.length;assert.equal(await f.open().read(),undefined);assert.equal(f.calls.length,before+1);});
test('changed authorized representation replaces old, revoked ACL clears exact record; server/profile/port scoped',async t=>{const f=fixture(t),a=f.open();await a.read();f.value(page('Synthetic changed','editor'));assert.deepEqual(await a.read(),{page:page('Synthetic changed','editor'),source:'live-200',serverScope:FIXTURE_SCOPE});assert.equal((await f.open().read()).source,'live-304');f.mode('deny');assert.equal(await a.read(),undefined);assert.equal(f.files().length,0);f.mode('normal');assert.equal((await a.read()).source,'live-200');f.scope('44444444-4444-4444-8444-444444444444');assert.equal((await f.open().read()).source,'live-200');assert.equal(f.calls.at(-2).tag,undefined);f.bind({profileId:'55555555-5555-4555-8555-555555555555'});assert.equal((await f.open().read()).source,'live-200');f.bind({origin:'https://fixture.invalid:8444',frameURL:'https://fixture.invalid:8444/?space=7'});assert.equal((await f.open().read()).source,'live-200');assert.equal(f.calls.at(-2).tag,undefined);});
test('tampered cache, malicious unsolicited 304, invalid tag, unsupported page fall closed',async t=>{const f=fixture(t),a=f.open();await a.read();const p=f.files()[0],raw=fs.readFileSync(p);raw[raw.length-1]^=1;fs.writeFileSync(p,raw);f.mode('unsolicited304');const out=await f.open().read();assert.deepEqual(out,{page:page(),source:'live-200',serverScope:FIXTURE_SCOPE});assert.deepEqual(f.calls.slice(-4).map(c=>c.path),['/api/auth/session',route,route,'/api/auth/session']);assert.equal(f.calls.at(-3).tag,undefined);assert.equal(f.calls.at(-2).opt,undefined);assert.equal(f.files().length,0);f.mode('badtag');assert.equal(await a.read(),undefined);assert.equal(f.files().length,0);f.mode('normal');f.value({...page(),secret:'not-a-task-dto'});assert.equal(await a.read(),undefined);assert.equal(f.files().length,0);});
test('same cookie and current guest epoch/route checked through all async boundaries',async t=>{const f=fixture(t),a=f.open();await a.read();let resume,entered;const start=new Promise(r=>entered=r);f.hook(()=>{entered();return new Promise(r=>resume=r);});const pending=a.read();await start;f.bind({documentGeneration:2});resume();assert.equal(await pending,undefined);f.hook(undefined);assert.equal((await f.open().read()).source,'live-304');let resume2,entered2;const start2=new Promise(r=>entered2=r);f.hook(()=>{entered2();return new Promise(r=>resume2=r);});const p2=a.read();await start2;f.cookie('B'.repeat(43));resume2();assert.equal(await p2,undefined);f.hook(undefined);f.bind({frameURL:origin+'/?space=8'});const n=f.calls.length;assert.equal(await a.read(),undefined);assert.equal(f.calls.length,n);});
test('post-response instance mismatch refuses stored and live body',async t=>{const f=fixture(t),a=f.open();await a.read();f.hook(async()=>f.scope('66666666-6666-4666-8666-666666666666'));assert.equal(await a.read(),undefined);assert.equal(f.files().length,0);});

test('existing native main-frame verifier, active assigned partition and actual route bind host capture',()=>{
 const {verifyGuest}=require('./ipc-security.cjs');const session={},other={},server={id:'fixture-server',origin,profileId:PROFILE},tab={id:TAB},frame={processId:12,routingId:34,url:origin+'/?space=7'},contents={mainFrame:frame,session,isDestroyed:()=>false};const event={sender:contents,senderFrame:frame};let active;const entry={server,tab,view:{webContents:contents},context:{signedIn:true,accountId:7,spaceId:7},documentGeneration:1,error:''};active=entry;
 const registry={get:id=>id===server.id?server:undefined,tab:(s,id)=>s===server&&id===tab.id?tab:undefined};const capture=createTaskPageGuestCapture({event,guest:e=>verifyGuest(e,entry,registry),activeEntry:()=>active,profile:()=>session,epoch:()=>0,validated:s=>s===server,closing:()=>false});assert.equal(capture().spaceId,7);assert.equal(capture().session,session);contents.session=other;assert.throws(capture,/cache-partition/);contents.session=session;event.senderFrame={...frame,routingId:99};assert.throws(capture,/untrusted-frame/);event.senderFrame=frame;entry.context.spaceId=8;assert.throws(capture,/cache-guest/);entry.context.spaceId=7;active=undefined;assert.throws(capture,/cache-guest/);
});

test('profile logout purges only exact origin+profile records and interrupted marker resumes before live read',async t=>{
 const f=fixture(t),a={origin,profileId:PROFILE},b={origin:'https://fixture.invalid:8444',profileId:'55555555-5555-4555-8555-555555555555'};
 assert.equal((await f.open().read()).source,'live-200');
 f.bind({origin:b.origin,profileId:b.profileId,frameURL:b.origin+'/?space=7'});
 assert.equal((await f.open().read()).source,'live-200');
 const af=f.files().find(file=>path.basename(file).startsWith(profileHash(a)+'.')),bf=f.files().find(file=>path.basename(file).startsWith(profileHash(b)+'.'));
 assert.ok(af&&bf&&af!==bf);const unrelated=fs.readFileSync(bf);
 assert.equal(purgeTaskPageProfile(f.root,a),true);assert.equal(fs.existsSync(af),false);assert.deepEqual(fs.readFileSync(bf),unrelated);
 assert.equal((await f.open().read()).source,'live-304');
 f.bind({origin:a.origin,profileId:a.profileId,frameURL:a.origin+'/?space=7'});
 assert.equal((await f.open().read()).source,'live-200');assert.ok(fs.existsSync(af));
 const marker=path.join(path.dirname(af),profileHash(a)+'.purge');fs.writeFileSync(marker,'PTP-PURGE-1',{flag:'wx'});
 assert.equal((await f.open().read()).source,'live-200');assert.equal(fs.existsSync(marker),false);assert.ok(fs.existsSync(af));assert.deepEqual(fs.readFileSync(bf),unrelated);
 // Unknown targeted artifacts are never removed; interrupted purge stays
 // marked and cannot release an older cached body. Other profile bytes stay.
 const odd=path.join(path.dirname(af),profileHash(a)+'.unknown');fs.writeFileSync(odd,'fixture',{flag:'wx'});
 assert.throws(()=>purgeTaskPageProfile(f.root,a),/cache-dir/);assert.ok(fs.existsSync(marker));assert.ok(fs.existsSync(odd));
 assert.equal((await f.open().read()).source,'live-200');assert.deepEqual(fs.readFileSync(bf),unrelated);
 fs.unlinkSync(odd);assert.equal((await f.open().read()).source,'live-200');assert.equal(fs.existsSync(marker),false);
});
test('explicit host cancellation refuses late task result even when exact same binding returned',async t=>{
 const f=fixture(t),a=f.open();assert.equal((await a.read()).source,'live-200');
 const file=f.files()[0],before=fs.readFileSync(file);
 let release,entered;const start=new Promise(r=>entered=r);
 f.hook(()=>{entered();return new Promise(r=>release=r);});f.value(page('Synthetic changed after cancellation'));
 const pending=a.read();await start;a.cancel();release();assert.equal(await pending,undefined);
 assert.deepEqual(fs.readFileSync(file),before);
 f.hook(undefined);assert.equal((await f.open().read()).source,'live-200');
});
test('actual session 401 invokes only host-scoped purge before cached body release',async t=>{
 const f=fixture(t);assert.equal((await f.open().read()).source,'live-200');let denied=0;
 f.mode('auth-deny');const broker=f.open(()=>{denied++;purgeTaskPageProfile(f.root,{origin,profileId:PROFILE});});
 assert.equal(await broker.read(),undefined);assert.equal(denied,1);assert.equal(f.files().length,0);
 f.mode('normal');assert.equal((await f.open().read()).source,'live-200');
});
test('real completed empty 304 stream reuses disk; a nonempty stream never authorizes reuse',async t=>{
 const f=fixture(t);assert.equal((await f.open().read()).source,'live-200');
 f.mode('empty304');assert.equal((await f.open().read()).source,'live-304');assert.equal(f.calls.at(-2).tag,etag(page()));
 f.mode('body304');assert.equal((await f.open().read()).source,'live-200');assert.equal(f.calls.at(-2).opt,undefined);assert.equal(f.files().length,0);
});
test('persistent cache keeps recently authorized pages bounded, evicts oldest, and recovers strict orphan staging',async t=>{
 const f=fixture(t),bind=n=>f.bind({spaceId:n,frameURL:origin+'/?space='+n});const pages=new Map();
 for(let n=1;n<=8;n++){bind(n);const before=new Set(f.files());assert.equal((await f.open().read()).source,'live-200');const file=f.files().find(x=>!before.has(x));assert.ok(file);pages.set(n,file);const time=new Date(100000+n*1000);fs.utimesSync(file,time,time);}
 assert.equal(f.files().length,8);bind(1);assert.equal((await f.open().read()).source,'live-304');assert.ok(fs.statSync(pages.get(1)).mtimeMs>100000+8000);
 // A recognized temporary record from an interrupted write in another scope
 // must not disable reads of all other records forever.
 const sample=pages.get(8),orphan=path.join(path.dirname(sample),'.'+path.basename(sample,'.pcc')+'.'+'a'.repeat(32)+'.tmp');fs.writeFileSync(orphan,Buffer.from('fixture stage'));
 bind(9);assert.equal((await f.open().read()).source,'live-200');assert.equal(f.files().length,8);assert.equal(fs.existsSync(orphan),false);assert.equal(fs.existsSync(pages.get(2)),false);assert.equal(fs.existsSync(pages.get(1)),true);
 bind(2);assert.equal((await f.open().read()).source,'live-200');assert.equal(f.files().length,8);bind(1);assert.equal((await f.open().read()).source,'live-304');
});