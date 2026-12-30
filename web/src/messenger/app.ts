import {setupNativeTabWidthSettings} from "../native-tab-width-settings.js";
import {participantProfileTarget,renderParticipantRow} from "./participant-row.js";
import {nextChannelPanel,type ChannelPanel} from "./channel-info-navigation.js";
import {channelInfoIdentifier,channelInfoLink,channelMemberAction} from "./channel-info-details.js";
import {setupAppearancePortability} from "../appearance-portability-settings.js";
import {setupWorkspaceInboxPreference} from "../workspace-inbox-preference.js";
import {setupListDensitySettings} from "../list-density-settings.js";
import {setupAccentColorSettings} from "../accent-settings.js";
import {setupCallDeviceSettings} from "../call-device-settings.js";
import {setupChatPreferences} from "../chat-preferences-settings.js";
import {setupClientUpdates} from "../client-updates.js";
import {setupPersonalCLIConnections} from "../personal-cli-connections.js";
import {setupPersonalCLIApproval} from "../personal-cli-approval.js";
import {setupVoicePreferencesSettings} from "../voice-preferences-settings.js";
import {setupAccountMenu,paintAccountHeader,sharedAccountRoute,sharedLauncherRoute,finishAccountSession,type AccountView} from "../account-chrome.js";
import {installLiveAccountPanels,paintAccountPanelDetails} from "../live-account-panels.js";
import {mountLiveAccountOverlay} from "../live-account-overlay.js";
import {setupContentTextSettings} from "../content-text-settings.js";
import {setupReducedMotionSettings} from "../reduced-motion-settings.js";
import {setupAppearanceSettings} from "../appearance-settings.js";
import {setupDeviceShortcutSettings} from "../device-shortcut-settings.js";
import {deviceShortcutMatches,setupShortcutHint} from "../device-shortcuts.js";
import {setupProfileIdentity} from "../profile-identity.js";
import {makeProfileDetailsDraftAPI,verifiedProfileDetailsScope} from "../profile-details-draft-api.js";
import {mountProfileDetailsDraft} from "../profile-details-draft.js";
import {boundProfileRequest} from "../bound-profile-request.js";
import type {AccountProfile} from "../person.js";
import { renderEmoji, openEmojiPicker, type EmojiAPI } from "../emoji-picker.js";
import { MessengerAPI, MessengerError, type ChannelInput } from "./api.js";
import {refreshMessengerNavigation,sameNavigationContent,type AuthorizedNavigation} from "./navigation-refresh.js";
import {UUID} from "./message-model.js";
import {setupMessengerNavigationDrag} from "./navigation-drag.js";
import { setupMessengerChat } from "./chat.js";
import {setupPanelLayoutReset} from "../panel-layout-reset.js";
import {setupNavigationCacheSettings} from "../navigation-cache-settings.js";
import {setupCurrentSessionSettings} from "../current-session-settings.js";
import {setupMessengerPaneResize} from "./pane-resize.js";
import {setupNativeShell} from "../native-shell.js";
import type {setupVoiceShell} from "./voice-shell.js";
import {validatedUnread} from "./receipt-model.js";
import { channelName, defaultCategories, isUngrouped, ungroupedDestination, deleteCategory, emptyPreferences, moveCategory, moveChannel, personName, reconcile, sameChannelAuthority, shiftBefore, type Category, type Channel, type Person, type Preferences, type Session } from "./model.js";
const $=<T extends HTMLElement=HTMLElement>(id:string)=>document.getElementById(id) as T;
const button=(text:string,action:()=>void,label?:string)=>{const b=document.createElement("button");b.type="button";b.textContent=text;if(label){b.title=label;b.setAttribute("aria-label",label);}b.addEventListener("click",action);return b;};
const api=new MessengerAPI();
const accountMenu=setupAccountMenu();
const accountPanels=installLiveAccountPanels();
const appearanceSettings=setupAppearanceSettings(accountPanels.appearance),motionSettings=setupReducedMotionSettings(accountPanels.appearance),contentTextSettings=setupContentTextSettings(accountPanels.appearance),accentSettings=setupAccentColorSettings(accountPanels.appearance),densitySettings=setupListDensitySettings(accountPanels.appearance);
const appearancePortable=setupAppearancePortability(accountPanels.appearance,{theme:appearanceSettings,reducedMotion:motionSettings,contentTextSize:contentTextSettings,accentColor:accentSettings,listDensity:densitySettings});
const inboxPreference=setupWorkspaceInboxPreference(accountPanels.voice);
const shortcutSettings=setupDeviceShortcutSettings(accountPanels.shortcuts);setupShortcutHint($("messenger-search"),"shortcuts.messenger.search","Поиск сообщений");
const nativeShell=setupNativeShell({prepareLeave:canLeaveMessenger,sessionInvalidated:()=>resetView("Сеанс завершён. Войдите снова.",true),checkUpdates:()=>{liveSettings.open("updates");}});
nativeShell.setService("messenger");
const nativeTabWidth=setupNativeTabWidthSettings(accountPanels.appearance,nativeShell);
const shell=$("messenger-shell"), sidebar=$("messenger-sidebar"), categoriesHost=$("messenger-categories"), directHost=$("messenger-direct-list"), feedback=$("messenger-feedback");
const channelDialog=$<HTMLDialogElement>("messenger-channel-dialog"), channelForm=$<HTMLFormElement>("messenger-channel-form"), categoryDialog=$<HTMLDialogElement>("messenger-category-dialog"), categoryForm=$<HTMLFormElement>("messenger-category-form"), orderDialog=$<HTMLDialogElement>("messenger-order-dialog"), lookupDialog=$<HTMLDialogElement>("messenger-lookup-dialog");
let session:Session|undefined,channels:Channel[]=[],prefs:Preferences=emptyPreferences(),selected:string|undefined,editingChannel:Channel|undefined,editingCategory:Category|undefined,emoji="",closeEmoji:(()=>void)|undefined;
let preferencesFresh=false;
let profileDetailsScope:string|undefined;
let accountEmail="",endingAccount=false,lastText:string|undefined,disabledVoiceID="";
const profileAPI=boundProfileRequest(()=>session&&accountEmail?{epoch,accountId:session.accountId,serverScope:session.serverScope}:undefined,()=>resetView("Сеанс завершён. Войдите снова.",true));
const profileIdentity=setupProfileIdentity(profileAPI,()=>resetView("Сеанс завершён. Войдите снова.",true));
const memberProfileHost=document.createElement("div");$("messenger-participants-list").after(memberProfileHost);
const profileDetails=mountProfileDetailsDraft(accountPanels.profile,memberProfileHost,makeProfileDetailsDraftAPI(()=>session&&accountEmail&&profileDetailsScope===session.serverScope&&!shell.hidden?{accountId:session.accountId,serverScope:session.serverScope,epoch,origin:location.origin}:undefined,()=>resetView("Сеанс завершён. Войдите снова.",true)));
const voicePreferences=setupVoicePreferencesSettings(accountPanels.voice,()=>accountEmail?session?.accountId:undefined,()=>void refresh());
const personalCLI=setupPersonalCLIConnections(accountPanels.security,()=>accountEmail?session?.accountId:undefined,()=>void refresh());
const cliApproval=setupPersonalCLIApproval(accountPanels.security,()=>session&&accountEmail&&!shell.hidden?{accountId:session.accountId,epoch,serverScope:session.serverScope}:undefined,()=>resetView("Сеанс завершён. Войдите снова.",true),canLeaveMessenger);
const clientUpdates=setupClientUpdates(async<T>(route:string)=>{
 const identity=session,current=epoch;if(!identity||!accountEmail||!/^\/api\/client-releases\/(?:windows|android)$/.test(route))throw new Error("unverified-release");
 const response=await fetch(route,{credentials:"same-origin",cache:"no-store",redirect:"error",headers:{"X-Phara-Account":String(identity.accountId)},signal:AbortSignal.timeout(10000)});
 const valid=()=>current===epoch&&session?.accountId===identity.accountId&&session.serverScope===identity.serverScope&&!!accountEmail;
 if(!valid())throw new Error("stale-release");if(!response.ok){if(response.status===401)resetView("Сеанс завершён. Войдите снова.",true);throw new MessengerError(response.status,"release-unavailable");}
 const value=await response.json();if(!valid())throw new Error("stale-release");return value as T;
},canLeaveMessenger,"Завершите голосовой звонок и отправьте или удалите черновики перед обновлением.");
const chatPreferences=setupChatPreferences(accountPanels.chat,()=>session&&accountEmail?{accountId:session.accountId,epoch}:undefined,async()=>session);
const callDevices=setupCallDeviceSettings(accountPanels.devices,()=>accountEmail&&session?voice?.deviceSettings():undefined);
const currentSessionSettings=setupCurrentSessionSettings(accountPanels.security,()=>accountEmail&&!shell.hidden?session?.accountId:undefined,()=>void refresh());
const navigationCacheSettings=setupNavigationCacheSettings(accountPanels.cache);
const liveSettings=mountLiveAccountOverlay({panels:accountPanels,allowed:()=>!!session&&!!accountEmail&&!shell.hidden,onLeaveSection:panel=>{if(panel==="cache")navigationCacheSettings.clear();if(panel==="appearance")panelLayoutReset.cancelTransfer();if(panel==="profile")profileDetails.clear();if(panel==="security"){cliApproval.pause();currentSessionSettings.clear();}if(panel==="voice")voicePreferences.cancelExclusionReset();},onClose:()=>{cliApproval.pause();profileDetails.clear();currentSessionSettings.clear();voicePreferences.cancelExclusionReset();personalCLI.cancel();chatPreferences.clear();callDevices.clear();shortcutSettings.cancelImport();appearancePortable.cancelTransfer();panelLayoutReset.cancelTransfer();navigationCacheSettings.clear();},onSelect:panel=>{if(panel!=="cache")navigationCacheSettings.clear();if(panel!=="profile")profileDetails.clear();if(panel!=="voice")voicePreferences.cancelExclusionReset();if(panel!=="security"){cliApproval.pause();personalCLI.cancel();currentSessionSettings.clear();}if(panel!=="chat")chatPreferences.clear();if(panel!=="devices")callDevices.clear();if(panel!=="shortcuts")shortcutSettings.cancelImport();if(panel!=="appearance"){appearancePortable.cancelTransfer();panelLayoutReset.cancelTransfer();}if(panel==="profile"){profileIdentity.open();void profileDetails.open();}else if(panel==="appearance"){appearanceSettings.open();motionSettings.open();contentTextSettings.open();accentSettings.open();densitySettings.open();appearancePortable.open();panelLayoutReset.open();}else if(panel==="shortcuts")shortcutSettings.open();else if(panel==="voice"){voicePreferences.open();inboxPreference.open();}else if(panel==="updates")clientUpdates.openSettings();else if(panel==="chat")void chatPreferences.open();else if(panel==="devices")callDevices.open();else if(panel==="cache")navigationCacheSettings.open();else {personalCLI.open();currentSessionSettings.open();cliApproval.focusIfPending();}}});
let voice:ReturnType<typeof setupVoiceShell>|undefined,voiceLoad:Promise<typeof import("./voice-shell.js")>|undefined,voiceSelection=0;
let unreadTimer=0,unreadAbort:AbortController|undefined,reportedUnread:number|undefined;let epoch=0,refreshAbort:AbortController|undefined,lookupAbort:AbortController|undefined,refreshing=false,pending=false,feedbackTimer=0;
const navigationDrag=setupMessengerNavigationDrag({sidebar,categories:categoriesHost,direct:directHost,
  snapshot:()=>session&&!shell.hidden?{epoch,prefs,channels,ready:preferencesFresh&&!refreshing&&!pending&&!endingAccount}:undefined,
  save:next=>savePrefs(next,true),render:renderSidebar,
  expand:(cat,section)=>{
    const toggle=section.querySelector<HTMLButtonElement>(".messenger-category-toggle");if(toggle){toggle.setAttribute("aria-expanded","true");const chevron=toggle.querySelector("span");if(chevron)chevron.textContent="▾";}
    for(const id of cat.channelIds){const c=channel(id);if(c)section.append(renderChannel(c,cat.id));}
  }
});
function note(message:string){feedback.textContent=message;window.clearTimeout(feedbackTimer);feedbackTimer=window.setTimeout(()=>feedback.textContent="",6000);}
function errorMessage(e:unknown){if(e instanceof MessengerError){if(e.status===401)return "Сеанс завершён. Войдите снова.";if(e.status===403||e.status===404)return "Доступ к каналу или действию отсутствует.";if(e.status===409)return "Данные изменились на другом устройстве. Список обновлён.";if(e.status===429)return "Слишком много запросов. Повторите позже.";if(e.status===400)return "Проверьте название, параметры и эмодзи.";}return "Не удалось выполнить действие. Повторите позже.";}
function authFailure(e:unknown){return e instanceof MessengerError&&e.status===401;}
function readChannelURL(){return new URLSearchParams(location.search).get("channel")||undefined;}
function readMessageURL(){const id=new URLSearchParams(location.search).get("message");return id&&UUID.test(id)?id:undefined;}
function writeChannelURL(id?:string){const url=new URL(location.href);url.searchParams.delete("message");if(id)url.searchParams.set("channel",id);else url.searchParams.delete("channel");if(url.href!==location.href)history.replaceState(null,"",url);}
function resetView(message:string,login=false){
  navigationDrag.reset();
  closeAddMenu();liveSettings.clear();currentSessionSettings.clear();clientUpdates.setAccount();chatPreferences.clear();profileIdentity.clear();profileDetailsScope=undefined;profileDetails.clear();appearanceSettings.clear();nativeTabWidth.clear();motionSettings.clear();contentTextSettings.clear();accentSettings.clear();densitySettings.clear();appearancePortable.clear();shortcutSettings.clear();voicePreferences.clear();inboxPreference.clear();personalCLI.clear();cliApproval.clear();paintAccountPanelDetails("",false);lastText=undefined;disabledVoiceID="";accountEmail="";paintAccountHeader("");$("personal-settings-button").hidden=true;accountMenu.close();$("header-profile").hidden=true;document.documentElement.removeAttribute("data-theme");closeChannelPanel();panelChannel=undefined;knownMembers=undefined;setMobileChannel(false);
  epoch++;voiceSelection++;voice?.clear();$("messenger-voice-host").replaceChildren();$("messenger-voice-host").hidden=true;$("messenger-channel-body").dataset.voice="false";$("messenger-channel-body").dataset.voiceChat="true";$("messenger-voice-chat-toggle").hidden=true;$("messenger-voice-chat-resize").hidden=true;nativeShell.setSignedIn(false);window.clearTimeout(unreadTimer);unreadTimer=0;reportedUnread=undefined;unreadAbort?.abort();unreadAbort=undefined;chat.clear();refreshAbort?.abort();lookupAbort?.abort();api.clear();session=undefined;preferencesFresh=false;paneResize.setScope();panelLayoutReset.clear();navigationCacheSettings.clear();channels=[];prefs=emptyPreferences();selected=undefined;editingChannel=undefined;editingCategory=undefined;closeEmoji?.();closeEmoji=undefined;pending=false;
  for(const dialog of [channelDialog,categoryDialog,orderDialog,lookupDialog])if(dialog.open)dialog.close();
  categoriesHost.replaceChildren();directHost.replaceChildren();$("messenger-lookup-results").replaceChildren();$("messenger-member-list").replaceChildren();$("messenger-channel-name").textContent="Каналы";$("messenger-channel-description").textContent="";$("messenger-channel-icon").replaceChildren();$("messenger-channel-icon").hidden=true;$("messenger-channel-members").hidden=true;$("messenger-channel-info").hidden=true;$("messenger-member-count").hidden=true;$("messenger-participants-list").replaceChildren();
  channelForm.reset();categoryForm.reset();$("messenger-emoji-pick").textContent="☺";$("messenger-order-title").textContent="Действия";$("messenger-order-actions").replaceChildren();$("messenger-lookup-title").textContent="";$("messenger-lookup-status").textContent="";$<HTMLInputElement>("messenger-lookup-query").value="";memberRows=[];memberChannel=undefined;feedback.textContent="";shell.hidden=true;$("messenger-unavailable").hidden=false;$("messenger-unavailable").querySelector("h1")!.textContent=login?"Войдите в Phara":"Мессенджер недоступен";$("messenger-connection-message").textContent=message;$("messenger-retry").hidden=login;$("messenger-signin").hidden=!login;$<HTMLAnchorElement>("messenger-signin").href=sharedLauncherRoute(location.search,nativeShell.available);writeChannelURL();
}
async function canLeaveMessenger(){if(voice?.hasActive()){note("Выйдите из голосового канала перед переходом или обновлением.");return false;}if(chat.hasUnsent()){note("Отправьте или завершите черновики перед переходом.");return false;}return true;}
async function openShared(view?:AccountView){const identity=session,current=epoch;accountMenu.close();if(view==="profile"||view==="appearance"||view==="account-settings"){liveSettings.open(view==="account-settings"?"security":view,$("profile-toggle"));return;}if(identity&&!await canLeaveMessenger())return;if(current!==epoch||identity?.accountId!==session?.accountId||identity?.serverScope!==session?.serverScope)return;location.assign(view&&identity?sharedAccountRoute(view,location.search,nativeShell.available,selected):sharedLauncherRoute(location.search,nativeShell.available));}
async function platformAccount(identity:Session,signal:AbortSignal){
 try{const response=await fetch("/api/auth/session",{credentials:"same-origin",cache:"no-store",redirect:"error",signal});if([401,403].includes(response.status))throw new MessengerError(401,"account-session");if(!response.ok)return;const value=await response.json() as {accountId:number;email:string;admin:boolean;profile?:AccountProfile;profileDetailsScope?:unknown};if(value.accountId!==identity.accountId||typeof value.admin!=="boolean"||value.admin!==identity.platformAdmin)throw new MessengerError(401,"account-session-changed");if(typeof value.email!=="string"||!value.email)return;return value;}catch(error){if(authFailure(error)||signal.aborted)throw error;return undefined;}
}
function showAccountHeader(identity:Session,platform?:Awaited<ReturnType<typeof platformAccount>>){const scope=verifiedProfileDetailsScope(platform?.profileDetailsScope);const nextScope=scope===identity.serverScope?scope:undefined;if(nextScope!==profileDetailsScope){profileDetails.clear();profileDetailsScope=nextScope;}if(platform){accountEmail=platform.email;paintAccountPanelDetails(accountEmail,identity.platformAdmin&&platform.admin);profileIdentity.sync(accountEmail,identity.accountId,platform.profile?.id===identity.accountId?platform.profile:undefined);appearanceSettings.show(identity.accountId);motionSettings.show(identity.accountId);contentTextSettings.show(identity.accountId);accentSettings.show(identity.accountId);densitySettings.show(identity.accountId);appearancePortable.show(identity.accountId);shortcutSettings.show(identity.accountId);inboxPreference.show(identity.accountId);}else if(!accountEmail)paintAccountHeader("Аккаунт");$("header-profile").hidden=false;$("personal-settings-button").hidden=!accountEmail;for(const control of document.querySelectorAll<HTMLButtonElement>('[data-account-view="profile"]'))control.disabled=!accountEmail;}
async function endAccount(switching:boolean){const identity=session,current=epoch;if(!identity||endingAccount)return;endingAccount=true;accountMenu.close();try{const done=await finishAccountSession({canLeave:canLeaveMessenger,prepareSessionEnd:()=>nativeShell.prepareSessionEnd(),logout:async()=>{if(epoch!==current||session?.accountId!==identity.accountId||session?.serverScope!==identity.serverScope)throw new MessengerError(401,"account-session");const response=await fetch("/api/auth/logout",{method:"POST",headers:{"Content-Type":"application/json","X-Phara-Account":String(identity.accountId)},body:"{}",credentials:"same-origin",cache:"no-store",redirect:"error",signal:AbortSignal.timeout(10000)});if(!response.ok)throw new MessengerError(response.status,"logout");},sessionEnded:()=>nativeShell.sessionEnded(),onDenied:()=>note("Не удалось сохранить все вкладки этого сервера. Завершите редактирование и повторите выход.")});if(done){resetView(switching?"Войдите под другим аккаунтом.":"Сеанс завершён.",true);location.assign(sharedLauncherRoute(location.search,nativeShell.available));}}catch(error){if(authFailure(error))resetView(errorMessage(error),true);else note("Не удалось завершить сеанс.");}finally{endingAccount=false;}}
function setMobileChannel(value:boolean){shell.dataset.mobileChannel=String(value);$("messenger-header").dataset.mobileChannel=String(value);}
function channel(id?:string){return channels.find(c=>c.id===id&&c.member);}
function choose(id?:string,focus=false,joinVoice=false,message?:string){const c=channel(id);selected=c?.id;if(c&&c.kind!=="voice")lastText=c.id;writeChannelURL(selected);setMobileChannel(Boolean(c));render(message);if(joinVoice&&c?.kind==="voice")void configureVoice(c,true);if(focus&&c)$("messenger-content").focus();}
function showDisabledVoice(c:Channel,identity:Session){const host=$("messenger-voice-host"),body=$("messenger-channel-body"),toggle=$<HTMLButtonElement>("messenger-voice-chat-toggle");if(disabledVoiceID===c.id&&host.querySelector(".messenger-voice-unavailable"))return;disabledVoiceID=c.id;const key="phara:voice:"+identity.serverScope+":"+identity.accountId+":chat:"+c.id;const set=(show:boolean)=>{if(show)closeChannelPanel();body.dataset.voiceChat=String(show);toggle.setAttribute("aria-expanded",String(show));toggle.title=show?"Скрыть чат":"Чат канала";toggle.setAttribute("aria-label",toggle.title);try{localStorage.setItem(key,String(show));}catch{}};let initial=false;try{initial=localStorage.getItem(key)==="true";}catch{}const stage=document.createElement("section");stage.className="messenger-voice-unavailable";const heading=document.createElement("h2");heading.textContent="Голосовой сервис недоступен";const desc=document.createElement("p");desc.className="muted";desc.textContent="Голосовая связь сейчас выключена. Чат канала доступен.";const open=button("Чат канала",()=>set(body.dataset.voiceChat!=="true"));stage.append(heading,desc,open);host.replaceChildren(stage);host.hidden=false;body.dataset.voice="true";toggle.hidden=false;toggle.onclick=()=>set(body.dataset.voiceChat!=="true");set(initial);}
async function configureVoice(c?:Channel,explicit=false){const identity=session,current=epoch; if(!identity||!c?.member||c.kind!=="voice"||!identity.capabilities.includes("voice-v1")){voiceSelection++;void voice?.select(c,identity);if(identity&&c?.member&&c.kind==="voice"){showDisabledVoice(c,identity);}else if(disabledVoiceID){disabledVoiceID="";$("messenger-voice-host").hidden=true;$("messenger-voice-host").replaceChildren();$("messenger-channel-body").dataset.voice="false";$("messenger-channel-body").dataset.voiceChat="true";$("messenger-voice-chat-toggle").hidden=true;}return;}disabledVoiceID="";const generation=explicit?++voiceSelection:voiceSelection;try{if(!voice){voiceLoad??=import("./voice-shell.js");const module=await voiceLoad;if(epoch!==current||selected!==c.id||session?.accountId!==identity.accountId||session.serverScope!==identity.serverScope)return;voice??=module.setupVoiceShell({api,session:()=>session,channel,open:id=>choose(id,true),returnToText:()=>{if(channel(selected)?.kind==="voice")choose(channel(lastText)?.kind!=="voice"&&channel(lastText)?.member?lastText:channels.find(c=>c.member&&c.kind!=="voice")?.id,true);},onChatOpened:()=>closeChannelPanel(),onAuthLost:()=>resetView("Сеанс завершён. Войдите снова.",true),onNote:note,audioHost:$("messenger-voice-audio"),voiceHost:$("messenger-voice-host"),body:$("messenger-channel-body"),chatToggle:$<HTMLButtonElement>("messenger-voice-chat-toggle"),activeHost:$("messenger-active-voice"),emojiAPI,socialNoticeHost:$("messenger-voice-social-notice")});}if(epoch===current&&selected===c.id&&(!explicit||generation===voiceSelection))await voice.select(c,identity,explicit);}catch{if(epoch===current){voiceLoad=undefined;note("Голосовой модуль недоступен. Текстовый чат работает.");}}}
function applyAuthorizedNavigation(value:AuthorizedNavigation<Awaited<ReturnType<typeof platformAccount>>>,preferences:Preferences,warm:boolean){
  const {identity,channels:list,platform}=value,first=!session,previousChannels=channels,previousPrefs=prefs,previousSelected=selected;
  session=identity;paneResize.setScope(identity);nativeShell.setSignedIn(true,identity.accountId);channels=list;prefs=reconcile(preferences,channels);showAccountHeader(identity,platform);nativeTabWidth.show(accountEmail?identity.accountId:undefined);clientUpdates.setAccount(accountEmail?identity.accountId:undefined);
  const target=channel(selected??readChannelURL()),message=readMessageURL();selected=target?.id;if(target&&target.kind!=="voice")lastText=target.id;writeChannelURL(selected);
  if(editingChannel&&!channel(editingChannel.id)&&channelDialog.open)channelDialog.close();
  if(lookupMode==="members"&&lookupDialog.open&&!channel(memberChannel))lookupDialog.close();
  if(first)setMobileChannel(Boolean(selected));else if(!selected)setMobileChannel(false);
  $("messenger-unavailable").hidden=true;shell.hidden=false;
  if(cliApproval.sync()&&liveSettings.open("security"))requestAnimationFrame(()=>{if(session&&accountEmail&&liveSettings.isOpen()&&!accountPanels.security.hidden)cliApproval.focusIfPending();});
  // Retain already mounted same-context chat/sidebar when authorized data did not change.
  // This is NOT a detached channel/history cache; render/prune still run for membership changes.
  if(!warm||first||previousSelected!==selected||message||!sameNavigationContent(previousChannels,previousPrefs,channels,prefs))render(message);
}
async function refresh(){
  if(refreshing||pending||endingAccount)return;profileDetails.closeMember();refreshing=true;shell.setAttribute("aria-busy","true");refreshAbort?.abort();const controller=new AbortController();refreshAbort=controller;const current=epoch,previous=session,warm=!!session&&!shell.hidden&&!!channel(selected);
  const active=()=>!controller.signal.aborted&&current===epoch&&refreshAbort===controller;
  try{
    await refreshMessengerNavigation({previous,warm,signal:controller.signal,active,session:()=>api.session(controller.signal),channels:()=>api.channels(controller.signal),platform:identity=>platformAccount(identity,controller.signal),preferences:()=>api.preferences(controller.signal),
      onAuthorityChanged:()=>resetView("\u041f\u0440\u0430\u0432\u0430 \u0434\u043e\u0441\u0442\u0443\u043f\u0430 \u0438\u0437\u043c\u0435\u043d\u0438\u043b\u0438\u0441\u044c. \u041e\u0431\u043d\u043e\u0432\u0438\u0442\u0435 \u043c\u0435\u0441\u0441\u0435\u043d\u0434\u0436\u0435\u0440.",false),
      onCold:(value,preferences)=>{preferencesFresh=true;applyAuthorizedNavigation(value,preferences,false);},
      onWarmAuthorized:value=>{preferencesFresh=false;applyAuthorizedNavigation(value,prefs,true);},
      onWarmPreferences:value=>{const next=reconcile(value,channels),changed=!sameNavigationContent(channels,prefs,channels,next);prefs=next;preferencesFresh=true;if(changed)render();},
      onWarmPreferenceFailure:()=>note("\u041d\u0435 \u0443\u0434\u0430\u043b\u043e\u0441\u044c \u043e\u0431\u043d\u043e\u0432\u0438\u0442\u044c \u043d\u0430\u0441\u0442\u0440\u043e\u0439\u043a\u0438 \u043d\u0430\u0432\u0438\u0433\u0430\u0446\u0438\u0438. \u041f\u043e\u0432\u0442\u043e\u0440\u0438\u0442\u0435 \u043e\u0431\u043d\u043e\u0432\u043b\u0435\u043d\u0438\u0435."),
    });
  }catch(e){if(active())resetView(errorMessage(e),authFailure(e));}
  finally{if(refreshAbort===controller){refreshing=false;shell.removeAttribute("aria-busy");}}
}
// A trusted current-channel revoke must beat a delayed channel-list response.
function cancelNavigationRefresh(){const old=refreshAbort;refreshAbort=undefined;old?.abort();refreshing=false;preferencesFresh=false;if(!pending)shell.removeAttribute("aria-busy");}
function avatar(person:Person|undefined,fallback:string){
  const node=document.createElement("span");node.className="messenger-row-icon messenger-avatar";node.setAttribute("aria-hidden","true");const initial=[...personName(person,fallback)].find(ch=>/[\p{L}\p{N}]/u.test(ch))?.toUpperCase()||"?";node.textContent=initial;
  if(person?.avatarUrl&&Number.isSafeInteger(person.accountId)&&person.accountId>0&&new RegExp(`^/api/messenger/v1/people/${person.accountId}/avatar\\?rev=\\d+$`).test(person.avatarUrl)){const image=document.createElement("img");image.alt="";image.loading="lazy";image.addEventListener("error",()=>node.textContent=initial,{once:true});image.src=person.avatarUrl;node.replaceChildren(image);}
  return node;
}
function icon(c:Channel){if(c.kind==="direct")return avatar(c.peer,c.name);const node=document.createElement("span");node.className="messenger-row-icon";node.setAttribute("aria-hidden","true");if(c.emoji){renderEmoji(node,c.emoji);return node;}const svg=document.createElementNS("http://www.w3.org/2000/svg","svg");svg.setAttribute("viewBox","0 0 24 24");svg.setAttribute("fill","none");svg.setAttribute("stroke","currentColor");svg.setAttribute("stroke-width","1.7");svg.setAttribute("stroke-linecap","round");svg.setAttribute("stroke-linejoin","round");const path=document.createElementNS(svg.namespaceURI,"path");path.setAttribute("d",c.kind==="voice"?"M3 9h4l5-4v14l-5-4H3z M16 9a4 4 0 0 1 0 6 M19 6a8 8 0 0 1 0 12":c.visibility==="private"?"M7 10V7a5 5 0 0 1 10 0v3 M5 10h14v11H5z M12 14v3":"M10 3 6 21 M18 3l-4 18 M4 9h17 M3 15h17");svg.append(path);node.append(svg);return node;}
function quiet(text:string,action:()=>void,label:string){const b=button(text,action,label);b.classList.add("messenger-quiet");return b;}
function renderChannel(c:Channel,group:string){
  const row=document.createElement("div");row.className="messenger-row";row.dataset.channelId=c.id;row.dataset.group=group;row.dataset.selected=String(selected===c.id);
  const control=button("",()=>choose(c.id,true,true));control.className="messenger-row-select";control.dataset.focusKey=`channel:${c.id}`;if(selected===c.id)control.setAttribute("aria-current","page");
  const label=document.createElement("span");label.className="messenger-row-label";label.textContent=channelName(c);control.title=channelName(c);control.append(icon(c),label);if(Number.isSafeInteger(c.unread)&&c.unread!>0){const badge=document.createElement("span");badge.className="messenger-unread-badge";badge.textContent=c.unread!>99?"99+":String(c.unread);badge.setAttribute("aria-hidden","true");control.setAttribute("aria-label",`${channelName(c)}, непрочитанных: ${c.unread}`);control.append(badge);}
  const action=()=>openChannelActions(c.id,group);const more=quiet("…",action,`Действия: ${channelName(c)}`);more.classList.add("messenger-row-actions");more.dataset.focusKey=`channel-actions:${c.id}`;
  control.dataset.dragHandle="";row.addEventListener("dragstart",e=>e.preventDefault());row.append(control,more);row.addEventListener("contextmenu",e=>{e.preventDefault();if(!navigationDrag.active())action();});return row;
}
function renderCategory(cat:Category){
  const wrap=document.createElement("section");wrap.className="messenger-category";wrap.dataset.categoryId=cat.id;
  const head=document.createElement("div");head.className="messenger-category-heading";head.dataset.categoryHead=cat.id;
  const toggle=button("",()=>void savePrefs({...prefs,categories:prefs.categories.map(c=>c.id===cat.id?{...c,collapsed:!c.collapsed}:c)}));toggle.className="messenger-category-toggle";toggle.dataset.focusKey=`category:${cat.id}`;toggle.setAttribute("aria-expanded",String(!cat.collapsed));const chevron=document.createElement("span");chevron.textContent=cat.collapsed?"▸":"▾";chevron.setAttribute("aria-hidden","true");const name=document.createElement("strong");name.textContent=cat.name;toggle.append(chevron,name);
  const action=()=>openCategoryActions(cat.id);const more=quiet("…",action,`Действия категории ${cat.name}`);more.classList.add("messenger-row-actions");more.dataset.focusKey=`category-actions:${cat.id}`;toggle.dataset.dragHandle="";head.addEventListener("dragstart",e=>e.preventDefault());head.append(toggle,more);wrap.append(head);
  if(!cat.collapsed)for(const id of cat.channelIds){const c=channel(id);if(c)wrap.append(renderChannel(c,cat.id));}return wrap;
}
let panelMode:ChannelPanel|undefined,panelChannel:Channel|undefined,knownMembers:readonly Person[]|undefined,panelOpener:ChannelPanel|undefined;
let panelRevision=0,panelIconKey="";
const panelCompact=matchMedia("(max-width:900px)"),panelInert=new Map<HTMLElement,boolean>();
function panelTrigger(mode:ChannelPanel){return $(mode==="info"?"messenger-channel-info":"messenger-channel-members");}
function panelFocus(){const back=$("messenger-channel-panel-back");(back.hidden?$("messenger-channel-panel-close"):back).focus({preventScroll:true});}
function syncPanelPresentation(){
  const panel=$("messenger-channel-panel"),mobile=!!panelMode&&panelCompact.matches,back=$("messenger-channel-panel-back");back.hidden=!panelMode||(!mobile&&panelMode!=="members");const label=panelMode==="members"?"Назад к информации":"Назад к чату";back.setAttribute("aria-label",label);back.title=label;
  if(mobile){panel.setAttribute("role","dialog");panel.setAttribute("aria-modal","true");if(!panel.contains(document.activeElement)&&!document.querySelector("dialog[open]"))panelFocus();for(const node of document.querySelectorAll<HTMLElement>("#messenger-header,#messenger-sidebar,#messenger-channel-body,#messenger-active-voice,.messenger-pane-resize-left,.skip-link")){if(!panelInert.has(node)){panelInert.set(node,node.inert);node.inert=true;}}}
  else{panel.removeAttribute("role");panel.removeAttribute("aria-modal");for(const [node,previous] of panelInert)node.inert=previous;panelInert.clear();if(panelMode&&document.activeElement===back&&back.hidden)panelFocus();}
}
panelCompact.addEventListener("change",syncPanelPresentation);
function currentInfoChannel(){const current=channel(selected);return session&&!shell.hidden&&panelMode==="info"&&panelChannel&&current&&sameChannelAuthority(panelChannel,current)?current:undefined;}
function infoActionScope(){const c=currentInfoChannel(),identity=session,revision=panelRevision,actorEpoch=epoch;if(!c||!identity)return;return {channel:c,current(){const actual=currentInfoChannel();return !!actual&&sameChannelAuthority(c,actual)&&panelRevision===revision&&epoch===actorEpoch&&session?.accountId===identity.accountId&&session.serverScope===identity.serverScope;}};}
function clearInfoCopy(){for(const id of ["messenger-info-copy-status","messenger-info-pins-status"]){const status=$(id);status.hidden=true;status.textContent="";}}
async function copyInfoLink(){const scope=infoActionScope();if(!scope)return;const url=channelInfoLink(scope.channel,location.origin);if(!url||!navigator.clipboard?.writeText)return;let copied=false;try{await navigator.clipboard.writeText(url);copied=true;}catch{}if(scope.current()){const status=$("messenger-info-copy-status");status.textContent=copied?"Ссылка скопирована.":"Не удалось скопировать ссылку.";status.hidden=false;}}
function openPanelMembers(action:"manage"|"invite"){const c=session&&!shell.hidden?channelMemberAction(panelChannel,channel(selected),panelMode,action):undefined;if(c)openLookup("members",c.id);}
function showInfoPins(){const scope=infoActionScope();if(!scope||!session?.capabilities.includes("message-actions-v1"))return;const status=$("messenger-info-pins-status");status.hidden=true;status.textContent="";chat.showPins({anchor:$("messenger-info-pins"),current:scope.current,unavailable:()=>{if(scope.current()){status.textContent="Закреплённые сообщения пока недоступны.";status.hidden=false;}},beforeJump:()=>{if(!scope.current())return false;closeChannelPanel();return true;}});}
function channelType(c:Channel){return c.kind==="direct"?"Личный диалог":`${c.visibility==="private"?"Приватный":"Публичный"} ${c.kind==="voice"?"голосовой":"текстовый"} канал`;}
function closeChannelPanel(restoreFocus=false){profileDetails.closeMember();const trigger=panelOpener?panelTrigger(panelOpener):undefined;panelMode=panelOpener=undefined;panelRevision++;panelIconKey="";$("messenger-channel-panel-icon").replaceChildren();$("messenger-info-channel-id").textContent="";$("messenger-info-identifier").hidden=true;$("messenger-info-copy-link").hidden=true;clearInfoCopy();$("messenger-info-voice-status").hidden=true;$("messenger-info-voice-status").textContent="";$("messenger-channel-panel").hidden=true;$("messenger-channel-members").setAttribute("aria-expanded","false");$("messenger-channel-info").setAttribute("aria-expanded","false");$("messenger-participants-list").replaceChildren();$("messenger-channel-description").textContent="";$("messenger-channel-panel-title").textContent="";$("messenger-channel-panel-title").removeAttribute("title");$("messenger-channel-panel-subtitle").textContent="";syncPanelPresentation();if(restoreFocus&&trigger&&!trigger.hidden&&trigger.getClientRects().length)trigger.focus({preventScroll:true});}
function renderChannelPanel(c?:Channel){const count=$("messenger-member-count"),membersButton=$("messenger-channel-members");count.hidden=!c||knownMembers===undefined;count.textContent=knownMembers===undefined?"":String(knownMembers.length);const infoCount=$("messenger-info-member-count");infoCount.hidden=count.hidden;infoCount.textContent=count.textContent;membersButton.setAttribute("aria-label",knownMembers===undefined?"Участники":`Участники (${knownMembers.length})`);if(!c||!panelMode)return;const info=panelMode==="info";$("messenger-channel-panel").hidden=false;$("messenger-info-content").hidden=!info;$("messenger-participants-content").hidden=info;$("messenger-channel-panel-title").textContent=channelName(c);$("messenger-channel-panel-title").title=channelName(c);$("messenger-channel-panel-subtitle").textContent=info?"Информация о канале":"Участники";const iconKey=JSON.stringify([c.id,c.kind,c.emoji,c.peer?.accountId,c.peer?.avatarUrl,c.peer?.displayName,c.peer?.handle]);if(iconKey!==panelIconKey){panelIconKey=iconKey;$("messenger-channel-panel-icon").replaceChildren(icon(c));}$("messenger-channel-type").textContent=channelType(c);const description=$("messenger-channel-description");description.textContent=typeof c.description==="string"?c.description:"";description.hidden=!description.textContent;const voiceStatus=$("messenger-info-voice-status");voiceStatus.hidden=c.kind!=="voice"||!!session?.capabilities.includes("voice-v1");voiceStatus.textContent=voiceStatus.hidden?"":"Голос недоступен. Чат работает.";const identifier=channelInfoIdentifier(c);$("messenger-info-identifier").hidden=!identifier;$("messenger-info-channel-id").textContent=identifier??"";$("messenger-info-copy-link").hidden=!channelInfoLink(c,location.origin)||typeof navigator.clipboard?.writeText!=="function";$("messenger-channel-edit").hidden=!c.canManage||c.kind==="direct";$("messenger-info-pins").hidden=!session?.capabilities.includes("message-actions-v1");$("messenger-participants-manage").hidden=!channelMemberAction(panelChannel,c,panelMode,"manage");$("messenger-info-add-people").hidden=$("messenger-participants-add").hidden=!channelMemberAction(panelChannel,c,panelMode,"invite");$("messenger-participants-status").textContent=knownMembers===undefined?"Участники пока недоступны.":knownMembers.length?"":"Нет участников.";profileDetails.closeMember();const list=$("messenger-participants-list"),focusId=list.contains(document.activeElement)?(document.activeElement as HTMLElement)?.dataset.memberId:undefined,currentChannel=channel(selected),canOpenProfile=!info&&profileDetails.available()&&!!currentChannel&&sameChannelAuthority(c,currentChannel);const rows=(knownMembers??[]).map(person=>{
  const target=()=>participantProfileTarget(c,channel(selected),panelMode,knownMembers,person.accountId,profileDetails.available());
  return renderParticipantRow(person,avatar(person,personName(person)),canOpenProfile&&Number.isSafeInteger(person.accountId)&&person.accountId>0?()=>{const current=target();if(current)void profileDetails.openMember(current.accountId,personName(current));}:undefined);
});list.replaceChildren(...rows);if(!info&&focusId)rows.find(row=>row instanceof HTMLButtonElement&&row.dataset.memberId===focusId)?.focus({preventScroll:true});syncPanelPresentation();}
function rememberMembers(id:string,people:readonly Person[]|undefined){if(id!==selected||!channel(id))return;knownMembers=people;renderChannelPanel(channel(id));}
function openChannelPanel(mode:ChannelPanel,fromHeader=true){const c=channel(selected);if(!c)return;const next=nextChannelPanel(panelMode,{kind:"open",mode,toggle:fromHeader});if(!next){closeChannelPanel(true);return;}if(!panelMode){chat.closeThread();voice?.closeChat();if(disabledVoiceID&&$("messenger-channel-body").dataset.voiceChat==="true")$("messenger-voice-chat-toggle").click();panelOpener=mode;}else if(fromHeader)panelOpener=mode;panelMode=next;panelRevision++;clearInfoCopy();$("messenger-channel-info").setAttribute("aria-expanded",String(next==="info"));$("messenger-channel-members").setAttribute("aria-expanded",String(next==="members"));renderChannelPanel(c);$("messenger-channel-panel").scrollTop=0;panelFocus();if(next==="members")chat.refreshPeople();}
function backChannelPanel(){if(!panelMode)return false;const next=nextChannelPanel(panelMode,{kind:"back"});if(next)openChannelPanel(next,false);else closeChannelPanel(true);return true;}
function renderSidebar(){
  if(!session)return;
  const focusKey=sidebar.contains(document.activeElement)?(document.activeElement as HTMLElement)?.dataset.focusKey:undefined;
  categoriesHost.replaceChildren(...prefs.categories.flatMap(cat=>isUngrouped(cat)?cat.channelIds.flatMap(id=>{const c=channel(id);return c?[renderChannel(c,cat.id)]:[];}):[renderCategory(cat)]));directHost.replaceChildren(...prefs.directOrder.flatMap(id=>{const c=channel(id);return c?[renderChannel(c,"direct")]:[];}));
  if(!prefs.directOrder.length){const empty=document.createElement("p");empty.className="messenger-dm-empty";empty.textContent="Нет личных диалогов";directHost.append(empty);}
  const origin=focusKey&&Array.from(sidebar.querySelectorAll<HTMLElement>("[data-focus-key]")).find(el=>el.dataset.focusKey===focusKey);if(origin)origin.focus({preventScroll:true});
}
function render(message?:string){
  if(!session)return;if(navigationDrag.beforeRender())renderSidebar();
  const c=channel(selected);$("messenger-no-channel").hidden=Boolean(c);$("messenger-channel-detail").hidden=!c;
  if(panelChannel&&c?!sameChannelAuthority(panelChannel,c):panelChannel!==c){closeChannelPanel();knownMembers=undefined;}panelChannel=c;
  const mark=$("messenger-channel-icon"),title=$("messenger-channel-name");mark.hidden=!c;$("messenger-channel-members").hidden=!c;$("messenger-channel-info").hidden=!c;mark.replaceChildren(...(c?[icon(c)]:[]));title.textContent=c?channelName(c):"Каналы";title.title=c?channelName(c):"";if(c)mark.title=channelType(c);else mark.removeAttribute("title");renderChannelPanel(c);
  const accessible=new Set(channels.filter(item=>item.member).map(item=>item.id));chat.prune(accessible);voice?.prune(accessible);chat.setChannel(c);const configured=configureVoice(c);
  if(message&&c){if(c.kind!=="voice")void chat.openMessageLink(c.id,message);else{const current=epoch;void configured.then(()=>{if(epoch!==current||selected!==c.id||!channel(c.id))return;const toggle=$<HTMLButtonElement>("messenger-voice-chat-toggle");if(!toggle.hidden&&$("messenger-channel-body").dataset.voiceChat!=="true")toggle.click();void chat.openMessageLink(c.id,message);});}}

}
async function savePrefs(next:Preferences,confirmedOnly=false){
  if(!session||pending||next===prefs)return false;if(!preferencesFresh&&!refreshing){note("\u0421\u043d\u0430\u0447\u0430\u043b\u0430 \u043e\u0431\u043d\u043e\u0432\u0438\u0442\u0435 \u043d\u0430\u0441\u0442\u0440\u043e\u0439\u043a\u0438 \u043d\u0430\u0432\u0438\u0433\u0430\u0446\u0438\u0438.");return false;}if(refreshing){note("Список обновляется. Повторите действие.");return false;}const before=prefs,current=epoch,proposed=reconcile(next,channels);pending=true;shell.setAttribute("aria-busy","true");if(!confirmedOnly){prefs=proposed;render();}
  try{const saved=await api.savePreferences(proposed);if(current!==epoch)return false;prefs=reconcile(saved,channels);render();return true;}
  catch(e){if(current!==epoch)return false;if(authFailure(e)){resetView(errorMessage(e),true);return false;}prefs=before;render();note(errorMessage(e));if(e instanceof MessengerError&&e.status===409){pending=false;await refresh();}return false;}
  finally{if(current===epoch){pending=false;if(!refreshing)shell.removeAttribute("aria-busy");}}
}
async function mutation<T>(action:()=>Promise<T>,after:(value:T)=>void|Promise<void>,dialog?:HTMLDialogElement){
  if(!session||pending)return;if(refreshing){note("Список обновляется. Повторите действие.");return;}const current=epoch;pending=true;shell.setAttribute("aria-busy","true");const status=dialog?.querySelector<HTMLElement>(".messenger-dialog-status");if(status)status.textContent="";
  const controls=dialog?Array.from(dialog.querySelectorAll<HTMLButtonElement>("button")).filter(b=>!b.disabled&&!b.hasAttribute("data-cancel")):[];controls.forEach(b=>b.disabled=true);
  try{const value=await action();if(current===epoch){pending=false;await after(value);}}
  catch(e){if(current===epoch){if(authFailure(e))resetView(errorMessage(e),true);else{if(status)status.textContent=errorMessage(e);else note(errorMessage(e));if(e instanceof MessengerError&&(e.status===403||e.status===409||e.status===404)){pending=false;await refresh();}}}}
  finally{if(current===epoch){pending=false;if(!refreshing)shell.removeAttribute("aria-busy");}controls.forEach(b=>b.disabled=false);}
}
async function upsert(c:Channel){
  if(!c.member)return;selected=c.id;writeChannelURL(c.id);
  // Membership commits bump the server navigation version. Fetch it before
  // accepting another reorder, not after a needless 409.
  await refresh();if(channel(c.id))choose(c.id,true);
}
function showDialog(d:HTMLDialogElement){if(!session||pending)return;for(const dialog of [channelDialog,categoryDialog,orderDialog,lookupDialog])if(dialog!==d&&dialog.open)dialog.close();if(!d.open)d.showModal();}
for(const el of Array.from(document.querySelectorAll<HTMLButtonElement>("[data-cancel]")))el.addEventListener("click",()=>el.closest("dialog")?.close());

