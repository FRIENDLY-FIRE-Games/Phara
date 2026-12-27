import {normalizePreferences,type VoiceSocialPreferences} from "./messenger/voice-social-model.js";
/** The gateway binds the exact account. No storage, media permission, or token is involved. */
export const voicePreferencesChanged="phara-voice-preferences-changed";
export function setupVoicePreferencesSettings(section:HTMLElement,account:()=>number|undefined,onAuthLost:()=>void){
 const ring=section.querySelector<HTMLInputElement>("#voice-ring-enabled")!,dnd=section.querySelector<HTMLInputElement>("#voice-ring-dnd")!,reset=section.querySelector<HTMLButtonElement>("#voice-preferences-reset")!,reload=section.querySelector<HTMLButtonElement>("#voice-preferences-reload")!,status=section.querySelector<HTMLElement>("#voice-preferences-status")!;
 const exclusionCount=section.querySelector<HTMLElement>("#voice-exclusion-count")!,exclusionReset=section.querySelector<HTMLButtonElement>("#voice-exclusion-reset")!,confirmation=section.querySelector<HTMLElement>("#voice-exclusion-confirmation")!,confirmationText=section.querySelector<HTMLElement>("#voice-exclusion-confirmation-text")!,confirmReset=section.querySelector<HTMLButtonElement>("#voice-exclusion-confirm")!,cancelReset=section.querySelector<HTMLButtonElement>("#voice-exclusion-cancel")!;
 let snapshot:VoiceSocialPreferences|undefined,request:AbortController|undefined,owner:number|undefined,confirmedReset:{actor:number;before:VoiceSocialPreferences}|undefined;
 function dismissExclusionReset(){confirmedReset=undefined;confirmation.hidden=true;confirmationText.textContent="";}
 function paint(display=snapshot){ring.checked=display?.ringEnabled??false;dnd.checked=display?.doNotDisturb??false;ring.disabled=dnd.disabled=reset.disabled=!snapshot||!!request;reload.disabled=!!request;paintExclusions();}
 function paintExclusions(){
  const current=snapshot&&owner===account()?snapshot:undefined;
  exclusionCount.textContent=current?"Исключённых участников: "+current.ignoredAccountIds.length:"Сведения об исключениях недоступны.";
  exclusionReset.disabled=!current?.ignoredAccountIds.length||!!request||!!confirmedReset;confirmReset.disabled=!confirmedReset||!!request;
 }
 function cancelExclusionReset(){dismissExclusionReset();paintExclusions();}
 function clear(){request?.abort();request=undefined;owner=undefined;snapshot=undefined;dismissExclusionReset();status.textContent="";paint();}
 async function run(next?:VoiceSocialPreferences){const actor=account();if(!actor||!Number.isSafeInteger(actor)||actor<1)return clear();if(request)return;if(owner!==actor){if(next)return clear();snapshot=undefined;}dismissExclusionReset();owner=actor;const controller=new AbortController();request=controller;const live=()=>request===controller&&owner===actor&&account()===actor&&!controller.signal.aborted;status.textContent=next?"Сохранение…":"Загрузка…";paint(next??snapshot);
  try{const response=await fetch("/api/messenger/v1/voice/preferences",{method:next?"PUT":"GET",headers:{"X-Phara-Account":String(actor),...(next?{"Content-Type":"application/json"}:{})},body:next?JSON.stringify(next):undefined,credentials:"same-origin",cache:"no-store",redirect:"error",signal:AbortSignal.any([controller.signal,AbortSignal.timeout(10000)])});
   if(!live())return;if(response.status===401){snapshot=undefined;status.textContent="Проверьте вход в аккаунт.";onAuthLost();return;}
   if(response.status===409){snapshot=undefined;status.textContent="Настройки изменились на другом устройстве. Обновите значения.";return;}
   if(!response.ok)throw Error("unavailable");const saved=normalizePreferences(await response.json(),actor);if(!live())return;if(!saved||(next&&(saved.version!==next.version+1||saved.ringEnabled!==next.ringEnabled||saved.doNotDisturb!==next.doNotDisturb||saved.ignoredAccountIds.length!==next.ignoredAccountIds.length||!saved.ignoredAccountIds.every(id=>next.ignoredAccountIds.includes(id)))))throw Error("invalid");snapshot=saved;status.textContent=next?"Сохранено на сервере.":"Настройки загружены.";if(next)window.dispatchEvent(new Event(voicePreferencesChanged));
  }catch{if(live()){snapshot=undefined;status.textContent="Настройки вызовов недоступны. Повторите загрузку.";}}
  finally{if(request===controller){request=undefined;if(account()!==actor){owner=undefined;snapshot=undefined;}paint();}}
 }
 function save(resetFlags=false){if(!snapshot||owner!==account()||request)return;void run({...snapshot,ringEnabled:resetFlags||ring.checked,doNotDisturb:!resetFlags&&dnd.checked});}
 exclusionReset.addEventListener("click",()=>{const actor=account();if(!actor||owner!==actor||!snapshot?.ignoredAccountIds.length||request||confirmedReset)return;
  confirmedReset={actor,before:snapshot};confirmationText.textContent="Снять все персональные исключения ("+snapshot.ignoredAccountIds.length+")? Общие настройки вызовов и режим «Не беспокоить» не изменятся.";confirmation.hidden=false;paintExclusions();
 });
 confirmReset.addEventListener("click",()=>{const plan=confirmedReset;if(!plan||request||owner!==plan.actor||account()!==plan.actor||snapshot!==plan.before||!snapshot.ignoredAccountIds.length){cancelExclusionReset();return;}
  const next={...plan.before,ignoredAccountIds:[]};dismissExclusionReset();void run(next);
 });
 cancelReset.addEventListener("click",cancelExclusionReset);
 ring.addEventListener("change",()=>save());dnd.addEventListener("change",()=>save());reset.addEventListener("click",()=>save(true));reload.addEventListener("click",()=>void run());paint();
 return {open(){cancelExclusionReset();if(request&&owner===account())return;clear();void run();},cancelExclusionReset,clear};
}
