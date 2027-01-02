"use strict";
const {createDiscussionPageBroker,captureDiscussionPage,purgeDiscussionPage}=require("./messenger-discussion-page-cache-broker.cjs"),{profileHash}=require("./task-page-cache-broker.cjs");
function registerDiscussionPageRead({enabled,ipcMain,guest,activeEntry,profile,epoch,validated,closing,privateRoot,existingRoot,safeStorage,fetcher}){
 if(enabled!==true)return false;const active=new Map(),blocked=new Set();let root;
 const cancel=entry=>{for(const [e,b] of active)if(!entry||e===entry)b.cancel();};
 const purge=server=>{if(server?.profileId==="legacy")return true;let k;try{k=profileHash(server);}catch{return false;}blocked.add(k);for(const [e,b] of active)if(profileHash(e.server)===k)b.cancel();try{const d=existingRoot();if(d!==undefined)purgeDiscussionPage(d,server);blocked.delete(k);return true;}catch{return false;}};
 ipcMain.handle("phara:messenger-discussion-page-read",async(event,...args)=>{if(args.length!==1||typeof args[0]!=="boolean")return;let e,b;try{e=guest(event);if(active.has(e)||closing()||e!==activeEntry())return;const capture=captureDiscussionPage({event,guest,activeEntry,profile,epoch,validated,closing,unreadOnly:args[0]});capture();if(blocked.has(profileHash(e.server))&&!purge(e.server))return;root??=privateRoot();b=createDiscussionPageBroker({privateRoot:root,safeStorage,capture,fetcher,onSessionDenied:()=>purge(e.server)});active.set(e,b);return await b.read();}catch{return undefined;}finally{if(b&&active.get(e)===b)active.delete(e);}});
 return Object.freeze({cancel,purge});
}
module.exports={registerDiscussionPageRead};
