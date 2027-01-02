/** Correlates only the native fixed board-page read. No caller path, scope or cookie. */
export type AndroidTaskPagePort={postMessage(message:string):void;onmessage:((event:{data:unknown})=>void)|null};
export type AndroidTaskPageResult<T>={page:T;source:"live-200"|"live-304";serverScope:string};
type HostWindow=Window&{pharaTaskPageAndroid?:AndroidTaskPagePort};
export function androidTaskPagePort():AndroidTaskPagePort|undefined{return (window as HostWindow).pharaTaskPageAndroid;}
export async function readAndroidTaskPage<T>(port:AndroidTaskPagePort,signal?:AbortSignal,timeout=5000):Promise<AndroidTaskPageResult<T>|undefined>{
 if(signal?.aborted||port.onmessage)return undefined;
 const id=crypto.randomUUID();
 return new Promise(resolve=>{
  let finished=false,timer:ReturnType<typeof setTimeout>;
  const complete=(result?:AndroidTaskPageResult<T>)=>{
   if(finished)return;finished=true;clearTimeout(timer);signal?.removeEventListener("abort",abort);
   if(port.onmessage===message)port.onmessage=null;resolve(result);
  };
  const abort=()=>complete();
  const message=(event:{data:unknown})=>{
   try{
    if(typeof event.data!=="string"||event.data.length>2*1024*1024)return;
    const r=JSON.parse(event.data);
    if(!r||r.id!==id)return;
    if(r.action!=="taskPageResult"||!r.page||typeof r.page!=="object"||Array.isArray(r.page)||typeof r.reused!=="boolean"||
       typeof r.serverScope!=="string"||!/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(r.serverScope))return complete();
    complete({page:r.page as T,source:r.reused?"live-304":"live-200",serverScope:r.serverScope});
   }catch{complete();}
  };
  timer=setTimeout(abort,timeout);signal?.addEventListener("abort",abort,{once:true});port.onmessage=message;
  try{port.postMessage(JSON.stringify({action:"read",id}));}catch{complete();}
 });
}
