const {contextBridge,ipcRenderer}=require("electron");
if(process.isMainFrame&&location.href==="phara-shell://capture/picker.html"){
 let signalHandler,stopHandler;
 ipcRenderer.on("phara-capture:signal",(_event,message)=>{try{signalHandler?.(message)}catch{}});
 ipcRenderer.on("phara-capture:stop",()=>{try{stopHandler?.()}catch{}});
 contextBridge.exposeInMainWorld("pharaCapture",Object.freeze({
  choices:()=>ipcRenderer.invoke("phara-capture:choices"),
  choose:key=>typeof key==="string"&&key.length<=40&&navigator.userActivation?.isActive===true?ipcRenderer.invoke("phara-capture:choose",key):Promise.resolve(false),
  signal:message=>ipcRenderer.send("phara-capture:signal",message),
  connected:()=>ipcRenderer.send("phara-capture:connected"),
  ended:()=>ipcRenderer.send("phara-capture:ended"),
  onSignal:handler=>{if(typeof handler==="function")signalHandler=handler;},
  onStop:handler=>{if(typeof handler==="function")stopHandler=handler;}
 }));
}
