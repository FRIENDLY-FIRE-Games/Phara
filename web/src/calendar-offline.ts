// The stored calendar, shown alone when an app starts without a network. The rest of the workspace
// stays closed until the server confirms the sign-in.
import type { CalendarHost } from "./calendar-cache.js";
import { element } from "./calendar-grid.js";
import { mountCalendarView } from "./calendar-view.js";
import { nativeSessionHeaders } from "./native-session.js";

export function setupOfflineCalendar(reconnect: () => void) {
  const host = (window as Window & { pharaCalendar?: CalendarHost }).pharaCalendar;
  let accountId: number | undefined, epoch = 0;
  let screen: HTMLElement | undefined, view: ReturnType<typeof mountCalendarView> | undefined;

  function mount() {
    screen = element("div", "calendar-offline");
    const root = element("section", "calendar-view");
    root.setAttribute("aria-label", "Календарь");
    screen.append(element("p", "calendar-offline-note", "Нет связи с сервером. Показан сохранённый календарь."), root);
    view = mountCalendarView(root, {
      epoch: () => accountId === undefined ? undefined : epoch,
      headers: init => nativeSessionHeaders(init, accountId),
      expired: reconnect,
    });
  }

  return {
    shown: () => accountId !== undefined,
    // The app's store refuses when there is no copy that may be read.
    async open() {
      if (!host || accountId !== undefined) return;
      const asked = epoch;
      const found = await host.open().catch(() => undefined);
      if (asked !== epoch || accountId !== undefined || !found || found.state === "locked") return;
      accountId = found.accountId;
      if (!screen) mount();
      document.body.append(screen!);
      view!.setActive(true);
    },
    close() {
      epoch++;
      accountId = undefined;
      view?.clear();
      screen?.remove();
    },
  };
}
