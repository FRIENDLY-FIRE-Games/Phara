/** Correlates only the native fixed selected library/page read. No caller path, scope or cookie. */
export type AndroidLibraryPagePort={postMessage(message:string):void;onmessage:((event:{data:unknown})=>void)|null};
export type AndroidLibraryPageResult<T>={page:T;source:"live-200"|"live-304";serverScope:string;route:string};
type HostWindow=Window&{pharaLibraryPageAndroid?:AndroidLibraryPagePort};
export function androidLibraryPagePort():AndroidLibraryPagePort|undefined{return (window as HostWindow).pharaLibraryPageAndroid;}
export async function readAndroidLibraryPage<T>(port:AndroidLibraryPagePort,action:"read"|"readTree"|"readEditable"|"readBoard",signal?:AbortSignal,timeout=5000):Promise<AndroidLibraryPageResult<T>|undefined>{
 if(signal?.aborted||port.onmessage||!["read","readTree","readEditable","readBoard"].includes(action))return undefined;
 const id=crypto.randomUUID();
 return new Promise(resolve=>{
  let finished=false,timer:ReturnType<typeof setTimeout>;
  const complete=(result?:AndroidLibraryPageResult<T>)=>{
   if(finished)return;finished=true;clearTimeout(timer);signal?.removeEventListener("abort",abort);
   if(port.onmessage===message)port.onmessage=null;resolve(result);
  };
  const abort=()=>complete();
  const message=(event:{data:unknown})=>{
   try{
    if(typeof event.data!=="string"||event.data.length>2*1024*1024)return;
    const r=JSON.parse(event.data);
    if(!r||r.id!==id)return;
    if(r.action!=="libraryPageResult"||!r.page||typeof r.page!=="object"||Array.isArray(r.page)||typeof r.reused!=="boolean"||
       typeof r.route!=="string"||r.route.length>160||!/^\/api\/spaces\/[1-9][0-9]*\/(?:library(?:\?folder=[1-9][0-9]*)?|library\/tree\?kind=root|board\/cache-snapshot|documents\/[1-9][0-9]*(?:\/versions\/[1-9][0-9]*)?)$/.test(r.route)||typeof r.serverScope!=="string"||!/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(r.serverScope))return complete();
    if(action==="readBoard"&&!r.route.endsWith("/board/cache-snapshot")||action!=="readBoard"&&r.route.endsWith("/board/cache-snapshot")||action==="readTree"&&!r.route.endsWith("/library/tree?kind=root")||action==="readEditable"&&!/\/documents\/[1-9][0-9]*$/.test(r.route))return complete();
    complete({page:r.page as T,source:r.reused?"live-304":"live-200",serverScope:r.serverScope,route:r.route});
   }catch{complete();}
  };
  timer=setTimeout(abort,timeout);signal?.addEventListener("abort",abort,{once:true});port.onmessage=message;
  try{port.postMessage(JSON.stringify({action,id}));}catch{complete();}
 });
}
