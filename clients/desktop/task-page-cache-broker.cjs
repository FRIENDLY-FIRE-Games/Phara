"use strict";
// Main-process review only: no IPC or renderer import. Live conditional reads
// are not offline grants; the current server's full ACL+representation 304 is
// the ONLY authority to release a cached body. No renderer-provided body/URL.
const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto');
const {getSessionCookie}=require('./update-source.cjs');
const TaskDelta=require('./task-page-delta.cjs');
const MAX_BODY=1024*1024,MAX_FILE=MAX_BODY*2,MAX_FILES=8,MAX_MARKERS=16,MAGIC=Buffer.from('PTP1'),QUERY='board=1',PURGE=Buffer.from('PTP-PURGE-1');
const UUID=/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/;
const uuid=v=>typeof v==='string'&&UUID.test(v)&&v!=='00000000-0000-0000-0000-000000000000';
const RECORD=/^[a-f0-9]{64}\.[a-f0-9]{64}\.pcc$/,TEMP=/^\.[a-f0-9]{64}\.[a-f0-9]{64}\.[a-f0-9]{32}\.tmp$/,MARKER=/^[a-f0-9]{64}\.purge$/;
function profileHash({origin,profileId}){
 if(!uuid(profileId)||typeof origin!=='string')throw Error('cache-profile');const url=new URL(origin);
 if(url.origin!==origin||url.protocol!=='https:'||url.port==='0'||url.hostname.endsWith('.'))throw Error('cache-profile');
 return crypto.createHash('sha256').update(JSON.stringify([1,origin,profileId])).digest('hex');
}
const pos=v=>Number.isSafeInteger(v)&&v>0, nonneg=v=>Number.isSafeInteger(v)&&v>=0, bool=v=>typeof v==='boolean', str=v=>typeof v==='string',nullable=(v,f)=>v===null||f(v);
const obj=v=>v&&typeof v==='object'&&!Array.isArray(v)&&Object.getPrototypeOf(v)===Object.prototype;
const shape=(v,req,opt=[])=>obj(v)&&req.every(k=>Object.hasOwn(v,k))&&Object.keys(v).every(k=>req.includes(k)||opt.includes(k));
const array=(v,f,max=512)=>Array.isArray(v)&&v.length<=max&&v.every(f);
function person(v){return v===null||shape(v,['id','handle','displayName','avatarRevision'],['avatarUrl'])&&pos(v.id)&&str(v.handle)&&str(v.displayName)&&nonneg(v.avatarRevision)&&(!Object.hasOwn(v,'avatarUrl')||str(v.avatarUrl));}
function choice(v){return shape(v,['id','name'],['excluded','person'])&&pos(v.id)&&str(v.name)&&(!Object.hasOwn(v,'excluded')||bool(v.excluded))&&(!Object.hasOwn(v,'person')||person(v.person));}
function card(v){const text=['number','title','status','kind'],ints=['id','statusId','version'],flags=['completed','archived','assignedToMe','createdByMe','watching','watchingManually','overdue'];return shape(v,[...text,...ints,...flags,'assigneeId','assigneeEmail','parentId','dueDate','assigneePerson'])&&text.every(k=>str(v[k]))&&ints.every(k=>pos(v[k]))&&flags.every(k=>bool(v[k]))&&['task','epic','subtask'].includes(v.kind)&&nullable(v.assigneeId,pos)&&nullable(v.parentId,pos)&&nullable(v.assigneeEmail,str)&&nullable(v.dueDate,str)&&person(v.assigneePerson);}
function field(v){const flags=['required','hidden','archived','deadline','multiple','watch'];return shape(v,['type','id','kind','name','position','version',...flags],['options'])&&['date','text','number','checkbox','list','employee'].includes(v.type)&&pos(v.id)&&str(v.kind)&&str(v.name)&&nonneg(v.position)&&nonneg(v.version)&&flags.every(k=>bool(v[k]))&&(!Object.hasOwn(v,'options')||array(v.options,choice));}
function workflow(v){return v===null||shape(v,['version','restricted','statuses','transitions'])&&nonneg(v.version)&&bool(v.restricted)&&array(v.statuses,s=>shape(s,['id','name','start','completed'])&&pos(s.id)&&str(s.name)&&bool(s.start)&&bool(s.completed),16)&&array(v.transitions,t=>shape(t,['from','to'])&&pos(t.from)&&pos(t.to),256);}
function fieldValue(v){return shape(v,['id','name','required','position','value'])&&pos(v.id)&&str(v.name)&&bool(v.required)&&nonneg(v.position)&&nullable(v.value,str);}
function choiceValue(v){return shape(v,['id','name','required','position','multiple','options','value'])&&pos(v.id)&&str(v.name)&&bool(v.required)&&nonneg(v.position)&&bool(v.multiple)&&array(v.options,choice)&&array(v.value,pos);}
function related(v){return v===null||shape(v,['id','number','title','status','completed','archived'])&&pos(v.id)&&['number','title','status'].every(k=>str(v[k]))&&bool(v.completed)&&bool(v.archived);}
function boardCard(v){const ints=['id','version','children','documents','dependencies','attachments','comments'],texts=['description','author'];const values=['dateValues','textValues','numberValues','checkboxValues'],choices=['listValues','employeeValues'];return shape(v,[...ints,...texts,...values,...choices,'timelineStart','parent','authorPerson','createdAt','updatedAt','notificationsMuted'])&&pos(v.id)&&pos(v.version)&&ints.slice(2).every(k=>nonneg(v[k]))&&texts.every(k=>str(v[k]))&&values.every(k=>array(v[k],fieldValue))&&choices.every(k=>array(v[k],choiceValue))&&nullable(v.timelineStart,str)&&related(v.parent)&&person(v.authorPerson)&&nullable(v.createdAt,str)&&nullable(v.updatedAt,str)&&bool(v.notificationsMuted);}
function board(v){return shape(v,['fields','version','assignees','cards'])&&array(v.fields,str)&&nonneg(v.version)&&array(v.assignees,a=>shape(a,['id','email','person'])&&pos(a.id)&&str(a.email)&&person(a.person))&&array(v.cards,boardCard,50);}
// Deliberate first supported subset: ordinary scalar board descriptions, no
// rich body/mention DTOs or filter problems. Unsupported page falls back to
// the existing ordinary API; no unknown structure is persisted or released.
function page(v){const fields=['dateFields','textFields','numberFields','checkboxFields','listFields','employeeFields'];return shape(v,['code','locked','canManage','role','tasks','next','workflow',...fields,'employeeOptions'],['board'])&&str(v.code)&&bool(v.locked)&&bool(v.canManage)&&['reader','editor'].includes(v.role)&&array(v.tasks,card,50)&&nullable(v.next,pos)&&workflow(v.workflow)&&fields.every(k=>array(v[k],field))&&array(v.employeeOptions,choice)&&(!Object.hasOwn(v,'board')||board(v.board));}
// Task details share the same bounded disk inventory and profile purge as the
// board page, but use a distinct typed key and exact server validator. The
// first eligible detail cohort includes scalar descriptions/history and known
// attachment metadata, never rich documents, arbitrary history shapes or bytes.
const cardKeys=['id','number','title','statusId','status','completed','version','assigneeId','assigneeEmail','archived','kind','parentId','assignedToMe','createdByMe','watching','watchingManually','dueDate','overdue','assigneePerson'];
const taskRef=v=>shape(v,['id','number','title'])&&pos(v.id)&&str(v.number)&&str(v.title);
const docRef=v=>shape(v,['documentId','title'])&&pos(v.documentId)&&str(v.title);
const attachment=v=>shape(v,['id','name','size','preview'])&&pos(v.id)&&str(v.name)&&pos(v.size)&&bool(v.preview);
const scalarChange=v=>shape(v,['id','name','from','to'],['reason'])&&pos(v.id)&&str(v.name)&&nullable(v.from,str)&&nullable(v.to,str)&&(!Object.hasOwn(v,'reason')||str(v.reason));
function detailHistory(v){
 const scalar=['dateChanges','textChanges','numberChanges','checkboxChanges','listChanges','employeeChanges'];
 if(!shape(v,['version','title','statusId','status','author','authorPerson','createdAt','assigneeEmail'],['agent','documentChange','archiveChange','parentChange','dependencyChange','attachmentChange','descriptionChange',...scalar])||!pos(v.version)||!pos(v.statusId)||!['title','status','author','createdAt'].every(k=>str(v[k]))||!person(v.authorPerson)||!nullable(v.assigneeEmail,str))return false;
 const optional=(k,f)=>!Object.hasOwn(v,k)||f(v[k]);
 return optional('agent',bool)&&optional('archiveChange',bool)&&optional('documentChange',x=>shape(x,['documentId','title','linked'])&&docRef({documentId:x.documentId,title:x.title})&&bool(x.linked))&&optional('parentChange',x=>shape(x,['from','to'])&&nullable(x.from,taskRef)&&nullable(x.to,taskRef))&&optional('dependencyChange',x=>shape(x,['id','number','title','direction','linked'])&&taskRef({id:x.id,number:x.number,title:x.title})&&['blocks','blockedBy'].includes(x.direction)&&bool(x.linked))&&optional('attachmentChange',x=>shape(x,['name','removed'])&&str(x.name)&&bool(x.removed))&&optional('descriptionChange',x=>shape(x,['from','to'])&&str(x.from)&&str(x.to))&&scalar.every(k=>optional(k,x=>array(x,scalarChange)));
}
function detail(v,id){
 const values=['dateValues','textValues','numberValues','checkboxValues'],choices=['listValues','employeeValues'],relatedRows=['children','blockers','dependents'];
 return shape(v,[...cardKeys,'description','documents','parent',...relatedRows,'notificationsMuted',...values,...choices,'descriptionMentions','statuses','history','assignees','attachments'],['attachmentMaxBytes'])&&v.id===id&&card(Object.fromEntries(cardKeys.map(k=>[k,v[k]])))&&str(v.description)&&array(v.documents,docRef)&&related(v.parent)&&relatedRows.every(k=>array(v[k],x=>x!==null&&related(x)))&&bool(v.notificationsMuted)&&values.every(k=>array(v[k],fieldValue))&&choices.every(k=>array(v[k],choiceValue))&&(v.descriptionMentions===null||Array.isArray(v.descriptionMentions)&&v.descriptionMentions.length===0)&&array(v.statuses,s=>shape(s,['id','name','start','completed'])&&pos(s.id)&&str(s.name)&&bool(s.start)&&bool(s.completed),16)&&array(v.history,detailHistory)&&array(v.assignees,a=>shape(a,['id','email','person'])&&pos(a.id)&&str(a.email)&&person(a.person))&&array(v.attachments,attachment)&&(!Object.hasOwn(v,'attachmentMaxBytes')||pos(v.attachmentMaxBytes));
}
function cohort(b){return b.taskId===undefined?{namespace:'phara-task-page-v1',route:`/api/spaces/${b.spaceId}/tasks`,query:QUERY,header:'X-Phara-Task-Page-Cache',valid:page}:{namespace:'phara-task-detail-v1',route:`/api/spaces/${b.spaceId}/tasks/${b.taskId}`,query:'',header:'X-Phara-Task-Detail-Cache',valid:v=>detail(v,b.taskId)};}
function scopedTag(b,role,raw){const c=cohort(b),prefix=`${c.namespace}\0${b.accountId}\0${b.spaceId}\0${role}\0${c.route}\0${c.query}\0`;return `"${c.namespace}-${crypto.createHash('sha256').update(prefix).update(raw).digest('hex')}"`;}
function admittedDetailRole(raw,etag,b){return ['reader','editor'].find(role=>scopedTag(b,role,raw)===etag);}
function exactPage(raw,etag,binding){try{if(!Buffer.isBuffer(raw)||raw.length>MAX_BODY||typeof etag!=='string')return;const c=cohort(binding),value=JSON.parse(new TextDecoder('utf-8',{fatal:true}).decode(raw));if(!c.valid(value))return;const role=binding.taskId===undefined?value.role:admittedDetailRole(raw,etag,binding);if(!role||scopedTag(binding,role,raw)!==etag)return;return value;}catch{}}
function exactDir(dir){const s=fs.lstatSync(dir);if(!s.isDirectory()||s.isSymbolicLink()||fs.realpathSync.native(dir)!==dir)throw Error('cache-dir');}
function exactFile(p){const s=fs.lstatSync(p);if(!s.isFile()||s.isSymbolicLink()||s.nlink!==1||fs.realpathSync.native(p)!==p||s.size<1||s.size>MAX_FILE)throw Error('cache-file');return s;}
function exactMarker(file){if(exactFile(file).size!==PURGE.length||!fs.readFileSync(file).equals(PURGE))throw Error('cache-marker');}
function recordDirectory(root){exactDir(root);return path.join(root,'task-page-representation-v1');}
// Explicit logout/retirement deletes only this exact opaque origin/profile
// family. A durable fixed marker makes an interrupted purge resume before read.
function purgeTaskPageProfile(root,scope){
 const prefix=profileHash(scope),dir=recordDirectory(root);
 if(!fs.existsSync(dir))return true;exactDir(dir);
 const marker=path.join(dir,prefix+'.purge');
 const selected=()=>fs.readdirSync(dir).filter(name=>name.startsWith(prefix+'.')||name.startsWith('.'+prefix+'.')).filter(name=>name!==prefix+'.purge');
 const names=selected();
 if(!names.length&&!fs.existsSync(marker))return true;
 if(!fs.existsSync(marker)){const fd=fs.openSync(marker,'wx',0o600);try{fs.writeFileSync(fd,PURGE);fs.fsyncSync(fd);}finally{fs.closeSync(fd);}}
 exactMarker(marker);
 for(const n of names)if(!RECORD.test(n)&&!TEMP.test(n))throw Error('cache-dir');
 for(const n of names){const target=path.join(dir,n);exactFile(target);fs.unlinkSync(target);}
 if(selected().length)throw Error('cache-purge');exactMarker(marker);fs.unlinkSync(marker);return true;
}
// Stable representation namespace is intentionally distinct from the pending
// grant/authGeneration model. It has NO local read authority across sessions.
function representationStore(privateRoot,safeStorage,binding,serverScope){
 if(!safeStorage?.isEncryptionAvailable?.()||typeof safeStorage.encryptString!=='function'||typeof safeStorage.decryptString!=='function'||typeof privateRoot!=='string'||path.resolve(privateRoot)!==privateRoot)throw Error('cache-unavailable');exactDir(privateRoot);
 const dir=recordDirectory(privateRoot);try{fs.mkdirSync(dir,{mode:0o700});}catch(e){if(e.code!=='EEXIST')throw e;}exactDir(dir);const prefix=profileHash(binding);if(fs.existsSync(path.join(dir,prefix+'.purge')))purgeTaskPageProfile(privateRoot,binding);
 const namespace=JSON.stringify(binding.taskId===undefined?[1,binding.origin,serverScope,binding.profileId,binding.accountId,binding.spaceId,QUERY]:[2,binding.origin,serverScope,binding.profileId,binding.accountId,binding.spaceId,"task-detail-v1",binding.taskId]),id=prefix+'.'+crypto.createHash('sha256').update(namespace).digest('hex'),file=path.join(dir,id+'.pcc');
 const aad=(prefix,wrapped)=>Buffer.concat([Buffer.from('phara-task-page-representation-v1\n'+namespace+'\n'),prefix,wrapped]);
 function inventory(){exactDir(dir);if(fs.existsSync(path.join(dir,prefix+'.purge')))throw Error('cache-purge');for(const n of fs.readdirSync(dir))if(TEMP.test(n)){const p=path.join(dir,n);exactFile(p);fs.unlinkSync(p);}const names=fs.readdirSync(dir),records=[];let markers=0;for(const n of names){if(MARKER.test(n)){if(++markers>MAX_MARKERS)throw Error('cache-quota');exactMarker(path.join(dir,n));continue;}if(!RECORD.test(n))throw Error('cache-dir');exactFile(path.join(dir,n));records.push(n);}if(records.length>MAX_FILES)throw Error('cache-quota');return records;}
  function remove(){try{inventory();if(fs.existsSync(file)){exactFile(file);fs.unlinkSync(file);}}catch{}}
 // mtime is an opaque LRU hint only; never authorization. Update it only
 // after the exact current session, representation and binding recheck.
 function touch(current){try{current();inventory();if(fs.existsSync(file)){exactFile(file);const now=new Date();fs.utimesSync(file,now,now);}}catch{}}
 function reserve(files,current){
  if(files.includes(path.basename(file))||files.length<MAX_FILES)return;
  const oldest=files.map(name=>({name,mtime:exactFile(path.join(dir,name)).mtimeMs})).sort((a,b)=>a.mtime-b.mtime||a.name.localeCompare(b.name));
  // Evict only recognized opaque cache records under this exact private root.
  // A durable interrupted-purge marker is never a candidate.
  const victim=path.join(dir,oldest[0].name);current();exactFile(victim);fs.unlinkSync(victim);
 }
 function read(){let key,plain;try{if(!safeStorage.isEncryptionAvailable()||!inventory().includes(path.basename(file)))return;const raw=fs.readFileSync(file);if(raw.length>MAX_FILE||raw.length<35||!raw.subarray(0,4).equals(MAGIC))return;const len=raw.readUInt16BE(4);if(len<1||len>4096||raw.length<=34+len)return;const prefix=raw.subarray(0,6),wrapped=raw.subarray(6,6+len),nonce=raw.subarray(6+len,18+len);const text=safeStorage.decryptString(wrapped);if(typeof text!=='string'||!/^[A-Za-z0-9_-]{43}$/.test(text))return;key=Buffer.from(text,'base64url');if(key.length!==32||key.toString('base64url')!==text)return;const dec=crypto.createDecipheriv('aes-256-gcm',key,nonce);dec.setAAD(aad(prefix,wrapped));dec.setAuthTag(raw.subarray(18+len,34+len));plain=Buffer.concat([dec.update(raw.subarray(34+len)),dec.final()]);const rec=JSON.parse(plain.toString('utf8'));if(!shape(rec,['etag','body'])||typeof rec.body!=='string'||rec.body.length>Math.ceil(MAX_BODY/3)*4)return;const body=Buffer.from(rec.body,'base64');if(body.toString('base64')!==rec.body||!exactPage(body,rec.etag,binding))return;return {etag:rec.etag,body};}catch{return;}finally{key?.fill(0);plain?.fill(0);}}
 function write(etag,body,current){let key,plain,fd,stage;try{if(!safeStorage.isEncryptionAvailable()||!exactPage(body,etag,binding))return false;const files=inventory();key=crypto.randomBytes(32);const wrapped=safeStorage.encryptString(key.toString('base64url'));if(!Buffer.isBuffer(wrapped)||wrapped.length<1||wrapped.length>4096)return false;const prefix=Buffer.alloc(6);MAGIC.copy(prefix);prefix.writeUInt16BE(wrapped.length,4);const nonce=crypto.randomBytes(12);plain=Buffer.from(JSON.stringify({etag,body:body.toString('base64')}));const enc=crypto.createCipheriv('aes-256-gcm',key,nonce);enc.setAAD(aad(prefix,wrapped));const data=Buffer.concat([prefix,wrapped,nonce,enc.update(plain),enc.final()]);const bytes=Buffer.concat([data.subarray(0,18+wrapped.length),enc.getAuthTag(),data.subarray(18+wrapped.length)]);if(bytes.length>MAX_FILE)return false;current();stage=path.join(dir,'.'+id+'.'+crypto.randomBytes(16).toString('hex')+'.tmp');fd=fs.openSync(stage,'wx',0o600);fs.writeFileSync(fd,bytes);fs.fsyncSync(fd);fs.closeSync(fd);fd=undefined;current();exactDir(dir);reserve(files,current);if(fs.existsSync(file))exactFile(file);fs.renameSync(stage,file);stage=undefined;try{current();}catch(e){remove();throw e;}return true;}catch{return false;}finally{if(fd!==undefined)fs.closeSync(fd);if(stage&&fs.existsSync(stage)){exactFile(stage);fs.unlinkSync(stage);}key?.fill(0);plain?.fill(0);}}
 return {read,write,remove,touch};
}
function validateBinding(b){if(!b||!uuid(b.profileId)||!uuid(b.tabId)||!pos(b.accountId)||!pos(b.spaceId)||(b.taskId!==undefined&&!pos(b.taskId))||!nonneg(b.documentGeneration)||!nonneg(b.serverEpoch)||!b.session||typeof b.frameURL!=='string'||typeof b.origin!=='string')throw Error('cache-binding');const u=new URL(b.origin),f=new URL(b.frameURL);if(u.origin!==b.origin||u.protocol!=='https:'||u.port==='0'||u.hostname.endsWith('.')||f.origin!==b.origin||f.pathname!=='/'||f.searchParams.getAll('space').length!==1||f.searchParams.get('space')!==String(b.spaceId)||f.searchParams.has('document')||f.searchParams.has('service')||f.hash)throw Error('cache-binding');return {origin:b.origin,profileId:b.profileId,tabId:b.tabId,accountId:b.accountId,spaceId:b.spaceId,...(b.taskId===undefined?{}:{taskId:b.taskId}),documentGeneration:b.documentGeneration,serverEpoch:b.serverEpoch,frameURL:b.frameURL,session:b.session};}
const sameBinding=(a,b)=>Object.keys(a).every(k=>a[k]===b[k]);
async function empty304(response){
 if(response.body===null)return true;
 const reader=response.body.getReader();let complete=false;
 try{const first=await reader.read();complete=first.done===true;return complete&&(first.value===undefined||first.value.byteLength===0);}finally{if(!complete)void reader.cancel().catch(()=>{});reader.releaseLock();}
}
async function bounded(response,max){if(!response.body)throw Error('cache-response');const r=response.body.getReader(),chunks=[];let total=0;try{while(true){const {done,value}=await r.read();if(done)break;total+=value.byteLength;if(total>max)throw Error('cache-response');chunks.push(Buffer.from(value));}return Buffer.concat(chunks);}finally{await r.cancel().catch(()=>{});}}
// capture() is a trusted host callback; real integration must independently
// verify current active assigned main frame+registry+partition every call.
// This review module never registers an IPC or exposes capture to renderer.
function createTaskPageCacheBroker({privateRoot,safeStorage,capture,fetcher=fetch,onSessionDenied=()=>{}}){
 if(typeof capture!=='function')throw Error('cache-unavailable');let request=0;
 return Object.freeze({async read(){let store,prior;const seq=++request;let binding,cookie;
  try{binding=validateBinding(capture());const current=()=>{if(seq!==request||!sameBinding(binding,validateBinding(capture())))throw Error('cache-stale');};const assertCookie=async()=>{current();const c=await getSessionCookie(binding.session,binding.origin);current();if(!c||c.value!==cookie?.value)throw Error('cache-stale');};cookie=await getSessionCookie(binding.session,binding.origin);current();if(!cookie){onSessionDenied();return undefined;}
   const call=async (route,headers={})=>{await assertCookie();const response=await fetcher(binding.origin+route,{method:'GET',headers:{Cookie:`__Host-phara_session=${cookie.value}`,'X-Phara-Account':String(binding.accountId),'Cache-Control':'no-store','Accept-Encoding':'identity',...headers},credentials:'omit',redirect:'error',cache:'no-store',signal:AbortSignal.timeout(10000)});try{await assertCookie();}catch(e){await response.body?.cancel().catch(()=>{});throw e;}return response;};
   const session=async()=>{const r=await call('/api/auth/session');if(r.status!==200){await r.body?.cancel().catch(()=>{});current();if(r.status===401||r.status===403)onSessionDenied();throw Error('cache-session');}const s=JSON.parse(new TextDecoder('utf-8',{fatal:true}).decode(await bounded(r,128*1024)));await assertCookie();if(!obj(s)||s.accountId!==binding.accountId||s.tasksEnabled!==true||!uuid(s.serverScope))throw Error('cache-session');return s.serverScope;};
   const scope=await session();current();try{store=representationStore(privateRoot,safeStorage,binding,scope);prior=store.read();}catch{/* healthy live request remains possible */}current();
   const c=cohort(binding),route=c.route+(c.query?'?'+c.query:''),deltaHint=binding.taskId===undefined&&prior?TaskDelta.hints(prior.body):undefined,headers={[c.header]:'1',...(prior?{'If-None-Match':prior.etag}:{}),...(deltaHint?{[TaskDelta.HEADER]:deltaHint}:{})};let r=await call(route,headers),reused=false,normalFallback=false,cacheable=false,body,etag,value;
   const denied=async()=>{if([401,403,404].includes(r.status)){await r.body?.cancel().catch(()=>{});current();store?.remove();throw Error('cache-denied');}};await denied();
   if(r.status===304){const returned=r.headers.get('etag');if(prior&&returned===prior.etag&&r.headers.get('cache-control')==='no-store'&&await empty304(r)){body=prior.body;etag=returned;value=exactPage(body,etag,binding);reused=Boolean(value);}if(!reused){await r.body?.cancel().catch(()=>{});store?.remove();normalFallback=true;r=await call(route);await denied();}}
   if(!reused){if(r.status!==200){await r.body?.cancel().catch(()=>{});return undefined;}let wire=await bounded(r,MAX_BODY+1);await assertCookie();etag=r.headers.get('etag');
    if(r.headers.has(TaskDelta.HEADER)){
     const raw=deltaHint&&prior&&r.headers.get(TaskDelta.HEADER)==='1'&&r.headers.get('cache-control')==='no-store'?TaskDelta.reconstruct(prior.body,wire[wire.length-1]===10?wire.subarray(0,-1):wire):undefined;
     if(raw&&exactPage(raw,etag,binding)){wire=Buffer.concat([raw,Buffer.from('\n')]);}
     else{r=await call(route,{[c.header]:'1'});await denied();if(r.status!==200||r.headers.has(TaskDelta.HEADER)){await r.body?.cancel().catch(()=>{});return undefined;}wire=await bounded(r,MAX_BODY+1);await assertCookie();etag=r.headers.get('etag');}
    }if(!wire.length){store?.remove();return undefined;}body=wire[wire.length-1]===10?wire.subarray(0,-1):wire;cacheable=!normalFallback&&wire[wire.length-1]===10&&r.headers.get('cache-control')==='no-store'&&Boolean(exactPage(body,etag,binding));if(cacheable)value=exactPage(body,etag,binding);else{store?.remove();if(etag!==null&&!normalFallback)return undefined;try{const live=JSON.parse(new TextDecoder('utf-8',{fatal:true}).decode(wire));if(binding.taskId===undefined&&page(live))value=live;}catch{}if(!value)return undefined;}}
   // Recheck actual current server instance and account after response, not
   // merely renderer generation or cookie equality. No offline release.
   if(await session()!==scope){store?.remove();return undefined;}await assertCookie();current();if(reused)store?.touch(current);else if(cacheable){store?.write(etag,body,current);}await assertCookie();current();return {page:value,source:reused?'live-304':'live-200',serverScope:scope,...(binding.taskId===undefined?{}:{admittedRole:admittedDetailRole(body,etag,binding)})};
  }catch{return undefined;}finally{prior?.body.fill(0);}
 },cancel(){request++;}});
}
// Intended main.cjs adapter, still deliberately unregistered. `guest(event)`
// must be existing exact main-frame verifier (including bundled UI navigation).
// Identity hint from context is checked again by real /api/auth/session;
// selected space comes from actual main-frame route, never an IPC argument.
function createTaskPageGuestCapture({event,guest,activeEntry,profile,epoch,validated,closing,taskId}){
 const assigned=guest(event),server=assigned.server,contents=assigned.view.webContents;
 return ()=>{
  const entry=guest(event);if(entry!==assigned||entry.server!==server||entry!==activeEntry()||closing()||!validated(server)||entry.error||contents.isDestroyed()||!entry.context?.signedIn||entry.context.service||!pos(entry.context.accountId))throw Error('cache-guest');
  const session=profile(server);if(contents.session!==session)throw Error('cache-partition');
  const frameURL=contents.mainFrame.url,parsed=new URL(frameURL),raw=parsed.searchParams.get('space');
  if(!raw||!/^[1-9][0-9]{0,15}$/.test(raw))throw Error('cache-guest');const spaceId=Number(raw);if(!pos(spaceId)||entry.context.spaceId!==spaceId)throw Error('cache-guest');
  return validateBinding({origin:server.origin,profileId:server.profileId,tabId:entry.tab.id,accountId:entry.context.accountId,spaceId,...(taskId===undefined?{}:{taskId}),documentGeneration:entry.documentGeneration,serverEpoch:epoch(server),frameURL,session});
 };
}
module.exports={createTaskPageCacheBroker,createTaskPageGuestCapture,purgeTaskPageProfile,profileHash};
