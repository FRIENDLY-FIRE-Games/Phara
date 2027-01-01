/** Truthful account quiet hours for verified optional Workspace alerts only.
 * Absent capability is inert. Never claim call or all-Messenger suppression.
 */
type Identity={accountId:number;serverScope:string;epoch:number};
type Capability={version:1;accountId:number;scope:string;surface:"workspace-optional-alerts"};
type Schedule={enabled:boolean;zone:string;startMinute:number;endMinute:number};
type Snapshot={serverScope:string;accountId:number;surface:"workspace-optional-alerts";globalGeneration:number;recipientGeneration:number;globalVersion:number;personalVersion:number;availabilityRevision:number;overridden:boolean;schedule:Schedule;mandatory:boolean;globalSchedule:Schedule;pendingWriterReceipt:boolean};
const obj=(x:unknown):x is Record<string,unknown>=>!!x&&typeof x==="object"&&!Array.isArray(x);
const exact=(x:Record<string,unknown>,keys:string[])=>Object.keys(x).length===keys.length&&keys.every(k=>Object.hasOwn(x,k));
const uuid=(x:unknown):x is string=>typeof x==="string"&&/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(x)&&x!=="00000000-0000-0000-0000-000000000000";
const n=(x:unknown,min:number):x is number=>typeof x==="number"&&Number.isSafeInteger(x)&&x>=min&&x<Number.MAX_SAFE_INTEGER;
const same=(a:Identity|undefined,b:Identity|undefined)=>!!a&&!!b&&a.accountId===b.accountId&&a.serverScope===b.serverScope&&a.epoch===b.epoch;
const disabled:Schedule={enabled:false,zone:"UTC",startMinute:0,endMinute:0};
function schedule(x:unknown):Schedule|undefined{
 if(!obj(x)||!exact(x,["enabled","zone","startMinute","endMinute"])||typeof x.enabled!=="boolean"||typeof x.zone!=="string"||!n(x.startMinute,0)||!n(x.endMinute,0)||x.startMinute>=1440||x.endMinute>=1440)return;
 if(!x.enabled)return x.zone==="UTC"&&x.startMinute===0&&x.endMinute===0?{...disabled}:undefined;
 if(x.startMinute===x.endMinute||x.zone.length>64||!/^UTC$|^[A-Za-z][A-Za-z0-9_+-]*(\/[A-Za-z][A-Za-z0-9_+-]*)+$/.test(x.zone))return;
 try{new Intl.DateTimeFormat("en",{timeZone:x.zone});}catch{return;}
 return {enabled:true,zone:x.zone,startMinute:x.startMinute,endMinute:x.endMinute};
}
export function parseWorkspaceQuietCapability(raw:unknown,id:Identity|undefined):Capability|undefined{
 if(!id||!uuid(id.serverScope)||!n(id.accountId,1)||!n(id.epoch,0)||!obj(raw)||!exact(raw,["version","accountId","scope","surface"])||raw.version!==1||raw.accountId!==id.accountId||raw.scope!==id.serverScope||raw.surface!=="workspace-optional-alerts")return;
 return {version:1,accountId:id.accountId,scope:id.serverScope,surface:"workspace-optional-alerts"};
}
export function parseWorkspaceQuietSnapshot(raw:unknown,id:Identity|undefined):Snapshot|undefined{
 if(!id||!obj(raw)||!exact(raw,["serverScope","accountId","surface","globalGeneration","recipientGeneration","globalVersion","personalVersion","availabilityRevision","overridden","schedule","mandatory","globalSchedule","pendingWriterReceipt"])||raw.serverScope!==id.serverScope||raw.accountId!==id.accountId||raw.surface!=="workspace-optional-alerts"||!n(raw.globalGeneration,1)||!n(raw.recipientGeneration,1)||!n(raw.globalVersion,1)||!n(raw.personalVersion,0)||!n(raw.availabilityRevision,1)||typeof raw.overridden!=="boolean"||typeof raw.mandatory!=="boolean"||typeof raw.pendingWriterReceipt!=="boolean")return;
 const personal=schedule(raw.schedule),global=schedule(raw.globalSchedule);if(!personal||!global||!raw.overridden&&personal.enabled)return;
 return {serverScope:id.serverScope,accountId:id.accountId,surface:"workspace-optional-alerts",globalGeneration:raw.globalGeneration,recipientGeneration:raw.recipientGeneration,globalVersion:raw.globalVersion,personalVersion:raw.personalVersion,availabilityRevision:raw.availabilityRevision,overridden:raw.overridden,schedule:personal,mandatory:raw.mandatory,globalSchedule:global,pendingWriterReceipt:raw.pendingWriterReceipt};
}
const format=(m:number)=>String(Math.floor(m/60)).padStart(2,"0")+":"+String(m%60).padStart(2,"0");
const minutes=(s:string)=>/^\d{2}:\d{2}$/.test(s)?Number(s.slice(0,2))*60+Number(s.slice(3)):NaN;
export function setupWorkspaceQuietControl(parent:HTMLElement,identity:()=>Identity|undefined){
 let selected:Identity|undefined,root:HTMLElement|undefined,stop:AbortController|undefined,snapshot:Snapshot|undefined,generation=0;
 let refreshButton:HTMLButtonElement|undefined;
 function clear(){generation++;stop?.abort();stop=undefined;selected=undefined;snapshot=undefined;root?.remove();root=undefined;refreshButton=undefined;}
 function sync(raw:unknown){
  const id=identity(),cap=parseWorkspaceQuietCapability(raw,id);
  if(!id||!cap){clear();return;}
  if(same(selected,id)&&root?.isConnected)return;
  clear();selected={...id};
  const el=document.createElement("section");el.className="workspace-quiet-control";root=el;
  const title=document.createElement("h3");title.textContent="Тихие часы для всплывающих уведомлений Workspace";
  const scope=document.createElement("p");scope.textContent="Только дополнительные всплывающие уведомления об упоминаниях в Workspace. Звонки, уведомления мессенджера, сообщения и счётчики не меняются.";
  const own=document.createElement("select");for(const [v,label] of [["inherit","По общим настройкам"],["off","Выключены"],["on","Свой график"]]){const o=document.createElement("option");o.value=v;o.textContent=label;own.append(o);}
  const zone=document.createElement("input");zone.placeholder="UTC";zone.setAttribute("aria-label","Часовой пояс");
  const start=document.createElement("input"),end=document.createElement("input");for(const x of [start,end])x.type="time";start.setAttribute("aria-label","Начало");end.setAttribute("aria-label","Конец");
  const global=document.createElement("p"),status=document.createElement("p");status.setAttribute("role","status");status.setAttribute("aria-live","polite");
  const save=document.createElement("button"),refresh=document.createElement("button");save.type=refresh.type="button";save.textContent="Сохранить";refresh.textContent="Обновить";refreshButton=refresh;
  const controls=[own,zone,start,end,save];
  const disable=(v:boolean)=>{for(const ctl of controls)ctl.disabled=v;};
  disable(true);refresh.disabled=false;
  el.append(title,scope,global,own,zone,start,end,save,refresh,status);parent.append(el);
  function paint(value:Snapshot){
   snapshot=value;own.value=!value.overridden?"inherit":value.schedule.enabled?"on":"off";
   const basis=value.schedule.enabled?value.schedule:value.globalSchedule.enabled?value.globalSchedule:{enabled:true,zone:Intl.DateTimeFormat().resolvedOptions().timeZone||"UTC",startMinute:1320,endMinute:420};
   zone.value=basis.zone;start.value=format(basis.startMinute);end.value=format(basis.endMinute);
   global.textContent=value.globalSchedule.enabled?`Общий график: ${format(value.globalSchedule.startMinute)}–${format(value.globalSchedule.endMinute)}, ${value.globalSchedule.zone}`:"Общие тихие часы выключены.";
   disable(value.mandatory||value.pendingWriterReceipt);
   if(value.mandatory)status.textContent="Задан обязательный общий график.";
   else if(value.pendingWriterReceipt)status.textContent="Изменение сохранено. Ожидается подписанное подтверждение сервиса; нажмите «Обновить».";
   else status.textContent="Настройки подтверждены для подключённого сервиса.";
   if(!value.mandatory&&!value.pendingWriterReceipt){zone.disabled=start.disabled=end.disabled=own.value!=="on";}
  }
  async function run(body?:Record<string,unknown>){
   if(!same(selected,identity())||!selected||!root?.isConnected)return;
   stop?.abort();const controller=new AbortController();stop=controller;const g=++generation,actor={...selected};
   disable(true);refresh.disabled=true;
   try{
    const headers:Record<string,string>={"X-Phara-Account":String(actor.accountId),"X-Phara-Presence-Scope":actor.serverScope};if(body)headers["Content-Type"]="application/json";
    const response=await fetch("/api/auth/personal/workspace-quiet-review",{method:body?"PUT":"GET",credentials:"same-origin",cache:"no-store",headers,body:body?JSON.stringify(body):undefined,signal:controller.signal});
    if(!same(actor,identity())||g!==generation||controller.signal.aborted)return;
    if(response.status!==200&&response.status!==202)throw Error("unavailable");
    const value=parseWorkspaceQuietSnapshot(await response.json(),actor);
    if(!same(actor,identity())||g!==generation||controller.signal.aborted)return;
    if(!value||(response.status===202&&!value.pendingWriterReceipt))throw Error("unavailable");
    paint(value);
   }catch{if(g===generation&&!controller.signal.aborted&&same(actor,identity())){snapshot=undefined;disable(true);status.textContent="Не удалось подтвердить настройки. Обновите состояние перед повторной попыткой.";}}
   finally{if(g===generation&&!controller.signal.aborted)refresh.disabled=false;}
  }
  refresh.onclick=()=>void run();
  own.onchange=()=>{zone.disabled=start.disabled=end.disabled=own.value!=="on";};
  save.onclick=()=>{const v=snapshot;if(!v||v.mandatory||v.pendingWriterReceipt)return;const s=own.value==="on"?schedule({enabled:true,zone:zone.value.trim(),startMinute:minutes(start.value),endMinute:minutes(end.value)}):disabled;if(!s){status.textContent="Проверьте часовой пояс и время начала и окончания.";return;}void run({globalGeneration:v.globalGeneration,recipientGeneration:v.recipientGeneration,globalVersion:v.globalVersion,personalVersion:v.personalVersion,availabilityRevision:v.availabilityRevision,overridden:own.value!=="inherit",schedule:s});};
  // No network access until visible settings explicitly opened.
 }
 return {sync,clear,pause(){generation++;stop?.abort();stop=undefined;snapshot=undefined;if(refreshButton)refreshButton.disabled=false;},open(){refreshButton?.click();}};
}
