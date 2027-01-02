// Applies one unsent task change the way internal/auth/calendar_item_writes.go and
// calendar_item_actions.go will apply it.
import type { CalendarItem } from "./calendar-api.js";
import type { QueuedChange } from "./calendar-queue.js";
import { dayDate, dayNumber, ruleDays, scheduleAt, wallClock, type Rule, type Schedule } from "./calendar-recurrence.js";

type Body = Record<string, any>;

export function readChange({ request, creates }: QueuedChange) {
  const [path, query] = request.route.split("?");
  const [, , , kind, id, action] = path.split("/");
  const body: Body = { ...request.body };
  new URLSearchParams(query).forEach((value, key) => { body[key] = value; });
  return { method: request.method, kind, id: Number(id), action, body, created: creates?.id ?? 0 };
}

export const scheduleOf = ({ startDate, endDate, startsAt, endsAt, timeZone }: Body): Schedule => ({ startDate, endDate, startsAt, endsAt, timeZone });
const fieldsOf = (body: Body) => ({ categoryId: body.categoryId, title: body.title, note: body.note, priority: body.priority, ...scheduleOf(body), rule: body.rule as Rule | undefined });

// The date that a schedule starts on in its own zone.
export function anchorDay({ startDate, startsAt, timeZone }: Schedule) {
  if (startDate) return dayNumber(startDate);
  if (startsAt && timeZone) return Math.floor(wallClock(Date.parse(startsAt), timeZone) / 86_400_000);
}

export function movedBy(schedule: Schedule, days: number): Schedule {
  const day = anchorDay(schedule);
  return (day !== undefined && scheduleAt(schedule, day + days)) || schedule;
}

const movedRule = (rule: Rule, days: number): Rule => ({
  ...rule,
  ...(rule.weekdays?.length ? { weekdays: rule.weekdays.map(day => ((day + days) % 7 + 7) % 7) } : {}),
  ...(rule.until ? { until: dayDate(dayNumber(rule.until) + days) } : {}),
});
const signature = (rule: Rule) => JSON.stringify([rule.frequency, rule.interval, rule.until || "", rule.count || 0, [...rule.weekdays ?? []].sort()]);
const endingBefore = ({ count, ...rule }: Rule, day: number): Rule => ({ ...rule, until: dayDate(day - 1) });

function moveExceptions(items: CalendarItem[], from: CalendarItem, to: CalendarItem, since: string, days: number, source: number) {
  const moved = (date: string) => dayDate(dayNumber(date) + days);
  const skips = from.skips ?? [];
  const carried = skips.filter(date => date >= since).map(moved);
  from.skips = skips.filter(date => date < since);
  to.skips = [...to.skips ?? [], ...carried];
  for (const [index, item] of items.entries()) {
    if (item.seriesId !== from.id || !item.occurrence || item.occurrence < since) continue;
    const follows = item.categoryId === source;
    items[index] = { ...item, seriesId: to.id, occurrence: moved(item.occurrence), categoryId: follows ? to.categoryId : item.categoryId, version: item.version + (follows && source !== to.categoryId ? 1 : 0) };
  }
}

export function applyItemChange(items: CalendarItem[], { method, id, action, body, created }: ReturnType<typeof readChange>): CalendarItem[] {
  if (method === "POST") return [...items, { ...fieldsOf(body), id: created, completed: false, version: 1 }];
  const at = items.findIndex(item => item.id === id);
  if (at < 0) return items;
  const item = { ...items[at] };
  const list = [...items];
  list[at] = item;
  const series = item.rule;
  const anchor = anchorDay(item)!;
  const day = dayNumber(body.occurrence ?? "");
  const skip = () => { item.skips = [...item.skips ?? [], body.occurrence]; };
  if (action === "completion") {
    if (!series) {
      Object.assign(item, { completed: body.completed, version: item.version + 1 });
      return list;
    }
    skip();
    return [...list, { ...item, ...movedBy(scheduleOf(item), day - anchor), id: created, rule: undefined, skips: undefined, seriesId: item.id, occurrence: body.occurrence, completed: true, version: 1 }];
  }
  if (method === "DELETE") {
    if (!series) return list.filter(other => other !== item);
    if (body.scope === "this") {
      skip();
      return list;
    }
    const all = body.scope === "all" || day === anchor;
    const since: string = all ? "" : body.occurrence;
    if (!all) Object.assign(item, { rule: endingBefore(series, day), version: item.version + 1 });
    return list
      .filter(other => !(all && other === item) && !(other.seriesId === item.id && other.categoryId === item.categoryId && !other.completed && other.occurrence! >= since))
      .map(other => all && other.seriesId === item.id ? { ...other, seriesId: undefined } : other);
  }
  const input = fieldsOf(body);
  const source = item.categoryId;
  if (!series) {
    Object.assign(item, input, { version: item.version + 1 });
    return list;
  }
  const days = (anchorDay(input) ?? day) - day;
  const same = input.rule !== undefined && signature(input.rule) === signature(series);
  const scope = body.scope === "following" && day === anchor ? "all" : body.scope;
  if (scope === "this") {
    skip();
    return [...list, { ...input, rule: undefined, id: created, seriesId: item.id, occurrence: body.occurrence, completed: false, version: 1 }];
  }
  if (scope === "following") {
    const rest = series.count ? { ...series, count: series.count - ruleDays(series, anchor, anchor, day - 1).length } : series;
    const next: CalendarItem = { ...input, rule: same ? movedRule(rest, days) : input.rule, id: created, completed: false, version: 1 };
    Object.assign(item, { rule: endingBefore(series, day), version: item.version + 1 });
    list.push(next);
    if (next.rule) moveExceptions(list, item, next, body.occurrence, days, source);
    return list;
  }
  Object.assign(item, input, { version: item.version + 1 });
  if (!input.rule) {
    item.skips = [];
    return list.map(other => other.seriesId === item.id ? { ...other, seriesId: undefined } : other);
  }
  Object.assign(item, movedBy(scheduleOf(body), anchor - day), { rule: same ? movedRule(series, days) : input.rule });
  moveExceptions(list, item, item, "", days, source);
  return list;
}
