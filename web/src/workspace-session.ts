import type { View } from "./workspace-view.js";

const views = new Set<View>(["launcher", "overview", "documents", "tasks", "notifications", "search", "settings", "spaces-directory", "profile", "account-settings", "appearance", "system-console"]);
const layouts = new Set(["table", "board", "links", "timeline", "settings"]);
const id = (value: unknown): number | undefined => typeof value === "number" && Number.isSafeInteger(value) && value > 0 ? value : undefined;
export type TaskLocation = { layout?: string; card?: number; viewId?: number; viewVersion?: number; timeline?: { expanded: number[]; origin: number; scale: number } };
export type WorkspaceLocation = { view: View; space?: number; document?: number; folder?: number; tasks?: TaskLocation };
function route(value: unknown): WorkspaceLocation | undefined {
  if (!value || typeof value !== "object") return;
  const r = value as WorkspaceLocation;
  if (!views.has(r.view)) return;
  const result: WorkspaceLocation = { view: r.view, space: r.view === "launcher" || r.view === "system-console" ? undefined : id(r.space) };
  if (result.space && r.view === "documents") { result.document = id(r.document); result.folder = id(r.folder); }
  if (result.space && r.view === "tasks" && r.tasks && typeof r.tasks === "object") {
    const t = r.tasks; result.tasks = { layout: typeof t.layout === "string" && layouts.has(t.layout) ? t.layout : undefined, card: id(t.card), viewId: t.viewId === 0 ? 0 : id(t.viewId), viewVersion: t.viewVersion === 0 ? 0 : id(t.viewVersion) };
    if (t.timeline && Array.isArray(t.timeline.expanded) && Number.isInteger(t.timeline.origin) && Math.abs(t.timeline.origin) < 4_000_000 && Number.isInteger(t.timeline.scale) && t.timeline.scale >= 0 && t.timeline.scale <= 2) result.tasks.timeline = { expanded: t.timeline.expanded.slice(0,2000).filter(n => id(n) !== undefined), origin: t.timeline.origin, scale: t.timeline.scale };
  }
  return result;
}
function read(storage: Storage, key: string): unknown { try { const raw=storage.getItem(key); return raw && raw.length < 65536 ? JSON.parse(raw) : undefined; } catch { return undefined; } }
function write(storage: Storage, key: string, value: unknown) { try { const serialized=JSON.stringify(value); if(storage.getItem(key)!==serialized) storage.setItem(key,serialized); } catch { /* Private browsing/quota. */ } }
function remove(storage: Storage,key: string) { try { storage.removeItem(key); } catch { /* Storage is optional. */ } }

// Storage is inherently origin- and WebView-profile-scoped. The native tab UUID
// further partitions local preferences, even for two tabs of the same space.
// This is UI metadata only: it is never evidence of authentication or permission.
export function workspaceSession(native: boolean) {
  let tab = native ? new URLSearchParams(location.search).get("nativeInstance") : null;
  if (native) try {
    if (tab && /^[a-f0-9-]{36}$/i.test(tab)) sessionStorage.setItem("phara:native-instance",tab);
    else tab=sessionStorage.getItem("phara:native-instance");
  } catch { /* No storage. */ }
  const namespace = native ? (tab && /^[a-f0-9-]{36}$/i.test(tab) ? "native:"+tab : "native-legacy:"+(new URLSearchParams(location.search).get("space") ?? "new")) : "web";
  const base = "phara:workspace:v1:" + namespace;
  const active = base+":active";
  const key = (account: number) => base+":account:"+account;
  const activeLocation = () => read(sessionStorage,active) ?? read(localStorage,active);
  function previousAccount() { const hint = activeLocation(); return hint && typeof hint === "object" ? id((hint as {account?:unknown}).account) : undefined; }
  return {
    // Only public module names are displayed by a pre-auth skeleton; no IDs,
    // content, identity, names, credentials or capabilities are rendered.
    hint(): View | undefined { const hint=activeLocation(), view=hint && typeof hint === "object" ? (hint as {view?:unknown}).view : hint; return typeof view === "string" && views.has(view as View) ? view as View : undefined; },
    previousAccount,
    load(account: number): WorkspaceLocation | undefined { return id(account) ? route(read(sessionStorage,key(account))) ?? route(read(localStorage,key(account))) : undefined; },
    save(account: number, value: WorkspaceLocation) {
      const safe = route(value); if (!id(account) || !safe) return;
      for(const storage of [sessionStorage,localStorage]) { write(storage,key(account),safe); write(storage,active,{view:safe.view,account}); }
    },
    clear(account = previousAccount()) { for(const storage of [sessionStorage,localStorage]) { remove(storage,active); if (id(account)) remove(storage,key(account!)); } },
  };
}
