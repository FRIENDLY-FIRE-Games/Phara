// Mirrors internal/calendar, so that the client and the server agree on every occurrence.
export type Rule = { frequency: "daily" | "weekly" | "monthly" | "yearly"; interval: number; weekdays?: number[]; until?: string; count?: number };
export type Schedule = { startDate?: string; endDate?: string; startsAt?: string; endsAt?: string; timeZone?: string };
export type Series = Schedule & { rule?: Rule; skips?: string[] };
export type Occurrence = { occurrence: string; schedule: Schedule };

const DAY = 86_400_000;
export const dayNumber = (date: string) => Math.round(Date.parse(date + "T00:00:00Z") / DAY);
export const dayDate = (day: number) => new Date(day * DAY).toISOString().slice(0, 10);
// Sunday is 0, and 1970-01-01 was a Thursday.
export const weekday = (day: number) => ((day + 4) % 7 + 7) % 7;
const mondayOffset = (day: number) => (day + 6) % 7;

function period(rule: Rule, start: number, index: number): number[] {
  const step = index * rule.interval;
  if (rule.frequency === "daily") return [start + step];
  if (rule.frequency === "weekly") {
    const monday = start + 7 * step - mondayOffset(weekday(start));
    const days = rule.weekdays?.length ? rule.weekdays : [weekday(start)];
    return days.map(mondayOffset).sort((a, b) => a - b).map(offset => monday + offset);
  }
  const first = new Date(start * DAY);
  const year = first.getUTCFullYear(), month = first.getUTCMonth() + (rule.frequency === "monthly" ? step : 12 * step);
  // A day missing from a shorter month falls on that month's last day.
  const length = new Date(Date.UTC(year, month + 1, 0)).getUTCDate();
  return [Date.UTC(year, month, Math.min(first.getUTCDate(), length)) / DAY];
}

export function ruleDays(rule: Rule, start: number, from: number, to: number): number[] {
  const result: number[] = [];
  const last = rule.until ? Math.min(to, dayNumber(rule.until)) : to;
  if (!(rule.interval >= 1) || !Number.isFinite(start + last)) return result;
  let seen = 0;
  for (let index = 0;; index++) {
    for (const day of period(rule, start, index)) {
      if (day < start) continue;
      if (day > last) return result;
      seen++;
      if (day >= from) result.push(day);
      if (seen === rule.count) return result;
    }
  }
}

const formats = new Map<string, Intl.DateTimeFormat>();
// The local time of an instant in a zone, expressed as if it were UTC.
export function wallClock(instant: number, zone: string): number {
  let format = formats.get(zone);
  if (!format) formats.set(zone, format = new Intl.DateTimeFormat("en-US", { timeZone: zone, hourCycle: "h23", year: "numeric", month: "numeric", day: "numeric", hour: "numeric", minute: "numeric", second: "numeric" }));
  const part: Record<string, number> = {};
  for (const { type, value } of format.formatToParts(instant)) part[type] = Number(value);
  return Date.UTC(part.year, part.month - 1, part.day, part.hour, part.minute, part.second) + ((instant % 1000) + 1000) % 1000;
}

// Makes the same choice as Go's time.Date for a skipped or repeated local time.
export function zonedInstant(wall: number, zone: string): number {
  const offset = (instant: number) => wallClock(instant, zone) - instant;
  return wall - offset(wall - offset(wall));
}

export function scheduleAt(schedule: Schedule, day: number): Schedule | undefined {
  const { startDate, endDate, startsAt, endsAt, timeZone } = schedule;
  if (startDate && endDate) return { ...schedule, startDate: dayDate(day), endDate: dayDate(day + dayNumber(endDate) - dayNumber(startDate)) };
  if (!startsAt || !endsAt || !timeZone) return;
  const start = Date.parse(startsAt), local = wallClock(start, timeZone);
  const days = day - Math.floor(local / DAY);
  if (!days) return schedule;
  const moved = zonedInstant(local + days * DAY, timeZone);
  return { ...schedule, startsAt: new Date(moved).toISOString(), endsAt: new Date(moved + Date.parse(endsAt) - start).toISOString() };
}

// Whether a schedule is visible on the device dates from..to.
export function inDays(schedule: Schedule, from: string, to: string, deviceZone: string): boolean {
  if (schedule.startDate && schedule.endDate) return schedule.startDate <= to && schedule.endDate >= from;
  if (!schedule.startsAt || !schedule.endsAt) return false;
  return Date.parse(schedule.startsAt) < zonedInstant((dayNumber(to) + 1) * DAY, deviceZone)
    && Date.parse(schedule.endsAt) > zonedInstant(dayNumber(from) * DAY, deviceZone);
}

export function seriesOccurrences(series: Series, from: string, to: string, deviceZone: string): Occurrence[] {
  const { rule, skips, ...schedule } = series;
  let anchor: number, span: number;
  if (schedule.startDate && schedule.endDate) {
    anchor = dayNumber(schedule.startDate);
    span = dayNumber(schedule.endDate) - anchor;
  } else if (schedule.startsAt && schedule.endsAt && schedule.timeZone) {
    const start = Date.parse(schedule.startsAt);
    anchor = Math.floor(wallClock(start, schedule.timeZone) / DAY);
    span = Math.ceil((Date.parse(schedule.endsAt) - start) / DAY);
  } else return [];
  if (!rule) return [];
  const skipped = new Set(skips);
  // Two extra days cover the difference between the series zone and the device zone.
  return ruleDays(rule, anchor, dayNumber(from) - span - 2, dayNumber(to) + 2).flatMap(day => {
    const occurrence = dayDate(day), moved = scheduleAt(schedule, day);
    return moved && !skipped.has(occurrence) && inDays(moved, from, to, deviceZone) ? [{ occurrence, schedule: moved }] : [];
  });
}
