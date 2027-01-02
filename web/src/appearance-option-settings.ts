import {appearanceOptionKey,appearanceOptionNames,appearanceOptions,isAppearanceOptionValue,type AppearanceOption} from "./appearance-options.js";
export type AppearanceOptionController={reload():void};
function setupOption(section:HTMLElement,name:AppearanceOption){
 const option=appearanceOptions[name],attribute="data-"+option.slug,id="#appearance-"+option.slug;
 const control=section.querySelector<HTMLSelectElement>(id)!,status=section.querySelector<HTMLElement>(id+"-status")!,reset=section.querySelector<HTMLButtonElement>(id+"-reset")!;
 let key:string|undefined,value:string=option.fallback;
 function read(){if(!key)return option.fallback;try{const stored=localStorage.getItem(key);return isAppearanceOptionValue(name,stored)?stored:option.fallback;}catch{return option.fallback;}}
 function paint(){if(key&&value!==option.fallback)document.documentElement.setAttribute(attribute,value);else document.documentElement.removeAttribute(attribute);control.value=value;control.disabled=reset.disabled=!key;}
 function load(){value=read();status.textContent="";paint();}
 function save(next:string){if(!key)return;value=next;paint();try{if(value===option.fallback)localStorage.removeItem(key);else localStorage.setItem(key,value);status.textContent="Сохранено на этом устройстве.";}catch{status.textContent="Изменено до закрытия страницы. Не удалось сохранить.";}}
 window.addEventListener("storage",event=>{if(!key||(event.key!==key&&event.key!==null))return;try{if(event.storageArea!==localStorage)return;}catch{return;}load();});
 control.addEventListener("change",()=>{if(isAppearanceOptionValue(name,control.value))save(control.value);});reset.addEventListener("click",()=>save(option.fallback));
 return{show(accountId?:number){const next=appearanceOptionKey(name,location.origin,accountId);if(next===key&&key)return;key=next;load();},open:paint,reload:load,clear(){key=undefined;load();}};
}
export function setupAppearanceOptions(section:HTMLElement){
 const controllers=Object.fromEntries(appearanceOptionNames.map(name=>[name,setupOption(section,name)])) as Record<AppearanceOption,ReturnType<typeof setupOption>>,all=Object.values(controllers);
 return{controllers,show(accountId?:number){for(const item of all)item.show(accountId);},open(){for(const item of all)item.open();},clear(){for(const item of all)item.clear();}};
}
