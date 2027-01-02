"use strict";
const api=window.pharaDesktop;
const $=id=>document.getElementById(id);
let state={servers:[],activeServerId:null}, panel=null, confirmToken=null, renameId=null, working=false, gesture=null, settling=null, suppressClickUntil=0, cancelledPointerId=null, headerKey=null, dockKey=null;
let topGeometryKey="",topRenderRAF=0,contextOpen=null;
const topWidths=globalThis.PharaTabWidth;
const errors={
  "invalid-address":"Укажите HTTPS-адрес сервера без пути, логина, параметров или фрагмента.",
  "server-unreachable":"Сервер недоступен. Проверьте адрес, сеть и HTTPS-сертификат.",
  "server-unsupported":"Этот адрес не поддерживает необходимый протокол Phara.",
  "server-protocol-missing":"Сервер Phara необходимо обновить до версии с поддержкой приложений.",
  "server-limit":"Достигнут лимит серверов.","tab-limit":"Достигнут лимит вкладок сервера.",
  "dock-limit":"Достигнут лимит рабочих областей.","dock-small-window":"Недостаточно места для разделения. Увеличьте окно.","dock-same-pane":"Переместите вкладку в другую область.","invalid-dock":"Не удалось переместить вкладку. Попробуйте ещё раз.",
  "live-tab-limit":"Закройте одну из открытых вкладок перед созданием новой.",
  "leave-denied":"Не удалось сохранить рабочую вкладку. Проверьте её и попробуйте ещё раз.",
  "no-tab":"Выберите и откройте сервер.","not-ready":"Дождитесь загрузки сервера.",
  "busy":"Дождитесь завершения текущего действия.","session-expired":"Сессия исходного сервера изменилась. Войдите заново и повторите обновление.","invalid-signature":"Подпись пакета обновления не подтверждена.","invalid-package":"Пакет обновления повреждён. Установка отменена.","release-unavailable":"Релиз приложения на этом сервере недоступен.","profile-cleanup-failed":"Сервер удалён. Локальную очистку профиля повторим при следующем запуске.","tab-crashed":"Страница завершилась неожиданно. Попробуйте открыть её снова.","probe-expired":"Проверка адреса устарела. Проверьте адрес снова.",
  "download-retries-exhausted":"Соединение прерывалось. Повторные попытки исчерпаны.","download-timeout":"Превышено время загрузки.",
  "registry-recovered":"Не удалось прочитать список серверов. Добавьте их заново; профили не переиспользуются.",
};
function human(error){const text=String(error?.message||error||"");return Object.entries(errors).find(([key])=>text.includes(key))?.[1]||"Не удалось выполнить действие. Попробуйте ещё раз.";}
function showMessage(message){$("message").textContent=message||"";}
function active(){return state.servers.find(s=>s.id===state.activeServerId);}
function hasPage(){const server=active();return Boolean(server?.ready||server?.visibleReady); }
function setWorking(value){working=value;document.body.dataset.shellBusy=String(value);}
async function run(action){if(working)return;setWorking(true);showMessage("");try{return await action();}catch(error){showMessage(human(error));if(!panel&&!hasPage())await choosePanel("connection");$("connection-error").textContent=human(error);}finally{setWorking(false);}}
async function choosePanel(next){
  panel=next;
  $("shell-surface").dataset.panel=next||"";
  $("app-panel").hidden=next!=="app";
  $("server-panel").hidden=next!=="servers";
  $("connection-panel").hidden=next!=="connection";
  $("layout-panel").hidden=next!=="layout";
  $("app-menu").setAttribute("aria-expanded",String(next==="app"||next==="layout"));
  $("server-menu").setAttribute("aria-expanded",String(next==="servers"));
  $("layout-menu").setAttribute("aria-expanded",String(next==="layout"));
  const canShowPage=hasPage();
  $("shell-surface").hidden=!next&&canShowPage;
  $("dock-canvas").hidden=Boolean(next)||!active()?.geometry;
  await api.setPanelOpen(Boolean(next));
}
function button(text,classes,action,label){const element=document.createElement("button");element.type="button";element.textContent=text;element.className=classes;if(label)element.setAttribute("aria-label",label);element.addEventListener("click",()=>void run(action));return element;}
const tabById=(server,id)=>server?.tabs.find(tab=>tab.id===id);
const tabCaption=tab=>`${tab?.emoji&&!tab.emojiPNG?tab.emoji+" ":""}${tab?.title||"Новое пространство"}`;
function addTabIcon(control,tab){if(tab?.emojiPNG){const image=document.createElement("img");image.className="native-tab-emoji";image.src="data:image/png;base64,"+tab.emojiPNG;image.alt="";image.draggable=false;control.prepend(image);}}
const focusedGroup=server=>server?.geometry?.groups.find(group=>group.tabs.includes(server.activeTabId));
function rectStyle(element,rect){element.style.left=`${rect.x}px`;element.style.top=`${rect.y}px`;element.style.width=`${rect.width}px`;element.style.height=`${rect.height}px`;}
function renderTab(server,group,tab){
  const row=document.createElement("div"),selected=tab.id===group.activeTabId,caption=tabCaption(tab);
  row.className=`tab${selected?" selected":""}`;row.dataset.tabId=tab.id;
  const select=button(caption,"tab-select",async()=>{await choosePanel(null);await api.selectTab(server.id,tab.id);},caption);
  if(group.primary){const title=document.createElement("span");title.className="top-tab-title";title.textContent=caption;select.replaceChildren(title);}
  addTabIcon(select,tab);select.setAttribute("role","tab");select.setAttribute("aria-selected",String(selected));select.title=caption;select.dataset.dockTab=tab.id;select.disabled=state.busy;
  const close=button("×","tab-close",async()=>{await choosePanel(null);await api.closeTab(server.id,tab.id);},`Закрыть ${caption}`);close.disabled=state.busy;
  const badge=document.createElement("span");badge.className="native-tab-unread";badge.setAttribute("aria-hidden","true");badge.hidden=true;
  row.append(select);
  if(group.primary){const slot=document.createElement("span");slot.className="native-tab-unread-slot";slot.hidden=true;slot.append(badge);row.append(slot);}else row.append(badge);
  if(!group.primary){const back=button("↖","tab-undock",()=>moveBack(server,tab),`Вернуть ${caption} в верхние вкладки`);back.title="Вернуть в верхние вкладки";back.disabled=state.busy;row.append(back);}
  row.addEventListener("auxclick",event=>{if(event.button===1&&!close.disabled){event.preventDefault();close.click();}});
  row.append(close);return row;
}
async function moveBack(server,tab){const primary=server.geometry.groups.find(group=>group.primary);await choosePanel(null);await api.moveTab(server.id,tab.id,primary.id,"center",primary.tabs.length);}
function updateTabBadges(server){
  for(const row of document.querySelectorAll(".tab[data-tab-id]")){
    const group=server?.geometry?.groups.find(item=>item.id===row.parentElement?.dataset.groupId);
    const tab=tabById(server,row.dataset.tabId),badge=row.querySelector(".native-tab-unread"),control=row.querySelector(".tab-select");if(!tab||!badge||!control||!group)continue;
    const selected=tab.id===group.activeTabId;row.classList.toggle("selected",selected);if(control.getAttribute("aria-selected")!==String(selected))control.setAttribute("aria-selected",String(selected));
    for(const button of row.querySelectorAll("button"))if(button.disabled!==Boolean(state.busy))button.disabled=Boolean(state.busy);
    const count=Number.isSafeInteger(tab.unread)&&tab.unread>0?tab.unread:0,text=count>99?"99+":String(count);
    if(badge.hidden!==!count)badge.hidden=!count;if(badge.textContent!==text)badge.textContent=text;
    if(group.primary){const slot=row.querySelector(".native-tab-unread-slot"),title=control.querySelector(".top-tab-title");if(slot&&slot.hidden!==!count)slot.hidden=!count;if(title)title.toggleAttribute("data-clipped",title.scrollWidth>title.clientWidth+1);}
    const caption=tabCaption(tab),label=count?`${caption} · ${count} непрочитанных`:caption;
    if(control.getAttribute("aria-label")!==label)control.setAttribute("aria-label",label);if(control.title!==label)control.title=label;
  }
}
function updateTopFade(){const strip=$("tab-strip"),left=strip.scrollLeft,right=strip.scrollWidth-strip.clientWidth-left;strip.toggleAttribute("data-fade-start",left>1);strip.toggleAttribute("data-fade-end",right>1);}
function layoutTopTabs(){
  if(gesture||settling)return;
  const server=active(),group=server?.geometry?.groups.find(item=>item.primary),count=group?.tabs.length??0,wrap=$("top-tabs"),strip=$("tab-strip"),plus=$("add-tab");
  const desired=topWidths.desired(count,state.preferredTopTabWidth);wrap.style.setProperty("--top-tabs-desired",`${desired}px`);
  const available=Math.max(0,wrap.clientWidth-plus.getBoundingClientRect().width-3),layout=topWidths.layout(count,state.preferredTopTabWidth,available);
  strip.style.setProperty("--top-tab-width",`${layout.width}px`);strip.style.setProperty("--top-tabs-viewport",`${layout.strip}px`);strip.toggleAttribute("data-compact",Boolean(count)&&layout.width<topWidths.COMPACT);
  for(const title of strip.querySelectorAll(".top-tab-title"))title.toggleAttribute("data-clipped",title.scrollWidth>title.clientWidth+1);
  const key=JSON.stringify([server?.id,group?.activeTabId,count,layout.width,layout.strip]);
  if(key!==topGeometryKey){topGeometryKey=key;const row=group?.activeTabId&&[...strip.querySelectorAll(":scope > .tab")].find(el=>el.dataset.tabId===group.activeTabId);if(row){const r=row.getBoundingClientRect(),box=strip.getBoundingClientRect();if(r.left<box.left)strip.scrollLeft-=box.left-r.left;else if(r.right>box.right)strip.scrollLeft+=r.right-box.right;}}
  updateTopFade();
}
function scheduleTopLayout(){if(topRenderRAF)return;topRenderRAF=requestAnimationFrame(()=>{topRenderRAF=0;layoutTopTabs();});}
function renderDock(server){
  const canvas=$("dock-canvas"),geometry=server?.geometry;canvas.hidden=Boolean(panel)||!geometry;
  // Unrelated notifications (theme, updates, duplicate resize) must not detach
  // a live pointer/focused control before pointerdown or during keyboard input.
  const key=JSON.stringify([server?.id,geometry?.collapsed,geometry?.panes.map(({rect,content,focused,activeTabId,...pane})=>({...pane,...(!pane.loaded?{activeTabId}:{} )})),geometry?.splitters.map(({id,axis})=>({id,axis})),server?.tabs.map(({unread,...tab})=>tab)]);
  if(key===dockKey&&geometry){
    for(const pane of geometry.panes){const node=canvas.querySelector(`[data-pane-id="${pane.id}"]`);if(node){rectStyle(node,pane.rect);node.classList.toggle("focused",pane.focused);}}
    for(const split of geometry.splitters){const node=canvas.querySelector(`[data-split-id="${split.id}"]`);if(node){rectStyle(node,split.rect);node.setAttribute("aria-valuenow",String(Math.round(split.ratio*100)));}}
    return;
  }
  if(key===dockKey)return;dockKey=key;canvas.replaceChildren();
  if(!geometry)return;
  for(const pane of geometry.panes){
    const area=document.createElement("section");area.className=`dock-pane${pane.focused?" focused":""}`;area.dataset.paneId=pane.id;rectStyle(area,pane.rect);
    if(pane.header){
      const head=document.createElement("div");head.className="dock-pane-header";
      if(pane.primary){const caption=document.createElement("span");caption.className="dock-primary-caption";caption.textContent=geometry.collapsed?"Основная область · компактный режим":"Основная область";head.append(caption);}
      else{const strip=document.createElement("div");strip.className="dock-pane-tabs";strip.dataset.groupId=pane.id;strip.setAttribute("role","tablist");strip.setAttribute("aria-label","Вкладки рабочей области");for(const id of pane.tabs){const tab=tabById(server,id);if(tab)strip.append(renderTab(server,pane,tab));}head.append(strip);}
      area.append(head);
    }
    const empty=document.createElement("div");empty.className="dock-placeholder";empty.style.top=`${pane.header}px`;empty.hidden=pane.loaded;
    const title=document.createElement("strong");title.textContent=tabCaption(tabById(server,pane.activeTabId));
    const note=document.createElement("small");note.textContent=pane.error?human(pane.error):pane.activeTabId?"Рабочая область":"Пустая область";
    empty.append(title,note);
    if(!pane.activeTabId)empty.append(button("＋ Новая вкладка","quiet",()=>api.addTab(server.id)));
    else if(!pane.loaded)empty.append(button(pane.error?"Повторить":"Открыть","quiet",async()=>{await api.selectTab(server.id,pane.activeTabId);if(pane.error)await api.reload();}));
    area.append(empty);canvas.append(area);
  }
  for(const split of geometry.splitters){
    const handle=document.createElement("div");handle.className="dock-splitter";handle.dataset.splitId=split.id;handle.dataset.axis=split.axis;handle.tabIndex=0;
    handle.setAttribute("role","separator");handle.setAttribute("aria-label","Изменить размер рабочих областей");handle.setAttribute("aria-orientation",split.axis==="x"?"vertical":"horizontal");
    handle.setAttribute("aria-valuemin",String(Math.round(split.minRatio*100)));handle.setAttribute("aria-valuemax",String(Math.round(split.maxRatio*100)));handle.setAttribute("aria-valuenow",String(Math.round(split.ratio*100)));
    handle.title="Перетаскивайте для изменения размера; также работают стрелки клавиатуры";rectStyle(handle,split.rect);
    handle.addEventListener("keydown",event=>{
      const minus=split.axis==="x"?"ArrowLeft":"ArrowUp",plus=split.axis==="x"?"ArrowRight":"ArrowDown";
      if(event.key!==minus&&event.key!==plus)return;event.preventDefault();void run(async()=>{await api.resizeSplit(server.id,split.id,(active()?.geometry?.splitters.find(item=>item.id===split.id)?.ratio??split.ratio)+(event.key===minus?-.05:.05));document.querySelector(`[data-split-id="${split.id}"]`)?.focus();});
    });canvas.append(handle);
  }
}
function renderLayoutPanel(server){
  const groups=$("layout-groups"),target=$("layout-target"),value=target.value;groups.replaceChildren();target.replaceChildren();
  if(!server?.geometry)return;
  for(const group of server.geometry.groups){
    const label=group.primary?"Верхние вкладки":tabCaption(tabById(server,group.activeTabId));
    const option=document.createElement("option");option.value=group.id;option.textContent=label;target.append(option);
    const row=document.createElement("div");row.className="layout-group-row";const name=document.createElement("strong");name.textContent=label;row.append(name);
    for(const id of group.tabs){const tab=tabById(server,id);if(tab){const control=button(tabCaption(tab),`quiet${id===server.activeTabId?" selected":""}`,async()=>{await choosePanel(null);await api.selectTab(server.id,id);});addTabIcon(control,tab);control.disabled=state.busy;row.append(control);}}
    groups.append(row);
  }
  const group=focusedGroup(server),index=group?.tabs.indexOf(server.activeTabId)??-1;
  target.value=server.geometry.groups.some(item=>item.id===value)?value:group?.id||server.geometry.primaryGroupId;
  $("layout-current").textContent=geometryText(server);
  for(const control of document.querySelectorAll("[data-dock-placement]"))control.disabled=!group||state.busy;
  $("layout-undock").disabled=!group||group.primary||state.busy;$("layout-earlier").disabled=index<=0||state.busy;$("layout-later").disabled=!group||index<0||index>=group.tabs.length-1||state.busy;
}
function geometryText(server){return `${tabCaption(tabById(server,server.activeTabId))}${server.geometry.collapsed?" · Компактный режим: увеличьте окно, чтобы увидеть все области.":""}`;}
for(const control of document.querySelectorAll("[data-dock-placement]"))control.addEventListener("click",()=>void run(async()=>{
  const server=active(),group=server?.geometry.groups.find(item=>item.id===$("layout-target").value);if(!group)return;
  await choosePanel(null);await api.moveTab(server.id,server.activeTabId,group.id,control.dataset.dockPlacement,group.tabs.length);
}));
$("layout-undock").addEventListener("click",()=>void run(()=>{const server=active();return moveBack(server,tabById(server,server.activeTabId));}));
for(const [id,direction] of [["layout-earlier",-1],["layout-later",1]])$(id).addEventListener("click",()=>void run(async()=>{
  const server=active(),group=focusedGroup(server),index=group.tabs.indexOf(server.activeTabId);await choosePanel(null);
  await api.moveTab(server.id,server.activeTabId,group.id,"center",index+(direction<0?-1:2));
}));
function inRect(x,y,rect){return x>=rect.x&&y>=rect.y&&x<=rect.x+rect.width&&y<=rect.y+rect.height;}
function captureTargets(server){
  return {geometry:structuredClone(server.geometry),strips:[$("tab-strip"),...document.querySelectorAll(".dock-pane-tabs")].map(strip=>({group:strip.dataset.groupId,box:strip.getBoundingClientRect().toJSON(),scroll:strip.scrollLeft,rows:[...strip.querySelectorAll(":scope > .tab")].map(row=>row.getBoundingClientRect().toJSON())}))};
}
function insertion(snapshot,x){
  const {box,rows}=snapshot,strip=[$("tab-strip"),...document.querySelectorAll(".dock-pane-tabs")].find(s=>s.dataset.groupId===snapshot.group);
  if(strip){if(x<box.left+20)strip.scrollLeft-=8;else if(x>box.right-20)strip.scrollLeft+=8;}
  const shift=(strip?.scrollLeft??snapshot.scroll)-snapshot.scroll;
  let index=rows.findIndex(r=>x<r.left-shift+r.width/2);if(index<0)index=rows.length;
  const r=index<rows.length?rows[index]:rows.at(-1),left=Math.max(box.left,Math.min(box.right-3,(index<rows.length?r?.left??box.left:r?.right??box.left)-shift));
  return {index,rect:{x:left,y:box.top+2,width:4,height:Math.max(18,box.height-4)}};
}
function tabTarget(x,y){
  // Hit-test the original layout, not the speculative layout that moves under
  // the pointer. Otherwise docking would oscillate as the split is previewed.
  const {geometry,strips}=gesture?.targets||{};if(!geometry)return null;
  for(const strip of strips){if(!inRect(x,y,strip.box))continue;
    return {group:strip.group,placement:"center",...insertion(strip,x),kind:"insert"};}
  for(const pane of geometry.panes){
    const r=pane.rect;if(!inRect(x,y,r))continue;
    const group=geometry.groups.find(g=>g.id===pane.id);
    const dx=Math.min(90,r.width*.25),dy=Math.min(90,r.height*.25),distances=[
      ["left",(x-r.x)/dx],["right",(r.x+r.width-x)/dx],["top",(y-r.y)/dy],["bottom",(r.y+r.height-y)/dy]
    ].sort((a,b)=>a[1]-b[1]);
    const placement=y<pane.content.y?"center":distances[0][1]<=1?distances[0][0]:"center";
    let rect={...r},blocked=false;
    if(placement==="left"||placement==="right"){rect.width=(r.width-geometry.gap)/2;if(placement==="right")rect.x=r.x+r.width-rect.width;blocked=r.width<2*geometry.minPaneWidth+geometry.gap;}
    if(placement==="top"||placement==="bottom"){rect.height=(r.height-geometry.gap)/2;if(placement==="bottom")rect.y=r.y+r.height-rect.height;blocked=r.height<2*geometry.minPaneHeight+geometry.gap;}
    // Dropping the sole tab back on its own secondary edge would create a meaningless empty pane.
    if(placement!=="center"&&!group.primary&&group.tabs.length===1&&group.tabs[0]===gesture?.tabId)blocked=true;
    return {group:pane.id,placement,index:group.tabs.length,rect,blocked,kind:"pane"};
  }
  return null;
}
function showPreview(target){
  const preview=$("drop-preview");preview.hidden=!target;if(!target)return;
  preview.className=target.blocked?"blocked":target.kind==="insert"?"insert":target.kind==="resize"?"resize":"";rectStyle(preview,target.rect);
  const labels={left:"Слева",right:"Справа",top:"Сверху",bottom:"Снизу",center:"Объединить"};preview.firstElementChild.textContent=target.blocked?"Недостаточно места":target.kind==="pane"?labels[target.placement]:"";
}
function traceGesture(g,event,details={}){
  g.trace.push({event,...details});
  if(g.trace.length>12)g.trace.shift();
  document.body.dataset.dockTrace=JSON.stringify(g.trace);
}
function clearPlaceholder(g){if(g.sourceRow?.dataset.dragPlaceholder===g.token)delete g.sourceRow.dataset.dragPlaceholder;}
function releaseGesture(g,keepPlaceholder=false){
  clearTimeout(g.recoveryTimer);
  try{if(document.body.hasPointerCapture(g.pointerId))document.body.releasePointerCapture(g.pointerId);if(g.pressOwner?.hasPointerCapture(g.pointerId))g.pressOwner.releasePointerCapture(g.pointerId);}catch{}
  if(!keepPlaceholder)clearPlaceholder(g);
  document.body.classList.remove("dock-dragging","dock-resizing");delete document.body.dataset.resizeAxis;delete document.body.dataset.dockCapture;delete document.body.dataset.dockToken;delete document.body.dataset.dockNativeReady;delete document.body.dataset.dockHeld;showPreview(null);
}
function cancelGesture(reason="cancelled"){
  const g=gesture;if(!g)return;
  gesture=null;cancelledPointerId=g.pointerId;suppressClickUntil=performance.now()+150;traceGesture(g,"cancel",{reason});document.body.dataset.dockCancelReason=reason;
  const animate=g.kind==="tab"&&g.activated&&reason==="escape";
  releaseGesture(g,animate);if(g.activated)void g.ready.catch(()=>{}).then(()=>api.setDrag(false,g.token,undefined,undefined,animate)).catch(()=>{}).finally(()=>{if(animate)setTimeout(()=>clearPlaceholder(g),matchMedia("(prefers-reduced-motion: reduce)").matches?0:190);});else render();
}
function awaitCaptureRecovery(g,reason){
  if(gesture!==g)return;
  traceGesture(g,"capture-lost",{reason});
  // Electron/Windows can release DOM capture when a pointer crosses native
  // non-client chrome or the hidden guest child view loses focus. The shell
  // covers the content; keep it visible briefly for the next real held move.
  document.body.dataset.dockCapture="recovering";
  if(!g.recoveryTimer)g.recoveryTimer=setTimeout(()=>{if(gesture===g)cancelGesture("capture-timeout");},!g.activated&&g.held?1200:700);
}
function recoverCapture(g,event){
  if(!(event.buttons&1)){
    // Windows can deliver a queued hover (buttons=0) while the native child
    // views are being hidden after pointerdown. Never move or commit from it.
    // A real held move must prove the gesture; an actual release still ends it.
    traceGesture(g,"unheld-move",{x:event.clientX,y:event.clientY,buttons:event.buttons,trusted:event.isTrusted,held:Boolean(g.held)});
    g.unheld=true;g.target=null;showPreview(null);if(g.activated&&g.kind==="tab")scheduleTabPreview(g);awaitCaptureRecovery(g,g.held?"unheld-during-drag":"startup-unheld");return false;
  }
  g.unheld=false;
  if(!g.held){g.held=true;document.body.dataset.dockHeld="true";traceGesture(g,"held-move",{x:event.clientX,y:event.clientY,buttons:event.buttons,trusted:event.isTrusted});}
  if(!g.activated){
    if(g.recoveryTimer){clearTimeout(g.recoveryTimer);g.recoveryTimer=undefined;traceGesture(g,"capture-recovered",{x:event.clientX,y:event.clientY,captured:Boolean(g.pressOwner?.hasPointerCapture(g.pointerId))});}
    document.body.dataset.dockCapture="pending";return true;
  }
  if(g.recoveryTimer||!document.body.hasPointerCapture(g.pointerId)){
    clearTimeout(g.recoveryTimer);g.recoveryTimer=undefined;
    try{document.body.setPointerCapture(g.pointerId);}catch{}
    // A real pointermove still reaches this shell (all guests remain hidden).
    // If recapture fails, keep the same gesture, not a synthetic drag.
    const captured=document.body.hasPointerCapture(g.pointerId);document.body.dataset.dockCapture="ready";traceGesture(g,"capture-recovered",{x:event.clientX,y:event.clientY,captured});
    if(!captured)awaitCaptureRecovery(g,"recapture-pending");
  }
  return true;
}
function beginGesture(event){
  if(!event.isTrusted)return;
  if(event.button===0&&!gesture){cancelledPointerId=null;suppressClickUntil=0;}
  const grip=event.target.closest("[data-dock-tab]"),handle=event.target.closest("[data-split-id]"),server=active();if(!grip&&!handle)return;
  if(event.button!==0||gesture||settling||working||state.busy||panel||!server){document.body.dataset.dockStartIgnored=JSON.stringify({button:event.button,gesture:Boolean(gesture),working,busy:state.busy,panel,server:Boolean(server)});return;}
  delete document.body.dataset.dockStartIgnored;
  const split=handle?server.geometry.splitters.find(item=>item.id===handle.dataset.splitId):null;if(handle&&!split)return;
  event.preventDefault();
  const g={kind:grip?"tab":"split",token:crypto.randomUUID(),width:innerWidth,height:innerHeight,serverId:server.id,tabId:grip?.dataset.dockTab,splitId:split?.id,pointerId:event.pointerId,x:event.clientX,y:event.clientY,moved:false,activated:false,target:null,ratio:split?.ratio,trace:[],pressOwner:grip||handle,targets:grip?captureTargets(server):null};
  if(grip){g.sourceRow=grip.closest(".tab");const r=g.sourceRow?.getBoundingClientRect();if(!r)return;g.source={x:Math.max(0,Math.min(innerWidth-r.width,r.x)),y:Math.max(0,Math.min(innerHeight-r.height,r.y)),width:r.width,height:r.height};g.gripX=Math.max(0,Math.min(r.width,event.clientX-r.x));g.gripY=Math.max(0,Math.min(r.height,event.clientY-r.y));}
  gesture=g;delete document.body.dataset.dockCancelReason;document.body.dataset.dockToken=g.token;
  // Pending press is not a drag. Capture locally so a real release cannot
  // become a second synthesized click. No native IPC, views, or chrome change.
  try{g.pressOwner.setPointerCapture(event.pointerId);}catch{}
  traceGesture(g,"press",{x:event.clientX,y:event.clientY,captured:g.pressOwner.hasPointerCapture(event.pointerId)});
  document.body.dataset.dockCapture="pending";
}
function activateGesture(g){
  if(g.activated)return;g.activated=true;g.moved=true;
  if(g.sourceRow)g.sourceRow.dataset.dragPlaceholder=g.token;
  document.body.classList.add(g.kind==="tab"?"dock-dragging":"dock-resizing");if(g.kind==="split")document.body.dataset.resizeAxis=active()?.geometry?.splitters.find(item=>item.id===g.splitId)?.axis||"x";
  const region=getComputedStyle($("title-drag-space")).getPropertyValue("-webkit-app-region");
  try{document.body.setPointerCapture(g.pointerId);}catch{}
  traceGesture(g,"begin",{region,captured:document.body.hasPointerCapture(g.pointerId)});
  g.ready=api.setDrag(true,g.token,g.splitId,g.tabId);void g.ready.then(()=>{
    if(gesture===g){document.body.dataset.dockNativeReady="true";document.body.dataset.dockCapture=g.recoveryTimer?"recovering":"ready";traceGesture(g,"native-ready");}
  }).catch(error=>{if(gesture===g){cancelGesture("native-ack");showMessage(human(error));}});
}
function updateGestureTarget(g,event){
  if(!g.activated){if(Math.hypot(event.clientX-g.x,event.clientY-g.y)<=5)return true;activateGesture(g);}
  if(g.kind==="tab"){
    g.target=tabTarget(event.clientX,event.clientY);
    if(g.target?.placement==="center"){
      const group=g.targets.geometry.groups.find(x=>x.id===g.target.group),at=group?.tabs.indexOf(g.tabId)??-1;
      if(at>=0&&(g.target.index>at?g.target.index-1:g.target.index)===at)g.target=null;
    }
    const current=g.sourceRow?.getBoundingClientRect();if(current)g.source={x:Math.max(0,Math.min(innerWidth-current.width,current.x)),y:Math.max(0,Math.min(innerHeight-current.height,current.y)),width:current.width,height:current.height};
    g.visual={source:g.source,x:event.clientX,y:event.clientY,gripX:g.gripX,gripY:g.gripY,kind:g.target?.kind||"none",indicator:g.target?.kind==="insert"?g.target.rect:null};
    showPreview(g.target?.kind==="insert"&&!g.target.blocked?g.target:null);scheduleTabPreview(g);return true;
  }
  const geometry=active()?.geometry,split=geometry?.splitters.find(item=>item.id===g.splitId);if(!split){cancelGesture("split-removed");return false;}
  const horizontal=split.axis==="x",r=split.container,gap=geometry.gap,extent=(horizontal?r.width:r.height)-gap;
  g.ratio=Math.max(split.minRatio,Math.min(split.maxRatio,((horizontal?event.clientX-r.x:event.clientY-r.y)-gap/2)/extent));
  schedulePreview(g);
  return true;
}
function scheduleTabPreview(g){
  if(g.previewTask||gesture!==g)return;
  const target=g.target&&!g.target.blocked?g.target:null,visual=g.visual?{...g.visual,kind:target?.kind||"none",indicator:target?.kind==="insert"?target.rect:null}:null;
  if(!visual)return;
  const key=JSON.stringify([target?.group,target?.placement,target?.index,visual]);
  if(g.previewKey===key)return;g.previewKey=key;
  g.previewTask=g.ready.then(()=>{if(gesture===g)return api.previewTab(g.token,target?.group??null,target?.placement,target?.index,visual);})
    .catch(()=>{if(gesture===g)cancelGesture("preview-failed");})
    .finally(()=>{g.previewTask=null;if(gesture===g)scheduleTabPreview(g);});
}
function schedulePreview(g){
  // At most one preview IPC is outstanding. The newest pointer coordinate
  // replaces intermediate ones, without depending on paint/timer throttling.
  if(g.previewTask||gesture!==g)return;
  const ratio=g.ratio;
  g.previewTask=g.ready.then(()=>{if(gesture===g)return api.previewSplit(g.token,ratio);})
    .catch(()=>{if(gesture===g)cancelGesture("preview-failed");})
    .finally(()=>{g.previewTask=null;if(gesture===g&&g.ratio!==ratio)schedulePreview(g);});
}
function moveGesture(event){
  const g=gesture;if(!g||!event.isTrusted||event.pointerId!==g.pointerId)return;event.preventDefault();
  if(!recoverCapture(g,event))return;
  updateGestureTarget(g,event);
}
async function finishGesture(event){
  const g=gesture;if(!g||!event.isTrusted||event.pointerId!==g.pointerId)return;event.preventDefault();
  // Only release at the real final pointer coordinates can commit a drop.
  // Never reuse a stale preview after temporary loss of capture.
  if(!g.activated){
    // Short click (including a small hand tremor) selects only once. A long
    // stationary hold never activates native drag either.
    if(!event.isTrusted||Math.hypot(event.clientX-g.x,event.clientY-g.y)>5){cancelGesture("startup-released");return;}
    traceGesture(g,"click-release",{x:event.clientX,y:event.clientY});gesture=null;releaseGesture(g);suppressClickUntil=performance.now()+150;render();
    if(g.kind==="tab")void run(async()=>{await choosePanel(null);await api.selectTab(g.serverId,g.tabId);});return;
  }
  if(g.held&&g.unheld){cancelGesture("unheld-release");return;}
  if(!g.held){
    // A genuine short click may finish even if the native startup emitted a
    // queued hover; without any held movement it must never move a tab.
    if(Math.hypot(event.clientX-g.x,event.clientY-g.y)>5){cancelGesture("startup-released");return;}
  }else if(!updateGestureTarget(g,event))return;
  traceGesture(g,"finish",{x:event.clientX,y:event.clientY});
  if(g.kind==="tab")settling=g;
  let returning=g.kind==="tab"&&(!g.target||g.target.blocked);
  gesture=null;releaseGesture(g,g.kind==="tab");suppressClickUntil=performance.now()+150;setWorking(true);
  try{
    await g.ready;
    // Do not let a queued preview overtake the committed release coordinate.
    if(g.previewTask)await g.previewTask;
    if((await api.getState()).dragToken!==g.token)return;
    if(g.kind==="tab"&&g.moved&&g.target&&!g.target.blocked)await api.moveTab(g.serverId,g.tabId,g.target.group,g.target.placement,g.target.index,g.token);
    else if(g.kind==="split"&&g.moved)await api.resizeSplit(g.serverId,g.splitId,g.ratio,g.token);
  }catch(error){returning=g.kind==="tab";showMessage(human(error));}finally{
    await api.setDrag(false,g.token,undefined,undefined,returning).catch(()=>{});
    if(returning&&!matchMedia("(prefers-reduced-motion: reduce)").matches)await new Promise(resolve=>setTimeout(resolve,190));
    if(settling===g)settling=null;clearPlaceholder(g);setWorking(false);render();
  }

}
api.onDragInput((token,input)=>{
  const g=gesture;if(!g?.activated||g.token!==token||!input||!["up","move"].includes(input.type)||!Number.isFinite(input.x)||!Number.isFinite(input.y))return;
  const event={pointerId:g.pointerId,clientX:input.x,clientY:input.y,buttons:input.held?1:0,isTrusted:true,preventDefault(){}};
  traceGesture(g,"native-guest-input",{type:input.type,x:input.x,y:input.y,held:input.held});
  if(input.type==="up")void finishGesture(event);else moveGesture(event);
});
document.addEventListener("pointerdown",beginGesture);document.addEventListener("pointermove",moveGesture);document.addEventListener("pointerup",event=>{
  if(!gesture&&event.pointerId===cancelledPointerId){cancelledPointerId=null;suppressClickUntil=performance.now()+150;event.preventDefault();return;}
  void finishGesture(event);
});
document.addEventListener("pointercancel",event=>{if(gesture?.pointerId===event.pointerId)cancelGesture("pointercancel");});
document.addEventListener("lostpointercapture",event=>{const g=gesture;if(g?.pointerId===event.pointerId&&((g.activated&&event.target===document.body&&!document.body.hasPointerCapture(event.pointerId))||(!g.activated&&event.target===g.pressOwner&&!g.pressOwner.hasPointerCapture(event.pointerId))))awaitCaptureRecovery(g,"lostpointercapture");});
window.addEventListener("blur",()=>{if(gesture)awaitCaptureRecovery(gesture,"blur");});
document.addEventListener("click",event=>{if(event.detail>0&&performance.now()<suppressClickUntil&&event.target.closest("[data-dock-tab],[data-split-id]")){event.preventDefault();event.stopImmediatePropagation();}},true);
function render(){
  const server=active();document.documentElement.dataset.theme=state.theme==="light"?"light":"dark";
  if(state.prepareFocus&&gesture)cancelGesture("prepare-focus");
  if(state.prepareFocus&&panel){
    panel=null;$("shell-surface").dataset.panel="";$("app-panel").hidden=$("server-panel").hidden=$("connection-panel").hidden=$("layout-panel").hidden=true;
    $("app-menu").setAttribute("aria-expanded","false");$("server-menu").setAttribute("aria-expanded","false");$("layout-menu").setAttribute("aria-expanded","false");
    $("shell-surface").hidden=true;$("dock-canvas").hidden=false;
  }
  $("server-name").textContent=server?.label||"Сервер";
  $("server-menu").title=server?.label||"Выберите сервер";
  $("server-menu").setAttribute("aria-label",server?.label?`Выбрать сервер: ${server.label}`:"Выбрать сервер");
  $("app-menu").disabled=$("server-menu").disabled=Boolean(state.prepareFocus);
  $("layout-menu").disabled=!server||state.busy;
  $("add-tab").disabled=!server||state.busy;
  $("reload").disabled=!server||state.busy;
  $("check-updates").disabled=!server?.ready||state.busy;
  $("restore-cache").disabled=!server?.ready||state.busy;
  const tabs=$("tab-strip"),primary=server?.geometry?.groups.find(group=>group.primary);
  const key=JSON.stringify([server?.id,primary?.id,primary?.tabs.map(id=>{const {unread,...tab}=tabById(server,id)||{};return tab;})]);
  if(key!==headerKey){
    headerKey=key;const scroll=tabs.scrollLeft;tabs.replaceChildren();tabs.dataset.groupId=primary?.id||"";
    if(primary)for(const id of primary.tabs){const tab=tabById(server,id);if(tab)tabs.append(renderTab(server,primary,tab));}
    tabs.scrollLeft=scroll;
  }
  renderDock(server);updateTabBadges(server);renderLayoutPanel(server);layoutTopTabs();scheduleTopLayout();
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
    const descriptions={checking:"Проверка обновления…",confirming:"Подтвердите обновление",downloading:"Скачивание…",retrying:"Восстановление связи…",verifying:"Проверка пакета…",caching:"Сохранение проверенного пакета…",ready:"Готово к установке",installing:"Запуск установщика…"};
    const known=(progress.stage==="downloading"||progress.stage==="retrying")&&Number.isFinite(progress.received)&&Number.isFinite(progress.total)&&progress.total>0;
    const meter=native.querySelector("progress");
    if(known){meter.max=progress.total;meter.value=progress.received;}else meter.removeAttribute("value");
    const reasons={"cache-missing":"нет сохранённого пакета","cache-invalid":"кэш не прошёл проверку","cache-unavailable":"кэш недоступен","map-missing":"нет карты обновления","map-invalid":"карта не прошла проверку","insufficient-reuse":"недостаточно совпадений","range-failed":"не удалось скачать части","delta-failed":"частичное обновление недоступно"};
    const mode=progress.mode==="delta"?"Частичное обновление":progress.mode==="full"?"Полное обновление":"Обновление";
    const bytes=n=>n>=1e6?`${(n/1e6).toLocaleString("ru",{maximumFractionDigits:1})} МБ`:n>=1e3?`${Math.floor(n/1e3)} КБ`:`${n} Б`;
    const reason=progress.mode==="full"&&Object.hasOwn(reasons,progress.fallback)?` · ${reasons[progress.fallback]}`:"";
    const cache=progress.cache==="saved"?" · пакет сохранён для следующего обновления":progress.cache==="unavailable"?" · пакет не сохранён, следующее обновление может быть полным":"";
    $("native-progress-label").textContent=(known?`${mode} ${Math.floor(progress.received/progress.total*100)}% · ${bytes(progress.received)} / ${bytes(progress.total)} по сети${reason}`:(descriptions[progress.stage]||"Обновление…"))+cache;
  }
  const actionStatus=$("action-status");actionStatus.hidden=!state.error;actionStatus.textContent=state.error?human(state.error):"";actionStatus.title=actionStatus.textContent;
  if(state.error){$("connection-error").textContent=human(state.error);showMessage(human(state.error));if(!panel&&!hasPage())void choosePanel(server?"connection":"servers");}
  else if(!server&&!panel)void choosePanel("servers");
  else if(server&&!hasPage()&&!panel)void choosePanel("connection");
  else if(hasPage()&&panel==="connection")void choosePanel(null);
}
// Keep the gesture's originating DOM, including the focused grip, attached while
// native guest visibility changes publish new shell state. Rebuilding the dock
// here can cause Windows to lose the captured pointer when focus is transferred.
api.onState(value=>{
  state=value;
  if(gesture&&(value.prepareFocus||value.busy||value.activeServerId!==gesture.serverId||(gesture.confirmed&&value.dragToken!==gesture.token)))cancelGesture("native-ended");
  if(gesture&&value.dragToken===gesture.token)gesture.confirmed=true;
  if(settling)return;
  if(!gesture)render();
  else if(gesture.activated&&value.dragToken===gesture.token){if(gesture.kind==="split")renderDock(active());else updateTabBadges(active());}
});
async function openToolbarContext(kind,id){
 if(!hasPage()||panel)return choosePanel(panel===kind&&active()?null:kind);
 if(!state.contextMenus||!api.openContext)return choosePanel(kind); // non-Windows and existing static shell fixture
 const control=$(id),r=control.getBoundingClientRect();contextOpen=kind;control.setAttribute("aria-expanded","true");
 try{await api.openContext(kind,{left:r.left,right:r.right,top:r.top,bottom:r.bottom});}catch(error){contextOpen=null;control.setAttribute("aria-expanded","false");throw error;}
}
for(const type of ["pointerdown","pointerup","mousedown","mouseup","click"])document.addEventListener(type,event=>{if(!contextOpen)return;event.preventDefault();event.stopImmediatePropagation();if(type==="click")void api.dismissContext().catch(()=>{});},true);
api.onContextDismissed?.((kind,restore)=>{contextOpen=null;const control=$(kind==="app"?"app-menu":"server-menu");control.setAttribute("aria-expanded","false");if(restore&&document.hasFocus())control.focus();});
api.onContextForm?.((action,id)=>void run(async()=>{await choosePanel("servers");if(action==="add-form")$("show-add").click();else if(action==="rename-form"){const item=state.servers.find(s=>s.id===id);if(!item)return;renameId=id;$("rename-label").value=item.label;$("rename-form").hidden=false;$("rename-label").focus();}}));
$("app-menu").addEventListener("click",()=>void run(()=>openToolbarContext("app","app-menu")));
$("server-menu").addEventListener("click",()=>void run(()=>openToolbarContext("servers","server-menu")));
$("layout-menu").addEventListener("click",()=>void run(()=>choosePanel(panel==="layout"?null:"layout")));
for(const close of document.querySelectorAll(".dismiss-panel"))close.addEventListener("click",()=>void run(()=>choosePanel(active()?null:"servers")));
$("open-chooser").addEventListener("click",()=>void run(()=>choosePanel("servers")));
$("add-tab").addEventListener("click",()=>void run(async()=>{if(active()){await choosePanel(null);await api.addTab(active().id);}}));
$("reload").addEventListener("click",()=>void run(async()=>{await choosePanel(null);await api.reload();}));
$("retry").addEventListener("click",()=>void run(async()=>{await choosePanel(null);await api.reload();}));
$("check-updates").addEventListener("click",()=>void run(async()=>{await choosePanel(null);await api.checkUpdates();}));
$("restore-cache").addEventListener("click",()=>void run(async()=>{await choosePanel(null);await api.restoreCache();}));
$("about").addEventListener("click",()=>void run(()=>api.about()));
$("show-add").addEventListener("click",()=>{$("add-form").hidden=false;$("confirm-form").hidden=true;$("address").focus();});
$("address").addEventListener("input",()=>{confirmToken=null;$("confirm-form").hidden=true;});
$("add-form").addEventListener("submit",event=>{event.preventDefault();void run(async()=>{const result=await api.probe($("address").value);confirmToken=result.token;$("confirmed-name").textContent=result.name;$("confirmed-origin").textContent=result.origin;$("label").value=result.name;$("confirm-form").hidden=false;$("label").focus();});});
$("confirm-form").addEventListener("submit",event=>{event.preventDefault();void run(async()=>{if(!confirmToken)throw new Error("probe-expired");await api.addServer(confirmToken,$("label").value);await choosePanel(null);confirmToken=null;$("add-form").hidden=true;$("confirm-form").hidden=true;$("address").value="";});});
$("rename-form").addEventListener("submit",event=>{event.preventDefault();void run(async()=>{await api.renameServer(renameId,$("rename-label").value);$("rename-form").hidden=true;renameId=null;});});
window.addEventListener("keydown",event=>{if(event.key==="Escape"&&contextOpen){event.preventDefault();void api.dismissContext().catch(()=>{});}else if(event.key==="Escape"&&gesture){cancelGesture("escape");event.preventDefault();}else if(event.key==="Escape"&&panel&&active())void run(()=>choosePanel(null));});
// Electron's native overlay provides the actual usable title bar rectangle. The CSS
// fallback conservatively reserves the standard Windows caption area until geometry arrives.
function captionGeometry(){
  const rect=navigator.windowControlsOverlay?.getTitlebarAreaRect();
  if(rect?.width>0){$("toolbar").style.width=`${rect.width}px`;$("toolbar").style.marginLeft=`${rect.x}px`;}
}
$("tab-strip").addEventListener("scroll",updateTopFade,{passive:true});
$("tab-strip").addEventListener("wheel",event=>{const strip=$("tab-strip");if(gesture||event.deltaX||!event.deltaY||strip.scrollWidth<=strip.clientWidth)return;const before=strip.scrollLeft,unit=event.deltaMode===1?16:event.deltaMode===2?strip.clientWidth:1;strip.scrollLeft+=event.deltaY*unit;if(strip.scrollLeft!==before)event.preventDefault();},{passive:false});
new ResizeObserver(scheduleTopLayout).observe($("top-tabs"));
navigator.windowControlsOverlay?.addEventListener("geometrychange",captionGeometry);window.addEventListener("resize",()=>{if(gesture&&(gesture.width!==innerWidth||gesture.height!==innerHeight))cancelGesture("viewport-resize");captionGeometry();});captionGeometry();
api.getState().then(value=>{state=value;render();}).catch(error=>showMessage(human(error)));
