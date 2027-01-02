// Turns a request into a queue entry, and takes refused entries out of the queue.
import { CalendarError, type CalendarCategory, type CalendarRange } from "./calendar-api.js";
import { applyItemChange, readChange } from "./calendar-overlay-series.js";
import type { QueuedChange } from "./calendar-queue.js";
import type { CalendarRequest } from "./calendar-requests.js";

type Parsed = ReturnType<typeof readChange>;
type Kind = NonNullable<QueuedChange["creates"]>["kind"];

function createdKind({ method, kind, action, body }: Parsed): Kind | undefined {
  if (method === "POST") return kind === "space-tasks" ? "tasks" : kind as Kind;
  if (method !== "PUT" || kind !== "items") return;
  const splits = action === "completion" ? Boolean(body.occurrence) : body.scope === "this" || body.scope === "following";
  return splits ? "items" : undefined;
}

// A temporary ID means something only while the change that creates it is still queued.
function requireSent(queue: QueuedChange[], { kind, id, body }: Parsed) {
  const known = (of: string, value: number) => !(value < 0) || queue.some(change => change.creates?.kind === of && change.creates.id === value);
  if (!known(kind, id) || !known("categories", body.categoryId) || !known("tasks", body.taskId)) throw new CalendarError(409, "calendar-unsent");
}

export function queuedChange(queue: QueuedChange[], key: string, request: CalendarRequest, screen: CalendarRange, categories: CalendarCategory[]): QueuedChange {
  const parsed = readChange({ key, request });
  requireSent(queue, parsed);
  const kind = createdKind(parsed);
  const creates = kind && { kind, id: Math.min(-Date.now(), ...queue.map(change => (change.creates?.id ?? 0) - 1)) };
  const shown: { id: number }[] = parsed.kind === "items" ? screen.items : parsed.kind === "blocks" ? screen.blocks
    : parsed.kind === "tasks" ? screen.tasks : parsed.kind === "categories" ? categories.filter(category => category.kind !== "space") : [];
  const change: QueuedChange = { key, request, creates, base: shown.find(entry => entry.id === parsed.id) };
  if (parsed.kind === "items" && parsed.method === "PUT" && !parsed.action) {
    const after = new Map(applyItemChange(screen.items, readChange(change)).map(item => [item.id, item.version] as const));
    const bumps = screen.items.filter(item => item.seriesId === parsed.id && (after.get(item.id) ?? 0) > item.version).map(item => item.id);
    if (bumps.length) change.bumps = bumps;
  }
  return change;
}

// Discarding a change also discards the later ones that need what it would have created.
export function withoutChange(queue: QueuedChange[], key: string) {
  const gone = new Set<number>();
  return queue.filter(change => {
    const { id, body } = readChange(change);
    const drop = change.key === key || [id, body.categoryId, body.taskId].some(value => gone.has(value));
    if (drop && change.creates) gone.add(change.creates.id);
    return !drop;
  });
}
