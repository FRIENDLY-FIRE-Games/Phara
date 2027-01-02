"use strict";
const {createPersonalPageBroker,capturePersonalPage,purgePersonalPage}=require("./workspace-personal-page-cache-broker.cjs"),{profileHash}=require("./task-page-cache-broker.cjs");
function registerPersonalPageRead({enabled,ipcMain,guest,activeEntry,profile,epoch,validated,closing,privateRoot,existingRoot,safeStorage,fetcher}){
 if(enabled!==true)return false;const active=new Map(),blocked=new Set();let root;
 const cancel=entry=>{for(const [{entry:e},b] of active)if(!entry||e===entry)b.cancel();};
 const purge=server=>{if(server?.profileId==="legacy")return true;let k;try{k=profileHash(server);}catch{return false;}blocked.add(k);for(const [{entry:e},b] of active)if(profileHash(e.server)===k)b.cancel();try{const d=existingRoot();if(d!==undefined)purgePersonalPage(d,server);blocked.delete(k);return true;}catch{return false;}};
 for(const [channel,lane] of [["phara:personal-navigation-read","navigation"],["phara:personal-inbox-read","inbox"],["phara:personal-unread-inbox-read","unread"]])ipcMain.handle(channel,async(event,...args)=>{if(args.length)return;let e,b,key;try{e=guest(event);if([...active.keys()].some(k=>k.entry===e&&k.lane===lane)||closing()||e!==activeEntry())return;const capture=capturePersonalPage({event,guest,activeEntry,profile,epoch,validated,closing,lane});capture();if(blocked.has(profileHash(e.server))&&!purge(e.server))return;root??=privateRoot();b=createPersonalPageBroker({privateRoot:root,safeStorage,capture,fetcher,onSessionDenied:()=>purge(e.server)});key={entry:e,lane};active.set(key,b);return await b.read();}catch{return undefined;}finally{if(key&&active.get(key)===b)active.delete(key);}});
 return Object.freeze({cancel,purge});
}
module.exports={registerPersonalPageRead};
