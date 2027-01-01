/** Explicit virgin-only maintenance operator. No delivery activation.
 * Never retain credentials, challenge or key/seed material outside this view. */
type Identity={accountId:number;serverScope:string;epoch:number};
type Capability={version:1;accountId:number;scope:string;incarnation:string;deliveryEpoch:string;writerInstance:string;releaseDigest:string;pinDigest:string};
type Summary={challenge:string;seedDigest:string;releaseDigest:string;targets:number;expires:string;state:"prepared"|"pending"|"committed"};
const obj=(x:unknown):x is Record<string,unknown>=>!!x&&typeof x==="object"&&!Array.isArray(x);
const exact=(x:Record<string,unknown>,keys:string[])=>Object.keys(x).length===keys.length&&keys.every(k=>Object.hasOwn(x,k));
const uuid=(x:unknown):x is string=>typeof x==="string"&&/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(x)&&x!=="00000000-0000-0000-0000-000000000000";
const digest=(x:unknown):x is string=>typeof x==="string"&&/^[a-f0-9]{64}$/.test(x)&&x!=="0".repeat(64);
const pos=(x:unknown,min:number,max:number):x is number=>typeof x==="number"&&Number.isSafeInteger(x)&&x>=min&&x<=max;
const same=(a:Identity|undefined,b:Identity|undefined)=>!!a&&!!b&&a.accountId===b.accountId&&a.serverScope===b.serverScope&&a.epoch===b.epoch;
export function parseVirginEpochCapability(raw:unknown,id:Identity|undefined):Capability|undefined{
 if(!id||!uuid(id.serverScope)||!pos(id.accountId,1,Number.MAX_SAFE_INTEGER)||!pos(id.epoch,0,Number.MAX_SAFE_INTEGER)||!obj(raw)||!exact(raw,["version","accountId","scope","incarnation","deliveryEpoch","writerInstance","releaseDigest","pinDigest"])||raw.version!==1||raw.accountId!==id.accountId||raw.scope!==id.serverScope||!uuid(raw.incarnation)||!uuid(raw.deliveryEpoch)||!uuid(raw.writerInstance)||raw.deliveryEpoch===raw.incarnation||raw.deliveryEpoch===raw.writerInstance||!digest(raw.releaseDigest)||!digest(raw.pinDigest))return;
 return {version:1,accountId:id.accountId,scope:id.serverScope,incarnation:raw.incarnation,deliveryEpoch:raw.deliveryEpoch,writerInstance:raw.writerInstance,releaseDigest:raw.releaseDigest,pinDigest:raw.pinDigest};
}
export function parseVirginEpochSummary(raw:unknown,cap:Capability,action:"prepare"|"approve"|"resume",status:number,prior?:Summary,now=Date.now()):Summary|undefined{
 if(!obj(raw)||!exact(raw,raw.state==="committed"?["challenge","seedDigest","releaseDigest","targets","expires","state","seedJSON"]:["challenge","seedDigest","releaseDigest","targets","expires","state"])||!uuid(raw.challenge)||!digest(raw.seedDigest)||raw.releaseDigest!==cap.releaseDigest||!pos(raw.targets,1,4096)||typeof raw.expires!=="string")return;
 const exp=Date.parse(raw.expires);if(!Number.isFinite(exp)||exp<=now||exp-now>125000)return;
 if(action==="prepare"){if(status!==200||raw.state!=="prepared"||prior)return;}
 else if(!prior||prior.challenge!==raw.challenge||prior.seedDigest!==raw.seedDigest||prior.targets!==raw.targets||prior.expires!==raw.expires||(status===202?raw.state!=="pending":status!==200||raw.state!=="committed"))return;
 if(raw.state!=="prepared"&&raw.state!=="pending"&&raw.state!=="committed")return;
 if(raw.state==="committed"&&(typeof raw.seedJSON!=="string"||raw.seedJSON.length<1||raw.seedJSON.length>1400000))return;
 // Deliberately discard the server seed field. This console displays only
 // authenticated operation status, not the underlying policy/key material.
 return {challenge:raw.challenge,seedDigest:raw.seedDigest,releaseDigest:cap.releaseDigest,targets:raw.targets,expires:raw.expires,state:raw.state};
}
export function setupVirginEpochOperator(parent:HTMLElement,identity:()=>Identity|undefined,visible:()=>boolean){
 let selected:Identity|undefined,capability:Capability|undefined,root:HTMLElement|undefined,abort:AbortController|undefined,generation=0,observer:MutationObserver|undefined;
 let wipe=()=>{},paintVisibility=()=>{};
 function clear(){generation++;abort?.abort();abort=undefined;observer?.disconnect();observer=undefined;wipe();root?.remove();root=undefined;selected=undefined;capability=undefined;wipe=()=>{};paintVisibility=()=>{};}
 function sync(raw:unknown){
  const id=identity(),cap=parseVirginEpochCapability(raw,id);
  if(!id||!cap){clear();return;}
  if(same(selected,id)&&JSON.stringify(capability)===JSON.stringify(cap)&&root?.isConnected){paintVisibility();return;}
  clear();selected={...id};capability=cap;
  const el=document.createElement("section");el.className="surface quiet-virgin-epoch-operator";root=el;parent.append(el);
  const heading=document.createElement("h2");heading.textContent="Первичный допуск уведомлений (служебная операция)";
  const intro=document.createElement("p");intro.textContent="Только для новой, ранее не активированной системы. Уведомления, режим «Не беспокоить» и звонки эта операция не включает.";
  const release=document.createElement("p");release.textContent="Версия допуска: "+cap.releaseDigest+" · конфигурация: "+cap.pinDigest;
  const details=document.createElement("p"),status=document.createElement("p");status.setAttribute("role","status");details.className="muted";
  const prepare=document.createElement("button"),resume=document.createElement("button");
  prepare.type=resume.type="button";prepare.textContent="Подготовить допуск";resume.textContent="Продолжить подтверждённую операцию";
  const form=document.createElement("form"),password=document.createElement("input"),code=document.createElement("input"),submit=document.createElement("button");
  password.type="password";password.autocomplete="current-password";password.required=true;password.maxLength=1024;
  code.type="text";code.inputMode="numeric";code.autocomplete="one-time-code";code.pattern="[0-9]{6}";code.maxLength=6;code.required=true;
  const pl=document.createElement("label"),cl=document.createElement("label");pl.textContent="Текущий пароль";pl.append(password);cl.textContent="Свежий код TOTP";cl.append(code);
  submit.type="submit";submit.textContent="Подтвердить первичный допуск";form.append(pl,cl,submit);
  el.append(heading,intro,release,prepare,details,form,resume,status);
  let snapshot:Summary|undefined,attempted=false,busy=false;
  wipe=()=>{password.value=code.value="";snapshot=undefined;};
  paintVisibility=()=>{el.hidden=!visible();if(el.hidden){password.value=code.value="";}};
  observer=new MutationObserver(paintVisibility);observer.observe(parent,{attributes:true,attributeFilter:["hidden"]});
  function paint(){
   prepare.disabled=busy||!!snapshot;
   form.hidden=!snapshot||attempted||snapshot.state!=="prepared";submit.disabled=busy;
   resume.hidden=!snapshot||!attempted||snapshot.state==="committed";resume.disabled=busy;
   if(snapshot)details.textContent="Снимок: "+snapshot.seedDigest+" · записей (включая общую): "+snapshot.targets+" · до "+new Date(snapshot.expires).toLocaleTimeString();
   paintVisibility();
  }
  async function run(action:"prepare"|"approve"|"resume",body:Record<string,string>){
   if(busy||!visible()||!same(selected,identity())||!root?.isConnected)return;
   const actor={...selected!},g=++generation,controller=new AbortController();abort?.abort();abort=controller;busy=true;paint();
   try{
    const response=await fetch("/api/auth/admin/quiet-virgin-epoch-review/"+action,{method:"POST",credentials:"same-origin",cache:"no-store",headers:{"Content-Type":"application/json","X-Phara-Account":String(actor.accountId),"X-Phara-Presence-Scope":actor.serverScope},body:JSON.stringify(body),signal:controller.signal});
    if(g!==generation||controller.signal.aborted||!same(actor,identity()))return;
    if(response.status!==200&&response.status!==202)throw Error("unavailable");
    const value=parseVirginEpochSummary(await response.json(),cap!,action,response.status,snapshot);
    if(g!==generation||controller.signal.aborted||!same(actor,identity()))return;
    if(!value)throw Error("unavailable");
    if(value.state==="committed")status.textContent="Обе базы подтвердили допуск. Снимок должен быть подготовлен администратором сервера отдельно. Доставка уведомлений ещё не включена.";
    else if(value.state==="pending")status.textContent="Операция ожидает подтверждения. Не создавайте новую. Продолжите именно этот допуск до истечения срока.";
    else status.textContent="Проверьте версию и снимок, затем подтвердите свежим паролем и кодом TOTP.";
    snapshot=value;
   }catch{
    if(g===generation&&!controller.signal.aborted&&same(actor,identity()))status.textContent=attempted?"Результат не подтверждён. Не повторяйте пароль; продолжите тот же допуск либо обратитесь к администратору сервера.":"Не удалось подготовить допуск. Проверьте конфигурацию сервера.";
   }finally{if(g===generation&&!controller.signal.aborted){busy=false;paint();}}
  }
  prepare.onclick=()=>void run("prepare",{});
  form.onsubmit=e=>{e.preventDefault();if(!snapshot||attempted||busy||!form.reportValidity()||!visible())return;const body={challenge:snapshot.challenge,password:password.value,code:code.value};password.value=code.value="";attempted=true;void run("approve",body);body.password=body.code="";};
  resume.onclick=()=>{if(snapshot&&attempted&&!busy)void run("resume",{challenge:snapshot.challenge});};
  paint();
 }
 return {sync,clear,setVisible(){paintVisibility();}};
}
