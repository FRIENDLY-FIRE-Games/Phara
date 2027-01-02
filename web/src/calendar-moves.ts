// The schedule that a drag or a resize asks the server to store.
import { dayDate, dayNumber, zonedInstant, type Schedule } from "./calendar-recurrence.js";

// A slot without a minute is in the all-day row.
export type CalendarSlot = { date: string; minute?: number };

export const SNAP_MINUTES = 15;
export const NEW_MINUTES = 30;
const MINUTE = 60_000, DAY = 86_400_000;

export const snap = (minute: number, last = 1440 - SNAP_MINUTES) => Math.max(0, Math.min(last, Math.round(minute / SNAP_MINUTES) * SNAP_MINUTES));

const instant = (date: string, minute: number, zone: string) => zonedInstant(dayNumber(date) * DAY + minute * MINUTE, zone);
const iso = (value: number) => new Date(value).toISOString();
// A series keeps its own zone, whatever the device zone is.
const zoneOf = ({ timeZone }: Schedule): Schedule => timeZone ? { timeZone } : {};

export function movedSchedule(current: Schedule, slot: CalendarSlot, zone: string): Schedule {
  if (slot.minute === undefined) {
    const span = current.startDate && current.endDate ? dayNumber(current.endDate) - dayNumber(current.startDate) : 0;
    return { ...zoneOf(current), startDate: slot.date, endDate: dayDate(dayNumber(slot.date) + span) };
  }
  const length = current.startsAt && current.endsAt ? Date.parse(current.endsAt) - Date.parse(current.startsAt) : NEW_MINUTES * MINUTE;
  const start = instant(slot.date, slot.minute, zone);
  return { ...zoneOf(current), startsAt: iso(start), endsAt: iso(start + length) };
}

// The slot under a dragged entry. `grabbed` is how many minutes after its start it was picked up.
export function droppedSlot(date: string, minute: number, grabbed: number): CalendarSlot {
  const total = Math.round((dayNumber(date) * 1440 + minute - grabbed) / SNAP_MINUTES) * SNAP_MINUTES;
  const day = Math.floor(total / 1440);
  return { date: dayDate(day), minute: total - day * 1440 };
}

// Only the end of a timed schedule moves.
export function resizedSchedule(current: Schedule, date: string, minute: number, zone: string): Schedule {
  const end = Math.max(instant(date, minute, zone), Date.parse(current.startsAt!) + SNAP_MINUTES * MINUTE);
  return { ...zoneOf(current), startsAt: current.startsAt, endsAt: iso(end) };
}
