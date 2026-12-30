const TabWidth=require("./tab-width.js");
const {app,BrowserWindow,WebContentsView,Menu,dialog,ipcMain,session,protocol,shell,desktopCapturer,powerMonitor}=require("electron");
const fs=require("node:fs/promises");
const path=require("node:path");
const {spawn}=require("node:child_process");
const {randomUUID}=require("node:crypto");
const {OFFICIAL_ORIGIN,sameOrigin,requestAllowed,cleanText,probeServer,externalHttpURL}=require("./server-url.cjs");
const {Registry,partition,restoreUrl,uuid,MAX_LIVE}=require("./registry.cjs");
const {SHELL_URL,verifyShell,verifyGuest,tabContext,validEmojiPNG}=require("./ipc-security.cjs");
const {validateRelease,jsonResponse}=require("./release.cjs");
const {downloadWithDelta,restoreInstallerCache,readSeedCatalog,cleanCacheStaging,verifyInstaller,assertInstallerIdentity,prepareInstallerHandoff,cleanInstallerHandoff}=require("./delta-update.cjs");
const {getSessionCookie,authenticatedFetcher}=require("./update-source.cjs");
const Dock=require("./dock-layout.cjs");
const TabDrag=require("./native-tab-drag.cjs");
const {createNativeTabOverlay}=require("./native-tab-overlay.cjs");
const {createContextPopup,validOpen,scopeValid}=require("./native-context-popup.cjs");
const {UnreadBadges,badgeKey,serviceOf,fetchUnread}=require("./unread-badges.cjs");
const NativeUI=require("./native-ui.cjs");
let bundledUI=null;
const {entryAllowed,verifyVoiceProof,createPermissionGate}=require("./voice-native.cjs");
const {createDesktopCaptureBroker}=require("./voice-capture.cjs");

app.setAppUserModelId("games.friendlyfire.phara");
app.enableSandbox();
protocol.registerSchemesAsPrivileged([{scheme:"phara-shell",privileges:{standard:true,secure:true}}]);
const currentVersion=app.getVersion(), currentBuild=Number(currentVersion.split(".").at(-1));
const HEADER=46, LEAVE_TIMEOUT=60000;
const OVERLAY={dark:{color:"#17191d",symbolColor:"#f4f1ed",height:HEADER},light:{color:"#f7f6f3",symbolColor:"#292621",height:HEADER}};
const profiles=new Map(), entries=new Map(), guestIds=new Map(), validated=new Set(), checkingRegistered=new Map(), epochs=new Map();
let window,registry, panelOpen=false, busy=false, prepareFocus=false, closeAllowed=false, closing=false, errorCode="", pendingProbe, updater, dragging=false, dragToken=null, dragTimer, dragScope=null, liveResize=null, liveTab=null, shellTheme="dark", tabOverlay=null,contextPopup=null,contextOpening=false,mediaAdmissionEpoch=0;
const shellActions=new Map();
const contextActive=()=>contextOpening||Boolean(contextPopup?.current);

