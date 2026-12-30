import type {LiveBoardClient} from "./live-client.js";
import type {PresentationProjection} from "./presentation-projection.js";
import {validLabel} from "./presentation.js";
// One literal CAS editor. Draft is deliberately discarded on selection/scope
// or revision change. No collaborative text, style or arbitrary HTML editing.
export function mountLiveRootLabel(top:HTMLElement,stage:HTMLElement,live:LiveBoardClient,projection:PresentationProjection,selected:()=>readonly string[]){
 const button=(label:string,text:string)=>{const b=document.createElement("button");b.type="button";b.setAttribute("aria-label",label);b.textContent=text;return b;};
 const open=button("Edit root text label","Текст"),retry=button("Retry root text label","Повторить текст"),notice=document.createElement("output"),panel=document.createElement("section"),field=document.createElement("textarea"),save=button("Save root text label","Сохранить"),cancel=button("Cancel root text label","Отмена"),hint=document.createElement("small");
 panel.className="visual-board-text-editor visual-board-live-label";panel.setAttribute("aria-label","Root text label editor");field.setAttribute("aria-label","Root text label");field.maxLength=1000;hint.textContent="Обычный текст, сохранение по версии объекта. Без совместного редактирования символов.";notice.setAttribute("aria-live","polite");panel.append(hint,field,save,cancel);top.append(open,retry,notice);stage.append(panel);let draft:{id:string;revision:number;original:string}|undefined;let disposed=false,localNotice="";
 const close=()=>{draft=undefined;field.value="";panel.hidden=true;};
 const target=()=>{const ids=selected(),view=live.board.snapshot();return ids.length===1&&view.status==="ready"&&projection.snapshot()?view.objects.find(o=>o.id===ids[0]):undefined;};
 function update(){if(disposed)return;const o=target(),eligible=!!o&&live.canEditRootLabel(o.id);open.hidden=!eligible;open.disabled=!eligible;retry.hidden=!live.canRetryLabel;retry.disabled=!live.canRetryLabel;
  if(draft&&(!o||o.id!==draft.id||o.revision!==draft.revision||!eligible)){close();localNotice="Текст не сохранён: выбор или версия объекта изменились.";}
  if(live.snapshot().status==="revoked"){close();localNotice="";}
  const state=live.labelStatus;const text=state==="pending"?"Сохранение текста…":state==="uncertain"?"Подтверждение потеряно. Повторите ту же операцию.":state==="conflict"?"Конфликт версии. Обновите объект перед новой правкой.":state==="saved"?"Сохранение подтверждено; показана текущая версия.":localNotice;if(notice.textContent!==text)notice.textContent=text;
  panel.hidden=!draft;save.disabled=!draft||!validLabel(field.value)||field.value===draft.original;
 }
 open.onclick=()=>{const o=target(),p=projection.snapshot();if(!o||!p||!live.canEditRootLabel(o.id))return;localNotice="";live.clearLabelStatus();const value=p.style(o.id)?.label??"";draft={id:o.id,revision:o.revision,original:value};field.value=value;update();field.focus();};
 field.oninput=update;cancel.onclick=()=>{close();update();};save.onclick=()=>{const d=draft,value=field.value;if(!d||!validLabel(value)||value===d.original)return;close();void live.editRootLabel(d.id,d.revision,value).then(ok=>{if(disposed)return;if(!ok&&live.labelStatus==="idle"){localNotice="Не удалось получить право на изменение текста.";const current=target();if(current?.id===d.id&&current.revision===d.revision&&live.canEditRootLabel(d.id)){draft=d;field.value=value;}}update();});update();};retry.onclick=()=>void live.retryRootLabel().then(update);
 const unsub=live.subscribe(update),unsubProjection=projection.subscribe(update);update();return {update,dispose(){disposed=true;close();unsub();unsubProjection();open.remove();retry.remove();notice.remove();panel.remove();}};
}
