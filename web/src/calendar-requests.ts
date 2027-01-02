// The API request behind each change that the calendar screen makes to a task.
import type { CalendarCategory, CalendarItem } from "./calendar-api.js";
import type { CalendarEntry } from "./calendar-layout.js";
import type { Rule, Schedule } from "./calendar-recurrence.js";

export type CalendarScope = "this" | "following" | "all";
export type CalendarRequest = { method: "POST" | "PUT" | "DELETE"; route: string; body?: object };
export type CalendarTarget = Pick<CalendarEntry, "item" | "task" | "block" | "occurrence">;

export function itemBody({ categoryId, title, note, priority, rule, version }: CalendarItem, schedule: Schedule) {
  return { categoryId, title, note, priority, ...schedule, rule, version };
}

export function scheduleRequest({ item, task, block, occurrence }: CalendarTarget, schedule: Schedule, scope?: CalendarScope): CalendarRequest {
  if (block) return { method: "PUT", route: `/api/calendar/blocks/${block.id}`, body: { taskId: block.taskId, ...schedule, version: block.version } };
  // A space task from the side panel, or a deadline, gets a new block.
  if (task) return { method: "POST", route: "/api/calendar/blocks", body: { taskId: task.id, ...schedule } };
  // Only a series has a scope and an occurrence.
  return { method: "PUT", route: `/api/calendar/items/${item!.id}`, body: { ...itemBody(item!, schedule), ...(item!.rule ? { scope, occurrence } : {}) } };
}

export function completionRequest({ item, block, occurrence }: CalendarTarget, completed: boolean): CalendarRequest {
  if (block) return { method: "PUT", route: `/api/calendar/blocks/${block.id}/completion`, body: { completed, version: block.version } };
  return { method: "PUT", route: `/api/calendar/items/${item!.id}/completion`, body: { completed, version: item!.version, ...(item!.rule ? { occurrence } : {}) } };
}

export type CalendarValues = { title: string; note: string; priority: number; category: CalendarCategory; schedule: Schedule; rule?: Rule; scope?: CalendarScope };

// `current` is the very object that the form returns while its time is untouched.
export function saveRequests(target: CalendarTarget, current: Schedule, { title, note, priority, category, schedule, rule, scope }: CalendarValues): CalendarRequest[] {
  const { item, task, block, occurrence } = target;
  const scheduled = Boolean(schedule.startDate || schedule.startsAt);
  // A block is never longer than one date.
  const oneDay = schedule.startDate ? { ...schedule, endDate: schedule.startDate } : schedule;
  if (task) {
    const requests: CalendarRequest[] = [];
    if (priority !== task.priority) requests.push({ method: "PUT", route: `/api/calendar/tasks/${task.id}/priority`, body: { priority, previous: task.priority } });
    if (schedule !== current && (scheduled || block)) requests.push(scheduled ? scheduleRequest(target, oneDay) : deleteRequest(target));
    return requests;
  }
  const fields = { title, note, priority };
  if (item) return [{ method: "PUT", route: `/api/calendar/items/${item.id}`, body: { categoryId: category.id, ...fields, ...schedule, rule, version: item.version, ...(item.rule ? { scope, occurrence } : {}) } }];
  if (category.kind === "space") return [{ method: "POST", route: "/api/calendar/space-tasks", body: { spaceId: category.id, title, priority, ...oneDay } }];
  return [{ method: "POST", route: "/api/calendar/items", body: { categoryId: category.id, ...fields, ...schedule, rule } }];
}

export function deleteRequest({ item, block, occurrence }: CalendarTarget, scope?: CalendarScope): CalendarRequest {
  if (block) return { method: "DELETE", route: `/api/calendar/blocks/${block.id}?version=${block.version}` };
  const query = new URLSearchParams({ version: String(item!.version) });
  if (item!.rule) {
    query.set("scope", scope!);
    query.set("occurrence", occurrence!);
  }
  return { method: "DELETE", route: `/api/calendar/items/${item!.id}?${query}` };
}
