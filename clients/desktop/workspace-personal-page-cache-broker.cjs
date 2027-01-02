"use strict";
const fs=require("node:fs"),path=require("node:path"),crypto=require("node:crypto");
const {getSessionCookie}=require("./update-source.cjs"),{profileHash}=require("./task-page-cache-broker.cjs");
const MAX=1024*1024,MAXFILE=MAX+8192,MAXFILES=8,TAG=/^"phara-personal-page-v1-[a-f0-9]{64}"$/,UUID=/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/;
const FILE=/^[a-f0-9]{64}\.[a-f0-9]{64}\.ppc$/,TMP=/^\.[a-f0-9]{64}\.[a-f0-9]{64}\.[a-f0-9]{32}\.tmp$/,MARK=/^[a-f0-9]{64}\.purge$/;
const uuid=v=>typeof v==="string"&&UUID.test(v)&&v!=="00000000-0000-0000-0000-000000000000",pos=v=>Number.isSafeInteger(v)&&v>0,num=v=>Number.isSafeInteger(v)&&v>=0;
const shape=(v,req,opt=[])=>v&&Object.getPrototypeOf(v)===Object.prototype&&req.every(k=>Object.hasOwn(v,k))&&Object.keys(v).every(k=>req.includes(k)||opt.includes(k));
const text=(v,max)=>typeof v==="string"&&v.length<=max;
function need(v){if(!v)throw Error("personal-page-cache");}
const routes=Object.freeze({navigation:"/api/auth/navigation",inbox:"/api/content-notifications",unread:"/api/content-notifications?unread=1"});
const date=v=>typeof v==="string"&&v.length<=64&&Number.isFinite(Date.parse(v));
function parse(raw,b){
 need(Buffer.isBuffer(raw)&&raw.length<=MAX);const v=JSON.parse(new TextDecoder("utf-8",{fatal:true}).decode(raw));
 if(b.lane==="navigation"){
  need(shape(v,["visibleTabs","recentSpaces"])&&Array.isArray(v.visibleTabs)&&v.visibleTabs.length<=3&&v.visibleTabs.every(x=>["overview","documents","tasks"].includes(x))&&new Set(v.visibleTabs).size===v.visibleTabs.length&&Array.isArray(v.recentSpaces)&&v.recentSpaces.length<=5&&v.recentSpaces.every(pos)&&new Set(v.recentSpaces).size===v.recentSpaces.length);return v;
 }
 need(shape(v,["unread","next"],["notifications"])&&num(v.unread)&&(v.next===null||typeof v.next==="string"&&/^[A-Za-z0-9_-]{1,128}$/.test(v.next)));
 if(v.notifications===undefined){need(v.next===null);return v;}
 need(Array.isArray(v.notifications)&&v.notifications.length<=30);const seen=new Set();
 for(const n of v.notifications){need(shape(n,["source","id","spaceId","title","kind","createdAt","readAt"],["taskId","documentId","commentId","number","deadlineDate"])&&pos(n.id)&&pos(n.spaceId)&&text(n.title,8192)&&date(n.createdAt)&&(n.readAt===null||date(n.readAt))&&(b.lane!=="unread"||n.readAt===null));
  need(n.source==="task"?pos(n.taskId)&&n.documentId===undefined&&["assigned","status","comment","mention","deadline-soon","deadline-overdue","description-mention"].includes(n.kind):n.source==="document"&&pos(n.documentId)&&n.taskId===undefined&&n.kind==="document-mention");
  need((n.commentId===undefined||pos(n.commentId))&&(n.number===undefined||text(n.number,128))&&(n.deadlineDate===undefined||typeof n.deadlineDate==="string"&&/^\d{4}-\d{2}-\d{2}$/.test(n.deadlineDate)));
  const id=n.source+":"+n.id;need(!seen.has(id));seen.add(id);
 }return v;
}
function exactTag(raw,b,account){const [p,q=""]=b.route.split("?");return '"phara-personal-page-v1-'+crypto.createHash("sha256").update(["phara-personal-page-v1",account,p,q,""].join("\0")).update(raw).digest("hex")+'"';}
const digest=v=>crypto.createHash("sha256").update(v).digest("hex"),magic=Buffer.from("PPP1"),marker=Buffer.from("PPP-PURGE-1");
function exactDir(p){const s=fs.lstatSync(p);need(s.isDirectory()&&!s.isSymbolicLink()&&fs.realpathSync.native(p)===p);}
function exactFile(p){const s=fs.lstatSync(p);need(s.isFile()&&!s.isSymbolicLink()&&s.nlink===1&&s.size>0&&s.size<=MAXFILE&&fs.realpathSync.native(p)===p);return s;}
function directory(root,create=true){exactDir(root);const d=path.join(root,"workspace-personal-page-v1");if(create)try{fs.mkdirSync(d,{mode:0o700});}catch(e){if(e.code!=="EEXIST")throw e;}if(!fs.existsSync(d))return;exactDir(d);return d;}
function purgePersonalPage(root,b){
 const d=directory(root,false);if(!d)return true;const pre=profileHash(b),m=path.join(d,pre+".purge");
 if(!fs.existsSync(m)){const fd=fs.openSync(m,"wx",0o600);try{fs.writeFileSync(fd,marker);fs.fsyncSync(fd);}finally{fs.closeSync(fd);}}
 exactFile(m);need(fs.readFileSync(m).equals(marker));for(const n of fs.readdirSync(d).filter(n=>n.startsWith(pre+".")||n.startsWith("."+pre+"."))){if(n===pre+".purge")continue;need(FILE.test(n)||TMP.test(n));const p=path.join(d,n);exactFile(p);fs.unlinkSync(p);}fs.unlinkSync(m);return true;
}
function store(root,safe,b,scope,account){
 need(safe?.isEncryptionAvailable?.()===true);const d=directory(root),pre=profileHash(b);if(fs.existsSync(path.join(d,pre+".purge")))purgePersonalPage(root,b);
 const ns=JSON.stringify([1,b.origin,scope,b.profileId,account,b.route]),id=pre+"."+digest(ns),file=path.join(d,id+".ppc"),aad=Buffer.from("phara-workspace-personal-page-v1\n"+ns);
 const remove=()=>{try{if(fs.existsSync(file)){exactFile(file);fs.unlinkSync(file);}}catch{}};
 function inventory(){exactDir(d);const rows=[];for(const n of fs.readdirSync(d)){const p=path.join(d,n);if(TMP.test(n)){exactFile(p);fs.unlinkSync(p);}else if(MARK.test(n)){exactFile(p);need(fs.readFileSync(p).equals(marker));}else{need(FILE.test(n));rows.push({p,time:exactFile(p).mtimeMs});}}need(rows.length<=MAXFILES);return rows;}
 function read(){let key,plain;try{if(!inventory().some(x=>x.p===file))return;const bytes=fs.readFileSync(file);need(bytes.length>34&&bytes.subarray(0,4).equals(magic));const len=bytes.readUInt16BE(4);need(len>0&&len<=4096&&bytes.length>34+len);const wrapped=bytes.subarray(6,6+len),keyText=safe.decryptString(wrapped);need(/^[a-zA-Z0-9_-]{43}$/.test(keyText));key=Buffer.from(keyText,"base64url");need(key.length===32&&key.toString("base64url")===keyText);const dec=crypto.createDecipheriv("aes-256-gcm",key,bytes.subarray(6+len,18+len));dec.setAAD(aad);dec.setAuthTag(bytes.subarray(18+len,34+len));plain=Buffer.concat([dec.update(bytes.subarray(34+len)),dec.final()]);const n=plain.indexOf(10);need(n>0&&n<100);const tag=plain.subarray(0,n).toString();need(TAG.test(tag));const raw=Buffer.from(plain.subarray(n+1));parse(raw,b);need(exactTag(raw,b,account)===tag);return {tag,raw};}catch{remove();}finally{key?.fill(0);plain?.fill(0);}}
 function write(tag,raw,current){let key,plain,fd,tmp;try{need(TAG.test(tag)&&exactTag(raw,b,account)===tag);parse(raw,b);const files=inventory();key=crypto.randomBytes(32);const wrapped=safe.encryptString(key.toString("base64url"));need(Buffer.isBuffer(wrapped)&&wrapped.length>0&&wrapped.length<=4096);const head=Buffer.alloc(6);magic.copy(head);head.writeUInt16BE(wrapped.length,4);const nonce=crypto.randomBytes(12);plain=Buffer.concat([Buffer.from(tag+"\n"),raw]);const enc=crypto.createCipheriv("aes-256-gcm",key,nonce);enc.setAAD(aad);const encrypted=Buffer.concat([enc.update(plain),enc.final()]),bytes=Buffer.concat([head,wrapped,nonce,enc.getAuthTag(),encrypted]);need(bytes.length<=MAXFILE);current();tmp=path.join(d,"."+id+"."+crypto.randomBytes(16).toString("hex")+".tmp");fd=fs.openSync(tmp,"wx",0o600);fs.writeFileSync(fd,bytes);fs.fsyncSync(fd);fs.closeSync(fd);fd=undefined;current();if(files.length>=MAXFILES&&!files.some(x=>x.p===file)){const victim=files.sort((a,b)=>a.time-b.time||a.p.localeCompare(b.p))[0].p;exactFile(victim);fs.unlinkSync(victim);}if(fs.existsSync(file))exactFile(file);fs.renameSync(tmp,file);tmp=undefined;try{current();}catch(e){remove();throw e;}}catch{}finally{if(fd!==undefined)fs.closeSync(fd);if(tmp&&fs.existsSync(tmp)){exactFile(tmp);fs.unlinkSync(tmp);}key?.fill(0);plain?.fill(0);}}
 return {read,write,remove};
}
async function bounded(r,max){need(r.body);const reader=r.body.getReader(),chunks=[];let size=0;try{for(;;){const {done,value}=await reader.read();if(done)break;size+=value.byteLength;need(size<=max);chunks.push(Buffer.from(value));}return Buffer.concat(chunks);} finally{await reader.cancel().catch(()=>{});reader.releaseLock();}}
async function empty(r){if(!r.body)return true;const reader=r.body.getReader();try{const p=await reader.read();return p.done===true&&(p.value===undefined||p.value.byteLength===0);}finally{await reader.cancel().catch(()=>{});reader.releaseLock();}}
function binding(b){need(b&&uuid(b.profileId)&&uuid(b.tabId)&&num(b.documentGeneration)&&num(b.serverEpoch)&&b.session&&(b.accountHint===undefined||pos(b.accountHint))&&Object.hasOwn(routes,b.lane));const o=new URL(b.origin),u=new URL(b.frameURL);need(o.origin===b.origin&&o.protocol==="https:"&&o.port!=="0"&&!o.hostname.endsWith(".")&&u.origin===o.origin&&u.pathname==="/"&&!u.hash&&!u.searchParams.has("service")&&!u.searchParams.has("returnService"));return {...b,route:routes[b.lane]};}
function createPersonalPageBroker({privateRoot,safeStorage,capture,fetcher=fetch,onSessionDenied=()=>{}}){
 let gen=0;return Object.freeze({cancel(){gen++;},async read(){let cookie,s,prior;const g=++gen;
 try{const b=binding(capture()),current=()=>{const next=binding(capture());need(g===gen&&Object.keys(b).every(k=>b[k]===next[k]));};const check=async()=>{current();const c=await getSessionCookie(b.session,b.origin);current();need(c&&c.value===cookie?.value);};
 cookie=await getSessionCookie(b.session,b.origin);current();if(!cookie){onSessionDenied();return;}
 async function get(route,account,tag){await check();const r=await fetcher(b.origin+route,{method:"GET",headers:{Cookie:"__Host-phara_session="+cookie.value,...(account?{"X-Phara-Account":String(account)}:{}),...(route!=="/api/auth/session"?{"X-Phara-Personal-Page-Cache":"1"}:{}),...(tag?{"If-None-Match":tag}:{}),Accept:"application/json","Cache-Control":"no-store","Accept-Encoding":"identity"},credentials:"omit",redirect:"error",cache:"no-store",signal:AbortSignal.timeout(10000)});try{await check();return r;}catch(e){await r.body?.cancel().catch(()=>{});throw e;}}
 async function session(){const r=await get("/api/auth/session");if(r.status!==200){await r.body?.cancel().catch(()=>{});if([401,403].includes(r.status))onSessionDenied();throw Error("cache-session");}const out=JSON.parse(await bounded(r,128*1024));await check();need(pos(out.accountId)&&uuid(out.serverScope)&&(b.accountHint===undefined||out.accountId===b.accountHint));return out;}
 const identity=await session();current();try{s=store(privateRoot,safeStorage,b,identity.serverScope,identity.accountId);prior=s.read();}catch{}
 const r=await get(b.route,identity.accountId,prior?.tag);let raw,source,tag=r.headers.get("etag");if(r.status===304){need(prior&&tag===prior.tag&&r.headers.get("cache-control")==="no-store"&&await empty(r));raw=prior.raw;source="live-304";}else if(r.status===200){const wire=await bounded(r,MAX+1);raw=wire[wire.length-1]===10?wire.subarray(0,-1):wire;source="live-200";if(!TAG.test(tag??"")||exactTag(raw,b,identity.accountId)!==tag||wire[wire.length-1]!==10||r.headers.get("cache-control")!=="no-store"){s?.remove();return undefined;}}else{await r.body?.cancel().catch(()=>{});if([401,403,404].includes(r.status)){s?.remove();if(r.status===401)onSessionDenied();}return;}
 const page=parse(raw,b),final=await session();need(final.accountId===identity.accountId&&final.serverScope===identity.serverScope);await check();if(source==="live-200"&&TAG.test(tag??"")&&r.headers.get("cache-control")==="no-store")s?.write(tag,raw,current);else if(source==="live-200")s?.remove();await check();return {page,route:b.route,accountId:identity.accountId,serverScope:identity.serverScope,source};
 }catch{return undefined;}finally{prior?.raw.fill(0);}
 }});
}
function capturePersonalPage({event,guest,activeEntry,profile,epoch,validated,closing,lane}){
 const assigned=guest(event),server=assigned.server,contents=assigned.view.webContents;
 return ()=>{const e=guest(event);need(e===assigned&&e.server===server&&e===activeEntry()&&!closing()&&validated(server)&&!e.error&&!contents.isDestroyed());const session=profile(server);need(contents.session===session);const c=e.context;need(!c?.service||c.service==="workspace");return binding({origin:server.origin,profileId:server.profileId,tabId:e.tab.id,accountHint:c?.signedIn===true?c.accountId:undefined,documentGeneration:e.documentGeneration,serverEpoch:epoch(server),frameURL:contents.mainFrame.url,session,lane});};
}
module.exports={createPersonalPageBroker,capturePersonalPage,purgePersonalPage,parse};
