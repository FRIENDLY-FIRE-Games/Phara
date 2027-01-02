import { uiIcon, type UIIcon } from "./ui-icon.js";
import { taskDateLabel } from "./task-fields.js";
import {inboxFilterOnOpen} from "./workspace-inbox-preference.js";
import {badgeHidden} from "./notification-badge-preference.js";

type TaskNotification = {
  id: number;
  spaceId: number;
  source: "task" | "document";
  taskId?: number;
  documentId?: number;
  commentId?: number;
  number?: string;
  title: string;
  kind: "assigned" | "status" | "comment" | "mention" | "deadline-soon" | "deadline-overdue" | "document-mention" | "description-mention";
  deadlineDate?: string;
  createdAt: string;
  readAt: string | null;
};

type NotificationPage = { unread: number; notifications?: TaskNotification[]; next: string | null };
type API = <T>(route: string, body?: Record<string, unknown>, method?: string) => Promise<T>;
type Surface = {
  root: HTMLElement;
  list: HTMLUListElement;
  filter: HTMLInputElement;
  readAll: HTMLButtonElement;
  refresh: HTMLButtonElement;
  more: HTMLButtonElement;
  empty: HTMLElement;
  feedback: HTMLElement;
};

const route = "/api/content-notifications";
const noteKey = (note: TaskNotification) => `${note.source}:${note.id}`;
const labels: Record<TaskNotification["kind"], string> = {
  "document-mention": "Вас упомянули в документе",
  assigned: "Вас назначили исполнителем",
  status: "Изменился статус",
  comment: "Новый комментарий",
  mention: "Вас упомянули в комментарии",
  "description-mention": "Вас упомянули в описании задачи",
  "deadline-soon": "Напоминание о сроке",
  "deadline-overdue": "Срок просрочен",
};
const symbols: Record<TaskNotification["kind"], UIIcon | "@"> = {
  assigned: "user", status: "check", comment: "comment", mention: "@", "deadline-soon": "history", "deadline-overdue": "history", "document-mention": "@", "description-mention": "@",
};
const dateFormat = new Intl.DateTimeFormat("ru", { dateStyle: "medium", timeStyle: "short" });

