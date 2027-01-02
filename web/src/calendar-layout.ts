// Turns one server range into what the grid and the side panel show, in the device zone.
import type { CalendarBlock, CalendarItem, CalendarRange, CalendarTask } from "./calendar-api.js";
import { dayNumber, inDays, seriesOccurrences, wallClock, type Schedule } from "./calendar-recurrence.js";

export type CalendarEntry = {
  key: string; title: string; priority: number; completed: boolean; schedule: Schedule;
  item?: CalendarItem; occurrence?: string; task?: CalendarTask; block?: CalendarBlock;
};
export type CalendarSegment = { entry: CalendarEntry; start: number; end: number; lane: number; lanes: number };
export type CalendarDay = { date: string; allDay: CalendarEntry[]; timed: CalendarSegment[] };
export type CalendarUnscheduled = { key: string; title: string; priority: number; completed: boolean; item?: CalendarItem; task?: CalendarTask };

export const DAY_MINUTES = 1440;
const SHORTEST = 15;
const MINUTE = 60_000;

const scheduleOf = ({ startDate, endDate, startsAt, endsAt, timeZone }: Schedule): Schedule => ({ startDate, endDate, startsAt, endsAt, timeZone });
const done = (a: { completed: boolean }, b: { completed: boolean }) => Number(a.completed) - Number(b.completed);

// Wall-clock minutes, so that a block stays level with the hour labels.
function minutes(schedule: Schedule, date: string, zone: string) {
  const midnight = dayNumber(date) * DAY_MINUTES * MINUTE;
  const at = (value: string) => Math.max(0, Math.min(DAY_MINUTES, (wallClock(Date.parse(value), zone) - midnight) / MINUTE));
  const start = Math.min(at(schedule.startsAt!), DAY_MINUTES - SHORTEST);
  return { start, end: Math.max(at(schedule.endsAt!), start + SHORTEST) };
}

// Overlapping segments share the width of their day.
function placeLanes(segments: CalendarSegment[]) {
  segments.sort((a, b) => a.start - b.start || b.end - a.end);
  let cluster: CalendarSegment[] = [], ends: number[] = [], until = 0;
  const close = () => { for (const segment of cluster) segment.lanes = ends.length; cluster = []; ends = []; };
  for (const segment of segments) {
    if (segment.start >= until) close();
    const free = ends.findIndex(end => end <= segment.start);
    segment.lane = free < 0 ? ends.length : free;
    ends[segment.lane] = segment.end;
    until = Math.max(until, segment.end);
    cluster.push(segment);
  }
  close();
}

// The dates are consecutive.
export function arrangeCalendar(range: CalendarRange, dates: string[], zone: string) {
  const days: CalendarDay[] = dates.map(date => ({ date, allDay: [], timed: [] }));
  const unscheduled: CalendarUnscheduled[] = [];
  const tasks = new Map(range.tasks.map(task => [task.id, task]));
  function place(entry: CalendarEntry) {
    for (const day of days) {
      if (!inDays(entry.schedule, day.date, day.date, zone)) continue;
      if (entry.schedule.startDate) day.allDay.push(entry);
      else day.timed.push({ entry, ...minutes(entry.schedule, day.date, zone), lane: 0, lanes: 1 });
    }
  }
  for (const item of range.items) {
    const { title, priority, completed } = item, shared = { title, priority, completed, item };
    if (item.rule) {
      const series = { ...scheduleOf(item), rule: item.rule, skips: item.skips };
      for (const { occurrence, schedule } of seriesOccurrences(series, dates[0], dates[dates.length - 1], zone))
        place({ ...shared, key: `item:${item.id}:${occurrence}`, occurrence, schedule });
    } else if (item.startDate || item.startsAt) place({ ...shared, key: `item:${item.id}`, schedule: scheduleOf(item) });
    else unscheduled.push({ ...shared, key: `item:${item.id}` });
  }
  for (const block of range.blocks) {
    const task = tasks.get(block.taskId);
    if (task) place({ key: `block:${block.id}`, title: task.title, priority: task.priority, completed: block.completed || task.completed, schedule: scheduleOf(block), task, block });
  }
  for (const task of range.tasks) {
    const { title, priority, completed, deadline } = task;
    if (deadline && !task.hasBlock) place({ key: `deadline:${task.id}`, title, priority, completed, schedule: { startDate: deadline, endDate: deadline }, task });
    if (!completed && !task.hasOpenBlock) unscheduled.push({ key: `task:${task.id}`, title, priority, completed, task });
  }
  for (const day of days) { day.allDay.sort(done); placeLanes(day.timed); }
  return { days, unscheduled: unscheduled.sort(done) };
}
