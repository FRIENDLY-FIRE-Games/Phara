import {sameShortcuts,exportPortableShortcuts} from "./device-shortcut-portable.js";
import {defaultShortcuts,matchesShortcut,parseStoredShortcuts,shortcutDisplay,shortcutStorageKey,validateShortcuts,type ShortcutAssignments,type ShortcutId} from "./device-shortcut-model.js";

let activeKey:string|undefined,assignments=defaultShortcuts();
const observers=new Set<()=>void>();
const publish=()=>observers.forEach(observer=>observer());
function read(key:string):ShortcutAssignments{try{return parseStoredShortcuts(localStorage.getItem(key));}catch{return defaultShortcuts();}}

// Only call after a verified account is known. LocalStorage is already
// scoped to the current exact origin / native server partition.
export function bindDeviceShortcuts(account?:number){const key=shortcutStorageKey(account);if(key===activeKey&&key)return;activeKey=key;assignments=key?read(key):defaultShortcuts();publish();}
export function currentDeviceShortcuts():ShortcutAssignments{return {...assignments};}
export function deviceShortcutsBound(){return !!activeKey;}
export function observeDeviceShortcuts(observer:()=>void){observers.add(observer);observer();return()=>{observers.delete(observer);};}
export function deviceShortcutLabel(id:ShortcutId){return shortcutDisplay(assignments[id],typeof navigator!=="undefined"&&/Mac|iPhone|iPad/.test(navigator.platform));}
export function deviceShortcutMatches(id:ShortcutId,event:KeyboardEvent){return matchesShortcut(assignments[id],event);}
export type ShortcutSaveError="unverified"|"invalid"|"conflict"|"storage"|"stale";
export function saveDeviceShortcut(id:ShortcutId,binding:string):ShortcutSaveError|undefined{
 if(!activeKey)return "unverified";
 // Merge against the latest local copy, not a stale setting from another tab.
 let candidate:ShortcutAssignments;try{candidate={...parseStoredShortcuts(localStorage.getItem(activeKey)),[id]:binding};}catch{return "storage";}
 const error=validateShortcuts(candidate);if(error)return error;
 try{localStorage.setItem(activeKey,JSON.stringify({version:1,values:candidate}));}catch{return "storage";}
 assignments=candidate;publish();
}
/** Reset just one registered binding through the same latest-state conflict guard. */
export function resetDeviceShortcut(id:ShortcutId):ShortcutSaveError|undefined{
 const defaults=defaultShortcuts();if(!Object.hasOwn(defaults,id))return "invalid";return saveDeviceShortcut(id,defaults[id]);
}
export function exportCurrentDeviceShortcuts(){if(!activeKey)return;try{return exportPortableShortcuts(parseStoredShortcuts(localStorage.getItem(activeKey)));}catch{return;}}
export function applyDeviceShortcuts(values:ShortcutAssignments,expected:ShortcutAssignments):ShortcutSaveError|undefined{
 if(!activeKey)return "unverified";const error=validateShortcuts(values);if(error)return error;
 try{const latest=parseStoredShortcuts(localStorage.getItem(activeKey));if(!sameShortcuts(latest,expected))return "stale";localStorage.setItem(activeKey,JSON.stringify({version:1,values}));}catch{return "storage";}
 assignments={...values};publish();
}
export function resetDeviceShortcuts():ShortcutSaveError|undefined{
 if(!activeKey)return "unverified";try{localStorage.removeItem(activeKey);}catch{return "storage";}
 assignments=defaultShortcuts();publish();
}
if(typeof window!=="undefined")window.addEventListener("storage",event=>{if(activeKey&&(event.key===activeKey||event.key===null)){assignments=read(activeKey);publish();}});

export function setupShortcutHint(button:HTMLElement,id:ShortcutId,title:string){
 return observeDeviceShortcuts(()=>{const label=deviceShortcutLabel(id);button.title=title+" · "+label;const kbd=button.querySelector("kbd");if(kbd)kbd.textContent=label;const binding=assignments[id].replace(/^Mod\+/,"");button.setAttribute("aria-keyshortcuts","Control+"+binding+" Meta+"+binding);});
}
