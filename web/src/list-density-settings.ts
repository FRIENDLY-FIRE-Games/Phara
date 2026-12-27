import {densityStorageKey,defaultListDensity,isListDensity,readListDensity,type ListDensity} from "./appearance-model.js";
export function setupListDensitySettings(section:HTMLElement){
 const control=section.querySelector<HTMLSelectElement>("#list-density")!,status=section.querySelector<HTMLElement>("#density-status")!,reset=section.querySelector<HTMLButtonElement>("#density-reset")!;
 let key:string|undefined,value:ListDensity=defaultListDensity;
 function read(){if(!key)return defaultListDensity;try{return readListDensity(localStorage,key);}catch{return defaultListDensity;}}
 function paint(){if(key&&value!==defaultListDensity)document.documentElement.dataset.listDensity=value;else document.documentElement.removeAttribute("data-list-density");control.value=value;control.disabled=reset.disabled=!key;}
 function save(next:ListDensity,resetting=false){if(!key)return;value=next;paint();try{if(value===defaultListDensity)localStorage.removeItem(key);else localStorage.setItem(key,value);status.textContent=resetting?"Восстановлена обычная плотность.":"Сохранено на этом устройстве.";}catch{status.textContent="Плотность изменена до закрытия страницы. Не удалось сохранить.";}}
 window.addEventListener("storage",event=>{if(!key||(event.key!==key&&event.key!==null))return;try{if(event.storageArea!==localStorage)return;}catch{return;}value=read();status.textContent="";paint();});control.addEventListener("change",()=>{if(isListDensity(control.value))save(control.value);});reset.addEventListener("click",()=>save(defaultListDensity,true));
 return{show(accountId?:number){const next=densityStorageKey(location.origin,accountId);if(next===key&&key)return;key=next;value=read();status.textContent="";paint();},open(){paint();},reload(){value=read();status.textContent="";paint();},clear(){key=undefined;value=defaultListDensity;status.textContent="";paint();}};
}
