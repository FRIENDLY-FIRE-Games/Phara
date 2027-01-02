// Shows the last server answer with the unsent changes already applied.
import type { CalendarBlock, CalendarCategory, CalendarRange } from "./calendar-api.js";
import { applyItemChange, readChange, scheduleOf } from "./calendar-overlay-series.js";
import type { QueuedChange } from "./calendar-queue.js";

// The block of a space task that is not sent yet has no ID of its own, so it cannot be changed.
export const unsentBlock = ({ id, taskId }: CalendarBlock) => id < 0 && id === taskId;

export function overlayRange(range: CalendarRange, queue: QueuedChange[]): CalendarRange {
  let { items, tasks, blocks } = range;
  for (const change of queue) {
    const parsed = readChange(change);
    const { method, kind, id, action, body, created } = parsed;
    if (kind === "items") items = applyItemChange(items, parsed);
    else if (kind === "categories" && method === "DELETE") items = items.filter(item => item.categoryId !== id);
    else if (kind === "tasks") tasks = tasks.map(task => task.id === id ? { ...task, priority: body.priority } : task);
    else if (kind === "space-tasks") {
      const schedule = scheduleOf(body), scheduled = Boolean(schedule.startDate || schedule.startsAt);
      tasks = [...tasks, { id: created, spaceId: body.spaceId, code: "", title: body.title, priority: body.priority, completed: false, hasBlock: scheduled, hasOpenBlock: scheduled }];
      if (scheduled) blocks = [...blocks, { ...schedule, id: created, taskId: created, completed: false, version: 1 }];
    } else if (kind === "blocks") {
      const taskId: number | undefined = body.taskId ?? blocks.find(block => block.id === id)?.taskId;
      if (method === "POST") blocks = [...blocks, { ...scheduleOf(body), id: created, taskId: body.taskId, completed: false, version: 1 }];
      else if (method === "DELETE") blocks = blocks.filter(block => block.id !== id);
      else blocks = blocks.map(block => block.id !== id ? block : { ...block, ...(action === "completion" ? { completed: body.completed } : scheduleOf(body)), version: block.version + 1 });
      // Only blocks of the loaded days are known here; the next server answer corrects the rest.
      const own = blocks.filter(block => block.taskId === taskId);
      tasks = tasks.map(task => task.id === taskId ? { ...task, hasBlock: own.length > 0, hasOpenBlock: own.some(block => !block.completed) } : task);
    }
  }
  return { items, tasks, blocks };
}

export function overlayCategories(categories: CalendarCategory[], queue: QueuedChange[]): CalendarCategory[] {
  for (const change of queue) {
    const { method, kind, id, body, created } = readChange(change);
    if (kind !== "categories") continue;
    const { version, ...fields } = body;
    // A space category is keyed by its space ID and is never changed from the calendar.
    const other = (category: CalendarCategory) => category.kind === "space" || category.id !== id;
    if (method === "POST") categories = [...categories, { kind: "personal", ...fields, id: created, canEdit: true, canManage: true, version: 1 } as CalendarCategory];
    else if (method === "DELETE") categories = categories.filter(other);
    else categories = categories.map(category => other(category) ? category : { ...category, ...fields, version: (category.version ?? 0) + 1 });
  }
  return categories;
}
