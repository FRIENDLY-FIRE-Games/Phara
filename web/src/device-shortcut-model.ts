import rawDefinitions from "./device-shortcut-definitions.json";

export type ShortcutId="shortcuts.workspace.search"|"shortcuts.messenger.search"|"shortcuts.document.link"|"shortcuts.document.child-page";
export type ShortcutDefinition={id:ShortcutId;context:string;title:string;description:string;default:string;choices:readonly string[]};
export type ShortcutAssignments=Record<ShortcutId,string>;
export const shortcutDefinitions:readonly ShortcutDefinition[]=rawDefinitions as ShortcutDefinition[];

export const defaultShortcuts=():ShortcutAssignments=>Object.fromEntries(shortcutDefinitions.map(def=>[def.id,def.default])) as ShortcutAssignments;
export const shortcutStorageKey=(account:unknown)=>typeof account==="number"&&Number.isSafeInteger(account)&&account>0?"phara:device-shortcuts:v1:"+account:undefined;
const object=(value:unknown):value is Record<string,unknown>=>!!value&&typeof value==="object"&&!Array.isArray(value);
export type ShortcutError="invalid"|"conflict";
export function validateShortcuts(value:unknown):ShortcutError|undefined{
 if(!object(value)||Object.keys(value).length!==shortcutDefinitions.length)return "invalid";
 const seen=new Set<string>();
 for(const def of shortcutDefinitions){const binding=value[def.id];if(typeof binding!=="string"||!def.choices.includes(binding))return "invalid";const key=def.context+"\0"+binding;if(seen.has(key))return "conflict";seen.add(key);}
}
// The old workspace default was persisted alongside other customized commands.
// Move only that obsolete search chord; preserve all other valid bindings.
export function upgradeSearchShortcut(value:unknown):unknown{
 return object(value)&&value["shortcuts.workspace.search"]==="Mod+K"?{...value,"shortcuts.workspace.search":"Mod+F"}:value;
}
export function parseStoredShortcuts(raw:string|null):ShortcutAssignments{
 if(raw&&raw.length<=2048)try{const data:unknown=JSON.parse(raw);if(object(data)&&Object.keys(data).length===2&&data.version===1){const values=upgradeSearchShortcut(data.values);if(!validateShortcuts(values))return {...values as ShortcutAssignments};}}catch{}
 return defaultShortcuts();
}
export function shortcutDisplay(binding:string,mac=false):string{return binding.replace(/^Mod\+/,mac?"⌘+":"Ctrl+");}
type KeyEvent={key:string;code?:string;ctrlKey:boolean;metaKey:boolean;shiftKey:boolean;altKey:boolean;isComposing?:boolean;repeat?:boolean;getModifierState?:(name:string)=>boolean};
export function matchesShortcut(binding:string,event:KeyEvent):boolean{
 if(event.isComposing||event.repeat||["Process","Dead","Unidentified"].includes(event.key)||event.getModifierState?.("AltGraph")||event.ctrlKey===event.metaKey)return false;
 const parts=binding.split("+"),key=parts.at(-1),latin=event.key.toUpperCase();
 // Respect Latin layouts; allow physical Latin letter positions while a
 // non-Latin layout is active, without intercepting text composition.
 const pressed=/^[A-Z]$/.test(latin)?latin:/^\p{L}$/u.test(event.key)&&/^Key[A-Z]$/.test(event.code??"")?event.code!.slice(3):"";
 return parts[0]==="Mod"&&key===pressed&&event.altKey===parts.includes("Alt")&&event.shiftKey===parts.includes("Shift");
}
