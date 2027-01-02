// The calendar of an app: changes wait on the device until the server takes them, and stored
// answers stand in while there is no network. A browser has no host and works online only.
import { CalendarError, createCalendarApi, type CalendarCategories, type CalendarCategory, type CalendarRange, type CalendarSession } from "./calendar-api.js";
import { coveringAnswer, createCalendarCache, type CalendarAnswer, type CalendarHost } from "./calendar-cache.js";
import { queuedChange, withoutChange } from "./calendar-enqueue.js";
import { overlayCategories, overlayRange } from "./calendar-overlay.js";
import { isOutdated, outdate, sendQueue, type QueuedChange, type QueueResult } from "./calendar-queue.js";
import type { CalendarRequest } from "./calendar-requests.js";

export type CalendarRefusal = Extract<QueueResult, { state: "refused" }>;
// A request replaces the refused change, null discards it, and nothing keeps it for later.
export type CalendarServer = Pick<ReturnType<typeof createCalendarApi>, "range" | "categories">;
export type CalendarSettle = (refusal: CalendarRefusal, server: CalendarServer) => Promise<CalendarRequest | null | undefined>;
type Cache = ReturnType<typeof createCalendarCache>;

const CATEGORIES = "/api/calendar/categories";
const unreachable = (error: unknown) => !(error instanceof CalendarError) || error.status === 429 || error.status >= 500;
const withCategories = (value: CalendarCategories, queue: QueuedChange[]) => ({ ...value, categories: overlayCategories(value.categories, queue) });

export function createCalendarSync(session: CalendarSession, host?: CalendarHost, settle?: CalendarSettle, request?: typeof fetch) {
  let opened: { epoch: number; cache: Promise<Cache | undefined> } | undefined;
  let screen: CalendarRange = { items: [], tasks: [], blocks: [] };
  let listed: CalendarCategory[] = [];
  let sending: Promise<unknown> = Promise.resolve();
  // Changes whose caller still waits for the answer, with the refusal of each.
  const waiting = new Map<string, CalendarRefusal | undefined>();
  // Refused changes that the user left for later are not asked about again until a retry.
  const later = new Set<string>();
  const overlays = new WeakMap<object, { queue: string; result: unknown }>();

  function store(): Promise<Cache | undefined> {
    const epoch = session.epoch(), device = host;
    if (!device || epoch === undefined) return Promise.resolve(undefined);
    if (opened?.epoch === epoch) return opened.cache;
    const cache = device.open().then(found => found.state === "locked" ? undefined : createCalendarCache(device, found.accountId), () => undefined);
    const entry = opened = { epoch, cache };
    // A locked or missing store is asked again next time.
    void cache.then(found => { if (!found && opened === entry) opened = undefined; });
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
        const result = await sendQueue(cache.queue, send);
        if (result.state !== "refused") return;
        const { key } = result.change, direct = waiting.has(key) && !isOutdated(result.change);
        if (direct) waiting.set(key, result);
        if (later.has(key)) return;
        const next = direct ? null : await settle?.(result, api);
        if (next === undefined) return void later.add(key);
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

  // The same answer and queue give the same object, so that a periodic check does not redraw.
  function overlaid<T extends object>(value: T, queue: QueuedChange[], apply: (value: T, queue: QueuedChange[]) => T): T {
    if (!queue.length) return value;
    const text = JSON.stringify(queue), known = overlays.get(value);
    if (known?.queue === text) return known.result as T;
    const result = apply(value, queue);
    overlays.set(value, { queue: text, result });
    return result;
  }

  async function read<T extends object>(load: () => Promise<T>, stored: (answers: Map<string, CalendarAnswer>) => unknown, apply: (value: T, queue: QueuedChange[]) => T): Promise<T> {
    const cache = await store();
    if (!cache) return load();
    await flush(cache).catch(() => {});
    const value = await load().catch(async error => {
      const kept = unreachable(error) ? stored(await cache.answers()) as T | undefined : undefined;
      if (!kept) throw error;
      return kept;
    });
    return overlaid(value, await cache.queue.read(), apply);
  }

  return {
    range: (from: string, to: string) => read(() => api.range(from, to), answers => api.cachedRange(from, to) ?? coveringAnswer(answers, from, to), overlayRange)
      .then(value => screen = value),
    categories: () => read(api.categories, answers => answers.get(CATEGORIES)?.value, withCategories)
      .then(value => { listed = value.categories; return value; }),
    // What is already on the device, for painting before the server replies.
    async cached(from: string, to: string) {
      const cache = await store();
      const memory = api.cachedRange(from, to);
      if (!cache) return { range: memory, categories: undefined };
      const answers = await cache.answers(), queue = await cache.queue.read();
      const kept = memory ?? coveringAnswer(answers, from, to) as CalendarRange | undefined;
      const range = kept && overlaid(kept, queue, overlayRange);
      const known = answers.get(CATEGORIES)?.value as CalendarCategories | undefined;
      const categories = known && overlaid(known, queue, withCategories);
      if (range) screen = range;
      if (categories) listed = categories.categories;
      return { range, categories };
    },
    async write(request: CalendarRequest, key: string): Promise<void> {
      const cache = await store();
      if (!cache) return void await send(request, key);
      waiting.set(key, undefined);
      try {
        let added: QueuedChange | undefined;
        await cache.queue.update(queue => {
          added = queue.some(change => change.key === key) ? undefined : queuedChange(queue, key, request, screen, listed);
          return added ? [...queue, added] : queue;
        });
        if (added) {
          screen = overlayRange(screen, [added]);
          listed = overlayCategories(listed, [added]);
        }
        // A failure here loses nothing: the change is already queued.
        await flush(cache).catch(() => {});
        const refusal = waiting.get(key);
        if (refusal) throw new CalendarError(refusal.status, refusal.code);
      } finally {
        waiting.delete(key);
      }
    },
    retry: () => later.clear(),
    async pending() {
      const cache = await store();
      return cache ? (await cache.queue.read()).length : 0;
    },
  };
}
