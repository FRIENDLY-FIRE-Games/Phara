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
    const cookie=await getSessionCookie(session,origin);if(!cookie)return null;
    const response=await fetcher(origin+paths[service],{method:"GET",headers:{Cookie:`__Host-phara_session=${cookie.value}`,"X-Phara-Account":String(accountId),"Cache-Control":"no-store","Accept-Encoding":"identity"},credentials:"omit",redirect:"error",cache:"no-store",signal:AbortSignal.timeout(10000)});
    if(!response.ok)return null;
    const count=parseCount(await jsonResponse(response),service,accountId);
    return (await getSessionCookie(session,origin))?.value===cookie.value?count:null;
  }catch{return null;}
}
// One outstanding request per service scope, no persisted badge values. A scope
// change invalidates every old response; expiry also hides stalled results.
class UnreadBadges {
  constructor(load,changed,now=Date.now){this.load=load;this.changed=changed;this.now=now;this.scopes=new Map();this.values=new Map();this.generation=0;this.pending=false;}
  sync(scopes){const next=new Map(scopes.map(scope=>[scope.key,scope]));if(next.size===this.scopes.size&&[...next.keys()].every(key=>this.scopes.has(key)))return;this.scopes=next;this.invalidate();}
  invalidate(){this.generation++;this.values.clear();void this.poll();}
  count(key){const value=this.scopes.has(key)&&this.values.get(key);return value&&this.now()-value.at<=35000?value.count:0;}
  async poll(){if(this.pending||!this.scopes.size)return;this.pending=true;const generation=this.generation;
    try{const results=await Promise.all([...this.scopes].map(async([key,scope])=>[key,await Promise.resolve().then(()=>this.load(scope)).catch(()=>null)]));if(generation!==this.generation)return;
      let changed=false;for(const [key,count] of results){const old=this.values.get(key)?.count??0;const next=Number.isSafeInteger(count)&&count>=0?count:0;if(old!==next||this.count(key)!==next)changed=true;this.values.set(key,{count:next,at:this.now()});}if(changed)this.changed();
    }finally{this.pending=false;if(generation!==this.generation)void this.poll();}
  }
}
module.exports={UnreadBadges,badgeKey,serviceOf,fetchUnread,parseCount};
