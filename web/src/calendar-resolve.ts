// Decides what to do with a queued change that the server refused: a request to send instead,
// null to discard the change, or nothing to decide later.
import { mergeCalendarFields, sameCalendarFields, SCHEDULE } from "./calendar-merge.js";
import { anchorDay, movedBy, readChange, scheduleOf } from "./calendar-overlay-series.js";
import { dayDate, dayNumber, type Schedule } from "./calendar-recurrence.js";
import type { CalendarRequest } from "./calendar-requests.js";
import type { CalendarSettle } from "./calendar-sync.js";

export type CalendarAsk = (text: string, choices: [string, string][]) => Promise<string | undefined>;
type Entry = Record<string, any>;

const NAMES: Record<string, string> = { title: "название", note: "заметка", priority: "приоритет", categoryId: "категория", rule: "повтор", completed: "выполнение", schedule: "дата и время" };
const REFUSALS: Record<string, string> = { "calendar-forbidden": "нет прав на это изменение", "calendar-not-found": "запись больше не доступна" };

export function createCalendarSettle(ask: CalendarAsk): CalendarSettle {
  return async ({ change, code }, server) => {
    const { method, kind, id, action, body } = readChange(change);
    const base = change.base as Entry | undefined;
    const name = `«${body.title ?? body.name ?? base?.title ?? base?.name ?? "Блок времени"}»`;
    const give = async (reason: string) =>
      await ask(`${name}: ${reason}.`, [["discard", "Отменить мою правку"], ["", "Решить позже"]]) === "discard" ? null : undefined;
    if (code !== "calendar-conflict") return give(REFUSALS[code] ?? "сервер не принял изменение");

    let theirs: Entry | undefined;
    if (kind === "categories") theirs = (await server.categories()).categories.find(category => category.kind !== "space" && category.id === id);
    else {
      const known: string = body.occurrence ?? base?.startDate ?? base?.startsAt?.slice(0, 10) ?? new Date().toISOString().slice(0, 10);
      const range = await server.range(dayDate(dayNumber(known) - 30), dayDate(dayNumber(known) + 30));
      const entries: { id: number }[] = kind === "blocks" ? range.blocks : range.items;
      theirs = entries.find(entry => entry.id === id);
    }
    if (!theirs || !base) return give("запись удалили или перенесли далеко от прежней даты");
    const version: number = theirs.version;

    if (method === "DELETE") {
      const choice = await ask(`${name} изменили в другом месте. Всё равно удалить?`, [["delete", "Удалить"], ["keep", "Оставить"]]);
      if (choice !== "delete") return choice ? null : undefined;
      const [path, query] = change.request.route.split("?");
      const params = new URLSearchParams(query);
      params.set("version", String(version));
      return { method, route: `${path}?${params}` };
    }
    const again = (values: Entry): CalendarRequest => ({ method, route: change.request.route, body: { ...body, ...values, version } });
    if (kind === "categories") {
      const choice = await ask(`Категорию ${name} изменили в другом месте.`, [["mine", "Оставить мой вариант"], ["theirs", "Оставить чужой"]]);
      return choice === "mine" ? again({}) : choice ? null : undefined;
    }
    const occurrence: string | undefined = kind === "items" ? body.occurrence : undefined;
    if (occurrence && theirs.skips?.includes(occurrence)) return give("это повторение уже изменили в другом месте");
    if (action === "completion") return !occurrence && theirs.completed === body.completed ? null : again({});

    // The request of a series describes one occurrence, so the other two sides are moved to it.
    const at = (entry: Entry): Schedule => {
      const schedule = scheduleOf(entry), anchor = anchorDay(schedule);
      return occurrence && anchor !== undefined ? movedBy(schedule, dayNumber(occurrence) - anchor) : schedule;
    };
    const fields = (entry: Entry, schedule: Schedule): Entry => ({ categoryId: entry.categoryId, title: entry.title, note: entry.note, priority: entry.priority, rule: body.scope === "this" ? undefined : entry.rule, ...schedule });
    const now = fields(theirs, at(theirs));
    const { merged, conflicts } = mergeCalendarFields(fields(base, at(base)), fields(body, scheduleOf(body)), now);
    if (conflicts.length) {
      const choice = await ask(`${name} изменили в другом месте: ${conflicts.map(field => NAMES[field]).join(", ")}.`, [["mine", "Оставить мой вариант"], ["theirs", "Оставить чужой"]]);
      if (!choice) return undefined;
      if (choice === "theirs") for (const group of conflicts) for (const key of group === "schedule" ? SCHEDULE : [group]) merged[key] = now[key];
    }
    return sameCalendarFields(merged, now) ? null : again(merged);
  };
}
