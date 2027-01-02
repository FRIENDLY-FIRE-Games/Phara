import type {Theme} from "./account-chrome.js";
export const defaultTheme:Theme="dark";
export function isTheme(value:unknown):value is Theme{return value==="dark"||value==="light"||value==="system";}
export function localAccountScope(origin:string,accountId?:number):string|undefined{
 if(!Number.isSafeInteger(accountId)||accountId!<=0)return;
 try{const parsed=new URL(origin);if(!["http:","https:"].includes(parsed.protocol)||parsed.origin!==origin)return;}catch{return;}
 return `${origin}:${accountId}`;
}
export function themeStorageKey(origin:string,accountId?:number):string|undefined{const scope=localAccountScope(origin,accountId);return scope?`phara:appearance:v2:${scope}`:undefined;}
export function motionStorageKey(origin:string,accountId?:number):string|undefined{const scope=localAccountScope(origin,accountId);return scope?`phara:appearance-motion:v1:${scope}`:undefined;}
export function readReducedMotion(storage:Pick<Storage,"getItem">,key:string){try{return storage.getItem(key)==="reduced";}catch{return false;}}
export const effectiveReducedMotion=(local:boolean,system:boolean)=>local||system;
export type ContentTextSize="normal"|"large"|"extra-large";
export const defaultContentTextSize:ContentTextSize="normal";
export const isContentTextSize=(value:unknown):value is ContentTextSize=>value==="normal"||value==="large"||value==="extra-large";
export function contentTextStorageKey(origin:string,accountId?:number):string|undefined{const scope=localAccountScope(origin,accountId);return scope?`phara:appearance-content-size:v1:${scope}`:undefined;}
export function readContentTextSize(storage:Pick<Storage,"getItem">,key:string):ContentTextSize{try{const value=storage.getItem(key);if(isContentTextSize(value))return value;}catch{}return defaultContentTextSize;}
export function readTheme(storage:Pick<Storage,"getItem">,key:string):Theme{
 try{const value=storage.getItem(key);if(isTheme(value))return value;}catch{}return defaultTheme;
}
export function resolvedTheme(theme:Theme,light:boolean):"dark"|"light"{return theme==="system"?(light?"light":"dark"):theme;}

export type AccentColor="orange"|"blue"|"teal"|"violet"|"green"|"pink";
export const defaultAccentColor:AccentColor="orange";
export const isAccentColor=(value:unknown):value is AccentColor=>value==="orange"||value==="blue"||value==="teal"||value==="violet"||value==="green"||value==="pink";
export function accentStorageKey(origin:string,accountId?:number):string|undefined{const scope=localAccountScope(origin,accountId);return scope?`phara:appearance-accent:v1:${scope}`:undefined;}
export function readAccentColor(storage:Pick<Storage,"getItem">,key:string):AccentColor{try{const value=storage.getItem(key);if(isAccentColor(value))return value;}catch{}return defaultAccentColor;}

export type ListDensity="comfortable"|"compact";
export const defaultListDensity:ListDensity="comfortable";
export const isListDensity=(value:unknown):value is ListDensity=>value==="comfortable"||value==="compact";
export function densityStorageKey(origin:string,accountId?:number):string|undefined{const scope=localAccountScope(origin,accountId);return scope?`phara:appearance-density:v1:${scope}`:undefined;}
export function readListDensity(storage:Pick<Storage,"getItem">,key:string):ListDensity{try{const value=storage.getItem(key);if(isListDensity(value))return value;}catch{}return defaultListDensity;}
