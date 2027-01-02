const { contextBridge, ipcRenderer } = require("electron");
// Only the explicitly assigned HTTPS origin and main frame get this guest bridge.
const expected = process.argv?.find(arg=>arg.startsWith("--phara-guest-origin="))?.slice("--phara-guest-origin=".length);
if(expected && location.origin===expected && location.protocol==="https:" && process.isMainFrame){
  const idPattern=/^[0-9a-f-]{36}$/;
  // Native child views may not emit a main-process focus event consistently on
  // every platform. A user interaction in a guest also selects that visible pane.
  if(typeof window!=="undefined"){
    for(const event of ["pointerdown","focus"])window.addEventListener(event,()=>ipcRenderer.send("phara:focus-tab"),{capture:true});
    // The local title bar mirrors only the resolved Phara appearance token, never account data or custom CSS.
    const watchTheme=()=>{
      const root=document.documentElement;if(!root)return;
      let previous;
      const report=()=>{const theme=root.dataset.theme==="light"?"light":"dark";if(theme!==previous){previous=theme;ipcRenderer.send("phara:theme",theme);}};
      report();new MutationObserver(report).observe(root,{attributes:true,attributeFilter:["data-theme"]});
    };
    if(document.documentElement)watchTheme();else window.addEventListener("DOMContentLoaded",watchTheme,{once:true});
  }
  if(process.argv?.includes("--phara-task-page-cache=1")===true)contextBridge.exposeInMainWorld("pharaTaskPageCache",Object.freeze({read:()=>ipcRenderer.invoke("phara:task-page-read"),readDetail:id=>Number.isSafeInteger(id)&&id>0?ipcRenderer.invoke("phara:task-detail-read",id):Promise.resolve(undefined)}));
  if(process.argv?.includes("--phara-messenger-history-cache=1")===true)contextBridge.exposeInMainWorld("pharaMessengerHistoryCache",Object.freeze({read:()=>ipcRenderer.invoke("phara:messenger-history-read"),readOlder:before=>Number.isSafeInteger(before)&&before>0?ipcRenderer.invoke("phara:messenger-history-older-read",before):Promise.resolve(undefined)}));
  if(process.argv?.includes("--phara-messenger-discussion-page-cache=1")===true)contextBridge.exposeInMainWorld("pharaMessengerDiscussionCache",Object.freeze({read:unreadOnly=>typeof unreadOnly==="boolean"?ipcRenderer.invoke("phara:messenger-discussion-page-read",unreadOnly):Promise.resolve(undefined)}));
  if(process.argv?.includes("--phara-messenger-member-list-cache=1")===true)contextBridge.exposeInMainWorld("pharaMessengerMemberListCache",Object.freeze({read:()=>ipcRenderer.invoke("phara:messenger-member-list-read")}));
  if(process.argv?.includes("--phara-library-page-cache=1")===true)contextBridge.exposeInMainWorld("pharaLibraryPageCache",Object.freeze({read:()=>ipcRenderer.invoke("phara:library-page-read"),readTree:()=>ipcRenderer.invoke("phara:library-tree-read"),readEditable:()=>ipcRenderer.invoke("phara:library-editable-read"),readBoard:()=>ipcRenderer.invoke("phara:board-page-read")}));
  if(process.argv?.includes("--phara-personal-page-cache=1")===true)contextBridge.exposeInMainWorld("pharaPersonalPageCache",Object.freeze({readNavigation:()=>ipcRenderer.invoke("phara:personal-navigation-read"),readInbox:()=>ipcRenderer.invoke("phara:personal-inbox-read"),readUnreadInbox:()=>ipcRenderer.invoke("phara:personal-unread-inbox-read")}));
  contextBridge.exposeInMainWorld("pharaNative", Object.freeze({
    getInfo: () => ipcRenderer.invoke("phara:info"),
    restoreCache: () => navigator.userActivation?.isActive===true?ipcRenderer.invoke("phara:restore-cache"):Promise.resolve({status:"cancelled"}),
    install: async (version,onProgress) => {
      if (typeof onProgress !== "function") return ipcRenderer.invoke("phara:install",version);
      const requestId = crypto.randomUUID();
      const listener = (_event,id,progress) => {
        if (id === requestId) onProgress(progress);
      };
      ipcRenderer.on("phara:install-progress",listener);
      try { return await ipcRenderer.invoke("phara:install",version,requestId); }
      finally { ipcRenderer.removeListener("phara:install-progress",listener); }
    },
  }));
  // Native media receives no source IDs and can be requested only from an
  // actual click in this exact assigned main frame. Ordinary microphone is
  // source-bound by native main; camera and screen retain legacy local flags.
  const mediaSpike=process.argv?.includes("--phara-native-media-spike=1")===true;
  const captureSpike=process.argv?.includes("--phara-desktop-capture-spike=1")===true;
  let screenSignal,screenEnded,voiceRevoked;
  ipcRenderer.on("phara:voice-revoked",()=>{try{voiceRevoked?.();}catch{}});
  ipcRenderer.on("phara:screen-signal",(_event,id,message)=>{if(typeof id==="string"&&idPattern.test(id))try{screenSignal?.(id,message);}catch{}});
  ipcRenderer.on("phara:screen-ended",(_event,id,reason)=>{if(typeof id==="string"&&idPattern.test(id))try{screenEnded?.(id,typeof reason==="string"?reason.slice(0,80):"capture-ended");}catch{}});
  contextBridge.exposeInMainWorld("pharaMedia",Object.freeze({
    microphoneAvailable:true,mediaAvailable:mediaSpike,screenAvailable:captureSpike,
    arm:(kind,input)=>(kind==="microphone"||mediaSpike&&kind==="camera")&&navigator.userActivation?.isActive===true?ipcRenderer.invoke("phara:voice-arm",kind,input):Promise.resolve(false),
    startScreen:input=>captureSpike&&navigator.userActivation?.isActive===true?ipcRenderer.invoke("phara:screen-start",input):Promise.reject(new Error("capture-unavailable")),
    sendScreenSignal:(id,message)=>captureSpike&&typeof id==="string"&&idPattern.test(id)?ipcRenderer.invoke("phara:screen-signal",id,message):Promise.resolve(false),
    stopScreen:id=>captureSpike&&typeof id==="string"&&idPattern.test(id)?ipcRenderer.invoke("phara:screen-stop",id):Promise.resolve(false),
    onScreenSignal:handler=>{if(typeof handler==="function")screenSignal=handler;},
    onScreenEnded:handler=>{if(typeof handler==="function")screenEnded=handler;},
    onRevoked:handler=>{if(typeof handler==="function")voiceRevoked=handler;}
  }));
  let prepareLeave, invalidated, checkUpdates;
  ipcRenderer.on("phara:prepare-leave",async (_event,id)=>{
    if(typeof id!=="string"||!idPattern.test(id))return;
    let answer=false;
    try{if(prepareLeave)answer=await prepareLeave()===true;}catch{/* deny on failure */}
    ipcRenderer.send("phara:prepare-leave-result",id,answer);
  });
  ipcRenderer.on("phara:session-invalidated",()=>{try{invalidated?.();}catch{}});
  ipcRenderer.on("phara:check-updates",()=>{try{checkUpdates?.();}catch{}});
  contextBridge.exposeInMainWorld("pharaCalendar",Object.freeze({
    open:()=>ipcRenderer.invoke("phara:calendar-open"),
    load:accountId=>ipcRenderer.invoke("phara:calendar-load",accountId),
    save:(accountId,revision,data)=>ipcRenderer.invoke("phara:calendar-save",accountId,revision,data),
  }));
  contextBridge.exposeInMainWorld("pharaShell",Object.freeze({
    refreshUnread:()=>ipcRenderer.send("phara:refresh-unread"),
    setPreferredTabWidth:(accountId,width)=>{if(Number.isSafeInteger(accountId)&&accountId>0&&Number.isSafeInteger(width)&&width>=100&&width<=240)ipcRenderer.send("phara:tab-width",accountId,width);},
    reportContext:context=>{
      if(!context||typeof context.signedIn!=="boolean")return;
      ipcRenderer.send("phara:tab-context",{signedIn:context.signedIn,...(context.signedIn&&Number.isSafeInteger(context.accountId)&&context.accountId>0?{accountId:context.accountId}:{}),...(context.signedIn&&["launcher","messenger"].includes(context.service)?{service:context.service}:{}),spaceId:Number.isSafeInteger(context.spaceId)?context.spaceId:undefined,
        title:typeof context.title==="string"?context.title.slice(0,400):undefined,emoji:typeof context.emoji==="string"?context.emoji.slice(0,64):undefined,
        emojiPNG:typeof context.emojiPNG==="string"&&context.emojiPNG.length<=8192?context.emojiPNG:undefined});
    },
    onPrepareLeave:handler=>{if(typeof handler==="function"){prepareLeave=handler;ipcRenderer.send("phara:prepare-leave-ready");}},
    prepareSessionEnd:()=>ipcRenderer.invoke("phara:prepare-session-end"),
    openExternal:url=>{
      if(typeof url!=="string"||url.length>2048||navigator.userActivation?.isActive!==true)return Promise.resolve(false);
      return ipcRenderer.invoke("phara:open-external",url);
    },
    sessionEnded:()=>ipcRenderer.send("phara:session-ended"),
    onSessionInvalidated:handler=>{if(typeof handler==="function")invalidated=handler;},
    onCheckUpdates:handler=>{if(typeof handler==="function")checkUpdates=handler;},
  }));
}