function activeServer(){return registry?.get(registry.state.activeServerId);}
function activeModel(){const server=activeServer();return {server,tab:registry?.tab(server,server?.activeTabId)};}
function activeEntry(){return entries.get(activeModel().tab?.id);}
function epoch(server){return epochs.get(server.id)||0;}
function setError(error){errorCode=typeof error==="string"?error:cleanText(error?.message,150)||"operation-failed";notify();}
function geometryFor(server){
  if(!server||!window||window.isDestroyed())return null;
  const [width,height]=window.getContentSize();return Dock.computeLayout(liveResize?.server===server?liveResize.layout:server.layout,width,height,HEADER,server.activeTabId);
}
const badgePoller=new UnreadBadges(fetchUnread,()=>notify());
let badgeWake=null,lastBadgeWake=0;
let widthPreference=null,widthRequest=0;
function clearTabWidth(server){if(widthPreference?.server===server)widthPreference=null;if(activeServer()===server)widthRequest++;}
function preferredTopTabWidth(){const entry=activeEntry(),server=activeServer();return entry&&server&&validated.has(server.id)&&!closing&&!entry.error&&entry.context?.signedIn&&widthPreference?.server===server&&widthPreference.account===entry.context.accountId&&widthPreference.epoch===epoch(server)?widthPreference.width:TabWidth.DEFAULT;}
function wakeBadges(){if(badgeWake)return;badgeWake=setTimeout(()=>{badgeWake=null;lastBadgeWake=Date.now();badgePoller.sync(badgeScopes());void badgePoller.poll();},Math.max(0,2000-(Date.now()-lastBadgeWake)));badgeWake.unref();}
function badgeScopeId(server){return JSON.stringify([server.id,server.origin,server.profileId]);}
function badgeScopes(){
  const server=activeServer(),entry=activeEntry(),current=entry?.context;
  if(!server||!entry||entry.error||!validated.has(server.id)||closing||!current?.signedIn||!Number.isSafeInteger(current.accountId)||current.accountId<1)return [];
  const scopes=new Map(),scopeId=badgeScopeId(server);
  for(const entry of entries.values())if(entry.server===server&&!entry.error&&entry.context?.accountId===current.accountId){
    const service=serviceOf(entry.context),key=badgeKey(scopeId,epoch(server),current.accountId,service);
    if(key)scopes.set(key,{key,session:profile(server),origin:server.origin,accountId:current.accountId,service});
  }
  return [...scopes.values()];
}
function badgeFor(server,entry){
  const active=activeEntry(),context=entry?.context;
  return active&&!active.error&&active.context?.signedIn&&entry?.server===server&&!entry.error&&server===activeServer()&&validated.has(server.id)&&!closing&&context?.accountId===active.context.accountId?badgePoller.count(badgeKey(badgeScopeId(server),epoch(server),context?.accountId,serviceOf(context))):0;
}
function state(){
  const current=activeServer();
  return {activeServerId:registry.state.activeServerId,preferredTopTabWidth:preferredTopTabWidth(),contextPopup:contextPopup?.current?.kind??null,busy,prepareFocus,dragging,dragToken,theme:activeEntry()?.theme||"dark",error:errorCode,update:updater?.progress||null,
    servers:registry.state.servers.map(server=>{
      const geometry=server===current?geometryFor(server):null;
      if(geometry)for(const pane of geometry.panes){const entry=entries.get(pane.activeTabId);pane.loaded=Boolean(entry&&!entry.error);pane.error=entry?.error||"";}
      return {id:server.id,origin:server.origin,label:server.label,activeTabId:server.activeTabId,geometry,
        ready:Boolean(entries.get(server.activeTabId)&&!entries.get(server.activeTabId).error),visibleReady:Boolean(geometry?.panes.some(pane=>pane.loaded)),
        tabs:server.tabs.map(tab=>{const entry=entries.get(tab.id),context=entry?.context;return {id:tab.id,spaceId:tab.spaceId,title:tab.title,emoji:tab.emoji,unread:badgeFor(server,entry),...(context?.signedIn&&context.spaceId===tab.spaceId&&context.emojiPNG?{emojiPNG:context.emojiPNG}:{})};})};
    })};
}
function notify(){
  if(!window||window.isDestroyed()||!registry)return;
  badgePoller.sync(badgeScopes());
  if(contextPopup?.current&&!contextScopeValid(contextPopup.current.scope))dismissContext(false,false);
  const next=state();
  if(next.theme!==shellTheme){shellTheme=next.theme;
    if(process.platform==="win32")try{window.setTitleBarOverlay(OVERLAY[shellTheme]);}catch{/* Native controls remain usable. */}
  }
  window.webContents.send("phara-shell:changed",next);
  if(contextPopup?.current)contextPopup.update(contextModel());
}
function persist(){return registry.save();}
function persistContext(){void persist().catch(()=>setError("registry-write-failed"));}
// Native media remains disabled in normal packaged clients until the isolated
// packaged permission/monitor/multi-peer acceptance is completed. Explicit
// spike flags are local environment switches, never remote page controls.
const nativeMediaSpike=process.env.PHARA_NATIVE_MEDIA_SPIKE==="true";
const desktopCaptureSpike=process.env.PHARA_DESKTOP_CAPTURE_SPIKE==="true";
const voiceAllowed=entry=>entryAllowed(entry,activeEntry(),validated,closing||busy||panelOpen||dragging||Boolean(entry?.error));
const voiceVerify=(entry,input)=>verifyVoiceProof({entry,input,assertEntry:item=>{if(!voiceAllowed(item)||item.context?.accountId!==input?.accountId)throw Error("voice-untrusted-entry");},getCookie:item=>getSessionCookie(profile(item.server),item.server.origin)});
const newVoiceAllowed=entry=>!contextActive()&&voiceAllowed(entry);
const voiceGate=createPermissionGate({allowed:newVoiceAllowed,verify:voiceVerify,confirm:async(entry,kind)=>{const device=kind==="microphone"?"микрофон":"камеру";const reply=await dialog.showMessageBox(window,{type:"question",title:"Разрешение голосового канала",message:`Разрешить использовать ${device}?`,detail:`Сервер: ${entry.server.label}. Только для текущего голосового сеанса.`,buttons:["Разрешить","Отмена"],defaultId:1,cancelId:1});return reply.response===0;}});
const captureBroker=createDesktopCaptureBroker({BrowserWindow,desktopCapturer,session,ipcMain,root:__dirname,enabled:desktopCaptureSpike,allowed:voiceAllowed,admit:newVoiceAllowed,verify:voiceVerify,sendGuest:sendTo,parent:()=>window});
function revokeNativeVoice(entry){entry.voiceEpoch=(entry.voiceEpoch||0)+1;voiceGate.clear(entry);captureBroker.invalidate(entry);sendTo(entry,"phara:voice-revoked");}
function configurePermissions(ses,server){
  ses.setPermissionRequestHandler(async(contents,permission,callback,details)=>{
    // Never allow display-capture in a remote guest: legacy getUserMedia also
    // uses this permission and could bypass a native source picker.
    if(!nativeMediaSpike||!server||permission!=="media")return callback(false);
    const entry=guestIds.get(contents?.id);if(!entry||entry.server!==server)return callback(false);
    const p=voiceGate.consume(entry,permission,details);if(!p)return callback(false);
    const generation=entry.documentGeneration,voiceEpoch=entry.voiceEpoch,admission=mediaAdmissionEpoch;let approved=false;try{await voiceVerify(entry,p);approved=newVoiceAllowed(entry)&&admission===mediaAdmissionEpoch&&entry.documentGeneration===generation&&entry.voiceEpoch===voiceEpoch;}catch{}callback(approved);
  });
  ses.setPermissionCheckHandler(()=>false);
  ses.setDevicePermissionHandler?.(()=>false);
}
function configureNavigation(contents,allowed){
  contents.setWindowOpenHandler(()=>({action:"deny"}));
  contents.on("will-frame-navigate",details=>{if(!allowed(details.url))details.preventDefault();});
  contents.on("will-redirect",details=>{if(!allowed(details.url))details.preventDefault();});
  contents.on("will-attach-webview",event=>event.preventDefault());
}
function profile(server){
  const key=bundledUI?NativeUI.bundledPartition(server):partition(server);
  let ses=profiles.get(key);
  if(!ses){
    ses=session.fromPartition(key);
    configurePermissions(ses,server);
    // Same-host/different-port servers are still separate browser profiles.
    ses.webRequest.onBeforeRequest({urls:["<all_urls>"]},(details,callback)=>callback({cancel:!(bundledUI?NativeUI.allowRequest(details.url,server.origin,details.resourceType,bundledUI):requestAllowed(details.url,server.origin,details.resourceType))}));
    if(bundledUI)ses.protocol.handle("https",NativeUI.nativeHandler(ses,server.origin,bundledUI));
    profiles.set(key,ses);
    ses.cookies.on("changed",(_event,cookie)=>{if(cookie.name==="__Host-phara_session"){clearTabWidth(server);if(contextPopup?.current?.scope.server===server)dismissContext(false,false);if(server.id===activeServer()?.id){badgePoller.invalidate();notify();}}});
  }
  return ses;
}
async function probeRegistered(server){
  try{await probeServer(server.origin);validated.add(server.id);}
  catch(error){
    // A transitional legacy server without discovery is allowed only for a retained official session.
    if(error.message==="server-protocol-missing"&&server.profileId==="legacy"&&server.origin===OFFICIAL_ORIGIN&&await getSessionCookie(profile(server),server.origin)){
      validated.delete(server.id);return;
    }
    validated.delete(server.id);throw error;
  }
}
// New servers are still verified before registration. A previously approved
// exact HTTPS origin can restore its isolated guest while discovery rechecks
// capabilities; update and external actions retain their validated guard.
function recheckRegistered(server){
  if(checkingRegistered.has(server.id))return;
  const pending=probeRegistered(server).then(()=>{if(registry.get(server.id)===server){hydrateVisible(server);layout();notify();}}).catch(error=>{
    if(registry.get(server.id)!==server)return;
    for(const entry of entries.values())if(entry.server===server)revokeNativeVoice(entry);
    if(updater?.server===server)updater.controller.abort(new Error("session-expired"));
    if(error.message==="server-unreachable")return;
    for(const entry of [...entries.values()])if(entry.server===server)destroyEntry(entry);
    if(activeServer()===server){errorCode=error.message;layout();notify();}
  }).finally(()=>checkingRegistered.delete(server.id));
  checkingRegistered.set(server.id,pending);
}
function layout(){
  if(!window||window.isDestroyed())return;
  const server=activeServer(),geometry=geometryFor(server);
  const visiblePanes=new Map((geometry?.panes||[]).filter(pane=>pane.activeTabId).map(pane=>[pane.activeTabId,pane]));
  for(const entry of entries.values()){
    const pane=entry.server===server?visiblePanes.get(entry.tab.id):undefined;
    const visible=!panelOpen&&Boolean(pane)&&!entry.error;
    if(pane){const old=entry.view.getBounds(),next=pane.content;if(old.x!==next.x||old.y!==next.y||old.width!==next.width||old.height!==next.height)entry.view.setBounds(next);}
    if(entry.view.getVisible()!==visible){if(!visible)revokeNativeVoice(entry);entry.view.setVisible(visible);}
  }
  contextPopup?.raise();
}
function hydrateVisible(server){
  if(!server||registry.get(server.id)!==server||closing)return;
  for(const pane of geometryFor(server)?.panes||[]){
    if(entries.size>=MAX_LIVE)break;
    if(pane.activeTabId&&!entries.has(pane.activeTabId)){const tab=registry.tab(server,pane.activeTabId);if(tab)openView(server,tab);}
  }
}
function stopDrag(animateReturn=false){const tab=liveTab,wasDragging=dragging;dragging=false;dragToken=null;dragScope=null;liveResize=null;liveTab=null;clearTimeout(dragTimer);dragTimer=undefined;if(tab)tabOverlay?.finish(animateReturn);else if(wasDragging)tabOverlay?.hide();}
function dragValid(token){
  if(!(dragging&&dragToken===token&&dragScope?.server===activeServer()&&dragScope.epoch===epoch(dragScope.server)&&dragScope.account===activeEntry()?.context?.accountId&&dragScope.signedIn===activeEntry()?.context?.signedIn))return false;
  return !liveTab||(JSON.stringify(liveTab.server.layout)===liveTab.layoutKey&&window.getContentSize().every((value,i)=>value===liveTab.size[i]));
}
function cancelDrag(){if(dragging){stopDrag();layout();notify();}}
function setDrag(value,token,splitId,tabId,animateReturn=false){
  // A cancelled or completed older gesture must never reveal native guests
  // under the pointer of a newer gesture.
  if(!value&&dragToken!==token)return;
  stopDrag(!value&&animateReturn);
  if(value){
    tabOverlay?.hide();
    dragging=true;dragToken=token;const active=activeServer();dragScope={server:active,epoch:epoch(active),account:activeEntry()?.context?.accountId,signedIn:activeEntry()?.context?.signedIn};
    if(splitId){const server=activeServer();if(!geometryFor(server).splitters.some(item=>item.id===splitId)){stopDrag();throw new Error("unknown-split");}liveResize={server,splitId,layout:structuredClone(server.layout)};}
    else {const server=activeServer();if(!Dock.groupForTab(server.layout,tabId)){stopDrag();throw new Error("unknown-tab");}liveTab={server,tabId,layoutKey:JSON.stringify(server.layout),size:window.getContentSize(),claimed:false};tabOverlay=TabDrag.requireOverlay(tabOverlay,()=>process.platform==="win32"?createNativeTabOverlay({BrowserWindow,session,parent:window,root:__dirname,onFailure:()=>{if(liveTab)cancelDrag();}}):null,()=>stopDrag());}
    dragTimer=setTimeout(()=>{if(dragToken===token){stopDrag();layout();notify();}},60000);
  }
  layout();notify();
}
async function clearRetired(record){
  for(const key of [partition(record),NativeUI.bundledPartition(record)]){
    const ses=session.fromPartition(key);
    try{await ses.clearStorageData();await ses.clearCache();ses.flushStorageData();await ses.cookies.flushStore();}
    finally{profiles.delete(key);}
  }
  registry.cleaned(record.profileId);await persist();
}
function serverFor(id){const server=registry.get(id);if(!server)throw new Error("unknown-server");return server;}
function tabFor(server,id){const tab=registry.tab(server,id);if(!tab)throw new Error("unknown-tab");return tab;}
function guest(event){const entry=verifyGuest(event,guestIds.get(event.sender.id),registry);if(bundledUI&&!NativeUI.canNavigate(event.senderFrame.url,entry.server.origin))throw Error("untrusted-frame");return entry;}
function maybeGuest(event){try{return guest(event);}catch{return undefined;}}
function sendTo(entry,channel,...args){
  try{const contents=entry.view.webContents;if(!contents.isDestroyed()&&(bundledUI?NativeUI.canNavigate(contents.mainFrame.url,entry.server.origin):sameOrigin(contents.mainFrame.url,entry.server.origin)))contents.mainFrame.send(channel,...args);}catch{/* stale frame */}
}
function cancelPending(entry){
  if(entry.pending){clearTimeout(entry.pending.timer);entry.pending.resolve(false);entry.pending=null;}
}
function destroyEntry(entry){
  revokeNativeVoice(entry);cancelPending(entry);entries.delete(entry.tab.id);guestIds.delete(entry.contentsId);
  if(window&&!window.isDestroyed())window.contentView.removeChildView(entry.view);
  const contents=entry.view.webContents;
  if(contents.isDestroyed())return Promise.resolve();
  return new Promise(resolve=>{contents.once("destroyed",resolve);contents.close({waitForBeforeUnload:false});});
}
// A visible WebContentsView can become the native mouse target even when
// Chromium's shell still owns the original DOM pointer capture. Route only
// actual pre-dispatch mouse input from the exact visible guest during a live
// shell gesture; guest JavaScript has no route into this channel.
function routeDockMouse(entry,event,mouse){
  if(!dragging||busy||closing||panelOpen||!dragValid(dragToken)||entry.server!==activeServer()||!entry.view.getVisible())return;
  if(mouse.type!=="mouseMove"&&mouse.type!=="mouseUp"&&mouse.type!=="mouseDown")return;
  event.preventDefault();
  if(mouse.type==="mouseDown"){cancelDrag();return;}
  if(mouse.type==="mouseUp"&&mouse.button!=="left")return;
  const bounds=entry.view.getBounds(),x=bounds.x+mouse.x,y=bounds.y+mouse.y,[width,height]=window.getContentSize();
  if(!Number.isFinite(x)||!Number.isFinite(y)||x<0||y<0||x>=width||y>=height){cancelDrag();return;}
  const held=mouse.modifiers?.includes("leftbuttondown")===true;
  window.webContents.send("phara-shell:drag-input",dragToken,{type:mouse.type==="mouseUp"?"up":"move",x,y,held});
}
function openView(server,tab){
  if(entries.has(tab.id))return entries.get(tab.id);
  if(entries.size>=MAX_LIVE)throw new Error("live-tab-limit");
  const view=new WebContentsView({webPreferences:{
    preload:path.join(__dirname,"preload.cjs"),additionalArguments:[`--phara-guest-origin=${server.origin}`,`--phara-native-media-spike=${nativeMediaSpike?1:0}`,`--phara-desktop-capture-spike=${desktopCaptureSpike?1:0}`],session:profile(server),
    contextIsolation:true,sandbox:true,nodeIntegration:false,nodeIntegrationInSubFrames:false,webSecurity:true,
    allowRunningInsecureContent:false,webviewTag:false,backgroundThrottling:true,
  }});
  const contents=view.webContents;
  const entry={view,server,tab,contentsId:contents.id,documentGeneration:0,voiceEpoch:0,everLoaded:false,ready:false,crashed:false,context:undefined,pending:null,error:"",theme:"dark"};
  entries.set(tab.id,entry); guestIds.set(contents.id,entry);window.contentView.addChildView(view);
  view.setBackgroundColor("#111317");view.setVisible(false);
  configureNavigation(contents,url=>bundledUI?NativeUI.canNavigate(url,server.origin):sameOrigin(url,server.origin));
  contents.on("did-start-navigation",details=>{
    if(details.isMainFrame&&!details.isSameDocument){revokeNativeVoice(entry);entry.documentGeneration++;entry.ready=false;entry.context=undefined;entry.error="";cancelPending(entry);notify();}
  });
  contents.on("dom-ready",()=>{entry.everLoaded=true;});
  contents.on("focus",()=>focusGuest(entry));
  contents.on("before-mouse-event",(event,mouse)=>{if(contextActive()){event.preventDefault();if(mouse.type==="mouseUp")dismissContext();return;}routeDockMouse(entry,event,mouse);});
  contents.on("before-input-event",(event,input)=>{if(input.type==="keyUp"&&input.key==="Escape"&&entry.contextEscape){entry.contextEscape=false;event.preventDefault();return;}if(contextActive()){event.preventDefault();if(input.type==="keyDown"&&input.key==="Escape"){entry.contextEscape=true;dismissContext();}}});
  contents.on("did-fail-load",(_event,code,_description,_url,isMain)=>{
    if(isMain&&code!==-3){entry.error="server-unreachable";if(activeEntry()===entry)errorCode=entry.error;layout();notify();}
  });
  contents.on("render-process-gone",()=>{revokeNativeVoice(entry);entry.error="tab-crashed";entry.crashed=true;entry.ready=false;cancelPending(entry);if(activeEntry()===entry)errorCode=entry.error;layout();notify();});
  contents.on("destroyed",()=>{revokeNativeVoice(entry);cancelPending(entry);entries.delete(tab.id);guestIds.delete(entry.contentsId);layout();notify();});
  void contents.loadURL(restoreUrl(server,tab)).catch(()=>{
    if(entries.get(tab.id)===entry){entry.error="server-unreachable";if(activeEntry()===entry)errorCode=entry.error;layout();notify();}
  });
  return entry;
}
async function activate(server,tab){
  if(!entries.has(tab.id)&&entries.size>=MAX_LIVE)throw new Error("live-tab-limit");
  const previous=activeServer(),oldEntry=activeEntry();if(previous&&previous!==server){for(const item of entries.values())if(item.server===previous)revokeNativeVoice(item);}else if(oldEntry&&oldEntry.tab.id!==tab.id)revokeNativeVoice(oldEntry);
  registry.activate(server,tab);errorCode="";await persist();
  let entry=entries.get(tab.id);
  if(!entry){
    try{entry=openView(server,tab);}
    catch(error){errorCode=error.message;layout();notify();throw error;}
  }
  if(!validated.has(server.id))recheckRegistered(server);
  if(entry.error)errorCode=entry.error;
  hydrateVisible(server);layout();notify();if(!panelOpen&&!dragging&&!entry.error)entry.view.webContents.focus();return entry;
}
function focusGuest(entry){
  const {server,tab}=entry;
  if(busy||closing||panelOpen||contextActive()||dragging||activeServer()!==server||server.activeTabId===tab.id||entry.error)return;
  if(!geometryFor(server)?.panes.some(pane=>pane.activeTabId===tab.id))return;
  const previous=activeEntry();if(previous&&previous!==entry)revokeNativeVoice(previous);
  registry.activate(server,tab);errorCode="";persistContext();layout();notify();
}
function currentFocus(){const {server,tab}=activeModel();return server&&tab?{server,tab}:null;}
function reveal(entry){stopDrag();const previous=activeEntry();if(previous&&previous!==entry)revokeNativeVoice(previous);registry.activate(entry.server,entry.tab);panelOpen=false;prepareFocus=true;errorCode="";layout();notify();entry.view.webContents.focus();}
async function prepareLeave(entry){
  if(!entry||entry.view.webContents.isDestroyed()||entry.crashed)return true;
  if(!entry.ready){
    // An unloaded failed view cannot hold edits. A reported signed-out UI is also a verified clean screen.
    const clean=(!entry.everLoaded&&Boolean(entry.error))||entry.context?.signedIn===false;
    if(!clean)reveal(entry);
    return clean;
  }
  reveal(entry);
  const requestId=randomUUID(),generation=entry.documentGeneration;
  return new Promise(resolve=>{
    const timer=setTimeout(()=>{if(entry.pending?.id===requestId){entry.pending=null;resolve(false);}},LEAVE_TIMEOUT);
    cancelPending(entry);entry.pending={id:requestId,generation,resolve,timer};sendTo(entry,"phara:prepare-leave",requestId);
  });
}
async function prepareEntries(list){
  const original=currentFocus(),prior=registry.state.servers.map(server=>({server,activeTabId:server.activeTabId,selections:Dock.selections(server.layout)}));
  for(const entry of list){if(!await prepareLeave(entry)){errorCode="leave-denied";notify();return false;}}
  for(const {server,activeTabId,selections} of prior)if(registry.get(server.id)){Dock.restoreSelections(server.layout,selections);server.activeTabId=activeTabId;}
  if(original&&registry.get(original.server.id)&&registry.tab(original.server,original.tab.id))registry.activate(original.server,original.tab);
  else registry.state.activeServerId=null;
  layout();notify();await persist();return true;
}
function invalidateServer(server,source){
  if(dragScope?.server===server)cancelDrag();if(activeServer()===server)tabOverlay?.hide();
  epochs.set(server.id,epoch(server)+1);clearTabWidth(server);
  if(updater?.server===server)updater.controller.abort(new Error("session-expired"));
  registry.clearServerDisplay(server);
  for(const item of entries.values())if(item.server===server){revokeNativeVoice(item);item.context={signedIn:false};if(item!==source)sendTo(item,"phara:session-invalidated");}
  persistContext();notify();
}
async function runExclusive(action,keepDrag=false){
  if(busy||closing)throw new Error("busy");
  if(!keepDrag){cancelDrag();tabOverlay?.hide();}busy=true;errorCode="";notify();
  try{return await action();}
  catch(error){setError(error);throw error;}
  finally{if(keepDrag)stopDrag();busy=false;prepareFocus=false;layout();notify();}
}
function shellHandler(channel,handler){shellActions.set(channel,handler);ipcMain.handle(`phara-shell:${channel}`,async(event,...args)=>{verifyShell(event,window?.webContents);if(contextActive()&&!["state","context-close"].includes(channel))throw Error("busy");return handler(...args);});}
function contextScopeValid(scope){const entry=activeEntry(),server=activeServer();return scopeValid(scope,{entry,server,epoch:server?epoch(server):undefined,validated:Boolean(server&&validated.has(server.id)),closing,panelOpen,prepareFocus,dragging,busy,working:contextPopup?.current?.working});}
function contextModel(){const server=activeServer(),geometry=geometryFor(server);return {theme:shellTheme,busy,activeServerId:server?.id,servers:registry.state.servers.map(item=>({id:item.id,label:item.label,origin:item.origin})),groups:geometry?.groups.map(group=>({id:group.id,primary:group.primary,activeTabId:group.activeTabId,tabs:group.tabs.map(id=>({id,title:cleanText(tabFor(server,id).title,100)||"Phara"}))}))||[],activeTabId:server?.activeTabId};}
function dismissContext(focus=true,publish=true,preserveProbe=false,previous=contextPopup?.current){if(!previous)return false;contextPopup?.hide();if(!preserveProbe&&previous.probeToken&&pendingProbe?.token===previous.probeToken)pendingProbe=null;if(focus&&window&&!window.isDestroyed()){window.webContents.focus();window.webContents.send("phara-shell:context-dismissed",previous.kind);}if(publish)notify();return true;}
function openContext(kind,anchor){const entry=activeEntry(),server=activeServer();if(!contextPopup?.ready||contextActive()||!entry||!server||busy||closing||panelOpen||prepareFocus||dragging||!entry.view.getVisible()||entry.error||!validated.has(server.id)||!validOpen(kind,anchor,window.getContentSize()[0]))return false;
 const scope={entry,server,generation:entry.documentGeneration,epoch:epoch(server),signedIn:entry.context?.signedIn,account:entry.context?.accountId};contextOpening=true;mediaAdmissionEpoch++;
 // A popup never revokes existing tracks or capture ownership. Pending arms and
 // not-yet-granted capture are different: no admission can survive this opening.
 try{voiceGate.clearAll();captureBroker.cancelPending();return contextPopup.open(kind,anchor,contextModel(),scope);}finally{contextOpening=false;notify();}}
