import {applyPanelLayout,readPanelLayout,type PanelLayout,type PanelLayoutSnapshot} from "./panel-layout-portable.js";
import {resetLayoutKey} from "./panel-layout-reset.js";
const DEFAULT_WIDTH = 240;
const MIN_WIDTH = 192;
const MAX_WIDTH = 420;
const MIN_CONTENT_WIDTH = 480;
const DESKTOP = "(min-width: 721px)";

type Layout = { width: number; collapsed: boolean };
type Drag = { pointer: number; x: number; initial: number; preferred: number };
const defaultLayout = (): Layout => ({ width: DEFAULT_WIDTH, collapsed: false });
const clamp = (value: number, min: number, max: number) => Math.min(max, Math.max(min, Math.round(value)));

function decode(value: string | null): Layout {
  try {
    const parsed: unknown = value === null ? null : JSON.parse(value);
    if (!parsed || typeof parsed !== "object") return defaultLayout();
    const saved = parsed as Partial<Layout>;
    return {
      width: typeof saved.width === "number" && Number.isFinite(saved.width) ? clamp(saved.width, MIN_WIDTH, MAX_WIDTH) : DEFAULT_WIDTH,
      collapsed: saved.collapsed === true,
    };
  } catch { return defaultLayout(); }
}

export function setupSidebarLayout() {
  const account = document.querySelector<HTMLElement>("#account")!;
  const rail = document.querySelector<HTMLElement>("#app-rail")!;
  const toggle = document.querySelector<HTMLButtonElement>("#sidebar-collapse-toggle")!;
  const divider = document.querySelector<HTMLElement>("#sidebar-resize")!;
  const desktop = window.matchMedia(DESKTOP);
  let layout = defaultLayout();
  let storageKey: string | undefined;
  let drag: Drag | undefined;

  const maxWidth = () => Math.max(MIN_WIDTH, Math.min(MAX_WIDTH, window.innerWidth - MIN_CONTENT_WIDTH));
  const effectiveWidth = () => clamp(layout.width, MIN_WIDTH, maxWidth());

  function render() {
    const compact = desktop.matches && layout.collapsed;
    const pixels = effectiveWidth();
    account.style.setProperty("--rail-expanded-width", `${pixels}px`);
    account.dataset.sidebarCollapsed = String(compact);
    account.dataset.sidebarNarrowBody = String(desktop.matches && window.innerWidth - (compact ? 60 : pixels) - 24 < 680);
    toggle.hidden = !desktop.matches;
    divider.hidden = !desktop.matches || compact;
    toggle.setAttribute("aria-expanded", String(!compact));
    const label = compact ? "Развернуть боковую панель" : "Свернуть боковую панель";
    toggle.setAttribute("aria-label", label);
    toggle.title = label;
    divider.setAttribute("aria-valuemin", String(MIN_WIDTH));
    divider.setAttribute("aria-valuemax", String(maxWidth()));
    divider.setAttribute("aria-valuenow", String(pixels));
    divider.setAttribute("aria-valuetext", `${pixels} пикселей`);
  }
  function save() {
    if (!storageKey) return;
    try { localStorage.setItem(storageKey, JSON.stringify(layout)); } catch { /* The current session keeps the layout. */ }
  }
  function resize(value: number) {
    layout.width = clamp(value, MIN_WIDTH, maxWidth());
    render();
  }
  function finish(commit: boolean) {
    if (!drag) return;
    const state = drag;
    drag = undefined;
    document.documentElement.removeAttribute("data-sidebar-resizing");
    if (!commit) layout.width = state.preferred;
    if (divider.hasPointerCapture(state.pointer)) divider.releasePointerCapture(state.pointer);
    render();
    if (commit) save();
  }

  toggle.addEventListener("click", () => {
    if (!storageKey || !desktop.matches) return;
    finish(false);
    layout.collapsed = !layout.collapsed;
    render();
    save();
  });
  divider.addEventListener("pointerdown", event => {
    if (!storageKey || !desktop.matches || layout.collapsed || !event.isPrimary || event.button !== 0 || drag) return;
    event.preventDefault();
    drag = { pointer: event.pointerId, x: event.clientX, initial: rail.getBoundingClientRect().width, preferred: layout.width };
    divider.setPointerCapture(event.pointerId);
    document.documentElement.dataset.sidebarResizing = "true";
  });
  divider.addEventListener("pointermove", event => {
    if (!drag || drag.pointer !== event.pointerId) return;
    resize(drag.initial + event.clientX - drag.x);
  });
  divider.addEventListener("pointerup", event => { if (drag?.pointer === event.pointerId) finish(true); });
  divider.addEventListener("pointercancel", event => { if (drag?.pointer === event.pointerId) finish(false); });
  divider.addEventListener("lostpointercapture", event => { if (drag?.pointer === event.pointerId) finish(false); });
  divider.addEventListener("keydown", event => {
    if (!storageKey || !desktop.matches || layout.collapsed) return;
    const step = event.shiftKey ? 32 : 16;
    if (event.key === "ArrowLeft") resize(effectiveWidth() - step);
    else if (event.key === "ArrowRight") resize(effectiveWidth() + step);
    else if (event.key === "Home") resize(MIN_WIDTH);
    else if (event.key === "End") resize(maxWidth());
    else return;
    event.preventDefault();
    save();
  });
  window.addEventListener("blur", () => finish(false));
  window.addEventListener("resize", () => {
    // Mobile layout is an independent presentation; don't overwrite the saved desktop width.
    if (!desktop.matches) finish(false);
    render();
  });
  window.addEventListener("storage", event => {
    if (!storageKey || event.key !== storageKey || drag) return;
    layout = decode(event.newValue);
    render();
  });

  const verifiedKey=(id:number|undefined)=>Number.isSafeInteger(id)&&id!>0?`phara:sidebar-layout:id:${id}`:undefined;
  return {
    canReset(id:number|undefined){return !!storageKey&&storageKey===verifiedKey(id);},
    portableSnapshot(id:number|undefined){if(drag)return;try{return readPanelLayout(localStorage,"workspace",storageKey,verifiedKey(id));}catch{}},
    applyPortable(id:number|undefined,before:PanelLayoutSnapshot,desired:PanelLayout){if(drag)return "stale" as const;try{const error=applyPanelLayout(localStorage,"workspace",storageKey,verifiedKey(id),before,desired);if(error)return error;if(desired.module!=="workspace")return "invalid" as const;layout={...desired.values};render();}catch{return "storage" as const;}},
    reset(id:number|undefined){return resetLayoutKey(storageKey,verifiedKey(id),key=>localStorage.removeItem(key),()=>{finish(false);layout=defaultLayout();render();});},
    showAccount(email: string, accountID?: number) {
      finish(false);
      // localStorage is origin-specific in a browser and partition-specific in native
      // server instances. Stable account identity prevents shared-device leakage.
      const identity = Number.isSafeInteger(accountID) && accountID! > 0 ? `id:${accountID}` : `email:${email.toLowerCase()}`;
      storageKey = `phara:sidebar-layout:${identity}`;
      try { layout = decode(localStorage.getItem(storageKey)); } catch { layout = defaultLayout(); }
      render();
    },
    clear() {
      finish(false);
      storageKey = undefined;
      layout = defaultLayout();
      render();
    },
  };
}
