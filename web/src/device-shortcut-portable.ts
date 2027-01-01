import {shortcutDefinitions,upgradeSearchShortcut,validateShortcuts,type ShortcutAssignments,type ShortcutError} from "./device-shortcut-model.js";
export const portableShortcutMax=2048;
export const sameShortcuts=(a:ShortcutAssignments,b:ShortcutAssignments)=>shortcutDefinitions.every(def=>a[def.id]===b[def.id]);
export function exportPortableShortcuts(values:ShortcutAssignments){if(validateShortcuts(values))return;return JSON.stringify({schemaVersion:1,values:Object.fromEntries(shortcutDefinitions.map(def=>[def.id,values[def.id]]))},null,2);}
export function parsePortableShortcuts(raw:string):{values:ShortcutAssignments}|{error:ShortcutError}{
 if(!raw||raw.length>portableShortcutMax)return {error:"invalid"};try{
  const parsed=JSON.parse(raw);if(!parsed||typeof parsed!=="object"||Array.isArray(parsed)||Object.keys(parsed).length!==2||parsed.schemaVersion!==1)return {error:"invalid"};
  const values=upgradeSearchShortcut(parsed.values);const error=validateShortcuts(values);if(error)return {error};
  // Allowed keys and bindings are fixed ASCII strings with no whitespace.
  // Comparing lexical form (ignoring JSON formatting) rejects duplicate keys,
  // escaped lookalike keys and noncanonical numeric versions before applying.
  if(raw.replace(/[\t\r\n ]/g,"")!==JSON.stringify(parsed))return {error:"invalid"};
  return {values:Object.fromEntries(shortcutDefinitions.map(def=>[def.id,(values as ShortcutAssignments)[def.id]])) as ShortcutAssignments};
 }catch{return {error:"invalid"};}
}
