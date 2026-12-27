import {shortcutDefinitions,shortcutDisplay,type ShortcutId} from "./device-shortcut-model.js";
import {bindDeviceShortcuts,currentDeviceShortcuts,deviceShortcutsBound,observeDeviceShortcuts,resetDeviceShortcuts,saveDeviceShortcut,type ShortcutSaveError} from "./device-shortcuts.js";
const messages:Record<ShortcutSaveError,string>={
 unverified:"Войдите в аккаунт.",invalid:"Недопустимое сочетание клавиш.",conflict:"Это сочетание уже используется в редакторе документа.",storage:"Не удалось сохранить настройку на этом устройстве.",
};
export function setupDeviceShortcutSettings(section:HTMLElement){
 const fields=section.querySelector<HTMLElement>("#device-shortcut-fields")!,status=section.querySelector<HTMLElement>("#device-shortcut-status")!,reset=section.querySelector<HTMLButtonElement>("#device-shortcut-reset")!;
 const selects=new Map<ShortcutId,HTMLSelectElement>(),mac=/Mac|iPhone|iPad/.test(navigator.platform);
 function paint(){const values=currentDeviceShortcuts(),bound=deviceShortcutsBound();for(const [id,select] of selects){select.value=values[id];select.disabled=!bound;}reset.disabled=!bound;}
 for(const def of shortcutDefinitions){const row=document.createElement("div");row.className="device-shortcut-row";const label=document.createElement("label"),caption=document.createElement("span"),desc=document.createElement("small"),select=document.createElement("select");caption.textContent=def.title;label.dataset.settingsSearchTitle=def.title;label.dataset.settingsSearchDescription=def.description;desc.id="device-shortcut-description-"+selects.size;desc.textContent=def.description;desc.className="muted";select.dataset.shortcutCommand=def.id;select.setAttribute("aria-label",def.title);select.setAttribute("aria-describedby",desc.id);label.append(caption,select);row.append(label,desc);
  for(const key of def.choices){const option=new Option(shortcutDisplay(key,mac)+(key===def.default?" (по умолчанию)":""),key);select.add(option);}
  select.addEventListener("change",()=>{const error=saveDeviceShortcut(def.id,select.value);status.textContent=error?messages[error]:"Сохранено на этом устройстве.";paint();});fields.append(row);selects.set(def.id,select);
 }
 reset.addEventListener("click",()=>{const error=resetDeviceShortcuts();status.textContent=error?messages[error]:"Восстановлены сочетания по умолчанию.";paint();});
 observeDeviceShortcuts(paint);
 let shownAccount:number|undefined;return {show(account?:number){if(shownAccount!==account)status.textContent="";shownAccount=account;bindDeviceShortcuts(account);paint();},open(){paint();},clear(){shownAccount=undefined;status.textContent="";bindDeviceShortcuts();paint();}};
}
