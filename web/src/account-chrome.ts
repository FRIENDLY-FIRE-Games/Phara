import {paintPersonAvatar,personLabel,type AccountProfile} from "./person.js";
export type AccountView="profile"|"account-settings"|"appearance"|"system-console";
export type Theme="dark"|"light"|"system";
const views=new Set<AccountView>(["profile","account-settings","appearance","system-console"]);
const uuid=(value:string|null)=>!!value&&/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i.test(value);
const one=(q:URLSearchParams,key:string)=>q.getAll(key).length===1?q.get(key):null;
export function accountView(search:string):AccountView|undefined {const value=one(new URLSearchParams(search),"accountView");return views.has(value as AccountView)?value as AccountView:undefined;}
export function hasMessengerReturn(search:string){const q=new URLSearchParams(search);return !!accountView(search)&&one(q,"returnService")==="messenger"&&(!q.has("returnChannel")||uuid(one(q,"returnChannel")));}
function nativeInstance(q:URLSearchParams,search:string,native:boolean){const tab=one(new URLSearchParams(search),"nativeInstance");if(native&&uuid(tab))q.set("nativeInstance",tab!);}
export function sharedAccountRoute(view:AccountView,search:string,native:boolean,channel?:string){const q=new URLSearchParams({accountView:view,returnService:"messenger"});if(uuid(channel??null))q.set("returnChannel",channel!);nativeInstance(q,search,native);return "/?"+q;}
export function sharedLauncherRoute(search:string,native:boolean){const q=new URLSearchParams({service:"launcher"});nativeInstance(q,search,native);return "/?"+q;}
export function messengerReturnRoute(search:string,native:boolean):string|undefined {if(!hasMessengerReturn(search))return;const q=new URLSearchParams(),channel=one(new URLSearchParams(search),"returnChannel");if(uuid(channel))q.set("channel",channel!);nativeInstance(q,search,native);return "/messenger/"+(q.size?"?"+q:"");}
export function writeAccountRoute(url:URL,view:string){if(views.has(view as AccountView)&&hasMessengerReturn(url.search)){url.searchParams.set("accountView",view);return;}for(const key of ["accountView","returnService","returnChannel"])url.searchParams.delete(key);}
export function setupAccountMenu(){
 const profile=document.querySelector<HTMLElement>("#header-profile")!,toggle=document.querySelector<HTMLButtonElement>("#profile-toggle")!,menu=document.querySelector<HTMLElement>("#profile-menu")!;
 function close(restoreFocus=false){if(menu.hidden)return;menu.hidden=true;toggle.setAttribute("aria-expanded","false");if(restoreFocus)toggle.focus();}
 toggle.addEventListener("click",()=>{if(!menu.hidden){close();return;}menu.hidden=false;toggle.setAttribute("aria-expanded","true");menu.querySelector<HTMLButtonElement>("button")?.focus();});
 document.addEventListener("click",event=>{if(event.target instanceof Node&&!profile.contains(event.target))close();});
 profile.addEventListener("focusout",event=>{if(event.relatedTarget instanceof Node&&!profile.contains(event.relatedTarget))close();});
 document.addEventListener("keydown",event=>{if(!event.defaultPrevented&&event.key==="Escape"&&!menu.hidden){event.preventDefault();close(true);}});
 return {close};
}
export function paintAccountHeader(email:string,profile?:AccountProfile){document.querySelector<HTMLElement>("#account-display-name")!.textContent=profile?personLabel(profile):email;document.querySelector<HTMLElement>("#account-handle")!.textContent=profile?"@"+profile.handle:"";document.querySelector<HTMLElement>("#account-email")!.textContent=email;const avatar=document.querySelector<HTMLElement>("#account-avatar")!;if(email)paintPersonAvatar(avatar,profile,email);else avatar.replaceChildren();}
export const themeKey=(email:string)=>`phara:appearance:${email.toLowerCase()}`;
export function isTheme(value:unknown):value is Theme{return value==="dark"||value==="light"||value==="system";}
export function accountTheme(email:string):Theme {try{const saved=localStorage.getItem(themeKey(email));if(isTheme(saved))return saved;}catch{}return "dark";}
export function applyAccountTheme(theme:Theme){document.documentElement.dataset.theme=theme==="system"?(window.matchMedia("(prefers-color-scheme: light)").matches?"light":"dark"):theme;}
export async function finishAccountSession(options:{canLeave():Promise<boolean>;prepareSessionEnd():Promise<boolean>;logout():Promise<unknown>;sessionEnded():void;onDenied():void}){if(!await options.canLeave())return false;if(!await options.prepareSessionEnd()){options.onDenied();return false;}await options.logout();options.sessionEnded();return true;}