const appContextActions=new Set(["reload","updates","restore-cache","about","layout-move","layout-select","layout-earlier","layout-later","layout-undock"]),serverContextActions=new Set(["probe","add","rename","select-server","remove"]);
ipcMain.handle("phara-context:action",async(event,token,action,args)=>{
 if(!contextPopup?.authorize(event,token,action,args))throw Error("untrusted-context-popup");const popup=contextPopup.current;
 if(action==="dismiss")return dismissContext();if(popup.working||busy||!contextScopeValid(popup.scope)||!(popup.kind==="app"?appContextActions:serverContextActions).has(action))throw Error("invalid-context-action");
 popup.working=true;
 try{
  if(action==="probe"||action==="rename"){const result=await shellActions.get(action)(...args);if(contextPopup.current!==popup||!contextScopeValid(popup.scope)){if(action==="probe"&&pendingProbe?.token===result?.token)pendingProbe=null;return false;}if(action==="probe")popup.probeToken=result.token;return result??true;}
  if(action==="add"&&(!popup.probeToken||args[0]!==popup.probeToken||pendingProbe?.token!==popup.probeToken))throw Error("probe-expired");
  if(action==="layout-select"){const server=activeServer();tabFor(server,args[0]);dismissContext(false,true);return await shellActions.get("select-tab")(server.id,args[0]);}
  if(action.startsWith("layout-")){const server=activeServer(),tab=tabFor(server,server.activeTabId),geometry=geometryFor(server),group=geometry.groups.find(item=>item.tabs.includes(tab.id));let target,placement="center",index;
   if(action==="layout-move"){target=geometry.groups.find(item=>item.id===args[0]);placement=args[1];index=target?.tabs.length;}
   else if(action==="layout-undock"){if(group?.primary)throw Error("invalid-dock");target=geometry.groups.find(item=>item.primary);index=target?.tabs.length;}
   else {target=group;const at=group?.tabs.indexOf(tab.id)??-1;if(at<0||action==="layout-earlier"&&at===0||action==="layout-later"&&at===group.tabs.length-1)throw Error("invalid-dock");index=at+(action==="layout-earlier"?-1:2);}
   if(!target||!Number.isSafeInteger(index))throw Error("invalid-dock");dismissContext(false,true);return await shellActions.get("move-tab")(server.id,tab.id,target.id,placement,index);
  }
  dismissContext(false,true,action==="add");return await shellActions.get(action)(...args);
 }finally{if(contextPopup?.current===popup){popup.working=false;notify();}}
});
shellHandler("context-open",openContext);shellHandler("context-close",()=>dismissContext());

