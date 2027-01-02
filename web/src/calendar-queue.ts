// Changes that wait for the server, sent in the order they were made.
import { CalendarError, type CalendarSaved } from "./calendar-api.js";
import type { CalendarRequest } from "./calendar-requests.js";

type Kind = "items" | "blocks" | "categories" | "tasks";
// `creates` is the temporary, negative ID of what this change adds. `bumps` lists the detached
// occurrences whose version the server raises when this change moves their series to another category.
// `base` is the entry as it was shown before the change, for merging after a conflict.
export type QueuedChange = { key: string; request: CalendarRequest; creates?: { kind: Kind; id: number }; bumps?: number[]; base?: Record<string, unknown> };
export type QueueStore = {
  read: () => Promise<QueuedChange[]>;
  // Applies the edit to the latest queue, so that a change added meanwhile is kept.
  update: (edit: (queue: QueuedChange[]) => QueuedChange[]) => Promise<void>;
};
export type QueueResult = { state: "sent" } | { state: "waiting" } | { state: "refused"; change: QueuedChange; status: number; code: string };

function target(route: string) {
  const [, , , kind, id] = route.split("?")[0].split("/");
  return id === undefined ? undefined : { kind: kind as Kind, id: Number(id) };
}

function aims(change: QueuedChange, kind: Kind, id: number) {
  const aim = target(change.request.route);
  return aim?.kind === kind && aim.id === id;
}

function renamed(change: QueuedChange, kind: Kind, from: number, to: number): QueuedChange {
  const { method, route, body } = change.request;
  const field = kind === "categories" ? "categoryId" : kind === "tasks" ? "taskId" : undefined;
  const values = body as Record<string, unknown> | undefined;
  return {
    ...change,
    ...(kind === "items" && change.bumps ? { bumps: change.bumps.map(id => id === from ? to : id) } : {}),
    request: {
      method,
      route: aims(change, kind, from) ? route.replace(`/${kind}/${from}`, `/${kind}/${to}`) : route,
      body: field && values?.[field] === from ? { ...values, [field]: to } : body,
    },
  };
}

// A version that the server cannot have. Such a change is refused and then merged with what the server holds.
const STALE = Number.MAX_SAFE_INTEGER;
export const isOutdated = (change: QueuedChange) => sent(change.request).version === STALE;

// After a conflict the later changes of the same entry were made without the other side's edit.
export function outdate(queue: QueuedChange[], refused: QueuedChange): QueuedChange[] {
  const aim = target(refused.request.route);
  return queue.map(change => aim && change.key !== refused.key && aims(change, aim.kind, aim.id) ? versioned(change, STALE) : change);
}

function versioned(change: QueuedChange, version: number): QueuedChange {
  if (isOutdated(change)) return change;
  const { method, route, body } = change.request;
  if (method === "DELETE") {
    const [path, query] = route.split("?");
    const params = new URLSearchParams(query);
    if (!params.has("version")) return change;
    params.set("version", String(version));
    return { ...change, request: { method, route: `${path}?${params}` } };
  }
  return body && "version" in body ? { ...change, request: { method, route, body: { ...body, version } } } : change;
}

function sent({ method, route, body }: CalendarRequest) {
  const query = new URLSearchParams(route.split("?")[1]);
  const values = body as { scope?: string; version?: number } | undefined;
  return method === "DELETE" ? { scope: query.get("scope"), version: Number(query.get("version")) } : { scope: values?.scope, version: Number(values?.version) };
}

// The queue after the server has applied its first change.
export function advanceQueue([done, ...rest]: QueuedChange[], saved: CalendarSaved): QueuedChange[] {
  const created = done.creates;
  const aim = target(done.request.route);
  const kind = created?.kind ?? aim?.kind;
  if (!kind) return rest;
  const { scope, version } = sent(done.request);
  // Ending a series before an occurrence raises its version by one, which the answer does not carry.
  const ended = aim && scope === "following" && (done.request.method === "DELETE" || saved.id !== aim.id) ? aim.id : undefined;
  return rest.map(change => {
    let next = created ? renamed(change, kind, created.id, saved.id) : change;
    // A detached occurrence that moved with its series is now one version further.
    if (done.bumps?.some(id => aims(next, "items", id))) next = versioned(next, sent(next.request).version + 1);
    if (ended !== undefined && aims(next, "items", ended)) return versioned(next, version + 1);
    // A detached occurrence has its own ID, which says nothing about the version of its series.
    return (created || aim?.id === saved.id) && aims(next, kind, saved.id) ? versioned(next, saved.version) : next;
  });
}

// Only one call may run at a time for the same store.
export async function sendQueue(store: QueueStore, send: (request: CalendarRequest, key: string) => Promise<CalendarSaved>): Promise<QueueResult> {
  for (;;) {
    const [change] = await store.read();
    if (!change) return { state: "sent" };
    let saved: CalendarSaved;
    try {
      saved = await send(change.request, change.key);
    } catch (error) {
      // A lost answer or a failing server keeps the change and its key for the next attempt.
      if (!(error instanceof CalendarError) || error.status === 401 || error.status === 429 || error.status >= 500) return { state: "waiting" };
      return { state: "refused", change, status: error.status, code: error.message };
    }
    await store.update(queue => queue[0]?.key === change.key ? advanceQueue(queue, saved) : queue);
  }
}
