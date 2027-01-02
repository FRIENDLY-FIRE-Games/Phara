// The calendar store of the app: the desktop app offers calls, the Android app takes messages.
import type { CalendarHost } from "./calendar-cache.js";

export type CalendarPort = { postMessage(message: string): void; onmessage: ((event: { data: unknown }) => void) | null };
type Waiting = (reply: { result?: unknown; error?: string }) => void;

export function portCalendarHost(port: CalendarPort, timeout = 20000): CalendarHost {
  const waiting = new Map<string, Waiting>();
  port.onmessage = event => {
    const reply = JSON.parse(String(event.data)) as { id: string; result?: unknown; error?: string };
    waiting.get(reply.id)?.(reply);
  };
  const call = <T>(action: string, fields: object = {}) => new Promise<T>((resolve, reject) => {
    const id = crypto.randomUUID();
    const timer = setTimeout(() => finish({ error: "calendar-unavailable" }), timeout);
    const finish: Waiting = reply => {
      clearTimeout(timer);
      waiting.delete(id);
      if (reply.error) reject(Error(reply.error)); else resolve(reply.result as T);
    };
    waiting.set(id, finish);
    port.postMessage(JSON.stringify({ id, action, ...fields }));
  });
  return {
    open: () => call("open"),
    load: accountId => call("load", { accountId }),
    save: (accountId, revision, data) => call("save", { accountId, revision, data }),
  };
}

let android: CalendarHost | undefined;
export function calendarHost(): CalendarHost | undefined {
  const app = window as Window & { pharaCalendar?: CalendarHost; pharaCalendarAndroid?: CalendarPort };
  if (app.pharaCalendar) return app.pharaCalendar;
  if (app.pharaCalendarAndroid) return android ??= portCalendarHost(app.pharaCalendarAndroid);
}
