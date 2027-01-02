// Drag and drop between the grid, the all-day row and the side panel, and resizing by the bottom handle.
import { calendarMinute } from "./calendar-grid.js";
import { DAY_MINUTES, type CalendarEntry } from "./calendar-layout.js";
import { SNAP_MINUTES, droppedSlot, movedSchedule, resizedSchedule, snap, type CalendarSlot } from "./calendar-moves.js";
import { dayNumber, wallClock, type Schedule } from "./calendar-recurrence.js";
import { setupUniversalDrag } from "./universal-drag.js";

export type CalendarDragOptions = {
  find(key: string): CalendarEntry | undefined;
  editable(entry: CalendarEntry): boolean;
  move(entry: CalendarEntry, slot: CalendarSlot | null): Promise<boolean>;
  resize(entry: CalendarEntry, schedule: Schedule): Promise<boolean>;
  settled?(): void;
};

const MINUTE = 60_000;
type Source = { entry: CalendarEntry; grabbed: number };
const removable = ({ item, block, schedule }: CalendarEntry) => Boolean((schedule.startDate || schedule.startsAt) && (block || item && !item.rule));
const wallMinute = (instant: string, date: string, zone: string) => wallClock(Date.parse(instant), zone) / MINUTE - dayNumber(date) * DAY_MINUTES;
const clip = (minute: number) => Math.max(0, Math.min(DAY_MINUTES, minute));

