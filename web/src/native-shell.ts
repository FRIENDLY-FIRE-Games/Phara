import {validNativeTabWidth} from "./native-tab-width-model.js";
import { emojiImageURL,isCustomEmoji } from "./emoji-picker.js";
import { nativeSessionHeaders } from "./native-session.js";
import { launcherRequested, consoleRequested, calendarRequested, type ServiceSurface } from "./service-launcher.js";

// Optional, narrow bridge supplied by the sandboxed native shell. Plain browsers
// and older installed clients continue to run without this integration.
type NativeTabService=ServiceSurface|"messenger";
type TabContext = { signedIn: boolean; accountId?: number; service?: NativeTabService; spaceId?: number; title?: string; emoji?: string; emojiPNG?:string };
type ShellSpace = { id: number; name: string; emoji?: string };
type DesktopShell = {
  reportContext(context: TabContext): void | Promise<void>;
  refreshUnread?(): void;
  setPreferredTabWidth?(accountId:number,width:number):void;
  onPrepareLeave(handler: () => Promise<boolean>): void;
  prepareSessionEnd(): Promise<boolean>;
  sessionEnded(): void | Promise<void>;
  onSessionInvalidated(handler: () => void): void;
  onCheckUpdates(handler: () => void): void;
};
type AndroidShell = { postMessage(message: string): void; onmessage?: (event: MessageEvent<string>) => void };
type Callbacks = { prepareLeave(): Promise<boolean>; sessionInvalidated(): void; checkUpdates(): void };
const requestPattern = /^[a-zA-Z0-9_-]{1,100}$/;

