import {effectiveReducedMotion,motionStorageKey,readReducedMotion} from "./appearance-model.js";
// An optional local reduction can never override the OS accessibility choice.
// Signed-out screens retain the existing CSS prefers-reduced-motion fallback.
export function setupReducedMotionSettings(section:HTMLElement){
 const control=section.querySelector<HTMLInputElement>("#motion-reduced")!,status=section.querySelector<HTMLElement>("#motion-status")!,effective=section.querySelector<HTMLElement>("#motion-effective")!,reset=section.querySelector<HTMLButtonElement>("#motion-reset")!;
 const media=window.matchMedia("(prefers-reduced-motion: reduce)");let key:string|undefined,reduced=false;
 function read(){if(!key)return false;try{return readReducedMotion(localStorage,key);}catch{return false;}}
 function paint(){const active=effectiveReducedMotion(reduced,media.matches);if(key&&active)document.documentElement.dataset.motion="reduced";else document.documentElement.removeAttribute("data-motion");control.checked=reduced;control.disabled=reset.disabled=!key;effective.textContent=!key?"":media.matches?"Движение сокращено системной настройкой.":reduced?"Декоративные анимации сокращены.":"Используется системная настройка анимаций.";}
 media.addEventListener("change",()=>{if(key)paint();});window.addEventListener("storage",event=>{if(!key||(event.key!==key&&event.key!==null))return;try{if(event.storageArea!==localStorage)return;}catch{return;}reduced=read();status.textContent="";paint();});
 function save(value:boolean,resetting=false){if(!key)return;reduced=value;paint();try{if(value)localStorage.setItem(key,"reduced");else localStorage.removeItem(key);status.textContent=resetting?"Восстановлена системная настройка анимаций.":"Сохранено на этом устройстве.";}catch{status.textContent="Настройка изменена до закрытия страницы. Не удалось сохранить.";}}
 control.addEventListener("change",()=>save(control.checked));reset.addEventListener("click",()=>save(false,true));
 return{show(accountId?:number){const next=motionStorageKey(location.origin,accountId);if(next===key&&key)return;key=next;reduced=read();status.textContent="";paint();},open(){paint();},reload(){reduced=read();status.textContent="";paint();},clear(){key=undefined;reduced=false;status.textContent="";paint();}};
}