export function setupCalendarDrag(root: HTMLElement, zone: string, options: CalendarDragOptions) {
  let moving = false, resizeClickUntil = 0;
  type Resize = { controller: AbortController; handle: HTMLElement; node: HTMLElement; column: HTMLElement; entry: CalendarEntry; pointer: number; height: string; initialY: number; offset: number; start: number; phase: "pressed" | "saving"; schedule?: Schedule };
  let resizing: Resize | undefined;
  const lifetime = new AbortController();
  const current = (entry: CalendarEntry) => options.find(entry.key) === entry && options.editable(entry);
  function restore(g: Resize) { if (g.node.isConnected) g.node.style.height = g.height; }
  function endResize(g: Resize, kept: boolean) {
    if (resizing !== g) return;
    resizing = undefined;
    resizeClickUntil = performance.now() + 700;
    g.controller.abort();
    if (g.handle.hasPointerCapture(g.pointer)) g.handle.releasePointerCapture(g.pointer);
    if (!kept) restore(g);
    delete root.dataset.calendarResizing;
    options.settled?.();
  }
  function cancelResize() { if (resizing) endResize(resizing, false); }
  const drag = setupUniversalDrag<Source, CalendarSlot | null>({
    source(element, point) {
      if (resizing) return;
      const node = element.closest<HTMLElement>("[data-calendar-key]");
      if (!node || !root.contains(node)) return;
      const entry = options.find(node.dataset.calendarKey!);
      if (!entry || !options.editable(entry)) return;
      const column = node.closest<HTMLElement>(".calendar-column");
      const grabbed = column && entry.schedule.startsAt
        ? dayNumber(column.dataset.calendarDate!) * DAY_MINUTES + calendarMinute(column, point.y) - wallClock(Date.parse(entry.schedule.startsAt), zone) / MINUTE
        : 0;
      return { element: node, value: { entry, grabbed }, label: entry.title };
    },
    target({ entry, grabbed }, point, hit) {
      if (!hit || !root.contains(hit) || !current(entry)) return undefined;
      const column = hit.closest<HTMLElement>(".calendar-column");
      if (column) {
        const date = column.dataset.calendarDate!, box = column.getBoundingClientRect();
        const slot = droppedSlot(date, calendarMinute(column, point.y), grabbed);
        const schedule = movedSchedule(entry.schedule, slot, zone);
        const start = clip(wallMinute(schedule.startsAt!, date, zone));
        const end = clip(wallMinute(schedule.endsAt!, date, zone));
        // DST gaps/overlaps and a picked-up continuation can leave only the
        // edge of a segment inside this column. Never paint negative height.
        const top = Math.min(start, DAY_MINUTES - SNAP_MINUTES);
        const bottom = Math.max(top + SNAP_MINUTES, end);
        const rect = { left: box.left, top: box.top + top / DAY_MINUTES * box.height, width: box.width, height: (bottom - top) / DAY_MINUTES * box.height };
        return { value: slot, key: `${slot.date}:${slot.minute}`, kind: "container", rect };
      }
      const cell = hit.closest<HTMLElement>("[data-calendar-all-day]");
      if (cell) return { value: { date: cell.dataset.calendarDate! }, key: `day:${cell.dataset.calendarDate}`, kind: "container", rect: cell.getBoundingClientRect() };
      const panel = hit.closest<HTMLElement>("[data-calendar-panel]");
      if (panel && removable(entry)) return { value: null, key: "panel", kind: "container", rect: panel.getBoundingClientRect() };
      return undefined;
    },
    commit: ({ entry }, slot) => current(entry) ? options.move(entry, slot) : false,
    onStart() { moving = true; },
    onSettled() { moving = false; options.settled?.(); },
    scrollContainers(_point, hit) {
      const scroller = hit?.closest<HTMLElement>(".calendar-hours, .calendar-groups, .calendar-allday");
      return scroller ? [scroller] : [];
    },
  });

  function resizeAt(g: Resize, y: number) {
    if (resizing !== g || g.phase !== "pressed" || !g.node.isConnected || !current(g.entry)) { endResize(g, false); return; }
    if (!g.schedule && Math.abs(y - g.initialY) < 3) return;
    const date = g.column.dataset.calendarDate!;
    const minute = snap(calendarMinute(g.column, y) + g.offset, DAY_MINUTES);
    g.schedule = resizedSchedule(g.entry.schedule, date, minute, zone);
    // The true start can be on a preceding date. Midnight is a valid new end
    // for such a continuation, while a same-day item keeps its 15-min minimum.
    const end = clip(wallMinute(g.schedule.endsAt!, date, zone));
    g.node.style.height = `calc(var(--calendar-hour) * ${Math.max(wallMinute(g.entry.schedule.startsAt!, date, zone) >= 0 ? SNAP_MINUTES : 0, end - g.start) / 60})`;
  }
  root.addEventListener("pointerdown", event => {
    const handle = (event.target as Element).closest<HTMLElement>("[data-calendar-resize]");
    const entry = handle && options.find(handle.dataset.calendarResize!);
    if (!handle && !resizing) resizeClickUntil = 0;
    if (!handle || !entry || !root.contains(handle) || !event.isPrimary || event.button !== 0 || resizing || moving || !current(entry) || !entry.schedule.startsAt || !entry.schedule.endsAt) return;
    const node = handle.parentElement, column = node?.parentElement;
    if (!node || !column?.classList.contains("calendar-column") || !column.dataset.calendarDate) return;
    event.preventDefault();
    const date = column.dataset.calendarDate;
    const controller = new AbortController(), { signal } = controller;
    const g: Resize = { controller, handle, node, column, entry, pointer: event.pointerId, height: node.style.height, initialY: event.clientY, offset: clip(wallMinute(entry.schedule.endsAt, date, zone)) - calendarMinute(column, event.clientY), start: clip(wallMinute(entry.schedule.startsAt, date, zone)), phase: "pressed" };
    resizing = g;
    root.dataset.calendarResizing = "";
    try { handle.setPointerCapture(event.pointerId); } catch { endResize(g, false); return; }
    handle.addEventListener("pointermove", move => { if (move.pointerId === g.pointer) resizeAt(g, move.clientY); }, { signal });
    handle.addEventListener("pointerup", up => {
      if (up.pointerId !== g.pointer || resizing !== g || g.phase !== "pressed") return;
      resizeAt(g, up.clientY);
      if (resizing !== g) return;
      const schedule = g.schedule;
      if (!schedule || Date.parse(schedule.endsAt!) === Date.parse(entry.schedule.endsAt!)) { endResize(g, false); return; }
      g.phase = "saving";
      resizeClickUntil = performance.now() + 700;
      controller.abort();
      if (handle.hasPointerCapture(g.pointer)) handle.releasePointerCapture(g.pointer);
      void options.resize(entry, schedule).then(ok => endResize(g, ok), () => endResize(g, false));
    }, { signal });
    const cancelled = (e: PointerEvent) => { if (e.pointerId === g.pointer && g.phase === "pressed") endResize(g, false); };
    handle.addEventListener("pointercancel", cancelled, { signal });
    handle.addEventListener("lostpointercapture", cancelled, { signal });
  }, { signal: lifetime.signal });
  // A resize release/cancel can synthesize a click on the shared day column;
  // it must not open the new-entry editor. A fresh pointerdown clears it.
  root.addEventListener("click", e => { if (e.detail !== 0 && performance.now() < resizeClickUntil) { resizeClickUntil = 0; e.preventDefault(); e.stopImmediatePropagation(); } }, { capture: true, signal: lifetime.signal });
  document.addEventListener("keydown", e => { if (e.key === "Escape" && resizing?.phase === "pressed") { e.preventDefault(); cancelResize(); } }, { signal: lifetime.signal });
  window.addEventListener("blur", () => { if (resizing?.phase === "pressed") cancelResize(); }, { signal: lifetime.signal });
  document.addEventListener("visibilitychange", () => { if (document.hidden && resizing?.phase === "pressed") cancelResize(); }, { signal: lifetime.signal });
  return {
    busy: () => moving || Boolean(resizing),
    reset() { drag.reset(); cancelResize(); },
    destroy() { lifetime.abort(); drag.destroy(); cancelResize(); },
  };
}