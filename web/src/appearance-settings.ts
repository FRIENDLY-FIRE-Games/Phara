import {accountTheme,applyAccountTheme,themeKey,isTheme,type Theme} from "./account-chrome.js";

// The existing appearance preference is local to this origin/account email.
// Nothing here claims a server-synchronized preference or new policy.
export function setupAppearanceSettings(section:HTMLElement){
 const themes=Array.from(section.querySelectorAll<HTMLInputElement>("input[name=theme]")),status=section.querySelector<HTMLElement>("#appearance-status")!;
 const media=window.matchMedia("(prefers-color-scheme: light)");let email="",theme:Theme="dark";
 function paint(){applyAccountTheme(theme);for(const c of themes)c.checked=c.value===theme;}
 media.addEventListener("change",()=>{if(email&&theme==="system")paint();});
 window.addEventListener("storage",event=>{if(email&&event.key===themeKey(email)){theme=accountTheme(email);paint();}});
 for(const c of themes)c.addEventListener("change",()=>{if(!email||!c.checked||!isTheme(c.value))return;theme=c.value;paint();try{localStorage.setItem(themeKey(email),theme);status.textContent="Оформление сохранено на этом устройстве.";}catch{status.textContent="Оформление изменено до закрытия страницы.";}});
 return {show(accountEmail:string){if(email===accountEmail&&email)return;email=accountEmail;theme=email?accountTheme(email):"dark";status.textContent="";for(const c of themes)c.disabled=!email;paint();},open(){if(email)paint();},clear(){email="";theme="dark";status.textContent="";for(const c of themes)c.disabled=true;document.documentElement.removeAttribute("data-theme");}};
}
