// The calendar copy that an app keeps on the device: server answers with their tags, and unsent changes.
// The host encrypts it and decides whether it may be read.
import type { QueuedChange, QueueStore } from "./calendar-queue.js";

export type CalendarHost = {
  open: () => Promise<{ state: "locked" } | { state: "online" | "offline"; accountId: number; revision: number; data: string | null; until: number }>;
  load: (accountId: number) => Promise<{ revision: number; data: string | null }>;
  save: (accountId: number, revision: number, data: string) => Promise<{ saved: boolean }>;
};
export type CalendarAnswer = { tag: string; value: unknown };
type Copy = { schema: 1; reads: [string, CalendarAnswer][]; queue: QueuedChange[] };

const LIMIT = 4 * 1024 * 1024, KEPT = 24;
const isRange = (route: string) => route.startsWith("/api/calendar/range?");

function decode(data: string | null): Copy {
  if (data === null) return { schema: 1, reads: [], queue: [] };
  const copy = JSON.parse(data) as Copy;
  // An unknown copy is left as it is, because it may hold unsent changes.
  if (copy.schema !== 1) throw new Error("calendar-copy");
  return copy;
}

// Old answers make room. Unsent changes are never dropped.
function encode(copy: Copy, limit: number) {
  const reads = [...copy.reads];
  for (;;) {
    const data = JSON.stringify({ ...copy, reads });
    if (data.length <= limit && reads.length <= KEPT) return data;
    if (!reads.length) throw new Error("calendar-quota");
    reads.splice(Math.max(0, reads.findIndex(([route]) => isRange(route))), 1);
  }
}

// Without a network, a stored week also answers for each of its days. The one that changed last wins.
export function coveringAnswer(answers: Map<string, CalendarAnswer>, from: string, to: string) {
  return [...answers].reverse().find(([route]) => {
    if (!isRange(route)) return false;
    const days = new URLSearchParams(route.split("?")[1]);
    return days.get("from")! <= from && days.get("to")! >= to;
  })?.[1].value;
}

export function createCalendarCache(host: CalendarHost, accountId: number, limit = LIMIT, assertCurrent = () => {}) {
  let tail: Promise<unknown> = Promise.resolve();
  const read = async () => { assertCurrent(); const found = await host.load(accountId); assertCurrent(); return decode(found.data); };

  // Another tab may save meanwhile; the edit is then applied to its copy.
  function change(edit: (copy: Copy) => Copy) {
    const result = tail.then(async () => {
      for (let attempt = 0; attempt < 5; attempt++) {
        assertCurrent();
        const { revision, data } = await host.load(accountId);
        assertCurrent();
        const copy = decode(data), next = edit(copy);
        if (next === copy) return;
        assertCurrent();
        const saved = await host.save(accountId, revision, encode(next, limit));
        assertCurrent();
        if (saved.saved) return;
      }
      throw new Error("calendar-busy");
    });
    tail = result.catch(() => {});
    return result;
  }

  const queue: QueueStore = {
    read: async () => (await read()).queue,
    update: edit => change(copy => {
      const next = edit(copy.queue);
      return next === copy.queue ? copy : { ...copy, queue: next };
    }),
  };

  return {
    queue,
    answers: async () => new Map((await read()).reads),
    remember: (route: string, answer: CalendarAnswer) => change(copy => copy.reads.some(([known, { tag }]) => known === route && tag === answer.tag)
      ? copy
      : { ...copy, reads: [...copy.reads.filter(([known]) => known !== route), [route, answer]] }),
    forget: (route: string) => change(copy => copy.reads.some(([known]) => known === route)
      ? { ...copy, reads: copy.reads.filter(([known]) => known !== route) }
      : copy),
  };
}
