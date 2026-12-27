import {chatPreferenceIdentity,enterPreferenceKey,observeEnterPreference,writeEnterPreference,currentEnterPreference} from "./chat-enter-preference.js";
type Owner={accountId:number;epoch:number};
// Only the existing authenticated Messenger session capability can bind this
// setting. Workspace resolves it lazily; Messenger can use its verified DTO.
export function setupChatPreferences(section:HTMLElement,owner:()=>Owner|undefined,resolve:(signal:AbortSignal,accountId:number)=>Promise<unknown>){
 const enter=section.querySelector<HTMLInputElement>("#chat-enter-send")!,reset=section.querySelector<HTMLButtonElement>("#chat-enter-reset")!,status=section.querySelector<HTMLElement>("#chat-enter-status")!;
 let key:string|undefined,request:AbortController|undefined,unsubscribe:(()=>void)|undefined,boundOwner:Owner|undefined;
 const live=(a:Owner)=>{const current=owner();return current?.accountId===a.accountId&&current.epoch===a.epoch;};
 function clear(){request?.abort();request=undefined;unsubscribe?.();unsubscribe=undefined;key=undefined;boundOwner=undefined;enter.checked=true;enter.disabled=reset.disabled=true;status.textContent="";}
 async function open(){clear();const a=owner();if(!a){status.textContent="Войдите в аккаунт.";return;}const controller=new AbortController();request=controller;status.textContent="Проверяем доступность чата…";try{const result=await resolve(controller.signal,a.accountId);if(controller.signal.aborted||request!==controller||!live(a))return;const identity=chatPreferenceIdentity(result,a.accountId);const storageKey=enterPreferenceKey(identity);if(!storageKey)throw Error("chat-unavailable");key=storageKey;boundOwner=a;unsubscribe=observeEnterPreference(key,value=>{if(key===storageKey&&live(a))enter.checked=value;});enter.disabled=reset.disabled=false;status.textContent="Хранится на этом устройстве.";}catch{if(request===controller&&live(a)&&!controller.signal.aborted)status.textContent="Настройки чата недоступны на этом сервере.";}finally{if(request===controller)request=undefined;}}
 function save(value?:boolean){if(!key||!boundOwner||!live(boundOwner))return clear();const saved=writeEnterPreference(key,value);enter.checked=currentEnterPreference(key);status.textContent=saved?(value===undefined?"Восстановлена настройка по умолчанию.":"Сохранено на этом устройстве."):"Не удалось сохранить настройку на этом устройстве.";}
 enter.addEventListener("change",()=>save(enter.checked));reset.addEventListener("click",()=>save());clear();return {open,clear};
}
