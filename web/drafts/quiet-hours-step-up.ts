// DRAFT fixture only. Nothing in web/src imports this component, and ordinary
// app/native bundles do not include it. Authority and policy are server-owned.
export type DraftQuietSchedule={enabled:boolean;zone:string;startMinute:number;endMinute:number};
export type DraftQuietIntent={expectedVersion:number;expectedMandatory:boolean;mandatory:boolean;schedule:DraftQuietSchedule};
export type DraftQuietTransport=(operation:"prepare"|"apply",body:unknown,signal:AbortSignal)=>Promise<Response>;
type Stage="idle"|"preparing"|"confirm"|"applying"|"blocked"|"unknown";
type Prepared={handle:string;expiresAt:number;intent:DraftQuietIntent};
const node=<K extends keyof HTMLElementTagNameMap>(tag:K,text?:string)=>{const n=document.createElement(tag);if(text!==undefined)n.textContent=text;return n;};
function exact(value:unknown,keys:string[]):value is Record<string,unknown>{return !!value&&typeof value==="object"&&!Array.isArray(value)&&Object.keys(value).length===keys.length&&keys.every(k=>Object.hasOwn(value,k));}
function validIntent(x:unknown):x is DraftQuietIntent{
 if(!exact(x,["expectedVersion","expectedMandatory","mandatory","schedule"])||!Number.isSafeInteger(x.expectedVersion)||Number(x.expectedVersion)<=0||typeof x.expectedMandatory!=="boolean"||typeof x.mandatory!=="boolean"||(!x.expectedMandatory&&!x.mandatory)||!exact(x.schedule,["enabled","zone","startMinute","endMinute"]))return false;
 const q=x.schedule;if(typeof q.enabled!=="boolean"||typeof q.zone!=="string"||q.zone.length>64||!Number.isInteger(q.startMinute)||!Number.isInteger(q.endMinute))return false;
 if(!q.enabled)return q.zone==="UTC"&&q.startMinute===0&&q.endMinute===0;
 return /^(UTC|[A-Za-z][A-Za-z0-9_+-]*(\/[A-Za-z][A-Za-z0-9_+-]*)+)$/.test(q.zone)&&Number(q.startMinute)>=0&&Number(q.startMinute)<1440&&Number(q.endMinute)>=0&&Number(q.endMinute)<1440&&q.startMinute!==q.endMinute;
}
function sameIntent(a:DraftQuietIntent,b:DraftQuietIntent){return a.expectedVersion===b.expectedVersion&&a.expectedMandatory===b.expectedMandatory&&a.mandatory===b.mandatory&&a.schedule.enabled===b.schedule.enabled&&a.schedule.zone===b.schedule.zone&&a.schedule.startMinute===b.schedule.startMinute&&a.schedule.endMinute===b.schedule.endMinute;}
async function boundedJSON(response:Response):Promise<unknown>{
 if(!response.body||!(response.headers.get("Content-Type")??"").toLowerCase().startsWith("application/json"))throw Error("invalid response");
 const reader=response.body.getReader(),decoder=new TextDecoder();let total=0,text="";try{for(;;){const part=await reader.read();if(part.done)break;total+=part.value.byteLength;if(total>4096){await reader.cancel();throw Error("oversized response");}text+=decoder.decode(part.value,{stream:true});}text+=decoder.decode();return JSON.parse(text);}finally{reader.releaseLock();}
}
const minute=(v:number)=>`${String(Math.floor(v/60)).padStart(2,"0")}:${String(v%60).padStart(2,"0")}`;
export function mountDraftQuietStepUp(host:HTMLElement,options:{allowed:()=>boolean;intent:()=>DraftQuietIntent;transport:DraftQuietTransport;onConfirmed:()=>void;onRefreshRequired:()=>void;now?:()=>number}){
 const clock=options.now??Date.now;
 const section=node("section");section.className="surface";section.id="draft-quiet-step-up";
 const title=node("h2","Обязательные тихие часы");title.id="draft-quiet-title";section.setAttribute("aria-labelledby",title.id);
 const intro=node("p","Изменение политики сервера требует свежего подтверждения паролем и кодом TOTP.");intro.className="muted";
 const open=node("button","Проверить и подтвердить изменение");open.type="button";
 const status=node("p");status.id="draft-quiet-status";status.setAttribute("role","status");status.setAttribute("aria-live","polite");status.className="feedback";status.tabIndex=-1;
 const form=node("form");form.hidden=true;form.autocomplete="off";form.setAttribute("aria-label","Подтверждение обязательной политики");
 const preview=node("p");preview.id="draft-quiet-preview";form.setAttribute("aria-describedby",preview.id);
 const passwordLabel=node("label","Текущий пароль");const password=node("input");password.type="password";password.name="password";password.autocomplete="off";password.required=true;password.maxLength=1024;passwordLabel.append(password);
 const codeLabel=node("label","Код TOTP");const code=node("input");code.type="text";code.name="code";code.inputMode="numeric";code.autocomplete="off";code.spellcheck=false;code.pattern="[0-9]{6}";code.maxLength=6;code.required=true;codeLabel.append(code);
 const controls=node("div");controls.className="action-row";const apply=node("button","Применить подтверждённое изменение");apply.type="submit";const cancel=node("button","Отмена");cancel.type="button";cancel.className="button-quiet";controls.append(apply,cancel);form.append(preview,passwordLabel,codeLabel,controls);section.append(title,intro,open,status,form);host.append(section);
 let stage:Stage="idle",prepared:Prepared|undefined,request:AbortController|undefined,revision=0,timer=0;
 function clearSecrets(){password.value="";code.value="";}
 function render(){const allowed=options.allowed();open.disabled=!allowed||stage!=="idle";form.hidden=stage!=="preparing"&&stage!=="confirm"&&stage!=="applying";passwordLabel.hidden=codeLabel.hidden=preview.hidden=apply.hidden=stage==="preparing";password.disabled=code.disabled=apply.disabled=stage!=="confirm";cancel.disabled=false;section.setAttribute("aria-busy",String(stage==="preparing"||stage==="applying"));}
 function invalidate(){revision++;request?.abort();request=undefined;prepared=undefined;window.clearTimeout(timer);clearSecrets();preview.textContent="";}
 function finish(message:string,next:Stage="idle",focus=true){invalidate();stage=next;status.textContent=message;render();if(focus&&open.isConnected){if(!open.disabled)open.focus({preventScroll:true});else status.focus({preventScroll:true});}}
 function uncertain(focus=true){finish("Результат изменения не подтверждён. Обновите политику перед повтором.","unknown",focus);options.onRefreshRequired();}
 function cancelAction(focus=true){if(stage==="applying"){uncertain(focus);return;}if(stage==="confirm"||stage==="preparing")finish("Изменение отменено.","idle",focus);else{clearSecrets();render();}}
 function expiry(){if(stage==="confirm"&&prepared&&clock()>=prepared.expiresAt)finish("Срок подтверждения истёк. Подготовьте изменение заново.");}
 function roleChanged(){if(!options.allowed()){if(stage==="applying")uncertain(false);else finish("Право администратора недоступно.","blocked",false);}else if(stage==="blocked"){finish("Проверьте текущее состояние политики.","unknown",false);options.onRefreshRequired();}else render();}
 async function begin(){if(stage!=="idle"||!options.allowed()){roleChanged();return;}const intent=structuredClone(options.intent());if(!validIntent(intent)){finish("Изменение некорректно.");return;}
  invalidate();const current=revision;request=new AbortController();const signal=request.signal;stage="preparing";status.textContent="Проверяем актуальную политику…";render();cancel.focus({preventScroll:true});
  try{const response=await options.transport("prepare",intent,signal);if(current!==revision)return;if(response.status===401||response.status===403){finish("Требуется действующая авторизация администратора.","blocked",true);return;}if(response.status!==200||response.headers.get("Cache-Control")!=="no-store"){finish("Подтверждение недоступно. Проверьте актуальную политику.");return;}
   const raw:unknown=await boundedJSON(response);if(current!==revision)return;const now=clock();if(!exact(raw,["handle","expiresAt","intent"])||typeof raw.handle!=="string"||!/^[A-Za-z0-9_-]{43}$/.test(raw.handle)||typeof raw.expiresAt!=="string"||!validIntent(raw.intent)||!sameIntent(intent,raw.intent)){finish("Ответ подтверждения некорректен.");return;}
   const expiresAt=Date.parse(raw.expiresAt);if(!Number.isFinite(expiresAt)||expiresAt<=now||expiresAt-now>120000){finish("Срок подтверждения истёк. Подготовьте изменение заново.");return;}if(!options.allowed()){roleChanged();return;}
   prepared={handle:raw.handle,expiresAt,intent:structuredClone(raw.intent)};request=undefined;stage="confirm";const q=prepared.intent.schedule;
   preview.textContent=`Политика версии ${prepared.intent.expectedVersion}: ${prepared.intent.mandatory?"обязательная":"необязательная"}, ${q.enabled?`${minute(q.startMinute)}–${minute(q.endMinute)} (${q.zone})`:"тихие часы выключены"}. Настройки доставки могут измениться после подтверждения.`;
   status.textContent="Проверьте изменение и введите свежие данные подтверждения.";render();password.focus({preventScroll:true});timer=window.setTimeout(expiry,Math.max(0,expiresAt-clock()));
  }catch{if(current===revision)finish("Подтверждение недоступно. Попробуйте позже.");}}
 async function submit(){if(stage!=="confirm"||!prepared)return;expiry();if(stage!=="confirm"||!prepared)return;if(!options.allowed()){roleChanged();return;}if(!form.reportValidity())return;
  if(!sameIntent(prepared.intent,options.intent())){finish("Выбранное изменение изменилось. Подготовьте его заново.");return;}
  const submitted={handle:prepared.handle,intent:structuredClone(prepared.intent),password:password.value,code:code.value};clearSecrets();window.clearTimeout(timer);prepared=undefined;const current=++revision;request=new AbortController();const signal=request.signal;stage="applying";status.textContent="Подтверждаем изменение…";render();cancel.focus({preventScroll:true});
  try{const pending=options.transport("apply",submitted,signal);submitted.password="";submitted.code="";const response=await pending;if(current!==revision)return;if(response.headers.get("Cache-Control")!=="no-store"){uncertain();return;}
   if(response.status===204){if(!options.allowed()){uncertain();return;}finish("Изменение подтверждено.");options.onConfirmed();return;}
   if(response.status===401||response.status===403){finish("Подтверждение не принято. Проверьте авторизацию администратора.","blocked",true);options.onRefreshRequired();return;}
   if(response.status===409){finish("Подтверждение устарело. Обновите политику.","unknown",false);options.onRefreshRequired();return;}
   if(response.status===429){finish("Слишком много попыток. Попробуйте позже.");return;}
   uncertain();
  }catch{if(current===revision)uncertain();}finally{submitted.password="";submitted.code="";if(current===revision)clearSecrets();}}
 open.addEventListener("click",()=>void begin());cancel.addEventListener("click",()=>cancelAction());form.addEventListener("submit",e=>{e.preventDefault();void submit();});
 section.addEventListener("keydown",e=>{if(e.key==="Escape"&&(stage==="confirm"||stage==="preparing"||stage==="applying")){e.preventDefault();e.stopPropagation();cancelAction();}});
 function authoritativeRefresh(){if(!options.allowed()){roleChanged();return;}finish("Актуальная политика проверена.","idle",false);}
 render();return {section,cancel:cancelAction,roleChanged,authoritativeRefresh,dispose(){invalidate();section.remove();}};
}

