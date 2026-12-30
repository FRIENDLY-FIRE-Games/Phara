const {contextBridge,ipcRenderer}=require("electron");
if(process.isMainFrame&&location.href==="phara-shell://context/popup.html"){
 let token,listener;
 ipcRenderer.on("phara-context:model",(_event,packet)=>{token=packet?.token;if(listener)listener(packet?{kind:packet.kind,anchor:packet.anchor,model:packet.model}:null);});
 const send=(action,...args)=>token&&(action==="dismiss"||navigator.userActivation?.isActive===true)?ipcRenderer.invoke("phara-context:action",token,action,args):Promise.resolve(false);
 contextBridge.exposeInMainWorld("pharaContext",Object.freeze({onModel:fn=>{if(typeof fn==="function")listener=fn;},dismiss:()=>send("dismiss"),probe:address=>send("probe",address),add:(token,label)=>send("add",token,label),rename:(id,label)=>send("rename",id,label),selectServer:id=>send("select-server",id),remove:id=>send("remove",id),reload:()=>send("reload"),updates:()=>send("updates"),restoreCache:()=>send("restore-cache"),about:()=>send("about"),layoutMove:(id,placement)=>send("layout-move",id,placement),layoutSelect:id=>send("layout-select",id),layoutEarlier:()=>send("layout-earlier"),layoutLater:()=>send("layout-later"),layoutUndock:()=>send("layout-undock")}));
}
