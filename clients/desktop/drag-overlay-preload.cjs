const {contextBridge,ipcRenderer}=require("electron");
if(process.isMainFrame&&location.href==="phara-shell://app/drag-overlay.html"){
 contextBridge.exposeInMainWorld("pharaDragDisplay",Object.freeze({
  onPreview:handler=>{if(typeof handler==="function")ipcRenderer.on("phara-drag:preview",(_event,value)=>handler(value));}
 }));
}
