// The editor's field values, and the schedule and rule that they stand for.
import { NEW_MINUTES } from "./calendar-moves.js";
import { wallClock, zonedInstant, type Rule, type Schedule } from "./calendar-recurrence.js";

// No date means unscheduled, and no start time means all day.
export type CalendarWhen = { date: string; start: string; endDate: string; end: string };
export type CalendarRepeat = { frequency: "" | Rule["frequency"]; interval: number; weekdays: number[]; until: string; count: number };

const MINUTE = 60_000;
const parts = (value: number) => {
  const text = new Date(value).toISOString();
  return [text.slice(0, 10), text.slice(11, 16)];
};

export function whenFields({ startDate, endDate, startsAt, endsAt }: Schedule, zone: string): CalendarWhen {
  if (startsAt && endsAt) {
    const [date, start] = parts(wallClock(Date.parse(startsAt), zone));
    const [last, end] = parts(wallClock(Date.parse(endsAt), zone));
    return { date, start, endDate: last, end };
  }
  return { date: startDate ?? "", start: "", endDate: endDate ?? "", end: "" };
}

function whenSchedule({ date, start, endDate, end }: CalendarWhen, zone: string, timeZone?: string): Schedule {
  const kept = timeZone ? { timeZone } : {};
  if (!date) return {};
  if (!start) return { ...kept, startDate: date, endDate: endDate || date };
  const at = (day: string, time: string) => zonedInstant(Date.parse(`${day}T${time}:00Z`), zone);
  const from = at(date, start);
  const to = end ? at(endDate || date, end) : from + NEW_MINUTES * MINUTE;
  return { ...kept, startsAt: new Date(from).toISOString(), endsAt: new Date(to).toISOString() };
}

export function formSchedule(current: Schedule, when: CalendarWhen, zone: string, repeats: boolean): Schedule {
  const before = whenFields(current, zone);
  const same = (Object.keys(before) as (keyof CalendarWhen)[]).every(key => before[key] === when[key]);
  const schedule = same ? current : whenSchedule(when, zone, current.timeZone);
  // A series keeps its own zone; a new one takes the device zone.
  return repeats && !schedule.timeZone ? { ...schedule, timeZone: zone } : schedule;
}

export const repeatFields = (rule?: Rule): CalendarRepeat => ({
  frequency: rule?.frequency ?? "", interval: rule?.interval ?? 1, weekdays: rule?.weekdays ?? [], until: rule?.until ?? "", count: rule?.count ?? 0,
});

export function formRule({ frequency, interval, weekdays, until, count }: CalendarRepeat): Rule | undefined {
  if (!frequency) return;
  const rule: Rule = { frequency, interval: Math.max(1, Math.trunc(interval) || 1) };
  if (frequency === "weekly" && weekdays.length) rule.weekdays = [...weekdays].sort((a, b) => a - b);
  if (until) rule.until = until;
  else if (count > 0) rule.count = Math.trunc(count);
  return rule;
}