// Synthetic harness uses actual fetch semantics (same-origin, no-store,
// account-bound), but the browser acceptance server responses are intercepted.
// This helper cannot be imported from ordinary production bundles.
export function makeDraftQuietFixtureTransport(account:number):DraftQuietTransport{
 if(location.origin!=="https://quiet-step-up-fixture.invalid"||!Number.isSafeInteger(account)||account<=0)throw Error("isolated fixture only");
 return (operation,body,signal)=>fetch(`/api/auth/admin/draft/quiet-hours-mandatory/${operation}`,{method:"POST",credentials:"same-origin",mode:"same-origin",redirect:"error",cache:"no-store",headers:{"Content-Type":"application/json","X-Phara-Account":String(account)},body:JSON.stringify(body),signal});
}

// Review-only adapter contract. The gate is an explicit capability from a
// future signed/reviewed server release, not user preference, URL input or DOM
// authorization. OFF does not create a transport or initiate a request. The
// server rechecks every request; current identity is resolved again per call.
export function makeQuietOwnerCandidateTransport(enabled:boolean,currentAccount:()=>number|undefined):DraftQuietTransport|undefined{
 if(enabled!==true)return undefined;
 return (operation,body,signal)=>{
  const account=currentAccount();
  if(!Number.isSafeInteger(account)||!account||account<=0||signal.aborted)throw Error("current account unavailable");
  if(operation!=="prepare"&&operation!=="apply")throw Error("unsupported operation");
  return fetch(`/api/auth/admin/draft/quiet-hours-mandatory/${operation}`,{method:"POST",credentials:"same-origin",mode:"same-origin",redirect:"error",cache:"no-store",headers:{"Content-Type":"application/json","X-Phara-Account":String(account)},body:JSON.stringify(body),signal});
 };
}
// Actual connected GitHub-hosted fixture only. The marker is a static test
// asset, not authority; all actual authorization remains in the owner handler.
// This helper cannot be reached by any ordinary app build or public origin.
export function makeDraftQuietConnectedFixtureTransport(account:number):DraftQuietTransport{
 if(location.protocol!=="http:"||location.hostname!=="127.0.0.1"||!/^\d+$/.test(location.port)||Number(location.port)<1024||document.querySelector('meta[name="phara-quiet-connected-fixture"]')?.getAttribute("content")!=="synthetic"||!Number.isSafeInteger(account)||account<=0)throw Error("isolated connected fixture only");
 return makeQuietOwnerCandidateTransport(true,()=>account)!;
}
