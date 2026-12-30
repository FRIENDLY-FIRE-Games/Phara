const {getSessionCookie}=require("./update-source.cjs");
const {jsonResponse}=require("./release.cjs");
const paths={workspace:"/api/content-notifications?summary=1",messenger:"/api/messenger/v1/unread/summary"};
const validAccount=id=>Number.isSafeInteger(id)&&id>0;
const serviceOf=context=>!context?.signedIn||!validAccount(context.accountId)||(context.service==="launcher"||context.service==="system-console")?null:context.service==="messenger"?"messenger":"workspace";
const badgeKey=(serverId,epoch,accountId,service)=>validAccount(accountId)&&Object.hasOwn(paths,service)?JSON.stringify([serverId,epoch,accountId,service]):null;
function parseCount(data,service,accountId){
  if(!data||!Number.isSafeInteger(data.unread)||data.unread<0)return null;
  if(service==="messenger"&&(data.accountId!==accountId||data.serviceId!=="messenger"||typeof data.serverScope!=="string"||data.serverScope==="00000000-0000-0000-0000-000000000000"||!/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(data.serverScope)))return null;
  return data.unread;
}
async function fetchUnread({session,origin,accountId,service},fetcher=fetch){
  if(!validAccount(accountId)||!Object.hasOwn(paths,service))return null;
  try{
    const base=new URL(origin);if(base.protocol!=="https:"||base.origin!==origin)return null;
    const cookie=await getSessionCookie(session,origin);if(!cookie)return -1;
    const response=await fetcher(origin+paths[service],{method:"GET",headers:{Cookie:`__Host-phara_session=${cookie.value}`,"X-Phara-Account":String(accountId),"Cache-Control":"no-store","Accept-Encoding":"identity"},credentials:"omit",redirect:"error",cache:"no-store",signal:AbortSignal.timeout(10000)});
    if(response.status===401||response.status===403)return -1;
    if(!response.ok)return null;
    const count=parseCount(await jsonResponse(response),service,accountId);
    return (await getSessionCookie(session,origin))?.value===cookie.value?(count===null?-1:count):-1;
  }catch{return null;}
}
// A stable authorized key outlives ordinary tab selection. Preserve the original
// timestamp on transient failure; only a verified receipt refreshes it. Removed
// scopes and invalidation make old in-flight responses unusable, including ABA.
class UnreadBadges {
  constructor(load,changed,now=Date.now){this.load=load;this.changed=changed;this.now=now;this.scopes=new Map();this.values=new Map();this.pending=new Map();this.retry=new Set();this.expiryTimer=null;}
  sync(scopes){
    const next=new Map(),added=[];for(const scope of scopes){if(next.has(scope.key))continue;const existing=this.scopes.get(scope.key);next.set(scope.key,existing??{...scope});if(!existing)added.push(scope.key);}
    for(const key of this.scopes.keys())if(!next.has(key)){this.values.delete(key);this.retry.delete(key);}
    this.scopes=next;this.scheduleExpiry();void this.poll(added);
  }
  invalidate(repoll=true){this.scopes=new Map([...this.scopes].map(([key,scope])=>[key,{...scope}]));this.values.clear();this.retry.clear();this.scheduleExpiry();if(repoll)void this.poll();}
  count(key){const value=this.scopes.has(key)&&this.values.get(key);return value&&this.now()-value.at<=35000?value.count:0;}
  scheduleExpiry(){
    clearTimeout(this.expiryTimer);this.expiryTimer=null;
    const deadlines=[...this.values.values()].filter(value=>value.count>0).map(value=>value.at+35001);if(!deadlines.length)return;
    this.expiryTimer=setTimeout(()=>{let changed=false;for(const [key,value] of this.values)if(this.now()-value.at>35000){this.values.delete(key);changed||=value.count>0;}if(changed)this.changed();this.scheduleExpiry();},Math.max(1,Math.min(...deadlines)-this.now()));this.expiryTimer.unref?.();
  }
  async poll(keys=[...this.scopes.keys()]){
    await Promise.all(keys.map(async key=>{
      const scope=this.scopes.get(key);if(!scope)return;if(this.pending.has(key)){if(this.pending.get(key)!==scope)this.retry.add(key);return;}this.pending.set(key,scope);
      try{
        const result=await Promise.resolve().then(()=>this.load(scope)).catch(()=>null);
        if(this.scopes.get(key)!==scope)return;
        const before=this.count(key);
        if(result===-1){const visible=[...this.scopes.keys()].some(key=>this.count(key)>0);this.invalidate(false);if(visible)this.changed();return;}
        if(Number.isSafeInteger(result)&&result>=0){this.values.set(key,{count:result,at:this.now()});this.scheduleExpiry();}
        if(before!==this.count(key))this.changed();
      }finally{this.pending.delete(key);if(this.retry.delete(key)&&this.scopes.has(key))void this.poll([key]);}
    }));
  }
}
module.exports={UnreadBadges,badgeKey,serviceOf,fetchUnread,parseCount};
