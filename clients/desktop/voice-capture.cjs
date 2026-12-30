"use strict";
const fs=require("node:fs/promises"),path=require("node:path"),{randomUUID}=require("node:crypto");
const {CAPTURE_URL,proof,exactMainFrame,captureChoices,createRelayGuard}=require("./voice-native.cjs");
const CSP="default-src 'none'; script-src 'self'; style-src 'self'; img-src data:; connect-src 'none'; media-src blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'";
const FILES=Object.freeze({"/picker.html":["voice-picker.html","text/html; charset=utf-8"],"/picker.css":["voice-picker.css","text/css; charset=utf-8"],"/picker.js":["voice-picker.js","text/javascript; charset=utf-8"]});
function createDesktopCaptureBroker({BrowserWindow,desktopCapturer,session,ipcMain,root,enabled=false,allowed,admit=allowed,verify,sendGuest,parent}){
 let active,starting;
 function captureTrusted(event,c){return Boolean(c&&c===active&&c.win&&!c.win.isDestroyed()&&event.sender===c.win.webContents&&exactMainFrame(c.win.webContents,event.senderFrame)&&event.senderFrame.url===CAPTURE_URL);}
 function owns(c,entry){return Boolean(c&&c===active&&c.entry===entry&&c.generation===entry.documentGeneration&&entry.context?.accountId===c.p.accountId&&allowed(entry));}
 function stop(c,reason="capture-stopped"){if(!c||active!==c)return false;active=undefined;clearInterval(c.recheck);clearTimeout(c.deadline);c.guard.close();c.choices?.map.clear();c.selected=undefined;try{sendGuest(c.entry,"phara:screen-ended",c.id,reason);}catch{}try{if(c.win&&!c.win.isDestroyed()){c.win.webContents.send("phara-capture:stop");c.win.destroy();}}catch{}return true;}
 ipcMain.handle("phara-capture:choices",event=>{const c=active;if(!captureTrusted(event,c)||!owns(c,c.entry)||!admit(c.entry)||c.granted)throw Error("capture-untrusted");return c.choices.items;});
 ipcMain.handle("phara-capture:choose",(event,key)=>{const c=active;if(!captureTrusted(event,c)||!owns(c,c.entry)||!admit(c.entry)||c.granted||c.permissionUsed||typeof key!=="string"||key.length>40||!c.choices.map.has(key))return false;c.selected=c.choices.map.get(key);return true;});
 ipcMain.on("phara-capture:signal",(event,message)=>{const c=active;if(!captureTrusted(event,c)||!owns(c,c.entry)||!c.granted||!c.guard.accept("offer",message)){if(captureTrusted(event,c))stop(c,"capture-relay-rejected");return;}if(message.type==="offer")c.offerSeen=true;sendGuest(c.entry,"phara:screen-signal",c.id,message);});
 ipcMain.on("phara-capture:ended",event=>{const c=active;if(captureTrusted(event,c))stop(c,"capture-ended");});
 ipcMain.on("phara-capture:connected",event=>{const c=active;if(captureTrusted(event,c)&&owns(c,c.entry)&&c.granted&&c.offerSeen&&c.answerSeen){c.established=true;clearTimeout(c.deadline);c.deadline=undefined;}});
 return {enabled,
 async start(entry,input){
  if(!enabled||active||starting||!admit(entry))throw Error("capture-unavailable");const token={entry};starting=token;try{const p=proof(input),generation=entry.documentGeneration;const current=()=>starting===token&&admit(entry)&&entry.context?.accountId===p.accountId&&generation===entry.documentGeneration&&!active;await verify(entry,p);if(!current())throw Error("capture-unavailable");
  // Preview enumeration is performed only after the explicit authenticated
  // guest's user-activated request; thumbnails/source IDs never leave native UI.
  const sources=await desktopCapturer.getSources({types:["screen","window"],thumbnailSize:{width:240,height:135},fetchWindowIcons:false});if(!current())throw Error("capture-unavailable");await verify(entry,p);if(!current())throw Error("capture-unavailable");const choices=captureChoices(sources);if(!choices.items.length)throw Error("capture-no-sources");
  const id=randomUUID(),ses=session.fromPartition("phara-voice-capture-"+id),c={id,entry,generation,p,choices,selected:undefined,permissionUsed:false,granted:false,offerSeen:false,answerSeen:false,established:false,guard:createRelayGuard(),win:null,recheck:null,deadline:null};active=c;
  try{
   ses.webRequest.onBeforeRequest({urls:["<all_urls>"]},(details,callback)=>{let ok=false;try{const u=new URL(details.url);ok=u.protocol==="phara-shell:"&&u.hostname==="capture"&&Object.hasOwn(FILES,u.pathname)&&!u.search&&!u.hash||u.protocol==="data:";}catch{}callback({cancel:!ok});});
   ses.protocol.handle("phara-shell",async request=>{const u=new URL(request.url);if(u.hostname!=="capture"||u.search||u.hash||!Object.hasOwn(FILES,u.pathname))return new Response("Not found",{status:404});const [name,type]=FILES[u.pathname];return new Response(await fs.readFile(path.join(root,name)),{headers:{"Content-Type":type,"Content-Security-Policy":CSP,"X-Content-Type-Options":"nosniff","Cache-Control":"no-store"}});});
   const win=new BrowserWindow({width:760,height:570,parent:parent(),modal:false,alwaysOnTop:true,resizable:true,minimizable:false,maximizable:false,title:"Демонстрация экрана Phara",webPreferences:{session:ses,preload:path.join(root,"voice-picker-preload.cjs"),contextIsolation:true,sandbox:true,nodeIntegration:false,nodeIntegrationInSubFrames:false,webSecurity:true,allowRunningInsecureContent:false,webviewTag:false,backgroundThrottling:false}});c.win=win;
   const trustedDetails=(contents,details)=>owns(c,c.entry)&&contents===win.webContents&&!win.isDestroyed()&&contents.mainFrame.url===CAPTURE_URL&&details?.isMainFrame===true&&details.requestingUrl===CAPTURE_URL;
   ses.setPermissionCheckHandler(()=>false);ses.setDevicePermissionHandler?.(()=>false);
   ses.setPermissionRequestHandler((contents,permission,callback,details)=>{const ok=permission==="display-capture"&&trustedDetails(contents,details)&&admit(c.entry)&&Boolean(c.selected)&&!c.permissionUsed&&!c.granted&&Array.isArray(details.mediaTypes)&&details.mediaTypes.length===1&&details.mediaTypes[0]==="video";if(ok)c.permissionUsed=true;callback(ok);});
   ses.setDisplayMediaRequestHandler(async(request,callback)=>{const valid=owns(c,c.entry)&&admit(c.entry)&&!win.isDestroyed()&&exactMainFrame(win.webContents,request.frame)&&request.frame.url===CAPTURE_URL&&["phara-shell://capture","phara-shell://capture/"].includes(request.securityOrigin)&&request.userGesture===true&&request.videoRequested===true&&request.audioRequested!==true&&c.permissionUsed&&!c.granted&&Boolean(c.selected);if(!valid){callback({});stop(c,"capture-denied");return;}try{await verify(c.entry,c.p);if(!owns(c,c.entry)||!admit(c.entry)||c.granted||!c.selected)throw Error("stale");}catch{callback({});stop(c,"capture-denied");return;}const selected=c.selected;c.selected=undefined;c.granted=true;c.choices.map.clear();c.choices.items=[];callback({video:selected});});
   win.webContents.setWindowOpenHandler(()=>({action:"deny"}));win.webContents.on("will-navigate",event=>event.preventDefault());win.webContents.on("will-frame-navigate",details=>{if(details.url!==CAPTURE_URL)details.preventDefault();});win.webContents.on("will-attach-webview",event=>event.preventDefault());win.on("closed",()=>stop(c,"capture-ended"));win.webContents.on("render-process-gone",()=>stop(c,"capture-ended"));
   let checking=false;c.recheck=setInterval(async()=>{if(checking)return;checking=true;try{if(!owns(c,c.entry))throw Error("stale");await verify(c.entry,c.p);if(!owns(c,c.entry))throw Error("stale");}catch{stop(c,"capture-session-revoked");}finally{checking=false;}},3000);c.deadline=setTimeout(()=>stop(c,"capture-timeout"),90000);
   await win.loadURL(CAPTURE_URL);if(!owns(c,entry))throw Error("capture-unavailable");return id;
  }catch(error){stop(c,"capture-unavailable");throw Error("capture-unavailable");}}finally{if(starting===token)starting=undefined;}
 },
 signal(entry,id,message){const c=active;if(!owns(c,entry)||c.id!==id||!c.granted)return false;if(!c.guard.accept("answer",message)){stop(c,"capture-relay-rejected");return false;}if(message.type==="answer")c.answerSeen=true;c.win.webContents.send("phara-capture:signal",message);return true;},
 stop(entry,id){const c=active;if(!c||c.entry!==entry||c.id!==id)return false;return stop(c);},
 cancelPending(){starting=undefined;if(active&&!active.established)stop(active,"capture-unavailable");},
 invalidate(entry){if(starting?.entry===entry)starting=undefined;if(active?.entry===entry)stop(active,"capture-session-revoked");},
 stopAll(){starting=undefined;if(active)stop(active,"capture-stopped");}
 };
}
module.exports={createDesktopCaptureBroker};
