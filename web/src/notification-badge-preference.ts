import {localAccountScope} from "./appearance-model.js";
import {verifiedProfileDetailsScope} from "./profile-details-draft-api.js";
// Device-local visual preference only. The scope comes from the authenticated
// session, never settings input, query string, account email or cached route.
export function badgeVisibilityKey(origin:string,serverScope:unknown,accountId?:number){
 const local=localAccountScope(origin,accountId),scope=verifiedProfileDetailsScope(serverScope);
 return local&&scope?`phara:notification-badges:v1:${local}:${scope}`:undefined;
}
export function readBadgeVisibility(storage:Pick<Storage,"getItem">,key:string){try{return storage.getItem(key)!=="hidden";}catch{return true;}}
export function badgeHidden(unread:number,show:boolean){return !show||!Number.isSafeInteger(unread)||unread<=0;}
export function setupNotificationBadgePreference(section:HTMLElement,onVisibility:(show:boolean)=>void){
 const control=section.querySelector<HTMLInputElement>("#notification-badges-visible")!,status=section.querySelector<HTMLElement>("#notification-badges-status")!,reset=section.querySelector<HTMLButtonElement>("#notification-badges-reset")!;
 let key:string|undefined,value=true;
 function read(){if(!key)return true;try{return readBadgeVisibility(localStorage,key);}catch{return true;}}
 function paint(){control.checked=value;control.disabled=reset.disabled=!key;onVisibility(value);}
 function save(next:boolean){if(!key)return;value=next;paint();try{if(value)localStorage.removeItem(key);else localStorage.setItem(key,"hidden");status.textContent="Настройка сохранена на этом устройстве.";}catch{status.textContent="Настройка изменена только временно. Не удалось сохранить.";}}
 window.addEventListener("storage",event=>{if(!key||(event.key!==key&&event.key!==null))return;try{if(event.storageArea!==localStorage)return;}catch{return;}value=read();status.textContent="";paint();});
 control.addEventListener("change",()=>save(control.checked));reset.addEventListener("click",()=>save(true));
 return{show(accountId:number|undefined,serverScope:unknown){const next=badgeVisibilityKey(location.origin,serverScope,accountId);if(next===key&&key)return;key=next;value=read();status.textContent=key?"":"Настройка недоступна без подтверждённого сервера и аккаунта.";paint();},open(){paint();},clear(){key=undefined;value=true;status.textContent="";paint();}};
}
