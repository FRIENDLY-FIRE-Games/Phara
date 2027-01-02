// Draws the day headers, the all-day row and the hour grid. The view wires drag and resize through the data attributes.
import { DAY_MINUTES, type CalendarDay, type CalendarEntry, type CalendarSegment } from "./calendar-layout.js";
import { NEW_MINUTES, SNAP_MINUTES, snap, type CalendarSlot } from "./calendar-moves.js";
import { dayNumber, zonedInstant } from "./calendar-recurrence.js";

export type CalendarGridActions = {
  editable(entry: CalendarEntry): boolean;
  color(entry: CalendarEntry): string | undefined;
  open(entry: CalendarEntry): void;
  complete(entry: CalendarEntry, completed: boolean): void;
  create(slot: CalendarSlot): void;
};

const DAY = 86_400_000;
const heading = new Intl.DateTimeFormat("ru-RU", { weekday: "short", day: "numeric", timeZone: "UTC" });
const clock = (minute: number) => `${String(Math.floor(minute / 60)).padStart(2, "0")}:${String(minute % 60).padStart(2, "0")}`;

export function element<K extends keyof HTMLElementTagNameMap>(tag: K, className: string, text?: string) {
  const node = document.createElement(tag);
  node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

export function calendarMinute(column: HTMLElement, y: number) {
  const box = column.getBoundingClientRect();
  return (y - box.top) / box.height * DAY_MINUTES;
}

export function calendarEntryElement(entry: CalendarEntry, actions: CalendarGridActions) {
  const editable = actions.editable(entry);
  const node = element("div", "calendar-entry");
  node.dataset.calendarKey = entry.key;
  node.dataset.priority = String(entry.priority);
  node.dataset.completed = String(entry.completed);
  const color = actions.color(entry);
  if (color) node.style.setProperty("--calendar-color", color);
  const check = element("input", "calendar-check");
  check.type = "checkbox";
  check.checked = entry.completed;
  // A deadline has nothing of its own to complete, and the board decides for a completed task.
  check.disabled = !editable || !entry.item && (!entry.block || entry.task!.completed);
  check.setAttribute("aria-label", `Выполнено: ${entry.title}`);
  check.addEventListener("change", () => actions.complete(entry, check.checked));
  const prefix = entry.key.startsWith("deadline:") ? "Срок: " : "";
  const label = entry.task ? `${prefix}${entry.task.code} ${entry.title}` : entry.title;
  const title = element("button", "calendar-entry-title", label);
  title.type = "button";
  title.title = label;
  if (editable) title.dataset.dragHandle = "";
  title.addEventListener("click", () => actions.open(entry));
  node.append(check, title);
  return node;
}

function timedElement({ entry, start, end, lane, lanes }: CalendarSegment, date: string, zone: string, actions: CalendarGridActions) {
  const node = calendarEntryElement(entry, actions);
  node.style.top = `calc(var(--calendar-hour) * ${start / 60})`;
  node.style.height = `calc(var(--calendar-hour) * ${(end - start) / 60})`;
  node.style.left = `${lane / lanes * 100}%`;
  node.style.width = `${100 / lanes}%`;
  node.append(element("span", "calendar-entry-time", `${clock(start)}–${clock(end)}`));
  // Only the day on which the entry ends can resize it.
  if (actions.editable(entry) && Date.parse(entry.schedule.endsAt!) <= zonedInstant((dayNumber(date) + 1) * DAY, zone)) {
    const handle = element("div", "calendar-resize");
    handle.dataset.calendarResize = entry.key;
    handle.dataset.dragExclude = "";
    node.append(handle);
  }
  return node;
}

export function renderCalendarGrid(root: HTMLElement, days: CalendarDay[], zone: string, today: string, actions: CalendarGridActions) {
  const scrolled = root.querySelector(".calendar-hours")?.scrollTop;
  const head = element("div", "calendar-days");
  const allDay = element("div", "calendar-allday");
  const hours = element("div", "calendar-hours");
  const labels = element("div", "calendar-gutter");
  for (let hour = 0; hour < 24; hour++) labels.append(element("span", "calendar-hour-label", clock(hour * 60)));
  head.append(element("span", "calendar-gutter"));
  allDay.append(element("span", "calendar-gutter", "Весь день"));
  hours.append(labels);
  for (const day of days) {
    const title = element("h2", "calendar-day-title");
    title.append(element("span", "", heading.format(dayNumber(day.date) * DAY)));
    const whole = element("div", "calendar-allday-cell");
    const column = element("div", "calendar-column");
    for (const node of [title, whole, column]) {
      node.dataset.calendarDate = day.date;
      if (day.date === today) node.dataset.today = "";
    }
    whole.dataset.calendarAllDay = "";
    whole.append(...day.allDay.map(entry => calendarEntryElement(entry, actions)));
    column.append(...day.timed.map(segment => timedElement(segment, day.date, zone, actions)));
    whole.addEventListener("click", event => { if (event.target === whole) actions.create({ date: day.date }); });
    column.addEventListener("click", event => {
      if (event.target !== column) return;
      const minute = Math.floor(calendarMinute(column, event.clientY) / SNAP_MINUTES) * SNAP_MINUTES;
      actions.create({ date: day.date, minute: snap(minute, DAY_MINUTES - NEW_MINUTES) });
    });
    head.append(title);
    allDay.append(whole);
    hours.append(column);
  }
  root.style.setProperty("--calendar-days", String(days.length));
  root.replaceChildren(head, allDay, hours);
  // The first view starts at seven in the morning; a redraw keeps the place.
  hours.scrollTop = scrolled ?? hours.scrollHeight * 7 / 24;
}
