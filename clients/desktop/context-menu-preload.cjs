const {contextBridge,ipcRenderer}=require("electron");
if(process.isMainFrame&&location.href==="phara-context://menu/context-menu.html")contextBridge.exposeInMainWorld("pharaContext",Object.freeze({
 onShown:callback=>{if(typeof callback==="function")ipcRenderer.on("phara-context:shown",(_event,value)=>callback(value));},
 action:(token,action,...args)=>ipcRenderer.invoke("phara-context:action",token,action,...args),
 dismiss:token=>ipcRenderer.invoke("phara-context:dismiss",token)
}));
