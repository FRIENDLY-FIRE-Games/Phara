import {localAccountScope} from "./appearance-model.js";
export const defaultNativeTabWidth=120;
export const validNativeTabWidth=(value:unknown):value is number=>Number.isSafeInteger(value)&&Number(value)>=100&&Number(value)<=240;
export function nativeTabWidthKey(origin:string,accountId?:number){const scope=localAccountScope(origin,accountId);return scope?`phara:appearance-native-tab-width:v1:${scope}`:undefined;}
export function readNativeTabWidth(storage:Pick<Storage,"getItem">,key:string){try{const raw=storage.getItem(key);if(raw&&/^\d{3}$/.test(raw)&&validNativeTabWidth(Number(raw)))return Number(raw);}catch{}return defaultNativeTabWidth;}
