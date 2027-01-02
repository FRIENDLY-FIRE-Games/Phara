// The draggable border of the calendar's side panel. The width stays on this device.
import { element } from "./calendar-grid.js";

const KEY = "phara:calendar-panel-width";
const DEFAULT_WIDTH = 280, MIN_WIDTH = 220, MAX_WIDTH = 480, MIN_GRID_WIDTH = 360;

export function createCalendarDivider(body: HTMLElement) {
  const divider = element("div", "calendar-divider");
  divider.setAttribute("role", "separator");
  divider.setAttribute("aria-orientation", "vertical");
  divider.setAttribute("aria-label", "Ширина боковой панели");
  divider.tabIndex = 0;
  let width = DEFAULT_WIDTH;
  try { width = Number(localStorage.getItem(KEY)) || DEFAULT_WIDTH; } catch { /* The default is used. */ }
  let drag: { pointer: number; x: number; initial: number; preferred: number } | undefined;

  // A hidden screen has no width to limit the panel by.
  const maximum = () => body.clientWidth ? Math.max(MIN_WIDTH, Math.min(MAX_WIDTH, body.clientWidth - MIN_GRID_WIDTH)) : MAX_WIDTH;
  const clamp = (value: number) => Math.max(MIN_WIDTH, Math.min(maximum(), Math.round(value)));
  function render() {
    const pixels = clamp(width);
    body.style.setProperty("--calendar-side", `${pixels}px`);
    divider.setAttribute("aria-valuemin", String(MIN_WIDTH));
    divider.setAttribute("aria-valuemax", String(maximum()));
    divider.setAttribute("aria-valuenow", String(pixels));
  }
  function resize(value: number) {
    width = clamp(value);
    render();
  }
  function save() {
    try { localStorage.setItem(KEY, String(width)); } catch { /* The current session keeps the width. */ }
  }

  divider.addEventListener("pointerdown", event => {
    if (!event.isPrimary || event.button !== 0 || drag) return;
    event.preventDefault();
    drag = { pointer: event.pointerId, x: event.clientX, initial: divider.nextElementSibling!.getBoundingClientRect().width, preferred: width };
    divider.setPointerCapture(event.pointerId);
  });
  // The panel is on the right, so it grows as the pointer moves left.
  divider.addEventListener("pointermove", event => { if (drag?.pointer === event.pointerId) resize(drag.initial - (event.clientX - drag.x)); });
  divider.addEventListener("pointerup", event => {
    if (drag?.pointer !== event.pointerId) return;
    drag = undefined;
    save();
  });
  // Still dragging here means that the gesture was cancelled.
  divider.addEventListener("lostpointercapture", () => {
    if (!drag) return;
    width = drag.preferred;
    drag = undefined;
    render();
  });
  divider.addEventListener("keydown", event => {
    const step = event.shiftKey ? 32 : 16;
    if (event.key === "ArrowLeft") resize(clamp(width) + step);
    else if (event.key === "ArrowRight") resize(clamp(width) - step);
    else if (event.key === "Home") resize(MIN_WIDTH);
    else if (event.key === "End") resize(maximum());
    else return;
    event.preventDefault();
    save();
  });
  divider.addEventListener("focus", render);

  render();
  return divider;
}
