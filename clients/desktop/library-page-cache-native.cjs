"use strict";
const {createLibraryPageGuestCapture,createLibraryPageCacheBroker,purgeLibraryPageProfile,profileHash}=require('./library-page-cache-broker.cjs');
const CHANNEL='phara:library-page-read';
function registerLibraryPageRead({enabled,ipcMain,guest,activeEntry,profile,epoch,validated,closing,privateRoot,existingRoot,safeStorage,fetcher}){
 if(enabled!==true)return false;
 let root;const active=new Map(),blocked=new Set();
 const cancel=entry=>{for(const [assigned,broker] of active)if(!entry||assigned===entry)broker.cancel();};
 // Host-only: root callers pass an existing verified server or its durable
 // retired-profile tombstone, never origin/profile arguments from IPC.
 const purge=server=>{
  if(server?.profileId==='legacy')return true;
  let key;try{key=profileHash(server);}catch{return false;}
  for(const [assigned,broker] of active)if(profileHash(assigned.server)===key)broker.cancel();
  blocked.add(key);
  try{const dir=existingRoot();if(dir!==undefined)purgeLibraryPageProfile(dir,server);blocked.delete(key);return true;}catch{return false;}
 };
 for(const [channel,lane] of [[CHANNEL,'selection'],['phara:library-tree-read','tree'],['phara:library-editable-read','editable'],['phara:board-page-read','board']])ipcMain.handle(channel,async (event,...args)=>{
  if(args.length)return undefined;
  let entry,broker;
  try{
   entry=guest(event);if(active.has(entry)||closing()||entry!==activeEntry())return undefined;
   const capture=createLibraryPageGuestCapture({event,guest,activeEntry,profile,epoch,validated,closing,lane});capture();
   if(blocked.has(profileHash(entry.server))&&!purge(entry.server))return undefined;
   root??=privateRoot();
   broker=createLibraryPageCacheBroker({privateRoot:root,safeStorage,capture,fetcher,onSessionDenied:()=>purge(entry.server)});
   active.set(entry,broker);return await broker.read();
  }catch{return undefined;}finally{if(broker&&active.get(entry)===broker)active.delete(entry);}
 });
 return Object.freeze({cancel,purge});
}
module.exports={registerLibraryPageRead};
