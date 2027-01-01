const path=require("node:path"),fs=require("node:fs/promises"),{randomUUID}=require("node:crypto");
const {trustedFrame}=require("./ipc-security.cjs");
const URL_EXACT="phara-context://menu/context-menu.html";
const ASSETS=new Map([["/context-menu.html","text/html; charset=utf-8"],["/context-menu.js","text/javascript; charset=utf-8"],["/context-menu.css","text/css; charset=utf-8"],["/shell.css","text/css; charset=utf-8"]]);
function allowed(raw){try{const u=new URL(raw);return u.protocol==="phara-context:"&&u.host==="menu"&&!u.username&&!u.password&&!u.search&&!u.hash&&ASSETS.has(u.pathname);}catch{return false;}}
function validAnchor(kind,a,width,header){return ["app","servers"].includes(kind)&&a&&Object.keys(a).sort().join(",")==="bottom,left,right,top"&&Object.values(a).every(Number.isFinite)&&a.left>=0&&a.right>a.left&&a.right<=width&&a.top>=0&&a.bottom<=header&&a.bottom>a.top&&a.right<=Math.min(width,250);}
function createContextMenu({WebContentsView,session,parent,root,header,onDismiss,onFailure}){
 const ses=session.fromPartition("phara-native-context-menu");ses.setPermissionRequestHandler((_w,_p,done)=>done(false));ses.setPermissionCheckHandler(()=>false);ses.setDevicePermissionHandler?.(()=>false);
 ses.webRequest.onBeforeRequest({urls:["<all_urls>"]},(d,done)=>done({cancel:!allowed(d.url)}));
 ses.protocol.handle("phara-context",async request=>{if(request.method!=="GET"||!allowed(request.url))return new Response("Not found",{status:404});const u=new URL(request.url);return new Response(await fs.readFile(path.join(root,path.basename(u.pathname))),{headers:{"Content-Type":ASSETS.get(u.pathname),"Content-Security-Policy":"default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'none'; base-uri 'none'; frame-src 'none'; form-action 'none'; frame-ancestors 'none'","X-Content-Type-Options":"nosniff"}});});
 const view=new WebContentsView({webPreferences:{preload:path.join(root,"context-menu-preload.cjs"),session:ses,sandbox:true,contextIsolation:true,nodeIntegration:false,nodeIntegrationInSubFrames:false,webSecurity:true,allowRunningInsecureContent:false,webviewTag:false,backgroundThrottling:false}});
 view.setBackgroundColor("#00000000");view.setVisible(false);const c=view.webContents;let current=null,ready=false,failed=false,attached=false;
 function hide(restore=true){const old=current;current=null;view.setVisible(false);if(old&&!parent.isDestroyed()){if(attached){parent.contentView.removeChildView(view);attached=false;}if(!c.isDestroyed())c.send("phara-context:shown",null);onDismiss(old.kind,restore);}}
 function fail(){failed=true;ready=false;hide();onFailure();}
 c.setWindowOpenHandler(()=>({action:"deny"}));c.on("will-frame-navigate",d=>{if(d.url!==URL_EXACT)d.preventDefault();});c.on("will-redirect",d=>{if(d.url!==URL_EXACT)d.preventDefault();});c.on("will-attach-webview",e=>e.preventDefault());c.on("render-process-gone",fail);
 c.on("did-fail-load",(_e,code,_d,_u,main)=>{if(main&&code!==-3)fail();});
 c.on("before-input-event",(e,input)=>{if(current&&input.type==="keyDown"&&input.key==="Escape"){e.preventDefault();hide();}});
 const loaded=c.loadURL(URL_EXACT).then(()=>{ready=true;},()=>{fail();});
 return {get opened(){return Boolean(current);},get scope(){return current?.scope;},get kind(){return current?.kind;},
  async open(kind,anchor,snapshot,scope,stillCurrent){const [width,height]=parent.getContentSize();if(failed||!validAnchor(kind,anchor,width,header)||current)throw Error("context-menu-unavailable");
   const record={kind,scope,token:randomUUID()};current=record;await loaded;if(current!==record||failed||!ready||!stillCurrent()||parent.isDestroyed()||parent.isMinimized()){if(current===record)hide();throw Error("context-menu-unavailable");}
   const size=parent.getContentSize();if(size[0]!==width||size[1]!==height){hide();throw Error("context-menu-unavailable");}view.setBounds({x:0,y:header,width,height:height-header});parent.contentView.addChildView(view);attached=true;c.send("phara-context:shown",{kind,anchor,snapshot,token:record.token});view.setVisible(true);c.focus();},
  verify(event,token){if(!current||!view.getVisible()||token!==current.token||!trustedFrame(event,c,u=>u===URL_EXACT))throw Error("untrusted-context-menu");return current.kind;},
  hide,destroy(){hide(false);if(!c.isDestroyed())c.close();}};
}
module.exports={createContextMenu,allowed,validAnchor,URL_EXACT};
