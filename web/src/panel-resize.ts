/** A side panel the user can resize: dragged by its handle or moved with arrow keys. The size is kept on the device per account. */
export type PanelSide = {
  /** CSS custom property set on the document root. */
  property: string;
  axis: "x" | "y";
  min: number;
  max(): number;
};

export function setupPanelResize(handle: HTMLElement, panel: HTMLElement, side: () => PanelSide, prefix: string) {
  let account: string | undefined;
  let drag: { pointer: number; start: number; size: number; side: PanelSide } | undefined;
  const root = document.documentElement;
  const sizes = new Map<string, number>();
  const key = (value: PanelSide) => account ? `${prefix}:${account}:${value.axis}` : undefined;
  const current = (value: PanelSide) => {
    const box = panel.getBoundingClientRect();
    return value.axis === "x" ? box.width : box.height;
  };

  function put(value: PanelSide, size: number, save = false) {
    const max = Math.round(Math.max(value.min, value.max()));
    const next = Math.round(Math.max(value.min, Math.min(max, size)));
    sizes.set(value.property, next);
    root.style.setProperty(value.property, `${next}px`);
    handle.setAttribute("aria-valuemin", String(value.min));
    handle.setAttribute("aria-valuemax", String(max));
    handle.setAttribute("aria-valuenow", String(next));
    const name = key(value);
    if (save && name) try { localStorage.setItem(name, String(next)); } catch { /* The size still works until the app restarts. */ }
  }
  function clear(value: PanelSide) {
    sizes.delete(value.property);
    root.style.removeProperty(value.property);
  }
  function restore() {
    const value = side(), name = key(value);
    handle.setAttribute("aria-orientation", value.axis === "x" ? "vertical" : "horizontal");
    let saved = NaN;
    if (name) try { saved = Number(localStorage.getItem(name) ?? NaN); } catch { /* Use the default size. */ }
    if (Number.isFinite(saved) && saved > 0) put(value, saved);
    else clear(value);
  }
  function finish(save: boolean) {
    if (!drag) return;
    const done = drag;
    drag = undefined;
    root.removeAttribute("data-panel-resizing");
    if (handle.hasPointerCapture(done.pointer)) handle.releasePointerCapture(done.pointer);
    put(done.side, save ? sizes.get(done.side.property) ?? done.size : done.size, save);
  }

  handle.addEventListener("pointerdown", event => {
    if (!event.isPrimary || event.button !== 0 || drag) return;
    event.preventDefault();
    const value = side();
    drag = { pointer: event.pointerId, start: value.axis === "x" ? event.clientX : event.clientY, size: current(value), side: value };
    handle.setPointerCapture(event.pointerId);
    root.dataset.panelResizing = value.axis;
  });
  handle.addEventListener("pointermove", event => {
    if (drag?.pointer !== event.pointerId) return;
    put(drag.side, drag.size + drag.start - (drag.side.axis === "x" ? event.clientX : event.clientY));
  });
  handle.addEventListener("pointerup", event => { if (drag?.pointer === event.pointerId) finish(true); });
  for (const name of ["pointercancel", "lostpointercapture"] as const) {
    handle.addEventListener(name, event => { if (drag?.pointer === event.pointerId) finish(false); });
  }
  handle.addEventListener("keydown", event => {
    const value = side(), step = event.shiftKey ? 64 : 16;
    const [grow, shrink] = value.axis === "x" ? ["ArrowLeft", "ArrowRight"] : ["ArrowUp", "ArrowDown"];
    const size = event.key === grow ? current(value) + step : event.key === shrink ? current(value) - step
      : event.key === "Home" ? value.min : event.key === "End" ? value.max() : undefined;
    if (size === undefined) return;
    event.preventDefault();
    put(value, size, true);
  });
  handle.addEventListener("dblclick", () => {
    const value = side(), name = key(value);
    if (name) try { localStorage.removeItem(name); } catch { /* Nothing was stored. */ }
    clear(value);
  });
  window.addEventListener("resize", () => { if (!drag) restore(); });

  return {
    setAccount(next: string | undefined) {
      if (next === account) return;
      finish(false);
      account = next;
      restore();
    },
  };
}
