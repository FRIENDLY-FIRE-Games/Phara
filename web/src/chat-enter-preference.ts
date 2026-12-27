import type {Session} from "./messenger/model.js";
export type ChatPreferenceIdentity=Pick<Session,"accountId"|"serverScope">;
const scopePattern=/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/;
const changed="phara-chat-enter-preference";
// Keep the existing, verified server-scope/account key. Browser/native storage
// partitions also isolate the exact server origin; no preference leaves device.
export function enterPreferenceKey(identity?:ChatPreferenceIdentity){return identity&&Number.isSafeInteger(identity.accountId)&&identity.accountId>0&&typeof identity.serverScope==="string"&&scopePattern.test(identity.serverScope)&&identity.serverScope!=="00000000-0000-0000-0000-000000000000"?`phara:messenger:enter:${identity.serverScope}:${identity.accountId}`:undefined;}
export function chatPreferenceIdentity(value:unknown,accountId:number):ChatPreferenceIdentity|undefined{
 if(!value||typeof value!=="object")return;const session=value as Session;
 if(session.accountId!==accountId||!Array.isArray(session.capabilities)||!session.capabilities.includes("durable-chat-v1")||!enterPreferenceKey(session))return;
 return {accountId:session.accountId,serverScope:session.serverScope};
}
export function readEnterPreference(storage:Pick<Storage,"getItem">,key:string){try{return storage.getItem(key)!=="false";}catch{return true;}}
export function currentEnterPreference(key:string){try{return readEnterPreference(localStorage,key);}catch{return true;}}
export function writeEnterPreference(key:string,value?:boolean){try{if(value===undefined)localStorage.removeItem(key);else localStorage.setItem(key,String(value));}catch{return false;}window.dispatchEvent(new CustomEvent(changed,{detail:key}));return true;}
export function observeEnterPreference(key:string,paint:(value:boolean)=>void){const update=()=>paint(currentEnterPreference(key));const storage=(e:StorageEvent)=>{try{if(e.storageArea===localStorage&&(e.key===key||e.key===null))update();}catch{}};const local=(e:Event)=>{if((e as CustomEvent).detail===key)update();};window.addEventListener("storage",storage);window.addEventListener(changed,local);update();return()=>{window.removeEventListener("storage",storage);window.removeEventListener(changed,local);};}