function field(form:HTMLFormElement,name:string){return form.elements.namedItem(name) as HTMLInputElement|HTMLTextAreaElement|HTMLSelectElement;}
function showChannelForm(c?:Channel){
  if(c&&!c.canManage)return;editingChannel=c;channelForm.reset();field(channelForm,"name").value=c?.name??"";field(channelForm,"description").value=c?.description??"";field(channelForm,"kind").value=c?.kind??"text";field(channelForm,"visibility").value=c?.visibility??"public";emoji=c?.emoji??"";renderEmoji($("messenger-emoji-pick"),emoji||"☺");$("messenger-channel-new-fields").hidden=Boolean(c);$("messenger-channel-dialog-title").textContent=c?"Настройки канала":"Новый канал";channelForm.querySelector<HTMLElement>(".messenger-dialog-status")!.textContent="";showDialog(channelDialog);field(channelForm,"name").focus();
}
const emojiAPI:EmojiAPI=async<T>(route:string,body?:Record<string,unknown>,method=body===undefined?"GET":"POST")=>{
  // Shared identity/platform emoji catalog, not a workspace product data API.
  if(!session||!/^\/api\/emojis(?:\/[^/?#]+)*$/.test(route))throw new Error("Unavailable emoji route");
  const headers=new Headers({"X-Phara-Account":String(session.accountId)});if(body!==undefined)headers.set("Content-Type","application/json");const r=await fetch(route,{method,headers,body:body===undefined?undefined:JSON.stringify(body),credentials:"same-origin",cache:"no-store",redirect:"error"});if(!r.ok)throw new MessengerError(r.status,"emoji");return await r.json() as T;
};
function scheduleUnread(){if(!session?.capabilities.includes("receipts-v1")||document.hidden||unreadTimer||unreadAbort)return;unreadTimer=window.setTimeout(()=>{unreadTimer=0;void refreshUnread();},200);}
async function refreshUnread(){if(!session?.capabilities.includes("receipts-v1")||document.hidden||unreadAbort)return;const current=epoch,ctrl=new AbortController();unreadAbort=ctrl;
  try{const counts=validatedUnread(await api.requestJSON("/unread","GET",undefined,ctrl.signal));if(!counts||current!==epoch||ctrl.signal.aborted)return;if(reportedUnread!==counts.unread){reportedUnread=counts.unread;nativeShell.refreshUnread();}const map=new Map(counts.channels.map(item=>[item.channelId,item.unread]));let changed=false,missing=map.size!==channels.length||[...map.keys()].some(id=>!channels.some(c=>c.id===id));channels=channels.map(c=>{if(!map.has(c.id)){missing=true;return c;}const unread=map.get(c.id)!;if(unread===c.unread)return c;changed=true;return {...c,unread};});if(changed)render();if(missing)void refresh();}
  catch(e){if(current===epoch&&!ctrl.signal.aborted&&authFailure(e))resetView(errorMessage(e),true);}
  finally{if(unreadAbort===ctrl)unreadAbort=undefined;}
}
const chat=setupMessengerChat({host:$("messenger-chat-host"),searchButton:$<HTMLButtonElement>("messenger-search"),onMembersChanged:rememberMembers,onThreadOpened:()=>closeChannelPanel(),request:(route,method,body,signal,channelVersion)=>api.requestJSON(route,method,body,signal,channelVersion),downloadAttachment:(cid,mid,aid,size,signal)=>api.downloadAttachment(cid,mid,aid,size,signal),channels:()=>channels,onOpenChannel:id=>choose(id,true),session:()=>session,verifySession:()=>api.session(),emojiAPI,onAuthLost:()=>resetView("Сеанс завершён. Войдите снова.",true),onUnreadChanged:()=>scheduleUnread(),onChannelLost:id=>{cancelNavigationRefresh();channels=channels.filter(c=>c.id!==id);prefs=reconcile(prefs,channels);if(selected===id)choose();else render();note("Доступ к каналу отозван.");void refresh();}});
const paneResize=setupMessengerPaneResize(shell,sidebar,$("messenger-channel-panel"),$("messenger-chat-host"),$("messenger-channel-body"));
const panelLayoutReset=setupPanelLayoutReset(accountPanels.appearance,"На этом устройстве: ширина списка каналов, информации о канале и ветки сообщений. Отдельная панель чата голосового канала и окно не сбрасываются.",()=>!!accountEmail&&!shell.hidden&&paneResize.canReset(session),()=>!!accountEmail&&!shell.hidden&&paneResize.reset(session),{module:"messenger",snapshot:()=>accountEmail&&!shell.hidden?paneResize.portableSnapshot(session):undefined,apply:(before,desired)=>accountEmail&&!shell.hidden?paneResize.applyPortable(session,before,desired):"unverified"});
$("messenger-emoji-pick").addEventListener("click",()=>{closeEmoji?.();closeEmoji=openEmojiPicker({anchor:$("messenger-emoji-pick"),api:emojiAPI,accountId:session?.accountId,onSelect:value=>{emoji=value;renderEmoji($("messenger-emoji-pick"),value);},onClose:()=>closeEmoji=undefined});});
$("messenger-emoji-clear").addEventListener("click",()=>{emoji="";renderEmoji($("messenger-emoji-pick"),"☺");});
channelDialog.addEventListener("close",()=>{closeEmoji?.();closeEmoji=undefined;});
channelForm.addEventListener("submit",e=>{
  e.preventDefault();const c=editingChannel;
  const name=field(channelForm,"name").value.trim(),description=field(channelForm,"description").value.trim();if(!name){field(channelForm,"name").focus();return;}
  const data={name,description,emoji};const kind=field(channelForm,"kind").value as ChannelInput["kind"],visibility=field(channelForm,"visibility").value as ChannelInput["visibility"];
  void mutation(()=>c?api.edit(c.id,{...data,version:c.version}):api.create({...data,kind,visibility}),async value=>{channelDialog.close();await upsert(value);if(!c&&value.visibility==="private")openLookup("members",value.id);},channelDialog);
});
function showCategoryForm(c?:Category){editingCategory=c;categoryForm.reset();field(categoryForm,"name").value=c?.name??"";$("messenger-category-dialog-title").textContent=c?"Переименовать категорию":"Новая категория";showDialog(categoryDialog);field(categoryForm,"name").focus();}
categoryForm.addEventListener("submit",e=>{e.preventDefault();const name=field(categoryForm,"name").value.trim();if(!name)return;const cat=editingCategory;const next={...prefs,categories:cat?prefs.categories.map(c=>c.id===cat.id?{...c,name}:c):[...prefs.categories,{id:crypto.randomUUID(),name,collapsed:false,channelIds:[]}]};categoryDialog.close();void savePrefs(next);});
function item(text:string,action:()=>void,disabled=false){const b=button(text,()=>{orderDialog.close();action();});b.disabled=disabled;return b;}
function orderDialogContent(title:string){$("messenger-order-title").textContent=title;const host=$("messenger-order-actions");host.replaceChildren();return host;}
function openCategoryActions(id:string){const c=prefs.categories.find(cat=>cat.id===id);if(!c||pending)return;const host=orderDialogContent(c.name),ids=prefs.categories.filter(cat=>!isUngrouped(cat)).map(cat=>cat.id);for(const direction of [-1,1] as const){const before=shiftBefore(ids,id,direction);host.append(item(direction===-1?"Переместить выше":"Переместить ниже",()=>{if(before!==null)void savePrefs(moveCategory(prefs,id,before));},before===null));}
  host.append(item("Переименовать",()=>showCategoryForm(c)));if(!defaultCategories().some(cat=>cat.id===id))host.append(item("Удалить категорию (каналы сохранятся)",()=>void savePrefs(deleteCategory(prefs,id,channels))));showDialog(orderDialog);}
function openChannelActions(id:string,group:string){const c=channel(id);if(!c||pending)return;const host=orderDialogContent(channelName(c)),source=prefs.categories.find(cat=>cat.id===group),flat=source&&isUngrouped(source)?prefs.categories.filter(isUngrouped).flatMap(cat=>cat.channelIds.map(id=>({id,group:cat.id}))):undefined,ids=flat?flat.map(item=>item.id):group==="direct"?prefs.directOrder:source?.channelIds??[];for(const direction of [-1,1] as const){const before=shiftBefore(ids,id,direction),neighbor=flat?.[ids.indexOf(id)+direction];host.append(item(direction===-1?"Переместить выше":"Переместить ниже",()=>{if(before===null)return;if(neighbor){const target=prefs.categories.find(cat=>cat.id===neighbor.group)!.channelIds;void savePrefs(moveChannel(prefs,id,neighbor.group,direction<0?neighbor.id:target[target.indexOf(neighbor.id)+1]));}else void savePrefs(moveChannel(prefs,id,group,before));},before===null));}
  if(c.kind!=="direct"){
    const label=document.createElement("label"),select=document.createElement("select");label.textContent="Переместить в категорию";select.append(new Option("Выберите категорию",""),...prefs.categories.filter(cat=>cat.id!==group&&!isUngrouped(cat)).map(cat=>new Option(cat.name,cat.id)));const ungrouped=ungroupedDestination(prefs,c.kind);if(ungrouped&&ungrouped!==group&&!prefs.categories.find(cat=>cat.id===group&&isUngrouped(cat)))select.append(new Option("Без категории",ungrouped));select.addEventListener("change",()=>{if(select.value){orderDialog.close();void savePrefs(moveChannel(prefs,id,select.value));}});label.append(select);host.append(label);
    host.append(item("Участники",()=>{choose(id,true);openChannelPanel("members");}));if(c.canManage)host.append(item("Настройки канала",()=>showChannelForm(c)));
    if(c.visibility==="public"&&session?.accountId!==c.creatorId)host.append(item("Покинуть канал",()=>{
      if(!session||!confirm(`Покинуть ${c.name}?`))return;const account=session.accountId;
      void mutation(()=>api.remove(c.id,account),async()=>{channels=channels.filter(item=>item.id!==c.id);prefs=reconcile(prefs,channels);if(selected===c.id)choose();else render();await refresh();});
    }));
  }showDialog(orderDialog);
}
type LookupMode="directory"|"direct"|"members";
let lookupMode:LookupMode="directory",memberChannel:string|undefined,memberRows:Person[]=[],lookupTimer=0;
const lookupQuery=$<HTMLInputElement>("messenger-lookup-query"),lookupStatus=$("messenger-lookup-status"),lookupResults=$("messenger-lookup-results");
function openLookup(mode:LookupMode,id?:string){
  if(!session||pending)return;const c=mode==="members"?channel(id):undefined;if(mode==="members"&&!c)return;
  lookupAbort?.abort();lookupMode=mode;memberChannel=id;memberRows=[];lookupQuery.value="";lookupResults.replaceChildren();$("messenger-member-list").replaceChildren();lookupStatus.textContent="";$("messenger-lookup-title").textContent=mode==="directory"?"Все публичные каналы":mode==="direct"?"Новый личный диалог":`Участники: ${channelName(c!)}`;
  $("messenger-lookup-members").hidden=mode!=="members";$("messenger-lookup-label").hidden=mode==="members"&&!(c?.canManage&&c.visibility==="private");lookupQuery.placeholder=mode==="directory"?"Название канала":"Имя или @тег";
  showDialog(lookupDialog);if(!$("messenger-lookup-label").hidden)lookupQuery.focus();void runLookup();
}
function lookupRow(image:HTMLElement,title:string,subtitle:string,action?:HTMLButtonElement){const row=document.createElement("div");row.className="messenger-lookup-row";const text=document.createElement("div"),name=document.createElement("strong");name.textContent=title;text.append(name);if(subtitle){const small=document.createElement("small");small.textContent=subtitle;text.append(small);}row.append(image,text);if(action)row.append(action);return row;}
function renderMembers(c:Channel){$("messenger-member-list").replaceChildren(...memberRows.map(person=>{
  const canRemove=c.canManage&&c.kind!=="direct"&&person.accountId!==c.creatorId;
  const action=canRemove?button("Удалить",()=>{if(!confirm(`Удалить ${personName(person)} из канала?`))return;void mutation(()=>api.remove(c.id,person.accountId),()=>void runLookup());},`Удалить ${personName(person)}`):undefined;
  return lookupRow(avatar(person,personName(person)),personName(person),person.handle?"@"+person.handle:"",action);
}));}
async function runLookup(){
  if(!lookupDialog.open||!session)return;lookupAbort?.abort();const controller=new AbortController();lookupAbort=controller;const current=epoch,mode=lookupMode,id=memberChannel,query=lookupQuery.value.trim();lookupStatus.textContent="Загрузка…";lookupResults.replaceChildren();
  const alive=()=>lookupDialog.open&&lookupAbort===controller&&!controller.signal.aborted&&epoch===current;
  try{
    if(mode==="directory"){
      const list=await api.directory(query,controller.signal);if(!alive())return;
      const rows=list.filter(c=>c.visibility==="public"&&c.kind!=="direct");lookupResults.replaceChildren(...rows.map(c=>lookupRow(icon(c),c.name,c.description|| (c.kind==="voice"?"Голосовой канал":"Текстовый канал"),button(c.member?"Открыть":"Вступить",()=>{
        if(c.member){lookupDialog.close();void upsert(c);return;}
        void mutation(()=>api.join(c.id),async value=>{lookupDialog.close();await upsert(value);});
      },`${c.member?"Открыть":"Вступить в"} ${c.name}`))));lookupStatus.textContent=rows.length?"":"Каналы не найдены";return;
    }
    let c:Channel|undefined;
    if(mode==="members"){
      c=channel(id);if(!c){lookupDialog.close();return;}
      const list=await api.members(c.id,controller.signal);if(!alive())return;memberRows=list;renderMembers(c);rememberMembers(c.id,list);
      if(!c.canManage||c.visibility!=="private"){lookupStatus.textContent="";return;}
    }
    const list=await api.people(query,controller.signal);if(!alive())return;
    const people=list.filter(p=>p.accountId!==session!.accountId&&!(mode==="members"&&memberRows.some(member=>member.accountId===p.accountId)));
    lookupResults.replaceChildren(...people.map(person=>lookupRow(avatar(person,personName(person)),personName(person),person.handle?"@"+person.handle:"",button(mode==="direct"?"Открыть":"Добавить",()=>{
      if(mode==="direct")void mutation(()=>api.direct(person.accountId),async value=>{lookupDialog.close();await upsert(value);});
      else if(c)void mutation(()=>api.invite(c!.id,person.accountId),()=>void runLookup());
    },`${mode==="direct"?"Открыть диалог с":"Добавить"} ${personName(person)}`))));lookupStatus.textContent=people.length?"":mode==="members"?"Нет других подходящих сотрудников":"Сотрудники не найдены";
  }catch(e){if(!alive())return;if(authFailure(e)){resetView(errorMessage(e),true);return;}lookupStatus.textContent=errorMessage(e);if(e instanceof MessengerError&&(e.status===403||e.status===404)&&mode==="members"){lookupDialog.close();void refresh();}}
}
lookupQuery.addEventListener("input",()=>{lookupAbort?.abort();lookupResults.replaceChildren();window.clearTimeout(lookupTimer);lookupTimer=window.setTimeout(()=>void runLookup(),180);});
lookupDialog.addEventListener("close",()=>{lookupAbort?.abort();window.clearTimeout(lookupTimer);lookupResults.replaceChildren();$("messenger-member-list").replaceChildren();memberRows=[];});
const addButton=$<HTMLButtonElement>("messenger-channel-add"),addMenu=$("messenger-channel-add-menu");
function closeAddMenu(focus=false){if(addMenu.hidden)return;addMenu.hidden=true;addButton.setAttribute("aria-expanded","false");if(focus)addButton.focus();}
addButton.addEventListener("click",()=>{if(!addMenu.hidden){closeAddMenu();return;}addMenu.hidden=false;addButton.setAttribute("aria-expanded","true");addMenu.querySelector<HTMLButtonElement>("button")?.focus();});
addMenu.addEventListener("click",event=>{if(event.target instanceof Element&&event.target.closest("button"))closeAddMenu();});document.addEventListener("click",event=>{if(event.target instanceof Node&&!addMenu.contains(event.target)&&!addButton.contains(event.target))closeAddMenu();});document.addEventListener("keydown",event=>{if(!event.defaultPrevented&&event.key==="Escape"&&!addMenu.hidden){event.preventDefault();closeAddMenu(true);}});
$("messenger-create").addEventListener("click",()=>showChannelForm());$("messenger-directory").addEventListener("click",()=>openLookup("directory"));$("messenger-direct-create").addEventListener("click",()=>openLookup("direct"));$("messenger-category-create").addEventListener("click",()=>showCategoryForm());
$("messenger-channel-edit").addEventListener("click",()=>{const c=currentInfoChannel();if(c?.canManage&&c.kind!=="direct")showChannelForm(c);});$("messenger-info-copy-link").addEventListener("click",()=>void copyInfoLink());$("messenger-channel-members").addEventListener("click",()=>openChannelPanel("members"));
$("messenger-channel-info").addEventListener("click",()=>openChannelPanel("info"));$("messenger-info-members").addEventListener("click",()=>openChannelPanel("members",false));$("messenger-channel-panel-back").addEventListener("click",()=>backChannelPanel());$("messenger-channel-panel-close").addEventListener("click",()=>closeChannelPanel(true));$("messenger-participants-manage").addEventListener("click",()=>openPanelMembers("manage"));$("messenger-info-add-people").addEventListener("click",()=>openPanelMembers("invite"));$("messenger-participants-add").addEventListener("click",()=>openPanelMembers("invite"));$("messenger-info-pins").addEventListener("click",showInfoPins);
$("messenger-back").addEventListener("click",()=>{if(backChannelPanel())return;if(voice?.closeMobileChat())return;if(disabledVoiceID&&$("messenger-channel-body").dataset.voiceChat==="true"){ $("messenger-voice-chat-toggle").click();return;}closeChannelPanel();setMobileChannel(false);sidebar.querySelector<HTMLElement>('[aria-current="page"]')?.focus();});
$("personal-settings-button").addEventListener("click",event=>{accountMenu.close();liveSettings.open("profile",event.currentTarget as HTMLElement);});
$("messenger-home").addEventListener("click",()=>void openShared());$("services-launcher-button").addEventListener("click",()=>void openShared());
for(const control of document.querySelectorAll<HTMLButtonElement>("[data-account-view]"))control.addEventListener("click",()=>void openShared(control.dataset.accountView as AccountView));$("logout").addEventListener("click",()=>void endAccount(false));$("switch-account").addEventListener("click",()=>void endAccount(true));
$("messenger-search").addEventListener("click",()=>{voice?.openChat();if(disabledVoiceID&&$("messenger-channel-body").dataset.voiceChat!=="true")$("messenger-voice-chat-toggle").click();},{capture:true});
document.addEventListener("keydown",event=>{if(event.defaultPrevented)return;if(event.key==="Escape"&&panelMode&&!document.querySelector("dialog[open]")){event.preventDefault();closeChannelPanel(true);return;}if(event.key==="Tab"&&panelMode&&panelCompact.matches&&!document.querySelector("dialog[open]")){const controls=Array.from($("messenger-channel-panel").querySelectorAll<HTMLElement>("button:not([disabled]),input:not([disabled]),select:not([disabled]),textarea:not([disabled]),a[href],[tabindex]" )).filter(node=>node.tabIndex>=0&&node.getClientRects().length);const first=controls[0],last=controls.at(-1),active=document.activeElement;if(first&&last&&((event.shiftKey&&active===first)||(!event.shiftKey&&active===last)||!controls.includes(active as HTMLElement))){event.preventDefault();(event.shiftKey?last:first).focus();return;}}if(panelMode&&panelCompact.matches&&!document.querySelector("dialog[open]")){if(deviceShortcutMatches("shortcuts.messenger.search",event))event.preventDefault();return;}if(deviceShortcutMatches("shortcuts.messenger.search",event)&&!document.querySelector('dialog[open]:not([aria-label="Поиск в канале"])')&&$("messenger-search").getClientRects().length&&(voice?.openChat(),disabledVoiceID&&$("messenger-channel-body").dataset.voiceChat!=="true"&&$("messenger-voice-chat-toggle").click(),chat.focusSearch()))event.preventDefault();});
$("messenger-refresh").addEventListener("click",()=>void refresh());$("messenger-retry").addEventListener("click",()=>void refresh());
window.addEventListener("focus",()=>{if(session&&!pending){void refresh();chat.refreshPeople();}});
window.setInterval(()=>{if(session&&!document.hidden&&!pending)void refresh();},60_000);window.setInterval(scheduleUnread,5000);document.addEventListener("visibilitychange",()=>{if(!document.hidden)scheduleUnread();});
window.addEventListener("online",()=>void refresh());
window.addEventListener("beforeunload",event=>{if(chat.hasUnsent()||voice?.hasActive()){ event.preventDefault();event.returnValue="";}});
// No message or channel data is cached across a changed identity or BFCache navigation.
window.addEventListener("pagehide",e=>{navigationDrag.reset();profileDetails.clear();voiceSelection++;voice?.clear();if(e.persisted){shell.hidden=true;$("messenger-unavailable").hidden=false;}});
window.addEventListener("pageshow",e=>{if(e.persisted)location.reload();});
window.addEventListener("popstate",()=>{if(session){const message=readMessageURL();choose(readChannelURL(),false,false,message);}});
void refresh();
