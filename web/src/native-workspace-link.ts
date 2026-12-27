// A copied link is user input, not a credential or a trusted native tab ID.
const positive = (value:string|null) => value!==null&&/^[1-9]\d{0,15}$/.test(value)&&Number.isSafeInteger(Number(value));
const uuid = (value:string|null) => value!==null&&/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(value);
export function nativeWorkspaceLink(raw:string,origin:string,nativeInstance:string|null):string|undefined {
  if(raw.length>2048||!/^https:\/\//.test(raw)||/[\s\\\u0000-\u001f\u007f]/u.test(raw))return;
  try {
    const url=new URL(raw);if(url.origin!==origin||url.protocol!=="https:"||url.username||url.password||url.hash)return;
    const q=url.searchParams,keys=[...q.keys()];if(keys.length!==new Set(keys).size)return;
    const route=new URL(url.pathname,origin);
    if(url.pathname==="/"){
      if(!positive(q.get("space"))||keys.some(k=>!["space","document","mention","version","revision"].includes(k)))return;
      if(q.has("document")&&!positive(q.get("document")))return;
      if(["mention","version","revision"].some(k=>q.has(k))&&(!positive(q.get("document"))||!positive(q.get("mention"))||!positive(q.get("version"))||q.has("revision")&&!positive(q.get("revision"))))return;
      for(const key of ["space","document","mention","version","revision"])if(q.has(key))route.searchParams.set(key,q.get(key)!);
    }else if(url.pathname==="/messenger/"){
      if(!uuid(q.get("channel"))||keys.some(k=>k!=="channel"&&k!=="message")||q.has("message")&&!uuid(q.get("message")))return;route.searchParams.set("channel",q.get("channel")!);if(q.has("message"))route.searchParams.set("message",q.get("message")!);
    }else return;
    if(uuid(nativeInstance))route.searchParams.set("nativeInstance",nativeInstance!);
    return route.pathname+route.search;
  }catch{return;}
}
