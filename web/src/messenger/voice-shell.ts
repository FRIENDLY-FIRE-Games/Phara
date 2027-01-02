import { withIcon } from "../ui-icon.js";
import {canSelectCallDevice,type CallDeviceController} from "../call-device-model.js";
import type {Channel,Person,Session} from "./model.js";
import {channelName,personName} from "./model.js";
import {MessengerError} from "./api.js";
import {VoiceClient,makeLiveKitVoiceTransport,type VoiceState,type VoiceAPI,type VoicePresence} from "./voice-client.js";
import {mountVoicePanel} from "./voice-panel.js";
import {VoiceGainPreferences} from "./voice-audio.js";
import {setupVoiceSocialUI} from "./voice-social-ui.js";
import type {EmojiAPI} from "../emoji-picker.js";

type Options={api:VoiceAPI;session:()=>Session|undefined;channel:(id:string)=>Channel|undefined;open:(id:string)=>void;returnToText:()=>void;onChatOpened:()=>void;onAuthLost:()=>void;onNote:(message:string)=>void;audioHost:HTMLElement;voiceHost:HTMLElement;body:HTMLElement;chatToggle:HTMLButtonElement;activeHost:HTMLElement;emojiAPI:EmojiAPI;socialNoticeHost:HTMLElement;receiverV2Handle?:()=>string|undefined};
const button=(text:string,fn:()=>void,label?:string)=>{const b=document.createElement("button");b.type="button";b.textContent=text;if(label)b.setAttribute("aria-label",label);b.onclick=fn;return b;};
const keyOf=(s?:Session)=>s?s.serverScope+":"+s.accountId:"";
export function setupVoiceShell(options:Options){
  const {voiceHost,body,chatToggle,activeHost,audioHost}=options;
  let client:VoiceClient|undefined,scope="",panelID="",panelModerate=false,panelSocial=false,panelClose:ReturnType<typeof mountVoicePanel>|undefined,unsubscribe:(()=>void)|undefined,selected="",intent=0,memberAbort:AbortController|undefined;
  let stopping:Promise<void>|undefined,videoTarget:HTMLElement|undefined;let micDevice="default",speakerDevice="default";let people=new Map<number,Person>(),disposed=false,boundVoiceAPI:VoiceAPI|undefined,social:ReturnType<typeof setupVoiceSocialUI>|undefined;
  const activeLabel=button("",()=>{const id=client?.snapshot().channelId;if(id&&options.channel(id))options.open(id);},"Открыть активный голосовой канал");
  activeLabel.className="messenger-active-voice-label";
  const mic=button("Микрофон",()=>void toggleMic());
  const deaf=button("Звук",()=>{const c=client;if(c)void c.setDeafened(!c.snapshot().deafened);});
  const cameraStop=withIcon(button("",()=>void client?.setCamera(false),"Выключить камеру"),"close","Камера");cameraStop.dataset.essential="true";cameraStop.hidden=true;
  const screenStop=withIcon(button("",()=>void client?.setScreen(false),"Остановить демонстрацию"),"close","Экран");screenStop.dataset.essential="true";screenStop.hidden=true;
  const leave=button("Выйти",()=>void disconnect(),"Выйти из голосового канала");
  const controls=document.createElement("div");controls.className="messenger-active-voice-controls";controls.append(mic,deaf,cameraStop,screenStop,leave);
  activeHost.replaceChildren(activeLabel,controls);const resize=document.querySelector<HTMLElement>("#messenger-voice-chat-resize")!;
  const read=(key:string)=>{try{return localStorage.getItem(key);}catch{return null;}};
  const write=(key:string,value:string)=>{try{localStorage.setItem(key,value);}catch{}};
  const pref=(kind:string,id=panelID)=>"phara:voice:"+scope+":"+kind+":"+id;
  function preferredMic(){return read(pref("mic",micDevice))==="on";}
  async function toggleMic(){const c=client,owner=scope;if(!c||c.snapshot().phase!=="connected")return;const muted=!c.snapshot().muted,device=micDevice;if(!muted&&device!=="default"&&!await c.selectDevice("audioinput",device))return;await c.setMuted(muted);if(client===c&&scope===owner&&c.snapshot().phase==="connected"&&c.snapshot().muted===muted&&!c.snapshot().adminMuted)write(pref("mic",device),muted?"off":"on");}
  async function changeDevice(kind:"audioinput"|"audiooutput"|"videoinput",id:string){const c=client,owner=scope,initial=c?.snapshot(),sid=initial?.session?.id;if(!c||!sid||!initial?.channelId||!options.channel(initial.channelId)?.member)return false;const ok=await c.selectDevice(kind,id),now=c.snapshot();if(!ok||client!==c||scope!==owner||now.session?.id!==sid||now.channelId!==initial.channelId||now.session?.participantId!==initial.session?.participantId||now.phase!=="connected"||!options.channel(initial.channelId)?.member)return false;if(kind==="audioinput"){micDevice=id;write(pref("device","selected"),id);}else if(kind==="audiooutput")speakerDevice=id;return true;}
  function deviceSettings():CallDeviceController|undefined{const c=client,owner=scope,initial=c?.snapshot(),sid=initial?.session?.id;if(!c||!sid||!initial?.channelId)return;const snapshot=()=>{const state=c.snapshot();if(disposed||client!==c||scope!==owner||keyOf(options.session())!==owner||state.phase!=="connected"||state.session?.id!==sid||state.channelId!==initial.channelId||state.session?.participantId!==initial.session?.participantId||!options.channel(initial.channelId!)?.member)return;const enumerable=typeof navigator.mediaDevices?.enumerateDevices==="function";return{input:enumerable&&state.media.deviceCaptureSupported,output:enumerable&&state.media.outputSupported===true,muted:state.muted,microphone:micDevice,speaker:speakerDevice};};if(!snapshot())return;return{snapshot,subscribe(fn){return c.subscribe(()=>fn());},async devices(){if(!snapshot())return [];const items=await c.devices();return snapshot()?items:[];},async select(kind,id){return canSelectCallDevice(snapshot(),kind)?changeDevice(kind,id):false;}};}
  async function stopCurrent(c:VoiceClient){if(stopping)return stopping;speakerDevice="default";const job=c.leave();stopping=job;try{await job;}finally{if(stopping===job)stopping=undefined;}}
  async function disconnect(){const c=client,generation=++intent;if(c)await stopCurrent(c);if(c&&client===c&&intent===generation)options.returnToText();}
  const supported=(s?:Session)=>!!s?.capabilities.includes("voice-v1");
  function paintActive(state?:VoiceState){
    const active=state?.phase==="connected"||state?.phase==="connecting";activeHost.hidden=!active;activeHost.dataset.current=String(!!state&&state.channelId===selected);activeHost.dataset.phase=state?.phase??"idle";
    cameraStop.hidden=!state?.media.camera;screenStop.hidden=!state?.media.sharing;if(!active)return;const channel=state.channelId&&options.channel(state.channelId);
    activeLabel.textContent=(state.phase==="connected"?"Подключено · ":"Подключение · ")+(channel?channelName(channel):"Голосовой канал");
    mic.textContent=state.adminMuted?"Микрофон запрещён":state.muted?"Вкл. микрофон":"Выкл. микрофон";mic.setAttribute("aria-pressed",String(!state.muted));mic.disabled=state.phase!=="connected"||state.deafened||state.adminMuted||!state.media.deviceCaptureSupported;
    deaf.textContent=state.deafened?"Вкл. звук":"Без звука";deaf.setAttribute("aria-pressed",String(state.deafened));deaf.disabled=state.phase!=="connected";
  }
  function hidePanel(){memberAbort?.abort();memberAbort=undefined;videoTarget=undefined;panelClose?.();panelClose=undefined;panelID="";panelModerate=false;panelSocial=false;voiceHost.replaceChildren();voiceHost.hidden=true;chatToggle.hidden=true;body.dataset.voice="false";body.dataset.voiceChat="true";resize.hidden=true;delete resize.dataset.resizing;}
  function clear(){intent++;social?.dispose();social=undefined;boundVoiceAPI=undefined;hidePanel();selected="";memberAbort?.abort();memberAbort=undefined;people.clear();const previous=client;client=undefined;scope="";speakerDevice="default";unsubscribe?.();unsubscribe=undefined;paintActive();if(previous){const job=previous.dispose();stopping=job;void job.finally(()=>{if(stopping===job)stopping=undefined;});}audioHost.replaceChildren();}
  function makeClient(identity:Session){
    const owner=keyOf(identity);
    const boundAPI:VoiceAPI={requestJSON:async<T>(route:string,method?:string,data?:unknown,signal?:AbortSignal)=>{
      if(keyOf(options.session())!==owner||(disposed||scope!==owner)&&!/^\/voice\/[a-zA-Z0-9_-]+\/leave$/.test(route))throw new MessengerError(401,"voice-scope-changed");
      try{return await options.api.requestJSON<T>(route,method,data,signal);}catch(e){if(scope===owner&&e instanceof MessengerError&&e.status===401)queueMicrotask(()=>{if(scope===owner)options.onAuthLost();});throw e;}
    }};
    let storage:Storage|undefined;try{storage=localStorage;}catch{}const gainPrefs=new VoiceGainPreferences(identity.serverScope,identity.accountId,storage);
    const current=new VoiceClient(boundAPI,(cb,media)=>makeLiveKitVoiceTransport(audioHost,cb,media),location.origin,15000,gainPrefs);client=current;scope=owner;micDevice=read(pref("device","selected"))||"default";boundVoiceAPI=boundAPI;ensureSocial(identity,current);unsubscribe=current.subscribe(state=>{if(client!==current)return;paintActive(state);syncSocial(current);syncVideo();if(state.phase==="error"&&state.error==="voice-session-unavailable")options.onNote("Голосовой сеанс завершён или доступ отозван.");});return current;
  }
  function syncSocial(current:VoiceClient){
    if(!social||client!==current)return;const own=current.socialIdentity(),identity=options.session(),state=current.snapshot();
    // The local SFU transport alone is not enough: wait for authoritative ACTIVE presence.
    const active=own&&identity&&state.participants.some(p=>p.connected&&p.accountId===own.accountId&&p.participantId===own.participantId);
    social.setScope(active&&own&&identity?{...own,serverScope:identity.serverScope}:undefined);social.sync();
  }
  function ensureSocial(identity:Session,current:VoiceClient){
    const enabled=identity.capabilities.includes("voice-social-v1");if(!enabled){social?.dispose();social=undefined;return;}if(social||!boundVoiceAPI)return;
    social=setupVoiceSocialUI({receiverV2Handle:options.receiverV2Handle,api:boundVoiceAPI,origin:location.origin,emojiAPI:options.emojiAPI,tileHost:voiceHost,noticeHost:options.socialNoticeHost,label:account=>personName(people.get(account),"Участник"),participants:()=>new Map(current.snapshot().participants.map(p=>[p.participantId,p])),deafened:()=>current.snapshot().deafened,onAuthLost:options.onAuthLost,note:options.onNote,onReady:ready=>{
      for(const b of voiceHost.querySelectorAll<HTMLButtonElement>(".messenger-voice-social-action"))b.disabled=!ready||b.dataset.eligible!=="true";
    }});social.setIdentity({serverScope:identity.serverScope,accountId:identity.accountId});syncSocial(current);
  }
  function reloadPeople(id:string,current:VoiceClient){memberAbort?.abort();const abort=new AbortController();memberAbort=abort;people=new Map();void options.api.requestJSON<{people:Person[]}>(`/channels/${id}/members`,"GET",undefined,abort.signal).then(result=>{if(client===current&&!abort.signal.aborted&&panelID===id&&Array.isArray(result.people)){people=new Map(result.people.filter(p=>Number.isSafeInteger(p.accountId)&&p.accountId>0).map(p=>[p.accountId,p]));panelClose?.refresh();}}).catch(()=>{});}
  const compact=matchMedia("(max-width:900px)");
  function syncVideo(){if(!client||!panelID)return;const state=client.snapshot();const host=state.channelId===panelID&&(state.phase==="connected"||state.phase==="connecting")&&(!compact.matches||body.dataset.voiceChat!=="true")?voiceHost.querySelector<HTMLElement>(".messenger-voice-stream-host")??undefined:undefined;if(videoTarget!==host){videoTarget=host;client.setVideoHost(host);}}
  const resizeChanged=()=>{resize.hidden=body.dataset.voiceChat!=="true"||compact.matches||!panelID;if(!resize.hidden)setWidth(Number(read(pref("chat-width","width")))||400);else delete resize.dataset.resizing;syncVideo();};compact.addEventListener("change",resizeChanged);
  function setWidth(value:number){const max=Math.max(280,Math.min(720,body.clientWidth-320,body.clientWidth*.55));const width=Math.round(Math.max(280,Math.min(max,value)));document.body.style.setProperty("--voice-chat-width",width+"px");resize.setAttribute("aria-valuenow",String(width));resize.setAttribute("aria-valuemin","280");resize.setAttribute("aria-valuemax",String(max));return width;}
  resize.addEventListener("pointerdown",e=>{if(e.button!==0||compact.matches)return;e.preventDefault();resize.setPointerCapture(e.pointerId);resize.dataset.resizing="true";});resize.addEventListener("lostpointercapture",()=>{delete resize.dataset.resizing;});resize.addEventListener("pointercancel",()=>{delete resize.dataset.resizing;});resize.addEventListener("pointermove",e=>{if(!resize.hasPointerCapture(e.pointerId))return;setWidth(body.getBoundingClientRect().right-e.clientX);});resize.addEventListener("pointerup",e=>{if(resize.hasPointerCapture(e.pointerId)){resize.releasePointerCapture(e.pointerId);delete resize.dataset.resizing;write(pref("chat-width","width"),resize.getAttribute("aria-valuenow")||"400");}});resize.addEventListener("keydown",e=>{if(!["ArrowLeft","ArrowRight","Home","End"].includes(e.key))return;e.preventDefault();const w=Number(resize.getAttribute("aria-valuenow"))||400;write(pref("chat-width","width"),String(setWidth(e.key==="Home"?280:e.key==="End"?720:w+(e.key==="ArrowLeft"?24:-24))));});
  function setChatVisible(show:boolean,save=true){if(show&&save)options.onChatOpened();body.dataset.voiceChat=String(show);resize.hidden=!show||compact.matches;if(resize.hidden)delete resize.dataset.resizing;if(save&&panelID&&scope)write(pref("chat"),String(show));if(show)setWidth(Number(read(pref("chat-width","width")))||400);chatToggle.setAttribute("aria-expanded",String(show));chatToggle.setAttribute("aria-label",show?"Скрыть чат":"Чат канала");chatToggle.title=show?"Скрыть чат":"Чат канала";syncVideo();}
  chatToggle.onclick=()=>setChatVisible(body.dataset.voiceChat!=="true");
  async function select(channel?:Channel,identity?:Session,explicit=false){
    if(disposed)return;const owner=keyOf(identity);if(scope&&scope!==owner)clear();const id=channel?.member?channel.id:"";if(selected!==id){selected=id;intent++;paintActive(client?.snapshot());}
    if(!identity||!supported(identity)){if(client)clear();else hidePanel();return;}if(!channel?.member||channel.kind!=="voice"){hidePanel();return;}
    const current=client??makeClient(identity);ensureSocial(identity,current);
    const canModerate=channel.canManage||identity.platformAdmin,hasSocial=!!social;
    if(panelID!==id||panelModerate!==canModerate||panelSocial!==hasSocial){const state=current.snapshot(),here=state.channelId===id&&(state.phase==="connected"||state.phase==="connecting");const preserveChat=panelID===id?body.dataset.voiceChat==="true":here&&read(pref("chat",id))==="true";hidePanel();panelID=id;panelModerate=canModerate;panelSocial=hasSocial;body.dataset.voice="true";voiceHost.hidden=false;chatToggle.hidden=false;chatToggle.onclick=()=>setChatVisible(body.dataset.voiceChat!=="true");panelClose=mountVoicePanel(voiceHost,current,{channelId:id,accountId:identity.accountId,canModerate,label:account=>personName(people.get(account),"Участник"),onOpenChat:()=>setChatVisible(body.dataset.voiceChat!=="true"),onLeave:()=>void disconnect(),onJoin:()=>select(channel,identity,true),onCancelJoin:async()=>{if(client!==current||selected!==id)return;intent++;const state=current.snapshot();if(state.channelId===id&&state.phase==="connecting")await stopCurrent(current);},previewPresence:async signal=>{if(client!==current||panelID!==id||selected!==id||!options.channel(id)?.member||!boundVoiceAPI)throw Error("voice-preview-obsolete");const result=await boundVoiceAPI.requestJSON<{participants:VoicePresence[]}>(`/channels/${id}/voice/presence`,"GET",undefined,signal);if(signal.aborted||client!==current||panelID!==id||selected!==id||!options.channel(id)?.member||!Array.isArray(result?.participants)||result.participants.some(person=>!person||person.channelId!==id||!Number.isSafeInteger(person.accountId)||person.accountId<=0||typeof person.connected!=="boolean"||typeof person.participantId!=="string"||!person.participantId))throw Error("voice-preview-unavailable");return result.participants;},onMic:()=>void toggleMic(),preferredMic,selectedDevice:()=>micDevice,onDevice:changeDevice,person:account=>people.get(account),...(social?{onRing:(accountId:number,participantId:string)=>void social?.ring(accountId,participantId),onEmoji:(anchor:HTMLElement)=>social?.openEmoji(anchor),onOpenSocialPreferences:()=>void social?.openPreferences(),socialReady:()=>!!social?.ready()}: {})});setChatVisible(preserveChat,false);reloadPeople(id,current);}
    if(!explicit)return;
    const generation=++intent;const alive=()=>!disposed&&scope===owner&&client===current&&intent===generation&&selected===id&&options.channel(id)?.member===true;
    const available=await current.availability();if(!alive())return;if(!available)throw Error("voice-unavailable");
    const state=current.snapshot();if(state.channelId&&state.channelId!==id&&(state.phase==="connected"||state.phase==="connecting")){await stopCurrent(current);if(!alive())return;}
    if(stopping)await stopping;try{if(alive()){if(current.snapshot().phase!=="connected")speakerDevice="default";await current.join(id);}}catch{if(alive())options.onNote("Не удалось переключить голосовой канал.");}
  }
  function prune(ids:ReadonlySet<string>){const state=client?.snapshot();if(state?.channelId&&!ids.has(state.channelId)){intent++;if(client)void stopCurrent(client);}if(panelID&&!ids.has(panelID))hidePanel();}
  return{select,prune,clear,deviceSettings,openChat(){if(panelID&&body.dataset.voiceChat!=="true")setChatVisible(true);},closeChat(){if(panelID&&body.dataset.voiceChat==="true")setChatVisible(false);},closeMobileChat(){if(!compact.matches||!panelID||body.dataset.voiceChat!=="true")return false;setChatVisible(false);return true;},hasActive(){const phase=client?.snapshot().phase;return phase==="connected"||phase==="connecting";},dispose(){clear();disposed=true;compact.removeEventListener("change",resizeChanged);chatToggle.onclick=null;}};
}
