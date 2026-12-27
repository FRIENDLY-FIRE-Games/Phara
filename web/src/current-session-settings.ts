export type CurrentSession={accountId:number;asOf:string;expiresAt:string};
export function parseCurrentSession(raw:unknown,actor:number):CurrentSession|undefined{
 if(!Number.isSafeInteger(actor)||actor<1||!raw||typeof raw!=="object")return;
 const row=raw as Record<string,unknown>;if(Object.keys(row).length!==3||row.accountId!==actor||typeof row.asOf!=="string"||typeof row.expiresAt!=="string")return;
 const asOf=Date.parse(row.asOf),expiry=Date.parse(row.expiresAt);if(!Number.isFinite(asOf)||!Number.isFinite(expiry)||expiry<=asOf)return;
 return {accountId:actor,asOf:row.asOf,expiresAt:row.expiresAt};
}
export function setupCurrentSessionSettings(host:HTMLElement,account:()=>number|undefined,onAuthLost:()=>void){
 const refresh=host.querySelector<HTMLButtonElement>("#current-session-refresh")!,status=host.querySelector<HTMLElement>("#current-session-status")!,details=host.querySelector<HTMLElement>("#current-session-details")!,asOf=host.querySelector<HTMLTimeElement>("#current-session-asof")!,expiry=host.querySelector<HTMLTimeElement>("#current-session-expiry")!;
 let job:AbortController|undefined;
 const clear=()=>{job?.abort();job=undefined;details.hidden=true;asOf.textContent=expiry.textContent="";asOf.removeAttribute("datetime");expiry.removeAttribute("datetime");status.textContent="";refresh.disabled=true;};
 async function open(){clear();const actor=account();if(!actor)return;const request=new AbortController();job=request;const live=()=>job===request&&!request.signal.aborted&&account()===actor;status.textContent="Проверка текущего сеанса…";
  try{const response=await fetch("/api/auth/personal/current-session",{method:"GET",headers:{"X-Phara-Account":String(actor)},credentials:"same-origin",cache:"no-store",redirect:"error",signal:AbortSignal.any([request.signal,AbortSignal.timeout(10000)])});if(!live())return;if(response.status===401){onAuthLost();throw Error("unauthorized");}if(!response.ok)throw Error("unavailable");const actual=parseCurrentSession(await response.json(),actor);if(!live())return;if(!actual)throw Error("invalid results");asOf.dateTime=actual.asOf;expiry.dateTime=actual.expiresAt;asOf.textContent=new Date(actual.asOf).toLocaleString("ru");expiry.textContent=new Date(actual.expiresAt).toLocaleString("ru");details.hidden=false;status.textContent="";}catch{if(live())status.textContent="Не удалось подтвердить срок текущего сеанса.";}finally{if(live()){job=undefined;refresh.disabled=false;}}
 }
 refresh.onclick=()=>void open();return {open:()=>void open(),clear};
}
