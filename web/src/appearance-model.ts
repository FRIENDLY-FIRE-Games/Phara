import type {Theme} from "./account-chrome.js";
export const defaultTheme:Theme="dark";
export function isTheme(value:unknown):value is Theme{return value==="dark"||value==="light"||value==="system";}
export function themeStorageKey(origin:string,accountId?:number):string|undefined{
 if(!Number.isSafeInteger(accountId)||accountId!<=0)return;
 try{const parsed=new URL(origin);if(!["http:","https:"].includes(parsed.protocol)||parsed.origin!==origin)return;}catch{return;}
 return `phara:appearance:v2:${origin}:${accountId}`;
}
export function readTheme(storage:Pick<Storage,"getItem">,key:string):Theme{
 try{const value=storage.getItem(key);if(isTheme(value))return value;}catch{}return defaultTheme;
}
export function resolvedTheme(theme:Theme,light:boolean):"dark"|"light"{return theme==="system"?(light?"light":"dark"):theme;}
