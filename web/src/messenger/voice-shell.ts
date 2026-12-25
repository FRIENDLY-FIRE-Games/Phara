import type {Channel,Person,Session} from "./model.js";
import {channelName,personName} from "./model.js";
import {MessengerError} from "./api.js";
import {VoiceClient,makeLiveKitVoiceTransport,type VoiceState,type VoiceAPI} from "./voice-client.js";
import {mountVoicePanel} from "./voice-panel.js";
import {VoiceGainPreferences} from "./voice-audio.js";

type Options={api:VoiceAPI;session:()=>Session|undefined;channel:(id:string)=>Channel|undefined;open:(id:string)=>void;onAuthLost:()=>void;onNote:(message:string)=>void;audioHost:HTMLElement;voiceHost:HTMLElement;body:HTMLElement;chatToggle:HTMLButtonElement;activeHost:HTMLElement};
const button=(text:string,fn:()=>void,label?:string)=>{const b=document.createElement("button");b.type="button";b.textContent=text;if(label)b.setAttribute("aria-label",label);b.onclick=fn;return b;};
const keyOf=(s?:Session)=>s?s.serverScope+":"+s.accountId:"";
export function setupVoiceShell(options:Options){
  const {voiceHost,body,chatToggle,activeHost,audioHost}=options;
  let client:VoiceClient|undefined,scope="",panelID="",panelModerate=false,panelClose:(()=>void)|undefined,unsubscribe:(()=>void)|undefined,selected="",intent=0,memberAbort:AbortController|undefined;
  let people=new Map<number,Person>(),disposed=false;
  const activeLabel=button("",()=>{const id=client?.snapshot().channelId;if(id&&options.channel(id))options.open(id);},"Открыть активный голосовой канал");
  activeLabel.className="messenger-active-voice-label";
  const mic=button("Микрофон",()=>{const c=client;if(c)void c.setMuted(!c.snapshot().muted);});
  const deaf=button("Звук",()=>{const c=client;if(c)void c.setDeafened(!c.snapshot().deafened);});
  const cameraStop=button("Камера ×",()=>void client?.setCamera(false),"Выключить камеру");cameraStop.dataset.essential="true";cameraStop.hidden=true;
  const screenStop=button("Экран ×",()=>void client?.setScreen(false),"Остановить демонстрацию");screenStop.dataset.essential="true";screenStop.hidden=true;
  const leave=button("Выйти",()=>{intent++;void client?.leave();},"Выйти из голосового канала");
  const controls=document.createElement("div");controls.className="messenger-active-voice-controls";controls.append(mic,deaf,cameraStop,screenStop,leave);
  activeHost.replaceChildren(activeLabel,controls);
  const supported=(s?:Session)=>!!s?.capabilities.includes("voice-v1");
  function paintActive(state?:VoiceState){
    const active=state?.phase==="connected"||state?.phase==="connecting";activeHost.hidden=!active;activeHost.dataset.phase=state?.phase??"idle";
    cameraStop.hidden=!state?.media.camera;screenStop.hidden=!state?.media.sharing;if(!active)return;const channel=state.channelId&&options.channel(state.channelId);
    activeLabel.textContent=(state.phase==="connected"?"Подключено · ":"Подключение · ")+(channel?channelName(channel):"Голосовой канал");
    mic.textContent=state.adminMuted?"Микрофон запрещён":state.muted?"Вкл. микрофон":"Выкл. микрофон";mic.setAttribute("aria-pressed",String(!state.muted));mic.disabled=state.phase!=="connected"||state.deafened||state.adminMuted||!state.media.deviceCaptureSupported;
    deaf.textContent=state.deafened?"Вкл. звук":"Без звука";deaf.setAttribute("aria-pressed",String(state.deafened));deaf.disabled=state.phase!=="connected";
  }
  function hidePanel(){panelClose?.();panelClose=undefined;panelID="";panelModerate=false;voiceHost.replaceChildren();voiceHost.hidden=true;chatToggle.hidden=true;body.dataset.voice="false";body.dataset.voiceChat="true";}
  function clear(){intent++;hidePanel();selected="";memberAbort?.abort();memberAbort=undefined;people.clear();const previous=client;client=undefined;scope="";unsubscribe?.();unsubscribe=undefined;paintActive();if(previous)void previous.dispose();audioHost.replaceChildren();}
  function makeClient(identity:Session){
    const owner=keyOf(identity);
    const boundAPI:VoiceAPI={requestJSON:async<T>(route:string,method?:string,data?:unknown,signal?:AbortSignal)=>{
      if(keyOf(options.session())!==owner||(disposed||scope!==owner)&&!/^\/voice\/[a-zA-Z0-9_-]+\/leave$/.test(route))throw new MessengerError(401,"voice-scope-changed");
      try{return await options.api.requestJSON<T>(route,method,data,signal);}catch(e){if(scope===owner&&e instanceof MessengerError&&e.status===401)queueMicrotask(()=>{if(scope===owner)options.onAuthLost();});throw e;}
    }};
    let storage:Storage|undefined;try{storage=localStorage;}catch{}const gainPrefs=new VoiceGainPreferences(identity.serverScope,identity.accountId,storage);
    const current=new VoiceClient(boundAPI,(cb,media)=>makeLiveKitVoiceTransport(audioHost,cb,media),location.origin,15000,gainPrefs);client=current;scope=owner;unsubscribe=current.subscribe(state=>{if(client!==current)return;paintActive(state);if(state.phase==="error"&&state.error==="voice-session-unavailable")options.onNote("Голосовой сеанс завершён или доступ отозван.");});return current;
  }
  function reloadPeople(id:string,current:VoiceClient){memberAbort?.abort();const abort=new AbortController();memberAbort=abort;people=new Map();void options.api.requestJSON<{people:Person[]}>(`/channels/${id}/members`,"GET",undefined,abort.signal).then(result=>{if(client===current&&!abort.signal.aborted&&panelID===id&&Array.isArray(result.people))people=new Map(result.people.filter(p=>Number.isSafeInteger(p.accountId)&&p.accountId>0).map(p=>[p.accountId,p]));}).catch(()=>{});}
  const compact=matchMedia("(max-width:900px)");
  function syncVideo(){if(!client||!panelID)return;const host=!compact.matches||body.dataset.voiceChat!=="true"?voiceHost.querySelector<HTMLElement>(".messenger-voice-stream-host")??undefined:undefined;client.setVideoHost(host);}
  compact.addEventListener("change",syncVideo);
  function setChatVisible(show:boolean){body.dataset.voiceChat=String(show);chatToggle.setAttribute("aria-expanded",String(show));chatToggle.textContent=show?"Скрыть чат":"Чат канала";syncVideo();}
  chatToggle.onclick=()=>setChatVisible(body.dataset.voiceChat!=="true");
  async function select(channel?:Channel,identity?:Session,explicit=false){
    if(disposed)return;const owner=keyOf(identity);if(scope&&scope!==owner)clear();const id=channel?.member?channel.id:"";if(selected!==id){selected=id;intent++;}
    if(!identity||!supported(identity)){if(client)clear();else hidePanel();return;}if(!channel?.member||channel.kind!=="voice"){hidePanel();return;}
    const current=client??makeClient(identity);
    const canModerate=channel.canManage||identity.platformAdmin;
    if(panelID!==id||panelModerate!==canModerate){const preserveChat=panelID===id?body.dataset.voiceChat==="true":!compact.matches;hidePanel();panelID=id;panelModerate=canModerate;body.dataset.voice="true";voiceHost.hidden=false;chatToggle.hidden=false;panelClose=mountVoicePanel(voiceHost,current,{channelId:id,accountId:identity.accountId,canModerate,label:account=>personName(people.get(account),"Участник"),onOpenChat:()=>setChatVisible(true)});setChatVisible(preserveChat);reloadPeople(id,current);}
    if(!explicit)return;
    const generation=++intent;const alive=()=>!disposed&&scope===owner&&client===current&&intent===generation&&selected===id&&options.channel(id)?.member===true;
    if(!await current.availability()||!alive())return;
    const state=current.snapshot();if(state.channelId&&state.channelId!==id&&(state.phase==="connected"||state.phase==="connecting")){await current.leave();if(!alive())return;}
    try{if(alive())await current.join(id);}catch{if(alive())options.onNote("Не удалось переключить голосовой канал.");}
  }
  function prune(ids:ReadonlySet<string>){const state=client?.snapshot();if(state?.channelId&&!ids.has(state.channelId)){intent++;void client?.leave();}if(panelID&&!ids.has(panelID))hidePanel();}
  return{select,prune,clear,hasActive(){const phase=client?.snapshot().phase;return phase==="connected"||phase==="connecting";},dispose(){clear();disposed=true;compact.removeEventListener("change",syncVideo);chatToggle.onclick=null;}};
}
