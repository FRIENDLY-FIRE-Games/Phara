/** Correlates only the native fixed board-page read. No caller path, scope or cookie. */
export type AndroidTaskPagePort={postMessage(message:string):void;onmessage:((event:{data:unknown})=>void)|null};
export type AndroidTaskPageResult<T>={page:T;source:"live-200"|"live-304";serverScope:string};
export type AndroidTaskDetailResult<T>=AndroidTaskPageResult<T>&{admittedRole:"reader"|"editor"};
type HostWindow=Window&{pharaTaskPageAndroid?:AndroidTaskPagePort};
export function androidTaskPagePort():AndroidTaskPagePort|undefined{return (window as HostWindow).pharaTaskPageAndroid;}
export function readAndroidTaskPage<T>(port:AndroidTaskPagePort,signal?:AbortSignal,timeout=5000):Promise<AndroidTaskPageResult<T>|undefined>{return readTask<T>(port,undefined,signal,timeout);}
export async function readAndroidTaskDetail<T>(port:AndroidTaskPagePort,taskId:number,signal?:AbortSignal,timeout=5000):Promise<AndroidTaskDetailResult<T>|undefined>{if(!Number.isSafeInteger(taskId)||taskId<=0)return undefined;const r=await readTask<T>(port,taskId,signal,timeout);return r&&r.admittedRole?{page:r.page,source:r.source,serverScope:r.serverScope,admittedRole:r.admittedRole}:undefined;}
async function readTask<T>(port:AndroidTaskPagePort,taskId:number|undefined,signal?:AbortSignal,timeout=5000):Promise<(AndroidTaskPageResult<T>&{admittedRole?:"reader"|"editor"})|undefined>{
 if(signal?.aborted||port.onmessage)return undefined;
 const id=crypto.randomUUID();
 return new Promise(resolve=>{
  let finished=false,timer:ReturnType<typeof setTimeout>;
  const complete=(result?:(AndroidTaskPageResult<T>&{admittedRole?:"reader"|"editor"}))=>{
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
    if(taskId===undefined){if(r.taskId!==undefined&&r.taskId!==0)return complete();complete({page:r.page as T,source:r.reused?"live-304":"live-200",serverScope:r.serverScope});}else{if(r.taskId!==taskId||r.page.id!==taskId||r.admittedRole!=="reader"&&r.admittedRole!=="editor")return complete();complete({page:r.page as T,source:r.reused?"live-304":"live-200",serverScope:r.serverScope,admittedRole:r.admittedRole});}
   }catch{complete();}
  };
  timer=setTimeout(abort,timeout);signal?.addEventListener("abort",abort,{once:true});port.onmessage=message;
  try{port.postMessage(JSON.stringify(taskId===undefined?{action:"read",id}:{action:"readDetail",id,taskId}));}catch{complete();}
 });
}
