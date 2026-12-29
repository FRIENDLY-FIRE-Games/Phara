const path=require("node:path");
const fs=require("node:fs/promises");
const OVERLAY_URL="phara-shell://app/drag-overlay.html";
const ASSETS=new Map([["/drag-overlay.html","text/html; charset=utf-8"],["/drag-overlay.css","text/css; charset=utf-8"],["/drag-overlay.js","text/javascript; charset=utf-8"]]);
function allowed(url){try{const u=new URL(url);return u.protocol==="phara-shell:"&&u.host==="app"&&!u.username&&!u.password&&!u.search&&!u.hash&&ASSETS.has(u.pathname);}catch{return false;}}
function configure(session,root){
 session.setPermissionRequestHandler((_contents,_permission,callback)=>callback(false));
 session.setPermissionCheckHandler(()=>false);session.setDevicePermissionHandler?.(()=>false);
 session.webRequest.onBeforeRequest({urls:["<all_urls>"]},(details,callback)=>callback({cancel:!allowed(details.url)}));
 session.protocol.handle("phara-shell",async request=>{
  if(request.method!=="GET"||!allowed(request.url))return new Response("Not found",{status:404});
  const u=new URL(request.url),body=await fs.readFile(path.join(root,path.basename(u.pathname)));
  return new Response(body,{headers:{"Content-Type":ASSETS.get(u.pathname),"Content-Security-Policy":"default-src 'none'; script-src 'self'; style-src 'self'; img-src 'none'; base-uri 'none'; frame-src 'none'; form-action 'none'; frame-ancestors 'none'","X-Content-Type-Options":"nosniff"}});
 });
}
function createNativeTabOverlay({BrowserWindow,session,parent,root,onFailure}){
 let overlay=null,ready=false,failed=false,last=null,timer;
 const hide=()=>{clearTimeout(timer);timer=undefined;last=null;if(overlay&&!overlay.isDestroyed()){if(ready)overlay.webContents.send("phara-drag:preview",null);overlay.hide();}};
 const display=()=>{
  if(!last||!ready||!overlay||overlay.isDestroyed()||parent.isDestroyed()||parent.isMinimized()||!parent.isVisible())return;
  overlay.setBounds(parent.getContentBounds());
  overlay.webContents.send("phara-drag:preview",last);
  if(!overlay.isVisible())overlay.showInactive();
 };
 const start=()=>{
  const ses=session.fromPartition("phara-native-drag-display");configure(ses,root);
  overlay=new BrowserWindow({parent,modal:false,frame:false,transparent:true,show:false,focusable:false,skipTaskbar:true,hasShadow:false,
    resizable:false,movable:false,fullscreenable:false,backgroundColor:"#00000000",
    webPreferences:{preload:path.join(root,"drag-overlay-preload.cjs"),session:ses,contextIsolation:true,sandbox:true,nodeIntegration:false,nodeIntegrationInSubFrames:false,webSecurity:true,allowRunningInsecureContent:false,webviewTag:false,backgroundThrottling:false}});
  overlay.setIgnoreMouseEvents(true);
  const contents=overlay.webContents;contents.setWindowOpenHandler(()=>({action:"deny"}));
  contents.on("will-frame-navigate",details=>{if(details.url!==OVERLAY_URL)details.preventDefault();});
  contents.on("will-redirect",details=>{if(details.url!==OVERLAY_URL)details.preventDefault();});
  contents.on("will-attach-webview",event=>event.preventDefault());
  contents.on("render-process-gone",()=>{ready=false;failed=true;hide();onFailure();});
  contents.on("did-fail-load",(_event,code,_description,_url,main)=>{if(main&&code!==-3){ready=false;failed=true;hide();onFailure();}});
  overlay.once("closed",()=>{overlay=null;ready=false;last=null;});
  void overlay.loadURL(OVERLAY_URL).then(()=>{ready=true;display();}).catch(()=>{ready=false;failed=true;hide();onFailure();});
 };
 try{start();}catch(error){failed=true;try{hide();if(overlay&&!overlay.isDestroyed())overlay.destroy();}catch{}throw error;}
 return {show(data){if(failed||!overlay||overlay.isDestroyed())throw Error("native-drag-overlay-unavailable");clearTimeout(timer);last={...data,phase:"drag"};display();},
  finish(animate){if(!animate||!last||!ready){hide();return;}last={...last,indicator:null,phase:"return"};display();timer=setTimeout(hide,190);},
  hide,destroy(){hide();if(overlay&&!overlay.isDestroyed())overlay.destroy();}};
}
module.exports={createNativeTabOverlay,allowed,OVERLAY_URL};
