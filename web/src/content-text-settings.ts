import {contentTextStorageKey,defaultContentTextSize,isContentTextSize,readContentTextSize,type ContentTextSize} from "./appearance-model.js";
export function setupContentTextSettings(section:HTMLElement){
 const control=section.querySelector<HTMLSelectElement>("#content-text-size")!,status=section.querySelector<HTMLElement>("#content-text-status")!,reset=section.querySelector<HTMLButtonElement>("#content-text-reset")!;
 let key:string|undefined,value:ContentTextSize=defaultContentTextSize;
 function read(){if(!key)return defaultContentTextSize;try{return readContentTextSize(localStorage,key);}catch{return defaultContentTextSize;}}
 function paint(){if(key&&value!==defaultContentTextSize)document.documentElement.dataset.contentTextSize=value;else document.documentElement.removeAttribute("data-content-text-size");control.value=value;control.disabled=reset.disabled=!key;}
 function save(next:ContentTextSize,resetting=false){if(!key)return;value=next;paint();try{if(value===defaultContentTextSize)localStorage.removeItem(key);else localStorage.setItem(key,value);status.textContent=resetting?"Восстановлен обычный размер текста.":"Сохранено на этом устройстве.";}catch{status.textContent="Размер текста изменён до закрытия страницы. Не удалось сохранить.";}}
 window.addEventListener("storage",event=>{if(!key||(event.key!==key&&event.key!==null))return;try{if(event.storageArea!==localStorage)return;}catch{return;}value=read();status.textContent="";paint();});control.addEventListener("change",()=>{if(isContentTextSize(control.value))save(control.value);});reset.addEventListener("click",()=>save(defaultContentTextSize,true));
 return{show(accountId?:number){const next=contentTextStorageKey(location.origin,accountId);if(next===key&&key)return;key=next;value=read();status.textContent="";paint();},open(){paint();},reload(){value=read();status.textContent="";paint();},clear(){key=undefined;value=defaultContentTextSize;status.textContent="";paint();}};
}
