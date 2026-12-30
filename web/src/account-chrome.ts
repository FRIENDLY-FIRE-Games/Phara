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
 const toggle=document.querySelector<HTMLButtonElement>("#profile-toggle")!,menu=document.querySelector<HTMLDialogElement>("#profile-menu")!;
 function closed(){menu.hidden=true;delete menu.dataset.keepGutter;toggle.setAttribute("aria-expanded","false");}
 function close(restoreFocus=false){if(!menu.open)return;menu.close();closed();if(restoreFocus&&toggle.getClientRects().length)toggle.focus({preventScroll:true});}
 function position(){if(!menu.open)return;if(!toggle.getClientRects().length){close();return;}const anchor=toggle.getBoundingClientRect(),box=menu.getBoundingClientRect(),edge=8;menu.style.left=Math.max(edge,Math.min(anchor.right-box.width,innerWidth-box.width-edge))+"px";menu.style.top=Math.max(edge,Math.min(anchor.bottom+edge,innerHeight-box.height-edge))+"px";}
 function outside(event:MouseEvent){const box=menu.getBoundingClientRect();return event.target===menu&&(event.clientX<box.left||event.clientX>=box.right||event.clientY<box.top||event.clientY>=box.bottom);}
 toggle.addEventListener("click",()=>{if(menu.open){close(true);return;}if(document.querySelector("dialog[open]"))return;if(innerWidth>document.documentElement.clientWidth)menu.dataset.keepGutter="true";menu.hidden=false;try{menu.showModal();}catch{closed();return;}toggle.setAttribute("aria-expanded","true");position();menu.querySelector<HTMLButtonElement>("button:not([disabled])")?.focus({preventScroll:true});});
 menu.addEventListener("cancel",event=>{event.preventDefault();close(true);});
 menu.addEventListener("close",()=>{if(!menu.open)closed();});
 // Explicit account actions must remove the context layer before their existing leave/confirmation flow.
 menu.addEventListener("click",event=>{if(event.target instanceof Element&&event.target.closest("#switch-account,#logout"))close();},true);
 menu.addEventListener("click",event=>{if(outside(event)){event.preventDefault();event.stopPropagation();close(true);}});
 menu.addEventListener("pointerdown",event=>{if(outside(event))event.stopPropagation();});
 menu.addEventListener("pointerup",event=>{if(outside(event))event.stopPropagation();});
 menu.addEventListener("wheel",event=>{if(outside(event)){event.preventDefault();event.stopPropagation();}},{passive:false});
 menu.addEventListener("touchmove",event=>{if(event.target!==menu)return;const box=menu.getBoundingClientRect(),touch=event.touches[0];if(touch&&(touch.clientX<box.left||touch.clientX>=box.right||touch.clientY<box.top||touch.clientY>=box.bottom)){event.preventDefault();event.stopPropagation();}},{passive:false});
 menu.addEventListener("keydown",event=>{event.stopPropagation();if(event.key==="Escape"){event.preventDefault();close(true);}});
 window.addEventListener("resize",position);window.addEventListener("scroll",position,true);window.addEventListener("pagehide",()=>close());
 const visibility=new MutationObserver(()=>{if(menu.open&&!toggle.getClientRects().length)close();});for(let node:HTMLElement|null=toggle;node;node=node.parentElement)visibility.observe(node,{attributes:true,attributeFilter:["hidden"]});
 return {close};
}
export function paintAccountHeader(email:string,profile?:AccountProfile){document.querySelector<HTMLElement>("#account-display-name")!.textContent=profile?personLabel(profile):email;document.querySelector<HTMLElement>("#account-handle")!.textContent=profile?"@"+profile.handle:"";document.querySelector<HTMLElement>("#account-email")!.textContent=email;for(const avatar of document.querySelectorAll<HTMLElement>("#account-avatar,#account-menu-avatar")){if(email)paintPersonAvatar(avatar,profile,email);else avatar.replaceChildren();}}
export async function finishAccountSession(options:{canLeave():Promise<boolean>;prepareSessionEnd():Promise<boolean>;logout():Promise<unknown>;sessionEnded():void;onDenied():void}){if(!await options.canLeave())return false;if(!await options.prepareSessionEnd()){options.onDenied();return false;}await options.logout();options.sessionEnded();return true;}