export function setupNativeShell(callbacks: Callbacks, options:{reportContext?:boolean}={}) {
  const native = window as Window & { pharaShell?: DesktopShell; pharaShellAndroid?: AndroidShell };
  const desktop = native.pharaShell;
  const android = !desktop ? native.pharaShellAndroid : undefined;
  const available = Boolean(desktop || android);
  let tabWidthAvailable=typeof desktop?.setPreferredTabWidth==="function";const tabWidthListeners=new Set<()=>void>();
  let signedIn = false; let accountId: number | undefined; let service: NativeTabService = launcherRequested() ? "launcher" : consoleRequested() ? "system-console" : "workspace";
  let space: ShellSpace | undefined;
  let last = "";
  let iconKey="",iconPNG:string|undefined,iconGeneration=0;
  let preparing = false;
  const pending = new Map<string,{ resolve(allowed: boolean): void; timer: number }>();
  function post(message: Record<string, unknown>) {
    try { android?.postMessage(JSON.stringify(message)); } catch { /* A closed guest is harmless. */ }
  }
  async function prepareLeave(): Promise<boolean> {
    if (preparing) return false;
    if (!signedIn) return true;
    preparing = true;
    try { return (await callbacks.prepareLeave()) === true; }
    catch { return false; }
    finally { preparing = false; }
  }
  // Only a small normalised PNG, derived from the current same-origin authenticated
  // icon, crosses the native bridge. Do not retain it after account/space changes.
  async function thumbnail(url:string):Promise<string|undefined> {
    const response=await fetch(url,{headers:nativeSessionHeaders(),cache:"no-store",redirect:"error",signal:AbortSignal.timeout(10000)});
    if(!response.ok||response.headers.get("Content-Type")!=="image/png"||!response.body)return;
    const reader=response.body.getReader(),data=new Uint8Array(100000);let size=0;
    for(;;){const {done,value}=await reader.read();if(done)break;if(size+value.length>data.length){await reader.cancel();return;}data.set(value,size);size+=value.length;}
    if(size<33||data[0]!==137||String.fromCharCode(...data.slice(1,4))!=="PNG"||new DataView(data.buffer).getUint32(16)!==128||new DataView(data.buffer).getUint32(20)!==128)return;
    const image=await createImageBitmap(new Blob([data.slice(0,size)],{type:"image/png"}));
    try{
      const canvas=document.createElement("canvas");canvas.width=canvas.height=32;
      const context=canvas.getContext("2d");if(!context)return;context.drawImage(image,0,0,32,32);
      const encoded=canvas.toDataURL("image/png").split(",")[1];return encoded?.length<=8192?encoded:undefined;
    }finally{image.close();}
  }
  function refreshIcon(){
    const next=available&&signedIn&&service==="workspace"&&space?emojiImageURL(space.emoji??"")??"":"";
    if(next===iconKey)return;
    iconKey=next;iconPNG=undefined;const generation=++iconGeneration;
    if(next)void thumbnail(next).then(value=>{if(generation===iconGeneration&&signedIn&&iconKey===next){iconPNG=value;report();}}).catch(()=>{});
  }
  function report() {
    if (!available || options.reportContext===false) return;
    const context: TabContext = {
      signedIn,
      ...(signedIn && accountId ? {accountId} : {}),
      ...(signedIn && service === "launcher" ? {service, title:"Приложения", emoji:""} : {}),
      ...(signedIn && service === "messenger" ? {service, title:"Мессенджер", emoji:""} : {}),
      ...(signedIn && service === "system-console" ? {service,title:"Системная консоль",emoji:""} : {}),
      ...(signedIn && service === "workspace" ? {service} : {}),
      ...(signedIn && service === "workspace" && space ? {spaceId: space.id, title: space.name, emoji: isCustomEmoji(space.emoji??"") ? "🖼️" : space.emoji || "📁",...(iconPNG?{emojiPNG:iconPNG}:{})} : {}),
    };
    const key = JSON.stringify(context);
    if (last === key) return;
    last = key;
    try {
      if (desktop) void Promise.resolve(desktop.reportContext(context)).catch(() => { if (last === key) last = ""; });
      else post({action:"context",context});
    } catch { last = ""; }
  }
  function restoreRoute(id: number) {
    // Update only our own origin, preserving an explicit document link if it
    // belongs to the selected space. Never send the URL or any account data.
    if (!available || calendarRequested()) return;
    const url = new URL(location.href);
    const different = url.searchParams.get("space") !== String(id);
    if (!different && !url.searchParams.has("nativeTab")) return;
    url.searchParams.set("space",String(id));
    url.searchParams.delete("nativeTab");
    if (different) for (const key of ["document","mention","version","revision"]) url.searchParams.delete(key);
    history.replaceState(null,"",url);
  }
  if (desktop) {
    desktop.onPrepareLeave?.(prepareLeave);
    desktop.onSessionInvalidated?.(callbacks.sessionInvalidated);
    desktop.onCheckUpdates?.(callbacks.checkUpdates);
  }
  if (android) {
    android.onmessage = event => {
      try {
        if (typeof event.data !== "string" || event.data.length > 2048) return;
        const message = JSON.parse(event.data) as {action?:unknown;id?:unknown;allowed?:unknown;supported?:unknown};
        if(message.action==="tabWidthCapability"&&message.supported===true&&!tabWidthAvailable){tabWidthAvailable=true;for(const listener of tabWidthListeners)listener();return;}
        if (message.action === "prepareLeave" && typeof message.id === "string" && requestPattern.test(message.id)) {
          const id = message.id;
          void prepareLeave().then(allowed => post({action:"prepareLeaveResult",id,allowed}));
        } else if (message.action === "prepareSessionEndResult" && typeof message.id === "string") {
          const entry = pending.get(message.id);
          if (!entry) return;
          pending.delete(message.id);
          window.clearTimeout(entry.timer);
          entry.resolve(message.allowed === true);
        } else if (message.action === "sessionInvalidated") callbacks.sessionInvalidated();
        else if (message.action === "checkUpdates") callbacks.checkUpdates();
      } catch { /* Invalid native messages do not alter application state. */ }
    };
    post({action:"tabWidthCapability"});
  }
  return {
    available,
    get tabWidthAvailable(){return tabWidthAvailable;},
    onTabWidthCapability(listener:()=>void){tabWidthListeners.add(listener);},
    reportTabWidth(actor:number,width:number){if(!tabWidthAvailable||!signedIn||actor!==accountId||!validNativeTabWidth(width))return;try{if(desktop)desktop.setPreferredTabWidth?.(actor,width);else post({action:"tabWidth",accountId:actor,width});}catch{}},
    refreshUnread() { if (!signedIn || !accountId) return; try { if (desktop) desktop.refreshUnread?.(); else post({action:"refreshUnread"}); } catch { /* Older shells use their own refresh cadence. */ } },
    get newTab() { return available && new URLSearchParams(location.search).get("nativeTab") === "new"; },
    setSignedIn(value: boolean, id?: number) { signedIn = value; accountId = value && Number.isSafeInteger(id) && id! > 0 ? id : undefined; space = undefined; refreshIcon(); report(); },
    setService(value: NativeTabService) { service = value; refreshIcon(); report(); },
    setSpace(value?: ShellSpace) { space = value; refreshIcon(); if (signedIn && value && service === "workspace") restoreRoute(value.id); report(); },
    async prepareSessionEnd() {
      if (!available) return true;
      try {
        if (desktop) return (await desktop.prepareSessionEnd()) === true;
        return await new Promise<boolean>(resolve => {
          const id = crypto.randomUUID();
          const timer = window.setTimeout(() => { pending.delete(id); resolve(false); }, 180_000);
          pending.set(id,{resolve,timer});
          post({action:"prepareSessionEnd",id});
        });
      } catch { return false; }
    },
    sessionEnded() {
      try {
        if (desktop) void Promise.resolve(desktop.sessionEnded()).catch(() => {});
        else post({action:"sessionEnded"});
      } catch { /* Logout on the server has already succeeded. */ }
    },
  };
}
