"use strict";
// Main-process review only: no IPC or renderer import. Live conditional reads
// are not offline grants; the current server's full ACL+representation 304 is
// the ONLY authority to release a cached body. No renderer-provided body/URL.
const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto');
const {getSessionCookie}=require('./update-source.cjs');
const {boardPage}=require('./board-page-cache-validator.cjs');
const MAX_BODY=1024*1024,MAX_FILE=MAX_BODY*2,MAX_FILES=8,MAX_MARKERS=16,MAGIC=Buffer.from('PLP1'),PURGE=Buffer.from('PLP-PURGE-1');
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
// Strict current server representations only. No unsaved editor/CRDT body,
// arbitrary selector, renderer payload, media bytes, or local saved state.
function folder(v){return shape(v,['id','parentId','name'],['parentDocumentId'])&&pos(v.id)&&nullable(v.parentId,pos)&&str(v.name)&&(!Object.hasOwn(v,'parentDocumentId')||nullable(v.parentDocumentId,pos));}
function rootPage(v,id){const expected=id??null;return shape(v,['folder','folders','documents'])&&(expected===null?v.folder===null:folder(v.folder)&&v.folder.id===expected)&&array(v.folders,f=>folder(f)&&f.parentId===expected&&f.id!==expected)&&array(v.documents,d=>shape(d,['id','title','published'])&&pos(d.id)&&str(d.title)&&bool(d.published))&&new Set(v.folders.map(f=>f.id)).size===v.folders.length&&new Set(v.documents.map(d=>d.id)).size===v.documents.length;}
function content(p){return shape(p,['title','body'])&&str(p.title)&&obj(p.body)&&p.body.type==='doc';}
function documentPage(v,id){return shape(v,['id','folderId','version','generation','canEdit','mode','published','draft'],['parentDocumentId','syncRevision','retainedDrafts','merged'])&&v.id===id&&pos(v.version)&&pos(v.generation)&&v.canEdit===false&&v.mode==='manual'&&v.draft===null&&content(v.published)&&nullable(v.folderId,pos)&&(!Object.hasOwn(v,'parentDocumentId')||nullable(v.parentDocumentId,pos))&&(!Object.hasOwn(v,'syncRevision')||v.syncRevision===0)&&(!Object.hasOwn(v,'retainedDrafts')||Array.isArray(v.retainedDrafts)&&v.retainedDrafts.length===0)&&(!Object.hasOwn(v,'merged')||v.merged===false);}
// Separate current actor's already saved manual editor DTO only. The server
// chooses and verifies the own draft; no retained/conflicting/CRDT payload.
function editableDocumentPage(v,id){return shape(v,['id','folderId','version','generation','canEdit','mode','published','draft'],['parentDocumentId','syncRevision','retainedDrafts','merged'])&&v.id===id&&nonneg(v.version)&&pos(v.generation)&&v.canEdit===true&&v.mode==='manual'&&nullable(v.folderId,pos)&&(!Object.hasOwn(v,'parentDocumentId')||nullable(v.parentDocumentId,pos))&&(!Object.hasOwn(v,'syncRevision')||v.syncRevision===0)&&(!Object.hasOwn(v,'retainedDrafts')||Array.isArray(v.retainedDrafts)&&v.retainedDrafts.length===0)&&(!Object.hasOwn(v,'merged')||v.merged===false)&&(v.version===0?v.published===null:content(v.published))&&(v.draft===null?v.version>0:shape(v.draft,['title','body','baseVersion','revision'])&&str(v.draft.title)&&obj(v.draft.body)&&v.draft.body.type==='doc'&&v.draft.baseVersion===v.version&&pos(v.draft.revision));}
function versionPage(v,id){return shape(v,['version','title','author','publishedAt','body'],['authorPerson','restoredFrom','agentJobId'])&&v.version===id&&str(v.title)&&str(v.author)&&typeof v.publishedAt==='string'&&Number.isFinite(Date.parse(v.publishedAt))&&obj(v.body)&&v.body.type==='doc'&&(!Object.hasOwn(v,'authorPerson')||person(v.authorPerson))&&(!Object.hasOwn(v,'restoredFrom')||pos(v.restoredFrom))&&(!Object.hasOwn(v,'agentJobId')||pos(v.agentJobId));}
const decimal=v=>typeof v==='string'&&/^[1-9][0-9]{0,15}$/.test(v)&&pos(Number(v));
function selection(f,space,lane){const p=f.searchParams;for(const k of ['space','document','folder','version','mention','revision','service','returnService','accountView'])if(p.getAll(k).length>1)throw Error('cache-binding');if(p.get('space')!==String(space)||p.has('service')||p.has('mention')||p.has('revision')||p.has('returnService')||p.has('accountView'))throw Error('cache-binding');const doc=p.get('document'),selectedFolder=p.get('folder'),ver=p.get('version'),base=`/api/spaces/${space}`;if(lane==='board'){if(doc!==null||selectedFolder!==null||ver!==null||p.getAll('nativeInstance').length>1||[...p.keys()].some(k=>!['space','nativeInstance'].includes(k)))throw Error('cache-binding');return {kind:'board',route:base+'/board/cache-snapshot',header:'X-Phara-Board-Page-Cache',tag:'phara-board-page-v1'};}if(lane==='tree')return {kind:'tree',route:base+'/library/tree?kind=root',header:'X-Phara-Tree-Page-Cache',tag:'phara-tree-page-v1'};if(lane!==undefined&&lane!=='selection'&&lane!=='editable')throw Error('cache-binding');if(lane==='editable'){if(!decimal(doc)||ver!==null||selectedFolder!==null)throw Error('cache-binding');return {kind:'editable',route:base+'/documents/'+doc,header:'X-Phara-Editable-Document-Page-Cache',tag:'phara-editable-document-page-v1',id:Number(doc)};}if(doc===null){if(ver!==null||selectedFolder!==null&&!decimal(selectedFolder))throw Error('cache-binding');return {kind:'folder',route:base+'/library'+(selectedFolder?'?folder='+selectedFolder:''),header:'X-Phara-Folder-Page-Cache',tag:'phara-folder-page-v1',id:selectedFolder?Number(selectedFolder):null};}if(selectedFolder!==null||!decimal(doc))throw Error('cache-binding');if(ver===null)return {kind:'document',route:base+'/documents/'+doc,header:'X-Phara-Document-Page-Cache',tag:'phara-document-page-v1',id:Number(doc)};if(!decimal(ver))throw Error('cache-binding');return {kind:'version',route:base+'/documents/'+doc+'/versions/'+ver,header:'X-Phara-Document-Version-Cache',tag:'phara-document-version-v1',id:Number(ver)};}
function treePage(v){return shape(v,['nodes','next'])&&nullable(v.next,x=>str(x)&&x.length<=1024&&/^[A-Za-z0-9_-]+$/.test(x))&&array(v.nodes,n=>shape(n,['kind','id','title','published','parentKind','parentId','hasChildren'])&&['folder','document'].includes(n.kind)&&pos(n.id)&&str(n.title)&&bool(n.published)&&n.parentKind==='root'&&n.parentId===0&&bool(n.hasChildren),250)&&new Set(v.nodes.map(n=>n.kind+':'+n.id)).size===v.nodes.length;}
function page(v,b){return b.kind==='board'?boardPage(v,b.spaceId):b.kind==='tree'?treePage(v):b.kind==='folder'?rootPage(v,b.id):b.kind==='document'?documentPage(v,b.id):b.kind==='editable'?editableDocumentPage(v,b.id):b.kind==='version'?versionPage(v,b.id):false;}
function scopedTag(binding,role,raw){const [path,query='']=binding.route.split('?');const prefix=[binding.tag,binding.accountId,binding.spaceId,role,path,query,''].join('\0');return `"${binding.tag}-${crypto.createHash('sha256').update(prefix).update(raw).digest('hex')}"`;}
function exactPage(raw,etag,binding){try{if(!Buffer.isBuffer(raw)||raw.length>(binding.kind==='board'?384*1024:MAX_BODY)||typeof etag!=='string')return;const value=JSON.parse(new TextDecoder('utf-8',{fatal:true}).decode(raw));if(!page(value,binding))return;const roles=binding.kind==='document'?['reader']:binding.kind==='editable'?['editor']:['reader','editor'];if(!roles.some(role=>scopedTag(binding,role,raw)===etag))return;return value;}catch{}}
function exactDir(dir){const s=fs.lstatSync(dir);if(!s.isDirectory()||s.isSymbolicLink()||fs.realpathSync.native(dir)!==dir)throw Error('cache-dir');}
function exactFile(p){const s=fs.lstatSync(p);if(!s.isFile()||s.isSymbolicLink()||s.nlink!==1||fs.realpathSync.native(p)!==p||s.size<1||s.size>MAX_FILE)throw Error('cache-file');return s;}
function exactMarker(file){if(exactFile(file).size!==PURGE.length||!fs.readFileSync(file).equals(PURGE))throw Error('cache-marker');}
function recordDirectory(root){exactDir(root);return path.join(root,'library-page-representation-v1');}
// Explicit logout/retirement deletes only this exact opaque origin/profile
// family. A durable fixed marker makes an interrupted purge resume before read.
function purgeLibraryPageProfile(root,scope){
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
 const dir=recordDirectory(privateRoot);try{fs.mkdirSync(dir,{mode:0o700});}catch(e){if(e.code!=='EEXIST')throw e;}exactDir(dir);const prefix=profileHash(binding);if(fs.existsSync(path.join(dir,prefix+'.purge')))purgeLibraryPageProfile(privateRoot,binding);
 const namespace=JSON.stringify([1,binding.origin,serverScope,binding.profileId,binding.accountId,binding.spaceId,binding.route,binding.tag]),id=prefix+'.'+crypto.createHash('sha256').update(namespace).digest('hex'),file=path.join(dir,id+'.pcc');
 const aad=(prefix,wrapped)=>Buffer.concat([Buffer.from('phara-library-page-representation-v1\n'+namespace+'\n'),prefix,wrapped]);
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
function validateBinding(b){if(!b||!uuid(b.profileId)||!uuid(b.tabId)||!pos(b.accountId)||!pos(b.spaceId)||!nonneg(b.documentGeneration)||!nonneg(b.serverEpoch)||!b.session||typeof b.frameURL!=='string'||typeof b.origin!=='string')throw Error('cache-binding');const u=new URL(b.origin),f=new URL(b.frameURL);if(u.origin!==b.origin||u.protocol!=='https:'||u.port==='0'||u.hostname.endsWith('.')||f.origin!==b.origin||f.pathname!=='/'||f.searchParams.getAll('space').length!==1||f.searchParams.get('space')!==String(b.spaceId)||f.hash||b.lane==='board'&&f.searchParams.has('nativeInstance')&&f.searchParams.get('nativeInstance')!==b.tabId)throw Error('cache-binding');return {origin:b.origin,profileId:b.profileId,tabId:b.tabId,accountId:b.accountId,spaceId:b.spaceId,documentGeneration:b.documentGeneration,serverEpoch:b.serverEpoch,frameURL:b.frameURL,session:b.session,lane:b.lane,...selection(f,b.spaceId,b.lane)};}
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
function createLibraryPageCacheBroker({privateRoot,safeStorage,capture,fetcher=fetch,onSessionDenied=()=>{}}){
 if(typeof capture!=='function')throw Error('cache-unavailable');let request=0;
 return Object.freeze({async read(){let store,prior;const seq=++request;let binding,cookie;
  try{binding=validateBinding(capture());const current=()=>{if(seq!==request||!sameBinding(binding,validateBinding(capture())))throw Error('cache-stale');};const assertCookie=async()=>{current();const c=await getSessionCookie(binding.session,binding.origin);current();if(!c||c.value!==cookie?.value)throw Error('cache-stale');};cookie=await getSessionCookie(binding.session,binding.origin);current();if(!cookie){onSessionDenied();return undefined;}
   const call=async (route,headers={})=>{await assertCookie();const response=await fetcher(binding.origin+route,{method:'GET',headers:{Cookie:`__Host-phara_session=${cookie.value}`,'X-Phara-Account':String(binding.accountId),'Cache-Control':'no-store','Accept-Encoding':'identity',...headers},credentials:'omit',redirect:'error',cache:'no-store',signal:AbortSignal.timeout(10000)});try{await assertCookie();}catch(e){await response.body?.cancel().catch(()=>{});throw e;}return response;};
   const session=async()=>{const r=await call('/api/auth/session');if(r.status!==200){await r.body?.cancel().catch(()=>{});current();if(r.status===401||r.status===403)onSessionDenied();throw Error('cache-session');}const s=JSON.parse(new TextDecoder('utf-8',{fatal:true}).decode(await bounded(r,128*1024)));await assertCookie();if(!obj(s)||s.accountId!==binding.accountId||!uuid(s.serverScope))throw Error('cache-session');return s.serverScope;};
   const scope=await session();current();try{store=representationStore(privateRoot,safeStorage,binding,scope);prior=store.read();}catch{/* healthy live request remains possible */}current();
   const route=binding.route,headers={[binding.header]:'1',...(prior?{'If-None-Match':prior.etag}:{})};let r=await call(route,headers),reused=false,normalFallback=false,cacheable=false,body,etag,value;
   const denied=async()=>{if([401,403,404].includes(r.status)){await r.body?.cancel().catch(()=>{});current();store?.remove();throw Error('cache-denied');}};await denied();
   if(r.status===304){const returned=r.headers.get('etag');if(prior&&returned===prior.etag&&r.headers.get('cache-control')==='no-store'&&await empty304(r)){body=prior.body;etag=returned;value=exactPage(body,etag,binding);reused=Boolean(value);}if(!reused){await r.body?.cancel().catch(()=>{});store?.remove();normalFallback=true;r=await call(route);await denied();}}
   if(!reused){if(r.status!==200){await r.body?.cancel().catch(()=>{});if(binding.kind==='board')store?.remove();return undefined;}const wire=await bounded(r,MAX_BODY+1);await assertCookie();etag=r.headers.get('etag');if(!wire.length){store?.remove();return undefined;}body=wire[wire.length-1]===10?wire.subarray(0,-1):wire;cacheable=!normalFallback&&wire[wire.length-1]===10&&r.headers.get('cache-control')==='no-store'&&Boolean(exactPage(body,etag,binding));if(cacheable)value=exactPage(body,etag,binding);else{store?.remove();if(etag!==null&&!normalFallback)return undefined;try{const live=JSON.parse(new TextDecoder('utf-8',{fatal:true}).decode(wire));if(binding.kind!=='editable'&&binding.kind!=='board'&&page(live,binding))value=live;}catch{}if(!value)return undefined;}}
   // Recheck actual current server instance and account after response, not
   // merely renderer generation or cookie equality. No offline release.
   if(await session()!==scope){store?.remove();return undefined;}await assertCookie();current();if(reused)store?.touch(current);else if(cacheable){store?.write(etag,body,current);}await assertCookie();current();return {page:value,route:binding.route,source:reused?'live-304':'live-200',serverScope:scope};
  }catch{return undefined;}finally{prior?.body.fill(0);}
 },cancel(){request++;}});
}
// Intended main.cjs adapter, still deliberately unregistered. `guest(event)`
// must be existing exact main-frame verifier (including bundled UI navigation).
// Identity hint from context is checked again by real /api/auth/session;
// selected space comes from actual main-frame route, never an IPC argument.
function createLibraryPageGuestCapture({event,guest,activeEntry,profile,epoch,validated,closing,lane}){
 const assigned=guest(event),server=assigned.server,contents=assigned.view.webContents;
 return ()=>{
  const entry=guest(event);if(entry!==assigned||entry.server!==server||entry!==activeEntry()||closing()||!validated(server)||entry.error||contents.isDestroyed()||!entry.context?.signedIn||entry.context.service||!pos(entry.context.accountId))throw Error('cache-guest');
  const session=profile(server);if(contents.session!==session)throw Error('cache-partition');
  const frameURL=contents.mainFrame.url,parsed=new URL(frameURL),raw=parsed.searchParams.get('space');
  if(!raw||!/^[1-9][0-9]{0,15}$/.test(raw))throw Error('cache-guest');const spaceId=Number(raw);if(!pos(spaceId)||entry.context.spaceId!==spaceId)throw Error('cache-guest');
  return validateBinding({origin:server.origin,profileId:server.profileId,tabId:entry.tab.id,accountId:entry.context.accountId,spaceId,documentGeneration:entry.documentGeneration,serverEpoch:epoch(server),frameURL,session,lane});
 };
}
module.exports={createLibraryPageCacheBroker,createLibraryPageGuestCapture,purgeLibraryPageProfile,profileHash};