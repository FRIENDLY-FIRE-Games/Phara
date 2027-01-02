"use strict";
const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto');
const {getSessionCookie}=require('./update-source.cjs');
const {profileHash}=require('./task-page-cache-broker.cjs');
const BASE='/api/messenger/v1',MAX=2*1024*1024,MAXFILE=MAX+8192,MAXFILES=16;
const UUID=/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/;
const uuid=v=>typeof v==='string'&&UUID.test(v)&&v!=='00000000-0000-0000-0000-000000000000';
const seq=(v,min=0)=>Number.isSafeInteger(v)&&v>=min;
const obj=v=>v!==null&&typeof v==='object'&&!Array.isArray(v)&&Object.getPrototypeOf(v)===Object.prototype;
const shape=(v,req,opt=[])=>obj(v)&&req.every(k=>Object.hasOwn(v,k))&&Object.keys(v).every(k=>req.includes(k)||opt.includes(k));
const hash=v=>crypto.createHash('sha256').update(v).digest('hex');
const nameOK=/^[a-f0-9]{64}\.[a-f0-9]{64}(?:\.[a-f0-9]{64})?\.mhc$/,tempOK=/^\.[a-f0-9]{64}\.[a-f0-9]{64}(?:\.[a-f0-9]{64})?\.[a-f0-9]{32}\.tmp$/,historyTag=/^"phara-history-(?:body-)?v1-[a-f0-9]{64}"$/,bodyTag=/^"phara-history-body-v1-[a-f0-9]{64}"$/;
const markerOK=/^[a-f0-9]{64}\.purge$/;
const MAGIC=Buffer.from('PMH1'),PURGE=Buffer.from('PMH-PURGE-1');
function need(v){if(!v)throw Error('history-cache');}
function boundedTree(v,depth=0,counter={n:0}){
 if(depth>12||++counter.n>512||!shape(v,['type'],['content','text','attrs','marks'])||typeof v.type!=='string')return false;
 if(!['doc','paragraph','text','hardBreak','codeBlock','blockquote','bulletList','orderedList','listItem','userMention','channelMention'].includes(v.type))return false;
 if(v.text!==undefined&&(typeof v.text!=='string'||v.text.length>16000))return false;
 if(v.content!==undefined&&(!Array.isArray(v.content)||!v.content.every(x=>boundedTree(x,depth+1,counter))))return false;
 if(v.attrs!==undefined&&(!obj(v.attrs)||Object.keys(v.attrs).some(k=>!['start','type','language','accountId','handleSnapshot','serverScope','kind'].includes(k))||Object.values(v.attrs).some(x=>x!==null&&!['string','number'].includes(typeof x))))return false;
 return v.marks===undefined||Array.isArray(v.marks)&&v.marks.length<=6&&v.marks.every(mark=>shape(mark,['type'],['attrs'])&&['bold','italic','strike','underline','code','link'].includes(mark.type)&&(mark.attrs===undefined||mark.type==='link'&&shape(mark.attrs,['href'])&&typeof mark.attrs.href==='string'&&/^https?:\/\//i.test(mark.attrs.href)));
}
function summary(s){if(!shape(s,['expectedRecipientCount','deliveredCount','readCount','reactions'])||!seq(s.expectedRecipientCount)||!seq(s.deliveredCount)||!seq(s.readCount)||s.readCount>s.deliveredCount||s.deliveredCount>s.expectedRecipientCount||!Array.isArray(s.reactions)||s.reactions.length>50)return false;const seen=new Set();return s.reactions.every(r=>shape(r,['emoji','count','reacted'])&&typeof r.emoji==='string'&&r.emoji.length>0&&r.emoji.length<=80&&seq(r.count,1)&&typeof r.reacted==='boolean'&&!seen.has(r.emoji)&&Boolean(seen.add(r.emoji)));}
function project(m,channel){
 need(obj(m)&&uuid(m.id)&&m.channelId===channel&&seq(m.messageSeq,1)&&seq(m.authorId,1)&&seq(m.version,1)&&m.schemaVersion===1&&typeof m.createdAt==='string'&&Number.isFinite(Date.parse(m.createdAt))&&typeof m.plainText==='string'&&m.plainText.length<=16000&&m.body?.type==='doc'&&boundedTree(m.body)&&Buffer.byteLength(JSON.stringify(m.body))<=32768);
 need(m.clientMessageId===undefined||uuid(m.clientMessageId));
 need(m.threadRootId===undefined||uuid(m.threadRootId));
 const {id,channelId,messageSeq,authorId,clientMessageId,createdAt,version,schemaVersion,body,plainText}=m;
 const row={id,channelId,messageSeq,authorId,createdAt,version,schemaVersion,body,plainText};
 if(clientMessageId!==undefined)row.clientMessageId=clientMessageId;
 if(m.attachments!==undefined){need(Array.isArray(m.attachments)&&m.attachments.length<=4);row.attachments=m.attachments.map(a=>{need(obj(a)&&uuid(a.id)&&typeof a.filename==='string'&&seq(a.size,1)&&a.size<=5*1024*1024&&typeof a.contentType==='string'&&(a.presentation===undefined||a.presentation==='image'));const {id,filename,size,contentType,presentation}=a;return {id,filename,size,contentType,...(presentation===undefined?{}:{presentation})};});}
 return row;
}
function record(v,channel){
 need(shape(v,['schema','cursor','more','messages'])&&v.schema===1&&seq(v.cursor)&&typeof v.more==='boolean'&&Array.isArray(v.messages)&&v.messages.length<=50&&(!v.more||v.messages.length));
 let prev=0;const ids=new Set();
 const messages=v.messages.map(m=>{need(shape(m,['id','channelId','messageSeq','authorId','createdAt','version','schemaVersion','body','plainText'],['attachments','clientMessageId'])&&m.messageSeq>prev&&!ids.has(m.id));prev=m.messageSeq;ids.add(m.id);return project(m,channel);});
 const r={schema:1,cursor:v.cursor,more:v.more,messages};need(Buffer.byteLength(JSON.stringify(r))<=MAX);return r;
}
function snapshot(v,ch){
 need(obj(v)&&Array.isArray(v.messages)&&v.messages.length<=50&&v.messages.every(m=>!m.threadRootId));
 return record({schema:1,cursor:v.serverCursor,more:v.more,messages:v.messages.map(m=>project(m,ch))},ch);
}
function replay(initial,pages,ch){
 let cursor=initial.cursor,more=initial.more;const rows=new Map(initial.messages.map(m=>[m.id,m])),removed=new Set;
 need(pages.length>0&&pages.length<=4);
 for(const [index,p] of pages.entries()){
  need(obj(p)&&seq(p.cursor,cursor)&&Array.isArray(p.events)&&p.events.length<=100&&p.more===(index<pages.length-1)&&(!p.more||p.cursor>cursor));
  let prev=0;for(const e of p.events){need(obj(e)&&seq(e.eventSeq,1)&&e.eventSeq>prev&&e.eventSeq<=p.cursor);prev=e.eventSeq;
   if(e.type==='message.created'){const m=project(e.message,ch);if(e.eventSeq>cursor&&!e.message.threadRootId&&!removed.has(m.id)&&(!rows.has(m.id)||rows.get(m.id).version<=m.version))rows.set(m.id,m);}
   else{need(['receipt.advanced','reaction.changed','pin.changed','message.hidden','message.deleted'].includes(e.type)&&Array.isArray(e.messageIds)&&e.messageIds.length<=100&&e.messageIds.every(uuid));if(e.eventSeq>cursor&&['message.hidden','message.deleted'].includes(e.type))for(const id of e.messageIds){removed.add(id);rows.delete(id);}}
  }cursor=p.cursor;
 }
 const list=[...rows.values()].sort((a,b)=>a.messageSeq-b.messageSeq);if(list.length>50)more=true;
 return record({schema:1,cursor,more,messages:list.slice(-50)},ch);
}
function exactDir(p){const s=fs.lstatSync(p);need(s.isDirectory()&&!s.isSymbolicLink()&&fs.realpathSync.native(p)===p);}
function exactFile(p){const s=fs.lstatSync(p);need(s.isFile()&&!s.isSymbolicLink()&&s.nlink===1&&fs.realpathSync.native(p)===p&&s.size>0&&s.size<=MAXFILE);return s;}
function directory(root,create=true){exactDir(root);const d=path.join(root,'messenger-history-v1');if(create)try{fs.mkdirSync(d,{mode:0o700});}catch(e){if(e.code!=='EEXIST')throw e;}if(!fs.existsSync(d))return;exactDir(d);return d;}
function purgeHistoryProfile(root,b){
 const d=directory(root,false);if(!d)return true;const prefix=profileHash(b),marker=path.join(d,prefix+'.purge');
 if(!fs.existsSync(marker)){const fd=fs.openSync(marker,'wx',0o600);try{fs.writeFileSync(fd,PURGE);fs.fsyncSync(fd);}finally{fs.closeSync(fd);}}
 exactFile(marker);need(fs.readFileSync(marker).equals(PURGE));
 for(const n of fs.readdirSync(d).filter(n=>n.startsWith(prefix+'.')||n.startsWith('.'+prefix+'.'))){if(n===prefix+'.purge')continue;need(nameOK.test(n)||tempOK.test(n));const p=path.join(d,n);exactFile(p);fs.unlinkSync(p);}
 fs.unlinkSync(marker);return true;
}
function cacheName(b,scope,before){const tuple=[1,b.origin,scope,b.profileId,b.accountId,b.channelId],tailNS=JSON.stringify(tuple),prefix=profileHash(b),channel=hash(tailNS);
 if(before===undefined)return {ns:tailNS,prefix,id:prefix+'.'+channel,channel};
 need(seq(before,1));const ns=JSON.stringify([...tuple,'older',before,50]);return {ns,prefix,id:prefix+'.'+channel+'.'+hash(ns),channel};
}
function cursorHeader(r,etag){const raw=r.headers.get('x-phara-history-cursor');if(!bodyTag.test(etag??'')){need(raw===null);return undefined;}need(typeof raw==='string'&&/^(0|[1-9][0-9]{0,15})$/.test(raw));const n=Number(raw);need(seq(n)&&String(n)===raw);return n;}
function olderRecord(value,ch,before){need(shape(value,['etag','record'])&&typeof value.etag==='string'&&historyTag.test(value.etag));const r=record(value.record,ch);need(r.messages.every(m=>m.messageSeq<before));return {etag:value.etag,record:r};}
function purgeChannel(root,b,scope){const d=directory(root,false);if(!d)return;const {id}=cacheName(b,scope);for(const n of fs.readdirSync(d)){if(n===id+'.mhc'||n.startsWith(id+'.')||n.startsWith('.'+id+'.')){need(nameOK.test(n)||tempOK.test(n));const p=path.join(d,n);exactFile(p);fs.unlinkSync(p);}}}
function store(root,safe,b,scope,proof,before){
 need(safe?.isEncryptionAvailable?.()===true);const d=directory(root),prefix=profileHash(b);
 if(fs.existsSync(path.join(d,prefix+'.purge')))purgeHistoryProfile(root,b);
 const {ns,id}=cacheName(b,scope,before),file=path.join(d,id+'.mhc');
 const aad=Buffer.from('phara-messenger-history-v1\n'+ns+'\n'+proof);
 const remove=()=>{try{if(fs.existsSync(file)){exactFile(file);fs.unlinkSync(file);}}catch{}};
 function inventory(){exactDir(d);const out=[];for(const n of fs.readdirSync(d)){const p=path.join(d,n);if(tempOK.test(n)){exactFile(p);fs.unlinkSync(p);}else if(markerOK.test(n)){exactFile(p);need(fs.readFileSync(p).equals(PURGE));}else{need(nameOK.test(n));out.push({p,time:exactFile(p).mtimeMs});}}need(out.length<=MAXFILES);return out;}
 function read(){let key,plain;try{if(!inventory().some(x=>x.p===file))return;const bytes=fs.readFileSync(file);need(bytes.length>34&&bytes.subarray(0,4).equals(MAGIC));const len=bytes.readUInt16BE(4);need(len>0&&len<=4096&&bytes.length>34+len);const wrapped=bytes.subarray(6,6+len),text=safe.decryptString(wrapped);need(/^[A-Za-z0-9_-]{43}$/.test(text));key=Buffer.from(text,'base64url');need(key.length===32&&key.toString('base64url')===text);const dec=crypto.createDecipheriv('aes-256-gcm',key,bytes.subarray(6+len,18+len));dec.setAAD(aad);dec.setAuthTag(bytes.subarray(18+len,34+len));plain=Buffer.concat([dec.update(bytes.subarray(34+len)),dec.final()]);const value=JSON.parse(new TextDecoder('utf-8',{fatal:true}).decode(plain));return before===undefined?record(value,b.channelId):olderRecord(value,b.channelId,before);}catch{remove();}finally{key?.fill(0);plain?.fill(0);}}
 function write(r,current){let key,plain,fd,tmp;try{r=before===undefined?record(r,b.channelId):olderRecord(r,b.channelId,before);const files=inventory();key=crypto.randomBytes(32);const wrapped=safe.encryptString(key.toString('base64url'));need(Buffer.isBuffer(wrapped)&&wrapped.length>0&&wrapped.length<=4096);const head=Buffer.alloc(6);MAGIC.copy(head);head.writeUInt16BE(wrapped.length,4);const nonce=crypto.randomBytes(12);plain=Buffer.from(JSON.stringify(r));const enc=crypto.createCipheriv('aes-256-gcm',key,nonce);enc.setAAD(aad);const encrypted=Buffer.concat([enc.update(plain),enc.final()]),bytes=Buffer.concat([head,wrapped,nonce,enc.getAuthTag(),encrypted]);need(bytes.length<=MAXFILE);current();tmp=path.join(d,'.'+id+'.'+crypto.randomBytes(16).toString('hex')+'.tmp');fd=fs.openSync(tmp,'wx',0o600);fs.writeFileSync(fd,bytes);fs.fsyncSync(fd);fs.closeSync(fd);fd=undefined;current();if(files.length>=MAXFILES&&!files.some(x=>x.p===file)){const victim=files.sort((a,b)=>a.time-b.time||a.p.localeCompare(b.p))[0].p;exactFile(victim);fs.unlinkSync(victim);}if(fs.existsSync(file))exactFile(file);fs.renameSync(tmp,file);tmp=undefined;try{current();}catch(e){remove();throw e;}}catch{}finally{if(fd!==undefined)fs.closeSync(fd);if(tmp&&fs.existsSync(tmp)){exactFile(tmp);fs.unlinkSync(tmp);}key?.fill(0);plain?.fill(0);}}
 function touch(current){try{current();inventory();if(fs.existsSync(file)){exactFile(file);const now=new Date();fs.utimesSync(file,now,now);}}catch{}}
 return {read,write,remove,touch};
}
async function bounded(r){need(r.body);const reader=r.body.getReader(),chunks=[];let size=0;try{for(;;){const {done,value}=await reader.read();if(done)break;size+=value.byteLength;need(size<=MAX);chunks.push(Buffer.from(value));}return JSON.parse(new TextDecoder('utf-8',{fatal:true}).decode(Buffer.concat(chunks)));}finally{await reader.cancel().catch(()=>{});reader.releaseLock();}}
function binding(b){need(b&&uuid(b.profileId)&&uuid(b.tabId)&&uuid(b.channelId)&&seq(b.accountId,1)&&seq(b.documentGeneration)&&seq(b.serverEpoch)&&b.session);const u=new URL(b.origin),f=new URL(b.frameURL);need(u.origin===b.origin&&u.protocol==='https:'&&f.origin===u.origin&&f.pathname==='/messenger/'&&f.searchParams.getAll('channel').length===1&&f.searchParams.get('channel')===b.channelId&&!f.hash);return {...b};}
function createHistoryBroker({privateRoot,safeStorage,capture,fetcher=fetch,onSessionDenied=()=>{},before}){
 need(before===undefined||seq(before,1));
 let generation=0;return Object.freeze({cancel(){generation++;},async read(){
 const g=++generation;let b,cookie,s;
 try{
  b=binding(capture());const current=()=>{const c=binding(capture());need(g===generation&&Object.keys(b).every(k=>b[k]===c[k]));};
  const check=async()=>{current();const c=await getSessionCookie(b.session,b.origin);current();need(c&&c.value===cookie?.value);};
  cookie=await getSessionCookie(b.session,b.origin);current();if(!cookie){onSessionDenied();return;}
  let identity;
  function denyChannel(){if(identity)try{purgeChannel(privateRoot,b,identity.serverScope);}catch{}}
  async function get(route,conditional){
   await check();const r=await fetcher(b.origin+BASE+route,{method:'GET',headers:{Cookie:'__Host-phara_session='+cookie.value,'X-Phara-Account':String(b.accountId),Accept:'application/json','Cache-Control':'no-store','Accept-Encoding':'identity',...(conditional?{'X-Phara-History-Body-Cache':'1'}:{}),...(conditional?.tag?{'If-None-Match':conditional.tag}:{})},credentials:'omit',redirect:'error',cache:'no-store',signal:AbortSignal.timeout(10000)});
   try{await check();
    if(r.status===304&&conditional){let empty=!r.body;if(r.body){const reader=r.body.getReader();try{const x=await reader.read();empty=x.done===true&&(x.value===undefined||x.value.byteLength===0);}finally{await reader.cancel().catch(()=>{});reader.releaseLock();}}await check();if(!conditional.tag||r.headers.get('etag')!==conditional.tag||r.headers.get('cache-control')!=='no-store'||!empty){s?.remove();throw Error('history-invalid-304');}let cursor;try{cursor=cursorHeader(r,conditional.tag);}catch(e){s?.remove();throw e;}return {unchanged:true,etag:conditional.tag,cursor};}
    if(r.status!==200){await r.body?.cancel().catch(()=>{});if(r.status===401)onSessionDenied();if([401,403,404].includes(r.status))denyChannel();throw Object.assign(Error('http'),{status:r.status});}
    need(r.headers.get('cache-control')==='no-store');const result=await bounded(r);await check();if(!conditional)return result;const etag=r.headers.get('etag');let cursor;try{cursor=cursorHeader(r,etag);}catch(e){s?.remove();throw e;}return {value:result,etag,cursor};
   }catch(e){await r.body?.cancel().catch(()=>{});throw e;}
  }
  const session=await get('/session');need(session.accountId===b.accountId&&uuid(session.serverScope)&&Array.isArray(session.capabilities));identity=session;
  const ch='/channels/'+b.channelId;
  async function access(ids){const a=await get(ch+'/cache-access'+(ids?.length?'?ids='+ids.join(','):''));need(a.accountId===b.accountId&&a.serverScope===session.serverScope&&a.channelId===b.channelId&&typeof a.membershipProof==='string'&&/^[a-zA-Z0-9_-]{43}$/.test(a.membershipProof)&&Array.isArray(a.statuses));return a;}
  let grant;try{grant=await access();}catch(e){if([401,403,404].includes(e.status))try{purgeChannel(privateRoot,b,session.serverScope);}catch{}throw e;}need(grant.statuses.length===0);
  try{s=store(privateRoot,safeStorage,b,session.serverScope,grant.membershipProof,before);}catch{return;}
  const initial=s.read();let next,source='snapshot',oldTag;
  if(before!==undefined){
   const page=await get(ch+'/messages?before='+before+'&limit=50',{tag:initial?.etag});
   if(page.unchanged){need(initial);next=initial.record;oldTag=initial.etag;source='older-304';if(page.cursor!==undefined){if(page.cursor<next.cursor){s.remove();return;}next={...next,cursor:page.cursor};}}else{next=snapshot(page.value,b.channelId);need(next.messages.every(m=>m.messageSeq<before));oldTag=page.etag;source='older-200';if(typeof oldTag!=='string'||!historyTag.test(oldTag)||page.cursor!==undefined&&page.cursor!==next.cursor){s.remove();return;}}
  }else if(initial){
   let cursor=initial.cursor,pages=[],reset=false;
   for(let i=0;i<4;i++){
    let p;try{p=await get(ch+'/events?after='+cursor+'&limit=100');}catch(e){if(e.status!==409)throw e;reset=true;break;}
    if(!obj(p)||!seq(p.cursor,cursor)||typeof p.more!=='boolean'||p.more&&p.cursor===cursor){reset=true;break;}
    pages.push(p);cursor=p.cursor;if(!p.more)break;
   }
   if(!reset)try{next=replay(initial,pages,b.channelId);source='replay';}catch{reset=true;}
   // A timeout, 5xx or stale window stops this read, preserving the encrypted
   // baseline for the next current authorized request. Only an explicit reset
   // or structurally unusable replay discards and re-fetches full history.
   if(reset){await check();s.remove();}
  }
  if(!next){next=snapshot(await get(ch+'/messages?limit=50'),b.channelId);}
  const final=await access(next.messages.map(m=>m.id));if(final.membershipProof!==grant.membershipProof){denyChannel();return;}
  const statuses=new Map();need(final.statuses.length===next.messages.length);
  for(const x of final.statuses){need(shape(x,['messageId','receiptSummary'],['receiptToken'])&&uuid(x.messageId)&&!statuses.has(x.messageId)&&summary(x.receiptSummary));if(x.receiptToken!==undefined)need(typeof x.receiptToken==='string'&&/^[A-Za-z0-9_-]{43}$/.test(x.receiptToken));statuses.set(x.messageId,x);}
  const messages=next.messages.map(m=>{const x=statuses.get(m.id);need(x&&(m.authorId===b.accountId?x.receiptToken===undefined:typeof x.receiptToken==='string'));return {...m,receiptSummary:x.receiptSummary,...(x.receiptToken===undefined?{}:{receiptToken:x.receiptToken})};});
  const finalSession=await get('/session');if(finalSession.accountId!==b.accountId||finalSession.serverScope!==session.serverScope){s.remove();return;}await check();if(before===undefined)s.write(next,current);else if(source==='older-304'&&initial?.record.cursor===next.cursor)s.touch(current);else s.write({etag:oldTag,record:next},current);await check();
  return {page:{messages,serverCursor:next.cursor,more:next.more,...(next.more?{before:messages[0]?.messageSeq}:{})},source,serverScope:session.serverScope,accountId:b.accountId,channelId:b.channelId,...(before===undefined?{}:{before})};
 }catch{return undefined;}
 }});
}
function captureHistory({event,guest,activeEntry,profile,epoch,validated,closing}){
 const assigned=guest(event),server=assigned.server,contents=assigned.view.webContents;
 return ()=>{const e=guest(event);need(e===assigned&&e.server===server&&e===activeEntry()&&!closing()&&validated(server)&&!e.error&&!contents.isDestroyed()&&e.context?.signedIn&&e.context.service==='messenger'&&seq(e.context.accountId,1));const session=profile(server);need(contents.session===session);const frameURL=contents.mainFrame.url,channelId=new URL(frameURL).searchParams.get('channel');return binding({origin:server.origin,profileId:server.profileId,tabId:e.tab.id,accountId:e.context.accountId,channelId,documentGeneration:e.documentGeneration,serverEpoch:epoch(server),frameURL,session});};
}
module.exports={createHistoryBroker,captureHistory,purgeHistoryProfile,project,record,snapshot,replay};
