/** Android's WebView exposes origin-only PermissionRequest, not trusted frame/gesture. No guest media. */
export interface AndroidVoicePort {postMessage:(data:string)=>void;onmessage:((event:MessageEvent<string>)=>void)|null}
export function isAndroidVoiceHost(userAgent:string,host:{pharaVoiceAndroid?:unknown;pharaShellAndroid?:unknown;pharaAndroid?:unknown}){
 return Boolean(host.pharaVoiceAndroid||host.pharaShellAndroid||host.pharaAndroid||/Android.*(?:; wv\)|Version\/4\.0)/i.test(userAgent));
}
/** Active receive-only web call leaves on Android background/tab/server/revoke. No permission prompts. */
export function attachAndroidVoiceLifecycle(port:AndroidVoicePort|undefined,visibility:Pick<Document,"hidden"|"addEventListener"|"removeEventListener">,revoke:()=>void,timeoutMs=2500){
 let stopped=false,settled=false,resolveReady:(ready:boolean)=>void=()=>{};const ready=new Promise<boolean>(resolve=>{resolveReady=resolve;});const id=crypto.randomUUID();let timer:ReturnType<typeof setTimeout>|undefined;
 const finish=(value:boolean)=>{if(settled)return;settled=true;clearTimeout(timer);resolveReady(value);};const end=()=>{finish(false);if(!stopped){stopped=true;revoke();}};
 const onVisibility=()=>{if(visibility.hidden)end();};
 const handler=(event:MessageEvent<string>)=>{if(typeof event.data!=="string"||event.data.length>256)return;try{const message=JSON.parse(event.data),keys=Object.keys(message).sort().join(",");if(keys==="action"&&message.action==="revoked")end();else if(keys==="action,background,camera,id,microphone,screen"&&message.action==="availability"&&message.id===id)finish(message.microphone===false&&message.camera===false&&message.screen===false&&message.background===false);}catch{/* Unrecognized native message. */}};
 visibility.addEventListener("visibilitychange",onVisibility);
 if(port){port.onmessage=handler;timer=setTimeout(()=>finish(false),timeoutMs);try{port.postMessage(JSON.stringify({action:"availability",id}));}catch{finish(false);}}else finish(false);
 onVisibility();return {ready,dispose:()=>{finish(false);stopped=true;visibility.removeEventListener("visibilitychange",onVisibility);if(port?.onmessage===handler)port.onmessage=null;}};
}
