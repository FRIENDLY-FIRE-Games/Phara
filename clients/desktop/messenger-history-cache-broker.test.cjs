"use strict";
const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto');
const {createHistoryBroker,captureHistory,purgeHistoryProfile}=require('./messenger-history-cache-broker.cjs');
const scope='11111111-1111-4111-8111-111111111111',profileId='22222222-2222-4222-8222-222222222222',tabId='33333333-3333-4333-8333-333333333333',channelId='44444444-4444-4444-8444-444444444444',id='55555555-5555-4555-8555-555555555555',other='66666666-6666-4666-8666-666666666666';
const origin='https://fixture.invalid',base='/api/messenger/v1',ch=base+'/channels/'+channelId;
function msg(id,n,text){return {id,channelId,messageSeq:n,authorId:8,createdAt:'2026-01-01T00:00:00Z',version:1,schemaVersion:1,body:{type:'doc',content:[{type:'paragraph',content:[{type:'text',text}]}]},plainText:text,receiptToken:'X'.repeat(43)};}
function fixture(t){
 const root=fs.mkdtempSync(path.join(__dirname,'messenger-history-fixture-'));t.after(()=>{assert.equal(path.dirname(root),__dirname);fs.rmSync(root,{recursive:true});});
 const key=crypto.randomBytes(32),safeStorage={isEncryptionAvailable:()=>true,encryptString(text){const n=crypto.randomBytes(12),c=crypto.createCipheriv('aes-256-gcm',key,n);return Buffer.concat([n,c.update(text),c.final(),c.getAuthTag()]);},decryptString(b){const d=crypto.createDecipheriv('aes-256-gcm',key,b.subarray(0,12));d.setAuthTag(b.subarray(-16));return Buffer.concat([d.update(b.subarray(12,-16)),d.final()]).toString();}};
 let proof='A'.repeat(43),mode='normal',cookie='B'.repeat(43),snapshot=[msg(id,1,'private synthetic text')],cursor=1,events=[],token='C'.repeat(43),hook;
 const list=[],session={cookies:{async get(){return [{secure:true,httpOnly:true,hostOnly:true,path:'/',value:cookie}];}}};
 let b={origin,profileId,tabId,accountId:7,channelId,documentGeneration:1,serverEpoch:1,frameURL:origin+'/messenger/?channel='+channelId,session};
 const json=x=>new Response(JSON.stringify(x),{status:200,headers:{'cache-control':'no-store'}});
 const fetcher=async(url,o)=>{const u=new URL(url);assert.equal(u.origin,origin);assert.equal(o.method,'GET');assert.equal(o.headers.Cookie,'__Host-phara_session='+cookie);list.push(u.pathname+u.search);if(hook)await hook(u);
  if(u.pathname===base+'/session')return json({accountId:7,serverScope:scope,capabilities:['receipts-v1']});
  if(u.pathname===ch+'/cache-access'){if(mode==='deny')return new Response(null,{status:403});if(mode==='old')return new Response(null,{status:404});let ids=u.searchParams.get('ids')?.split(',')??[];return json({accountId:7,serverScope:scope,channelId,membershipProof:proof,statuses:ids.map(messageId=>({messageId,receiptSummary:{expectedRecipientCount:1,deliveredCount:0,readCount:0,reactions:[]},receiptToken:token}))});}
  if(u.pathname===ch+'/messages'){const before=u.searchParams.get('before');if(before!==null){
   assert.equal(o.headers['X-Phara-History-Body-Cache'],'1');
   const value={messages:snapshot.filter(m=>m.messageSeq<Number(before)),serverCursor:cursor,more:false};
   const old=mode==='oldValidator',body={messages:value.messages.map(({receiptToken,receiptSummary,...m})=>m),more:value.more};
   const etag='"phara-history-'+(old?'':'body-')+'v1-'+crypto.createHash('sha256').update(before+JSON.stringify(old?value:body)).digest('hex')+'"';
   const headers={etag,'cache-control':'no-store',...(old||mode==='missingCursor'?{}:{'x-phara-history-cursor':mode==='wrongCursor'?'01':String(cursor)})};
   if(mode==='wrong304')return new Response(null,{status:304,headers:{...headers,etag:'"phara-history-body-v1-'+'f'.repeat(64)+'"'}});
   if(o.headers['If-None-Match']===etag)return new Response(null,{status:304,headers});
   return new Response(JSON.stringify(value),{headers});
  }return json({messages:snapshot,serverCursor:cursor,more:false});}
  if(u.pathname===ch+'/events'){if(mode==='transient')return new Response(null,{status:503});if(mode==='reset')return new Response(null,{status:409});return json({events,cursor,more:false});}
  throw Error('unexpected route');
 };
 return {root,list,open:(before)=>createHistoryBroker({privateRoot:root,safeStorage,capture:()=>b,fetcher,before}),proof:v=>proof=v,mode:v=>mode=v,cookie:v=>cookie=v,token:v=>token=v,update:(s,c,e)=>{snapshot=s;cursor=c;events=e;},bind:v=>b={...b,...v},hook:v=>hook=v,files(){const d=path.join(root,'messenger-history-v1');return fs.existsSync(d)?fs.readdirSync(d).map(n=>path.join(d,n)):[];}};
}
test('snapshot persists encrypted, restart delta-only with fresh receipt tokens and status',async t=>{
 const f=fixture(t),a=await f.open().read();assert.equal(a.source,'snapshot');assert.equal(a.page.messages[0].receiptToken,'C'.repeat(43));assert.equal(f.files().length,1);const disk=fs.readFileSync(f.files()[0]);for(const x of ['private synthetic text','X'.repeat(43),'C'.repeat(43),'A'.repeat(43),scope,origin])assert.equal(disk.includes(Buffer.from(x)),false);
 f.token('D'.repeat(43));f.update([msg(id,1,'private synthetic text'),msg(other,2,'new message')],2,[{eventSeq:2,type:'message.created',message:msg(other,2,'new message')}]);
 const start=f.list.length,b=await f.open().read();assert.equal(b.source,'replay');assert.equal(b.page.messages.length,2);assert.equal(b.page.messages[0].receiptToken,'D'.repeat(43));assert.ok(f.list.slice(start).includes(ch+'/events?after=1&limit=100'));assert.ok(!f.list.slice(start).includes(ch+'/messages?limit=50'));
});
test('revoked membership and unsupported endpoint release nothing, rejoin cannot resurrect cached rows',async t=>{
 const f=fixture(t);assert.equal((await f.open().read()).source,'snapshot');f.mode('deny');assert.equal(await f.open().read(),undefined);assert.equal(f.files().length,0);
 f.mode('normal');f.proof('Z'.repeat(43));f.update([msg(other,3,'new membership')],3,[]);const a=await f.open().read();assert.equal(a.source,'snapshot');assert.deepEqual(a.page.messages.map(m=>m.id),[other]);
 f.mode('old');assert.equal(await f.open().read(),undefined);assert.equal(f.files().length,0);
});
test('same profile changed membership proof forces snapshot; stale route and cookie denied',async t=>{
 const f=fixture(t);await f.open().read();f.proof('Z'.repeat(43));f.update([msg(other,3,'new membership')],3,[]);const a=await f.open().read();assert.equal(a.source,'snapshot');assert.deepEqual(a.page.messages.map(m=>m.id),[other]);
 f.hook(u=>{if(u.pathname===ch+'/events')f.bind({documentGeneration:2});});assert.equal(await f.open().read(),undefined);
 f.hook(undefined);f.bind({frameURL:origin+'/messenger/?channel='+other});assert.equal(await f.open().read(),undefined);
});
test('guest capture uses actual main frame and current active profile only',()=>{
 const session={},otherSession={},server={origin,profileId},tab={id:tabId},contents={mainFrame:{url:origin+'/messenger/?channel='+channelId},session,isDestroyed:()=>false};const e={server,tab,view:{webContents:contents},context:{signedIn:true,accountId:7,service:'messenger'},documentGeneration:1};let active=e;
 const capture=captureHistory({event:{},guest:()=>e,activeEntry:()=>active,profile:()=>session,epoch:()=>0,validated:()=>true,closing:()=>false});assert.equal(capture().channelId,channelId);contents.session=otherSession;assert.throws(capture);contents.session=session;active=undefined;assert.throws(capture);
});

