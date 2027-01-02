/** Three separate zero-input native selectors. No summary, paging or arbitrary URL. */
export type AndroidPersonalPagePort={postMessage(message:string):void;onmessage:((event:{data:unknown})=>void)|null};
type Host=Window&{pharaWorkspaceNavigationAndroid?:AndroidPersonalPagePort;pharaWorkspaceInboxAndroid?:AndroidPersonalPagePort;pharaWorkspaceUnreadInboxAndroid?:AndroidPersonalPagePort};
export function androidPersonalPagePort(route:string):AndroidPersonalPagePort|undefined{
 const w=window as Host;
 switch(route){case "/api/auth/navigation":return w.pharaWorkspaceNavigationAndroid;case "/api/content-notifications":return w.pharaWorkspaceInboxAndroid;case "/api/content-notifications?unread=1":return w.pharaWorkspaceUnreadInboxAndroid;default:return undefined;}
}
export async function readAndroidPersonalPage(port:AndroidPersonalPagePort,route:string,signal?:AbortSignal,timeout=5000):Promise<unknown>{
 if(signal?.aborted||port.onmessage||!["/api/auth/navigation","/api/content-notifications","/api/content-notifications?unread=1"].includes(route))return undefined;
 const id=crypto.randomUUID();
 return new Promise(resolve=>{
  let finished=false,timer:ReturnType<typeof setTimeout>;
  const complete=(result?:unknown)=>{if(finished)return;finished=true;clearTimeout(timer);signal?.removeEventListener("abort",abort);if(port.onmessage===message)port.onmessage=null;resolve(result);};
  const abort=()=>complete();
  const message=(event:{data:unknown})=>{try{
   if(typeof event.data!=="string"||event.data.length>2*1024*1024)return;
   const r=JSON.parse(event.data);if(!r||r.id!==id)return;
   if(r.action!=="workspacePersonalPageResult"||r.route!==route||!r.page||typeof r.page!=="object"||Array.isArray(r.page)||!["live-200","live-304"].includes(r.source)||
      typeof r.serverScope!=="string"||!Number.isSafeInteger(r.accountId)||r.accountId<=0)return complete();
   complete({source:r.source,page:r.page,accountId:r.accountId,serverScope:r.serverScope,route:r.route});
  }catch{complete();}};
  timer=setTimeout(abort,timeout);signal?.addEventListener("abort",abort,{once:true});port.onmessage=message;
  try{port.postMessage(JSON.stringify({action:"read",id}));}catch{complete();}
 });
}
