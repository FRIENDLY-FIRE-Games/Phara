import { withIcon } from "../ui-icon.js";
import {openEmojiPicker,renderEmoji,type EmojiAPI} from "../emoji-picker.js";
import {VoiceSocialClient,type VoiceSocialOptions} from "./voice-social.js";
import {scopeKey,identityKey,permitsRing,type VoiceSocialIdentity,type VoiceSocialScope,type VoiceSocialParticipant,type VoiceReaction,type VoiceRing,type VoiceSocialPreferences} from "./voice-social-model.js";
export interface VoiceRingTone{arm():Promise<boolean>;play():boolean;stop():void;dispose():void;enabled():boolean}
export function localVoiceRingTone():VoiceRingTone{
 let context:AudioContext|undefined,oscillator:OscillatorNode|undefined,gain:GainNode|undefined;
 function stop(){if(oscillator){try{oscillator.stop();}catch{}oscillator.disconnect();oscillator=undefined;}gain?.disconnect();gain=undefined;}
 return {
  async arm(){try{if(!context){if(!window.AudioContext)return false;context=new AudioContext();}await context.resume();return context.state==="running";}catch{return false;}},
  play(){if(context?.state!=="running")return false;stop();try{const start=context.currentTime;const o=context.createOscillator(),g=context.createGain();oscillator=o;gain=g;o.type="sine";o.frequency.value=660;g.gain.setValueAtTime(0.0001,start);g.gain.exponentialRampToValueAtTime(0.06,start+0.025);g.gain.exponentialRampToValueAtTime(0.0001,start+0.18);o.connect(g);g.connect(context.destination);o.start(start);o.stop(start+0.2);o.onended=()=>{o.disconnect();g.disconnect();if(oscillator===o){oscillator=undefined;gain=undefined;}};return true;}catch{stop();return false;}},
  stop,dispose(){stop();const current=context;context=undefined;if(current)void current.close().catch(()=>{});},enabled(){return context?.state==="running";}
 };
}
type Options=Omit<VoiceSocialOptions,"onReaction"|"onRing"|"onReady"|"onPreferences">&{
 emojiAPI:EmojiAPI;tileHost:HTMLElement;noticeHost:HTMLElement;label:(accountId:number)=>string;deafened:()=>boolean;tone?:VoiceRingTone;
 onReady?:(ready:boolean)=>void;
};
const button=(text:string,action:()=>void)=>{const b=document.createElement("button");b.type="button";b.textContent=text;b.onclick=action;return b;};
const heading=(text:string)=>{const h=document.createElement("h2");h.textContent=text;return h;};
const checkbox=(text:string,value:boolean)=>{const label=document.createElement("label"),input=document.createElement("input");input.type="checkbox";input.checked=value;label.append(input,document.createTextNode(text));return {label,input};};
/** Shell-owned integration; rendering is scoped to the current voice panel's tiles. */
export function setupVoiceSocialUI(options:Options){
 const tone=options.tone??localVoiceRingTone(),{tileHost,noticeHost}=options;
 let identity:VoiceSocialIdentity|undefined,scope:VoiceSocialScope|undefined,disposed=false,closePicker:(()=>void)|undefined,ring:VoiceRing|undefined,ringTimer=0,dialog:HTMLDialogElement|undefined,dialogGeneration=0,dialogAnchor:HTMLElement|undefined,painting=false;
 noticeHost.classList.add("messenger-voice-social-notice");noticeHost.hidden=true;noticeHost.setAttribute("role","status");noticeHost.setAttribute("aria-live","polite");
 const client=new VoiceSocialClient({...options,onReaction:paintTiles,onRing:showRing,onReady:ready=>{if(!ready){clearRing();closePicker?.();closePicker=undefined;}options.onReady?.(ready);},onPreferences:prefs=>{if(ring&&(prefs?.version!==ring.policyVersion||!permitsRing(prefs,ring.accountId)))clearRing();}});
 function paintTiles(){
  if(disposed||painting)return;painting=true;
  try{for(const tile of tileHost.querySelectorAll<HTMLElement>(".messenger-voice-tile[data-participant]")){
    const id=tile.dataset.participant,event=id?client.reactionFor(id):undefined;let overlay=tile.querySelector<HTMLElement>(":scope > .messenger-voice-emoji");if(!event){overlay?.remove();continue;}
    if(overlay?.dataset.sequence===String(event.sequence)&&overlay.dataset.expiry===String(event.expiresAt))continue;
    if(!overlay){overlay=document.createElement("span");overlay.className="messenger-voice-emoji";overlay.setAttribute("aria-hidden","true");tile.append(overlay);}overlay.dataset.sequence=String(event.sequence);overlay.dataset.expiry=String(event.expiresAt);renderEmoji(overlay,event.emoji);
  }}finally{painting=false;}
 }
 const observer=new MutationObserver(paintTiles);observer.observe(tileHost,{childList:true,subtree:true});
 function clearRing(){window.clearTimeout(ringTimer);ringTimer=0;ring=undefined;tone.stop();noticeHost.replaceChildren();noticeHost.hidden=true;}
 function showRing(event:VoiceRing){
  if(disposed||event.expiresAt<=Date.now()||scope?.channelId!==event.channelId||client.preferences()?.version!==event.policyVersion||!permitsRing(client.preferences(),event.accountId))return false;clearRing();ring=event;
  const text=document.createElement("span");text.textContent=`${options.label(event.accountId)} зовёт вас в голосовом канале`;const dismiss=withIcon(button("",clearRing), "close");dismiss.setAttribute("aria-label","Закрыть вызов");noticeHost.append(text,dismiss);noticeHost.hidden=false;
  if(!options.deafened()&&document.visibilityState==="visible"&&document.hasFocus()&&tone.enabled())tone.play();
  ringTimer=window.setTimeout(()=>{if(ring===event)clearRing();},Math.max(0,event.expiresAt-Date.now()));return true;
 }
 function closeSettings(restore=false){dialogGeneration++;const d=dialog,anchor=dialogAnchor;dialog=undefined;dialogAnchor=undefined;if(d){if(d.open)d.close();d.remove();}if(restore&&anchor?.isConnected)anchor.focus();}
 async function openPreferences(anchor?:HTMLElement){
  if(disposed||!identity)return;closeSettings();const owner=identityKey(identity),token=++dialogGeneration,d=document.createElement("dialog");dialog=d;dialogAnchor=anchor;d.className="messenger-voice-social-dialog";const title=heading("Вызовы и сигналы");title.id="voice-social-"+crypto.randomUUID();d.setAttribute("aria-labelledby",title.id);const status=document.createElement("p");status.setAttribute("role","status");status.textContent="Загрузка настроек…";const close=button("Закрыть",()=>closeSettings(true));const formHost=document.createElement("div");d.append(title,status,formHost,close);document.body.append(d);d.addEventListener("cancel",e=>{e.preventDefault();closeSettings(true);});d.addEventListener("close",()=>{if(dialog===d)closeSettings();},{once:true});d.showModal();
  const live=()=>dialog===d&&dialogGeneration===token&&identityKey(identity)===owner;
  function showForm(prefs:VoiceSocialPreferences){
   if(!live()||!identity)return;formHost.replaceChildren();status.textContent="";const form=document.createElement("form"),enabled=checkbox("Принимать вызовы",prefs.ringEnabled),dnd=checkbox("Не беспокоить — сигналы голосового канала",prefs.doNotDisturb),ignored=new Set(prefs.ignoredAccountIds);form.append(enabled.label,dnd.label);const scopeHelp=document.createElement("p");scopeHelp.className="messenger-voice-social-help";scopeHelp.textContent="Только сигналы вызова в голосовом канале. Сообщения и текущие разговоры не изменяются.";form.append(scopeHelp);
   const soundStatus=document.createElement("p");soundStatus.className="messenger-voice-social-help";const updateSound=()=>soundStatus.textContent=tone.enabled()?"Звук разрешён в этой вкладке.":"Без разрешения браузера вызов отображается только в интерфейсе.";
   const arm=button("Разрешить звук в этой вкладке",()=>{void tone.arm().then(()=>{if(live())updateSound();});});updateSound();form.append(arm,soundStatus);
   const list=document.createElement("fieldset"),legend=document.createElement("legend");legend.textContent="Не принимать вызовы от";list.append(legend);
   const current=new Map<number,VoiceSocialParticipant>();for(const p of options.participants().values())if(p.accountId!==identity.accountId&&p.connected)current.set(p.accountId,p);
   const ids=[...new Set([...ignored,...current.keys()])];if(!ids.length){const empty=document.createElement("p");empty.textContent="В голосовом канале нет других участников.";list.append(empty);}
   for(const id of ids){const toggle=checkbox(current.has(id)?options.label(id):"Ранее скрытый участник",ignored.has(id));toggle.input.addEventListener("change",()=>{if(toggle.input.checked){if(ignored.size>=100){toggle.input.checked=false;status.textContent="Можно скрыть до 100 сотрудников.";return;}ignored.add(id);}else ignored.delete(id);});list.append(toggle.label);}
   form.append(list);const save=document.createElement("button");save.type="submit";save.textContent="Сохранить";form.append(save);formHost.append(form);let saving=false;
   form.addEventListener("submit",async e=>{e.preventDefault();if(saving||!live())return;saving=true;save.disabled=true;const next={version:prefs.version,ringEnabled:enabled.input.checked,doNotDisturb:dnd.input.checked,ignoredAccountIds:[...ignored]};const ok=await client.savePreferences(next);if(!live())return;saving=false;save.disabled=false;if(ok){status.textContent="Настройки сохранены.";const saved=client.preferences();if(saved){prefs=saved;}}else{const latest=client.preferences();if(latest&&latest.version!==prefs.version){showForm(latest);status.textContent="Настройки изменились. Проверьте обновлённые значения.";}else status.textContent="Не удалось сохранить настройки.";}});
  }
  const prefs=await client.loadPreferences();if(!live())return;if(prefs)showForm(prefs);else status.textContent="Настройки вызовов недоступны.";
 }
 function setIdentity(value?:VoiceSocialIdentity){if(identityKey(value)===identityKey(identity))return;identity=value;scope=undefined;closePicker?.();closePicker=undefined;closeSettings();clearRing();tone.dispose();client.setIdentity(value);paintTiles();}
 function setScope(value?:VoiceSocialScope){const next=value&&identityKey(value)===identityKey(identity)?value:undefined;if(scopeKey(next)!==scopeKey(scope)){closePicker?.();closePicker=undefined;clearRing();scope=next;}client.setScope(next);if(options.deafened())tone.stop();paintTiles();}
 function openEmoji(anchor:HTMLElement){if(!scope||!client.ready||!anchor.isConnected)return;closePicker?.();const key=scopeKey(scope);closePicker=openEmojiPicker({anchor,api:options.emojiAPI,accountId:scope.accountId,onSelect:emoji=>{if(scopeKey(scope)===key&&client.ready)void client.react(emoji);},onClose:()=>closePicker=undefined});}
 const refreshPreferences=()=>{client.refreshPreferences();};
 const offline=()=>client.networkOffline(),online=()=>client.networkOnline();window.addEventListener("phara-voice-preferences-changed",refreshPreferences);window.addEventListener("focus",refreshPreferences);window.addEventListener("offline",offline);window.addEventListener("online",online);
 return {setIdentity,setScope,sync(){client.syncParticipants();if(options.deafened())tone.stop();if(ring&&!options.participants().get(ring.participantId)?.connected)clearRing();paintTiles();},ring:(accountId:number,participantId:string)=>client.ring(accountId,participantId),openEmoji,openPreferences,ready:()=>client.ready,reactionFor:(id:string)=>client.reactionFor(id),dispose(){if(disposed)return;setIdentity(undefined);disposed=true;observer.disconnect();window.removeEventListener("offline",offline);window.removeEventListener("online",online);window.removeEventListener("phara-voice-preferences-changed",refreshPreferences);window.removeEventListener("focus",refreshPreferences);client.dispose();clearRing();tone.dispose();closeSettings();}};
}
