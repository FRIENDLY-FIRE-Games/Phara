import {accentStorageKey,defaultAccentColor,isAccentColor,readAccentColor,type AccentColor} from "./appearance-model.js";
export function setupAccentColorSettings(section:HTMLElement){
 const control=section.querySelector<HTMLSelectElement>("#accent-color")!,status=section.querySelector<HTMLElement>("#accent-status")!,reset=section.querySelector<HTMLButtonElement>("#accent-reset")!;
 let key:string|undefined,value:AccentColor=defaultAccentColor;
 function read(){if(!key)return defaultAccentColor;try{return readAccentColor(localStorage,key);}catch{return defaultAccentColor;}}
 function paint(){if(key&&value!==defaultAccentColor)document.documentElement.dataset.accentColor=value;else document.documentElement.removeAttribute("data-accent-color");control.value=value;control.disabled=reset.disabled=!key;}
 function save(next:AccentColor,resetting=false){if(!key)return;value=next;paint();try{if(value===defaultAccentColor)localStorage.removeItem(key);else localStorage.setItem(key,value);status.textContent=resetting?"Восстановлен цвет Phara.":"Сохранено на этом устройстве.";}catch{status.textContent="Акцентный цвет изменён до закрытия страницы. Не удалось сохранить.";}}
 window.addEventListener("storage",event=>{if(!key||(event.key!==key&&event.key!==null))return;try{if(event.storageArea!==localStorage)return;}catch{return;}value=read();status.textContent="";paint();});control.addEventListener("change",()=>{if(isAccentColor(control.value))save(control.value);});reset.addEventListener("click",()=>save(defaultAccentColor,true));
 return{show(accountId?:number){const next=accentStorageKey(location.origin,accountId);if(next===key&&key)return;key=next;value=read();status.textContent="";paint();},open(){paint();},reload(){value=read();status.textContent="";paint();},clear(){key=undefined;value=defaultAccentColor;status.textContent="";paint();}};
}
