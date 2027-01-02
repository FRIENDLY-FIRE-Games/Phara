import { withIcon } from "./ui-icon.js";
// The calendar screen: the toolbar, loading, and every change that starts on the grid or the side panel.
import type { CalendarCategories, CalendarRange, CalendarSession } from "./calendar-api.js";
import { calendarHost } from "./calendar-host.js";
import { createCalendarSettle } from "./calendar-resolve.js";
import { createCalendarSync } from "./calendar-sync.js";
import { openCalendarCategory } from "./calendar-category.js";
import { askCalendar, askCalendarScope, calendarMessage, type CalendarSend } from "./calendar-dialog.js";
import { createCalendarDivider } from "./calendar-divider.js";
import { setupCalendarDrag } from "./calendar-drag.js";
import { openCalendarEditor, type CalendarEditorOptions } from "./calendar-editor.js";
import { element, renderCalendarGrid } from "./calendar-grid.js";
import { arrangeCalendar, type CalendarEntry } from "./calendar-layout.js";
import { movedSchedule, type CalendarSlot } from "./calendar-moves.js";
import { renderCalendarPanel, type CalendarPanelActions, type CalendarPanelTab } from "./calendar-panel.js";
import { dayDate, dayNumber, wallClock, type Schedule } from "./calendar-recurrence.js";
import { completionRequest, deleteRequest, scheduleRequest, type CalendarRequest } from "./calendar-requests.js";

const DAY = 86_400_000;
const month = new Intl.DateTimeFormat("ru-RU", { month: "long", year: "numeric", timeZone: "UTC" });
const nothing = (): CalendarRange => ({ items: [], tasks: [], blocks: [] });
const none = (): CalendarCategories => ({ categories: [], canCreateCommon: false });
const at = (value?: string) => value ? Date.parse(value) : 0;
const same = (a: Schedule, b: Schedule) => a.startDate === b.startDate && a.endDate === b.endDate && at(a.startsAt) === at(b.startsAt) && at(a.endsAt) === at(b.endsAt);

