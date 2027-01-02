"use strict";
const fs=require("node:fs"),path=require("node:path"),crypto=require("node:crypto");
const {getSessionCookie}=require("./update-source.cjs"),{profileHash}=require("./task-page-cache-broker.cjs");
const MAX=1024*1024,MAXFILE=MAX+8192,MAXFILES=8,BASE="/api/messenger/v1",TAG=/^"phara-member-list-v1-[a-f0-9]{64}"$/,UUID=/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/;
const FILE=/^[a-f0-9]{64}\.[a-f0-9]{64}\.mlc$/,TMP=/^\.[a-f0-9]{64}\.[a-f0-9]{64}\.[a-f0-9]{32}\.tmp$/,MARK=/^[a-f0-9]{64}\.purge$/;
const uuid=v=>typeof v==="string"&&UUID.test(v)&&v!=="00000000-0000-0000-0000-000000000000",pos=v=>Number.isSafeInteger(v)&&v>0,num=v=>Number.isSafeInteger(v)&&v>=0;
const shape=(v,req,opt=[])=>v&&Object.getPrototypeOf(v)===Object.prototype&&req.every(k=>Object.hasOwn(v,k))&&Object.keys(v).every(k=>req.includes(k)||opt.includes(k));
const text=(v,max)=>typeof v==="string"&&v.length<=max;
function need(v){if(!v)throw Error("member-list-cache");}
function parse(raw){
 need(Buffer.isBuffer(raw)&&raw.length<=MAX);const v=JSON.parse(new TextDecoder("utf-8",{fatal:true}).decode(raw));need(shape(v,["channels"])&&Array.isArray(v.channels)&&v.channels.length<=1000);
 const seen=new Set();for(const c of v.channels){
  need(shape(c,["id","kind","visibility","name","description","emoji","creatorId","version","canManage","member"],["peer","unread"])&&uuid(c.id)&&!seen.has(c.id)&&c.member===true&&typeof c.canManage==="boolean"&&pos(c.creatorId)&&pos(c.version)&&text(c.name,512)&&text(c.description,8192)&&text(c.emoji,512)&&(c.kind==="direct"?c.visibility==="direct":["text","voice"].includes(c.kind)&&["private","public"].includes(c.visibility))&&(c.unread===undefined||num(c.unread)));
  seen.add(c.id);if(c.peer!==undefined)need(c.kind==="direct"&&shape(c.peer,["accountId","displayName","handle"],["avatarUrl"])&&pos(c.peer.accountId)&&text(c.peer.displayName,512)&&text(c.peer.handle,128)&&(c.peer.avatarUrl===undefined||text(c.peer.avatarUrl,2048)));
 }return v.channels;
}
const digest=v=>crypto.createHash("sha256").update(v).digest("hex"),magic=Buffer.from("PML1"),marker=Buffer.from("PML-PURGE-1");
function exactDir(p){const s=fs.lstatSync(p);need(s.isDirectory()&&!s.isSymbolicLink()&&fs.realpathSync.native(p)===p);}
function exactFile(p){const s=fs.lstatSync(p);need(s.isFile()&&!s.isSymbolicLink()&&s.nlink===1&&s.size>0&&s.size<=MAXFILE&&fs.realpathSync.native(p)===p);return s;}
function directory(root,create=true){exactDir(root);const d=path.join(root,"messenger-member-list-v1");if(create)try{fs.mkdirSync(d,{mode:0o700});}catch(e){if(e.code!=="EEXIST")throw e;}if(!fs.existsSync(d))return;exactDir(d);return d;}
function purgeMemberList(root,b){
 const d=directory(root,false);if(!d)return true;const pre=profileHash(b),m=path.join(d,pre+".purge");
 if(!fs.existsSync(m)){const fd=fs.openSync(m,"wx",0o600);try{fs.writeFileSync(fd,marker);fs.fsyncSync(fd);}finally{fs.closeSync(fd);}}
 exactFile(m);need(fs.readFileSync(m).equals(marker));for(const n of fs.readdirSync(d).filter(n=>n.startsWith(pre+".")||n.startsWith("."+pre+"."))){if(n===pre+".purge")continue;need(FILE.test(n)||TMP.test(n));const p=path.join(d,n);exactFile(p);fs.unlinkSync(p);}fs.unlinkSync(m);return true;
}
function store(root,safe,b,scope,account){
 need(safe?.isEncryptionAvailable?.()===true);const d=directory(root),pre=profileHash(b);if(fs.existsSync(path.join(d,pre+".purge")))purgeMemberList(root,b);
 const ns=JSON.stringify([1,b.origin,scope,b.profileId,account]),id=pre+"."+digest(ns),file=path.join(d,id+".mlc"),aad=Buffer.from("phara-messenger-member-list-v1\n"+ns);
 const remove=()=>{try{if(fs.existsSync(file)){exactFile(file);fs.unlinkSync(file);}}catch{}};
 function inventory(){exactDir(d);const rows=[];for(const n of fs.readdirSync(d)){const p=path.join(d,n);if(TMP.test(n)){exactFile(p);fs.unlinkSync(p);}else if(MARK.test(n)){exactFile(p);need(fs.readFileSync(p).equals(marker));}else{need(FILE.test(n));rows.push({p,time:exactFile(p).mtimeMs});}}need(rows.length<=MAXFILES);return rows;}
 function read(){let key,plain;try{if(!inventory().some(x=>x.p===file))return;const bytes=fs.readFileSync(file);need(bytes.length>34&&bytes.subarray(0,4).equals(magic));const len=bytes.readUInt16BE(4);need(len>0&&len<=4096&&bytes.length>34+len);const wrapped=bytes.subarray(6,6+len),keyText=safe.decryptString(wrapped);need(/^[a-zA-Z0-9_-]{43}$/.test(keyText));key=Buffer.from(keyText,"base64url");need(key.length===32&&key.toString("base64url")===keyText);const dec=crypto.createDecipheriv("aes-256-gcm",key,bytes.subarray(6+len,18+len));dec.setAAD(aad);dec.setAuthTag(bytes.subarray(18+len,34+len));plain=Buffer.concat([dec.update(bytes.subarray(34+len)),dec.final()]);const n=plain.indexOf(10);need(n>0&&n<100);const tag=plain.subarray(0,n).toString();need(TAG.test(tag));const raw=Buffer.from(plain.subarray(n+1));parse(raw);return {tag,raw};}catch{remove();}finally{key?.fill(0);plain?.fill(0);}}
 function write(tag,raw,current){let key,plain,fd,tmp;try{need(TAG.test(tag));parse(raw);const files=inventory();key=crypto.randomBytes(32);const wrapped=safe.encryptString(key.toString("base64url"));need(Buffer.isBuffer(wrapped)&&wrapped.length>0&&wrapped.length<=4096);const head=Buffer.alloc(6);magic.copy(head);head.writeUInt16BE(wrapped.length,4);const nonce=crypto.randomBytes(12);plain=Buffer.concat([Buffer.from(tag+"\n"),raw]);const enc=crypto.createCipheriv("aes-256-gcm",key,nonce);enc.setAAD(aad);const encrypted=Buffer.concat([enc.update(plain),enc.final()]),bytes=Buffer.concat([head,wrapped,nonce,enc.getAuthTag(),encrypted]);need(bytes.length<=MAXFILE);current();tmp=path.join(d,"."+id+"."+crypto.randomBytes(16).toString("hex")+".tmp");fd=fs.openSync(tmp,"wx",0o600);fs.writeFileSync(fd,bytes);fs.fsyncSync(fd);fs.closeSync(fd);fd=undefined;current();if(files.length>=MAXFILES&&!files.some(x=>x.p===file)){const victim=files.sort((a,b)=>a.time-b.time||a.p.localeCompare(b.p))[0].p;exactFile(victim);fs.unlinkSync(victim);}if(fs.existsSync(file))exactFile(file);fs.renameSync(tmp,file);tmp=undefined;try{current();}catch(e){remove();throw e;}}catch{}finally{if(fd!==undefined)fs.closeSync(fd);if(tmp&&fs.existsSync(tmp)){exactFile(tmp);fs.unlinkSync(tmp);}key?.fill(0);plain?.fill(0);}}
 return {read,write,remove};
}
async function bounded(r,max){need(r.body);const reader=r.body.getReader(),chunks=[];let size=0;try{for(;;){const {done,value}=await reader.read();if(done)break;size+=value.byteLength;need(size<=max);chunks.push(Buffer.from(value));}return Buffer.concat(chunks);} finally{await reader.cancel().catch(()=>{});reader.releaseLock();}}
async function empty(r){if(!r.body)return true;const reader=r.body.getReader();try{const p=await reader.read();return p.done===true&&(p.value===undefined||p.value.byteLength===0);}finally{await reader.cancel().catch(()=>{});reader.releaseLock();}}
function binding(b){need(b&&uuid(b.profileId)&&uuid(b.tabId)&&num(b.documentGeneration)&&num(b.serverEpoch)&&b.session&&(b.accountHint===undefined||pos(b.accountHint)));const o=new URL(b.origin),u=new URL(b.frameURL);need(o.origin===b.origin&&o.protocol==="https:"&&u.origin===o.origin&&u.pathname==="/messenger/"&&!u.hash);return {...b};}
function createMemberListBroker({privateRoot,safeStorage,capture,fetcher=fetch,onSessionDenied=()=>{}}){
 let gen=0;return Object.freeze({cancel(){gen++;},async read(){let cookie,s,prior;const g=++gen;
 try{const b=binding(capture()),current=()=>{const next=binding(capture());need(g===gen&&Object.keys(b).every(k=>b[k]===next[k]));};const check=async()=>{current();const c=await getSessionCookie(b.session,b.origin);current();need(c&&c.value===cookie?.value);};
 cookie=await getSessionCookie(b.session,b.origin);current();if(!cookie){onSessionDenied();return;}
 async function get(route,account,tag){await check();const r=await fetcher(b.origin+BASE+route,{method:"GET",headers:{Cookie:"__Host-phara_session="+cookie.value,...(account?{"X-Phara-Account":String(account)}:{}),...(tag?{"If-None-Match":tag}:{}),Accept:"application/json","Cache-Control":"no-store","Accept-Encoding":"identity"},credentials:"omit",redirect:"error",cache:"no-store",signal:AbortSignal.timeout(10000)});try{await check();return r;}catch(e){await r.body?.cancel().catch(()=>{});throw e;}}
 async function session(){const r=await get("/session");if(r.status!==200){await r.body?.cancel().catch(()=>{});if([401,403].includes(r.status))onSessionDenied();throw Error("cache-session");}const out=JSON.parse(await bounded(r,128*1024));await check();need(pos(out.accountId)&&uuid(out.serverScope)&&Array.isArray(out.capabilities)&&(b.accountHint===undefined||out.accountId===b.accountHint));return out;}
 const identity=await session();current();try{s=store(privateRoot,safeStorage,b,identity.serverScope,identity.accountId);prior=s.read();}catch{}
 const r=await get("/channels",identity.accountId,prior?.tag);let raw,source,tag=r.headers.get("etag");if(r.status===304){if(!(prior&&tag===prior.tag&&r.headers.get("cache-control")==="no-store"&&await empty(r))){s?.remove();return;}raw=prior.raw;source="live-304";}else if(r.status===200){raw=await bounded(r,MAX);source="live-200";}else{await r.body?.cancel().catch(()=>{});if([401,403,404].includes(r.status)){s?.remove();if(r.status===401)onSessionDenied();}return;}
 const channels=parse(raw),final=await session();need(final.accountId===identity.accountId&&final.serverScope===identity.serverScope&&JSON.stringify(final.capabilities.slice().sort())===JSON.stringify(identity.capabilities.slice().sort()));await check();if(source==="live-200"&&TAG.test(tag??"")&&r.headers.get("cache-control")==="no-store")s?.write(tag,raw,current);else if(source==="live-200")s?.remove();await check();return {channels,accountId:identity.accountId,serverScope:identity.serverScope,source};
 }catch{return undefined;}finally{prior?.raw.fill(0);}
 }});
}
function captureMemberList({event,guest,activeEntry,profile,epoch,validated,closing}){
 const assigned=guest(event),server=assigned.server,contents=assigned.view.webContents;
 return ()=>{const e=guest(event);need(e===assigned&&e.server===server&&e===activeEntry()&&!closing()&&validated(server)&&!e.error&&!contents.isDestroyed());const session=profile(server);need(contents.session===session);const c=e.context;return binding({origin:server.origin,profileId:server.profileId,tabId:e.tab.id,accountHint:c?.signedIn===true?c.accountId:undefined,documentGeneration:e.documentGeneration,serverEpoch:epoch(server),frameURL:contents.mainFrame.url,session});};
}
module.exports={createMemberListBroker,captureMemberList,purgeMemberList,parse};
