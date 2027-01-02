"use strict";
const fs=require("node:fs"),path=require("node:path"),crypto=require("node:crypto");
const {getSessionCookie}=require("./update-source.cjs"),{profileHash}=require("./task-page-cache-broker.cjs");
const MAX=1024*1024,MAXFILE=MAX+8192,MAXFILES=8,BASE="/api/messenger/v1",TAG=/^"phara-discussion-page-v1-[a-f0-9]{64}"$/,UUID=/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/;
const FILE=/^[a-f0-9]{64}\.[a-f0-9]{64}\.dpc$/,TMP=/^\.[a-f0-9]{64}\.[a-f0-9]{64}\.[a-f0-9]{32}\.tmp$/,MARK=/^[a-f0-9]{64}\.purge$/;
const uuid=v=>typeof v==="string"&&UUID.test(v)&&v!=="00000000-0000-0000-0000-000000000000",pos=v=>Number.isSafeInteger(v)&&v>0,num=v=>Number.isSafeInteger(v)&&v>=0;
const shape=(v,req,opt=[])=>v&&Object.getPrototypeOf(v)===Object.prototype&&req.every(k=>Object.hasOwn(v,k))&&Object.keys(v).every(k=>req.includes(k)||opt.includes(k));
const text=(v,max)=>typeof v==="string"&&v.length<=max;
function need(v){if(!v)throw Error("discussion-page-cache");}
const date=v=>typeof v==="string"&&v.length<=80&&Number.isFinite(Date.parse(v));
function parse(raw,unreadOnly){
 need(Buffer.isBuffer(raw)&&raw.length<=MAX&&typeof unreadOnly==="boolean");const v=JSON.parse(new TextDecoder("utf-8",{fatal:true}).decode(raw));
 need(shape(v,["rows","people","more"])&&Array.isArray(v.rows)&&v.rows.length<=50&&Array.isArray(v.people)&&v.people.length<=200&&typeof v.more==="boolean");
 const roots=new Set(),allowed=new Set(),people=new Set();for(const row of v.rows){
  need(shape(row,["channelId","rootId","rootDeleted","replyCount","unread","channelVersion"],["authorId","rootAt","text","lastAt","participantIds"])&&uuid(row.channelId)&&uuid(row.rootId)&&!roots.has(row.rootId)&&typeof row.rootDeleted==="boolean"&&num(row.replyCount)&&num(row.unread)&&row.unread<=row.replyCount&&(!unreadOnly||row.unread>0)&&pos(row.channelVersion));roots.add(row.rootId);
  if(row.rootDeleted)need(row.authorId===undefined&&row.rootAt===undefined&&row.text===undefined);else{need(pos(row.authorId)&&date(row.rootAt)&&(row.text===undefined||typeof row.text==="string"&&[...row.text].length<=240));allowed.add(row.authorId);}
  need(row.replyCount>0?date(row.lastAt):row.lastAt===undefined);
  if(row.participantIds!==undefined){need(Array.isArray(row.participantIds)&&row.participantIds.length<=Math.min(3,row.replyCount)&&row.participantIds.every(pos)&&new Set(row.participantIds).size===row.participantIds.length);row.participantIds.forEach(id=>allowed.add(id));}
 }
 for(const p of v.people){need(shape(p,["accountId","displayName","handle"],["avatarUrl"])&&pos(p.accountId)&&allowed.has(p.accountId)&&!people.has(p.accountId)&&typeof p.displayName==="string"&&[...p.displayName].length<=200&&typeof p.handle==="string"&&[...p.handle].length<=100&&(p.avatarUrl===undefined||p.avatarUrl===""));people.add(p.accountId);}
 return v;
}
const digest=v=>crypto.createHash("sha256").update(v).digest("hex"),magic=Buffer.from("PDC1"),marker=Buffer.from("PDC-PURGE-1");
function exactDir(p){const s=fs.lstatSync(p);need(s.isDirectory()&&!s.isSymbolicLink()&&fs.realpathSync.native(p)===p);}
function exactFile(p){const s=fs.lstatSync(p);need(s.isFile()&&!s.isSymbolicLink()&&s.nlink===1&&s.size>0&&s.size<=MAXFILE&&fs.realpathSync.native(p)===p);return s;}
function directory(root,create=true){exactDir(root);const d=path.join(root,"messenger-discussion-page-v1");if(create)try{fs.mkdirSync(d,{mode:0o700});}catch(e){if(e.code!=="EEXIST")throw e;}if(!fs.existsSync(d))return;exactDir(d);return d;}
function purgeDiscussionPage(root,b){
 const d=directory(root,false);if(!d)return true;const pre=profileHash(b),m=path.join(d,pre+".purge");
 if(!fs.existsSync(m)){const fd=fs.openSync(m,"wx",0o600);try{fs.writeFileSync(fd,marker);fs.fsyncSync(fd);}finally{fs.closeSync(fd);}}
 exactFile(m);need(fs.readFileSync(m).equals(marker));for(const n of fs.readdirSync(d).filter(n=>n.startsWith(pre+".")||n.startsWith("."+pre+"."))){if(n===pre+".purge")continue;need(FILE.test(n)||TMP.test(n));const p=path.join(d,n);exactFile(p);fs.unlinkSync(p);}fs.unlinkSync(m);return true;
}
function store(root,safe,b,scope,account){
 need(safe?.isEncryptionAvailable?.()===true);const d=directory(root),pre=profileHash(b);if(fs.existsSync(path.join(d,pre+".purge")))purgeDiscussionPage(root,b);
 const ns=JSON.stringify([1,b.origin,scope,b.profileId,account,b.unreadOnly]),id=pre+"."+digest(ns),file=path.join(d,id+".dpc"),aad=Buffer.from("phara-messenger-discussion-page-v1\n"+ns);
 const remove=()=>{try{if(fs.existsSync(file)){exactFile(file);fs.unlinkSync(file);}}catch{}};
 function inventory(){exactDir(d);const rows=[];for(const n of fs.readdirSync(d)){const p=path.join(d,n);if(TMP.test(n)){exactFile(p);fs.unlinkSync(p);}else if(MARK.test(n)){exactFile(p);need(fs.readFileSync(p).equals(marker));}else{need(FILE.test(n));rows.push({p,time:exactFile(p).mtimeMs});}}need(rows.length<=MAXFILES);return rows;}
 function read(){let key,plain;try{if(!inventory().some(x=>x.p===file))return;const bytes=fs.readFileSync(file);need(bytes.length>34&&bytes.subarray(0,4).equals(magic));const len=bytes.readUInt16BE(4);need(len>0&&len<=4096&&bytes.length>34+len);const wrapped=bytes.subarray(6,6+len),keyText=safe.decryptString(wrapped);need(/^[a-zA-Z0-9_-]{43}$/.test(keyText));key=Buffer.from(keyText,"base64url");need(key.length===32&&key.toString("base64url")===keyText);const dec=crypto.createDecipheriv("aes-256-gcm",key,bytes.subarray(6+len,18+len));dec.setAAD(aad);dec.setAuthTag(bytes.subarray(18+len,34+len));plain=Buffer.concat([dec.update(bytes.subarray(34+len)),dec.final()]);const n=plain.indexOf(10);need(n>0&&n<100);const tag=plain.subarray(0,n).toString();need(TAG.test(tag));const raw=Buffer.from(plain.subarray(n+1));parse(raw,b.unreadOnly);return {tag,raw};}catch{remove();}finally{key?.fill(0);plain?.fill(0);}}
 function write(tag,raw,current){let key,plain,fd,tmp;try{need(TAG.test(tag));parse(raw,b.unreadOnly);const files=inventory();key=crypto.randomBytes(32);const wrapped=safe.encryptString(key.toString("base64url"));need(Buffer.isBuffer(wrapped)&&wrapped.length>0&&wrapped.length<=4096);const head=Buffer.alloc(6);magic.copy(head);head.writeUInt16BE(wrapped.length,4);const nonce=crypto.randomBytes(12);plain=Buffer.concat([Buffer.from(tag+"\n"),raw]);const enc=crypto.createCipheriv("aes-256-gcm",key,nonce);enc.setAAD(aad);const encrypted=Buffer.concat([enc.update(plain),enc.final()]),bytes=Buffer.concat([head,wrapped,nonce,enc.getAuthTag(),encrypted]);need(bytes.length<=MAXFILE);current();tmp=path.join(d,"."+id+"."+crypto.randomBytes(16).toString("hex")+".tmp");fd=fs.openSync(tmp,"wx",0o600);fs.writeFileSync(fd,bytes);fs.fsyncSync(fd);fs.closeSync(fd);fd=undefined;current();if(files.length>=MAXFILES&&!files.some(x=>x.p===file)){const victim=files.sort((a,b)=>a.time-b.time||a.p.localeCompare(b.p))[0].p;exactFile(victim);fs.unlinkSync(victim);}if(fs.existsSync(file))exactFile(file);fs.renameSync(tmp,file);tmp=undefined;try{current();}catch(e){remove();throw e;}}catch{}finally{if(fd!==undefined)fs.closeSync(fd);if(tmp&&fs.existsSync(tmp)){exactFile(tmp);fs.unlinkSync(tmp);}key?.fill(0);plain?.fill(0);}}
 return {read,write,remove};
}
async function bounded(r,max){need(r.body);const reader=r.body.getReader(),chunks=[];let size=0;try{for(;;){const {done,value}=await reader.read();if(done)break;size+=value.byteLength;need(size<=max);chunks.push(Buffer.from(value));}return Buffer.concat(chunks);} finally{await reader.cancel().catch(()=>{});reader.releaseLock();}}
async function empty(r){if(!r.body)return true;const reader=r.body.getReader();try{const p=await reader.read();return p.done===true&&(p.value===undefined||p.value.byteLength===0);}finally{await reader.cancel().catch(()=>{});reader.releaseLock();}}
function binding(b){need(b&&uuid(b.profileId)&&uuid(b.tabId)&&num(b.documentGeneration)&&num(b.serverEpoch)&&b.session&&typeof b.unreadOnly==="boolean"&&(b.accountHint===undefined||pos(b.accountHint)));const o=new URL(b.origin),u=new URL(b.frameURL);need(o.origin===b.origin&&o.protocol==="https:"&&u.origin===o.origin&&u.pathname==="/messenger/"&&!u.hash);for(const [k,v] of u.searchParams)need(["channel","message"].includes(k)&&u.searchParams.getAll(k).length===1&&uuid(v));return {...b};}
function createDiscussionPageBroker({privateRoot,safeStorage,capture,fetcher=fetch,onSessionDenied=()=>{}}){
 let gen=0;return Object.freeze({cancel(){gen++;},async read(){let cookie,s,prior;const g=++gen;
 try{const b=binding(capture()),current=()=>{const next=binding(capture());need(g===gen&&Object.keys(b).every(k=>b[k]===next[k]));};const check=async()=>{current();const c=await getSessionCookie(b.session,b.origin);current();need(c&&c.value===cookie?.value);};
 cookie=await getSessionCookie(b.session,b.origin);current();if(!cookie){onSessionDenied();return;}
 const route="/discussions?unread="+Number(b.unreadOnly)+"&offset=0";
 async function get(path,account,tag){await check();const r=await fetcher(b.origin+BASE+path,{method:"GET",headers:{Cookie:"__Host-phara_session="+cookie.value,...(account?{"X-Phara-Account":String(account)}:{}),...(path===route?{"X-Phara-Discussion-Page-Cache":"1"}:{}),...(tag?{"If-None-Match":tag}:{}),Accept:"application/json","Cache-Control":"no-store","Accept-Encoding":"identity"},credentials:"omit",redirect:"error",cache:"no-store",signal:AbortSignal.timeout(10000)});try{await check();return r;}catch(e){await r.body?.cancel().catch(()=>{});throw e;}}
 async function session(){const r=await get("/session");if(r.status!==200){await r.body?.cancel().catch(()=>{});if([401,403,404].includes(r.status))onSessionDenied();throw Error("cache-session");}const out=JSON.parse(await bounded(r,128*1024));await check();if(!pos(out.accountId)||!uuid(out.serverScope)||!Array.isArray(out.capabilities)||!out.capabilities.includes("discussions-review-v1")||b.accountHint!==undefined&&out.accountId!==b.accountHint){onSessionDenied();throw Error("cache-session");}return out;}
 const identity=await session();current();try{s=store(privateRoot,safeStorage,b,identity.serverScope,identity.accountId);prior=s.read();}catch{}
 const r=await get(route,identity.accountId,prior?.tag);let raw,source,tag=r.headers.get("etag");
 if(r.status===304){if(!(prior&&tag===prior.tag&&r.headers.get("cache-control")==="no-store"&&await empty(r))){s?.remove();return;}raw=prior.raw;source="live-304";}
 else if(r.status===200){raw=await bounded(r,MAX);source="live-200";if(!TAG.test(tag??"")||r.headers.get("cache-control")!=="no-store"||raw[raw.length-1]!==10){s?.remove();return;}}
 else{await r.body?.cancel().catch(()=>{});if([401,403,404].includes(r.status)){s?.remove();onSessionDenied();}return;}
 let page;try{page=parse(raw,b.unreadOnly);}catch{s?.remove();return;}
 const final=await session();if(final.accountId!==identity.accountId||final.serverScope!==identity.serverScope||JSON.stringify(final.capabilities.slice().sort())!==JSON.stringify(identity.capabilities.slice().sort())){s?.remove();onSessionDenied();return;}await check();
 // Changed authorization/projection overwrites the lane; if writing fails,
 // the old private representation must not survive the current 200.
 if(source==="live-200"){s?.remove();s?.write(tag,raw,current);}await check();return {page,accountId:identity.accountId,serverScope:identity.serverScope,unreadOnly:b.unreadOnly,source};
 }catch{return undefined;}finally{prior?.raw.fill(0);}
 }});
}
function captureDiscussionPage({event,guest,activeEntry,profile,epoch,validated,closing,unreadOnly}){
 const assigned=guest(event),server=assigned.server,contents=assigned.view.webContents;
 return ()=>{const e=guest(event);need(e===assigned&&e.server===server&&e===activeEntry()&&!closing()&&validated(server)&&!e.error&&!contents.isDestroyed());const session=profile(server);need(contents.session===session);const c=e.context;return binding({origin:server.origin,profileId:server.profileId,tabId:e.tab.id,accountHint:c?.signedIn===true?c.accountId:undefined,unreadOnly,documentGeneration:e.documentGeneration,serverEpoch:epoch(server),frameURL:contents.mainFrame.url,session});};
}
module.exports={createDiscussionPageBroker,captureDiscussionPage,purgeDiscussionPage,parse};