shellHandler("state",()=>state());
shellHandler("panel",open=>{if(typeof open!=="boolean")throw new Error("invalid-panel");if(prepareFocus&&open)return;if(open)stopDrag();panelOpen=open;layout();});
shellHandler("drag",(value,token,splitId,tabId,animateReturn=false)=>{if(typeof value!=="boolean"||!uuid(token)||typeof animateReturn!=="boolean"||value&&animateReturn||(splitId!==undefined&&!uuid(splitId))||(tabId!==undefined&&!uuid(tabId))||(value&&Boolean(splitId)===Boolean(tabId)))throw new Error("invalid-dock");if(value&&(dragging||busy||closing||panelOpen||!activeServer()))throw new Error("busy");setDrag(value,token,splitId,tabId,animateReturn);});
shellHandler("preview-split",(token,ratio)=>{
  if(!liveResize||!dragValid(token)||liveResize.server!==activeServer()||busy||closing)return;
  Dock.resizeSplit(liveResize.layout,liveResize.splitId,ratio,geometryFor(liveResize.server));layout();notify();
});
shellHandler("preview-tab",(token,targetId,placement,index,input)=>{
  if(!liveTab||!dragValid(token)||liveTab.server!==activeServer()||busy||closing||liveTab.claimed)return;
  if(targetId!==null&&!uuid(targetId)||!input||!["insert","pane","none"].includes(input.kind))throw Error("invalid-dock");
  const {server,tabId}=liveTab,[width,height]=window.getContentSize();
  const next=TabDrag.candidate(server.layout,tabId,targetId,placement,index,width,height,HEADER);
  const shown=TabDrag.visual(input,width,height,next,input?.kind);
  if(!shown)throw Error("invalid-dock");
  const tab=tabFor(server,tabId),caption=cleanText((tab.emoji?tab.emoji+" ":"")+tab.title,120)||"Phara";
  if(!tabOverlay)throw Error("invalid-dock");
  tabOverlay.show({...shown,caption,theme:shellTheme});
  // No registry writes, hydrateVisible, guest layout or state changes here.
});
shellHandler("probe",async raw=>runExclusive(async()=>{
  const info=await probeServer(raw);const token=randomUUID();pendingProbe={...info,token,expires:Date.now()+120000};return {token,origin:info.origin,name:info.name};
}));
shellHandler("add",(token,label)=>runExclusive(async()=>{
  const probe=pendingProbe;pendingProbe=null;
  if(!probe||probe.token!==token||probe.expires<Date.now())throw new Error("probe-expired");
  const server=registry.add(probe);if(cleanText(label,100))server.label=cleanText(label,100);
  validated.add(server.id);return Boolean(await activate(server,tabFor(server,server.activeTabId)));
}));
shellHandler("select-server",id=>runExclusive(async()=>{const server=serverFor(id);await activate(server,tabFor(server,server.activeTabId));}));
shellHandler("rename",(id,label)=>runExclusive(async()=>{const server=serverFor(id);const text=cleanText(label,100);if(!text)throw new Error("invalid-label");server.label=text;await persist();notify();}));
shellHandler("select-tab",(id,tab)=>runExclusive(()=>activate(serverFor(id),tabFor(serverFor(id),tab)).then(()=>undefined)));
shellHandler("add-tab",id=>runExclusive(async()=>{
  const server=serverFor(id);if(entries.size>=MAX_LIVE)throw new Error("live-tab-limit");
  const tab=registry.addTab(server);await activate(server,tab);
}));
shellHandler("move-tab",(serverId,tabId,targetId,placement,index,token)=>{
  if(token!==undefined&&(!dragValid(token)||liveTab?.tabId!==tabId||liveTab.server.id!==serverId||liveTab.claimed)||token===undefined&&dragging)throw Error("invalid-dock");
  if(token!==undefined)liveTab.claimed=true;
  return runExclusive(async()=>{
    const server=serverFor(serverId),tab=tabFor(server,tabId);if(server!==activeServer())throw new Error("invalid-dock");
    if(!entries.has(tab.id)&&entries.size>=MAX_LIVE)throw new Error("live-tab-limit");
    const [width,height]=window.getContentSize();
    if(token===undefined){
      const next=Dock.moveTab(server.layout,tab.id,targetId,placement,index);
      if(placement!=="center"&&!Dock.fits(next,width,height-HEADER))throw new Error("dock-small-window");
      server.layout=next;await activate(server,tab);return;
    }
    const proposed=TabDrag.candidate(server.layout,tab.id,targetId,placement,index,width,height,HEADER);
    if(!proposed){stopDrag(true);throw Error("invalid-dock");}
    const oldEntry=activeEntry();
    try{await registry.commitDockMove(server,tab,proposed.next,()=>dragValid(token)&&liveTab?.claimed);}
    catch(error){if(dragValid(token))stopDrag(true);throw error;}
    // Durable ACK is the first point that may move or hydrate the actual guests.
    if(oldEntry&&oldEntry.tab.id!==tab.id)revokeNativeVoice(oldEntry);
    stopDrag();errorCode="";
    let entry=entries.get(tab.id);
    if(!entry)entry=openView(server,tab);
    if(!validated.has(server.id))recheckRegistered(server);
    if(entry.error)errorCode=entry.error;
    hydrateVisible(server);layout();notify();if(!panelOpen&&!entry.error)entry.view.webContents.focus();
  },token!==undefined);
});
shellHandler("resize-split",(serverId,id,ratio,token)=>{
  if(token!==undefined&&(!dragValid(token)||liveResize?.splitId!==id||liveResize.server.id!==serverId)||token===undefined&&dragging)throw Error("invalid-dock");
  return runExclusive(async()=>{
  const server=serverFor(serverId);if(server!==activeServer())throw new Error("invalid-dock");
  Dock.resizeSplit(server.layout,id,ratio,geometryFor(server));if(token!==undefined)stopDrag();await persist();layout();notify();
},token!==undefined);});
shellHandler("close-tab",(id,tabId)=>runExclusive(async()=>{
  const server=serverFor(id),tab=tabFor(server,tabId),entry=entries.get(tab.id);
  const original=currentFocus();
  if(!await prepareLeave(entry))throw new Error("leave-denied");
  if(entry)await destroyEntry(entry);
  registry.removeTab(server,tab);
  if(original&&original.tab.id!==tab.id)await activate(original.server,original.tab);
  else await activate(server,tabFor(server,server.activeTabId));
}));
shellHandler("reload",()=>runExclusive(async()=>{
  const {server,tab}=activeModel();if(!server||!tab)throw new Error("no-tab");
  const entry=entries.get(tab.id);
  if(entry&&!await prepareLeave(entry))throw new Error("leave-denied");
  recheckRegistered(server);
  if(entry&&!entry.error){entry.view.webContents.reload();layout();notify();return;}
  if(entry)await destroyEntry(entry);
  await activate(server,tab);
}));
shellHandler("remove",id=>runExclusive(async()=>{
  const server=serverFor(id);
  const answer=await dialog.showMessageBox(window,{type:"warning",title:"Удалить сервер?",message:`Удалить ${server.label} из приложения?`,detail:`${server.origin}\nЛокальные данные и сессия сервера будут очищены. Данные на сервере не удаляются.`,buttons:["Удалить","Отмена"],defaultId:1,cancelId:1});
  if(answer.response!==0)return;
  const list=[...entries.values()].filter(entry=>entry.server===server);
  if(!await prepareEntries(list))throw new Error("leave-denied");
  if(updater?.server===server)updater.controller.abort(new Error("server-removed"));
  const before=registry.state.servers,retired=registry.state.retiredProfiles.slice(),active=registry.state.activeServerId;
  registry.removeServer(server);
  try{await persist();}catch(error){registry.state.servers=before;registry.state.retiredProfiles=retired;registry.state.activeServerId=active;throw error;}
  validated.delete(server.id);epochs.delete(server.id);
  // The retired profile is durable now. Hide its guests immediately and keep the
  // exclusive operation busy until every WebContents has closed and cleanup succeeds.
  layout();
  for(const entry of list)await destroyEntry(entry);
  // Exactly the removed profile; the durable tombstone retries cleanup after a crash/failure.
  try{await clearRetired(server);}
  catch{throw new Error("profile-cleanup-failed");}
  if(!activeServer()){panelOpen=true;notify();}
}));
shellHandler("updates",()=>{const entry=activeEntry();if(!entry||!entry.ready||!validated.has(entry.server.id))throw new Error("not-ready");sendTo(entry,"phara:check-updates");});
shellHandler("restore-cache",async()=>{const result=await restoreCacheFor(activeEntry());if(result.status!=="cancelled")await dialog.showMessageBox(window,{type:result.status==="saved"?"info":"warning",title:"Phara",message:result.status==="saved"?"\u041a\u0435\u0448 \u0432\u043e\u0441\u0441\u0442\u0430\u043d\u043e\u0432\u043b\u0435\u043d.":"\u041a\u0435\u0448 \u043d\u0435 \u0432\u043e\u0441\u0441\u0442\u0430\u043d\u043e\u0432\u043b\u0435\u043d.",buttons:["OK"]});});
shellHandler("about",()=>dialog.showMessageBox(window,{type:"info",title:"Phara",message:`Phara ${currentVersion}`,detail:"Рабочие пространства и задачи.\nFRIENDLY FIRE Games",buttons:["OK"]}).then(()=>undefined));

