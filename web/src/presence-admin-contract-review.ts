import type {OwnPresenceIdentity} from "./own-presence-menu-review.js";
export type CatalogueRow={id:string;name:string;emoji:string;enabled:boolean;version:number};
export type CatalogueIntent={id:string;expectedCatalogue:number;expectedTemplate:number;name:string;emoji:string;enabled:boolean};
export const obj=(x:unknown):x is Record<string,unknown>=>!!x&&typeof x==="object"&&!Array.isArray(x);
export const exact=(x:Record<string,unknown>,keys:string[])=>Object.keys(x).length===keys.length&&keys.every(k=>Object.hasOwn(x,k));
export const positive=(x:unknown):x is number=>typeof x==="number"&&Number.isSafeInteger(x)&&x>0;
const uuid=(x:unknown):x is string=>typeof x==="string"&&/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(x)&&x!=="00000000-0000-0000-0000-000000000000";
export const nameOK=(x:unknown):x is string=>typeof x==="string"&&x.trim()===x&&[...x].length>=1&&[...x].length<=40&&!/[\p{Cc}\p{Cf}<>]/u.test(x);
export const emojiOK=(x:unknown):x is string=>typeof x==="string"&&!!x&&new TextEncoder().encode(x).length<=128;
export function parsePresenceCatalogueAdminReview(raw:unknown,owner:OwnPresenceIdentity){
 if(!obj(raw)||!exact(raw,["serverScope","accountId","version","templates"])||raw.serverScope!==owner.serverScope||raw.accountId!==owner.accountId||!positive(raw.version)||!Array.isArray(raw.templates)||raw.templates.length>64)throw Error("catalogue-unavailable");
 const seen=new Set<string>(),templates:CatalogueRow[]=[];for(const x of raw.templates){if(!obj(x)||!exact(x,["id","name","emoji","enabled","version"])||!uuid(x.id)||seen.has(x.id)||!nameOK(x.name)||!emojiOK(x.emoji)||typeof x.enabled!=="boolean"||!positive(x.version))throw Error("catalogue-unavailable");seen.add(x.id);templates.push({id:x.id,name:x.name,emoji:x.emoji,enabled:x.enabled,version:x.version});}return {version:raw.version,templates};
}
export function parseCataloguePreparedReview(raw:unknown,intent:CatalogueIntent){if(!obj(raw)||!exact(raw,["handle","expiresAt","intent"])||typeof raw.handle!=="string"||!/^[A-Za-z0-9_-]{43}$/.test(raw.handle)||typeof raw.expiresAt!=="string"||!Number.isFinite(Date.parse(raw.expiresAt))||!obj(raw.intent)||!exact(raw.intent,["id","expectedCatalogue","expectedTemplate","name","emoji","enabled"])||!uuid(raw.intent.id)||intent.id!==""&&raw.intent.id!==intent.id||raw.intent.expectedCatalogue!==intent.expectedCatalogue||raw.intent.expectedTemplate!==intent.expectedTemplate||raw.intent.name!==intent.name||raw.intent.emoji!==intent.emoji||raw.intent.enabled!==intent.enabled)throw Error("catalogue-unavailable");return {handle:raw.handle,intent:{...intent,id:raw.intent.id}};}
