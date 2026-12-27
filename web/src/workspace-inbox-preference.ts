import {localAccountScope} from "./appearance-model.js";
// This affects the next inbox opening, not notification delivery/read state.
export function inboxDefaultKey(origin:string,accountId?:number){const scope=localAccountScope(origin,accountId);return scope?`phara:workspace-inbox-default:v1:${scope}`:undefined;}
export function readInboxDefault(storage:Pick<Storage,"getItem">,key:string){try{return storage.getItem(key)==="unread";}catch{return false;}}
export function inboxFilterOnOpen(signedIn:boolean,wasVisible:boolean,current:boolean,defaultUnread:boolean){return signedIn?(wasVisible?current:defaultUnread):false;}
export function setupWorkspaceInboxPreference(section:HTMLElement,onDefault:(unread:boolean)=>void=()=>{}){
 const control=section.querySelector<HTMLInputElement>("#workspace-inbox-unread-default")!,status=section.querySelector<HTMLElement>("#workspace-inbox-default-status")!,reset=section.querySelector<HTMLButtonElement>("#workspace-inbox-default-reset")!;
 let key:string|undefined,value=false;
 function read(){if(!key)return false;try{return readInboxDefault(localStorage,key);}catch{return false;}}
 function paint(){control.checked=value;control.disabled=reset.disabled=!key;onDefault(value);}
 function save(next:boolean){if(!key)return;value=next;paint();try{if(value)localStorage.setItem(key,"unread");else localStorage.removeItem(key);status.textContent="Настройка сохранена на этом устройстве.";}catch{status.textContent="Настройка изменена только временно. Не удалось сохранить."}}
 window.addEventListener("storage",event=>{if(!key||(event.key!==key&&event.key!==null))return;try{if(event.storageArea!==localStorage)return;}catch{return;}value=read();status.textContent="";paint();});
 control.addEventListener("change",()=>save(control.checked));reset.addEventListener("click",()=>save(false));
 return{show(accountId?:number){const next=inboxDefaultKey(location.origin,accountId);if(next===key&&key)return;key=next;value=read();status.textContent="";paint();},open(){paint();},clear(){key=undefined;value=false;status.textContent="";paint();}};
}
