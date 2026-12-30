import {defaultNativeTabWidth,nativeTabWidthKey,readNativeTabWidth,validNativeTabWidth} from "./native-tab-width-model.js";
type Bridge={onTabWidthCapability(listener:()=>void):void;readonly tabWidthAvailable:boolean;reportTabWidth(accountId:number,width:number):void};
/** Distinct local device setting, intentionally excluded from Appearance portable v1. */
export function setupNativeTabWidthSettings(section:HTMLElement,bridge:Bridge){
 const surface=section.querySelector<HTMLElement>("#native-tab-width-section")!,input=surface.querySelector<HTMLInputElement>("#native-tab-width")!,reset=surface.querySelector<HTMLButtonElement>("#native-tab-width-reset")!,status=surface.querySelector<HTMLElement>("#native-tab-width-status")!,output=surface.querySelector<HTMLOutputElement>("#native-tab-width-value")!;
 let key:string|undefined,owner:number|undefined,width=defaultNativeTabWidth;
 function load(){if(!key)return defaultNativeTabWidth;try{return readNativeTabWidth(localStorage,key);}catch{return defaultNativeTabWidth;}}
 function paint(){surface.hidden=!bridge.tabWidthAvailable;input.disabled=reset.disabled=!key||!bridge.tabWidthAvailable;input.value=String(width);output.value=String(width);if(key&&owner&&bridge.tabWidthAvailable)bridge.reportTabWidth(owner,width);}
 bridge.onTabWidthCapability(()=>{width=load();paint();});
 window.addEventListener("storage",event=>{if(!key||(event.key!==key&&event.key!==null))return;try{if(event.storageArea!==localStorage)return;}catch{return;}width=load();status.textContent="";paint();});
 input.addEventListener("input",()=>{if(!key||!bridge.tabWidthAvailable||!validNativeTabWidth(input.valueAsNumber))return;width=input.valueAsNumber;try{localStorage.setItem(key,String(width));status.textContent="Ширина сохранена на этом устройстве.";}catch{status.textContent="Ширина изменена до закрытия страницы.";}paint();});
 reset.addEventListener("click",()=>{if(!key||!bridge.tabWidthAvailable)return;width=defaultNativeTabWidth;try{localStorage.removeItem(key);status.textContent="Ширина восстановлена по умолчанию.";}catch{status.textContent="Ширина сброшена до закрытия страницы.";}paint();});
 return {show(accountId?:number){const next=nativeTabWidthKey(location.origin,accountId);if(next!==key){key=next;owner=next?accountId:undefined;width=load();status.textContent="";}paint();},clear(){key=undefined;owner=undefined;width=defaultNativeTabWidth;status.textContent="";paint();}};
}
