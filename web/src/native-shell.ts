import { isCustomEmoji } from "./emoji-picker.js";

// Optional, narrow bridge supplied by the sandboxed native shell. Plain browsers
// and older installed clients continue to run without this integration.
type TabContext = { signedIn: boolean; spaceId?: number; title?: string; emoji?: string };
type ShellSpace = { id: number; name: string; emoji?: string };
type DesktopShell = {
  reportContext(context: TabContext): void | Promise<void>;
  onPrepareLeave(handler: () => Promise<boolean>): void;
  prepareSessionEnd(): Promise<boolean>;
  sessionEnded(): void | Promise<void>;
  onSessionInvalidated(handler: () => void): void;
  onCheckUpdates(handler: () => void): void;
};
type AndroidShell = { postMessage(message: string): void; onmessage?: (event: MessageEvent<string>) => void };
type Callbacks = { prepareLeave(): Promise<boolean>; sessionInvalidated(): void; checkUpdates(): void };
const requestPattern = /^[a-zA-Z0-9_-]{1,100}$/;

export function setupNativeShell(callbacks: Callbacks) {
  const native = window as Window & { pharaShell?: DesktopShell; pharaShellAndroid?: AndroidShell };
  const desktop = native.pharaShell;
  const android = !desktop ? native.pharaShellAndroid : undefined;
  const available = Boolean(desktop || android);
  let signedIn = false;
  let space: ShellSpace | undefined;
  let last = "";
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
  function report() {
    if (!available) return;
    const context: TabContext = {
      signedIn,
      ...(signedIn && space ? {spaceId: space.id, title: space.name, emoji: isCustomEmoji(space.emoji??"") ? "🖼️" : space.emoji || "📁"} : {}),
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
    if (!available) return;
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
        const message = JSON.parse(event.data) as {action?:unknown;id?:unknown;allowed?:unknown};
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
  }
  return {
    available,
    get newTab() { return available && new URLSearchParams(location.search).get("nativeTab") === "new"; },
    setSignedIn(value: boolean) { signedIn = value; space = undefined; report(); },
    setSpace(value?: ShellSpace) { space = value; if (signedIn && value) restoreRoute(value.id); report(); },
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