test('transient replay preserves encrypted baseline and explicit reset fetches snapshot',async t=>{
 const f=fixture(t);assert.equal((await f.open().read()).source,'snapshot');const file=f.files()[0],before=fs.readFileSync(file);
 f.mode('transient');const start=f.list.length;assert.equal(await f.open().read(),undefined);assert.deepEqual(fs.readFileSync(file),before);assert.ok(!f.list.slice(start).includes(ch+'/messages?limit=50'));
 f.mode('normal');assert.equal((await f.open().read()).source,'replay');
 f.mode('reset');assert.equal((await f.open().read()).source,'snapshot');
});
test('older page has isolated bounded durable ETag, fresh tokens, and current membership purge',async t=>{
 const f=fixture(t);assert.equal((await f.open().read()).source,'snapshot');
 let a=await f.open(3).read();assert.equal(a.source,'older-200');assert.equal(a.before,3);assert.equal(a.page.messages[0].receiptToken,'C'.repeat(43));assert.equal(f.files().length,2);
 f.token('D'.repeat(43));a=await f.open(3).read();assert.equal(a.source,'older-304');assert.equal(a.page.messages[0].receiptToken,'D'.repeat(43));assert.equal(f.files().length,2);
 const empty=await f.open(1).read();assert.equal(empty.source,'older-200');assert.equal(empty.page.messages.length,0);assert.equal(f.files().length,3);
 assert.throws(()=>f.open(0));assert.throws(()=>f.open('3'));assert.throws(()=>f.open(Number.MAX_SAFE_INTEGER+1));
 f.mode('deny');assert.equal(await f.open(3).read(),undefined);assert.equal(f.files().length,0);
});
test('older page conditional requires exact live 304; change in representation refetches only that page',async t=>{
 const f=fixture(t);await f.open(4).read();f.mode('wrong304');assert.equal(await f.open(4).read(),undefined);assert.equal(f.files().length,0);
 f.mode('normal');assert.equal((await f.open(4).read()).source,'older-200');f.update([msg(other,2,'changed old message')],2,[]);const a=await f.open(4).read();assert.equal(a.source,'older-200');assert.deepEqual(a.page.messages.map(m=>m.id),[other]);
 for(let before=5;before<24;before++)assert.equal((await f.open(before).read()).source,'older-200');assert.ok(f.files().length<=16);
});

