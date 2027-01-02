import type { Rule, Schedule } from "./calendar-recurrence.js";

export type CalendarItem = Schedule & { id: number; categoryId: number; title: string; note?: string; priority: number; rule?: Rule; seriesId?: number; occurrence?: string; completed: boolean; version: number; skips?: string[] };
export type CalendarTask = { id: number; spaceId: number; code: string; title: string; completed: boolean; deadline?: string; priority: number; hasBlock: boolean; hasOpenBlock: boolean };
export type CalendarBlock = Schedule & { id: number; taskId: number; completed: boolean; version: number };
export type CalendarRange = { items: CalendarItem[]; tasks: CalendarTask[]; blocks: CalendarBlock[] };
export type CalendarCategory = { id: number; kind: string; name: string; color?: string; canEdit: boolean; canManage: boolean; version?: number; editors?: string[] };
export type CalendarCategories = { categories: CalendarCategory[]; canCreateCommon: boolean };
export type CalendarSaved = { id: number; version: number };

export type CalendarSession = {
  // Undefined while there is no verified session.
  epoch: () => number | undefined;
  accountId?: () => number | undefined;
  headers: (init?: HeadersInit) => HeadersInit | undefined;
  expired: () => void;
};

export class CalendarError extends Error {
  status: number;
  constructor(status: number, code: string) {
    super(code);
    this.status = status;
  }
}

const KEPT = 12;
const validTag = (tag: unknown): tag is string => typeof tag === "string" && /^"phara-calendar-v1-[a-f0-9]{64}"$/.test(tag);
const rangeRoute = (from: string, to: string) => `/api/calendar/range?from=${from}&to=${to}`;

// The copy of the answers that an app keeps on the device.
export type CalendarKept = {
  get: (route: string) => Promise<{ tag: string; value: unknown } | undefined>;
  set: (route: string, answer: { tag: string; value: unknown }) => Promise<unknown>;
  drop: (route: string) => Promise<unknown>;
};

// Every read is revalidated by the server. Answers stay in tab memory unless an app passes its copy.
export function createCalendarApi(session: CalendarSession, request: typeof fetch = (...args) => fetch(...args), kept?: CalendarKept) {
  const cache = new Map<string, { tag: string; value: unknown }>();
  let owner: number | undefined;

  function current() {
    const epoch = session.epoch();
    if (epoch !== owner) {
      cache.clear();
      owner = epoch;
    }
    if (epoch === undefined) throw new CalendarError(401, "auth");
    return epoch;
  }

  function same(epoch: number) {
    if (current() !== epoch) throw new CalendarError(401, "auth");
  }

  async function send(epoch: number, route: string, method: string, headers?: Record<string, string>, body?: string) {
    same(epoch);
    const response = await request(route, { method, headers: session.headers(headers), body, cache: "no-store", redirect: "error", signal: AbortSignal.timeout(10000) });
    same(epoch);
    if (response.status === 401) {
      cache.clear();
      session.expired();
      throw new CalendarError(401, "auth");
    }
    return response;
  }

  async function parse(epoch: number, response: Response) {
    const data = await response.json().catch(error => {
      if (response.ok) throw error;
      return { error: "request-failed" };
    });
    same(epoch);
    if (!response.ok) throw new CalendarError(response.status, data.error);
    return data;
  }

  function remember(route: string, entry: { tag: string; value: unknown }) {
    cache.delete(route);
    cache.set(route, entry);
    if (cache.size > KEPT) cache.delete(cache.keys().next().value!);
  }

  async function read<T>(route: string): Promise<T> {
    const epoch = current();
    const candidate = cache.get(route) ?? await kept?.get(route).catch(() => undefined);
    same(epoch);
    const known = candidate && validTag(candidate.tag) ? candidate : undefined;
    let response: Response;
    try { response = await send(epoch, route, "GET", known ? { "If-None-Match": known.tag } : undefined); }
    catch (error) { cache.delete(route); throw error; }
    if (response.status === 304) {
      if (!known || response.headers.get("ETag") !== known.tag || response.headers.get("Cache-Control") !== "no-store" || response.body !== null) {
        cache.delete(route);
        same(epoch);
        await kept?.drop(route).catch(() => {});
        same(epoch);
        throw new CalendarError(409, "calendar-cache-validator");
      }
      remember(route, known);
      return known.value as T;
    }
    // A refused or failed read must not leave the earlier answer on screen.
    cache.delete(route);
    if (response.status === 403 || response.status === 404) {
      same(epoch);
      await kept?.drop(route).catch(() => {});
      same(epoch);
    }
    const value = await parse(epoch, response);
    const tag = response.headers.get("ETag");
    if (validTag(tag) && response.headers.get("Cache-Control") === "no-store") {
      same(epoch);
      remember(route, { tag, value });
      await kept?.set(route, { tag, value }).catch(() => {});
      same(epoch);
    }
    return value as T;
  }

  return {
    range: (from: string, to: string) => read<CalendarRange>(rangeRoute(from, to)),
    // The last answer, for painting before the server replies.
    cachedRange(from: string, to: string) {
      current();
      return cache.get(rangeRoute(from, to))?.value as CalendarRange | undefined;
    },
    categories: () => read<CalendarCategories>("/api/calendar/categories"),
    // The caller keeps the key, so that a retry of the same change is applied once.
    async write(method: "POST" | "PUT" | "DELETE", route: string, key: string, body?: object): Promise<CalendarSaved> {
      const epoch = current();
      const headers: Record<string, string> = { "Idempotency-Key": key };
      if (body) headers["Content-Type"] = "application/json";
      return parse(epoch, await send(epoch, route, method, headers, body && JSON.stringify(body)));
    },
  };
}