export function mountCalendarView(root: HTMLElement, session: CalendarSession) {
  // Only the apps have a host for the copy on the device.
  const sync = createCalendarSync(session, calendarHost(),
    createCalendarSettle((text, choices) => askCalendar("Изменение не отправлено", text, choices)));
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const today = () => dayDate(Math.floor(wallClock(Date.now(), zone) / DAY));
  let length: number = matchMedia("(max-width: 720px)").matches ? 3 : 7;
  let anchor = dayNumber(today());
  let tab: CalendarPanelTab = "categories";
  let range = nothing(), known = none();
  let shown = "", notice = "", failure = "", drawnDay = "", turn = 0, active = false, unsent = 0, actionGeneration = 0, redrawPending = false;
  const message = () => failure || notice || (unsent ? `Не отправлено изменений: ${unsent}` : "");
  const entries = new Map<string, CalendarEntry>();

  const toolbar = element("div", "calendar-toolbar");
  const heading = element("h1", "calendar-title");
  const status = element("p", "calendar-status");
  status.setAttribute("role", "status");
  const body = element("div", "calendar-body");
  const grid = element("div", "calendar-grid");
  const side = element("aside", "calendar-side");
  function button(text: string, action: () => void) {
    const node = element("button", "", text);
    node.type = "button";
    node.addEventListener("click", action);
    toolbar.append(node);
    return node;
  }
  function go(next: number, size = length) { drag.reset(); anchor = next; length = size; notice = ""; void load(); }
  withIcon(button("", () => go(anchor - length)), "chevron-left").setAttribute("aria-label", "Назад");
  button("Сегодня", () => go(dayNumber(today())));
  withIcon(button("", () => go(anchor + length)), "chevron-right").setAttribute("aria-label", "Вперёд");
  toolbar.append(heading);
  const views = ([[1, "День"], [3, "3 дня"], [7, "Неделя"]] as const).map(([size, name]) => [size, button(name, () => go(anchor, size))] as const);
  button("Новая задача", () => edit({}));
  button("Без даты", () => root.toggleAttribute("data-panel-open")).className = "calendar-panel-toggle";
  body.append(grid, createCalendarDivider(body), side);
  root.replaceChildren(toolbar, status, body);

  // A week starts on Monday.
  function dates() {
    const first = length === 7 ? anchor - (anchor + 3) % 7 : anchor;
    return Array.from({ length }, (_, index) => dayDate(first + index));
  }
  const categoryOf = ({ item, task }: CalendarEntry) => known.categories.find(category => task
    ? category.kind === "space" && category.id === task.spaceId
    : category.kind !== "space" && category.id === item?.categoryId);
  const editable = (entry: CalendarEntry) => Boolean(entry.task) || categoryOf(entry)?.canEdit === true;

  // Capture the same verified calendar owner when opening an editor or asking
  // for recurrence scope. A late dialog/request must not send into a new view
  // or account even if native/Web session headers now describe another user.
  function action() {
    const epoch = session.epoch(), generation = actionGeneration;
    const valid = () => active && epoch !== undefined && session.epoch() === epoch && generation === actionGeneration;
    const send: CalendarSend = async (request, key) => {
      if (!valid()) throw new Error("calendar-editor");
      await sync.write(request, key);
      if (!valid()) throw new Error("calendar-editor");
    };
    const changed = () => { if (valid()) { notice = ""; void load(); } };
    return { valid, send, changed };
  }
  const entryCurrent = (entry: CalendarEntry) => active && !redrawPending && entries.get(entry.key) === entry && editable(entry);
  const edit = (options: Pick<CalendarEditorOptions, "entry" | "slot" | "category" | "priority" | "readOnly">) => {
    const bound = action();
    if (bound.valid() && !drag.busy()) void openCalendarEditor({ ...options, categories: known.categories, zone, send: bound.send, changed: bound.changed });
  };

  async function apply(request: CalendarRequest, bound = action()) {
    if (!bound.valid()) return false;
    try {
      await bound.send(request, crypto.randomUUID());
      notice = "";
      return true;
    } catch (error) {
      if (bound.valid()) {
        notice = calendarMessage(error);
        draw();
      }
      return false;
    } finally {
      if (bound.valid()) void load();
    }
  }
  // A series asks which occurrences the change covers. Revalidate after the
  // asynchronous prompt and refuse a detached or refreshed old entry.
  async function reschedule(entry: CalendarEntry, schedule: Schedule) {
    const bound = action();
    if (!bound.valid() || !entryCurrent(entry)) return false;
    const series = Boolean(entry.item?.rule);
    const scope = series && !same(entry.schedule, schedule) ? await askCalendarScope() : undefined;
    if (!bound.valid() || !entryCurrent(entry) || same(entry.schedule, schedule) || series && !scope) {
      if (bound.valid()) draw();
      return false;
    }
    return apply(scheduleRequest(entry, schedule, scope), bound);
  }
  function move(entry: CalendarEntry, slot: CalendarSlot | null) {
    if (!entryCurrent(entry)) return Promise.resolve(false);
    if (slot) return reschedule(entry, movedSchedule(entry.schedule, slot, zone));
    return apply(entry.block ? deleteRequest(entry) : scheduleRequest(entry, {}));
  }

  const actions: CalendarPanelActions = {
    editable,
    color: entry => categoryOf(entry)?.color,
    open: entry => { const found = entries.get(entry.key); if (found && !redrawPending) edit({ entry: found, readOnly: !editable(found) }); },
    complete: (entry, completed) => { const found = entries.get(entry.key); if (found && entryCurrent(found) && !drag.busy()) void apply(completionRequest(found, completed)); },
    create: slot => edit({ slot }),
    tab: value => { drag.reset(); tab = value; draw(); },
    add: group => edit(group),
    editCategory: category => { const bound = action(); if (bound.valid() && !drag.busy()) void openCalendarCategory({ category, canCreateCommon: known.canCreateCommon, send: bound.send, changed: bound.changed }); },
  };

  function draw() {
    if (drag.busy()) { redrawPending = true; return; }
    redrawPending = false;
    if (!active) return;
    const visible = dates();
    const { days, unscheduled } = arrangeCalendar(range, visible, zone);
    entries.clear();
    for (const day of days) for (const entry of [...day.allDay, ...day.timed.map(segment => segment.entry)]) entries.set(entry.key, entry);
    for (const entry of unscheduled) entries.set(entry.key, { ...entry, schedule: {} });
    drawnDay = today();
    heading.textContent = month.format(dayNumber(visible[0]) * DAY);
    for (const [size, node] of views) node.setAttribute("aria-pressed", String(size === length));
    status.textContent = message();
    renderCalendarGrid(grid, days, zone, today(), actions);
    renderCalendarPanel(side, tab, unscheduled, known.categories, actions);
  }

  async function load() {
    if (!active) return;
    const current = ++turn, visible = dates(), from = visible[0], to = visible[visible.length - 1];
    try {
      // Do not prepaint a retained answer before current range/authority checks.
      // Switching days clears both range and category authority immediately.
      if (shown !== from + to) {
        shown = from + to;
        range = nothing();
        known = none();
        draw();
      }
      const [next, categories] = await Promise.all([sync.range(from, to), sync.categories()]);
      const count = await sync.pending();
      if (current !== turn) return;
      unsent = count;
      // An unchanged answer keeps the screen, so that a periodic check does not move the focus.
      if (next === range && categories === known && !failure && status.textContent === message() && drawnDay === today()) return;
      range = next;
      known = categories;
      failure = "";
    } catch {
      if (current !== turn) return;
      range = nothing();
      known = none();
      shown = "";
      failure = "Не удалось загрузить календарь. Проверьте связь и повторите.";
    }
    draw();
  }

  const drag = setupCalendarDrag(body, zone, { find: key => entries.get(key), editable: entry => editable(entry) && !redrawPending && active, move, resize: reschedule, settled: () => { if (redrawPending && active) draw(); } });

  function close() {
    actionGeneration++;
    redrawPending = false;
    turn++;
    drag.reset();
    for (const dialog of document.querySelectorAll<HTMLDialogElement>("dialog.calendar-editor")) dialog.close();
  }
  return {
    setActive(value: boolean) {
      if (active === value) return;
      active = value;
      shown = "";
      // Opening the calendar asks again about changes left for later.
      if (value) { sync.retry(); void load(); } else close();
    },
    // A redraw would drop a drag in progress.
    refresh: () => { if (!drag.busy() && !("universalDragging" in document.documentElement.dataset)) void load(); },
    // For a sign-out or an account change: nothing of the earlier account stays.
    clear() {
      active = false;
      close();
      range = nothing();
      known = none();
      entries.clear();
      notice = failure = shown = "";
      unsent = 0;
      grid.replaceChildren();
      side.replaceChildren();
    },
  };
}
