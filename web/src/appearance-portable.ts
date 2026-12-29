import {accentStorageKey,contentTextStorageKey,densityStorageKey,defaultTheme,defaultContentTextSize,defaultAccentColor,defaultListDensity,isAccentColor,isContentTextSize,isListDensity,isTheme,localAccountScope,motionStorageKey,themeStorageKey,type AccentColor,type ContentTextSize,type ListDensity} from "./appearance-model.js";
import type {Theme} from "./account-chrome.js";
export type PortableAppearance={theme:Theme;reducedMotion:boolean;contentTextSize:ContentTextSize;accentColor:AccentColor;listDensity:ListDensity};
export const appearanceFields=["theme","reducedMotion","contentTextSize","accentColor","listDensity"] as const;
export type AppearanceField=typeof appearanceFields[number];
export const portableAppearanceMax=1024;
type Value=PortableAppearance[AppearanceField];
type Raw=string|null;
type Snapshot={values:PortableAppearance;raw:Record<AppearanceField,Raw>};
type StorageReader=Pick<Storage,"getItem">;
type StorageWriter=Pick<Storage,"getItem"|"setItem"|"removeItem">;
export type AppearanceApplyError="invalid"|"unverified"|"stale"|"storage";
const fieldKeys:Record<AppearanceField,(origin:string,accountId?:number)=>string|undefined>={theme:themeStorageKey,reducedMotion:motionStorageKey,contentTextSize:contentTextStorageKey,accentColor:accentStorageKey,listDensity:densityStorageKey};
const defaults:PortableAppearance={theme:defaultTheme,reducedMotion:false,contentTextSize:defaultContentTextSize,accentColor:defaultAccentColor,listDensity:defaultListDensity};
function validField(field:AppearanceField,value:unknown):value is Value{
 switch(field){case "theme":return isTheme(value);case "reducedMotion":return typeof value==="boolean";case "contentTextSize":return isContentTextSize(value);case "accentColor":return isAccentColor(value);case "listDensity":return isListDensity(value);}
}
function decode(field:AppearanceField,raw:Raw):Value|undefined{
 if(raw===null)return defaults[field];
 if(field==="reducedMotion")return raw==="reduced"?true:undefined;
 return validField(field,raw)?raw:undefined;
}
function encode(field:AppearanceField,value:Value):Raw{
 if(value===defaults[field])return null;
 return field==="reducedMotion"?"reduced":String(value);
}
function exactValues(value:unknown):value is PortableAppearance{
 if(!value||typeof value!=="object"||Array.isArray(value)||Object.keys(value).length!==appearanceFields.length)return false;
 return appearanceFields.every(field=>Object.hasOwn(value,field)&&validField(field,(value as Record<string,unknown>)[field]));
}
export function exportPortableAppearance(values:PortableAppearance){
 if(!exactValues(values))return;
 return JSON.stringify({schemaVersion:1,values:Object.fromEntries(appearanceFields.map(field=>[field,values[field]]))},null,2);
}
export function parsePortableAppearance(raw:string):PortableAppearance|undefined{
 if(!raw||raw.length>portableAppearanceMax)return;
 try{const parsed=JSON.parse(raw);
  if(!parsed||typeof parsed!=="object"||Array.isArray(parsed)||Object.keys(parsed).length!==2||parsed.schemaVersion!==1||!exactValues(parsed.values))return;
  // All allowed tokens are fixed ASCII without whitespace. Reject duplicate
  // members, escaped lookalike keys and noncanonical numeric versions.
  if(raw.replace(/[\t\r\n ]/g,"")!==JSON.stringify(parsed))return;
  return Object.fromEntries(appearanceFields.map(field=>[field,parsed.values[field]])) as PortableAppearance;
 }catch{return;}
}
export function readStoredAppearance(storage:StorageReader,origin:string,accountId?:number):Snapshot|undefined{
 if(!localAccountScope(origin,accountId))return;
 try{const values:Partial<Record<AppearanceField,Value>>={},raw:Partial<Snapshot["raw"]>={};
  for(const field of appearanceFields){const key=fieldKeys[field](origin,accountId)!;const stored=storage.getItem(key),value=decode(field,stored);if(value===undefined)return;raw[field]=stored;values[field]=value;}
  if(exactValues(values))return{values,raw:raw as Snapshot["raw"]};
 }catch{return;}
}
// One explicit row, one existing localStorage key. Compare the exact raw
// preview value just before writing. There is deliberately no multi-key
// transaction or rollback claim; independent cross-tab writes can race.
export function applyAppearanceField(storage:StorageWriter,origin:string,accountId:number|undefined,field:AppearanceField,value:unknown,expected:Raw):AppearanceApplyError|undefined{
 if(!appearanceFields.includes(field)||!validField(field,value)||decode(field,expected)===undefined)return "invalid";
 const key=fieldKeys[field](origin,accountId);if(!key)return "unverified";
 try{if(storage.getItem(key)!==expected)return "stale";const next=encode(field,value);if(next===null)storage.removeItem(key);else storage.setItem(key,next);}catch{return "storage";}
}

// An explicit section reset removes only its five current-account keys, even
// corrupted values. Independent writes are not a transaction; report each
// verified removal and leave failed fields untouched by the UI controller.
export function resetStoredAppearance(storage:Pick<Storage,"getItem"|"removeItem">,origin:string,accountId?:number){
 if(!localAccountScope(origin,accountId))return;
 const result:Record<AppearanceField,boolean>={} as Record<AppearanceField,boolean>;
 for(const field of appearanceFields){const key=fieldKeys[field](origin,accountId)!;try{storage.removeItem(key);result[field]=storage.getItem(key)===null;}catch{result[field]=false;}}
 return result;
}