ipcMain.on("phara:focus-tab",event=>{const entry=maybeGuest(event);if(entry)focusGuest(entry);});
ipcMain.on("phara:theme",(event,theme)=>{
  const entry=maybeGuest(event);if(!entry||!['dark','light'].includes(theme)||entry.theme===theme)return;
  entry.theme=theme;if(entry===activeEntry())notify();
});
ipcMain.on("phara:tab-context",(event,input)=>{
  const entry=maybeGuest(event);if(!entry)return;
  let context;try{context=tabContext(input,event.senderFrame.url);}catch{return;}
  const imageChanged=entry.context?.emojiPNG!==context.emojiPNG;
  const identityChanged=entry.context?.accountId!==context.accountId||entry.context?.signedIn!==context.signedIn;
  if(entry.context?.signedIn&&context.signedIn&&entry.context.accountId&&context.accountId&&entry.context.accountId!==context.accountId)invalidateServer(entry.server,entry);
  if(entry.context?.signedIn&&!context.signedIn&&entry.server===activeServer())badgePoller.invalidate(false);
  if(identityChanged&&entry===activeEntry()){cancelDrag();if(!context.signedIn||entry.context?.accountId!==context.accountId)clearTabWidth(entry.server);}
  entry.context=context;if(!context.signedIn){revokeNativeVoice(entry);}
  // While signed out preserve the last safe workspace route for re-login; the displayed tab is still a login tab.
  const title=context.signedIn?(context.title||"Новое пространство"):"Вход",emoji=context.signedIn?context.emoji:"";
  const spaceId=context.signedIn?context.spaceId:entry.tab.spaceId;
  const service=context.signedIn?context.service:entry.tab.service;
  if(entry.tab.title!==title||entry.tab.emoji!==emoji||entry.tab.spaceId!==spaceId||entry.tab.service!==service){Object.assign(entry.tab,{title,emoji,spaceId,service});persistContext();notify();}
  else if(imageChanged||identityChanged)notify();
  // Login is revalidated by the web UI on focus. Broadcast only explicit logout; startup context can be transient.
});
// Only the existing exact assigned HTTPS top frame of the currently verified
// account may report this bounded visual preference. No storage or generic IPC.
ipcMain.on("phara:tab-width",async(event,accountId,width)=>{
  const entry=maybeGuest(event);if(!entry||entry!==activeEntry()||!Number.isSafeInteger(accountId)||accountId<=0||!TabWidth.valid(width)||!entry.context?.signedIn||entry.context.accountId!==accountId)return;
  const server=entry.server,generation=entry.documentGeneration,startEpoch=epoch(server),request=++widthRequest;
  const allowed=()=>request===widthRequest&&maybeGuest(event)===entry&&entry===activeEntry()&&!entry.error&&!closing&&validated.has(server.id)&&registry.get(server.id)===server&&entry.documentGeneration===generation&&epoch(server)===startEpoch&&entry.context?.signedIn&&entry.context.accountId===accountId;
  try{if(!allowed()||!await getSessionCookie(profile(server),server.origin)||!allowed())return;if(widthPreference?.server===server&&widthPreference.account===accountId&&widthPreference.epoch===startEpoch&&widthPreference.width===width)return;widthPreference={server,account:accountId,epoch:startEpoch,width};notify();}catch{/* default/last authorized width remains */}
});
ipcMain.on("phara:refresh-unread",event=>{const entry=maybeGuest(event);if(entry&&entry.server===activeServer()&&entry.context?.accountId===activeEntry()?.context?.accountId&&serviceOf(entry.context))wakeBadges();});
ipcMain.on("phara:prepare-leave-ready",event=>{const entry=maybeGuest(event);if(entry)entry.ready=true;});
ipcMain.on("phara:prepare-leave-result",(event,id,answer)=>{
  const entry=maybeGuest(event),pending=entry?.pending;
  if(!pending||pending.id!==id||pending.generation!==entry.documentGeneration||typeof answer!=="boolean")return;
  clearTimeout(pending.timer);entry.pending=null;pending.resolve(answer);
});
ipcMain.handle("phara:prepare-session-end",async event=>{
  const entry=guest(event),generation=entry.documentGeneration;
  if(entry!==activeEntry()||busy||closing)return false;
  const allowed=await runExclusive(()=>prepareEntries([...entries.values()].filter(item=>item.server===entry.server&&item!==entry)));
  return allowed&&entry.documentGeneration===generation&&maybeGuest(event)===entry;
});
ipcMain.on("phara:session-ended",event=>{const entry=maybeGuest(event);if(entry)invalidateServer(entry.server,entry);});
let externalPrompt=false;
ipcMain.handle("phara:open-external",async(event,raw)=>{
  const entry=guest(event),server=entry.server,url=externalHttpURL(raw),generation=entry.documentGeneration,startEpoch=epoch(server);
  const current=()=>maybeGuest(event)===entry&&entry===activeEntry()&&entry.context?.signedIn===true&&
    validated.has(server.id)&&!closing&&!busy&&generation===entry.documentGeneration&&startEpoch===epoch(server);
  if(!url||!current()||externalPrompt)return false;
  externalPrompt=true;
  try {
    const cookie=await getSessionCookie(profile(server),server.origin);
    if(!cookie||!current())return false;
    const answer=await dialog.showMessageBox(window,{type:"question",title:"Открыть внешнюю ссылку?",message:"Открыть в браузере?",detail:url,buttons:["Открыть","Отмена"],defaultId:1,cancelId:1});
    if(answer.response!==0||!current())return false;
    const after=await getSessionCookie(profile(server),server.origin);
    if(!after||after.value!==cookie.value||!current())return false;
    // Open only the validated URL outside the isolated WebContentsView, with no cookies or referrer copied by Phara.
    await shell.openExternal(url);
    return true;
  }catch{return false;}finally{externalPrompt=false;}
});
ipcMain.handle("phara:voice-arm",async(event,kind,input)=>{const entry=guest(event);return nativeMediaSpike?voiceGate.arm(entry,kind,input):false;});
ipcMain.handle("phara:screen-start",async(event,input)=>captureBroker.start(guest(event),input));
ipcMain.handle("phara:screen-signal",(event,id,message)=>captureBroker.signal(guest(event),id,message));
ipcMain.handle("phara:screen-stop",(event,id)=>captureBroker.stop(guest(event),id));
ipcMain.handle("phara:info",event=>{guest(event);return {platform:"windows",version:currentVersion,build:currentBuild};});
async function restoreCacheFor(entry){
 const server=entry?.server;if(!app.isPackaged||process.platform!=="win32"||!server||entry!==activeEntry()||entry.context?.signedIn!==true||!validated.has(server.id)||updater||busy||closing)return {status:"unavailable"};
 const controller=new AbortController(),startEpoch=epoch(server),sessionAtStart=profile(server),generation=entry.documentGeneration;
 updater={server,controller,progress:null};
 const assertScope=()=>{if(controller.signal.aborted||entry!==activeEntry()||entries.get(entry.tab.id)!==entry||entry.view.webContents.isDestroyed()||entry.documentGeneration!==generation||entry.context?.signedIn!==true||!sameOrigin(entry.view.webContents.mainFrame.url,server.origin)||registry.get(server.id)!==server||epoch(server)!==startEpoch||profile(server)!==sessionAtStart||!validated.has(server.id))throw Error("session-expired");};
 const fetcher=authenticatedFetcher({session:sessionAtStart,origin:server.origin,assertSource:assertScope,signal:controller.signal});
 const assertSession=async()=>{const result=await jsonResponse(await fetcher(server.origin+"/api/auth/session"));if(typeof result?.email!=="string"||!result.email)throw Error("session-expired");await fetcher.assertSession();assertScope();};
 try{
  notify();await assertSession();const key=await fs.readFile(path.join(process.resourcesPath,"release-key.spki"));let release;
  try{const current=await jsonResponse(await fetcher(server.origin+"/api/client-releases/windows"));if(current?.version===currentVersion)release=validateRelease(current,currentVersion,0,key);}catch(error){if(error.message==="session-expired")throw error;}
  assertScope();
  const selected=await dialog.showOpenDialog(window,{title:"\u0412\u043e\u0441\u0441\u0442\u0430\u043d\u043e\u0432\u0438\u0442\u044c \u043a\u0435\u0448 \u0438\u0437 \u0443\u0441\u0442\u0430\u043d\u043e\u0432\u0449\u0438\u043a\u0430",properties:["openFile"],filters:[{name:"Phara-Setup.exe",extensions:["exe"]}]});
  if(selected.canceled||selected.filePaths.length!==1)return {status:"cancelled"};assertScope();await assertSession();
  if(!release){
   const catalog=await dialog.showOpenDialog(window,{title:"\u0412\u044b\u0431\u0435\u0440\u0438\u0442\u0435 latest.json \u0438\u0437 \u0440\u0435\u043b\u0438\u0437\u0430 "+currentVersion,properties:["openFile"],filters:[{name:"latest.json",extensions:["json"]}]});
   if(catalog.canceled||catalog.filePaths.length!==1)return {status:"cancelled"};assertScope();await assertSession();
   release=await readSeedCatalog(catalog.filePaths[0],currentVersion,key,controller.signal);
  }
  await restoreInstallerCache(path.join(app.getPath("userData"),"verified-installer-v1"),selected.filePaths[0],release,currentVersion,key,{signal:controller.signal,assertSession,assertScope});
  return {status:"saved"};
 }catch(error){return {status:error?.message==="session-expired"?"session-expired":"failed"};}
 finally{updater=null;notify();}
}
ipcMain.handle("phara:restore-cache",event=>restoreCacheFor(guest(event)));
ipcMain.handle("phara:install",async(event,version,requestId)=>{
  const entry=guest(event),server=entry.server;
  if(entry!==activeEntry()||entry.context?.signedIn!==true||!validated.has(server.id)||updater||busy||typeof version!=="string"||!/^1\.0\.[1-9]\d{0,9}$/.test(version))throw new Error("invalid-version");
  if(requestId!==undefined&&!uuid(requestId))throw new Error("invalid-request");
  const controller=new AbortController(),startEpoch=epoch(server),sessionAtStart=profile(server),generation=entry.documentGeneration;
  updater={server,controller,progress:null};let lastReport=0,directory,launched=false,diagnostics={};
  const assertSource=()=>{if(controller.signal.aborted||entries.get(entry.tab.id)!==entry||entry.view.webContents.isDestroyed()||entry.documentGeneration!==generation||entry.context?.signedIn!==true||!sameOrigin(entry.view.webContents.mainFrame.url,server.origin)||registry.get(server.id)!==server||epoch(server)!==startEpoch||profile(server)!==sessionAtStart||!validated.has(server.id))throw new Error("session-expired");};
  const fetcher=authenticatedFetcher({session:sessionAtStart,origin:server.origin,assertSource,signal:controller.signal});
  const requireSession=async()=>{const result=await jsonResponse(await fetcher(`${server.origin}/api/auth/session`));if(typeof result?.email!=="string"||!result.email)throw new Error("session-expired");await fetcher.assertSession();assertSource();};
  const report=progress=>{
    const now=Date.now();if(progress.stage==="downloading"&&progress.received!==0&&progress.received!==progress.total&&now-lastReport<100)return;
    lastReport=now;
    if(progress.mode){diagnostics={mode:progress.mode,...(progress.fallback?{fallback:progress.fallback}:{}),...(progress.cache?{cache:progress.cache}:{})};}
    progress={...diagnostics,...progress};if(updater)updater.progress=progress;notify();
    if(requestId&&entries.get(entry.tab.id)===entry)sendTo(entry,"phara:install-progress",requestId,progress);
  };
  try{
    report({stage:"checking"});
    const keyPath=app.isPackaged?path.join(process.resourcesPath,"release-key.spki"):path.join(__dirname,"build","release-key.spki");
    const key=await fs.readFile(keyPath);
    const release=validateRelease(await jsonResponse(await fetcher(`${server.origin}/api/client-releases/windows`)),version,currentBuild,key);
    assertSource();if(entry!==activeEntry())throw new Error("session-expired");
    report({stage:"confirming"});
    const choice=await dialog.showMessageBox(window,{type:"question",title:"Обновление Phara",message:`Установить Phara ${release.version}?`,detail:`Текущая версия: ${currentVersion}. Источник: ${server.origin}.\nПеред установкой будут сохранены все открытые вкладки.`,buttons:["Установить","Позже"],defaultId:1,cancelId:1});
    if(choice.response!==0)return {status:"cancelled"};
    assertSource();if(entry!==activeEntry())throw new Error("session-expired");directory=await prepareInstallerHandoff(app.getPath("temp"),app.getPath("userData"));
    const installer=await downloadWithDelta(fetcher,release,directory,path.join(app.getPath("userData"),"verified-installer-v1"),key,report,server.origin,{signal:controller.signal});
    assertSource();await requireSession();
    return await runExclusive(async()=>{
      if(!await prepareEntries([...entries.values()]))throw new Error("leave-denied");
      // Do not allow fresh edits during the final session recheck/installer launch.
      panelOpen=true;layout();window.webContents.focus();
      assertSource();await requireSession();await persist();
      for(const ses of profiles.values()){ses.flushStorageData();await ses.cookies.flushStore();}
      report({stage:"verifying"});const proof=await verifyInstaller(installer,release,key,controller.signal);
      await requireSession();await assertInstallerIdentity(installer,proof);assertSource();report({stage:"ready"});report({stage:"installing"});
      const child=spawn(installer,[],{detached:true,stdio:"ignore"});
      await new Promise((resolve,reject)=>{child.once("spawn",resolve);child.once("error",reject);});child.unref();launched=true;
      setTimeout(()=>{closeAllowed=true;app.quit();},300);return {status:"started"};
    });
  }catch(error){panelOpen=false;layout();setError(error);throw error;}finally{if(directory&&!launched)await cleanInstallerHandoff(app.getPath("temp"),app.getPath("userData"));updater=null;notify();}
});