test('older IPC admits one positive numeric before only, never URL, payload or arbitrary args',async()=>{
 const {registerHistoryRead}=require('./messenger-history-cache-native.cjs'),handlers=new Map();let calls=0;
 registerHistoryRead({enabled:true,ipcMain:{handle:(k,v)=>handlers.set(k,v)},guest:()=>{calls++;throw Error('fixture guest denied');}});
 const older=handlers.get('phara:messenger-history-older-read'),recent=handlers.get('phara:messenger-history-read');
 for(const args of [[],[0],[-1],[1.5],['123'],[Number.NaN],[Number.MAX_SAFE_INTEGER+1],[5,'/api/foreign'],[{before:5}]])assert.equal(await older({},...args),undefined);
 assert.equal(await recent({},5),undefined);assert.equal(calls,0);assert.equal(await older({},5),undefined);assert.equal(calls,1);
});

test('unchanged older bodies after new traffic reuse exact 304 with current cursor and receipt refresh',async t=>{
 const f=fixture(t);const first=await f.open(2).read();assert.equal(first.source,'older-200');assert.equal(first.page.serverCursor,1);
 f.token('E'.repeat(43));f.update([msg(id,1,'private synthetic text'),msg(other,2,'newer than old page')],2,[]);
 const second=await f.open(2).read();assert.equal(second.source,'older-304');assert.equal(second.page.serverCursor,2);assert.equal(second.page.messages[0].receiptToken,'E'.repeat(43));
 const again=await f.open(2).read();assert.equal(again.source,'older-304');assert.equal(again.page.serverCursor,2);
 f.mode('missingCursor');assert.equal(await f.open(2).read(),undefined);assert.equal(f.files().length,0);
 f.mode('oldValidator');assert.equal((await f.open(2).read()).source,'older-200');assert.equal((await f.open(2).read()).source,'older-304');
 f.mode('wrongCursor');assert.equal(await f.open(2).read(),undefined);assert.equal(f.files().length,0);
});
