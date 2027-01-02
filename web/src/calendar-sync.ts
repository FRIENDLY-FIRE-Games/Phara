// Online Calendar. A protected device store can retain an already queued edit and validators,
// but no private representation is shown without a fresh authorized current response.
import { CalendarError, createCalendarApi, type CalendarCategories, type CalendarCategory, type CalendarRange, type CalendarSession } from "./calendar-api.js";
import { createCalendarCache, type CalendarHost } from "./calendar-cache.js";
import { queuedChange, withoutChange } from "./calendar-enqueue.js";
import { isOutdated, outdate, sendQueue, type QueuedChange, type QueueResult } from "./calendar-queue.js";
import type { CalendarRequest } from "./calendar-requests.js";

export type CalendarRefusal = Extract<QueueResult, { state: "refused" }>;
// A request replaces the refused change, null discards it, and nothing keeps it for later.
export type CalendarServer = Pick<ReturnType<typeof createCalendarApi>, "range" | "categories">;
export type CalendarSettle = (refusal: CalendarRefusal, server: CalendarServer) => Promise<CalendarRequest | null | undefined>;
type Cache = ReturnType<typeof createCalendarCache>;

// A distinct fixed account/epoch owns each queue, conflict dialog and memory projection.
export function createCalendarSync(session: CalendarSession, host?: CalendarHost, settle?: CalendarSettle, request?: typeof fetch) {
  let active: { epoch: number; accountId: number | undefined; sync: ReturnType<typeof createCalendarEpochSync> } | undefined;
  function selected() {
    const epoch = session.epoch(), accountId = session.accountId?.();
    if (epoch === undefined) { active = undefined; throw new CalendarError(401, "auth"); }
    if (!active || active.epoch !== epoch || active.accountId !== accountId) {
      const current = () => session.epoch() === epoch && session.accountId?.() === accountId;
      const assertCurrent = () => { if (!current()) throw new CalendarError(401, "auth"); };
      const fixed: CalendarSession = {
        epoch: () => current() ? epoch : undefined,
        accountId: () => current() ? accountId : undefined,
        headers: headers => { assertCurrent(); return session.headers(headers); },
        expired: () => { if (current()) session.expired(); },
      };
      active = { epoch, accountId, sync: createCalendarEpochSync(fixed, assertCurrent, host, settle, request) };
    }
    return active.sync;
  }
  return {
    range: async (from: string, to: string) => selected().range(from, to),
    categories: async () => selected().categories(),
    cached: async (_from: string, _to: string) => ({ range: undefined as CalendarRange | undefined, categories: undefined as CalendarCategories | undefined }),
    write: async (change: CalendarRequest, key: string) => selected().write(change, key),
    retry: () => { if (session.epoch() !== undefined) selected().retry(); },
    pending: async () => selected().pending(),
  };
}

function createCalendarEpochSync(session: CalendarSession, assertCurrent: () => void, host?: CalendarHost, settle?: CalendarSettle, request?: typeof fetch) {
  let opened: { epoch: number; cache: Promise<Cache | undefined> } | undefined;
  let screen: CalendarRange = { items: [], tasks: [], blocks: [] };
  let listed: CalendarCategory[] = [];
  let sending: Promise<unknown> = Promise.resolve();
  // Changes whose caller still waits for the answer, with the refusal of each.
  const waiting = new Map<string, CalendarRefusal | undefined>();
  // Refused changes that the user left for later are not asked about again until a retry.
  const later = new Set<string>();

  function store(): Promise<Cache | undefined> {
    assertCurrent();
    const epoch = session.epoch(), device = host, accountId = session.accountId?.();
    if (!device || epoch === undefined || accountId === undefined) return Promise.resolve(undefined);
    if (opened?.epoch === epoch) return opened.cache;
    const cache = device.open().then(found => {
      assertCurrent();
      return found.state === "online" && found.accountId === accountId ? createCalendarCache(device, accountId, undefined, assertCurrent) : undefined;
    }, () => { assertCurrent(); return undefined; });
    const entry = opened = { epoch, cache };
    // A locked or missing store is asked again next time.
    void cache.then(found => { if (!found && opened === entry) opened = undefined; }, () => { if (opened === entry) opened = undefined; });
    return cache;
  }
  const api = createCalendarApi(session, request, {
    get: async route => (await (await store())?.answers())?.get(route),
    set: async (route, answer) => (await store())?.remember(route, answer),
    drop: async route => (await store())?.forget(route),
  });
  const send = ({ method, route, body }: CalendarRequest, key: string) => api.write(method, route, key, body);

  // Only one send runs at a time.
  function flush(cache: Cache) {
    const run = sending.then(async () => {
      for (;;) {
        assertCurrent();
        const result = await sendQueue(cache.queue, send);
        assertCurrent();
        if (result.state !== "refused") return result;
        const { key } = result.change, direct = waiting.has(key) && !isOutdated(result.change);
        if (direct) waiting.set(key, result);
        if (later.has(key)) return result;
        const next = direct ? null : await settle?.(result, api);
        assertCurrent();
        if (next === undefined) { later.add(key); return result; }
        await cache.queue.update(queue => {
          const rest = !direct && result.code === "calendar-conflict" ? outdate(queue, result.change) : queue;
          return next
            ? rest.map(change => change.key === key ? { ...change, key: crypto.randomUUID(), request: next } : change)
            : withoutChange(rest, key);
        });
      }
    });
    sending = run.catch(() => {});
    return run;
  }

  async function read<T extends object>(load: () => Promise<T>): Promise<T> {
    const cache = await store();
    assertCurrent();
    if (cache) await flush(cache).catch(() => {});
    assertCurrent();
    const value = await load(); // exact current 200 or matching 304; never failure fallback
    assertCurrent();
    // Pending edits are retained, but do not paint stale objects after ACL revocation.
    return value;
  }

  return {
    range: (from: string, to: string) => read(() => api.range(from, to))
      .then(value => { assertCurrent(); return screen = value; }),
    categories: () => read(api.categories)
      .then(value => { assertCurrent(); listed = value.categories; return value; }),
    async write(request: CalendarRequest, key: string): Promise<void> {
      const cache = await store();
      assertCurrent();
      if (!cache) return void await send(request, key);
      waiting.set(key, undefined);
      try {
        await cache.queue.update(queue => {
          const added = queue.some(change => change.key === key) ? undefined : queuedChange(queue, key, request, screen, listed);
          return added ? [...queue, added] : queue;
        });
        assertCurrent();
        // A failure here loses nothing: the change is already queued.
        const result = await flush(cache).catch(() => undefined);
        assertCurrent();
        const refusal = waiting.get(key);
        if (refusal) throw new CalendarError(refusal.status, refusal.code);
        if (!result || result.state !== "sent") throw new CalendarError(503, "calendar-queued");
      } finally {
        waiting.delete(key);
      }
    },
    retry: () => later.clear(),
    async pending() {
      const cache = await store();
      assertCurrent();
      const count = cache ? (await cache.queue.read()).length : 0;
      assertCurrent();
      return count;
    },
  };
}