async function closeWindow(event){
  if(closeAllowed){for(const entry of [...entries.values()])void destroyEntry(entry);return;}
  event.preventDefault();if(contextActive()){dismissContext();return;}if(closing||busy)return;stopDrag();
  if(updater){setError("busy");return;}
  closing=true;busy=true;notify();
  try{
    if(!await prepareEntries([...entries.values()]))return;
    panelOpen=true;layout();window.webContents.focus();
    await persist();for(const ses of profiles.values()){ses.flushStorageData();await ses.cookies.flushStore();}
    for(const entry of [...entries.values()])await destroyEntry(entry);
    closeAllowed=true;window.close();
  }catch{panelOpen=false;layout();setError("leave-denied");}finally{closing=false;busy=false;prepareFocus=false;notify();}
}
async function createWindow(){
  const mode=app.isPackaged?JSON.parse(await fs.readFile(path.join(__dirname,"build/native-ui-mode.json"),"utf8")): {bundled:process.env.PHARA_BUNDLED_UI==="1"};
  if(typeof mode.bundled!=="boolean")throw Error("native-ui-mode");
  if(mode.bundled)bundledUI=await NativeUI.readBundle(path.join(__dirname,"build/native-ui"));
  await cleanCacheStaging(path.join(app.getPath("userData"),"verified-installer-v1"));
  await cleanInstallerHandoff(app.getPath("temp"),app.getPath("userData"));
  registry=new Registry(app.getPath("userData"));await registry.load();
  let cleanupFailed=false;
  for(const record of [...registry.state.retiredProfiles])try{await clearRetired(record);}catch{cleanupFailed=true;}
  const shellSession=session.fromPartition("phara-shell-ui");configurePermissions(shellSession);
  const files=new Map([["/shell.html","text/html; charset=utf-8"],["/shell.css","text/css; charset=utf-8"],["/shell.js","text/javascript; charset=utf-8"],["/tab-width.js","text/javascript; charset=utf-8"]]);
  shellSession.protocol.handle("phara-shell",async request=>{
    const url=new URL(request.url),type=files.get(url.pathname);
    if(request.method!=="GET"||url.host!=="app"||url.username||url.password||url.search||url.hash||!type)return new Response("Not found",{status:404});
    const body=await fs.readFile(path.join(__dirname,path.basename(url.pathname)));
    return new Response(body,{headers:{"Content-Type":type,"Content-Security-Policy":"default-src 'none'; script-src 'self'; style-src 'self'; img-src data:; base-uri 'none'; frame-src 'none'; form-action 'none'; frame-ancestors 'none'","X-Content-Type-Options":"nosniff"}});
  });
  shellSession.webRequest.onBeforeRequest({urls:["<all_urls>"]},(details,callback)=>{const prefix="data:image/png;base64,";const icon=details.resourceType==="image"&&details.url.startsWith(prefix)&&validEmojiPNG(details.url.slice(prefix.length));callback({cancel:!details.url.startsWith("phara-shell://app/")&&!icon});});
  window=new BrowserWindow({width:1280,height:850,minWidth:430,minHeight:540,backgroundColor:"#17191d",title:"Phara",
    ...(process.platform==="win32"?{titleBarStyle:"hidden",titleBarOverlay:OVERLAY.dark}:{}),
    webPreferences:{preload:path.join(__dirname,"shell-preload.cjs"),session:shellSession,contextIsolation:true,sandbox:true,nodeIntegration:false,nodeIntegrationInSubFrames:false,webSecurity:true,allowRunningInsecureContent:false,webviewTag:false}});
  Menu.setApplicationMenu(null);configureNavigation(window.webContents,url=>url===SHELL_URL);
  const badgeTimer=setInterval(()=>{notify();void badgePoller.poll();},15000);badgeTimer.unref();
  window.on("focus",()=>{badgePoller.sync(badgeScopes());void badgePoller.poll();});window.once("closed",()=>{clearInterval(badgeTimer);clearTimeout(badgeWake);badgeWake=null;badgePoller.sync([]);});
  powerMonitor.on("suspend",cancelDrag);window.once("closed",()=>powerMonitor.removeListener("suspend",cancelDrag));
  window.on("minimize",()=>{dismissContext(false);cancelDrag();tabOverlay?.hide();});
  window.on("blur",()=>{dismissContext(false);if(liveTab)cancelDrag();else tabOverlay?.hide();});window.on("move",()=>{dismissContext(false);if(liveTab)cancelDrag();else tabOverlay?.hide();});
  window.on("resize",()=>{dismissContext(false);if(liveTab)cancelDrag();if(!busy&&!dragging&&!panelOpen)hydrateVisible(activeServer());layout();notify();});window.on("close",event=>void closeWindow(event));
  await window.loadURL(SHELL_URL);
  try{contextPopup=createContextPopup({WebContentsView,session,parent:window,root:__dirname,header:HEADER,onFailure:previous=>{if(previous)dismissContext(true,true,false,previous);else notify();}});}catch{/* Live guest remains visible; contextual action fails closed. */}
  window.once("closed",()=>{contextPopup?.destroy();contextPopup=null;tabOverlay?.destroy();tabOverlay=null;});
  const {server,tab}=activeModel();
  if(server&&tab)await runExclusive(()=>activate(server,tab)).catch(()=>{});else{panelOpen=true;notify();}
  if(registry.recoveryError){errorCode="registry-recovered";notify();}
  else if(cleanupFailed&&!errorCode){errorCode="profile-cleanup-failed";notify();}
}
if(!app.requestSingleInstanceLock())app.quit();
else{
  app.on("second-instance",()=>{if(window?.isMinimized())window.restore();window?.focus();});
  app.whenReady().then(createWindow).catch(()=>{dialog.showErrorBox("Phara","Не удалось открыть приложение. Проверьте локальное хранилище и запустите Phara снова.");app.quit();});
  app.on("window-all-closed",()=>app.quit());
}
