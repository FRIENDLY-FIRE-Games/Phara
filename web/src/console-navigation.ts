import {consoleMetric,consolePreferenceKey,consoleSection,consoleServices,searchConsole,type ConsoleMetric,type ConsoleSearchEntry,type ConsoleSection,type ServiceState} from "./console-model.js";
export function setupConsoleNavigation(surface:HTMLElement,loadRegistry:()=>Promise<unknown>){
 const nav=surface.querySelector<HTMLElement>("#console-nav")!,search=surface.querySelector<HTMLInputElement>("#console-search")!,results=surface.querySelector<HTMLElement>("#console-search-results")!,empty=surface.querySelector<HTMLElement>("#console-search-empty")!;
 const tabs=[...nav.querySelectorAll<HTMLButtonElement>("[data-console-section]")],panels=[...surface.querySelectorAll<HTMLElement>("[data-console-panel]")],groups=[...nav.querySelectorAll<HTMLDetailsElement>(".console-nav-group")];
 const metrics=[...surface.querySelectorAll<HTMLElement>("[data-console-metric]")],services=[...surface.querySelectorAll<HTMLElement>("[data-console-service]")],status=surface.querySelector<HTMLElement>("#console-overview-status")!,refresh=surface.querySelector<HTMLButtonElement>("#console-overview-refresh")!;
 const labels:Record<ServiceState,string>={available:"Доступен",unavailable:"Недоступен",disabled:"Выключен"};
 let authorized=false,opened=false,section:ConsoleSection="overview",key:string|undefined,request=0,highlight:HTMLElement|undefined,highlightTimer=0,selected=0;
 function clearHighlight(){window.clearTimeout(highlightTimer);highlight?.classList.remove("console-jump-highlight");highlight=undefined;}
 function clearSearch(){search.value="";results.replaceChildren();results.hidden=empty.hidden=true;nav.hidden=false;search.setAttribute("aria-expanded","false");search.removeAttribute("aria-activedescendant");selected=0;}
 function markResults(){const rows=[...results.querySelectorAll<HTMLButtonElement>('[role="option"]')];selected=Math.max(0,Math.min(selected,rows.length-1));for(const [i,row] of rows.entries())row.setAttribute("aria-selected",String(i===selected));if(rows[selected])search.setAttribute("aria-activedescendant",rows[selected].id);else search.removeAttribute("aria-activedescendant");return rows;}
 function field(entry:ConsoleSearchEntry):HTMLElement|undefined{
  const target=entry.target?surface.querySelector<HTMLElement>(entry.target):undefined;if(!target)return;
  const panel=panels.find(p=>p.dataset.consolePanel===entry.section);if(!panel?.contains(target))return;
  for(let node:HTMLElement|null=target;node&&node!==panel;node=node.parentElement)if(node.hidden)return;
  return target;
 }
 function select(value:ConsoleSection,focus=false){
  if(!authorized||!opened||!tabs.some(tab=>tab.dataset.consoleSection===value))return;
  section=value;clearHighlight();clearSearch();if(key)try{localStorage.setItem(key,section);}catch{}
  for(const tab of tabs){if(tab.dataset.consoleSection===section){tab.setAttribute("aria-current","page");const group=tab.closest<HTMLDetailsElement>(".console-nav-group");if(group)group.open=true;}else tab.removeAttribute("aria-current");}
  let active:HTMLElement|undefined;
  for(const panel of panels){const visible=panel.dataset.consolePanel===section;panel.hidden=!visible;if(visible)active=panel;for(const details of panel.querySelectorAll<HTMLDetailsElement>(".console-data-details"))details.open=visible;}
  if(section==="overview")void refreshServices();else {request++;refresh.disabled=false;}
  if(focus&&active){const heading=active.querySelector<HTMLElement>("h1,h2")??active;heading.tabIndex=-1;heading.focus({preventScroll:true});heading.scrollIntoView({block:"start"});}
 }
 function jump(entry:ConsoleSearchEntry){select(entry.section,!entry.target);if(!authorized||!opened)return;const target=field(entry);if(!target)return;highlight=target.closest<HTMLElement>("label")??target;highlight.classList.add("console-jump-highlight");target.scrollIntoView({block:"center"});if(!("disabled" in target)||!target.disabled)target.focus({preventScroll:true});highlightTimer=window.setTimeout(clearHighlight,2000);}
 function renderSearch(){
  if(!authorized||!opened)return;const query=search.value.trim();if(!query){clearSearch();return;}
  const found=searchConsole(query).filter(entry=>!entry.target||field(entry));results.replaceChildren();selected=0;
  for(const entry of found){const row=document.createElement("button");row.type="button";row.id="console-result-"+results.childElementCount;row.setAttribute("role","option");const title=document.createElement("strong"),description=document.createElement("small");title.textContent=entry.title;description.textContent=entry.description;row.append(title,description);row.addEventListener("click",()=>jump(entry));results.append(row);}
  nav.hidden=true;results.hidden=!found.length;empty.hidden=!!found.length;search.setAttribute("aria-expanded",String(!!found.length));markResults();
 }
 search.addEventListener("input",renderSearch);
 search.addEventListener("keydown",event=>{if(event.key==="Escape"&&search.value){event.preventDefault();clearSearch();return;}if(results.hidden)return;const rows=markResults();if(event.key==="ArrowDown"||event.key==="ArrowUp"){event.preventDefault();selected+=event.key==="ArrowDown"?1:-1;markResults()[selected]?.scrollIntoView({block:"nearest"});}else if(event.key==="Enter"&&rows[selected]){event.preventDefault();rows[selected].click();}});
 for(const tab of tabs)tab.addEventListener("click",()=>select(consoleSection(tab.dataset.consoleSection),true));
 function paintServices(value:unknown){
  const states=consoleServices(value);for(const row of services){const id=row.dataset.consoleService as "workspace"|"messenger",state=states[id],output=row.querySelector("dd")!;row.hidden=!state;output.textContent=state?labels[state]:"";if(state)output.dataset.availability=state;else delete output.dataset.availability;}
  return Object.keys(states).length;
 }
 async function refreshServices(){if(!authorized||!opened||section!=="overview")return;const id=++request;refresh.disabled=true;paintServices(undefined);status.textContent="Проверяем доступность сервисов…";
  try{const value=await loadRegistry();if(id!==request||!authorized||!opened)return;const count=paintServices(value);status.textContent=count===2?"":count?"Часть данных реестра недоступна.":"Данные реестра недоступны.";}catch{if(id===request&&authorized&&opened)status.textContent="Не удалось получить данные реестра.";}finally{if(id===request)refresh.disabled=false;}
 }
 refresh.addEventListener("click",()=>void refreshServices());
 function metric(name:ConsoleMetric,value:unknown){if(!authorized)return;const row=metrics.find(item=>item.dataset.consoleMetric===name);if(!row)return;const valid=consoleMetric(name,value);row.hidden=valid===undefined;row.querySelector("dd")!.textContent=valid===undefined?"":String(valid);}
 function close(){opened=false;request++;refresh.disabled=false;clearSearch();clearHighlight();for(const panel of panels){panel.hidden=true;for(const details of panel.querySelectorAll<HTMLDetailsElement>(".console-data-details"))details.open=false;}}
 function clear(){close();authorized=false;key=undefined;section="overview";for(const row of metrics){row.hidden=true;row.querySelector("dd")!.textContent="";}paintServices(undefined);status.textContent="";for(const tab of tabs)tab.removeAttribute("aria-current");}
 return {showAccount(isAdmin:boolean,accountId?:number){clear();key=consolePreferenceKey(accountId);authorized=isAdmin&&!!key;if(!authorized)return;try{section=consoleSection(localStorage.getItem(key!));}catch{}for(const group of groups)group.open=!matchMedia("(max-width:720px)").matches;},open(){if(!authorized)return;opened=true;select(section);},close,clear,metric};
}
