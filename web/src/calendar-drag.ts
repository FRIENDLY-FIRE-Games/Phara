// Drag and drop between the grid, the all-day row and the side panel, and resizing by the bottom handle.
import { calendarMinute } from "./calendar-grid.js";
import { DAY_MINUTES, type CalendarEntry } from "./calendar-layout.js";
import { NEW_MINUTES, SNAP_MINUTES, droppedSlot, resizedSchedule, snap, type CalendarSlot } from "./calendar-moves.js";
import { dayNumber, wallClock, type Schedule } from "./calendar-recurrence.js";
import { setupUniversalDrag } from "./universal-drag.js";

export type CalendarDragOptions = {
  find(key: string): CalendarEntry | undefined;
  editable(entry: CalendarEntry): boolean;
  // Without a slot the task loses its date.
  move(entry: CalendarEntry, slot: CalendarSlot | null): Promise<boolean>;
  resize(entry: CalendarEntry, schedule: Schedule): void;
};

const MINUTE = 60_000;
type Source = { entry: CalendarEntry; grabbed: number };

const length = ({ startsAt, endsAt }: Schedule) => startsAt && endsAt ? (Date.parse(endsAt) - Date.parse(startsAt)) / MINUTE : NEW_MINUTES;
// A series and a deadline cannot lose their date.
const removable = ({ item, block, schedule }: CalendarEntry) => Boolean((schedule.startDate || schedule.startsAt) && (block || item && !item.rule));

export function setupCalendarDrag(root: HTMLElement, zone: string, options: CalendarDragOptions) {
  const drag = setupUniversalDrag<Source, CalendarSlot | null>({
    source(element, point) {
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
      if (!hit || !root.contains(hit)) return undefined;
      const column = hit.closest<HTMLElement>(".calendar-column");
      if (column) {
        const date = column.dataset.calendarDate!, box = column.getBoundingClientRect();
        const slot = droppedSlot(date, calendarMinute(column, point.y), grabbed);
        const minute = (dayNumber(slot.date) - dayNumber(date)) * DAY_MINUTES + slot.minute!;
        const top = Math.max(0, minute), bottom = Math.min(DAY_MINUTES, minute + length(entry.schedule));
        const rect = { left: box.left, top: box.top + top / DAY_MINUTES * box.height, width: box.width, height: (bottom - top) / DAY_MINUTES * box.height };
        return { value: slot, key: `${slot.date}:${slot.minute}`, kind: "container", rect };
      }
      const cell = hit.closest<HTMLElement>("[data-calendar-all-day]");
      if (cell) return { value: { date: cell.dataset.calendarDate! }, key: `day:${cell.dataset.calendarDate}`, kind: "container", rect: cell.getBoundingClientRect() };
      const panel = hit.closest<HTMLElement>("[data-calendar-panel]");
      if (panel && removable(entry)) return { value: null, key: "panel", kind: "container", rect: panel.getBoundingClientRect() };
      return undefined;
    },
    commit: ({ entry }, slot) => options.move(entry, slot),
    scrollContainers(_point, hit) {
      const hours = hit?.closest<HTMLElement>(".calendar-hours");
      return hours ? [hours] : [];
    },
  });

  root.addEventListener("pointerdown", event => {
    const handle = (event.target as Element).closest<HTMLElement>("[data-calendar-resize]");
    const entry = handle && options.find(handle.dataset.calendarResize!);
    if (!handle || !entry || !event.isPrimary || event.button !== 0) return;
    event.preventDefault();
    const node = handle.parentElement!, column = node.parentElement!, height = node.style.height;
    const start = calendarMinute(column, node.getBoundingClientRect().top);
    let end: number | undefined;
    const gesture = new AbortController(), { signal } = gesture;
    handle.setPointerCapture(event.pointerId);
    handle.addEventListener("pointermove", move => {
      end = Math.max(snap(start + SNAP_MINUTES, DAY_MINUTES), snap(calendarMinute(column, move.clientY), DAY_MINUTES));
      node.style.height = `calc(var(--calendar-hour) * ${(end - start) / 60})`;
    }, { signal });
    handle.addEventListener("pointerup", () => {
      gesture.abort();
      if (end !== undefined) options.resize(entry, resizedSchedule(entry.schedule, column.dataset.calendarDate!, end, zone));
    }, { signal });
    // A cancelled pointer also loses the capture.
    handle.addEventListener("lostpointercapture", () => { gesture.abort(); node.style.height = height; }, { signal });
  });
  return drag;
}
