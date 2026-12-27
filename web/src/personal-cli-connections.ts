export type PersonalCLIConnection={id:number;createdAt:string;expiresAt?:string};
export function parsePersonalConnections(raw:unknown):PersonalCLIConnection[]|undefined{
 if(!Array.isArray(raw)||raw.length>10000)return;
 const ids=new Set<number>(),result:PersonalCLIConnection[]=[];
 for(const row of raw){if(!row||typeof row!=="object"||!Number.isSafeInteger(row.id)||row.id<=0||ids.has(row.id)||typeof row.createdAt!=="string"||!Number.isFinite(Date.parse(row.createdAt))||(row.expiresAt!==undefined&&(typeof row.expiresAt!=="string"||!Number.isFinite(Date.parse(row.expiresAt)))))return;ids.add(row.id);result.push({id:row.id,createdAt:row.createdAt,expiresAt:row.expiresAt});}
 return result;
}
const route="/api/auth/cli/connections";
/** Exact current verified account, fixed route, no bearer/token handling. */
export function personalCLIRequest(actor:number,signal:AbortSignal,id?:number){
 if(!Number.isSafeInteger(actor)||actor<1||(id!==undefined&&(!Number.isSafeInteger(id)||id<1)))throw Error("invalid account or connection");
 return fetch(route+(id===undefined?"":"/"+id),{method:id===undefined?"GET":"DELETE",headers:{"X-Phara-Account":String(actor)},credentials:"same-origin",cache:"no-store",redirect:"error",signal:AbortSignal.any([signal,AbortSignal.timeout(10000)])});
}
export function setupPersonalCLIConnections(section:HTMLElement,account:()=>number|undefined,onAuthLost:()=>void){
 const details=section.querySelector<HTMLDetailsElement>("#cli-connections")!,list=section.querySelector<HTMLUListElement>("#cli-connection-list")!,status=section.querySelector<HTMLElement>("#cli-connections-status")!,refresh=section.querySelector<HTMLButtonElement>("#cli-connections-refresh")!;
 let owner:number|undefined,request:AbortController|undefined,rows:PersonalCLIConnection[]=[],confirmID:number|undefined;
 const button=(label:string,action:()=>void)=>{const b=document.createElement("button");b.type="button";b.textContent=label;b.className="button-quiet";b.disabled=!!request;b.addEventListener("click",action);return b;};
 function paint(focus?:number){list.replaceChildren();refresh.disabled=!!request;for(const entry of rows){const row=document.createElement("li");row.dataset.connectionId=String(entry.id);const text=document.createElement("p");text.textContent=`Подключение №${entry.id} · ${new Date(entry.createdAt).toLocaleString("ru")}${entry.expiresAt?" · Истекает "+new Date(entry.expiresAt).toLocaleString("ru"):""}`;row.append(text);if(confirmID===entry.id){const note=document.createElement("p");note.textContent="Отозвать это подключение? Текущий токен CLI перестанет работать.";const yes=button("Подтвердить отзыв",()=>void run(entry.id));yes.dataset.confirmRevoke="true";const no=button("Отмена",()=>{confirmID=undefined;paint(entry.id);});row.append(note,yes,no);}else row.append(button("Отозвать подключение",()=>{confirmID=entry.id;paint(entry.id);}));list.append(row);if(focus===entry.id)row.querySelector<HTMLButtonElement>("button")?.focus();}}
 function cancel(){if(confirmID===undefined)return;confirmID=undefined;paint();}
 function clear(close=true){if(close)details.open=false;request?.abort();request=undefined;owner=undefined;rows=[];confirmID=undefined;status.textContent="";paint();}
 async function run(revoke?:number){const actor=account();if(!actor)return clear();if(request)return;if(owner!==actor){clear(false);owner=actor;}if(revoke!==undefined&&(confirmID!==revoke||!rows.some(r=>r.id===revoke)))return;const abort=new AbortController();request=abort;confirmID=undefined;const live=()=>request===abort&&owner===actor&&account()===actor&&!abort.signal.aborted;status.textContent=revoke===undefined?"Загрузка…":"Отзыв подключения…";paint();
  async function read(id?:number){const response=await personalCLIRequest(actor!,abort.signal,id);if(!live())throw Error("stale");if(response.status===401){onAuthLost();throw Error("auth");}if(!response.ok)throw Error("request");return response.json();}
  try{if(revoke!==undefined){const result=await read(revoke);if(result?.revoked!==true)throw Error("revoke");if(!live())return;}const actual=parsePersonalConnections(await read());if(!live())return;if(!actual||(revoke!==undefined&&actual.some(r=>r.id===revoke)))throw Error("invalid");rows=actual;status.textContent=rows.length?(revoke===undefined?"Подключения загружены.":"Подключение отозвано."):"Активных подключений нет.";}
  catch{if(live()){rows=[];status.textContent="Не удалось подтвердить состояние подключений. Обновите список.";}}
  finally{if(request===abort){request=undefined;paint();if(revoke!==undefined&&details.open&&!section.hidden)refresh.focus();}}
 }
 details.addEventListener("toggle",()=>{if(details.open)void run();else cancel();});refresh.addEventListener("click",()=>void run());
 return {open(){details.open=true;void run();},refreshIfOpen(){if(details.open)void run();},cancel,clear};
}
