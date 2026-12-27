import {actions,eventRow} from "./audit.js";
import {auditModules,auditQuery,decodeAdminAudit,auditExport,type AdminAuditPage,type AuditDays,type AuditFilters,type AuditExportScope} from "./admin-audit-model.js";
const el=<K extends keyof HTMLElementTagNameMap>(tag:K,text?:string,cls?:string)=>{const node=document.createElement(tag);if(text!==undefined)node.textContent=text;if(cls)node.className=cls;return node;};
const button=(text:string,fn:()=>void)=>{const b=el("button",text,"button-quiet");b.type="button";b.addEventListener("click",fn);return b;};
const defaults=():AuditFilters=>({days:90,action:"",actor:"",module:""});
export function setupAdminAudit(api:<T>(path:string)=>Promise<T>){
 const details=document.querySelector<HTMLDetailsElement>("#server-audit")!,form=el("form",undefined,"admin-audit-filters"),days=el("select"),action=el("input"),actor=el("input"),module=el("select");days.name="days";action.name="action";actor.name="actor";module.name="module";
 for(const [n,title] of [[1,"24 часа"],[7,"7 дней"],[30,"30 дней"],[90,"90 дней"]] as const)days.add(new Option(title,String(n)));days.value="90";module.add(new Option("Все модули",""));for(const [key,title] of Object.entries(auditModules))module.add(new Option(title,key));
 action.type="text";action.maxLength=100;action.placeholder="Например, task.create";action.spellcheck=false;action.setAttribute("list","admin-audit-actions");const datalist=el("datalist");datalist.id="admin-audit-actions";for(const [key,title] of Object.entries(actions)){const opt=el("option");opt.value=key;opt.label=title;datalist.append(opt);}actor.type="search";actor.maxLength=100;actor.placeholder="Имя или ID";
 for(const [caption,control] of [["Период (UTC)",days],["Событие (точный код)",action],["Исполнитель",actor],["Модуль",module]] as const){const label=el("label",caption);label.append(control);form.append(label);}form.append(datalist);const apply=el("button","Применить фильтры");apply.type="submit";const reset=button("Сбросить",()=>{setFilters(defaults());void applyFilters();});const filterActions=el("div",undefined,"action-row admin-audit-actions");filterActions.append(apply,reset);form.append(filterActions);
 const hint=el("p","Хранятся события за последние 90 дней. Журнал включает метаданные рабочего пространства; сообщения и внутренний аудит мессенджера здесь не выгружаются. Файлы содержат имена и идентификаторы из журнала, типы фильтров без исходного текста поиска и отметку о полноте выгрузки.","muted"),status=el("p");status.setAttribute("role","status");status.id="admin-audit-status";
 const refresh=button("Обновить журнал",()=>void load(undefined,"first")),older=button("Ранее",()=>{if(current?.nextBefore)void load(current.nextBefore,"next");}),newer=button("Позже",()=>{if(cursors.length>1)void load(cursors[cursors.length-2],"previous");}),csv=button("Экспорт CSV",()=>void exportRows("csv")),json=button("Экспорт JSON",()=>void exportRows("json"));const toolbar=el("div",undefined,"action-row admin-audit-toolbar");const exportScope=el("select");exportScope.name="exportScope";exportScope.setAttribute("aria-label","Область экспорта");exportScope.add(new Option("По фильтрам (до 1000 событий)","filter"));exportScope.add(new Option("Текущая страница (до 50 событий)","page"));toolbar.append(refresh,newer,older,exportScope,csv,json);const scroll=el("div",undefined,"audit-table"),table=el("table"),head=table.createTHead().insertRow();for(const title of ["Время","Модуль","Операция","Исполнитель","Объект","Результат"]){const th=el("th",title);th.scope="col";head.append(th);}const body=table.createTBody();scroll.append(table);details.append(hint,form,toolbar,status,scroll);
 let enabled=false,busy=false,generation=0,applied=defaults(),current:AdminAuditPage|undefined,cursors:(number|undefined)[]=[undefined];const urls=new Set<string>();
 function fromForm():AuditFilters{return {days:Number(days.value) as AuditDays,action:action.value.trim(),actor:actor.value.trim(),module:module.value};}
 function setFilters(f:AuditFilters){days.value=String(f.days);action.value=f.action;actor.value=f.actor;module.value=f.module;}
 function changed(){return auditQuery(fromForm())!==auditQuery(applied);}
 function controls(){for(const control of [days,action,actor,module,exportScope])control.disabled=!enabled||busy;apply.disabled=reset.disabled=!enabled||busy;refresh.disabled=!enabled||busy||changed();older.disabled=!enabled||busy||changed()||!current?.nextBefore;newer.disabled=!enabled||busy||changed()||cursors.length<2;csv.disabled=json.disabled=!enabled||busy||changed()||!current;scroll.hidden=!current?.events.length;}
 function clearRows(){current=undefined;cursors=[undefined];body.replaceChildren();scroll.hidden=true;}
 function leave(){generation++;busy=false;clearRows();for(const url of urls)URL.revokeObjectURL(url);urls.clear();status.textContent="";controls();}
 function clear(){enabled=false;leave();applied=defaults();setFilters(applied);exportScope.value="filter";controls();}
 function render(page:AdminAuditPage,cursor?:number){body.replaceChildren();for(const event of page.events){const row=eventRow(event),cell=row.insertCell(1);cell.textContent=auditModules[event.module];if(event.actorId&&event.actor){row.cells[3].textContent=event.actor+" · №"+event.actorId;}body.append(row);}status.textContent=page.scanLimited?`Событий в просмотренном блоке: ${page.events.length}. Проверено до ${page.scanLimit.toLocaleString("ru")} записей; можно продолжить к более ранним.`:page.events.length?`Событий на странице: ${page.events.length}.`:cursor?"В более раннем блоке событий по фильтрам нет.":"Событий по фильтрам нет.";}
 function denied(error:unknown){return !!error&&typeof error==="object"&&[401,403].includes((error as {status:number}).status);}
 async function load(cursor:number|undefined,direction:"first"|"next"|"previous"){
  const path=auditQuery(applied,cursor);if(!enabled||!details.open||busy||!path)return;const own=++generation;busy=true;status.textContent="Загружаем журнал…";controls();
  try{const raw=await api<unknown>(path);if(generation!==own||!enabled||!details.open)return;const page=decodeAdminAudit(raw,applied,cursor);if(!page)throw Error("audit-shape");current=page;if(direction==="first")cursors=[undefined];else if(direction==="next"){cursors.push(cursor);if(cursors.length>100)cursors.shift();}else cursors.pop();render(page,cursor);}
  catch(error){if(generation!==own)return;if(denied(error)){clear();status.textContent="Журнал недоступен для этой учётной записи.";return;}status.textContent="Не удалось загрузить журнал. Попробуйте снова.";}
  finally{if(generation===own){busy=false;controls();}}
 }
 async function applyFilters(){if(!enabled||busy)return;const next=fromForm();if(!auditQuery(next)){status.textContent="Проверьте код события и имя или номер исполнителя.";return;}applied=next;clearRows();await load(undefined,"first");}
 async function exportRows(format:"csv"|"json"){
  const scope:AuditExportScope=exportScope.value==="page"?{kind:"page",before:cursors.at(-1)}:{kind:"filter"};
  const filters={...applied},before=scope.kind==="page"?scope.before:undefined,exporting=scope.kind==="filter",path=auditQuery(filters,before,exporting);
  if(!enabled||!details.open||busy||changed()||!current||!path)return;
  const own=++generation;busy=true;status.textContent="Подготавливаем экспорт…";controls();
  const live=()=>generation===own&&enabled&&details.open&&!changed()&&scope.kind===exportScope.value&&(scope.kind!=="page"||before===cursors.at(-1));
  try{
   // Both scopes must pass a new actor-bound server read; there is no local
   // export from potentially stale rows after a role/session change.
   const raw=await api<unknown>(path);if(!live())return;
   const page=decodeAdminAudit(raw,filters,before,exporting);if(!page)throw Error("audit-shape");
   if(scope.kind==="page"){current=page;render(page,before);}
   const file=auditExport(page,filters,format,scope);if(!live())return;
   const url=URL.createObjectURL(new Blob([file.text],{type:file.type}));urls.add(url);
   const link=el("a");link.href=url;link.download=file.name;document.body.append(link);link.click();link.remove();
   window.setTimeout(()=>{if(urls.delete(url))URL.revokeObjectURL(url);},1000);
   status.textContent=scope.kind==="page"?`Текущая страница перечитана: ${page.events.length} событий. Файл содержит только эту страницу.`:page.truncated?`Подготовлено ${page.events.length} событий. Экспорт неполный: ${page.scanLimited?"ограничение "+page.scanLimit+" просмотренных записей; сократите период.":"лимит "+page.limit+" событий; уточните фильтры или период."}`:`Файл с ${page.events.length} событиями подготовлен и передан браузеру для сохранения.`;
  }
  catch(error){if(!live())return;if(denied(error)){clear();status.textContent="Экспорт недоступен для этой учётной записи.";return;}status.textContent="Не удалось подготовить экспорт. Попробуйте снова.";}
  finally{if(generation===own){busy=false;controls();}}
 }
 form.addEventListener("submit",e=>{e.preventDefault();void applyFilters();});form.addEventListener("input",controls);details.addEventListener("toggle",()=>{if(!details.open){leave();return;}if(enabled&&!busy&&!current)void load(undefined,"first");});clear();return {clear,leave,show(){clear();enabled=true;controls();if(details.open)void load(undefined,"first");}};
}
