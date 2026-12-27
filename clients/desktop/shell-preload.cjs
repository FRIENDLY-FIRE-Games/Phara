const {contextBridge,ipcRenderer}=require("electron");
if(process.isMainFrame&&location.href==="phara-shell://app/shell.html"){
  contextBridge.exposeInMainWorld("pharaDesktop",Object.freeze({
    getState:()=>ipcRenderer.invoke("phara-shell:state"),
    onState:handler=>{if(typeof handler==="function")ipcRenderer.on("phara-shell:changed",(_event,state)=>handler(state));},
    probe:address=>ipcRenderer.invoke("phara-shell:probe",address),
    addServer:(token,label)=>ipcRenderer.invoke("phara-shell:add",token,label),
    selectServer:id=>ipcRenderer.invoke("phara-shell:select-server",id),
    renameServer:(id,label)=>ipcRenderer.invoke("phara-shell:rename",id,label),
    removeServer:id=>ipcRenderer.invoke("phara-shell:remove",id),
    selectTab:(server,tab)=>ipcRenderer.invoke("phara-shell:select-tab",server,tab),
    addTab:server=>ipcRenderer.invoke("phara-shell:add-tab",server),
    closeTab:(server,tab)=>ipcRenderer.invoke("phara-shell:close-tab",server,tab),
    reload:()=>ipcRenderer.invoke("phara-shell:reload"),
    checkUpdates:()=>ipcRenderer.invoke("phara-shell:updates"),
    restoreCache:()=>ipcRenderer.invoke("phara-shell:restore-cache"),
    about:()=>ipcRenderer.invoke("phara-shell:about"),
    setPanelOpen:open=>ipcRenderer.invoke("phara-shell:panel",open),
    setDrag:(value,token,splitId)=>ipcRenderer.invoke("phara-shell:drag",value,token,splitId),
    previewSplit:(token,ratio)=>ipcRenderer.invoke("phara-shell:preview-split",token,ratio),
    moveTab:(server,tab,target,placement,index)=>ipcRenderer.invoke("phara-shell:move-tab",server,tab,target,placement,index),
    resizeSplit:(server,id,ratio)=>ipcRenderer.invoke("phara-shell:resize-split",server,id,ratio),
  }));
}
