"use strict";
const api=window.pharaDesktop;
const $=id=>document.getElementById(id);
let state={servers:[],activeServerId:null}, panel=null, confirmToken=null, renameId=null, working=false;
const errors={
  "invalid-address":"Укажите HTTPS-адрес сервера без пути, логина, параметров или фрагмента.",
  "server-unreachable":"Сервер недоступен. Проверьте адрес, сеть и HTTPS-сертификат.",
  "server-unsupported":"Этот адрес не поддерживает необходимый протокол Phara.",
  "server-protocol-missing":"Сервер Phara необходимо обновить до версии с поддержкой приложений.",
  "server-limit":"Достигнут лимит серверов.","tab-limit":"Достигнут лимит вкладок сервера.",
  "live-tab-limit":"Закройте одну из открытых вкладок перед созданием новой.",
  "leave-denied":"Не удалось сохранить рабочую вкладку. Проверьте её и попробуйте ещё раз.",
  "no-tab":"Выберите и откройте сервер.","not-ready":"Дождитесь загрузки сервера.",
  "busy":"Дождитесь завершения текущего действия.","session-expired":"Сессия исходного сервера изменилась. Войдите заново и повторите обновление.","invalid-signature":"Подпись пакета обновления не подтверждена.","invalid-package":"Пакет обновления повреждён. Установка отменена.","release-unavailable":"Релиз приложения на этом сервере недоступен.","profile-cleanup-failed":"Сервер удалён. Локальную очистку профиля повторим при следующем запуске.","tab-crashed":"Страница завершилась неожиданно. Попробуйте открыть её снова.","probe-expired":"Проверка адреса устарела. Проверьте адрес снова.",
  "registry-recovered":"Не удалось прочитать список серверов. Добавьте их заново; профили не переиспользуются.",
};
function human(error){const text=String(error?.message||error||"");return Object.entries(errors).find(([key])=>text.includes(key))?.[1]||"Не удалось выполнить действие. Попробуйте ещё раз.";}
function showMessage(message){$("message").textContent=message||"";}
function active(){return state.servers.find(s=>s.id===state.activeServerId);}
async function run(action){if(working)return;working=true;showMessage("");try{return await action();}catch(error){showMessage(human(error));if(!panel&&!active()?.ready)await choosePanel("connection");$("connection-error").textContent=human(error);}finally{working=false;}}
async function choosePanel(next){
  panel=next;
  $("app-panel").hidden=next!=="app";
  $("server-panel").hidden=next!=="servers";
  $("connection-panel").hidden=next!=="connection";
  $("app-menu").setAttribute("aria-expanded",String(next==="app"));
  $("server-menu").setAttribute("aria-expanded",String(next==="servers"));
  const canShowPage=Boolean(active()?.ready);
  $("shell-surface").hidden=!next&&canShowPage;
  await api.setPanelOpen(Boolean(next));
}
function button(text,classes,action,label){const element=document.createElement("button");element.type="button";element.textContent=text;element.className=classes;if(label)element.setAttribute("aria-label",label);element.addEventListener("click",()=>void run(action));return element;}
function render(){
  const server=active();
  if(state.prepareFocus&&panel){
    panel=null;$("app-panel").hidden=$("server-panel").hidden=$("connection-panel").hidden=true;
    $("app-menu").setAttribute("aria-expanded","false");$("server-menu").setAttribute("aria-expanded","false");
    $("shell-surface").hidden=true;
  }
  $("server-name").textContent=server?.label||"Сервер";
  $("server-origin").textContent=server?.origin||"Не выбран";
  $("server-menu").title=server?.origin||"Выберите сервер";
  $("app-menu").disabled=$("server-menu").disabled=Boolean(state.prepareFocus);
  $("add-tab").disabled=!server||state.busy;
  $("reload").disabled=!server||state.busy;
  $("check-updates").disabled=!server?.ready||state.busy;
  const tabs=$("tab-strip");tabs.replaceChildren();
  if(server)for(const tab of server.tabs){
    const row=document.createElement("div"); const selected=tab.id===server.activeTabId;
    row.className=`tab${selected?" selected":""}`;
    const caption=`${tab.emoji?tab.emoji+" ":""}${tab.title||"Новое пространство"}`;
    const select=button(caption,"tab-select",async()=>{await choosePanel(null);await api.selectTab(server.id,tab.id);},caption);
    select.setAttribute("role","tab");select.setAttribute("aria-selected",String(selected));select.title=caption;select.disabled=state.busy;
    const close=button("×","tab-close",async()=>{await choosePanel(null);await api.closeTab(server.id,tab.id);},`Закрыть ${caption}`);close.disabled=state.busy;
    row.append(select,close);tabs.append(row);
  }
  const list=$("server-list"); list.replaceChildren();
  for(const item of state.servers){
    const row=document.createElement("div");row.className="server-row";
    const select=button("",`server-select${item.id===server?.id?" selected":""}`,async()=>{await choosePanel(null);await api.selectServer(item.id);});
    const name=document.createElement("strong");name.textContent=`${item.id===server?.id?"✓ ":""}${item.label}`;const origin=document.createElement("small");origin.textContent=item.origin;select.append(name,origin);select.disabled=state.busy;
    const rename=button("✎","server-action quiet",async()=>{renameId=item.id;$("rename-label").value=item.label;$("rename-form").hidden=false;$("rename-label").focus();},`Изменить подпись ${item.label}`);
    const remove=button("×","server-action quiet",async()=>{await choosePanel(null);await api.removeServer(item.id);},`Удалить ${item.label}`);rename.disabled=remove.disabled=state.busy;row.append(select,rename,remove);list.append(row);
  }
  const progress=state.update;const native=$("native-progress");native.hidden=!progress;
  if(progress){
    const descriptions={checking:"Проверка обновления…",confirming:"Подтвердите обновление",downloading:"Скачивание…",verifying:"Проверка пакета…",ready:"Готово к установке",installing:"Запуск установщика…"};
    const known=progress.stage==="downloading"&&Number.isFinite(progress.received)&&Number.isFinite(progress.total)&&progress.total>0;
    const meter=native.querySelector("progress");
    if(known){meter.max=progress.total;meter.value=progress.received;}else meter.removeAttribute("value");
    $("native-progress-label").textContent=known?`Обновление ${Math.floor(progress.received/progress.total*100)}%`:descriptions[progress.stage]||"Обновление…";
  }
  const actionStatus=$("action-status");actionStatus.hidden=!state.error;actionStatus.textContent=state.error?human(state.error):"";actionStatus.title=actionStatus.textContent;
  if(state.error){$("connection-error").textContent=human(state.error);showMessage(human(state.error));if(!panel&&!server?.ready)void choosePanel(server?"connection":"servers");}
  else if(!server&&!panel)void choosePanel("servers");
  else if(server&&!server.ready&&!panel)void choosePanel("connection");
  else if(server?.ready&&panel==="connection")void choosePanel(null);
}
api.onState(value=>{state=value;render();});
$("app-menu").addEventListener("click",()=>void run(()=>choosePanel(panel==="app"?null:"app")));
$("server-menu").addEventListener("click",()=>void run(()=>choosePanel(panel==="servers"&&active()?null:"servers")));
for(const close of document.querySelectorAll(".dismiss-panel"))close.addEventListener("click",()=>void run(()=>choosePanel(active()?null:"servers")));
$("open-chooser").addEventListener("click",()=>void run(()=>choosePanel("servers")));
$("add-tab").addEventListener("click",()=>void run(async()=>{if(active()){await choosePanel(null);await api.addTab(active().id);}}));
$("reload").addEventListener("click",()=>void run(async()=>{await choosePanel(null);await api.reload();}));
$("retry").addEventListener("click",()=>void run(async()=>{await choosePanel(null);await api.reload();}));
$("check-updates").addEventListener("click",()=>void run(async()=>{await choosePanel(null);await api.checkUpdates();}));
$("about").addEventListener("click",()=>void run(()=>api.about()));
$("show-add").addEventListener("click",()=>{$("add-form").hidden=false;$("confirm-form").hidden=true;$("address").focus();});
$("address").addEventListener("input",()=>{confirmToken=null;$("confirm-form").hidden=true;});
$("add-form").addEventListener("submit",event=>{event.preventDefault();void run(async()=>{const result=await api.probe($("address").value);confirmToken=result.token;$("confirmed-name").textContent=result.name;$("confirmed-origin").textContent=result.origin;$("label").value=result.name;$("confirm-form").hidden=false;$("label").focus();});});
$("confirm-form").addEventListener("submit",event=>{event.preventDefault();void run(async()=>{if(!confirmToken)throw new Error("probe-expired");await choosePanel(null);await api.addServer(confirmToken,$("label").value);confirmToken=null;$("add-form").hidden=true;$("confirm-form").hidden=true;$("address").value="";});});
$("rename-form").addEventListener("submit",event=>{event.preventDefault();void run(async()=>{await api.renameServer(renameId,$("rename-label").value);$("rename-form").hidden=true;renameId=null;});});
window.addEventListener("keydown",event=>{if(event.key==="Escape"&&panel&&active())void run(()=>choosePanel(null));});
api.getState().then(value=>{state=value;render();}).catch(error=>showMessage(human(error)));
