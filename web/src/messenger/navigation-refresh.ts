import {MessengerError} from "./api.js";
import {validChannelAuthority,type Channel,type Preferences,type Session} from "./model.js";
export type AuthorizedNavigation<T>={identity:Session;channels:Channel[];platform:T};
function authority(value:Session){
 if(!Number.isSafeInteger(value?.accountId)||value.accountId<=0||typeof value.serverScope!=="string"||!value.serverScope||typeof value.platformAdmin!=="boolean"||!Array.isArray(value.capabilities)||value.capabilities.some(c=>typeof c!=="string"))throw new MessengerError(401,"messenger-session");
 return JSON.stringify([value.serverScope,value.accountId,value.platformAdmin,[...new Set(value.capabilities)].sort()]);
}
function memberList(list:Channel[]):Channel[]{
 if(!Array.isArray(list)||list.length>1000)throw Error("messenger-channel-list");const ids=new Set<string>();
 for(const c of list){if(!c||typeof c.id!=="string"||!/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(c.id)||ids.has(c.id)||typeof c.member!=="boolean"||!validChannelAuthority(c))throw Error("messenger-channel-list");ids.add(c.id);}
 return list.filter(c=>c.member===true);
}
function transientPreferenceFailure(error:unknown){return error instanceof MessengerError?error.status===429||error.status>=500:error instanceof TypeError||error instanceof DOMException&&error.name==="TimeoutError";}
export function sameNavigationContent(a:readonly Channel[],ap:Preferences,b:readonly Channel[],bp:Preferences){return JSON.stringify(a)===JSON.stringify(b)&&JSON.stringify(ap.categories)===JSON.stringify(bp.categories)&&JSON.stringify(ap.directOrder)===JSON.stringify(bp.directOrder);}
/** Actual app orchestration. Warm reuse only after fresh same-authority session and member list. */
export async function refreshMessengerNavigation<T>(o:{
 previous?:Session;warm:boolean;signal:AbortSignal;active:()=>boolean;
 session:()=>Promise<Session>;channels:()=>Promise<Channel[]>;platform:(identity:Session)=>Promise<T>;preferences:()=>Promise<Preferences>;
 onAuthorityChanged:()=>void;onCold:(value:AuthorizedNavigation<T>,preferences:Preferences)=>void;
 onWarmAuthorized:(value:AuthorizedNavigation<T>)=>void;onWarmPreferences:(preferences:Preferences)=>void;onWarmPreferenceFailure:()=>void;
}){
 const active=()=>!o.signal.aborted&&o.active();if(!active())return;
 const identity=await o.session();if(!active())return;const current=authority(identity);
 if(o.previous&&authority(o.previous)!==current){o.onAuthorityChanged();return;}
 if(!o.previous||!o.warm){
  const [list,preferences,platform]=await Promise.all([o.channels(),o.preferences(),o.platform(identity)]);if(active())o.onCold({identity,channels:memberList(list),platform},preferences);return;
 }
 // Membership removal must take effect before slower/non-authoritative navigation preferences.
 const [list,platform]=await Promise.all([o.channels(),o.platform(identity)]);if(!active())return;
 o.onWarmAuthorized({identity,channels:memberList(list),platform});if(!active())return;
 let preferences:Preferences;try{preferences=await o.preferences();}catch(error){if(!active())return;if(transientPreferenceFailure(error)){o.onWarmPreferenceFailure();return;}throw error;}
 if(active())o.onWarmPreferences(preferences);
}
