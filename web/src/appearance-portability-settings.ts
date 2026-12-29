import {localAccountScope} from "./appearance-model.js";
import {appearanceFields,applyAppearanceField,exportPortableAppearance,parsePortableAppearance,portableAppearanceMax,readStoredAppearance,resetStoredAppearance,type AppearanceField} from "./appearance-portable.js";
const labels:Record<AppearanceField,string>={theme:"Цветовая тема",reducedMotion:"Сокращение анимации",contentTextSize:"Размер основного текста",accentColor:"Акцентный цвет",listDensity:"Плотность списков"};
const valueLabels:Record<string,string>={dark:"Тёмная",light:"Светлая",system:"Как в системе",true:"Сокращать",false:"Как в системе",normal:"100%",large:"115%","extra-large":"130%",orange:"Оранжевый (Phara)",blue:"Синий",teal:"Бирюзовый",violet:"Фиолетовый",comfortable:"Обычная",compact:"Компактная"};
export function setupAppearancePortability(section:HTMLElement,controllers:Record<AppearanceField,{reload():void}>){
 const exportButton=section.querySelector<HTMLButtonElement>("#appearance-export")!,exportResult=section.querySelector<HTMLElement>("#appearance-export-result")!,exportText=section.querySelector<HTMLTextAreaElement>("#appearance-export-text")!,download=section.querySelector<HTMLButtonElement>("#appearance-download")!,input=section.querySelector<HTMLTextAreaElement>("#appearance-import-text")!,preview=section.querySelector<HTMLButtonElement>("#appearance-preview")!,plan=section.querySelector<HTMLElement>("#appearance-import-plan")!,rows=section.querySelector<HTMLElement>("#appearance-import-rows")!,cancel=section.querySelector<HTMLButtonElement>("#appearance-import-cancel")!,status=section.querySelector<HTMLElement>("#appearance-portable-status")!;
 const reset=section.querySelector<HTMLButtonElement>("#appearance-reset-section")!,resetStatus=section.querySelector<HTMLElement>("#appearance-reset-section-status")!;
 const host=window as Window&{pharaShell?:unknown;pharaShellAndroid?:unknown;pharaNative?:unknown;pharaAndroid?:unknown};const browserDownload=!host.pharaShell&&!host.pharaShellAndroid&&!host.pharaNative&&!host.pharaAndroid&&typeof URL.createObjectURL==="function";
 let account:number|undefined,exportJSON:string|undefined,pending:object|undefined;
 const urls=new Set<string>();
 const bound=()=>!!localAccountScope(location.origin,account);
 function read(){if(!bound())return;try{return readStoredAppearance(localStorage,location.origin,account);}catch{return;}}
 function clearPlan(){pending=undefined;rows.replaceChildren();plan.hidden=true;}
 function cancelTransfer(){clearPlan();input.value=exportText.value="";exportJSON=undefined;exportResult.hidden=true;status.textContent=resetStatus.textContent="";for(const url of urls)URL.revokeObjectURL(url);urls.clear();}
 function paint(){exportButton.disabled=input.disabled=preview.disabled=reset.disabled=!bound();if(!bound())cancelTransfer();}
 exportButton.addEventListener("click",()=>{const snapshot=read(),text=snapshot&&exportPortableAppearance(snapshot.values);if(!text){exportJSON=undefined;exportText.value="";exportResult.hidden=true;status.textContent="Не удалось прочитать сохранённые значения. Проверьте обычные настройки или сбросьте повреждённое значение.";return;}exportJSON=text;exportText.value=text;exportResult.hidden=false;download.hidden=!browserDownload;exportText.focus();exportText.select();status.textContent="Экспорт сохранённых настроек готов.";});
 download.addEventListener("click",()=>{if(!browserDownload||!bound()||exportResult.hidden||!exportJSON)return;const url=URL.createObjectURL(new Blob([exportJSON],{type:"application/json"}));urls.add(url);const link=document.createElement("a");link.href=url;link.download="phara-appearance.json";document.body.append(link);link.click();link.remove();window.setTimeout(()=>{if(urls.delete(url))URL.revokeObjectURL(url);},1000);});
 input.maxLength=portableAppearanceMax;input.addEventListener("input",()=>{clearPlan();status.textContent="";});
 preview.addEventListener("click",()=>{clearPlan();if(!bound()||!account)return;const desired=parsePortableAppearance(input.value);if(!desired){status.textContent="Неверный формат JSON. Допустимы только пять настроек внешнего вида версии 1.";return;}
  const before=read();if(!before){status.textContent="Не удалось прочитать сохранённые настройки для сравнения.";return;}
  const token={},owner=account,origin=location.origin;pending=token;
  for(const field of appearanceFields){const row=document.createElement("li"),label=document.createElement("span"),action=document.createElement("button"),result=document.createElement("small");row.dataset.appearanceImportField=field;label.textContent=labels[field]+": "+valueLabels[String(before.values[field])]+" → "+valueLabels[String(desired[field])];action.type="button";action.className="button-quiet";action.textContent="Применить";action.setAttribute("aria-label","Применить: "+labels[field]);result.setAttribute("role","status");result.className="muted";
   if(before.values[field]===desired[field]){action.disabled=true;result.textContent="Совпадает.";}
   action.addEventListener("click",()=>{if(pending!==token||account!==owner||location.origin!==origin||!bound())return;let error;try{error=applyAppearanceField(localStorage,origin,owner,field,desired[field],before.raw[field]);}catch{error="storage";}
    if(error){result.textContent=error==="stale"?"Не применено: значение изменилось. Обновите просмотр.":"Не применено: не удалось сохранить.";if(error==="stale")action.disabled=true;return;}
    controllers[field].reload();action.disabled=true;result.textContent="Применено.";
   });row.append(label,action,result);rows.append(row);
  }
  plan.hidden=false;status.textContent="Выберите каждое изменение отдельно. Уже применённое не отменяется при закрытии просмотра.";
 });
 cancel.addEventListener("click",()=>{clearPlan();status.textContent="Просмотр закрыт. Уже применённые настройки сохранены.";});
 reset.addEventListener("click",()=>{if(!bound())return;cancelTransfer();let result;try{result=resetStoredAppearance(localStorage,location.origin,account);}catch{}if(!result){resetStatus.textContent="Не удалось сбросить оформление на устройстве.";return;}const failed=appearanceFields.filter(field=>!result[field]);for(const field of appearanceFields)if(result[field])controllers[field].reload();resetStatus.textContent=failed.length===appearanceFields.length?"Не удалось сбросить оформление на устройстве.":failed.length?"Часть настроек сброшена. Не удалось сбросить: "+failed.map(field=>labels[field]).join(", ")+". Повторите попытку.":"Основные настройки оформления восстановлены по умолчанию.";});
 return{show(accountId?:number){if(account!==accountId)cancelTransfer();account=accountId;paint();},open(){paint();},cancelTransfer,clear(){account=undefined;cancelTransfer();paint();}};
}