export function setupTaskNotifications(api: API, openTask: (space: number, task: number, comment: number | undefined, current: () => boolean) => Promise<void>, openDocument: (space: number, id: number, current: () => boolean) => Promise<void>, onUnreadChanged: () => void = () => {}) {
  const badge = document.querySelector<HTMLElement>("#task-notification-count")!;
  const shortcut = document.querySelector<HTMLButtonElement>("#task-notification-toggle")!;
  const control = document.querySelector<HTMLElement>("#task-notification-control")!;
  const popup = document.querySelector<HTMLElement>("#task-notification-popover")!;
  const surfaces: Surface[] = Array.from(document.querySelectorAll<HTMLElement>("[data-notification-surface]")).map(root => ({
    root,
    list: root.querySelector("[data-notification-list]")!,
    filter: root.querySelector("[data-notification-filter]")!,
    readAll: root.querySelector("[data-notification-read-all]")!,
    refresh: root.querySelector("[data-notification-refresh]")!,
    more: root.querySelector("[data-notification-more]")!,
    empty: root.querySelector("[data-notification-empty]")!,
    feedback: root.querySelector("[data-notification-feedback]")!,
  }));
  // One model and request lifecycle for both the compact inbox and the full page.
  let signedIn = false;
  let pageActive = false;
  let session = 0;
  let interaction = 0;
  let countRequest = 0;
  let listRequest = 0;
  let unread = 0;
  let reportedUnread = 0;
  let unreadOnly = false;
  let defaultUnreadOnly = false;
  let showBadges = true;
  let notes: TaskNotification[] = [];
  let next: string | null = null;
  let loaded = false;
  let loading = false;
  let mutating = false;
  let feedback = "";
  const visible = () => pageActive || !popup.hidden;

  function renderBadge() {
    badge.hidden = badgeHidden(unread,showBadges);
    badge.textContent = unread > 99 ? "99+" : String(unread);
    shortcut.setAttribute("aria-label", unread ? `Уведомления, непрочитанных ${unread}` : "Уведомления");
  }
  function renderControls() {
    if (signedIn && reportedUnread !== unread) { reportedUnread = unread; onUnreadChanged(); }
    renderBadge();
    for (const surface of surfaces) {
      surface.filter.checked = unreadOnly;
      surface.filter.disabled = mutating;
      surface.readAll.disabled = mutating || loading || unread === 0;
      surface.refresh.disabled = mutating || loading;
      surface.more.disabled = mutating || loading;
      surface.more.hidden = next === null;
      surface.feedback.textContent = feedback;
      surface.empty.hidden = notes.length !== 0 || (!loaded && !loading);
      surface.empty.textContent = loading ? "Загружаем уведомления…" : unreadOnly ? "Непрочитанных уведомлений нет." : "Уведомлений пока нет.";
      surface.list.setAttribute("aria-busy", String(loading));
      for (const button of surface.list.querySelectorAll<HTMLButtonElement>("button")) button.disabled = mutating;
    }
  }

  function renderList() {
    for (const surface of surfaces) surface.list.replaceChildren(...notes.map(render));
    renderControls();
  }

  function invalidateLoad() { listRequest++; loading = false; }
  function applyOpeningFilter(wasVisible:boolean){
    const value=inboxFilterOnOpen(signedIn,wasVisible,unreadOnly,defaultUnreadOnly);
    if(value===unreadOnly)return;
    unreadOnly=value;
    invalidateLoad();notes=[];next=null;loaded=false;renderList();
  }

  async function refreshCount() {
    if (!signedIn || document.hidden) return;
    const request = ++countRequest;
    try {
      const page = await api<NotificationPage>(route + "?summary=1");
      if (countRequest === request) { unread = page.unread; renderControls(); }
    } catch { /* The full list has its own error message and retry. */ }
  }

  async function load(before?: string, source?: Surface) {
    if (!signedIn || !visible() || mutating) return;
    const request = ++listRequest;
    const counter = ++countRequest;
    loading = true;
    feedback = "";
    if (before === undefined) { notes = []; next = null; loaded = false; renderList(); }
    else renderControls();
    try {
      const query = new URLSearchParams();
      if (before !== undefined) query.set("before", String(before));
      if (unreadOnly) query.set("unread", "1");
      const page = await api<NotificationPage>(route + (query.size ? `?${query}` : ""));
      if (listRequest !== request) return;
      if (countRequest === counter) unread = page.unread;
      const items = page.notifications ?? [];
      if (before !== undefined) {
        const existing = new Set(notes.map(noteKey));
        notes = [...notes, ...items.filter(note => !existing.has(noteKey(note)))];
      } else notes = items;
      next = page.next;
      loaded = true;
      loading = false;
      renderList();
      if (before !== undefined && source && items.length && !source.root.hidden) {
        source.list.querySelector<HTMLButtonElement>(`[data-notification-id="${noteKey(items[0])}"] button`)?.focus();
      }
    } catch {
      if (listRequest === request) feedback = "Не удалось загрузить уведомления.";
    } finally {
      if (listRequest === request) { loading = false; renderControls(); }
    }
  }

  function render(note: TaskNotification) {
    const row = document.createElement("li");
    const button = document.createElement("button");
    const icon = document.createElement("span");
    const content = document.createElement("span");
    const task = document.createElement("strong");
    const taskNumber = document.createElement("span");
    const event = document.createElement("span");
    const time = document.createElement("time");
    row.dataset.notificationId = noteKey(note);
    row.dataset.kind = note.kind;
    row.classList.toggle("unread", note.readAt === null);
    button.type = "button";
    icon.className = "notification-kind";
    const symbol = symbols[note.kind];
    icon.replaceChildren(symbol === "@" ? "@" : uiIcon(symbol));
    icon.setAttribute("aria-hidden", "true");
    content.className = "notification-copy";
    taskNumber.className = "notification-task-number";
    taskNumber.textContent = note.number ? `${note.number} ` : "";
    task.append(taskNumber, note.title);
    event.className = "notification-event";
    const label = note.deadlineDate ? labels[note.kind] + " (" + taskDateLabel(note.deadlineDate) + ")" : labels[note.kind];
    if (!note.readAt) {
      const unread = document.createElement("span");
      unread.className = "visually-hidden";
      unread.textContent = "Непрочитано. ";
      event.append(unread);
    }
    event.append(label);
    time.dateTime = note.createdAt;
    time.textContent = dateFormat.format(new Date(note.createdAt));
    content.append(task, event, time);
    button.append(icon, content);
    button.addEventListener("click", () => { void read(note); });
    row.append(button);
    return row;
  }

  async function read(note: TaskNotification) {
    if (!signedIn || !visible() || mutating) return;
    const account = session;
    const openedView = interaction;
    const current = () => signedIn && session === account && interaction === openedView;
    invalidateLoad();
    countRequest++;
    mutating = true;
    feedback = "";
    renderControls();
    let missing = false;
    try {
      // Even read notifications are rechecked with the server before navigation.
      await api(`${route}/${note.source}/${note.id}/read`, undefined, "PUT");
      if (session !== account) return;
      if (unreadOnly) notes = notes.filter(item => noteKey(item) !== noteKey(note));
      else notes = notes.map(item => noteKey(item) === noteKey(note) ? {...item, readAt: item.readAt ?? new Date().toISOString()} : item);
      renderList();
      void refreshCount();
      if (current()) {
        if (note.source === "document" && note.documentId) await openDocument(note.spaceId, note.documentId, current);
        else if (note.taskId) await openTask(note.spaceId, note.taskId, note.commentId, current);
      }
    } catch (error) {
      if (!current()) return;
      if (error instanceof Error && ["task-notification-missing", "notification-missing"].includes(error.message)) missing = true;
      else feedback = "Не удалось открыть задачу из уведомления.";
    } finally {
      if (session === account) {
        mutating = false;
        renderControls();
        if (missing && current()) {
          await load();
          if (current()) { feedback = "Уведомление больше недоступно."; renderControls(); }
        } else if (visible() && !loaded) void load();
      }
    }
  }

  async function markAll() {
    if (!signedIn || !visible() || mutating || unread === 0) return;
    const account = session;
    const openedView = interaction;
    invalidateLoad();
    countRequest++;
    mutating = true;
    feedback = "";
    renderControls();
    let success = false;
    try {
      await api(`${route}/read-all`, undefined, "PUT");
      success = true;
    } catch {
      if (session === account) feedback = "Не удалось отметить уведомления прочитанными. Повторите ещё раз.";
    } finally {
      if (session === account) {
        mutating = false;
        renderControls();
        if (success) {
          if (visible()) {
            await load();
            if (session === account && interaction === openedView && loaded) {
              feedback = "Все уведомления отмечены прочитанными.";
              renderControls();
            }
          } else void refreshCount();
        }
      }
    }
  }

  function closePopup(restoreFocus = false, preserveLoad = false) {
    if (popup.hidden) return;
    popup.hidden = true;
    shortcut.setAttribute("aria-expanded", "false");
    interaction++;
    if (!preserveLoad && !pageActive) invalidateLoad();
    if (restoreFocus) shortcut.focus();
  }

  shortcut.addEventListener("click", () => {
    if (!signedIn) return;
    if (!popup.hidden) { closePopup(true); return; }
    applyOpeningFilter(visible());
    popup.hidden = false;
    shortcut.setAttribute("aria-expanded", "true");
    interaction++;
    if (!pageActive || (!loaded && !loading)) void load();
    popup.querySelector<HTMLButtonElement>("#task-notification-open-page")?.focus();
  });
  document.addEventListener("click", event => {
    if (!popup.hidden && event.target instanceof Node && !control.contains(event.target)) closePopup();
  });
  control.addEventListener("focusout", event => {
    if (!popup.hidden && event.relatedTarget instanceof Node && !control.contains(event.relatedTarget)) closePopup();
  });
  document.addEventListener("keydown", event => {
    if (event.key === "Escape" && !popup.hidden) { event.preventDefault(); closePopup(true); }
  });
  for (const surface of surfaces) {
    surface.filter.addEventListener("change", () => {
      unreadOnly = surface.filter.checked;
      void load();
    });
    surface.readAll.addEventListener("click", () => { void markAll(); });
    surface.refresh.addEventListener("click", () => { void load(); });
    surface.more.addEventListener("click", () => { if (next !== null) void load(next, surface); });
  }
  window.setInterval(() => { void refreshCount(); }, 30_000);
  document.addEventListener("visibilitychange", () => { void refreshCount(); });

  return {
    setDefaultUnreadOnly(value:boolean){defaultUnreadOnly=value;},
    setBadgeVisibility(value:boolean){showBadges=value;renderBadge();},
    setActive(active: boolean) {
      const wasVisible = visible();
      interaction++;
      pageActive = active;
      closePopup(false, active);
      if (active && signedIn) {
        applyOpeningFilter(wasVisible);
        if (!wasVisible || (!loaded && !loading)) void load();
      } else if (!visible()) invalidateLoad();
    },
    setSignedIn(active: boolean) {
      if (signedIn === active) return;
      session++;
      signedIn = active;
      if (signedIn) {
        if (visible()) {applyOpeningFilter(false);void load();}
        else void refreshCount();
      } else {
        pageActive = false;
        closePopup();
        invalidateLoad();
        countRequest++;
        unread = 0; reportedUnread = 0;
        unreadOnly = defaultUnreadOnly = false;
        notes = [];
        next = null;
        loaded = mutating = false;
        feedback = "";
        renderList();
      }
    },
  };
}
