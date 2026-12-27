import {defaultTheme,isTheme,readTheme,resolvedTheme,themeStorageKey} from "./appearance-model.js";
import type {Theme} from "./account-chrome.js";

// Browser/native storage remains device-local and per exact origin. Never
// read or copy the legacy email-only key: it cannot prove the stable owner.
export function setupAppearanceSettings(section:HTMLElement){
 const themes=Array.from(section.querySelectorAll<HTMLInputElement>("input[name=theme]")),status=section.querySelector<HTMLElement>("#appearance-status")!,reset=section.querySelector<HTMLButtonElement>("#appearance-reset")!;
 const media=window.matchMedia("(prefers-color-scheme: light)");let key:string|undefined,theme:Theme=defaultTheme;
 function paint(){if(key)document.documentElement.dataset.theme=resolvedTheme(theme,media.matches);else document.documentElement.removeAttribute("data-theme");for(const c of themes){c.checked=c.value===theme;c.disabled=!key;}reset.disabled=!key;}
 function read(){if(!key)return defaultTheme;try{return readTheme(localStorage,key);}catch{return defaultTheme;}}
 media.addEventListener("change",()=>{if(key&&theme==="system")paint();});
 window.addEventListener("storage",event=>{if(!key||(event.key!==key&&event.key!==null))return;try{if(event.storageArea!==localStorage)return;}catch{return;}theme=read();status.textContent="";paint();});
 for(const c of themes)c.addEventListener("change",()=>{if(!key||!c.checked||!isTheme(c.value))return;theme=c.value;paint();try{localStorage.setItem(key,theme);status.textContent="Оформление сохранено на этом устройстве.";}catch{status.textContent="Оформление изменено до закрытия страницы.";}});
 reset.addEventListener("click",()=>{if(!key)return;theme=defaultTheme;paint();try{localStorage.removeItem(key);status.textContent="Восстановлена тема по умолчанию.";}catch{status.textContent="Тема сброшена до закрытия страницы. Не удалось сохранить сброс.";}});
 return {show(accountId?:number){const next=themeStorageKey(location.origin,accountId);if(next===key&&key)return;key=next;theme=read();status.textContent="";paint();},open(){paint();},reload(){theme=read();status.textContent="";paint();},clear(){key=undefined;theme=defaultTheme;status.textContent="";paint();}};
}
